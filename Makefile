BINARY     := tcpview
VERSION    := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS    := -s -w -X main.version=$(VERSION)
FUZZTIME   := 10s
# Pinned exact; run through `go run`, so they never enter go.mod. Bump deliberately.
GOVULNCHECK_VERSION := v1.9.0
GITLEAKS_VERSION    := v8.30.1

.PHONY: all
all: build ## Build the tcpview binary (default target)

.PHONY: build
build: ## Build the tcpview binary
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

.PHONY: run
run: build ## Build and run tcpview (needs CAP_NET_RAW - see setcap/run-sudo)
	./$(BINARY)

.PHONY: run-sudo
run-sudo: build ## Build and run tcpview via sudo (no setcap needed)
	sudo ./$(BINARY)

.PHONY: setcap
setcap: build ## Grant the built binary CAP_NET_RAW/CAP_NET_ADMIN so it can run without sudo
	sudo setcap cap_net_raw,cap_net_admin=eip ./$(BINARY)

.PHONY: install
install: ## go install tcpview into GOPATH/bin
	go install -trimpath -ldflags "$(LDFLAGS)" .

.PHONY: test
test: ## Run the test suite
	go test ./...

.PHONY: test-race
test-race: ## Run the test suite with the race detector
	go test ./... -race

.PHONY: cover
cover: ## Run tests with coverage and print the per-function + aggregate summary
	go test ./... -race -covermode=atomic -coverprofile=coverage.out
	go tool cover -func=coverage.out

.PHONY: cover-html
cover-html: cover ## Generate and open an HTML coverage report
	go tool cover -html=coverage.out -o coverage.html
	@echo "coverage.html written"

.PHONY: cover-check
cover-check: cover ## Run cover, then fail if aggregate (90%) or any package's coverage is below its floor
	@sh scripts/coverage-gate.sh coverage.out

# Minimization is off for the same reason as in CI (see ci.yml): with it
# on, a short run spends most of its time minimizing new inputs and can
# fail spuriously when the deadline lands mid-minimization. To minimize a
# crasher this finds, re-run its target without -fuzzminimizetime=0.
.PHONY: fuzz
fuzz: ## Run a short fuzz smoke pass (FUZZTIME=10s) across every Fuzz target
	go test ./internal/filter/... -run=^$$ -fuzz=FuzzParseExpression -fuzztime=$(FUZZTIME) -fuzzminimizetime=0
	go test ./internal/filter/... -run=^$$ -fuzz=FuzzFilterMatches -fuzztime=$(FUZZTIME) -fuzzminimizetime=0
	go test ./internal/capture/... -run=^$$ -fuzz=FuzzDecode -fuzztime=$(FUZZTIME) -fuzzminimizetime=0
	go test ./internal/store/... -run=^$$ -fuzz=FuzzReadArchiveFile -fuzztime=$(FUZZTIME) -fuzzminimizetime=0
	go test ./internal/remote/... -run=^$$ -fuzz=FuzzParseTcpdumpList -fuzztime=$(FUZZTIME) -fuzzminimizetime=0
	go test . -run=^$$ -fuzz=FuzzParseCapEff -fuzztime=$(FUZZTIME) -fuzzminimizetime=0

.PHONY: fmt
fmt: ## Reformat the codebase with gofmt
	gofmt -w .

.PHONY: fmt-check
fmt-check: ## Fail if any file is not gofmt-formatted
	@fmt_out="$$(gofmt -l .)"; \
	if [ -n "$$fmt_out" ]; then \
		echo "Not gofmt-formatted:"; echo "$$fmt_out"; exit 1; \
	fi

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: lint
lint: ## Run golangci-lint (must be installed: https://golangci-lint.run)
	golangci-lint run ./...

.PHONY: security
security: ## Scan dependencies for known vulnerabilities (govulncheck) and the tree for secrets (gitleaks); gosec runs in `make lint`
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	go run github.com/zricethezav/gitleaks/v8@$(GITLEAKS_VERSION) dir . --no-banner --redact

.PHONY: check
check: fmt-check vet lint security test-race cover-check ## Run everything CI runs (fmt, vet, lint+gosec, security scans, race tests, coverage gate)

.PHONY: record-demos
record-demos: ## Re-record the README demo GIFs (needs tmux, asciinema, agg, and a capability-granted ./tcpview-demo)
	@sh scripts/record-demos.sh $(SCENES)

.PHONY: tidy
tidy: ## Tidy go.mod/go.sum
	go mod tidy

.PHONY: clean
clean: ## Remove build/test/coverage artifacts
	rm -f $(BINARY) coverage.out coverage.html
	rm -rf dist pkg

.PHONY: help
help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

GREMLINS_VERSION := v0.9.2
MUTATION_BASE ?= origin/main

.PHONY: mutation
mutation: ## Require full mutant coverage and efficacy on changes since MUTATION_BASE
	go test -race . -run "^TestInstallerMutations$$"
	GOTOOLCHAIN=go1.27.4 go run github.com/go-gremlins/gremlins/cmd/gremlins@$(GREMLINS_VERSION) unleash \
		--diff "$(MUTATION_BASE)" --threshold-efficacy 100 --threshold-mcover 100 \
		--fail-on timed-out,errored,flaky --output-diff-statuses l --workers 2 ./...

.PHONY: benchmark
benchmark: ## Measure synthetic acceptance latency and drained archive throughput
	go test -v -count=1 ./internal/capture -run '^TestPipelineLoad$$' -bench '^BenchmarkPipeline' -benchmem
