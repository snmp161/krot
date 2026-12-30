package project

import (
	"strings"
	"testing"
)

// SPEC 5.6, 10 T86: бэклог фиксирует фоновое обнаружение внешних изменений с сохранением
// существующей истории и без вмешательства в работу интерфейсов.
func TestDaemonBackupBacklog(t *testing.T) {
	backlog := strings.Join(strings.Fields(readRepoFile(t, "docs/BACKLOG.md")), " ")
	for _, want := range []string{
		"**Демон фонового резервного копирования конфигов и живого состояния.**",
		"netlink",
		"inotify",
		"настраиваемой периодической полной сверкой",
		"`/etc/wireguard`",
		"`/etc/amnezia/amneziawg`",
		"`external`",
		"`/run/lock/krot.lock`",
		"`pending.json`",
		"без перезапуска интерфейсов",
		"systemd",
		"remove/purge",
	} {
		if !strings.Contains(backlog, want) {
			t.Errorf("BACKLOG misses daemon backup requirement %q", want)
		}
	}
}

// SPEC 10 T86: бэклог фиксирует сбор рядов RX/TX, выбор хранилища и API для запросов из krot.
func TestDaemonTrafficStatsBacklog(t *testing.T) {
	backlog := strings.Join(strings.Fields(readRepoFile(t, "docs/BACKLOG.md")), " ")
	for _, want := range []string{
		"**Сбор и долговременное хранение статистики трафика в демоне.**",
		"`wg|awg show <if> dump`",
		"RX/TX",
		"`krot:id`",
		"уменьшения или переполнения",
		"RRD",
		"LSM",
		"downsampling",
		"retention",
		"Unix socket",
		"`--json`",
		"новая Go-зависимость",
	} {
		if !strings.Contains(backlog, want) {
			t.Errorf("BACKLOG misses daemon traffic statistics requirement %q", want)
		}
	}
}
