package gh

import "testing"

func TestParseRepo(t *testing.T) {
	cases := map[string]string{
		"owner/repo":                          "owner/repo",
		"https://github.com/owner/repo":       "owner/repo",
		"https://github.com/owner/repo.git":   "owner/repo",
		"git@github.com:owner/my.repo.git":    "owner/my.repo",
		"ssh://git@github.com/owner/repo.git": "owner/repo",
		"github.com/owner/repo/":              "owner/repo",
	}
	for in, want := range cases {
		r, err := ParseRepo(in)
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if r.FullName() != want {
			t.Errorf("%s: got %s want %s", in, r.FullName(), want)
		}
	}
	for _, bad := range []string{"", "repo", "https://gitlab.com/a/b"} {
		if _, err := ParseRepo(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}

func TestGenerateKey(t *testing.T) {
	priv, pub, err := GenerateKey("test")
	if err != nil {
		t.Fatal(err)
	}
	derived, err := PublicKeyFor(priv)
	if err != nil {
		t.Fatal(err)
	}
	if pub[:len(derived)] != derived {
		t.Fatalf("public key mismatch: %s vs %s", pub, derived)
	}
}
