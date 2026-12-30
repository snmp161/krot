package app

import (
	"fmt"
	"strconv"
	"text/tabwriter"

	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/history"
	"github.com/snmp161/krot/internal/i18n"
)

// SPEC 6.17: --history — журнал интерфейса после учёта незавершённой операции и
// внешних изменений (SPEC 5.6).
func (a *App) history(cmd *cli.Command) error {
	var recs []history.Record
	err := a.withLock(func() error {
		hs, _, err := a.currentHistory(cmd.Interface)
		if err != nil {
			return err
		}
		for _, r := range hs.records {
			if cmd.Has("id") && (r.Client == nil || *r.Client != cmd.ID) {
				continue
			}
			recs = append(recs, r)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if cmd.JSON {
		return printJSON(a.Stdout, recs)
	}
	w := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, i18n.Text("REVISION\tTIME\tSOURCE\tACTION\tCLIENT\tRESULT"))
	for _, r := range recs {
		rev, source, client, result := "-", "krot", "-", "-"
		if r.Revision != nil {
			rev = strconv.Itoa(*r.Revision)
		}
		if r.Kind == history.KindExternal {
			source = "external"
		}
		if r.Client != nil {
			client = *r.Client
		}
		if r.Result != nil {
			result = *r.Result
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", rev, r.Time, source, r.Action, client, result)
	}
	return w.Flush()
}

// currentHistory под блокировкой читает историю интерфейса и учитывает незавершённую
// операцию и внешние изменения. Ошибка чтения живого состояния не мешает: статус
// unknown. Нет ни конфига, ни истории — код 4.
func (a *App) currentHistory(name string) (*histState, observed, error) {
	t, err := a.findTunnel(name)
	var obs observed
	switch {
	case err == nil:
		live, lerr := a.observe(t)
		if lerr != nil {
			live = liveState{status: statusUnknown, peers: map[string]peerLive{}}
		}
		obs = observed{t: t, live: &live}
	case errs.Code(err) == errs.NotFound:
		hs, lerr := a.loadHistory(name)
		if lerr != nil {
			return nil, obs, lerr
		}
		if !hs.exists() {
			return nil, obs, errs.NotFoundf("no history for interface %s", name)
		}
	default:
		return nil, obs, err
	}
	hs, err := a.prepareHistory(name, obs)
	return hs, obs, err
}
