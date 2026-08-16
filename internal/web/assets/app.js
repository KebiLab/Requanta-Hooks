"use strict";

const state = {
  inboxes: [],
  activeInbox: null,
  events: [],
  selectedEvent: null,
  stream: null,
};

const elements = {
  serviceState: document.querySelector("#service-state"),
  streamState: document.querySelector("#stream-state"),
  inboxCount: document.querySelector("#inbox-count"),
  inboxList: document.querySelector("#inbox-list"),
  welcomeView: document.querySelector("#welcome-view"),
  inboxView: document.querySelector("#inbox-view"),
  activeInboxName: document.querySelector("#active-inbox-name"),
  endpointURL: document.querySelector("#endpoint-url"),
  eventList: document.querySelector("#event-list"),
  detailEmpty: document.querySelector("#detail-empty"),
  detailContent: document.querySelector("#detail-content"),
  detailMethod: document.querySelector("#detail-method"),
  detailPath: document.querySelector("#detail-path"),
  detailTime: document.querySelector("#detail-time"),
  detailSource: document.querySelector("#detail-source"),
  detailSize: document.querySelector("#detail-size"),
  detailReplays: document.querySelector("#detail-replays"),
  detailBody: document.querySelector("#detail-body code"),
  bodyEncoding: document.querySelector("#body-encoding"),
  headerCount: document.querySelector("#header-count"),
  detailHeaders: document.querySelector("#detail-headers"),
  replayHistory: document.querySelector("#replay-history"),
  replayForm: document.querySelector("#replay-form"),
  replayURL: document.querySelector("#replay-url"),
  dialog: document.querySelector("#inbox-dialog"),
  inboxForm: document.querySelector("#inbox-form"),
  inboxName: document.querySelector("#inbox-name"),
  toast: document.querySelector("#toast"),
};

class APIError extends Error {
  constructor(message, status, data) {
    super(message);
    this.status = status;
    this.data = data;
  }
}

async function request(path, options = {}) {
  const response = await fetch(path, {
    ...options,
    headers: {
      ...(options.body ? { "Content-Type": "application/json" } : {}),
      ...(options.headers || {}),
    },
  });
  const contentType = response.headers.get("content-type") || "";
  const data = response.status === 204
    ? null
    : contentType.includes("application/json")
      ? await response.json()
      : await response.text();
  if (!response.ok) {
    const message = data?.error?.message || `Request failed with status ${response.status}`;
    throw new APIError(message, response.status, data);
  }
  return data;
}

async function loadApplication() {
  bindActions();
  await checkHealth();
  try {
    const data = await request("/api/inboxes");
    state.inboxes = data.inboxes || [];
    renderInboxes();
    if (state.inboxes.length > 0) {
      const preferredID = localStorage.getItem("requanta.activeInbox");
      const preferred = state.inboxes.find((inbox) => inbox.id === preferredID) || state.inboxes[0];
      await selectInbox(preferred.id);
    } else {
      showWelcome();
    }
  } catch (error) {
    showToast(error.message, true);
    showWelcome();
  }
  window.setInterval(checkHealth, 30000);
}

function bindActions() {
  document.querySelector("#new-inbox-button").addEventListener("click", openInboxDialog);
  document.querySelector("#welcome-create-button").addEventListener("click", openInboxDialog);
  document.querySelector("#cancel-dialog-button").addEventListener("click", closeInboxDialog);
  document.querySelector("#copy-endpoint-button").addEventListener("click", copyEndpoint);
  document.querySelector("#copy-curl-button").addEventListener("click", copyCurl);
  document.querySelector("#copy-event-button").addEventListener("click", copySelectedEvent);
  document.querySelector("#delete-inbox-button").addEventListener("click", deleteActiveInbox);
  elements.inboxForm.addEventListener("submit", createInbox);
  elements.replayForm.addEventListener("submit", replaySelectedEvent);
  elements.inboxList.addEventListener("click", (event) => {
    const item = event.target.closest("[data-inbox-id]");
    if (item) selectInbox(item.dataset.inboxId);
  });
  elements.eventList.addEventListener("click", (event) => {
    const item = event.target.closest("[data-event-id]");
    if (item) selectEvent(item.dataset.eventId);
  });
  elements.dialog.addEventListener("click", (event) => {
    if (event.target === elements.dialog) closeInboxDialog();
  });
}

async function checkHealth() {
  try {
    await request("/api/health");
    setStatus(elements.serviceState, "Online", "is-online");
  } catch {
    setStatus(elements.serviceState, "Offline", "is-offline");
  }
}

function renderInboxes() {
  elements.inboxCount.textContent = String(state.inboxes.length);
  if (state.inboxes.length === 0) {
    elements.inboxList.innerHTML = '<div class="sidebar-empty">No inboxes yet.</div>';
    return;
  }
  elements.inboxList.innerHTML = state.inboxes.map((inbox) => {
    const active = state.activeInbox?.id === inbox.id ? " is-active" : "";
    return `
      <button class="inbox-item${active}" type="button" data-inbox-id="${escapeHTML(inbox.id)}">
        <span class="inbox-item-dot" aria-hidden="true"></span>
        <span class="inbox-item-copy">
          <strong>${escapeHTML(inbox.name)}</strong>
          <small>${escapeHTML(inbox.token.slice(0, 12))}…</small>
        </span>
        <span class="event-count">${Number(inbox.event_count || 0)}</span>
      </button>`;
  }).join("");
}

async function selectInbox(id) {
  const inbox = state.inboxes.find((item) => item.id === id);
  if (!inbox) return;
  state.activeInbox = inbox;
  state.selectedEvent = null;
  state.events = [];
  localStorage.setItem("requanta.activeInbox", inbox.id);
  renderInboxes();
  showInbox();
  elements.activeInboxName.textContent = inbox.name;
  elements.endpointURL.textContent = inbox.endpoint_url;
  renderEvents();
  renderEventDetail();
  connectStream();
  try {
    const data = await request(`/api/inboxes/${encodeURIComponent(id)}/events?limit=200`);
    if (state.activeInbox?.id !== id) return;
    state.events = data.events || [];
    renderEvents();
    if (state.events.length > 0) selectEvent(state.events[0].id);
  } catch (error) {
    showToast(error.message, true);
  }
}

function selectEvent(id) {
  state.selectedEvent = state.events.find((event) => event.id === id) || null;
  renderEvents();
  renderEventDetail();
}

function renderEvents() {
  if (!state.activeInbox) return;
  if (state.events.length === 0) {
    elements.eventList.innerHTML = `
      <div class="event-empty">
        <div><strong>Listening for requests</strong><p>Send any HTTP request to the receiving URL above. It will appear here instantly.</p></div>
      </div>`;
    return;
  }
  elements.eventList.innerHTML = state.events.map((event) => {
    const active = state.selectedEvent?.id === event.id ? " is-active" : "";
    const path = event.query ? `${event.path}?${event.query}` : event.path;
    return `
      <button class="event-item${active}" type="button" data-event-id="${escapeHTML(event.id)}">
        <span class="method-chip ${methodClass(event.method)}">${escapeHTML(event.method)}</span>
        <span class="event-item-main">
          <strong>${escapeHTML(path)}</strong>
          <small>${escapeHTML(event.source_ip || "unknown source")}</small>
        </span>
        <span class="event-item-side">
          <span>${formatBytes(event.size)}</span>
          <time datetime="${escapeHTML(event.received_at)}">${relativeTime(event.received_at)}</time>
        </span>
      </button>`;
  }).join("");
}

function renderEventDetail() {
  const event = state.selectedEvent;
  elements.detailEmpty.classList.toggle("is-hidden", Boolean(event));
  elements.detailContent.classList.toggle("is-hidden", !event);
  if (!event) return;

  const fullPath = event.query ? `${event.path}?${event.query}` : event.path;
  elements.detailMethod.textContent = event.method;
  elements.detailPath.textContent = fullPath;
  elements.detailTime.textContent = `${formatDate(event.received_at)} · event ${event.id}`;
  elements.detailSource.textContent = event.source_ip || "Unknown";
  elements.detailSize.textContent = formatBytes(event.size);
  elements.detailReplays.textContent = String((event.replays || []).length);
  elements.bodyEncoding.textContent = (event.body_encoding || "utf-8").toUpperCase();
  elements.detailBody.textContent = formatBody(event);

  const headers = Object.entries(event.headers || {}).sort(([left], [right]) => left.localeCompare(right));
  elements.headerCount.textContent = `${headers.length} ${headers.length === 1 ? "field" : "fields"}`;
  elements.detailHeaders.innerHTML = headers.length > 0
    ? headers.map(([key, values]) => `
        <dl class="header-row">
          <dt>${escapeHTML(key)}</dt>
          <dd>${escapeHTML((values || []).join(", "))}</dd>
        </dl>`).join("")
    : '<dl class="header-row"><dt>—</dt><dd>No headers captured</dd></dl>';

  renderReplayHistory(event.replays || []);
}

function renderReplayHistory(replays) {
  if (replays.length === 0) {
    elements.replayHistory.innerHTML = "";
    return;
  }
  elements.replayHistory.innerHTML = [...replays].reverse().map((attempt) => {
    const failed = Boolean(attempt.error);
    const outcome = failed ? "ERR" : String(attempt.status_code || "—");
    const title = failed ? attempt.error : attempt.target_url;
    return `
      <div class="replay-attempt${failed ? " is-error" : ""}" title="${escapeHTML(title)}">
        <strong>${escapeHTML(outcome)}</strong>
        <span>${escapeHTML(attempt.target_url)}</span>
        <time>${Number(attempt.duration_ms || 0)} ms</time>
      </div>`;
  }).join("");
}

function connectStream() {
  if (state.stream) state.stream.close();
  if (!state.activeInbox) return;
  const inboxID = state.activeInbox.id;
  setStatus(elements.streamState, "Connecting", "");
  const stream = new EventSource(`/api/inboxes/${encodeURIComponent(inboxID)}/stream`);
  state.stream = stream;

  stream.addEventListener("open", () => setStatus(elements.streamState, "Live", "is-live"));
  stream.addEventListener("webhook", (message) => {
    if (state.activeInbox?.id !== inboxID) return;
    const captured = JSON.parse(message.data);
    state.events = [captured, ...state.events.filter((item) => item.id !== captured.id)];
    state.activeInbox.event_count = Number(state.activeInbox.event_count || 0) + 1;
    renderInboxes();
    renderEvents();
    if (!state.selectedEvent) selectEvent(captured.id);
  });
  stream.addEventListener("error", () => {
    if (state.activeInbox?.id === inboxID) setStatus(elements.streamState, "Reconnecting", "is-offline");
  });
}

function showWelcome() {
  if (state.stream) {
    state.stream.close();
    state.stream = null;
  }
  state.activeInbox = null;
  state.selectedEvent = null;
  elements.welcomeView.classList.remove("is-hidden");
  elements.inboxView.classList.add("is-hidden");
  renderInboxes();
}

function showInbox() {
  elements.welcomeView.classList.add("is-hidden");
  elements.inboxView.classList.remove("is-hidden");
}

function openInboxDialog() {
  elements.inboxForm.reset();
  elements.dialog.showModal();
  window.setTimeout(() => elements.inboxName.focus(), 50);
}

function closeInboxDialog() {
  elements.dialog.close();
}

async function createInbox(event) {
  event.preventDefault();
  const submitButton = elements.inboxForm.querySelector('[type="submit"]');
  submitButton.disabled = true;
  try {
    const inbox = await request("/api/inboxes", {
      method: "POST",
      body: JSON.stringify({ name: elements.inboxName.value.trim() }),
    });
    state.inboxes = [inbox, ...state.inboxes];
    closeInboxDialog();
    renderInboxes();
    await selectInbox(inbox.id);
    showToast("Endpoint created");
  } catch (error) {
    showToast(error.message, true);
  } finally {
    submitButton.disabled = false;
  }
}

async function deleteActiveInbox() {
  const inbox = state.activeInbox;
  if (!inbox) return;
  if (!window.confirm(`Delete “${inbox.name}” and all of its captured requests?`)) return;
  try {
    await request(`/api/inboxes/${encodeURIComponent(inbox.id)}`, { method: "DELETE" });
    state.inboxes = state.inboxes.filter((item) => item.id !== inbox.id);
    showToast("Inbox deleted");
    renderInboxes();
    if (state.inboxes.length > 0) await selectInbox(state.inboxes[0].id);
    else showWelcome();
  } catch (error) {
    showToast(error.message, true);
  }
}

async function replaySelectedEvent(event) {
  event.preventDefault();
  if (!state.activeInbox || !state.selectedEvent) return;
  const submitButton = elements.replayForm.querySelector('button[type="submit"]');
  submitButton.disabled = true;
  submitButton.textContent = "Sending…";
  try {
    const result = await request(
      `/api/inboxes/${encodeURIComponent(state.activeInbox.id)}/events/${encodeURIComponent(state.selectedEvent.id)}/replay`,
      { method: "POST", body: JSON.stringify({ target_url: elements.replayURL.value.trim() }) },
    );
    updateEvent(result.event);
    showToast(`Replay completed with HTTP ${result.attempt.status_code}`);
  } catch (error) {
    if (error.data?.event) updateEvent(error.data.event);
    showToast(error.message, true);
  } finally {
    submitButton.disabled = false;
    submitButton.textContent = "Replay";
  }
}

function updateEvent(updated) {
  state.events = state.events.map((event) => event.id === updated.id ? updated : event);
  state.selectedEvent = updated;
  renderEvents();
  renderEventDetail();
}

async function copyEndpoint() {
  if (!state.activeInbox) return;
  await copyText(state.activeInbox.endpoint_url);
  showToast("Endpoint URL copied");
}

async function copyCurl() {
  if (!state.activeInbox) return;
  const command = `curl -X POST "${state.activeInbox.endpoint_url}" -H "Content-Type: application/json" -d '{"hello":"requanta"}'`;
  await copyText(command);
  showToast("cURL example copied");
}

async function copySelectedEvent() {
  if (!state.selectedEvent) return;
  await copyText(JSON.stringify(state.selectedEvent, null, 2));
  showToast("Event JSON copied");
}

async function copyText(value) {
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(value);
    return;
  }
  const textarea = document.createElement("textarea");
  textarea.value = value;
  textarea.style.position = "fixed";
  textarea.style.opacity = "0";
  document.body.appendChild(textarea);
  textarea.select();
  document.execCommand("copy");
  textarea.remove();
}

let toastTimeout;
function showToast(message, isError = false) {
  window.clearTimeout(toastTimeout);
  elements.toast.textContent = message;
  elements.toast.classList.toggle("is-error", isError);
  elements.toast.classList.add("is-visible");
  toastTimeout = window.setTimeout(() => elements.toast.classList.remove("is-visible"), 2800);
}

function setStatus(element, label, className) {
  element.classList.remove("is-online", "is-offline", "is-live");
  if (className) element.classList.add(className);
  element.querySelector("span").textContent = label;
}

function formatBody(event) {
  if (!event.body) return "(empty body)";
  if (event.body_encoding === "base64") return `[base64 encoded binary payload]\n${event.body}`;
  const contentType = Object.entries(event.headers || {}).find(([key]) => key.toLowerCase() === "content-type")?.[1]?.[0] || "";
  if (contentType.includes("json")) {
    try {
      return JSON.stringify(JSON.parse(event.body), null, 2);
    } catch {
      return event.body;
    }
  }
  return event.body;
}

function formatBytes(value) {
  const bytes = Number(value || 0);
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function formatDate(value) {
  const date = new Date(value);
  return new Intl.DateTimeFormat(undefined, {
    dateStyle: "medium",
    timeStyle: "medium",
  }).format(date);
}

function relativeTime(value) {
  const difference = Date.now() - new Date(value).getTime();
  if (difference < 60000) return "now";
  if (difference < 3600000) return `${Math.floor(difference / 60000)}m ago`;
  if (difference < 86400000) return `${Math.floor(difference / 3600000)}h ago`;
  return `${Math.floor(difference / 86400000)}d ago`;
}

function methodClass(method) {
  const value = String(method || "").toLowerCase();
  return ["get", "delete", "patch"].includes(value) ? `method-${value}` : "";
}

function escapeHTML(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#039;");
}

loadApplication();

