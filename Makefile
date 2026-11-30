# Development builds. Releases come from goreleaser (.goreleaser.yaml).
BIN ?= $(HOME)/.local/bin
VERSION ?= v0.0.0-dev+$(shell date +%Y%m%d)
LDFLAGS := -X main.version=$(VERSION)
# Everything install puts in BIN, for uninstall.
INSTALLED := rox rix rox-rex rux rux-linux-arm64 rux-linux-amd64

.PHONY: install uninstall build test vet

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

test:
	go test ./...

vet:
	go vet ./...
