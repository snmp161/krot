package doccheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	manifestVersion = 1
	manifestFile    = ".github/translations.json"
)

type manifest struct {
	Version   int        `json:"version"`
	Languages []language `json:"languages"`
}

type language struct {
	Language string    `json:"language"`
	Readme   component `json:"readme"`
	Messages component `json:"messages"`
	Usage    component `json:"usage"`
	Man      component `json:"man"`
}

type component struct {
	Path         string `json:"path"`
	SourceSHA256 string `json:"source_sha256"`
}

type sources struct {
	messages   []string
	messageSHA string
	usage      string
	usageSHA   string
	readme     string
	readmeSHA  string
	man        string
	manSHA     string
}

func defaultManifest() manifest {
	return manifest{Version: manifestVersion, Languages: []language{
		{Language: "ru_RU", Readme: component{Path: "README.ru.md"}, Messages: component{Path: "internal/i18n/russian.go"}, Usage: component{Path: "internal/cli/usage_ru.go"}, Man: component{Path: "packaging/krot.ru.1"}},
		{Language: "zh_Hans", Readme: component{Path: "README.zh.md"}, Messages: component{Path: "internal/i18n/chinese_simplified.go"}, Usage: component{Path: "internal/cli/usage_zh.go"}, Man: component{Path: "packaging/krot.zh.1"}},
		{Language: "zh_Hant", Readme: component{Path: "README.zh-Hant.md"}, Messages: component{Path: "internal/i18n/chinese_traditional.go"}, Usage: component{Path: "internal/cli/usage_zh_hant.go"}, Man: component{Path: "packaging/krot.zh-Hant.1"}},
		{Language: "es_MX", Readme: component{Path: "README.es.md"}, Messages: component{Path: "internal/i18n/spanish.go"}, Usage: component{Path: "internal/cli/usage_es.go"}, Man: component{Path: "packaging/krot.es.1"}},
		{Language: "pt_BR", Readme: component{Path: "README.pt.md"}, Messages: component{Path: "internal/i18n/portuguese.go"}, Usage: component{Path: "internal/cli/usage_pt.go"}, Man: component{Path: "packaging/krot.pt.1"}},
		{Language: "ko_KR", Readme: component{Path: "README.ko.md"}, Messages: component{Path: "internal/i18n/korean.go"}, Usage: component{Path: "internal/cli/usage_ko.go"}, Man: component{Path: "packaging/krot.ko.1"}},
		{Language: "ja_JP", Readme: component{Path: "README.ja.md"}, Messages: component{Path: "internal/i18n/japanese.go"}, Usage: component{Path: "internal/cli/usage_ja.go"}, Man: component{Path: "packaging/krot.ja.1"}},
		{Language: "ar", Readme: component{Path: "README.ar.md"}, Messages: component{Path: "internal/i18n/arabic.go"}, Usage: component{Path: "internal/cli/usage_ar.go"}, Man: component{Path: "packaging/krot.ar.1"}},
		{Language: "fr_FR", Readme: component{Path: "README.fr.md"}, Messages: component{Path: "internal/i18n/french.go"}, Usage: component{Path: "internal/cli/usage_fr.go"}, Man: component{Path: "packaging/krot.fr.1"}},
		{Language: "de_DE", Readme: component{Path: "README.de.md"}, Messages: component{Path: "internal/i18n/german.go"}, Usage: component{Path: "internal/cli/usage_de.go"}, Man: component{Path: "packaging/krot.de.1"}},
	}}
}

func readManifest(root string) (manifest, error) {
	repository, err := os.OpenRoot(root)
	if err != nil {
		return manifest{}, err
	}
	defer repository.Close()
	data, err := repository.ReadFile(manifestFile)
	if err != nil {
		return manifest{}, err
	}
	var m manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return manifest{}, fmt.Errorf("parse translations.json: %w", err)
	}
	if decoder.More() {
		return manifest{}, errors.New("parse translations.json: trailing JSON value")
	}
	return m, nil
}

func (m manifest) validate() error {
	expected := defaultManifest()
	if m.Version != manifestVersion {
		return fmt.Errorf("translations.json version = %d, want %d", m.Version, manifestVersion)
	}
	if len(m.Languages) != len(expected.Languages) {
		return fmt.Errorf("translations.json has %d languages, want %d", len(m.Languages), len(expected.Languages))
	}
	for i, want := range expected.Languages {
		got := m.Languages[i]
		if got.Language != want.Language {
			return fmt.Errorf("translations.json language %d = %q, want %q", i, got.Language, want.Language)
		}
		for name, pair := range map[string][2]string{
			"readme": {got.Readme.Path, want.Readme.Path}, "messages": {got.Messages.Path, want.Messages.Path},
			"usage": {got.Usage.Path, want.Usage.Path}, "man": {got.Man.Path, want.Man.Path},
		} {
			if pair[0] != pair[1] {
				return fmt.Errorf("%s %s path = %q, want %q", got.Language, name, pair[0], pair[1])
			}
		}
	}
	return nil
}

// Update recomputes all source hashes after translations have been reviewed.
func Update(root string) error {
	repository, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer repository.Close()
	m := defaultManifest()
	if _, err := repository.Stat(manifestFile); err == nil {
		m, err = readManifest(root)
		if err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := m.validate(); err != nil {
		return err
	}
	src, err := loadSources(root)
	if err != nil {
		return err
	}
	for i := range m.Languages {
		m.Languages[i].Readme.SourceSHA256 = src.readmeSHA
		m.Languages[i].Messages.SourceSHA256 = src.messageSHA
		m.Languages[i].Usage.SourceSHA256 = src.usageSHA
		m.Languages[i].Man.SourceSHA256 = src.manSHA
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := repository.MkdirAll(".github", 0o750); err != nil {
		return err
	}
	return repository.WriteFile(manifestFile, data, 0o600)
}

// Check verifies source hashes and structural invariants of every translation.
func Check(root string) error {
	repository, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer repository.Close()
	m, err := readManifest(root)
	if err != nil {
		return err
	}
	if err := m.validate(); err != nil {
		return err
	}
	src, err := loadSources(root)
	if err != nil {
		return err
	}
	var failures []error
	for _, language := range m.Languages {
		for name, pair := range map[string][2]string{
			"readme": {language.Readme.SourceSHA256, src.readmeSHA}, "messages": {language.Messages.SourceSHA256, src.messageSHA},
			"usage": {language.Usage.SourceSHA256, src.usageSHA}, "man": {language.Man.SourceSHA256, src.manSHA},
		} {
			if pair[0] != pair[1] {
				failures = append(failures, fmt.Errorf("%s: %s source hash is stale", language.Language, name))
			}
		}
		translatedReadme, err := repository.ReadFile(language.Readme.Path)
		if err != nil {
			failures = append(failures, err)
		} else if err := checkMarkdown(src.readme, string(translatedReadme)); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", language.Readme.Path, err))
		}
		if err := checkCatalog(root, language.Messages.Path, src.messages); err != nil {
			failures = append(failures, fmt.Errorf("messages %s: %w", language.Language, err))
		}
		translatedUsage, err := usageTextFromFile(filepath.Join(root, language.Usage.Path), false)
		if err != nil {
			failures = append(failures, fmt.Errorf("usage %s: %w", language.Language, err))
		} else {
			if got, want := usageTokens(translatedUsage), usageTokens(src.usage); got != want {
				failures = append(failures, fmt.Errorf("usage %s: CLI tokens differ", language.Language))
			}
			if got, want := exitCodes(translatedUsage), exitCodes(src.usage); got != want {
				failures = append(failures, fmt.Errorf("usage %s: exit codes differ", language.Language))
			}
		}
		translatedMan, err := repository.ReadFile(language.Man.Path)
		if err != nil {
			failures = append(failures, err)
		} else if err := checkMan(src.man, string(translatedMan)); err != nil {
			failures = append(failures, fmt.Errorf("man %s: %w", language.Man.Path, err))
		}
	}
	return errors.Join(failures...)
}

func loadSources(root string) (sources, error) {
	repository, err := os.OpenRoot(root)
	if err != nil {
		return sources{}, err
	}
	defer repository.Close()
	var src sources
	readme, err := repository.ReadFile("README.md")
	if err != nil {
		return src, err
	}
	src.readme = string(readme)
	src.readmeSHA = fileSHA(readme)
	man, err := repository.ReadFile(filepath.Join("packaging", "krot.1"))
	if err != nil {
		return src, err
	}
	src.man = string(man)
	src.manSHA = fileSHA(man)
	src.messages, err = sourceMessages(root)
	if err != nil {
		return src, err
	}
	src.messageSHA, err = messagesFingerprint(root)
	if err != nil {
		return src, err
	}
	src.usage, err = usageText(root)
	if err != nil {
		return src, err
	}
	src.usageSHA = fileSHA([]byte(src.usage))
	return src, nil
}

func fileSHA(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
