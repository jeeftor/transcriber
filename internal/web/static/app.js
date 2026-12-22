const state = {
  config: null,
  jobs: [],
  jobsOffset: 0,
  jobsTotal: 0,
  activeJobs: 0,
  selectedId: null,
  transcriptJobId: null,
  transcript: null,
  selectedFiles: [],
  transcriptRenderKey: '',
  playback: {
    jobId: null,
    fileIndex: 0,
    transcript: null,
    segments: [],
    activeSegment: -1,
  },
  abs: {
    configured: false,
    libraries: [],
    results: [],
    selectedItem: null,
  },
  settings: {
    view: null,
    dirty: new Set(),
  },
  workflow: 'transcribe',
  inventory: {
    items: [],
    summary: null,
    scanning: false,
    selected: new Set(),
    loaded: false,
    sort: { key: 'title', dir: 1 },
    visible: [],
    renderedCount: 0,
  },
  hygiene: {
    items: [],
    summary: null,
    scanning: false,
    selected: new Set(),
    selectedItemId: null,
    detail: null,
    backups: [],
    loaded: false,
    sort: { key: 'title', dir: 1 },
    visible: [],
    renderedCount: 0,
    busy: false,
  },
  detailFingerprint: '',
  pollTimer: null,
  detailJob: null,
  // Pipeline extras are async companions to the job object: pairing and the
  // corrections artifact are fetched once per job selection (undefined =
  // not loaded yet, null = absent) and re-render the pipeline rows when
  // they arrive. They are not part of the poll fingerprint.
  pipeline: {
    jobId: null,
    item: undefined,
    correctionsArtifact: undefined,
    correctionRunning: false,
  },
  correctionsExpanded: false,
  chaptersExpanded: false,
  preview: {
    active: false,
    row: -1,
    stopAt: 0,
    fileKey: '',
  },
};

const el = {
  health: document.getElementById('health'),
  buildVersion: document.getElementById('buildVersion'),
  workflowTranscribe: document.getElementById('workflowTranscribe'),
  workflowAudiobookshelf: document.getElementById('workflowAudiobookshelf'),
  workflowLibrary: document.getElementById('workflowLibrary'),
  workflowChapters: document.getElementById('workflowChapters'),
  chapterHygieneCard: document.getElementById('chapterHygieneCard'),
  chapterHygienePanel: document.getElementById('chapterHygienePanel'),
  hygieneStatus: document.getElementById('hygieneStatus'),
  hygieneScan: document.getElementById('hygieneScan'),
  hygieneStats: document.getElementById('hygieneStats'),
  hygieneFilter: document.getElementById('hygieneFilter'),
  hygieneLibrary: document.getElementById('hygieneLibrary'),
  hygieneSearch: document.getElementById('hygieneSearch'),
  hygieneLookupSelected: document.getElementById('hygieneLookupSelected'),
  hygieneValidateSelected: document.getElementById('hygieneValidateSelected'),
  hygieneApplySelected: document.getElementById('hygieneApplySelected'),
  hygieneBatchStatus: document.getElementById('hygieneBatchStatus'),
  hygieneSelectVisible: document.getElementById('hygieneSelectVisible'),
  hygieneTableBody: document.getElementById('hygieneTableBody'),
  hygieneEmpty: document.getElementById('hygieneEmpty'),
  hygieneInspector: document.getElementById('hygieneInspector'),
  inventoryCard: document.getElementById('inventoryCard'),
  inventoryPanel: document.getElementById('inventoryPanel'),
  inventoryStatus: document.getElementById('inventoryStatus'),
  inventoryScan: document.getElementById('inventoryScan'),
  inventorySummary: document.getElementById('inventorySummary'),
  inventoryFilter: document.getElementById('inventoryFilter'),
  inventoryEbookFilter: document.getElementById('inventoryEbookFilter'),
  inventorySearch: document.getElementById('inventorySearch'),
  inventorySelectMissing: document.getElementById('inventorySelectMissing'),
  inventoryTranscribeSelected: document.getElementById('inventoryTranscribeSelected'),
  inventoryBatchStatus: document.getElementById('inventoryBatchStatus'),
  inventoryTableBody: document.getElementById('inventoryTableBody'),
  pairModal: document.getElementById('pairModal'),
  pairModalFor: document.getElementById('pairModalFor'),
  pairModalClose: document.getElementById('pairModalClose'),
  pairSearch: document.getElementById('pairSearch'),
  pairResults: document.getElementById('pairResults'),
  pairClear: document.getElementById('pairClear'),
  inventoryEmpty: document.getElementById('inventoryEmpty'),
  settingsToggle: document.getElementById('settingsToggle'),
  uploadCard: document.getElementById('uploadCard'),
  settingsModal: document.getElementById('settingsModal'),
  settingsClose: document.getElementById('settingsClose'),
  bookName: document.getElementById('bookName'),
  model: document.getElementById('model'),
  dropzone: document.getElementById('dropzone'),
  fileInput: document.getElementById('fileInput'),
  selectedFiles: document.getElementById('selectedFiles'),
  uploadButton: document.getElementById('uploadButton'),
  uploadStatus: document.getElementById('uploadStatus'),
  absCard: document.getElementById('absCard'),
  absStatus: document.getElementById('absStatus'),
  absLibraries: document.getElementById('absLibraries'),
  absSearch: document.getElementById('absSearch'),
  absSearchButton: document.getElementById('absSearchButton'),
  absResults: document.getElementById('absResults'),
  absItemDetail: document.getElementById('absItemDetail'),
  absError: document.getElementById('absError'),
  absTranscribe: document.getElementById('absTranscribe'),
  absOpenSettings: document.getElementById('absOpenSettings'),
  settingsStatus: document.getElementById('settingsStatus'),
  settingsForm: document.getElementById('settingsForm'),
  settingsFields: document.getElementById('settingsFields'),
  settingsSave: document.getElementById('settingsSave'),
  settingsDiscard: document.getElementById('settingsDiscard'),
  refreshButton: document.getElementById('refreshButton'),
  toasts: document.getElementById('toasts'),
  detailProgressBar: document.getElementById('detailProgressBar'),
  detailProgressFill: document.getElementById('detailProgressFill'),
  jobsList: document.getElementById('jobsList'),
  jobsPagination: document.getElementById('jobsPagination'),
  newerJobs: document.getElementById('newerJobs'),
  olderJobs: document.getElementById('olderJobs'),
  chaptersPanel: document.getElementById('chaptersPanel'),
  chaptersMeta: document.getElementById('chaptersMeta'),
  chaptersList: document.getElementById('chaptersList'),
  chaptersUpload: document.getElementById('chaptersUpload'),
  chaptersToggle: document.getElementById('chaptersToggle'),
  correctionsPanel: document.getElementById('correctionsPanel'),
  epubComparison: document.getElementById('epubComparison'),
  correctionsMeta: document.getElementById('correctionsMeta'),
  correctionsList: document.getElementById('correctionsList'),
  correctionsToggle: document.getElementById('correctionsToggle'),
  chaptersStatus: document.getElementById('chaptersStatus'),
  pipelinePanel: document.getElementById('pipelinePanel'),
  pipelineRows: document.getElementById('pipelineRows'),
  pipelineMeta: document.getElementById('pipelineMeta'),
  chapterPreviewPlayer: document.getElementById('chapterPreviewPlayer'),
  emptyDetail: document.getElementById('emptyDetail'),
  jobDetail: document.getElementById('jobDetail'),
  detailTitle: document.getElementById('detailTitle'),
  detailSubtitle: document.getElementById('detailSubtitle'),
  detailStatus: document.getElementById('detailStatus'),
  detailError: document.getElementById('detailError'),
  detailProgress: document.getElementById('detailProgress'),
  statDuration: document.getElementById('statDuration'),
  statSegments: document.getElementById('statSegments'),
  statFiles: document.getElementById('statFiles'),
  statModel: document.getElementById('statModel'),
  statBackend: document.getElementById('statBackend'),
  activityMeta: document.getElementById('activityMeta'),
  jobEvents: document.getElementById('jobEvents'),
  downloads: document.getElementById('downloads'),
  downloadTxt: document.getElementById('downloadTxt'),
  downloadJson: document.getElementById('downloadJson'),
  downloadSrt: document.getElementById('downloadSrt'),
  downloadVtt: document.getElementById('downloadVtt'),
  copyText: document.getElementById('copyText'),
  filesList: document.getElementById('filesList'),
  playbackPanel: document.getElementById('playbackPanel'),
  playbackFileName: document.getElementById('playbackFileName'),
  audioPlayer: document.getElementById('audioPlayer'),
  followPlayback: document.getElementById('followPlayback'),
  transcriptState: document.getElementById('transcriptState'),
  segments: document.getElementById('segments'),
};

async function api(path, options = {}) {
  const response = await fetch(path, options);
  const contentType = response.headers.get('content-type') || '';
  const body = contentType.includes('application/json') ? await response.json() : await response.text();
  if (!response.ok) {
    const message = typeof body === 'string' ? body : (body.error || JSON.stringify(body));
    throw new Error(message || `HTTP ${response.status}`);
  }
  return body;
}

function toast(message, kind = 'info') {
  const note = document.createElement('div');
  note.className = `toast toast-${kind}`;
  note.textContent = message;
  el.toasts.appendChild(note);
  setTimeout(() => {
    note.classList.add('toast-leaving');
    setTimeout(() => note.remove(), 300);
  }, 4000);
}

function escapeHtml(value) {
  return String(value ?? '').replace(/[&<>'"]/g, char => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', "'": '&#39;', '"': '&quot;'
  }[char]));
}

function formatBytes(bytes) {
  if (!bytes) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value.toFixed(value >= 10 || unit === 0 ? 0 : 1)} ${units[unit]}`;
}

function formatDuration(seconds) {
  if (!seconds) return '—';
  const total = Math.round(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  return h ? `${h}h ${m}m ${s}s` : m ? `${m}m ${s}s` : `${s}s`;
}

function formatTime(seconds) {
  const ms = Math.round((seconds % 1) * 1000);
  const total = Math.floor(seconds);
  const h = String(Math.floor(total / 3600)).padStart(2, '0');
  const m = String(Math.floor((total % 3600) / 60)).padStart(2, '0');
  const s = String(total % 60).padStart(2, '0');
  return `${h}:${m}:${s}.${String(ms).padStart(3, '0')}`;
}

function formatPreciseChapterTime(seconds) {
  if (seconds == null || Number.isNaN(seconds)) return '—';
  const total = Math.max(0, seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const sec = total % 60;
  const secondsText = sec.toFixed(1).padStart(4, '0');
  if (h > 0) return `${h}:${String(m).padStart(2, '0')}:${secondsText}`;
  return `${m}:${secondsText}`;
}

function formatDate(value) {
  if (!value) return '—';
  return new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

function formatClock(value) {
  if (!value) return '—';
  return new Date(value).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit', second: '2-digit' });
}


async function loadVersion() {
  try {
    const version = await api('/api/version');
    const commit = version.commit && version.commit !== 'unknown' ? ` · ${version.commit.slice(0, 10)}` : '';
    el.buildVersion.textContent = `${version.version || 'dev'}${commit}`;
    el.buildVersion.title = version.date ? `built ${version.date}` : 'development build';
  } catch (_) {
    el.buildVersion.textContent = 'dev build';
  }
}

async function loadConfig() {
  state.config = await api('/api/config');
  el.model.value = state.config.default_model;
  el.fileInput.accept = state.config.allowed_extensions.join(',');
  syncHygieneScanButton();
}

async function checkHealth() {
  try {
    await api('/api/health');
    el.health.textContent = 'Lemonade online';
    el.health.className = 'health ok';
  } catch (error) {
    el.health.textContent = 'Lemonade unavailable';
    el.health.className = 'health bad';
    el.health.title = error.message;
  }
  // Backend pool detail: capacity, health, throughput. Failure here must
  // never mask the primary health signal above.
  try {
    const data = await api('/api/backends');
    const backends = data.backends || [];
    if (!backends.length) return;
    const parts = backends.map((backend) => {
      const state = backend.healthy ? 'healthy' : 'UNHEALTHY';
      const load = `${backend.inflight}/${backend.max_inflight}`;
      const hours = backend.audio_hours_processed > 0 ? ` · ${backend.audio_hours_processed.toFixed(1)}h audio` : '';
      const failures = backend.failures > 0 ? ` · ${backend.failures} failures` : '';
      return `${backend.name}: ${state} · slots ${load}${hours}${failures}`;
    });
    el.health.title = parts.join('\n');
    const unhealthy = backends.filter((backend) => !backend.healthy);
    if (unhealthy.length > 0 && el.health.className === 'health ok') {
      el.health.textContent = `Lemonade online · ${unhealthy.length}/${backends.length} backend(s) unhealthy`;
    }
  } catch {
    // Older server without the pool endpoint; primary health still stands.
  }
}

// The detail fingerprint decides whether the detail panel needs a full
// rebuild. Polling must not rebuild unconditionally: loadChapters and
// loadCorrections fire inside renderDetail, so a naive poll wipes in-progress
// chapter edits and doubles API traffic every cycle.
function detailFingerprint(job) {
  return JSON.stringify([
    job.status, job.message, job.error, job.completed_files, job.duration,
    job.segment_count, job.backend_name, job.chapter_count, job.correction_count,
    job.chapters_uploaded_count,
    job.event_count ?? (job.events || []).length,
    (job.files || []).map(f => [f.status, f.completed_chunks, f.chunk_count, f.publish_status, f.published_at, f.publish_stale, f.input_expired]),
  ]);
}

function activityMetaText(job) {
  if (job.status === 'running' && job.started_at) {
    const seconds = Math.max(0, Math.floor((Date.now() - new Date(job.started_at).getTime()) / 1000));
    const eta = job.silence_scan ? null : estimateETA(job);
    return eta
      ? `running for ${formatDuration(seconds)} · ~${eta.percent}% · ETA ${formatDuration(Math.round(eta.remaining))}`
      : `running for ${formatDuration(seconds)}`;
  }
  if (job.started_at && job.completed_at) {
    const seconds = Math.max(0, Math.floor((new Date(job.completed_at) - new Date(job.started_at)) / 1000));
    return `took ${formatDuration(seconds)}`;
  }
  return job.status === 'queued' ? 'waiting for a worker' : '—';
}

function updateDetailProgressBar(job) {
  const scan = job.status === 'running' ? job.silence_scan : null;
  const fraction = job.status === 'running' ? (scan ? scanProgressFraction(scan) : jobProgressFraction(job)) : null;
  const file = scan && job.files?.length > 1 ? ` · file ${scan.file_index} of ${job.files.length}` : '';
  const scanned = scan?.position_seconds >= 1 ? formatDuration(Math.floor(scan.position_seconds)) : '0s';
  el.detailProgress.textContent = scan
    ? `Scanning for silence boundaries${file} · ${scanned} of ${formatDuration(scan.duration_seconds)} (${Math.floor(fraction * 100)}%)`
    : job.message || '';
  el.detailProgressBar.classList.toggle('hidden', fraction == null);
  el.detailProgressBar.classList.toggle('scanning', Boolean(scan));
  if (fraction != null) {
    const percent = Math.floor(fraction * 100);
    el.detailProgressBar.setAttribute('aria-label', scan ? 'Silence scan progress' : 'Transcription progress');
    el.detailProgressBar.setAttribute('aria-valuenow', percent);
    el.detailProgressFill.style.width = `${percent}%`;
  }
}

// Light refresh of time-sensitive widgets when the fingerprint says the
// panels themselves are unchanged.
function updateLiveWidgets(job) {
  if (state.detailJobId !== job.id) return;
  el.activityMeta.textContent = activityMetaText(job);
  updateDetailProgressBar(job);
}

const jobPageSize = 50;

async function refreshJobs() {
  if (state.refreshing) return;
  state.refreshing = true;
  try {
    const offset = state.jobsOffset;
    const data = await api(`/api/jobs?summary=1&limit=${jobPageSize}&offset=${offset}`);
    if (offset !== state.jobsOffset) return;
    state.jobs = data.jobs || [];
    state.jobsTotal = data.total || 0;
    state.activeJobs = data.active || 0;
    renderJobs();
    if (state.selectedId) {
      const selected = state.jobs.find(job => job.id === state.selectedId)
        || await api(`/api/jobs/${encodeURIComponent(state.selectedId)}`);
      if (selected.id !== state.selectedId) return;
      if (selected) {
        const fingerprint = detailFingerprint(selected);
        if (fingerprint !== state.detailFingerprint || state.detailJobId !== selected.id) {
          await renderSelectedJob(selected);
        } else {
          updateLiveWidgets(selected);
        }
      }
    } else if (state.jobs.length) {
      state.selectedId = state.jobs[0].id;
      await renderSelectedJob(state.jobs[0]);
    }
  } finally {
    state.refreshing = false;
    schedulePoll();
  }
}

async function renderSelectedJob(summary) {
  const job = summary.event_count === undefined
    ? summary : await api(`/api/jobs/${encodeURIComponent(summary.id)}`);
  if (state.selectedId !== job.id) return;
  state.detailFingerprint = detailFingerprint(job);
  await renderDetail(job);
}

// Adaptive polling: fast while anything is queued/running, slow when idle,
// slower still when the tab is hidden. schedulePoll is called at the end of
// every refreshJobs so manual refreshes reset the cadence too.
function schedulePoll() {
  clearTimeout(state.pollTimer);
  const active = state.activeJobs > 0;
  const delay = document.hidden ? 30000 : active ? 2000 : 15000;
  state.pollTimer = setTimeout(pollTick, delay);
}

async function pollTick() {
  try {
    await refreshJobs();
  } catch (_) {
    schedulePoll();
  }
}

function workflowFromLocation() {
  const hash = window.location.hash.replace(/^#\/?/, '').toLowerCase();
  if (hash === 'audiobookshelf' || hash === 'transcribe' || hash === 'library' || hash === 'chapters') return hash;
  return localStorage.getItem('transcriber.workflow') || 'transcribe';
}

function syncDetailVisibility() {
  const jobVisible = state.workflow !== 'library' && state.workflow !== 'chapters';
  document.getElementById('emptyDetail').classList.toggle('hidden', !jobVisible || state.selectedId !== null);
  document.getElementById('jobDetail').classList.toggle('hidden', !jobVisible || state.selectedId === null);
}

function setWorkflow(workflow, updateHash = true) {
  if (workflow !== 'audiobookshelf' && workflow !== 'library' && workflow !== 'chapters') workflow = 'transcribe';
  state.workflow = workflow;
  document.body.dataset.workflow = workflow;
  localStorage.setItem('transcriber.workflow', workflow);
  for (const button of [el.workflowTranscribe, el.workflowAudiobookshelf, el.workflowLibrary, el.workflowChapters]) {
    const selected = button.dataset.workflow === workflow;
    button.classList.toggle('selected', selected);
    button.setAttribute('aria-selected', String(selected));
  }
  el.uploadCard.classList.toggle('hidden', workflow !== 'transcribe');
  el.absCard.classList.toggle('hidden', workflow !== 'audiobookshelf');
  el.inventoryCard.classList.toggle('hidden', workflow !== 'library');
  el.inventoryPanel.classList.toggle('hidden', workflow !== 'library');
  el.chapterHygieneCard.classList.toggle('hidden', workflow !== 'chapters');
  el.chapterHygienePanel.classList.toggle('hidden', workflow !== 'chapters');
  syncDetailVisibility();
  if (workflow === 'audiobookshelf') {
    loadABS();
  }
  if (workflow === 'library') {
    loadInventory();
  }
  if (workflow === 'chapters') {
    loadChapterHygiene();
  }
  if (updateHash && window.location.hash !== `#/${workflow}`) {
    history.replaceState(null, '', `#/${workflow}`);
  }
}




async function loadCorrections(job) {
  el.correctionsPanel.classList.add('hidden');
  el.epubComparison.classList.add('hidden');
  el.correctionsList.innerHTML = '';
  el.correctionsToggle.classList.add('hidden');
  if (!job || job.status !== 'complete' || !job.abs) return;
  el.correctionsPanel.classList.remove('hidden');
  if (!job.correction_count) {
    el.correctionsMeta.textContent = 'not run yet';
    if (state.pipeline.jobId === job.id) state.pipeline.correctionsArtifact = null;
    return;
  }
  try {
    const artifact = await api(`/api/jobs/${encodeURIComponent(job.id)}/corrections`);
    if (state.selectedId !== job.id) return;
    state.pipeline.correctionsArtifact = artifact;
    renderCorrections(artifact);
    if (state.detailJob?.id === job.id) renderPipeline(state.detailJob);
  } catch (error) {
    if (state.selectedId !== job.id) return;
    el.correctionsMeta.textContent = error.message === 'no corrections for this job'
      ? 'Run correction to generate a current comparison.'
      : `corrections unavailable: ${error.message}`;
  }
}

const correctionsFoldCap = 8;
const correctionsHardCap = 60;

function renderCorrections(artifact) {
  el.correctionsPanel.classList.remove('hidden');
  const corrections = artifact.corrections || [];
  el.correctionsMeta.textContent = `${artifact.total_replacements} replacements · ${corrections.length} distinct · ${artifact.vocabulary_terms} vocabulary terms`;
  el.correctionsList.innerHTML = '';
  const sorted = [...corrections].sort((a, b) => b.count - a.count);
  renderEPUBComparison(artifact.comparison, sorted);
  const cap = state.correctionsExpanded ? correctionsHardCap : correctionsFoldCap;
  const shown = sorted.slice(0, cap);
  for (const correction of shown) {
    const row = document.createElement('div');
    row.className = 'correction-row';
    const count = document.createElement('span');
    count.className = 'correction-count';
    count.textContent = `${correction.count}×`;
    const change = document.createElement('span');
    change.className = 'correction-change';
    change.textContent = `${correction.before} → ${correction.after}`;
    const kind = document.createElement('span');
    kind.className = 'correction-kind';
    kind.textContent = correction.kind;
    row.appendChild(count);
    row.appendChild(change);
    row.appendChild(kind);
    el.correctionsList.appendChild(row);
  }
  if (state.correctionsExpanded && sorted.length > shown.length) {
    const more = document.createElement('div');
    more.className = 'correction-row correction-more';
    more.textContent = `… and ${sorted.length - shown.length} more distinct corrections`;
    el.correctionsList.appendChild(more);
  }
  if (sorted.length > correctionsFoldCap) {
    el.correctionsToggle.classList.remove('hidden');
    el.correctionsToggle.textContent = state.correctionsExpanded
      ? 'show fewer corrections'
      : `show all ${Math.min(correctionsHardCap, sorted.length)} corrections`;
  } else {
    el.correctionsToggle.classList.add('hidden');
  }
}

function renderEPUBComparison(comparison, corrections) {
  const panel = el.epubComparison;
  panel.classList.toggle('hidden', !comparison);
  if (!comparison) return;
  const { changed_cues, total_cues, changed_by_time, duration_seconds } = comparison;
  const peak = Math.max(1, ...changed_by_time);
  const bars = changed_by_time.map((count, i) => {
    const start = i === 0 ? '0s' : formatDuration(duration_seconds * i / changed_by_time.length);
    const end = formatDuration(duration_seconds * (i + 1) / changed_by_time.length);
    const label = `${start}–${end} · ${count} cues changed`;
    return `<span title="${escapeHtml(label)}" aria-label="${escapeHtml(label)}" role="img"><i style="height:${100 * count / peak}%"></i></span>`;
  });
  panel.innerHTML = `
    <h4>EPUB vocabulary comparison</h4>
    <p>${changed_cues.toLocaleString()} of ${total_cues.toLocaleString()} transcript cues changed</p>
    ${duration_seconds > 0 && changed_cues > 0 ? `
      <div class="epub-bars" role="group" aria-label="Changed cues by audiobook position">${bars.join('')}</div>
      <div class="epub-axis"><span>Start</span><span>${formatDuration(duration_seconds)}</span></div>
    ` : ''}
    ${corrections.length ? `<p class="epub-examples">${corrections.slice(0, 3).map(change => `<span>${escapeHtml(change.before)} → ${escapeHtml(change.after)}</span>`).join('')}</p>` : ''}
  `;
}

async function runCorrection(job) {
  if (state.pipeline.correctionRunning) return;
  state.pipeline.correctionRunning = true;
  renderPipeline(job);
  el.correctionsMeta.textContent = 'running correction (large books take a moment)…';
  try {
    const result = await api(`/api/jobs/${encodeURIComponent(job.id)}/correct`, { method: 'POST' });
    if (state.selectedId !== job.id) return;
    if (result && result.corrections && result.corrections.length > 0) {
      state.pipeline.correctionsArtifact = result;
      renderCorrections(result);
    } else {
      el.epubComparison.classList.add('hidden');
      el.correctionsMeta.textContent = 'no corrections applied — no backing ebook paired, or vocabulary already correct';
    }
    refreshJobs();
  } catch (error) {
    if (state.selectedId === job.id) el.correctionsMeta.textContent = `correction failed: ${error.message}`;
  } finally {
    state.pipeline.correctionRunning = false;
    if (state.detailJob?.id === job.id) renderPipeline(state.detailJob);
  }
}

// --- Pipeline ---
// The pipeline card is the single glanceable source of truth for the job's
// post-transcription workflow: each row carries the step's state, what was
// done and when, and the actions available now. Detail sections below the
// card stay for review content; the rows anchor-scroll to them.

function pipelinePill(text, kind) {
  return `<span class="pipeline-pill pill-${kind}">${escapeHtml(text)}</span>`;
}

function pipelineButton(action, label, { primary = false, disabled = false } = {}) {
  return `<button type="button" class="${primary ? 'primary' : 'ghost'}" data-pipeline-action="${action}"${disabled ? ' disabled' : ''}>${escapeHtml(label)}</button>`;
}

function pipelineRowHtml(row, index) {
  const kind = /pill-(\w+)/.exec(row.pill)?.[1] || 'muted';
  const marker = kind === 'done' ? '✓' : String(index + 1);
  return `
    <div class="pipeline-row" data-step="${row.id}">
      <div class="pipeline-marker marker-${kind}" aria-hidden="true">${marker}</div>
      <div class="pipeline-body">
        <div class="pipeline-title-row"><strong>${escapeHtml(row.label)}</strong>${row.pill}</div>
        <span class="pipeline-summary">${row.summary}</span>
        ${row.feedback ? `<div class="pipeline-feedback">${row.feedback}</div>` : ''}
      </div>
      <div class="pipeline-actions">${row.actions.join('')}</div>
    </div>`;
}

// publishStaleness reads the server-computed per-file flag. The server
// fingerprints the exact artifact bytes written for each sidecar and compares
// them against what a publish would write today whenever the artifact lineage
// is suspect (retranscription completed or corrections rebuilt after the
// publish), so the flag covers both correction and retranscription staleness
// without false positives on byte-identical rebuilds.
function publishStaleness(job) {
  const stale = (job.files || []).filter(file => file.publish_stale);
  return { count: stale.length, files: stale };
}

function renderPipeline(job) {
  if (!job) return;
  const rows = [];
  const complete = job.status === 'complete';
  const active = job.status === 'queued' || job.status === 'running';
  const absLinked = Boolean(job.abs?.item_id);

  // Exactly one bright primary button per card, on the first incomplete
  // actionable step in pipeline order: visual weight follows the next thing
  // the operator should do, and a finished pipeline goes quiet.
  let primaryClaimed = false;
  const claimPrimary = (done, actionable) => {
    if (primaryClaimed || done || !actionable) return false;
    primaryClaimed = true;
    return true;
  };

  // 1. Transcription — lifecycle actions live here now.
  {
    const kinds = { complete: 'done', failed: 'bad', canceled: 'muted', running: 'active', queued: 'pending' };
    const actions = [];
    if (active) actions.push(pipelineButton('cancel', 'cancel transcription'));
    if (!active) actions.push(pipelineButton('retry', 'retry transcription'));
    rows.push({
      id: 'transcription',
      label: 'Transcription',
      pill: pipelinePill(job.status, kinds[job.status] || 'muted'),
      summary: escapeHtml(activityMetaText(job)),
      actions,
    });
  }

  const waiting = !complete;

  // 2. EPUB pairing — ABS jobs only.
  if (absLinked) {
    const pairing = pairingState(job);
    let pill;
    let summary;
    switch (pairing.state) {
      case 'loading':
        pill = pipelinePill('checking', 'muted');
        summary = 'looking up ebook pairing…';
        break;
      case 'unavailable':
        pill = pipelinePill('unknown', 'muted');
        summary = 'Audiobookshelf item lookup unavailable';
        break;
      case 'manual':
        pill = pipelinePill('paired', 'done');
        summary = `confirmed EPUB · ${escapeHtml(pairing.title || 'unknown title')}`;
        break;
      case 'attached':
        pill = pipelinePill('paired', 'done');
        summary = 'using the EPUB attached to the audiobook';
        break;
      case 'auto':
        pill = pipelinePill('paired', 'done');
        summary = `paired EPUB · ${escapeHtml(pairing.title || 'unknown title')}${pairing.confidence ? ` · ${Math.round(pairing.confidence * 100)}% confidence` : ''}`;
        break;
      default:
        pill = pipelinePill('no ebook', 'pending');
        summary = 'pair an EPUB to enable vocabulary correction';
    }
    const paired = pairing.state === 'manual' || pairing.state === 'attached' || pairing.state === 'auto';
    const actionable = complete && !paired && pairing.state !== 'loading' && pairing.state !== 'unavailable';
    const actions = [pipelineButton('pair', pairing.state === 'none' ? 'pair EPUB…' : 'change EPUB', { primary: claimPrimary(paired, actionable), disabled: pairing.state === 'loading' })];
    rows.push({ id: 'pairing', label: 'EPUB pairing', pill, summary, actions });
  }

  // 3. EPUB corrections — ABS jobs only.
  if (absLinked) {
    const artifact = state.pipeline.correctionsArtifact;
    const pairing = pairingState(job);
    let pill;
    let summary;
    const actions = [];
    if (waiting) {
      pill = pipelinePill('waiting', 'muted');
      summary = 'available after transcription completes';
    } else if (state.pipeline.correctionRunning) {
      pill = pipelinePill('running', 'active');
      summary = 'correcting vocabulary against the ebook…';
    } else if (artifact) {
      const stale = pairing.effectiveSourceId && artifact.ebook_item_id && pairing.effectiveSourceId !== artifact.ebook_item_id;
      if (stale) {
        pill = pipelinePill('outdated', 'pending');
        summary = 'ebook pairing changed since corrections ran — re-run to rebuild corrected sidecars';
      } else {
        pill = pipelinePill('done', 'done');
        summary = `${artifact.total_replacements || 0} replacements · ${escapeHtml(artifact.ebook_title || 'unknown ebook')}${artifact.corrected_at ? ` · ${formatDate(artifact.corrected_at)}` : ''}`;
      }
      actions.push(pipelineButton('run-correction', stale ? 're-run correction' : 'run correction', { primary: stale && claimPrimary(false, Boolean(pairing.effectiveSourceId)) }));
      actions.push(pipelineButton('details-corrections', 'details'));
    } else if (job.correction_count) {
      pill = pipelinePill('done', 'done');
      summary = `${job.correction_count} replacements${artifact === undefined ? ' · loading detail…' : ''}`;
      actions.push(pipelineButton('run-correction', 'run correction'));
    } else if (pairing.state === 'loading' || pairing.state === 'unavailable') {
      pill = pipelinePill('checking', 'muted');
      summary = 'checking ebook pairing…';
    } else if (!pairing.effectiveSourceId) {
      pill = pipelinePill('needs ebook', 'pending');
      summary = 'no backing ebook — pair one above first';
    } else {
      pill = pipelinePill('not run', 'pending');
      summary = 'vocabulary not yet corrected against the ebook';
      actions.push(pipelineButton('run-correction', 'run correction', { primary: claimPrimary(false, true) }));
    }
    rows.push({ id: 'corrections', label: 'EPUB corrections', pill, summary, actions });
  }

  // 4. Chapters — detection works for any complete job; upload needs ABS.
  {
    let pill;
    let summary;
    const actions = [];
    if (waiting) {
      pill = pipelinePill('waiting', 'muted');
      summary = 'available after transcription completes';
    } else if (job.chapters_uploaded_count > 0) {
      pill = pipelinePill('uploaded', 'done');
      summary = `${job.chapters_uploaded_count} chapters uploaded to Audiobookshelf${job.chapters_uploaded_at ? ` · ${formatDate(job.chapters_uploaded_at)}` : ''}${job.chapter_count ? ` · ${job.chapter_count} candidates on file` : ''}`;
      if (job.chapter_count) actions.push(pipelineButton('details-chapters', 'review'));
      actions.push(pipelineButton('detect-chapters', 're-detect'));
    } else if (job.chapter_count) {
      // Detection alone is terminal for manual jobs; ABS jobs still owe the
      // upload, so their pill stays in the in-progress hue.
      const uploadPending = absLinked;
      pill = pipelinePill('detected', uploadPending ? 'pending' : 'done');
      const sources = { cue: 'cue sheet', embedded: 'embedded metadata', transcript: 'transcript heuristics' };
      summary = `${job.chapter_count} candidates · ${sources[job.chapter_source] || job.chapter_source || 'unknown source'} — review before upload`;
      actions.push(pipelineButton('details-chapters', 'review'));
      if (uploadPending) actions.push(pipelineButton('upload-chapters', 'upload', { primary: claimPrimary(false, true) }));
      actions.push(pipelineButton('detect-chapters', 're-detect'));
    } else {
      pill = pipelinePill('not detected', 'pending');
      summary = 'no chapter candidates yet';
      actions.push(pipelineButton('detect-chapters', 'detect chapters', { primary: claimPrimary(false, complete) }));
    }
    rows.push({ id: 'chapters', label: 'Chapters', pill, summary, actions });
  }

  // 5. Publish sidecars — ABS jobs only.
  if (absLinked) {
    const files = job.files || [];
    const published = files.filter(file => file.publish_status === 'published');
    const failed = files.filter(file => file.publish_status === 'failed');
    const skipped = files.filter(file => file.publish_status === 'skipped');
    const latest = published.map(file => file.published_at).filter(Boolean).sort().pop();
    let pill;
    let summary;
    const actions = [];
    if (waiting) {
      pill = pipelinePill('waiting', 'muted');
      summary = 'available after transcription completes';
    } else if (published.length && published.length + skipped.length >= files.length) {
      pill = pipelinePill('published', 'done');
      summary = `${published.length}/${files.length} files published${latest ? ` · ${formatDate(latest)}` : ''}${failed.length ? ` · ${failed.length} failed` : ''}`;
    } else if (published.length || failed.length) {
      pill = pipelinePill('partial', 'pending');
      summary = `${published.length}/${files.length} files published${failed.length ? ` · ${failed.length} failed` : ''}${latest ? ` · last ${formatDate(latest)}` : ''}`;
    } else {
      pill = pipelinePill('not published', 'pending');
      summary = 'sidecars not yet written beside the library audio';
    }
    // Corrections rebuilt after a publish make the library sidecars stale:
    // they still carry the pre-correction transcript. That state is
    // incomplete pipeline-wise, so the row flips to out-of-date, the forward
    // action becomes republish, and overwrite defaults on — a republish that
    // skips every existing sidecar would be a confusing no-op.
    const staleness = waiting ? { count: 0, files: [] } : publishStaleness(job);
    if (staleness.count > 0) {
      pill = pipelinePill('out of date', 'pending');
      summary = `EPUB corrections are newer than ${staleness.count} published sidecar${staleness.count === 1 ? '' : 's'} — republish to update the library`;
    }
    if (!waiting) {
      const overwrite = (state.pipeline.publishOverwrite || staleness.count > 0) ? ' checked' : '';
      const publishDone = published.length > 0 && published.length + skipped.length >= files.length && staleness.count === 0;
      const actionable = files.length > 0 && !publishDone;
      actions.push(pipelineButton('publish', staleness.count > 0 ? 'republish sidecars' : 'publish sidecars', { primary: claimPrimary(publishDone, actionable), disabled: state.pipeline.publishing }));
      actions.push(`<label class="publish-overwrite"><input type="checkbox" data-pipeline-overwrite${overwrite}> overwrite</label>`);
    }
    rows.push({
      id: 'publish',
      label: 'Publish sidecars',
      pill,
      summary,
      actions,
      feedback: state.pipeline.publishFeedback || '',
    });
  }

  const html = rows.map((row, index) => pipelineRowHtml(row, index)).join('');
  el.pipelineRows.innerHTML = html;
  const done = (html.match(/pill-done/g) || []).length;
  el.pipelineMeta.textContent = done > 0 ? `${done} of ${rows.length} steps complete` : '';
}

// pairingState derives the effective correction ebook exactly the way the
// server does: a manual pair wins, then the EPUB attached to the audiobook
// item itself, then an automatic pair. effectiveSourceId is the ABS item ID
// the correction vocabulary actually comes from — the audio item itself when
// the EPUB is attached — and drives corrections staleness detection.
function pairingState(job) {
  const item = state.pipeline.item;
  if (item === undefined) return { state: 'loading' };
  if (item === null) return { state: 'unavailable' };
  const pair = item.ebook_pair;
  const attached = /\.epub$/i.test(item.ebook?.filename || '');
  if (pair?.manual && pair.ebook_item_id) {
    return { state: 'manual', title: pair.ebook_title, ebookItemId: pair.ebook_item_id, effectiveSourceId: pair.ebook_item_id };
  }
  if (attached) {
    return { state: 'attached', title: item.ebook.filename, effectiveSourceId: job.abs.item_id };
  }
  if (pair?.ebook_item_id) {
    return { state: 'auto', title: pair.ebook_title, confidence: pair.confidence, ebookItemId: pair.ebook_item_id, effectiveSourceId: pair.ebook_item_id };
  }
  return { state: 'none' };
}

async function loadPipelineExtras(job) {
  if (!job.abs?.item_id) return;
  try {
    const item = await api(`/api/abs/items/${encodeURIComponent(job.abs.item_id)}`);
    if (state.pipeline.jobId !== job.id) return;
    state.pipeline.item = item;
    if (state.detailJob?.id === job.id) renderPipeline(state.detailJob);
  } catch (_) {
    if (state.pipeline.jobId !== job.id) return;
    state.pipeline.item = null;
    if (state.detailJob?.id === job.id) renderPipeline(state.detailJob);
  }
}

function openJobPairPicker(job) {
  const item = state.pipeline.item;
  openPairPicker({
    item_id: job.abs.item_id,
    title: job.abs.title || job.name,
    author: job.abs.author || '',
    paired_ebook_id: item?.ebook_pair?.ebook_item_id,
    paired_ebook_title: item?.ebook_pair?.ebook_title,
    pair_manual: item?.ebook_pair?.manual,
  });
}

// refreshPipelinePairing re-pulls the ABS item after a pair change affecting
// the currently displayed job, so the pairing/corrections rows reflect the
// new state (including corrections staleness).
function refreshPipelinePairing(item) {
  const job = state.detailJob;
  if (!job?.abs?.item_id || job.abs.item_id !== item.item_id) return;
  state.pipeline.item = undefined;
  loadPipelineExtras(job);
}

async function cancelJob(job) {
  try {
    await api(`/api/jobs/${job.id}/cancel`, { method: 'POST' });
    await refreshJobs();
  } catch (error) {
    el.detailError.textContent = error.message;
    el.detailError.classList.remove('hidden');
  }
}

async function retryJob(job) {
  try {
    await api(`/api/jobs/${job.id}/retry`, { method: 'POST' });
    resetPlayback();
    state.transcriptJobId = null;
    state.transcript = null;
    await refreshJobs();
  } catch (error) {
    el.detailError.textContent = error.message;
    el.detailError.classList.remove('hidden');
  }
}

async function publishJob(job) {
  if (state.pipeline.publishing) return;
  state.pipeline.publishing = true;
  state.pipeline.publishFeedback = 'Publishing transcript sidecars…';
  renderPipeline(job);
  try {
    const result = await api(`/api/jobs/${job.id}/publish`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      // The rendered checkbox is authoritative: staleness pre-checks it even
      // when persisted state is still false, and the user can always uncheck.
      body: JSON.stringify({ formats: ['vtt', 'srt'], overwrite: document.querySelector('[data-pipeline-overwrite]')?.checked ?? state.pipeline.publishOverwrite }),
    });
    const failed = (result.files || []).filter(file => file.status === 'failed');
    const skipped = (result.files || []).filter(file => file.status === 'skipped');
    const published = (result.files || []).filter(file => file.status === 'published');
    const partial = (result.files || []).filter(file => file.partial);
    if (state.selectedId === job.id) {
      const summary = `published ${published.length} file(s), skipped ${skipped.length}, failed ${failed.length}${partial.length ? ` · ${partial.length} partially written` : ''}${result.scan_triggered ? ' · Audiobookshelf scan triggered' : ''}${result.scan_error ? ` · scan error: ${result.scan_error}` : ''}${result.state_error ? ` · ${result.state_error}` : ''}`;
      const noteworthy = (result.files || []).filter(file => file.status !== 'published' || file.partial);
      state.pipeline.publishFeedback = noteworthy.length
        ? `<div class="${failed.length || result.state_error ? 'pipeline-error' : ''}">${escapeHtml(summary)}</div><ul class="publish-results">${noteworthy.map(file => `<li><span class="publish-result ${escapeHtml(file.status)}">${escapeHtml(file.status)}</span> ${escapeHtml(file.name)}${file.error ? ` — ${escapeHtml(file.error)}` : ''}</li>`).join('')}</ul>`
        : `<div class="${failed.length || result.state_error ? 'pipeline-error' : ''}">${escapeHtml(summary)}</div>`;
    }
    await refreshJobs();
  } catch (error) {
    if (state.selectedId === job.id) {
      state.pipeline.publishFeedback = `<div class="pipeline-error">${escapeHtml(error.message)}</div>`;
    }
  } finally {
    state.pipeline.publishing = false;
    if (state.detailJob?.id === job.id) renderPipeline(state.detailJob);
  }
}

function scrollToPanel(panel) {
  panel?.scrollIntoView({ behavior: 'smooth', block: 'start' });
}

function parseChapterTime(value) {
  const trimmed = String(value).trim();
  if (!trimmed) return null;
  if (/^\d+(\.\d+)?$/.test(trimmed)) return parseFloat(trimmed);
  const parts = trimmed.split(':');
  if (parts.length < 2 || parts.length > 3) return null;
  let total = 0;
  for (const part of parts) {
    const n = parseFloat(part);
    if (Number.isNaN(n) || n < 0) return null;
    total = total * 60 + n;
  }
  return total;
}

function formatChapterTime(seconds) {
  const total = Math.round(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const sec = total % 60;
  if (h > 0) return `${h}:${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}`;
  return `${m}:${String(sec).padStart(2, '0')}`;
}

async function loadChapters(job) {
  state.chaptersJob = job;
  state.chapters = null;
  el.chaptersPanel.classList.add('hidden');
  el.chaptersUpload.classList.add('hidden');
  el.chaptersStatus.textContent = '';
  el.chaptersToggle.classList.add('hidden');
  el.chaptersList.classList.remove('hidden');
  if (job && job.status === 'complete') {
    el.chaptersPanel.classList.remove('hidden');
  }
  if (!job || !job.chapter_count) return;
  try {
    const artifact = await api(`/api/jobs/${encodeURIComponent(job.id)}/chapters`);
    state.chapters = artifact;
    renderChapters(job, artifact);
  } catch (error) {
    if (!/404|not found/i.test(error.message)) {
      el.chaptersStatus.textContent = `chapters unavailable: ${error.message}`;
    }
  }
}

function renderChapters(job, artifact) {
  if (!artifact || !artifact.candidates || artifact.candidates.length === 0) {
    el.chaptersPanel.classList.add('hidden');
    return;
  }
  el.chaptersPanel.classList.remove('hidden');
  const sourceLabels = { cue: 'cue sheet', embedded: 'embedded metadata', transcript: 'transcript heuristics' };
  el.chaptersMeta.textContent = `${artifact.candidates.length} candidates · ${sourceLabels[artifact.source] || artifact.source}${artifact.cue_file ? ` · ${artifact.cue_file}` : ''}`;
  el.chaptersList.innerHTML = '';

  // Long candidate lists (100+ chapters is normal) start collapsed: the
  // pipeline row always carries the count, so the fold hides nothing urgent.
  const foldAt = 30;
  const foldable = artifact.candidates.length > foldAt;
  if (foldable) {
    el.chaptersToggle.classList.remove('hidden');
    el.chaptersToggle.textContent = state.chaptersExpanded
      ? 'hide chapter list'
      : `review ${artifact.candidates.length} chapter candidates`;
    el.chaptersList.classList.toggle('hidden', !state.chaptersExpanded);
  } else {
    el.chaptersToggle.classList.add('hidden');
    el.chaptersList.classList.remove('hidden');
  }

  const heuristic = artifact.source !== 'transcript' && Array.isArray(artifact.heuristic_candidates)
    ? artifact.heuristic_candidates : [];

  artifact.candidates.forEach((candidate, index) => {
    const row = document.createElement('div');
    row.className = 'chapter-row';

    const preview = document.createElement('button');
    preview.type = 'button';
    preview.className = 'ghost chapter-preview';
    preview.dataset.previewIndex = index;
    if (state.preview.active && state.preview.row === index) {
      preview.textContent = 'stop';
      preview.classList.add('playing');
    } else {
      preview.textContent = 'preview';
    }
    preview.title = 'play the audio around this chapter boundary';
    preview.addEventListener('click', () => {
      if (state.preview.active && state.preview.row === index) {
        stopChapterPreview();
      } else {
        previewChapterBoundary(job, candidate, index);
      }
    });
    row.appendChild(preview);

    const timeInput = document.createElement('input');
    timeInput.className = 'chapter-time-input';
    timeInput.type = 'text';
    timeInput.value = formatChapterTime(candidate.start);
    timeInput.title = 'chapter start time (h:mm:ss or seconds)';
    timeInput.addEventListener('change', () => {
      const parsed = parseChapterTime(timeInput.value);
      if (parsed === null || parsed < 0) {
        timeInput.value = formatChapterTime(candidate.start);
        return;
      }
      candidate.start = parsed;
      candidate.edited = true;
      // End defaults to the next chapter's start at upload; when the user
      // moves a start past the current end, stretch the end minimally so the
      // server-side monotonic validation can still pass.
      if (candidate.end <= candidate.start) {
        candidate.end = candidate.start + 1;
      }
      timeInput.value = formatChapterTime(candidate.start);
    });
    row.appendChild(timeInput);

    const titleInput = document.createElement('input');
    titleInput.className = 'chapter-title-input';
    titleInput.type = 'text';
    titleInput.value = candidate.title;
    titleInput.addEventListener('input', () => {
      candidate.title = titleInput.value;
      candidate.edited = true;
    });
    row.appendChild(titleInput);

    const confidence = document.createElement('span');
    confidence.className = 'chapter-confidence';
    confidence.textContent = `${Math.round(candidate.confidence * 100)}%`;
    confidence.title = (candidate.evidence || []).join('\n');
    row.appendChild(confidence);

    // Corroboration: when exact evidence (cue/embedded) won, the preserved
    // transcript heuristics tell the reviewer whether the narrator actually
    // announces a chapter near this boundary.
    if (heuristic.length) {
      const nearest = heuristic.reduce((best, entry) => {
        const gap = Math.abs(entry.start - candidate.start);
        return best === null || gap < best.gap ? { entry, gap } : best;
      }, null);
      const note = document.createElement('span');
      note.className = 'chapter-corroboration';
      if (nearest && nearest.gap <= 30) {
        const delta = nearest.entry.start - candidate.start;
        note.textContent = `spoken marker ${delta >= 0 ? '+' : '−'}${formatChapterTime(Math.abs(delta))}`;
        note.title = `transcript heuristic: “${nearest.entry.title}” at ${formatChapterTime(nearest.entry.start)}`;
        note.classList.add('corroborated');
      } else {
        note.textContent = 'no spoken marker nearby';
        note.title = 'no transcript announcement within 30s of this boundary';
      }
      row.appendChild(note);
    }

    const remove = document.createElement('button');
    remove.type = 'button';
    remove.className = 'ghost chapter-remove';
    remove.textContent = '×';
    remove.title = 'remove candidate';
    remove.addEventListener('click', () => {
      artifact.candidates.splice(index, 1);
      renderChapters(job, artifact);
    });
    row.appendChild(remove);

    el.chaptersList.appendChild(row);
  });
  if (job.abs && job.abs.item_id && job.status === 'complete') {
    el.chaptersUpload.classList.remove('hidden');
  }
}

// --- Chapter boundary preview ---
// Chapter candidates are in whole-book merged time while audio streams per
// file. Files concatenate in order, so cumulative durations map one timeline
// onto the other. The preview uses its own hidden audio element so the
// transcript-playback panel is never disturbed.

const previewLeadSeconds = 2;
const previewTailSeconds = 6;

function locateMergedTime(job, seconds) {
  const files = job.files || [];
  let offset = 0;
  for (let index = 0; index < files.length; index++) {
    const duration = files[index].duration || 0;
    if (duration <= 0) return null;
    if (seconds < offset + duration || index === files.length - 1) {
      return { index, offset: Math.max(0, Math.min(seconds - offset, duration - 0.25)) };
    }
    offset += duration;
  }
  return null;
}

function previewChapterBoundary(job, candidate, rowIndex) {
  const start = Math.max(0, candidate.start - previewLeadSeconds);
  const location = locateMergedTime(job, start);
  if (!location) {
    toast('Audio unavailable for chapter preview', 'error');
    return;
  }
  const player = el.chapterPreviewPlayer;
  const fileKey = `${job.id}:${location.index}`;
  state.preview.active = true;
  state.preview.row = rowIndex;
  state.preview.stopAt = location.offset + previewLeadSeconds + previewTailSeconds;
  markPreviewButtons();
  const begin = () => {
    player.currentTime = location.offset;
    player.play().catch(() => {
      toast('Preview playback blocked — audio may be unavailable', 'error');
      stopChapterPreview();
    });
  };
  if (state.preview.fileKey !== fileKey || !player.src) {
    state.preview.fileKey = fileKey;
    player.src = `/api/jobs/${job.id}/files/${location.index + 1}/audio`;
    player.addEventListener('loadedmetadata', begin, { once: true });
    player.load();
  } else {
    begin();
  }
}

function stopChapterPreview() {
  state.preview.active = false;
  state.preview.row = -1;
  state.preview.fileKey = '';
  const player = el.chapterPreviewPlayer;
  if (player) {
    player.pause();
    player.removeAttribute('src');
    player.load();
  }
  markPreviewButtons();
}

function markPreviewButtons() {
  for (const button of el.chaptersList.querySelectorAll('.chapter-preview')) {
    const playing = state.preview.active && Number(button.dataset.previewIndex) === state.preview.row;
    button.textContent = playing ? 'stop' : 'preview';
    button.classList.toggle('playing', playing);
  }
}

async function detectChapters(job) {
  el.chaptersStatus.textContent = 'detecting chapter evidence…';
  try {
    const artifact = await api(`/api/jobs/${encodeURIComponent(job.id)}/chapters/detect`, { method: 'POST' });
    if (artifact && artifact.candidates && artifact.candidates.length > 0) {
      state.chapters = artifact;
      state.chaptersExpanded = true;
      renderChapters(job, artifact);
      el.chaptersStatus.textContent = '';
      scrollToPanel(el.chaptersPanel);
    } else {
      el.chaptersStatus.textContent = 'no chapter evidence found in cue sheets, embedded metadata, or transcript text';
    }
    refreshJobs();
  } catch (error) {
    el.chaptersStatus.textContent = `detection failed: ${error.message}`;
  }
}


async function uploadChapters(job) {
  const artifact = state.chapters;
  if (!artifact || !artifact.candidates || artifact.candidates.length === 0) return;
  const count = artifact.candidates.length;
  if (!window.confirm(`Upload ${count} chapters to Audiobookshelf for "${job.abs.title || job.name}"? Existing chapters are backed up to the job first.`)) {
    return;
  }
  el.chaptersUpload.disabled = true;
  el.chaptersStatus.textContent = 'uploading chapters…';
  try {
    const chapters = artifact.candidates.map((candidate) => ({
      title: candidate.title,
      start: candidate.start,
      end: candidate.end,
    }));
    const result = await api(`/api/jobs/${encodeURIComponent(job.id)}/chapters/upload`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ chapters }),
    });
    el.chaptersStatus.textContent = `uploaded ${result.chapters} chapters to Audiobookshelf`;
    el.chaptersUpload.classList.add('hidden');
    toast(`Uploaded ${result.chapters} chapters to Audiobookshelf`, 'success');
    refreshJobs();
  } catch (error) {
    el.chaptersStatus.textContent = `upload failed: ${error.message}`;
    el.chaptersUpload.disabled = false;
  }
}


// --- EPUB pairing picker ---
// Ebook catalog is cached for the session of the modal; rescans refresh it
// on next open. Sorting puts plausible title matches first so the common
// case is one click with no searching.

function pairNormalize(text) {
  return (text || '').toLowerCase().replace(/[^\p{L}\p{N} ]/gu, ' ').replace(/\s+/g, ' ').trim();
}

function pairScore(audiobookTitle, ebookTitle) {
  const a = pairNormalize(audiobookTitle);
  const e = pairNormalize(ebookTitle);
  if (!a || !e) return 0;
  if (a === e) return 100;
  if (e.includes(a) || a.includes(e)) return 80;
  const aWords = new Set(a.split(' '));
  const eWords = new Set(e.split(' '));
  let shared = 0;
  for (const word of aWords) if (eWords.has(word)) shared++;
  return Math.round((shared / Math.max(aWords.size, 1)) * 60);
}

async function openPairPicker(item) {
  state.pairItem = item;
  el.pairModalFor.textContent = `${item.title || item.item_id}${item.author ? ` — ${item.author}` : ''}`;
  el.pairSearch.value = '';
  el.pairClear.classList.toggle('hidden', !item.pair_manual);
  el.pairModal.classList.remove('hidden');
  el.pairResults.innerHTML = '<div class="pair-empty">loading ebook catalog…</div>';
  el.pairSearch.focus();
  try {
    const data = await api('/api/ebooks');
    if (state.pairItem !== item) return;
    state.ebookCatalog = (data.items || []).filter(ebook => ebook.format === 'epub');
    renderPairResults();
  } catch (error) {
    el.pairResults.innerHTML = `<div class="pair-empty">ebook catalog unavailable: ${escapeHtml(error.message)}</div>`;
  }
}

function renderPairResults() {
  const item = state.pairItem;
  if (!item) return;
  const query = pairNormalize(el.pairSearch.value);
  const scored = (state.ebookCatalog || []).map((ebook) => {
    let score = pairScore(item.title, ebook.title);
    if (query) {
      const haystack = pairNormalize(`${ebook.title} ${ebook.author || ''}`);
      if (!haystack.includes(query)) return null;
      score += 1; // ties broken toward query matches
    }
    return { ebook, score };
  }).filter(Boolean);
  scored.sort((a, b) => b.score - a.score || (a.ebook.title || '').localeCompare(b.ebook.title || ''));
  const shown = scored.slice(0, 80);
  el.pairResults.innerHTML = '';
  if (!shown.length) {
    el.pairResults.innerHTML = '<div class="pair-empty">no ebooks match — scan the library first, or the ebook may not be in Audiobookshelf</div>';
    return;
  }
  for (const { ebook } of shown) {
    const row = document.createElement('div');
    row.className = 'pair-result' + (item.paired_ebook_id === ebook.item_id ? ' pair-current' : '');
    const title = document.createElement('span');
    title.className = 'pair-title';
    title.textContent = ebook.title || ebook.item_id;
    const author = document.createElement('span');
    author.className = 'pair-author';
    author.textContent = ebook.author || '';
    row.appendChild(title);
    row.appendChild(author);
    row.addEventListener('click', () => setPair(item, ebook));
    el.pairResults.appendChild(row);
  }
}

async function setPair(item, ebook) {
  const fromBookSelection = state.abs.selectedItem === item;
  const itemID = encodeURIComponent(item.item_id);
  const path = fromBookSelection ? `/api/abs/items/${itemID}/epub-match` : `/api/inventory/items/${itemID}/pair`;
  try {
    await api(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ebook_item_id: ebook.item_id }),
    });
    item.paired_ebook_id = ebook.item_id;
    item.paired_ebook_title = ebook.title;
    item.pair_manual = true;
    item.pair_confidence = 1;
    closePairPicker();
    updateInventoryRow(item);
    if (state.abs.selectedItem === item) renderABSBookPair(item);
    refreshPipelinePairing(item);
    toast(`Paired "${item.title}" with "${ebook.title}"`, 'success');
  } catch (error) {
    if (fromBookSelection) showABSError(error.message);
    if (state.pairItem === item) el.pairResults.innerHTML = `<div class="pair-empty">pairing failed: ${escapeHtml(error.message)}</div>`;
  }
}

async function clearPair() {
  const item = state.pairItem;
  if (!item) return;
  try {
    await api(`/api/inventory/items/${encodeURIComponent(item.item_id)}/pair`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ebook_item_id: '' }),
    });
    delete item.paired_ebook_id;
    delete item.paired_ebook_title;
    delete item.pair_manual;
    item.pair_confidence = 0;
    closePairPicker();
    updateInventoryRow(item);
    if (state.abs.selectedItem === item) renderABSBookPair(item);
    refreshPipelinePairing(item);
    toast(`Cleared manual pairing for "${item.title}"`, 'success');
  } catch (error) {
    el.pairResults.innerHTML = `<div class="pair-empty">clear failed: ${escapeHtml(error.message)}</div>`;
  }
}

function closePairPicker() {
  el.pairModal.classList.add('hidden');
  state.pairItem = null;
}

function coverageLabel(item) {
  if (item.active_job_id) return 'transcribing';
  return item.coverage || 'unknown';
}

function inventoryVisibleItems() {
  const query = (el.inventorySearch.value || '').toLowerCase().trim();
  const ebookFilter = el.inventoryEbookFilter.value;
  return state.inventory.items.filter((item) => {
    if (ebookFilter) {
      const paired = Boolean(item.paired_ebook_id);
      if (ebookFilter === 'paired' && !paired) return false;
      if (ebookFilter === 'manual' && !(paired && item.pair_manual)) return false;
      if (ebookFilter === 'attached' && !item.has_ebook) return false;
      if (ebookFilter === 'unpaired' && (paired || item.has_ebook)) return false;
    }
    if (!query) return true;
    return (item.title || '').toLowerCase().includes(query) || (item.author || '').toLowerCase().includes(query);
  });
}

function inventoryCompare(a, b) {
  const { key, dir } = state.inventory.sort;
  let result = 0;
  if (key === 'title') {
    result = (a.title || '').localeCompare(b.title || '');
  } else if (key === 'duration') {
    // Unknown durations always sort last regardless of direction.
    const ad = a.duration || Infinity;
    const bd = b.duration || Infinity;
    if (ad !== bd) return (ad < bd ? -1 : 1) * dir;
    return (a.title || '').localeCompare(b.title || '');
  } else if (key === 'files') {
    result = (a.audio_files || 0) - (b.audio_files || 0);
  } else if (key === 'coverage') {
    const order = { transcribing: 0, missing: 1, partial: 2, complete: 3, unsupported: 4, unknown: 5 };
    result = (order[coverageLabel(a)] ?? 5) - (order[coverageLabel(b)] ?? 5);
  }
  if (result === 0 && key !== 'title') result = (a.title || '').localeCompare(b.title || '');
  return result * dir;
}

function updateSortHeaders() {
  for (const th of document.querySelectorAll('.inventory-table th.sortable')) {
    th.classList.remove('sort-asc', 'sort-desc');
    if (th.dataset.sort === state.inventory.sort.key) {
      th.classList.add(state.inventory.sort.dir === 1 ? 'sort-asc' : 'sort-desc');
    }
  }
}

function renderInventory() {
  const inv = state.inventory;
  const summary = inv.summary;
  if (inv.scanning) {
    el.inventoryStatus.textContent = 'scanning Audiobookshelf libraries…';
  } else if (inv.lastError) {
    el.inventoryStatus.textContent = `scan failed: ${inv.lastError}`;
  } else if (summary && summary.total_items > 0) {
    el.inventoryStatus.textContent = `${summary.total_items} books scanned${inv.lastScan ? ` · last scan ${new Date(inv.lastScan).toLocaleString()}` : ''}`;
  } else {
    el.inventoryStatus.textContent = 'inventory not scanned yet — run a scan';
  }
  el.inventoryScan.disabled = inv.scanning;
  el.inventoryScan.textContent = inv.scanning ? 'Scanning…' : 'Scan library';

  if (summary && summary.total_items > 0) {
    el.inventorySummary.classList.remove('hidden');
    el.inventorySummary.innerHTML = '';
    const parts = [
      ['complete', summary.complete],
      ['partial', summary.partial],
      ['missing', summary.missing],
      ['active jobs', summary.active_jobs],
    ];
    for (const [label, count] of parts) {
      const chip = document.createElement('span');
      chip.className = `inventory-chip inventory-chip-${label.replace(' ', '-')}`;
      chip.textContent = `${count} ${label}`;
      el.inventorySummary.appendChild(chip);
    }
  } else {
    el.inventorySummary.classList.add('hidden');
  }

  const visible = inventoryVisibleItems();
  visible.sort(inventoryCompare);
  updateSortHeaders();
  state.inventory.visible = visible;
  state.inventory.renderedCount = 0;
  el.inventoryEmpty.classList.toggle('hidden', visible.length > 0);
  el.inventoryTableBody.innerHTML = '';
  appendInventoryBatch();
  renderInventoryBatchButton();
}

// Rows are string-built in batches of 120 and appended as the sentinel row
// scrolls into view. Rendering all 1,100+ rows eagerly cost ~220ms of
// blocking layout work per refresh; a batch costs single-digit milliseconds
// and scrolling amortizes the rest. Event handling is delegated to the tbody
// (wired once in wireEvents), so rows themselves carry no listeners.
const INVENTORY_BATCH = 120;

function inventoryRowHtml(item) {
  const id = escapeHtml(item.item_id);
  const selectable = !item.active_job_id && item.coverage !== 'complete' && item.coverage !== 'unsupported';
  const checked = state.inventory.selected.has(item.item_id) ? ' checked' : '';
  const disabled = selectable ? '' : ' disabled';
  const coverage = coverageLabel(item);
  const duration = item.duration ? `${(item.duration / 3600).toFixed(1)}h` : '—';

  let ebook = '';
  if (item.paired_ebook_id) {
    const label = item.pair_manual ? 'paired (manual)' : `paired ${Math.round((item.pair_confidence || 0) * 100)}%`;
    ebook += `<span class="coverage-badge coverage-complete" title="${escapeHtml(item.paired_ebook_title || item.paired_ebook_id)}">${label}</span> `;
  } else if (item.has_ebook) {
    ebook += 'attached ';
  } else {
    ebook += '— ';
  }
  ebook += `<button type="button" class="ghost pair-button" data-pair-item="${id}" title="pair an ebook manually for vocabulary correction">${item.paired_ebook_id ? 'change' : 'pair…'}</button>`;

  let automation = `<button type="button" class="ghost inventory-exclude" data-exclude-item="${id}" title="${item.excluded ? 'Click to include in nightly automation' : 'Click to exclude from nightly automation'}">${item.excluded ? 'excluded' : 'auto'}</button>`;
  if (item.auto_attempts > 0 && item.failure_reason) {
    automation += `<div class="inventory-failure" title="${escapeHtml(item.failure_reason)}">${item.auto_attempts} attempt${item.auto_attempts > 1 ? 's' : ''} failed</div>`;
  }

  return `<tr class="inventory-row inventory-${escapeHtml(item.coverage)}">
    <td class="inventory-check"><input type="checkbox" data-select-item="${id}"${checked}${disabled}></td>
    <td><div class="inventory-title">${escapeHtml(item.title || item.item_id)}</div><div class="inventory-author">${escapeHtml(item.author || '')}</div></td>
    <td><span class="coverage-badge coverage-${coverage}">${coverage}</span></td>
    <td>${item.complete_files}/${item.audio_files}</td>
    <td>${duration}</td>
    <td>${ebook}</td>
    <td>${automation}</td>
  </tr>`;
}

function appendInventoryBatch() {
  const visible = state.inventory.visible || [];
  const start = state.inventory.renderedCount;
  const sentinel = document.getElementById('inventorySentinel');
  if (sentinel) sentinel.remove();
  if (start >= visible.length) return;
  const batch = visible.slice(start, start + INVENTORY_BATCH);
  state.inventory.renderedCount += batch.length;
  let html = batch.map(inventoryRowHtml).join('');
  if (state.inventory.renderedCount < visible.length) {
    html += `<tr id="inventorySentinel"><td colspan="7" class="inventory-sentinel">loading more…</td></tr>`;
  }
  el.inventoryTableBody.insertAdjacentHTML('beforeend', html);
  observeInventorySentinel();
}

let inventoryObserver = null;
function observeInventorySentinel() {
  const sentinel = document.getElementById('inventorySentinel');
  if (!sentinel) return;
  if (!inventoryObserver) {
    // Root is the viewport: correct both for the desktop internal-scroll
    // wrap and for mobile, where the wrap is non-scrolling and the page
    // itself scrolls.
    inventoryObserver = new IntersectionObserver((entries) => {
      if (entries.some(entry => entry.isIntersecting)) appendInventoryBatch();
    }, { root: null, rootMargin: '600px' });
  }
  inventoryObserver.disconnect();
  inventoryObserver.observe(sentinel);
}

function inventoryItemById(id) {
  return state.inventory.items.find(item => item.item_id === id);
}

// Re-render a single inventory row in place. Rows below the rendered depth
// don't exist in the DOM — skipping them is fine since their eventual batch
// render reads the same mutated item data.
function updateInventoryRow(item) {
  const checkbox = el.inventoryTableBody.querySelector(`input[data-select-item="${CSS.escape(item.item_id)}"]`);
  const row = checkbox ? checkbox.closest('tr') : null;
  if (!row) return;
  const template = document.createElement('template');
  template.innerHTML = inventoryRowHtml(item).trim();
  row.replaceWith(template.content.firstChild);
}

async function toggleInventoryExclude(item) {
  if (!item) return;
  try {
    await api(`/api/inventory/items/${encodeURIComponent(item.item_id)}/exclude`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ excluded: !item.excluded }),
    });
    item.excluded = !item.excluded;
    // Surgical update: flip just this row's button instead of re-rendering.
    const button = el.inventoryTableBody.querySelector(`[data-exclude-item="${CSS.escape(item.item_id)}"]`);
    if (button) {
      button.textContent = item.excluded ? 'excluded' : 'auto';
      button.title = item.excluded ? 'Click to include in nightly automation' : 'Click to exclude from nightly automation';
    }
    toast(item.excluded ? `Excluded "${item.title}" from automation` : `Included "${item.title}" in automation`);
  } catch (error) {
    toast(`Exclude failed: ${error.message}`, 'error');
  }
}

function renderInventoryBatchButton() {
  const count = state.inventory.selected.size;
  el.inventoryTranscribeSelected.disabled = count === 0;
  el.inventoryTranscribeSelected.textContent = count === 0 ? 'transcribe selected' : `transcribe selected (${count})`;
}

async function loadInventory() {
  try {
    const coverage = el.inventoryFilter.value;
    const query = coverage ? `?coverage=${encodeURIComponent(coverage)}` : '';
    const data = await api(`/api/inventory${query}`);
    state.inventory.items = data.items || [];
    state.inventory.summary = data.summary;
    state.inventory.scanning = Boolean(data.scanning);
    state.inventory.lastScan = data.last_scan || '';
    state.inventory.lastError = data.last_error || '';
    state.inventory.loaded = true;
    // Drop selections for rows no longer selectable.
    for (const id of [...state.inventory.selected]) {
      const item = state.inventory.items.find((candidate) => candidate.item_id === id);
      if (!item || item.active_job_id || item.coverage === 'complete') state.inventory.selected.delete(id);
    }
    renderInventory();
    if (state.inventory.scanning) {
      setTimeout(() => { if (state.workflow === 'library') loadInventory(); }, 2000);
    }
  } catch (error) {
    el.inventoryStatus.textContent = `inventory unavailable: ${error.message}`;
  }
}

async function startInventoryScan() {
  el.inventoryScan.disabled = true;
  try {
    await api('/api/inventory/scan', { method: 'POST' });
    state.inventory.scanning = true;
    renderInventory();
    setTimeout(loadInventory, 1500);
  } catch (error) {
    el.inventoryStatus.textContent = `scan failed to start: ${error.message}`;
    el.inventoryScan.disabled = false;
  }
}

async function batchTranscribeSelected() {
  const ids = [...state.inventory.selected];
  if (ids.length === 0) return;
  el.inventoryTranscribeSelected.disabled = true;
  el.inventoryBatchStatus.textContent = `submitting ${ids.length} books…`;
  try {
    const data = await api('/api/inventory/batch-transcribe', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ item_ids: ids }),
    });
    const results = data.results || [];
    const queued = results.filter((r) => r.status === 'queued').length;
    const skipped = results.filter((r) => r.status === 'skipped').length;
    const failed = results.filter((r) => r.status === 'failed').length;
    el.inventoryBatchStatus.textContent = `${queued} queued · ${skipped} already active · ${failed} failed`;
    toast(queued ? `${queued} book${queued === 1 ? '' : 's'} queued for transcription` : 'No new books queued', queued ? 'success' : 'info');
    state.inventory.selected.clear();
    loadInventory();
    loadJobs();
  } catch (error) {
    el.inventoryBatchStatus.textContent = `batch failed: ${error.message}`;
    el.inventoryTranscribeSelected.disabled = false;
  }
}


// --- Audiobookshelf chapter hygiene dashboard ---

function hygieneItemById(id) {
  return state.hygiene.items.find(item => item.item_id === id);
}

function hygieneVisibleItems() {
  const query = (el.hygieneSearch.value || '').toLowerCase().trim();
  const items = !query ? [...state.hygiene.items] : state.hygiene.items.filter(item =>
    (item.title || '').toLowerCase().includes(query)
    || (item.author || '').toLowerCase().includes(query)
    || (item.asin || '').toLowerCase().includes(query));
  items.sort(hygieneCompare);
  return items;
}

function hygieneCompare(a, b) {
  const { key, dir } = state.hygiene.sort;
  let result = 0;
  if (key === 'chapters') {
    const rank = { invalid: 0, none: 1, single: 2, file: 3, metadata: 4 };
    result = (rank[a.chapter_kind] ?? 5) - (rank[b.chapter_kind] ?? 5);
    if (result === 0) result = (a.chapter_count || 0) - (b.chapter_count || 0);
  } else if (key === 'asin') {
    result = Number(Boolean(a.asin)) - Number(Boolean(b.asin));
  } else if (key === 'lookup') {
    const rank = { error: 0, not_checked: 1, no_asin: 2, not_found: 3, found: 4 };
    result = (rank[a.lookup_status || 'not_checked'] ?? 1) - (rank[b.lookup_status || 'not_checked'] ?? 1);
    if (result === 0) result = (a.lookup_chapter_count || 0) - (b.lookup_chapter_count || 0);
  } else if (key === 'validation') {
    const rank = { not_run: 0, insufficient_evidence: 1, corrections_suggested: 2, partially_applied: 3, clean: 4, applied: 5 };
    result = (rank[a.validation_status || 'not_run'] ?? 0) - (rank[b.validation_status || 'not_run'] ?? 0);
  } else {
    result = (a.title || '').localeCompare(b.title || '') || (a.author || '').localeCompare(b.author || '');
  }
  if (result === 0 && key !== 'title') result = (a.title || '').localeCompare(b.title || '');
  return result * dir;
}

function updateHygieneSortHeaders() {
  for (const th of document.querySelectorAll('.hygiene-table th.sortable')) {
    th.classList.remove('sort-asc', 'sort-desc');
    if (th.dataset.hygieneSort === state.hygiene.sort.key) {
      th.classList.add(state.hygiene.sort.dir === 1 ? 'sort-asc' : 'sort-desc');
    }
  }
}

function chapterKindMeta(kind) {
  return {
    none: ['none', 'bad', 'no chapters'],
    single: ['single', 'warn', 'one chapter'],
    file: ['file', 'warn', 'file-generated'],
    metadata: ['metadata', 'good', 'structured'],
    invalid: ['invalid', 'bad', 'invalid'],
  }[kind] || ['unknown', 'warn', 'unknown'];
}

function lookupMeta(item) {
  switch (item.lookup_status) {
    case 'found': return ['good', `${item.lookup_chapter_count || 0} found`];
    case 'not_found': return ['warn', 'not found'];
    case 'no_asin': return ['warn', 'no ASIN'];
    case 'error': return ['bad', 'lookup error'];
    default: return ['muted', item.asin ? 'not checked' : 'no ASIN'];
  }
}

function validationMeta(item) {
  if (item.validation_needs_rerun) return ['warn', 'stale — rerun'];
  switch (item.validation_status) {
    case 'clean': return ['good', 'clean'];
    case 'corrections_suggested': return ['warn', 'corrections'];
    case 'insufficient_evidence': return ['muted', 'weak evidence'];
    case 'applied': return ['good', 'applied'];
    case 'partially_applied': return ['warn', 'partially applied'];
    case 'unavailable': return ['bad', 'unavailable'];
    default: return item.complete_job_id ? ['muted', 'not run'] : ['muted', 'no transcript'];
  }
}

async function loadChapterHygiene() {
  if (state.workflow !== 'chapters') return;
  try {
    const filter = el.hygieneFilter.value || 'attention';
    const params = new URLSearchParams({ filter });
    if (el.hygieneLibrary.value) params.set('library', el.hygieneLibrary.value);
    const data = await api(`/api/abs/chapter-hygiene?${params}`);
    state.hygiene.items = data.items || [];
    state.hygiene.summary = data.summary;
    state.hygiene.scanning = Boolean(data.scanning);
    state.hygiene.scanStale = Boolean(data.scan_stale);
    state.hygiene.lastScan = data.last_scan || '';
    state.hygiene.lastError = data.last_error || '';
    state.hygiene.loaded = true;
    for (const id of [...state.hygiene.selected]) {
      if (!hygieneItemById(id)) state.hygiene.selected.delete(id);
    }
    renderChapterHygiene();
    if (state.hygiene.scanning) {
      setTimeout(() => { if (state.workflow === 'chapters') loadChapterHygiene(); }, 2000);
    }
  } catch (error) {
    el.hygieneStatus.textContent = `chapter hygiene unavailable: ${error.message}`;
  }
}

function renderHygieneStats(summary) {
  el.hygieneStats.innerHTML = '';
  if (!summary) return;
  const cards = [
    ['needs attention', summary.needs_attention, 'warn'],
    ['file-generated', summary.file + summary.single, 'warn'],
    ['lookup candidates', summary.lookup_candidates, 'accent'],
    ['provider chapters', summary.lookup_found, 'good'],
    ['validations run', summary.validation_run, 'accent'],
    ['structured metadata', summary.metadata, 'good'],
  ];
  for (const [label, count, kind] of cards) {
    const card = document.createElement('div');
    card.className = `hygiene-stat hygiene-stat-${kind}`;
    card.innerHTML = `<strong>${count || 0}</strong><span>${escapeHtml(label)}</span>`;
    el.hygieneStats.appendChild(card);
  }
}

// Config arrives asynchronously after the first render, so the scan button
// state is synced both here and once configuration loads.
function syncHygieneScanButton() {
  el.hygieneScan.disabled = Boolean(state.hygiene.scanning) || !state.config?.abs_configured;
}

function renderChapterHygiene() {
  const hyg = state.hygiene;
  const summary = hyg.summary;
  if (hyg.scanning || hyg.lastError || !(summary && summary.total > 0)) {
    el.hygieneStatus.classList.remove('hygiene-status-stale');
  }
  if (hyg.scanning) {
    el.hygieneStatus.textContent = 'scanning Audiobookshelf libraries…';
  } else if (hyg.lastError) {
    el.hygieneStatus.textContent = `scan failed: ${hyg.lastError}`;
  } else if (summary && summary.total > 0) {
    const scanTime = hygieneTimestamp(hyg.lastScan);
    el.hygieneStatus.textContent = `${summary.total} books indexed${scanTime ? ` · last scan ${scanTime.toLocaleString()}` : ''}${hyg.scanStale ? ' — scan data is stale, changes made inside Audiobookshelf may be missing' : ''}`;
    el.hygieneStatus.classList.toggle('hygiene-status-stale', hyg.scanStale);
  } else {
    el.hygieneStatus.textContent = 'chapter inventory not scanned yet — run a scan';
  }
  syncHygieneScanButton();
  el.hygieneScan.textContent = hyg.scanning ? 'Scanning…' : 'Scan library';
  renderHygieneStats(summary);

  const visible = hygieneVisibleItems();
  state.hygiene.visible = visible;
  state.hygiene.renderedCount = 0;
  el.hygieneEmpty.classList.toggle('hidden', visible.length > 0);
  el.hygieneTableBody.innerHTML = '';
  appendHygieneBatch();
  renderHygieneBatchButtons();
  updateHygieneSortHeaders();
}

function hygieneTimestamp(value) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

function hygieneRowHtml(item) {
  const id = escapeHtml(item.item_id);
  const [kindClass, kindTone, kindLabel] = chapterKindMeta(item.chapter_kind);
  const [lookupTone, lookupLabel] = lookupMeta(item);
  const [validationTone, validationLabel] = validationMeta(item);
  const checked = state.hygiene.selected.has(item.item_id) ? ' checked' : '';
  const selected = state.hygiene.selectedItemId === item.item_id ? ' hygiene-row-selected' : '';
  const transcript = item.complete_job_id ? '<span class="coverage-badge coverage-complete">transcript</span> ' : '';
  const active = item.active_job_id ? '<span class="coverage-badge coverage-partial">transcribing</span> ' : '';
  return `<tr class="inventory-row hygiene-row${selected}" data-hygiene-item="${id}" tabindex="0">
    <td class="inventory-check"><input type="checkbox" data-hygiene-select="${id}"${checked}></td>
    <td><div class="inventory-title">${escapeHtml(item.title || item.item_id)}</div><div class="inventory-author">${escapeHtml(item.author || '')}</div>${transcript}${active}</td>
    <td><span class="hygiene-badge hygiene-${kindTone}">${kindLabel}</span><div class="hygiene-subtext">${item.chapter_count || 0} chapter${(item.chapter_count || 0) === 1 ? '' : 's'} · ${item.audio_files || 0} file${(item.audio_files || 0) === 1 ? '' : 's'}</div></td>
    <td>${item.asin ? `<span class="hygiene-asin" title="${escapeHtml(item.asin)}">yes</span>` : '<span class="hygiene-subtext">no</span>'}</td>
    <td><span class="hygiene-badge hygiene-${lookupTone}">${lookupLabel}</span>${item.lookup_error ? `<div class="hygiene-subtext" title="${escapeHtml(item.lookup_error)}">${escapeHtml(item.lookup_error)}</div>` : ''}</td>
    <td><span class="hygiene-badge hygiene-${validationTone}">${validationLabel}</span>${item.validation_summary ? `<div class="hygiene-subtext">${escapeHtml(item.validation_summary)}</div>` : ''}</td>
  </tr>`;
}

const HYGIENE_BATCH = 100;
function appendHygieneBatch() {
  const visible = state.hygiene.visible || [];
  const start = state.hygiene.renderedCount;
  const sentinel = document.getElementById('hygieneSentinel');
  if (sentinel) sentinel.remove();
  if (start >= visible.length) return;
  const batch = visible.slice(start, start + HYGIENE_BATCH);
  state.hygiene.renderedCount += batch.length;
  let html = batch.map(hygieneRowHtml).join('');
  if (state.hygiene.renderedCount < visible.length) {
    html += '<tr id="hygieneSentinel"><td colspan="6" class="inventory-sentinel">loading more…</td></tr>';
  }
  el.hygieneTableBody.insertAdjacentHTML('beforeend', html);
  observeHygieneSentinel();
}

let hygieneObserver = null;
function observeHygieneSentinel() {
  const sentinel = document.getElementById('hygieneSentinel');
  if (!sentinel) return;
  if (!hygieneObserver) {
    hygieneObserver = new IntersectionObserver((entries) => {
      if (entries.some(entry => entry.isIntersecting)) appendHygieneBatch();
    }, { root: null, rootMargin: '600px' });
  }
  hygieneObserver.disconnect();
  hygieneObserver.observe(sentinel);
}

function renderHygieneBatchButtons() {
  const count = state.hygiene.selected.size;
  el.hygieneLookupSelected.disabled = count === 0 || state.hygiene.busy;
  el.hygieneValidateSelected.disabled = count === 0 || state.hygiene.busy;
  el.hygieneLookupSelected.textContent = count ? `lookup selected (${count})` : 'lookup selected';
  el.hygieneValidateSelected.textContent = count ? `validate selected (${count})` : 'validate selected';
  el.hygieneApplySelected.disabled = count === 0 || state.hygiene.busy;
  el.hygieneApplySelected.textContent = count ? `apply selected (${count})` : 'apply selected';
  const visible = state.hygiene.visible || [];
  const selectedVisible = visible.filter(item => state.hygiene.selected.has(item.item_id)).length;
  el.hygieneSelectVisible.checked = visible.length > 0 && selectedVisible === visible.length;
  el.hygieneSelectVisible.indeterminate = selectedVisible > 0 && selectedVisible < visible.length;
}

async function selectHygieneItem(itemID) {
  state.hygiene.selectedItemId = itemID;
  el.hygieneInspector.className = 'hygiene-inspector';
  el.hygieneInspector.innerHTML = '<h3>Book chapter tools</h3><p class="hint">loading chapter evidence…</p>';
  for (const row of el.hygieneTableBody.querySelectorAll('.hygiene-row')) {
    row.classList.toggle('hygiene-row-selected', row.dataset.hygieneItem === itemID);
  }
  try {
    const encoded = encodeURIComponent(itemID);
    const [detail, backupPayload] = await Promise.all([
      api(`/api/abs/items/${encoded}/chapter-hygiene`),
      api(`/api/abs/items/${encoded}/chapter-backups`).catch(() => ({ backups: [] })),
    ]);
    if (state.hygiene.selectedItemId !== itemID) return;
    state.hygiene.detail = detail;
    state.hygiene.backups = backupPayload.backups || [];
    renderHygieneInspector();
  } catch (error) {
    el.hygieneInspector.innerHTML = `<h3>Book chapter tools</h3><p class="error">${escapeHtml(error.message)}</p>`;
  }
}

function hygieneActionButton(action, label, disabled = false, primary = false, title = '') {
  return `<button type="button" class="${primary ? 'primary' : 'ghost'}" data-hygiene-action="${action}"${disabled ? ' disabled' : ''}${title ? ` title="${escapeHtml(title)}"` : ''}>${escapeHtml(label)}</button>`;
}

function renderHygieneInspector() {
  const detail = state.hygiene.detail;
  if (!detail || !detail.item) return;
  const item = detail.item;
  const lookup = detail.lookup;
  const validation = detail.validation;
  const [kindClass, kindTone, kindLabel] = chapterKindMeta(item.chapter_kind);
  const canLookup = Boolean(item.asin);
  const canApplyLookup = Boolean(lookup && detail.lookup_chapters && detail.lookup_chapters.length);
  const canValidate = Boolean(item.complete_job_id);
  const canRunValidation = detail.validation_available !== false;
  const validationLimit = canValidate ? (detail.validation_limit || '') : '';
  const correctionCount = validation ? (validation.correction_count || 0) : 0;
  const busy = state.hygiene.busy;
  let html = `
    <div class="hygiene-inspector-header">
      <div><h3>${escapeHtml(item.title || item.item_id)}</h3><p>${escapeHtml(item.author || '')}</p></div>
      ${item.abs_url ? `<a class="ghost hygiene-abs-link" href="${escapeHtml(item.abs_url)}" target="_blank" rel="noopener">open in ABS</a>` : ''}
    </div>
    <div class="hygiene-badge-row">
      <span class="hygiene-badge hygiene-${kindTone}">${kindLabel}</span>
      <span class="hygiene-badge hygiene-muted">${item.chapter_count || 0} chapters</span>
      <span class="hygiene-badge hygiene-muted">${formatDuration(item.duration || 0)}</span>
      ${item.asin ? `<span class="hygiene-badge hygiene-good">ASIN ${escapeHtml(item.asin)}</span>` : '<span class="hygiene-badge hygiene-warn">no ASIN</span>'}
    </div>
    <div class="hygiene-actions">
      ${hygieneActionButton('match', 'match metadata', busy, false, 'Ask Audiobookshelf to quick-match metadata without overwriting existing cover/details')}
      ${hygieneActionButton('scan', 'rescan in ABS', busy, false, 'Ask Audiobookshelf to rescan embedded/file metadata; this may rebuild its chapter list')}
      ${hygieneActionButton('lookup', canLookup ? 'lookup chapters' : 'lookup chapters (no ASIN)', busy || !canLookup, false, 'Fetch Audible chapter data through Audiobookshelf and cache it locally')}
      ${hygieneActionButton('apply-lookup', 'apply provider chapters', busy || !canApplyLookup, false, 'Backup current chapters, validate duration, then replace ABS chapters with provider data')}
    </div>
    <div class="hygiene-validation-controls">
      <label>validation baseline <select id="hygieneValidationSource">
        <option value="auto">automatic</option><option value="current">current ABS</option><option value="lookup">provider lookup</option>
      </select></label>
      ${hygieneActionButton('validate', !canValidate ? 'validate (needs transcript)' : canRunValidation ? 'validate with transcript' : 'validate (transcript unusable)', busy || !canValidate || !canRunValidation, true, validationLimit || 'Align spoken chapter headings in the newest completed transcript against chapter metadata')}
      ${validationLimit ? `<p class="hygiene-validation-limit">${escapeHtml(validationLimit)}</p>` : ''}
      ${hygieneActionButton('apply-validation', `apply corrections${correctionCount ? ` (${correctionCount})` : ''}`, busy || !correctionCount || detail.validation_stale, false, detail.validation_stale ? 'Validation is stale after chapter/lookup changes; rerun validation before applying' : 'Backup current chapters, then apply selected high-confidence timestamp corrections')}
    </div>
    <div id="hygieneActionStatus" class="upload-status"></div>`;
  if (item.last_action) {
    const actionLabel = String(item.last_action).replaceAll('_', ' ');
    html += `<p class="hint hygiene-last-action">last action: ${escapeHtml(actionLabel)}${item.last_action_at ? ` · ${formatDate(item.last_action_at)}` : ''}</p>`;
  }

  if (lookup) {
    const runtime = lookup.runtimeLengthSec || (lookup.runtimeLengthMs || 0) / 1000;
    const mismatch = detail.lookup_duration_mismatch || 0;
    html += `<section class="hygiene-evidence"><h4>Provider lookup</h4>
      <p class="hint">${(detail.lookup_chapters || []).length} chapters · runtime ${formatDuration(runtime)} · ${lookup.isAccurate ? 'marked accurate' : 'accuracy uncertain'}${mismatch ? ` · book/runtime difference ${mismatch > 0 ? '+' : ''}${Math.round(mismatch)}s` : ''}</p>
    </section>`;
  }

  if (validation) {
    html += `<section class="hygiene-evidence"><h4>Transcript validation</h4>
      <p class="hint">${escapeHtml(validation.summary || item.validation_summary || '')} · baseline ${escapeHtml(validation.baseline_source || '')} · ${formatDate(validation.generated_at)}${detail.validation_stale ? ' · stale after chapter changes' : ''}</p>
      <div class="hygiene-validation-table-wrap"><table class="hygiene-validation-table"><thead><tr><th></th><th>chapter</th><th>current</th><th>evidence</th><th>suggested</th><th>Δ</th><th>status</th></tr></thead><tbody>`;
    for (const entry of validation.entries || []) {
      const correction = entry.status === 'correction';
      const delta = entry.delta == null ? '—' : `${entry.delta >= 0 ? '+' : ''}${entry.delta.toFixed(1)}s`;
      html += `<tr class="hygiene-validation-${escapeHtml(entry.status)}">
        <td>${correction ? `<input type="checkbox" data-validation-index="${entry.index}" checked>` : ''}</td>
        <td><strong>${entry.index + 1}. ${escapeHtml(entry.title)}</strong><small>${escapeHtml(entry.evidence_text || entry.reason || '')}</small></td>
        <td>${formatPreciseChapterTime(entry.current_start)}</td>
        <td>${entry.evidence_start == null ? '—' : formatPreciseChapterTime(entry.evidence_start)}</td>
        <td>${entry.suggested_start == null ? '—' : formatPreciseChapterTime(entry.suggested_start)}</td>
        <td>${delta}</td>
        <td><span class="hygiene-badge hygiene-${correction ? 'warn' : entry.status === 'unchanged' ? 'good' : 'muted'}">${escapeHtml(entry.status.replace('_', ' '))}</span></td>
      </tr>`;
    }
    html += '</tbody></table></div></section>';
  } else {
    html += '<section class="hygiene-evidence"><h4>Transcript validation</h4><p class="hint">No persisted validation yet. Validation is read-only until reviewed corrections are explicitly applied.</p></section>';
  }

  if ((state.hygiene.backups || []).length) {
    html += '<details class="hygiene-chapter-detail"><summary>Chapter backups (' + state.hygiene.backups.length + ')</summary>';
    for (const backup of state.hygiene.backups.slice(0, 8)) {
      html += `<div class="hygiene-backup-row"><span>${formatDate(backup.created_at)} · ${escapeHtml(backup.reason)} · ${backup.chapters.length} chapters</span><button type="button" class="ghost" data-hygiene-action="restore-backup" data-backup-id="${escapeHtml(backup.id)}"${busy ? ' disabled' : ''}>restore</button></div>`;
    }
    html += '</details>';
  }

  const current = detail.chapters || [];
  const provider = detail.lookup_chapters || [];
  if (current.length || provider.length) {
    const rows = Math.min(Math.max(current.length, provider.length), 80);
    html += `<details class="hygiene-chapter-detail"><summary>Compare current and provider chapters (${current.length} current · ${provider.length} provider)</summary>
      <table class="hygiene-validation-table"><thead><tr><th>#</th><th>current</th><th>provider</th></tr></thead><tbody>`;
    for (let index = 0; index < rows; index++) {
      const a = current[index];
      const b = provider[index];
      const delta = a && b ? b.start - a.start : null;
      html += `<tr><td>${index + 1}</td>
        <td>${a ? `${formatPreciseChapterTime(a.start)} · ${escapeHtml(a.title)}` : '—'}</td>
        <td>${b ? `${formatPreciseChapterTime(b.start)} · ${escapeHtml(b.title)}${delta != null && Math.abs(delta) >= 1 ? ` <span class="hygiene-subtext">(${delta >= 0 ? '+' : ''}${delta.toFixed(1)}s)</span>` : ''}` : '—'}</td></tr>`;
    }
    html += '</tbody></table></details>';
  }
  el.hygieneInspector.className = 'hygiene-inspector';
  el.hygieneInspector.innerHTML = html;
}

async function runHygieneAction(action, button) {
  const detail = state.hygiene.detail;
  const item = detail?.item;
  if (!item || state.hygiene.busy) return;
  const itemID = encodeURIComponent(item.item_id);
  let path = '';
  let body = {};
  let confirmMessage = '';
  switch (action) {
    case 'match':
      path = `/api/abs/items/${itemID}/match`;
      body = { provider: 'audible', override_cover: false, override_details: false };
      confirmMessage = `Ask Audiobookshelf to quick-match metadata for "${item.title}"? Existing cover/details will not be overwritten.`;
      break;
    case 'scan':
      path = `/api/abs/items/${itemID}/scan`;
      confirmMessage = `Ask Audiobookshelf to rescan "${item.title}"? This may rebuild its chapter list from embedded metadata or files.`;
      break;
    case 'lookup':
      path = `/api/abs/items/${itemID}/chapter-lookup`;
      body = {};
      break;
    case 'apply-lookup': {
      path = `/api/abs/items/${itemID}/chapter-lookup/apply`;
      const count = detail.lookup_chapters?.length || 0;
      confirmMessage = `Replace Audiobookshelf chapters for "${item.title}" with ${count} provider chapters? The current list is backed up first.`;
      break;
    }
    case 'validate':
      path = `/api/abs/items/${itemID}/chapter-validation`;
      body = { source: document.getElementById('hygieneValidationSource')?.value || 'auto' };
      break;
    case 'restore-backup': {
      const backupID = button?.dataset.backupId;
      if (!backupID) return;
      path = `/api/abs/items/${itemID}/chapter-backups/${encodeURIComponent(backupID)}/restore`;
      confirmMessage = 'Restore this chapter backup? The current ABS chapter list will first be saved as a new safety backup.';
      break;
    }
    case 'apply-validation': {
      path = `/api/abs/items/${itemID}/chapter-validation/apply`;
      const indexes = [...el.hygieneInspector.querySelectorAll('[data-validation-index]:checked')].map(input => Number(input.dataset.validationIndex));
      if (!indexes.length) {
        toast('No correction rows selected', 'error');
        return;
      }
      body = { indexes };
      confirmMessage = `Apply ${indexes.length} reviewed chapter timestamp correction${indexes.length === 1 ? '' : 's'} to "${item.title}"? Current chapters are backed up first.`;
      break;
    }
    default:
      return;
  }
  if (confirmMessage && !window.confirm(confirmMessage)) return;
  state.hygiene.busy = true;
  renderHygieneBatchButtons();
  const status = document.getElementById('hygieneActionStatus');
  if (status) status.textContent = 'working…';
  try {
    const result = await api(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (result.detail) {
      state.hygiene.detail = result.detail;
    } else if (result.validation) {
      state.hygiene.detail = result.detail;
    }
    try {
      const backups = await api(`/api/abs/items/${itemID}/chapter-backups`);
      state.hygiene.backups = backups.backups || [];
    } catch (_) {
      state.hygiene.backups = [];
    }
    renderHygieneInspector();
    toast(hygieneActionResultMessage(action, result), 'success');
    loadChapterHygiene();
  } catch (error) {
    if (status) status.textContent = error.message;
    toast(error.message, 'error');
  } finally {
    state.hygiene.busy = false;
    renderHygieneBatchButtons();
    if (state.hygiene.detail) renderHygieneInspector();
  }
}

function hygieneActionResultMessage(action, result) {
  if (action === 'lookup') {
    return result.status === 'found' ? 'Provider chapters cached' : `Lookup finished: ${result.error || result.status}`;
  }
  if (action === 'validate') return result.status === 'unavailable' ? `Validation unavailable: ${result.error || ''}` : `Validation ${result.status}: ${result.validation?.summary || ''}`;
  if (action === 'apply-validation') return `${result.applied || 0} chapter corrections applied`;
  if (action === 'apply-lookup') return result.status === 'unchanged' ? 'Provider chapters already match' : 'Provider chapters applied';
  if (action === 'restore-backup') return result.status === 'unchanged' ? 'Backup already matches current chapters' : 'Chapter backup restored';
  if (action === 'scan') return 'Audiobookshelf rescan complete';
  if (action === 'match') return result.updated ? 'Metadata matched' : `Metadata match finished${result.warning ? `: ${result.warning}` : ''}`;
  return 'Action complete';
}

// Batch hygiene actions iterate the per-book server endpoints so every
// mutation keeps its single-book validation, backup, and refresh behavior.
// Apply is deliberately narrow: only books whose own chapter list is absent
// or structurally file-generated and whose provider lookup already succeeded.
// Books with real metadata chapters are never batch-overwritten, and the
// server re-validates runtime/structure before every write regardless.
const hygieneBatchActions = {
  lookup: {
    cap: 25,
    verb: 'lookup',
    endpoint: 'chapter-lookup',
    body: () => ({}),
    eligible: item => Boolean(item.asin),
    ineligible: 'selected books have no ASIN',
    confirm: 'Look up provider chapters',
    done: 'lookups',
  },
  validate: {
    cap: 10,
    verb: 'validation',
    endpoint: 'chapter-validation',
    body: () => ({ source: 'auto' }),
    eligible: item => Boolean(item.complete_job_id),
    ineligible: 'selected books have no completed transcript',
    confirm: 'Validate chapters',
    done: 'validations',
  },
  apply: {
    cap: 25,
    verb: 'apply',
    endpoint: 'chapter-lookup/apply',
    body: () => ({}),
    eligible: item => item.lookup_status === 'found' && ['none', 'single', 'file'].includes(item.chapter_kind),
    ineligible: 'selected books have no successful lookup on absent or file-generated chapters',
    confirm: 'Apply provider chapters (backups are written first)',
    done: 'applies',
  },
};

async function batchHygiene(action) {
  const ids = [...state.hygiene.selected];
  const config = hygieneBatchActions[action];
  if (!ids.length || state.hygiene.busy || !config) return;
  const cap = config.cap;
  if (ids.length > cap && !window.confirm(`This will process the first ${cap} selected books. Continue?`)) return;
  const eligible = ids.filter(id => {
    const item = hygieneItemById(id);
    return item && config.eligible(item);
  });
  const work = eligible.slice(0, cap);
  const ineligible = ids.length - eligible.length;
  if (!work.length) {
    el.hygieneBatchStatus.textContent = config.ineligible;
    return;
  }
  const skipNote = ineligible ? ` ${ineligible} selected book${ineligible === 1 ? ' is' : 's are'} ineligible and will be skipped.` : '';
  if (!window.confirm(`${config.confirm} for ${work.length} books?${skipNote}`)) return;
  state.hygiene.busy = true;
  renderHygieneBatchButtons();
  let succeeded = 0;
  let unchanged = 0;
  const failed = [];
  const unavailable = [];
  for (const [index, id] of work.entries()) {
    el.hygieneBatchStatus.textContent = `${config.verb} ${index + 1}/${work.length}: ${hygieneItemById(id)?.title || id}`;
    try {
      const result = await api(`/api/abs/items/${encodeURIComponent(id)}/${config.endpoint}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(config.body()),
      });
      if (result?.status === 'unchanged') unchanged++;
      else if (result?.status === 'unavailable') unavailable.push(`${hygieneItemById(id)?.title || id}: ${result.error || 'transcript unusable'}`);
      else succeeded++;
    } catch (error) {
      failed.push(`${hygieneItemById(id)?.title || id}: ${error.message}`);
    }
  }
  state.hygiene.busy = false;
  el.hygieneBatchStatus.textContent = `${succeeded}/${work.length} completed${unchanged ? ` · ${unchanged} already matched` : ''}${unavailable.length ? ` · ${unavailable.length} unavailable` : ''}${failed.length ? ` · ${failed.length} failed` : ''}${ineligible ? ` · ${ineligible} skipped` : ''}`;
  if (failed.length || unavailable.length) el.hygieneBatchStatus.title = [...unavailable, ...failed].join('\n');
  toast(`${succeeded}/${work.length} chapter ${config.done} completed`, succeeded ? 'success' : 'error');
  renderHygieneBatchButtons();
  loadChapterHygiene();
}

function setSettingsOpen(open) {
  el.settingsModal.classList.toggle('hidden', !open);
  el.settingsToggle.setAttribute('aria-expanded', String(open));
  el.settingsToggle.classList.toggle('selected', open);
  if (open && !state.settings.view) loadSettings();
}

function setABSControlsDisabled(disabled) {
  for (const control of [el.absLibraries, el.absSearch, el.absSearchButton]) {
    control.disabled = disabled;
  }
}

async function loadSettings() {
  try {
    state.settings.view = await api('/api/settings');
    state.settings.dirty.clear();
    renderSettings();
  } catch (error) {
    el.settingsStatus.className = 'upload-status error';
    el.settingsStatus.textContent = `Settings unavailable: ${error.message}`;
    el.settingsFields.className = 'settings-fields empty';
    el.settingsFields.textContent = 'Could not load settings';
  }
}

function settingsEntries() {
  const fields = state.settings.view?.fields || {};
  return Object.entries(fields).sort((a, b) => {
    const section = a[1].section.localeCompare(b[1].section);
    return section || a[1].label.localeCompare(b[1].label);
  });
}

function settingInputValue(field) {
  if (field.secret) return '';
  if (field.type === 'stringList') return Array.isArray(field.value) ? field.value.join(', ') : '';
  if (field.type === 'pathMappings') {
    return Array.isArray(field.value) ? field.value.map(mapping => `${mapping.server}=${mapping.local}`).join('\n') : '';
  }
  return field.value ?? '';
}

function renderSettings() {
  const view = state.settings.view;
  if (!view) return;
  const entries = settingsEntries();
  if (!entries.length) {
    el.settingsFields.className = 'settings-fields empty';
    el.settingsFields.textContent = 'No settings exposed';
    return;
  }
  el.settingsFields.className = 'settings-fields';
  let currentSection = '';
  const html = [];
  for (const [path, field] of entries) {
    if (field.section !== currentSection) {
      currentSection = field.section;
      html.push(`<h3>${escapeHtml(currentSection)}</h3>`);
    }
    const value = settingInputValue(field);
    const locked = !field.editable;
    const dirty = state.settings.dirty.has(path);
    const common = `data-setting-path="${escapeHtml(path)}" name="${escapeHtml(path)}" ${locked ? 'disabled' : ''}`;
    let input = '';
    if (field.type === 'bool') {
      input = `<input type="checkbox" ${common} ${field.value ? 'checked' : ''}>`;
    } else if (field.type === 'int' || field.type === 'int64') {
      input = `<input type="number" ${common} value="${escapeHtml(value)}" min="1">`;
    } else if (field.type === 'stringList' || field.type === 'pathMappings') {
      const rows = field.type === 'pathMappings' ? 4 : 2;
      input = `<textarea rows="${rows}" ${common} spellcheck="false">${escapeHtml(value)}</textarea>`;
    } else if (field.secret) {
      input = `<input type="password" ${common} value="" placeholder="${field.set ? 'set — enter to replace or clear' : 'not set'}" autocomplete="off">`;
    } else {
      input = `<input type="text" ${common} value="${escapeHtml(value)}" spellcheck="false">`;
    }
    const pending = field.pending !== undefined || field.pendingSet;
    html.push(`
      <div class="setting-field${locked ? ' locked' : ''}${dirty ? ' dirty' : ''}">
        <label class="setting-control ${field.type === 'bool' ? 'setting-checkbox' : ''}">
          <span>${escapeHtml(field.label)}</span>
          ${input}
        </label>
        <div class="setting-meta">
          <span class="source source-${escapeHtml(field.source)}">${escapeHtml(field.source)}</span>
          <span>${escapeHtml(field.envVar || '')}</span>
          ${locked ? `<span>${escapeHtml(field.reason || 'locked')}</span>` : ''}
          ${pending ? `<span class="pending">saved change pending restart</span>` : ''}
        </div>
        ${field.help ? `<small class="hint">${escapeHtml(field.help)}</small>` : ''}
      </div>`);
  }
  el.settingsFields.innerHTML = html.join('');
  for (const input of el.settingsFields.querySelectorAll('[data-setting-path]')) {
    const mark = () => {
      state.settings.dirty.add(input.dataset.settingPath);
      updateSettingsButtons();
      input.closest('.setting-field')?.classList.add('dirty');
    };
    input.addEventListener(input.type === 'checkbox' ? 'change' : 'input', mark);
  }
  updateSettingsStatus();
  updateSettingsButtons();
}

function updateSettingsStatus(message = '') {
  const view = state.settings.view;
  el.settingsStatus.className = 'upload-status';
  if (message) {
    el.settingsStatus.textContent = message;
    return;
  }
  if (view?.restartRequired) {
    el.settingsStatus.textContent = 'Saved changes are pending server restart. Active values remain visible until restart.';
  } else if (view?.readOnly) {
    el.settingsStatus.textContent = 'The YAML configuration file is read-only; settings cannot be edited here.';
  } else {
    el.settingsStatus.textContent = 'Settings loaded.';
  }
}

function updateSettingsButtons() {
  const dirty = state.settings.dirty.size > 0;
  el.settingsSave.disabled = !dirty;
  el.settingsDiscard.disabled = !dirty;
}

function parseSettingValue(path, field, input) {
  if (field.type === 'bool') return input.checked;
  if (field.type === 'int' || field.type === 'int64') {
    const value = Number(input.value);
    if (!Number.isInteger(value)) throw new Error(`${field.label} must be an integer`);
    return value;
  }
  if (field.type === 'stringList') {
    return input.value.split(/[\n,]/).map(value => value.trim()).filter(Boolean);
  }
  if (field.type === 'pathMappings') {
    return input.value.split('\n').map(line => line.trim()).filter(Boolean).map(line => {
      const separator = line.indexOf('=');
      if (separator < 1) throw new Error(`${field.label} entries must use server=local`);
      return { server: line.slice(0, separator).trim(), local: line.slice(separator + 1).trim() };
    });
  }
  return input.value;
}

function assignNestedSetting(target, path, value) {
  const parts = path.split('.');
  let current = target;
  for (const part of parts.slice(0, -1)) {
    current[part] = current[part] || {};
    current = current[part];
  }
  current[parts[parts.length - 1]] = value;
}

async function saveSettings() {
  const view = state.settings.view;
  if (!view || !state.settings.dirty.size) return;
  const patch = {};
  try {
    for (const path of state.settings.dirty) {
      const input = el.settingsFields.querySelector(`[data-setting-path="${CSS.escape(path)}"]`);
      const field = view.fields[path];
      if (!input || !field) continue;
      assignNestedSetting(patch, path, parseSettingValue(path, field, input));
    }
  } catch (error) {
    el.settingsStatus.className = 'upload-status error';
    el.settingsStatus.textContent = error.message;
    return;
  }
  el.settingsSave.disabled = true;
  el.settingsStatus.className = 'upload-status';
  el.settingsStatus.textContent = 'Saving settings…';
  try {
    state.settings.view = await api('/api/settings', {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(patch),
    });
    state.settings.dirty.clear();
    renderSettings();
    updateSettingsStatus(state.settings.view.restartRequired ? 'Settings saved. Restart the server to apply them.' : 'Settings saved; active values were unchanged.');
    toast(state.settings.view.restartRequired ? 'Settings saved — restart the server to apply' : 'Settings saved', 'success');
  } catch (error) {
    el.settingsStatus.className = 'upload-status error';
    el.settingsStatus.textContent = error.message;
    updateSettingsButtons();
  }
}

function renderJobs() {
  el.jobsPagination.classList.toggle('hidden', state.jobsTotal <= jobPageSize);
  el.newerJobs.disabled = state.jobsOffset === 0;
  el.olderJobs.disabled = state.jobsOffset + jobPageSize >= state.jobsTotal;
  if (!state.jobs.length) {
    el.jobsList.className = 'jobs-list empty';
    el.jobsList.textContent = 'No transcription jobs yet';
    return;
  }
  el.jobsList.className = 'jobs-list';
  el.jobsList.innerHTML = state.jobs.map(job => {
    const scan = job.status === 'running' ? job.silence_scan : null;
    const fraction = job.status === 'running' ? (scan ? scanProgressFraction(scan) : jobProgressFraction(job)) : null;
    const percent = fraction != null ? Math.floor(fraction * 100) : null;
    const bar = percent != null
      ? `<span class="job-progress${scan ? ' scanning' : ''}"><span class="job-progress-fill" style="width:${percent}%"></span></span>`
      : '';
    const pct = percent != null ? ` <span class="job-percent">${percent}%</span>` : '';
    return `
    <button class="job-item ${job.id === state.selectedId ? 'selected' : ''}" data-id="${escapeHtml(job.id)}">
      <span class="job-title">${escapeHtml(job.name)}</span>
      <span class="job-meta"><span>${scan ? 'Silence scan' : escapeHtml(job.status)}${pct}</span><span>${job.completed_files || 0}/${job.files?.length || 0} files</span></span>
      ${bar}
    </button>`;
  }).join('');
  for (const button of el.jobsList.querySelectorAll('.job-item')) {
    button.addEventListener('click', async () => {
      if (state.selectedId !== button.dataset.id) resetPlayback();
      state.selectedId = button.dataset.id;
      state.transcriptJobId = null;
      state.transcript = null;
      renderJobs();
      const selected = state.jobs.find(job => job.id === state.selectedId);
      if (selected) {
        try {
          await renderSelectedJob(selected);
        } catch (error) {
          toast(`Could not load job: ${error.message}`, 'error');
        }
      }
    });
  }
}

function scanProgressFraction(scan) {
  return Math.min(1, Math.max(0, scan.position_seconds / scan.duration_seconds));
}

// measureThroughput derives measured backend speed (audio seconds per
// backend-second) from per-file transcription wall times recorded by the
// worker. Chunked files contribute incrementally: partial chunk timing and
// partial audio coverage stay proportional, so mid-file measurements are
// honest. Reused files have no measurement and are skipped.
function measureThroughput(job) {
  let audio = 0;
  let wall = 0;
  for (const file of job.files || []) {
    if (!(file.transcribe_seconds > 0) || !(file.duration > 0)) continue;
    let fraction = 1;
    if (file.status !== 'complete') {
      if (!file.chunk_count) continue;
      fraction = Math.min(1, (file.completed_chunks || 0) / file.chunk_count);
    }
    audio += file.duration * fraction;
    wall += file.transcribe_seconds;
  }
  return wall >= 5 && audio > 0 ? audio / wall : null;
}

// fileTranscribeStart finds when the worker submitted the currently running
// file to the backend, using the durable event stream. Events use 1-based
// file indexes.
function fileTranscribeStart(job, fileIndex) {
  let latest = null;
  for (const event of job.events || []) {
    if (event.file_index !== fileIndex + 1) continue;
    if (event.stage !== 'transcribe' || !/^sent /.test(event.message || '')) continue;
    if (!latest || new Date(event.time) > latest) latest = new Date(event.time);
  }
  return latest;
}

function jobProgressFraction(job) {
  let done = 0;
  let total = 0;
  const throughput = measureThroughput(job);
  for (const [index, file] of (job.files || []).entries()) {
    const weight = file.duration || 0;
    if (weight <= 0) continue;
    total += weight;
    if (file.status === 'complete') {
      done += weight;
    } else if (file.status === 'running') {
      if (file.chunk_count) {
        done += weight * Math.min(1, (file.completed_chunks || 0) / file.chunk_count);
      } else if (throughput) {
        // Non-chunked files report no intra-file progress, so estimate it
        // from measured throughput and the backend submission time. Capped
        // below completion because the estimate can't see response latency.
        const started = fileTranscribeStart(job, index);
        if (started) {
          const elapsedInFile = (Date.now() - started.getTime()) / 1000;
          const expected = weight / throughput;
          if (expected > 0) {
            done += weight * Math.min(0.9, elapsedInFile / expected);
          }
        }
      }
    }
  }
  return total > 0 ? done / total : null;
}

function estimateETA(job) {
  if (!job || job.status !== 'running' || !job.started_at) return null;
  const elapsed = (Date.now() - new Date(job.started_at).getTime()) / 1000;
  if (elapsed < 5) return null;
  const fraction = jobProgressFraction(job);
  if (!fraction || fraction <= 0.005) return null;
  // Elapsed-linear extrapolation is the right steady-state estimator here:
  // overhead and chunk parallelism scale elapsed and measured work equally,
  // so the ratio absorbs both. Throughput measurements improve the inputs
  // (intra-file progress) rather than replacing this math.
  const remaining = elapsed * (1 - fraction) / fraction;
  return { remaining, percent: Math.round(fraction * 100) };
}

function renderJobEvents(job) {
  const events = Array.isArray(job.events) ? job.events : [];
  el.activityMeta.textContent = activityMetaText(job);
  if (!events.length) {
    el.jobEvents.className = 'job-events empty-note';
    el.jobEvents.textContent = 'No activity recorded yet.';
    return;
  }
  el.jobEvents.className = 'job-events';
  el.jobEvents.innerHTML = events.slice(-30).reverse().map(event => `
    <div class="job-event">
      <time title="${escapeHtml(event.time)}">${escapeHtml(formatClock(event.time))}</time>
      <span class="event-stage">${event.stage === 'epub-compare' ? 'EPUB' : escapeHtml(event.stage || 'event')}</span>
      <span class="event-message">${escapeHtml(event.message || '')}${event.file_name ? ` <em>· ${escapeHtml(event.file_name)}</em>` : ''}</span>
    </div>
  `).join('');
}

async function renderDetail(job) {
  // Visibility is owned by setWorkflow/syncDetailVisibility — renderDetail
  // only populates content. Previously this function forcibly hid the
  // inventory panel on every poll, blanking the library view mid-browse.
  syncDetailVisibility();
  state.detailJob = job;
  if (state.pipeline.jobId !== job.id) {
    state.pipeline = {
      jobId: job.id,
      item: undefined,
      correctionsArtifact: undefined,
      correctionRunning: false,
      publishing: false,
      publishFeedback: '',
      publishOverwrite: false,
    };
    state.correctionsExpanded = false;
    state.chaptersExpanded = false;
    stopChapterPreview();
    loadPipelineExtras(job);
  }
  renderPipeline(job);
  loadChapters(job);
  loadCorrections(job);
  el.detailTitle.textContent = job.name;
  el.detailSubtitle.textContent = `created ${formatDate(job.created_at)} · ${job.id}`;
  el.detailStatus.textContent = job.status;
  el.detailStatus.className = `status ${job.status}`;
  updateDetailProgressBar(job);
  state.detailJobId = job.id;
  el.statDuration.textContent = formatDuration(job.duration);
  el.statSegments.textContent = job.segment_count ? job.segment_count.toLocaleString() : '—';
  el.statFiles.textContent = `${job.completed_files || 0}/${job.files?.length || 0}`;
  el.statModel.textContent = job.model || '—';
  el.statBackend.textContent = job.backend_name || '—';

  if (job.error) {
    el.detailError.textContent = job.error;
    el.detailError.classList.remove('hidden');
  } else {
    el.detailError.classList.add('hidden');
  }

  const isComplete = job.status === 'complete';
  el.filesList.innerHTML = (job.files || []).map((file, index) => {
    const playbackSelected = state.playback.jobId === job.id && state.playback.fileIndex === index;
    const playButton = isComplete ? `<button type="button" class="ghost file-play${playbackSelected ? ' selected' : ''}" data-index="${index}">${playbackSelected ? 'playback source' : 'play transcript'}</button>` : '';
    const downloads = isComplete ? `
      <span class="file-downloads">
        <a href="/api/jobs/${job.id}/files/${index + 1}/download/vtt">VTT</a>
        <a href="/api/jobs/${job.id}/files/${index + 1}/download/srt">SRT</a>
        <a href="/api/jobs/${job.id}/files/${index + 1}/download/json">JSON</a>
      </span>` : '';
    return `
      <div class="file-row${playbackSelected ? ' playback-selected' : ''}">
        <span title="${escapeHtml(file.name)}">${escapeHtml(file.name)}</span>
        <span>${escapeHtml(file.status)} · ${formatBytes(file.size)}${file.input_expired ? ' · cached audio expired' : ''}${file.chunk_count ? ` · chunks ${file.completed_chunks || 0}/${file.chunk_count}` : ''}${file.publish_status ? ` · publish: ${escapeHtml(file.publish_status)}` : ''}${playButton}${downloads}</span>
      </div>`;
  }).join('');
  for (const button of el.filesList.querySelectorAll('.file-play')) {
    button.addEventListener('click', () => selectPlaybackFile(job, Number(button.dataset.index)));
  }

  renderJobEvents(job);

  const complete = isComplete;
  el.downloads.classList.toggle('hidden', !complete);
  if (complete) {
    el.downloadTxt.href = `/api/jobs/${job.id}/download/txt`;
    el.downloadJson.href = `/api/jobs/${job.id}/download/json`;
    el.downloadSrt.href = `/api/jobs/${job.id}/download/srt`;
    el.downloadVtt.href = `/api/jobs/${job.id}/download/vtt`;
    if (state.transcriptJobId !== job.id) {
      await loadTranscript(job.id);
    }
    if (state.selectedId === job.id) renderTranscript();
  } else {
    el.transcriptState.textContent = job.status === 'failed'
      ? 'Transcription failed before a merged transcript could be written.'
      : 'Transcript will appear here when complete.';
    el.segments.innerHTML = '';
  }
}


async function loadABS() {
  if (!state.config?.abs_configured) {
    state.abs.configured = false;
    setABSControlsDisabled(true);
    el.absOpenSettings.classList.remove('hidden');
    el.absStatus.textContent = 'Audiobookshelf is not configured. Set the server and API key in Settings, then restart Transcriber.';
    el.absResults.className = 'abs-results empty';
    el.absResults.textContent = 'Connect Audiobookshelf to browse library books';
    return;
  }
  state.abs.configured = true;
  setABSControlsDisabled(false);
  el.absOpenSettings.classList.add('hidden');
  try {
    const status = await api('/api/abs/status');
    if (!status.ok) {
      el.absStatus.textContent = `Audiobookshelf unavailable: ${status.error || 'unknown error'}`;
      el.absStatus.className = 'upload-status error';
      return;
    }
    el.absStatus.textContent = `Connected as ${status.user?.username || 'configured user'}${status.direct_library_access ? ' · direct library access configured' : ' · API download fallback'}`;
    el.absStatus.className = 'upload-status';

    const data = await api('/api/abs/libraries');
    state.abs.libraries = (data.libraries || []).filter(library => library.media_type === 'book');
    el.absLibraries.innerHTML = state.abs.libraries.map(library => `
      <option value="${escapeHtml(library.id)}">${escapeHtml(library.name)}</option>
    `).join('');
    const selectedHygieneLibrary = el.hygieneLibrary.value;
    el.hygieneLibrary.innerHTML = '<option value="">all libraries</option>' + state.abs.libraries.map(library => `
      <option value="${escapeHtml(library.id)}">${escapeHtml(library.name)}</option>
    `).join('');
    el.hygieneLibrary.value = selectedHygieneLibrary;
    if (state.abs.libraries.length) {
      await searchABSBooks();
    } else {
      el.absResults.textContent = 'No book libraries visible to this ABS user';
    }
  } catch (error) {
    el.absStatus.textContent = `Audiobookshelf error: ${error.message}`;
    el.absStatus.className = 'upload-status error';
  }
}

async function searchABSBooks() {
  const libraryID = el.absLibraries.value;
  if (!libraryID) return;
  const token = (state.abs.searchToken || 0) + 1;
  state.abs.searchToken = token;
  state.abs.selectionRequest?.abort();
  state.abs.selectedItem = null;
  el.absItemDetail.classList.add('hidden');
  el.absTranscribe.classList.add('hidden');
  el.absTranscribe.disabled = true;
  hideABSError();
  el.absResults.className = 'abs-results empty';
  el.absResults.textContent = 'Loading Audiobookshelf books…';
  const query = el.absSearch.value.trim();
  const suffix = query ? `?q=${encodeURIComponent(query)}` : '?limit=30&page=0';
  try {
    const data = await api(`/api/abs/libraries/${encodeURIComponent(libraryID)}/items${suffix}`);
    if (state.abs.searchToken !== token) return;
    state.abs.results = data.results || [];
    state.abs.total = data.total || 0;
    state.abs.searched = Boolean(query);
    renderABSResults();
  } catch (error) {
    if (state.abs.searchToken !== token) return;
    el.absResults.className = 'abs-results empty';
    el.absResults.textContent = error.message;
  }
}

function showABSError(message) {
  el.absError.textContent = message;
  el.absError.classList.remove('hidden');
}

function hideABSError() {
  el.absError.textContent = '';
  el.absError.classList.add('hidden');
}

function renderABSResults() {
  if (!state.abs.results.length) {
    el.absResults.className = 'abs-results empty';
    el.absResults.textContent = 'No matching books';
    return;
  }
  el.absResults.className = 'abs-results';
  const truncated = !state.abs.searched && state.abs.total > state.abs.results.length
    ? `<div class="hint abs-note">Showing first ${state.abs.results.length} of ${state.abs.total} books — use search to narrow down</div>`
    : '';
  el.absResults.innerHTML = state.abs.results.map(item => `
    <button class="abs-result" data-id="${escapeHtml(item.id)}">
      <span>${escapeHtml(item.title || 'Untitled')}</span>
      <small>${escapeHtml(item.author || 'Unknown author')}${item.series ? ` · ${escapeHtml(item.series)}` : ''} · ${formatDuration(item.duration)} · ${item.num_audio_files || 0} audio files${item.has_ebook ? ' · ebook' : ''}</small>
    </button>
  `).join('') + truncated;
  for (const button of el.absResults.querySelectorAll('.abs-result')) {
    button.addEventListener('click', () => selectABSItem(button.dataset.id, button));
  }
}

async function selectABSItem(itemID, button) {
  for (const candidate of el.absResults.querySelectorAll('.abs-result')) candidate.classList.remove('selected');
  if (button) button.classList.add('selected');
  state.abs.selectionRequest?.abort();
  const request = new AbortController();
  state.abs.selectionRequest = request;
  state.abs.selectedItem = null;
  const itemPath = `/api/abs/items/${encodeURIComponent(itemID)}`;
  hideABSError();
  el.absItemDetail.classList.remove('hidden');
  el.absItemDetail.textContent = 'Loading book details…';
  el.absTranscribe.classList.add('hidden');
  el.absTranscribe.disabled = true;
  try {
    const item = await api(itemPath, { signal: request.signal });
    if (request.signal.aborted) return;
    item.item_id = item.id;
    item.paired_ebook_id = item.ebook_pair?.ebook_item_id;
    item.paired_ebook_title = item.ebook_pair?.ebook_title;
    item.pair_manual = item.ebook_pair?.manual;
    state.abs.selectedItem = item;
    const filePreview = (item.audio_files || []).slice(0, 8).map(file => `<div>• ${escapeHtml(file.filename)} · ${formatDuration(file.duration)}</div>`).join('');
    const more = (item.audio_files || []).length > 8 ? `<div>… ${item.audio_files.length - 8} more files</div>` : '';
    el.absItemDetail.innerHTML = `
      <div class="abs-book-heading">
        <img class="abs-book-cover hidden" alt="">
        <div>
          <strong>${escapeHtml(item.title || 'Untitled')}</strong><br>
          ${escapeHtml(item.author || 'Unknown author')} · ${formatDuration(item.duration)}<br>
          ${item.num_audio_files || item.audio_files?.length || 0} audio files · ${item.chapter_count || 0} existing ABS chapters
          <div class="abs-ebook-pair"></div>
          <div class="abs-epub-match" role="status"></div>
        </div>
      </div>
      <div>${filePreview}${more}</div>
    `;
    const cover = el.absItemDetail.querySelector('.abs-book-cover');
    cover.addEventListener('load', () => cover.classList.remove('hidden'), { once: true });
    cover.src = `${itemPath}/cover`;
    el.absTranscribe.classList.remove('hidden');
    el.absTranscribe.disabled = false;
    if (item.num_audio_files || item.audio_files?.length) {
      renderABSBookPair(item);
      const epub = el.absItemDetail.querySelector('.abs-epub-match');
      epub.textContent = 'Searching Audiobookshelf for a matching EPUB…';
      try {
        const result = await api(`${itemPath}/epub-match`, { signal: request.signal });
        if (request.signal.aborted) return;
        if (result.match) {
          const { title, author, library } = result.match;
          epub.textContent = `EPUB match · ${title}${author ? ` by ${author}` : ''} · ${library}`;
          const use = document.createElement('button');
          use.type = 'button';
          use.className = 'ghost';
          use.textContent = 'Use this EPUB';
          use.addEventListener('click', async () => {
            use.disabled = true;
            await setPair(item, result.match);
            use.disabled = false;
          });
          epub.append(' ', use);
        } else {
          epub.textContent = result.status === 'ambiguous' ? 'Multiple equally close EPUB matches' : 'No matching EPUB found';
        }
      } catch {
        if (!request.signal.aborted) epub.textContent = 'Audiobookshelf EPUB search unavailable';
      }
    }
  } catch (error) {
    if (request.signal.aborted) return;
    el.absItemDetail.textContent = error.message;
  }
}

function renderABSBookPair(item) {
  const summary = el.absItemDetail.querySelector('.abs-ebook-pair');
  if (!summary) return;
  const attachedEPUB = /\.epub$/i.test(item.ebook?.filename || '');
  if (item.pair_manual && item.paired_ebook_id) {
    summary.textContent = `Confirmed EPUB · ${item.paired_ebook_title || item.paired_ebook_id}`;
  } else if (attachedEPUB) {
    summary.textContent = 'Using the attached EPUB for correction';
  } else if (item.paired_ebook_id) {
    summary.textContent = `Paired EPUB · ${item.paired_ebook_title || item.paired_ebook_id}`;
  } else {
    summary.textContent = 'Choose an EPUB to enable vocabulary correction.';
  }
  const choose = document.createElement('button');
  choose.type = 'button';
  choose.className = 'ghost';
  choose.textContent = item.paired_ebook_id ? 'Change EPUB' : 'Choose EPUB';
  choose.addEventListener('click', () => openPairPicker(item));
  summary.append(' ', choose);
}

async function transcribeSelectedABSItem() {
  if (!state.abs.selectedItem) return;
  el.absTranscribe.disabled = true;
  el.absTranscribe.textContent = 'Queueing transcription…';
  try {
    const job = await api(`/api/abs/items/${encodeURIComponent(state.abs.selectedItem.id)}/transcribe`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ model: el.model.value.trim() }),
    });
    el.absTranscribe.textContent = 'Transcription queued';
    resetPlayback();
    state.selectedId = job.id;
    state.transcriptJobId = null;
    state.transcript = null;
    await refreshJobs();
  } catch (error) {
    showABSError(error.message);
    el.absTranscribe.textContent = 'Transcribe selected book';
    el.absTranscribe.disabled = false;
    return;
  }
  setTimeout(() => {
    el.absTranscribe.textContent = 'Transcribe selected book';
    if (state.abs.selectedItem) el.absTranscribe.disabled = false;
  }, 1800);
}

async function loadTranscript(jobId) {
  el.transcriptState.textContent = 'Loading transcript…';
  try {
    const transcript = await api(`/api/jobs/${jobId}/transcript`);
    if (state.selectedId !== jobId) return;
    state.transcript = transcript;
    state.transcriptJobId = jobId;
  } catch (error) {
    if (state.selectedId !== jobId) return;
    state.transcript = null;
    el.transcriptState.textContent = error.message;
  }
}

function resetPlayback() {
  if (el.audioPlayer) {
    el.audioPlayer.pause();
    el.audioPlayer.removeAttribute('src');
    el.audioPlayer.load();
  }
  state.playback = { jobId: null, fileIndex: 0, transcript: null, segments: [], activeSegment: -1 };
  state.transcriptRenderKey = '';
  if (el.playbackPanel) el.playbackPanel.classList.add('hidden');
  if (el.playbackFileName) el.playbackFileName.textContent = '';
}

async function selectPlaybackFile(job, index) {
  const file = job.files?.[index];
  if (!file || job.status !== 'complete') return;
  state.playback.jobId = job.id;
  state.playback.fileIndex = index;
  state.playback.transcript = null;
  state.playback.segments = [];
  state.playback.activeSegment = -1;
  state.transcriptRenderKey = '';

  el.playbackPanel.classList.remove('hidden');
  el.playbackFileName.textContent = file.name;
  el.audioPlayer.src = `/api/jobs/${job.id}/files/${index + 1}/audio`;
  el.audioPlayer.load();
  el.transcriptState.textContent = 'Loading synchronized transcript…';
  el.segments.innerHTML = '';

  try {
    const transcript = await api(`/api/jobs/${job.id}/files/${index + 1}/download/json`);
    if (state.selectedId !== job.id || state.playback.jobId !== job.id || state.playback.fileIndex !== index) return;
    state.playback.transcript = transcript;
    state.playback.segments = transcript.segments || [];
    renderTranscript();
    renderDetail(job);
  } catch (error) {
    if (state.selectedId !== job.id) return;
    el.transcriptState.textContent = `Synchronized transcript unavailable: ${error.message}`;
  }
}

function renderTranscript() {
  if (state.playback.jobId === state.selectedId) {
    if (!state.playback.transcript) return;
    const segments = state.playback.segments || [];
    const key = `playback:${state.playback.jobId}:${state.playback.fileIndex}:${segments.length}`;
    if (state.transcriptRenderKey === key) return;
    state.transcriptRenderKey = key;
    el.transcriptState.textContent = `${segments.length} file-relative transcript segments — click a line to seek`;
    el.segments.innerHTML = segments.map((segment, index) => `
      <button type="button" class="segment transcript-cue" data-index="${index}" data-start="${segment.start}">
        <time>${formatTime(segment.start)} → ${formatTime(segment.end)}</time>
        <span>${escapeHtml((segment.text || '').trim())}</span>
      </button>
    `).join('');
    for (const cue of el.segments.querySelectorAll('.transcript-cue')) {
      cue.addEventListener('click', () => {
        const index = Number(cue.dataset.index);
        const segment = state.playback.segments[index];
        if (!segment) return;
        el.audioPlayer.currentTime = Math.max(0, segment.start + 0.02);
        el.audioPlayer.play().catch(() => {});
      });
    }
    updatePlaybackHighlight(true);
    return;
  }

  const transcript = state.transcript;
  if (!transcript) return;
  const segments = transcript.segments || [];
  const key = `merged:${state.transcriptJobId}:${segments.length}`;
  if (state.transcriptRenderKey === key) return;
  state.transcriptRenderKey = key;
  el.transcriptState.textContent = `${segments.length} timestamped merged-book segments${segments.length > 250 ? ' — showing first 250' : ''}`;
  el.segments.innerHTML = segments.slice(0, 250).map(segment => `
    <div class="segment">
      <time>${formatTime(segment.start)} → ${formatTime(segment.end)}</time>
      <span>${escapeHtml((segment.text || '').trim())}</span>
    </div>
  `).join('');
}

function playbackSegmentIndex(time) {
  const segments = state.playback.segments || [];
  let low = 0;
  let high = segments.length - 1;
  let candidate = -1;
  while (low <= high) {
    const middle = Math.floor((low + high) / 2);
    if ((segments[middle].start || 0) <= time) {
      candidate = middle;
      low = middle + 1;
    } else {
      high = middle - 1;
    }
  }
  if (candidate < 0) return -1;
  const segment = segments[candidate];
  return time <= (segment.end || 0) + 0.15 ? candidate : -1;
}

function updatePlaybackHighlight(force = false) {
  if (state.playback.jobId !== state.selectedId || !state.playback.transcript) return;
  const index = playbackSegmentIndex(el.audioPlayer.currentTime || 0);
  if (!force && index === state.playback.activeSegment) return;
  const oldIndex = state.playback.activeSegment;
  state.playback.activeSegment = index;
  if (oldIndex >= 0) {
    el.segments.querySelector(`[data-index="${oldIndex}"]`)?.classList.remove('active');
  } else {
    el.segments.querySelector('.segment.active')?.classList.remove('active');
  }
  if (index < 0) return;
  const active = el.segments.querySelector(`[data-index="${index}"]`);
  if (!active) return;
  active.classList.add('active');
  if (el.followPlayback.checked) {
    active.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  }
}

function setSelectedFiles(fileList) {
  state.selectedFiles = Array.from(fileList || []);
  renderSelectedFiles();
}

function renderSelectedFiles() {
  el.uploadButton.disabled = !state.selectedFiles.length;
  if (!state.selectedFiles.length) {
    el.selectedFiles.className = 'selected-files empty';
    el.selectedFiles.textContent = 'No files selected';
    return;
  }
  const total = state.selectedFiles.reduce((sum, file) => sum + file.size, 0);
  el.selectedFiles.className = 'selected-files';
  el.selectedFiles.innerHTML = state.selectedFiles.map(file => `
    <div class="file-row"><span>${escapeHtml(file.name)}</span><span>${formatBytes(file.size)}</span></div>
  `).join('') + `<div class="file-row"><span>Total</span><span>${formatBytes(total)}</span></div>`;
}


function uploadJob(form) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('POST', '/api/jobs');
    xhr.upload.addEventListener('progress', event => {
      if (!event.lengthComputable) {
        el.uploadStatus.textContent = `Uploading audio… ${formatBytes(event.loaded)}`;
        return;
      }
      const pct = Math.round((event.loaded / event.total) * 100);
      el.uploadStatus.textContent = `Uploading audio… ${pct}% (${formatBytes(event.loaded)} of ${formatBytes(event.total)})`;
    });
    xhr.addEventListener('load', () => {
      let body = {};
      try { body = JSON.parse(xhr.responseText || '{}'); } catch (_) {}
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(body);
      } else {
        reject(new Error(body.error || `HTTP ${xhr.status}`));
      }
    });
    xhr.addEventListener('error', () => reject(new Error('upload failed')));
    xhr.addEventListener('abort', () => reject(new Error('upload aborted')));
    xhr.send(form);
  });
}

async function upload() {
  if (!state.selectedFiles.length) return;
  const form = new FormData();
  form.append('name', el.bookName.value.trim());
  form.append('model', el.model.value.trim());
  for (const file of state.selectedFiles) form.append('files', file, file.name);

  el.uploadButton.disabled = true;
  el.uploadStatus.className = 'upload-status';
  el.uploadStatus.textContent = 'Uploading audio…';
  try {
    const job = await uploadJob(form);
    el.uploadStatus.textContent = `Queued ${job.name}`;
    el.bookName.value = '';
    el.fileInput.value = '';
    setSelectedFiles([]);
    resetPlayback();
    state.selectedId = job.id;
    state.transcriptJobId = null;
    state.transcript = null;
    await refreshJobs();
  } catch (error) {
    el.uploadStatus.className = 'upload-status error';
    el.uploadStatus.textContent = error.message;
  } finally {
    el.uploadButton.disabled = !state.selectedFiles.length;
  }
}

function wireEvents() {
  el.workflowTranscribe.addEventListener('click', () => setWorkflow('transcribe'));
  el.workflowAudiobookshelf.addEventListener('click', () => setWorkflow('audiobookshelf'));
  el.workflowLibrary.addEventListener('click', () => setWorkflow('library'));
  el.workflowChapters.addEventListener('click', () => setWorkflow('chapters'));
  el.inventoryScan.addEventListener('click', startInventoryScan);
  el.inventoryFilter.addEventListener('change', () => { state.inventory.selected.clear(); loadInventory(); });
  el.inventoryEbookFilter.addEventListener('change', renderInventory);
  let searchDebounce = null;
  el.inventorySearch.addEventListener('input', () => {
    clearTimeout(searchDebounce);
    searchDebounce = setTimeout(renderInventory, 180);
  });
  // Table events are delegated once here; rows are pure markup.
  el.inventoryTableBody.addEventListener('click', (event) => {
    const pairButton = event.target.closest('[data-pair-item]');
    if (pairButton) {
      const item = inventoryItemById(pairButton.dataset.pairItem);
      if (item) openPairPicker(item);
      return;
    }
    const excludeButton = event.target.closest('[data-exclude-item]');
    if (excludeButton) {
      toggleInventoryExclude(inventoryItemById(excludeButton.dataset.excludeItem));
    }
  });
  el.inventoryTableBody.addEventListener('change', (event) => {
    const checkbox = event.target.closest('input[data-select-item]');
    if (!checkbox) return;
    if (checkbox.checked) state.inventory.selected.add(checkbox.dataset.selectItem);
    else state.inventory.selected.delete(checkbox.dataset.selectItem);
    renderInventoryBatchButton();
  });
  for (const th of document.querySelectorAll('.inventory-table th.sortable[data-sort]')) {
    th.addEventListener('click', () => {
      const key = th.dataset.sort;
      if (state.inventory.sort.key === key) {
        state.inventory.sort.dir *= -1;
      } else {
        state.inventory.sort = { key, dir: 1 };
      }
      renderInventory();
    });
  }
  for (const th of document.querySelectorAll('.hygiene-table th.sortable[data-hygiene-sort]')) {
    th.addEventListener('click', () => {
      const key = th.dataset.hygieneSort;
      if (state.hygiene.sort.key === key) {
        state.hygiene.sort.dir *= -1;
      } else {
        state.hygiene.sort = { key, dir: 1 };
      }
      renderChapterHygiene();
    });
  }
  el.inventorySelectMissing.addEventListener('click', () => {
    for (const item of inventoryVisibleItems()) {
      if ((item.coverage === 'missing' || item.coverage === 'partial') && !item.active_job_id) {
        state.inventory.selected.add(item.item_id);
      }
    }
    renderInventory();
  });
  el.inventoryTranscribeSelected.addEventListener('click', batchTranscribeSelected);
  el.hygieneScan.addEventListener('click', async () => {
    el.hygieneScan.disabled = true;
    try {
      await api('/api/inventory/scan', { method: 'POST' });
      state.hygiene.scanning = true;
      renderChapterHygiene();
      setTimeout(loadChapterHygiene, 1200);
    } catch (error) {
      el.hygieneStatus.textContent = `scan failed to start: ${error.message}`;
      el.hygieneScan.disabled = false;
    }
  });
  el.hygieneFilter.addEventListener('change', () => { state.hygiene.selected.clear(); loadChapterHygiene(); });
  el.hygieneLibrary.addEventListener('change', () => { state.hygiene.selected.clear(); loadChapterHygiene(); });
  let hygieneSearchDebounce = null;
  el.hygieneSearch.addEventListener('input', () => {
    clearTimeout(hygieneSearchDebounce);
    hygieneSearchDebounce = setTimeout(renderChapterHygiene, 160);
  });
  el.hygieneSelectVisible.addEventListener('change', () => {
    for (const item of state.hygiene.visible || []) {
      if (el.hygieneSelectVisible.checked) state.hygiene.selected.add(item.item_id);
      else state.hygiene.selected.delete(item.item_id);
    }
    renderChapterHygiene();
  });
  el.hygieneTableBody.addEventListener('click', (event) => {
    if (event.target.closest('input')) return;
    const row = event.target.closest('[data-hygiene-item]');
    if (row) selectHygieneItem(row.dataset.hygieneItem);
  });
  el.hygieneTableBody.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter') return;
    const row = event.target.closest('[data-hygiene-item]');
    if (row) selectHygieneItem(row.dataset.hygieneItem);
  });
  el.hygieneTableBody.addEventListener('change', (event) => {
    const checkbox = event.target.closest('input[data-hygiene-select]');
    if (!checkbox) return;
    if (checkbox.checked) state.hygiene.selected.add(checkbox.dataset.hygieneSelect);
    else state.hygiene.selected.delete(checkbox.dataset.hygieneSelect);
    renderHygieneBatchButtons();
  });
  el.hygieneInspector.addEventListener('click', (event) => {
    const button = event.target.closest('[data-hygiene-action]');
    if (!button || button.disabled) return;
    runHygieneAction(button.dataset.hygieneAction, button);
  });
  el.hygieneLookupSelected.addEventListener('click', () => batchHygiene('lookup'));
  el.hygieneValidateSelected.addEventListener('click', () => batchHygiene('validate'));
  el.hygieneApplySelected.addEventListener('click', () => batchHygiene('apply'));
  el.chaptersUpload.addEventListener('click', () => { if (state.chaptersJob) uploadChapters(state.chaptersJob); });
  el.correctionsToggle.addEventListener('click', () => {
    state.correctionsExpanded = !state.correctionsExpanded;
    if (state.pipeline.correctionsArtifact) renderCorrections(state.pipeline.correctionsArtifact);
  });
  el.chaptersToggle.addEventListener('click', () => {
    state.chaptersExpanded = !state.chaptersExpanded;
    if (state.chapters && state.chaptersJob) renderChapters(state.chaptersJob, state.chapters);
  });
  el.pipelineRows.addEventListener('click', (event) => {
    const button = event.target.closest('[data-pipeline-action]');
    if (!button || button.disabled) return;
    const job = state.detailJob;
    if (!job) return;
    switch (button.dataset.pipelineAction) {
      case 'cancel': cancelJob(job); break;
      case 'retry': retryJob(job); break;
      case 'publish': publishJob(job); break;
      case 'run-correction': runCorrection(job); break;
      case 'detect-chapters': detectChapters(job); break;
      case 'upload-chapters': uploadChapters(job); break;
      case 'pair': openJobPairPicker(job); break;
      case 'details-corrections':
        state.correctionsExpanded = true;
        if (state.pipeline.correctionsArtifact) renderCorrections(state.pipeline.correctionsArtifact);
        scrollToPanel(el.correctionsPanel);
        break;
      case 'details-chapters':
        state.chaptersExpanded = true;
        if (state.chapters) renderChapters(job, state.chapters);
        scrollToPanel(el.chaptersPanel);
        break;
      default: break;
    }
  });
  el.pipelineRows.addEventListener('change', (event) => {
    if (event.target.matches('[data-pipeline-overwrite]')) {
      state.pipeline.publishOverwrite = event.target.checked;
    }
  });
  el.chapterPreviewPlayer.addEventListener('timeupdate', () => {
    if (state.preview.active && el.chapterPreviewPlayer.currentTime >= state.preview.stopAt) {
      stopChapterPreview();
    }
  });
  el.chapterPreviewPlayer.addEventListener('ended', stopChapterPreview);
  el.chapterPreviewPlayer.addEventListener('error', () => {
    if (state.preview.active) {
      toast('Chapter preview audio unavailable', 'error');
      stopChapterPreview();
    }
  });
  el.pairModalClose.addEventListener('click', closePairPicker);
  el.pairModal.addEventListener('click', (event) => { if (event.target === el.pairModal) closePairPicker(); });
  el.pairSearch.addEventListener('input', renderPairResults);
  el.pairClear.addEventListener('click', clearPair);
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') {
      if (!el.pairModal.classList.contains('hidden')) closePairPicker();
      if (!el.settingsModal.classList.contains('hidden')) setSettingsOpen(false);
      return;
    }
    if (event.key === '/' && (state.workflow === 'library' || state.workflow === 'chapters') && !/^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName || '')) {
      event.preventDefault();
      (state.workflow === 'library' ? el.inventorySearch : el.hygieneSearch).focus();
    }
  });
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) pollTick();
  });
  el.settingsToggle.addEventListener('click', () => setSettingsOpen(el.settingsModal.classList.contains('hidden')));
  el.settingsClose.addEventListener('click', () => setSettingsOpen(false));
  el.settingsModal.addEventListener('click', (event) => { if (event.target === el.settingsModal) setSettingsOpen(false); });
  el.absOpenSettings.addEventListener('click', () => setSettingsOpen(true));
  window.addEventListener('hashchange', () => setWorkflow(workflowFromLocation(), false));
  el.dropzone.addEventListener('click', () => el.fileInput.click());
  el.dropzone.addEventListener('keydown', event => {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      el.fileInput.click();
    }
  });
  el.fileInput.addEventListener('change', () => setSelectedFiles(el.fileInput.files));
  el.dropzone.addEventListener('dragover', event => {
    event.preventDefault();
    el.dropzone.classList.add('dragging');
  });
  el.dropzone.addEventListener('dragleave', () => el.dropzone.classList.remove('dragging'));
  el.dropzone.addEventListener('drop', event => {
    event.preventDefault();
    el.dropzone.classList.remove('dragging');
    setSelectedFiles(event.dataTransfer.files);
  });
  el.uploadButton.addEventListener('click', upload);
  el.absSearchButton.addEventListener('click', searchABSBooks);
  el.absLibraries.addEventListener('change', searchABSBooks);
  el.absSearch.addEventListener('keydown', event => {
    if (event.key === 'Enter') searchABSBooks();
  });
  el.absTranscribe.addEventListener('click', transcribeSelectedABSItem);
  el.refreshButton.addEventListener('click', refreshJobs);
  for (const [button, direction] of [[el.newerJobs, -1], [el.olderJobs, 1]]) {
    button.addEventListener('click', () => {
      if (state.refreshing) return;
      state.jobsOffset += direction * jobPageSize;
      pollTick();
    });
  }
  el.settingsForm.addEventListener('submit', event => event.preventDefault());
  el.settingsSave.addEventListener('click', saveSettings);
  el.settingsDiscard.addEventListener('click', () => {
    state.settings.dirty.clear();
    renderSettings();
    updateSettingsStatus('Edits discarded.');
  });
  el.audioPlayer.addEventListener('timeupdate', () => updatePlaybackHighlight());
  el.audioPlayer.addEventListener('seeked', () => updatePlaybackHighlight(true));
  el.copyText.addEventListener('click', async () => {
    if (!state.selectedId) return;
    const response = await fetch(`/api/jobs/${state.selectedId}/download/txt`);
    if (!response.ok) {
      el.copyText.textContent = 'copy unavailable';
      setTimeout(() => { el.copyText.textContent = 'copy text'; }, 1200);
      return;
    }
    const text = await response.text();
    try {
      await navigator.clipboard.writeText(text);
      el.copyText.textContent = 'copied';
    } catch (_) {
      el.copyText.textContent = 'copy unavailable';
    }
    setTimeout(() => { el.copyText.textContent = 'copy text'; }, 1200);
  });
}

async function boot() {
  wireEvents();
  setWorkflow(workflowFromLocation(), false);
  renderSelectedFiles();
  try {
    await loadConfig();
  } catch (error) {
    el.uploadStatus.className = 'upload-status error';
    el.uploadStatus.textContent = `Config load failed: ${error.message}`;
  }
  await Promise.allSettled([loadVersion(), checkHealth(), refreshJobs(), loadABS(), loadSettings()]);
  schedulePoll();
  setInterval(checkHealth, 15000);
}

boot().catch(error => {
  el.health.textContent = error.message;
  el.health.className = 'health bad';
});
