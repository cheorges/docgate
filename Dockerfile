# syntax=docker/dockerfile:1

# The build runs on the builder's own platform and Go cross-compiles, so a multi-platform
# image needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/docgate ./cmd/docgate \
 && mkdir -p /out/data

# distroless has no shell and no package manager; nonroot runs as UID 65532.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/docgate /docgate
# The data directory must belong to the user the program runs as, also in a fresh volume.
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
ENV LISTEN_ADDR=:8080 DATA_DIR=/data
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 CMD ["/docgate", "healthcheck"]
ENTRYPOINT ["/docgate"]
