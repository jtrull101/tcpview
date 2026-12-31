BINARY     := tcpview
VERSION    := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS    := -s -w -X main.version=$(VERSION)
FUZZTIME   := 10s
# Only the test process writes fixtures on the workspace disk. Keep Go build files outside internal.
WORKSPACE_EXEC := env -u GOTMPDIR "TMPDIR=$(CURDIR)/internal"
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
# Keep both full-suite checks mandatory. Stacking race instrumentation on
# atomic coverage distorts concurrent PCAPNG indexing timings.
cover: test-race ## Run race tests and measure coverage in separate passes
	go test ./... -covermode=atomic -coverprofile=coverage.out
	go tool cover -func=coverage.out

.PHONY: cover-html
cover-html: cover ## Generate and open an HTML coverage report
	go tool cover -html=coverage.out -o coverage.html
	@echo "coverage.html written"

.PHONY: cover-check
cover-check: cover ## Run cover, then fail if aggregate (90%) or any package's coverage is below its floor
	@sh scripts/coverage-gate.sh coverage.out

# Local and CI smoke runs keep the full budget for exploring new inputs.
# Minimizing a new input can outlast the deadline. Go still saves crashes.
# To minimize one, rerun its target without -fuzzminimizetime=0.
# Go exits successfully when a fuzz selector matches nothing.
fuzz_case = sh scripts/require-pass.sh $(2) go test -v $(1) -run='^$$' -fuzz='^$(2)$$' -fuzztime=$(FUZZTIME) -fuzzminimizetime=0
.PHONY: fuzz
fuzz: ## Run a short fuzz smoke pass (FUZZTIME=10s) across every Fuzz target
	$(call fuzz_case,./internal/filter/...,FuzzParseExpression)
	$(call fuzz_case,./internal/filter/...,FuzzFilterMatches)
	$(call fuzz_case,./internal/capture/...,FuzzDecode)
	$(call fuzz_case,./internal/capture/...,FuzzOfflineRoundTrip)
	$(call fuzz_case,./internal/capture/...,FuzzOfflinePCAPNG)
	$(call fuzz_case,./internal/capture/...,FuzzLargePacket)
	$(call fuzz_case,./internal/capture/...,FuzzLargeClassic)
	$(call fuzz_case,./internal/store/...,FuzzReadArchiveFile)
	$(call fuzz_case,./internal/store/...,FuzzArchiveEncoder)
	$(call fuzz_case,./internal/store/...,FuzzArchiveDecoder)
	$(call fuzz_case,./internal/store/...,FuzzBinaryClock)
	$(call fuzz_case,./internal/store/...,FuzzBinarySummary)
	$(call fuzz_case,./internal/remote/...,FuzzParseTcpdumpList)
	$(call fuzz_case,.,FuzzParseCapEff)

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

.PHONY: lint-platforms
lint-platforms: ## Check platform adapters without a local Npcap or macOS SDK
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 golangci-lint run ./...
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 golangci-lint run ./internal/store ./internal/filter ./internal/export
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 golangci-lint run ./internal/store ./internal/filter ./internal/export

.PHONY: security
security: ## Scan dependencies for known vulnerabilities (govulncheck) and the tree for secrets (gitleaks); gosec runs in `make lint`
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	go run github.com/zricethezav/gitleaks/v8@$(GITLEAKS_VERSION) dir . --no-banner --redact

.PHONY: check
check: fmt-check vet lint lint-platforms architecture security test-race cover-check ## Run everything CI runs (fmt, vet, lint+gosec, security scans, race tests, coverage gate)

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
# Bound concurrent package builds and disk-heavy coverage suites inside each mutation stage.
MUTATION_PACKAGES = GOFLAGS="$${GOFLAGS} -p=2$(if $(MUTATION_TEST_EXEC), '-exec=$(MUTATION_TEST_EXEC)')"

.PHONY: mutation
# Each source overlay invokes its own Go build, including a compiler and linker.
mutation: ## Require full mutant coverage and efficacy on changes since MUTATION_BASE
	$(MUTATION_EXEC) $(MUTATION_PACKAGES) go test -race -count=1 -tags=mutation -parallel=2 $(MUTATION_DRIVER) . -run "^Test(Metadata|SyncDeadline)Mutations$$"
	$(MUTATION_EXEC) $(MUTATION_PACKAGES) go test -race -count=1 . -run "^Test(Installer|Release|Workspace)Mutations$$"
	$(MUTATION_EXEC) $(MUTATION_PACKAGES) GOTOOLCHAIN=go1.27.5 go run $(MUTATION_DRIVER) github.com/go-gremlins/gremlins/cmd/gremlins@$(GREMLINS_VERSION) unleash \
		--diff "$(MUTATION_BASE)" --threshold-efficacy 100 --threshold-mcover 100 \
		--fail-on timed-out,errored,flaky --output-diff-statuses l --workers 2 ./...

.PHONY: test-shutdown
test-shutdown: ## Verify final archive flush, partial failures and packet ordering
	go test -race -count=1 ./internal/ui -run 'Quit|Shutdown|ResetRing'

.PHONY: test-pipeline
test-pipeline: ## Exercise archive backpressure, rewind ordering and memory bounds
	go test -race -count=1 ./internal/capture -run 'Pipeline|Pending|CumulativeBatch'

.PHONY: benchmark-offline-sections
benchmark-offline-sections: ## Measure repeated small PCAPNG sections in both byte orders
	go test -count=3 ./internal/capture -run "^$$" -bench "^BenchmarkOfflineSections$$" -benchmem

.PHONY: benchmark-offline-index
benchmark-offline-index: ## Measure indexing across the first block with a large snapshot limit
	go test -count=3 ./internal/capture -run "^$$" -bench "^BenchmarkOfflineIndexGrowth$$" -benchmem

.PHONY: benchmark-offline-headers
benchmark-offline-headers: ## Measure offline header and packet verification costs
	go test -count=1 ./internal/capture -run "^$$" -bench "^BenchmarkOffline(Headers|PacketRead)$$" -benchmem

.PHONY: benchmark-offline-large
benchmark-offline-large: ## Measure PCAP and PCAPNG indexing across the decoder's large-read cutoff
	go test -count=3 ./internal/capture -run "^TestLarge(Packet(Framing|Recovery)|Classic(Storage|Bounds|Recovery))$$" -bench "^BenchmarkOffline(Large|Classic)Packets$$" -benchmem

.PHONY: benchmark-offline-views
benchmark-offline-views: ## Compare full and shared offline filter scans across view cardinalities
	go test -count=3 ./internal/capture -run "^TestOffline(ViewStorage|MatchVisits)$$" -bench "^BenchmarkOfflineViewMatcher$$" -benchmem

.PHONY: benchmark-binary-clock
benchmark-binary-clock: ## Measure dense and one-per-second binary writes with advancing timestamps
	go test -count=3 ./internal/store -run "^TestBinaryWriter(Clock|Recovery|Reuse)$$" -bench "^BenchmarkBinaryWriterClock$$" -benchmem

.PHONY: benchmark-index-append
benchmark-index-append: ## Measure session index updates during sequential archive writes
	go test -count=3 ./internal/store -run "^TestIndexBounds$$" -bench "^BenchmarkIndexAppend$$" -benchmem

.PHONY: benchmark-index-snapshot
benchmark-index-snapshot: ## Measure the cost of freezing the session index for live rewind
	go test -count=3 ./internal/store -run "^TestIndexBounds$$" -bench "^BenchmarkIndexSnapshot$$" -benchmem

.PHONY: benchmark-history
benchmark-history: ## Measure active, cold, rotated and bounded archive reads
	go test -count=1 ./internal/store -run "^$$" -bench "^Benchmark(ColdHistory|RotatedHistory|ActivePoint|BinaryRewind|RotatedRewind|SnapshotRange)$$" -benchmem

.PHONY: benchmark-retention benchmark-retention-workspace
benchmark-retention: ## Measure archive scans using the default temporary directory
benchmark-retention-workspace: ## Measure the same archive scans on the workspace filesystem
benchmark-retention-workspace: retention_exec := -exec '$(WORKSPACE_EXEC)'
benchmark-retention benchmark-retention-workspace:
	go test $(retention_exec) -count=1 ./internal/store -run "^(TestRetentionDirectory|TestRetentionCandidates|TestWriterParentFields|TestWriterDirectoryType|TestWriterDirectoryOpen)$$" -bench "^BenchmarkRetention(Directory|Mixed|Writer|Notifications|Identity)$$" -benchmem

.PHONY: benchmark-json-reader
benchmark-json-reader: ## Measure JSONL readback across short, standard and large payloads
	go test ./internal/store -run '^$$' -bench '^BenchmarkJSON(Flow)?Reader$$' -benchmem

.PHONY: benchmark-archive-blocks
benchmark-archive-blocks: ## Compare plain and compressed archive blocks with numbered and high-entropy payloads
	go test -count=1 ./internal/store -run "^TestArchiveEncoderBlockInputs$$" -bench "^BenchmarkArchiveBlocks$$" -benchmem

.PHONY: benchmark-archive-partial
benchmark-archive-partial: ## Compare independent archive flushes at 1, 32 and 64 frames
	go test -count=1 ./internal/store -run "^TestArchiveEncoderBlockInputs$$" -bench "^BenchmarkArchivePartialBlocks$$" -benchmem

.PHONY: benchmark-detail
benchmark-detail: ## Measure hex rendering across complete pages and partial rows
	go test -count=1 ./internal/ui -run '^TestHexDumpRows$$' -bench '^BenchmarkDetailDump$$' -benchmem

.PHONY: benchmark-rewind
benchmark-rewind: ## Measure model updates during capture with a fixed 50,000-row rewind window
	go test -count=1 ./internal/ui -run "^$$" -bench "^BenchmarkRewind(Refresh|Navigation)$$" -benchmem
.PHONY: benchmark-summary
benchmark-summary: ## Measure summary formatting on the capture path
	go test -count=1 ./internal/store -run "^TestPacket" -bench "^BenchmarkPacketSummary$$" -benchmem

.PHONY: benchmark-live-decode
benchmark-live-decode: ## Measure ownership and decoding costs for short and 1 KiB TCP payloads
	go test -count=5 ./internal/capture -run '^$$' -bench '^BenchmarkLiveDecode$$' -benchmem

.PHONY: benchmark-queue
benchmark-queue: ## Measure batch recovery and queue allocation from idle to saturation
	go test -count=4 ./internal/capture -run '^$$' -bench '^BenchmarkPipeline(Backlog|Storage)$$' -benchmem

.PHONY: benchmark-encoder
benchmark-encoder: ## Measure per-record encoding time and allocations without file I/O
	go test -count=1 ./internal/store -run "^TestArchiveEncoder" -bench "^BenchmarkArchiveEncoder$$" -benchmem

.PHONY: benchmark
benchmark: ## Measure synthetic acceptance latency and drained archive throughput
	go test -v -count=1 ./internal/capture -run '^TestPipelineLoad$$' -bench '^BenchmarkPipeline' -benchmem

.PHONY: test-discovery
test-discovery: ## Test discovery against installed tcpdump and a stalled loopback SSH handshake
	go test -race -count=1 -tags=integration ./internal/remote -run '^(TestLocalTcpdumpDiscovery|TestSSHDiscoveryDeadline)$$'

.PHONY: test-ssh-replay
test-ssh-replay: ## Replay a fixture through private OpenSSH sessions and tcpdump on Unix
	go test -exec '$(WORKSPACE_EXEC)' -race -count=1 -tags=integration ./internal/remote -run '^TestAuthenticatedReplay$$'

.PHONY: performance
performance: ## Measure UI, heap and archive under steady and burst load on the workspace filesystem
	go test -exec '$(WORKSPACE_EXEC)' -tags=performance -count=1 -v ./internal/ui -run '^TestArchivePerformance$$'

.PHONY: profile-performance
profile-performance: ## Profile TCP decoding and the archive at the target input rate
	@dir=$$(mktemp -d) || exit 1; \
    go test -exec '$(WORKSPACE_EXEC)' -v -tags=performance -cpuprofile="$$dir/cpu" -o "$$dir/ui.test" ./internal/ui -run '^TestTargetRate$$'; result=$$?; \
    go tool pprof -top -cum -nodecount=30 "$$dir/ui.test" "$$dir/cpu" && exit "$$result"

.PHONY: performance-rate
performance-rate: ## Exercise TCP decode, UI and archive at 100,000 1 KiB payloads per second on the workspace filesystem
	go test -exec '$(WORKSPACE_EXEC)' -tags=performance -count=1 -v ./internal/ui -run '^TestTargetRate$$'

.PHONY: performance-retention
performance-retention: ## Reopen and verify retained TCP frames under sustained capture load
	sh scripts/retention.sh

.PHONY: performance-retention-mixed
performance-retention-mixed: ## Verify TCP retention beside 4096 unrelated files on workspace storage
	go test -exec '$(WORKSPACE_EXEC)' -tags=performance -count=1 -v ./internal/ui -run '^TestMixedRetentionTargetRate$$'

.PHONY: performance-retention-entropy
performance-retention-entropy: ## Verify six million distinct TCP frames using workspace storage
	go test -exec '$(WORKSPACE_EXEC)' -tags=performance,sustained -count=1 -v ./internal/ui -run '^TestEntropyRetentionTargetRate$$'

.PHONY: performance-binary
performance-binary: ## Verify the same sustained rate and UI latency with opt-in binary archives
	go test -exec '$(WORKSPACE_EXEC)' -tags=performance -count=1 -v ./internal/ui -run '^TestBinaryTargetRate$$'

.PHONY: performance-rewind-navigation
performance-rewind-navigation: ## Check 32 large rewind views with arriving packets and race detection
	sh scripts/require-pass.sh TestRewindNavigationStress go test -race -tags=performance -count=1 -v ./internal/ui -run '^TestRewindNavigationStress$$'

.PHONY: performance-rewind-preview
performance-rewind-preview: ## Measure key-to-View response while a full archive queue waits for disk
	go test -tags=performance -count=1 -v ./internal/ui -run '^TestRewindPreviewLoad$$'

.PHONY: performance-rewind-preview-buffered
performance-rewind-preview-buffered: ## Measure key-to-View with 125,000 waiting frames
	go test -tags=performance -count=1 -v ./internal/ui -run '^TestBufferedRewindPreviewLoad$$'

.PHONY: performance-rewind-preview-large
performance-rewind-preview-large: ## Measure key-to-View with a million frames waiting for archive I/O
	go test -tags=performance -count=1 -v ./internal/ui -run '^TestLargeRewindPreviewLoad$$'

.PHONY: performance-recent
performance-recent: ## Measure scheduled recent and live keys through complete PTY frames under TCP capture
	@test "$$(go env GOOS)" = linux || { echo "performance-recent requires Linux and /dev/ptmx" >&2; exit 1; }
	go test -exec '$(WORKSPACE_EXEC)' -tags=performance -count=1 -v ./internal/ui -run '^TestRecentTargetRate$$'

.PHONY: performance-recent-ready
performance-recent-ready: ## Measure the completed recent window for JSONL and binary during TCP capture
	@test "$$(go env GOOS)" = linux || { echo "performance-recent-ready requires Linux and /dev/ptmx" >&2; exit 1; }
	@result=0; for trial in RecentJSONLReady RecentBinaryReady; do \
		go test -exec '$(WORKSPACE_EXEC)' -tags=performance -count=1 -v ./internal/ui -run "^Test$${trial}$$" || result=1; \
	done; exit $$result

.PHONY: performance-rewind
performance-rewind: ## Measure scheduled rewind and live keys through complete PTY frames under TCP capture
	@test "$$(go env GOOS)" = linux || { echo "performance-rewind requires Linux and /dev/ptmx" >&2; exit 1; }
	go test -exec '$(WORKSPACE_EXEC)' -tags=performance -count=1 -v ./internal/ui -run '^TestRewindTargetRate$$'

.PHONY: performance-rewind-export
performance-rewind-export: ## Measure export and return to live from one million archived frames on Linux with 3 GiB free
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestRewindExportResponse go test -v -count=1 -tags=performance,integration -exec '$(WORKSPACE_EXEC)' ./internal/ui -run '^TestRewindExportResponse$$' -args $(HDD_MEDIA_FLAG)

.PHONY: performance-rewind-filter
performance-rewind-filter: ## Measure PTY filtering of one million archived frames on Linux with 2 GiB free
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestRewindFilterResponse go test -v -count=1 -tags=performance,integration -exec '$(WORKSPACE_EXEC)' ./internal/ui -run '^TestRewindFilterResponse$$' -args $(HDD_MEDIA_FLAG)

.PHONY: performance-rewind-memory
performance-rewind-memory: ## Verify adjacent windows with a full live queue and a pending export on Linux with 6 GiB free
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestRewindMemory go test -v -count=1 -tags=performance,integration -exec '$(WORKSPACE_EXEC)' ./internal/ui -run '^TestRewindMemory$$' -args $(HDD_MEDIA_FLAG)

.PHONY: performance-terminal
performance-terminal: ## Measure keyboard-to-PTY latency under indexed binary capture on Linux
	@test "$$(go env GOOS)" = linux || { echo "performance-terminal requires Linux and /dev/ptmx" >&2; exit 1; }
	go test -exec '$(WORKSPACE_EXEC)' -tags=performance -count=1 -v ./internal/ui -run '^TestTerminalTargetRate$$'

.PHONY: performance-stall-live
performance-stall-live: ## Keep offering traffic during recovery from a blocked HDD writer
	sh scripts/require-pass.sh "TestLiveStallRecovery/JSONL TestLiveStallRecovery/binary" go test -v -tags=performance -count=1 -exec '$(WORKSPACE_EXEC)' ./internal/ui -run '^TestLiveStallRecovery$$'

.PHONY: performance-stall-reopen
performance-stall-reopen: ## Reopen every frame after a blocked archive writer drains on the workspace drive
	sh scripts/require-pass.sh "TestStalledArchiveReopen/JSONL TestStalledArchiveReopen/binary" go test -v -tags=performance -count=1 -exec '$(WORKSPACE_EXEC)' ./internal/ui -run '^TestStalledArchiveReopen$$'

.PHONY: performance-stall
performance-stall: ## Verify single and clustered archive stalls at the offered rate without wall-clock delays
	sh scripts/require-pass.sh "TestStorageStallBudget TestStorageStallRecovery TestStorageStallBurst" go test -v -race -tags=performance -count=1 ./internal/capture -run '^TestStorageStall(Budget|Recovery|Burst)$$'

.PHONY: performance-detail
performance-detail: ## Measure live packet inspection and return to the table in a private Linux network namespace
	@test "$$(go env GOOS)" = linux || { echo "performance-detail requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestDetailTargetRate go test -v -count=1 -tags=loopback,performance -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestDetailTargetRate$$'

.PHONY: performance-detail-binary
performance-detail-binary: ## Measure live packet inspection with binary storage in a private Linux network namespace
	@test "$$(go env GOOS)" = linux || { echo "performance-detail-binary requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestBinaryDetailTargetRate go test -v -count=1 -tags=loopback,performance -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestBinaryDetailTargetRate$$'

.PHONY: performance-default
performance-default: ## Exercise real libpcap, default JSONL archive and PTY in a private Linux network namespace
	@test "$$(go env GOOS)" = linux || { echo "performance-default requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestDefaultTargetRate go test -v -count=1 -tags=loopback,performance -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestDefaultTargetRate$$'

.PHONY: performance-loopback
performance-loopback: ## Exercise real libpcap, indexed archive and PTY in a private Linux network namespace
	@test "$$(go env GOOS)" = linux || { echo "performance-loopback requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestLoopbackTargetRate go test -v -count=1 -tags=loopback,performance -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestLoopbackTargetRate$$'

.PHONY: test-nic-stats
test-nic-stats: ## Compare libpcap counters on an authorized physical Linux TCPVIEW_TEST_NIC without reading packets
	@test "$$(go env GOOS)" = linux || { echo "test-nic-stats requires Linux" >&2; exit 1; }
	@test -n "$$TCPVIEW_TEST_NIC" || { echo "Set TCPVIEW_TEST_NIC to one physical interface name" >&2; exit 1; }
	go test -v -count=1 -tags=nicstats ./internal/capture -run '^TestPhysicalNICStats$$'

.PHONY: test-loopback
test-loopback: ## Verify real libpcap counters with synthetic traffic in a private Linux network namespace
	sh scripts/require-pass.sh TestIsolatedLoopback go test -v -count=1 -race -tags=loopback -exec 'sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/capture -run '^TestIsolatedLoopback$$'

.PHONY: performance-sustained
performance-sustained: ## Exercise six million live frames per history, JSONL and binary inspection trial on Linux
	@test "$$(go env GOOS)" = linux || { echo "performance-sustained requires Linux" >&2; exit 1; }
	@result=0; for trial in History Detail BinaryDetail; do \
		sh scripts/require-pass.sh "Test$${trial}TargetRate" go test -v -count=1 -tags=loopback,performance,sustained -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run "^Test$${trial}TargetRate$$" || result=1; \
	done; exit $$result

.PHONY: performance-shared-hdd
performance-shared-hdd: ## Stress sustained history capture alongside 1.25 GiB of synced workspace writes
	@test "$$(go env GOOS)" = linux || { echo "performance-shared-hdd requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestSharedDiskTargetRate go test -v -count=1 -tags=loopback,performance,sustained -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestSharedDiskTargetRate$$'

.PHONY: performance-soak-hdd-buffered performance-shared-buffered
performance-soak-hdd-buffered: soak_args := -args -buffered-archive-queue
performance-soak-hdd-buffered: ## Compare endurance with 125,000 slots and 128 MiB of pending payloads
.PHONY: performance-shared-recent
performance-soak-recent performance-shared-recent: shared_args := -args -buffered-archive-queue -shared-recent
performance-shared-recent: ## Measure completed snapshots during shared HDD writes in both formats
performance-shared-buffered: shared_args := -args -buffered-archive-queue
performance-shared-buffered: ## Compare both archive formats with the 128 MiB opt-in queue

.PHONY: performance-soak-hdd-large
performance-soak-hdd-large: soak_args := -args -large-archive-queue
performance-soak-hdd-large: performance-soak-hdd ## Compare the same endurance gates with a million slots and 1 GiB of pending payloads

.PHONY: performance-soak-hdd
performance-soak-hdd: ## Stress sustained history capture alongside 6.25 GiB of synced workspace writes
performance-soak-hdd performance-soak-hdd-buffered:
	@test "$$(go env GOOS)" = linux || { echo "performance-soak-hdd requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestSharedDiskTargetRate go test -v -count=1 -tags=loopback,performance,sustained,soak -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestSharedDiskTargetRate$$' $(soak_args)

.PHONY: performance-soak-recent performance-soak-recent-compact
performance-soak-recent: ## Measure completed snapshots across 30 million frames per archive format
performance-soak-recent-compact: ## Measure completed snapshots with 256 MiB retention in a 4 GiB scope

.PHONY: performance-soak-compact
performance-rewind-memory performance-rewind-filter performance-rewind-export performance-soak-dedicated performance-soak-recent-compact performance-soak-compact: WORKSPACE_EXEC := systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC)
performance-soak-compact: shared_args := -args -buffered-archive-queue -quarter-gib-retention
performance-soak-recent-compact: shared_args := -args -buffered-archive-queue -quarter-gib-retention -shared-recent
performance-soak-compact: ## Measure 256 MiB rewind on a shared HDD in a 4 GiB Linux scope

.PHONY: performance-soak-dedicated
performance-soak-dedicated: ## Measure 30 million binary records with 1 GiB history on a dedicated HDD
	@test "$$(go env GOOS)" = linux || { echo "performance-soak-dedicated requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestDedicatedBinaryTargetRate go test -v -count=1 -tags=loopback,performance,sustained,soak -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestDedicatedBinaryTargetRate$$' -args -buffered-archive-queue

.PHONY: performance-shared-defaults performance-soak-defaults performance-soak-defaults-buffered
performance-soak-recent performance-soak-recent-compact performance-soak-compact performance-soak-defaults performance-soak-defaults-buffered: duration_tags := ,soak
performance-soak-defaults-buffered: shared_args := -args -buffered-archive-queue
performance-soak-defaults-buffered: ## Compare both 30-million-frame default retention trials with the 128 MiB opt-in queue
performance-soak-defaults: ## Exercise both default retention formats for 30 million frames each on a shared HDD
performance-shared-defaults: ## Compare JSONL and binary with default retention under synced HDD writes
performance-soak-recent performance-soak-recent-compact performance-shared-recent performance-soak-compact performance-shared-defaults performance-shared-buffered performance-soak-defaults performance-soak-defaults-buffered:
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	@result=0; for trial in SharedJSONL SharedBinary; do \
		sh scripts/require-pass.sh "Test$${trial}TargetRate" go test -v -count=1 -tags=loopback,performance,sustained$(duration_tags) -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run "^Test$${trial}TargetRate$$" $(shared_args) || result=1; \
	done; exit $$result

.PHONY: performance-entropy
performance-entropy: ## Repeat the sustained Linux workloads with deterministic high-entropy UDP bodies
	@test "$$(go env GOOS)" = linux || { echo "performance-entropy requires Linux" >&2; exit 1; }
	@result=0; for trial in EntropyHistory EntropyDetail EntropyBinaryDetail; do \
		sh scripts/require-pass.sh "Test$${trial}TargetRate" go test -v -count=1 -tags=loopback,performance,sustained -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run "^Test$${trial}TargetRate$$" || result=1; \
	done; exit $$result

.PHONY: performance-history
performance-history: ## Verify live loopback throughput and PTY latency during historical queries and eviction
	@test "$$(go env GOOS)" = linux || { echo "performance-history requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestHistoryTargetRate go test -v -count=1 -tags=loopback,performance -exec '$(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestHistoryTargetRate$$'

.PHONY: benchmark-export-feedback
benchmark-export-feedback: ## Measure single Linux export replies and queued redraws without file I/O
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	go test ./internal/ui -run '^$$' -bench '^BenchmarkExport(Feedback|Backlog)$$' -benchmem

.PHONY: test-export
test-export: ## Check PCAPNG output and read-only round trips with the race detector
	go test -race -count=1 ./internal/export ./internal/capture ./internal/ui -run 'Export|Write|OfflineSections'

.PHONY: test-flow
test-flow: ## Exercise offline conversations and interface boundaries under the race detector
	go test -race -count=1 ./internal/ui -run 'Flow'

.PHONY: test-detail
test-detail: ## Exercise packet inspection, scrolling and terminal bounds
	go test -race -count=1 ./internal/ui -run 'Detail|HexDump'

.PHONY: test-offline
test-offline: ## Verify offline navigation, filtering and rendering under the race detector
	go test -race -count=1 ./internal/ui ./internal/capture -run 'Offline'

.PHONY: test-offline-readonly
test-offline-readonly: ## Verify offline browsing on private read-only Linux mounts
	$(MAKE) test-offline-terminal offline_args="-args -offline-readonly"

.PHONY: test-offline-terminal
test-offline-terminal: ## Exercise the compiled offline browser in a Linux PTY
	@test "$$(go env GOOS)" = linux || { echo "test-offline-terminal requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh \
	    '$(foreach format,PCAP PCAP_large PCAPNG_big_endian PCAPNG_little_endian PCAPNG_1.2_big PCAPNG_1.2_little PCAPNG_terminated_big PCAPNG_terminated_little PCAPNG_large,TestOfflineTerminal/$(format)/browse TestOfflineTerminal/$(format)/truncated) TestOfflineTerminal/relative_executable TestOfflineTerminal/symlink_executable' \
	    go test -count=1 -tags=integration -v ./internal/ui -run '^TestOfflineTerminal$$' $(offline_args)

.PHONY: test-summary
test-summary: ## Verify headless reports including native executable exit codes
	sh scripts/summary.sh

.PHONY: architecture
architecture: ## Exercise dependency gates against valid and invalid Go modules
	go test -count=1 -tags=architecture . -run '^Test(DependencyPolicy|PackagePlacement)$$'

.PHONY: test-ssh-live
test-ssh-live: ## Verify TCP interruption, silent replies and private link loss during Linux capture
	@test "$$(go env GOOS)" = linux || { echo "test-ssh-live requires Linux" >&2; exit 1; }
	go test -exec '$(WORKSPACE_EXEC)' -v -race -count=1 -tags=integration ./internal/remote -run '^TestLiveSSHInterruption$$'

.PHONY: docs docs-serve test-guide
docs: ## Build the locked user guide and check links, anchors and navigation
	uv run --isolated --locked zensical build --strict
	@set -eu; pages=$$(find docs -type f -name '*.md'); printf '%s\n' "$$pages" | awk -f scripts/check-guide.awk

docs-serve: docs ## Preview the checked guide on localhost
	uv run --isolated --locked zensical serve

test-guide: ## Check guide build commands, navigation and broken link recovery
	go test -race -count=1 . -run '^Test(Guide|WorkspaceGuide)'

.PHONY: performance-offline-hdd
performance-offline-hdd: ## Check cold detail completion and PTY input during a delayed reply
	@test "$$(go env GOOS)" = linux || { echo "performance-offline-hdd requires Linux" >&2; exit 1; }
	@result=0; for trial in OfflineDiskDetail ClassicOfflineDiskDetail OfflineDetailTerminal; do \
		sh scripts/require-pass.sh "Test$$trial" go test -count=1 -tags=performance,integration -v -exec '$(WORKSPACE_EXEC)' ./internal/ui -run "^Test$${trial}$$" || result=1; \
	done; exit $$result

.PHONY: performance-offline-mixed performance-offline-terminal performance-offline-terminal-clock performance-offline-export
performance-offline-export: offline_formats := export-pcap export-pcapng
performance-offline-export: ## Check PTY response during an offline export on Linux with 8 GiB free
performance-offline-terminal-clock: offline_formats := jump-pcap gap-pcapng
performance-offline-terminal-clock: ## Verify terminal seeks across a clock reset and an untimed gap on read-only mounts
performance-offline-mixed: offline_formats := mixed-pcap mixed-pcapng
performance-offline-mixed: ## Measure terminal response while alternating TCP and UDP on every frame
performance-offline-terminal: offline_formats := pcap pcapng
performance-offline-terminal: ## Measure offline PTY response on read-only Linux mounts under 4 GiB
performance-offline-mixed performance-offline-terminal performance-offline-terminal-clock performance-offline-export:
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	@result=0; for format in $(offline_formats); do \
		sh scripts/require-pass.sh "TestOfflineTerminalResponse/$$format" go test -count=1 -tags=integration,performance -v -exec 'systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC)' ./internal/ui -run "^TestOfflineTerminalResponse$$/^$$format$$" -args -offline-readonly || result=1; \
	done; exit $$result

.PHONY: performance-offline-clock
performance-offline-clock: ## Check file-order seeks across a clock regression on Linux under 4 GiB
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	@result=0; for format in pcap pcapng partial gap; do \
		sh scripts/require-pass.sh "TestOfflineClockJumpResponse/$$format" go test -count=1 -tags=performance -v -exec 'systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC)' ./internal/ui -run "^TestOfflineClockJumpResponse$$/^$$format$$" || result=1; \
	done; exit $$result

.PHONY: performance-offline
performance-offline: ## Measure filtering and seeking three million indexed frames per capture format through View
	sh scripts/offline-response.sh

.PHONY: benchmark-ring
benchmark-ring: ## Measure allocations for wrapped snapshots and rewind windows
	go test -count=1 ./internal/store -run '^$$' -bench '^BenchmarkRing(Range|Snapshot)$$' -benchmem

.PHONY: test-static
test-static: ## Build with pinned static libpcap and verify Linux linkage and offline browsing
	@test "$$(go env GOOS)" = linux || { echo "test-static requires Linux" >&2; exit 1; }
	@set -eu; work=$$(mktemp -d); trap 'rm -rf "$$work"' EXIT; \
	.github/libpcap/build.sh "$$work/libpcap"; \
	export CGO_ENABLED=1 CGO_CFLAGS="-I$$work/libpcap/include" CGO_LDFLAGS="-L$$work/libpcap/lib"; \
	$(MAKE) build BINARY="$$work/tcpview"; \
	links=$$(ldd "$$work/tcpview"); printf '%s\n' "$$links"; \
	case "$$links" in *libpcap*) echo "tcpview still links libpcap dynamically" >&2; exit 1;; esac; \
	go test ./...; \
	sh scripts/summary.sh "$$work/tcpview"; \
	$(MAKE) test-offline-terminal offline_args="-args -offline-executable=$$work/tcpview"

.PHONY: mutation-bounded
# Both the source-overlay driver and Gremlins launch more Go builds. Keep their
# scratch on disk. Only test binaries clear the build and worker directories.
mutation-bounded: MUTATION_EXEC := env -u TMPDIR -u TCPVIEW_MUTATION_STAGE sh scripts/mutation-test.sh --stage systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 env -u GOTMPDIR TMPDIR=/var/tmp
mutation-bounded: MUTATION_TEST_EXEC := env -u GOTMPDIR -u TMPDIR sh \"$(CURDIR)/scripts/mutation-test.sh\"
mutation-bounded: MUTATION_DRIVER := -exec env
mutation-bounded: mutation ## Limit each Linux stage to 4 GiB without swap and use /var/tmp for Go build files

.PHONY: performance-hdd-writeback performance-soak-writeback
performance-soak-writeback: hdd_duration := ,soak
performance-soak-writeback: performance-hdd-writeback ## Run 30 million frames with competing writes and Linux HDD writeback
performance-hdd-writeback: ## Verify queue-aware HDD capture under a 4 GiB no-swap limit on Linux
	sh scripts/require-pass.sh TestHDDTargetRate go test -v -count=1 -tags=loopback,performance,sustained$(hdd_duration) -exec 'systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestHDDTargetRate$$' -args -buffered-archive-queue -shared-recent

.PHONY: performance-soak-writeback-dedicated
performance-soak-writeback-dedicated: ## Measure 30 million frames with Linux HDD writeback without competing test writes
	sh scripts/require-pass.sh TestDedicatedHDDTargetRate go test -v -count=1 -tags=loopback,performance,sustained,soak -exec 'systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestDedicatedHDDTargetRate$$' -args -buffered-archive-queue

# Only the public setting may select comparison mode on an SSD.
REQUIRE_ROTATIONAL ?= false
ifeq ($(REQUIRE_ROTATIONAL),true)
override HDD_MEDIA_FLAG := -require-rotational=true
else ifeq ($(REQUIRE_ROTATIONAL),false)
override HDD_MEDIA_FLAG := -require-rotational=false
else
override HDD_MEDIA_FLAG = $(error REQUIRE_ROTATIONAL must be true or false)
endif

# Separate invocations keep the timed disk workloads apart even under make -j.
.PHONY: performance-hdd-check
performance-hdd-check: ## Verify three captures and 100 synced exports on a Linux HDD with 48 GiB free
	$(MAKE) REQUIRE_ROTATIONAL=true performance-hdd-full
	$(MAKE) performance-export-load
	$(MAKE) REQUIRE_ROTATIONAL=true performance-soak-hdd-full
	$(MAKE) REQUIRE_ROTATIONAL=true performance-soak-hdd-shared-full

.PHONY: performance-export-load
performance-export-load: ## Time 100 synced exports of 1,000 frames each on the Linux workspace drive
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestExportLoad go test -v -count=1 -exec 'systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC)' ./internal/export -run '^TestExportLoad$$'

.PHONY: performance-hdd-full
performance-hdd-full: ## Verify six million HDD records through final sync and full reopen under 4 GiB
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestFullHDDTargetRate go test -v -count=1 -tags=loopback,performance,sustained -exec 'systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestFullHDDTargetRate$$' -args -buffered-archive-queue $(HDD_MEDIA_FLAG)

.PHONY: performance-hdd-export
performance-hdd-export: ## Export 20 snapshots during six million HDD records with 10 GiB free on Linux
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestFullHDDExport go test -v -count=1 -tags=loopback,performance,sustained -exec 'systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestFullHDDExport$$' -args -buffered-archive-queue $(HDD_MEDIA_FLAG)

.PHONY: performance-soak-hdd-full
performance-soak-hdd-full: ## Sync and reopen 30 million HDD records under 4 GiB, allowing 41 GiB free on disk
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestFullHDDSoak go test -v -count=1 -timeout=20m -tags=loopback,performance,sustained,soak -exec 'systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestFullHDDSoak$$' -args -buffered-archive-queue $(HDD_MEDIA_FLAG)

.PHONY: performance-soak-hdd-shared-full
performance-soak-hdd-shared-full: ## Verify 30 million HDD records alongside 400 competing syncs with 48 GiB free
	@test "$$(go env GOOS)" = linux || { echo "$@ requires Linux" >&2; exit 1; }
	sh scripts/require-pass.sh TestSharedFullHDDSoak go test -v -count=1 -timeout=20m -tags=loopback,performance,sustained,soak -exec 'systemd-run --user --scope -p MemoryMax=4G -p MemorySwapMax=0 $(WORKSPACE_EXEC) sh "$(CURDIR)/scripts/loopback-test.sh"' ./internal/ui -run '^TestSharedFullHDDSoak$$' -args -buffered-archive-queue $(HDD_MEDIA_FLAG)
