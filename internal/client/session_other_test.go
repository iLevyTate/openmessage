//go:build !windows

package client

import (
	"os"
	"testing"
)

func assertSessionPermissions(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat session: %v", err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("session permissions = %04o, want 0600", got)
	}
}
