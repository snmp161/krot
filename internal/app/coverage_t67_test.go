package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/conf"
	"github.com/snmp161/krot/internal/errs"
	"github.com/snmp161/krot/internal/execx"
)

// SPEC 6.5, 8.2 T67: ошибка повторной записи при откате не теряется.
func TestAddClientRollbackWriteFailure(t *testing.T) {
	e := newEnv(t)
	path := setupAWG0(t, e, true)
	e.fake.Handler = func(c execx.Call) *execx.Response {
		if c.Name == "awg" && len(c.Args) > 0 && c.Args[0] == "set" {
			if err := os.RemoveAll(e.app.Paths.AWGDir); err != nil {
				t.Fatal(err)
			}
			return &execx.Response{Err: errors.New("injected live failure")}
		}
		return nil
	}

	e.mustRun(errs.Internal, "--add-client", "--interface", "awg0", "--id", "tablet", "--allowed-ips", "0.0.0.0/0")
	for _, want := range []string{"injected live failure", "rollback of " + path} {
		if !strings.Contains(e.stderr.String(), want) {
			t.Errorf("stderr misses %q:\n%s", want, e.stderr)
		}
	}
}

// SPEC 5.4, 8.2 T67: save добавляет путь конфига к ошибке атомарной записи.
func TestTunnelSaveWriteFailure(t *testing.T) {
	a := &App{}
	tunnel := &tunnel{
		path: filepath.Join(t.TempDir(), "missing", "wg0.conf"),
		conf: conf.Parse(nil),
	}
	err := a.save(tunnel)
	if err == nil || !strings.Contains(err.Error(), "write "+tunnel.path) {
		t.Fatalf("save error = %v; want path %q", err, tunnel.path)
	}
}
