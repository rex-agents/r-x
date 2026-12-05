# Development builds. Releases come from goreleaser (.goreleaser.yaml).
BIN ?= $(HOME)/.local/bin
VERSION ?= v0.0.0-dev+$(shell date +%Y%m%d)
LDFLAGS := -X main.version=$(VERSION)
# Everything install puts in BIN, for uninstall.
INSTALLED := rox rix rox-rex rux rux-linux-arm64 rux-linux-amd64

.PHONY: install uninstall build test vet web dev dev-install rox-simd rox-simd-test

install:
	mkdir -p $(BIN)
	go build -ldflags "$(LDFLAGS)" -o $(BIN)/rox ./cmd/rox
	go build -ldflags "$(LDFLAGS)" -o $(BIN)/rix ./cmd/rix
	go build -ldflags "$(LDFLAGS)" -o $(BIN)/rox-rex ./cmd/rox-rex
	go build -ldflags "$(LDFLAGS)" -o $(BIN)/rux ./cmd/rux
	# The Linux rux that rux serve hands to guests, beside rux.
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o $(BIN)/rux-linux-arm64 ./cmd/rux
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o $(BIN)/rux-linux-amd64 ./cmd/rux

# Removes only what install built, so the Homebrew binaries are next on PATH. Config and state stay.
uninstall:
	@rm -f $(addprefix "$(BIN)"/,$(INSTALLED))
	@echo "Removed the development build from $(BIN)"
	@if command -v brew >/dev/null && brew list --cask r-x >/dev/null 2>&1; then \
		echo "Using Homebrew's $$(brew list --cask --versions r-x). Run hash -r if your shell still looks in $(BIN)"; \
	else \
		echo "Install the release with: brew install rex-agents/tap/r-x"; \
	fi
	@echo "A running authority keeps the old build until you run rux authority stop, then start it with its usual flags"

# The next-generation web app (web/), built into internal/rux/web/next, which the Go binary embeds.
# The built files are committed, so install and go build don't need Node; run this after changing web/.
web:
	cd web && npm ci && npm run build

# The authority on this host at :7700, live-reloading: /next/ from Vite's dev server (hot reload),
# the Go side rebuilt and restarted by gow on every .go change. Stops a running authority first;
# extra flags go to it: make dev ARGS="--listen 0.0.0.0:7700". See scripts/dev.sh.
dev:
	./scripts/dev.sh $(ARGS)

# What make dev needs: gow (the Go file watcher) and the web app's packages.
dev-install:
	go install github.com/mitranim/gow@latest
	cd web && npm install
	@echo "Installed gow (in GOBIN, else GOPATH/bin); make dev finds it there even if that isn't on PATH"

test:
	go test ./...

vet:
	go vet ./...

# rox-simd, the iOS Simulator helper for macOS Xcode guests (tools/rox-simd). Needs Xcode; the Xcode
# guest image builds it with this target. Not part of the GoReleaser release.
SIMD_DIR := tools/rox-simd
SIMD_OUT ?= $(SIMD_DIR)/build
SIMD_TARGET ?= arm64-apple-macos14.0
SIMD_LIB := $(filter-out $(SIMD_DIR)/Sources/main.swift,$(wildcard $(SIMD_DIR)/Sources/*.swift))

$(SIMD_OUT)/SimBridge.o: $(SIMD_DIR)/bridge/SimBridge.m $(SIMD_DIR)/bridge/SimBridge.h
	mkdir -p $(SIMD_OUT)
	xcrun clang -c -fobjc-arc -O2 -Wall -target $(SIMD_TARGET) -o $@ $<

$(SIMD_OUT)/Version.swift: FORCE
	mkdir -p $(SIMD_OUT)
	@printf 'let roxSimdVersion = "%s"\n' "$(VERSION)" > $@.tmp
	@cmp -s $@.tmp $@ && rm $@.tmp || mv $@.tmp $@

rox-simd: $(SIMD_OUT)/SimBridge.o $(SIMD_OUT)/Version.swift
	xcrun swiftc -O -target $(SIMD_TARGET) -import-objc-header $(SIMD_DIR)/bridge/SimBridge.h \
		$(SIMD_DIR)/Sources/*.swift $(SIMD_OUT)/Version.swift $(SIMD_OUT)/SimBridge.o -framework AppKit -o $(SIMD_OUT)/rox-simd

rox-simd-test: $(SIMD_OUT)/SimBridge.o $(SIMD_OUT)/Version.swift
	xcrun swiftc -target $(SIMD_TARGET) -import-objc-header $(SIMD_DIR)/bridge/SimBridge.h \
		$(SIMD_LIB) $(SIMD_DIR)/Tests/*.swift $(SIMD_OUT)/Version.swift $(SIMD_OUT)/SimBridge.o -framework AppKit -o $(SIMD_OUT)/rox-simd-tests
	$(SIMD_OUT)/rox-simd-tests

.PHONY: FORCE
FORCE:
