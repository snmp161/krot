package app

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/snmp161/krot/internal/cli"
)

// SPEC 6.14 T72: истечение общего времени закрывает listener с кодом 0 и
// локализованным сообщением в stderr.
func TestUDPListenerDurationExpires(t *testing.T) {
	e := newEnv(t)
	port := freeUDPPort(t)
	cmd := listenerDurationCommand(t, port, false)
	if err := e.app.runUDPListener(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.stderr.String(), "Listening time expired") {
		t.Fatalf("stderr = %q", e.stderr)
	}
	if !strings.Contains(e.stdout.String(), "Listening on UDP") {
		t.Fatalf("stdout = %q", e.stdout)
	}
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port})
	if err != nil {
		t.Fatalf("port was not closed: %v", err)
	}
	_ = conn.Close()
}

// SPEC 6.14 T72: истечение времени в JSON-режиме не добавляет текст в stdout.
func TestUDPListenerDurationExpiryStaysOutOfJSON(t *testing.T) {
	e := newEnv(t)
	cmd := listenerDurationCommand(t, freeUDPPort(t), true)
	if err := e.app.runUDPListener(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	var start map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(e.stdout.String())), &start); err != nil {
		t.Fatalf("stdout is not one JSON object: %v; %q", err, e.stdout.String())
	}
	if start["status"] != "listening" {
		t.Fatalf("startup JSON = %v", start)
	}
	if !strings.Contains(e.stderr.String(), "Listening time expired") {
		t.Fatalf("stderr = %q", e.stderr)
	}
}

// SPEC 6.14 T72: отмена и истечение родительского контекста не выдают
// сообщение об истечении --listen-duration.
func TestUDPListenerParentCancellationHasNoDurationMessage(t *testing.T) {
	for name, makeContext := range map[string]func() (context.Context, context.CancelFunc){
		"cancel": func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx, func() {}
		},
		"parent deadline": func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 10*time.Millisecond)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx, cancel := makeContext()
			defer cancel()
			if err := e.app.runUDPListener(ctx, listenerDurationCommand(t, freeUDPPort(t), false)); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(e.stderr.String(), "Listening time expired") {
				t.Fatalf("unexpected expiration message: %q", e.stderr)
			}
		})
	}
}

func listenerDurationCommand(t *testing.T, port int, jsonOutput bool) *cli.Command {
	t.Helper()
	args := []string{"--udp-listener", "--port", itoa(port), "--listen-duration", "1m"}
	if jsonOutput {
		args = append(args, "--json")
	}
	cmd, err := cli.Parse(args)
	if err != nil {
		t.Fatal(err)
	}
	cmd.ListenDuration = 50 * time.Millisecond
	return cmd
}
