package fsutil

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// SPEC 5.5, 8.2 T67: flock повторяется после EINTR.
func TestAcquireLockRetriesEINTR(t *testing.T) {
	original := flock
	defer func() { flock = original }()
	calls := 0
	flock = func(fd int, how int) error {
		calls++
		if calls == 1 {
			return syscall.EINTR
		}
		return syscall.Flock(fd, how)
	}

	lock, err := AcquireLock(filepath.Join(t.TempDir(), "krot.lock"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("flock calls = %d; want 2", calls)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
}

// SPEC 5.5, 8.2 T67: ошибка flock, отличная от EINTR/EWOULDBLOCK, возвращается сразу.
func TestAcquireLockUnexpectedError(t *testing.T) {
	original := flock
	defer func() { flock = original }()
	flock = func(fd int, how int) error { return syscall.EBADF }

	lock, err := AcquireLock(filepath.Join(t.TempDir(), "krot.lock"), time.Second)
	if !errors.Is(err, syscall.EBADF) {
		t.Fatalf("AcquireLock error = %v; want EBADF", err)
	}
	if lock != nil {
		t.Fatal("AcquireLock returned a lock after EBADF")
	}
}
