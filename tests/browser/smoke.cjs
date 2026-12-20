const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { once } = require('node:events');
const fs = require('node:fs/promises');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { setTimeout: delay } = require('node:timers/promises');
const { chromium } = require(process.env.TRANSCRIBER_PLAYWRIGHT_MODULE || 'playwright');

async function listen(server) {
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  return server.address().port;
}

async function waitForHTTP(url) {
  for (let attempt = 0; attempt < 80; attempt++) {
    try {
      if ((await fetch(url)).ok) return;
    } catch {
      // The binary can take a moment to open its store and listener.
    }
    await delay(125);
  }
  throw new Error(`Server did not become ready at ${url}`);
}

function fixtureWAV() {
  const buffer = Buffer.alloc(44 + 6 * 16000 * 2);
  buffer.write('RIFF', 0);
  buffer.writeUInt32LE(buffer.length - 8, 4);
  buffer.write('WAVEfmt ', 8);
  buffer.writeUInt32LE(16, 16);
  buffer.writeUInt16LE(1, 20);
  buffer.writeUInt16LE(1, 22);
  buffer.writeUInt32LE(16000, 24);
  buffer.writeUInt32LE(32000, 28);
  buffer.writeUInt16LE(2, 32);
  buffer.writeUInt16LE(16, 34);
  buffer.write('data', 36);
  buffer.writeUInt32LE(buffer.length - 44, 40);
  return buffer;
}

async function main() {
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'transcriber-browser-'));
  const binary = path.resolve(process.argv[2] || './transcriber-server');
  const library = path.join(dir, 'library');
  const config = path.join(dir, 'config.yaml');
  const data = path.join(dir, 'data');
  await fs.mkdir(library);
  const audioPath = path.join(library, 'Fixture.wav');
  const audio = fixtureWAV();
  await fs.writeFile(audioPath, audio);
  await fs.writeFile(path.join(library, 'Fixture.cue'), 'TRACK 1 AUDIO\n  TITLE "Opening"\n  INDEX 01 00:00:00\nTRACK 2 AUDIO\n  TITLE "Ending"\n  INDEX 01 00:03:00\n');
  const metadata = { title: 'Fixture Book', authorName: 'Fixture Author', asin: 'B00000000X' };
  const book = { id: 'audio', libraryId: 'audio-library', media: {
    metadata, duration: 6, numAudioFiles: 1,
    audioFiles: [{ ino: 'audio-file', index: 1, duration: 6, metadata: { filename: 'Fixture.wav', path: audioPath, size: audio.length } }],
    chapters: [{ id: 0, title: 'Original chapter', start: 0, end: 6 }],
  } };
  const ebook = { id: 'ebook', libraryId: 'book-library', media: {
    metadata, ebookFile: { ino: 'ebook-file', metadata: { filename: 'Fixture.epub' } },
  } };
  const cover = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jR4wAAAAASUVORK5CYII=', 'base64');
  let firstRequestStarted;
  let firstRequestClosed;
  const transcriptionStarted = new Promise(resolve => { firstRequestStarted = resolve; });
  const transcriptionCanceled = new Promise(resolve => { firstRequestClosed = resolve; });
  const fixtureEPUB = Buffer.from('UEsDBBQAAAAAAAAAIQBvYassFAAAABQAAAAIAAAAbWltZXR5cGVhcHBsaWNhdGlvbi9lcHViK3ppcFBLAwQUAAAAAAAqQJRdm42qONwAAADcAAAAFgAAAE1FVEEtSU5GL2NvbnRhaW5lci54bWw8P3htbCB2ZXJzaW9uPSIxLjAiPz4KPGNvbnRhaW5lciB2ZXJzaW9uPSIxLjAiIHhtbG5zPSJ1cm46b2FzaXM6bmFtZXM6dGM6b3BlbmRvY3VtZW50OnhtbG5zOmNvbnRhaW5lciI+CiAgPHJvb3RmaWxlcz48cm9vdGZpbGUgZnVsbC1wYXRoPSJjb250ZW50Lm9wZiIgbWVkaWEtdHlwZT0iYXBwbGljYXRpb24vb2VicHMtcGFja2FnZSt4bWwiLz48L3Jvb3RmaWxlcz4KPC9jb250YWluZXI+UEsDBBQAAAAAACpAlF2+s1v24QEAAOEBAAALAAAAY29udGVudC5vcGY8P3htbCB2ZXJzaW9uPSIxLjAiPz4KPHBhY2thZ2UgeG1sbnM9Imh0dHA6Ly93d3cuaWRwZi5vcmcvMjAwNy9vcGYiIHVuaXF1ZS1pZGVudGlmaWVyPSJpZCIgdmVyc2lvbj0iMi4wIj4KICA8bWV0YWRhdGEgeG1sbnM6ZGM9Imh0dHA6Ly9wdXJsLm9yZy9kYy9lbGVtZW50cy8xLjEvIj4KICAgIDxkYzp0aXRsZT5GaXh0dXJlIEJvb2s8L2RjOnRpdGxlPjxkYzpjcmVhdG9yPkZpeHR1cmUgQXV0aG9yPC9kYzpjcmVhdG9yPgogICAgPGRjOmlkZW50aWZpZXIgaWQ9ImlkIj5maXh0dXJlPC9kYzppZGVudGlmaWVyPjxkYzpsYW5ndWFnZT5lbjwvZGM6bGFuZ3VhZ2U+CiAgPC9tZXRhZGF0YT4KICA8bWFuaWZlc3Q+PGl0ZW0gaWQ9ImNoMSIgaHJlZj0iY2hhcHRlcjEueGh0bWwiIG1lZGlhLXR5cGU9ImFwcGxpY2F0aW9uL3hodG1sK3htbCIvPjwvbWFuaWZlc3Q+CiAgPHNwaW5lPjxpdGVtcmVmIGlkcmVmPSJjaDEiLz48L3NwaW5lPgo8L3BhY2thZ2U+UEsDBBQAAAAAACpAlF31a7gK4gMAAOIDAAAOAAAAY2hhcHRlcjEueGh0bWw8P3htbCB2ZXJzaW9uPSIxLjAiPz4KPGh0bWwgeG1sbnM9Imh0dHA6Ly93d3cudzMub3JnLzE5OTkveGh0bWwiPjxoZWFkPjx0aXRsZT5jMTwvdGl0bGU+PC9oZWFkPjxib2R5PjxwPnRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgd2FzIHJlYWQgYWxvdWQuIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgY29udGludWVkLiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IHdhcyByZWFkIGFsb3VkLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IGNvbnRpbnVlZC4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbi4gdGhlIGZpeHR1cmUgdHJhbnNjcmlwdCB3YXMgcmVhZCBhbG91ZC4gdGhlIGZpeHR1cmUgdHJhbnNjcmlwdCBjb250aW51ZWQuIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4uIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgd2FzIHJlYWQgYWxvdWQuIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgY29udGludWVkLiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IHdhcyByZWFkIGFsb3VkLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IGNvbnRpbnVlZC4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbi4gdGhlIGZpeHR1cmUgdHJhbnNjcmlwdCB3YXMgcmVhZCBhbG91ZC4gdGhlIGZpeHR1cmUgdHJhbnNjcmlwdCBjb250aW51ZWQuIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4uIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgd2FzIHJlYWQgYWxvdWQuIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgY29udGludWVkLiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IHdhcyByZWFkIGFsb3VkLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IGNvbnRpbnVlZC4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbi4gPC9wPjwvYm9keT48L2h0bWw+UEsBAhQDFAAAAAAAAAAhAG9hqywUAAAAFAAAAAgAAAAAAAAAAAAAAIABAAAAAG1pbWV0eXBlUEsBAhQDFAAAAAAAKkCUXZuNqjjcAAAA3AAAABYAAAAAAAAAAAAAAIABOgAAAE1FVEEtSU5GL2NvbnRhaW5lci54bWxQSwECFAMUAAAAAAAqQJRdvrNb9uEBAADhAQAACwAAAAAAAAAAAAAAgAFKAQAAY29udGVudC5vcGZQSwECFAMUAAAAAAAqQJRd9Wu4CuIDAADiAwAADgAAAAAAAAAAAAAAgAFUAwAAY2hhcHRlcjEueGh0bWxQSwUGAAAAAAQABADvAAAAYgcAAAAA', 'base64');
  const fixtureEPUB2 = Buffer.from('UEsDBBQAAAAAAAAAIQBvYassFAAAABQAAAAIAAAAbWltZXR5cGVhcHBsaWNhdGlvbi9lcHViK3ppcFBLAwQUAAAAAAB3TJRdm42qONwAAADcAAAAFgAAAE1FVEEtSU5GL2NvbnRhaW5lci54bWw8P3htbCB2ZXJzaW9uPSIxLjAiPz4KPGNvbnRhaW5lciB2ZXJzaW9uPSIxLjAiIHhtbG5zPSJ1cm46b2FzaXM6bmFtZXM6dGM6b3BlbmRvY3VtZW50OnhtbG5zOmNvbnRhaW5lciI+CiAgPHJvb3RmaWxlcz48cm9vdGZpbGUgZnVsbC1wYXRoPSJjb250ZW50Lm9wZiIgbWVkaWEtdHlwZT0iYXBwbGljYXRpb24vb2VicHMtcGFja2FnZSt4bWwiLz48L3Jvb3RmaWxlcz4KPC9jb250YWluZXI+UEsDBBQAAAAAAHdMlF2+s1v24QEAAOEBAAALAAAAY29udGVudC5vcGY8P3htbCB2ZXJzaW9uPSIxLjAiPz4KPHBhY2thZ2UgeG1sbnM9Imh0dHA6Ly93d3cuaWRwZi5vcmcvMjAwNy9vcGYiIHVuaXF1ZS1pZGVudGlmaWVyPSJpZCIgdmVyc2lvbj0iMi4wIj4KICA8bWV0YWRhdGEgeG1sbnM6ZGM9Imh0dHA6Ly9wdXJsLm9yZy9kYy9lbGVtZW50cy8xLjEvIj4KICAgIDxkYzp0aXRsZT5GaXh0dXJlIEJvb2s8L2RjOnRpdGxlPjxkYzpjcmVhdG9yPkZpeHR1cmUgQXV0aG9yPC9kYzpjcmVhdG9yPgogICAgPGRjOmlkZW50aWZpZXIgaWQ9ImlkIj5maXh0dXJlPC9kYzppZGVudGlmaWVyPjxkYzpsYW5ndWFnZT5lbjwvZGM6bGFuZ3VhZ2U+CiAgPC9tZXRhZGF0YT4KICA8bWFuaWZlc3Q+PGl0ZW0gaWQ9ImNoMSIgaHJlZj0iY2hhcHRlcjEueGh0bWwiIG1lZGlhLXR5cGU9ImFwcGxpY2F0aW9uL3hodG1sK3htbCIvPjwvbWFuaWZlc3Q+CiAgPHNwaW5lPjxpdGVtcmVmIGlkcmVmPSJjaDEiLz48L3NwaW5lPgo8L3BhY2thZ2U+UEsDBBQAAAAAAHdMlF1IeauxegUAAHoFAAAOAAAAY2hhcHRlcjEueGh0bWw8P3htbCB2ZXJzaW9uPSIxLjAiPz4KPGh0bWwgeG1sbnM9Imh0dHA6Ly93d3cudzMub3JnLzE5OTkveGh0bWwiPjxoZWFkPjx0aXRsZT5jMTwvdGl0bGU+PC9oZWFkPjxib2R5PjxwPnRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgd2FzIHJlYWQgYWxvdWQuIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgY29udGludWVkLiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IHdhcyByZWFkIGFsb3VkLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IGNvbnRpbnVlZC4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbi4gdGhlIGZpeHR1cmUgdHJhbnNjcmlwdCB3YXMgcmVhZCBhbG91ZC4gdGhlIGZpeHR1cmUgdHJhbnNjcmlwdCBjb250aW51ZWQuIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4uIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgd2FzIHJlYWQgYWxvdWQuIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgY29udGludWVkLiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IHdhcyByZWFkIGFsb3VkLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IGNvbnRpbnVlZC4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbi4gdGhlIGZpeHR1cmUgdHJhbnNjcmlwdCB3YXMgcmVhZCBhbG91ZC4gdGhlIGZpeHR1cmUgdHJhbnNjcmlwdCBjb250aW51ZWQuIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4uIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgd2FzIHJlYWQgYWxvdWQuIHRoZSBmaXh0dXJlIHRyYW5zY3JpcHQgY29udGludWVkLiBLaXZyaW4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IHdhcyByZWFkIGFsb3VkLiB0aGUgZml4dHVyZSB0cmFuc2NyaXB0IGNvbnRpbnVlZC4gS2l2cmluIEtpdnJpbiBLaXZyaW4gS2l2cmluIEtpdnJpbi4gRHVud29ydGh5IER1bndvcnRoeSBEdW53b3J0aHkgRHVud29ydGh5IER1bndvcnRoeS4gRHVud29ydGh5IER1bndvcnRoeSBEdW53b3J0aHkgRHVud29ydGh5IER1bndvcnRoeS4gRHVud29ydGh5IER1bndvcnRoeSBEdW53b3J0aHkgRHVud29ydGh5IER1bndvcnRoeS4gRHVud29ydGh5IER1bndvcnRoeSBEdW53b3J0aHkgRHVud29ydGh5IER1bndvcnRoeS4gRHVud29ydGh5IER1bndvcnRoeSBEdW53b3J0aHkgRHVud29ydGh5IER1bndvcnRoeS4gRHVud29ydGh5IER1bndvcnRoeSBEdW53b3J0aHkgRHVud29ydGh5IER1bndvcnRoeS4gRHVud29ydGh5IER1bndvcnRoeSBEdW53b3J0aHkgRHVud29ydGh5IER1bndvcnRoeS4gRHVud29ydGh5IER1bndvcnRoeSBEdW53b3J0aHkgRHVud29ydGh5IER1bndvcnRoeS4gPC9wPjwvYm9keT48L2h0bWw+UEsBAhQDFAAAAAAAAAAhAG9hqywUAAAAFAAAAAgAAAAAAAAAAAAAAIABAAAAAG1pbWV0eXBlUEsBAhQDFAAAAAAAd0yUXZuNqjjcAAAA3AAAABYAAAAAAAAAAAAAAIABOgAAAE1FVEEtSU5GL2NvbnRhaW5lci54bWxQSwECFAMUAAAAAAB3TJRdvrNb9uEBAADhAQAACwAAAAAAAAAAAAAAgAFKAQAAY29udGVudC5vcGZQSwECFAMUAAAAAAB3TJRdSHmrsXoFAAB6BQAADgAAAAAAAAAAAAAAgAFUAwAAY2hhcHRlcjEueGh0bWxQSwUGAAAAAAQABADvAAAA+ggAAAAA', 'base64');
  let servedEPUB;
  let transcriptionRequests = 0;
  let publishedChapters;
  const fixture = http.createServer(async (req, res) => {
    const pathname = new URL(req.url, 'http://localhost').pathname;
    const send = payload => res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify(payload));
    if (pathname === '/v1/audio/transcriptions') {
      for await (const _ of req) { /* Drain the uploaded fixture. */ }
      transcriptionRequests++;
      if (transcriptionRequests === 1) {
        res.once('close', firstRequestClosed);
        firstRequestStarted();
        return;
      }
      return send({ duration: 6, text: 'fixture transcript kivrin dunworthy', segments: [{ start: 0, end: 2, text: 'fixture transcript kivrin dunworthy' }] });
    }
    if (pathname === '/api/items/ebook/file/ebook-file') {
      return res.writeHead(200, { 'Content-Type': 'application/epub+zip' }).end(servedEPUB);
    }
    if (pathname === '/api/items/audio/chapters' && req.method === 'POST') {
      let body = '';
      for await (const chunk of req) body += chunk;
      publishedChapters = JSON.parse(body).chapters;
      return send({});
    }
    const routes = {
      '/api/me': { username: 'fixture' },
      '/v1/health': {},
      '/api/libraries': { libraries: [
        { id: 'audio-library', name: 'Audiobooks', mediaType: 'book' },
        { id: 'book-library', name: 'Books', mediaType: 'book' },
      ] },
      '/api/libraries/audio-library/items': { results: [book], total: 1 },
      '/api/libraries/book-library/items': { results: [ebook], total: 1 },
      '/api/search/chapters': { asin: 'B00000000X', isAccurate: true, runtimeLengthSec: 6, runtimeLengthMs: 6000, chapters: [
        { lengthMs: 3000, startOffsetMs: 0, startOffsetSec: 0, title: 'Part 1' },
        { lengthMs: 3000, startOffsetMs: 3000, startOffsetSec: 3, title: 'Part 2' },
      ] },
      '/api/libraries/book-library/search': { book: [{ libraryItem: ebook }] },
      '/api/items/audio': book,
      '/api/items/ebook': ebook,
      '/api/items/audio/scan': {},
    };
    if (pathname in routes) return send(routes[pathname]);
    if (pathname === '/api/items/audio/cover') return res.writeHead(200, { 'Content-Type': 'image/png' }).end(cover);
    res.writeHead(404).end();
  });
  let runner;
  let browser;
  async function start(dataDir, configFile, fixtureURL) {
    const listener = http.createServer();
    const port = await listen(listener);
    await new Promise(resolve => listener.close(resolve));
    runner = spawn(binary, [], { stdio: ['ignore', 'ignore', 'inherit'], env: {
      ...process.env, LISTEN_ADDR: `127.0.0.1:${port}`, TRANSCRIBER_CONFIG: configFile,
      TRANSCRIBER_ENV_FILE: 'none', DATA_DIR: dataDir, ABS_SERVER: fixtureURL,
      ABS_LIBRARY_ROOTS: library, WHISPER_ENDPOINT: fixtureURL, CHUNKING_ENABLED: 'false',
    } });
    const url = `http://127.0.0.1:${port}`;
    await waitForHTTP(`${url}/healthz`);
    return url;
  }

  async function stop() {
    if (!runner || runner.exitCode !== null) return;
    const stopped = once(runner, 'exit');
    runner.kill('SIGTERM');
    await stopped;
  }

  try {
    servedEPUB = fixtureEPUB;
    const fixtureURL = `http://127.0.0.1:${await listen(fixture)}`;
    const url = await start(data, config, fixtureURL);
    browser = await chromium.launch({
      executablePath: process.env.TRANSCRIBER_CHROMIUM,
      args: process.env.TRANSCRIBER_CHROMIUM ? ['--single-process', '--disable-gpu'] : [],
    });
    const page = await browser.newPage();
    page.setDefaultTimeout(15000);
    page.on('dialog', dialog => dialog.accept());
    let showScanFixture = false;
    await page.route(/\/api\/jobs(?:\?summary=1|\/[a-f0-9]+$)/, async route => {
      if (!showScanFixture || route.request().method() !== 'GET') {
        await route.continue();
        return;
      }
      const response = await route.fetch();
      const payload = await response.json();
      for (const job of payload.jobs || [payload]) {
        if (job.status === 'running') {
          job.silence_scan = { file_index: 1, position_seconds: 90, duration_seconds: 240 };
        }
      }
      await route.fulfill({ response, json: payload });
    });
    // Chapter hygiene batch workflow while the book still carries its single
    // scanner-generated chapter: scan the library, select the row, then batch
    // lookup and batch apply. Apply must upload the provider chapters through
    // the same backup-first per-book endpoint the rows use individually.
    await page.goto(`${url}/#/chapters`);
    await page.locator('#hygieneScan').click();
    const hygieneRow = page.locator('#hygieneTableBody tr', { hasText: 'Fixture Book' });
    await hygieneRow.waitFor();
    await hygieneRow.locator('input[data-hygiene-select]').click();
    await page.locator('#hygieneLookupSelected').click();
    await page.locator('#hygieneBatchStatus').filter({ hasText: /1\/1 completed/ }).waitFor();
    await page.locator('#hygieneApplySelected').click();
    await page.locator('#hygieneBatchStatus').filter({ hasText: /1\/1 completed/ }).waitFor();
    assert.equal(publishedChapters?.[0]?.title, 'Part 1', 'batch apply should upload provider chapters');
    assert.equal(publishedChapters?.[1]?.title, 'Part 2');

    await page.goto(`${url}/#audiobookshelf`);
    await page.getByRole('button', { name: /Fixture Book/ }).click();
    const image = page.locator('.abs-book-cover');
    await image.waitFor({ state: 'visible' });
    assert.ok(await image.evaluate(el => el.naturalWidth > 0));
    await page.getByRole('button', { name: 'Use this EPUB' }).click();
    await page.getByText('Confirmed EPUB · Fixture Book').waitFor();
    await page.getByRole('button', { name: 'Transcribe selected book' }).click();
    await Promise.race([transcriptionStarted, delay(5000).then(() => { throw new Error('transcription did not start'); })]);
    showScanFixture = true;
    await page.getByText('Scanning for silence boundaries · 1m 30s of 4m 0s (37%)').waitFor();
    const progress = page.getByRole('progressbar', { name: 'Silence scan progress' });
    assert.equal(await progress.getAttribute('aria-valuenow'), '37');
    showScanFixture = false;
    await page.locator('[data-pipeline-action="cancel"]').click();
    await Promise.race([transcriptionCanceled, delay(5000).then(() => { throw new Error('transcription was not canceled'); })]);
    await page.locator('[data-pipeline-action="retry"]').waitFor();
    await page.locator('[data-pipeline-action="retry"]').click();
    await page.locator('[data-pipeline-action="publish"]').waitFor();
    await page.locator('.chapter-title-input').first().fill('Reviewed opening');
    await page.locator('.chapter-preview').first().click();
    await page.waitForFunction(() => document.getElementById('chapterPreviewPlayer')?.src.includes('/audio'));
    await page.locator('.chapter-preview').first().click();
    await page.locator('#chaptersUpload').click();
    await page.getByText(/uploaded .* chapters to Audiobookshelf/i).first().waitFor();
    assert.equal(publishedChapters[0].title, 'Reviewed opening');
    await page.route(/\/api\/jobs\/[a-f0-9]+\/correct$/, route => route.fulfill({ json: {
      total_replacements: 1,
      vocabulary_terms: 6,
      corrections: [{ before: 'kivrin', after: 'Kivrin', kind: 'case', count: 1 }],
      comparison: { duration_seconds: 6, total_cues: 2, changed_cues: 1, changed_by_time: [1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0] },
    } }));
    await page.getByRole('button', { name: 'run correction' }).click();
    const activity = page.getByRole('region', { name: 'Activity' });
    await activity.getByText('1 of 2 transcript cues changed').waitFor();
    await activity.getByText('kivrin → Kivrin', { exact: true }).waitFor();
    assert.equal(await activity.getByRole('img').count(), 12);
    await page.locator('[data-pipeline-action="publish"]').click();
    await page.locator('#pipelineRows .pipeline-feedback').filter({ hasText: /published/i }).waitFor();
    // Corrections run automatically at completion, so the first publish
    // already carries the first correction pass: Kivrin is fixed but
    // dunworthy is not, because the book did not capitalize it yet.
    const firstPublish = await fs.readFile(path.join(library, 'Fixture.vtt'), 'utf8');
    assert.match(firstPublish, /Kivrin/);
    assert.doesNotMatch(firstPublish, /Dunworthy/);
    const jobs = await (await fetch(`${url}/api/jobs`)).json();
    const id = jobs.jobs[0].id;
    const artifacts = await fs.readdir(path.join(data, id));
    assert.ok(artifacts.some(name => name.startsWith('chapters-backup-')));

    // Run a real correction server-side. The direct fetch bypasses the
    // browser route mock above, so the server downloads the fixture EPUB,
    // rewrites corrected artifacts, and records corrections.json — after the
    // pristine sidecars were published, which is exactly the staleness shape
    // the pipeline must surface.
    servedEPUB = fixtureEPUB2;
    const correction = await (await fetch(`${url}/api/jobs/${id}/correct`, { method: 'POST' })).json();
    assert.ok((correction.total_replacements || 0) >= 1, `real correction produced nothing: ${JSON.stringify(correction)}`);
    await page.goto(`${url}/`);
    await page.locator('.job-item', { hasText: 'Fixture Book' }).first().click();
    const publishRow = page.locator('.pipeline-row', { hasText: 'Publish sidecars' });
    await publishRow.locator('.pipeline-pill', { hasText: 'out of date' }).waitFor();
    assert.equal(await page.locator('[data-pipeline-overwrite]').isChecked(), true, 'stale republish should pre-check overwrite');
    await publishRow.getByRole('button', { name: 'republish sidecars' }).click();
    await publishRow.locator('.pipeline-pill', { hasText: 'published' }).waitFor();
    const republished = await fs.readFile(path.join(library, 'Fixture.vtt'), 'utf8');
    assert.match(republished, /Dunworthy/, 'republished sidecar should carry the rebuilt correction vocabulary');
    assert.equal(await publishRow.locator('.pipeline-pill', { hasText: 'out of date' }).count(), 0, 'staleness should clear after republish');

    await stop();
    const restoredData = path.join(dir, 'restored-data');
    const restoredConfig = path.join(dir, 'restored-config.yaml');
    await fs.cp(data, restoredData, { recursive: true });
    await fs.copyFile(config, restoredConfig);
    const restoredURL = await start(restoredData, restoredConfig, fixtureURL);
    const restored = await fetch(`${restoredURL}/api/jobs/${id}/transcript`);
    assert.ok(restored.ok);
    assert.match(await restored.text(), /fixture transcript/);
    console.log('Verified chapter hygiene batch scan/lookup/apply, Audiobookshelf selection and pairing, cancellation and retry, chapter update and backup, sidecar publication, correction-triggered publish staleness and republish, and restore into a fresh server.');
  } finally {
    if (browser) await browser.close();
    await stop();
    fixture.closeAllConnections();
    fixture.close();
    await fs.rm(dir, { recursive: true, force: true });
  }
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
