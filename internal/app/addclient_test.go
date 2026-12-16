package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/amnezia"
	"github.com/snmp161/krot/internal/awg"
	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/execx"
	"github.com/snmp161/krot/internal/keys"
	"github.com/snmp161/krot/internal/qr"
)

// assertOnlyPeerOps — SPEC 6.10, 8.2: клиентские операции не вызывают ничего, кроме
// `wg|awg show ...` и точечных `wg|awg set <if> peer ...`. Этот тест нельзя ослаблять.
func assertOnlyPeerOps(t *testing.T, e *env, tool, iface string) {
	t.Helper()
	for _, c := range e.fake.Calls {
		ok := c.Name == tool && len(c.Args) > 0 &&
			(c.Args[0] == "show" || (len(c.Args) >= 4 && c.Args[0] == "set" && c.Args[1] == iface && c.Args[2] == "peer"))
		if !ok {
			t.Fatalf("SPEC 6.10 violated: client operation called %q (all calls: %q)", c.String(), e.fake.CommandLines())
		}
	}
}

func setupAWG0(t *testing.T, e *env, up bool) string {
	t.Helper()
	path := e.awgConf("awg0")
	e.write(path, fixture(t, "awg0_two_clients.conf"))
	if up {
		e.fake.On("awg show interfaces", "awg0\n")
	} else {
		e.fake.On("awg show interfaces", "")
	}
	return path
}

// splitOutput отделяет клиентский конфиг от QR-кода.
func clientConfig(t *testing.T, out string) *conf.Config {
	t.Helper()
	if i := strings.Index(out, "\n\n\n"); i >= 0 {
		out = out[:i+1]
	}
	return conf.Parse([]byte(out))
}

// checkClient проверяет клиентский конфиг по SPEC 6.5 и соответствие peer'у на сервере.
func checkClient(t *testing.T, server *conf.Config, client *conf.Config, id string, wantAddrs []string,
	endpoint, allowed string, psk bool) {
	t.Helper()
	sifc, _ := server.Interface()
	cifc, ok := client.Interface()
	if !ok {
		t.Fatal("client config has no [Interface]")
	}
	cpriv, err := keys.ParseKey(cifc.Get("PrivateKey"))
	if err != nil {
		t.Fatalf("client PrivateKey: %v", err)
	}
	cpub, _ := cpriv.Public()
	if got := cifc.List("Address"); !slices.Equal(got, wantAddrs) {
		t.Fatalf("client Address = %q; want %q", got, wantAddrs)
	}
	if m := sifc.Get("MTU"); cifc.Get("MTU") != m {
		t.Fatalf("client MTU = %q; want %q", cifc.Get("MTU"), m)
	}
	if dns := sifc.Meta["dns"]; dns != "" && strings.Join(cifc.List("DNS"), ",") != dns {
		t.Fatalf("client DNS = %q; want %q", cifc.List("DNS"), dns)
	}
	// SPEC 7.5: все AWG-параметры сервера — без изменений.
	for _, kv := range sifc.Keys {
		if k, ok := awg.CanonicalKey(kv.Key); ok && cifc.Get(k) != kv.Value {
			t.Fatalf("client %s = %q; want %q", k, cifc.Get(k), kv.Value)
		}
	}
	peers := client.Peers()
	if len(peers) != 1 {
		t.Fatalf("client config has %d peers", len(peers))
	}
	cp := peers[0]
	spriv, _ := keys.ParseKey(sifc.Get("PrivateKey"))
	spub, _ := spriv.Public()
	if cpub == spub {
		t.Fatal("client key equals the server key")
	}
	if cp.PublicKey() != spub.String() || cp.Get("Endpoint") != endpoint || strings.Join(cp.AllowedIPs(), ",") != allowed ||
		cp.Get("PersistentKeepalive") != "25" {
		t.Fatalf("client [Peer] = %+v", cp.Keys)
	}
	sp, ok := server.PeerByID(id)
	if !ok {
		t.Fatalf("server has no peer %s", id)
	}
	if sp.PublicKey() != cpub.String() || !slices.Equal(sp.AllowedIPs(), wantAddrs) || sp.Created != "2026-10-17T03:00:00Z" || sp.Locked {
		t.Fatalf("server peer = %+v", sp)
	}
	if psk != (sp.PresharedKey() != "") || cp.PresharedKey() != sp.PresharedKey() {
		t.Fatalf("PresharedKey: client %q server %q (want psk=%v)", cp.PresharedKey(), sp.PresharedKey(), psk)
	}
}

// SPEC 6.5: интерфейс поднят — peer пишется в конфиг и применяется вживую через `awg set`.
func TestAddClientLive(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	e.fake.Handler = func(c execx.Call) *execx.Response {
		if c.Name != "awg" || len(c.Args) < 2 || c.Args[0] != "set" {
			return nil
		}
		// PSK передаётся через /dev/stdin и не попадает в аргументы (SPEC 6.5 п.5).
		i := slices.Index(c.Args, "preshared-key")
		if i < 0 {
			t.Errorf("no preshared-key in %q", c.String())
			return nil
		}
		if got := c.Args[i+1]; got != "/dev/stdin" {
			t.Errorf("preshared-key path = %q; want /dev/stdin", got)
		}
		cfg := conf.Parse([]byte(e.read(path)))
		if p, ok := cfg.PeerByID("tablet"); !ok || c.Stdin != p.PresharedKey()+"\n" {
			t.Errorf("stdin does not match the configured PSK")
		}
		return nil
	}
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0,::/0", "--psk")
	server := conf.Parse([]byte(e.read(path)))
	checkClient(t, server, clientConfig(t, e.stdout.String()), "tablet",
		[]string{"10.8.0.4/32", "fd00:8::3/128"}, "vpn.example.com:51820", "0.0.0.0/0,::/0", true)

	sp, _ := server.PeerByID("tablet")
	want := "awg set awg0 peer " + sp.PublicKey() + " allowed-ips 10.8.0.4/32,fd00:8::3/128 preshared-key /dev/stdin"
	if !e.called(want) {
		t.Fatalf("live call missing: want %q, calls %q", want, e.fake.CommandLines())
	}
	if strings.Contains(strings.Join(e.fake.CommandLines(), "\n"), sp.PresharedKey()) {
		t.Fatal("PSK leaked into a command line")
	}
	assertOnlyPeerOps(t, e, "awg", "awg0")
	golden(t, "add_client_live.golden", e.stdout.String())
	golden(t, "add_client_live_server.golden", e.read(path))
}

// SPEC 6.5: интерфейс не поднят — только запись в конфиг.
func TestAddClientDown(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, false)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "10.8.0.0/24")
	if e.calledPrefix("awg set") {
		t.Fatalf("live call on a down interface: %q", e.fake.CommandLines())
	}
	server := conf.Parse([]byte(e.read(path)))
	checkClient(t, server, clientConfig(t, e.stdout.String()), "tablet",
		[]string{"10.8.0.4/32", "fd00:8::3/128"}, "vpn.example.com:51820", "10.8.0.0/24", false)
	assertOnlyPeerOps(t, e, "awg", "awg0")
}

// SPEC 6.5, 7.5: клиентский конфиг для каждого типа содержит все AWG-параметры сервера.
func TestAddClientTypes(t *testing.T) {
	for _, typ := range []string{"wg", "awg", "awg_i1", "awg2", "awg3"} {
		t.Run(typ, func(t *testing.T) {
			e := newEnv(t)
			e.app.Rand = seededRand(2) // фикстуры сгенерированы с seed 1: ключ клиента должен отличаться
			name := "awg0"
			path := e.awgConf(name)
			tool := "awg"
			if typ == "wg" {
				name, path, tool = "wg0", e.wgConf("wg0"), "wg"
			}
			e.write(path, fixture(t, "create_"+typ+".golden"))
			e.fake.On(tool+" show interfaces", name+"\n")
			e.mustRun(0, "--add-client", "--interface", name, "--id", "c1", "--allowed-ips", "0.0.0.0/0")
			server := conf.Parse([]byte(e.read(path)))
			ifc, _ := server.Interface()
			addr := "10.8.0.2/32"
			if typ == "wg" {
				addr = "10.9.0.2/32"
			}
			want := []string{addr}
			if len(ifc.List("Address")) == 2 {
				want = append(want, "fd00:8::2/128")
			}
			checkClient(t, server, clientConfig(t, e.stdout.String()), "c1", want, "vpn.example.com:51820", "0.0.0.0/0", false)
			assertOnlyPeerOps(t, e, tool, name)
			golden(t, "add_client_"+typ+".golden", e.stdout.String())
		})
	}
}

// SPEC 6.5 п.1: интерфейс существует (4), --id уникален с учётом заблокированных (5).
func TestAddClientIDConflicts(t *testing.T) {
	e := newEnv(t)
	e.mustRun(errs.NotFound, "--add-client", "--interface", "awg0", "--id", "x", "--allowed-ips", "0.0.0.0/0")
	path := setupAWG0(t, e, true)
	orig := e.read(path)
	for _, id := range []string{"phone-sergei", "laptop-old"} {
		e.mustRun(errs.Conflict, "--add-client", "--interface", "awg0", "--id", id, "--allowed-ips", "0.0.0.0/0")
		if e.read(path) != orig || e.calledPrefix("awg set") {
			t.Fatalf("%s: config changed or live call made", id)
		}
	}
}

// SPEC 6.5 п.2: адреса, заданные вручную.
func TestAddClientManualIP(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, false)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "m1", "--allowed-ips", "0.0.0.0/0", "--ip", "10.8.0.10/32")
	if p, _ := conf.Parse([]byte(e.read(path))).PeerByID("m1"); !slices.Equal(p.AllowedIPs(), []string{"10.8.0.10/32"}) {
		t.Fatalf("AllowedIPs = %q", p.AllowedIPs())
	}
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "m2", "--allowed-ips", "0.0.0.0/0", "--ip", "10.8.0.11/32,fd00:8::11/128")
	if p, _ := conf.Parse([]byte(e.read(path))).PeerByID("m2"); !slices.Equal(p.AllowedIPs(), []string{"10.8.0.11/32", "fd00:8::11/128"}) {
		t.Fatalf("AllowedIPs = %q", p.AllowedIPs())
	}
	before := e.read(path)
	for _, ip := range []string{
		"10.8.0.2/32",   // занят активным клиентом
		"10.8.0.3/32",   // занят заблокированным клиентом
		"10.8.0.10/32",  // занят только что добавленным
		"fd00:8::2/128", // занят
		"10.8.0.1/32",   // адрес сервера
		"10.8.0.0/32",   // адрес сети
		"10.8.0.255/32", // broadcast
		"10.9.0.5/32",   // вне подсети
		"fd00:9::5/128", // вне подсети
		"fd00:8::/128",  // адрес сети IPv6
	} {
		e.mustRun(errs.Conflict, "--add-client", "--interface", "awg0", "--id", "x", "--allowed-ips", "0.0.0.0/0", "--ip", ip)
	}
	e.mustRun(errs.Invalid, "--add-client", "--interface", "awg0", "--id", "x", "--allowed-ips", "0.0.0.0/0", "--ip", "10.8.0.20/24")
	if e.read(path) != before {
		t.Fatal("config changed by rejected add-client")
	}
}

// SPEC 6.5 п.2: свободных адресов нет — код 5.
func TestAddClientExhausted(t *testing.T) {
	e := newEnv(t)
	path := e.wgConf("wg0")
	e.write(path, strings.Replace(fixture(t, "wg0_empty.conf"), "10.9.0.1/24", "10.9.0.1/30", 1))
	e.mustRun(0, "--add-client", "--interface", "wg0", "--id", "a", "--allowed-ips", "0.0.0.0/0")
	e.mustRun(errs.Conflict, "--add-client", "--interface", "wg0", "--id", "b", "--allowed-ips", "0.0.0.0/0")
}

// SPEC 6.5 п.6: живое применение не удалось — конфиг откатывается, код 1.
func TestAddClientRollback(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	orig := e.read(path)
	e.fake.Fail("awg set", 1, "Unable to modify interface: Protocol not supported")
	e.mustRun(errs.Internal, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0", "--psk")
	if e.read(path) != orig {
		t.Fatal("config not rolled back")
	}
	if strings.Contains(e.stdout.String(), "PrivateKey") {
		t.Fatal("client config printed although the client was not added")
	}
	assertOnlyPeerOps(t, e, "awg", "awg0")
}

// SPEC 4.3, 5.3, 6.5: чужой конфиг без krot:endpoint — нужен --endpoint (иначе 3);
// --endpoint переопределяет endpoint только для этого клиента.
func TestAddClientEndpoint(t *testing.T) {
	e := newEnv(t)
	path := e.wgConf("office")
	e.write(path, fixture(t, "foreign_wg.conf"))
	e.mustRun(errs.Invalid, "--add-client", "--interface", "office", "--id", "n1", "--allowed-ips", "0.0.0.0/0")
	if !strings.Contains(e.stderr.String(), "--endpoint") || e.read(path) != fixture(t, "foreign_wg.conf") {
		t.Fatalf("stderr %q", e.stderr)
	}
	e.mustRun(0, "--add-client", "--interface", "office", "--id", "n1", "--allowed-ips", "0.0.0.0/0", "--endpoint", "198.51.100.7")
	server := conf.Parse([]byte(e.read(path)))
	checkClient(t, server, clientConfig(t, e.stdout.String()), "n1",
		[]string{"10.9.0.4/32", "fd00:9::3/128"}, "198.51.100.7:51821", "0.0.0.0/0", false)
	// Чужие строки сохранены, peer дописан в конец (SPEC 5.3).
	if !strings.HasPrefix(e.read(path), fixture(t, "foreign_wg.conf")) {
		t.Fatal("foreign lines changed")
	}
	if ifc, _ := server.Interface(); len(ifc.Meta) != 0 {
		t.Fatal("--endpoint must not be written to the server config")
	}

	e = newEnv(t)
	path = setupAWG0(t, e, false)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "v6", "--allowed-ips", "::/0", "--endpoint", "2001:db8::1")
	if p := clientConfig(t, e.stdout.String()).Peers()[0]; p.Get("Endpoint") != "[2001:db8::1]:51820" {
		t.Fatalf("Endpoint = %q", p.Get("Endpoint"))
	}
	if ifc, _ := conf.Parse([]byte(e.read(path))).Interface(); ifc.Meta["endpoint"] != "vpn.example.com" {
		t.Fatal("server endpoint changed")
	}
}

// SPEC 6.5 T73: --qr заменяет стандартный конфиг QR-кодом; переполнение — код 3 до изменений.
func TestAddClientQR(t *testing.T) {
	e := newEnv(t)
	setupAWG0(t, e, false)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "q1", "--allowed-ips", "0.0.0.0/0", "--qr")
	out := e.stdout.String()
	if strings.Contains(out, "[Interface]") || !strings.Contains(out, "PersistentKeepalive = 25\n\n") || !strings.Contains(out, "█") {
		t.Fatalf("QR-only output is wrong:\n%s", out)
	}

	e = newEnv(t)
	path := e.awgConf("awg0")
	big := strings.Replace(fixture(t, "create_awg_i1.golden"), "<b 0xf6ab3267fa><r 16>", "<b 0x"+strings.Repeat("ab", 1500)+">", 1)
	e.write(path, big)
	e.fake.On("awg show interfaces", "awg0\n")
	e.mustRun(errs.Invalid, "--add-client", "--interface", "awg0", "--id", "q2", "--allowed-ips", "0.0.0.0/0", "--qr")
	if e.stdout.Len() != 0 || !strings.Contains(e.stderr.String(), "config too large for QR") {
		t.Fatalf("stdout %q\nstderr %q", e.stdout, e.stderr)
	}
	if got := e.read(path); got != big {
		t.Fatal("server config changed after QR validation failure")
	}
	if _, ok := conf.Parse([]byte(e.read(path))).PeerByID("q2"); ok {
		t.Fatal("client was added despite QR validation failure")
	}
	for _, call := range e.fake.CommandLines() {
		if strings.HasPrefix(call, "awg set ") {
			t.Fatalf("peer was applied despite QR validation failure: %q", call)
		}
	}

	// После устранения причины тот же ID можно добавить повторно, без конфликта 5.
	e.write(path, fixture(t, "create_awg_i1.golden"))
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "q2", "--allowed-ips", "0.0.0.0/0", "--qr")
	if _, ok := conf.Parse([]byte(e.read(path))).PeerByID("q2"); !ok {
		t.Fatal("client was not added after the oversized I1 was removed")
	}
}

// splitKey отделяет клиентский конфиг от того, что выведено после него, начиная со строки vpn://.
func splitKey(t *testing.T, out string) (cfg, rest string) {
	t.Helper()
	i := strings.Index(out, "\nvpn://")
	if i < 0 {
		t.Fatalf("no vpn:// key after the config:\n%s", out)
	}
	return out[:i], out[i+1:]
}

// SPEC 6.5 п.7 T73: --amnezia-key заменяет стандартный конфиг ключом AmneziaVPN;
// с --qr — затем пустая строка и QR-код текста конфига (не ключа).
func TestAddClientAmneziaKey(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "k1", "--allowed-ips", "0.0.0.0/0", "--amnezia-key")
	cfg, rest := splitKey(t, e.stdout.String())
	if cfg != "" {
		t.Fatalf("plain config must be omitted:\n%s", cfg)
	}
	decoded := decodeAmneziaKey(t, strings.TrimSuffix(rest, "\n"))
	if want := amnezia.Key(decoded) + "\n"; rest != want {
		t.Fatalf("after the config:\n%q\nwant:\n%q", rest, want)
	}
	checkClient(t, conf.Parse([]byte(e.read(path))), conf.Parse([]byte(decoded)), "k1",
		[]string{"10.8.0.4/32", "fd00:8::3/128"}, "vpn.example.com:51820", "0.0.0.0/0", false)
	assertOnlyPeerOps(t, e, "awg", "awg0")

	// --qr: ключ, затем QR-код конфига.
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "k2", "--allowed-ips", "0.0.0.0/0", "--psk", "--amnezia-key", "--qr")
	cfg, _ = splitKey(t, e.stdout.String())
	if cfg != "" {
		t.Fatalf("plain config must be omitted:\n%s", cfg)
	}
	decoded = decodeAmneziaKey(t, strings.TrimSuffix(rest, "\n"))
	code, err := qr.Render(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if want := "\n" + rest + "\n" + code; e.stdout.String() != want {
		t.Fatalf("output:\n%s\nwant:\n%s", e.stdout, want)
	}
	assertOnlyPeerOps(t, e, "awg", "awg0")

	// Без флага ключа нет.
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "k3", "--allowed-ips", "0.0.0.0/0", "--qr")
	if strings.Contains(e.stdout.String(), "vpn://") {
		t.Fatalf("vpn:// key without --amnezia-key:\n%s", e.stdout)
	}
}

// SPEC 6.5: ключ выдаётся для всех типов, включая wg.
func TestAddClientAmneziaKeyWG(t *testing.T) {
	e := newEnv(t)
	path := e.wgConf("wg0")
	e.write(path, fixture(t, "create_wg.golden"))
	e.fake.On("wg show interfaces", "")
	e.mustRun(0, "--add-client", "--interface", "wg0", "--id", "c1", "--allowed-ips", "0.0.0.0/0", "--amnezia-key")
	cfg, rest := splitKey(t, e.stdout.String())
	if cfg != "" {
		t.Fatalf("plain config must be omitted:\n%s", cfg)
	}
	decoded := decodeAmneziaKey(t, strings.TrimSuffix(rest, "\n"))
	if rest != amnezia.Key(decoded)+"\n" {
		t.Fatalf("after the config:\n%q", rest)
	}
	assertOnlyPeerOps(t, e, "wg", "wg0")
}

// SPEC 6.5: при переполнении QR конфиг, AmneziaVPN-ключ и Keenetic не выводятся,
// а серверный конфиг не изменяется.
func TestAddClientAmneziaKeyQRTooLarge(t *testing.T) {
	e := newEnv(t)
	path := e.awgConf("awg0")
	big := strings.Replace(fixture(t, "create_awg_i1.golden"), "<b 0xf6ab3267fa><r 16>", "<b 0x"+strings.Repeat("ab", 1500)+">", 1)
	e.write(path, big)
	e.mustRun(errs.Invalid, "--add-client", "--interface", "awg0", "--id", "q2", "--allowed-ips", "0.0.0.0/0", "--amnezia-key", "--qr", "--keenetic")
	if e.stdout.Len() != 0 || !strings.Contains(e.stderr.String(), "config too large for QR") {
		t.Fatalf("stdout %q\nstderr %q", e.stdout, e.stderr)
	}
	if got := e.read(path); got != big {
		t.Fatal("server config changed after QR validation failure")
	}
	if _, ok := conf.Parse([]byte(e.read(path))).PeerByID("q2"); ok {
		t.Fatal("client was added despite QR validation failure")
	}
}

// SPEC 6.5: DNS клиентского конфига — --dns, иначе # krot:dns, иначе DNS из [Interface] сервера;
// если нет ничего — строки DNS нет. --dns в конфиг сервера не пишется.
func TestAddClientDNS(t *testing.T) {
	// В чужой конфиг (без # krot:) добавлены две строки DNS.
	foreignDNS := strings.Replace(fixture(t, "foreign_wg.conf"), "ListenPort = 51821\n",
		"ListenPort = 51821\nDNS = 10.9.0.1\nDNS = fd00:9::1, 9.9.9.9   # resolvers\n", 1)
	// В конфиг krot с # krot:dns добавлена строка DNS в [Interface].
	krotDNS := strings.Replace(fixture(t, "awg0_two_clients.conf"), "[Interface]\n", "[Interface]\nDNS = 10.8.0.1\n", 1)
	if foreignDNS == fixture(t, "foreign_wg.conf") || krotDNS == fixture(t, "awg0_two_clients.conf") {
		t.Fatal("fixtures changed: DNS lines were not inserted")
	}

	cases := []struct {
		name    string
		awg     bool
		server  string
		args    []string
		wantDNS string // "" — строки DNS нет
	}{
		{"flag overrides krot:dns", true, fixture(t, "awg0_two_clients.conf"),
			[]string{"--dns", "8.8.8.8,2001:4860:4860::8888"}, "8.8.8.8, 2001:4860:4860::8888"},
		{"krot:dns", true, fixture(t, "awg0_two_clients.conf"), nil, "1.1.1.1, 9.9.9.9"},
		{"krot:dns wins over server DNS", true, krotDNS, nil, "1.1.1.1, 9.9.9.9"},
		{"server DNS", false, foreignDNS, []string{"--endpoint", "198.51.100.7"}, "10.9.0.1, fd00:9::1, 9.9.9.9"},
		{"flag overrides server DNS", false, foreignDNS, []string{"--endpoint", "198.51.100.7", "--dns", "1.0.0.1"}, "1.0.0.1"},
		{"no DNS anywhere", false, fixture(t, "foreign_wg.conf"), []string{"--endpoint", "198.51.100.7"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			name, path, tool := "office", e.wgConf("office"), "wg"
			if c.awg {
				name, path, tool = "awg0", e.awgConf("awg0"), "awg"
			}
			e.write(path, c.server)
			e.fake.On(tool+" show interfaces", name+"\n")
			args := append([]string{"--add-client", "--interface", name, "--id", "d1", "--allowed-ips", "0.0.0.0/0"}, c.args...)
			e.mustRun(0, args...)
			out := e.stdout.String()
			cifc, _ := clientConfig(t, out).Interface()
			if got := cifc.Get("DNS"); got != c.wantDNS {
				t.Fatalf("client DNS = %q; want %q\n%s", got, c.wantDNS, out)
			}
			if c.wantDNS == "" && strings.Contains(out, "DNS") {
				t.Fatalf("client config must have no DNS line:\n%s", out)
			}
			// Конфиг сервера: прежние строки байт-в-байт, дописан только peer.
			if !strings.HasPrefix(e.read(path), c.server) {
				t.Fatalf("server config changed:\n%s", e.read(path))
			}
			assertOnlyPeerOps(t, e, tool, name)
		})
	}
}

// SPEC 7.5: при повторяющемся AWG-ключе в клиентский конфиг попадает последнее значение.
func TestAddClientDuplicateAWGKeyUsesLast(t *testing.T) {
	e := newEnv(t)
	path := e.awgConf("awg0")
	base := fixture(t, "create_awg_i1.golden")
	server := strings.Replace(base, "Jc = 12\n", "Jc = 12\nJc = 99\n", 1)
	if server == base {
		t.Fatal("fixture changed: Jc was not duplicated")
	}
	e.write(path, server)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "duplicate", "--allowed-ips", "0.0.0.0/0")

	out := e.stdout.String()
	cifc, _ := clientConfig(t, out).Interface()
	if got := cifc.Get("Jc"); got != "99" || strings.Count(out, "Jc = ") != 1 {
		t.Fatalf("client must contain only the last Jc value; got %q:\n%s", got, out)
	}
	if !strings.HasPrefix(e.read(path), server) {
		t.Fatal("server AWG keys must remain unchanged")
	}
}

// SPEC 6.5: ListenPort чужого конфига должен быть целым 1..65535, иначе код 3 до изменений.
func TestAddClientInvalidListenPort(t *testing.T) {
	for _, port := range []string{"-1", "0", "70000", "abc"} {
		e := newEnv(t)
		cfg := strings.Replace(fixture(t, "foreign_wg.conf"), "ListenPort = 51821", "ListenPort = "+port, 1)
		e.write(e.wgConf("office"), cfg)
		e.mustRun(errs.Invalid, "--add-client", "--interface", "office", "--id", "x", "--allowed-ips", "0.0.0.0/0", "--endpoint", "198.51.100.7")
		if !strings.Contains(e.stderr.String(), "ListenPort") {
			t.Fatalf("port %q: stderr = %q", port, e.stderr)
		}
		if len(conf.Parse([]byte(e.read(e.wgConf("office")))).Peers()) != 2 {
			t.Fatalf("port %q: config changed", port)
		}
	}
}

// SPEC 6.5: в /31 и /127 клиент получает второй адрес подсети; второго клиента добавить некуда (5).
func TestAddClientPointToPoint(t *testing.T) {
	p2p := strings.Replace(fixture(t, "wg0_empty.conf"), "Address = 10.9.0.1/24\n", "Address = 10.9.0.0/31, fd00:9::1/127\n", 1)
	if p2p == fixture(t, "wg0_empty.conf") {
		t.Fatal("fixture changed: Address was not replaced")
	}

	e := newEnv(t)
	path := e.wgConf("wg0")
	e.write(path, p2p)
	e.fake.On("wg show interfaces", "wg0\n")
	e.mustRun(0, "--add-client", "--interface", "wg0", "--id", "a", "--allowed-ips", "0.0.0.0/0,::/0")
	checkClient(t, conf.Parse([]byte(e.read(path))), clientConfig(t, e.stdout.String()), "a",
		[]string{"10.9.0.1/32", "fd00:9::/128"}, "203.0.113.1:51821", "0.0.0.0/0,::/0", false)
	assertOnlyPeerOps(t, e, "wg", "wg0")
	e.mustRun(errs.Conflict, "--add-client", "--interface", "wg0", "--id", "b", "--allowed-ips", "0.0.0.0/0")

	// Вручную: второй адрес подсети допустим, адрес сервера — нет.
	e = newEnv(t)
	path = e.wgConf("wg0")
	e.write(path, p2p)
	e.fake.On("wg show interfaces", "")
	e.mustRun(errs.Conflict, "--add-client", "--interface", "wg0", "--id", "m", "--allowed-ips", "0.0.0.0/0", "--ip", "10.9.0.0/32")
	e.mustRun(0, "--add-client", "--interface", "wg0", "--id", "m", "--allowed-ips", "10.9.0.0/24", "--ip", "10.9.0.1/32,fd00:9::/128")
	if p, ok := conf.Parse([]byte(e.read(path))).PeerByID("m"); !ok || !slices.Equal(p.AllowedIPs(), []string{"10.9.0.1/32", "fd00:9::/128"}) {
		t.Fatalf("peer m: %v %v", p, ok)
	}
}

// SPEC 6.5: peer со широкими AllowedIPs (site-to-site, чужой конфиг) не блокирует выдачу
// адресов клиентам: широкие префиксы — маршруты, а не занятые адреса. Адрес внутри такого
// маршрута доступен и при автоматической, и при ручной выдаче.
func TestAddClientWidePeerRoutes(t *testing.T) {
	server := `# krot:type=awg2
# krot:endpoint=vpn.example.com
[Interface]
PrivateKey = 8PmO8wRo4aJLy+bo7GiQC3n1mSPkbnDAH/sWWs85NW8=
Address = 10.8.0.1/24, fd00:8::1/64
ListenPort = 51820

[Peer]
PublicKey = 9MzuHlmhRvZCWO2jCp/sKB2SzR32zHPCqqxYSgfOpn4=
AllowedIPs = 10.8.0.0/16, fd00:8::/64, 0.0.0.0/0
`
	e := newEnv(t)
	path := e.awgConf("awg0")
	e.write(path, server)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "road", "--allowed-ips", "0.0.0.0/0")
	cifc, _ := clientConfig(t, e.stdout.String()).Interface()
	if got := cifc.List("Address"); !slices.Equal(got, []string{"10.8.0.2/32", "fd00:8::2/128"}) {
		t.Fatalf("client Address = %q; want [10.8.0.2/32 fd00:8::2/128]", got)
	}

	// Ручной адрес внутри широких маршрутов — тоже доступен.
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "road2", "--allowed-ips", "0.0.0.0/0", "--ip", "10.8.0.70/32")
	cifc, _ = clientConfig(t, e.stdout.String()).Interface()
	if got := cifc.List("Address"); !slices.Equal(got, []string{"10.8.0.70/32"}) {
		t.Fatalf("client Address = %q; want [10.8.0.70/32]", got)
	}
	// Одиночный адрес другого клиента занят, несмотря на широкие маршруты.
	e.mustRun(errs.Conflict, "--add-client", "--interface", "awg0", "--id", "road3", "--allowed-ips", "0.0.0.0/0", "--ip", "10.8.0.70/32")
	assertOnlyPeerOps(t, e, "awg", "awg0")
}
