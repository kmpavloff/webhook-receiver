const list = document.querySelector("#list");
const state = document.querySelector("#state");
const search = document.querySelector("#search");
const refresh = document.querySelector("#refresh");
const pageSize = document.querySelector("#page-size");
const prev = document.querySelector("#prev");
const next = document.querySelector("#next");
const pageInfo = document.querySelector("#page-info");

let timer;
let page = 1;
let totalPages = 1;

async function loadRequests() {
  const query = new URLSearchParams();
  if (search.value.trim()) {
    query.set("q", search.value.trim());
  }
  query.set("page", String(page));
  query.set("page_size", pageSize.value);

  state.textContent = "Загрузка...";
  list.replaceChildren();
  updatePagination();

  try {
    const response = await fetch(`/api/requests?${query.toString()}`);
    if (!response.ok) {
      throw new Error(`HTTP ${response.status}`);
    }

    const result = await response.json();
    const items = result.items || [];
    page = result.page || page;
    totalPages = result.total_pages || 1;
    state.textContent = "";
    updatePagination(result.total || 0);

    if (!items.length) {
      state.textContent = "Запросы не найдены.";
      return;
    }

    for (const item of items) {
      list.appendChild(renderItem(item));
    }
  } catch (error) {
    state.textContent = `Ошибка загрузки: ${error.message}`;
  }
}

function renderItem(item) {
  const fragment = document.createDocumentFragment();
  const row = document.createElement("tr");
  const detailRow = document.createElement("tr");

  const statusClass = item.response_code >= 500 ? "err" : "ok";
  const query = item.query ? `?${item.query}` : "";
  const url = item.path + query;
  const requestId = getHeader(item.headers, "X-Wh-Request-Id") || "";
  const bodyPreview = compactBody(item.body || "");
  const detailsId = `details-${item.id}`;

  row.className = "request-row";
  row.innerHTML = `
    <td class="time">${escapeHTML(formatTime(item.received_at))}</td>
    <td><span class="status ${statusClass}">${escapeHTML(String(item.response_code))}</span></td>
    <td class="path">${escapeHTML(item.method)} ${escapeHTML(url)}</td>
    <td class="mono request-id">${escapeHTML(requestId || "-")}</td>
    <td class="body-preview">${escapeHTML(bodyPreview || "-")}</td>
    <td class="actions"><button type="button" aria-expanded="false" aria-controls="${detailsId}">Детали</button></td>
  `;

  detailRow.id = detailsId;
  detailRow.className = "detail-row";
  detailRow.hidden = true;
  detailRow.innerHTML = `
    <td colspan="6">
      <pre>${escapeHTML(formatHTTPRequest(item))}</pre>
    </td>
  `;

  const button = row.querySelector("button");
  button.addEventListener("click", () => {
    const expanded = button.getAttribute("aria-expanded") === "true";
    button.setAttribute("aria-expanded", String(!expanded));
    button.textContent = expanded ? "Детали" : "Скрыть";
    detailRow.hidden = expanded;
  });

  fragment.appendChild(row);
  fragment.appendChild(detailRow);
  return fragment;
}

function formatHTTPRequest(item) {
  const query = item.query ? `?${item.query}` : "";
  const lines = [`${item.method} ${item.path}${query} HTTP/1.1`];
  const headers = item.headers || {};
  const names = Object.keys(headers).sort((left, right) => left.localeCompare(right));

  for (const name of names) {
    const values = Array.isArray(headers[name]) ? headers[name] : [headers[name]];
    for (const value of values) {
      lines.push(`${name}: ${value}`);
    }
  }

  lines.push("");
  lines.push(item.body || "");
  lines.push("");
  lines.push(`Response: ${item.response_code} ${String(item.response_body || "").trim()}`);
  return lines.join("\n");
}

function getHeader(headers, name) {
  const normalized = name.toLowerCase();
  for (const [key, value] of Object.entries(headers || {})) {
    if (key.toLowerCase() === normalized) {
      return Array.isArray(value) ? value.join(", ") : String(value);
    }
  }
  return "";
}

function compactBody(body) {
  return body.replace(/\s+/g, " ").trim().slice(0, 140);
}

function updatePagination(total = null) {
  const suffix = total === null ? "" : `, всего ${total}`;
  pageInfo.textContent = `Страница ${page} из ${totalPages}${suffix}`;
  prev.disabled = page <= 1;
  next.disabled = page >= totalPages;
}

function formatTime(value) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return date.toLocaleString();
}

function escapeHTML(value) {
  return value.replace(/[&<>"']/g, (char) => ({
    "&": "&amp;",
    "<": "&lt;",
    ">": "&gt;",
    "\"": "&quot;",
    "'": "&#039;",
  }[char]));
}

search.addEventListener("input", () => {
  clearTimeout(timer);
  timer = setTimeout(() => {
    page = 1;
    loadRequests();
  }, 250);
});
refresh.addEventListener("click", loadRequests);
pageSize.addEventListener("change", () => {
  page = 1;
  loadRequests();
});
prev.addEventListener("click", () => {
  if (page > 1) {
    page -= 1;
    loadRequests();
  }
});
next.addEventListener("click", () => {
  if (page < totalPages) {
    page += 1;
    loadRequests();
  }
});

loadRequests();
