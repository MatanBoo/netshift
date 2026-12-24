const state = {
  snapshot: null,
  source: null,
  pollTimer: null,
  secret: sessionStorage.getItem("netshift.secret") || "",
  theme: localStorage.getItem("netshift.theme") || "system",
};

const els = {
  live: document.getElementById("live-pill"),
  role: document.getElementById("active-role"),
  iface: document.getElementById("active-iface"),
  mode: document.getElementById("mode-pill"),
  uptime: document.getElementById("uptime"),
  grid: document.getElementById("wan-grid"),
  history: document.getElementById("history"),
  autoDHCP: document.getElementById("auto-dhcp"),
  toast: document.getElementById("toast"),
  login: document.getElementById("login"),
  loginForm: document.getElementById("login-form"),
  loginPassword: document.getElementById("login-password"),
  loginError: document.getElementById("login-error"),
  theme: document.getElementById("theme-toggle"),
};

function applyTheme() {
  const dark = state.theme === "dark" || (state.theme === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.dataset.theme = dark ? "dark" : "light";
}

function cycleTheme() {
  state.theme = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
  localStorage.setItem("netshift.theme", state.theme);
  applyTheme();
}

function authHeaders() {
  if (!state.secret) return {};
  return { Authorization: "Bearer " + state.secret };
}

function eventsURL() {
  if (!state.secret) return "/api/v1/events";
  return "/api/v1/events?access_token=" + encodeURIComponent(state.secret);
}

async function api(path, options = {}) {
  const res = await fetch(path, {
    ...options,
    headers: { ...(options.headers || {}), ...authHeaders() },
  });
  if (res.status === 401) {
    showLogin();
    throw new Error("auth");
  }
  if (!res.ok) {
    let msg = "Request failed";
    try {
      const body = await res.json();
      if (body.error) msg = body.error;
    } catch (_) {}
    throw new Error(msg);
  }
  return res.json();
}

function showLogin() {
  if (!els.login.open) els.login.showModal();
}

function hideLogin() {
  if (els.login.open) els.login.close();
}

function healthLabel(stateName) {
  switch ((stateName || "").toLowerCase()) {
    case "up": return "Healthy";
    case "degraded": return "Degraded";
    case "down": return "Down";
    default: return "Unknown";
  }
}

function healthClass(stateName) {
  switch ((stateName || "").toLowerCase()) {
    case "up": return "pill-healthy";
    case "degraded": return "pill-degraded";
    case "down": return "pill-down";
    default: return "";
  }
}

function fmtLatency(iface) {
  if (iface.current_latency) return iface.current_latency;
  if (iface.current_latency_ms) return iface.current_latency_ms.toFixed(1) + "ms";
  return "—";
}

function sparkline(samples) {
  const w = 320;
  const h = 72;
  const pad = 6;
  if (!samples || samples.length === 0) {
    return `<svg class="spark" viewBox="0 0 ${w} ${h}" role="img" aria-label="No latency samples yet"></svg>`;
  }
  const vals = samples.map((s) => (s.success ? Number(s.latency_ms) || 0 : null));
  const nums = vals.filter((v) => v !== null);
  const rawMin = nums.length ? Math.min(...nums) : 0;
  const rawMax = nums.length ? Math.max(...nums) : 20;
  const span = Math.max(8, rawMax - rawMin);
  const min = Math.max(0, rawMin - span * 0.35);
  const max = rawMax + span * 0.35;
  const step = samples.length === 1 ? 0 : (w - pad * 2) / (samples.length - 1);
  const points = [];
  vals.forEach((v, i) => {
    const x = pad + i * step;
    if (v === null) return;
    const y = h - pad - ((v - min) / (max - min)) * (h - pad * 2);
    points.push([x, y]);
  });
  const line = points.map((p, i) => (i ? "L" : "M") + p[0].toFixed(1) + " " + p[1].toFixed(1)).join(" ");
  const area = points.length
    ? `${line} L ${points[points.length - 1][0].toFixed(1)} ${h - pad} L ${points[0][0].toFixed(1)} ${h - pad} Z`
    : "";
  const fails = vals
    .map((v, i) => {
      if (v !== null) return "";
      const x = pad + i * step;
      return `<circle cx="${x.toFixed(1)}" cy="${h - pad}" r="2.4" fill="var(--bad)"></circle>`;
    })
    .join("");
  return `<svg class="spark" viewBox="0 0 ${w} ${h}" role="img" aria-label="Recent latency">
    <path d="${area}" fill="var(--spark-fill)"></path>
    <path d="${line}" fill="none" stroke="var(--spark)" stroke-width="2.2" stroke-linejoin="round" stroke-linecap="round"></path>
    ${fails}
  </svg>`;
}

function renderWAN(iface, active) {
  const role = iface.role === "backup" ? "Backup" : "Primary";
  const duty = iface.name === active ? "Active" : "Standby";
  const dutyClass = iface.name === active ? "pill-active" : "pill-standby";
  const link = iface.link_up ? "up" : "down";
  return `<article class="card wan">
    <div class="wan-head">
      <div>
        <h2>${role}</h2>
        <div class="sub"><span>${iface.name}</span><span>link ${link}</span><span>${iface.address || "no address"}</span><span>gw ${iface.gateway || "—"}</span></div>
      </div>
      <div class="pills">
        <span class="pill ${healthClass(iface.state)}">${healthLabel(iface.state)}</span>
        <span class="pill ${dutyClass}">${duty}</span>
      </div>
    </div>
    ${sparkline(iface.samples)}
    <div class="metrics">
      <div class="metric"><span>Now</span><strong>${fmtLatency(iface)}</strong></div>
      <div class="metric"><span>Average</span><strong>${iface.avg_latency || "—"}</strong></div>
      <div class="metric"><span>p95</span><strong>${iface.p95_latency || "—"}</strong></div>
      <div class="metric"><span>Loss</span><strong>${Number(iface.loss_pct || 0).toFixed(1)}%</strong></div>
    </div>
  </article>`;
}

function renderHistory(events) {
  if (!events || events.length === 0) {
    els.history.innerHTML = `<li class="empty">No switches yet. Failover events will land here.</li>`;
    return;
  }
  els.history.innerHTML = events
    .slice()
    .reverse()
    .map((ev) => {
      const when = new Date(ev.time).toLocaleString();
      const p = ev.primary || {};
      const b = ev.backup || {};
      return `<li class="event">
        <span class="dot"></span>
        <div>
          <h3>${ev.from} → ${ev.to}</h3>
          <p>${when} · ${ev.reason || "switch"} · ${ev.mode || ""}</p>
          <div class="snap">
            <span class="pill ${healthClass(p.state)}">Primary ${healthLabel(p.state)}</span>
            <span class="pill ${healthClass(b.state)}">Backup ${healthLabel(b.state)}</span>
            <span class="pill">loss ${Number(p.loss_pct || 0).toFixed(1)}% / ${Number(b.loss_pct || 0).toFixed(1)}%</span>
          </div>
        </div>
      </li>`;
    })
    .join("");
}

function render(snapshot) {
  state.snapshot = snapshot;
  const st = snapshot.status || {};
  const role = st.active_role === "backup" ? "Backup" : "Primary";
  els.role.textContent = role;
  els.iface.textContent = st.active || "—";
  const manual = (st.mode || "").toLowerCase() === "manual";
  els.mode.textContent = manual ? "Manual Override" : "Auto";
  els.mode.className = "pill " + (manual ? "pill-degraded" : "pill-active");
  els.uptime.textContent = "Uptime " + (st.uptime || "—");
  if (els.autoDHCP && document.activeElement !== els.autoDHCP) {
    els.autoDHCP.checked = !!st.auto_dhcp;
  }
  els.grid.innerHTML = (st.interfaces || []).map((iface) => renderWAN(iface, st.active)).join("");
  renderHistory(snapshot.history || []);
}

function setLive(kind) {
  if (kind === "sse") {
    els.live.textContent = "Live";
    els.live.className = "pill pill-live";
  } else if (kind === "poll") {
    els.live.textContent = "Polling";
    els.live.className = "pill pill-poll";
  } else {
    els.live.textContent = "Connecting";
    els.live.className = "pill";
  }
}

function toast(msg) {
  els.toast.hidden = false;
  els.toast.textContent = msg;
  clearTimeout(toast._t);
  toast._t = setTimeout(() => {
    els.toast.hidden = true;
  }, 2200);
}

async function refresh() {
  const [status, history] = await Promise.all([
    api("/api/v1/status"),
    api("/api/v1/history?limit=20"),
  ]);
  render({ status, history: history.events || [] });
}

function startPolling() {
  if (state.pollTimer) return;
  setLive("poll");
  refresh().catch(() => {});
  state.pollTimer = setInterval(() => refresh().catch(() => {}), 2000);
}

function stopPolling() {
  if (!state.pollTimer) return;
  clearInterval(state.pollTimer);
  state.pollTimer = null;
}

function startSSE() {
  if (state.source) state.source.close();
  setLive("connecting");
  const es = new EventSource(eventsURL());
  state.source = es;
  es.addEventListener("snapshot", (ev) => {
    try {
      render(JSON.parse(ev.data));
      hideLogin();
      stopPolling();
      setLive("sse");
    } catch (_) {}
  });
  es.onerror = () => {
    es.close();
    state.source = null;
    startPolling();
  };
}

async function doAction(action) {
  const buttons = document.querySelectorAll("[data-action]");
  buttons.forEach((b) => (b.disabled = true));
  try {
    if (action === "auto") {
      await api("/api/v1/auto", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
      toast("Returned to automatic failover");
    } else {
      await api("/api/v1/switch", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ target: action }),
      });
      toast(action === "backup" ? "Switched to backup" : "Switched to primary");
    }
    await refresh();
  } catch (err) {
    if (err.message !== "auth") toast(err.message);
  } finally {
    buttons.forEach((b) => (b.disabled = false));
  }
}

els.theme.addEventListener("click", cycleTheme);
document.querySelectorAll("[data-action]").forEach((btn) => {
  btn.addEventListener("click", () => doAction(btn.dataset.action));
});

if (els.autoDHCP) {
  els.autoDHCP.addEventListener("change", async () => {
    const enabled = els.autoDHCP.checked;
    els.autoDHCP.disabled = true;
    try {
      await api("/api/v1/auto-dhcp", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled }),
      });
      toast(enabled ? "Auto-DHCP enabled" : "Auto-DHCP disabled");
      await refresh();
    } catch (err) {
      els.autoDHCP.checked = !enabled;
      if (err.message !== "auth") toast(err.message);
    } finally {
      els.autoDHCP.disabled = false;
    }
  });
}

els.loginForm.addEventListener("submit", async (ev) => {
  ev.preventDefault();
  state.secret = els.loginPassword.value;
  sessionStorage.setItem("netshift.secret", state.secret);
  els.loginError.hidden = true;
  try {
    await api("/api/v1/status");
    hideLogin();
    startSSE();
  } catch (_) {
    els.loginError.hidden = false;
  }
});

matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => {
  if (state.theme === "system") applyTheme();
});

applyTheme();
startSSE();

if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/sw.js").catch(() => {});
}
