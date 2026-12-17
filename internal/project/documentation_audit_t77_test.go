package project

import (
	"path/filepath"
	"strings"
	"testing"
)

// SPEC 4.7 T77: каждый README включает актуальные предпосылки, проверки и repository workflow.
func TestDocumentationAuditReadme(t *testing.T) {
	readmes, err := filepath.Glob("../../README*.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(readmes) == 0 {
		t.Fatal("no README translations found")
	}
	for _, name := range readmes {
		text := readRepoFile(t, filepath.Base(name))
		for _, want := range []string{
			"GnuPG",
			"make docs-check",
			"make docs-hashes",
			"make repository-preflight",
			"make analysis",
			"make mutation-diff",
			"make mutation-all",
			"repositories.yml",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s misses documentation audit entry %q", name, want)
			}
		}
	}
}

// SPEC 4.7 T77: каждая man-страница документирует package-owned файлы APT/DNF и политику конфигов.
func TestDocumentationAuditManPages(t *testing.T) {
	pages, err := filepath.Glob("../../packaging/krot*.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) == 0 {
		t.Fatal("no manual pages found")
	}
	for _, name := range pages {
		text := readRepoFile(t, filepath.Join("packaging", filepath.Base(name)))
		for _, want := range []string{
			"/etc/apt/sources.list.d/krot.list",
			"/usr/share/keyrings/krot-repo.gpg",
			"/etc/yum.repos.d/krot.repo",
			"/usr/share/krot/krot-repo.asc",
			"config|noreplace",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s misses repository file documentation %q", name, want)
			}
		}
	}
}

// SPEC 4.7 T77: спецификация фиксирует область документационного аудита.
func TestDocumentationAuditSpec(t *testing.T) {
	spec := readRepoFile(t, "docs/SPEC.md")
	for _, want := range []string{"GnuPG", "make repository-preflight", "make mutation-all", "repositories.yml", "config|noreplace"} {
		if !strings.Contains(spec, want) {
			t.Errorf("SPEC misses documentation audit requirement %q", want)
		}
	}
}
