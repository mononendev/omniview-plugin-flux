#!/usr/bin/env bash
# hack/package.sh <version> [platform...]: one archive per platform, each with the backend built for it.
# A platform is <os>_<arch> (darwin_arm64, linux_amd64, windows_amd64). With none, the platform of this machine.
set -euo pipefail
cd "$(dirname "$0")/.."
version="${1:?usage: hack/package.sh <version> [platform...]}"; shift
host="$(go env GOOS)_$(go env GOARCH)"
[ "$#" -gt 0 ] || set -- "$host"
export GOWORK=off GOFLAGS=
# tools/ov/go.mod pins the SDK and repeats its replace lines: `go run …/cmd/ov@v0.69.0` refuses a module with replaces.
go build -C tools/ov -o "$PWD/.tools/ov" github.com/omniviewdev/plugin-sdk/cmd/ov
ov() { "./.tools/ov" "$@"; }
# The type check, the build, the lint and the tests: the tests read what the build wrote.
(cd ui && pnpm install --frozen-lockfile && pnpm run build && pnpm run lint && pnpm run test)
rm -rf build/release dist
# `ov plugin pack` runs the binary of this machine in describe mode, so it is built even when it is not asked for.
build() {
	local os="${1%_*}" arch="${1#*_}" name=plugin
	[ "$os" != windows ] || name=plugin.exe
	CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -o "build/release/$1/$name" ./pkg
}
for platform in "$@" "$host"; do
	[ -d "build/release/$platform" ] || build "$platform"
done
ov plugin pack --binaries build/release --version "${version#v}"
for archive in dist/*.tar.gz; do
	keep=false
	for platform in "$@"; do
		[ "$archive" != "dist/flux-$platform.tar.gz" ] || keep=true
	done
	"$keep" || rm "$archive"
done
for archive in dist/*.tar.gz; do ov plugin verify "$archive"; done
