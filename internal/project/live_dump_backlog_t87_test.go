package project

import (
	"strings"
	"testing"
)

// SPEC 5.6, 6.4, 6.20, 7.5 T87: бэклог фиксирует защиту от зависания чтения дампа
// AmneziaWG при длинных I1–I5 и неблокирующее наблюдение в --up/--down.
func TestLiveDumpHangBacklog(t *testing.T) {
	backlog := readRepoFile(t, "docs/BACKLOG.md")
	for _, want := range []string{
		"**Защита от зависания `awg show` при длинных `I1`–`I5` в серверном конфиге.**",
		"amneziawg-linux-kernel-module#228",
		"164 МБ/с",
		"3570–3600 символов",
		"`HeaderProtectionKey`",
		"amneziawg-go не затронут",
		"принимает как есть",
		"`--doctor`",
		"`unknown`",
		"`--up`/`--down`",
		"сверх V-06",
		"amneziawg-tools#69",
	} {
		if !strings.Contains(backlog, want) {
			t.Errorf("BACKLOG misses live dump hang requirement %q", want)
		}
	}
}

// SPEC 10 T87: постановка задачи записана в историю выполненных задач.
func TestLiveDumpHangBacklogRecorded(t *testing.T) {
	if !strings.Contains(readRepoFile(t, "docs/SPEC.md"), "| T87 | Постановка задачи о защите от зависания") {
		t.Error("SPEC section 10 does not record T87")
	}
}
