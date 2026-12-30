package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func newIface(t *testing.T) (*Iface, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "var/lib/krot")
	return Store{Dir: root}.Interface("awg0"), root
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func sampleRecord(action, at string) Record {
	return Record{
		Kind:        KindOperation,
		Time:        at,
		Started:     ptr(at),
		Action:      action,
		Client:      ptr("phone"),
		Args:        map[string]any{"interface": "awg0", "id": "phone", "psk": true},
		User:        ptr("alice"),
		KrotVersion: "v1.2.3",
		Revision:    ptr(2),
		Result:      ptr("ok"),
		ExitCode:    ptr(0),
		Config: ConfigStates{
			Previous: &ConfigState{Path: "/etc/amnezia/amneziawg/awg0.conf", Revision: ptr(1), SHA256: strings.Repeat("a", 64)},
			Target:   &ConfigState{Path: "/etc/amnezia/amneziawg/awg0.conf", Revision: ptr(2), SHA256: strings.Repeat("b", 64)},
			Current:  &ConfigState{Path: "/etc/amnezia/amneziawg/awg0.conf", Revision: ptr(2), SHA256: strings.Repeat("b", 64)},
		},
		Live: &LiveStates{
			Previous: &LiveState{Status: "up", PeersTotal: ptr(1), Digest: ptr(strings.Repeat("c", 64)), Peers: []PeerState{}},
			Current: &LiveState{Status: "up", PeersTotal: ptr(2), Digest: ptr(strings.Repeat("d", 64)), Peers: []PeerState{
				{PublicKey: "key", Present: true, AllowedIPs: []string{"10.8.0.2/32"}, PSK: true},
			}},
		},
		Steps: []Step{
			{Time: at, Step: "write-config"},
			{Time: at, Step: "apply", Command: ptr("awg set awg0 peer key allowed-ips 10.8.0.2/32 preshared-key /dev/stdin")},
		},
	}
}

// SPEC 5.6: ревизии — точные копии конфига в revisions/NNNNNN.conf с правами 0600,
// каталоги истории — 0700, номера читаются по возрастанию.
func TestRevisions(t *testing.T) {
	h, root := newIface(t)
	if h.Exists() {
		t.Fatal("history exists before the first write")
	}
	if revs, err := h.Revisions(); err != nil || len(revs) != 0 {
		t.Fatalf("Revisions on empty history = %v, %v", revs, err)
	}
	contents := map[int]string{1: "# first\n", 2: "# second\n", 10: "[Interface]\r\nPrivateKey = x\r\n"}
	for _, n := range []int{10, 1, 2} {
		if err := h.WriteRevision(n, []byte(contents[n])); err != nil {
			t.Fatal(err)
		}
	}
	if !h.Exists() {
		t.Fatal("history does not exist after a write")
	}
	revs, err := h.Revisions()
	if err != nil || !slices.Equal(revs, []int{1, 2, 10}) {
		t.Fatalf("Revisions = %v, %v; want [1 2 10]", revs, err)
	}
	for n, want := range contents {
		got, err := h.ReadRevision(n)
		if err != nil || string(got) != want {
			t.Fatalf("ReadRevision(%d) = %q, %v; want %q", n, got, err, want)
		}
	}
	file := filepath.Join(root, "interfaces/awg0/revisions/000010.conf")
	if got := mode(t, file); got != 0o600 {
		t.Fatalf("revision mode = %o; want 600", got)
	}
	for _, dir := range []string{root, filepath.Join(root, "interfaces"), filepath.Join(root, "interfaces/awg0"), filepath.Join(root, "interfaces/awg0/revisions")} {
		if got := mode(t, dir); got != 0o700 {
			t.Fatalf("%s mode = %o; want 700", dir, got)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, "interfaces/awg0/revisions"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".conf") || len(e.Name()) != len("000001.conf") {
			t.Fatalf("unexpected file in revisions: %s", e.Name())
		}
	}
	if _, err := h.ReadRevision(3); err == nil {
		t.Fatal("ReadRevision of a missing revision succeeded")
	}
}

// SPEC 5.6: журнал — JSON Lines с полями записи и `steps: []` без шагов; права 0600.
func TestJournal(t *testing.T) {
	h, root := newIface(t)
	if recs, err := h.Records(); err != nil || len(recs) != 0 {
		t.Fatalf("Records on empty history = %v, %v", recs, err)
	}
	first := sampleRecord("add-client", "2026-12-01T10:05:12Z")
	second := Record{Kind: KindExternal, Time: "2026-12-01T11:00:00Z", Action: "config", KrotVersion: "v1.2.3",
		Config: ConfigStates{Previous: first.Config.Current, Current: &ConfigState{Path: "/etc/amnezia/amneziawg/awg0.conf", Revision: ptr(3), SHA256: strings.Repeat("e", 64)}}}
	for _, r := range []Record{first, second} {
		if err := h.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	recs, err := h.Records()
	if err != nil {
		t.Fatal(err)
	}
	second.Steps = []Step{}
	if len(recs) != 2 || !reflect.DeepEqual(recs[0], first) || !reflect.DeepEqual(recs[1], second) {
		t.Fatalf("Records = %+v\nwant %+v and %+v", recs, first, second)
	}
	path := filepath.Join(root, "interfaces/awg0/journal.jsonl")
	if got := mode(t, path); got != 0o600 {
		t.Fatalf("journal mode = %o; want 600", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 2 || !strings.HasSuffix(string(data), "\n") {
		t.Fatalf("journal is not JSON Lines:\n%s", data)
	}
	keys := []string{"kind", "time", "started", "action", "client", "args", "user", "krot_version",
		"revision", "restored_revision", "result", "exit_code", "config", "live", "steps"}
	for i, line := range lines {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		if len(m) != len(keys) {
			t.Fatalf("line %d has fields %v; want exactly %v", i+1, sortedKeys(m), keys)
		}
		for _, k := range keys {
			if _, ok := m[k]; !ok {
				t.Fatalf("line %d misses %q: %s", i+1, k, line)
			}
		}
		for _, k := range []string{"previous", "target", "current"} {
			var cfg map[string]json.RawMessage
			if err := json.Unmarshal(m["config"], &cfg); err != nil {
				t.Fatal(err)
			}
			if _, ok := cfg[k]; !ok {
				t.Fatalf("line %d: config misses %q", i+1, k)
			}
		}
	}
	if !strings.Contains(lines[1], `"steps":[]`) || !strings.Contains(lines[1], `"live":null`) || !strings.Contains(lines[1], `"result":null`) {
		t.Fatalf("external record must have steps [], live null, result null: %s", lines[1])
	}
	if !strings.Contains(lines[0], `"psk":true`) || strings.Contains(lines[0], `"keepalive":"`) {
		t.Fatalf("peer state is not encoded per SPEC 5.6: %s", lines[0])
	}
}

func sortedKeys(m map[string]json.RawMessage) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// SPEC 5.6: неполная последняя строка пропускается, следующая запись начинается с новой строки.
func TestJournalTruncatedLine(t *testing.T) {
	h, root := newIface(t)
	first := sampleRecord("lock-client", "2026-12-01T10:00:00Z")
	if err := h.Append(first); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "interfaces/awg0/journal.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"kind":"operation","time":"2026-12-01T10:0`); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	recs, err := h.Records()
	if err != nil || len(recs) != 1 || recs[0].Action != "lock-client" {
		t.Fatalf("Records with a truncated line = %+v, %v", recs, err)
	}
	second := sampleRecord("unlock-client", "2026-12-01T10:01:00Z")
	if err := h.Append(second); err != nil {
		t.Fatal(err)
	}
	recs, err = h.Records()
	if err != nil || len(recs) != 2 || recs[1].Action != "unlock-client" {
		t.Fatalf("Records after append = %+v, %v", recs, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[2], `{"kind":"operation"`) {
		t.Fatalf("new record does not start on a new line:\n%s", data)
	}
}

// SPEC 5.6: pending.json записывается атомарно с правами 0600 и удаляется после завершения.
func TestPending(t *testing.T) {
	h, root := newIface(t)
	if p, err := h.Pending(); err != nil || p != nil {
		t.Fatalf("Pending on empty history = %+v, %v", p, err)
	}
	r := sampleRecord("add-client", "2026-12-01T10:05:12Z")
	r.Result, r.ExitCode, r.Revision = nil, nil, nil
	if err := h.SetPending(r); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "interfaces/awg0/pending.json")
	if got := mode(t, path); got != 0o600 {
		t.Fatalf("pending mode = %o; want 600", got)
	}
	p, err := h.Pending()
	if err != nil || p == nil || !reflect.DeepEqual(*p, r) {
		t.Fatalf("Pending = %+v, %v; want %+v", p, err, r)
	}
	if err := h.ClearPending(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("pending.json not removed: %v", err)
	}
	if err := h.ClearPending(); err != nil {
		t.Fatalf("second ClearPending: %v", err)
	}
	matches, err := filepath.Glob(filepath.Join(root, "interfaces/awg0/.*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("temporary files left: %v, %v", matches, err)
	}
}

// SPEC 6.19: очистка удаляет ревизии до keepFrom и записи журнала раньше since;
// журнал перезаписывается с правами 0600.
func TestPrune(t *testing.T) {
	h, root := newIface(t)
	times := []string{"2026-12-01T10:00:00Z", "2026-12-02T10:00:00Z", "2026-12-03T10:00:00Z", "2026-12-04T10:00:00Z", "2026-12-05T10:00:00Z"}
	for i, at := range times {
		if err := h.WriteRevision(i+1, []byte(at+"\n")); err != nil {
			t.Fatal(err)
		}
		if err := h.Append(sampleRecord("add-client", at)); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Prune(4, times[3]); err != nil {
		t.Fatal(err)
	}
	revs, err := h.Revisions()
	if err != nil || !slices.Equal(revs, []int{4, 5}) {
		t.Fatalf("Revisions after prune = %v, %v; want [4 5]", revs, err)
	}
	recs, err := h.Records()
	if err != nil || len(recs) != 2 || recs[0].Time != times[3] || recs[1].Time != times[4] {
		t.Fatalf("Records after prune = %+v, %v", recs, err)
	}
	if got := mode(t, filepath.Join(root, "interfaces/awg0/journal.jsonl")); got != 0o600 {
		t.Fatalf("journal mode after prune = %o; want 600", got)
	}
	if got, err := h.ReadRevision(5); err != nil || string(got) != times[4]+"\n" {
		t.Fatalf("kept revision changed: %q, %v", got, err)
	}
}

// SPEC 5.6: ошибки файловой системы истории возвращаются вызывающему коду, а не
// скрываются; повреждённый pending.json — ошибка.
func TestStoreErrors(t *testing.T) {
	root := filepath.Join(t.TempDir(), "var/lib/krot")
	if err := os.MkdirAll(filepath.Dir(root), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := Store{Dir: root}.Interface("awg0")
	if err := h.WriteRevision(1, []byte("x")); err == nil {
		t.Error("WriteRevision under a file succeeded")
	}
	if err := h.Append(sampleRecord("add-client", "2026-12-01T10:00:00Z")); err == nil {
		t.Error("Append under a file succeeded")
	}
	if err := h.SetPending(sampleRecord("add-client", "2026-12-01T10:00:00Z")); err == nil {
		t.Error("SetPending under a file succeeded")
	}
	if _, err := h.Records(); err == nil {
		t.Error("Records under a file succeeded")
	}
	if _, err := h.Revisions(); err == nil {
		t.Error("Revisions under a file succeeded")
	}
	if _, err := h.Pending(); err == nil {
		t.Error("Pending under a file succeeded")
	}
	if err := h.ClearPending(); err == nil {
		t.Error("ClearPending under a file succeeded")
	}
	if err := h.Prune(1, ""); err == nil {
		t.Error("Prune under a file succeeded")
	}

	good, dir := newIface(t)
	if err := good.SetPending(sampleRecord("add-client", "2026-12-01T10:00:00Z")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "interfaces/awg0/pending.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := good.Pending(); err == nil {
		t.Error("broken pending.json accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "interfaces/awg0/revisions"), nil, 0o600); err == nil {
		if _, err := good.Revisions(); err == nil {
			t.Error("Revisions on a file succeeded")
		}
	}
}
