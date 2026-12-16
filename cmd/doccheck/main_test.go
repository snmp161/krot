package main

import (
	"bytes"
	"testing"
)

// SPEC 4.7 T71: CLI докладывает успешную проверку и ошибку использования.
func TestRun(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-root", "../.."}, &stdout, &stderr); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, &stderr)
	}
	if code := run([]string{"-unknown"}, &stdout, &stderr); code != 2 {
		t.Fatalf("invalid flag code = %d, want 2", code)
	}
}
