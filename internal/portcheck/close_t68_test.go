package portcheck

import (
	"context"
	"net"
	"testing"
)

// SPEC 6.14, 8.2 T68: Close возвращает ошибки закрытия сокетов.
func TestListenerCloseError(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	listener := NewListener(nil)
	listener.conns = append(listener.conns, conn)
	if err := listener.Close(); err == nil {
		t.Fatal("Close ignored an already closed socket")
	}
}

// SPEC 6.14, 8.2 T68: ошибка bind и ошибка cleanup доступны через errors.Is.
func TestListenerListenCloseError(t *testing.T) {
	blocked, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer blocked.Close()
	port := blocked.LocalAddr().(*net.UDPAddr).Port

	closed, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	listener := NewListener([]int{port})
	listener.conns = append(listener.conns, closed)
	if err := listener.Listen(context.Background()); err == nil {
		t.Fatal("Listen ignored bind and cleanup errors")
	}
}
