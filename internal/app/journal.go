package app

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"

	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/history"
	"github.com/snmp161/krot/internal/i18n"
)

// Результаты операций журнала (SPEC 5.6, 6.20).
const (
	resultOK           = "ok"
	resultFailed       = "failed"
	resultCompensated  = "compensated"
	resultInconsistent = "inconsistent"
	resultUnknown      = "unknown"
	resultInterrupted  = "interrupted"
)

// journalAppend дописывает запись в журнал; тесты подменяют её для внедрения ошибки.
var journalAppend = func(h *history.Iface, r history.Record) error { return h.Append(r) }

func sha(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func ptr[T any](v T) *T { return &v }

func (a *App) stamp() string { return a.Now().UTC().Format("2006-01-02T15:04:05Z") }

func (a *App) store() history.Store { return history.Store{Dir: a.Paths.StateDir} }

// histState — история интерфейса, прочитанная под блокировкой.
type histState struct {
	h       *history.Iface
	records []history.Record
	revs    []int
	known   *history.ConfigState // последнее известное состояние конфига; nil — конфига нет
	live    *history.LiveState   // live.current последней записи с живым состоянием
}

func historyErr(name string, err error) error {
	return errs.New(errs.Internal, "cannot record the history of %s: %v", name, err)
}

// loadHistory читает журнал и ревизии интерфейса (SPEC 5.6).
func (a *App) loadHistory(name string) (*histState, error) {
	hs := &histState{h: a.store().Interface(name)}
	var err error
	if hs.records, err = hs.h.Records(); err != nil {
		return nil, errs.New(errs.Internal, "cannot read the history of %s: %v", name, err)
	}
	if hs.revs, err = hs.h.Revisions(); err != nil {
		return nil, errs.New(errs.Internal, "cannot read the history of %s: %v", name, err)
	}
	if n := len(hs.records); n > 0 {
		hs.known = hs.records[n-1].Config.Current
	} else if latest := hs.latest(); latest > 0 {
		data, err := hs.h.ReadRevision(latest)
		if err != nil {
			return nil, errs.New(errs.Internal, "cannot read the history of %s: %v", name, err)
		}
		hs.known = &history.ConfigState{Revision: ptr(latest), SHA256: sha(data)}
	}
	for _, r := range hs.records {
		if r.Live != nil && r.Live.Current != nil {
			hs.live = r.Live.Current
		}
	}
	return hs, nil
}

func (hs *histState) exists() bool { return len(hs.records) > 0 || len(hs.revs) > 0 }

func (hs *histState) latest() int {
	if len(hs.revs) == 0 {
		return 0
	}
	return hs.revs[len(hs.revs)-1]
}

// revisionOf — номер последней ревизии с тем же содержимым, иначе nil.
func (hs *histState) revisionOf(sum string) *int {
	if hs.known != nil && hs.known.SHA256 == sum && hs.known.Revision != nil {
		return ptr(*hs.known.Revision)
	}
	if latest := hs.latest(); latest > 0 {
		if data, err := hs.h.ReadRevision(latest); err == nil && sha(data) == sum {
			return ptr(latest)
		}
	}
	return nil
}

// state — состояние существующего конфига для журнала.
func (hs *histState) state(path string, data []byte) *history.ConfigState {
	sum := sha(data)
	return &history.ConfigState{Path: path, Revision: hs.revisionOf(sum), SHA256: sum}
}

// save сохраняет содержимое ревизией по правилам 5.6: новая ревизия не создаётся, если
// конфиг существовал и содержимое совпадает с последней ревизией.
func (hs *histState) save(path string, data []byte) (*history.ConfigState, bool, error) {
	sum := sha(data)
	if hs.known != nil {
		if n := hs.revisionOf(sum); n != nil && *n == hs.latest() {
			return &history.ConfigState{Path: path, Revision: n, SHA256: sum}, false, nil
		}
	}
	n := hs.latest() + 1
	if err := hs.h.WriteRevision(n, data); err != nil {
		return nil, false, err
	}
	hs.revs = append(hs.revs, n)
	return &history.ConfigState{Path: path, Revision: ptr(n), SHA256: sum}, true, nil
}

func (hs *histState) appendRecord(r history.Record) error {
	if r.Steps == nil {
		r.Steps = []history.Step{}
	}
	if err := journalAppend(hs.h, r); err != nil {
		return err
	}
	hs.records = append(hs.records, r)
	hs.known = r.Config.Current
	if r.Live != nil && r.Live.Current != nil {
		hs.live = r.Live.Current
	}
	return nil
}

// observed — конфиг на диске и живое состояние для обнаружения изменений (SPEC 5.6).
type observed struct {
	t    *tunnel    // nil — конфига нет
	live *liveState // nil — живое состояние не наблюдалось
}

// prepareHistory под блокировкой обрабатывает незавершённую операцию, затем внешние
// изменения конфига и живого состояния (SPEC 5.6). Ошибка — код 1 до изменений.
func (a *App) prepareHistory(name string, obs observed) (*histState, error) {
	hs, err := a.loadHistory(name)
	if err != nil {
		return nil, err
	}
	pending, err := hs.h.Pending()
	if err != nil {
		return nil, historyErr(name, err)
	}
	if pending != nil {
		if err := a.finishInterrupted(name, hs, pending, obs); err != nil {
			return nil, historyErr(name, err)
		}
	}
	if err := a.recordExternalConfig(name, hs, obs.t); err != nil {
		return nil, historyErr(name, err)
	}
	if obs.t != nil && obs.live != nil {
		if err := a.recordExternalLive(hs, obs.t, *obs.live); err != nil {
			return nil, historyErr(name, err)
		}
	}
	return hs, nil
}

func (a *App) externalRecord(action string) history.Record {
	return history.Record{Kind: history.KindExternal, Time: a.stamp(), Action: action, KrotVersion: a.Version}
}

// recordExternalConfig сравнивает конфиг с последним известным состоянием (SPEC 5.6).
func (a *App) recordExternalConfig(name string, hs *histState, t *tunnel) error {
	switch {
	case t == nil && hs.known == nil:
		return nil
	case t == nil:
		r := a.externalRecord("config")
		r.Config.Previous = hs.known
		return hs.appendRecord(r)
	case hs.known != nil && hs.known.SHA256 == sha(t.raw):
		return nil
	}
	r := a.externalRecord("config")
	r.Config.Previous = hs.known
	cur, _, err := hs.save(t.path, t.raw)
	if err != nil {
		return err
	}
	r.Config.Current, r.Revision = cur, cur.Revision
	return hs.appendRecord(r)
}

// recordExternalLive сравнивает живое состояние с последним наблюдением (SPEC 5.6).
func (a *App) recordExternalLive(hs *histState, t *tunnel, live liveState) error {
	if live.status == statusUnknown {
		return nil
	}
	if prev := hs.live; prev != nil {
		if prev.Status == live.status && equalPtr(prev.Digest, live.digest()) {
			return nil
		}
	} else if len(drift(live, t.conf)) == 0 {
		return nil
	}
	r := a.externalRecord("live")
	r.Config.Previous, r.Config.Current = hs.known, hs.known
	r.Live = &history.LiveStates{Previous: hs.live, Current: live.record(drift(live, t.conf))}
	return hs.appendRecord(r)
}

func equalPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// finishInterrupted превращает pending.json в запись interrupted (SPEC 5.6).
func (a *App) finishInterrupted(name string, hs *histState, p *history.Record, obs observed) error {
	r := *p
	r.Time, r.KrotVersion = a.stamp(), a.Version
	r.Result, r.ExitCode, r.Revision = ptr(resultInterrupted), nil, nil
	r.Steps = append([]history.Step(nil), p.Steps...)
	var affected []string
	if p.Live != nil {
		for _, s := range []*history.LiveState{p.Live.Target, p.Live.Previous} {
			if s != nil && len(s.Peers) > 0 {
				for _, ps := range s.Peers {
					affected = append(affected, ps.PublicKey)
				}
				break
			}
		}
	}
	// Конфиг, совпадающий с целевым, сохраняется ревизией этой операции; удалённый
	// прерванным удалением — отсутствует; иначе остаётся последнее известное состояние,
	// а отличия от него записываются далее как внешние изменения (SPEC 5.6).
	r.Config.Current = hs.known
	switch {
	case obs.t != nil && p.Config.Target != nil && p.Config.Target.SHA256 == sha(obs.t.raw):
		cur, created, err := hs.save(obs.t.path, obs.t.raw)
		if err != nil {
			return err
		}
		r.Config.Current = cur
		if created {
			r.Revision = cur.Revision
		}
	case obs.t == nil && p.Config.Target == nil:
		r.Config.Current = nil
	}
	if obs.t != nil && obs.live != nil && obs.live.status != statusUnknown {
		if r.Live == nil {
			r.Live = &history.LiveStates{}
		}
		r.Live.Current = obs.live.record(affected)
		s := historyStep(r.Time, "observe", obs.t.tool()+" show "+name+" dump")
		s.Peers = peerRecords(obs.live.peers, affected)
		r.Steps = append(r.Steps, s)
	}
	if err := hs.appendRecord(r); err != nil {
		return err
	}
	if err := hs.h.ClearPending(); err != nil {
		return err
	}
	started := ""
	if p.Started != nil {
		started = *p.Started
	}
	a.warnf("operation %s on %s started at %s was interrupted; it is recorded in the history (krot --history --interface %s)", p.Action, name, started, name)
	return nil
}

// opRecord — запись выполняемой операции (SPEC 5.6).
type opRecord struct {
	a    *App
	name string
	hs   *histState
	rec  history.Record
}

// beginOp начинает запись операции action для команды cmd.
func (a *App) beginOp(hs *histState, name string, cmd *cli.Command, action string) *opRecord {
	now := a.stamp()
	r := history.Record{Kind: history.KindOperation, Time: now, Started: ptr(now), Action: action,
		Args: cmd.Args(), KrotVersion: a.Version, Steps: []history.Step{}}
	if cmd.Has("id") {
		r.Client = ptr(cmd.ID)
	}
	if u := a.getenv("SUDO_USER"); u != "" {
		r.User = ptr(u)
	}
	return &opRecord{a: a, name: name, hs: hs, rec: r}
}

func (a *App) getenv(key string) string {
	if a.Getenv == nil {
		return ""
	}
	return a.Getenv(key)
}

// start записывает pending.json до первого изменения; ошибка — код 1 без изменений.
func (o *opRecord) start() error {
	if err := o.hs.h.SetPending(o.rec); err != nil {
		return historyErr(o.name, err)
	}
	return nil
}

func historyStep(at, kind, command string) history.Step {
	s := history.Step{Time: at, Step: kind}
	if command != "" {
		s.Command = ptr(command)
	}
	return s
}

// step добавляет шаг: command без секретов, ошибка команды или ОС как есть.
func (o *opRecord) step(kind, command string, exitCode int, err error) {
	s := historyStep(o.a.stamp(), kind, command)
	if err != nil {
		s.Error = ptr(err.Error())
		s.ExitCode = ptr(exitCode)
	}
	o.rec.Steps = append(o.rec.Steps, s)
}

// finish дописывает итоговую запись и удаляет pending.json. Ошибка истории после
// изменения — только предупреждение (SPEC 5.6).
func (o *opRecord) finish(result string, code int, current *history.ConfigState, revision *int) {
	o.rec.Time = o.a.stamp()
	o.rec.Result, o.rec.ExitCode = ptr(result), ptr(code)
	o.rec.Config.Current, o.rec.Revision = current, revision
	if revision != nil && current != nil && o.rec.Config.Target != nil && o.rec.Config.Target.SHA256 == current.SHA256 {
		o.rec.Config.Target.Revision = ptr(*revision)
	}
	if err := o.hs.appendRecord(o.rec); err != nil {
		o.a.warnf("cannot finish the history record of %s: %v", o.name, err)
		return
	}
	if err := o.hs.h.ClearPending(); err != nil {
		o.a.warnf("cannot finish the history record of %s: %v", o.name, err)
	}
}

// saveRevision сохраняет конфиг после успешной операции; ошибка — предупреждение.
func (o *opRecord) saveRevision(path string, data []byte) (*history.ConfigState, *int) {
	cur, created, err := o.hs.save(path, data)
	if err != nil {
		o.a.warnf("cannot finish the history record of %s: %v", o.name, err)
		return &history.ConfigState{Path: path, SHA256: sha(data)}, nil
	}
	if created {
		return cur, cur.Revision
	}
	return cur, nil
}

// lastConfigPath — последний путь конфига, известный истории (SPEC 6.18 п. 6).
func (hs *histState) lastConfigPath() string {
	for i := len(hs.records) - 1; i >= 0; i-- {
		c := hs.records[i].Config
		for _, s := range []*history.ConfigState{c.Current, c.Target, c.Previous} {
			if s != nil && s.Path != "" {
				return s.Path
			}
		}
	}
	return ""
}

// amneziaPath — конфиг лежит в каталоге AmneziaWG.
func (a *App) amneziaPath(path string) bool {
	return filepath.Clean(filepath.Dir(path)) == filepath.Clean(a.Paths.AWGDir)
}

// commitPeers записывает новый конфиг туннеля и применяет изменения peers по 6.20 с
// записью операции в журнал (SPEC 5.6). При неудаче конфиг откатывается, код 1.
func (a *App) commitPeers(hs *histState, t *tunnel, cmd *cli.Command, action string, live liveState, changes []peerChange) error {
	orig, data := t.raw, t.conf.Bytes()
	pubs := make([]string, 0, len(changes))
	for _, c := range changes {
		pubs = append(pubs, c.pub)
	}
	up := live.status == statusUp && len(changes) > 0
	if up {
		if err := liveConflict(t, live, changes); err != nil {
			return err
		}
	}
	op := a.beginOp(hs, t.name, cmd, action)
	op.rec.Config.Previous = hs.state(t.path, orig)
	op.rec.Config.Target = &history.ConfigState{Path: t.path, SHA256: sha(data)}
	op.rec.Live = &history.LiveStates{Previous: live.record(pubs)}
	if up {
		op.rec.Live.Target = targetRecord(changes)
	}
	if err := op.start(); err != nil {
		return err
	}
	if err := a.save(t); err != nil {
		op.step("write-config", "", 1, err)
		op.rec.Live.Current = op.rec.Live.Previous
		op.finish(resultFailed, errs.Internal, op.rec.Config.Previous, nil)
		return err
	}
	op.step("write-config", "", 0, nil)
	result, cause := resultOK, error(nil)
	if up {
		result, cause = a.applyChanges(t, op, live, changes)
	}
	if result == resultOK {
		cur, rev := op.saveRevision(t.path, data)
		t.raw = data
		op.rec.Live.Current = a.observeAfter(t, pubs)
		op.finish(resultOK, 0, cur, rev)
		return nil
	}
	t.conf = conf.Parse(orig)
	rerr := a.save(t)
	op.step("rollback-config", "", 1, rerr)
	current := op.rec.Config.Previous
	if rerr != nil {
		current = op.rec.Config.Target
	}
	op.rec.Live.Current = a.observeAfter(t, pubs)
	op.finish(result, errs.Internal, current, nil)
	revision := 0
	if current != nil && current.Revision != nil {
		revision = *current.Revision
	}
	failure := liveFailure(t, result, revision, cause)
	if rerr != nil {
		return i18n.Errorf("%v; rollback of %s also failed: %v", failure, t.path, rerr)
	}
	return failure
}

// targetRecord — целевое живое состояние затронутых peers.
func targetRecord(changes []peerChange) *history.LiveState {
	r := &history.LiveState{Status: statusUp, Peers: []history.PeerState{}}
	for _, c := range changes {
		r.Peers = append(r.Peers, peerRecord(c.pub, c.target()))
	}
	return r
}

// observeAfter — живое состояние после операции для live.current.
func (a *App) observeAfter(t *tunnel, pubs []string) *history.LiveState {
	s, err := a.observe(t)
	if err != nil {
		return &history.LiveState{Status: statusUnknown, Peers: []history.PeerState{}}
	}
	return s.record(pubs)
}
