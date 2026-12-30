package cli

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/awg"
	"github.com/snmp161/krot/internal/errs"
)

var actions = []Action{
	ActList, ActCreate, ActDelete, ActUp, ActDown,
	ActAddClient, ActDeleteClient, ActLockClient, ActUnlockClient, ActListClient,
	ActHistory, ActRestore, ActPruneHistory,
	ActDoctor, ActUDPListener, ActUDPChecker,
}

var params = []string{
	"type", "interface", "ip", "port", "endpoint", "mtu", "dns", "i1", "mimic",
	"id", "allowed-ips", "psk", "qr", "amnezia-key", "keenetic", "openwrt", "mikrotik", "vyos", "json", "yes",
	"revision", "at", "keep", "before",
	"address", "listen-duration", "timeout", "count", "echo-size", "workers", "verbose",
}

var boolParams = map[string]bool{"psk": true, "qr": true, "amnezia-key": true, "keenetic": true, "openwrt": true, "mikrotik": true, "vyos": true, "json": true, "yes": true, "verbose": true}

// SPEC 4.3: матрица параметров. О — обязателен, н — необязателен, — — недопустим.
var specMatrix = map[string]map[Action]string{
	"type":            {ActList: "н", ActCreate: "О"},
	"interface":       {ActList: "н", ActCreate: "н", ActDelete: "О", ActUp: "О", ActDown: "О", ActAddClient: "О", ActDeleteClient: "О", ActLockClient: "О", ActUnlockClient: "О", ActListClient: "О", ActHistory: "О", ActRestore: "О", ActPruneHistory: "О"},
	"ip":              {ActList: "н", ActCreate: "О", ActAddClient: "н"},
	"port":            {ActList: "н", ActCreate: "О", ActUDPListener: "О", ActUDPChecker: "О"},
	"endpoint":        {ActCreate: "О", ActAddClient: "н"},
	"mtu":             {ActCreate: "н"},
	"dns":             {ActCreate: "н", ActAddClient: "н"},
	"i1":              {ActCreate: "н"},
	"mimic":           {ActCreate: "н", ActAddClient: "н"},
	"id":              {ActAddClient: "О", ActDeleteClient: "О", ActLockClient: "О", ActUnlockClient: "О", ActListClient: "н", ActHistory: "н"},
	"allowed-ips":     {ActAddClient: "О"},
	"psk":             {ActAddClient: "н"},
	"qr":              {ActAddClient: "н"},
	"amnezia-key":     {ActAddClient: "н"},
	"keenetic":        {ActAddClient: "н"},
	"openwrt":         {ActAddClient: "н"},
	"mikrotik":        {ActAddClient: "н"},
	"vyos":            {ActAddClient: "н"},
	"json":            {ActList: "н", ActListClient: "н", ActHistory: "н", ActUDPListener: "н", ActUDPChecker: "н"},
	"yes":             {ActDelete: "н", ActRestore: "н", ActPruneHistory: "н"},
	"revision":        {ActRestore: "н"},
	"at":              {ActRestore: "н"},
	"keep":            {ActPruneHistory: "н"},
	"before":          {ActPruneHistory: "н"},
	"address":         {ActUDPChecker: "О"},
	"listen-duration": {ActUDPListener: "н"},
	"timeout":         {ActUDPChecker: "н"},
	"count":           {ActUDPChecker: "н"},
	"echo-size":       {ActUDPChecker: "н"},
	"workers":         {ActUDPChecker: "н"},
	"verbose":         {ActUDPListener: "н", ActUDPChecker: "н"},
}

// SPEC 4.3: пары, из которых обязателен ровно один параметр (¹ и ²).
var specOneOf = map[Action][2]string{
	ActRestore:      {"revision", "at"},
	ActPruneHistory: {"keep", "before"},
}

// Валидное значение параметра для действия.
func validValue(p string, a Action) string {
	switch p {
	case "type":
		return "awg2"
	case "interface":
		return "wg0"
	case "ip":
		switch a {
		case ActCreate:
			return "10.8.0.1/24"
		case ActAddClient:
			return "10.8.0.2/32"
		}
		return "10.8.0.0/24"
	case "port":
		return "51820"
	case "endpoint":
		return "vpn.example.com"
	case "mtu":
		return "1376"
	case "dns":
		return "1.1.1.1"
	case "i1":
		return "<b 0xf6ab3267fa><r 16>"
	case "mimic":
		return "stun"
	case "id":
		return "phone"
	case "allowed-ips":
		return "0.0.0.0/0,::/0"
	case "address":
		return "203.0.113.1"
	case "listen-duration":
		return "30m"
	case "timeout":
		return "2s"
	case "count":
		return "3"
	case "echo-size":
		return "64"
	case "workers":
		return "32"
	case "revision":
		return "12"
	case "at":
		return "2026-12-01T10:05:12Z"
	case "keep":
		return "100"
	case "before":
		return "2026-06-01"
	}
	panic(p)
}

func flagArgs(p string, a Action) []string {
	if boolParams[p] {
		return []string{"--" + p}
	}
	return []string{"--" + p, validValue(p, a)}
}

// Минимальный валидный набор: действие + все обязательные параметры; из пары
// specOneOf — первый параметр, если except не входит в пару.
func baseArgs(a Action, except string) []string {
	args := []string{"--" + string(a)}
	for _, p := range params {
		if p != except && specMatrix[p][a] == "О" {
			args = append(args, flagArgs(p, a)...)
		}
	}
	if pair, ok := specOneOf[a]; ok && except != pair[0] && except != pair[1] {
		args = append(args, flagArgs(pair[0], a)...)
	}
	return args
}

func code(err error) int { return errs.Code(err) }

// SPEC 4.3: для каждого действия — обязательные, допустимые и недопустимые флаги.
func TestMatrix(t *testing.T) {
	for _, a := range actions {
		if _, err := Parse(baseArgs(a, "")); err != nil {
			t.Fatalf("%s: minimal args %q rejected: %v", a, baseArgs(a, ""), err)
		}
		for _, p := range params {
			switch specMatrix[p][a] {
			case "О":
				if got := code(parseErr(baseArgs(a, p))); got != errs.Usage {
					t.Errorf("--%s without required --%s: code %d; want 2", a, p, got)
				}
			case "н":
				args := append(baseArgs(a, p), flagArgs(p, a)...)
				if _, err := Parse(args); err != nil {
					t.Errorf("--%s with optional --%s: %v", a, p, err)
				}
			default:
				args := append(baseArgs(a, ""), flagArgs(p, a)...)
				if got := code(parseErr(args)); got != errs.Usage {
					t.Errorf("--%s with forbidden --%s: code %d; want 2", a, p, got)
				}
			}
		}
	}
}

func parseErr(args []string) error {
	_, err := Parse(args)
	return err
}

// SPEC 4.1: ровно одно действие.
func TestActionCount(t *testing.T) {
	if got := code(parseErr(nil)); got != errs.Usage {
		t.Errorf("no args: code %d; want 2", got)
	}
	if got := code(parseErr([]string{"--interface", "wg0"})); got != errs.Usage {
		t.Errorf("no action: code %d; want 2", got)
	}
	for i, a := range actions {
		b := actions[(i+1)%len(actions)]
		args := append(baseArgs(a, ""), "--"+string(b))
		if got := code(parseErr(args)); got != errs.Usage {
			t.Errorf("--%s --%s: code %d; want 2", a, b, got)
		}
	}
}

// SPEC 4.1: только длинная форма, флаг не игнорируется молча.
func TestSyntax(t *testing.T) {
	bad := [][]string{
		{"-list"},
		{"--list", "extra"},
		{"--list", "--list"},
		{"--list=yes"},
		{"--unknown"},
		{"--list", "--unknown-flag"},
		{"--delete", "--interface"},
		{"--delete", "--interface", "--yes"},
		{"--delete-client", "--interface", "wg0", "--id", "--json"},
		{"--add-client", "--interface", "wg0", "--interface", "wg1", "--id", "a", "--allowed-ips", "0.0.0.0/0"},
		{"--", "--list"},
		{"-"},
		{"--"},
		{"--=x"},
		{"--create", "--type", "wg", "--ip", "10.8.0.1/24", "--port", "51820", "--endpoint", "h", "--i1", "<r 1>"},
	}
	for _, args := range bad {
		if got := code(parseErr(args)); got != errs.Usage {
			t.Errorf("%q: code %d; want 2", args, got)
		}
	}
}

func TestEqualsForm(t *testing.T) {
	c, err := Parse([]string{"--create", "--type=awg3", "--ip=10.8.0.1/24,fd00:8::1/64", "--port=51820",
		"--endpoint=vpn.example.com", "--mtu=1280", "--dns=1.1.1.1,9.9.9.9", "--interface=awg7", "--i1=<r 32>"})
	if err != nil {
		t.Fatal(err)
	}
	want := Command{
		Action:    ActCreate,
		Type:      awg.TypeAWG3,
		Interface: "awg7",
		IPs:       []netip.Prefix{netip.MustParsePrefix("10.8.0.1/24"), netip.MustParsePrefix("fd00:8::1/64")},
		Port:      51820,
		Endpoint:  "vpn.example.com",
		MTU:       1280,
		DNS:       []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("9.9.9.9")},
		I1:        "<r 32>",
	}
	if c.Action != want.Action || c.Type != want.Type || c.Interface != want.Interface ||
		!slices.Equal(c.IPs, want.IPs) || c.Port != want.Port || c.Endpoint != want.Endpoint ||
		c.MTU != want.MTU || !slices.Equal(c.DNS, want.DNS) || c.I1 != want.I1 {
		t.Fatalf("got %+v\nwant %+v", *c, want)
	}
	for _, f := range []string{"type", "ip", "port", "endpoint", "mtu", "dns", "interface", "i1"} {
		if !c.Has(f) {
			t.Errorf("Has(%q) = false", f)
		}
	}
	if c.Has("id") {
		t.Error("Has(id) = true")
	}
}

func TestClientFlags(t *testing.T) {
	c, err := Parse([]string{"--add-client", "--interface", "wg0", "--id", "phone-sergei",
		"--allowed-ips", "0.0.0.0/0, ::/0", "--psk", "--qr", "--amnezia-key", "--ip", "10.8.0.9/32,fd00:8::9/128", "--endpoint", "2001:db8::1",
		"--dns", "8.8.8.8,2001:4860:4860::8888"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Action != ActAddClient || c.ID != "phone-sergei" || !c.PSK || !c.QR || !c.AmneziaKey || c.Endpoint != "2001:db8::1" ||
		!slices.Equal(c.DNS, []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("2001:4860:4860::8888")}) ||
		!slices.Equal(c.AllowedIPs, []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")}) ||
		!slices.Equal(c.IPs, []netip.Prefix{netip.MustParsePrefix("10.8.0.9/32"), netip.MustParsePrefix("fd00:8::9/128")}) {
		t.Fatalf("got %+v", *c)
	}
	c, err = Parse([]string{"--list", "--ip", "10.8.0.5", "--json", "--type", "wg", "--port", "51820"})
	if err != nil {
		t.Fatal(err)
	}
	if !c.JSON || c.Type != awg.TypeWG || c.Port != 51820 ||
		!slices.Equal(c.IPs, []netip.Prefix{netip.MustParsePrefix("10.8.0.5/32")}) {
		t.Fatalf("got %+v", *c)
	}
}

// SPEC 4.1: --help и --version.
func TestHelpVersion(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"--list", "--help"}, {"--help", "--bogus", "-x"}} {
		c, err := Parse(args)
		if err != nil || !c.Help {
			t.Errorf("%q: %+v, %v", args, c, err)
		}
	}
	c, err := Parse([]string{"--version"})
	if err != nil || !c.Version {
		t.Errorf("--version: %+v, %v", c, err)
	}
	if got := code(parseErr([]string{"--version", "--list"})); got != errs.Usage {
		t.Errorf("--version --list: code %d; want 2", got)
	}
	if !strings.Contains(Usage(), "--add-client") || !strings.Contains(Usage(), "--allowed-ips") {
		t.Error("usage text is incomplete")
	}
	for _, p := range params {
		if !strings.Contains(Usage(), "  --"+p+" ") {
			t.Errorf("usage text does not describe --%s", p)
		}
	}
}

// SPEC 2.4: встроенная справка точно описывает исключения из требования root.
func TestUsageRootPrivileges(t *testing.T) {
	got := Usage()
	for _, want := range []string{
		"Not required for --help, --version, --doctor, or --udp-checker.",
		"--udp-listener requires root only for ports below 1024",
		"/proc/net/udp and /proc/net/udp6 are not readable",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("usage text does not contain %q", want)
		}
	}
}

// SPEC 4.4: форматы значений → код 3.
func TestValues(t *testing.T) {
	create := func(kv ...string) []string {
		m := map[string]string{"type": "awg2", "ip": "10.8.0.1/24", "port": "51820", "endpoint": "vpn.example.com"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		args := []string{"--create"}
		for _, k := range []string{"type", "ip", "port", "endpoint", "mtu", "dns", "interface", "i1"} {
			if v, ok := m[k]; ok {
				args = append(args, "--"+k, v)
			}
		}
		return args
	}
	add := func(kv ...string) []string {
		m := map[string]string{"interface": "wg0", "id": "phone", "allowed-ips": "0.0.0.0/0"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		args := []string{"--add-client"}
		for _, k := range []string{"interface", "id", "allowed-ips", "ip", "endpoint", "dns"} {
			if v, ok := m[k]; ok {
				args = append(args, "--"+k, v)
			}
		}
		return args
	}
	long := strings.Repeat("a", 64)
	cases := []struct {
		args []string
		want int
	}{
		{create(), 0},
		{create("type", "foo"), 3},
		{create("type", "AWG2"), 3},
		{create("interface", "wg0"), 0},
		{create("interface", "a_b.c=d+e-f"), 0},
		{create("interface", "abcdefghijklmno"), 0},  // 15
		{create("interface", "abcdefghijklmnop"), 3}, // 16
		{create("interface", "wg 0"), 3},
		{create("interface", "wg/0"), 3},
		{create("interface", ""), 3},
		{create("interface", "."), 3},
		{create("interface", ".."), 3},
		{create("port", "1"), 0},
		{create("port", "65535"), 0},
		{create("port", "0"), 3},
		{create("port", "65536"), 3},
		{create("port", "abc"), 3},
		{create("port", "-1"), 3},
		{create("port", "+5"), 3},
		{create("port", ""), 3},
		{create("mtu", "576"), 0},
		{create("mtu", "9000"), 0},
		{create("mtu", "575"), 3},
		{create("mtu", "9001"), 3},
		{create("mtu", "1e3"), 3},
		{create("ip", "10.8.0.1/24,fd00:8::1/64"), 0},
		{create("ip", "fd00:8::1/64"), 0},
		{create("ip", "10.8.0.1"), 3},
		{create("ip", "10.8.0.0/24"), 3},   // адрес сети
		{create("ip", "10.8.0.255/24"), 3}, // broadcast
		{create("ip", "fd00:8::/64"), 3},   // адрес сети IPv6
		{create("ip", "10.8.0.3/30"), 3},   // broadcast /30
		{create("ip", "10.8.0.1/32"), 3},   // клиентам не остаётся адресов
		{create("ip", "fd00:8::1/128"), 3},
		{create("ip", "10.8.0.0/31"), 0}, // RFC 3021: оба адреса /31 допустимы
		{create("ip", "10.8.0.1/31"), 0},
		{create("ip", "fd00:8::/127"), 0}, // RFC 6164
		{create("ip", "fd00:8::1/127"), 0},
		{create("ip", "10.8.0.0/31,fd00:8::/127"), 0},
		{create("ip", "10.8.0.1/24,10.9.0.1/24"), 3}, // два IPv4
		{create("ip", "fd00::1/64,fd01::1/64"), 3},   // два IPv6
		{create("ip", "10.8.0.1/24,"), 3},            // пустой элемент
		{create("ip", "10.8.0.1/33"), 3},
		{create("ip", "::ffff:10.8.0.1/120"), 3},
		{create("endpoint", "1.2.3.4"), 0},
		{create("endpoint", "2001:db8::1"), 0},
		{create("endpoint", "vpn-1.example.com"), 0},
		{create("endpoint", "localhost"), 0},
		{create("endpoint", "bad_host"), 3},
		{create("endpoint", "host:51820"), 3},
		{create("endpoint", "-bad.com"), 3},
		{create("endpoint", "bad-.com"), 3},
		{create("endpoint", "1.2.3.256"), 3},
		{create("endpoint", long+".com"), 3},
		{create("endpoint", "[2001:db8::1]"), 3},
		{create("endpoint", ""), 3},
		{create("dns", "1.1.1.1,9.9.9.9"), 0},
		{create("dns", "1.1.1.1, 2606:4700:4700::1111"), 0},
		{create("dns", "1.1.1"), 3},
		{create("dns", ""), 3},
		{create("dns", "1.1.1.1/32"), 3},
		{create("i1", ""), 3},
		{add(), 0},
		{add("id", "phone-sergei_2.0"), 0},
		{add("id", long), 0},
		{add("id", long+"a"), 3},
		{add("id", "a b"), 3},
		{add("id", "a/b"), 3},
		{add("id", ""), 3},
		{add("ip", "10.8.0.2/32"), 0},
		{add("ip", "10.8.0.2/32,fd00:8::2/128"), 0},
		{add("ip", "10.8.0.2/24"), 3},
		{add("ip", "fd00:8::2/64"), 3},
		{add("ip", "10.8.0.2"), 3},
		{add("ip", "10.8.0.2/32,10.8.0.3/32"), 3},
		{add("allowed-ips", "0.0.0.0/0,::/0"), 0},
		{add("allowed-ips", "10.8.0.0/24"), 0},
		{add("allowed-ips", "0.0.0.0"), 3},
		{add("allowed-ips", ""), 3},
		{add("endpoint", "bad_host"), 3},
		{add("dns", "8.8.8.8, 2001:4860:4860::8888"), 0},
		{add("dns", "8.8.8"), 3},
		{add("dns", ""), 3},
		{add("dns", "8.8.8.8/32"), 3},
		{[]string{"--list", "--ip", "10.8.0.0/24"}, 0},
		{[]string{"--list", "--ip", "10.8.0.5"}, 0},
		{[]string{"--list", "--ip", "fd00::5,10.8.0.5"}, 0},
		{[]string{"--list", "--ip", "nope"}, 3},
		{[]string{"--list", "--port", "0"}, 3},
		{[]string{"--list", "--type", "x"}, 3},
		{[]string{"--list", "--interface", "bad/name"}, 3},
		{[]string{"--list-client", "--interface", "wg0", "--id", "bad id"}, 3},
	}
	for _, c := range cases {
		if got := code(parseErr(c.args)); got != c.want {
			t.Errorf("%q: code %d; want %d (%v)", c.args, got, c.want, parseErr(c.args))
		}
	}
}

// SPEC 4.4: значения флагов для --udp-listener и --udp-checker.
func TestUDPValues(t *testing.T) {
	listener := func(kv ...string) []string {
		m := map[string]string{"port": "51820"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		args := []string{"--udp-listener"}
		for _, k := range []string{"port", "timeout", "count"} {
			if v, ok := m[k]; ok {
				args = append(args, "--"+k, v)
			}
		}
		return args
	}
	checker := func(kv ...string) []string {
		m := map[string]string{"address": "203.0.113.1", "port": "51820"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		args := []string{"--udp-checker"}
		for _, k := range []string{"address", "port", "timeout", "count", "echo-size", "workers"} {
			if v, ok := m[k]; ok {
				args = append(args, "--"+k, v)
			}
		}
		return args
	}
	cases := []struct {
		args []string
		want int
	}{
		{listener(), 0},
		{listener("port", "51820:51822"), 0},
		{listener("port", "1:1024"), 0},
		{listener("port", "0"), 3},
		{listener("port", "65536"), 3},
		{listener("port", "51822:51820"), 3},
		{listener("port", "1:1025"), 3},
		{listener("port", "abc"), 3},
		// SPEC 4.3, 6.14: --timeout и --count неприменимы к listener;
		// общее время задаётся отдельно через --listen-duration.
		{listener("timeout", "2s"), 2},
		{listener("count", "3"), 2},
		{checker("timeout", "2s"), 0},
		{checker("timeout", "500ms"), 0},
		{checker("timeout", "0"), 3},
		{checker("timeout", "abc"), 3},
		{checker("count", "1"), 0},
		{checker("count", "100"), 0},
		{checker("count", "0"), 3},
		{checker("count", "101"), 3},
		{checker(), 0},
		{checker("port", "51820:51822"), 0},
		{checker("address", "2001:db8::1"), 0},
		{checker("address", "vpn.example.com"), 0},
		{checker("address", ""), 3},
		{checker("echo-size", "1"), 0},
		{checker("echo-size", "1400"), 0},
		{checker("echo-size", "0"), 3},
		{checker("echo-size", "1401"), 3},
		{checker("echo-size", ""), 3},
		{checker("workers", "1"), 0},
		{checker("workers", "100"), 0},
		{checker("workers", "0"), 3},
		{checker("workers", "101"), 3},
		{checker("workers", "abc"), 3},
		{checker("workers", ""), 3},
		{append(checker(), "--verbose"), 0},
		{append(listener(), "--verbose"), 0},
		// Недопустимые комбинации флагов.
		{append(listener(), "--address", "203.0.113.1"), 2},
		{append(listener(), "--workers", "2"), 2},
		{append(checker(), "--json"), 0},
	}
	for _, c := range cases {
		if got := code(parseErr(c.args)); got != c.want {
			t.Errorf("%q: code %d; want %d (%v)", c.args, got, c.want, parseErr(c.args))
		}
	}

	c, err := Parse(append(checker("workers", "100"), "--verbose"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Workers != 100 || !c.Verbose {
		t.Errorf("checker workers/verbose = %d/%v, want 100/true", c.Workers, c.Verbose)
	}
	c, err = Parse(append(listener(), "--verbose"))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Verbose {
		t.Error("listener verbose = false, want true")
	}
}

// Ошибки использования (2) проверяются раньше ошибок значений (3).
func TestUsageBeforeValues(t *testing.T) {
	args := []string{"--delete", "--interface", "bad/name", "--json"}
	if got := code(parseErr(args)); got != errs.Usage {
		t.Errorf("code %d; want 2", got)
	}
}

// SPEC 4.4, 7.1 V-06: --i1 не длиннее 2048 символов (amneziawg-tools#69), иначе код 3.
func TestI1Length(t *testing.T) {
	base := []string{"--create", "--type", "awg2", "--ip", "10.8.0.1/24", "--port", "51820", "--endpoint", "h.example"}
	at := "<b 0x" + strings.Repeat("ab", 1021) + ">" // 2048 символов
	if len(at) != 2048 {
		t.Fatalf("test string has %d characters", len(at))
	}
	c, err := Parse(append(base, "--i1", at))
	if err != nil {
		t.Fatalf("--i1 of 2048 characters: %v", err)
	}
	if c.I1 != at {
		t.Fatal("--i1 value changed")
	}
	over := "<b 0x" + strings.Repeat("ab", 1020) + "><t>" // 2049 символов
	err = parseErr(append(base, "--i1", over))
	if got := code(err); got != errs.Invalid {
		t.Fatalf("--i1 of 2049 characters: code %d; want 3", got)
	}
	if !strings.Contains(err.Error(), "2048") {
		t.Errorf("error %q does not mention the limit", err)
	}
}

// SPEC 4.4, 7.1 V-05: --i1 проверяется по грамматике CPS → код 3.
func TestI1Syntax(t *testing.T) {
	base := []string{"--create", "--type", "awg", "--ip", "10.8.0.1/24", "--port", "51820", "--endpoint", "h.example"}
	for _, v := range []string{"<b 0xf6ab3267fa><r 16>", "<t><rc 10><rd 5>"} {
		if _, err := Parse(append(base, "--i1", v)); err != nil {
			t.Errorf("--i1 %q: %v", v, err)
		}
	}
	for _, v := range []string{"<x>", "<b 0xabc>", "<r 1001>", "text", "<b 0x00"} {
		if got := code(parseErr(append(base, "--i1", v))); got != errs.Invalid {
			t.Errorf("--i1 %q: code %d; want 3", v, got)
		}
	}
}

// SPEC 4.3, 4.4, 6.12: --mimic — профили мимикрии для create/add-client.
func TestMimicFlag(t *testing.T) {
	create := []string{"--create", "--type", "awg", "--ip", "10.8.0.1/24", "--port", "51820", "--endpoint", "h.example"}

	// Разбор: create и add-client, значение сохраняется.
	c, err := Parse(append(create, "--mimic", "dns"))
	if err != nil || c.Mimic != "dns" || !c.Has("mimic") {
		t.Fatalf("create --mimic dns: c=%+v err=%v", c, err)
	}
	c, err = Parse([]string{"--add-client", "--interface", "awg0", "--id", "phone", "--allowed-ips", "0.0.0.0/0", "--mimic=stun"})
	if err != nil || c.Mimic != "stun" {
		t.Fatalf("add-client --mimic=stun: c=%+v err=%v", c, err)
	}

	// Только awg* → код 2.
	if got := code(parseErr(append([]string{"--create", "--type", "wg", "--ip", "10.8.0.1/24", "--port", "51820", "--endpoint", "h"}, "--mimic", "dns"))); got != errs.Usage {
		t.Fatalf("--type wg --mimic: code %d; want 2", got)
	}
	// Несовместим с --i1 (SPEC 6.12) → код 2.
	if got := code(parseErr(append(create, "--mimic", "dns", "--i1", "<r 4>"))); got != errs.Usage {
		t.Fatalf("--mimic + --i1: code %d; want 2", got)
	}
	// Недопустим для прочих действий → код 2.
	if got := code(parseErr([]string{"--list", "--mimic", "dns"})); got != errs.Usage {
		t.Fatalf("--list --mimic: code %d; want 2", got)
	}
	// Неизвестный профиль → код 3.
	for _, p := range []string{"quic", "bogus", ""} {
		if got := code(parseErr(append(create, "--mimic", p))); got != errs.Invalid {
			t.Fatalf("--mimic %q: code %d; want 3", p, got)
		}
	}
}

// SPEC 4.3: --keenetic — флаг дополнительного вывода для --add-client.
func TestKeeneticFlag(t *testing.T) {
	c, err := Parse([]string{"--add-client", "--interface", "wg0", "--id", "phone", "--allowed-ips", "0.0.0.0/0", "--keenetic"})
	if err != nil || !c.Keenetic {
		t.Fatalf("add-client --keenetic: c=%+v err=%v", c, err)
	}
	c, err = Parse([]string{"--add-client", "--interface", "wg0", "--id", "phone", "--allowed-ips", "0.0.0.0/0"})
	if err != nil || c.Keenetic {
		t.Fatalf("without --keenetic: c=%+v err=%v", c, err)
	}
	if got := code(parseErr([]string{"--create", "--type", "wg", "--ip", "10.8.0.1/24", "--port", "51820", "--endpoint", "h", "--keenetic"})); got != errs.Usage {
		t.Fatalf("create --keenetic: code %d; want 2", got)
	}
}

// SPEC 4.3, 6.14: справка не предлагает для --udp-listener флаги, которые он не принимает.
func TestUsageListenerSynopsis(t *testing.T) {
	found := false
	for _, line := range strings.Split(Usage(), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "--udp-listener" || fields[1] != "--port" {
			continue
		}
		found = true
		for _, flag := range []string{"--timeout", "--count"} {
			if strings.Contains(line, flag) {
				t.Errorf("usage synopsis offers %s for --udp-listener: %q", flag, line)
			}
		}
	}
	if !found {
		t.Fatal("usage text has no --udp-listener synopsis line")
	}
}
