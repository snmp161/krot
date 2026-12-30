package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/history"
)

// Записи журнала в формате SPEC 5.6; лишние поля запрещены при разборе.
type jConfig struct {
	Path     string `json:"path"`
	Revision *int   `json:"revision"`
	SHA256   string `json:"sha256"`
}

type jPeer struct {
	PublicKey  string   `json:"public_key"`
	Present    bool     `json:"present"`
	AllowedIPs []string `json:"allowed_ips"`
	PSK        bool     `json:"psk"`
	Keepalive  *string  `json:"keepalive"`
}

type jLive struct {
	Status     string  `json:"status"`
	PeersTotal *int    `json:"peers_total"`
	Digest     *string `json:"digest"`
	Peers      []jPeer `json:"peers"`
}

type jStep struct {
	Time     string  `json:"time"`
	Step     string  `json:"step"`
	Command  *string `json:"command"`
	ExitCode *int    `json:"exit_code"`
	Error    *string `json:"error"`
	Peers    []jPeer `json:"peers"`
}

type jRecord struct {
	Kind             string         `json:"kind"`
	Time             string         `json:"time"`
	Started          *string        `json:"started"`
	Action           string         `json:"action"`
	Client           *string        `json:"client"`
	Args             map[string]any `json:"args"`
	User             *string        `json:"user"`
	KrotVersion      string         `json:"krot_version"`
	Revision         *int           `json:"revision"`
	RestoredRevision *int           `json:"restored_revision"`
	Result           *string        `json:"result"`
	ExitCode         *int           `json:"exit_code"`
	Config           struct {
		Previous *jConfig `json:"previous"`
		Target   *jConfig `json:"target"`
		Current  *jConfig `json:"current"`
	} `json:"config"`
	Live *struct {
		Previous *jLive `json:"previous"`
		Target   *jLive `json:"target"`
		Current  *jLive `json:"current"`
	} `json:"live"`
	Steps []jStep `json:"steps"`
}

func decodeRecord(t *testing.T, line []byte) jRecord {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var r jRecord
	if err := dec.Decode(&r); err != nil {
		t.Fatalf("journal record does not match SPEC 5.6: %v\n%s", err, line)
	}
	if r.Steps == nil {
		t.Fatalf("steps must be [] rather than null: %s", line)
	}
	return r
}

func (e *env) historyDir(iface string) string {
	return filepath.Join(e.app.Paths.StateDir, "interfaces", iface)
}

// journal читает journal.jsonl интерфейса строго по формату SPEC 5.6.
func journal(t *testing.T, e *env, iface string) []jRecord {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.historyDir(iface), "journal.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []jRecord
	for _, line := range bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) {
		out = append(out, decodeRecord(t, line))
	}
	return out
}

func revisions(t *testing.T, e *env, iface string) []int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(e.historyDir(iface), "revisions"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	for _, en := range entries {
		name := strings.TrimSuffix(en.Name(), ".conf")
		n, err := strconv.Atoi(name)
		if err != nil || len(name) != 6 || en.Name() != name+".conf" {
			t.Fatalf("unexpected revision file %s", en.Name())
		}
		out = append(out, n)
	}
	return out
}

func revisionText(t *testing.T, e *env, iface string, n int) string {
	t.Helper()
	return e.read(filepath.Join(e.historyDir(iface), "revisions", strconv.Itoa(1000000 + n)[1:]+".conf"))
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func steps(r jRecord) []string {
	var out []string
	for _, s := range r.Steps {
		out = append(out, s.Step)
	}
	return out
}

func intIs(p *int, want int) bool       { return p != nil && *p == want }
func strIs(p *string, want string) bool { return p != nil && *p == want }

func livePeer(l *jLive, pub string) *jPeer {
	if l == nil {
		return nil
	}
	for i := range l.Peers {
		if l.Peers[i].PublicKey == pub {
			return &l.Peers[i]
		}
	}
	return nil
}

func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

func (e *env) stamp() string { return e.now.UTC().Format("2006-01-02T15:04:05Z") }

// SPEC 5.6, 6.5–6.8: клиентские операции записываются в журнал с конфигом и живым
// состоянием до и после; первое обнаружение конфига без истории — внешнее изменение.
func TestJournalClientOperations(t *testing.T) {
	e := newEnv(t)
	e.vars["SUDO_USER"] = "alice"
	path := setupAWG0(t, e, true)
	orig := e.read(path)
	live := newLive(e, "awg", "awg0", path, true)
	phone := peerKey(t, orig, "phone-sergei")
	phoneLive := live.snapshot(phone)

	e.tick(time.Minute)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0", "--psk")
	added := e.read(path)
	tp, ok := conf.Parse([]byte(added)).PeerByID("tablet")
	if !ok {
		t.Fatal("tablet not added")
	}
	tablet := tp.PublicKey()

	recs := journal(t, e, "awg0")
	if len(recs) != 2 {
		t.Fatalf("journal has %d records; want external config + add-client: %+v", len(recs), recs)
	}
	ext := recs[0]
	if ext.Kind != "external" || ext.Action != "config" || !intIs(ext.Revision, 1) || ext.Result != nil ||
		ext.ExitCode != nil || ext.Started != nil || ext.Args != nil || ext.Client != nil || ext.Time != e.stamp() {
		t.Fatalf("first detection record: %+v", ext)
	}
	if ext.Config.Previous != nil || ext.Config.Current == nil || !intIs(ext.Config.Current.Revision, 1) ||
		ext.Config.Current.SHA256 != sum(orig) || ext.Config.Current.Path != path {
		t.Fatalf("first detection config: %+v", ext.Config)
	}

	op := recs[1]
	wantArgs := map[string]any{"interface": "awg0", "id": "tablet", "allowed-ips": "0.0.0.0/0", "psk": true}
	if op.Kind != "operation" || op.Action != "add-client" || !strIs(op.Client, "tablet") || !reflect.DeepEqual(op.Args, wantArgs) ||
		!strIs(op.User, "alice") || op.KrotVersion != "v1.2.3" || !intIs(op.Revision, 2) || op.RestoredRevision != nil ||
		!strIs(op.Result, "ok") || !intIs(op.ExitCode, 0) || op.Time != e.stamp() || !strIs(op.Started, e.stamp()) {
		t.Fatalf("add-client record: %+v", op)
	}
	if !intIs(op.Config.Previous.Revision, 1) || op.Config.Previous.SHA256 != sum(orig) ||
		op.Config.Target.SHA256 != sum(added) || !intIs(op.Config.Current.Revision, 2) || op.Config.Current.SHA256 != sum(added) {
		t.Fatalf("add-client config states: %+v", op.Config)
	}
	if op.Live == nil || op.Live.Previous.Status != "up" || !intIs(op.Live.Previous.PeersTotal, 1) ||
		!intIs(op.Live.Current.PeersTotal, 2) || op.Live.Previous.Digest == nil || op.Live.Current.Digest == nil ||
		*op.Live.Previous.Digest == *op.Live.Current.Digest {
		t.Fatalf("add-client live states: %+v", op.Live)
	}
	if p := livePeer(op.Live.Previous, tablet); p == nil || p.Present {
		t.Fatalf("live.previous must record tablet as absent: %+v", op.Live.Previous)
	}
	if p := livePeer(op.Live.Current, tablet); p == nil || !p.Present || !p.PSK || !sameSet(p.AllowedIPs, tp.AllowedIPs()) {
		t.Fatalf("live.current must record tablet as present: %+v", op.Live.Current)
	}
	if got := steps(op); !slices.Equal(got, []string{"write-config", "apply"}) {
		t.Fatalf("add-client steps = %q", got)
	}
	wantCmd := "awg set awg0 peer " + tablet + " allowed-ips " + strings.Join(tp.AllowedIPs(), ",") + " preshared-key /dev/stdin"
	if a := op.Steps[1]; !strIs(a.Command, wantCmd) || a.ExitCode != nil || a.Error != nil || a.Peers != nil {
		t.Fatalf("apply step = %+v; want command %q", a, wantCmd)
	}
	// Секреты не попадают в журнал: ни PSK, ни приватный ключ сервера (SPEC 5.6).
	raw := e.read(filepath.Join(e.historyDir("awg0"), "journal.jsonl"))
	srvIfc, _ := conf.Parse([]byte(orig)).Interface()
	for _, secret := range []string{tp.PresharedKey(), srvIfc.Get("PrivateKey")} {
		if secret == "" || strings.Contains(raw, secret) {
			t.Fatalf("journal leaks a secret %q", secret)
		}
	}
	if got := revisions(t, e, "awg0"); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("revisions = %v; want [1 2]", got)
	}
	if revisionText(t, e, "awg0", 1) != orig || revisionText(t, e, "awg0", 2) != added {
		t.Fatal("revision contents differ from the configs")
	}
	if live.snapshot(phone) != phoneLive {
		t.Fatal("unrelated live peer changed")
	}

	e.tick(time.Minute)
	e.mustRun(0, "--delete-client", "--interface", "awg0", "--id", "tablet")
	recs = journal(t, e, "awg0")
	del := recs[len(recs)-1]
	if len(recs) != 3 || del.Action != "delete-client" || !intIs(del.Revision, 3) || !strIs(del.Result, "ok") {
		t.Fatalf("delete-client record: %+v", del)
	}
	if got := steps(del); !slices.Equal(got, []string{"write-config", "apply"}) || !strIs(del.Steps[1].Command, "awg set awg0 peer "+tablet+" remove") {
		t.Fatalf("delete-client steps: %+v", del.Steps)
	}
	if p := livePeer(del.Live.Previous, tablet); p == nil || !p.Present {
		t.Fatalf("live.previous must record tablet as present: %+v", del.Live.Previous)
	}
	if p := livePeer(del.Live.Current, tablet); p == nil || p.Present {
		t.Fatalf("live.current must record tablet as absent: %+v", del.Live.Current)
	}
	afterDelete := e.read(path)

	e.tick(time.Minute)
	e.mustRun(0, "--lock-client", "--interface", "awg0", "--id", "phone-sergei")
	e.mustRun(0, "--lock-client", "--interface", "awg0", "--id", "phone-sergei") // already locked
	e.mustRun(0, "--unlock-client", "--interface", "awg0", "--id", "phone-sergei")
	e.mustRun(errs.Conflict, "--add-client", "--interface", "awg0", "--id", "phone-sergei", "--allowed-ips", "0.0.0.0/0")
	recs = journal(t, e, "awg0")
	var actions []string
	for _, r := range recs {
		actions = append(actions, r.Action)
	}
	if !slices.Equal(actions, []string{"config", "add-client", "delete-client", "lock-client", "unlock-client"}) {
		t.Fatalf("journal actions = %q; no-op and rejected operations must not be recorded", actions)
	}
	if got := revisions(t, e, "awg0"); !slices.Equal(got, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("revisions = %v", got)
	}
	if revisionText(t, e, "awg0", 5) != afterDelete || e.read(path) != afterDelete {
		t.Fatal("unlock must restore the config of revision 3 as revision 5")
	}
	if e.exists(filepath.Join(e.historyDir("awg0"), "pending.json")) {
		t.Fatal("pending.json left after completed operations")
	}
	assertOnlyPeerOps(t, e, "awg", "awg0")
}

// SPEC 5.6, 6.2–6.4: создание, запуск, остановка и удаление записываются в журнал;
// история переживает --delete, нумерация ревизий продолжается при повторном --create.
func TestJournalTunnelLifecycle(t *testing.T) {
	e := newEnv(t)
	live := newLive(e, "wg", "wg0", e.wgConf("wg0"), false)
	create := []string{"--create", "--type", "wg", "--ip", "10.9.0.1/24", "--port", "51821", "--endpoint", "203.0.113.1"}
	e.mustRun(0, create...)
	cfg := e.read(e.wgConf("wg0"))
	recs := journal(t, e, "wg0")
	if len(recs) != 1 {
		t.Fatalf("create journal: %+v", recs)
	}
	c := recs[0]
	if c.Action != "create" || !intIs(c.Revision, 1) || c.Config.Previous != nil || c.Config.Target.SHA256 != sum(cfg) ||
		!intIs(c.Config.Current.Revision, 1) || c.Live.Previous.Status != "down" || c.Live.Current.Status != "up" {
		t.Fatalf("create record: %+v", c)
	}
	if got := steps(c); !slices.Equal(got, []string{"write-config", "systemctl"}) || !strIs(c.Steps[1].Command, "systemctl enable --now wg-quick@wg0") {
		t.Fatalf("create steps: %+v", c.Steps)
	}
	if !live.up {
		t.Fatal("interface not started")
	}

	e.tick(time.Minute)
	e.mustRun(0, "--down", "--interface", "wg0")
	e.mustRun(0, "--down", "--interface", "wg0") // already down
	e.tick(time.Minute)
	e.mustRun(0, "--up", "--interface", "wg0")
	recs = journal(t, e, "wg0")
	if len(recs) != 3 {
		t.Fatalf("up/down journal: %+v", recs)
	}
	down, up := recs[1], recs[2]
	if down.Action != "down" || down.Revision != nil || down.Live.Previous.Status != "up" || down.Live.Current.Status != "down" ||
		!strIs(down.Steps[0].Command, "systemctl stop wg-quick@wg0") || down.Config.Previous.SHA256 != sum(cfg) || down.Config.Current.SHA256 != sum(cfg) {
		t.Fatalf("down record: %+v", down)
	}
	if up.Action != "up" || up.Live.Previous.Status != "down" || up.Live.Current.Status != "up" || !strIs(up.Steps[0].Command, "systemctl start wg-quick@wg0") {
		t.Fatalf("up record: %+v", up)
	}

	e.tick(time.Minute)
	e.mustRun(0, "--delete", "--interface", "wg0", "--yes")
	recs = journal(t, e, "wg0")
	del := recs[len(recs)-1]
	if del.Action != "delete" || del.Config.Previous.SHA256 != sum(cfg) || del.Config.Target != nil || del.Config.Current != nil ||
		!slices.Equal(steps(del), []string{"systemctl", "remove-config"}) || !strIs(del.Result, "ok") {
		t.Fatalf("delete record: %+v", del)
	}
	if got := revisions(t, e, "wg0"); !slices.Equal(got, []int{1}) {
		t.Fatalf("revisions after delete = %v", got)
	}
	e.mustRun(0, "--history", "--interface", "wg0")
	if !strings.Contains(e.stdout.String(), "delete") {
		t.Fatalf("history after delete:\n%s", e.stdout)
	}

	e.tick(time.Minute)
	e.mustRun(0, create...)
	recs = journal(t, e, "wg0")
	again := recs[len(recs)-1]
	if again.Action != "create" || !intIs(again.Revision, 2) || again.Config.Previous != nil {
		t.Fatalf("second create record: %+v", again)
	}
	if got := revisions(t, e, "wg0"); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("revisions after re-create = %v", got)
	}
}

// SPEC 5.6: внешние изменения конфига (изменение, удаление) и живого состояния
// записываются отдельными записями external перед операцией и при --history.
func TestJournalExternalChanges(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	orig := e.read(path)
	live := newLive(e, "awg", "awg0", path, true)

	e.mustRun(0, "--history", "--interface", "awg0")
	recs := journal(t, e, "awg0")
	if len(recs) != 1 || recs[0].Kind != "external" || recs[0].Action != "config" {
		t.Fatalf("--history must record only the first detection: %+v", recs)
	}

	e.tick(time.Minute)
	edited := orig + "# edited by hand\n"
	e.write(path, edited)
	e.mustRun(0, "--lock-client", "--interface", "awg0", "--id", "phone-sergei")
	recs = journal(t, e, "awg0")
	if len(recs) != 3 {
		t.Fatalf("journal after external edit: %+v", recs)
	}
	ext := recs[1]
	if ext.Kind != "external" || ext.Action != "config" || !intIs(ext.Revision, 2) || ext.Config.Previous.SHA256 != sum(orig) ||
		!intIs(ext.Config.Previous.Revision, 1) || ext.Config.Current.SHA256 != sum(edited) || !intIs(ext.Config.Current.Revision, 2) {
		t.Fatalf("external config record: %+v", ext)
	}
	if revisionText(t, e, "awg0", 2) != edited || recs[2].Action != "lock-client" || !intIs(recs[2].Revision, 3) {
		t.Fatalf("revision 2 or lock record wrong: %+v", recs[2])
	}

	e.tick(time.Minute)
	const extra = "ExtraPeerAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	live.add(extra, "", "10.8.0.77/32")
	e.mustRun(0, "--unlock-client", "--interface", "awg0", "--id", "phone-sergei")
	recs = journal(t, e, "awg0")
	if len(recs) != 5 {
		t.Fatalf("journal after external live change: %+v", recs)
	}
	lv := recs[3]
	if lv.Kind != "external" || lv.Action != "live" || lv.Revision != nil || lv.Live == nil || lv.Live.Previous == nil || lv.Live.Current == nil ||
		lv.Live.Previous.Digest == nil || lv.Live.Current.Digest == nil || *lv.Live.Previous.Digest == *lv.Live.Current.Digest {
		t.Fatalf("external live record: %+v", lv)
	}
	if p := livePeer(lv.Live.Current, extra); p == nil || !p.Present || !sameSet(p.AllowedIPs, []string{"10.8.0.77/32"}) {
		t.Fatalf("external live record must list the peer missing from the config: %+v", lv.Live.Current)
	}
	if prev := recs[2]; prev.Live == nil || prev.Live.Current == nil || *prev.Live.Current.Digest != *lv.Live.Previous.Digest {
		t.Fatal("live.previous of the external record must be live.current of the previous record")
	}

	e.tick(time.Minute)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	live.up = false
	e.mustRun(0, createArgs("awg2", "--interface", "awg0")...)
	recs = journal(t, e, "awg0")
	n := len(recs)
	gone, created := recs[n-2], recs[n-1]
	if gone.Kind != "external" || gone.Action != "config" || gone.Config.Current != nil || gone.Config.Previous == nil || gone.Revision != nil {
		t.Fatalf("external removal record: %+v", gone)
	}
	last := revisions(t, e, "awg0")
	if created.Action != "create" || created.Config.Previous != nil || !intIs(created.Revision, last[len(last)-1]) {
		t.Fatalf("create after external removal: %+v (revisions %v)", created, last)
	}
}

// writePending записывает pending.json прерванной операции в формате SPEC 5.6.
func writePending(t *testing.T, e *env, iface string, r map[string]any) {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	e.write(filepath.Join(e.historyDir(iface), "pending.json"), string(b))
}

// SPEC 5.6: pending.json прерванной операции превращается в запись interrupted с
// наблюдениями; конфиг, совпадающий с config.target, сохраняется ревизией этой операции.
func TestJournalInterruptedOperation(t *testing.T) {
	for _, applied := range []bool{true, false} {
		t.Run(map[bool]string{true: "config written", false: "config not written"}[applied], func(t *testing.T) {
			e := newEnv(t)
			path := setupAWG0(t, e, true)
			orig := e.read(path)
			newLive(e, "awg", "awg0", path, true)
			e.mustRun(0, "--history", "--interface", "awg0")

			c := conf.Parse([]byte(orig))
			const tablet = "TabletKeyAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			c.AddPeer(conf.NewPeer{ID: "tablet", Created: e.stamp(), PublicKey: tablet, AllowedIPs: []string{"10.8.0.4/32"}})
			target := string(c.Bytes())
			if applied {
				e.write(path, target)
			}
			cfg := func(rev any, sha string) map[string]any {
				return map[string]any{"path": path, "revision": rev, "sha256": sha}
			}
			peer := func(present bool) []map[string]any {
				ips := []string{}
				if present {
					ips = []string{"10.8.0.4/32"}
				}
				return []map[string]any{{"public_key": tablet, "present": present, "allowed_ips": ips, "psk": false, "keepalive": nil}}
			}
			writePending(t, e, "awg0", map[string]any{
				"kind": "operation", "time": e.stamp(), "started": e.stamp(), "action": "add-client", "client": "tablet",
				"args": map[string]any{"interface": "awg0", "id": "tablet", "allowed-ips": "0.0.0.0/0"}, "user": nil,
				"krot_version": "v1.2.2", "revision": nil, "restored_revision": nil, "result": nil, "exit_code": nil,
				"config": map[string]any{"previous": cfg(1, sum(orig)), "target": cfg(nil, sum(target)), "current": nil},
				"live": map[string]any{
					"previous": map[string]any{"status": "up", "peers_total": 1, "digest": strings.Repeat("0", 64), "peers": peer(false)},
					"target":   map[string]any{"status": "up", "peers_total": nil, "digest": nil, "peers": peer(true)},
					"current":  nil,
				},
				"steps": []any{},
			})

			e.tick(time.Minute)
			e.mustRun(0, "--history", "--interface", "awg0")
			if !strings.Contains(e.stderr.String(), "interrupted") {
				t.Fatalf("no interrupted warning: %q", e.stderr)
			}
			if e.exists(filepath.Join(e.historyDir("awg0"), "pending.json")) {
				t.Fatal("pending.json not removed")
			}
			recs := journal(t, e, "awg0")
			var rec *jRecord
			for i := range recs {
				if recs[i].Kind == "operation" {
					rec = &recs[i]
				}
			}
			if rec == nil || rec.Action != "add-client" || !strIs(rec.Result, "interrupted") || rec.ExitCode != nil || !strIs(rec.Client, "tablet") {
				t.Fatalf("interrupted record: %+v", recs)
			}
			var observed bool
			for _, s := range rec.Steps {
				if s.Step == "observe" && len(s.Peers) == 1 && s.Peers[0].PublicKey == tablet && !s.Peers[0].Present {
					observed = true
				}
			}
			if !observed {
				t.Fatalf("interrupted record must observe the affected peer: %+v", rec.Steps)
			}
			revs := revisions(t, e, "awg0")
			if applied {
				if !intIs(rec.Revision, 2) || !slices.Equal(revs, []int{1, 2}) || revisionText(t, e, "awg0", 2) != target {
					t.Fatalf("written target config must become revision 2 of the interrupted operation: %+v, %v", rec, revs)
				}
				for _, r := range recs {
					if r.Kind == "external" && intIs(r.Revision, 2) {
						t.Fatal("target config of the interrupted operation recorded as external")
					}
				}
			} else if rec.Revision != nil || !slices.Equal(revs, []int{1}) {
				t.Fatalf("unchanged config must not create a revision: %+v, %v", rec, revs)
			}
		})
	}
}

// SPEC 5.6: ошибка записи истории до изменений — код 1 без изменений; после изменения —
// предупреждение, код по результату, pending.json обрабатывается при следующем запуске.
func TestJournalWriteFailures(t *testing.T) {
	t.Run("before changes", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		orig := e.read(path)
		newLive(e, "awg", "awg0", path, true)
		e.write(e.app.Paths.StateDir, "not a directory")
		e.mustRun(errs.Internal, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0")
		if e.read(path) != orig || e.calledPrefix("awg set") || e.stdout.Len() != 0 {
			t.Fatal("changes made although the history could not be written")
		}
		if !strings.Contains(e.stderr.String(), "history") {
			t.Fatalf("stderr: %q", e.stderr)
		}
	})
	t.Run("after changes", func(t *testing.T) {
		e := newEnv(t)
		path := setupAWG0(t, e, true)
		newLive(e, "awg", "awg0", path, true)
		e.mustRun(0, "--history", "--interface", "awg0")
		failing := errors.New("injected journal failure")
		prev := journalAppend
		journalAppend = func(h *history.Iface, r history.Record) error {
			if r.Kind == history.KindOperation {
				return failing
			}
			return prev(h, r)
		}
		t.Cleanup(func() { journalAppend = prev })
		e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0")
		if !strings.Contains(e.stdout.String(), "[Interface]") || !strings.Contains(e.stderr.String(), "injected journal failure") {
			t.Fatalf("stdout:\n%s\nstderr:\n%s", e.stdout, e.stderr)
		}
		if !e.exists(filepath.Join(e.historyDir("awg0"), "pending.json")) {
			t.Fatal("pending.json must remain after a failed final record")
		}
		journalAppend = prev
		e.tick(time.Minute)
		e.mustRun(0, "--history", "--interface", "awg0")
		recs := journal(t, e, "awg0")
		last := recs[len(recs)-1]
		if last.Action != "add-client" || !strIs(last.Result, "interrupted") || !slices.Equal(revisions(t, e, "awg0"), []int{1, 2}) {
			t.Fatalf("leftover pending.json not processed: %+v", recs)
		}
	})
}

// SPEC 6.11: каталог истории — ok, если существует с режимом 0700 или может быть создан;
// warn при режиме шире 0700; fail, если это не каталог.
func TestDoctorHistoryDir(t *testing.T) {
	line := func(e *env) string {
		for _, l := range strings.Split(e.stdout.String(), "\n") {
			if strings.HasPrefix(l, "history dir") {
				return strings.Join(strings.Fields(l), " ")
			}
		}
		t.Fatalf("no history dir check:\n%s", e.stdout)
		return ""
	}
	// Unit-тесты идут не под root: владельцем «root» считается текущий пользователь.
	prevOwner := historyOwnerUID
	historyOwnerUID = uint32(os.Getuid())
	t.Cleanup(func() { historyOwnerUID = prevOwner })

	e := newEnv(t)
	dir := e.app.Paths.StateDir
	e.mustRun(0, "--doctor")
	if got := line(e); got != "history dir ok will be created: "+dir {
		t.Fatalf("missing dir: %q", got)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.mustRun(0, "--doctor")
	if got := line(e); got != "history dir ok "+dir {
		t.Fatalf("0700 dir: %q", got)
	}
	historyOwnerUID = uint32(os.Getuid()) + 1
	e.mustRun(0, "--doctor")
	if got := line(e); !strings.HasPrefix(got, "history dir warn ") || !strings.Contains(got, dir) {
		t.Fatalf("dir not owned by root: %q", got)
	}
	historyOwnerUID = uint32(os.Getuid())
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e.mustRun(0, "--doctor")
	if got := line(e); !strings.HasPrefix(got, "history dir warn ") || !strings.Contains(got, dir) {
		t.Fatalf("0755 dir: %q", got)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	e.write(dir, "file")
	e.mustRun(errs.Env, "--doctor")
	if got := line(e); !strings.HasPrefix(got, "history dir fail ") {
		t.Fatalf("file instead of dir: %q", got)
	}
}

// SPEC 5.6: если после прерванной операции конфиг не совпадает ни с прежним, ни с целевым
// содержимым, отличия записываются внешним изменением с новой ревизией.
func TestJournalInterruptedForeignConfig(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	orig := e.read(path)
	newLive(e, "awg", "awg0", path, true)
	e.mustRun(0, "--history", "--interface", "awg0")
	edited := orig + "# edited during an interrupted operation\n"
	e.write(path, edited)
	writePending(t, e, "awg0", map[string]any{
		"kind": "operation", "time": e.stamp(), "started": e.stamp(), "action": "lock-client", "client": "phone-sergei",
		"args": map[string]any{"interface": "awg0", "id": "phone-sergei"}, "user": nil, "krot_version": "v1.2.3",
		"revision": nil, "restored_revision": nil, "result": nil, "exit_code": nil,
		"config": map[string]any{
			"previous": map[string]any{"path": path, "revision": 1, "sha256": sum(orig)},
			"target":   map[string]any{"path": path, "revision": nil, "sha256": strings.Repeat("f", 64)},
			"current":  nil,
		},
		"live": nil, "steps": []any{},
	})
	e.tick(time.Minute)
	e.mustRun(0, "--history", "--interface", "awg0")
	recs := journal(t, e, "awg0")
	if len(recs) != 3 {
		t.Fatalf("journal = %+v; want external, interrupted and external records", recs)
	}
	intr, ext := recs[1], recs[2]
	if !strIs(intr.Result, "interrupted") || intr.Revision != nil || intr.Config.Current == nil || intr.Config.Current.SHA256 != sum(orig) {
		t.Fatalf("interrupted record must keep the last known config: %+v", intr)
	}
	if ext.Kind != "external" || ext.Action != "config" || !intIs(ext.Revision, 2) || ext.Config.Current.SHA256 != sum(edited) {
		t.Fatalf("foreign config must be recorded as an external change: %+v", ext)
	}
	if revisionText(t, e, "awg0", 2) != edited {
		t.Fatal("revision 2 must hold the foreign config")
	}
}

// SPEC 5.6: нечитаемый pending.json — ошибка истории до изменений, код 1.
func TestJournalPendingUnreadable(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	orig := e.read(path)
	newLive(e, "awg", "awg0", path, true)
	e.mustRun(0, "--history", "--interface", "awg0")
	e.mkdir(filepath.Join(e.historyDir("awg0"), "pending.json"))
	e.mustRun(errs.Internal, "--lock-client", "--interface", "awg0", "--id", "phone-sergei")
	if e.read(path) != orig || e.calledPrefix("awg set") || !strings.Contains(e.stderr.String(), "cannot record the history of awg0") {
		t.Fatalf("unreadable pending.json must stop the operation before changes: %q", e.stderr)
	}
}
