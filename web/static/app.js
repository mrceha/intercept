// -- State -------------------------------------------------------------------
let selectedId = null;

// -- Tab Switching -----------------------------------------------------------
document.querySelectorAll('.tab').forEach(tab => {
  tab.addEventListener('click', () => {
    document.querySelectorAll('.tab').forEach(t => t.classList.remove('active'));
    document.querySelectorAll('.tab-content').forEach(c => c.classList.remove('active'));
    tab.classList.add('active');
    document.getElementById('tab-' + tab.dataset.tab).classList.add('active');
  });
});

// -- SSE Real-time Stream ----------------------------------------------------
const evtSource = new EventSource('/api/stream');
evtSource.onmessage = (event) => {
  const entry = JSON.parse(event.data);
  prependRow(entry);
  updateCount();
};

// -- Initial Load ------------------------------------------------------------
fetch('/api/requests')
  .then(r => r.json())
  .then(entries => {
    if (!entries) return;
    // Show newest first
    entries.reverse().forEach(e => prependRow(e));
    updateCount();
  });

// -- Search & Filter ---------------------------------------------------------
let searchTimeout;
document.getElementById('search').addEventListener('input', (e) => {
  clearTimeout(searchTimeout);
  searchTimeout = setTimeout(() => filterTable(e.target.value), 200);
});

document.getElementById('method-filter').addEventListener('change', (e) => {
  filterTable(document.getElementById('search').value);
});

function filterTable(query) {
  const method = document.getElementById('method-filter').value;
  const rows = document.querySelectorAll('#req-body tr');
  query = query.toLowerCase();

  rows.forEach(row => {
    const text = row.textContent.toLowerCase();
    const rowMethod = row.children[1]?.textContent || '';
    const matchQuery = !query || text.includes(query);
    const matchMethod = !method || rowMethod === method;
    row.style.display = (matchQuery && matchMethod) ? '' : 'none';
  });
}

// -- Clear -------------------------------------------------------------------
document.getElementById('clear-btn').addEventListener('click', () => {
  fetch('/api/clear', { method: 'POST' }).then(() => {
    document.getElementById('req-body').innerHTML = '';
    document.getElementById('detail-panel').innerHTML = '<div class="empty-state">Select a request to inspect</div>';
    updateCount();
  });
});

// -- Table Rendering ---------------------------------------------------------
function prependRow(entry) {
  const tbody = document.getElementById('req-body');
  const row = document.createElement('tr');
  row.dataset.id = entry.id;

  const methodClass = 'method-' + entry.method.toLowerCase();
  const statusClass = 'status-' + Math.floor(entry.status_code / 100) + 'xx';

  let path = '';
  try { path = new URL(entry.url).pathname; } catch { path = entry.url; }
  if (path.length > 50) path = path.substring(0, 50) + '...';

  const size = entry.res_size > 1024
    ? (entry.res_size / 1024).toFixed(1) + 'K'
    : entry.res_size + 'B';

  row.innerHTML = `
    <td>${entry.id}</td>
    <td class="${methodClass}">${entry.method}</td>
    <td>${entry.host}</td>
    <td title="${escapeHtml(entry.url)}">${escapeHtml(path)}</td>
    <td class="${statusClass}">${entry.status_code}</td>
    <td>${size}</td>
    <td>${entry.protocol}</td>
  `;

  row.addEventListener('click', () => selectRow(entry, row));
  tbody.insertBefore(row, tbody.firstChild);

  // Keep table bounded
  while (tbody.children.length > 2000) {
    tbody.removeChild(tbody.lastChild);
  }
}

function selectRow(entry, row) {
  selectedId = entry.id;
  document.querySelectorAll('#req-body tr').forEach(r => r.classList.remove('selected'));
  row.classList.add('selected');
  showDetail(entry);
}

function updateCount() {
  const count = document.querySelectorAll('#req-body tr').length;
  document.getElementById('count-badge').textContent = count;
}

// -- Detail Panel ------------------------------------------------------------
function showDetail(entry) {
  const panel = document.getElementById('detail-panel');
  const reqHeaders = formatHeaders(entry.req_headers || {});
  const resHeaders = formatHeaders(entry.res_headers || {});

  const statusClass = 'status-' + Math.floor(entry.status_code / 100) + 'xx';
  const methodClass = 'method-' + entry.method.toLowerCase();

  let bodyPreview = entry.res_body || '';
  // Try to pretty-print JSON
  try {
    const parsed = JSON.parse(bodyPreview);
    bodyPreview = JSON.stringify(parsed, null, 2);
  } catch {}

  if (bodyPreview.length > 5000) {
    bodyPreview = bodyPreview.substring(0, 5000) + '\n\n... (truncated)';
  }

  const time = new Date(entry.timestamp).toLocaleTimeString();

  panel.innerHTML = `
    <div class="detail-section">
      <div class="detail-url"><span class="${methodClass}">${entry.method}</span> ${escapeHtml(entry.url)}</div>
      <div class="detail-meta">
        <div class="meta-item"><div class="label">Status</div><div class="value ${statusClass}">${entry.status_code}</div></div>
        <div class="meta-item"><div class="label">Protocol</div><div class="value">${entry.protocol}</div></div>
        <div class="meta-item"><div class="label">Size</div><div class="value">${entry.res_size} bytes</div></div>
        <div class="meta-item"><div class="label">Time</div><div class="value">${time}</div></div>
      </div>
    </div>
    <div class="detail-section">
      <h4>Request Headers</h4>
      <div class="headers-list">${reqHeaders}</div>
    </div>
    <div class="detail-section">
      <h4>Response Headers</h4>
      <div class="headers-list">${resHeaders}</div>
    </div>
    <div class="detail-section">
      <h4>Response Body</h4>
      <pre class="code-block">${escapeHtml(bodyPreview)}</pre>
    </div>
    <div class="detail-actions">
      <button class="btn btn-primary" onclick="sendToRepeater(${entry.id})">Send to Repeater</button>
    </div>
  `;
}

function formatHeaders(headers) {
  return Object.entries(headers)
    .map(([k, v]) => `<span class="header-key">${escapeHtml(k)}</span>: <span class="header-val">${escapeHtml(v)}</span>`)
    .join('\n');
}

// -- Send to Repeater --------------------------------------------------------
function sendToRepeater(id) {
  fetch('/api/requests/' + id)
    .then(r => r.json())
    .then(entry => {
      document.getElementById('rep-method').value = entry.method;
      document.getElementById('rep-url').value = entry.url;

      const headers = Object.entries(entry.req_headers || {})
        .map(([k, v]) => k + ': ' + v)
        .join('\n');
      document.getElementById('rep-headers').value = headers;
      document.getElementById('rep-body').value = '';

      // Switch to repeater tab
      document.querySelectorAll('.tab').forEach(t => t.classList.remove('active'));
      document.querySelectorAll('.tab-content').forEach(c => c.classList.remove('active'));
      document.querySelector('[data-tab="repeater"]').classList.add('active');
      document.getElementById('tab-repeater').classList.add('active');
    });
}

// -- Repeater Send -----------------------------------------------------------
document.getElementById('rep-send').addEventListener('click', () => {
  const method = document.getElementById('rep-method').value;
  const url = document.getElementById('rep-url').value;
  const headersText = document.getElementById('rep-headers').value;
  const body = document.getElementById('rep-body').value;

  const headers = {};
  headersText.split('\n').forEach(line => {
    const idx = line.indexOf(':');
    if (idx > 0) {
      headers[line.substring(0, idx).trim()] = line.substring(idx + 1).trim();
    }
  });

  document.getElementById('rep-status').textContent = 'Sending...';
  document.getElementById('rep-status').style.background = 'var(--bg-elevated)';

  fetch('/api/repeat', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ method, url, headers, body }),
  })
    .then(r => r.json())
    .then(res => {
      if (res.error) {
        document.getElementById('rep-status').textContent = 'Error: ' + res.error;
        document.getElementById('rep-status').style.background = 'rgba(248,113,113,0.15)';
        return;
      }

      const statusColor = res.status_code < 300 ? 'var(--green)'
        : res.status_code < 400 ? 'var(--blue)'
        : res.status_code < 500 ? 'var(--orange)' : 'var(--red)';

      document.getElementById('rep-status').textContent = 'Status: ' + res.status_code;
      document.getElementById('rep-status').style.background = 'var(--bg-elevated)';
      document.getElementById('rep-status').style.color = statusColor;

      const resHeaders = Object.entries(res.headers || {})
        .map(([k, v]) => k + ': ' + v)
        .join('\n');
      document.getElementById('rep-res-headers').textContent = resHeaders;

      let resBody = res.body || '';
      try {
        resBody = JSON.stringify(JSON.parse(resBody), null, 2);
      } catch {}
      document.getElementById('rep-res-body').textContent = resBody;
    })
    .catch(err => {
      document.getElementById('rep-status').textContent = 'Network error: ' + err.message;
    });
});

// -- Decoder -----------------------------------------------------------------
function doDecode(type) {
  const input = document.getElementById('dec-input').value;
  fetch('/api/decode', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ input, type }),
  })
    .then(r => r.json())
    .then(res => {
      document.getElementById('dec-output').value = res.result || '';
    });
}

// -- Utility -----------------------------------------------------------------
function escapeHtml(str) {
  const div = document.createElement('div');
  div.textContent = str;
  return div.innerHTML;
}
