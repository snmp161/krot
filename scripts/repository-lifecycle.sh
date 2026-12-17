#!/usr/bin/env bash
# SPEC 8.4, 9.7 T75/T76: package bootstrap, apt/dnf upgrade and tamper rejection.
set -euo pipefail

if [ "$#" -ne 3 ]; then
    echo "usage: $0 WORK_DIR OLD_VERSION NEW_VERSION" >&2
    exit 2
fi
work="$(cd "$1" && pwd)"
old="${2#v}"
new="${3#v}"
host_arch="$(go env GOHOSTARCH)"
case "$host_arch" in
    amd64) rpm_arch=x86_64 ;;
    arm64) rpm_arch=aarch64 ;;
    *) echo "unsupported host architecture: $host_arch" >&2; exit 1 ;;
esac
chmod a+rx "$work"
chmod -R a+rX "$work/site" "$work/tampered" "$work/unsigned" "$work/releases"

# Bootstrap from the old DEB. Only baseurl is redirected to the local test site.
docker run --rm --platform "linux/$host_arch" -v "$work:/work:ro" \
    -e OLD="$old" -e NEW="$new" -e DEB_ARCH="$host_arch" ubuntu:24.04 sh -euc '
        export DEBIAN_FRONTEND=noninteractive
        dpkg -i "/work/releases/v$OLD/krot_${OLD}_${DEB_ARCH}.deb"
        test -s /usr/share/keyrings/krot-repo.gpg
        test -s /etc/apt/sources.list.d/krot.list
        case "$(cat /etc/apt/sources.list.d/krot.list)" in
            *"signed-by=/usr/share/keyrings/krot-repo.gpg"*"https://snmp161.github.io/krot/apt"*) ;;
            *) exit 1 ;;
        esac
        case "$(krot --version)" in *"v$OLD"*) ;; *) exit 1 ;; esac
        sed -i "s|https://snmp161.github.io/krot/apt|file:///work/site/apt|" /etc/apt/sources.list.d/krot.list
        apt-get update -qq
        apt-get install -y --only-upgrade krot
        case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac
        apt-get install -y --reinstall --no-install-recommends krot
        case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac
    '

# Bootstrap from the old RPM. DNF imports the packaged local gpgkey itself.
docker run --rm --platform "linux/$host_arch" -v "$work:/work:ro" \
    -e OLD="$old" -e NEW="$new" -e RPM_ARCH="$rpm_arch" almalinux:9 sh -euc '
        rpm -i "/work/releases/v$OLD/krot-$OLD-1.$RPM_ARCH.rpm"
        test -s /usr/share/krot/krot-repo.asc
        test -s /etc/yum.repos.d/krot.repo
        case "$(cat /etc/yum.repos.d/krot.repo)" in
            *"gpgcheck=1"*"repo_gpgcheck=1"*"gpgkey=file:///usr/share/krot/krot-repo.asc"*) ;;
            *) exit 1 ;;
        esac
        case "$(krot --version)" in *"v$OLD"*) ;; *) exit 1 ;; esac
        sed -i "s|https://snmp161.github.io/krot/rpm|file:///work/site/rpm|" /etc/yum.repos.d/krot.repo
        dnf upgrade -y -q --refresh krot
        case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac
        dnf reinstall -y -q krot
        case "$(krot --version)" in *"v$NEW"*) ;; *) exit 1 ;; esac
    '

# The tampered InRelease and Release.gpg must make apt reject the repository.
docker run --rm --platform "linux/$host_arch" -v "$work:/work:ro" \
    -e OLD="$old" -e DEB_ARCH="$host_arch" ubuntu:24.04 sh -euc '
        dpkg -i "/work/releases/v$OLD/krot_${OLD}_${DEB_ARCH}.deb"
        test -s /usr/share/keyrings/krot-repo.gpg
        test -s /etc/apt/sources.list.d/krot.list
        sed -i "s|https://snmp161.github.io/krot/apt|file:///work/tampered/apt|" /etc/apt/sources.list.d/krot.list
        if apt-get update; then
            echo "apt accepted tampered repository metadata" >&2
            exit 1
        fi
    '

# Correctly signed repodata indexes an unsigned RPM, so the package update must be rejected.
docker run --rm --platform "linux/$host_arch" -v "$work:/work:ro" \
    -e OLD="$old" -e RPM_ARCH="$rpm_arch" almalinux:9 sh -euc '
        rpm -i "/work/releases/v$OLD/krot-$OLD-1.$RPM_ARCH.rpm"
        test -s /usr/share/krot/krot-repo.asc
        test -s /etc/yum.repos.d/krot.repo
        sed -i "s|https://snmp161.github.io/krot/rpm|file:///work/unsigned/rpm|" /etc/yum.repos.d/krot.repo
        if dnf upgrade -y -q --refresh krot; then
            echo "dnf accepted an unsigned RPM" >&2
            exit 1
        fi
    '

echo "repository lifecycle OK: package bootstrap, apt/dnf upgrade, reinstall and signature rejection"
