package project

import (
	"strings"
	"testing"
)

// SPEC 4.3, 4.4, 6.14, 10 T72: поведение времени listener задокументировано,
// задача перенесена из backlog в историю.
func TestListenerDurationDocumentationT72(t *testing.T) {
	spec := strings.Join(strings.Fields(readRepoFile(t, "docs/SPEC.md")), " ")
	for _, want := range []string{"--listen-duration", "15 минут", "24 часов", "stderr", "| T72 |"} {
		if !strings.Contains(spec, want) {
			t.Errorf("SPEC misses listener duration %q", want)
		}
	}
	for _, name := range []string{"README.md", "internal/cli/usage.go"} {
		if text := readRepoFile(t, name); !strings.Contains(text, "--listen-duration") {
			t.Errorf("%s misses --listen-duration", name)
		}
	}
	if man := readRepoFile(t, "packaging/krot.1"); !strings.Contains(man, `\-\-listen\-duration`) {
		t.Error("packaging/krot.1 misses roff --listen-duration")
	}
	if backlog := readRepoFile(t, "docs/BACKLOG.md"); strings.Contains(backlog, "**Время работы `--udp-listener`.**") {
		t.Error("completed T72 remains in BACKLOG")
	}
}
