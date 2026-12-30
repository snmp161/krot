package project

import (
	"strings"
	"testing"
)

// SPEC 9.2 T84: curated запись v0.11.0 описывает AmneziaWG OpenWrt, совместимость и обновление.
func TestReleaseNotes0110(t *testing.T) {
	changelog := readRepoFile(t, "CHANGELOG.md")
	if !strings.Contains(changelog, "\n0.11.0\n") {
		t.Fatal("CHANGELOG.md must retain the 0.11.0 entry")
	}
	for _, want := range []string{
		"2026-12-30", "2134bd0", "62d5f66", "--openwrt", "AmneziaWG 1.x, 2.0, and 3.1",
		"compat", "mimic", "amneziawg-tools", "kmod-amneziawg", "amneziawg-go",
		"MikroTik and VyOS", "No migration is required", "JSON schema", "v0.11.0 DEB/RPM",
	} {
		if !strings.Contains(changelog, want) {
			t.Errorf("0.11.0 release notes miss %q", want)
		}
	}
}
