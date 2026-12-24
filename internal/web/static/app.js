const state = {
  snapshot: null,
  source: null,
  pollTimer: null,
  secret: sessionStorage.getItem("netshift.secret") || "",
  theme: localStorage.getItem("netshift.theme") || "system",
  notifications: null,
  notifyLoaded: false,
  saverDirty: false,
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
  saverExpand: document.getElementById("saver-expand"),
  saverBody: document.getElementById("saver-body"),
  saverPill: document.getElementById("saver-pill"),
  saverEnabled: document.getElementById("saver-enabled"),
  saverIfaces: document.getElementById("saver-ifaces"),
  saverInterval: document.getElementById("saver-interval"),
  saverApply: document.getElementById("saver-apply"),
  saverStatus: document.getElementById("saver-status"),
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
  renderSaver(st);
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
  }, 2800);
}

function setSwitch(input, on) {
  if (!input) return;
  input.checked = !!on;
  const label = input.parentElement && input.parentElement.querySelector("span:last-child");
  if (label) label.textContent = on ? "On" : "Off";
}

function channelStatus(channel, ok, msg) {
  const el = document.getElementById(channel + "-status");
  if (!el) return;
  el.hidden = !msg;
  el.textContent = msg || "";
  el.className = "channel-status " + (ok ? "ok" : "bad");
}

function secretValue(input, alreadySet) {
  const v = (input.value || "").trim();
  if (!v) return alreadySet ? "********" : "";
  return v;
}

function parseHeaders(text) {
  const headers = {};
  String(text || "").split(/\n/).forEach((line) => {
    const raw = line.trim();
    if (!raw) return;
    const idx = raw.indexOf(":");
    if (idx < 1) return;
    const key = raw.slice(0, idx).trim();
    const value = raw.slice(idx + 1).trim();
    if (key) headers[key] = value || "********";
  });
  return headers;
}

function formatHeaders(headers) {
  if (!headers) return "";
  return Object.keys(headers).map((k) => k + ": " + (headers[k] || "")).join("\n");
}

function fillNotifications(cfg) {
  state.notifications = cfg;
  state.notifyLoaded = true;
  setSwitch(document.getElementById("notify-master"), !!cfg.enabled);
  const events = cfg.events || {};
  document.querySelectorAll("[data-event]").forEach((box) => {
    box.checked = events[box.dataset.event] !== false;
  });

  const discord = cfg.discord || {};
  setSwitch(document.getElementById("discord-enabled"), !!discord.enabled);
  document.getElementById("discord-url").value = "";
  document.getElementById("discord-url").placeholder = discord.webhook_url_set ? "Saved webhook URL" : "https://discord.com/api/webhooks/…";
  document.getElementById("discord-url-hint").hidden = !discord.webhook_url_set;

  const telegram = cfg.telegram || {};
  setSwitch(document.getElementById("telegram-enabled"), !!telegram.enabled);
  document.getElementById("telegram-token").value = "";
  document.getElementById("telegram-token").placeholder = telegram.bot_token_set ? "Saved bot token" : "123456:ABC…";
  document.getElementById("telegram-token-hint").hidden = !telegram.bot_token_set;
  document.getElementById("telegram-chat").value = telegram.chat_id || "";

  const ntfy = cfg.ntfy || {};
  setSwitch(document.getElementById("ntfy-enabled"), !!ntfy.enabled);
  document.getElementById("ntfy-server").value = ntfy.server_url || "https://ntfy.sh";
  document.getElementById("ntfy-topic").value = ntfy.topic || "";
  document.getElementById("ntfy-token").value = "";
  document.getElementById("ntfy-token").placeholder = ntfy.token_set ? "Saved token" : "Bearer token";
  document.getElementById("ntfy-token-hint").hidden = !ntfy.token_set;
  document.getElementById("ntfy-priority").value = ntfy.priority || "";

  const webhook = cfg.webhook || {};
  setSwitch(document.getElementById("webhook-enabled"), !!webhook.enabled);
  document.getElementById("webhook-url").value = "";
  document.getElementById("webhook-url").placeholder = webhook.url_set ? "Saved webhook URL" : "https://example.com/hooks/netshift";
  document.getElementById("webhook-url-hint").hidden = !webhook.url_set;
  document.getElementById("webhook-headers").value = formatHeaders(webhook.headers);
  document.getElementById("webhook-headers-hint").hidden = !webhook.headers_set;
}

async function loadNotifications() {
  try {
    const cfg = await api("/api/v1/notifications");
    fillNotifications(cfg);
  } catch (err) {
    if (err.message !== "auth") {
      toast(err.message);
    }
  }
}

async function saveNotifications(body, okMsg) {
  const cfg = await api("/api/v1/notifications", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  fillNotifications(cfg);
  if (cfg.persist_warning && cfg.persisted === false) {
    toast(okMsg ? okMsg + ". " + cfg.persist_warning : cfg.persist_warning);
  } else if (okMsg) {
    toast(okMsg);
  }
  return cfg;
}

function channelPayload(channel) {
  const cfg = state.notifications || {};
  if (channel === "discord") {
    return {
      discord: {
        enabled: document.getElementById("discord-enabled").checked,
        webhook_url: secretValue(document.getElementById("discord-url"), cfg.discord && cfg.discord.webhook_url_set),
      },
    };
  }
  if (channel === "telegram") {
    return {
      telegram: {
        enabled: document.getElementById("telegram-enabled").checked,
        bot_token: secretValue(document.getElementById("telegram-token"), cfg.telegram && cfg.telegram.bot_token_set),
        chat_id: document.getElementById("telegram-chat").value.trim(),
      },
    };
  }
  if (channel === "ntfy") {
    return {
      ntfy: {
        enabled: document.getElementById("ntfy-enabled").checked,
        server_url: document.getElementById("ntfy-server").value.trim() || "https://ntfy.sh",
        topic: document.getElementById("ntfy-topic").value.trim(),
        token: secretValue(document.getElementById("ntfy-token"), cfg.ntfy && cfg.ntfy.token_set),
        priority: document.getElementById("ntfy-priority").value.trim(),
      },
    };
  }
  return {
    webhook: {
      enabled: document.getElementById("webhook-enabled").checked,
      url: secretValue(document.getElementById("webhook-url"), cfg.webhook && cfg.webhook.url_set),
      headers: parseHeaders(document.getElementById("webhook-headers").value),
    },
  };
}

function bindNotifications() {
  const expand = document.getElementById("notify-expand");
  const body = document.getElementById("notify-body");
  expand.addEventListener("click", () => {
    const open = body.hidden;
    body.hidden = !open;
    expand.setAttribute("aria-expanded", open ? "true" : "false");
  });

  document.querySelectorAll(".channel-tabs .tab").forEach((tab) => {
    tab.addEventListener("click", () => {
      document.querySelectorAll(".channel-tabs .tab").forEach((t) => t.classList.toggle("is-active", t === tab));
      document.querySelectorAll("[data-channel-panel]").forEach((panel) => {
        panel.classList.toggle("is-active", panel.dataset.channelPanel === tab.dataset.channel);
      });
    });
  });

  document.getElementById("notify-master").addEventListener("change", async (ev) => {
    const on = ev.target.checked;
    setSwitch(ev.target, on);
    try {
      await saveNotifications({ enabled: on }, on ? "Notifications unmuted" : "Notifications muted");
    } catch (err) {
      setSwitch(ev.target, !on);
      if (err.message !== "auth") toast(err.message);
    }
  });

  document.querySelectorAll("[data-event]").forEach((box) => {
    box.addEventListener("change", async () => {
      const events = {};
      document.querySelectorAll("[data-event]").forEach((item) => {
        events[item.dataset.event] = item.checked;
      });
      try {
        await saveNotifications({ events }, "Event triggers saved");
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
        loadNotifications();
      }
    });
  });

  ["discord", "telegram", "ntfy", "webhook"].forEach((channel) => {
    const toggle = document.getElementById(channel + "-enabled");
    toggle.addEventListener("change", async () => {
      setSwitch(toggle, toggle.checked);
      try {
        const body = channelPayload(channel);
        await saveNotifications(body, channel + " " + (toggle.checked ? "enabled" : "disabled"));
      } catch (err) {
        setSwitch(toggle, !toggle.checked);
        channelStatus(channel, false, err.message);
        if (err.message !== "auth") toast(err.message);
      }
    });
  });

  document.querySelectorAll("[data-save]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const channel = btn.dataset.save;
      btn.disabled = true;
      try {
        await saveNotifications(channelPayload(channel), channel + " settings saved");
        channelStatus(channel, true, "Saved");
      } catch (err) {
        channelStatus(channel, false, err.message);
        if (err.message !== "auth") toast(err.message);
      } finally {
        btn.disabled = false;
      }
    });
  });

  document.querySelectorAll("[data-test]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const channel = btn.dataset.test;
      btn.disabled = true;
      channelStatus(channel, true, "Sending test…");
      try {
        await saveNotifications(channelPayload(channel));
        const res = await api("/api/v1/notifications/test", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ channel }),
        });
        const result = (res.results || [])[0] || {};
        if (result.ok) {
          channelStatus(channel, true, "Test notification sent");
          toast(channel + " test sent");
        } else {
          channelStatus(channel, false, result.error || "Test failed");
          toast(result.error || "Test failed");
        }
      } catch (err) {
        channelStatus(channel, false, err.message);
        if (err.message !== "auth") toast(err.message);
      } finally {
        btn.disabled = false;
      }
    });
  });

  document.querySelectorAll("[data-clear]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const channel = btn.dataset.clear;
      const body = {};
      if (channel === "discord") body.discord = { webhook_url: "__clear__" };
      if (channel === "telegram") body.telegram = { bot_token: "__clear__" };
      if (channel === "ntfy") body.ntfy = { token: "__clear__" };
      if (channel === "webhook") body.webhook = { url: "__clear__" };
      try {
        await saveNotifications(body, "Saved secret cleared");
        channelStatus(channel, true, "Cleared");
      } catch (err) {
        channelStatus(channel, false, err.message);
        if (err.message !== "auth") toast(err.message);
      }
    });
  });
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
  if (!state.notifyLoaded) loadNotifications();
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
      if (!state.notifyLoaded) loadNotifications();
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

function saverConfig(st) {
  const saver = (st && st.cellular_saver) || {};
  const interfaces = Array.isArray(saver.interfaces) && saver.interfaces.length
    ? saver.interfaces
    : [st.backup_interface || ((st.interfaces || []).find((iface) => iface.role === "backup") || {}).name].filter(Boolean);
  return {
    enabled: saver.enabled != null ? !!saver.enabled : !!st.eco_standby,
    interfaces,
    interval: Number(saver.interval_seconds) || 30,
  };
}

function selectedSaverIfaces() {
  return Array.from(document.querySelectorAll("#saver-ifaces input[type=checkbox]:checked")).map((box) => box.value);
}

function renderSaver(st) {
  const cfg = saverConfig(st || {});
  if (els.saverPill) {
    els.saverPill.textContent = cfg.enabled ? "On" : "Off";
    els.saverPill.className = "pill " + (cfg.enabled ? "pill-active" : "pill-standby");
  }
  if (state.saverDirty) return;
  if (els.saverEnabled && document.activeElement !== els.saverEnabled) {
    els.saverEnabled.checked = cfg.enabled;
  }
  if (els.saverInterval && document.activeElement !== els.saverInterval) {
    els.saverInterval.value = String(cfg.interval);
  }
  if (!els.saverIfaces) return;
  const names = [];
  (st.interfaces || []).forEach((iface) => {
    if (iface && iface.name && !names.includes(iface.name)) names.push(iface.name);
  });
  cfg.interfaces.forEach((name) => {
    if (name && !names.includes(name)) names.push(name);
  });
  const selected = new Set(cfg.interfaces);
  const active = st.active || "";
  els.saverIfaces.innerHTML = names.map((name) => {
    const checked = selected.has(name) ? " checked" : "";
    const note = name === active ? " · active" : "";
    return `<label class="iface-pick"><input type="checkbox" value="${name}"${checked}> ${name}${note}</label>`;
  }).join("");
}

function saverStatus(ok, msg) {
  if (!els.saverStatus) return;
  els.saverStatus.hidden = !msg;
  els.saverStatus.textContent = msg || "";
  els.saverStatus.className = "channel-status " + (ok ? "ok" : "bad");
}

function bindSaver() {
  if (!els.saverExpand || !els.saverBody) return;
  els.saverExpand.addEventListener("click", () => {
    const open = els.saverBody.hidden;
    els.saverBody.hidden = !open;
    els.saverExpand.setAttribute("aria-expanded", open ? "true" : "false");
  });
  const markDirty = () => { state.saverDirty = true; };
  [els.saverEnabled, els.saverInterval].forEach((el) => {
    if (el) el.addEventListener("change", markDirty);
  });
  if (els.saverIfaces) {
    els.saverIfaces.addEventListener("change", markDirty);
  }
  document.querySelectorAll("[data-preset]").forEach((btn) => {
    btn.addEventListener("click", () => {
      if (els.saverInterval) els.saverInterval.value = btn.dataset.preset;
      state.saverDirty = true;
    });
  });
  if (els.saverApply) {
    els.saverApply.addEventListener("click", async () => {
      const interval = Number(els.saverInterval && els.saverInterval.value);
      if (!Number.isInteger(interval) || interval < 5 || interval > 300) {
        saverStatus(false, "Interval must be a whole number from 5 to 300 seconds");
        return;
      }
      els.saverApply.disabled = true;
      try {
        const st = await api("/api/v1/eco-standby", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            enabled: !!(els.saverEnabled && els.saverEnabled.checked),
            interfaces: selectedSaverIfaces(),
            interval_seconds: interval,
          }),
        });
        state.saverDirty = false;
        renderSaver(st);
        saverStatus(true, "Cellular Saver settings saved");
        toast("Cellular Saver settings saved");
        await refresh();
      } catch (err) {
        saverStatus(false, err.message);
        if (err.message !== "auth") toast(err.message);
      } finally {
        els.saverApply.disabled = false;
      }
    });
  }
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
    loadNotifications();
  } catch (_) {
    els.loginError.hidden = false;
  }
});

matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => {
  if (state.theme === "system") applyTheme();
});

applyTheme();
bindNotifications();
bindSaver();
startSSE();
loadNotifications();

if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/sw.js").catch(() => {});
}
