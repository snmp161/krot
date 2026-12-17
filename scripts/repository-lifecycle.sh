#!/usr/bin/env bash
# SPEC 8.4, 9.7 T75: apt/dnf repository install, upgrade and tamper rejection.
set -euo pipefail

if [ "$#" -ne 3 ]; then
    echo "usage: $0 WORK_DIR OLD_VERSION NEW_VERSION" >&2
    exit 2
fi
work="$(cd "$1" && pwd)"
old="${2#v}"
new="${3#v}"
host_arch="$(go env GOHOSTARCH)"
chmod a+rx "$work"
chmod -R a+rX "$work/site" "$work/tampered" "$work/unsigned"

docker run --rm --platform "linux/$host_arch" -v "$work:/work:ro" \
    -e OLD="$old" -e NEW="$new" ubuntu:24.04 sh -euc "
        export DEBIAN_FRONTEND=noninteractive
        apt-get update -qq
        apt-get install -y -qq --no-install-recommends gnupg >/dev/null
        gpg --batch --yes --dearmor -o /usr/share/keyrings/krot-repo.gpg /work/site/krot-repo.asc
        printf '%s\n' 'deb [signed-by=/usr/share/keyrings/krot-repo.gpg] file:///work/site/apt stable main' \
            > /etc/apt/sources.list.d/krot.list
        apt-get update -qq
        apt-get install -y --no-install-recommends \"krot=\$OLD-1\"
        case \"\$(krot --version)\" in *\"v\$OLD\"*) ;; *) exit 1 ;; esac
        apt-get install -y --only-upgrade krot
        case \"\$(krot --version)\" in *\"v\$NEW\"*) ;; *) exit 1 ;; esac
        apt-get install -y --reinstall --no-install-recommends krot
        case \"\$(krot --version)\" in *\"v\$NEW\"*) ;; *) exit 1 ;; esac
    "

docker run --rm --platform "linux/$host_arch" -v "$work:/work:ro" \
    -e OLD="$old" -e NEW="$new" almalinux:9 sh -euc "
        rpm --import /work/site/krot-repo.asc
        cat > /etc/yum.repos.d/krot.repo <<'EOF'
[krot]
name=krot package repository
baseurl=file:///work/site/rpm/\$basearch
enabled=1
gpgcheck=1
repo_gpgcheck=1
gpgkey=file:///work/site/krot-repo.asc
EOF
        dnf install -y -q --setopt=install_weak_deps=False \"krot-\$OLD-1.$(uname -m)\"
        case \"\$(krot --version)\" in *\"v\$OLD\"*) ;; *) exit 1 ;; esac
        dnf upgrade -y -q krot
        case \"\$(krot --version)\" in *\"v\$NEW\"*) ;; *) exit 1 ;; esac
        dnf reinstall -y -q krot
        case \"\$(krot --version)\" in *\"v\$NEW\"*) ;; *) exit 1 ;; esac
    "

# The tampered InRelease and Release.gpg must make apt reject the repository.
docker run --rm --platform "linux/$host_arch" -v "$work:/work:ro" \
    ubuntu:24.04 sh -euc '
        export DEBIAN_FRONTEND=noninteractive
        apt-get update -qq
        apt-get install -y -qq --no-install-recommends gnupg >/dev/null
        gpg --batch --yes --dearmor -o /usr/share/keyrings/krot-repo.gpg /work/tampered/krot-repo.asc
        printf "%s\n" "deb [signed-by=/usr/share/keyrings/krot-repo.gpg] file:///work/tampered/apt stable main" \
            > /etc/apt/sources.list.d/krot.list
        if apt-get update; then
            echo "apt accepted tampered repository metadata" >&2
            exit 1
        fi
    '

# The unsigned RPM is indexed in correctly signed repodata, so gpgcheck must reject the package itself.
docker run --rm --platform "linux/$host_arch" -v "$work:/work:ro" \
    -e OLD="$old" almalinux:9 sh -euc '
        rpm --import /work/unsigned/krot-repo.asc
        cat > /etc/yum.repos.d/krot.repo <<'"'"'EOF'"'"'
[krot]
name=krot unsigned package test
baseurl=file:///work/unsigned/rpm/$basearch
enabled=1
gpgcheck=1
repo_gpgcheck=1
gpgkey=file:///work/unsigned/krot-repo.asc
EOF
        if dnf install -y -q --setopt=install_weak_deps=False "krot-$OLD-1.$(uname -m)"; then
            echo "dnf accepted an unsigned RPM" >&2
            exit 1
        fi
    '

echo "repository lifecycle OK: apt/dnf install, upgrade, reinstall and signature rejection"
