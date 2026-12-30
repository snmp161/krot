package app

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
)

// historyEnv: ревизия 1 — конфиг из fixture (первое обнаружение), ревизия 2 — после
// --add-client tablet с PSK минутой позже; интерфейс awg0 поднят.
func historyEnv(t *testing.T) (*env, *liveFake, string) {
	t.Helper()
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	live := newLive(e, "awg", "awg0", path, true)
	e.mustRun(0, "--history", "--interface", "awg0")
	e.tick(time.Minute)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0", "--psk")
	live.sets, live.dumps = 0, 0
	return e, live, path
}

func tabletPeer(t *testing.T, cfg string) conf.Peer {
	t.Helper()
	p, ok := conf.Parse([]byte(cfg)).PeerByID("tablet")
	if !ok {
		t.Fatal("no tablet in config")
	}
	return p
}

func callsSince(e *env, n int) []string { return e.fake.CommandLines()[n:] }

// SPEC 6.17: таблица истории в порядке журнала, фильтр --id, JSON совпадает с журналом.
func TestHistoryOutput(t *testing.T) {
	e, live, path := historyEnv(t)
	e.tick(time.Minute)
	live.setFault = faultOn(map[int]string{1: faultPartial})
	e.mustRun(errs.Internal, "--add-client", "--interface", "awg0", "--id", "tv", "--allowed-ips", "0.0.0.0/0")
	live.setFault = nil
	e.tick(time.Minute)
	e.write(path, e.read(path)+"# edited by hand\n")
	e.tick(time.Minute)
	e.mustRun(0, "--restore", "--interface", "awg0", "--revision", "2", "--yes")

	e.mustRun(0, "--history", "--interface", "awg0")
	golden(t, "history.golden", e.stdout.String())

	e.mustRun(0, "--history", "--interface", "awg0", "--json")
	var arr []json.RawMessage
	if err := json.Unmarshal(e.stdout.Bytes(), &arr); err != nil {
		t.Fatalf("history JSON: %v\n%s", err, e.stdout)
	}
	recs := journal(t, e, "awg0")
	if len(arr) != len(recs) {
		t.Fatalf("JSON has %d records; journal has %d", len(arr), len(recs))
	}
	for i, raw := range arr {
		got := decodeRecord(t, raw)
		if !jsonEqual(t, got, recs[i]) {
			t.Fatalf("JSON record %d differs from the journal:\n%s", i, raw)
		}
	}

	e.mustRun(0, "--history", "--interface", "awg0", "--id", "tablet")
	lines := strings.Split(strings.TrimSuffix(e.stdout.String(), "\n"), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], "add-client") || !strings.Contains(lines[1], "tablet") {
		t.Fatalf("--id tablet:\n%s", e.stdout)
	}
	e.mustRun(0, "--history", "--interface", "awg0", "--id", "nobody")
	if got := strings.Count(e.stdout.String(), "\n"); got != 1 || !strings.HasPrefix(e.stdout.String(), "REVISION") {
		t.Fatalf("--id without records must print only the header:\n%s", e.stdout)
	}
	e.mustRun(0, "--history", "--interface", "awg0", "--id", "nobody", "--json")
	if e.stdout.String() != "[]\n" {
		t.Fatalf("empty JSON = %q; want []", e.stdout)
	}
	e.mustRun(errs.NotFound, "--history", "--interface", "nope")
	if e.exists(e.historyDir("nope")) {
		t.Fatal("history created for an unknown interface")
	}
}

func jsonEqual(t *testing.T, a, b jRecord) bool {
	t.Helper()
	x, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(x, y)
}

// SPEC 6.18: восстановление по номеру ревизии — конфиг и живые peers приводятся к
// ревизии точечными set peer; создаётся новая ревизия; повтор — «already at revision».
func TestRestoreByRevision(t *testing.T) {
	e, live, path := historyEnv(t)
	rev1, rev2 := revisionText(t, e, "awg0", 1), revisionText(t, e, "awg0", 2)
	phone := peerKey(t, rev1, "phone-sergei")
	phoneLive := live.snapshot(phone)
	tablet := tabletPeer(t, rev2)

	e.tick(time.Minute)
	e.mustRun(0, "--restore", "--interface", "awg0", "--revision", "1", "--yes")
	if e.read(path) != rev1 || live.peer(tablet.PublicKey()) != nil || live.snapshot(phone) != phoneLive {
		t.Fatalf("restore to revision 1: config or live state wrong (peers %q)", live.pubs())
	}
	if got := strings.TrimSpace(e.stdout.String()); got != "Interface awg0 restored to revision 1 (new revision 3)" {
		t.Fatalf("stdout = %q", got)
	}
	if revisionText(t, e, "awg0", 3) != rev1 {
		t.Fatal("revision 3 must hold the restored content")
	}
	rec := lastRecord(t, e, "awg0")
	if rec.Action != "restore" || !intIs(rec.RestoredRevision, 1) || !intIs(rec.Revision, 3) || !strIs(rec.Result, "ok") ||
		!slices.Equal(steps(rec), []string{"write-config", "apply"}) || !strIs(rec.Steps[1].Command, "awg set awg0 peer "+tablet.PublicKey()+" remove") {
		t.Fatalf("restore record: %+v", rec)
	}
	if p := livePeer(rec.Live.Previous, tablet.PublicKey()); p == nil || !p.Present {
		t.Fatalf("live.previous must list tablet as present: %+v", rec.Live.Previous)
	}

	e.tick(time.Minute)
	n := len(e.fake.Calls)
	e.mustRun(0, "--restore", "--interface", "awg0", "--revision", "2", "--yes")
	if e.read(path) != rev2 || strings.TrimSpace(e.stdout.String()) != "Interface awg0 restored to revision 2 (new revision 4)" {
		t.Fatalf("restore to revision 2: %q", e.stdout)
	}
	var add *string
	for _, c := range e.fake.Calls[n:] {
		if c.Name == "awg" && len(c.Args) > 1 && c.Args[0] == "set" {
			line := c.String()
			add = &line
			if c.Stdin != tablet.PresharedKey()+"\n" {
				t.Fatalf("PSK must be passed through stdin: %q", c.Stdin)
			}
		}
	}
	want := "awg set awg0 peer " + tablet.PublicKey() + " allowed-ips " + strings.Join(tablet.AllowedIPs(), ",") + " preshared-key /dev/stdin"
	if add == nil || *add != want {
		t.Fatalf("re-add command = %v; want %q", add, want)
	}
	if p := live.peer(tablet.PublicKey()); p == nil || p.psk != tablet.PresharedKey() || live.snapshot(phone) != phoneLive {
		t.Fatal("tablet not restored with its PSK or phone changed")
	}

	records := len(journal(t, e, "awg0"))
	e.mustRun(0, "--restore", "--interface", "awg0", "--revision", "2", "--yes")
	if got := strings.TrimSpace(e.stdout.String()); got != "Interface awg0 is already at revision 2" || len(journal(t, e, "awg0")) != records {
		t.Fatalf("repeated restore: %q", got)
	}
	e.mustRun(errs.NotFound, "--restore", "--interface", "awg0", "--revision", "99", "--yes")
	e.mustRun(errs.NotFound, "--restore", "--interface", "nope", "--revision", "1", "--yes")
	assertOnlyPeerOps(t, e, "awg", "awg0")
}

// SPEC 6.18 п. 1: --at выбирает последнюю ревизию не позже момента; до первой ревизии
// и после удаления интерфейса — код 4.
func TestRestoreByTime(t *testing.T) {
	e, _, path := historyEnv(t) // ревизия 1 — 03:00:00Z, ревизия 2 — 03:01:00Z
	rev1, rev2 := revisionText(t, e, "awg0", 1), revisionText(t, e, "awg0", 2)
	e.tick(time.Minute)
	e.mustRun(errs.NotFound, "--restore", "--interface", "awg0", "--at", "2026-10-17T02:59:59Z", "--yes")
	e.mustRun(0, "--restore", "--interface", "awg0", "--at", "2026-10-17 03:00:59", "--yes")
	if e.read(path) != rev1 {
		t.Fatal("--at between revisions must select revision 1")
	}
	e.tick(time.Minute)
	e.mustRun(0, "--restore", "--interface", "awg0", "--at", "2026-10-17T06:01:00+03:00", "--yes")
	if e.read(path) != rev2 {
		t.Fatal("--at equal to the creation time must select that revision")
	}
	e.tick(time.Minute)
	e.mustRun(0, "--delete", "--interface", "awg0", "--yes")
	deleted := e.now
	e.tick(time.Minute)
	e.mustRun(errs.NotFound, "--restore", "--interface", "awg0", "--at", deleted.Format(time.RFC3339), "--yes")
	if e.exists(path) {
		t.Fatal("restore at a moment after deletion recreated the config")
	}
	e.mustRun(0, "--restore", "--interface", "awg0", "--at", "2026-10-17T03:01:30Z", "--yes")
	if e.read(path) != rev2 {
		t.Fatal("restore before the deletion must recreate revision 2")
	}
}

// SPEC 6.18 п. 2: отличия [Interface] на поднятом интерфейсе — код 5 без изменений;
// на остановленном конфиг записывается без живых изменений.
func TestRestoreInterfaceSettings(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	orig := e.read(path)
	newLive(e, "awg", "awg0", path, true)
	e.mustRun(0, "--history", "--interface", "awg0")
	e.tick(time.Minute)
	edited := strings.Replace(orig, "MTU = 1376", "MTU = 1280", 1)
	e.write(path, edited)
	e.mustRun(0, "--history", "--interface", "awg0")
	records := len(journal(t, e, "awg0"))

	n := len(e.fake.Calls)
	e.mustRun(errs.Conflict, "--restore", "--interface", "awg0", "--revision", "1", "--yes")
	if e.read(path) != edited || len(journal(t, e, "awg0")) != records || !strings.Contains(e.stderr.String(), "--down") {
		t.Fatalf("restore with other [Interface] settings on an up interface must be refused: %q", e.stderr)
	}
	for _, c := range callsSince(e, n) {
		if strings.HasPrefix(c, "awg set") || strings.HasPrefix(c, "systemctl") {
			t.Fatalf("refused restore ran %q", c)
		}
	}

	e.mustRun(0, "--down", "--interface", "awg0")
	n = len(e.fake.Calls)
	e.mustRun(0, "--restore", "--interface", "awg0", "--revision", "1", "--yes")
	if e.read(path) != orig || !strings.Contains(e.stdout.String(), "krot --up --interface awg0") {
		t.Fatalf("restore on a down interface: %q", e.stdout)
	}
	for _, c := range callsSince(e, n) {
		if strings.HasPrefix(c, "awg set") || strings.HasPrefix(c, "systemctl") {
			t.Fatalf("restore on a down interface ran %q", c)
		}
	}
}

// SPEC 6.18: удалённый интерфейс восстанавливается только как конфиг по пути из истории.
func TestRestoreDeletedInterface(t *testing.T) {
	e := newEnv(t)
	newLive(e, "wg", "wg0", e.wgConf("wg0"), false)
	e.mustRun(0, "--create", "--type", "wg", "--ip", "10.9.0.1/24", "--port", "51821", "--endpoint", "203.0.113.1")
	e.tick(time.Minute)
	e.mustRun(0, "--add-client", "--interface", "wg0", "--id", "a", "--allowed-ips", "0.0.0.0/0")
	saved := e.read(e.wgConf("wg0"))
	e.tick(time.Minute)
	e.mustRun(0, "--delete", "--interface", "wg0", "--yes")
	e.tick(time.Minute)
	n := len(e.fake.Calls)
	e.mustRun(0, "--restore", "--interface", "wg0", "--revision", "2", "--yes")
	if e.read(e.wgConf("wg0")) != saved || !strings.Contains(e.stdout.String(), "krot --up --interface wg0") {
		t.Fatalf("deleted interface not restored as config: %q", e.stdout)
	}
	for _, c := range callsSince(e, n) {
		if strings.HasPrefix(c, "systemctl") || strings.HasPrefix(c, "wg set") {
			t.Fatalf("restore of a deleted interface ran %q", c)
		}
	}
	rec := lastRecord(t, e, "wg0")
	if rec.Action != "restore" || !intIs(rec.Revision, 3) || rec.Config.Previous != nil || rec.Config.Current.Path != e.wgConf("wg0") {
		t.Fatalf("restore record: %+v", rec)
	}
}

// SPEC 6.18 п. 5, 6.3: подтверждение со сводкой, правила TTY, --yes и кодов 2/10;
// изменение плана после вопроса требует повторного вопроса под блокировкой.
func TestRestoreConfirmation(t *testing.T) {
	const prompt = "Restore awg0 to revision 1 (2026-10-17T03:00:00Z): config changes; live peers: +0 -1 ~0. Continue? [y/N] "
	t.Run("no tty", func(t *testing.T) {
		e, _, path := historyEnv(t)
		before := e.read(path)
		e.mustRun(errs.Usage, "--restore", "--interface", "awg0", "--revision", "1")
		if e.read(path) != before {
			t.Fatal("restore without confirmation changed the config")
		}
	})
	t.Run("answer no", func(t *testing.T) {
		e, live, path := historyEnv(t)
		before, peers := e.read(path), live.pubs()
		records := len(journal(t, e, "awg0"))
		e.tty, e.stdin = true, "n\n"
		e.mustRun(errs.Cancelled, "--restore", "--interface", "awg0", "--revision", "1")
		if e.stderr.String() == "" || !strings.HasPrefix(e.stderr.String(), prompt) {
			t.Fatalf("prompt = %q; want prefix %q", e.stderr, prompt)
		}
		if e.read(path) != before || !slices.Equal(live.pubs(), peers) || len(journal(t, e, "awg0")) != records {
			t.Fatal("cancelled restore changed something")
		}
	})
	t.Run("answer yes", func(t *testing.T) {
		e, _, path := historyEnv(t)
		e.tty, e.stdin = true, "y\n"
		e.mustRun(0, "--restore", "--interface", "awg0", "--revision", "1")
		if e.stderr.String() != prompt || e.read(path) != revisionText(t, e, "awg0", 1) {
			t.Fatalf("stderr = %q", e.stderr)
		}
	})
	t.Run("plan changed before lock", func(t *testing.T) {
		e, live, path := historyEnv(t)
		e.tty = true
		e.app.Stdin = strings.NewReader("y\ny\n")
		cmd, err := cli.Parse([]string{"--restore", "--interface", "awg0", "--revision", "1"})
		if err != nil {
			t.Fatal(err)
		}
		runLock := func(fn func() error) error {
			live.add("LateLivePeerAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "", "10.8.0.50/32")
			return e.app.withLock(fn)
		}
		if err := e.app.restoreWithLock(cmd, runLock); err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(e.stderr.String(), "Continue? [y/N]"); got != 2 || !strings.Contains(e.stderr.String(), "live peers: +0 -2 ~0") {
			t.Fatalf("plan change needs a second prompt:\n%s", e.stderr)
		}
		if e.read(path) != revisionText(t, e, "awg0", 1) || live.peer("LateLivePeerAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=") != nil {
			t.Fatal("restore after the second confirmation not applied")
		}
	})
}

// SPEC 6.18 п. 3, 7; 6.20 п. 5: удаление лишних живых peers, изменение PSK, конфликт
// префиксов в ревизии и компенсация в обратном порядке при сбое.
func TestRestorePlan(t *testing.T) {
	const foreign = "ForeignLivePeerAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	const foreignPSK = "c2VjcmV0LXByZXNoYXJlZC1rZXktZm9yLXRlc3RzLiE="
	t.Run("failure compensates in reverse order", func(t *testing.T) {
		e, live, path := historyEnv(t)
		rev2 := revisionText(t, e, "awg0", 2)
		tablet := tabletPeer(t, rev2).PublicKey()
		e.tick(time.Minute)
		e.mustRun(0, "--delete-client", "--interface", "awg0", "--id", "tablet") // ревизия 3
		current := e.read(path)
		live.add(foreign, foreignPSK, "10.8.0.60/32")
		f := live.peer(foreign)
		f.keepalive, f.endpoint = "25", "198.51.100.7:51820"
		foreignLive := live.snapshot(foreign)
		phone := peerKey(t, current, "phone-sergei")
		phoneLive := live.snapshot(phone)

		e.tick(time.Minute)
		live.sets = 0
		live.setFault = faultOn(map[int]string{2: faultPartial})
		n := len(e.fake.Calls)
		e.mustRun(errs.Internal, "--restore", "--interface", "awg0", "--revision", "2", "--yes")
		var sets []execxCall
		for _, c := range e.fake.Calls[n:] {
			if c.Name == "awg" && len(c.Args) > 0 && c.Args[0] == "set" {
				sets = append(sets, execxCall{c.String(), c.Stdin})
			}
		}
		want := []string{
			"awg set awg0 peer " + foreign + " remove",
			"awg set awg0 peer " + tablet + " allowed-ips " + strings.Join(tabletPeer(t, rev2).AllowedIPs(), ",") + " preshared-key /dev/stdin",
			"awg set awg0 peer " + tablet + " remove",
			"awg set awg0 peer " + foreign + " allowed-ips 10.8.0.60/32 preshared-key /dev/stdin persistent-keepalive 25 endpoint 198.51.100.7:51820",
		}
		if len(sets) != len(want) {
			t.Fatalf("set calls = %+v; want %q", sets, want)
		}
		for i := range want {
			if sets[i].line != want[i] {
				t.Fatalf("set call %d = %q; want %q", i, sets[i].line, want[i])
			}
		}
		if sets[3].stdin != foreignPSK+"\n" {
			t.Fatalf("compensation must restore the previous PSK through stdin: %q", sets[3].stdin)
		}
		if e.read(path) != current || live.snapshot(foreign) != foreignLive || live.peer(tablet) != nil || live.snapshot(phone) != phoneLive {
			t.Fatalf("restore not compensated: peers %q", live.pubs())
		}
		if rec := lastRecord(t, e, "awg0"); rec.Action != "restore" || !strIs(rec.Result, "compensated") || rec.Revision != nil {
			t.Fatalf("record %+v", rec)
		}
		assertOnlyPeerOps(t, e, "awg", "awg0")
	})
	t.Run("PSK removal uses empty stdin", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		orig := e.read(path)
		live := newLive(e, "awg", "awg0", path, true)
		e.mustRun(0, "--history", "--interface", "awg0")
		phone, _ := conf.Parse([]byte(orig)).PeerByID("phone-sergei")
		noPSK := strings.Replace(orig, "PresharedKey = "+phone.PresharedKey()+"\n", "", 1)
		e.tick(time.Minute)
		e.write(path, noPSK)
		e.mustRun(0, "--history", "--interface", "awg0") // ревизия 2 без PSK
		e.tick(time.Minute)
		e.write(path, orig)
		e.mustRun(0, "--history", "--interface", "awg0") // ревизия 3
		n := len(e.fake.Calls)
		e.mustRun(0, "--restore", "--interface", "awg0", "--revision", "2", "--yes")
		var found bool
		for _, c := range e.fake.Calls[n:] {
			if c.String() == "awg set awg0 peer "+phone.PublicKey()+" allowed-ips 10.8.0.2/32,fd00:8::2/128 preshared-key /dev/stdin" {
				found = c.Stdin == ""
			}
		}
		if !found || live.peer(phone.PublicKey()).psk != "" {
			t.Fatalf("PSK removal not applied with empty stdin: %q", e.fake.CommandLines()[n:])
		}
	})
	t.Run("duplicate prefixes in revision", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		orig := e.read(path)
		newLive(e, "awg", "awg0", path, true)
		dup := conf.Parse([]byte(orig))
		dup.AddPeer(conf.NewPeer{ID: "clone", Created: e.stamp(), PublicKey: foreign, AllowedIPs: []string{"10.8.0.2/32"}})
		e.write(path, string(dup.Bytes()))
		e.mustRun(0, "--history", "--interface", "awg0") // ревизия 1 с дублем
		e.tick(time.Minute)
		e.write(path, orig)
		e.mustRun(0, "--history", "--interface", "awg0") // ревизия 2
		n := len(e.fake.Calls)
		e.mustRun(errs.Conflict, "--restore", "--interface", "awg0", "--revision", "1", "--yes")
		if e.read(path) != orig {
			t.Fatal("restore with duplicate prefixes changed the config")
		}
		for _, c := range callsSince(e, n) {
			if strings.HasPrefix(c, "awg set") {
				t.Fatalf("restore with duplicate prefixes ran %q", c)
			}
		}
	})
	t.Run("resync current revision", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		orig := e.read(path)
		live := newLive(e, "awg", "awg0", path, true)
		e.mustRun(0, "--history", "--interface", "awg0")
		phone := peerKey(t, orig, "phone-sergei")
		live.remove(phone)
		live.add(foreign, "", "10.8.0.60/32")
		e.tick(time.Minute)
		e.mustRun(0, "--restore", "--interface", "awg0", "--revision", "1", "--yes")
		if got := strings.TrimSpace(e.stdout.String()); got != "Live state of awg0 synchronized with revision 1" {
			t.Fatalf("stdout = %q", got)
		}
		if e.read(path) != orig || live.peer(foreign) != nil || live.peer(phone) == nil || !slices.Equal(revisions(t, e, "awg0"), []int{1}) {
			t.Fatalf("resync failed: peers %q", live.pubs())
		}
		rec := lastRecord(t, e, "awg0")
		if rec.Action != "restore" || rec.Revision != nil || !intIs(rec.RestoredRevision, 1) || !strIs(rec.Result, "ok") {
			t.Fatalf("resync record: %+v", rec)
		}
		assertOnlyPeerOps(t, e, "awg", "awg0")
	})
}

type execxCall struct{ line, stdin string }

// SPEC 6.19: --keep и --before удаляют старые ревизии и записи журнала, последняя ревизия
// сохраняется всегда, нумерация продолжается; подтверждение по правилам 6.3.
func TestPruneHistory(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	newLive(e, "awg", "awg0", path, true)
	e.mustRun(0, "--history", "--interface", "awg0") // ревизия 1, 03:00
	for i, act := range []string{"--lock-client", "--unlock-client", "--lock-client", "--unlock-client"} {
		e.tick(time.Minute)
		e.mustRun(0, act, "--interface", "awg0", "--id", "phone-sergei") // ревизии 2–5, 03:01–03:04
		_ = i
	}
	e.mustRun(errs.Usage, "--prune-history", "--interface", "awg0", "--keep", "2")
	e.tty, e.stdin = true, "n\n"
	e.mustRun(errs.Cancelled, "--prune-history", "--interface", "awg0", "--keep", "2")
	const prompt = "Prune the history of awg0: remove revisions 1-3, keep revisions 4-5. Continue? [y/N] "
	if !strings.HasPrefix(e.stderr.String(), prompt) || !slices.Equal(revisions(t, e, "awg0"), []int{1, 2, 3, 4, 5}) {
		t.Fatalf("prompt %q; revisions %v", e.stderr, revisions(t, e, "awg0"))
	}
	e.tty, e.stdin = false, ""

	e.mustRun(0, "--prune-history", "--interface", "awg0", "--keep", "2", "--yes")
	if got := strings.TrimSpace(e.stdout.String()); got != "History of awg0 pruned: removed revisions 1-3, kept revisions 4-5" {
		t.Fatalf("stdout = %q", got)
	}
	if got := revisions(t, e, "awg0"); !slices.Equal(got, []int{4, 5}) {
		t.Fatalf("revisions = %v", got)
	}
	for _, r := range journal(t, e, "awg0") {
		if r.Time < "2026-10-17T03:03:00Z" {
			t.Fatalf("record older than the oldest kept revision: %+v", r)
		}
	}
	e.mustRun(0, "--prune-history", "--interface", "awg0", "--keep", "10", "--yes")
	if got := strings.TrimSpace(e.stdout.String()); got != "Nothing to prune in the history of awg0" {
		t.Fatalf("stdout = %q", got)
	}

	e.tick(time.Minute)
	e.mustRun(0, "--lock-client", "--interface", "awg0", "--id", "phone-sergei") // ревизия 6, 03:05
	if got := revisions(t, e, "awg0"); !slices.Equal(got, []int{4, 5, 6}) {
		t.Fatalf("numbering must continue after pruning: %v", got)
	}
	e.mustRun(0, "--prune-history", "--interface", "awg0", "--before", "2026-10-17T03:04:00Z", "--yes")
	if got := revisions(t, e, "awg0"); !slices.Equal(got, []int{5, 6}) {
		t.Fatalf("--before must keep revisions created at the moment: %v", got)
	}
	e.mustRun(0, "--prune-history", "--interface", "awg0", "--before", "2030-01-01", "--yes")
	if got := revisions(t, e, "awg0"); !slices.Equal(got, []int{6}) {
		t.Fatalf("the latest revision must always be kept: %v", got)
	}
	e.mustRun(errs.NotFound, "--prune-history", "--interface", "nope", "--keep", "1", "--yes")
}

// SPEC 6.19, 6.3: если набор удаляемых ревизий изменился между вопросом и блокировкой,
// вопрос повторяется под блокировкой.
func TestPruneHistoryReconfirmation(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	newLive(e, "awg", "awg0", path, true)
	e.mustRun(0, "--history", "--interface", "awg0")
	for _, act := range []string{"--lock-client", "--unlock-client"} {
		e.tick(time.Minute)
		e.mustRun(0, act, "--interface", "awg0", "--id", "phone-sergei")
	}
	e.tty = true
	e.app.Stdin = strings.NewReader("y\ny\n")
	cmd, err := cli.Parse([]string{"--prune-history", "--interface", "awg0", "--keep", "1"})
	if err != nil {
		t.Fatal(err)
	}
	runLock := func(fn func() error) error {
		e.tick(time.Minute)
		e.write(path, e.read(path)+"# edited before the lock\n")
		return e.app.withLock(fn)
	}
	if err := e.app.pruneHistoryWithLock(cmd, runLock); err != nil {
		t.Fatal(err)
	}
	prompts := e.stderr.String()
	if strings.Count(prompts, "Continue? [y/N]") != 2 || !strings.Contains(prompts, "remove revisions 1-2, keep revisions 3-3") ||
		!strings.Contains(prompts, "remove revisions 1-3, keep revisions 4-4") {
		t.Fatalf("changed revision set needs a second prompt:\n%s", prompts)
	}
	if got := revisions(t, e, "awg0"); !slices.Equal(got, []int{4}) {
		t.Fatalf("revisions = %v; want [4]", got)
	}
}

// SPEC 6.18 п. 6, 6.17: без конфига и без пути в истории восстановление невозможно (код 1);
// конфиг в обоих каталогах — конфликт и для истории (код 5).
func TestHistoryEdgeCases(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.historyDir("lost"), "revisions", "000001.conf"), fixture(t, "wg0_empty.conf"))
	e.mustRun(errs.Internal, "--restore", "--interface", "lost", "--revision", "1", "--yes")
	if !strings.Contains(e.stderr.String(), "no config path") {
		t.Fatalf("stderr = %q", e.stderr)
	}
	e.write(e.wgConf("dup0"), fixture(t, "wg0_empty.conf"))
	e.write(e.awgConf("dup0"), fixture(t, "wg0_empty.conf"))
	e.mustRun(errs.Conflict, "--history", "--interface", "dup0")
	e.mustRun(errs.NotFound, "--restore", "--interface", "dup0", "--revision", "1", "--yes")
	e.write(filepath.Join(e.historyDir("dup0"), "revisions", "000001.conf"), fixture(t, "wg0_empty.conf"))
	e.mustRun(errs.Conflict, "--restore", "--interface", "dup0", "--revision", "1", "--yes")
}
