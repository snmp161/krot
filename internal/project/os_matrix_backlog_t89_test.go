package project

import (
	"strings"
	"testing"
)

// SPEC 2.1, 8.4, 9.2 T89: бэклог фиксирует расширение матрицы ОС и ядер только для
// тестов, зависящих от ОС, и проверку модулей ядра на штатных ядрах.
func TestOSMatrixBacklog(t *testing.T) {
	backlog := readRepoFile(t, "docs/BACKLOG.md")
	for _, want := range []string{
		"**Расширение матрицы ОС и ядер для тестов.**",
		"за последние 10 лет",
		"Rocky Linux",
		"контейнерах UBI",
		"Ubuntu LTS с 18.04, Debian с 9",
		"тесты, зависящие от ОС",
		"установка пакета",
		"запуск бинаря",
		"KVM",
		"DKMS",
		"`release.yml`",
		"SPEC 2.1",
	} {
		if !strings.Contains(backlog, want) {
			t.Errorf("BACKLOG misses OS matrix requirement %q", want)
		}
	}
}

// SPEC 10 T89: постановка задачи записана в историю выполненных задач.
func TestOSMatrixBacklogRecorded(t *testing.T) {
	if !strings.Contains(readRepoFile(t, "docs/SPEC.md"), "| T89 | Постановка задачи о расширении матрицы ОС и ядер") {
		t.Error("SPEC section 10 does not record T89")
	}
}
