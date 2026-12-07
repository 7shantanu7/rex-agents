# rex-mission-control
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test check install release clean

build: ## build bin/mission
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/mission ./cmd/mission

test: ## unit tests with the race detector, plus the install round trip
	go test -race ./...
	sh scripts/install_test.sh

check: ## formatting, vet, and tests: what CI runs
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; echo "run gofmt -w"; exit 1; }
	go vet ./...
	$(MAKE) test

install: build ## install into ~/.local/bin and load the Rex shortcuts
	MISSION_BINARY=bin/mission sh install.sh

release: ## macOS binaries for Apple silicon and Intel in dist/
	mkdir -p dist
	GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mission-darwin-arm64 ./cmd/mission
	GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mission-darwin-amd64 ./cmd/mission
	cd dist && shasum -a 256 mission-darwin-* > SHA256SUMS

clean:
	rm -rf bin dist
