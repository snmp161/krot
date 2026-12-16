package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/i18n"
	"github.com/snmp161/krot/internal/portcheck"
)

var jsonMarshal = json.Marshal

var errListenDurationExpired = errors.New("listen duration expired")

// listenerStart — стартовая строка `--udp-listener --json` (SPEC 6.14).
type listenerStart struct {
	PortStart int    `json:"port_start"`
	PortEnd   int    `json:"port_end"`
	Status    string `json:"status"`
}

// SPEC 6.14: --udp-listener работает до SIGINT/SIGTERM.
func (a *App) udpListener(cmd *cli.Command) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return a.runUDPListener(ctx, cmd)
}

func (a *App) runUDPListener(ctx context.Context, cmd *cli.Command) error {
	ports := cmd.PortRange.Ports()
	if err := a.checkUDPListenerRoot(ports); err != nil {
		return err
	}
	if err := a.checkUDPPortsFree(ports); err != nil {
		return err
	}

	listener := portcheck.NewListener(ports)
	if cmd.Verbose {
		listener.OnRequest = func(client *net.UDPAddr, port int, request string) {
			fmt.Fprint(a.Stderr, i18n.Sprintf("UDP request from %s to port %d: %s\n", client, port, request))
		}
	}
	var startLine []byte
	if cmd.JSON {
		b, err := jsonMarshal(listenerStart{PortStart: cmd.PortRange.Start, PortEnd: cmd.PortRange.End, Status: "listening"})
		if err != nil {
			return err
		}
		startLine = b
	}
	listener.OnListening = func() {
		if cmd.JSON {
			fmt.Fprintf(a.Stdout, "%s\n", startLine)
		} else {
			a.printf("Listening on UDP %s (Ctrl+C to stop)\n", cmd.PortRange.String())
		}
	}

	duration := cmd.ListenDuration
	if duration == 0 {
		duration = cli.DefaultListenDuration
	}
	listenerCtx, cancel := context.WithTimeoutCause(ctx, duration, errListenDurationExpired)
	defer cancel()
	// После отмены контекста Listen возвращает его ошибку — это штатное завершение.
	if err := listener.Listen(listenerCtx); err != nil && listenerCtx.Err() == nil {
		return errs.Wrap(errs.Internal, err)
	}
	if errors.Is(context.Cause(listenerCtx), errListenDurationExpired) {
		fmt.Fprintln(a.Stderr, i18n.Text("Listening time expired"))
	}
	return nil
}

// checkUDPListenerRoot проверяет, нужен ли root для listener (SPEC 2.4, 6.14):
// root требуется для привилегированных портов (<1024) или если /proc/net/udp{,6}
// недоступны текущему пользователю для чтения.
func (a *App) checkUDPListenerRoot(ports []int) error {
	if a.Euid() == 0 {
		return nil
	}
	for _, p := range ports {
		if p < 1024 {
			return errs.Envf("root privileges are required: UDP port %d is privileged (<1024)", p)
		}
	}
	for _, f := range []string{"udp", "udp6"} {
		path := filepath.Join(a.Paths.ProcNet, f)
		file, err := os.Open(path) // #nosec G304 -- path is /proc/net/udp{,6} from fixed Paths.ProcNet
		if err != nil {
			return errs.Envf("root privileges are required: cannot read %s", path)
		}
		defer file.Close()
	}
	return nil
}

// checkUDPPortsFree проверяет, что порты не слушаются в системе (SPEC 6.14).
func (a *App) checkUDPPortsFree(ports []int) error {
	for _, port := range ports {
		for _, f := range []string{"udp", "udp6"} {
			if listened(filepath.Join(a.Paths.ProcNet, f), port) {
				return errs.Conflictf("UDP port %d is already in use in the system", port)
			}
		}
	}
	return nil
}
