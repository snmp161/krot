package project

import (
	"strings"
	"testing"
)

// SPEC 4.7, 9.1 T71: синхронность переводов запускается локально и в обязательном CI.
func TestTranslationSyncAutomationT71(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	for _, want := range []string{"docs-check:", "docs-hashes:", "go run ./cmd/doccheck"} {
		if !strings.Contains(makefile, want) {
			t.Errorf("Makefile misses %q", want)
		}
	}
	check := makefile[strings.Index(makefile, "check: "):]
	if !strings.Contains(strings.SplitN(check, "\n", 2)[0], "docs-check") {
		t.Error("make check does not include docs-check")
	}
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	if !strings.Contains(ci, "make docs-check") {
		t.Error("CI does not run docs-check")
	}
}

// SPEC 4.7, 10 T71: процесс задокументирован, задача перенесена в историю.
func TestTranslationSyncDocumentationT71(t *testing.T) {
	spec := strings.Join(strings.Fields(readRepoFile(t, "docs/SPEC.md")), " ")
	for _, want := range []string{".github/translations.json", "SHA-256", "Go AST", "usageText", "| T71 |"} {
		if !strings.Contains(spec, want) {
			t.Errorf("SPEC misses translation synchronization %q", want)
		}
	}
	guide := readRepoFile(t, "CONTRIBUTING.md")
	for _, want := range []string{"make docs-check", "make docs-hashes", ".github/translations.json"} {
		if !strings.Contains(guide, want) {
			t.Errorf("CONTRIBUTING.md misses %q", want)
		}
	}
	if backlog := readRepoFile(t, "docs/BACKLOG.md"); strings.Contains(backlog, "**Синхронность переводов README, приложения и man-страниц.**") {
		t.Error("completed T71 remains in BACKLOG")
	}
}
