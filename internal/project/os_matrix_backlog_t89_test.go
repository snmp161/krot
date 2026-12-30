package project

import (
	"strings"
	"testing"
)

// SPEC 2.1, 2.2, 8.4, 9.2 T89: бэклог фиксирует расширение матрицы ОС и ядер только для
// тестов, зависящих от ОС, и проверку модулей ядра на штатных ядрах. Диапазон версий не
// привязан к выходу WireGuard в Linux 5.6: учитываются out-of-tree модуль и amneziawg-go.
func TestOSMatrixBacklog(t *testing.T) {
	backlog := readRepoFile(t, "docs/BACKLOG.md")
	for _, want := range []string{
		"**Расширение матрицы ОС и ядер для тестов.**",
		"Linux 5.6, март 2020",
		"`wireguard-linux-compat`",
		"не зависящий от ядра",
		"за последние 10 лет",
		"16.04–26.04, Debian 9–13, RHEL 7–10",
		"Rocky Linux",
		"контейнеры UBI",
		"CentOS 7",
		"тесты, зависящие от ОС",
		"установка пакета",
		"запуск бинаря",
		"KVM",
		"от 3.10 (RHEL 7)",
		"7.0 (Ubuntu 26.04)",
		"DKMS",
		"amneziawg-go на всех",
		"`release.yml`",
		"SPEC 2.1, 2.2",
	} {
		if !strings.Contains(backlog, want) {
			t.Errorf("BACKLOG misses OS matrix requirement %q", want)
		}
	}
	if strings.Contains(backlog, "Ubuntu LTS с 18.04") {
		t.Error("BACKLOG still ties the OS range to the mainline WireGuard release")
	}
}

// SPEC 10 T89: постановка задачи записана в историю выполненных задач.
func TestOSMatrixBacklogRecorded(t *testing.T) {
	spec := readRepoFile(t, "docs/SPEC.md")
	for _, want := range []string{
		"| T89 | Постановка задачи о расширении матрицы ОС и ядер",
		"без привязки к выходу WireGuard в Linux 5.6",
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("SPEC section 10 T89 misses %q", want)
		}
	}
}
