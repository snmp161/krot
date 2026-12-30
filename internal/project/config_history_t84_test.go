package project

import (
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..")
}

// SPEC 4.7, 5.6, 6.17–6.19, 10, 11 T84: история конфигов задокументирована во всех README
// и man-страницах, каталог /var/lib/krot указан в FILES, задача перенесена из backlog в
// историю выполненных задач, а бэкапы конфигов больше не вне рамок.
func TestConfigHistoryDocumentationT84(t *testing.T) {
	spec := readRepoFile(t, "docs/SPEC.md")
	if !strings.Contains(spec, "\n| T84 | ") {
		t.Error("SPEC section 10 has no T84 record")
	}
	outOfScope := spec[strings.Index(spec, "\n## 11. Вне рамок"):]
	if strings.Contains(outOfScope, "Бэкапы конфигов") {
		t.Error("config backups are still out of scope in SPEC 11")
	}
	if backlog := readRepoFile(t, "docs/BACKLOG.md"); strings.Contains(backlog, "Версионирование и бэкапы конфигов") {
		t.Error("completed T84 remains in BACKLOG")
	}

	readmes, err := filepath.Glob(filepath.Join(repoRoot(t), "README*.md"))
	if err != nil || len(readmes) != 11 {
		t.Fatalf("README files = %v, %v; want 11", readmes, err)
	}
	for _, path := range readmes {
		name, _ := filepath.Rel(repoRoot(t), path)
		text := readRepoFile(t, name)
		for _, want := range []string{"--history", "--restore", "--prune-history", "--revision", "--at", "--keep", "--before", "/var/lib/krot"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s misses %q", name, want)
			}
		}
	}

	pages, err := filepath.Glob(filepath.Join(repoRoot(t), "packaging", "krot*.1"))
	if err != nil || len(pages) != 11 {
		t.Fatalf("man pages = %v, %v; want 11", pages, err)
	}
	for _, path := range pages {
		name, _ := filepath.Rel(repoRoot(t), path)
		text := readRepoFile(t, name)
		for _, want := range []string{`\-\-history`, `\-\-restore`, `\-\-prune\-history`, `\-\-revision`, `\-\-at`, `\-\-keep`, `\-\-before`} {
			if !strings.Contains(text, want) {
				t.Errorf("%s misses %q", name, want)
			}
		}
		// Заголовки разделов локализованы: FILES — раздел, где описан /run/lock/krot.lock.
		var files string
		for _, section := range strings.Split(text, "\n.SH ") {
			if strings.Contains(section, "\n.I /run/lock/krot.lock\n") {
				files = section
			}
		}
		if files == "" {
			t.Fatalf("%s has no FILES section with /run/lock/krot.lock", name)
		}
		if !strings.Contains(files, "\n.I /var/lib/krot\n") {
			t.Errorf("%s FILES section does not list /var/lib/krot", name)
		}
	}
}
