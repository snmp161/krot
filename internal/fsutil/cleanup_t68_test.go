package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// SPEC 5.4, 8.2 T68: ошибки cleanup присоединяются к исходной ошибке записи.
func TestWriteFileAtomicCleanupErrorsJoined(t *testing.T) {
	originalClose, originalRemove := fileClose, removeFile
	defer func() {
		fileClose, removeFile = originalClose, originalRemove
	}()
	writeErr, closeErr, removeErr := errors.New("write failed"), errors.New("close failed"), errors.New("remove failed")
	fileClose = func(f *os.File) error { return closeErr }
	removeFile = func(path string) error { return removeErr }
	testHook = func(step string) error {
		if step == "write" {
			return writeErr
		}
		return nil
	}
	defer func() { testHook = nil }()

	err := WriteFileAtomic(filepath.Join(t.TempDir(), "wg0.conf"), []byte("new\n"))
	for _, want := range []error{writeErr, closeErr, removeErr} {
		if !errors.Is(err, want) {
			t.Errorf("error = %v; want errors.Is for %v", err, want)
		}
	}
}

// SPEC 5.5, 8.2 T68: ошибка закрытия lock присоединяется к ошибке flock.
func TestAcquireLockCleanupErrorJoined(t *testing.T) {
	originalFlock, originalClose := flock, fileClose
	defer func() {
		flock, fileClose = originalFlock, originalClose
	}()
	flock = func(fd int, how int) error { return syscall.EBADF }
	closeErr := errors.New("close failed")
	fileClose = func(f *os.File) error { return closeErr }

	_, err := AcquireLock(filepath.Join(t.TempDir(), "krot.lock"), 0)
	for _, want := range []error{syscall.EBADF, closeErr} {
		if !errors.Is(err, want) {
			t.Errorf("error = %v; want errors.Is for %v", err, want)
		}
	}
}
