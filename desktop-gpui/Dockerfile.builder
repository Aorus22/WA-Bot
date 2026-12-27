# Builder image for WA Bot Desktop GPUI (Linux x86_64).
# Pre-installs system GUI/AppImage dependencies, Go, Rust, cargo-chef,
# AppImage tools, Go modules, and pre-cooks Rust workspace dependencies.
#
# Build & push via GitHub Actions:
#   gh workflow run "GPUI Linux Builder Image"

FROM ubuntu:22.04 AS base

ENV DEBIAN_FRONTEND=noninteractive \
    RUSTUP_HOME=/usr/local/rustup \
    CARGO_HOME=/usr/local/cargo \
    CARGO_TARGET_DIR=/opt/cargo-target \
    GOMODCACHE=/opt/go-mod-cache \
    GOCACHE=/opt/go-build-cache \
    APPIMAGE_TOOLS_DIR=/opt/appimage-tools \
    CGO_ENABLED=1 \
    CC=clang \
    PATH="/usr/local/cargo/bin:/usr/local/go/bin:${PATH}"

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    git \
    pkg-config \
    clang \
    lld \
    cmake \
    make \
    xz-utils \
    rsync \
    file \
    patchelf \
    squashfs-tools \
    desktop-file-utils \
    libasound2-dev \
    libx11-xcb-dev \
    libssl-dev \
    libxkbcommon-x11-dev \
    libxkbcommon-dev \
    libwayland-dev \
    libvulkan-dev \
    libfontconfig1-dev \
    libxcb1-dev \
    libdbus-1-dev \
    && rm -rf /var/lib/apt/lists/*

# Go toolchain (matches core/go.mod)
ARG GO_VERSION=1.26.0
RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz" | tar -C /usr/local -xzf -

# Rust toolchain + clippy/rustfmt + cargo-chef
RUN curl -fsSL https://sh.rustup.rs | sh -s -- -y --default-toolchain stable --profile minimal \
    && rustup component add clippy rustfmt \
    && cargo install cargo-chef --locked

# Pre-download AppImage packaging tools so release builds need no network fetch
RUN mkdir -p "${APPIMAGE_TOOLS_DIR}" \
    && curl -fL --retry 5 --retry-all-errors --retry-delay 3 \
       -o "${APPIMAGE_TOOLS_DIR}/linuxdeploy-x86_64.AppImage" \
       "https://github.com/linuxdeploy/linuxdeploy/releases/download/continuous/linuxdeploy-x86_64.AppImage" \
    && curl -fL --retry 5 --retry-all-errors --retry-delay 3 \
       -o "${APPIMAGE_TOOLS_DIR}/appimagetool-x86_64.AppImage" \
       "https://github.com/AppImage/appimagetool/releases/download/continuous/appimagetool-x86_64.AppImage" \
    && chmod +x "${APPIMAGE_TOOLS_DIR}/linuxdeploy-x86_64.AppImage" "${APPIMAGE_TOOLS_DIR}/appimagetool-x86_64.AppImage"

# --- Planner stage: compute cargo-chef recipe --------------------------------
FROM base AS planner
WORKDIR /tmp/src/desktop-gpui
COPY desktop-gpui/ ./
RUN cargo chef prepare --recipe-path /tmp/recipe.json

# --- Final builder image: pre-cook Rust deps & Go modules --------------------
FROM base AS builder
WORKDIR /opt/wabot-build

# Pre-download Go modules (cached by go.mod/go.sum)
COPY core/go.mod core/go.sum ./core/
RUN cd /opt/wabot-build/core && go mod download

# Pre-warm Go build cache (stdlib + CGO go-sqlite3 + whatsmeow + all core/cmd deps)
COPY core/ ./core/
RUN cd /opt/wabot-build/core \
    && go build -trimpath -ldflags "-s -w" -o /tmp/wa-bot-backend ./cmd \
    && rm -f /tmp/wa-bot-backend

# Pre-cook Rust dependencies (release profile only; keeps builder image lean)
WORKDIR /opt/wabot-build/desktop-gpui
COPY desktop-gpui/.cargo ./.cargo
COPY desktop-gpui/vendor ./vendor
COPY --from=planner /tmp/recipe.json ./recipe.json
RUN cargo chef cook --release --locked --recipe-path recipe.json \
    && rm -f recipe.json

WORKDIR /opt/wabot-build
