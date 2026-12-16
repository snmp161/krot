package portcheck

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/snmp161/krot/internal/i18n"
)

// Listener слушает UDP-порты и отвечает на ping/echo/time.
type Listener struct {
	ports     []int
	conns     []*net.UDPConn
	wg        sync.WaitGroup
	requestMu sync.Mutex

	OnListening func()
	OnRequest   func(client *net.UDPAddr, port int, request string)
}

// NewListener создаёт listener для заданных портов.
func NewListener(ports []int) *Listener {
	return &Listener{ports: append([]int(nil), ports...)}
}

// Listen открывает сокет на каждый порт и слушает до отмены ctx.
func (l *Listener) Listen(ctx context.Context) error {
	if len(l.ports) == 0 {
		return i18n.Errorf("no ports to listen on")
	}
	for _, port := range l.ports {
		addr := &net.UDPAddr{IP: net.ParseIP("0.0.0.0"), Port: port}
		conn, err := net.ListenUDP("udp", addr)
		if err != nil {
			return errors.Join(i18n.Errorf("listen udp :%d: %w", port, err), l.Close())
		}
		l.conns = append(l.conns, conn)
	}
	if l.OnListening != nil {
		l.OnListening()
	}
	for _, conn := range l.conns {
		l.wg.Add(1)
		go l.serve(ctx, conn)
	}
	<-ctx.Done()
	closeErr := l.Close()
	l.wg.Wait()
	return errors.Join(ctx.Err(), closeErr)
}

func (l *Listener) serve(ctx context.Context, conn *net.UDPConn) {
	defer l.wg.Done()
	buf := make([]byte, 2048)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, client, err := conn.ReadFromUDP(buf)
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				continue
			}
			return
		}
		reply := l.handle(buf[:n])
		if reply != nil {
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			_, _ = conn.WriteToUDP(reply, client)
		}
		l.reportRequest(conn, client, buf[:n])
	}
}

func (l *Listener) reportRequest(conn *net.UDPConn, client *net.UDPAddr, data []byte) {
	if l.OnRequest == nil {
		return
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	l.requestMu.Lock()
	l.OnRequest(client, port, requestType(data))
	l.requestMu.Unlock()
}

func requestType(data []byte) string {
	s := string(data)
	switch {
	case s == "TIME":
		return "time"
	case len(data) > len(echoPrefix) && s[:len(echoPrefix)] == echoPrefix:
		return "echo"
	default:
		if _, ok := parseSeq("ping", data); ok {
			return "ping"
		}
	}
	return "unknown"
}

func (l *Listener) handle(data []byte) []byte {
	s := string(data)
	switch {
	case s == "TIME":
		return TimeReply(time.Now().UnixMilli())
	case len(data) > len(echoPrefix) && s[:len(echoPrefix)] == echoPrefix:
		return data[len(echoPrefix):]
	default:
		if seq, ok := parseSeq("ping", data); ok {
			return PongReply(seq)
		}
	}
	return nil
}

// Ports возвращает фактические локальные UDP-порты открытых сокетов.
func (l *Listener) Ports() []int {
	ports := make([]int, len(l.conns))
	for i, conn := range l.conns {
		ports[i] = conn.LocalAddr().(*net.UDPAddr).Port
	}
	return ports
}

// Close закрывает все сокеты.
func (l *Listener) Close() error {
	var err error
	for _, conn := range l.conns {
		if closeErr := conn.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}
	return err
}
