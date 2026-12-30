package project

import (
	"strings"
	"testing"
)

// SPEC 9.2 T85: curated запись v0.12.0 описывает историю конфигов, восстановление,
// живое применение, совместимость и обновление; bug report указывает текущую версию.
func TestReleaseNotes0120(t *testing.T) {
	changelog := readRepoFile(t, "CHANGELOG.md")
	if !strings.HasPrefix(strings.TrimLeft(changelog, "\n"), "0.12.0\n") {
		t.Fatalf("CHANGELOG.md must start with the 0.12.0 entry:\n%.200s", changelog)
	}
	for _, want := range []string{
		"2026-12-30", "a8267f2", "d32d9eb", "/var/lib/krot", "revision", "journal",
		"external", "interrupted", "--history", "--restore", "--prune-history",
		"--revision", "--at", "--keep", "--before", "--yes", "[Interface]", "show dump",
		"exit code 0 instead of 1", "exit code 5", "--doctor", "history dir",
		"client private keys", "No migration is required", "v0.12.0 DEB/RPM",
	} {
		if !strings.Contains(changelog, want) {
			t.Errorf("0.12.0 release notes miss %q", want)
		}
	}
	if !strings.Contains(readRepoFile(t, ".github/ISSUE_TEMPLATE/bug.yml"), "krot v0.12.0 (") {
		t.Error("bug report template does not show the current version")
	}
}

// SPEC 10 T85: выпуск v0.12.0 записан в историю выполненных задач.
func TestRelease0120Recorded(t *testing.T) {
	spec := readRepoFile(t, "docs/SPEC.md")
	if !strings.Contains(spec, "| T85 | Подготовка и выпуск `v0.12.0` с T84;") {
		t.Error("SPEC section 10 does not record the v0.12.0 release")
	}
}
