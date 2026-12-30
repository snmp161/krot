package app

import (
	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/i18n"
)

// clientChange — результат изменения конфига клиентской операцией: изменения живых peers,
// сообщение и признак операции без изменений («already locked» и т. п.).
type clientChange struct {
	changes []peerChange
	msg     string
	noop    bool
}

// clientOp — общая часть --delete-client/--lock-client/--unlock-client: блокировка, поиск
// интерфейса и клиента (только по krot:id), история, изменение конфига и точечная живая
// операция с проверкой и компенсацией (SPEC 5.6, 6.6–6.8, 6.10, 6.20).
func (a *App) clientOp(cmd *cli.Command, op func(t *tunnel, p conf.Peer) (clientChange, error)) error {
	return a.withLock(func() error {
		t, err := a.findTunnel(cmd.Interface)
		if err != nil {
			return err
		}
		if err := a.need(t.tool()); err != nil {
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
		p, ok := t.conf.PeerByID(cmd.ID)
		if !ok {
			return errs.NotFoundf("client %s not found on interface %s", cmd.ID, t.name)
		}
		ch, err := op(t, p)
		if err != nil {
			return err
		}
		if !ch.noop {
			if err := a.commitPeers(hs, t, cmd, string(cmd.Action), live, ch.changes); err != nil {
				return err
			}
		}
		a.printf("%s\n", ch.msg)
		return nil
	})
}

// SPEC 6.6: --delete-client. Заблокированного клиента нет в интерфейсе — живой вызов не нужен.
func (a *App) deleteClient(cmd *cli.Command) error {
	return a.clientOp(cmd, func(t *tunnel, p conf.Peer) (clientChange, error) {
		if err := t.conf.RemovePeer(p.ID); err != nil {
			return clientChange{}, err
		}
		ch := clientChange{msg: i18n.Sprintf("Client %s deleted from %s", p.ID, t.name)}
		if !p.Locked {
			ch.changes = []peerChange{{pub: p.PublicKey()}}
		}
		return ch, nil
	})
}

// SPEC 6.7: --lock-client.
func (a *App) lockClient(cmd *cli.Command) error {
	return a.clientOp(cmd, func(t *tunnel, p conf.Peer) (clientChange, error) {
		if p.Locked {
			return clientChange{msg: i18n.Sprintf("Client %s is already locked", p.ID), noop: true}, nil
		}
		if err := t.conf.LockPeer(p.ID, a.Now().UTC().Format("2006-01-02T15:04:05Z")); err != nil {
			return clientChange{}, err
		}
		return clientChange{changes: []peerChange{{pub: p.PublicKey()}}, msg: i18n.Sprintf("Client %s locked", p.ID)}, nil
	})
}

// SPEC 6.8: --unlock-client — вживую возвращается с его AllowedIPs и PresharedKey.
func (a *App) unlockClient(cmd *cli.Command) error {
	return a.clientOp(cmd, func(t *tunnel, p conf.Peer) (clientChange, error) {
		if !p.Locked {
			return clientChange{msg: i18n.Sprintf("Client %s is already unlocked", p.ID), noop: true}, nil
		}
		if err := t.conf.UnlockPeer(p.ID); err != nil {
			return clientChange{}, err
		}
		c := peerChange{pub: p.PublicKey(), present: true, allowed: p.AllowedIPs(), psk: p.PresharedKey()}
		return clientChange{changes: []peerChange{c}, msg: i18n.Sprintf("Client %s unlocked", p.ID)}, nil
	})
}
