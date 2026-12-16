package doccheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SPEC 4.7 T71: fingerprint исходных сообщений детерминирован и не зависит от
// расположения вызова, а нестабильные JSON-значения и тесты исключаются.
func TestSourceMessages(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "internal/app/messages.go", `package app
import "github.com/snmp161/krot/internal/i18n"
import "github.com/snmp161/krot/internal/errs"
var _ = i18n.Text("hello")
var _ = i18n.Text("hello")
var _ = i18n.Text("{\"stable\":true}")
var _ = errs.Invalidf("bad %s", "input")
`)
	writeFixtureFile(t, root, "internal/app/messages_test.go", `package app
import "github.com/snmp161/krot/internal/i18n"
var _ = i18n.Text("test only")
`)
	messages, err := sourceMessages(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(messages, "|"), "bad %s|hello"; got != want {
		t.Fatalf("messages = %q, want %q", got, want)
	}
	first, err := messagesFingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := messagesFingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("message fingerprint is not deterministic")
	}
	writeFixtureFile(t, root, "internal/app/messages.go", `package app
import "github.com/snmp161/krot/internal/i18n"
var _ = i18n.Text("hello2")
`)
	changed, err := messagesFingerprint(root)
	if err != nil {
		t.Fatal(err)
	}
	if first == changed {
		t.Fatal("message fingerprint did not change")
	}
}

// SPEC 4.7 T71: косвенно переданные английские сообщения и format-only строки
// входят в канонический набор, а не считаются лишними переводами.
func TestSourceMessagesIncludesIndirectAndFormatOnly(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "internal/awg/versions.go", `package awg
type Requirement struct{ Label string }
var req = Requirement{Label: "dynamic label"}
`)
	writeFixtureFile(t, root, "internal/awg/validate.go", `package awg
func validate() error { return rule("V-05", "%s: %v", "key", nil) }
`)
	writeFixtureFile(t, root, "internal/i18n/russian.go", `package i18n
var russianMessages = map[string]string{
 "dynamic label": "динамическая метка",
 "%s: %v": "%s：%v",
}
`)
	messages, err := sourceMessages(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(messages, "|"), "%s: %v|dynamic label"; got != want {
		t.Fatalf("messages = %q, want %q", got, want)
	}
}

// SPEC 4.7 T71: справка извлекается из usageText и сохраняет CLI и коды выхода.
func TestUsageStructure(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "internal/cli/usage.go", "package cli\nconst usageText = `Usage:\n  --list list\n  --json json\nExit codes:\n  0 success\n  10 canceled\n`\n")
	text, err := usageText(root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "--list") {
		t.Fatalf("usageText = %q", text)
	}
	if got, want := usageTokens(text), usageTokens("Usage:\n --list list\n --json json\n"); got != want {
		t.Fatalf("tokens = %q, want %q", got, want)
	}
	if got, want := exitCodes(text), "0,10"; got != want {
		t.Fatalf("exit codes = %q, want %q", got, want)
	}
}

// SPEC 4.7 T71: каталоги проверяют отсутствующие, лишние и несовместимые форматы.
func TestCatalogStructure(t *testing.T) {
	root := t.TempDir()
	path := "internal/i18n/russian.go"
	writeFixtureFile(t, root, path, `package i18n
var russianMessages = map[string]string{
 "hello": "привет",
 "bad %s": "плохой %[1]s",
}
`)
	if err := checkCatalog(root, path, []string{"bad %s", "hello"}); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, root, path, `package i18n
var russianMessages = map[string]string{
 "hello": "привет",
 "extra": "лишнее",
 "bad %s": "плохой %d",
}
`)
	err := checkCatalog(root, path, []string{"bad %s", "hello"})
	for _, want := range []string{"bad %s", "extra", "format"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %v, want %q", err, want)
		}
	}
}

// SPEC 4.7 T71: Markdown сохраняет структуру и техническое содержимое.
func TestMarkdownStructure(t *testing.T) {
	english := "# krot\n\n## Exit codes\n\n| Code | Meaning |\n|---|---|\n| 0 | success |\n\n`--list` and [site](https://example.com)\n\n```sh\nkrot --list # list tunnels\n```\n"
	translated := "# krot\n\n## Codes\n\n| Код | Значение |\n|---|---|\n| 0 | успех |\n\n`--list` and [сайт](https://example.com)\n\n```sh\nkrot --list # показать туннели\n```\n"
	if err := checkMarkdown(english, translated); err != nil {
		t.Fatal(err)
	}
	for name, changed := range map[string]string{
		"heading": strings.Replace(translated, "## Codes", "### Codes", 1),
		"flag":    strings.Replace(translated, "krot --list", "krot --create", 1),
		"table":   strings.Replace(translated, "| 0 | успех |", "| 0 | успех | дополнительно |", 1),
		"link":    strings.Replace(translated, "https://example.com", "https://example.org", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkMarkdown(english, changed); err == nil {
				t.Fatal("expected structural mismatch")
			}
		})
	}
}

// SPEC 4.7 T71: порядок и повторение inline code зависят от языка, но набор
// технических токенов и непереводимые placeholders сохраняются.
func TestMarkdownInlineCodeSet(t *testing.T) {
	source := "`--mimic <profile>` and `I1`\n"
	reordered := "`I1` and `--mimic <profile>`; `I1` again\n"
	if err := checkMarkdown(source, reordered); err != nil {
		t.Fatal(err)
	}
	for _, changed := range []string{
		"`I1` and `--mimic <профиль>`\n",
		"`I1` and `--mimic <profile>`; `unexpected`\n",
	} {
		if err := checkMarkdown(source, changed); err == nil {
			t.Fatalf("expected inline code mismatch for %q", changed)
		}
	}
}

// SPEC 4.7 T71: roff-разметка и CLI-параметры сохраняются во всех man-страницах.
func TestManStructure(t *testing.T) {
	english := ".TH KROT 1\n.SH ACTIONS\n.TP\n.B \\-\\-list\nList tunnels\n.SH EXIT\n.TP\n.B 0\nSuccess\n"
	translated := ".TH KROT 1\n.SH ДЕЙСТВИЯ\n.TP\n.B \\-\\-list\nПоказать туннели\n.SH ВЫХОД\n.TP\n.B 0\nУспех\n"
	if err := checkMan(english, translated); err != nil {
		t.Fatal(err)
	}
	for name, changed := range map[string]string{
		"section": strings.Replace(translated, ".SH ДЕЙСТВИЯ", ".SH ДЕЙСТВИЯ\n.TP", 1),
		"flag":    strings.Replace(translated, "\\-\\-list", "\\-\\-create", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkMan(english, changed); err == nil {
				t.Fatal("expected man structure mismatch")
			}
		})
	}
}

// SPEC 4.7 T71: manifest записывает четыре источника и обнаруживает stale-хеши.
func TestManifestLifecycle(t *testing.T) {
	root := newTranslationFixture(t)
	if err := Update(root); err != nil {
		t.Fatal(err)
	}
	if err := Check(root); err != nil {
		t.Fatal(err)
	}
	manifest, err := readManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Languages) != 10 {
		t.Fatalf("languages = %d, want 10", len(manifest.Languages))
	}
	for _, component := range []string{"readme", "messages", "usage", "man"} {
		t.Run(component, func(t *testing.T) {
			root := newTranslationFixture(t)
			if err := Update(root); err != nil {
				t.Fatal(err)
			}
			switch component {
			case "readme":
				writeFixtureFile(t, root, "README.md", "# krot\n\nNew English text.\n")
			case "messages":
				writeFixtureFile(t, root, "internal/app/messages.go", "package app\nimport \"github.com/snmp161/krot/internal/i18n\"\nvar _ = i18n.Text(\"hello2\")\n")
			case "usage":
				writeFixtureFile(t, root, "internal/cli/usage.go", "package cli\nconst usageText = \"Usage:\\n  --list list\\n  --json json\\nExit codes:\\n  0 success\\n\"\n")
			case "man":
				writeFixtureFile(t, root, "packaging/krot.1", ".TH KROT 1\n.SH ACTIONS\n.TP\n.B \\-\\-list\nList tunnels\n.TP\n.B \\-\\-json\nJSON\n")
			}
			err := Check(root)
			if err == nil || !strings.Contains(err.Error(), component) {
				t.Fatalf("error = %v, want stale %s", err, component)
			}
		})
	}
}

// SPEC 4.7 T71: структурная ошибка обнаруживается даже при актуальном хеше.
func TestStructuralDriftAfterHashUpdate(t *testing.T) {
	root := newTranslationFixture(t)
	if err := Update(root); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, root, "README.ru.md", "# krot\n\n```sh\nkrot --create\n```\n")
	if err := Check(root); err == nil || !strings.Contains(err.Error(), "README.ru.md") {
		t.Fatalf("error = %v, want README.ru.md structural drift", err)
	}
}

func newTranslationFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixtureFile(t, root, "README.md", "# krot\n\n```sh\nkrot --list # list\n```\n")
	writeFixtureFile(t, root, "internal/app/messages.go", "package app\nimport \"github.com/snmp161/krot/internal/i18n\"\nvar _ = i18n.Text(\"hello\")\n")
	writeFixtureFile(t, root, "internal/cli/usage.go", "package cli\nconst usageText = \"Usage:\\n  --list list\\nExit codes:\\n  0 success\\n\"\n")
	writeFixtureFile(t, root, "packaging/krot.1", ".TH KROT 1\n.SH ACTIONS\n.TP\n.B \\-\\-list\nList tunnels\n")
	for _, language := range defaultManifest().Languages {
		writeFixtureFile(t, root, language.Readme.Path, "# krot\n\n```sh\nkrot --list # translated\n```\n")
		writeFixtureFile(t, root, language.Messages.Path, "package i18n\nvar messages = map[string]string{\"hello\": \"translated\"}\n")
		writeFixtureFile(t, root, language.Usage.Path, "package cli\nconst usageTextLocalized = \"Usage:\\n  --list translated\\nExit codes:\\n  0 translated\\n\"\n")
		writeFixtureFile(t, root, language.Man.Path, ".TH KROT 1\n.SH ACTIONS\n.TP\n.B \\-\\-list\nTranslated\n")
	}
	return root
}

func writeFixtureFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
