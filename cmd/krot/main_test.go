package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/cli"
)

// SPEC 4.5, 4.7, 8.2 T67: run настраивает локаль и возвращает код выхода приложения.
func TestRunVersion(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	code, stdout, stderr := captureRun(t, "--version")
	if code != 0 {
		t.Fatalf("run exit = %d; stderr = %q", code, stderr)
	}
	want := fmt.Sprintf("krot %s (commit %s, built %s)\n", version, commit, date)
	if stdout != want || stderr != "" {
		t.Fatalf("stdout = %q, want %q; stderr = %q", stdout, want, stderr)
	}
}

func TestRunHelpLocalized(t *testing.T) {
	t.Setenv("LC_ALL", "ru_RU.UTF-8")
	code, stdout, stderr := captureRun(t, "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("run exit = %d; stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "Использование:") || stdout != cli.Usage() {
		t.Fatal("run did not configure Russian help output")
	}
}

func TestRunUsageError(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	code, stdout, stderr := captureRun(t, "--unknown")
	if code != 2 {
		t.Fatalf("run exit = %d; want 2; stderr = %q", code, stderr)
	}
	if stdout != "" || !strings.Contains(stderr, "Try 'krot --help' for more information.") {
		t.Fatalf("stdout = %q; stderr = %q", stdout, stderr)
	}
}

func captureRun(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return captureOutput(t, func() int { return run(args) })
}

func captureOutput(t *testing.T, runFunc func() int) (code int, stdout, stderr string) {
	t.Helper()
	oldStdout, oldStderr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		t.Fatal(err)
	}
	defer func() {
		os.Stdout, os.Stderr = oldStdout, oldStderr
		_ = outR.Close()
		_ = errR.Close()
	}()
	os.Stdout, os.Stderr = outW, errW

	code = runFunc()
	if err := outW.Close(); err != nil {
		t.Fatal(err)
	}
	if err := errW.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(outR)
	if err != nil {
		t.Fatal(err)
	}
	errOut, err := io.ReadAll(errR)
	if err != nil {
		t.Fatal(err)
	}
	return code, string(out), string(errOut)
}
