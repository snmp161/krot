package cli

import (
	"testing"
	"time"

	"github.com/snmp161/krot/internal/errs"
)

// SPEC 4.3 ¹ ²: для --restore и --prune-history обязателен ровно один параметр пары.
func TestOneOfPairs(t *testing.T) {
	for a, pair := range specOneOf {
		base := []string{"--" + string(a), "--interface", "wg0"}
		if got := code(parseErr(base)); got != errs.Usage {
			t.Errorf("--%s without --%s and --%s: code %d; want 2", a, pair[0], pair[1], got)
		}
		both := append(append(append([]string{}, base...), flagArgs(pair[0], a)...), flagArgs(pair[1], a)...)
		if got := code(parseErr(both)); got != errs.Usage {
			t.Errorf("--%s with both --%s and --%s: code %d; want 2", a, pair[0], pair[1], got)
		}
		for _, p := range pair {
			args := append(append([]string{}, base...), flagArgs(p, a)...)
			if _, err := Parse(args); err != nil {
				t.Errorf("--%s with only --%s: %v", a, p, err)
			}
		}
	}
}

// SPEC 4.4: --revision и --keep — целые числа 1..999999; иначе код 3.
func TestRevisionAndKeepValues(t *testing.T) {
	c, err := Parse([]string{"--restore", "--interface", "awg0", "--revision", "999999"})
	if err != nil || c.Revision != 999999 || c.Action != ActRestore {
		t.Fatalf("--revision 999999: %+v, %v", c, err)
	}
	c, err = Parse([]string{"--prune-history", "--interface", "awg0", "--keep", "1", "--yes"})
	if err != nil || c.Keep != 1 || !c.Yes || c.Action != ActPruneHistory {
		t.Fatalf("--keep 1: %+v, %v", c, err)
	}
	for _, v := range []string{"0", "1000000", "-1", "1.5", "abc", "", " 5", "0x10"} {
		if got := code(parseErr([]string{"--restore", "--interface", "awg0", "--revision", v})); got != errs.Invalid {
			t.Errorf("--revision %q: code %d; want 3", v, got)
		}
		if got := code(parseErr([]string{"--prune-history", "--interface", "awg0", "--keep", v})); got != errs.Invalid {
			t.Errorf("--keep %q: code %d; want 3", v, got)
		}
	}
}

// SPEC 4.4: дата и время --at/--before; без смещения — UTC, дата без времени — 00:00:00 UTC.
func TestHistoryMoments(t *testing.T) {
	utc := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	valid := map[string]time.Time{
		"2026-12-01":                utc("2026-12-01T00:00:00Z"),
		"2026-12-01T10:05":          utc("2026-12-01T10:05:00Z"),
		"2026-12-01 10:05":          utc("2026-12-01T10:05:00Z"),
		"2026-12-01T10:05:12":       utc("2026-12-01T10:05:12Z"),
		"2026-12-01 10:05:12":       utc("2026-12-01T10:05:12Z"),
		"2026-12-01T10:05:12Z":      utc("2026-12-01T10:05:12Z"),
		"2026-12-01T10:05Z":         utc("2026-12-01T10:05:00Z"),
		"2026-12-01T13:05:12+03:00": utc("2026-12-01T10:05:12Z"),
		"2026-12-01 07:05:12-03:00": utc("2026-12-01T10:05:12Z"),
		"2028-02-29":                utc("2028-02-29T00:00:00Z"),
	}
	for in, want := range valid {
		c, err := Parse([]string{"--restore", "--interface", "awg0", "--at", in})
		if err != nil || !c.At.Equal(want) {
			t.Errorf("--at %q: %v, %v; want %v", in, c, err, want)
			continue
		}
		c, err = Parse([]string{"--prune-history", "--interface", "awg0", "--before", in})
		if err != nil || !c.Before.Equal(want) {
			t.Errorf("--before %q: %v, %v; want %v", in, c, err, want)
		}
	}
	for _, in := range []string{
		"", "now", "2026-13-01", "2026-02-30", "2027-02-29", "12/01/2026", "2026-12-1",
		"2026-12-01T10", "2026-12-01T25:00", "2026-12-01T10:60", "2026-12-01T10:05:61",
		"2026-12-01Z", "2026-12-01+03:00", "2026-12-01T10:05:12+3", "2026-12-01T10:05:12.5Z",
		"2026-12-01  10:05", "2026-12-01T10:05:12 Z", "1764583512",
	} {
		if got := code(parseErr([]string{"--restore", "--interface", "awg0", "--at", in})); got != errs.Invalid {
			t.Errorf("--at %q: code %d; want 3", in, got)
		}
		if got := code(parseErr([]string{"--prune-history", "--interface", "awg0", "--before", in})); got != errs.Invalid {
			t.Errorf("--before %q: code %d; want 3", in, got)
		}
	}
}

// SPEC 4.6: автодополнение предлагает новые действия и их параметры из матрицы 4.3.
func TestHistoryCompletionOptions(t *testing.T) {
	top := completionOptions("")
	for _, want := range []string{"--history", "--restore", "--prune-history"} {
		if !contains(top, want) {
			t.Errorf("top-level completion misses %s: %q", want, top)
		}
	}
	for a, want := range map[Action][]string{
		ActHistory:      {"--interface", "--id", "--json"},
		ActRestore:      {"--interface", "--revision", "--at", "--yes"},
		ActPruneHistory: {"--interface", "--keep", "--before", "--yes"},
	} {
		got := completionOptions(a)
		for _, w := range want {
			if !contains(got, w) {
				t.Errorf("--%s completion misses %s: %q", a, w, got)
			}
		}
	}
}

// SPEC 4.2, 4.3: справка перечисляет все действия и параметры, включая историю (T84).
func TestUsageListsActionsAndFlags(t *testing.T) {
	tokens := usageTokenPattern.FindAllString(usageText, -1)
	for _, a := range allActions {
		if !contains(tokens, "--"+string(a)) {
			t.Errorf("usage misses action --%s", a)
		}
	}
	for _, p := range paramTable {
		if !contains(tokens, "--"+p.name) {
			t.Errorf("usage misses flag --%s", p.name)
		}
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
