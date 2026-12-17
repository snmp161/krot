#!/usr/bin/env bash
# SPEC 9.7 T75: verify the published HTTPS repositories in target containers.
set -euo pipefail

if [ "$#" -ne 4 ]; then
    echo "usage: $0 IMAGE ARCH OLD_TAG NEW_TAG" >&2
    exit 2
fi
image="$1"
arch="$2"
old="${3#v}"
new="${4#v}"
base="https://snmp161.github.io/krot"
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
    -e BASE="$base" -e FAMILY="$family" -e OLD="$old" -e NEW="$new" -e RPM_ARCH="$rpm_arch" \
    "$image" sh -euc '
        if [ "$FAMILY" = apt ]; then
            export DEBIAN_FRONTEND=noninteractive
            apt-get update -qq
            apt-get install -y -qq --no-install-recommends ca-certificates wget gnupg >/dev/null
        else
            dnf install -y -q --setopt=install_weak_deps=False ca-certificates wget gnupg2 >/dev/null
        fi
        wget -q "$BASE/krot-repo.asc" "$BASE/krot-repo-fingerprint.txt"
        expected="$(tr -d "\r\n" < krot-repo-fingerprint.txt)"
        if ! gpg --batch --with-colons --show-keys krot-repo.asc | \
            awk -F: -v expected="$expected" '\''$1 == "fpr" && $10 == expected { found = 1 } END { exit !found }'\''; then
            echo "published OpenPGP key does not contain the published fingerprint" >&2
            exit 1
        fi

        if [ "$FAMILY" = apt ]; then
            gpg --batch --yes --dearmor -o /usr/share/keyrings/krot-repo.gpg krot-repo.asc
            wget -q -O /etc/apt/sources.list.d/krot.list "$BASE/krot.list"
            apt-get update -qq
            apt-get install -y --no-install-recommends "krot=$OLD-1"
            case "$(krot --version)" in *"v$OLD"*) ;; *) exit 1 ;; esac
            apt-get install -y --only-upgrade krot
            case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac
            apt-get install -y --reinstall --no-install-recommends krot
            case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac
        else
            rpm --import krot-repo.asc
            wget -q -O /etc/yum.repos.d/krot.repo "$BASE/krot.repo"
            dnf install -y -q --setopt=install_weak_deps=False "krot-$OLD-1.$RPM_ARCH"
            case "$(krot --version)" in *"v$OLD"*) ;; *) exit 1 ;; esac
            dnf upgrade -y -q krot
            case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac
            dnf reinstall -y -q krot
            case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac
        fi
    '

echo "live repository OK: $image $arch $old -> $new"
