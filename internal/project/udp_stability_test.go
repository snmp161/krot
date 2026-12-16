package project

import (
	"strings"
	"testing"
)

// SPEC 8.2 T69: UDP unit-тесты синхронизируются событиями, а не фиксированными Sleep.
func TestUDPTestsAvoidFixedSleeps(t *testing.T) {
	for _, name := range []string{
		"internal/app/udp_test.go",
		"internal/app/udp_t67_test.go",
		"internal/app/localization_test.go",
		"internal/portcheck/listener_test.go",
		"internal/portcheck/checker_test.go",
	} {
		text := readRepoFile(t, name)
		if strings.Contains(text, "time.Sleep(") {
			t.Errorf("%s still relies on fixed time.Sleep for UDP synchronization", name)
		}
	}
}
