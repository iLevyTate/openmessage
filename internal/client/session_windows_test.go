package client

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func assertSessionPermissions(t *testing.T, path string) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.Equals(user.User.Sid) {
		t.Fatalf("session must be owned by the current user: %v", err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatalf("session must block inherited permissions: %v", err)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount != 1 {
		t.Fatalf("session must have exactly one access rule: %v", err)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(acl, 0, &ace); err != nil {
		t.Fatal(err)
	}
	const rw = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags != 0 ||
		ace.Mask&rw != rw || !(*windows.SID)(unsafe.Pointer(&ace.SidStart)).Equals(owner) {
		t.Fatal("only the owner should be granted session file access")
	}
}

func TestSessionRetrySharingOnly(t *testing.T) {
	attempts := 0
	if err := retrySessionIO(false, func() error {
		attempts++
		if attempts == 1 {
			return windows.ERROR_SHARING_VIOLATION
		}
		return nil
	}); err != nil || attempts != 2 {
		t.Fatalf("retry after transient conflict: attempts=%d, error=%v", attempts, err)
	}
	attempts = 0
	err := retrySessionIO(false, func() error {
		attempts++
		return windows.ERROR_ACCESS_DENIED
	})
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) || attempts != 1 {
		t.Fatalf("denied read: attempts=%d, error=%v", attempts, err)
	}
}

func TestSaveSessionBlockedReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.json")
	if err := SaveSession(path, &SessionData{AuthDataJSON: []byte("1")}); err != nil {
		t.Fatal(err)
	}
	// Hold a reader that denies delete sharing beyond the retry window.
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	err = SaveSession(path, &SessionData{AuthDataJSON: []byte("2")})
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("expected blocked replacement, got %v", err)
	}
	got, err := LoadSession(path)
	if err != nil || string(got.AuthDataJSON) != "1" {
		t.Fatalf("failed replacement must preserve previous session: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("failed replacement left temporary files: %v", err)
	}
	assertSessionPermissions(t, path)
}
