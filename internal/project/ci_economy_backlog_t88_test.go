package project

import (
	"strings"
	"testing"
)

// SPEC 9.1–9.3 T88: бэклог фиксирует экономию минут GitHub Actions без ослабления
// обязательных проверок и гарантий релиза.
func TestCIEconomyBacklog(t *testing.T) {
	backlog := readRepoFile(t, "docs/BACKLOG.md")
	for _, want := range []string{
		"**Экономия минут GitHub Actions.**",
		"138 запусков `ci`",
		"`push` и `pull_request`",
		"только для `main`",
		"все 12 обязательных проверок",
		"project-тесты",
		"lintian",
		"`release.yml`",
		"`concurrency`",
		"SPEC 9.1–9.3",
	} {
		if !strings.Contains(backlog, want) {
			t.Errorf("BACKLOG misses CI economy requirement %q", want)
		}
	}
}

// SPEC 10 T88: постановка задачи записана в историю выполненных задач.
func TestCIEconomyBacklogRecorded(t *testing.T) {
	if !strings.Contains(readRepoFile(t, "docs/SPEC.md"), "| T88 | Постановка задачи об экономии минут GitHub Actions") {
		t.Error("SPEC section 10 does not record T88")
	}
}
