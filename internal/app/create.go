package app

import (
	"bufio"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/snmp161/krot/internal/awg"
	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/fsutil"
	"github.com/snmp161/krot/internal/history"
	"github.com/snmp161/krot/internal/i18n"
	"github.com/snmp161/krot/internal/keys"
)

// SPEC 6.2: --create.
func (a *App) create(cmd *cli.Command) error {
	typ := cmd.Type
	amnezia := typ.IsAmnezia()
	// 1. Окружение: утилиты, модуль, версия AmneziaWG.
	if err := a.need("systemctl", "ip"); err != nil {
		return err
	}
	if amnezia {
		if err := a.need("awg", "awg-quick"); err != nil {
			return err
		}
		if err := a.checkAmnezia(typ, cmd.I1 != ""); err != nil {
			return err
		}
	} else {
		if err := a.need("wg", "wg-quick"); err != nil {
			return err
		}
		if err := a.checkWGModule(); err != nil {
			return err
		}
	}
	mtu := cmd.MTU
	if mtu == 0 {
		mtu = awg.DefaultMTU(typ)
	}

	return a.withLock(func() error {
		// 2–3. Имя и конфликты.
		name, err := a.pickName(cmd, amnezia)
		if err != nil {
			return err
		}
		if err := a.checkPort(cmd.Port); err != nil {
			return err
		}
		// 4. Ключ сервера и параметры обфускации.
		priv, err := keys.NewPrivate(a.Rand)
		if err != nil {
			return err
		}
		params, err := awg.Generate(typ, mtu, cmd.I1, a.Rand)
		if err != nil {
			return err
		}
		if err := awg.Validate(typ, params, mtu); err != nil {
			return errs.Wrap(errs.Invalid, err)
		}
		meta := []conf.KV{{Key: "type", Value: string(typ)}, {Key: "endpoint", Value: cmd.Endpoint}}
		if cmd.Mimic != "" {
			meta = append(meta, conf.KV{Key: "mimic", Value: cmd.Mimic})
		}
		if len(cmd.DNS) > 0 {
			meta = append(meta, conf.KV{Key: "dns", Value: joinAddrs(cmd.DNS, ",")})
		}
		var kvs []conf.KV
		for _, p := range params {
			kvs = append(kvs, conf.KV{Key: p.Key, Value: p.Value})
		}
		addrs := prefixStrings(cmd.IPs)
		data := conf.RenderServer(conf.Server{
			Meta:       meta,
			PrivateKey: priv.String(),
			Addresses:  addrs,
			ListenPort: cmd.Port,
			MTU:        mtu,
			Params:     kvs,
		})

		// 5. Атомарная запись; до неё — история (SPEC 5.6).
		dir := a.Paths.WGDir
		if amnezia {
			dir = a.Paths.AWGDir
		}
		path := filepath.Join(dir, name+".conf")
		tu := &tunnel{name: name, path: path, amnezia: amnezia, conf: conf.Parse(data), raw: data}
		hs, err := a.prepareHistory(name, observed{})
		if err != nil {
			return err
		}
		op := a.beginOp(hs, name, cmd, string(cmd.Action))
		op.rec.Config.Target = &history.ConfigState{Path: path, SHA256: sha(data)}
		op.rec.Live = &history.LiveStates{Previous: &history.LiveState{Status: statusDown, Peers: []history.PeerState{}}}
		if err := op.start(); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			op.step("write-config", "", 1, err)
			op.finish(resultFailed, errs.Internal, nil, nil)
			return err
		}
		if err := fsutil.WriteFileAtomic(path, data); err != nil {
			op.step("write-config", "", 1, err)
			op.finish(resultFailed, errs.Internal, nil, nil)
			return err
		}
		op.step("write-config", "", 0, nil)

		// 6. Запуск; при ошибке — возврат системы в исходное состояние.
		unit := unitName(amnezia, name)
		start := "systemctl enable --now " + unit
		if r, err := a.Exec.Run("systemctl", "enable", "--now", unit); err != nil {
			op.step("systemctl", start, r.ExitCode, err)
			var rb []string
			result, current := resultFailed, (*history.ConfigState)(nil)
			if r, derr := a.Exec.Run("systemctl", "disable", "--now", unit); derr != nil {
				op.step("systemctl", "systemctl disable --now "+unit, r.ExitCode, derr)
				rb = append(rb, i18n.Sprintf("failed to disable %s: %v", unit, derr))
				result = resultInconsistent
			} else {
				op.step("systemctl", "systemctl disable --now "+unit, 0, nil)
			}
			if rerr := os.Remove(path); rerr != nil {
				op.step("remove-config", "", 1, rerr)
				rb = append(rb, i18n.Sprintf("failed to remove %s: %v", path, rerr))
				result, current = resultInconsistent, op.rec.Config.Target
			} else {
				op.step("remove-config", "", 0, nil)
			}
			op.rec.Live.Current = a.observeAfter(tu, nil)
			op.finish(result, errs.Internal, current, nil)
			suffix := ""
			if len(rb) > 0 {
				suffix = i18n.Sprintf("; rollback incomplete: %s", strings.Join(rb, "; "))
			}
			return i18n.Errorf("failed to start %s, changes rolled back: %w%s", unit, err, suffix)
		}
		op.step("systemctl", start, 0, nil)
		cur, rev := op.saveRevision(path, data)
		op.rec.Live.Current = a.observeAfter(tu, nil)
		op.finish(resultOK, 0, cur, rev)

		// 7. Сводка.
		a.printf("Interface %s created\n", name)
		a.printf("  type:     %s\n", typ)
		a.printf("  address:  %s\n", strings.Join(addrs, ", "))
		a.printf("  port:     %d\n", cmd.Port)
		a.printf("  endpoint: %s\n", cmd.Endpoint)
		return nil
	})
}

// pickName возвращает заданное имя, проверив конфликты, или первое свободное wgN/awgN (SPEC 6.2 п.2–3).
func (a *App) pickName(cmd *cli.Command, amnezia bool) (string, error) {
	if cmd.Has("interface") {
		name := cmd.Interface
		if a.configExists(name) {
			return "", errs.Conflictf("interface %s already exists", name)
		}
		if a.linkExists(name) {
			return "", errs.Conflictf("network interface %s already exists in the system", name)
		}
		return name, nil
	}
	prefix := "wg"
	if amnezia {
		prefix = "awg"
	}
	for i := 0; i < 1000; i++ {
		name := prefix + strconv.Itoa(i)
		if !a.configExists(name) && !a.linkExists(name) {
			return name, nil
		}
	}
	return "", errs.Conflictf("no free interface name %sN", prefix)
}

func (a *App) linkExists(name string) bool {
	_, err := a.Exec.Run("ip", "link", "show", "dev", name)
	return err == nil
}

// checkPort — порт не занят другим конфигом и не слушается в системе (SPEC 6.2 п.3).
func (a *App) checkPort(port int) error {
	tunnels, err := a.scanTunnels()
	if err != nil {
		return err
	}
	for _, t := range tunnels {
		if ifc, ok := t.conf.Interface(); ok && ifc.Get("ListenPort") == strconv.Itoa(port) {
			return errs.Conflictf("UDP port %d is already used by interface %s (%s)", port, t.name, t.path)
		}
	}
	for _, f := range []string{"udp", "udp6"} {
		if listened(filepath.Join(a.Paths.ProcNet, f), port) {
			return errs.Conflictf("UDP port %d is already in use in the system", port)
		}
	}
	return nil
}

// listened разбирает /proc/net/udp{,6}: local_address вида ADDR:PORT (hex).
func listened(path string, port int) bool {
	f, err := os.Open(path) // #nosec G304 -- path is /proc/net/udp{,6} from fixed Paths.ProcNet
	if err != nil {
		return false
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	s.Scan() // заголовок
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) < 2 {
			continue
		}
		i := strings.LastIndexByte(fields[1], ':')
		if i < 0 {
			continue
		}
		if p, err := strconv.ParseUint(fields[1][i+1:], 16, 16); err == nil && int(p) == port {
			return true
		}
	}
	return false
}

func prefixStrings(ps []netip.Prefix) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.String()
	}
	return out
}

func joinAddrs(as []netip.Addr, sep string) string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.String()
	}
	return strings.Join(out, sep)
}
