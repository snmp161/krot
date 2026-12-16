package portcheck

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// SPEC 6.15, 8.2 T67: значения по умолчанию и пустой список портов.
func TestCheckerDefaultsAndEmptyPorts(t *testing.T) {
	c := &Checker{}
	results, err := c.Check(context.Background())
	if err != nil || len(results) != 0 {
		t.Fatalf("results = %v; err = %v", results, err)
	}
	if c.Timeout != 2*time.Second || c.Count != 3 || c.EchoSize != 64 || c.Workers != DefaultWorkers {
		t.Fatalf("defaults were not applied: %+v", c)
	}
}

// SPEC 6.15, 8.2 T67: OnResult вызывается для ошибки разрешения адреса.
func TestCheckerOnResultAndResolveError(t *testing.T) {
	called := 0
	c := &Checker{
		Address: "bad address", Ports: []int{51820}, Count: 1, Timeout: time.Millisecond,
		OnResult: func(r Result) { called++ },
	}
	results, err := c.Check(context.Background())
	if err != nil || len(results) != 1 || called != 1 {
		t.Fatalf("results = %v; called = %d; err = %v", results, called, err)
	}
	if results[0].Status != "error" || results[0].Detail == "" {
		t.Fatalf("result = %+v", results[0])
	}
}

// SPEC 6.15, 8.2 T67: отмена перед отправкой jobs возвращает пустой partial result.
func TestCheckerSendJobsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := &Checker{Address: "127.0.0.1", Ports: []int{1, 2}, Count: 1}
	results, err := c.Check(ctx)
	if !errors.Is(err, context.Canceled) || len(results) != 0 {
		t.Fatalf("results = %v; err = %v", results, err)
	}
}

// SPEC 6.15, 8.2 T67: ошибка DialUDP превращается в результат error.
func TestCheckPortDialError(t *testing.T) {
	c := &Checker{Address: "fe80::1%definitely-not-an-interface", Count: 1, Timeout: time.Millisecond}
	result, err := c.checkPort(context.Background(), seededReader(1), 51820)
	if err != nil || result.Status != "error" {
		t.Fatalf("result = %+v; err = %v", result, err)
	}
}

// SPEC 6.15, 8.2 T67: отмена контекста внутри checkPort возвращает ошибку.
func TestCheckPortContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := &Checker{Address: "127.0.0.1", Count: 1}
	if _, err := c.checkPort(ctx, seededReader(1), 51820); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v; want context.Canceled", err)
	}
}

// SPEC 6.15, 8.2 T67: отказ entropy возвращает нулевую строку нужной длины.
func TestRandomTextReadError(t *testing.T) {
	got := randomText(failingReader{}, 4)
	if len(got) != 4 || got != "\x00\x00\x00\x00" {
		t.Fatalf("randomText = %q", got)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

// SPEC 6.14, 8.2 T67: listener без портов и занятый порт возвращают ошибки.
func TestListenerNoPorts(t *testing.T) {
	if err := NewListener(nil).Listen(context.Background()); err == nil || !strings.Contains(err.Error(), "no ports") {
		t.Fatalf("error = %v; want no ports", err)
	}
}

func TestListenerBindError(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	port := conn.LocalAddr().(*net.UDPAddr).Port
	if err := NewListener([]int{port}).Listen(context.Background()); err == nil || !strings.Contains(err.Error(), "listen udp") {
		t.Fatalf("error = %v; want listen udp", err)
	}
}

// SPEC 6.14, 8.2 T67: serve завершается при отмене и переживает read timeout.
func TestServeCanceled(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	l := NewListener(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l.wg.Add(1)
	l.serve(ctx, conn)
}

func TestServeReadTimeout(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	l := NewListener(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	l.wg.Add(1)
	go func() {
		l.serve(ctx, conn)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not handle the read timeout")
	}
}

// SPEC 6.14, 8.2 T67: неизвестный пакет не получает ответ.
func TestUnknownRequest(t *testing.T) {
	data := []byte("unknown")
	if got := requestType(data); got != "unknown" {
		t.Fatalf("requestType = %q", got)
	}
	l := NewListener(nil)
	if reply := l.handle(data); reply != nil {
		t.Fatalf("reply = %q; want nil", reply)
	}
}
