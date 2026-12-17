#!/bin/sh
set -eu

image=${1:?Pass the image to smoke test.}
suffix=$$
container="transcriber-smoke-$suffix"
config_volume="transcriber-smoke-config-$suffix"
data_volume="transcriber-smoke-data-$suffix"
tmp=${TMPDIR:-/tmp}/transcriber-smoke-$suffix
mkdir -p "$tmp"

cleanup() {
    docker rm -f "$container" >/dev/null 2>&1 || true
    docker volume rm "$config_volume" "$data_volume" >/dev/null 2>&1 || true
    rm -rf "$tmp"
}
trap cleanup EXIT INT TERM

docker volume create "$config_volume" >/dev/null
docker volume create "$data_volume" >/dev/null
cid=$(docker run -d --name "$container" --read-only --network none \
    -e TRANSCRIBER_ENV_FILE=none \
    -v "$config_volume:/config" \
    -v "$data_volume:/data" \
    "$image")
printf 'started %.12s\n' "$cid"

ready=false
attempt=0
while [ "$attempt" -lt 40 ]; do
    if docker exec "$container" /transcriber-server healthcheck >/dev/null 2>&1; then
        ready=true
        break
    fi
    attempt=$((attempt + 1))
    sleep 0.25
done
if [ "$ready" != true ]; then
    docker logs "$container" >&2 2>&1 || true
    printf 'container did not become live\n' >&2
    exit 1
fi

version_output=$(docker exec "$container" /transcriber-server version)
printf '%s\n' "$version_output"
printf '%s' "$version_output" | grep -q '"version"'

mkdir -p "$tmp/config" "$tmp/licenses"
docker cp "$container:/config/config.yaml" "$tmp/config/config.yaml"
test -s "$tmp/config/config.yaml"
grep -q 'transcription:' "$tmp/config/config.yaml"

docker cp "$container:/licenses" "$tmp/licenses/copy"
test -s "$tmp/licenses/copy/go-toolchain/LICENSE"
test -s "$tmp/licenses/copy/go/go.yaml.in/yaml/v3/LICENSE"

logs=$(docker logs "$container" 2>&1)
printf '%s\n' "$logs" | grep -q 'VERSION '
printf '%s\n' "$logs" | grep -q 'listening on'
printf 'container smoke test passed\n'
