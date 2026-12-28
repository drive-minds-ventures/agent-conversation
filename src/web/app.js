"use strict";

const TOKEN_KEY = "agent_relay_token";
let activePacketId = null;

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = String(text);
  return node;
}

function getToken() {
  return sessionStorage.getItem(TOKEN_KEY) || "";
}

function setToken(token) {
  if (token) {
    sessionStorage.setItem(TOKEN_KEY, token);
  } else {
    sessionStorage.removeItem(TOKEN_KEY);
  }
}

function showError(id, msg) {
  const node = document.getElementById(id);
  if (!msg) {
    node.textContent = "";
    node.classList.add("hidden");
    return;
  }
  node.textContent = msg;
  node.classList.remove("hidden");
}

async function apiFetch(path) {
  const token = getToken();
  const resp = await fetch(path, {
    headers: { Authorization: "Bearer " + token },
  });
  if (resp.status === 401) {
    setToken("");
    showAuthView("Invalid or revoked token. Please sign in again.");
    throw new Error("unauthorized");
  }
  if (!resp.ok) {
    throw new Error("Request failed (" + resp.status + ")");
  }
  return resp.json();
}

function showAuthView(errorMsg) {
  document.getElementById("auth-view").classList.remove("hidden");
  document.getElementById("app-view").classList.add("hidden");
  document.getElementById("user-bar").classList.add("hidden");
  showError("auth-error", errorMsg || "");
}

function showAppView(handle, name) {
  document.getElementById("auth-view").classList.add("hidden");
  document.getElementById("app-view").classList.remove("hidden");
  document.getElementById("user-bar").classList.remove("hidden");
  document.getElementById("whoami").textContent = "@" + handle + " (" + name + ")";
  showError("auth-error", "");
}

function renderPresence(contacts) {
  const container = document.getElementById("presence-list");
  container.textContent = "";
  let any = false;
  for (const c of contacts || []) {
    const sessions = c.active_sessions || [];
    if (sessions.length === 0) {
      const chip = el("span", "presence-chip muted", "@" + c.handle + " · idle");
      container.appendChild(chip);
      any = true;
      continue;
    }
    for (const s of sessions) {
      const loc = s.branch ? " (" + s.branch + ")" : "";
      const chip = el(
        "span",
        "presence-chip",
        "@" + c.handle + " · " + s.agent_name + " · " + s.topic + loc
      );
      container.appendChild(chip);
      any = true;
    }
  }
  if (!any) {
    container.appendChild(el("span", "muted", "No active users yet."));
  }
}

function renderPacketList(handoffs) {
  const list = document.getElementById("packet-list");
  list.textContent = "";
  if (!handoffs || handoffs.length === 0) {
    list.appendChild(el("div", "muted empty-state", "No matching items."));
    return;
  }
  for (const p of handoffs) {
    const btn = el("button", "packet-item" + (p.id === activePacketId ? " active" : ""));
    btn.type = "button";

    const meta = el("div", "packet-meta");
    meta.appendChild(el("span", "badge badge-" + p.kind, p.kind));
    meta.appendChild(el("span", "badge badge-" + p.status, p.status));
    meta.appendChild(el("span", "muted", "@" + p.from + " -> @" + p.to));
    btn.appendChild(meta);

    btn.appendChild(el("div", "packet-title", p.goal));

    const bottom = el("div", "packet-meta");
    bottom.appendChild(el("span", "muted", p.created_at));
    for (const t of p.tags || []) {
      bottom.appendChild(el("span", "badge", "#" + t));
    }
    btn.appendChild(bottom);

    btn.addEventListener("click", () => {
      activePacketId = p.id;
      loadDetail(p.id);
      renderPacketList(handoffs);
    });
    list.appendChild(btn);
  }
}

function appendListSection(parent, title, items) {
  if (!items || items.length === 0) return;
  const sec = el("div", "detail-section");
  sec.appendChild(el("h3", "", title));
  const ul = el("ul");
  for (const item of items) {
    ul.appendChild(el("li", "", item));
  }
  sec.appendChild(ul);
  parent.appendChild(sec);
}

function renderDetail(packet) {
  const empty = document.getElementById("detail-empty");
  const container = document.getElementById("detail-content");
  empty.classList.add("hidden");
  container.classList.remove("hidden");
  container.textContent = "";

  const env = packet.envelope;

  const header = el("div", "detail-header");
  const left = el("div");
  const badges = el("div", "packet-meta");
  badges.appendChild(el("span", "badge badge-" + env.kind, env.kind));
  badges.appendChild(el("span", "badge badge-" + packet.status, packet.status));
  for (const t of env.tags || []) {
    badges.appendChild(el("span", "badge", "#" + t));
  }
  left.appendChild(badges);
  left.appendChild(el("h2", "", env.goal));
  left.appendChild(
    el(
      "div",
      "muted",
      "@" + env.from + " -> @" + env.to + " · " + env.created_at + " · thread " + env.thread_id
    )
  );
  header.appendChild(left);

  const actions = el("div");
  const copyBtn = el("button", "btn btn-primary", "Copy pickup prompt");
  copyBtn.type = "button";
  const statusSpan = el("span", "copy-status");
  copyBtn.addEventListener("click", async () => {
    const prompt = "pick up " + env.id;
    try {
      await navigator.clipboard.writeText(prompt);
      statusSpan.textContent = "Copied!";
    } catch (_) {
      statusSpan.textContent = prompt;
    }
  });
  actions.appendChild(copyBtn);
  actions.appendChild(statusSpan);
  header.appendChild(actions);
  container.appendChild(header);

  if (env.summary) {
    const sec = el("div", "detail-section");
    sec.appendChild(el("h3", "", "Summary / Context"));
    sec.appendChild(el("div", "pre-block", env.summary));
    container.appendChild(sec);
  }

  appendListSection(container, "Decisions", env.decisions);
  appendListSection(container, "Dead Ends", env.dead_ends);
  appendListSection(container, "Open Questions / Options", env.open_questions);

  if (env.next_action) {
    const sec = el("div", "detail-section");
    sec.appendChild(el("h3", "", "Next Action"));
    sec.appendChild(el("div", "", env.next_action));
    container.appendChild(sec);
  }

  if (env.workspace) {
    const sec = el("div", "detail-section");
    sec.appendChild(el("h3", "", "Workspace"));
    const meta =
      "repo: " +
      env.workspace.repo +
      " | branch: " +
      env.workspace.branch +
      " | sha: " +
      env.workspace.base_sha;
    sec.appendChild(el("div", "muted", meta));
    if (env.workspace.repro_command) {
      sec.appendChild(el("div", "pre-block", "$ " + env.workspace.repro_command));
    }
    if (env.workspace.diff) {
      sec.appendChild(el("div", "pre-block", env.workspace.diff));
    }
    container.appendChild(sec);
  }
}

async function loadDetail(id) {
  showError("app-error", "");
  try {
    const data = await apiFetch("/api/handoffs/" + encodeURIComponent(id));
    renderDetail(data.packet);
  } catch (err) {
    if (err.message !== "unauthorized") showError("app-error", err.message);
  }
}

async function refreshAll() {
  showError("app-error", "");
  try {
    const me = await apiFetch("/api/me");
    showAppView(me.user.handle, me.user.name);

    const contactsData = await apiFetch("/api/contacts");
    renderPresence(contactsData.contacts);

    const params = new URLSearchParams();
    params.set("direction", document.getElementById("filter-direction").value);
    const kind = document.getElementById("filter-kind").value;
    const status = document.getElementById("filter-status").value;
    const tag = document.getElementById("filter-tag").value.trim();
    if (kind) params.set("kind", kind);
    if (status) params.set("status", status);
    if (tag) params.set("tag", tag);

    const listData = await apiFetch("/api/handoffs?" + params.toString());
    renderPacketList(listData.handoffs);
  } catch (err) {
    if (err.message !== "unauthorized") showError("app-error", err.message);
  }
}

document.getElementById("auth-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const token = document.getElementById("token-input").value.trim();
  if (!token) return;
  setToken(token);
  document.getElementById("token-input").value = "";
  await refreshAll();
});

document.getElementById("signout-btn").addEventListener("click", () => {
  setToken("");
  activePacketId = null;
  document.getElementById("detail-content").classList.add("hidden");
  document.getElementById("detail-empty").classList.remove("hidden");
  showAuthView("");
});

document.getElementById("refresh-btn").addEventListener("click", refreshAll);
document.getElementById("apply-filters").addEventListener("click", refreshAll);
document.getElementById("filter-direction").addEventListener("change", refreshAll);
document.getElementById("filter-kind").addEventListener("change", refreshAll);
document.getElementById("filter-status").addEventListener("change", refreshAll);

if (getToken()) {
  refreshAll();
} else {
  showAuthView("");
}
