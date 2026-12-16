package app

import (
	"context"
	"errors"
	"net"
	"strings"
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

// SPEC 6.14, 8.2 T67: verbose регистрирует входящие UDP-запросы.
func TestUDPListenerVerboseRequest(t *testing.T) {
	e := newEnv(t)
	port := freeUDPPort(t)
	cmd, err := cli.Parse([]string{"--udp-listener", "--port", itoa(port), "--verbose"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.app.runUDPListener(ctx, cmd) }()
	time.Sleep(50 * time.Millisecond)

	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(portcheck.PingRequest(1)); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 32)
	if _, _, err := conn.ReadFromUDP(buf); err != nil {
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
	port := freeUDPPort(t)
	cmd, err := cli.Parse([]string{"--udp-listener", "--port", itoa(port), "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.app.runUDPListener(context.Background(), cmd); !errors.Is(err, boom) {
		t.Fatalf("error = %v; want injected marshal error", err)
	}
}
