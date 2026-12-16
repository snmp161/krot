package main

import (
	"os"
	"testing"
)

// SPEC 4.5, 8.2 T67: main передаёт код run в exit без завершения тестового процесса.
func TestMainExitCode(t *testing.T) {
	originalExit, originalArgs := exit, os.Args
	defer func() {
		exit = originalExit
		os.Args = originalArgs
	}()
	t.Setenv("LC_ALL", "C")
	os.Args = []string{"krot", "--version"}
	got := -1
	exit = func(code int) { got = code }

	_, stdout, stderr := captureOutput(t, func() int {
		main()
		return 0
	})
	if got != 0 {
		t.Fatalf("exit code = %d; want 0; stderr = %q", got, stderr)
	}
	if stdout == "" || stderr != "" {
		t.Fatalf("stdout = %q; stderr = %q", stdout, stderr)
	}
}
