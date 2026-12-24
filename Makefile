# WA Bot — build & dev tasks (Linux / macOS / Windows)
# Jalankan dari root repo (`make` untuk daftar target).
#
# Catatan:
#   - Backend Go ada di core/ dan memakai mattn/go-sqlite3 (butuh gcc/CGO).
#   - Desktop GPUI (Linux): butuh alsa, libx11, libxkbcommon.
#   - Desktop GPUI (Windows): butuh target x86_64-pc-windows-gnu atau MSVC.

.DEFAULT_GOAL := help

ifeq ($(OS),Windows_NT)
    HOST_OS := windows
    SHELL := cmd.exe
    .SHELLFLAGS := /D /C
    EXE_EXT := .exe
    COPY_FRONTEND = powershell -NoProfile -ExecutionPolicy Bypass -Command "New-Item -ItemType Directory -Force -Path 'frontend' | Out-Null; if (Test-Path 'frontend/dist') { Remove-Item -Recurse -Force 'frontend/dist' }; Copy-Item -Recurse 'web/dist' 'frontend/dist'"
    NPM_INSTALL_WEB = cd /D web && npm install
    NPM_INSTALL_DESKTOP = cd /D desktop && npm install
    NPM_BUILD_WEB = cd /D web && npm run build
    NPM_BUILD_ELECTRON = cd /D desktop && npm run build:win -- --config.directories.output=../compiled/electron
    BUILD_CORE = cd /D core && go build -trimpath -ldflags "-s -w" -o ../wa-bot-backend$(EXE_EXT) ./cmd/api
    DOWNLOAD_CORE = cd /D core && go mod download
    TEST_CORE = cd /D core && go test ./...
    BUILD_GPUI_WINDOWS = powershell -NoProfile -ExecutionPolicy Bypass -File "desktop-gpui/scripts/build-windows.ps1"
else
    UNAME_S := $(shell uname -s 2>/dev/null)
    HOST_OS := $(if $(filter Darwin,$(UNAME_S)),darwin,linux)
    EXE_EXT :=
    COPY_FRONTEND = mkdir -p frontend && rm -rf frontend/dist && cp -r web/dist frontend/dist
    ELECTRON_BUILD_SCRIPT := $(if $(filter darwin,$(HOST_OS)),build:mac,build:linux)
    NPM_INSTALL_WEB = cd web && npm install
    NPM_INSTALL_DESKTOP = cd desktop && npm install
    NPM_BUILD_WEB = cd web && npm run build
    NPM_BUILD_ELECTRON = cd desktop && npm run $(ELECTRON_BUILD_SCRIPT) -- --config.directories.output=../compiled/electron
    BUILD_CORE = cd core && go build -trimpath -ldflags "-s -w" -o ../wa-bot-backend$(EXE_EXT) ./cmd/api
    DOWNLOAD_CORE = cd core && go mod download
    TEST_CORE = cd core && go test ./...
    BUILD_GPUI_WINDOWS = bash desktop-gpui/scripts/build-windows.sh
endif

BUILD_GPUI_LINUX = bash desktop-gpui/scripts/build-linux.sh
BUILD_GPUI_APPIMAGE = bash desktop-gpui/scripts/build-appimage.sh

.PHONY: help install install-electron be test-be fe dist-fe \
	desktop-electron gpui-linux gpui-windows gpui-appimage gpui-check \
	docker-up docker-down docker-dev

help:
	@echo "Target yang tersedia:"
	@echo "  make install          - install dependency FE, Electron, dan Go (core/)"
	@echo "  make install-electron - install dependency ke desktop/node_modules"
	@echo "  make be               - build backend Go -> wa-bot-backend$(EXE_EXT)"
	@echo "  make test-be          - jalankan test backend Go di core/"
	@echo "  make fe               - build frontend React -> web/dist dan frontend/dist"
	@echo "  make desktop-electron - build aplikasi Electron -> compiled/electron"
	@echo "  make gpui-check       - cargo check workspace desktop-gpui/"
	@echo "  make gpui-linux       - build rilis desktop GPUI Linux -> compiled/gpui-linux"
	@echo "  make gpui-windows     - build rilis desktop GPUI Windows -> compiled/gpui-windows"
	@echo "  make gpui-appimage    - build AppImage desktop GPUI Linux"
	@echo "  make docker-up        - jalankan stack produksi (docker-compose.yml)"
	@echo "  make docker-down      - hentikan stack produksi"
	@echo "  make docker-dev       - jalankan stack dev (docker-compose.dev.yml)"

# --- Dependencies -----------------------------------------------------------
install:
	$(NPM_INSTALL_WEB)
	$(MAKE) install-electron
	$(DOWNLOAD_CORE)

install-electron:
	$(NPM_INSTALL_DESKTOP)

# --- Backend (Go: core/) ----------------------------------------------------
be:
	$(BUILD_CORE)
	@echo Hasil: wa-bot-backend$(EXE_EXT)

test-be:
	$(TEST_CORE)

# --- Frontend (React: web/) -------------------------------------------------
fe:
	$(NPM_BUILD_WEB)
	$(COPY_FRONTEND)
	@echo Hasil FE siap: web/dist dan frontend/dist

dist-fe: fe

# --- Desktop ----------------------------------------------------------------
desktop-electron: be fe
	$(NPM_BUILD_ELECTRON)
	@echo Hasil Electron siap: compiled/electron

gpui-check:
	cargo check -j 3 --manifest-path desktop-gpui/Cargo.toml -p wabot

gpui-linux:
	$(BUILD_GPUI_LINUX)

gpui-windows:
	$(BUILD_GPUI_WINDOWS)

gpui-appimage:
	$(BUILD_GPUI_APPIMAGE)

# --- Docker -----------------------------------------------------------------
docker-up:
	docker compose up -d --build

docker-down:
	docker compose down

docker-dev:
	docker compose -f docker-compose.dev.yml up -d
