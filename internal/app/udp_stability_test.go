package app

import (
	"errors"
	"testing"
)

// SPEC 8.2 T69: конфликт bind повторяется с новым портом, остальные ошибки не ретраятся.
func TestWithUDPListenerRetriesOnlyBindConflict(t *testing.T) {
	attempts := 0
	if err := withUDPListener(t, func(port int) error {
		attempts++
		if attempts == 1 {
			return errors.New("listen udp :123: address already in use")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d; want 2", attempts)
	}

	attempts = 0
	boom := errors.New("permission denied")
	if err := withUDPListener(t, func(port int) error {
		attempts++
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("error = %v; want permission denied", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts after non-bind error = %d; want 1", attempts)
	}
}
