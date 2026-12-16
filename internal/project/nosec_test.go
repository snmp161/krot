package project

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SPEC 9.1 T68: #nosec ограничен обоснованными случаями, G101 устранён,
// G104 остаётся только для безошибочного bytes.Buffer в amnezia.Key.
func TestNosecBudget(t *testing.T) {
	total := 0
	root := filepath.Join("..", "..")
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(data)
		total += strings.Count(text, "#nosec")
		if strings.Contains(text, "#nosec G101") {
			t.Errorf("%s still suppresses G101", path)
		}
		if strings.Contains(text, "#nosec G104") && filepath.ToSlash(path) != "../../internal/amnezia/key.go" {
			t.Errorf("%s still suppresses G104 outside amnezia.Key", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if total > 20 {
		t.Fatalf("found %d #nosec annotations; budget is 20", total)
	}
}
