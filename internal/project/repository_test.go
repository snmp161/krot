package project

import (
	"path/filepath"
	"strings"
	"testing"
)

// SPEC 9.7 T75: отдельный workflow проверяет releases и публикует Pages с минимальными правами.
func TestRepositoryWorkflow(t *testing.T) {
	workflow := readRepoFile(t, ".github/workflows/repositories.yml")
	for _, want := range []string{
		"release:\n    types: [published]",
		"workflow_dispatch:",
		"workflow_call:",
		"cancel-in-progress: false",
		"contents: read",
		"attestations: read",
		"pages: write",
		"id-token: write",
		"name: github-pages",
		"actions/upload-pages-artifact@",
		"actions/deploy-pages@",
		"gh release download",
		"gh attestation verify",
		"--repo snmp161/krot",
		"sha256sum --check --ignore-missing",
		"KROT_REPO_GPG_PRIVATE_KEY",
		"KROT_REPO_GPG_FINGERPRINT",
		"scripts/build-repositories.sh",
		"scripts/repository-live.sh",
		"arch: [amd64, arm64]",
		"select((.draft | not) and (.prerelease | not))",
		"v0.7.4",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("repositories.yml misses %q", want)
		}
	}
	if strings.Contains(workflow, "continue-on-error") {
		t.Error("repository verification errors must stop deployment")
	}
	for _, pair := range [][2]string{
		{"gh attestation verify", "scripts/build-repositories.sh"},
		{"scripts/build-repositories.sh", "actions/upload-pages-artifact@"},
		{"actions/upload-pages-artifact@", "actions/deploy-pages@"},
	} {
		first := strings.Index(workflow, pair[0])
		second := strings.Index(workflow, pair[1])
		if first < 0 || second < 0 || first > second {
			t.Errorf("repositories.yml has incorrect order for %q and %q", pair[0], pair[1])
		}
	}
}

// SPEC 9.7 T75: YAML block scalar сохраняет shell-перенос без дополнительного позиционного аргумента.
func TestRepositoryLiveInvocation(t *testing.T) {
	verify := jobBlock(t, readRepoFile(t, ".github/workflows/repositories.yml"), "verify")
	if !strings.Contains(verify, "run: |\n          scripts/repository-live.sh") {
		t.Error("repository-live.sh must use a block-scalar run command")
	}
	for _, want := range []string{"${{ matrix.image }}", "${{ matrix.arch }}", "${{ needs.build.outputs.previous }}", "${{ needs.build.outputs.latest }}"} {
		if !strings.Contains(verify, want) {
			t.Errorf("repository live invocation misses %q", want)
		}
	}
}

// SPEC 9.2, 9.7 T75: release явно вызывает repositories, потому что GITHUB_TOKEN не создаёт новый event-triggered run.
func TestReleaseInvokesRepositoryWorkflow(t *testing.T) {
	release := readRepoFile(t, ".github/workflows/release.yml")
	block := jobBlock(t, release, "repositories")
	for _, want := range []string{
		"needs: release",
		"uses: ./.github/workflows/repositories.yml",
		"secrets: inherit",
		"contents: read",
		"attestations: read",
		"pages: write",
		"id-token: write",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("release repositories call misses %q", want)
		}
	}
}

// SPEC 9.7 T75: генератор создаёт подписанные APT и DNF/YUM репозитории для обеих архитектур.
func TestRepositoryBuild(t *testing.T) {
	build := readRepoFile(t, "scripts/build-repositories.sh")
	for _, want := range []string{
		"dpkg-scanpackages",
		"apt-ftparchive",
		"gzip -9n",
		"InRelease",
		"Release.gpg",
		"for arch in amd64 arm64",
		"binary-$arch",
		"rpmsign",
		"createrepo_c",
		"repomd.xml.asc",
		"x86_64",
		"aarch64",
		"krot-repo.asc",
		"krot-repo-fingerprint.txt",
		"--pinentry-mode loopback",
		"--passphrase ''",
		"KROT_REPO_GPG_FINGERPRINT",
	} {
		if !strings.Contains(build, want) {
			t.Errorf("build-repositories.sh misses %q", want)
		}
	}

	apt := readRepoFile(t, "packaging/krot.list")
	for _, want := range []string{
		"deb [signed-by=/usr/share/keyrings/krot-repo.gpg] https://snmp161.github.io/krot/apt stable main",
	} {
		if !strings.Contains(apt, want) {
			t.Errorf("krot.list misses %q", want)
		}
	}
	rpm := readRepoFile(t, "packaging/krot.repo")
	for _, want := range []string{
		"baseurl=https://snmp161.github.io/krot/rpm/$basearch",
		"gpgcheck=1",
		"repo_gpgcheck=1",
		"gpgkey=https://snmp161.github.io/krot/krot-repo.asc",
	} {
		if !strings.Contains(rpm, want) {
			t.Errorf("krot.repo misses %q", want)
		}
	}
}

// SPEC 8.4, 9.1, 9.7 T75: package preflight проверяет репозиторный install/upgrade и отклонение повреждений.
func TestRepositoryPreflight(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	for _, want := range []string{"repository-preflight:", "./scripts/repository-preflight.sh"} {
		if !strings.Contains(makefile, want) {
			t.Errorf("Makefile misses %q", want)
		}
	}
	preflight := readRepoFile(t, "scripts/repository-preflight.sh")
	for _, want := range []string{"scripts/build-repositories.sh", "scripts/repository-lifecycle.sh", "gpg"} {
		if !strings.Contains(preflight, want) {
			t.Errorf("repository-preflight.sh misses %q", want)
		}
	}
	lifecycle := readRepoFile(t, "scripts/repository-lifecycle.sh")
	for _, want := range []string{
		"apt-get update",
		"apt-get install",
		"apt-get install -y --only-upgrade",
		"dnf install",
		"dnf upgrade",
		"repo_gpgcheck=1",
		"gpgcheck=1",
		"tampered",
		"unsigned",
	} {
		if !strings.Contains(lifecycle, want) {
			t.Errorf("repository-lifecycle.sh misses %q", want)
		}
	}
}

// SPEC 9.7 T75: все README описывают штатную репозиторную установку и обновление.
func TestRepositoryDocumentation(t *testing.T) {
	readmes, err := filepath.Glob("../../README*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range readmes {
		text := readRepoFile(t, filepath.Base(name))
		for _, want := range []string{
			"https://snmp161.github.io/krot/krot-repo.asc",
			"krot-repo-fingerprint.txt",
			"signed-by=/usr/share/keyrings/krot-repo.gpg",
			"repo_gpgcheck=1",
			"sudo apt update",
			"sudo dnf upgrade krot",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s misses repository instruction %q", name, want)
			}
		}
	}
	guide := readRepoFile(t, "CONTRIBUTING.md")
	for _, want := range []string{"make repository-preflight", "KROT_REPO_GPG_PRIVATE_KEY", "repositories.yml"} {
		if !strings.Contains(guide, want) {
			t.Errorf("CONTRIBUTING.md misses %q", want)
		}
	}
}
