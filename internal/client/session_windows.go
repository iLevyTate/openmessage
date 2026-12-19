package client

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Chmod only toggles the read-only flag on Windows. Create the temporary
// file with a protected DACL from the start, before writing credentials.
func createSessionTemp(dir string) (*os.File, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sid := user.User.Sid.String()
	sd, err := windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;;FA;;;" + sid + ")")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	path := filepath.Join(dir, ".session-"+rand.Text()+".json")
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// Windows readers can deny a rename, and an in-flight rename can deny a
// read. Serialize just these short operations within the process and allow
// bounded retries when another process holds the file.
var sessionIOMu sync.Mutex

func retrySessionIO(replacing bool, fn func() error) error {
	for delay := time.Millisecond; ; delay *= 2 {
		sessionIOMu.Lock()
		err := fn()
		sessionIOMu.Unlock()
		// MoveFileEx also reports access denied while the target is open.
		if delay > 32*time.Millisecond || !(errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
			(replacing && errors.Is(err, windows.ERROR_ACCESS_DENIED))) {
			return err
		}
		time.Sleep(delay)
	}
}

func replaceSession(tmp, path string) error {
	return retrySessionIO(true, func() error { return os.Rename(tmp, path) })
}

func readSession(path string) ([]byte, error) {
	var data []byte
	err := retrySessionIO(false, func() error {
		var err error
		data, err = os.ReadFile(path)
		return err
	})
	return data, err
}
