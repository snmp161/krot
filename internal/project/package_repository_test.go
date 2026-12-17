package project

import (
	"path/filepath"
	"strings"
	"testing"
)

// SPEC 9.7 T76: DEB/RPM содержат публичный ключ и package-managed конфигурацию репозитория.
func TestPackageRepositoryContents(t *testing.T) {
	pkg := readRepoFile(t, "packaging/nfpm.yaml")
	for _, want := range []string{
		"./packaging/krot-repo.asc",
		"/usr/share/krot/krot-repo.asc",
		"./dist/krot-repo.gpg",
		"/usr/share/keyrings/krot-repo.gpg",
		"/etc/apt/sources.list.d/krot.list",
		"/etc/yum.repos.d/krot.repo",
		"type: config|noreplace",
	} {
		if !strings.Contains(pkg, want) {
			t.Errorf("nfpm.yaml misses packaged repository entry %q", want)
		}
	}
	if got := strings.Count(pkg, "type: config|noreplace"); got != 2 {
		t.Errorf("repository configs must both be config|noreplace, got %d", got)
	}

	publicKey := readRepoFile(t, "packaging/krot-repo.asc")
	if !strings.Contains(publicKey, "-----BEGIN PGP PUBLIC KEY BLOCK-----") {
		t.Error("packaged OpenPGP public key is not ASCII-armored")
	}
	overrides := readRepoFile(t, "packaging/lintian-overrides")
	if !strings.Contains(overrides, "krot: package-installs-apt-sources [etc/apt/sources.list.d/krot.list]") {
		t.Error("intentional APT source needs a path-scoped lintian override")
	}

	localRepo := readRepoFile(t, "packaging/krot-local.repo")
	for _, want := range []string{
		"baseurl=https://snmp161.github.io/krot/rpm/$basearch",
		"gpgcheck=1",
		"repo_gpgcheck=1",
		"gpgkey=file:///usr/share/krot/krot-repo.asc",
	} {
		if !strings.Contains(localRepo, want) {
			t.Errorf("krot-local.repo misses %q", want)
		}
	}

	build := readRepoFile(t, "scripts/build-release.sh")
	for _, want := range []string{"gpg --batch --yes --dearmor", "dist/krot-repo.gpg"} {
		if !strings.Contains(build, want) {
			t.Errorf("build-release.sh misses %q", want)
		}
	}
	repositories := readRepoFile(t, "scripts/build-repositories.sh")
	for _, want := range []string{"KROT_REPO_PUBLIC_KEY_FILE", "--show-keys", "packaging/krot-repo.asc"} {
		if !strings.Contains(repositories, want) {
			t.Errorf("build-repositories.sh misses public-key consistency check %q", want)
		}
	}
}

// SPEC 8.4, 9.7 T76: smoke и lifecycle проверяют package-owned ключи и конфигурацию.
func TestPackageRepositoryLifecycleCoverage(t *testing.T) {
	paths := []string{
		"/usr/share/keyrings/krot-repo.gpg",
		"/etc/apt/sources.list.d/krot.list",
		"/usr/share/krot/krot-repo.asc",
		"/etc/yum.repos.d/krot.repo",
	}
	for _, name := range []string{"scripts/smoke.sh", "scripts/package-lifecycle.sh", "scripts/repository-lifecycle.sh", "scripts/repository-bootstrap-live.sh"} {
		text := readRepoFile(t, name)
		for _, path := range paths {
			if !strings.Contains(text, path) {
				t.Errorf("%s misses repository file check %q", name, path)
			}
		}
	}
	for _, name := range []string{"scripts/repository-lifecycle.sh", "scripts/repository-bootstrap-live.sh"} {
		text := readRepoFile(t, name)
		for _, want := range []string{"dpkg -i", "rpm -i"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not bootstrap from a local initial package with %q", name, want)
			}
		}
		if strings.Contains(text, "rpm --import") {
			t.Errorf("%s still performs a manual RPM key import", name)
		}
	}
	if !strings.Contains(readRepoFile(t, "scripts/repository-bootstrap-live.sh"), "releases/download") {
		t.Error("live bootstrap must download the initial package from GitHub Releases")
	}
	workflow := readRepoFile(t, ".github/workflows/repositories.yml")
	for _, want := range []string{"scripts/repository-bootstrap-live.sh", "${{ needs.build.outputs.latest }}"} {
		if !strings.Contains(workflow, want) {
			t.Errorf("repositories.yml misses live package bootstrap %q", want)
		}
	}
}

// SPEC 9.7 T76: документация начинается с проверенного пакета и не требует ручной настройки ключа/repo.
func TestPackageRepositoryDocumentation(t *testing.T) {
	readmes, err := filepath.Glob("../../README*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range readmes {
		text := readRepoFile(t, filepath.Base(name))
		for _, want := range []string{
			"/usr/share/keyrings/krot-repo.gpg",
			"/etc/apt/sources.list.d/krot.list",
			"/usr/share/krot/krot-repo.asc",
			"/etc/yum.repos.d/krot.repo",
			"gh attestation verify SHA256SUMS --repo snmp161/krot",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s misses package bootstrap detail %q", name, want)
			}
		}
		for _, obsolete := range []string{"sudo rpm --import", "gpg --batch --yes --dearmor --output krot-repo.gpg"} {
			if strings.Contains(text, obsolete) {
				t.Errorf("%s still requires manual repository bootstrap command %q", name, obsolete)
			}
		}
	}
	guide := readRepoFile(t, "CONTRIBUTING.md")
	for _, want := range []string{"packaging/krot-repo.asc", "previous trusted key"} {
		if !strings.Contains(guide, want) {
			t.Errorf("CONTRIBUTING.md misses key rotation rule %q", want)
		}
	}
}

// SPEC 8.4, 9.7 T76: спецификация фиксирует bootstrap, сохранение конфигов и ротацию.
func TestPackageRepositorySpec(t *testing.T) {
	spec := readRepoFile(t, "docs/SPEC.md")
	for _, want := range []string{
		"/usr/share/keyrings/krot-repo.gpg",
		"/etc/apt/sources.list.d/krot.list",
		"/usr/share/krot/krot-repo.asc",
		"/etc/yum.repos.d/krot.repo",
		"config|noreplace",
		"двухфазно",
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("SPEC misses package repository bootstrap rule %q", want)
		}
	}
}
