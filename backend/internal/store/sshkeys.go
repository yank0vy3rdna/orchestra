package store

import (
	"database/sql"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

// SSHKey is a reusable private key for connecting to servers.
type SSHKey struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	PrivateKey  string   `json:"-"`
	PublicKey   string   `json:"public_key"`
	Fingerprint string   `json:"fingerprint"`
	UsedBy      []string `json:"used_by"` // server names
	CreatedAt   int64    `json:"created_at"`
	UpdatedAt   int64    `json:"updated_at"`
}

var ErrKeyInUse = errors.New("key is in use")

// PublicKeyOf derives the authorized_keys line and SHA256 fingerprint.
func PublicKeyOf(priv string) (pub, fp string, err error) {
	signer, err := ssh.ParsePrivateKey([]byte(priv))
	if err != nil {
		return "", "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), ssh.FingerprintSHA256(signer.PublicKey()), nil
}

func fingerprint(pub string) string {
	pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pub))
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(pk)
}

// fillPublicKeys computes public keys for keys migrated from servers.
func (s *Store) fillPublicKeys() {
	rows, err := s.db.Query(`SELECT id, private_key_enc FROM ssh_keys WHERE public_key = ''`)
	if err != nil {
		return
	}
	type kv struct {
		id  int64
		pub string
	}
	var todo []kv
	for rows.Next() {
		var id int64
		var enc string
		if rows.Scan(&id, &enc) == nil {
			if pub, _, err := PublicKeyOf(s.dec(enc)); err == nil {
				todo = append(todo, kv{id, pub})
			}
		}
	}
	rows.Close()
	for _, t := range todo {
		_, _ = s.db.Exec(`UPDATE ssh_keys SET public_key = ? WHERE id = ?`, t.pub, t.id)
	}
}

func (s *Store) ListSSHKeys() ([]*SSHKey, error) {
	rows, err := s.db.Query(`SELECT id, name, private_key_enc, public_key, created_at, updated_at FROM ssh_keys ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	out := []*SSHKey{}
	for rows.Next() {
		var k SSHKey
		var enc string
		if err := rows.Scan(&k.ID, &k.Name, &enc, &k.PublicKey, &k.CreatedAt, &k.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		k.PrivateKey = s.dec(enc)
		k.Fingerprint = fingerprint(k.PublicKey)
		out = append(out, &k)
	}
	rows.Close()
	for _, k := range out {
		if err := s.loadKeyUsage(k); err != nil {
			return nil, err
		}
	}
	return out, rows.Err()
}

func (s *Store) loadKeyUsage(k *SSHKey) error {
	rows, err := s.db.Query(`SELECT name FROM servers WHERE key_id = ? ORDER BY name`, k.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	k.UsedBy = []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		k.UsedBy = append(k.UsedBy, n)
	}
	return rows.Err()
}

func (s *Store) GetSSHKey(id int64) (*SSHKey, error) {
	var k SSHKey
	var enc string
	err := s.db.QueryRow(`SELECT id, name, private_key_enc, public_key, created_at, updated_at FROM ssh_keys WHERE id = ?`, id).
		Scan(&k.ID, &k.Name, &enc, &k.PublicKey, &k.CreatedAt, &k.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	k.PrivateKey = s.dec(enc)
	k.Fingerprint = fingerprint(k.PublicKey)
	return &k, s.loadKeyUsage(&k)
}

// SaveSSHKey creates or updates a key. On update an empty PrivateKey keeps the
// stored key (rename only).
func (s *Store) SaveSSHKey(k *SSHKey) error {
	ts := now()
	if k.PrivateKey != "" {
		pub, _, err := PublicKeyOf(k.PrivateKey)
		if err != nil {
			return err
		}
		k.PublicKey = pub
	}
	if k.ID == 0 {
		enc, err := s.enc(k.PrivateKey)
		if err != nil {
			return err
		}
		res, err := s.db.Exec(`INSERT INTO ssh_keys (name, private_key_enc, public_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			k.Name, enc, k.PublicKey, ts, ts)
		if err != nil {
			return err
		}
		k.ID, _ = res.LastInsertId()
		return nil
	}
	res, err := s.db.Exec(`UPDATE ssh_keys SET name = ?, updated_at = ? WHERE id = ?`, k.Name, ts, k.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if k.PrivateKey != "" {
		enc, err := s.enc(k.PrivateKey)
		if err != nil {
			return err
		}
		_, err = s.db.Exec(`UPDATE ssh_keys SET private_key_enc = ?, public_key = ? WHERE id = ?`, enc, k.PublicKey, k.ID)
		return err
	}
	return nil
}

func (s *Store) DeleteSSHKey(id int64) error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM servers WHERE key_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrKeyInUse
	}
	_, err := s.db.Exec(`DELETE FROM ssh_keys WHERE id = ?`, id)
	return err
}
