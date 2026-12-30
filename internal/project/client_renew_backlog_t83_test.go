package project

import (
	"strings"
	"testing"
)

// SPEC 6.5, 6.10 T83: бэклог фиксирует перевыпуск ключей с сохранением настроек и ограничения текущего peer.
func TestClientRenewBacklog(t *testing.T) {
	backlog := readRepoFile(t, "docs/BACKLOG.md")
	for _, want := range []string{
		"**Перевыпуск клиентского конфига (`--renew`).**",
		"потерянного или регулярно ротируемого доступа",
		"новую ключевую пару",
		"приватный ключ клиента не хранится",
		"AllowedIPs",
		"DNS",
		"endpoint",
		"mimic",
		"PSK",
		"без перезапуска интерфейса",
	} {
		if !strings.Contains(backlog, want) {
			t.Errorf("BACKLOG misses client renewal requirement %q", want)
		}
	}
}
