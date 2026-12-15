#!/usr/bin/env bash
# SPEC 9.1 T36: сборка DEB/RPM для обеих архитектур и representative smoke на amd64.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
mkdir -p "$root/dist"
cleanup_dist() {
    find "$root/dist" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +
}
trap cleanup_dist EXIT

DESCRIPTION="$(cat packaging/description.txt)"
export DESCRIPTION
KEEP_DIST=1 ./scripts/build-release.sh
scripts/package-lint.sh dist
scripts/package-lifecycle.sh

scripts/smoke.sh ubuntu:24.04 dist amd64
scripts/smoke.sh almalinux:9 dist amd64
