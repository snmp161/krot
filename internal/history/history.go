// Package history хранит историю конфигов и журнал операций krot в /var/lib/krot (SPEC 5.6):
// ревизии — точные копии конфигов, журнал — JSON Lines, pending.json — выполняемая операция.
package history

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"

	"github.com/snmp161/krot/internal/fsutil"
)

// Виды записей журнала (SPEC 5.6).
const (
	KindOperation = "operation"
	KindExternal  = "external"
)

// Record — запись журнала (SPEC 5.6). Поля-указатели кодируются как null.
type Record struct {
	Kind             string         `json:"kind"`
	Time             string         `json:"time"`
	Started          *string        `json:"started"`
	Action           string         `json:"action"`
	Client           *string        `json:"client"`
	Args             map[string]any `json:"args"`
	User             *string        `json:"user"`
	KrotVersion      string         `json:"krot_version"`
	Revision         *int           `json:"revision"`
	RestoredRevision *int           `json:"restored_revision"`
	Result           *string        `json:"result"`
	ExitCode         *int           `json:"exit_code"`
	Config           ConfigStates   `json:"config"`
	Live             *LiveStates    `json:"live"`
	Steps            []Step         `json:"steps"`
}

// ConfigStates — конфиг до операции, целевое содержимое и конфиг после неё.
type ConfigStates struct {
	Previous *ConfigState `json:"previous"`
	Target   *ConfigState `json:"target"`
	Current  *ConfigState `json:"current"`
}

// ConfigState — состояние существующего конфига; nil — конфига нет.
type ConfigState struct {
	Path     string `json:"path"`
	Revision *int   `json:"revision"`
	SHA256   string `json:"sha256"`
}

// LiveStates — живое состояние до операции, целевое и после неё.
type LiveStates struct {
	Previous *LiveState `json:"previous"`
	Target   *LiveState `json:"target"`
	Current  *LiveState `json:"current"`
}

// LiveState — наблюдённое живое состояние интерфейса.
type LiveState struct {
	Status     string      `json:"status"`
	PeersTotal *int        `json:"peers_total"`
	Digest     *string     `json:"digest"`
	Peers      []PeerState `json:"peers"`
}

// PeerState — состояние peer'а без секретов: только признак наличия PSK.
type PeerState struct {
	PublicKey  string   `json:"public_key"`
	Present    bool     `json:"present"`
	AllowedIPs []string `json:"allowed_ips"`
	PSK        bool     `json:"psk"`
	Keepalive  *string  `json:"keepalive"`
}

// Step — шаг операции (SPEC 5.6).
type Step struct {
	Time     string      `json:"time"`
	Step     string      `json:"step"`
	Command  *string     `json:"command"`
	ExitCode *int        `json:"exit_code"`
	Error    *string     `json:"error"`
	Peers    []PeerState `json:"peers"`
}

// Store — каталог истории (/var/lib/krot).
type Store struct {
	Dir string
}

// Interface возвращает историю интерфейса.
func (s Store) Interface(name string) *Iface {
	return &Iface{dir: filepath.Join(s.Dir, "interfaces", name)}
}

// Iface — история одного интерфейса: interfaces/<if>/ в каталоге истории.
type Iface struct {
	dir string
}

var revisionName = regexp.MustCompile(`^([0-9]{6,})\.conf$`)

func (h *Iface) journalPath() string   { return filepath.Join(h.dir, "journal.jsonl") }
func (h *Iface) pendingPath() string   { return filepath.Join(h.dir, "pending.json") }
func (h *Iface) revisionsPath() string { return filepath.Join(h.dir, "revisions") }

func (h *Iface) revisionPath(n int) string {
	return filepath.Join(h.revisionsPath(), fmt.Sprintf("%06d.conf", n))
}

// Exists — для интерфейса уже есть каталог истории.
func (h *Iface) Exists() bool {
	st, err := os.Stat(h.dir)
	return err == nil && st.IsDir()
}

// ensure создаёт каталоги истории с режимом 0700 (SPEC 5.6).
func (h *Iface) ensure(dirs ...string) error {
	for _, d := range append([]string{h.dir}, dirs...) {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// Revisions — номера ревизий по возрастанию; нет истории — пустой список.
func (h *Iface) Revisions() ([]int, error) {
	entries, err := os.ReadDir(h.revisionsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []int
	for _, e := range entries {
		m := revisionName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	sort.Ints(out)
	return out, nil
}

// ReadRevision читает содержимое ревизии.
func (h *Iface) ReadRevision(n int) ([]byte, error) {
	return os.ReadFile(h.revisionPath(n)) // #nosec G304 -- path is built from the history dir and a revision number
}

// WriteRevision атомарно записывает ревизию с правами 0600 (SPEC 5.4, 5.6).
func (h *Iface) WriteRevision(n int, data []byte) error {
	if err := h.ensure(h.revisionsPath()); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(h.revisionPath(n), data)
}

// Records читает журнал. Строки, которые не разбираются, — остатки прерванной записи —
// пропускаются (SPEC 5.6). Нет журнала — пустой список.
func (h *Iface) Records() ([]Record, error) {
	data, err := os.ReadFile(h.journalPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, line := range bytes.Split(data, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var r Record
		if err := json.Unmarshal(line, &r); err != nil {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func encode(r Record) ([]byte, error) {
	if r.Steps == nil {
		r.Steps = []Step{}
	}
	return json.Marshal(r)
}

// Append дописывает запись в журнал с fsync; если последняя строка не завершена,
// новая запись начинается с новой строки (SPEC 5.6).
func (h *Iface) Append(r Record) (err error) {
	line, err := encode(r)
	if err != nil {
		return err
	}
	if err := h.ensure(); err != nil {
		return err
	}
	f, err := os.OpenFile(h.journalPath(), os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o600) // #nosec G304 -- path is built from the history dir
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if size := st.Size(); size > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, size-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			line = append([]byte("\n"), line...)
		}
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// Pending читает pending.json; nil — незавершённой операции нет.
func (h *Iface) Pending() (*Record, error) {
	data, err := os.ReadFile(h.pendingPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Record
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", h.pendingPath(), err)
	}
	return &r, nil
}

// SetPending атомарно записывает pending.json.
func (h *Iface) SetPending(r Record) error {
	data, err := encode(r)
	if err != nil {
		return err
	}
	if err := h.ensure(); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(h.pendingPath(), append(data, '\n'))
}

// ClearPending удаляет pending.json; отсутствие файла не ошибка.
func (h *Iface) ClearPending() error {
	if err := os.Remove(h.pendingPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Prune удаляет ревизии с номерами меньше keepFrom и записи журнала раньше since
// (время UTC в формате журнала); журнал перезаписывается атомарно (SPEC 6.19).
func (h *Iface) Prune(keepFrom int, since string) error {
	recs, err := h.Records()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	for _, r := range recs {
		if r.Time < since {
			continue
		}
		line, err := encode(r)
		if err != nil {
			return err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if err := h.ensure(); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(h.journalPath(), buf.Bytes()); err != nil {
		return err
	}
	revs, err := h.Revisions()
	if err != nil {
		return err
	}
	for _, n := range revs {
		if n >= keepFrom {
			continue
		}
		if err := os.Remove(h.revisionPath(n)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
