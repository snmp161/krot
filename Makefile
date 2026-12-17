VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
SOURCE_DATE_EPOCH ?= $(shell git show -s --format=%ct HEAD 2>/dev/null || echo 0)
DATE    ?= $(shell date -u -d "@$(SOURCE_DATE_EPOCH)" +%Y-%m-%dT%H:%M:%SZ)
export SOURCE_DATE_EPOCH
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

GO_VERSION := $(shell awk '$$1 == "go" { print $$2 }' go.mod)
export GOTOOLCHAIN := go$(GO_VERSION)
GOFMT := $(shell GOTOOLCHAIN=$(GOTOOLCHAIN) go env GOROOT)/bin/gofmt
# koalaman/shellcheck v0.11.0.
SHELLCHECK_IMAGE ?= koalaman/shellcheck@sha256:61862eba1fcf09a484ebcc6feea46f1782532571a34ed51fedf90dd25f925a8d
MUTATION_DIFF_BASE ?= origin/main
MUTATION_WORKERS ?= 4
MUTATION_PATHS ?= ./...

.PHONY: all build build-arm64 fmt-check vet mod-check test docs-check docs-hashes fuzz-smoke vulncheck gosec staticcheck analysis mutation-diff mutation-all shellcheck actionlint changelog changelog-check repro-check check integration package-preflight repository-preflight

all: check build

build:
	CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)" -o bin/krot ./cmd/krot

build-arm64:
	CGO_ENABLED=0 GOARCH=arm64 go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)" -o bin/krot-arm64 ./cmd/krot

fmt-check:
	@out="$$($(GOFMT) -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...
	go vet -tags integration ./...

mod-check:
	go mod tidy -diff
	go mod verify

# -race требует cgo, поэтому CGO_ENABLED здесь не отключается.
test:
	go test -race -count=1 -shuffle=on -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out
	@total="$$(go tool cover -func=coverage.out | awk '/^total:/ {gsub(/%/, "", $$3); print $$3}')"; \
		echo "total coverage: $${total}%"; \
		awk -v t="$$total" 'BEGIN { exit !(t >= 90.0) }'

docs-check:
	go run ./cmd/doccheck

docs-hashes:
	go run ./cmd/doccheck -update

fuzz-smoke:
	./scripts/fuzz-smoke.sh

vulncheck:
	go install golang.org/x/vuln/cmd/govulncheck@v1.9.0
	"$$(go env GOPATH)/bin/govulncheck" ./...

gosec:
	go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0
	"$$(go env GOPATH)/bin/gosec" ./...

staticcheck:
	go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
	"$$(go env GOPATH)/bin/staticcheck" ./...

analysis:
	go install github.com/uudashr/gocognit/cmd/gocognit@v1.3.0
	go install github.com/fzipp/gocyclo/cmd/gocyclo@7b6c7c5e29f1e2abfde310b3210309272745fc45
	go install github.com/mibk/dupl@v1.1.0
	@mkdir -p .analysis
	go test -count=1 -coverprofile=coverage.out ./...
	"$$(go env GOPATH)/bin/gocognit" -test=false -top 15 -avg .
	"$$(go env GOPATH)/bin/gocyclo" -top 15 -avg -ignore '_test\.go$$|testdata' .
	go list -f '{{range .GoFiles}}{{$$.Dir}}/{{.}}{{"\n"}}{{end}}' ./cmd/... ./internal/... | \
		awk '!/\/internal\/i18n\/(arabic|chinese_simplified|chinese_traditional|english|french|german|japanese|korean|portuguese|russian|spanish)\.go$$/' | \
		"$$(go env GOPATH)/bin/dupl" -files -t 100
	@go tool cover -func=coverage.out | awk '\
		$$3 ~ /^[0-9]+(\.[0-9]+)?%$$/ { \
			coverage=$$3; gsub(/%/, "", coverage); \
			if (coverage+0 < 90.0) { print; below++ } \
		} \
		END { printf "functions below 90%% coverage: %d\n", below+0 }'

mutation-diff:
	go install github.com/go-gremlins/gremlins/cmd/gremlins@v0.9.1
	@mkdir -p .analysis
	"$$(go env GOPATH)/bin/gremlins" unleash $(MUTATION_PATHS) \
		--diff "$(MUTATION_DIFF_BASE)" \
		--workers "$(MUTATION_WORKERS)" \
		--output-statuses lctvef \
		--output .analysis/mutation-diff.json

mutation-all:
	go install github.com/go-gremlins/gremlins/cmd/gremlins@v0.9.1
	@mkdir -p .analysis
	"$$(go env GOPATH)/bin/gremlins" unleash $(MUTATION_PATHS) \
		--test-selection \
		--workers "$(MUTATION_WORKERS)" \
		--output-statuses lctvef \
		--output .analysis/mutation-all.json

shellcheck:
	docker run --rm -v "$(CURDIR):/repo:ro" -w /repo "$(SHELLCHECK_IMAGE)" scripts/*.sh

actionlint:
	go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
	"$$(go env GOPATH)/bin/actionlint" .github/workflows/*.yml

changelog:
	go install github.com/goreleaser/chglog/cmd/chglog@v0.7.6
	./scripts/release-notes.sh

changelog-check:
	go install github.com/goreleaser/chglog/cmd/chglog@v0.7.6
	./scripts/release-notes.sh --check

repro-check:
	go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.48.0
	./scripts/reproducible-check.sh

check: fmt-check vet mod-check test docs-check vulncheck fuzz-smoke gosec staticcheck shellcheck actionlint changelog-check repro-check

integration:
	./scripts/integration-docker.sh

package-preflight:
	go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.48.0
	./scripts/package-preflight.sh
	./scripts/repository-preflight.sh

repository-preflight:
	go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.48.0
	./scripts/repository-preflight.sh
