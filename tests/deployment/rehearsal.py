"""Run a disposable Audiobookshelf and CPU Whisper installation against Transcriber."""

import contextlib
import http.server
import json
import os
import secrets
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request
import wave
from collections.abc import Callable, Iterator
from pathlib import Path
from typing import Any

ABS_IMAGE = "ghcr.io/advplyr/audiobookshelf@sha256:2a75a62a6f03133ec03a9464f925269fb97c9ccc2d044a469641d79297cf10ed"
WHISPER_IMAGE = "ghcr.io/speaches-ai/speaches@sha256:21e3df06d842fb7802ab470dd77c25f0e8c0d22950e8d8c6ae886e851af53ef8"
MODEL = "Systran/faster-whisper-tiny.en"


def docker(*args: str) -> str:
    """Run Docker against the current test runner and return standard output."""
    return subprocess.check_output(("docker", *args), text=True).strip()


def request(url: str, body: dict[str, Any] | None = None, token: str = "", timeout: int = 10) -> dict[str, Any]:
    """Read JSON or post JSON to the isolated test installation."""
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    data = None if body is None else json.dumps(body).encode()
    with urllib.request.urlopen(urllib.request.Request(url, data, headers), timeout=timeout) as response:
        raw = response.read()
        return json.loads(raw) if raw and response.headers.get_content_type() == "application/json" else {}


def wait_for(check: Callable[[], Any], seconds: int, description: str) -> Any:
    """Poll readiness and include the last upstream error when time runs out."""
    deadline = time.monotonic() + seconds
    last_error = None
    while time.monotonic() < deadline:
        try:
            result = check()
            if result:
                return result
        except (OSError, ValueError) as error:
            last_error = error
        time.sleep(1)
    raise RuntimeError(f"Timed out waiting for {description}: {last_error}")


def make_audio(root: Path) -> None:
    """Generate speech with silence between three independent chunks."""
    clip = root / "speech.wav"
    subprocess.run(
        ("espeak-ng", "-w", str(clip), "This is a generated audiobook fixture. "
         "The library test checks that this spoken sentence appears in the transcript."),
        check=True,
    )
    with wave.open(str(clip)) as source:
        params = source.getparams()
        speech = source.readframes(params.nframes)
    book = root / "library" / "Generated Audiobook"
    book.mkdir(parents=True)
    with wave.open(str(book / "Generated Audiobook.wav"), "wb") as target:
        target.setparams(params)
        for _ in range(3):
            target.writeframes(speech)
            target.writeframes(bytes((params.framerate * 60 - params.nframes) * params.sampwidth))


@contextlib.contextmanager
def container(name: str, image: str, port: int, *options: str) -> Iterator[str]:
    """Bind a new container to loopback and always remove its anonymous volumes."""
    docker("run", "-d", "--name", name, "-p", f"127.0.0.1::{port}", *options, image)
    try:
        yield "http://" + docker("port", name, f"{port}/tcp").splitlines()[0]
    except Exception:
        subprocess.run(("docker", "logs", "--tail", "30", name), check=False)
        raise
    finally:
        docker("rm", "-fv", name)


@contextlib.contextmanager
def paused_whisper(upstream: str) -> Iterator[tuple[str, threading.Event]]:
    """Pause the first attempt at chunk two while forwarding all other audio to Whisper."""
    paused = threading.Event()
    unblock = threading.Event()
    count = 0

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self) -> None:
            """Report that the rehearsal upstream is ready."""
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"{}")

        def do_POST(self) -> None:
            """Pass multipart bytes through unchanged to the real inference service."""
            nonlocal count
            data = self.rfile.read(int(self.headers["Content-Length"]))
            count += 1
            if count == 2:
                paused.set()
                unblock.wait(60)
                return
            upstream_request = urllib.request.Request(
                upstream + self.path, data, {"Content-Type": self.headers["Content-Type"]},
            )
            try:
                response = urllib.request.urlopen(upstream_request, timeout=180)
            except urllib.error.HTTPError as error:
                response = error
            with response:
                raw = response.read()
                self.send_response(response.status)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(raw)

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        yield f"http://127.0.0.1:{server.server_port}", paused
    finally:
        unblock.set()
        server.shutdown()
        server.server_close()


@contextlib.contextmanager
def transcriber(binary: Path, root: Path, abs_url: str, token: str, whisper: str) -> Iterator[str]:
    """Start Transcriber with the same disposable store on each restart."""
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    address = f"127.0.0.1:{port}"
    server = subprocess.Popen((str(binary),), env={
        **os.environ, "LISTEN_ADDR": address, "DATA_DIR": str(root / "data"),
        "TRANSCRIBER_CONFIG": str(root / "config.yaml"), "TRANSCRIBER_ENV_FILE": "none",
        "ABS_SERVER": abs_url, "ABS_API_KEY": token, "ABS_LIBRARY_ROOTS": str(root / "library"),
        "ABS_PATH_MAP": f"/audiobooks={root / 'library'}", "WHISPER_ENDPOINT": whisper,
        "WHISPER_MODEL": MODEL, "CHUNKING_ENABLED": "true", "CHUNK_CONCURRENCY": "1",
        "CHUNK_TARGET_DURATION": "1m", "CHUNK_MIN_FILE_DURATION": "1m",
    })
    try:
        base = f"http://{address}"
        wait_for(lambda: request(base + "/healthz").get("status") == "ok", 30, "Transcriber health")
        yield base
    finally:
        server.terminate()
        try:
            server.wait(timeout=20)
        except subprocess.TimeoutExpired:
            server.kill()
            server.wait(timeout=5)


def rehearse(binary: Path, root: Path, abs_url: str, whisper_url: str) -> None:
    """Index generated audio, resume an interrupted job, publish, and confirm coverage."""
    wait_for(lambda: request(abs_url + "/status"), 90, "Audiobookshelf")
    login = {"username": "rehearsal", "password": secrets.token_urlsafe(24)}
    request(abs_url + "/init", {"newRoot": login})
    user = request(abs_url + "/login", login)["user"]
    token = user.get("accessToken") or user["token"]
    library = request(abs_url + "/api/libraries", {
        "name": "Fixture Audiobooks", "folders": [{"fullPath": "/audiobooks"}],
        "mediaType": "book", "icon": "audiobookshelf", "provider": "openlibrary",
    }, token)
    items = f"{abs_url}/api/libraries/{library['id']}/items"
    request(f"{abs_url}/api/libraries/{library['id']}/scan", {}, token)
    selected = wait_for(lambda: request(items, token=token).get("results"), 90, "the generated audiobook")
    item_id = selected[0]["id"]
    wait_for(lambda: request(whisper_url + "/v1/models"), 120, "CPU Whisper")
    request(f"{whisper_url}/v1/models/{MODEL}", {}, timeout=180)
    with paused_whisper(whisper_url) as (proxy, paused):
        with transcriber(binary, root, abs_url, token, proxy) as base:
            job = request(f"{base}/api/abs/items/{item_id}/transcribe", {})
            job_id = job["id"]

            def first_chunk_done() -> bool:
                """Surface transcription failures immediately while waiting for the pause."""
                details = request(f"{base}/api/jobs/{job_id}")
                if details["status"] in {"failed", "canceled", "complete"} and not paused.is_set():
                    raise RuntimeError(f"Second Whisper request never started: {details}")
                return paused.is_set()

            wait_for(first_chunk_done, 240, "the second Whisper request")
        with transcriber(binary, root, abs_url, token, proxy) as base:
            job_url = f"{base}/api/jobs/{job_id}"

            def terminal_job() -> dict[str, Any] | None:
                """Return the job when a worker has reached a terminal state."""
                current = request(job_url)
                return current if current["status"] in {"complete", "failed", "canceled"} else None

            finished = wait_for(terminal_job, 240, "resumed transcription")
            assert finished["status"] == "complete", finished
            assert finished["segment_count"] > 0, finished
            assert any(e["stage"] == "chunk-resume" for e in finished["events"]), finished
            result = request(job_url + "/publish", {"scan": True}, timeout=45)
            assert result["status"] == "complete" and not result.get("scan_error"), result
            sidecars = root / "library" / "Generated Audiobook"
            assert "-->" in (sidecars / "Generated Audiobook.vtt").read_text()
            def has_visible_sidecars() -> bool:
                """Check that Audiobookshelf indexed both published artifacts."""
                item = request(f"{abs_url}/api/items/{item_id}?expanded=1", token=token)
                names = {entry["metadata"]["filename"] for entry in item.get("libraryFiles", [])}
                return {"Generated Audiobook.vtt", "Generated Audiobook.srt"} <= names

            wait_for(has_visible_sidecars, 60, "Audiobookshelf sidecar indexing")
    print("Whisper generated timed text, Transcriber resumed a saved chunk after restart, and Audiobookshelf accepted sidecar publication.")


def main() -> None:
    """Run the rehearsal with temporary services and test-only audio."""
    binary = Path(sys.argv[1]).resolve()
    with tempfile.TemporaryDirectory(prefix="transcriber-rehearsal-") as directory:
        root = Path(directory)
        make_audio(root)
        suffix = secrets.token_hex(6)
        with container(f"transcriber-abs-{suffix}", ABS_IMAGE, 80,
                       "-v", f"{root / 'library'}:/audiobooks:ro", "-v", "/config", "-v", "/metadata") as abs_url:
            with container(f"transcriber-whisper-{suffix}", WHISPER_IMAGE, 8000) as whisper_url:
                rehearse(binary, root, abs_url, whisper_url)


if __name__ == "__main__":
    main()
