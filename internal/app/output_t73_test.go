package app

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"io"
	"strings"
	"testing"

	"github.com/snmp161/krot/internal/qr"
)

// SPEC 6.5 T73: выбранные представления заменяют стандартный конфиг и выводятся
// в порядке AmneziaVPN key, QR, KeeneticOS.
func TestSelectedRepresentationsOmitPlainConfig(t *testing.T) {
	e := newEnv(t)
	setupAWG0(t, e, true)
	e.mustRun(0, "--add-client", "--interface", "awg0", "--id", "all", "--allowed-ips", "0.0.0.0/0", "--ip", "10.8.0.50/32", "--amnezia-key", "--qr", "--keenetic")
	out := e.stdout.String()
	if strings.Contains(out, "[Interface]") || strings.Contains(out, "[Peer]") {
		t.Fatalf("plain client config was printed:\n%s", out)
	}
	key := betweenStr(out, "vpn://", "\n")
	config := decodeAmneziaKey(t, key)
	code, err := qr.Render(config)
	if err != nil {
		t.Fatal(err)
	}
	keyIndex := strings.Index(out, "vpn://")
	qrIndex := strings.Index(out, code)
	keeneticIndex := strings.Index(out, "interface Wireguard0")
	if keyIndex < 0 || qrIndex < 0 || keeneticIndex < 0 || keyIndex > qrIndex || qrIndex > keeneticIndex {
		t.Fatalf("unexpected representation order: key=%d qr=%d keenetic=%d\n%s", keyIndex, qrIndex, keeneticIndex, out)
	}
}

func decodeAmneziaKey(t *testing.T, key string) string {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(key, "vpn://"))
	if err != nil {
		t.Fatalf("base64url: %v", err)
	}
	if len(raw) < 4 {
		t.Fatalf("payload too short: %d", len(raw))
	}
	reader, err := zlib.NewReader(bytes.NewReader(raw[4:]))
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if n := binary.BigEndian.Uint32(raw[:4]); int(n) != len(text) {
		t.Fatalf("length header %d, decoded %d", n, len(text))
	}
	return string(text)
}
