package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/cli"
	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/execx"
)

// SPEC 8.2 T67: конструктор App создаёт рабочую проверку TTY.
func TestNewAppTTYCheck(t *testing.T) {
	a := New("v", "c", "d")
	_ = a.IsTTY()
}

// SPEC 5.5, 8.2 T67: обычная ошибка открытия lock преобразуется в код 7.
func TestWithLockOpenError(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.root, "regular-file")
	e.write(file, "x")
	e.app.Paths.LockFile = filepath.Join(file, "krot.lock")
	err := e.app.withLock(func() error {
		t.Fatal("callback ran without a lock")
		return nil
	})
	if errs.Code(err) != errs.Lock {
		t.Fatalf("error = %v; want lock error", err)
	}
}

// SPEC 6.5, 8.2 T67: AllowedIPs без префикса считается host-prefix.
func TestUsedPrefixesPlainAddress(t *testing.T) {
	c := conf.Parse([]byte("[Peer]\nAllowedIPs = 10.0.0.1\n"))
	got := usedPrefixes(c, nil)
	if len(got) != 1 || got[0] != netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, 0, 1}), 32) {
		t.Fatalf("usedPrefixes = %v", got)
	}
}

// SPEC 6.2, 8.2 T67: ошибка открытия и malformed-строки /proc/net/udp игнорируются.
func TestListenedMalformedInput(t *testing.T) {
	if listened(filepath.Join(t.TempDir(), "missing"), 51820) {
		t.Fatal("listened succeeded for a missing file")
	}
	path := filepath.Join(t.TempDir(), "udp")
	if err := os.WriteFile(path, []byte("header\nshort\nno-colon\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if listened(path, 51820) {
		t.Fatal("listened accepted malformed input")
	}
}

// SPEC 6.9, 8.2 T67: неподдерживаемый JSON-тип возвращает ошибку marshal.
func TestPrintJSONMarshalError(t *testing.T) {
	err := printJSON(io.Discard, []any{func() {}})
	var typeErr *json.UnsupportedTypeError
	if !errors.As(err, &typeErr) {
		t.Fatalf("error = %v; want json.UnsupportedTypeError", err)
	}
}

// SPEC 6.1, 8.2 T67: ошибка show interfaces возвращается из isUp.
func TestIsUpListError(t *testing.T) {
	e := newEnv(t)
	e.fake.Fail("wg show interfaces", 1, "cannot list interfaces")
	up, err := e.app.isUp(&tunnel{name: "wg0"})
	if err == nil || up {
		t.Fatalf("up = %v; err = %v", up, err)
	}
}

// SPEC 6.1, 8.2 T67: ошибка ReadDir возвращается, специальные файлы пропускаются.
func TestScanTunnelsReadDirError(t *testing.T) {
	e := newEnv(t)
	if err := os.RemoveAll(e.app.Paths.WGDir); err != nil {
		t.Fatal(err)
	}
	e.write(e.app.Paths.WGDir, "not a directory")
	if _, err := e.app.scanTunnels(); err == nil {
		t.Fatal("scanTunnels accepted a regular file as a config directory")
	}
}

func TestScanTunnelsSkipsSpecialEntries(t *testing.T) {
	e := newEnv(t)
	e.mkdir(filepath.Join(e.app.Paths.WGDir, "directory.conf"))
	if err := os.Symlink(e.app.Paths.WGDir, filepath.Join(e.app.Paths.WGDir, "symlink.conf")); err != nil {
		t.Fatal(err)
	}
	e.write(e.wgConf("valid"), fixture(t, "wg0_empty.conf"))

	tunnels, err := e.app.scanTunnels()
	if err != nil {
		t.Fatal(err)
	}
	if len(tunnels) != 1 || tunnels[0].name != "valid" {
		t.Fatalf("tunnels = %+v", tunnels)
	}
}

// SPEC 6.3, 8.2 T67: повторное чтение и удаление конфига возвращают ошибки.
func TestDeleteTunnelSecondReadError(t *testing.T) {
	e := newEnv(t)
	path := e.wgConf("wg0")
	e.write(path, fixture(t, "wg0_empty.conf"))
	runLocked := func(fn func() error) error {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		return e.app.withLock(fn)
	}
	if err := e.app.deleteTunnelWithLock(&cli.Command{Interface: "wg0", Yes: true}, runLocked); errs.Code(err) != errs.NotFound {
		t.Fatalf("error = %v; want not found", err)
	}
}

func TestDeleteTunnelRemoveError(t *testing.T) {
	e := newEnv(t)
	path := e.wgConf("wg0")
	e.write(path, fixture(t, "wg0_empty.conf"))
	e.fake.Handler = func(c execx.Call) *execx.Response {
		if c.Name == "systemctl" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(path, "child"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}
	if err := e.app.deleteTunnelWithLock(&cli.Command{Interface: "wg0", Yes: true}, e.app.withLock); err == nil {
		t.Fatal("deleteTunnelWithLock removed a non-empty directory")
	}
}

// SPEC 6.5, 8.2 T67: ошибки entropy для клиентского ключа и PSK останавливают добавление.
func TestAddClientRandomFailures(t *testing.T) {
	for _, psk := range []bool{false, true} {
		e := newEnv(t)
		setupAWG0(t, e, true)
		e.app.Rand = failingEntropy{}
		args := []string{"--add-client", "--interface", "awg0", "--id", "new", "--allowed-ips", "0.0.0.0/0"}
		if psk {
			args = append(args, "--psk")
		}
		e.mustRun(errs.Internal, args...)
	}
}

type failingEntropy struct{}

func (failingEntropy) Read([]byte) (int, error) { return 0, errors.New("no entropy") }

// SPEC 6.5, 8.2 T67: ошибки предварительных проверок не меняют серверный конфиг.
func TestAddClientPrerequisiteErrors(t *testing.T) {
	t.Run("missing tool", func(t *testing.T) {
		e := newEnv(t)
		setupAWG0(t, e, true)
		e.fake.Missing = map[string]bool{"awg": true}
		e.mustRun(errs.Env, "--add-client", "--interface", "awg0", "--id", "new", "--allowed-ips", "0.0.0.0/0")
	})

	t.Run("invalid server private key", func(t *testing.T) {
		e := newEnv(t)
		path := e.awgConf("awg0")
		key := "8PmO8wRo4aJLy+bo7GiQC3n1mSPkbnDAH/sWWs85NW8="
		e.write(path, strings.Replace(fixture(t, "awg0_two_clients.conf"), key, "invalid", 1))
		e.mustRun(errs.Internal, "--add-client", "--interface", "awg0", "--id", "new", "--allowed-ips", "0.0.0.0/0")
	})
}

// SPEC 6.5, 8.2 T67: ошибка второго чтения entropy для PSK возвращается.
func TestAddClientPresharedEntropyError(t *testing.T) {
	e := newEnv(t)
	setupAWG0(t, e, true)
	e.app.Rand = bytes.NewReader(make([]byte, 32))
	e.mustRun(errs.Internal, "--add-client", "--interface", "awg0", "--id", "new", "--allowed-ips", "0.0.0.0/0", "--psk")
}
