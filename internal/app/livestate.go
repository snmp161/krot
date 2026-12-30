package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/history"
	"github.com/snmp161/krot/internal/i18n"
)

// Статусы живого состояния (SPEC 5.6, 6.1).
const (
	statusUp      = "up"
	statusDown    = "down"
	statusUnknown = "unknown"
)

// peerLive — состояние peer'а работающего интерфейса по `show dump` (SPEC 6.20).
type peerLive struct {
	present   bool
	psk       string   // "" — без PSK
	allowed   []string // нормализованные префиксы, по возрастанию
	keepalive string   // "" — off
	endpoint  string   // "" — (none)
}

// same сравнивает по присутствию, AllowedIPs и PSK (SPEC 6.20 п. 4).
func (p peerLive) same(q peerLive) bool {
	if !p.present || !q.present {
		return p.present == q.present
	}
	return p.psk == q.psk && slices.Equal(p.allowed, q.allowed)
}

// liveState — наблюдённое живое состояние интерфейса.
type liveState struct {
	status string
	peers  map[string]peerLive
	order  []string // публичные ключи в порядке dump
}

func (s liveState) peer(pub string) peerLive { return s.peers[pub] }

// normalizePrefixes — множество префиксов: маскированные, без повторов, по возрастанию.
// Голый адрес — префикс полной длины, как у wg.
func normalizePrefixes(list []string) []string {
	out := []string{}
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			s = p.Masked().String()
		} else if a, err := netip.ParseAddr(s); err == nil {
			s = netip.PrefixFrom(a, a.BitLen()).String()
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out
}

// parseLivePeers разбирает строки peers из `wg|awg show <if> dump` (первая строка — интерфейс).
func parseLivePeers(out string) (map[string]peerLive, []string) {
	peers := map[string]peerLive{}
	var order []string
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	for _, l := range lines[min(1, len(lines)):] {
		f := strings.Split(l, "\t")
		if len(f) < 8 || f[0] == "" {
			continue
		}
		p := peerLive{present: true}
		if f[1] != "(none)" {
			p.psk = f[1]
		}
		if f[2] != "(none)" {
			p.endpoint = f[2]
		}
		if f[3] != "(none)" {
			p.allowed = normalizePrefixes(strings.Split(f[3], ","))
		} else {
			p.allowed = []string{}
		}
		if f[7] != "off" {
			p.keepalive = f[7]
		}
		if _, dup := peers[f[0]]; !dup {
			order = append(order, f[0])
		}
		peers[f[0]] = p
	}
	return peers, order
}

// dumpPeers читает peers поднятого интерфейса: `wg|awg show <if> dump`.
func (a *App) dumpPeers(t *tunnel) (map[string]peerLive, []string, error) {
	r, err := a.Exec.Run(t.tool(), "show", t.name, "dump")
	if err != nil {
		return nil, nil, i18n.Errorf("cannot read the state of %s: %w", t.name, err)
	}
	peers, order := parseLivePeers(string(r.Stdout))
	return peers, order, nil
}

// observe читает живое состояние: unknown без утилиты в PATH, down без интерфейса,
// для поднятого интерфейса — peers из `show dump` (SPEC 6.1, 6.20 п. 1).
func (a *App) observe(t *tunnel) (liveState, error) {
	if _, err := a.Exec.LookPath(t.tool()); err != nil {
		return liveState{status: statusUnknown, peers: map[string]peerLive{}}, nil
	}
	up, err := a.isUp(t)
	if err != nil {
		return liveState{}, err
	}
	if !up {
		return liveState{status: statusDown, peers: map[string]peerLive{}}, nil
	}
	peers, order, err := a.dumpPeers(t)
	if err != nil {
		return liveState{}, err
	}
	return liveState{status: statusUp, peers: peers, order: order}, nil
}

// digest — SHA-256 нормализованного списка peers без endpoint, счётчиков и времени
// рукопожатия (SPEC 5.6); nil для неподнятого интерфейса.
func (s liveState) digest() *string {
	if s.status != statusUp {
		return nil
	}
	pubs := make([]string, 0, len(s.peers))
	for pub := range s.peers {
		pubs = append(pubs, pub)
	}
	slices.Sort(pubs)
	h := sha256.New()
	for _, pub := range pubs {
		p := s.peers[pub]
		psk, keepalive := "(none)", "off"
		if p.psk != "" {
			psk = p.psk
		}
		if p.keepalive != "" {
			keepalive = p.keepalive
		}
		fmt.Fprintf(h, "%s\t%s\t%s\t%s\n", pub, psk, strings.Join(p.allowed, ","), keepalive)
	}
	d := hex.EncodeToString(h.Sum(nil))
	return &d
}

// peerRecord — состояние peer'а для журнала: без PSK, только признак (SPEC 5.6).
func peerRecord(pub string, p peerLive) history.PeerState {
	r := history.PeerState{PublicKey: pub, Present: p.present, AllowedIPs: []string{}, PSK: p.psk != ""}
	if p.present {
		r.AllowedIPs = append(r.AllowedIPs, p.allowed...)
		if p.keepalive != "" {
			k := p.keepalive
			r.Keepalive = &k
		}
	}
	return r
}

func peerRecords(peers map[string]peerLive, pubs []string) []history.PeerState {
	out := []history.PeerState{}
	for _, pub := range pubs {
		out = append(out, peerRecord(pub, peers[pub]))
	}
	return out
}

// record — живое состояние для журнала с состояниями peers pubs.
func (s liveState) record(pubs []string) *history.LiveState {
	r := &history.LiveState{Status: s.status, Digest: s.digest(), Peers: peerRecords(s.peers, pubs)}
	if s.status == statusUp {
		n := len(s.peers)
		r.PeersTotal = &n
	}
	return r
}

// configPeer — активный peer конфига как целевое живое состояние.
func configPeer(p conf.Peer) peerLive {
	return peerLive{present: true, psk: p.PresharedKey(), allowed: normalizePrefixes(p.AllowedIPs())}
}

// activePeers — активные (не заблокированные) peers конфига по публичному ключу.
func activePeers(c *conf.Config) (map[string]conf.Peer, []string) {
	out := map[string]conf.Peer{}
	var order []string
	for _, p := range c.Peers() {
		pub := p.PublicKey()
		if p.Locked || pub == "" {
			continue
		}
		if _, dup := out[pub]; dup {
			continue
		}
		out[pub] = p
		order = append(order, pub)
	}
	return out, order
}

// drift — peers, расходящиеся с активными peers конфига (SPEC 5.6): отсутствующие или
// отличающиеся в живом интерфейсе и живые peers, которых нет в конфиге.
func drift(s liveState, c *conf.Config) []string {
	if s.status != statusUp {
		return nil
	}
	active, order := activePeers(c)
	var out []string
	for _, pub := range order {
		if !s.peer(pub).same(configPeer(active[pub])) {
			out = append(out, pub)
		}
	}
	for _, pub := range s.order {
		if _, ok := active[pub]; !ok {
			out = append(out, pub)
		}
	}
	return out
}
