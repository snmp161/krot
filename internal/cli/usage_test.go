package cli

import (
	"testing"

	"github.com/snmp161/krot/internal/i18n"
)

// SPEC 4.7, 8.2 T67: Usage выбирает перевод и английский fallback.
func TestUsageLanguageSelection(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.SetLanguage(previous) })

	i18n.SetLanguage(i18n.Russian)
	if got := Usage(); got != usageTextRussian {
		t.Fatal("Russian usage text was not selected")
	}

	i18n.SetLanguage(i18n.Language("unsupported"))
	if got := Usage(); got != usageText {
		t.Fatal("unknown language did not fall back to English usage text")
	}
}
