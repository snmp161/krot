package project

import (
	"strings"
	"testing"
)

// SPEC 9.1, 9.2, 9.5 T64: локальная сборка очищает содержимое dist/, но сохраняет каталог.
func TestDistCleanupPolicy(t *testing.T) {
	build := readRepoFile(t, "scripts/build-release.sh")
	for _, want := range []string{
		`keep_dist="${KEEP_DIST:-0}"`,
		"KEEP_DIST must be 0 or 1",
		"trap cleanup_dist EXIT",
		`mkdir -p "$root/dist"`,
		`find "$root/dist" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +`,
	} {
		if !strings.Contains(build, want) {
			t.Errorf("build-release.sh misses dist cleanup requirement %q", want)
		}
	}
	if strings.Contains(build, "rm -rf dist\n") {
		t.Error("build-release.sh removes the dist directory instead of only its contents")
	}

	preflight := readRepoFile(t, "scripts/package-preflight.sh")
	for _, want := range []string{
		"trap cleanup_dist EXIT",
		`find "$root/dist" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +`,
	} {
		if !strings.Contains(preflight, want) {
			t.Errorf("package-preflight.sh misses dist cleanup requirement %q", want)
		}
	}
}

// SPEC 9.5 T64: обе независимые сборки сохраняют артефакты до побайтового сравнения.
func TestReproducibleCheckKeepsBothBuilds(t *testing.T) {
	check := readRepoFile(t, "scripts/reproducible-check.sh")
	for _, want := range []string{
		"TZ=UTC KEEP_DIST=1",
		"TZ=Pacific/Honolulu KEEP_DIST=1",
	} {
		if !strings.Contains(check, want) {
			t.Errorf("reproducible-check.sh does not retain both builds: missing %q", want)
		}
	}
}

// SPEC 9.1, 9.2, 9.5 T64: потребители артефактов явно отключают очистку после сборки.
func TestDistConsumersExplicitlyKeepArtifacts(t *testing.T) {
	for _, name := range []string{
		".github/workflows/ci.yml",
		".github/workflows/release.yml",
		"scripts/reproducible-check.sh",
		"scripts/package-lifecycle.sh",
		"scripts/package-preflight.sh",
	} {
		if text := readRepoFile(t, name); !strings.Contains(text, "KEEP_DIST=1") {
			t.Errorf("%s consumes build artifacts without KEEP_DIST=1", name)
		}
	}
}

// SPEC 9.5 T64: временный характер dist/ и способ сохранить файлы описаны maintainerам.
func TestDistCleanupDocumentation(t *testing.T) {
	contributing := strings.Join(strings.Fields(readRepoFile(t, "CONTRIBUTING.md")), " ")
	for _, want := range []string{
		"leave `dist/` empty",
		"including after failures",
		"KEEP_DIST=1 ./scripts/build-release.sh",
	} {
		if !strings.Contains(contributing, want) {
			t.Errorf("CONTRIBUTING.md misses dist cleanup documentation %q", want)
		}
	}
}
