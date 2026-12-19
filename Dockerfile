# syntax=docker/dockerfile:1

# The build runs on the builder's own platform and Go cross-compiles, so a multi-platform
# image needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
# Shown on /_info; the CI sets them, a local build keeps the defaults. Declared here, after
# the module download, so a new commit does not invalidate the earlier layers.
ARG VERSION=dev COMMIT= BUILD_DATE=
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath \
      -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" \
      -o /out/docgate ./cmd/docgate \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" \
      -o /out/github-mock ./cmd/github-mock \
 && mkdir -p /out/data

# The GitHub mock of the local demo (demo/compose.yaml builds this target). The last stage
# below stays the default target: the docgate image.
FROM gcr.io/distroless/static-debian12:nonroot AS github-mock
COPY --from=build /out/github-mock /github-mock
USER 65532:65532
EXPOSE 8081
ENTRYPOINT ["/github-mock"]

# distroless has no shell and no package manager; nonroot runs as UID 65532.
FROM gcr.io/distroless/static-debian12:nonroot AS docgate
COPY --from=build /out/docgate /docgate
# The data directory must belong to the user the program runs as, also in a fresh volume.
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
ENV LISTEN_ADDR=:8080 DATA_DIR=/data
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 CMD ["/docgate", "healthcheck"]
ENTRYPOINT ["/docgate"]
