package app

import (
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/awg"
	"github.com/snmp161/krot/internal/keys"
)

// SPEC 6.5, 6.10, 6.16 T82: OpenWrt принимает AmneziaWG без перезапуска интерфейса.
func TestAddClientOpenWrtAWG(t *testing.T) {
	cases := []struct {
		name    string
		fixture string
		markers []string
	}{
		{name: "awg", fixture: "create_awg.golden", markers: []string{"network.krot.awg_jc=", "network.krot.awg_h1="}},
		{name: "awg_i1", fixture: "create_awg_i1.golden", markers: []string{"network.krot.awg_i1='<b 0xf6ab3267fa><r 16>'"}},
		{name: "awg2", fixture: "create_awg2.golden", markers: []string{"network.krot.awg_s3=", "network.krot.awg_h1='194653920-195651074'"}},
		{name: "awg3", fixture: "create_awg3.golden", markers: []string{
			"network.krot.awg_header_protection_key=", "network.krot.awg_content_padding_addition='0-38'",
			"network.krot.awg_random_trailers='1'", "network.krot.awg_disable_cookies='1'",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.write(e.awgConf("awg0"), fixture(t, tc.fixture))
			e.fake.On("awg show interfaces", "awg0\n")
			e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "router", "--allowed-ips", "0.0.0.0/0", "--psk", "--openwrt")
			out := e.stdout.String()
			for _, marker := range append([]string{
				"uci set network.krot.proto='amneziawg'", "uci set network.krot_server=amneziawg_krot",
				"uci set network.krot_server.route_allowed_ips='0'", "uci commit network\nifup krot",
			}, tc.markers...) {
				if !strings.Contains(out, marker) {
					t.Errorf("output lacks %q:\n%s", marker, out)
				}
			}
			if strings.Contains(out, "[Interface]") || strings.Contains(out, "proto='wireguard'") {
				t.Fatalf("unexpected plain config or WireGuard protocol:\n%s", out)
			}
			if _, err := keys.ParseKey(betweenStr(out, "private_key='", "'")); err != nil {
				t.Fatalf("invalid generated private key: %v", err)
			}
			assertOnlyPeerOps(t, e, "awg", "awg0")
		})
	}
}

// SPEC 6.12, 6.16 T82: UCI получает сгенерированную mimic-цепочку клиента.
func TestAddClientOpenWrtMimicChain(t *testing.T) {
	e := newEnv(t)
	e.mustRun(0, createArgs("awg", "--mimic", "stun")...)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "router", "--allowed-ips", "0.0.0.0/0", "--openwrt")
	out := e.stdout.String()
	chain := betweenStr(out, "network.krot.awg_i1='", "'\n")
	if chain == "" {
		t.Fatalf("generated I1 is missing:\n%s", out)
	}
	if err := awg.ValidateCPS(chain); err != nil {
		t.Fatalf("generated I1 is invalid: %v", err)
	}
	if strings.Contains(out, "network.krot.awg_i2=") {
		t.Fatalf("stun chain must contain only I1:\n%s", out)
	}
}

// SPEC 6.16 T82: compat в каталоге AmneziaWG тоже использует proto amneziawg.
func TestAddClientOpenWrtAWGCompat(t *testing.T) {
	e := newEnv(t)
	path := e.awgConf("awg0")
	e.write(path, `# krot:type=awg
# krot:endpoint=vpn.example.com
[Interface]
PrivateKey = aOZ4P0+96RtuuItzpI7SR9vliC4leWg0MsG/xSVFSl0=
Address = 10.8.0.1/24
ListenPort = 51820
MTU = 1376
`)
	e.fake.On("awg show interfaces", "")
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "router", "--allowed-ips", "0.0.0.0/0", "--openwrt")
	out := e.stdout.String()
	if !strings.Contains(out, "proto='amneziawg'") || strings.Contains(out, "network.krot.awg_") {
		t.Fatalf("compat output is wrong:\n%s", out)
	}
}

// SPEC 6.5, 6.16 T82: неподдерживаемый netifd legacy-параметр отменяет вывод и peer.
func TestAddClientOpenWrtRejectsLegacyAWGParam(t *testing.T) {
	e := newEnv(t)
	path := e.awgConf("awg0")
	e.write(path, `# krot:type=awg
# krot:endpoint=vpn.example.com
[Interface]
PrivateKey = aOZ4P0+96RtuuItzpI7SR9vliC4leWg0MsG/xSVFSl0=
Address = 10.8.0.1/24
ListenPort = 51820
J1 = 1
`)
	before := e.read(path)
	e.mustRun(3, "--add-client", "--interface", "awg0", "--id", "router", "--allowed-ips", "0.0.0.0/0", "--openwrt")
	if e.stdout.Len() != 0 || e.read(path) != before {
		t.Fatalf("rejected legacy parameter had side effects:\n%s", e.stdout)
	}
	if !strings.Contains(e.stderr.String(), "J1") {
		t.Fatalf("error does not name J1: %s", e.stderr)
	}
	if e.calledPrefix("awg set") {
		t.Fatalf("live mutation after rejected output: %q", e.fake.CommandLines())
	}
}
