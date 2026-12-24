# Build WA Bot Desktop GPUI AppImage for Linux x86_64 using the pre-cooked
# cargo-chef builder image.
#
# Extract the built AppImage locally:
#   docker build -f desktop-gpui/Dockerfile --target export --output type=local,dest=desktop-gpui/dist .

ARG BUILDER_IMAGE=ghcr.io/aorus22/wa-bot-gpui-builder:latest
FROM ${BUILDER_IMAGE} AS builder

WORKDIR /opt/wabot-build

# Copy source into a staging dir and rsync without overwriting unchanged
# Cargo/vendor manifests so pre-cooked dependency mtimes stay intact.
COPY . /tmp/src
RUN rsync -a --delete \
      --exclude='.git' \
      --exclude='desktop-gpui/target' \
      --exclude='desktop-gpui/Cargo.toml' \
      --exclude='desktop-gpui/Cargo.lock' \
      --exclude='desktop-gpui/vendor' \
      /tmp/src/ /opt/wabot-build/ \
    && rsync -a --checksum /tmp/src/desktop-gpui/Cargo.toml /opt/wabot-build/desktop-gpui/Cargo.toml \
    && rsync -a --checksum /tmp/src/desktop-gpui/Cargo.lock /opt/wabot-build/desktop-gpui/Cargo.lock \
    && rsync -a --checksum /tmp/src/desktop-gpui/vendor/ /opt/wabot-build/desktop-gpui/vendor/ \
    && rm -rf /tmp/src

RUN ./desktop-gpui/scripts/build-appimage.sh \
    && cd desktop-gpui/dist \
    && sha256sum wa-bot_*_x86_64.AppImage > SHA256SUMS.txt

FROM scratch AS export
COPY --from=builder /opt/wabot-build/desktop-gpui/dist/wa-bot_*_x86_64.AppImage /
COPY --from=builder /opt/wabot-build/desktop-gpui/dist/SHA256SUMS.txt /
