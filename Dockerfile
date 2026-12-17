FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local

COPY go.mod go.sum ./
RUN go mod download
COPY . .

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
ARG TARGETOS
ARG TARGETARCH
RUN GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build -trimpath -ldflags "-s -w \
    -X github.com/jeeftor/transcribe/internal/buildinfo.Version=${VERSION} \
    -X github.com/jeeftor/transcribe/internal/buildinfo.Commit=${COMMIT} \
    -X github.com/jeeftor/transcribe/internal/buildinfo.Date=${BUILD_DATE}" \
    -o /out/transcribe-server ./cmd/transcribe-server
RUN sh scripts/runtime-licenses.sh /out/licenses
# Docker copies these directory permissions into fresh named volumes.
RUN mkdir -p /out/volume-seed/config /out/volume-seed/data \
    && chmod 0700 /out/volume-seed/config /out/volume-seed/data

FROM scratch
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
LABEL org.opencontainers.image.title="Transcribe" \
      org.opencontainers.image.description="Self-hosted audiobook transcription server" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.source="https://github.com/jeeftor/transcribe" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.licenses="MIT"

COPY --from=build /out/transcribe-server /transcribe-server
COPY --from=build /out/licenses /licenses
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY LICENSE /
COPY --from=build --chown=10001:10001 /out/volume-seed/ /
VOLUME ["/config", "/data"]
EXPOSE 8087
USER 10001:10001
ENV TRANSCRIBE_CONFIG=/config/config.yaml
ENTRYPOINT ["/transcribe-server"]
HEALTHCHECK --interval=30s --timeout=3s CMD ["/transcribe-server", "healthcheck"]
