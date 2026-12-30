package project

import (
	"strings"
	"testing"
)

// SPEC 6.5, 6.10 T83: бэклог фиксирует перевыпуск ключей и изменение настроек без перезапуска интерфейса и обрывов.
func TestClientRenewBacklog(t *testing.T) {
	backlog := readRepoFile(t, "docs/BACKLOG.md")
	for _, want := range []string{
		"**Перевыпуск и изменение клиентского конфига (`--renew`, `--replace`).**",
		"потерянного или регулярно ротируемого доступа",
		"новую ключевую пару",
		"приватный ключ клиента не хранится",
		"изменения настроек существующего клиента",
		"AllowedIPs",
		"DNS",
		"endpoint",
		"mimic",
		"PSK",
		"без перезапуска интерфейса и обрывов",
	} {
		if !strings.Contains(backlog, want) {
			t.Errorf("BACKLOG misses client renewal requirement %q", want)
		}
	}
}
