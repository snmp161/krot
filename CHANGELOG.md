
0.12.0
=============
2026-12-30

* Added configuration history and an operation journal in /var/lib/krot. After each successful change, krot saves the interface config as a numbered revision. The journal records every operation that changes a config or a running interface (--create, --delete, --up, --down, --add-client, --delete-client, --lock-client, --unlock-client, and --restore) with the config and live state before and after it, including verification and compensation steps after errors. Changes made outside krot, such as manual config edits or wg set and awg set on the running interface, are recorded separately as external the next time krot runs for the interface. An operation that did not finish, for example because krot was killed, is recorded as interrupted on the next run. krot creates the directory with mode 0700 and history files with mode 0600. History files contain the server private key and client PSKs, so protect /var/lib/krot like the config directories; client private keys are never stored. The packages do not own /var/lib/krot, so removing or purging the package keeps the history. There is no automatic cleanup. (a8267f2)
* Added --history, --restore, and --prune-history. --history --interface lists revisions and journal records; --id limits the output to operations on one client, and --json prints the journal records as a JSON array. --restore --interface writes the revision selected with --revision or --at and brings the live peers of a running interface in line with it using only targeted wg set and awg set commands, so other clients keep their sessions. A restore creates a new revision and can be undone by restoring the previous one. --at and --before accept YYYY-MM-DD or YYYY-MM-DDTHH:MM[:SS] with an optional offset such as Z or +03:00; a time without an offset is UTC, and external changes are dated by the moment krot detects them. If the [Interface] settings of the revision differ and the interface is up, the restore is refused with exit code 5 and nothing changes; run --down first. History remains available after --delete; restoring a deleted interface recreates only its config, and the interface stays down until krot --up. --prune-history keeps the latest N revisions with --keep N or removes revisions created before a given time with --before, requires exactly one of these options, deletes journal records older than the oldest kept revision, and always keeps the latest revision. --restore and --prune-history ask for confirmation unless --yes is given. (a8267f2)
* Changed how krot applies peer changes to a running interface. krot now determines the result of wg set and awg set by reading show dump instead of relying on the command's exit status. If a command fails or times out but the change is verified as applied, krot prints a warning to stderr and continues, so the operation ends with exit code 0 instead of 1. A partially applied change is compensated in reverse order only for the affected peers, and the config is rolled back with exit code 1; if the live state cannot be fully restored or read, the error message suggests krot --history and resynchronization with krot --restore. Client operations now fail with exit code 5 and make no changes when an AllowedIPs prefix exactly matches a prefix of another live peer, because WireGuard would silently move the prefix and disconnect that client. Automatic address allocation in --add-client also skips addresses used by live peers, including peers missing from the config. --doctor now includes a history dir check that warns when /var/lib/krot is accessible to group or others or is not owned by root. (a8267f2)
* No migration is required. On the first --history or change of an existing interface after the upgrade, krot saves its current config as revision 1 and records it as an external change. Scripts that check the exit codes of client operations should account for the changes described above. Existing config file formats, flags, and the JSON output of --list and --list-client are unchanged. Install the v0.12.0 DEB/RPM directly or upgrade with APT/DNF. (a8267f2)
* Updated SPEC, all README translations, localized --help output, and manual pages with the history storage and journal format, the new actions and options, live verification and compensation, exit codes, and examples. (d32d9eb)

0.11.0
=============
2026-12-30

* Added AmneziaWG 1.x, 2.0, and 3.1 support to --openwrt, including compat configurations and generated mimic chains. The UCI output includes the same effective awg_* parameters as the text client config, with on/off switches rendered as 1/0. OpenWrt AmneziaWG requires amneziawg-tools with kmod-amneziawg or amneziawg-go; awg3 requires an implementation with AWG 3.1 support. Unsupported legacy J1-J3 and Itime parameters are rejected with exit code 3 before any server changes. MikroTik and VyOS remain native WireGuard only. Existing WireGuard OpenWrt output, client configuration formats, CLI flags, exit codes, and the JSON schema are unchanged. No migration is required; install the v0.11.0 DEB/RPM directly or upgrade with APT/DNF. (2134bd0)
* Updated SPEC, all README translations, localized --help output, and manual pages with AmneziaWG OpenWrt examples, package requirements, and the unchanged WireGuard-only scope of MikroTik and VyOS. (62d5f66)

0.10.0
=============
2026-12-29

* Added --openwrt, --mikrotik, and --vyos to --add-client to print native WireGuard client commands for OpenWrt UCI, MikroTik RouterOS, and VyOS. The new representations support IPv4 and IPv6, interface addresses, MTU, PSK, endpoint, and AllowedIPs. They create only the interface and peer; routes, NAT, forwarding, firewall, and DNS settings are left to the administrator, with the selected client DNS included only as a comment. AmneziaWG outputs for these router formats are rejected with exit code 3 before any server changes and remain deferred. Existing client config, QR, AmneziaVPN key, and KeeneticOS behavior, configuration formats, and the JSON schema are unchanged. No migration is required; install the v0.10.0 DEB/RPM directly or upgrade with APT/DNF. (ba79cf9)

0.9.1
=============
2026-12-24

* Added cumulative APT and DNF/YUM repositories at https://snmp161.github.io/krot/apt and https://snmp161.github.io/krot/rpm for stable releases starting with v0.7.4. Release assets are verified against SHA256SUMS and GitHub build provenance before publication. APT metadata, RPM packages, and DNF repository metadata are OpenPGP-signed, and package-manager signature verification remains enabled. (c580892)
* DEB and RPM packages now install the public repository key and APT/DNF configuration, enabling subsequent upgrades through the package manager after the initial package installation. DEB installs /usr/share/keyrings/krot-repo.gpg and /etc/apt/sources.list.d/krot.list; RPM installs /usr/share/krot/krot-repo.asc and /etc/yum.repos.d/krot.repo. Package upgrades refresh the keys and unmodified repository configurations, while config|noreplace preserves local administrator changes to the repository files. DNF imports the package-provided local key during the first package transaction. For installations without an existing repository configuration, install the v0.9.1 DEB or RPM directly once; later upgrades use sudo apt update && sudo apt install --only-upgrade krot or sudo dnf upgrade krot. No CLI, configuration-file-format, or JSON schema changes are included. (6907b96)
* Updated all README translations and manual pages to document repository-based installation and updates, package-owned key and configuration paths, repository maintenance, and development verification commands. (3b163d6)

0.8.0
=============
2026-12-17

* Added --listen-duration to --udp-listener to bound the total listening time. Use a positive integer for minutes, or append m for minutes or h for hours. The default is 15 minutes and the maximum is 24 hours. When the limit expires, krot closes the listening sockets, prints a localized expiration message to stderr, and exits successfully. No configuration migration is required. (6d35364)
* Breaking change: --add-client with --qr, --amnezia-key, or --keenetic now prints only the selected representation(s) and omits the standard client config. These options can still be combined; without them, the standard config is printed as before. Scripts that expect the standard client config alongside a QR code, AmneziaVPN key, or KeeneticOS commands must be updated to consume only the requested output. Configuration file formats and the JSON report schema are unchanged. (68d1de1)
* Added automated translation consistency checks based on SHA-256 source fingerprints in .github/translations.json. CI now checks all README translations, localized application messages and --help output, and translated manual pages against their English sources. (e9d6d6e)

0.7.7
=============
2026-12-15

* Updated the Go build toolchain to 1.27.5, resolving GO-2026-7038 and its potential excessive memory consumption in encoding/json. Upgrade to this release to receive the security fix. No configuration migration is required; CLI flags, exit codes, and the JSON schema are unchanged. (619bd7b)
* Changed local release-build cleanup. scripts/build-release.sh and make package-preflight now remove only the contents of dist/ when they exit, including after failures, and keep the directory itself. Set KEEP_DIST=1 to retain freshly built artifacts for manual use. CI and release workflows continue to preserve and publish their artifacts. (33b32a6)

0.7.6
=============
2026-12-04

* Fixed --udp-checker response classification. Incorrect pong, echo, or TIME replies now return status error with detail invalid response instead of being misreported as filtered, and a protocol error takes precedence over a timeout on another request. TIME timeouts now return filtered. Text output localizes the new detail. Scripts that consumed the incorrect filtered status for malformed replies will now see error; CLI flags, exit codes, and the JSON schema are unchanged. (221ec65)
* Fixed --udp-checker for IPv6 addresses in --address by forming host:port correctly. UDP diagnostics now have unit and integration coverage over IPv4 and IPv6 with the dual-stack --udp-listener, including ip6tables filtering. IPv4 and hostname behavior is unchanged. No configuration migration is required. (692b285)

0.7.5
=============
2026-11-30

* Changed --udp-listener to check only ports that are actually in use through /proc/net/udp and /proc/net/udp6. It no longer reads tunnel configs and can listen on the configured ListenPort of a stopped tunnel for diagnostics. Root requirements remain unchanged. (faef5a2)
* Changed --add-client --qr to validate QR capacity before writing or applying the peer. An oversized config now returns exit code 3 with empty stdout and does not add the client. Previously the peer was saved and the text config was printed. Shorten the config and rerun, or rerun without --qr. (bce9c23)
* Changed live client updates to pass the PresharedKey through /dev/stdin instead of a temporary file. The key is not included in command arguments, and no temporary PSK file is created. (f2a5617)
* Fixed --add-client for foreign configs with repeated AWG keys. Only the last value is copied to the client config, consistent with Interface.Get and other interface operations. (e09a8d5)
* Fixed --unlock-client for manually edited locked blocks with spaces or tabs before #~. The lock marker is removed while the original indentation and CRLF line endings are preserved. (6c8b7f2)
* Updated all README translations and manual pages to cover symbolic links to configs, the --udp-listener --json startup line, wide peer routes in address allocation, and QR failure behavior. Corrected the --mimic applicability matrix in SPEC. No config migration is required. (7a8fc2e)

0.7.4
=============
2026-11-27

* Made QR codes from --add-client --qr about half as wide by drawing 2x2 modules per terminal cell with Unicode quadrant characters; the terminal font must include these characters. (c8cf33c)
* Added support for symlinked interface configs as in wg-quick. --list and port checks include them, client changes update the target file and keep the link, --delete removes only the link, and broken links are skipped with a warning. Previously, client operations replaced the link with a regular file. (9502812)
* Fixed --add-client with a mimicry profile on a wg tunnel. It now fails with exit code 3 instead of writing I1-I5 into a WireGuard config that wg-quick cannot load. (bcbc4e6)
* Fixed --keenetic on dual-stack tunnels. An IPv6 client address now fails with exit code 3 instead of being silently dropped; pass an IPv4-only --ip for Keenetic routers. (7f2eb37)
* Fixed --keenetic for AmneziaWG 3.0 configs without header protection. All AmneziaWG 3.x tunnels are now rejected with exit code 3. (5d4e45a)
* Changed --udp-listener --json to print {"port_start":N,"port_end":M,"status":"listening"} instead of the ports field, which was not valid JSON for port ranges. --udp-listener now rejects --timeout and --count with exit code 2 because it never used them. Update scripts that parse this output or pass these flags. (fb40b07)
* DEB and RPM packages now follow distribution policy. They include license and third-party notices, compressed manual pages, package changelogs generated from these release notes, and identical package descriptions, and both formats pass Lintian and rpmlint. (a07270a)
* Release binaries, packages, and SHA256SUMS are now reproducible byte for byte and carry signed GitHub build provenance; verify downloads with gh attestation verify as shown in the README. (86ce205)
* Updated the Go toolchain to 1.27.4. (a7d7d8c)

0.7.3
=============
2026-11-20

* Added application and manual page localization for all README languages. (fb2fe73)
* Expanded test coverage and CI quality gates, including UDP integration tests. (cb28408)
* Fixed tunnel deletion confirmation when the client set changes before confirmation. (1b31e6a)

