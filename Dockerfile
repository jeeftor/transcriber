FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/transcribe-server ./cmd/transcribe-server

FROM alpine:3.21
RUN adduser -D -H -u 10001 transcribe && mkdir -p /data && chown transcribe:transcribe /data
COPY --from=build /out/transcribe-server /usr/local/bin/transcribe-server
USER transcribe
VOLUME /data
EXPOSE 8087
ENV LISTEN_ADDR=:8087 \
    DATA_DIR=/data \
    WHISPER_ENDPOINT=http://localhost:13305 \
    WHISPER_MODEL=Whisper-Large-v3-Turbo
ENTRYPOINT ["/usr/local/bin/transcribe-server"]
