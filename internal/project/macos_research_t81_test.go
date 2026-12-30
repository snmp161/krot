package project

import (
	"strings"
	"testing"
)

// SPEC 2.1, 2.5, 10 T81: результаты исследования и вердикт сохранены в спецификации.
func TestMacOSResearchSpec(t *testing.T) {
	spec := readRepoFile(t, "docs/SPEC.md")
	for _, want := range []string{
		"### 2.5. Исследование поддержки macOS (T81)",
		"**Вердикт:**",
		"отложен",
		"`darwin/amd64`",
		"`darwin/arm64`",
		"клиентском устройстве с macOS",
		"публичных хостингах",
		"5–10 рабочих дней",
		"не выполнялись",
		"| T81 |",
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("SPEC misses macOS research entry %q", want)
		}
	}
}

// SPEC 2.1, 10 T81: отложенный порт удалён из бэклога вместе с опустевшим разделом.
func TestMacOSPortRemovedFromBacklog(t *testing.T) {
	backlog := readRepoFile(t, "docs/BACKLOG.md")
	for _, unwanted := range []string{
		"**Сборка для macOS.**",
		"## Распространение и обновления",
	} {
		if strings.Contains(backlog, unwanted) {
			t.Errorf("BACKLOG still contains deferred macOS entry %q", unwanted)
		}
	}
}
