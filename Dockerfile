# syntax=docker/dockerfile:1

# Base images are pinned by digest (of the multi-arch index) so a rebuild
# gets the same bytes; Dependabot proposes digest updates.

# ---- build ----
# Runs on the build machine's platform and cross-compiles the Go binary to
# the target's (CI publishes linux/amd64). The run stage below still runs
# apt-get on the target platform, so building for another architecture
# (an amd64 image on an arm64 Mac) needs QEMU emulation for that stage.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
COPY go.mod go.sum ./
# Cache mounts keep the module and build caches between builds on the same
# builder; they are not part of the image.
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=docker
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/pitbox ./cmd/pitbox

# ---- run ----
# Photos are shrunk by the libvips command line tools, so the image is a
# slim Debian with libvips-tools instead of distroless. libheif's HEVC
# decoder (HEIC photos) is only a recommendation, so it's named here; the
# JPEG, PNG, WebP and GIF loaders are part of libvips.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
LABEL org.opencontainers.image.title="Pitbox" \
      org.opencontainers.image.description="Pitbox, a Parts & Inventory Tracker: garage stock, service kits and shopping list for your vehicles" \
      org.opencontainers.image.source="https://github.com/sunny-azu-red/pitbox-app" \
      org.opencontainers.image.licenses="MIT"
# CI sets this to a new value on every run. A RUN after a changed ARG misses
# the build cache, so the apt-get upgrade below really runs and the image
# gets Debian's latest security fixes; otherwise the cached layer would keep
# the packages from the first build until the base digest moves, and the
# image scan would fail on every fix Debian ships in between.
ARG APT_REFRESH
RUN apt-get update \
 && apt-get upgrade -y --no-install-recommends \
 && apt-get install -y --no-install-recommends libvips-tools libheif-plugin-libde265 ca-certificates tzdata \
 && rm -rf /var/lib/apt/lists/* /var/cache/apt/archives/* /var/log/apt /var/log/dpkg.log \
 # A file, not a symlink into zoneinfo: compose mounts the host's
 # /etc/localtime over it, which must not replace the UTC zone file.
 && cp --remove-destination /usr/share/zoneinfo/Etc/UTC /etc/localtime \
 && groupadd --system --gid 65532 nonroot \
 && useradd --system --uid 65532 --gid nonroot --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin nonroot \
 && vips --version
COPY --from=build /out/pitbox /pitbox
ENV HOST=0.0.0.0 PORT=8080
EXPOSE 8080
USER nonroot:nonroot
# The binary checks its own /healthz (no curl needed).
HEALTHCHECK --interval=30s --timeout=10s --start-period=30s --start-interval=2s --retries=3 \
    CMD ["/pitbox", "-healthcheck"]
ENTRYPOINT ["/pitbox"]
