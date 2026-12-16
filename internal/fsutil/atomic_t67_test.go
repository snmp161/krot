package fsutil

import (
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
