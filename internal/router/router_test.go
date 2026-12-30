package router

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testParams() Params {
	return Params{
		Name:         "krot wg0: phone",
		PrivateKey:   "client-private-key",
		Addresses:    []netip.Prefix{netip.MustParsePrefix("10.8.0.2/32"), netip.MustParsePrefix("fd00:8::2/128")},
		MTU:          1420,
		PublicKey:    "server-public-key",
		EndpointHost: "vpn.example.com",
		EndpointPort: 51820,
		PSK:          "client-psk",
		AllowedIPs: []netip.Prefix{
			netip.MustParsePrefix("0.0.0.0/0"),
			netip.MustParsePrefix("10.20.0.0/16"),
			netip.MustParsePrefix("::/0"),
		},
		Keepalive: 25,
		DNS:       "1.1.1.1, fd00::53",
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join("testdata", name+".golden"))
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("output mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func openWrtForTest(t *testing.T, p Params) string {
	t.Helper()
	got, err := OpenWrt(p)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// SPEC 6.16 T79: OpenWrt UCI создаёт только WireGuard interface и peer.
func TestOpenWrtGolden(t *testing.T) {
	golden(t, "openwrt", openWrtForTest(t, testParams()))
}

// SPEC 6.16 T79: MikroTik RouterOS создаёт только WireGuard interface, addresses и peer.
func TestMikroTikGolden(t *testing.T) {
	golden(t, "mikrotik", MikroTik(testParams()))
}

// SPEC 6.16 T79: VyOS создаёт только WireGuard interface и peer с commit/save.
func TestVyOSGolden(t *testing.T) {
	golden(t, "vyos", VyOS(testParams()))
}

// SPEC 6.16 T79: PSK и DNS-комментарий отсутствуют, если значения не заданы.
func TestOptionalPSKAndDNS(t *testing.T) {
	p := testParams()
	p.PSK = ""
	p.DNS = ""
	for name, render := range map[string]func(Params) string{
		"openwrt": func(p Params) string { return openWrtForTest(t, p) }, "mikrotik": MikroTik, "vyos": VyOS,
	} {
		got := render(p)
		if strings.Contains(got, "preshared") || strings.Contains(got, "# DNS (not applied):") {
			t.Errorf("%s: optional values leaked into output:\n%s", name, got)
		}
	}
}

// SPEC 6.16 T79: IPv6 endpoint передаётся host-параметром без квадратных скобок.
func TestIPv6Endpoint(t *testing.T) {
	p := testParams()
	p.EndpointHost = "2001:db8:100::7"
	for name, render := range map[string]func(Params) string{
		"openwrt": func(p Params) string { return openWrtForTest(t, p) }, "mikrotik": MikroTik, "vyos": VyOS,
	} {
		got := render(p)
		if !strings.Contains(got, "2001:db8:100::7") || strings.Contains(got, "[2001:db8:100::7]") {
			t.Errorf("%s: IPv6 endpoint is wrong:\n%s", name, got)
		}
	}
}

// SPEC 6.16 T79: исполняемые route/DNS/NAT/firewall/container команды не выводятся.
func TestNoInfrastructureCommands(t *testing.T) {
	for name, render := range map[string]func(Params) string{
		"openwrt": func(p Params) string { return openWrtForTest(t, p) }, "mikrotik": MikroTik, "vyos": VyOS,
	} {
		for _, line := range strings.Split(render(testParams()), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			lower := strings.ToLower(line)
			for _, forbidden := range []string{
				"/ip route", "/ipv6 route", "/ip dns", "protocols static", "system name-server",
				"nat", "firewall", "container", "awg-proxy", "route_allowed_ips='1'",
			} {
				if strings.Contains(lower, forbidden) {
					t.Errorf("%s: forbidden command %q in %q", name, forbidden, line)
				}
			}
		}
	}
}
