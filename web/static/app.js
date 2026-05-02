const state = {
  currentJobId: null,
  eventSource: null,
};

const filtersForm = document.getElementById('filters-form');
const accountsBody = document.getElementById('accounts-body');
const accountsSummary = document.getElementById('accounts-summary');
const jobsBody = document.getElementById('jobs-body');
const jobsSummary = document.getElementById('jobs-summary');
const jobLog = document.getElementById('job-log');
const cleanupBtn = document.getElementById('cleanup-btn');
const testBtn = document.getElementById('test-btn');
const platformSelect = document.getElementById('platform');
const typeSelect = document.getElementById('type');
const groupSelect = document.getElementById('group');

filtersForm.addEventListener('submit', async (event) => {
  event.preventDefault();
  await loadAccounts();
});

cleanupBtn.addEventListener('click', async () => {
  const payload = collectFilters();
  payload.dry_run = false;
  const job = await postJSON('/api/jobs/cleanup-errors', payload);
  attachJob(job.id);
  await loadJobs();
});

testBtn.addEventListener('click', async () => {
  const payload = collectFilters();
  payload.batch_size = 20;
  payload.concurrency = 5;
  payload.total_timeout = '120s';
  payload.idle_timeout = '30s';
  payload.dry_run = false;
  const job = await postJSON('/api/jobs/test-active', payload);
  attachJob(job.id);
  await loadJobs();
});

function collectFilters() {
  return {
    status: document.getElementById('status').value,
    platform: platformSelect.value,
    type: typeSelect.value,
    group: groupSelect.value,
    search: document.getElementById('search').value.trim(),
  };
}

async function loadFilterOptions() {
  const options = await fetchJSON('/api/filter-options');
  fillSelect(platformSelect, options.platforms, 'All platforms');
  fillSelect(typeSelect, options.types, 'All types');
  fillSelect(groupSelect, options.groups, 'All groups');
}

function fillSelect(select, options, placeholder) {
  const currentValue = select.value;
  select.innerHTML = '';
  select.append(new Option(placeholder, ''));
  for (const option of options) {
    select.append(new Option(option.label, option.value));
  }
  select.value = options.some((option) => option.value === currentValue) ? currentValue : '';
}

async function loadAccounts() {
  const params = new URLSearchParams(collectFilters());
  const data = await fetchJSON(`/api/accounts?${params.toString()}`);
  accountsSummary.textContent = `Loaded ${data.total} accounts.`;
  accountsBody.innerHTML = data.items.map((item) => `
    <tr>
      <td>${escapeHTML(String(item.id))}</td>
      <td>${escapeHTML(item.name || '')}</td>
      <td>${escapeHTML(item.platform || '')}</td>
      <td>${escapeHTML(item.type || '')}</td>
      <td>${escapeHTML(item.status || '')}</td>
      <td>${escapeHTML(item.error_message || '-')}</td>
    </tr>
  `).join('');
}

async function loadJobs() {
  const jobs = await fetchJSON('/api/jobs');
  jobsSummary.textContent = jobs.length ? `${jobs.length} jobs loaded.` : 'No jobs yet.';
  jobsBody.innerHTML = jobs.map((job) => `
    <tr data-job-id="${escapeHTML(job.id)}">
      <td><button type="button" class="link-btn" data-open-job="${escapeHTML(job.id)}">${escapeHTML(job.id)}</button></td>
      <td>${escapeHTML(job.kind)}</td>
      <td>${escapeHTML(job.status)}</td>
      <td>${escapeHTML(`${job.completed}/${job.total}`)}</td>
      <td>${escapeHTML(job.message || '')}</td>
    </tr>
  `).join('');
  document.querySelectorAll('[data-open-job]').forEach((button) => {
    button.addEventListener('click', () => attachJob(button.dataset.openJob));
  });
}

function attachJob(jobId) {
  state.currentJobId = jobId;
  jobLog.textContent = `Watching ${jobId}\n`;
  if (state.eventSource) {
    state.eventSource.close();
  }
  state.eventSource = new EventSource(`/api/jobs/${encodeURIComponent(jobId)}/events`);
  state.eventSource.onmessage = (event) => {
    const payload = JSON.parse(event.data);
    jobLog.textContent += `[${payload.seq}] ${payload.type}: ${payload.message || ''}\n`;
    jobLog.scrollTop = jobLog.scrollHeight;
    loadJobs().catch(console.error);
  };
  state.eventSource.onerror = () => {
    if (state.eventSource) {
      state.eventSource.close();
      state.eventSource = null;
    }
  };
}

async function fetchJSON(url) {
  const response = await fetch(url, { headers: { Accept: 'application/json' } });
  if (!response.ok) {
    throw new Error(await response.text());
  }
  return response.json();
}

async function postJSON(url, payload) {
  const response = await fetch(url, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'application/json',
    },
    body: JSON.stringify(payload),
  });
  if (!response.ok) {
    throw new Error(await response.text());
  }
  return response.json();
}

function escapeHTML(value) {
  return value
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}

Promise.all([loadFilterOptions(), loadJobs()]).catch(console.error);
