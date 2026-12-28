PLUGIN_ID := flux
PLATFORMS ?= darwin_arm64 darwin_amd64 linux_amd64 linux_arm64 windows_amd64 windows_arm64
# Releases pass the tag here; the default is whatever plugin.yaml says.
VERSION ?= $(shell sed -n 's/^version: *//p' plugin.yaml)

override export GOWORK := off
override export GOFLAGS :=

.PHONY: init build build-go test package clean

init:
	cd ui && pnpm install --frozen-lockfile

build: init
	cd ui && pnpm build

build-go:
	mkdir -p build/bin
	CGO_ENABLED=0 go build -trimpath -o build/bin/plugin ./pkg

test:
	go test ./...

# Produces dist/$(PLUGIN_ID)-<os>_<arch>.tar.gz with a backend for each platform, and verifies each.
package:
	hack/package.sh "$(VERSION)" $(PLATFORMS)

clean:
	rm -rf dist ui/dist build .tools
