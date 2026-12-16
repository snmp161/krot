package doccheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	messageWord   = regexp.MustCompile(`[A-Za-z]{2,}`)
	formatPattern = regexp.MustCompile(`%[#0 +\-]*(?:\[([0-9]+)\])?[0-9]*(?:\.[0-9]+)?([a-zA-Z])`)
)

func sourceMessages(root string) ([]string, error) {
	set := map[string]struct{}{}
	literals := map[string]struct{}{}
	excluded := map[string]struct{}{}
	for _, language := range defaultManifest().Languages {
		excluded[filepath.Join(root, language.Messages.Path)] = struct{}{}
		excluded[filepath.Join(root, language.Usage.Path)] = struct{}{}
	}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if _, skip := excluded[path]; skip {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.BasicLit:
				if node.Kind != token.STRING {
					return true
				}
				message, err := strconv.Unquote(node.Value)
				if err == nil {
					literals[message] = struct{}{}
				}
			case *ast.CallExpr:
				argument, localized := localizedArgument(node)
				if !localized || argument >= len(node.Args) {
					return true
				}
				literal, ok := node.Args[argument].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				message, err := strconv.Unquote(literal.Value)
				if err != nil || strings.HasPrefix(message, "{") {
					return true
				}
				if !messageWord.MatchString(formatPattern.ReplaceAllString(message, "")) {
					return true
				}
				set[message] = struct{}{}
			}
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, language := range defaultManifest().Languages {
		catalog, err := readCatalog(root, language.Messages.Path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for message := range catalog {
			if _, ok := literals[message]; ok {
				set[message] = struct{}{}
			}
		}
	}
	messages := make([]string, 0, len(set))
	for message := range set {
		messages = append(messages, message)
	}
	sort.Strings(messages)
	return messages, nil
}

func localizedArgument(call *ast.CallExpr) (int, bool) {
	switch function := call.Fun.(type) {
	case *ast.Ident:
		switch function.Name {
		case "warn":
			return 0, true
		case "rule":
			return 1, true
		}
	case *ast.SelectorExpr:
		switch function.Sel.Name {
		case "printf", "warnf":
			return 0, true
		case "Text", "Sprintf", "Errorf", "NewError":
			if pkg, ok := function.X.(*ast.Ident); ok && pkg.Name == "i18n" {
				return 0, true
			}
		case "New":
			if pkg, ok := function.X.(*ast.Ident); ok && pkg.Name == "errs" {
				return 1, true
			}
		case "Usagef", "Invalidf", "NotFoundf", "Conflictf", "Envf", "Lockf", "Cancelledf":
			if pkg, ok := function.X.(*ast.Ident); ok && pkg.Name == "errs" {
				return 0, true
			}
		}
	}
	return 0, false
}

func messagesFingerprint(root string) (string, error) {
	messages, err := sourceMessages(root)
	if err != nil {
		return "", err
	}
	quoted := make([]string, len(messages))
	for i, message := range messages {
		quoted[i] = strconv.Quote(message)
	}
	return fileSHA([]byte(strings.Join(quoted, "\n"))), nil
}

func usageText(root string) (string, error) {
	return usageTextFromFile(filepath.Join(root, "internal", "cli", "usage.go"), true)
}

func usageTextFromFile(path string, source bool) (string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return "", err
	}
	var text string
	found := 0
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range spec.Names {
			if source && name.Name != "usageText" || !source && !strings.HasPrefix(name.Name, "usageText") || i >= len(spec.Values) {
				continue
			}
			literal, ok := spec.Values[i].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				continue
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				continue
			}
			text = value
			found++
		}
		return true
	})
	if found != 1 {
		return "", fmt.Errorf("%s: found %d usage text constants, want 1", path, found)
	}
	return text, nil
}

func readCatalog(root, name string) (map[string]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, name), nil, 0)
	if err != nil {
		return nil, err
	}
	catalog := map[string]string{}
	var failures []error
	ast.Inspect(file, func(node ast.Node) bool {
		entry, ok := node.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := entry.Key.(*ast.BasicLit)
		if !ok || key.Kind != token.STRING {
			return true
		}
		value, ok := entry.Value.(*ast.BasicLit)
		if !ok || value.Kind != token.STRING {
			return true
		}
		keyText, err := strconv.Unquote(key.Value)
		if err != nil {
			return true
		}
		valueText, err := strconv.Unquote(value.Value)
		if err != nil {
			return true
		}
		if _, exists := catalog[keyText]; exists {
			failures = append(failures, fmt.Errorf("%s: duplicate message %q", name, keyText))
		}
		catalog[keyText] = valueText
		return true
	})
	return catalog, errorsJoin(failures)
}

func checkCatalog(root, name string, expected []string) error {
	catalog, err := readCatalog(root, name)
	if err != nil {
		return err
	}
	var failures []error
	expectedSet := make(map[string]struct{}, len(expected))
	for _, message := range expected {
		expectedSet[message] = struct{}{}
		translated, ok := catalog[message]
		if !ok {
			failures = append(failures, fmt.Errorf("%s: message %q is missing", name, message))
			continue
		}
		if got, want := formatVerbs(translated), formatVerbs(message); !equalCounts(got, want) {
			failures = append(failures, fmt.Errorf("%s: message %q format verbs differ", name, message))
		}
	}
	for message := range catalog {
		if _, ok := expectedSet[message]; !ok {
			failures = append(failures, fmt.Errorf("%s: unexpected message %q", name, message))
		}
	}
	return errorsJoin(failures)
}

func formatVerbs(text string) map[string]int {
	matches := formatPattern.FindAllStringSubmatch(text, -1)
	counts := map[string]int{}
	position := 1
	for _, match := range matches {
		if match[1] != "" {
			if parsed, err := strconv.Atoi(match[1]); err == nil {
				position = parsed
			}
		}
		counts[fmt.Sprintf("%d:%s", position, match[2])]++
		position++
	}
	return counts
}

func equalCounts(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for key, count := range a {
		if b[key] != count {
			return false
		}
	}
	return true
}
