package awg

import (
	"strings"
	"testing"
)

// SPEC 7, 8.2 T67: вспомогательные проверки диапазонов и версий.
func TestSmallHelpers(t *testing.T) {
	if !containsU64([]uint64{1, 2, 3}, 2) || containsU64([]uint64{1, 2, 3}, 4) {
		t.Fatal("containsU64 returned an incorrect result")
	}
	for _, tt := range []struct {
		n    int
		want string
	}{{3, "3.x"}, {2, "2.0"}, {1, "1.0"}} {
		if got := genlGeneration(tt.n); got != tt.want {
			t.Errorf("genlGeneration(%d) = %q; want %q", tt.n, got, tt.want)
		}
	}
}

// SPEC 3.1, 8.2 T67: переполнение числовых полей версий возвращает ошибку.
func TestVersionNumericErrors(t *testing.T) {
	if _, err := ParseVersion("999999999999999999999999.1.0"); err == nil {
		t.Fatal("ParseVersion accepted an overflowing major version")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("mustParseVersion did not panic on invalid input")
		}
	}()
	mustParseVersion("invalid")
}

func TestParseGenlOutputOverflow(t *testing.T) {
	if _, err := ParseGenlOutput("Version: 0x100000000"); err == nil {
		t.Fatal("ParseGenlOutput accepted a value above uint32")
	}
}

// SPEC 7.6, 8.2 T67: все проверки структуры CPS-пакета возвращают ошибки.
func TestCpsTemplateValidationErrors(t *testing.T) {
	for _, tt := range []struct {
		name string
		p    packet
		want string
	}{
		{"overlap", packet{buf: []byte{1, 2, 3}, dyn: []dynField{{kind: tagRand, off: 0, length: 2}, {kind: tagRand, off: 1, length: 1}}}, "overlap"},
		{"beyond", packet{buf: []byte{1}, dyn: []dynField{{kind: tagRand, off: 1, length: 1}}}, "beyond packet"},
		{"zero length", packet{buf: []byte{1}, dyn: []dynField{{kind: tagRand, off: 0, length: 0}}}, "out of range"},
		{"too long", packet{buf: make([]byte, maxCPSLen+1), dyn: []dynField{{kind: tagRand, off: 0, length: maxCPSLen + 1}}}, "out of range"},
		{"not letters", packet{buf: []byte{'1'}, dyn: []dynField{{kind: tagChars, off: 0, length: 1}}}, "not letters"},
		{"not digits", packet{buf: []byte{'a'}, dyn: []dynField{{kind: tagDigits, off: 0, length: 1}}}, "not digits"},
		{"empty", packet{}, "empty packet"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := cpsTemplate(tt.p); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v; want substring %q", err, tt.want)
			}
		})
	}
}

// SPEC 3.1, 8.2 T67: нечитаемые версии модулей и userspace дают предупреждения.
func TestCheckInstalledVersionWarnings(t *testing.T) {
	validTools := "amneziawg-tools v3.1.20260812 - https://amnezia.org\n"
	t.Run("module not required", func(t *testing.T) {
		req := reqAWG3
		req.Module = Version{}
		warnings, err := CheckInstalled(req, Installed{Tools: validTools, ModuleLoaded: true})
		if err != nil || len(warnings) == 0 {
			t.Fatalf("warnings = %v; err = %v", warnings, err)
		}
	})
	t.Run("module version", func(t *testing.T) {
		req := reqAWG3
		warnings, err := CheckInstalled(req, Installed{Tools: validTools, ModulePresent: true, Module: "invalid"})
		if err != nil || len(warnings) == 0 {
			t.Fatalf("warnings = %v; err = %v", warnings, err)
		}
	})
	t.Run("genl version", func(t *testing.T) {
		req := reqAWG3
		warnings, err := CheckInstalled(req, Installed{Tools: validTools, ModuleLoaded: true, Genl: "invalid", Module: "invalid"})
		if err != nil || len(warnings) < 2 {
			t.Fatalf("warnings = %v; err = %v", warnings, err)
		}
	})
	t.Run("go version", func(t *testing.T) {
		req := reqAWG3
		warnings, err := CheckInstalled(req, Installed{Tools: validTools, GoPresent: true, Go: "invalid"})
		if err != nil || len(warnings) == 0 {
			t.Fatalf("warnings = %v; err = %v", warnings, err)
		}
	})
}
