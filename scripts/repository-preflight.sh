#!/usr/bin/env bash
# SPEC 8.4, 9.7 T75/T76: local signed repository, package bootstrap and lifecycle verification.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
host_arch="$(go env GOHOSTARCH)"
case "$host_arch" in
    amd64) rpm_arch=x86_64 ;;
    arm64) rpm_arch=aarch64 ;;
    *) echo "unsupported host architecture: $host_arch" >&2; exit 1 ;;
esac
cleanup() {
    rm -rf "$work"
}
trap cleanup EXIT

cp -a "$root" "$work/source"
export GNUPGHOME="$work/keyring"
mkdir -m 0700 "$GNUPGHOME"
gpg --batch --quiet --pinentry-mode loopback --passphrase '' \
    --quick-generate-key 'krot repository preflight (RSA-2048 signing key)' rsa2048 cert 1d
primary="$(gpg --batch --with-colons --list-keys | awk -F: '$1 == "fpr" { print $10; exit }')"
gpg --batch --quiet --pinentry-mode loopback --passphrase '' \
    --quick-add-key "$primary" rsa2048 sign 1d
fingerprint="$(gpg --batch --with-colons --list-keys "$primary" | awk -F: '
    $1 == "sub" { subkey = 1; next }
    subkey && $1 == "fpr" { print $10; exit }
')"
gpg --batch --armor --export "$primary" > "$work/krot-repo.asc"
private_key="$(gpg --batch --armor --export-secret-subkeys "$fingerprint!")"
cp "$work/krot-repo.asc" "$work/source/packaging/krot-repo.asc"

for version in 0.0.1 0.0.2; do
    rm -rf "$work/source/dist"
    (
        cd "$work/source"
        ARCHES="amd64 arm64" KEEP_DIST=1 VERSION="$version" DISPLAY_VERSION="v$version" \
            COMMIT=none ./scripts/build-release.sh
    )
    dir="$work/releases/v$version"
    mkdir -p "$dir"
    cp "$work/source/dist/SHA256SUMS" \
        "$work/source/dist/krot_${version}_amd64.deb" \
        "$work/source/dist/krot_${version}_arm64.deb" \
        "$work/source/dist/krot-${version}-1.x86_64.rpm" \
        "$work/source/dist/krot-${version}-1.aarch64.rpm" "$dir/"
done

docker run --rm --platform "linux/$host_arch" \
    -e KROT_REPO_GPG_PRIVATE_KEY="$private_key" \
    -e KROT_REPO_GPG_FINGERPRINT="$fingerprint" \
    -e KROT_REPO_PUBLIC_KEY_FILE=/work/krot-repo.asc \
    -e RPM_ARCH="$rpm_arch" \
    -e HOST_UID="$(id -u)" -e HOST_GID="$(id -g)" \
    -v "$root:/repo:ro" -v "$work:/work" ubuntu:24.04 sh -euc '
        trap "chown -R \"$HOST_UID:$HOST_GID\" /work" EXIT
        export DEBIAN_FRONTEND=noninteractive
        apt-get update -qq
        apt-get install -y -qq --no-install-recommends \
            apt-utils dpkg-dev createrepo-c rpm gnupg >/dev/null
        /repo/scripts/build-repositories.sh /work/releases /work/site

        cp -a /work/site /work/unsigned
        rpm --delsign /work/unsigned/rpm/"$RPM_ARCH"/Packages/*.rpm
        rm -rf /work/unsigned/rpm/"$RPM_ARCH"/repodata
        createrepo_c --quiet /work/unsigned/rpm/"$RPM_ARCH"
        export GNUPGHOME=/work/signing
        mkdir -m 0700 "$GNUPGHOME"
        printf "%s\n" "$KROT_REPO_GPG_PRIVATE_KEY" | gpg --batch --quiet --import
        gpg --batch --yes --pinentry-mode loopback --passphrase "" \
            --local-user "$KROT_REPO_GPG_FINGERPRINT!" --armor --detach-sign \
            --output /work/unsigned/rpm/"$RPM_ARCH"/repodata/repomd.xml.asc \
            /work/unsigned/rpm/"$RPM_ARCH"/repodata/repomd.xml
    '
unset GNUPGHOME

cp -a "$work/site" "$work/tampered"
printf '\n' >> "$work/tampered/apt/dists/stable/InRelease"
printf '\n' >> "$work/tampered/apt/dists/stable/Release"
scripts/repository-lifecycle.sh "$work" 0.0.1 0.0.2

echo "repository preflight OK"
