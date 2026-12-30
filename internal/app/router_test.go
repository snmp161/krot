package app

import (
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/keys"
	"github.com/snmp161/krot/internal/qr"
)

// SPEC 6.16 T79: нативный WG выводится для OpenWrt, MikroTik и VyOS без plain config.
func TestAddClientNativeRouterOutputs(t *testing.T) {
	cases := []struct {
		flag       string
		markers    []string
		privateTag string
		privateEnd string
	}{
		{"--openwrt", []string{"uci set network.krot=interface", "network.krot_server=wireguard_krot", "network.krot.nohostroute='1'", "network.krot_server.route_allowed_ips='0'", "ifup krot"}, "private_key='", "'"},
		{"--mikrotik", []string{"/interface wireguard add name=krot-wg", "/ip address add address=10.9.0.10/32", "/ipv6 address add address=fd00:9::10/128", "/interface wireguard peers add"}, "private-key=\"", "\""},
		{"--vyos", []string{"configure\nset interfaces wireguard wg0", "set interfaces wireguard wg0 address '10.9.0.10/32'", "set interfaces wireguard wg0 address 'fd00:9::10/128'", "commit\nsave\nexit"}, "private-key '", "'"},
	}
	for _, c := range cases {
		t.Run(c.flag, func(t *testing.T) {
			e := newEnv(t)
			path := e.wgConf("office")
			e.write(path, fixture(t, "foreign_wg.conf"))
			e.fake.On("wg show interfaces", "office\n")
			e.mustRun(0, "--add-client", "--interface", "office", "--id", "router",
				"--ip", "10.9.0.10/32,fd00:9::10/128", "--allowed-ips", "0.0.0.0/0,::/0",
				"--endpoint", "2001:db8:100::7", "--dns", "1.1.1.1,fd00::53", "--psk", c.flag)
			out := e.stdout.String()
			if strings.Contains(out, "[Interface]") || strings.Contains(out, "[Peer]") {
				t.Fatalf("plain client config was printed:\n%s", out)
			}
			for _, marker := range c.markers {
				if !strings.Contains(out, marker) {
					t.Errorf("output lacks %q:\n%s", marker, out)
				}
			}
			for _, marker := range []string{"2001:db8:100::7", "# DNS (not applied): 1.1.1.1, fd00::53", "preshared"} {
				if !strings.Contains(out, marker) {
					t.Errorf("output lacks %q:\n%s", marker, out)
				}
			}
			if _, err := keys.ParseKey(betweenStr(out, c.privateTag, c.privateEnd)); err != nil {
				t.Errorf("invalid generated private key: %v\n%s", err, out)
			}
			assertOnlyPeerOps(t, e, "wg", "office")
		})
	}
}

// SPEC 6.16 T82: MikroTik и VyOS отклоняют любой AWG кодом 3 без записи peer и живых изменений.
func TestAddClientRouterRejectsAWG(t *testing.T) {
	for _, typ := range []string{"awg", "awg2", "awg3"} {
		for _, flag := range []string{"--mikrotik", "--vyos"} {
			t.Run(typ+flag, func(t *testing.T) {
				e := newEnv(t)
				e.mustRun(0, createArgs(typ)...)
				path := e.awgConf("awg0")
				before := e.read(path)
				calls := len(e.fake.Calls)
				e.mustRun(3, "--add-client", "--interface", "awg0", "--id", "router", "--allowed-ips", "0.0.0.0/0", flag)
				if e.stdout.Len() != 0 {
					t.Fatalf("stdout must be empty:\n%s", e.stdout)
				}
				if got := e.read(path); got != before {
					t.Fatalf("server config changed:\n%s", got)
				}
				if !strings.Contains(e.stderr.String(), "only WireGuard") {
					t.Fatalf("unexpected error: %s", e.stderr)
				}
				for _, call := range e.fake.Calls[calls:] {
					if len(call.Args) > 0 && call.Args[0] == "set" {
						t.Fatalf("live mutation after rejected output: %s", call.String())
					}
				}
			})
		}
	}
}

// SPEC 6.5, 6.16 T79: один неприменимый формат отменяет все выбранные представления.
func TestAddClientRouterRejectionCancelsAllOutputs(t *testing.T) {
	e := newEnv(t)
	e.mustRun(0, createArgs("awg2")...)
	path := e.awgConf("awg0")
	before := e.read(path)
	e.mustRun(3, "--add-client", "--interface", "awg0", "--id", "router", "--allowed-ips", "0.0.0.0/0",
		"--qr", "--keenetic", "--openwrt", "--mikrotik")
	if e.stdout.Len() != 0 || e.read(path) != before {
		t.Fatalf("rejected representations had side effects:\nstdout:\n%s\nconfig:\n%s", e.stdout, e.read(path))
	}
}

// SPEC 6.5, 6.16 T79: выбранные представления выводятся в фиксированном порядке.
func TestSelectedRouterRepresentationsOrder(t *testing.T) {
	e := newEnv(t)
	e.mustRun(0, createArgs("wg")...)
	e.mustRun(0, "--add-client", "--interface", "wg0", "--id", "router", "--allowed-ips", "0.0.0.0/0",
		"--amnezia-key", "--qr", "--keenetic", "--openwrt", "--mikrotik", "--vyos")
	out := e.stdout.String()
	if strings.Contains(out, "[Interface]") || strings.Contains(out, "[Peer]") {
		t.Fatalf("plain client config was printed:\n%s", out)
	}
	config := decodeAmneziaKey(t, betweenStr(out, "vpn://", "\n"))
	code, err := qr.Render(config)
	if err != nil {
		t.Fatal(err)
	}
	markers := []string{"vpn://", code, "interface Wireguard0", "uci set network.krot=interface", "/interface wireguard add", "configure\nset interfaces"}
	previous := -1
	for _, marker := range markers {
		index := strings.Index(out, marker)
		if index <= previous {
			t.Fatalf("representation order is wrong at %q:\n%s", marker, out)
		}
		previous = index
	}
}

// SPEC 6.5, 6.16 T79: переполнение QR отменяет router output и добавление клиента.
func TestAddClientRouterQRTooLarge(t *testing.T) {
	e := newEnv(t)
	e.mustRun(0, createArgs("wg")...)
	path := e.wgConf("wg0")
	before := e.read(path)
	allowed := strings.TrimSuffix(strings.Repeat("10.0.0.0/8,", 5000), ",")
	e.mustRun(3, "--add-client", "--interface", "wg0", "--id", "router", "--allowed-ips", allowed, "--qr", "--openwrt")
	if e.stdout.Len() != 0 || !strings.Contains(e.stderr.String(), "config too large for QR") {
		t.Fatalf("stdout %q\nstderr %q", e.stdout, e.stderr)
	}
	if got := e.read(path); got != before {
		t.Fatal("server config changed after QR validation failure")
	}
}
