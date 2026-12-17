# kenduri container image: static Go binary on distroless, runs as non-root.
#
#   docker build -t kenduri .
#   docker run --rm -p 127.0.0.1:8080:8080 -v kenduri-data:/data \
#     -e KENDURI_HOST_PASSWORD kenduri -seed
#
# The host password is read from the environment at run time; nothing secret is
# baked into the image. The SQLite database lives on the /data volume.

FROM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
# Pure-Go SQLite (modernc.org/sqlite), so no C compiler: a fully static binary.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/kenduri ./cmd/kenduri \
 && mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/kenduri /kenduri
# An empty /data owned by the nonroot user, so a new named volume is writable.
COPY --from=build --chown=65532:65532 /out/data /data
VOLUME ["/data"]
USER 65532:65532
EXPOSE 8080
# Listen on all interfaces inside the container; publish the port on 127.0.0.1
# (or behind an HTTPS proxy with -secure-cookie). Extra arguments are appended,
# and a repeated flag wins, e.g. `-seed`, `-base-url https://x`, `-secure-cookie`.
ENTRYPOINT ["/kenduri", "-addr", "0.0.0.0:8080", "-db", "/data/kenduri.db"]
# The image has no curl or shell, so the binary checks itself: -healthcheck
# asks GET /healthz on 127.0.0.1:8080 and exits 0 or 1. If the port is changed
# with a repeated -addr, override this check too.
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 CMD ["/kenduri", "-healthcheck"]
