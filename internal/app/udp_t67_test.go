package app

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/portcheck"
)

// SPEC 6.15, 8.2 T67: verbose выводит detail результата проверки.
func TestUDPCheckerVerboseDetail(t *testing.T) {
	e := newEnv(t)
	cmd, err := cli.Parse([]string{"--udp-checker", "--address", "127.0.0.1", "--port", "51820", "--count", "1", "--verbose"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Address = "bad address"
	if err := e.app.runUDPChecker(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.stderr.String(), "UDP port 51820: error (") {
		t.Fatalf("stderr = %q", e.stderr)
	}
}

// SPEC 6.15, 8.2 T67: deadline отличается от ручной отмены и возвращается напрямую.
func TestUDPCheckerDeadlineExceeded(t *testing.T) {
	e := newEnv(t)
	cmd, err := cli.Parse([]string{"--udp-checker", "--address", "127.0.0.1", "--port", "51820"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	if err := e.app.runUDPChecker(ctx, cmd); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v; want DeadlineExceeded", err)
	}
}

// SPEC 6.15, 8.2 T67: ошибки вывода JSON и таблицы возвращаются.
func TestUDPCheckerOutputErrors(t *testing.T) {
	for _, jsonOutput := range []bool{false, true} {
		e := newEnv(t)
		args := []string{"--udp-checker", "--address", "127.0.0.1", "--port", "51820", "--count", "1"}
		if jsonOutput {
			args = append(args, "--json")
		}
		cmd, err := cli.Parse(args)
		if err != nil {
			t.Fatal(err)
		}
		cmd.Address = "bad address"
		e.app.Stdout = errorWriter{}
		if err := e.app.runUDPChecker(context.Background(), cmd); err == nil || !strings.Contains(err.Error(), "write failed") {
			t.Errorf("json = %v; error = %v", jsonOutput, err)
		}
	}
}

type listenerReadyWriter struct {
	io.Writer
	ready chan<- struct{}
	once  sync.Once
}

func (w *listenerReadyWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.once.Do(func() { close(w.ready) })
	return n, err
}

// SPEC 6.14, 8.2 T67: verbose регистрирует входящие UDP-запросы.
func TestUDPListenerVerboseRequest(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	ready := make(chan struct{})
	e.app.Stdout = &listenerReadyWriter{Writer: e.stdout, ready: ready}
	listenerPort := 0
	if err := withUDPListener(t, func(port int) error {
		listenerPort = port
		cmd, err := cli.Parse([]string{"--udp-listener", "--port", itoa(port), "--verbose"})
		if err != nil {
			return err
		}
		go func() { done <- e.app.runUDPListener(ctx, cmd) }()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("listener did not start: %v", err)
	case <-time.After(time.Second):
		t.Fatal("listener readiness timeout")
	}

	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: listenerPort})
	if err != nil {
		t.Fatal(err)
	}
	if err := exchangePingWithRetry(conn); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not stop")
	}
	if !strings.Contains(e.stderr.String(), "UDP request from") || !strings.Contains(e.stderr.String(), ": ping") {
		t.Fatalf("stderr = %q", e.stderr)
	}
}

// SPEC 6.14, 8.2 T67: ошибка формирования стартовой JSON-строки возвращается.
func TestUDPListenerStartJSONError(t *testing.T) {
	original := jsonMarshal
	defer func() { jsonMarshal = original }()
	boom := errors.New("marshal failed")
	jsonMarshal = func(v any) ([]byte, error) { return nil, boom }
	e := newEnv(t)
	port := 51820
	cmd, err := cli.Parse([]string{"--udp-listener", "--port", itoa(port), "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.app.runUDPListener(context.Background(), cmd); !errors.Is(err, boom) {
		t.Fatalf("error = %v; want injected marshal error", err)
	}
}

func exchangePingWithRetry(conn *net.UDPConn) error {
	for range 10 {
		if _, err := conn.Write(portcheck.PingRequest(1)); err != nil {
			return err
		}
		if err := conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
			return err
		}
		buf := make([]byte, 32)
		_, _, err := conn.ReadFromUDP(buf)
		if err == nil {
			return nil
		}
		if netErr, ok := err.(net.Error); !ok || (!netErr.Timeout() && !strings.Contains(err.Error(), "connection refused")) {
			return err
		}
	}
	return errors.New("no pong after 10 attempts")
}
