package project

import (
	"strings"
	"testing"
)

// SPEC 9.6 T70: дополнительные анализаторы закреплены и доступны локально.
func TestAnalysisMakeTargetsT70(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	for _, want := range []string{
		"analysis:", "mutation-diff:", "mutation-all:",
		"github.com/go-gremlins/gremlins/cmd/gremlins@v0.9.1",
		"github.com/uudashr/gocognit/cmd/gocognit@v1.3.0",
		"github.com/fzipp/gocyclo/cmd/gocyclo@7b6c7c5e29f1e2abfde310b3210309272745fc45",
		"github.com/mibk/dupl@v1.1.0",
		"--diff \"$(MUTATION_DIFF_BASE)\"",
		"--test-selection",
		"go tool cover -func=coverage.out",
	} {
		if !strings.Contains(makefile, want) {
			t.Errorf("Makefile misses analysis requirement %q", want)
		}
	}
	if strings.Contains(makefile, "@latest") {
		t.Error("Makefile contains an unpinned analysis tool")
	}
	if strings.Contains(makefile, "--fail-on") {
		t.Error("mutation findings must not fail a completed report-only analysis")
	}
}

// SPEC 9.6 T70: diff не строит дорогостоящую test map при небольшом числе
// изменений, а полный отчёт выводит только результаты, требующие разбора.
func TestMutationDiffSkipsTestMapT70(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	parts := strings.SplitN(makefile, "mutation-diff:", 2)
	if len(parts) != 2 {
		t.Fatal("Makefile misses mutation-diff target")
	}
	diffRecipe := strings.SplitN(parts[1], "mutation-all:", 2)[0]
	if strings.Contains(diffRecipe, "--test-selection") {
		t.Error("mutation-diff builds a full test map instead of testing only changed mutants")
	}
	if got := strings.Count(makefile, "--output-statuses lctvef"); got != 2 {
		t.Errorf("mutation targets filter output %d times, want 2", got)
	}
}

// SPEC 9.6 T70: report-only workflow запускается вручную и по расписанию,
// сохраняет отчёты и не становится обязательной проверкой PR.
func TestAnalysisWorkflowT70(t *testing.T) {
	workflow := readRepoFile(t, ".github/workflows/analysis.yml")
	for _, want := range []string{
		"workflow_dispatch:", "schedule:", "mutation_scope",
		"make analysis", "make mutation-diff", "make mutation-all",
		"fetch-depth: 0", "timeout-minutes:", ".analysis/",
		"$RUNNER_TEMP/mutation-diff.txt", "$RUNNER_TEMP/mutation-all.txt",
		"actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("analysis.yml misses %q", want)
		}
	}
	for _, forbidden := range []string{"pull_request:", "@latest", "continue-on-error: true", "| tee .analysis/mutation-"} {
		if strings.Contains(workflow, forbidden) {
			t.Errorf("analysis.yml contains forbidden report-only setting %q", forbidden)
		}
	}
}

// SPEC 9.6 T70: анализаторы остаются внешними dev-only инструментами;
// лицензии учитываются справочно и не блокируют сборку.
func TestAnalysisExternalOnlyT70(t *testing.T) {
	tools := []string{"gremlins", "gocognit", "gocyclo", "dupl"}
	for _, name := range []string{"go.mod", "scripts/build-release.sh", "packaging/nfpm.yaml"} {
		text := readRepoFile(t, name)
		for _, tool := range tools {
			if strings.Contains(text, tool) {
				t.Errorf("%s includes external analyzer %q", name, tool)
			}
		}
	}
	spec := strings.Join(strings.Fields(readRepoFile(t, "docs/SPEC.md")), " ")
	for _, want := range []string{
		"только для анализа кода",
		"не включаются в репозиторий",
		"не включаются в пакеты krot",
		"третичный",
		"не блокирует",
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("SPEC misses external analysis policy %q", want)
		}
	}
}

// SPEC 9.6 T70: maintainer имеет команды и правила разбора результатов.
func TestAnalysisDocumentationT70(t *testing.T) {
	guide := readRepoFile(t, "CONTRIBUTING.md")
	for _, want := range []string{
		"make analysis", "make mutation-diff", "make mutation-all",
		"KILLED", "LIVED", "equivalent mutant", "external development-only tools",
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("CONTRIBUTING.md misses analysis documentation %q", want)
		}
	}
	if ignored := readRepoFile(t, ".gitignore"); !strings.Contains(ignored, "/.analysis/") {
		t.Error(".gitignore does not exclude generated analysis reports")
	}
}

// SPEC 10 T70: завершённая задача перенесена из backlog в историю.
func TestAnalysisTaskRecordedT70(t *testing.T) {
	if backlog := readRepoFile(t, "docs/BACKLOG.md"); strings.Contains(backlog, "**Дополнительные инструменты анализа кода.**") {
		t.Error("completed T70 remains in BACKLOG")
	}
	spec := readRepoFile(t, "docs/SPEC.md")
	if !strings.Contains(spec, "| T70 |") || !strings.Contains(spec, "(9.6)") {
		t.Error("SPEC section 10 does not record T70 and section 9.6")
	}
}
