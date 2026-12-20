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
  const metadata = { title: 'Fixture Book', authorName: 'Fixture Author' };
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
      return send({ duration: 6, text: 'fixture transcript', segments: [{ start: 0, end: 2, text: 'fixture transcript' }] });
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
    assert.match(await fs.readFile(path.join(library, 'Fixture.vtt'), 'utf8'), /fixture transcript/);
    const jobs = await (await fetch(`${url}/api/jobs`)).json();
    const id = jobs.jobs[0].id;
    const artifacts = await fs.readdir(path.join(data, id));
    assert.ok(artifacts.some(name => name.startsWith('chapters-backup-')));

    await stop();
    const restoredData = path.join(dir, 'restored-data');
    const restoredConfig = path.join(dir, 'restored-config.yaml');
    await fs.cp(data, restoredData, { recursive: true });
    await fs.copyFile(config, restoredConfig);
    const restoredURL = await start(restoredData, restoredConfig, fixtureURL);
    const restored = await fetch(`${restoredURL}/api/jobs/${id}/transcript`);
    assert.ok(restored.ok);
    assert.match(await restored.text(), /fixture transcript/);
    console.log('Verified Audiobookshelf selection and pairing, cancellation and retry, chapter update and backup, sidecar publication, and restore into a fresh server.');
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
