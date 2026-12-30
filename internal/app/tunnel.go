package app

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/fsutil"
	"github.com/snmp161/krot/internal/history"
	"github.com/snmp161/krot/internal/i18n"
)

// tunnel — конфиг интерфейса на диске.
type tunnel struct {
	name    string
	path    string
	amnezia bool // конфиг в каталоге AmneziaWG
	conf    *conf.Config
	raw     []byte // содержимое файла при чтении — для истории (SPEC 5.6)
}

// tool — утилита управления: wg или awg (SPEC 3).
func (t *tunnel) tool() string {
	if t.amnezia {
		return "awg"
	}
	return "wg"
}

// unit — systemd unit интерфейса (SPEC 3).
func (t *tunnel) unit() string { return unitName(t.amnezia, t.name) }

func unitName(amnezia bool, name string) string {
	if amnezia {
		return "awg-quick@" + name
	}
	return "wg-quick@" + name
}

type confDir struct {
	path    string
	amnezia bool
}

func (a *App) confDirs() []confDir {
	return []confDir{{a.Paths.WGDir, false}, {a.Paths.AWGDir, true}}
}

func readTunnel(path, name string, amnezia bool) (*tunnel, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- path is built from validated interface name and fixed config dirs
	if err != nil {
		return nil, err
	}
	return &tunnel{name: name, path: path, amnezia: amnezia, conf: conf.Parse(b), raw: b}, nil
}

// findTunnel ищет конфиг интерфейса в обоих каталогах: нет — код 4, в обоих — код 5.
func (a *App) findTunnel(name string) (*tunnel, error) {
	var found []*tunnel
	for _, d := range a.confDirs() {
		t, err := readTunnel(filepath.Join(d.path, name+".conf"), name, d.amnezia)
		switch {
		case err == nil:
			found = append(found, t)
		case !errors.Is(err, fs.ErrNotExist):
			return nil, err
		}
	}
	switch len(found) {
	case 0:
		return nil, errs.NotFoundf("interface %s not found (no %s.conf in %s or %s)",
			name, name, a.Paths.WGDir, a.Paths.AWGDir)
	case 1:
		return found[0], nil
	}
	return nil, errs.Conflictf("interface %s is configured in both %s and %s", name, found[0].path, found[1].path)
}

// configExists — есть ли конфиг с таким именем в любом из каталогов; битая ссылка
// тоже занимает имя, чтобы --create не записал конфиг поверх неё (SPEC 5.4).
func (a *App) configExists(name string) bool {
	for _, d := range a.confDirs() {
		if _, err := os.Lstat(filepath.Join(d.path, name+".conf")); err == nil {
			return true
		}
	}
	return false
}

// scanTunnels читает все конфиги обоих каталогов (только файлы вида <interface>.conf),
// отсортированные по имени. Отсутствующий каталог считается пустым.
func (a *App) scanTunnels() ([]*tunnel, error) {
	var out []*tunnel
	for _, d := range a.confDirs() {
		entries, err := os.ReadDir(d.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			name, ok := strings.CutSuffix(e.Name(), ".conf")
			if !ok || !cli.ValidInterfaceName(name) {
				continue
			}
			path := filepath.Join(d.path, e.Name())
			if e.Type()&fs.ModeSymlink != 0 {
				// Конфиг-ссылка, как в wg-quick: имя — по ссылке, содержимое — из
				// целевого файла; битая ссылка пропускается с предупреждением (SPEC 5.4).
				st, err := os.Stat(path)
				if err != nil {
					cause := err
					var pe *fs.PathError
					if errors.As(err, &pe) {
						cause = pe.Err
					}
					a.warnf("skipping config %s: cannot follow symlink: %v", path, cause)
					continue
				}
				if !st.Mode().IsRegular() {
					continue
				}
			} else if !e.Type().IsRegular() {
				continue
			}
			t, err := readTunnel(path, name, d.amnezia)
			if err != nil {
				return nil, err
			}
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// liveInterfaces — интерфейсы, существующие в системе, по `wg|awg show interfaces`.
func (a *App) liveInterfaces(tool string) ([]string, error) {
	r, err := a.Exec.Run(tool, "show", "interfaces")
	if err != nil {
		return nil, i18n.Errorf("cannot list live interfaces: %w", err)
	}
	return strings.Fields(string(r.Stdout)), nil
}

// isUp — интерфейс существует в системе (SPEC 6.1 STATUS).
func (a *App) isUp(t *tunnel) (bool, error) {
	live, err := a.liveInterfaces(t.tool())
	if err != nil {
		return false, err
	}
	return slices.Contains(live, t.name), nil
}

// save атомарно записывает конфиг туннеля (SPEC 5.4).
func (a *App) save(t *tunnel) error {
	if err := fsutil.WriteFileAtomic(t.path, t.conf.Bytes()); err != nil {
		return i18n.Errorf("write %s: %w", t.path, err)
	}
	return nil
}

// SPEC 6.3: --delete.
func (a *App) deleteTunnel(cmd *cli.Command) error {
	return a.deleteTunnelWithLock(cmd, a.withLock)
}

func (a *App) deleteTunnelWithLock(cmd *cli.Command, runLocked func(func() error) error) error {
	if err := a.need("systemctl"); err != nil {
		return err
	}
	t, err := a.findTunnel(cmd.Interface)
	if err != nil {
		return err
	}
	confirmed := t.conf.Peers()
	reader := bufio.NewReader(a.Stdin)
	// Первый вопрос задаётся до блокировки, изменённый набор перепроверяется под ней.
	if !cmd.Yes {
		if err := a.confirmDelete(t, reader); err != nil {
			return err
		}
	}
	return runLocked(func() error {
		t, err := a.findTunnel(cmd.Interface)
		if err != nil {
			return err
		}
		// Наблюдение не мешает удалению: ошибка чтения живого состояния — статус unknown.
		live, err := a.observe(t)
		if err != nil {
			live = liveState{status: statusUnknown, peers: map[string]peerLive{}}
		}
		hs, err := a.prepareHistory(t.name, observed{t: t, live: &live})
		if err != nil {
			return err
		}
		if !cmd.Yes && !sameClientSet(confirmed, t.conf.Peers()) {
			if err := a.confirmDelete(t, reader); err != nil {
				return err
			}
		}
		// SPEC 5.6, 6.3: актуальный конфиг уже сохранён ревизией; удаление — запись delete.
		op := a.beginOp(hs, t.name, cmd, string(cmd.Action))
		op.rec.Config.Previous = hs.state(t.path, t.raw)
		op.rec.Live = &history.LiveStates{Previous: live.record(nil)}
		if err := op.start(); err != nil {
			return err
		}
		stop := "systemctl disable --now " + t.unit()
		if r, err := a.Exec.Run("systemctl", "disable", "--now", t.unit()); err != nil {
			op.step("systemctl", stop, r.ExitCode, err)
			op.rec.Live.Current = a.observeAfter(t, nil)
			op.finish(resultFailed, errs.Internal, op.rec.Config.Previous, nil)
			return i18n.Errorf("failed to stop %s, config kept: %w", t.unit(), err)
		}
		op.step("systemctl", stop, 0, nil)
		if err := os.Remove(t.path); err != nil {
			op.step("remove-config", "", 1, err)
			op.rec.Live.Current = a.observeAfter(t, nil)
			op.finish(resultInconsistent, errs.Internal, op.rec.Config.Previous, nil)
			return err
		}
		op.step("remove-config", "", 0, nil)
		op.rec.Live.Current = a.observeAfter(t, nil)
		op.finish(resultOK, 0, nil, nil)
		a.printf("Interface %s deleted\n", t.name)
		return nil
	})
}

func (a *App) confirmDelete(t *tunnel, reader *bufio.Reader) error {
	n := len(t.conf.Peers())
	if n == 0 {
		return nil
	}
	clients := i18n.Plural(n, "client")
	if !a.IsTTY() {
		return errs.Usagef("interface %s has %d %s: stdin is not a terminal, use --yes to delete without confirmation", t.name, n, clients)
	}
	fmt.Fprint(a.Stderr, i18n.Sprintf("Interface %s has %d %s. Delete? [y/N] ", t.name, n, clients))
	line, _ := reader.ReadString('\n')
	if ans := strings.ToLower(strings.TrimSpace(line)); ans != "y" && ans != "yes" {
		return errs.Cancelledf("deletion of interface %s canceled", t.name)
	}
	return nil
}

func sameClientSet(before, after []conf.Peer) bool {
	if len(before) != len(after) {
		return false
	}
	type identity struct {
		id, publicKey string
	}
	counts := make(map[identity]int, len(before))
	for _, p := range before {
		counts[identity{p.ID, p.PublicKey()}]++
	}
	for _, p := range after {
		id := identity{p.ID, p.PublicKey()}
		if counts[id] == 0 {
			return false
		}
		counts[id]--
	}
	return true
}

// SPEC 6.4: --up / --down.
func (a *App) upDown(cmd *cli.Command, up bool) error {
	return a.withLock(func() error {
		t, err := a.findTunnel(cmd.Interface)
		if err != nil {
			return err
		}
		if err := a.need(t.tool(), "systemctl"); err != nil {
			return err
		}
		live, err := a.observe(t)
		if err != nil {
			return err
		}
		hs, err := a.prepareHistory(t.name, observed{t: t, live: &live})
		if err != nil {
			return err
		}
		verb, state := "stop", "down"
		if up {
			verb, state = "start", "up"
		}
		if (live.status == statusUp) == up {
			a.printf("Interface %s is already %s\n", t.name, state)
			return nil
		}
		// SPEC 5.6, 6.4: запуск и остановка — записи журнала с живым состоянием до и после.
		op := a.beginOp(hs, t.name, cmd, string(cmd.Action))
		cfg := hs.state(t.path, t.raw)
		op.rec.Config.Previous, op.rec.Config.Target = cfg, cfg
		op.rec.Live = &history.LiveStates{Previous: live.record(nil)}
		if err := op.start(); err != nil {
			return err
		}
		r, err := a.Exec.Run("systemctl", verb, t.unit())
		op.step("systemctl", "systemctl "+verb+" "+t.unit(), r.ExitCode, err)
		op.rec.Live.Current = a.observeAfter(t, nil)
		if err != nil {
			op.finish(resultFailed, errs.Internal, cfg, nil)
			return i18n.Errorf("systemctl %s %s failed: %w", verb, t.unit(), err)
		}
		op.finish(resultOK, 0, cfg, nil)
		a.printf("Interface %s is %s\n", t.name, state)
		return nil
	})
}
