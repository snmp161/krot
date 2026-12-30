package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/execx"
)

func lastRecord(t *testing.T, e *env, iface string) jRecord {
	t.Helper()
	recs := journal(t, e, iface)
	if len(recs) == 0 {
		t.Fatal("journal is empty")
	}
	return recs[len(recs)-1]
}

// faultOn возвращает setFault, внедряющий режимы по номеру вызова set (с 1).
func faultOn(modes map[int]string) func(int, execx.Call) string {
	return func(n int, _ execx.Call) string { return modes[n] }
}

// SPEC 6.20 п. 4–7, 6.5: исход --add-client определяется наблюдением, а не кодом выхода
// `wg|awg set`; другие peers не затрагиваются, вызываются только show и set peer (6.10).
func TestAddClientLiveOutcomes(t *testing.T) {
	tests := []struct {
		name    string
		modes   map[int]string
		blind   bool // show dump недоступен после первого set
		code    int
		result  string
		steps   []string
		present bool // tablet в живом интерфейсе после операции
		hint    bool // подсказка --restore для ресинхронизации
	}{
		{name: "error before apply", modes: map[int]string{1: faultBefore}, code: errs.Internal, result: "failed",
			steps: []string{"write-config", "apply", "observe", "rollback-config"}},
		{name: "error after full apply", modes: map[int]string{1: faultAfter}, code: 0, result: "ok",
			steps: []string{"write-config", "apply", "observe"}, present: true},
		{name: "timeout after apply", modes: map[int]string{1: faultTimeout}, code: 0, result: "ok",
			steps: []string{"write-config", "apply", "observe"}, present: true},
		{name: "partial apply compensated", modes: map[int]string{1: faultPartial}, code: errs.Internal, result: "compensated",
			steps: []string{"write-config", "apply", "observe", "compensate", "observe", "rollback-config"}},
		{name: "compensation fails", modes: map[int]string{1: faultPartial, 2: faultBefore}, code: errs.Internal, result: "inconsistent",
			steps: []string{"write-config", "apply", "observe", "compensate", "observe", "rollback-config"}, present: true, hint: true},
		{name: "state cannot be observed", modes: map[int]string{1: faultPartial}, blind: true,
			code: errs.Internal, result: "unknown",
			steps: []string{"write-config", "apply", "observe", "compensate", "observe", "rollback-config"}, hint: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			path := setupAWG0(t, e, true)
			orig := e.read(path)
			live := newLive(e, "awg", "awg0", path, true)
			e.mustRun(0, "--history", "--interface", "awg0")
			phone := peerKey(t, orig, "phone-sergei")
			phoneLive := live.snapshot(phone)
			live.sets, live.dumps = 0, 0
			live.setFault = faultOn(tt.modes)
			if tt.blind {
				live.dumpFails = func(int) bool { return live.sets >= 1 }
			}

			e.mustRun(tt.code, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0", "--psk")
			rec := lastRecord(t, e, "awg0")
			if rec.Action != "add-client" || !strIs(rec.Result, tt.result) || !intIs(rec.ExitCode, tt.code) {
				t.Fatalf("record result = %v, exit %v; want %s, %d", rec.Result, rec.ExitCode, tt.result, tt.code)
			}
			if got := steps(rec); !slices.Equal(got, tt.steps) {
				t.Fatalf("steps = %q; want %q", got, tt.steps)
			}
			var tablet string
			for _, p := range rec.Live.Target.Peers {
				tablet = p.PublicKey
			}
			if tablet == "" {
				t.Fatalf("live.target has no affected peer: %+v", rec.Live.Target)
			}
			if got := live.peer(tablet) != nil; got != tt.present {
				t.Fatalf("tablet live = %v; want %v (peers %q)", got, tt.present, live.pubs())
			}
			if live.snapshot(phone) != phoneLive {
				t.Fatal("unrelated live peer changed")
			}
			if tt.code == 0 {
				p, ok := conf.Parse([]byte(e.read(path))).PeerByID("tablet")
				if !ok || p.PublicKey() != tablet || !strings.Contains(e.stdout.String(), "[Interface]") {
					t.Fatal("verified change must keep the config and print the client config")
				}
				if !strings.Contains(e.stderr.String(), "warning") || !intIs(rec.Revision, 2) {
					t.Fatalf("verified change needs a warning and a revision: %q, %+v", e.stderr, rec.Revision)
				}
				if apply := rec.Steps[1]; apply.Error == nil || (apply.ExitCode == nil) {
					t.Fatalf("apply step must keep the command error: %+v", apply)
				}
			} else {
				if e.read(path) != orig || e.stdout.Len() != 0 || rec.Revision != nil {
					t.Fatal("failed change must roll back the config and print nothing")
				}
				if !strings.Contains(e.stderr.String(), tt.result) {
					t.Fatalf("stderr must name the result %q: %q", tt.result, e.stderr)
				}
			}
			if hint := strings.Contains(e.stderr.String(), "krot --restore --interface awg0 --revision 1"); hint != tt.hint {
				t.Fatalf("restore hint = %v; want %v: %q", hint, tt.hint, e.stderr)
			}
			for i, s := range rec.Steps {
				if s.Step == "observe" && i > 0 && s.Peers == nil && tt.result != "unknown" {
					t.Fatalf("observe step %d has no peers: %+v", i, s)
				}
				if s.Step == "compensate" && !strIs(s.Command, "awg set awg0 peer "+tablet+" remove") {
					t.Fatalf("compensation must remove only the new peer: %+v", s)
				}
			}
			for _, c := range e.fake.Calls {
				if strings.Contains(c.String(), phone) {
					t.Fatalf("command touched an unrelated peer: %q", c.String())
				}
			}
			assertOnlyPeerOps(t, e, "awg", "awg0")
		})
	}
}

// SPEC 6.20, 6.6–6.8: удаление, блокировка и разблокировка проверяются наблюдением.
func TestClientOpsLiveOutcomes(t *testing.T) {
	t.Run("lock error but removed", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		live := newLive(e, "awg", "awg0", path, true)
		live.setFault = faultOn(map[int]string{1: faultAfter})
		e.mustRun(0, "--lock-client", "--interface", "awg0", "--id", "phone-sergei")
		if p, _ := conf.Parse([]byte(e.read(path))).PeerByID("phone-sergei"); !p.Locked {
			t.Fatal("lock not kept after verified removal")
		}
		if rec := lastRecord(t, e, "awg0"); !strIs(rec.Result, "ok") || !strings.Contains(e.stderr.String(), "warning") {
			t.Fatalf("record %+v, stderr %q", rec, e.stderr)
		}
		assertOnlyPeerOps(t, e, "awg", "awg0")
	})
	t.Run("delete error before apply", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		orig := e.read(path)
		live := newLive(e, "awg", "awg0", path, true)
		live.setFault = faultOn(map[int]string{1: faultBefore})
		e.mustRun(errs.Internal, "--delete-client", "--interface", "awg0", "--id", "phone-sergei")
		if e.read(path) != orig || live.peer(peerKey(t, orig, "phone-sergei")) == nil {
			t.Fatal("failed delete must keep the config and the live peer")
		}
		if rec := lastRecord(t, e, "awg0"); !strIs(rec.Result, "failed") {
			t.Fatalf("record %+v", rec)
		}
	})
	t.Run("unlock partial compensated", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		orig := e.read(path)
		live := newLive(e, "awg", "awg0", path, true)
		live.setFault = faultOn(map[int]string{1: faultPartial})
		e.mustRun(errs.Internal, "--unlock-client", "--interface", "awg0", "--id", "laptop-old")
		laptop := peerKey(t, orig, "laptop-old")
		if e.read(path) != orig || live.peer(laptop) != nil {
			t.Fatal("partial unlock must be compensated and rolled back")
		}
		rec := lastRecord(t, e, "awg0")
		if !strIs(rec.Result, "compensated") || !slices.Contains(e.fake.CommandLines(), "awg set awg0 peer "+laptop+" remove") {
			t.Fatalf("record %+v, calls %q", rec, e.fake.CommandLines())
		}
		assertOnlyPeerOps(t, e, "awg", "awg0")
	})
	t.Run("pre-observation failure", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		orig := e.read(path)
		live := newLive(e, "awg", "awg0", path, true)
		live.dumpFails = func(int) bool { return true }
		e.mustRun(errs.Internal, "--lock-client", "--interface", "awg0", "--id", "phone-sergei")
		if e.read(path) != orig || e.calledPrefix("awg set") {
			t.Fatal("changes made without the previous live state")
		}
		for _, r := range journal(t, e, "awg0") {
			if r.Kind == "operation" {
				t.Fatalf("rejected operation recorded: %+v", r)
			}
		}
	})
}

// SPEC 6.5, 6.8, 6.20 п. 2: адреса, точно совпадающие с префиксом живого peer'а, заняты;
// ручной --ip и разблокировка с таким адресом — код 5 без изменений.
func TestLiveAllowedIPsConflicts(t *testing.T) {
	const foreign = "ForeignLivePeerAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	t.Run("manual address", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		orig := e.read(path)
		live := newLive(e, "awg", "awg0", path, true)
		live.add(foreign, "", "10.8.0.4/32")
		e.mustRun(errs.Conflict, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0", "--ip", "10.8.0.4/32")
		if e.read(path) != orig || e.calledPrefix("awg set") || !slices.Equal(live.peer(foreign).allowed, []string{"10.8.0.4/32"}) {
			t.Fatal("conflicting address changed the config or the live interface")
		}
	})
	t.Run("automatic address skips live prefixes", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		live := newLive(e, "awg", "awg0", path, true)
		live.add(foreign, "", "10.8.0.4/32", "fd00:8::3/128")
		e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0")
		p, _ := conf.Parse([]byte(e.read(path))).PeerByID("tablet")
		if got := p.AllowedIPs(); !slices.Equal(got, []string{"10.8.0.5/32", "fd00:8::4/128"}) {
			t.Fatalf("allocated %q; want addresses after the live ones", got)
		}
		if !slices.Equal(live.peer(foreign).allowed, []string{"10.8.0.4/32", "fd00:8::3/128"}) {
			t.Fatal("live peer lost its prefixes")
		}
	})
	t.Run("routes are not occupied", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		live := newLive(e, "awg", "awg0", path, true)
		live.add(foreign, "", "10.8.0.0/28")
		e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0", "--ip", "10.8.0.4/32")
	})
	t.Run("unlock", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		orig := e.read(path)
		live := newLive(e, "awg", "awg0", path, true)
		live.add(foreign, "", "10.8.0.3/32")
		e.mustRun(errs.Conflict, "--unlock-client", "--interface", "awg0", "--id", "laptop-old")
		if e.read(path) != orig || e.calledPrefix("awg set") {
			t.Fatal("conflicting unlock changed the config or the live interface")
		}
	})
}
