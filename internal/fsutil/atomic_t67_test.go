package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// SPEC 5.4, 8.2 T67: относительный путь без каталога записывается в текущий каталог.
func TestWriteFileAtomicCurrentDirectory(t *testing.T) {
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldWD); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})

	if err := WriteFileAtomic("wg0.conf", []byte("current\n")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "wg0.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "current\n" {
		t.Fatalf("content = %q", got)
	}
}

// SPEC 5.4, 8.2 T67: ошибка rename возвращается, временный файл удаляется.
func TestWriteFileAtomicRenameFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wg0.conf")
	testHook = func(step string) error {
		if step == "rename" {
			return os.Mkdir(path, 0o700)
		}
		return nil
	}
	defer func() { testHook = nil }()

	if err := WriteFileAtomic(path, []byte("new\n")); err == nil {
		t.Fatal("WriteFileAtomic succeeded when rename target is a directory")
	}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		t.Fatalf("rename target was replaced: mode %v, err %v", st.Mode(), err)
	}
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "wg0.conf" {
		t.Fatalf("temporary files left behind: %v", names)
	}
}

// SPEC 5.4, 8.2 T67: ошибка chmod возвращается, исходный файл не создаётся.
func TestWriteFileAtomicChmodError(t *testing.T) {
	original := fileChmod
	defer func() { fileChmod = original }()
	boom := errors.New("chmod failed")
	fileChmod = func(f *os.File, mode os.FileMode) error { return boom }
	dir := t.TempDir()
	path := filepath.Join(dir, "wg0.conf")

	if err := WriteFileAtomic(path, []byte("new\n")); !errors.Is(err, boom) {
		t.Fatalf("error = %v; want injected chmod failure", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("target exists after chmod failure: %v", err)
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Fatalf("temporary files left behind: %v", names)
	}
}

// SPEC 5.4, 8.2 T67: ошибка записи сохраняет исходный файл и удаляет временный.
func TestWriteFileAtomicWriteError(t *testing.T) {
	original := fileWrite
	defer func() { fileWrite = original }()
	boom := errors.New("write failed")
	fileWrite = func(f *os.File, data []byte) (int, error) { return 0, boom }
	dir := t.TempDir()
	path := filepath.Join(dir, "wg0.conf")
	if err := os.WriteFile(path, []byte("original\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := WriteFileAtomic(path, []byte("new\n")); !errors.Is(err, boom) {
		t.Fatalf("error = %v; want injected write failure", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original\n" {
		t.Fatalf("original changed to %q", got)
	}
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "wg0.conf" {
		t.Fatalf("temporary files left behind: %v", names)
	}
}
