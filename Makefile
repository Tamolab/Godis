.PHONY: run dev build build-mac-arm build-mac-intel build-windows build-linux build-all cross test vet fmt clean

# Run directly (no packaging; reads resources/ from the current directory)
run:
	go run ./cmd/godis

# MyGo dev app (with the inspector; a .app on macOS, signed separately from the release build)
dev:
	go tool mygo dev

# Installer artifacts for this platform, written to build/<os>-<arch>/
# macOS: Godis.app + dmg; Windows: Godis.exe + installer; Linux: binary + tar.gz/deb/rpm
build:
	go tool mygo build

# macOS — Apple Silicon (arm64) and Intel (amd64) get separate .app bundles and .dmg images
build-mac-arm:
	go tool mygo build -platform darwin/arm64

build-mac-intel:
	go tool mygo build -platform darwin/amd64

# Windows — Godis.exe + NSIS installer (amd64 / arm64)
build-windows:
	go tool mygo build -platform "windows/amd64,windows/arm64"

# Linux — binary + tar.gz / deb / rpm / PKGBUILD (amd64 / arm64)
build-linux:
	go tool mygo build -platform "linux/amd64,linux/arm64"

# All 3 platforms in one pass: macOS arm64 + macOS amd64, Windows, Linux
# When not building on macOS the dmg and signing are skipped; without NSIS the Windows installer is skipped (install makensis via brew/apt)
build-all:
	go tool mygo build -platform "darwin/arm64,darwin/amd64,windows/amd64,windows/arm64,linux/amd64,linux/arm64"

# Cross-compile check only, no packaging; output goes to bin/cross/<os>-<arch>/
cross:
	@set -e; for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do \
		os=$${target%/*}; arch=$${target#*/}; ext=""; \
		if [ "$$os" = windows ]; then ext=".exe"; fi; \
		echo "build $$target"; \
		mkdir -p bin/cross/$$os-$$arch; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -tags mygo_noinspector \
			-ldflags "-s -w" -o bin/cross/$$os-$$arch/godis$$ext ./cmd/godis; \
	done

test:
	go test -p 1 ./... -race

vet:
	go vet ./...
	go tool mygo vet

fmt:
	gofmt -w cmd internal

clean:
	rm -rf build bin
