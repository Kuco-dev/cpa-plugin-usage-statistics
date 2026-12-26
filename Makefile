PLUGIN_NAME ?= usage-statistics
VERSION ?= 0.2.0
BUILD_DIR ?= dist
GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)
GO_LDFLAGS ?= -s -w -X main.pluginVersion=$(VERSION)

EXT_linux = so
EXT_freebsd = so
EXT_darwin = dylib
EXT_windows = dll
PLUGIN_EXT = $(or $(EXT_$(GOOS)),so)
PLUGIN_OUTPUT ?= $(BUILD_DIR)/$(PLUGIN_NAME).$(PLUGIN_EXT)
PLUGIN_HEADER = $(basename $(PLUGIN_OUTPUT)).h

.PHONY: build test test-ui vet clean docker-build

build:
	mkdir -p $(dir $(PLUGIN_OUTPUT))
	CGO_ENABLED=1 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -trimpath -buildmode=c-shared -ldflags "$(GO_LDFLAGS)" -o $(PLUGIN_OUTPUT) .
	rm -f $(PLUGIN_HEADER)

test:
	go test ./...

# Explicit frontend gate (go test skips this suite when Node is unavailable).
test-ui:
	node --version
	go test -count=1 -run '^TestPageJavaScript$$' -v .

vet:
	go vet ./...

# Builds the linux .so inside the same golang:1.26-bookworm image that the
# CLIProxyAPI Dockerfile uses, so the artifact matches the runtime container.
docker-build:
	docker run --rm -v "$(CURDIR)":/src -w /src golang:1.26-bookworm \
		sh -c "CGO_ENABLED=1 go build -trimpath -buildmode=c-shared -ldflags '$(GO_LDFLAGS)' -o dist/$(PLUGIN_NAME).so . && rm -f dist/$(PLUGIN_NAME).h"

clean:
	rm -rf $(BUILD_DIR)
