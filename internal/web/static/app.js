const state = {
  config: null,
  jobs: [],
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
};

const el = {
  health: document.getElementById('health'),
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
  refreshButton: document.getElementById('refreshButton'),
  jobsList: document.getElementById('jobsList'),
  emptyDetail: document.getElementById('emptyDetail'),
  jobDetail: document.getElementById('jobDetail'),
  detailTitle: document.getElementById('detailTitle'),
  detailSubtitle: document.getElementById('detailSubtitle'),
  detailStatus: document.getElementById('detailStatus'),
  detailError: document.getElementById('detailError'),
  detailProgress: document.getElementById('detailProgress'),
  cancelJob: document.getElementById('cancelJob'),
  retryJob: document.getElementById('retryJob'),
  publishJob: document.getElementById('publishJob'),
  publishOverwrite: document.getElementById('publishOverwrite'),
  publishOverwriteLabel: document.getElementById('publishOverwriteLabel'),
  publishStatus: document.getElementById('publishStatus'),
  statDuration: document.getElementById('statDuration'),
  statSegments: document.getElementById('statSegments'),
  statFiles: document.getElementById('statFiles'),
  statModel: document.getElementById('statModel'),
  statBackend: document.getElementById('statBackend'),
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

function formatDate(value) {
  if (!value) return '—';
  return new Date(value).toLocaleString();
}

async function loadConfig() {
  state.config = await api('/api/config');
  el.model.value = state.config.default_model;
  el.fileInput.accept = state.config.allowed_extensions.join(',');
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
}

async function refreshJobs() {
  if (state.refreshing) return;
  state.refreshing = true;
  try {
    const data = await api('/api/jobs');
    state.jobs = data.jobs || [];
    renderJobs();
    if (state.selectedId) {
      const selected = state.jobs.find(job => job.id === state.selectedId);
      if (selected) await renderDetail(selected);
    } else if (state.jobs.length) {
      state.selectedId = state.jobs[0].id;
      await renderDetail(state.jobs[0]);
    }
  } finally {
    state.refreshing = false;
  }
}

function renderJobs() {
  if (!state.jobs.length) {
    el.jobsList.className = 'jobs-list empty';
    el.jobsList.textContent = 'No transcription jobs yet';
    return;
  }
  el.jobsList.className = 'jobs-list';
  el.jobsList.innerHTML = state.jobs.map(job => `
    <button class="job-item ${job.id === state.selectedId ? 'selected' : ''}" data-id="${escapeHtml(job.id)}">
      <span class="job-title">${escapeHtml(job.name)}</span>
      <span class="job-meta"><span>${escapeHtml(job.status)}</span><span>${job.completed_files || 0}/${job.files?.length || 0} files</span></span>
    </button>
  `).join('');
  for (const button of el.jobsList.querySelectorAll('.job-item')) {
    button.addEventListener('click', async () => {
      if (state.selectedId !== button.dataset.id) resetPlayback();
      state.selectedId = button.dataset.id;
      state.transcriptJobId = null;
      state.transcript = null;
      renderJobs();
      const selected = state.jobs.find(job => job.id === state.selectedId);
      if (selected) await renderDetail(selected);
    });
  }
}

async function renderDetail(job) {
  el.emptyDetail.classList.add('hidden');
  el.jobDetail.classList.remove('hidden');
  el.detailTitle.textContent = job.name;
  el.detailSubtitle.textContent = `created ${formatDate(job.created_at)} · ${job.id}`;
  el.detailStatus.textContent = job.status;
  el.detailStatus.className = `status ${job.status}`;
  el.detailProgress.textContent = job.message || '';
  el.cancelJob.classList.toggle('hidden', job.status !== 'queued' && job.status !== 'running');
  el.retryJob.classList.toggle('hidden', job.status === 'queued' || job.status === 'running');
  const canPublish = job.status === 'complete' && job.abs?.item_id;
  el.publishJob.classList.toggle('hidden', !canPublish);
  el.publishOverwriteLabel.classList.toggle('hidden', !canPublish);
  if (!canPublish || state.detailJobId !== job.id) {
    el.publishStatus.textContent = '';
    el.publishStatus.className = 'upload-status';
  }
  state.detailJobId = job.id;
  el.statDuration.textContent = formatDuration(job.duration);
  el.statSegments.textContent = job.segment_count || '—';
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
        <span>${escapeHtml(file.status)} · ${formatBytes(file.size)}${file.publish_status ? ` · publish: ${escapeHtml(file.publish_status)}` : ''}${playButton}${downloads}</span>
      </div>`;
  }).join('');
  for (const button of el.filesList.querySelectorAll('.file-play')) {
    button.addEventListener('click', () => selectPlaybackFile(job, Number(button.dataset.index)));
  }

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
    el.absCard.classList.add('hidden');
    return;
  }
  state.abs.configured = true;
  el.absCard.classList.remove('hidden');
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
    state.abs.selectedItem = null;
    el.absItemDetail.classList.add('hidden');
    el.absTranscribe.classList.add('hidden');
    el.absTranscribe.disabled = true;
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
  const token = (state.abs.selectToken || 0) + 1;
  state.abs.selectToken = token;
  hideABSError();
  el.absItemDetail.classList.remove('hidden');
  el.absItemDetail.textContent = 'Loading book details…';
  el.absTranscribe.classList.add('hidden');
  el.absTranscribe.disabled = true;
  try {
    const item = await api(`/api/abs/items/${encodeURIComponent(itemID)}`);
    if (state.abs.selectToken !== token) return;
    state.abs.selectedItem = item;
    const filePreview = (item.audio_files || []).slice(0, 8).map(file => `<div>• ${escapeHtml(file.filename)} · ${formatDuration(file.duration)}</div>`).join('');
    const more = (item.audio_files || []).length > 8 ? `<div>… ${item.audio_files.length - 8} more files</div>` : '';
    el.absItemDetail.innerHTML = `
      <strong>${escapeHtml(item.title || 'Untitled')}</strong><br>
      ${escapeHtml(item.author || 'Unknown author')} · ${formatDuration(item.duration)}<br>
      ${item.num_audio_files || item.audio_files?.length || 0} audio files · ${item.has_ebook || item.ebook ? 'backing ebook available' : 'no backing ebook'} · ${item.chapter_count || 0} existing ABS chapters
      <div>${filePreview}${more}</div>
    `;
    el.absTranscribe.classList.remove('hidden');
    el.absTranscribe.disabled = false;
  } catch (error) {
    if (state.abs.selectToken !== token) return;
    el.absItemDetail.textContent = error.message;
  }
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
  el.audioPlayer.addEventListener('timeupdate', () => updatePlaybackHighlight());
  el.audioPlayer.addEventListener('seeked', () => updatePlaybackHighlight(true));
  el.cancelJob.addEventListener('click', async () => {
    if (!state.selectedId) return;
    try {
      await api(`/api/jobs/${state.selectedId}/cancel`, { method: 'POST' });
      await refreshJobs();
    } catch (error) {
      el.detailError.textContent = error.message;
      el.detailError.classList.remove('hidden');
    }
  });

  el.publishJob.addEventListener('click', async () => {
    if (!state.selectedId) return;
    const jobId = state.selectedId;
    el.publishJob.disabled = true;
    el.publishStatus.className = 'upload-status';
    el.publishStatus.textContent = 'Publishing transcript sidecars…';
    try {
      const result = await api(`/api/jobs/${jobId}/publish`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ formats: ['vtt', 'srt'], overwrite: el.publishOverwrite.checked }),
      });
      const failed = (result.files || []).filter(file => file.status === 'failed');
      const skipped = (result.files || []).filter(file => file.status === 'skipped');
      const published = (result.files || []).filter(file => file.status === 'published');
      const partial = (result.files || []).filter(file => file.partial);
      if (state.selectedId === jobId) {
        el.publishStatus.textContent = `published ${published.length} file(s), skipped ${skipped.length}, failed ${failed.length}${partial.length ? ` · ${partial.length} partially written` : ''}${result.scan_triggered ? ' · Audiobookshelf scan triggered' : ''}${result.scan_error ? ` · scan error: ${result.scan_error}` : ''}${result.state_error ? ` · ${result.state_error}` : ''}`;
        if (failed.length || result.state_error) el.publishStatus.className = 'upload-status error';
      }
      await refreshJobs();
    } catch (error) {
      if (state.selectedId === jobId) {
        el.publishStatus.className = 'upload-status error';
        el.publishStatus.textContent = error.message;
      }
    } finally {
      el.publishJob.disabled = false;
    }
  });

  el.retryJob.addEventListener('click', async () => {
    if (!state.selectedId) return;
    try {
      await api(`/api/jobs/${state.selectedId}/retry`, { method: 'POST' });
      resetPlayback();
      state.transcriptJobId = null;
      state.transcript = null;
      await refreshJobs();
    } catch (error) {
      el.detailError.textContent = error.message;
      el.detailError.classList.remove('hidden');
    }
  });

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
  renderSelectedFiles();
  try {
    await loadConfig();
  } catch (error) {
    el.uploadStatus.className = 'upload-status error';
    el.uploadStatus.textContent = `Config load failed: ${error.message}`;
  }
  await Promise.allSettled([checkHealth(), refreshJobs(), loadABS()]);
  setInterval(refreshJobs, 3000);
  setInterval(checkHealth, 15000);
}

boot().catch(error => {
  el.health.textContent = error.message;
  el.health.className = 'health bad';
});
