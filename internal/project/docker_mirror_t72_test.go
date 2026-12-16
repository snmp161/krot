package project

import (
	"strings"
	"testing"
)

// SPEC 9.1, 9.2 T72: Docker-образы с неизменными именами и digest получаются
// через mirror.gcr.io, чтобы CI не зависел от Docker Hub rate limit.
func TestCIDockerMirrorFallback(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	if !strings.Contains(makefile, "SHELLCHECK_IMAGE ?= koalaman/shellcheck@sha256:") {
		t.Error("ShellCheck image cannot be overridden through the environment")
	}
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	for _, want := range []string{
		"SHELLCHECK_IMAGE: mirror.gcr.io/koalaman/shellcheck@sha256:61862eba1fcf09a484ebcc6feea46f1782532571a34ed51fedf90dd25f925a8d",
		"mirror.gcr.io/koalaman/shellcheck@sha256:61862eba1fcf09a484ebcc6feea46f1782532571a34ed51fedf90dd25f925a8d",
		"mirror.gcr.io/library/ubuntu:24.04",
		"mirror.gcr.io/library/almalinux:9",
		"docker tag",
	} {
		if !strings.Contains(ci, want) {
			t.Errorf("ci.yml misses mirror configuration %q", want)
		}
	}
	release := readRepoFile(t, ".github/workflows/release.yml")
	if !strings.Contains(release, "mirror.gcr.io/library/${{ matrix.image }}") || !strings.Contains(release, "docker tag") {
		t.Error("release smoke matrix does not use mirrored base images")
	}
}
