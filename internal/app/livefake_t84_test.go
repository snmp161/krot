package app

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/execx"
)

// Режимы внедрения ошибки в `wg|awg set` (SPEC 6.20, 8.2).
const (
	faultNone    = ""
	faultBefore  = "before"  // ошибка до применения: интерфейс не изменился
	faultAfter   = "after"   // изменение применено полностью, но команда вернула ошибку
	faultTimeout = "timeout" // изменение применено, команда завершена по таймауту
	faultPartial = "partial" // peer создан и PSK записан, AllowedIPs сброшены, но не добавлены
)

// liveFake моделирует работающий интерфейс wg|awg для фейка исполнителя: `show interfaces`,
// `show <if> dump` и точечные `set <if> peer ...` с семантикой WireGuard — замена списка
// AllowedIPs, перенос точно совпадающего префикса от другого peer'а, PSK из stdin
// (пустой stdin очищает PSK), `remove` отсутствующего peer'а не ошибка. systemctl
// start/stop поднимает и останавливает интерфейс; при запуске peers читаются из конфига.
type liveFake struct {
	t     *testing.T
	tool  string
	iface string
	conf  string // путь к конфигу для загрузки peers при запуске
	up    bool
	peers []*fakePeer

	// setFault выбирает режим для n-го вызова set (с 1); nil — без ошибок.
	setFault func(n int, c execx.Call) string
	// dumpFails сообщает, что n-й вызов `show <if> dump` (с 1) должен завершиться ошибкой.
	dumpFails func(n int) bool

	sets, dumps int
}

type fakePeer struct {
	pub, psk, keepalive, endpoint string
	allowed                       []string
}

// newLive подключает модель к фейку исполнителя env; остальные команды обслуживают правила фейка.
func newLive(e *env, tool, iface, confPath string, up bool) *liveFake {
	l := &liveFake{t: e.t, tool: tool, iface: iface, conf: confPath, up: up}
	if up {
		l.loadConfig()
	}
	e.fake.Handler = l.handle
	return l
}

func (l *liveFake) unit() string {
	if l.tool == "awg" {
		return "awg-quick@" + l.iface
	}
	return "wg-quick@" + l.iface
}

// loadConfig заменяет живые peers активными peers конфига, как wg-quick при запуске.
func (l *liveFake) loadConfig() {
	l.peers = nil
	b, err := os.ReadFile(l.conf)
	if err != nil {
		return
	}
	for _, p := range conf.Parse(b).Peers() {
		if p.Locked {
			continue
		}
		fp := &fakePeer{pub: p.PublicKey(), psk: p.PresharedKey()}
		for _, a := range p.AllowedIPs() {
			fp.allowed = append(fp.allowed, maskedPrefix(l.t, a))
		}
		l.peers = append(l.peers, fp)
	}
}

func maskedPrefix(t *testing.T, s string) string {
	t.Helper()
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked().String()
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatalf("bad prefix %q", s)
	}
	return netip.PrefixFrom(a, a.BitLen()).String()
}

func (l *liveFake) peer(pub string) *fakePeer {
	for _, p := range l.peers {
		if p.pub == pub {
			return p
		}
	}
	return nil
}

// add добавляет peer в живой интерфейс в обход krot (внешнее изменение).
func (l *liveFake) add(pub, psk string, allowed ...string) {
	fp := &fakePeer{pub: pub, psk: psk}
	for _, a := range allowed {
		l.take(fp, maskedPrefix(l.t, a))
	}
	l.peers = append(l.peers, fp)
}

func (l *liveFake) remove(pub string) {
	for i, p := range l.peers {
		if p.pub == pub {
			l.peers = append(l.peers[:i], l.peers[i+1:]...)
			return
		}
	}
}

// take добавляет префикс peer'у, перенося его от другого peer'а при точном совпадении.
func (l *liveFake) take(owner *fakePeer, prefix string) {
	for _, p := range l.peers {
		if p == owner {
			continue
		}
		for i, a := range p.allowed {
			if a == prefix {
				p.allowed = append(p.allowed[:i], p.allowed[i+1:]...)
				break
			}
		}
	}
	for _, a := range owner.allowed {
		if a == prefix {
			return
		}
	}
	owner.allowed = append(owner.allowed, prefix)
}

// snapshot — состояние peer'а для сравнения в тестах: "" — peer отсутствует.
func (l *liveFake) snapshot(pub string) string {
	p := l.peer(pub)
	if p == nil {
		return ""
	}
	return fmt.Sprintf("psk=%q allowed=%v keepalive=%q endpoint=%q", p.psk, p.allowed, p.keepalive, p.endpoint)
}

func (l *liveFake) pubs() []string {
	var out []string
	for _, p := range l.peers {
		out = append(out, p.pub)
	}
	return out
}

func (l *liveFake) dump() string {
	var b strings.Builder
	b.WriteString("8PmO8wRo4aJLy+bo7GiQC3n1mSPkbnDAH/sWWs85NW8=\tlbQxp9EyU0L4qKJh2Xb9xX8hX2y9b8sY2b2b2b2b2bY=\t51820\toff\n")
	for _, p := range l.peers {
		psk, endpoint, allowed, keepalive := "(none)", "(none)", "(none)", "off"
		if p.psk != "" {
			psk = p.psk
		}
		if p.endpoint != "" {
			endpoint = p.endpoint
		}
		if len(p.allowed) > 0 {
			allowed = strings.Join(p.allowed, ",")
		}
		if p.keepalive != "" {
			keepalive = p.keepalive
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t1792000000\t100\t200\t%s\n", p.pub, psk, endpoint, allowed, keepalive)
	}
	return b.String()
}

func okResponse(out string) *execx.Response {
	return &execx.Response{Result: execx.Result{Stdout: []byte(out)}}
}

func failResponse(c execx.Call, code int, msg string) *execx.Response {
	return &execx.Response{
		Result: execx.Result{Stderr: []byte(msg + "\n"), ExitCode: code},
		Err:    fmt.Errorf("%s: %s", c.String(), msg),
	}
}

func (l *liveFake) handle(c execx.Call) *execx.Response {
	if c.Name == "systemctl" && len(c.Args) >= 2 && c.Args[len(c.Args)-1] == l.unit() {
		switch c.Args[0] {
		case "start", "enable":
			l.up = true
			l.loadConfig()
		case "stop", "disable":
			l.up = false
			l.peers = nil
		}
		return nil
	}
	if c.Name != l.tool || len(c.Args) == 0 {
		return nil
	}
	switch {
	case len(c.Args) == 2 && c.Args[0] == "show" && c.Args[1] == "interfaces":
		if l.up {
			return okResponse(l.iface + "\n")
		}
		return okResponse("")
	case len(c.Args) == 3 && c.Args[0] == "show" && c.Args[1] == l.iface && c.Args[2] == "dump":
		l.dumps++
		if !l.up || (l.dumpFails != nil && l.dumpFails(l.dumps)) {
			return failResponse(c, 1, "Unable to access interface: Protocol not supported")
		}
		return okResponse(l.dump())
	case len(c.Args) >= 4 && c.Args[0] == "set" && c.Args[1] == l.iface && c.Args[2] == "peer":
		if !l.up {
			return failResponse(c, 1, "Unable to modify interface: No such device")
		}
		l.sets++
		mode := faultNone
		if l.setFault != nil {
			mode = l.setFault(l.sets, c)
		}
		switch mode {
		case faultBefore:
			return failResponse(c, 1, "Unable to modify interface: Cannot allocate memory")
		case faultPartial:
			l.apply(c, true)
			return failResponse(c, 1, "Unable to modify interface: Cannot allocate memory")
		case faultAfter:
			l.apply(c, false)
			return failResponse(c, 1, "Unable to modify interface: Interrupted system call")
		case faultTimeout:
			l.apply(c, false)
			return &execx.Response{Result: execx.Result{ExitCode: -1}, Err: errors.New(c.String() + ": signal: killed")}
		}
		l.apply(c, false)
		return okResponse("")
	}
	return nil
}

// apply применяет `set <if> peer <pub> ...`; partial оставляет peer без AllowedIPs.
func (l *liveFake) apply(c execx.Call, partial bool) {
	pub := c.Args[3]
	args := c.Args[4:]
	if len(args) > 0 && args[0] == "remove" {
		if !partial {
			l.remove(pub)
		}
		return
	}
	p := l.peer(pub)
	if p == nil {
		p = &fakePeer{pub: pub}
		l.peers = append(l.peers, p)
	}
	for i := 0; i+1 < len(args); i += 2 {
		v := args[i+1]
		switch args[i] {
		case "preshared-key":
			if v != "/dev/stdin" {
				l.t.Fatalf("PSK must be passed through /dev/stdin: %q", c.String())
			}
			p.psk = strings.TrimSpace(c.Stdin)
		case "persistent-keepalive":
			if v == "off" {
				v = ""
			}
			p.keepalive = v
		case "endpoint":
			p.endpoint = v
		case "allowed-ips":
			p.allowed = nil
			if partial {
				continue
			}
			for _, a := range strings.Split(v, ",") {
				if a = strings.TrimSpace(a); a != "" {
					l.take(p, maskedPrefix(l.t, a))
				}
			}
		default:
			l.t.Fatalf("unexpected set argument %q in %q", args[i], c.String())
		}
	}
	if len(args)%2 != 0 {
		l.t.Fatalf("odd set arguments in %q", c.String())
	}
}
