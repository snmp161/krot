//go:build integration

package integration

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var types = []string{"wg", "awg", "awg2", "awg3"}

// SPEC 8.3: полный цикл для каждого типа: create → add-client → клиент в соседнем netns →
// ping → lock (трафик прекращается) → unlock (восстанавливается) → delete-client → delete.
func TestFullCycle(t *testing.T) {
	for i, typ := range types {
		t.Run(typ, func(t *testing.T) {
			tu := newTunnel(t, typ, i)
			tu.create(t, tu.serverIP()+"/24")
			if it := tu.list(t); it.Status != "up" || it.Type != typ {
				t.Fatalf("after create: %+v", it)
			}

			cfg := tu.addClient(t, "a")
			tu.clientUp(t, cfg)
			waitPing(t, tu.serverIP(), 20*time.Second)

			mustKrot(t, "--lock-client", "--interface", tu.name, "--id", "a")
			expectNoPing(t, tu.serverIP())
			if it := tu.list(t); it.ClientsLocked != 1 {
				t.Fatalf("after lock: %+v", it)
			}

			mustKrot(t, "--unlock-client", "--interface", tu.name, "--id", "a")
			waitPing(t, tu.serverIP(), 45*time.Second)

			mustKrot(t, "--delete-client", "--interface", tu.name, "--id", "a")
			expectNoPing(t, tu.serverIP())
			if peers := tu.livePeers(t); len(peers) != 0 {
				t.Fatalf("live peers after delete-client: %q", peers)
			}

			mustKrot(t, "--down", "--interface", tu.name)
			if it := tu.list(t); it.Status != "down" {
				t.Fatalf("after down: %+v", it)
			}
			mustKrot(t, "--up", "--interface", tu.name)
			if out := mustKrot(t, "--up", "--interface", tu.name); !strings.Contains(out, "already up") {
				t.Fatalf("second --up: %q", out)
			}

			mustKrot(t, "--delete", "--interface", tu.name, "--yes")
			if _, err := os.Stat(tu.conf); !os.IsNotExist(err) {
				t.Fatalf("config still exists: %v", err)
			}
			if _, err := run("ip", "-n", nsSrv, "link", "show", "dev", tu.name); err == nil {
				t.Fatal("interface still exists after --delete")
			}
		})
	}
}

var seqRe = regexp.MustCompile(`icmp_seq=(\d+)`)

// SPEC 6.10, 8.3: тест незаметности. Клиент A пингует сервер каждые 0.1 с, в это время
// 20 циклов add/lock/unlock/delete для B, C, D. Потерь у A нет, ifindex не меняется,
// latest-handshake у A не сбрасывается внепланово, конфиг на диске — как ожидается.
// Этот тест нельзя отключать, пропускать или ослаблять (AGENTS.md).
func TestInvisibility(t *testing.T) {
	for i, typ := range types {
		t.Run(typ, func(t *testing.T) {
			tu := newTunnel(t, typ, 10+i)
			tu.create(t, tu.serverIP()+"/24")
			tu.clientUp(t, tu.addClient(t, "a"))
			waitPing(t, tu.serverIP(), 20*time.Second)

			pubA := tu.clientKey(t, "a")
			ifindex := tu.ifindex(t)
			hs := tu.handshake(t, pubA)
			confBefore := readFile(t, tu.conf)

			cmd := exec.Command("ip", "netns", "exec", nsCli, "ping", "-n", "-i", "0.1", "-W", "1", tu.serverIP())
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var seqs []int
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				s := bufio.NewScanner(stdout)
				for s.Scan() {
					if m := seqRe.FindStringSubmatch(s.Text()); m != nil {
						n, _ := strconv.Atoi(m[1])
						seqs = append(seqs, n)
					}
				}
				io.Copy(io.Discard, stdout)
			}()

			start := time.Now()
			for cycle := 0; cycle < 20; cycle++ {
				for _, id := range []string{"b", "c", "d"} {
					tu.addClient(t, id)
					mustKrot(t, "--lock-client", "--interface", tu.name, "--id", id)
					mustKrot(t, "--unlock-client", "--interface", tu.name, "--id", id)
					mustKrot(t, "--delete-client", "--interface", tu.name, "--id", id)
				}
			}

			// SPEC 6.18, 8.3 T84: --restore к ревизии с клиентами B, C, D и обратно.
			base := tu.latestRevision(t)
			for _, id := range []string{"b", "c", "d"} {
				tu.addClient(t, id)
			}
			withBCD := tu.latestRevision(t)
			mustKrot(t, "--restore", "--interface", tu.name, "--revision", strconv.Itoa(base), "--yes")
			if peers := tu.livePeers(t); !slices.Equal(peers, []string{pubA}) {
				t.Fatalf("live peers after restore to revision %d = %q; want only A", base, peers)
			}
			mustKrot(t, "--restore", "--interface", tu.name, "--revision", strconv.Itoa(withBCD), "--yes")
			if peers := tu.livePeers(t); len(peers) != 4 || !slices.Contains(peers, pubA) {
				t.Fatalf("live peers after restore to revision %d = %q; want A, B, C, D", withBCD, peers)
			}
			mustKrot(t, "--restore", "--interface", tu.name, "--revision", strconv.Itoa(base), "--yes")

			// SPEC 6.20, 8.3 T84: частичный сбой компенсируется, подтверждённый — успех.
			wrap := tu.faultWrapper(t)
			args := []string{"--add-client", "--interface", tu.name, "--id", "e", "--allowed-ips", tu.subnet + ".0/24"}
			if _, errOut, code := wrap.krot("partial", args...); code != 1 || !strings.Contains(errOut, "compensated") {
				t.Fatalf("partial set failure: exit %d; want 1 with compensation\n%s", code, errOut)
			}
			if peers := tu.livePeers(t); !slices.Equal(peers, []string{pubA}) {
				t.Fatalf("live peers after compensation = %q; want only A", peers)
			}
			if out, errOut, code := wrap.krot("after", args...); code != 0 || !strings.Contains(out, "[Interface]") || !strings.Contains(errOut, "warning") {
				t.Fatalf("verified set failure: exit %d; want 0 with a warning\n%s%s", code, out, errOut)
			}
			mustKrot(t, "--delete-client", "--interface", tu.name, "--id", "e")
			elapsed := time.Since(start)
			time.Sleep(time.Second) // последние ответы
			cmd.Process.Signal(syscall.SIGINT)
			wg.Wait()
			cmd.Wait()

			// Потерь нет: все icmp_seq подряд; последний запрос мог быть ещё в пути при остановке.
			if len(seqs) < int(elapsed/(100*time.Millisecond))/2 {
				t.Fatalf("too few replies (%d) for %s of cycles", len(seqs), elapsed)
			}
			for k, s := range seqs {
				if s != k+1 {
					t.Fatalf("packet loss for client A: expected icmp_seq=%d, got %d (replies %d)", k+1, s, len(seqs))
				}
			}
			if got := tu.ifindex(t); got != ifindex {
				t.Fatalf("ifindex changed: %d -> %d", ifindex, got)
			}
			// Плановый rekey возможен не раньше чем через RekeyAfterTime (>= 100 с у krot).
			if got := tu.handshake(t, pubA); got != hs && time.Since(time.Unix(hs, 0)) < 100*time.Second {
				t.Fatalf("latest-handshake of A changed unexpectedly: %d -> %d", hs, got)
			}
			if got := readFile(t, tu.conf); got != confBefore {
				t.Fatalf("config differs after the cycles:\n--- before ---\n%s\n--- after ---\n%s", confBefore, got)
			}
			if peers := tu.livePeers(t); !slices.Equal(peers, []string{pubA}) {
				t.Fatalf("live peers = %q; want only A", peers)
			}
			t.Logf("%s: %d replies without loss during %s of client operations", typ, len(seqs), elapsed)
		})
	}
}

// SPEC 5.6, 6.17, 6.18, 8.3 T84: --history --json отражает операции и внешнее изменение
// конфига; --restore после --delete восстанавливает конфиг остановленного интерфейса.
func TestHistoryRestore(t *testing.T) {
	tu := newTunnel(t, "wg", 50)
	tu.create(t, tu.serverIP()+"/24")
	tu.addClient(t, "a")
	saved := readFile(t, tu.conf)
	if err := os.WriteFile(tu.conf, []byte(saved+"# edited by hand\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range tu.history(t) {
		got = append(got, r.Kind+":"+r.Action)
		if r.Kind == "operation" && (r.Result == nil || *r.Result != "ok") {
			t.Fatalf("operation %s not ok: %+v", r.Action, r)
		}
	}
	if want := []string{"operation:create", "operation:add-client", "external:config"}; !slices.Equal(got, want) {
		t.Fatalf("history = %q; want %q", got, want)
	}

	mustKrot(t, "--delete", "--interface", tu.name, "--yes")
	if _, err := os.Stat(tu.conf); !os.IsNotExist(err) {
		t.Fatalf("config still exists after --delete: %v", err)
	}
	mustKrot(t, "--restore", "--interface", tu.name, "--revision", "2", "--yes")
	if readFile(t, tu.conf) != saved {
		t.Fatal("restored config differs from revision 2")
	}
	if it := tu.list(t); it.Status != "down" || it.ClientsTotal != 1 {
		t.Fatalf("restored interface: %+v; want down with one client", it)
	}
	mustKrot(t, "--up", "--interface", tu.name)
	if peers := tu.livePeers(t); len(peers) != 1 {
		t.Fatalf("live peers after --up = %q; want the restored client", peers)
	}
}

// SPEC 8.3: dual-stack туннель, ping6 через туннель.
func TestDualStack(t *testing.T) {
	for i, typ := range []string{"wg", "awg2"} {
		t.Run(typ, func(t *testing.T) {
			tu := newTunnel(t, typ, 20+i)
			v6 := fmt.Sprintf("fd66:%d::", 20+i)
			tu.create(t, tu.serverIP()+"/24,"+v6+"1/64")
			cfg := mustKrot(t, "--add-client", "--interface", tu.name, "--id", "dual",
				"--allowed-ips", tu.subnet+".0/24,"+v6+"/64")
			if !strings.Contains(cfg, v6+"2/128") {
				t.Fatalf("client has no IPv6 address:\n%s", cfg)
			}
			tu.clientUp(t, cfg)
			waitPing(t, tu.serverIP(), 20*time.Second)
			deadline := time.Now().Add(15 * time.Second)
			for !ping("-6", "-c", "1", "-W", "1", v6+"1") {
				if time.Now().After(deadline) {
					t.Fatal("ping6 through the tunnel failed")
				}
			}
		})
	}
}

// SPEC 5.3, 8.3: чужой конфиг, созданный вручную: list, list-client, add-client
// сохраняют чужие строки.
func TestForeignConfig(t *testing.T) {
	tu := newTunnel(t, "wg", 30)
	priv := strings.TrimSpace(mustRun(t, "wg", "genkey"))
	peerPub := strings.TrimSpace(mustRun(t, "sh", "-c", "wg genkey | wg pubkey"))
	foreign := "# Hand-written config, do not touch\n" +
		"[Interface]\n" +
		"PrivateKey = " + priv + "\n" +
		"Address = " + tu.serverIP() + "/24   # server\n" +
		"ListenPort = " + strconv.Itoa(tu.port) + "\n" +
		"\n" +
		"# Bob's phone\n" +
		"[Peer]\n" +
		"PublicKey = " + peerPub + "\n" +
		"AllowedIPs = " + tu.subnet + ".2/32\n"
	if err := os.MkdirAll(wgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tu.conf, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	mustKrot(t, "--up", "--interface", tu.name)

	if it := tu.list(t); it.Type != "wg" || it.Status != "up" || it.ClientsTotal != 1 {
		t.Fatalf("--list: %+v", it)
	}
	if cs := tu.clients(t); len(cs) != 1 || cs[0].ID != "-" || cs[0].PublicKey != peerPub {
		t.Fatalf("--list-client: %+v", cs)
	}
	// Без krot:endpoint нужен --endpoint (SPEC 6.5).
	if _, _, code := krot("--add-client", "--interface", tu.name, "--id", "n1", "--allowed-ips", tu.subnet+".0/24"); code != 3 {
		t.Fatalf("add-client without endpoint: exit %d; want 3", code)
	}
	cfg := tu.addClient(t, "n1", "--endpoint", srvAddr)
	if got := readFile(t, tu.conf); !strings.HasPrefix(got, foreign) {
		t.Fatalf("foreign lines changed:\n%s", got)
	}
	tu.clientUp(t, cfg)
	waitPing(t, tu.serverIP(), 20*time.Second)
	mustKrot(t, "--delete", "--interface", tu.name, "--yes")
}

// SPEC 5.5, 8.3: 10 одновременных --add-client — все клиенты в конфиге, адреса уникальны.
func TestParallelAddClient(t *testing.T) {
	tu := newTunnel(t, "wg", 40)
	tu.create(t, tu.serverIP()+"/24")
	var wg sync.WaitGroup
	errs := make(chan string, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			args := []string{"--add-client", "--interface", tu.name, "--id", fmt.Sprintf("p%d", i), "--allowed-ips", tu.subnet + ".0/24"}
			if out, errOut, code := krot(args...); code != 0 {
				errs <- fmt.Sprintf("p%d: exit %d: %s%s", i, code, out, errOut)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	cs := tu.clients(t)
	if len(cs) != 10 {
		t.Fatalf("got %d clients; want 10", len(cs))
	}
	seen := map[string]bool{}
	for _, c := range cs {
		for _, a := range c.Addresses {
			if seen[a] {
				t.Fatalf("duplicate address %s", a)
			}
			seen[a] = true
		}
	}
	if peers := tu.livePeers(t); len(peers) != 10 {
		t.Fatalf("live peers = %d; want 10", len(peers))
	}
}

// SPEC 6.12, 7.6, 8.3: туннель awg с профилем мимикрии. Серверный конфиг хранит
// только метаданные krot:mimic, клиентские конфиги получают сгенерированную
// цепочку I1–Ik, трафик через туннель ходит — awg 1.5+ принимает сигнатуры.
func TestMimicry(t *testing.T) {
	tu := newTunnel(t, "awg", 4)
	tu.create(t, tu.serverIP()+"/24", "--mimic", "dns")

	server, err := os.ReadFile(tu.conf)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(server), "\nI1 ") {
		t.Fatal("server config must not contain I1 (SPEC 6.12)")
	}
	if !strings.Contains(string(server), "krot:mimic=dns") {
		t.Fatalf("server config lacks krot:mimic=dns:\n%s", server)
	}

	// Профиль по умолчанию: dns — цепочка из трёх пакетов.
	cfgA := tu.addClient(t, "a")
	for _, k := range []string{"I1", "I2", "I3"} {
		if !strings.Contains(cfgA, "\n"+k+" = ") {
			t.Fatalf("client config lacks %s (dns chain, SPEC 7.6):\n%s", k, cfgA)
		}
	}
	if strings.Contains(cfgA, "\nI4 = ") {
		t.Fatalf("dns chain is 3 packets; I4 must be absent:\n%s", cfgA)
	}

	// Переопределение: stun — один пакет, отличный от профиля по умолчанию.
	cfgB := tu.addClient(t, "b", "--mimic", "stun")
	if !strings.Contains(cfgB, "\nI1 = ") || strings.Contains(cfgB, "\nI2 = ") {
		t.Fatalf("stun chain is 1 packet:\n%s", cfgB)
	}
	i1a := between(cfgA, "\nI1 = ", "\n")
	i1b := between(cfgB, "\nI1 = ", "\n")
	if i1a == "" || i1a == i1b {
		t.Fatal("clients must get different chains (SPEC 6.12)")
	}

	tu.clientUp(t, cfgA)
	waitPing(t, tu.serverIP(), 20*time.Second)

	mustKrot(t, "--delete-client", "--interface", tu.name, "--id", "b")
	mustKrot(t, "--delete-client", "--interface", tu.name, "--id", "a")
	mustKrot(t, "--delete", "--interface", tu.name, "--yes")
}

// between возвращает подстроку между первым вхождением a (после него) и b.
func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	j := strings.Index(s, b)
	if j < 0 {
		return ""
	}
	return s[:j]
}

// SPEC 6.13, 8.3: --keenetic выводит блок команд CLI KeeneticOS для wg и awg;
// AWG 1.0 использует wireguard asc, а неподдерживаемый awg3 отклоняется с кодом 3.
func TestKeenetic(t *testing.T) {
	tu := newTunnel(t, "wg", 5)
	tu.create(t, tu.serverIP()+"/24")
	out := tu.addClient(t, "a", "--keenetic", "--psk")
	for _, want := range []string{
		"interface Wireguard0",
		"description \"krot " + tu.name + ": a\"",
		"wireguard private-key ",
		"wireguard peer ",
		"endpoint " + srvAddr + ":" + strconv.Itoa(tu.port),
		"preshared-key ",
		"keepalive-interval 25",
		"allow-ips " + tu.subnet + ".0 255.255.255.0",
		"\n up",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("keenetic output lacks %q:\n%s", want, out)
		}
	}

	awg := newTunnel(t, "awg", 6)
	awg.create(t, awg.serverIP()+"/24")
	out = awg.addClient(t, "k", "--keenetic")
	for _, want := range []string{"wireguard asc ", "interface Wireguard0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("awg keenetic output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "KeeneticOS 5.1") {
		t.Fatalf("AWG 1.0 must not require KeeneticOS 5.1:\n%s", out)
	}

	awg3 := newTunnel(t, "awg3", 7)
	awg3.create(t, awg3.serverIP()+"/24")
	if _, _, code := krot("--add-client", "--interface", awg3.name, "--id", "k", "--allowed-ips", "0.0.0.0/0", "--keenetic"); code != 3 {
		t.Fatalf("awg3 --keenetic: exit %d; want 3", code)
	}
	mustKrot(t, "--delete", "--interface", awg3.name, "--yes")
	mustKrot(t, "--delete", "--interface", awg.name, "--yes")
	mustKrot(t, "--delete", "--interface", tu.name, "--yes")
}

// SPEC 6.14, 6.15, 8.3 T36, T62: listener и checker работают между netns
// по IPv4 и IPv6; DROP одного порта меняет только его статус на filtered.
func TestUDPPortDetect(t *testing.T) {
	const portRange = "51820:51822"
	listener := exec.Command("ip", "netns", "exec", nsSrv, krotBin, "--udp-listener", "--port", portRange)
	output, err := listener.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := listener.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = listener.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- listener.Wait() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = listener.Process.Kill()
			<-done
		}
	})

	ready := make(chan error, 1)
	go func() {
		_, err := bufio.NewReader(output).ReadString('\n')
		ready <- err
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("listener did not become ready: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("listener readiness timeout")
	}

	type result struct {
		Port   int    `json:"port"`
		Status string `json:"status"`
	}
	check := func(address string, want map[int]string) {
		t.Helper()
		out := mustRun(t, "ip", "netns", "exec", nsCli, krotBin,
			"--udp-checker", "--address", address, "--port", portRange,
			"--json", "--count", "1", "--workers", "3", "--timeout", "500ms")
		var got []result
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("checker JSON: %v\n%s", err, out)
		}
		if len(got) != len(want) {
			t.Fatalf("got %d results, want %d: %s", len(got), len(want), out)
		}
		for _, r := range got {
			if r.Status != want[r.Port] {
				t.Errorf("port %d: status %q, want %q", r.Port, r.Status, want[r.Port])
			}
			delete(want, r.Port)
		}
		for port := range want {
			t.Errorf("port %d missing from results", port)
		}
	}

	check(srvAddr, map[int]string{51820: "ok", 51821: "ok", 51822: "ok"})
	check(srvAddr6, map[int]string{51820: "ok", 51821: "ok", 51822: "ok"})
	mustRun(t, "ip", "netns", "exec", nsSrv, "iptables", "-I", "INPUT", "-p", "udp", "--dport", "51821", "-j", "DROP")
	defer run("ip", "netns", "exec", nsSrv, "iptables", "-D", "INPUT", "-p", "udp", "--dport", "51821", "-j", "DROP")
	mustRun(t, "ip", "netns", "exec", nsSrv, "ip6tables", "-I", "INPUT", "-p", "udp", "--dport", "51821", "-j", "DROP")
	defer run("ip", "netns", "exec", nsSrv, "ip6tables", "-D", "INPUT", "-p", "udp", "--dport", "51821", "-j", "DROP")
	check(srvAddr, map[int]string{51820: "ok", 51821: "filtered", 51822: "ok"})
	check(srvAddr6, map[int]string{51820: "ok", 51821: "filtered", 51822: "ok"})
}

// SPEC 6.3 T37: клиент, добавленный после первого вопроса, требует повторного
// подтверждения; отказ на втором вопросе сохраняет туннель и обоих клиентов.
func TestDeleteReconfirmation(t *testing.T) {
	tu := newTunnel(t, "wg", 30)
	tu.create(t, tu.serverIP()+"/24")
	tu.addClient(t, "a")

	command := fmt.Sprintf("ip netns exec %s %s --delete --interface %s", nsSrv, krotBin, tu.name)
	cmd := exec.Command("script", "-qec", command, "/dev/null")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	finished := false
	t.Cleanup(func() {
		if !finished {
			_ = cmd.Process.Kill()
			<-done
		}
	})
	reader := bufio.NewReader(output)
	waitForText(t, reader, "Delete?")

	tu.addClient(t, "b")
	if _, err := io.WriteString(stdin, "y\n"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, reader, "2 clients")
	if _, err := io.WriteString(stdin, "n\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		finished = true
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 10 {
			t.Fatalf("delete exit error = %v, want code 10", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("delete did not exit after rejection")
	}
	if _, err := os.Stat(tu.conf); err != nil {
		t.Fatalf("config removed after rejection: %v", err)
	}
	clients := tu.clients(t)
	if len(clients) != 2 {
		t.Fatalf("clients after rejection = %d, want 2", len(clients))
	}
}

func waitForText(t *testing.T, reader *bufio.Reader, want string) {
	t.Helper()
	got := make(chan error, 1)
	go func() {
		var text strings.Builder
		for {
			b, err := reader.ReadByte()
			if err != nil {
				got <- err
				return
			}
			text.WriteByte(b)
			if strings.Contains(text.String(), want) {
				got <- nil
				return
			}
		}
	}()
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("waiting for %q: %v", want, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timeout waiting for %q", want)
	}
}
