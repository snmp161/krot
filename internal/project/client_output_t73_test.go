package project

import (
	"strings"
	"testing"
)

// SPEC 6.5, 10 T73: подавление стандартного конфига и порядок представлений
// задокументированы, задача перенесена из backlog в историю.
func TestClientOutputDocumentationT73(t *testing.T) {
	spec := readRepoFile(t, "docs/SPEC.md")
	for _, want := range []string{"--amnezia-key", "--qr", "--keenetic", "| T73 |"} {
		if !strings.Contains(spec, want) {
			t.Errorf("SPEC misses client output requirement %q", want)
		}
	}
	for _, phrase := range []string{"не печатается", "AmneziaVPN key", "QR-код", "KeeneticOS"} {
		if !strings.Contains(spec, phrase) {
			t.Errorf("SPEC misses output policy phrase %q", phrase)
		}
	}
	if backlog := readRepoFile(t, "docs/BACKLOG.md"); strings.Contains(backlog, "**Вывод только выбранного представления клиентского конфига.**") {
		t.Error("completed T73 remains in BACKLOG")
	}
	for _, name := range []string{"README.md", "packaging/krot.1", "internal/cli/usage.go"} {
		if text := readRepoFile(t, name); !strings.Contains(text, "plain-text config") {
			t.Errorf("%s does not describe plain-text config suppression", name)
		}
	}
}
