package app

import (
	"bufio"
	"fmt"
	"strings"

	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/i18n"
)

// prunePlan — ревизии revs[:keep] удаляются, revs[keep:] сохраняются (SPEC 6.19).
type prunePlan struct {
	revs  []int
	keep  int
	since string // время создания самой старой сохраняемой ревизии
}

func (p prunePlan) empty() bool { return p.keep == 0 }

func (p prunePlan) key() string { return fmt.Sprint(p.revs, p.keep) }

func (p prunePlan) ranges() (int, int, int, int) {
	return p.revs[0], p.revs[p.keep-1], p.revs[p.keep], p.revs[len(p.revs)-1]
}

// planPrune: --keep N сохраняет N последних ревизий, --before T удаляет созданные раньше T;
// последняя ревизия сохраняется всегда (SPEC 6.19).
func planPrune(cmd *cli.Command, hs *histState) prunePlan {
	p := prunePlan{revs: hs.revs}
	if len(p.revs) < 2 {
		return p
	}
	if cmd.Has("keep") {
		p.keep = max(len(p.revs)-cmd.Keep, 0)
	} else {
		before := cmd.Before.UTC().Format(stampLayout)
		for p.keep < len(p.revs) {
			at, _ := hs.createdAt(p.revs[p.keep])
			if at == "" || at >= before {
				break
			}
			p.keep++
		}
	}
	p.keep = min(p.keep, len(p.revs)-1)
	if p.keep > 0 {
		p.since, _ = hs.createdAt(p.revs[p.keep])
	}
	return p
}

func (a *App) confirmPrune(name string, p prunePlan, reader *bufio.Reader) error {
	if !a.IsTTY() {
		return errs.Usagef("pruning the history of %s needs confirmation: stdin is not a terminal, use --yes to prune without confirmation", name)
	}
	r1, r2, k1, k2 := p.ranges()
	fmt.Fprint(a.Stderr, i18n.Sprintf("Prune the history of %s: remove revisions %d-%d, keep revisions %d-%d. Continue? [y/N] ", name, r1, r2, k1, k2))
	line, _ := reader.ReadString('\n')
	if ans := strings.ToLower(strings.TrimSpace(line)); ans != "y" && ans != "yes" {
		return errs.Cancelledf("pruning the history of %s canceled", name)
	}
	return nil
}

// SPEC 6.19: --prune-history.
func (a *App) pruneHistory(cmd *cli.Command) error {
	return a.pruneHistoryWithLock(cmd, a.withLock)
}

func (a *App) pruneHistoryWithLock(cmd *cli.Command, runLocked func(func() error) error) error {
	name := cmd.Interface
	reader := bufio.NewReader(a.Stdin)
	hs, err := a.loadHistory(name)
	if err != nil {
		return err
	}
	if !hs.exists() {
		return errs.NotFoundf("no history for interface %s", name)
	}
	plan := planPrune(cmd, hs)
	confirmed := ""
	if !cmd.Yes && !plan.empty() {
		if err := a.confirmPrune(name, plan, reader); err != nil {
			return err
		}
		confirmed = plan.key()
	}
	return runLocked(func() error {
		hs, _, err := a.currentHistory(name)
		if err != nil {
			return err
		}
		plan := planPrune(cmd, hs)
		if plan.empty() {
			a.printf("Nothing to prune in the history of %s\n", name)
			return nil
		}
		if !cmd.Yes && plan.key() != confirmed {
			if err := a.confirmPrune(name, plan, reader); err != nil {
				return err
			}
		}
		if err := hs.h.Prune(plan.revs[plan.keep], plan.since); err != nil {
			return errs.New(errs.Internal, "cannot prune the history of %s: %v", name, err)
		}
		r1, r2, k1, k2 := plan.ranges()
		a.printf("History of %s pruned: removed revisions %d-%d, kept revisions %d-%d\n", name, r1, r2, k1, k2)
		return nil
	})
}
