package gh

import (
	"context"
	"os"
	"strings"
	"testing"
)

// Unauthorized key must fail at auth, not with a parse error.
func TestTestSSHRejectsUnknownKey(t *testing.T) {
	if os.Getenv("GH_LIVE") == "" {
		t.Skip("set GH_LIVE=1 to run against github.com")
	}
	priv, _, _ := GenerateKey("t")
	_, err := TestSSH(context.Background(), priv)
	if err == nil || !strings.Contains(err.Error(), "ssh auth failed") {
		t.Fatalf("unexpected: %v", err)
	}
}
