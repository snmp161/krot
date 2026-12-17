#!/usr/bin/env bash
# SPEC 8.4, 9.7 T76: bootstrap the latest package without manual key/repo setup.
set -euo pipefail

if [ "$#" -ne 3 ]; then
    echo "usage: $0 IMAGE ARCH NEW_TAG" >&2
    exit 2
fi
image="$1"
arch="$2"
new="${3#v}"
base="https://snmp161.github.io/krot"
release_base="https://github.com/snmp161/krot/releases/download"
case "$image" in
    ubuntu:*|debian:*) family=apt ;;
    almalinux:*) family=dnf ;;
    *) echo "unsupported repository test image: $image" >&2; exit 2 ;;
esac
case "$arch" in
    amd64) rpm_arch=x86_64 ;;
    arm64) rpm_arch=aarch64 ;;
    *) echo "unsupported repository test architecture: $arch" >&2; exit 2 ;;
esac

docker run --rm --platform "linux/$arch" \
    -e BASE="$base" -e RELEASE_BASE="$release_base" -e FAMILY="$family" \
    -e NEW="$new" -e DEB_ARCH="$arch" -e RPM_ARCH="$rpm_arch" \
    "$image" sh -euc '
        if [ "$FAMILY" = apt ]; then
            export DEBIAN_FRONTEND=noninteractive
            apt-get update -qq
            apt-get install -y -qq --no-install-recommends ca-certificates wget gnupg >/dev/null
        else
            dnf install -y -q --setopt=install_weak_deps=False ca-certificates wget gnupg2 >/dev/null
        fi
        wget -q "$BASE/krot-repo-fingerprint.txt"
        expected="$(tr -d "\r\n" < krot-repo-fingerprint.txt)"

        if [ "$FAMILY" = apt ]; then
            wget -q "$RELEASE_BASE/v$NEW/krot_${NEW}_${DEB_ARCH}.deb"
            dpkg -i "krot_${NEW}_${DEB_ARCH}.deb"
            test -s /usr/share/keyrings/krot-repo.gpg
            test -s /etc/apt/sources.list.d/krot.list
            case "$(cat /etc/apt/sources.list.d/krot.list)" in
                *"signed-by=/usr/share/keyrings/krot-repo.gpg"*"https://snmp161.github.io/krot/apt"*) ;;
                *) exit 1 ;;
            esac
            gpg --batch --with-colons --show-keys /usr/share/keyrings/krot-repo.gpg | \
                awk -F: -v expected="$expected" '\''$1 == "fpr" && $10 == expected { found = 1 } END { exit !found }'\''
        else
            wget -q "$RELEASE_BASE/v$NEW/krot-$NEW-1.$RPM_ARCH.rpm"
            rpm -i "krot-$NEW-1.$RPM_ARCH.rpm"
            test -s /usr/share/krot/krot-repo.asc
            test -s /etc/yum.repos.d/krot.repo
            case "$(cat /etc/yum.repos.d/krot.repo)" in
                *"gpgcheck=1"*"repo_gpgcheck=1"*"gpgkey=file:///usr/share/krot/krot-repo.asc"*) ;;
                *) exit 1 ;;
            esac
            gpg --batch --with-colons --show-keys /usr/share/krot/krot-repo.asc | \
                awk -F: -v expected="$expected" '\''$1 == "fpr" && $10 == expected { found = 1 } END { exit !found }'\''
        fi
        case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac

        if [ "$FAMILY" = apt ]; then
            apt-get update -qq
            apt-get install -y --only-upgrade krot
            apt-get install -y --reinstall --no-install-recommends krot
        else
            dnf upgrade -y -q --refresh krot
            dnf reinstall -y -q krot
        fi
        case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac
    '

echo "live package bootstrap OK: $image $arch $new"
