#!/usr/bin/env bash
# SPEC 9.7 T75: build signed cumulative APT and DNF/YUM repositories.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"

if [ "$#" -ne 2 ]; then
    echo "usage: $0 RELEASE_DIR OUTPUT_DIR" >&2
    exit 2
fi
releases="$1"
output="$2"
expected="${KROT_REPO_GPG_FINGERPRINT:-}"
private_key="${KROT_REPO_GPG_PRIVATE_KEY:-}"
public_key="${KROT_REPO_PUBLIC_KEY_FILE:-$root/packaging/krot-repo.asc}"

if [ ! -d "$releases" ]; then
    echo "release directory does not exist: $releases" >&2
    exit 1
fi
if [ -e "$output" ]; then
    echo "output path already exists: $output" >&2
    exit 1
fi
if [[ ! "$expected" =~ ^[0-9A-F]{40}$ ]]; then
    echo "KROT_REPO_GPG_FINGERPRINT must contain a full uppercase OpenPGP fingerprint" >&2
    exit 1
fi
if [ -z "$private_key" ]; then
    echo "KROT_REPO_GPG_PRIVATE_KEY is empty" >&2
    exit 1
fi
if [ ! -s "$public_key" ]; then
    echo "repository public key is missing or empty: $public_key" >&2
    exit 1
fi
for tool in gpg dpkg-scanpackages apt-ftparchive createrepo_c rpmsign sha256sum gzip; do
    if ! command -v "$tool" >/dev/null 2>&1; then
        echo "required repository tool is missing: $tool" >&2
        exit 1
    fi
done

work="$(mktemp -d)"
cleanup() {
    rm -rf "$work"
}
trap cleanup EXIT
export GNUPGHOME="$work/gnupg"
mkdir -m 0700 "$GNUPGHOME"
printf '%s\n' "$private_key" | gpg --batch --quiet --import
key_listing="$(gpg --batch --with-colons --list-secret-keys "$expected" 2>/dev/null || true)"
if ! awk -F: -v expected="$expected" '
    $1 == "ssb" { signing = ($12 ~ /s/) }
    $1 == "fpr" && $10 == expected { found = signing }
    END { exit !found }
' <<< "$key_listing"; then
    echo "the imported secret key does not contain the expected signing subkey" >&2
    exit 1
fi

mkdir -p "$output/apt/pool/main" "$output/rpm/x86_64/Packages" "$output/rpm/aarch64/Packages"
shopt -s nullglob
release_dirs=("$releases"/v*)
if [ "${#release_dirs[@]}" -eq 0 ]; then
    echo "no release directories found in $releases" >&2
    exit 1
fi
semver='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
for release_dir in "${release_dirs[@]}"; do
    [ -d "$release_dir" ] || continue
    tag="${release_dir##*/}"
    if [[ ! "$tag" =~ $semver ]]; then
        echo "release directory is not a stable strict SemVer tag: $tag" >&2
        exit 1
    fi
    version="${tag#v}"
    files=(
        SHA256SUMS
        "krot_${version}_amd64.deb"
        "krot_${version}_arm64.deb"
        "krot-${version}-1.x86_64.rpm"
        "krot-${version}-1.aarch64.rpm"
    )
    for file in "${files[@]}"; do
        if [ ! -s "$release_dir/$file" ]; then
            echo "required release asset is missing or empty: $tag/$file" >&2
            exit 1
        fi
    done
    (
        cd "$release_dir"
        sha256sum --check --ignore-missing SHA256SUMS
    )
    cp -- "$release_dir/krot_${version}_amd64.deb" "$release_dir/krot_${version}_arm64.deb" \
        "$output/apt/pool/main/"
    cp -- "$release_dir/krot-${version}-1.x86_64.rpm" "$output/rpm/x86_64/Packages/"
    cp -- "$release_dir/krot-${version}-1.aarch64.rpm" "$output/rpm/aarch64/Packages/"
done

for arch in amd64 arm64; do
    component="$output/apt/dists/stable/main/binary-$arch"
    mkdir -p "$component"
    (
        cd "$output/apt"
        dpkg-scanpackages --multiversion --arch "$arch" pool/main /dev/null \
            > "dists/stable/main/binary-$arch/Packages"
    )
    gzip -9n --stdout "$component/Packages" > "$component/Packages.gz"
done
(
    cd "$output/apt"
    apt-ftparchive \
        -o "APT::FTPArchive::Release::Origin=krot" \
        -o "APT::FTPArchive::Release::Label=krot" \
        -o "APT::FTPArchive::Release::Suite=stable" \
        -o "APT::FTPArchive::Release::Codename=stable" \
        -o "APT::FTPArchive::Release::Architectures=amd64 arm64" \
        -o "APT::FTPArchive::Release::Components=main" \
        -o "APT::FTPArchive::Release::Description=krot package repository" \
        release dists/stable > dists/stable/Release
)
gpg --batch --yes --pinentry-mode loopback --passphrase '' --local-user "$expected!" \
    --clearsign --output "$output/apt/dists/stable/InRelease" "$output/apt/dists/stable/Release"
gpg --batch --yes --pinentry-mode loopback --passphrase '' --local-user "$expected!" \
    --detach-sign --output "$output/apt/dists/stable/Release.gpg" "$output/apt/dists/stable/Release"

for arch in x86_64 aarch64; do
    for package in "$output/rpm/$arch/Packages/"*.rpm; do
        rpmsign --addsign --key-id="$expected" --digest-algo=sha256 \
            --define "__gpg $(command -v gpg)" \
            --define "_gpg_sign_cmd_extra_args --batch --pinentry-mode loopback --passphrase=''" \
            "$package"
    done
    createrepo_c --quiet "$output/rpm/$arch"
    gpg --batch --yes --pinentry-mode loopback --passphrase '' --local-user "$expected!" \
        --armor --detach-sign --output "$output/rpm/$arch/repodata/repomd.xml.asc" \
        "$output/rpm/$arch/repodata/repomd.xml"
done

if ! gpg --batch --with-colons --show-keys "$public_key" | \
    awk -F: -v expected="$expected" '$1 == "fpr" && $10 == expected { found = 1 } END { exit !found }'; then
    echo "repository public key does not contain the expected signing subkey" >&2
    exit 1
fi
cp -- "$public_key" "$output/krot-repo.asc"
printf '%s\n' "$expected" > "$output/krot-repo-fingerprint.txt"
cp -- "$root/packaging/krot.list" "$output/krot.list"
cp -- "$root/packaging/krot.repo" "$output/krot.repo"

echo "package repositories OK: $output"
