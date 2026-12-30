package app

import (
	"strings"

	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/execx"
	"github.com/snmp161/krot/internal/i18n"
)

// peerChange — целевое состояние одного peer'а работающего интерфейса (SPEC 6.20 п. 3).
type peerChange struct {
	pub     string
	present bool
	allowed []string // AllowedIPs как в конфиге — для команды
	psk     string
}

func (c peerChange) target() peerLive {
	if !c.present {
		return peerLive{}
	}
	return peerLive{present: true, psk: c.psk, allowed: normalizePrefixes(c.allowed)}
}

// peerCommand — аргументы `wg|awg set` и stdin; PSK передаётся только через stdin (SPEC 6.5).
type peerCommand struct {
	args  []string
	stdin *string
}

func (c peerCommand) line(tool string) string { return tool + " " + strings.Join(c.args, " ") }

// applyCommand приводит peer к целевому состоянию. Пустой stdin очищает PSK, если он
// был у живого peer'а, а цель — без PSK.
func applyCommand(t *tunnel, c peerChange, prev peerLive) peerCommand {
	if !c.present {
		return peerCommand{args: []string{"set", t.name, "peer", c.pub, "remove"}}
	}
	cmd := peerCommand{args: []string{"set", t.name, "peer", c.pub, "allowed-ips", strings.Join(c.allowed, ",")}}
	switch {
	case c.psk != "":
		cmd.args = append(cmd.args, "preshared-key", "/dev/stdin")
		cmd.stdin = ptr(c.psk + "\n")
	case prev.present && prev.psk != "":
		cmd.args = append(cmd.args, "preshared-key", "/dev/stdin")
		cmd.stdin = ptr("")
	}
	return cmd
}

// restoreCommand возвращает peer к предыдущему состоянию (SPEC 6.20 п. 5).
func restoreCommand(t *tunnel, pub string, prev peerLive) peerCommand {
	if !prev.present {
		return peerCommand{args: []string{"set", t.name, "peer", pub, "remove"}}
	}
	keepalive := prev.keepalive
	if keepalive == "" {
		keepalive = "off"
	}
	stdin := ""
	if prev.psk != "" {
		stdin = prev.psk + "\n"
	}
	args := []string{"set", t.name, "peer", pub, "allowed-ips", strings.Join(prev.allowed, ","),
		"preshared-key", "/dev/stdin", "persistent-keepalive", keepalive}
	if prev.endpoint != "" {
		args = append(args, "endpoint", prev.endpoint)
	}
	return peerCommand{args: args, stdin: &stdin}
}

func (a *App) runPeerCommand(t *tunnel, c peerCommand) (execx.Result, error) {
	if c.stdin != nil {
		return a.Exec.RunWithStdin(t.tool(), *c.stdin, c.args...)
	}
	return a.Exec.Run(t.tool(), c.args...)
}

// liveConflict — 6.20 п. 2: префикс добавляемого или изменяемого peer'а точно совпадает с
// префиксом другого peer'а, который останется живым после изменений.
func liveConflict(t *tunnel, live liveState, changes []peerChange) error {
	final := map[string][]string{}
	for pub, p := range live.peers {
		final[pub] = p.allowed
	}
	for _, c := range changes {
		if c.present {
			final[c.pub] = c.target().allowed
		} else {
			delete(final, c.pub)
		}
	}
	for _, c := range changes {
		if !c.present {
			continue
		}
		for _, prefix := range final[c.pub] {
			for other, allowed := range final {
				if other == c.pub {
					continue
				}
				for _, p := range allowed {
					if p == prefix {
						return errs.Conflictf("AllowedIPs %s of peer %s is already used by the live peer %s on %s: WireGuard would move it and disconnect that client",
							prefix, shortKey(c.pub), shortKey(other), t.name)
					}
				}
			}
		}
	}
	return nil
}

// verify читает `show dump` после ошибки и записывает наблюдение затронутых peers.
func (a *App) verify(t *tunnel, op *opRecord, pubs []string) (map[string]peerLive, bool) {
	r, err := a.Exec.Run(t.tool(), "show", t.name, "dump")
	s := opStepObserve(op, t.tool()+" show "+t.name+" dump")
	if err != nil {
		s.fail(r.ExitCode, err)
		return nil, false
	}
	peers, _ := parseLivePeers(string(r.Stdout))
	s.peers(peers, pubs)
	return peers, true
}

// applyChanges применяет изменения peers по 6.20: после ошибки команды результат
// определяется наблюдением; частичное применение компенсируется в обратном порядке.
// Возвращает результат и первую ошибку команды, из-за которой применение остановлено.
func (a *App) applyChanges(t *tunnel, op *opRecord, prev liveState, changes []peerChange) (string, error) {
	var touched []string
	for _, c := range changes {
		cmd := applyCommand(t, c, prev.peer(c.pub))
		touched = append(touched, c.pub)
		r, err := a.runPeerCommand(t, cmd)
		op.step("apply", cmd.line(t.tool()), r.ExitCode, err)
		if err == nil {
			continue
		}
		obs, ok := a.verify(t, op, touched)
		if ok && obs[c.pub].same(c.target()) {
			a.warnf("change to the running interface %s was verified as applied despite the error: %v", t.name, err)
			continue
		}
		if ok && allPrevious(obs, prev, touched) {
			return resultFailed, err
		}
		for i := len(touched) - 1; i >= 0; i-- {
			pub := touched[i]
			if ok && obs[pub].same(prev.peer(pub)) {
				continue
			}
			cmd := restoreCommand(t, pub, prev.peer(pub))
			r, cerr := a.runPeerCommand(t, cmd)
			op.step("compensate", cmd.line(t.tool()), r.ExitCode, cerr)
		}
		obs, ok = a.verify(t, op, touched)
		switch {
		case !ok:
			return resultUnknown, err
		case allPrevious(obs, prev, touched):
			return resultCompensated, err
		default:
			return resultInconsistent, err
		}
	}
	return resultOK, nil
}

func allPrevious(obs map[string]peerLive, prev liveState, pubs []string) bool {
	for _, pub := range pubs {
		if !obs[pub].same(prev.peer(pub)) {
			return false
		}
	}
	return true
}

// liveFailure — сообщение об ошибке живого применения по результату (SPEC 6.20 п. 7).
func liveFailure(t *tunnel, result string, revision int, cause error) error {
	switch result {
	case resultCompensated:
		return i18n.Errorf("partially applied change to the running interface %s was compensated, config rolled back: %w", t.name, cause)
	case resultInconsistent:
		return i18n.Errorf("running interface %s is inconsistent with its config after a failed change, config rolled back: %w; check 'krot --history --interface %s' and resynchronize with 'krot --restore --interface %s --revision %d'",
			t.name, cause, t.name, t.name, revision)
	case resultUnknown:
		return i18n.Errorf("state of the running interface %s is unknown after a failed change, config rolled back: %w; check 'krot --history --interface %s' and resynchronize with 'krot --restore --interface %s --revision %d'",
			t.name, cause, t.name, t.name, revision)
	}
	return i18n.Errorf("failed to apply the change to the running interface %s, config rolled back: %w", t.name, cause)
}

// observeStepper заполняет шаг observe после выполнения команды.
type observeStepper struct {
	op  *opRecord
	idx int
}

func opStepObserve(op *opRecord, command string) observeStepper {
	op.rec.Steps = append(op.rec.Steps, historyStep(op.a.stamp(), "observe", command))
	return observeStepper{op: op, idx: len(op.rec.Steps) - 1}
}

func (s observeStepper) fail(code int, err error) {
	st := &s.op.rec.Steps[s.idx]
	st.Error, st.ExitCode = ptr(err.Error()), ptr(code)
}

func (s observeStepper) peers(peers map[string]peerLive, pubs []string) {
	s.op.rec.Steps[s.idx].Peers = peerRecords(peers, pubs)
}
