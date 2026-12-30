package app

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/fsutil"
	"github.com/snmp161/krot/internal/history"
	"github.com/snmp161/krot/internal/i18n"
)

const stampLayout = "2006-01-02T15:04:05Z"

// restorePlan — восстановление ревизии (SPEC 6.18).
type restorePlan struct {
	revision int
	created  string // время создания ревизии
	data     []byte
	t        *tunnel // текущий конфиг; nil — конфига нет
	tt       *tunnel // туннель для живых операций: текущий или по пути из истории
	live     liveState
	changes  []peerChange
	adds     int
	removes  int
	updates  int
	config   bool // содержимое конфига меняется
}

func (p *restorePlan) empty() bool { return !p.config && len(p.changes) == 0 }

// key — содержание плана для сравнения с подтверждённым (SPEC 6.18 п. 5, 6.3).
func (p *restorePlan) key() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%v", p.revision, p.config)
	for _, c := range p.changes {
		fmt.Fprintf(&b, "|%s:%v:%s:%s", c.pub, c.present, strings.Join(c.allowed, ","), sha([]byte(c.psk)))
	}
	return b.String()
}

// createdAt — время записи, создавшей ревизию n; "" — неизвестно.
func (hs *histState) createdAt(n int) (string, int) {
	for i, r := range hs.records {
		if r.Revision != nil && *r.Revision == n {
			return r.Time, i
		}
	}
	return "", -1
}

// selectRevision выбирает ревизию по --revision или --at (SPEC 6.18 п. 1).
func (hs *histState) selectRevision(cmd *cli.Command) (int, string, error) {
	name := cmd.Interface
	if cmd.Has("revision") {
		if !slices.Contains(hs.revs, cmd.Revision) {
			return 0, "", errs.NotFoundf("revision %d of %s not found", cmd.Revision, name)
		}
		at, _ := hs.createdAt(cmd.Revision)
		return cmd.Revision, at, nil
	}
	at := cmd.At.UTC().Format(stampLayout)
	best, idx := 0, -1
	for i, r := range hs.records {
		if r.Revision != nil && r.Time <= at {
			best, idx = *r.Revision, i
		}
	}
	if best == 0 {
		return 0, "", errs.NotFoundf("no revision of %s at %s", name, at)
	}
	for _, r := range hs.records[idx+1:] {
		if r.Time <= at && r.Config.Previous != nil && r.Config.Current == nil {
			return 0, "", errs.NotFoundf("interface %s did not exist at %s", name, at)
		}
	}
	if !slices.Contains(hs.revs, best) {
		return 0, "", errs.NotFoundf("revision %d of %s not found", best, name)
	}
	return best, hs.records[idx].Time, nil
}

// interfaceKeys — строки key = value секции [Interface] без комментариев.
func interfaceKeys(data []byte) []string {
	ifc, ok := conf.Parse(data).Interface()
	if !ok {
		return nil
	}
	out := []string{}
	for _, kv := range ifc.Keys {
		out = append(out, strings.ToLower(kv.Key)+"="+kv.Value)
	}
	return out
}

// restoreCurrent — текущий конфиг (nil, если его нет), туннель для живых операций и
// живое состояние интерфейса.
func (a *App) restoreCurrent(name string, hs *histState) (*tunnel, *tunnel, liveState, error) {
	t, err := a.findTunnel(name)
	if err != nil && errs.Code(err) != errs.NotFound {
		return nil, nil, liveState{}, err
	}
	tt := t
	if t == nil {
		path := hs.lastConfigPath()
		if path == "" {
			return nil, nil, liveState{}, errs.New(errs.Internal, "the history of %s has no config path", name)
		}
		tt = &tunnel{name: name, path: path, amnezia: a.amneziaPath(path), conf: conf.Parse(nil)}
	}
	if err := a.need(tt.tool()); err != nil {
		return nil, nil, liveState{}, err
	}
	live, err := a.observe(tt)
	if err != nil {
		return nil, nil, liveState{}, err
	}
	return t, tt, live, nil
}

// planRestore строит план восстановления (SPEC 6.18 п. 1–3).
func (a *App) planRestore(cmd *cli.Command, hs *histState, t, tt *tunnel, live liveState) (*restorePlan, error) {
	rev, created, err := hs.selectRevision(cmd)
	if err != nil {
		return nil, err
	}
	data, err := hs.h.ReadRevision(rev)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errs.NotFoundf("revision %d of %s not found", rev, cmd.Interface)
	}
	if err != nil {
		return nil, errs.New(errs.Internal, "cannot read the history of %s: %v", cmd.Interface, err)
	}
	p := &restorePlan{revision: rev, created: created, data: data, t: t, tt: tt, live: live}
	current := []byte(nil)
	if t != nil {
		current = t.raw
		p.config = !bytes.Equal(t.raw, data)
	} else {
		p.config = true
		if latest := hs.latest(); latest > 0 {
			if current, err = hs.h.ReadRevision(latest); err != nil {
				return nil, errs.New(errs.Internal, "cannot read the history of %s: %v", cmd.Interface, err)
			}
		}
	}
	if live.status != statusUp {
		return p, nil
	}
	if !slices.Equal(interfaceKeys(current), interfaceKeys(data)) {
		return nil, errs.Conflictf("interface settings in revision %d differ from the current config of %s; applying them requires restarting the interface, which affects all clients: run 'krot --down --interface %s' first",
			rev, cmd.Interface, cmd.Interface)
	}
	active, order := activePeers(conf.Parse(data))
	var removes, updates, adds []peerChange
	for _, pub := range live.order {
		if _, ok := active[pub]; !ok {
			removes = append(removes, peerChange{pub: pub})
		}
	}
	for _, pub := range order {
		peer := active[pub]
		c := peerChange{pub: pub, present: true, allowed: peer.AllowedIPs(), psk: peer.PresharedKey()}
		switch lp := live.peer(pub); {
		case !lp.present:
			adds = append(adds, c)
		case !lp.same(c.target()):
			updates = append(updates, c)
		}
	}
	p.changes = append(append(append(p.changes, removes...), updates...), adds...)
	p.adds, p.removes, p.updates = len(adds), len(removes), len(updates)
	if err := liveConflict(tt, live, p.changes); err != nil {
		return nil, err
	}
	return p, nil
}

func (a *App) confirmRestore(p *restorePlan, reader *bufio.Reader) error {
	name := p.tt.name
	if !a.IsTTY() {
		return errs.Usagef("restore of %s needs confirmation: stdin is not a terminal, use --yes to restore without confirmation", name)
	}
	config := i18n.Text("config unchanged")
	if p.config {
		config = i18n.Text("config changes")
	}
	created := p.created
	if created == "" {
		created = "-"
	}
	fmt.Fprint(a.Stderr, i18n.Sprintf("Restore %s to revision %d (%s): %s; live peers: +%d -%d ~%d. Continue? [y/N] ",
		name, p.revision, created, config, p.adds, p.removes, p.updates))
	line, _ := reader.ReadString('\n')
	if ans := strings.ToLower(strings.TrimSpace(line)); ans != "y" && ans != "yes" {
		return errs.Cancelledf("restore of %s canceled", name)
	}
	return nil
}

// SPEC 6.18: --restore.
func (a *App) restore(cmd *cli.Command) error {
	return a.restoreWithLock(cmd, a.withLock)
}

func (a *App) restoreWithLock(cmd *cli.Command, runLocked func(func() error) error) error {
	name := cmd.Interface
	reader := bufio.NewReader(a.Stdin)
	hs, err := a.loadHistory(name)
	if err != nil {
		return err
	}
	if !hs.exists() {
		return errs.NotFoundf("no history for interface %s", name)
	}
	t, tt, live, err := a.restoreCurrent(name, hs)
	if err != nil {
		return err
	}
	plan, err := a.planRestore(cmd, hs, t, tt, live)
	if err != nil {
		return err
	}
	// Вопрос задаётся до блокировки, под ней план строится заново (SPEC 6.18 п. 5, 6.3).
	confirmed := ""
	if !cmd.Yes && !plan.empty() {
		if err := a.confirmRestore(plan, reader); err != nil {
			return err
		}
		confirmed = plan.key()
	}
	return runLocked(func() error {
		hs, err := a.loadHistory(name)
		if err != nil {
			return err
		}
		t, tt, live, err := a.restoreCurrent(name, hs)
		if err != nil {
			return err
		}
		obs := observed{t: t}
		if t != nil {
			obs.live = &live
		}
		if hs, err = a.prepareHistory(name, obs); err != nil {
			return err
		}
		plan, err := a.planRestore(cmd, hs, t, tt, live)
		if err != nil {
			return err
		}
		if plan.empty() {
			a.printf("Interface %s is already at revision %d\n", name, plan.revision)
			return nil
		}
		if !cmd.Yes && plan.key() != confirmed {
			if err := a.confirmRestore(plan, reader); err != nil {
				return err
			}
		}
		return a.applyRestore(hs, cmd, plan)
	})
}

// applyRestore записывает ревизию и синхронизирует живые peers (SPEC 6.18 п. 6–8, 6.20).
func (a *App) applyRestore(hs *histState, cmd *cli.Command, p *restorePlan) error {
	tt := p.tt
	pubs := make([]string, 0, len(p.changes))
	for _, c := range p.changes {
		pubs = append(pubs, c.pub)
	}
	op := a.beginOp(hs, tt.name, cmd, string(cmd.Action))
	op.rec.RestoredRevision = ptr(p.revision)
	if p.t != nil {
		op.rec.Config.Previous = hs.state(p.t.path, p.t.raw)
	}
	op.rec.Config.Target = &history.ConfigState{Path: tt.path, Revision: ptr(p.revision), SHA256: sha(p.data)}
	op.rec.Live = &history.LiveStates{Previous: p.live.record(pubs)}
	up := p.live.status == statusUp && len(p.changes) > 0
	if up {
		op.rec.Live.Target = targetRecord(p.changes)
	}
	if err := op.start(); err != nil {
		return err
	}
	if p.config {
		err := os.MkdirAll(filepath.Dir(tt.path), 0o700)
		if err == nil {
			err = fsutil.WriteFileAtomic(tt.path, p.data)
		}
		op.step("write-config", "", 1, err)
		if err != nil {
			op.rec.Live.Current = op.rec.Live.Previous
			op.finish(resultFailed, errs.Internal, op.rec.Config.Previous, nil)
			return i18n.Errorf("write %s: %w", tt.path, err)
		}
	}
	result, cause := resultOK, error(nil)
	if up {
		result, cause = a.applyChanges(tt, op, p.live, p.changes)
	}
	if result != resultOK {
		current := op.rec.Config.Previous
		var rerr error
		if p.config {
			if p.t != nil {
				rerr = fsutil.WriteFileAtomic(tt.path, p.t.raw)
				op.step("rollback-config", "", 1, rerr)
			} else {
				rerr = os.Remove(tt.path)
				op.step("remove-config", "", 1, rerr)
			}
			if rerr != nil {
				current = op.rec.Config.Target
			}
		}
		op.rec.Live.Current = a.observeAfter(tt, pubs)
		op.finish(result, errs.Internal, current, nil)
		revision := 0
		if current != nil && current.Revision != nil {
			revision = *current.Revision
		}
		failure := liveFailure(tt, result, revision, cause)
		if rerr != nil {
			return i18n.Errorf("%v; rollback of %s also failed: %v", failure, tt.path, rerr)
		}
		return failure
	}
	var cur *history.ConfigState
	var rev *int
	if p.config {
		cur, rev = op.saveRevision(tt.path, p.data)
	} else {
		cur = hs.state(tt.path, p.data)
	}
	op.rec.Live.Current = a.observeAfter(tt, pubs)
	op.finish(resultOK, 0, cur, rev)
	switch {
	case !p.config:
		a.printf("Live state of %s synchronized with revision %d\n", tt.name, p.revision)
	case rev != nil:
		a.printf("Interface %s restored to revision %d (new revision %d)\n", tt.name, p.revision, *rev)
	default:
		a.printf("Interface %s restored to revision %d\n", tt.name, p.revision)
	}
	if p.live.status != statusUp {
		a.printf("Interface %s is down: run 'krot --up --interface %s' to start it\n", tt.name, tt.name)
	}
	return nil
}
