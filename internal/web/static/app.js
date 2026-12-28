const state = {
  snapshot: null,
  source: null,
  pollTimer: null,
  secret: "",
  theme: localStorage.getItem("netshift.theme") || "system",
  lang: "en",
  notifications: null,
  notifyLoaded: false,
  saverDirty: false,
  capDirty: false,
  thDirty: false,
  nmDirty: false,
  metrics: null,
  metricsRange: "24h",
  chartHover: null,
  authRequired: false,
  hooksDirty: false,
  dnsDirty: false,
  historyExpanded: false,
  openChannels: {},
  doctorReport: null,
};

const els = {
  live: document.getElementById("live-pill"),
  role: document.getElementById("active-role"),
  iface: document.getElementById("active-iface"),
  mode: document.getElementById("mode-pill"),
  uptime: document.getElementById("uptime"),
  health: document.getElementById("health-pill"),
  heroPing: document.getElementById("hero-ping"),
  heroLoss: document.getElementById("hero-loss"),
  heroSwitches: document.getElementById("hero-switches"),
  historyMore: document.getElementById("history-more"),
  speedtestList: document.getElementById("speedtest-list"),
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
  logout: document.getElementById("logout-btn"),
  usageGrid: document.getElementById("usage-grid"),
  usageReset: document.getElementById("usage-reset"),
  usageResetAt: document.getElementById("usage-reset-at"),
  capExpand: document.getElementById("cap-expand"),
  capBody: document.getElementById("cap-body"),
  capPill: document.getElementById("cap-pill"),
  capEnabled: document.getElementById("cap-enabled"),
  capValue: document.getElementById("cap-value"),
  capUnit: document.getElementById("cap-unit"),
  capAction: document.getElementById("cap-action"),
  capIfaces: document.getElementById("cap-ifaces"),
  capApply: document.getElementById("cap-apply"),
  capOverride: document.getElementById("cap-override"),
  capStatus: document.getElementById("cap-status"),
  capProgress: document.getElementById("cap-progress"),
  chart: document.getElementById("history-chart"),
  chartTip: document.getElementById("chart-tooltip"),
  chartLegend: document.getElementById("chart-legend"),
  testFailover: document.getElementById("test-failover"),
  advancedExpand: document.getElementById("advanced-expand"),
  advancedBody: document.getElementById("advanced-body"),
};

function applyTheme() {
  const dark = state.theme === "dark" || (state.theme === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.dataset.theme = dark ? "dark" : "light";
}

function cycleTheme() {
  state.theme = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
  localStorage.setItem("netshift.theme", state.theme);
  applyTheme();
  drawChart();
}

function authHeaders() {
  if (!state.secret) return {};
  return { Authorization: "Bearer " + state.secret };
}

function eventsURL() {
  return "/api/v1/events";
}

async function api(path, options = {}) {
  const res = await fetch(path, {
    credentials: "same-origin",
    ...options,
    headers: { ...(options.headers || {}), ...authHeaders() },
  });
  if (res.status === 401) {
    showLogin();
    throw new Error("auth");
  }
  if (!res.ok) {
    let msg = t("requestFailed");
    try {
      const body = await res.json();
      if (body.error) msg = body.error;
    } catch (_) {}
    throw new Error(msg);
  }
  return res.json();
}

function showLogin() {
  if (els.iface) els.iface.textContent = "—";
  if (els.uptime) els.uptime.textContent = "—";
  if (els.history) els.history.innerHTML = "";
  if (els.grid) els.grid.innerHTML = "";
  if (!els.login.open) els.login.showModal();
}

function hideLogin() {
  if (els.login.open) els.login.close();
}

function healthLabel(stateName) {
  switch ((stateName || "").toLowerCase()) {
    case "up": return t("healthy");
    case "degraded": return t("degraded");
    case "down": return t("down");
    default: return t("unknown");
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

function escapeHtml(value) {
  return String(value)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function ltr(value) {
  return `<bdi dir="ltr">${escapeHtml(value)}</bdi>`;
}

function formatBytes(n) {
  n = Number(n) || 0;
  const gb = 1024 * 1024 * 1024;
  const mb = 1024 * 1024;
  const kb = 1024;
  if (n >= gb) return (n / gb).toFixed(2) + " GB";
  if (n >= mb) return (n / mb).toFixed(1) + " MB";
  if (n >= kb) return (n / kb).toFixed(0) + " KB";
  return n + " B";
}

function formatWhen(value) {
  return new Date(value).toLocaleString();
}

function sparkline(samples) {
  const w = 320;
  const h = 72;
  const pad = 6;
  if (!samples || samples.length === 0) {
    return `<svg class="spark" viewBox="0 0 ${w} ${h}" role="img" aria-label="${t("noSamples")}"></svg>`;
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
  return `<svg class="spark" viewBox="0 0 ${w} ${h}" role="img" aria-label="${t("recentLatency")}">
    <path d="${area}" fill="var(--spark-fill)"></path>
    <path d="${line}" fill="none" stroke="var(--spark)" stroke-width="2.2" stroke-linejoin="round" stroke-linecap="round"></path>
    ${fails}
  </svg>`;
}

function roleLabel(role) {
  if (role === "backup") return t("backup");
  if (role === "standby") return t("standby");
  return t("primary");
}

function speedtestLine(st, name) {
  const results = (st.speedtest && st.speedtest.results) || {};
  const res = results[name];
  if (st.speedtest && st.speedtest.running && (!res || res.running)) {
    return `<p class="muted speed-line">${t("speedtestRunning")}</p>`;
  }
  if (!res) return "";
  const warn = res.warning ? `<span class="muted">${escapeHtml(res.warning)}</span>` : "";
  return `<p class="speed-line"><bdi>${t("download")} ${ltr(Number(res.download_mbps || 0).toFixed(1) + " Mbps")}</bdi> · <bdi>${t("upload")} ${ltr(Number(res.upload_mbps || 0).toFixed(1) + " Mbps")}</bdi> · <bdi>${t("ping")} ${ltr(Number(res.ping_ms || 0).toFixed(1) + " ms")}</bdi> ${warn}</p>`;
}

function renderWAN(iface, active, st) {
  const role = roleLabel(iface.role);
  const duty = iface.name === active ? t("active") : t("standby");
  const dutyClass = iface.name === active ? "pill-active" : "pill-standby";
  const link = iface.link_up ? "up" : "down";
  const cellular = iface.cellular ? `<span class="pill pill-cellular">${t("cellular")}</span>` : "";
  const saverOn = ((st.cellular_saver && st.cellular_saver.interfaces) || []).includes(iface.name);
  const capOn = ((st.data_cap && st.data_cap.interfaces) || []).includes(iface.name);
  const testing = st.speedtest && st.speedtest.running;
  return `<article class="card wan" data-iface="${escapeHtml(iface.name)}">
    <div class="wan-head">
      <div>
        <h2>${role} · ${t("priority")} ${ltr(String(iface.priority || ""))}</h2>
        <div class="sub"><span>${ltr(iface.name)}</span><span>${t("link")} ${link}</span><span>${iface.address ? ltr(iface.address) : t("noAddress")}</span><span>${t("gw")} ${iface.gateway ? ltr(iface.gateway) : "—"}</span><span>${t("metric")} ${ltr(String(iface.metric || "—"))}</span></div>
      </div>
      <div class="pills">
        <span class="pill ${healthClass(iface.state)}">${healthLabel(iface.state)}</span>
        <span class="pill ${dutyClass}">${duty}</span>
        ${cellular}
      </div>
    </div>
    ${sparkline(iface.samples)}
    <div class="metrics">
      <div class="metric"><span>${t("now")}</span><strong>${ltr(fmtLatency(iface))}</strong></div>
      <div class="metric"><span>${t("average")}</span><strong>${ltr(iface.avg_latency || "—")}</strong></div>
      <div class="metric"><span>${t("p95")}</span><strong>${ltr(iface.p95_latency || "—")}</strong></div>
      <div class="metric"><span>${t("loss")}</span><strong>${ltr(Number(iface.loss_pct || 0).toFixed(1) + "%")}</strong></div>
    </div>
    <div class="usage-inline ${iface.cellular ? "is-cellular" : ""}">
      <span>${t("rx")} ${ltr(formatBytes(iface.rx_bytes))}</span>
      <span>${t("tx")} ${ltr(formatBytes(iface.tx_bytes))}</span>
      <strong>${t("total")} ${ltr(formatBytes(iface.total_bytes))}</strong>
    </div>
    ${speedtestLine(st, iface.name)}
    <div class="wan-toggles">
      <label class="check"><input type="checkbox" data-saver-iface="${escapeHtml(iface.name)}"${saverOn ? " checked" : ""}> ${t("saverIface")}</label>
      <label class="check"><input type="checkbox" data-cap-iface="${escapeHtml(iface.name)}"${capOn ? " checked" : ""}> ${t("capIface")}</label>
    </div>
    <div class="wan-actions">
      <button class="btn btn-primary" type="button" data-switch-iface="${escapeHtml(iface.name)}">${t("switchIface")}</button>
      <button class="btn" type="button" data-speedtest="${escapeHtml(iface.name)}"${testing ? " disabled" : ""}>${testing ? t("speedtestRunning") : t("speedtest")}</button>
      <button class="btn btn-ghost" type="button" data-move="up" data-iface="${escapeHtml(iface.name)}" aria-label="${t("moveUp")}">↑</button>
      <button class="btn btn-ghost" type="button" data-move="down" data-iface="${escapeHtml(iface.name)}" aria-label="${t("moveDown")}">↓</button>
    </div>
  </article>`;
}

function renderUsage(st) {
  const ifaces = st.interfaces || [];
  if (els.usageResetAt) {
    const when = st.usage && st.usage.reset_at ? formatWhen(st.usage.reset_at) : "—";
    els.usageResetAt.innerHTML = t("sinceReset") + " · " + ltr(when);
  }
  if (!els.usageGrid) return;
  els.usageGrid.innerHTML = ifaces.map((iface) => {
    const role = roleLabel(iface.role);
    return `<article class="usage-tile ${iface.cellular ? "is-cellular" : ""}">
      <div class="usage-tile-head"><strong>${role}</strong><span>${ltr(iface.name)}</span></div>
      <div class="usage-tile-total">${ltr(formatBytes(iface.total_bytes))}</div>
      <div class="muted">${t("rx")} ${ltr(formatBytes(iface.rx_bytes))} · ${t("tx")} ${ltr(formatBytes(iface.tx_bytes))}</div>
    </article>`;
  }).join("");
}

function renderHistory(events) {
  if (!events || events.length === 0) {
    els.history.innerHTML = `<li class="empty">${t("noSwitches")}</li>`;
    if (els.historyMore) els.historyMore.hidden = true;
    return;
  }
  const ordered = events.slice().reverse();
  const visible = state.historyExpanded ? ordered : ordered.slice(0, 4);
  if (els.historyMore) {
    els.historyMore.hidden = ordered.length <= 4;
    els.historyMore.textContent = state.historyExpanded ? t("showLessHistory") : t("showMoreHistory");
  }
  els.history.innerHTML = visible
    .map((ev) => {
      const when = formatWhen(ev.time);
      const p = ev.primary || {};
      const b = ev.backup || {};
      const mode = ev.mode === "test" ? t("testMode") : (ev.mode || "");
      return `<li class="event">
        <span class="dot"></span>
        <div>
          <h3>${ltr(ev.from + " → " + ev.to)}</h3>
          <p>${ltr(when)} · ${escapeHtml(ev.reason || "switch")} · ${escapeHtml(mode)}</p>
          <div class="snap">
            <span class="pill ${healthClass(p.state)}">${t("primary")} ${healthLabel(p.state)}</span>
            <span class="pill ${healthClass(b.state)}">${t("backup")} ${healthLabel(b.state)}</span>
            <span class="pill"><span>${t("loss")}</span>${ltr(Number(p.loss_pct || 0).toFixed(1) + "% / " + Number(b.loss_pct || 0).toFixed(1) + "%")}</span>
          </div>
        </div>
      </li>`;
    })
    .join("");
}

function render(snapshot) {
  state.snapshot = snapshot;
  const st = snapshot.status || {};
  const role = roleLabel(st.active_role);
  els.role.textContent = role;
  els.iface.innerHTML = ltr(st.active || "—");
  const mode = (st.mode || "").toLowerCase();
  if (mode === "manual") {
    els.mode.textContent = t("manual");
    els.mode.className = "pill pill-degraded";
  } else if (mode === "test") {
    els.mode.textContent = t("testMode");
    els.mode.className = "pill pill-degraded";
  } else {
    els.mode.textContent = t("auto");
    els.mode.className = "pill pill-active";
  }
  els.uptime.innerHTML = ltr(st.uptime || "—");
  const activeIface = (st.interfaces || []).find((iface) => iface.name === st.active) || (st.interfaces || [])[0] || {};
  if (els.heroPing) els.heroPing.innerHTML = ltr(fmtLatency(activeIface));
  if (els.heroLoss) els.heroLoss.innerHTML = ltr(Number(activeIface.loss_pct || 0).toFixed(1) + "%");
  if (els.health) {
    els.health.textContent = healthLabel(activeIface.state);
    els.health.className = "pill " + healthClass(activeIface.state);
  }
  renderHeroSwitches(st);
  if (els.autoDHCP && document.activeElement !== els.autoDHCP) {
    els.autoDHCP.checked = !!st.auto_dhcp;
  }
  if (els.testFailover) {
    const running = st.failover_test && st.failover_test.running;
    els.testFailover.disabled = !!running;
    els.testFailover.textContent = running ? t("testingFailover") : t("testFailover");
  }
  renderSaver(st);
  renderCap(st);
  renderThresholds(st);
  renderProfile(st);
  renderNetworkManager(st);
  renderNetmgrCompat(st);
  renderVPN(st);
  renderDNS(st);
  renderConntrack(st);
  renderIPv6(st);
  renderRPFilter(st);
  renderRecovery(st);
  if (state.doctorReport) renderDoctor(state.doctorReport);
  renderBalance(st);
  renderAuth(st);
  renderTrustUSB(st);
  renderUsage(st);
  els.grid.innerHTML = (st.interfaces || []).map((iface) => renderWAN(iface, st.active, st)).join("");
  renderChain(st);
  renderHooks(st);
  renderIntegrations(st);
  renderHistory(snapshot.history || []);
  renderSpeedtestList(st);
  renderCategorySummaries(st);
  renderSafeApply(st);
}

function setLive(kind) {
  if (kind === "sse") {
    els.live.textContent = t("live");
    els.live.className = "pill pill-live";
  } else if (kind === "poll") {
    els.live.textContent = t("polling");
    els.live.className = "pill pill-poll";
  } else {
    els.live.textContent = t("connecting");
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
  if (label && label !== input.nextElementSibling) label.textContent = on ? t("on") : t("off");
  const sib = input.parentElement && input.parentElement.querySelector("span:not(.switch-ui)");
  if (sib) sib.textContent = on ? t("on") : t("off");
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

const NOTIFY_CHANNELS = ["discord", "telegram", "ntfy", "slack", "email", "pushover", "gotify", "teams", "webhook"];

function setChannelOpen(channel, open) {
  const panel = document.querySelector(`[data-channel-panel="${channel}"]`);
  if (!panel) return;
  panel.hidden = !open;
  if (open) state.openChannels[channel] = true;
  else delete state.openChannels[channel];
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
  document.getElementById("discord-url").placeholder = discord.webhook_url_set ? t("savedWebhookUrl") : "https://discord.com/api/webhooks/…";
  document.getElementById("discord-url-hint").hidden = !discord.webhook_url_set;

  const telegram = cfg.telegram || {};
  setSwitch(document.getElementById("telegram-enabled"), !!telegram.enabled);
  document.getElementById("telegram-token").value = "";
  document.getElementById("telegram-token").placeholder = telegram.bot_token_set ? t("savedBotToken") : "123456:ABC…";
  document.getElementById("telegram-token-hint").hidden = !telegram.bot_token_set;
  document.getElementById("telegram-chat").value = telegram.chat_id || "";

  const ntfy = cfg.ntfy || {};
  setSwitch(document.getElementById("ntfy-enabled"), !!ntfy.enabled);
  document.getElementById("ntfy-server").value = ntfy.server_url || "https://ntfy.sh";
  document.getElementById("ntfy-topic").value = ntfy.topic || "";
  document.getElementById("ntfy-token").value = "";
  document.getElementById("ntfy-token").placeholder = ntfy.token_set ? t("savedTokenShort") : "Bearer token";
  document.getElementById("ntfy-token-hint").hidden = !ntfy.token_set;
  document.getElementById("ntfy-priority").value = ntfy.priority || "";

  const webhook = cfg.webhook || {};
  setSwitch(document.getElementById("webhook-enabled"), !!webhook.enabled);
  document.getElementById("webhook-url").value = "";
  document.getElementById("webhook-url").placeholder = webhook.url_set ? t("savedWebhookUrl") : "https://example.com/hooks/netshift";
  document.getElementById("webhook-url-hint").hidden = !webhook.url_set;
  document.getElementById("webhook-headers").value = formatHeaders(webhook.headers);
  document.getElementById("webhook-headers-hint").hidden = !webhook.headers_set;

  const slack = cfg.slack || {};
  setSwitch(document.getElementById("slack-enabled"), !!slack.enabled);
  document.getElementById("slack-url").value = "";
  document.getElementById("slack-url").placeholder = slack.webhook_url_set ? t("savedWebhookUrl") : "https://hooks.slack.com/services/…";
  document.getElementById("slack-url-hint").hidden = !slack.webhook_url_set;

  const email = cfg.email || {};
  setSwitch(document.getElementById("email-enabled"), !!email.enabled);
  if (document.activeElement !== document.getElementById("email-host")) document.getElementById("email-host").value = email.host || "";
  if (document.activeElement !== document.getElementById("email-port")) document.getElementById("email-port").value = String(email.port || 587);
  if (document.activeElement !== document.getElementById("email-username")) document.getElementById("email-username").value = email.username || "";
  document.getElementById("email-password").value = "";
  document.getElementById("email-password").placeholder = email.password_set ? t("savedPasswordShort") : "";
  document.getElementById("email-password-hint").hidden = !email.password_set;
  if (document.activeElement !== document.getElementById("email-from")) document.getElementById("email-from").value = email.from || "";
  if (document.activeElement !== document.getElementById("email-to")) document.getElementById("email-to").value = email.to || "";

  const pushover = cfg.pushover || {};
  setSwitch(document.getElementById("pushover-enabled"), !!pushover.enabled);
  document.getElementById("pushover-token").value = "";
  document.getElementById("pushover-token-hint").hidden = !pushover.api_token_set;
  document.getElementById("pushover-user").value = "";
  document.getElementById("pushover-user-hint").hidden = !pushover.user_key_set;
  if (document.activeElement !== document.getElementById("pushover-priority")) document.getElementById("pushover-priority").value = pushover.priority || "";

  const gotify = cfg.gotify || {};
  setSwitch(document.getElementById("gotify-enabled"), !!gotify.enabled);
  if (document.activeElement !== document.getElementById("gotify-server")) document.getElementById("gotify-server").value = gotify.server_url || "";
  document.getElementById("gotify-token").value = "";
  document.getElementById("gotify-token-hint").hidden = !gotify.app_token_set;
  if (document.activeElement !== document.getElementById("gotify-priority")) document.getElementById("gotify-priority").value = String(gotify.priority == null ? 5 : gotify.priority);

  const teams = cfg.teams || {};
  setSwitch(document.getElementById("teams-enabled"), !!teams.enabled);
  document.getElementById("teams-url").value = "";
  document.getElementById("teams-url").placeholder = teams.webhook_url_set ? t("savedWebhookUrl") : "https://outlook.office.com/webhook/…";
  document.getElementById("teams-url-hint").hidden = !teams.webhook_url_set;

  NOTIFY_CHANNELS.forEach((channel) => {
    const enabled = !!(cfg[channel] && cfg[channel].enabled);
    if (enabled || state.openChannels[channel]) setChannelOpen(channel, true);
  });
  renderCategorySummaries((state.snapshot && state.snapshot.status) || {});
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
  if (channel === "slack") {
    return {
      slack: {
        enabled: document.getElementById("slack-enabled").checked,
        webhook_url: secretValue(document.getElementById("slack-url"), cfg.slack && cfg.slack.webhook_url_set),
      },
    };
  }
  if (channel === "email") {
    return {
      email: {
        enabled: document.getElementById("email-enabled").checked,
        host: document.getElementById("email-host").value.trim(),
        port: Number(document.getElementById("email-port").value) || 587,
        username: document.getElementById("email-username").value.trim(),
        password: secretValue(document.getElementById("email-password"), cfg.email && cfg.email.password_set),
        from: document.getElementById("email-from").value.trim(),
        to: document.getElementById("email-to").value.trim(),
      },
    };
  }
  if (channel === "pushover") {
    return {
      pushover: {
        enabled: document.getElementById("pushover-enabled").checked,
        api_token: secretValue(document.getElementById("pushover-token"), cfg.pushover && cfg.pushover.api_token_set),
        user_key: secretValue(document.getElementById("pushover-user"), cfg.pushover && cfg.pushover.user_key_set),
        priority: document.getElementById("pushover-priority").value.trim(),
      },
    };
  }
  if (channel === "gotify") {
    return {
      gotify: {
        enabled: document.getElementById("gotify-enabled").checked,
        server_url: document.getElementById("gotify-server").value.trim(),
        app_token: secretValue(document.getElementById("gotify-token"), cfg.gotify && cfg.gotify.app_token_set),
        priority: Number(document.getElementById("gotify-priority").value) || 0,
      },
    };
  }
  if (channel === "teams") {
    return {
      teams: {
        enabled: document.getElementById("teams-enabled").checked,
        webhook_url: secretValue(document.getElementById("teams-url"), cfg.teams && cfg.teams.webhook_url_set),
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
  if (expand && body) {
    expand.addEventListener("click", () => {
      const open = body.hidden;
      body.hidden = !open;
      expand.setAttribute("aria-expanded", open ? "true" : "false");
    });
  }

  document.querySelectorAll("[data-channel-open]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const channel = btn.dataset.channelOpen;
      const panel = document.querySelector(`[data-channel-panel="${channel}"]`);
      setChannelOpen(channel, panel && panel.hidden);
    });
  });

  document.getElementById("notify-master").addEventListener("change", async (ev) => {
    const on = ev.target.checked;
    setSwitch(ev.target, on);
    try {
      await saveNotifications({ enabled: on }, on ? t("notificationsUnmuted") : t("notificationsMuted"));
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
        await saveNotifications({ events }, t("eventsSaved"));
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
        loadNotifications();
      }
    });
  });

  NOTIFY_CHANNELS.forEach((channel) => {
    const toggle = document.getElementById(channel + "-enabled");
    if (!toggle) return;
    toggle.addEventListener("change", async () => {
      setSwitch(toggle, toggle.checked);
      if (toggle.checked) setChannelOpen(channel, true);
      try {
        const body = channelPayload(channel);
        await saveNotifications(body, channel + " " + (toggle.checked ? t("enabled") : t("disabled")));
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
        await saveNotifications(channelPayload(channel), channel + " " + t("saved"));
        channelStatus(channel, true, t("saved"));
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
      channelStatus(channel, true, t("sendingTest"));
      try {
        await saveNotifications(channelPayload(channel));
        const res = await api("/api/v1/notifications/test", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ channel }),
        });
        const result = (res.results || [])[0] || {};
        if (result.ok) {
          channelStatus(channel, true, t("testSent"));
          toast(channel + " " + t("testSent"));
        } else {
          channelStatus(channel, false, result.error || t("testFailed"));
          toast(result.error || t("testFailed"));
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
      if (channel === "slack") body.slack = { webhook_url: "__clear__" };
      if (channel === "email") body.email = { password: "__clear__" };
      if (channel === "pushover") body.pushover = { api_token: "__clear__", user_key: "__clear__" };
      if (channel === "gotify") body.gotify = { app_token: "__clear__" };
      if (channel === "teams") body.teams = { webhook_url: "__clear__" };
      try {
        await saveNotifications(body, t("secretCleared"));
        channelStatus(channel, true, t("cleared"));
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
      toast(t("returnedAuto"));
    } else {
      await api("/api/v1/switch", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ target: action }),
      });
      toast(action === "backup" ? t("switchedBackup") : action === "primary" ? t("switchedPrimary") : t("switchedTo") + " " + action);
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
      toast(enabled ? t("autoDhcpOn") : t("autoDhcpOff"));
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
    els.saverPill.textContent = cfg.enabled ? t("on") : t("off");
    els.saverPill.className = "pill " + (cfg.enabled ? "pill-active" : "pill-standby");
  }
  if (state.saverDirty) return;
  if (els.saverEnabled && document.activeElement !== els.saverEnabled) {
    els.saverEnabled.checked = cfg.enabled;
  }
  if (els.saverInterval && document.activeElement !== els.saverInterval) {
    els.saverInterval.value = String(cfg.interval);
  }
  fillIfacePicks(els.saverIfaces, st, cfg.interfaces);
}

function fillIfacePicks(root, st, selectedList) {
  if (!root) return;
  const names = [];
  (st.interfaces || []).forEach((iface) => {
    if (iface && iface.name && !names.includes(iface.name)) names.push(iface.name);
  });
  (selectedList || []).forEach((name) => {
    if (name && !names.includes(name)) names.push(name);
  });
  const selected = new Set(selectedList || []);
  const active = st.active || "";
  root.innerHTML = names.map((name) => {
    const checked = selected.has(name) ? " checked" : "";
    const note = name === active ? " · " + t("activeNote") : "";
    return `<label class="iface-pick"><input type="checkbox" value="${escapeHtml(name)}"${checked}> ${escapeHtml(name)}${escapeHtml(note)}</label>`;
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
        saverStatus(false, t("intervalInvalid"));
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
        saverStatus(true, t("saverSaved"));
        toast(t("saverSaved"));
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

function renderCap(st) {
  const cap = (st && st.data_cap) || {};
  if (els.capPill) {
    els.capPill.textContent = cap.reached ? t("capReached") : (cap.enabled ? t("on") : t("off"));
    els.capPill.className = "pill " + (cap.reached ? "pill-degraded" : (cap.enabled ? "pill-active" : "pill-standby"));
  }
  if (els.capProgress) {
    if (cap.enabled) {
      els.capProgress.innerHTML = t("capUsed") + " " + ltr(formatBytes(cap.used_bytes) + " / " + formatBytes(cap.limit_bytes) + " · " + Number(cap.used_percent || 0).toFixed(1) + "%");
    } else {
      els.capProgress.textContent = "";
    }
  }
  if (els.capOverride) els.capOverride.hidden = !(cap.reached && cap.action === "pause_failover" && !cap.override);
  if (state.capDirty) return;
  if (els.capEnabled && document.activeElement !== els.capEnabled) els.capEnabled.checked = !!cap.enabled;
  if (els.capValue && document.activeElement !== els.capValue) els.capValue.value = cap.limit_value || 20;
  if (els.capUnit && document.activeElement !== els.capUnit) els.capUnit.value = cap.limit_unit || "GB";
  if (els.capAction && document.activeElement !== els.capAction) els.capAction.value = cap.action || "alert_only";
  fillIfacePicks(els.capIfaces, st || {}, cap.interfaces || []);
}

function bindCap() {
  if (!els.capExpand || !els.capBody) return;
  els.capExpand.addEventListener("click", () => {
    const open = els.capBody.hidden;
    els.capBody.hidden = !open;
    els.capExpand.setAttribute("aria-expanded", open ? "true" : "false");
  });
  const markDirty = () => { state.capDirty = true; };
  [els.capEnabled, els.capValue, els.capUnit, els.capAction, els.capIfaces].forEach((el) => {
    if (el) el.addEventListener("change", markDirty);
  });
  if (els.capApply) {
    els.capApply.addEventListener("click", async () => {
      els.capApply.disabled = true;
      try {
        const st = await api("/api/v1/data-cap", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            enabled: !!(els.capEnabled && els.capEnabled.checked),
            limit_value: Number(els.capValue && els.capValue.value),
            limit_unit: (els.capUnit && els.capUnit.value) || "GB",
            interfaces: Array.from(document.querySelectorAll("#cap-ifaces input[type=checkbox]:checked")).map((box) => box.value),
            action: (els.capAction && els.capAction.value) || "alert_only",
          }),
        });
        state.capDirty = false;
        renderCap(st);
        if (els.capStatus) {
          els.capStatus.hidden = false;
          els.capStatus.textContent = t("capSaved");
          els.capStatus.className = "channel-status ok";
        }
        toast(t("capSaved"));
        await refresh();
      } catch (err) {
        if (els.capStatus) {
          els.capStatus.hidden = false;
          els.capStatus.textContent = err.message;
          els.capStatus.className = "channel-status bad";
        }
        if (err.message !== "auth") toast(err.message);
      } finally {
        els.capApply.disabled = false;
      }
    });
  }
  if (els.capOverride) {
    els.capOverride.addEventListener("click", async () => {
      try {
        await api("/api/v1/data-cap", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ override: true }),
        });
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
      }
    });
  }
}

function profileLabel(name) {
  switch ((name || "").toLowerCase()) {
    case "gaming": return t("profileGaming");
    case "server": return t("profileServer");
    case "custom": return t("profileCustom");
    default: return t("profileBalanced");
  }
}

function profileHelp(name) {
  switch ((name || "").toLowerCase()) {
    case "gaming": return t("profileGamingHelp");
    case "server": return t("profileServerHelp");
    case "custom": return t("profileCustomHelp");
    default: return t("profileBalancedHelp");
  }
}

function renderProfile(st) {
  const profile = (st && st.profile) || {};
  const current = (profile.current || (st && st.thresholds && st.thresholds.profile) || "balanced").toLowerCase();
  const pill = document.getElementById("profile-pill");
  if (pill) {
    pill.textContent = profileLabel(current);
    pill.className = "pill " + (current === "custom" ? "pill-degraded" : "pill-active");
  }
  const grid = document.getElementById("profile-grid");
  if (!grid) return;
  const presets = profile.presets || (st && st.thresholds && st.thresholds.presets) || [];
  const cards = presets.map((p) => {
    const active = p.name === current ? " is-active" : "";
    return `<button type="button" class="profile-card${active}" data-profile="${p.name}" role="option" aria-selected="${p.name === current ? "true" : "false"}">
      <strong>${profileLabel(p.name)}</strong>
      <span class="muted">${profileHelp(p.name)}</span>
      <span class="profile-metrics">
        <span>${t("profileLatency")} <bdi>${p.latency_threshold_ms}ms</bdi></span>
        <span>${t("profileLoss")} <bdi>${p.packet_loss_threshold}%</bdi></span>
        <span>${t("profileInterval")} <bdi>${p.probe_interval}</bdi></span>
        <span>${t("profileCooldown")} <bdi>${p.cooldown}</bdi></span>
        <span>${t("profileRecovery")} <bdi>${p.recovery_window}</bdi></span>
      </span>
    </button>`;
  });
  if (current === "custom") {
    cards.push(`<div class="profile-card is-active" role="option" aria-selected="true">
      <strong>${t("profileCustom")}</strong>
      <span class="muted">${t("profileCustomHelp")}</span>
    </div>`);
  }
  grid.innerHTML = cards.join("");
}

function managerLabel(name) {
  switch (String(name || "none")) {
    case "networkmanager": return "NetworkManager";
    case "systemd-networkd": return "systemd-networkd";
    case "dhcpcd": return "dhcpcd";
    case "netplan": return "netplan";
    default: return t("netmgrOwnerNone");
  }
}

function netmgrMetaText(nm) {
  const managers = (nm && nm.detected_managers) || [];
  const detected = managers.length ? (t("netmgrManagers") + ": " + managers.map(managerLabel).join(", ")) : t("netmgrNone");
  const renderer = nm && nm.netplan_renderer ? (" · " + t("netmgrRenderer") + " " + nm.netplan_renderer) : "";
  return detected + renderer + " · " + t("nmReconcile") + " " + ((nm && nm.reconciliations) || 0);
}

function renderNetworkManager(st) {
  const nm = (st && st.network_manager) || {};
  const managers = nm.detected_managers || [];
  const show = !!(nm.detected || managers.length || nm.active || nm.mode === "enabled" || (nm.mode && nm.mode !== "auto"));
  const badge = document.getElementById("nm-badge");
  if (badge) {
    badge.hidden = !show;
    badge.textContent = t("nmBadge");
    badge.className = "pill " + (nm.active ? "pill-active" : "pill-standby");
  }
  const panel = document.getElementById("nm-panel");
  if (panel) panel.hidden = false;
  const pill = document.getElementById("nm-pill");
  if (pill) {
    pill.textContent = nm.active ? t("nmActive") : t("nmIdle");
    pill.className = "pill " + (nm.active ? "pill-active" : "pill-standby");
  }
  const mode = document.getElementById("nm-mode");
  if (mode && !state.nmDirty && document.activeElement !== mode && nm.mode) mode.value = nm.mode;
  const meta = document.getElementById("nm-meta");
  if (meta) meta.textContent = netmgrMetaText(nm);
}

function renderNetmgrCompat(st) {
  const nm = (st && st.network_manager) || {};
  const mode = (nm.mode || "auto").toLowerCase();
  document.querySelectorAll("#netmgr-modes [data-netmgr-mode]").forEach((btn) => {
    btn.classList.toggle("is-active", btn.dataset.netmgrMode === mode);
  });
  const pill = document.getElementById("netmgr-pill");
  if (pill) {
    pill.textContent = nm.active ? t("nmActive") : t("nmIdle");
    pill.className = "pill " + (nm.active ? "pill-active" : "pill-standby");
  }
  const meta = document.getElementById("netmgr-meta");
  if (meta) meta.textContent = netmgrMetaText(nm);
  const list = document.getElementById("netmgr-ifaces");
  if (!list) return;
  list.replaceChildren();
  const ifaces = nm.interfaces || [];
  if (!ifaces.length) {
    const empty = document.createElement("li");
    empty.textContent = t("netmgrNone");
    list.appendChild(empty);
    return;
  }
  ifaces.forEach((iface) => {
    const item = document.createElement("li");
    item.textContent = String(iface.name || "") + " · " + managerLabel(iface.manager);
    list.appendChild(item);
  });
}

function bindNetmgr() {
  document.querySelectorAll("#netmgr-modes [data-netmgr-mode]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      try {
        await api("/api/v1/network-manager", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ mode: btn.dataset.netmgrMode }),
        });
        toast(t("nmSaved"));
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
      }
    });
  });
}

function renderThresholds(st) {
  const th = (st && st.thresholds) || {};
  if (state.thDirty) return;
  const set = (id, value) => {
    const el = document.getElementById(id);
    if (el && document.activeElement !== el && value != null && value !== "") el.value = value;
  };
  set("th-latency", th.latency_threshold_ms);
  set("th-loss", th.packet_loss_threshold);
  set("th-interval", th.probe_interval);
  set("th-cooldown", th.cooldown);
  set("th-recovery", th.recovery_window);
}

function renderAuth(st) {
  const enabled = !!(st && ((st.auth && st.auth.enabled) || st.web_auth));
  state.authRequired = enabled;
  const pill = document.getElementById("auth-pill");
  if (pill) {
    pill.textContent = enabled ? t("on") : t("off");
    pill.className = "pill " + (enabled ? "pill-active" : "pill-standby");
  }
  const currentWrap = document.getElementById("auth-current-wrap");
  if (currentWrap) currentWrap.hidden = !enabled;
  const enableBtn = document.getElementById("auth-enable");
  const changeBtn = document.getElementById("auth-change");
  const disableBtn = document.getElementById("auth-disable");
  if (enableBtn) enableBtn.hidden = enabled;
  if (changeBtn) changeBtn.hidden = !enabled;
  if (disableBtn) disableBtn.hidden = !enabled;
  if (els.logout) els.logout.hidden = !enabled;
}

function renderTrustUSB(st) {
  const toggle = document.getElementById("trust-usb");
  if (!toggle || document.activeElement === toggle) return;
  toggle.checked = !!(st && st.trust_usb_tether);
}

function bindAdvanced() {
  if (els.advancedExpand && els.advancedBody) {
    els.advancedExpand.addEventListener("click", () => {
      const open = els.advancedBody.hidden;
      els.advancedBody.hidden = !open;
      els.advancedExpand.setAttribute("aria-expanded", open ? "true" : "false");
    });
  }
  ["th-latency", "th-loss", "th-interval", "th-cooldown", "th-recovery"].forEach((id) => {
    const el = document.getElementById(id);
    if (el) el.addEventListener("change", () => { state.thDirty = true; });
  });
  const profileGrid = document.getElementById("profile-grid");
  if (profileGrid) {
    profileGrid.addEventListener("click", async (ev) => {
      const btn = ev.target.closest("[data-profile]");
      if (!btn) return;
      const status = document.getElementById("profile-status");
      try {
        await api("/api/v1/profile", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ profile: btn.dataset.profile }),
        });
        state.thDirty = false;
        if (status) {
          status.hidden = false;
          status.dataset.i18nStatus = "profileSaved";
          status.textContent = t("profileSaved");
          status.className = "channel-status ok";
        }
        toast(t("profileSaved"));
        await refresh();
      } catch (err) {
        if (status) {
          status.hidden = false;
          delete status.dataset.i18nStatus;
          status.textContent = err.message;
          status.className = "channel-status bad";
        }
        if (err.message !== "auth") toast(err.message);
      }
    });
  }
  const nmMode = document.getElementById("nm-mode");
  if (nmMode) {
    nmMode.addEventListener("change", () => { state.nmDirty = true; });
  }
  const nmApply = document.getElementById("nm-apply");
  if (nmApply) {
    nmApply.addEventListener("click", async () => {
      const status = document.getElementById("nm-status");
      const mode = document.getElementById("nm-mode");
      nmApply.disabled = true;
      try {
        await api("/api/v1/network-manager", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ mode: mode ? mode.value : "auto" }),
        });
        state.nmDirty = false;
        if (status) {
          status.hidden = false;
          status.dataset.i18nStatus = "nmSaved";
          status.textContent = t("nmSaved");
          status.className = "channel-status ok";
        }
        toast(t("nmSaved"));
        await refresh();
      } catch (err) {
        if (status) {
          status.hidden = false;
          delete status.dataset.i18nStatus;
          status.textContent = err.message;
          status.className = "channel-status bad";
        }
        if (err.message !== "auth") toast(err.message);
      } finally {
        nmApply.disabled = false;
      }
    });
  }
  const apply = document.getElementById("th-apply");
  if (apply) {
    apply.addEventListener("click", async () => {
      apply.disabled = true;
      try {
        await api("/api/v1/thresholds", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            latency_threshold_ms: Number(document.getElementById("th-latency").value),
            packet_loss_threshold: Number(document.getElementById("th-loss").value),
            probe_interval: document.getElementById("th-interval").value.trim(),
            cooldown: document.getElementById("th-cooldown").value.trim(),
            recovery_window: document.getElementById("th-recovery").value.trim(),
          }),
        });
        state.thDirty = false;
        const status = document.getElementById("th-status");
        if (status) {
          status.hidden = false;
          status.dataset.i18nStatus = "thresholdsSaved";
          status.textContent = t("thresholdsSaved");
          status.className = "channel-status ok";
        }
        toast(t("thresholdsSaved"));
        await refresh();
        renderProfile(state.snapshot && state.snapshot.status);
      } catch (err) {
        const status = document.getElementById("th-status");
        if (status) {
          status.hidden = false;
          status.textContent = err.message;
          status.className = "channel-status bad";
        }
        if (err.message !== "auth") toast(err.message);
      } finally {
        apply.disabled = false;
      }
    });
  }

  async function authAction(action, okMsg) {
    const status = document.getElementById("auth-status");
    try {
      await api("/api/v1/auth", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          action,
          password: document.getElementById("auth-password").value,
          current_password: document.getElementById("auth-current").value,
        }),
      });
      document.getElementById("auth-password").value = "";
      document.getElementById("auth-current").value = "";
      if (status) {
        status.hidden = false;
        status.textContent = okMsg;
        status.className = "channel-status ok";
      }
      toast(okMsg);
      await refresh();
    } catch (err) {
      if (status) {
        status.hidden = false;
        status.textContent = err.message;
        status.className = "channel-status bad";
      }
      if (err.message !== "auth") toast(err.message);
    }
  }
  const enableBtn = document.getElementById("auth-enable");
  const changeBtn = document.getElementById("auth-change");
  const disableBtn = document.getElementById("auth-disable");
  if (enableBtn) enableBtn.addEventListener("click", () => authAction("enable", t("passwordEnabled")));
  if (changeBtn) changeBtn.addEventListener("click", () => authAction("change", t("passwordChanged")));
  if (disableBtn) disableBtn.addEventListener("click", () => authAction("disable", t("passwordDisabled")));
}

async function loadMetrics() {
  try {
    state.metrics = await api("/api/v1/metrics?range=" + encodeURIComponent(state.metricsRange));
    drawChart();
  } catch (err) {
    if (err.message !== "auth") toast(err.message);
  }
}

function chartColors() {
  const dark = document.documentElement.dataset.theme === "dark";
  return {
    primary: dark ? "#5eead4" : "#0f766e",
    backup: dark ? "#fbbf24" : "#c47b12",
    loss: dark ? "#fb7185" : "#d14343",
    grid: dark ? "rgba(255,255,255,0.08)" : "rgba(18,40,56,0.08)",
    ink: dark ? "#93a4b5" : "#5b6b78",
  };
}

function drawChart() {
  const canvas = els.chart;
  if (!canvas) return;
  const data = state.metrics;
  const ctx = canvas.getContext("2d");
  const dpr = window.devicePixelRatio || 1;
  const cssW = canvas.clientWidth || 960;
  const cssH = canvas.clientHeight || 280;
  canvas.width = Math.floor(cssW * dpr);
  canvas.height = Math.floor(cssH * dpr);
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, cssW, cssH);
  const colors = chartColors();
  const pad = { l: 52, r: 44, t: 16, b: 36 };
  const w = cssW - pad.l - pad.r;
  const h = cssH - pad.t - pad.b;
  ctx.strokeStyle = colors.grid;
  ctx.lineWidth = 1;
  for (let i = 0; i <= 4; i++) {
    const y = pad.t + (h * i) / 4;
    ctx.beginPath();
    ctx.moveTo(pad.l, y);
    ctx.lineTo(pad.l + w, y);
    ctx.stroke();
  }
  if (!data || !data.interfaces || !data.interfaces.length) return;
  const series = data.interfaces;
  let maxLat = 20;
  series.forEach((s) => (s.points || []).forEach((p) => {
    if (p.avg_latency_ms > maxLat) maxLat = p.avg_latency_ms;
  }));
  maxLat = Math.ceil(maxLat * 1.15);
  const points0 = (series[0] && series[0].points) || [];
  const n = Math.max(1, points0.length - 1);
  const xAt = (i, len) => pad.l + (len <= 1 ? w / 2 : (i / (len - 1)) * w);
  const yLat = (v) => pad.t + h - (Math.max(0, v) / maxLat) * h;
  const yLoss = (v) => pad.t + h - (Math.max(0, Math.min(100, v)) / 100) * h;

  series.forEach((s, idx) => {
    const pts = s.points || [];
    ctx.beginPath();
    pts.forEach((p, i) => {
      const x = xAt(i, pts.length);
      const y = yLat(p.avg_latency_ms);
      if (i) ctx.lineTo(x, y); else ctx.moveTo(x, y);
    });
    ctx.strokeStyle = idx === 0 ? colors.primary : colors.backup;
    ctx.lineWidth = 2;
    ctx.stroke();
    ctx.beginPath();
    pts.forEach((p, i) => {
      const x = xAt(i, pts.length);
      const y = yLoss(p.loss_pct);
      if (i) ctx.lineTo(x, y); else ctx.moveTo(x, y);
    });
    ctx.strokeStyle = colors.loss;
    ctx.globalAlpha = idx === 0 ? 0.35 : 0.8;
    ctx.setLineDash([4, 4]);
    ctx.stroke();
    ctx.setLineDash([]);
    ctx.globalAlpha = 1;
  });

  ctx.fillStyle = colors.ink;
  ctx.font = "12px sans-serif";
  ctx.textAlign = "left";
  ctx.fillText("0", 8, pad.t + h);
  ctx.fillText(String(maxLat) + " ms", 8, pad.t + 10);
  ctx.textAlign = "right";
  ctx.fillText("100%", cssW - 8, pad.t + 10);
  ctx.textAlign = "left";
  if (points0.length) {
    const first = new Date(points0[0].time);
    const last = new Date(points0[points0.length - 1].time);
    const axisOpts = state.metricsRange === "7d"
      ? { month: "short", day: "numeric" }
      : { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" };
    const left = first.toLocaleString([], axisOpts);
    const right = last.toLocaleString([], axisOpts);
    ctx.fillText(left, pad.l, cssH - 8);
    ctx.textAlign = "right";
    ctx.fillText(right, pad.l + w, cssH - 8);
    ctx.textAlign = "left";
  }

  if (els.chartLegend) {
    els.chartLegend.innerHTML = series.map((s, idx) => {
      const role = s.role === "backup" ? t("backup") : t("primary");
      const color = idx === 0 ? colors.primary : colors.backup;
      return `<span><i style="background:${color}"></i>${escapeHtml(role)} ${ltr(s.name)} · ${escapeHtml(t("latencyMs"))}</span>`;
    }).join("") + `<span><i class="dash"></i>${t("lossPct")}</span>`;
  }

  canvas._chart = { pad, w, h, series, maxLat, xAt, yLat };
}

function bindChart() {
  document.querySelectorAll("[data-range]").forEach((btn) => {
    btn.addEventListener("click", () => {
      state.metricsRange = btn.dataset.range;
      document.querySelectorAll("[data-range]").forEach((item) => item.classList.toggle("is-active", item === btn));
      loadMetrics();
    });
  });
  if (!els.chart) return;
  const move = (ev) => {
    const meta = els.chart._chart;
    if (!meta || !state.metrics) return;
    const rect = els.chart.getBoundingClientRect();
    const x = ev.clientX - rect.left;
    const pts = (meta.series[0] && meta.series[0].points) || [];
    if (!pts.length) return;
    let idx = Math.round(((x - meta.pad.l) / meta.w) * (pts.length - 1));
    idx = Math.max(0, Math.min(pts.length - 1, idx));
    const when = formatWhen(pts[idx].time);
    const lines = meta.series.map((s) => {
      const p = (s.points || [])[idx] || {};
      const role = s.role === "backup" ? t("backup") : t("primary");
      return `${role} ${ltr(s.name)}: ${ltr(Number(p.avg_latency_ms || 0).toFixed(1) + " ms")} · ${ltr(Number(p.loss_pct || 0).toFixed(1) + "%")}`;
    });
    els.chartTip.hidden = false;
    els.chartTip.innerHTML = `<strong>${ltr(when)}</strong><br>${lines.join("<br>")}`;
    const left = Math.min(rect.width - 220, Math.max(8, x + 12));
    els.chartTip.style.left = left + "px";
    els.chartTip.style.top = "18px";
  };
  els.chart.addEventListener("mousemove", move);
  els.chart.addEventListener("mouseleave", () => { els.chartTip.hidden = true; });
  window.addEventListener("resize", () => drawChart());
}

if (els.usageReset) {
  els.usageReset.addEventListener("click", async () => {
    els.usageReset.disabled = true;
    try {
      await api("/api/v1/usage/reset", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
      toast(t("usageResetDone"));
      await refresh();
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
    } finally {
      els.usageReset.disabled = false;
    }
  });
}

if (els.testFailover) {
  els.testFailover.addEventListener("click", async () => {
    els.testFailover.disabled = true;
    try {
      await api("/api/v1/failover/test", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ duration_seconds: 15 }),
      });
      toast(t("testStarted"));
      await refresh();
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
      els.testFailover.disabled = false;
    }
  });
}

if (els.logout) {
  els.logout.addEventListener("click", async () => {
    try {
      await fetch("/api/v1/logout", { method: "POST", credentials: "same-origin" });
    } catch (_) {}
    state.secret = "";
    try { sessionStorage.removeItem("netshift.secret"); } catch (_) {}
    if (state.source) state.source.close();
    showLogin();
  });
}

els.loginForm.addEventListener("submit", async (ev) => {
  ev.preventDefault();
  const password = els.loginPassword.value;
  els.loginError.hidden = true;
  try {
    const res = await fetch("/api/v1/login", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ password }),
    });
    if (!res.ok) throw new Error("auth");
    state.secret = "";
    try { sessionStorage.removeItem("netshift.secret"); } catch (_) {}
    hideLogin();
    startSSE();
    loadNotifications();
    loadMetrics();
  } catch (_) {
    els.loginError.hidden = false;
  }
});

matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => {
  if (state.theme === "system") applyTheme();
});

async function boot() {
  applyTheme();
  await initLanguage();
  bindNotifications();
  bindSaver();
  bindCap();
  bindAdvanced();
  bindWave2();
  bindChart();
  bindBalance();
  bindVPN();
  bindDNS();
  bindConntrack();
  bindIPv6();
  bindRPFilter();
  bindRecovery();
  bindDoctor();
  bindReliability();
  bindTrustUSB();
  bindNetmgr();
  bindLayout();
  try {
    const auth = await fetch("/api/v1/auth-status", { credentials: "same-origin" }).then((r) => r.json());
    state.authRequired = !!auth.required;
    if (auth.required && !auth.authenticated && !state.secret) {
      showLogin();
      return;
    }
  } catch (_) {}
  startSSE();
  loadNotifications();
  loadMetrics();
  setInterval(() => loadMetrics().catch(() => {}), 30000);
}

function renderHeroSwitches(st) {
  if (!els.heroSwitches) return;
  const ifaces = st.interfaces || [];
  if (!ifaces.length) return;
  els.heroSwitches.innerHTML = ifaces.map((iface) => {
    const active = iface.name === st.active ? " btn-primary" : "";
    return `<button class="btn btn-hero${active}" data-hero-switch="${escapeHtml(iface.name)}" type="button">${t("switchIface")} ${ltr(iface.name)}</button>`;
  }).join("");
}

function renderSpeedtestList(st) {
  if (!els.speedtestList) return;
  const testing = st.speedtest && st.speedtest.running;
  els.speedtestList.innerHTML = (st.interfaces || []).map((iface) => {
    return `<div class="speedtest-row">
      <div><strong>${ltr(iface.name)}</strong><div class="muted">${roleLabel(iface.role)}</div>${speedtestLine(st, iface.name)}</div>
      <button class="btn" type="button" data-speedtest="${escapeHtml(iface.name)}"${testing ? " disabled" : ""}>${testing ? t("speedtestRunning") : t("speedtest")}</button>
    </div>`;
  }).join("");
}

function renderCategorySummaries(st) {
  const ifaces = (st && st.interfaces) || [];
  const profile = ((st && st.profile && st.profile.current) || "balanced");
  const saver = saverConfig(st || {});
  const usage = formatBytes(((st && st.interfaces) || []).reduce((sum, iface) => sum + (Number(iface.total_bytes) || 0), 0));
  const notify = state.notifications || {};
  const activeChannels = NOTIFY_CHANNELS.filter((channel) => notify[channel] && notify[channel].enabled).length;
  const password = (st && st.auth && st.auth.enabled) ? t("passwordOn") : t("passwordOff");
  const nm = (st && st.network_manager && st.network_manager.mode) || "auto";
  const set = (id, text) => {
    const el = document.getElementById(id);
    if (el) el.textContent = text;
  };
  set("sum-network", t("summaryNetwork").replace("{profile}", profileLabel(profile)).replace("{count}", String(ifaces.length)));
  set("sum-cellular", t("summaryCellular").replace("{eco}", saver.enabled ? t("on") : t("off")).replace("{usage}", usage));
  set("sum-alerts", t("summaryAlerts").replace("{count}", String(activeChannels)));
  set("sum-system", t("summarySystem").replace("{password}", password).replace("{nm}", nm === "auto" ? t("nmAuto") : nm === "enabled" ? t("nmEnabled") : t("nmDisabled")));
}

function balanceModeLabel(mode) {
  switch ((mode || "off").toLowerCase()) {
    case "auto": return t("balanceAuto");
    case "on": return t("balanceOn");
    default: return t("balanceOff");
  }
}

function vpnBadge(vpn) {
  const ifaces = (vpn && vpn.interfaces) || [];
  if (!ifaces.length) return t("vpnNone");
  return ifaces.map((iface) => {
    const path = iface.path === "full-tunnel" ? t("vpnFullTunnel") : t("vpnOverlay");
    const prot = vpn.pause_ecmp && iface.path === "full-tunnel" ? " · " + t("vpnProtected") : "";
    return String(iface.name || "") + " (" + path + prot + ")";
  }).join(", ");
}

function renderVPN(st) {
  const vpn = (st && st.vpn) || {};
  const mode = (vpn.mode || "auto").toLowerCase();
  document.querySelectorAll("#vpn-modes [data-vpn-mode]").forEach((btn) => {
    btn.classList.toggle("is-active", btn.dataset.vpnMode === mode);
  });
  const pill = document.getElementById("vpn-pill");
  if (pill) {
    pill.textContent = vpnBadge(vpn);
    pill.className = "pill " + (vpn.pause_ecmp ? "pill-active" : "pill-standby");
  }
  const meta = document.getElementById("vpn-meta");
  if (meta) {
    meta.textContent = vpn.pause_ecmp ? t("vpnProtectReason") : "";
  }
}

function renderBalance(st) {
  const lb = (st && st.load_balance) || {};
  const mode = (lb.mode || "off").toLowerCase();
  document.querySelectorAll("#balance-modes [data-balance-mode]").forEach((btn) => {
    btn.classList.toggle("is-active", btn.dataset.balanceMode === mode);
  });
  const pill = document.getElementById("balance-pill");
  if (pill) {
    pill.textContent = balanceModeLabel(mode);
    pill.className = "pill " + (mode === "off" ? "pill-standby" : "pill-active");
  }
  const inline = document.getElementById("balance-inline");
  if (inline) inline.hidden = mode === "off";
  const mbps = document.getElementById("balance-mbps");
  const latency = document.getElementById("balance-latency");
  const cooldown = document.getElementById("balance-cooldown");
  const metered = document.getElementById("balance-metered");
  if (mbps && document.activeElement !== mbps) mbps.value = lb.overflow_mbps || 40;
  if (latency && document.activeElement !== latency) latency.value = lb.overflow_latency_ms || 80;
  if (cooldown && document.activeElement !== cooldown) cooldown.value = lb.cooldown_sec || 30;
  if (metered && document.activeElement !== metered) metered.checked = !!lb.allow_metered;
  const weights = document.getElementById("balance-weights");
  if (weights && document.activeElement && document.activeElement.closest && document.activeElement.closest("#balance-weights")) {
    // Keep in-progress edits.
  } else if (weights) {
    const ifaces = (st && st.interfaces) || [];
    weights.innerHTML = ifaces.map((iface) => {
      const weight = (lb.weights && lb.weights[iface.name]) || 1;
      return `<label class="balance-weight"><span>${ltr(iface.name)}</span><input type="number" min="1" step="1" data-balance-weight="${escapeHtml(iface.name)}" value="${weight}"></label>`;
    }).join("");
  }
  const live = document.getElementById("balance-live");
  if (live) {
    if (lb.splitting && (lb.hops || []).length) {
      live.textContent = t("balanceLiveSplit").replace("{links}", (lb.hops || []).map((hop) => hop.iface).join(", "));
    } else {
      live.textContent = t("balanceLiveIdle");
    }
  }
}

function setBalancePopover(open) {
  const pop = document.getElementById("balance-popover");
  const btn = document.getElementById("balance-warn");
  if (!pop || !btn) return;
  pop.hidden = !open;
  btn.setAttribute("aria-expanded", open ? "true" : "false");
}

function bindVPN() {
  document.querySelectorAll("#vpn-modes [data-vpn-mode]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      try {
        const st = await api("/api/v1/vpn", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ mode: btn.dataset.vpnMode }),
        });
        render({ status: st, history: (state.snapshot && state.snapshot.history) || [] });
        toast(t("vpnSaved"));
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
      }
    });
  });
}

function bindBalance() {
  const warn = document.getElementById("balance-warn");
  const pop = document.getElementById("balance-popover");
  if (warn && pop) {
    let openedByHover = false;
    warn.addEventListener("mouseenter", () => {
      openedByHover = true;
      setBalancePopover(true);
    });
    warn.addEventListener("focus", () => setBalancePopover(true));
    warn.addEventListener("click", (ev) => {
      ev.preventDefault();
      // A mouse click is preceded by mouseenter, which already opened the
      // popover. Toggling here would immediately hide it again.
      if (openedByHover && !pop.hidden) {
        openedByHover = false;
        setBalancePopover(true);
        return;
      }
      setBalancePopover(pop.hidden);
    });
    warn.addEventListener("mouseleave", () => {
      openedByHover = false;
      if (document.activeElement !== warn) setBalancePopover(false);
    });
    document.addEventListener("click", (ev) => {
      if (!pop.hidden && ev.target !== warn && !pop.contains(ev.target)) setBalancePopover(false);
    });
    document.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") setBalancePopover(false);
    });
  }
  document.querySelectorAll("#balance-modes [data-balance-mode]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("#balance-modes [data-balance-mode]").forEach((item) => item.classList.toggle("is-active", item === btn));
      const inline = document.getElementById("balance-inline");
      if (inline) inline.hidden = btn.dataset.balanceMode === "off";
    });
  });
  const apply = document.getElementById("balance-apply");
  if (!apply) return;
  apply.addEventListener("click", async () => {
    const active = document.querySelector("#balance-modes [data-balance-mode].is-active");
    const weights = {};
    document.querySelectorAll("[data-balance-weight]").forEach((input) => {
      const n = Number(input.value);
      weights[input.dataset.balanceWeight] = n >= 1 ? Math.floor(n) : 1;
    });
    const status = document.getElementById("balance-status");
    try {
      const st = await api("/api/v1/balance", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          mode: (active && active.dataset.balanceMode) || "off",
          allow_metered: !!(document.getElementById("balance-metered") || {}).checked,
          overflow_mbps: Number((document.getElementById("balance-mbps") || {}).value || 40),
          overflow_latency_ms: Number((document.getElementById("balance-latency") || {}).value || 80),
          cooldown_sec: Number((document.getElementById("balance-cooldown") || {}).value || 30),
          weights,
        }),
      });
      render({ status: st, history: (state.snapshot && state.snapshot.history) || [] });
      if (status) {
        status.hidden = false;
        status.textContent = t("balanceSaved");
        status.dataset.i18nStatus = "balanceSaved";
      }
    } catch (err) {
      if (status) {
        status.hidden = false;
        status.textContent = err.message || String(err);
      }
    }
  });
}

function bindLayout() {
  document.querySelectorAll(".category-toggle").forEach((btn) => {
    const key = "netshift.cat." + (btn.closest("[data-category]") || {}).dataset.category;
    const body = document.getElementById(btn.getAttribute("aria-controls"));
    const saved = localStorage.getItem(key);
    const open = saved === "1";
    if (body) body.hidden = !open;
    btn.setAttribute("aria-expanded", open ? "true" : "false");
    btn.addEventListener("click", () => {
      const next = body.hidden;
      body.hidden = !next;
      btn.setAttribute("aria-expanded", next ? "true" : "false");
      localStorage.setItem(key, next ? "1" : "0");
    });
  });
  document.querySelectorAll(".subtabs .tab[data-sub]").forEach((tab) => {
    tab.addEventListener("click", () => {
      const group = tab.dataset.sub;
      document.querySelectorAll(`.subtabs .tab[data-sub="${group}"]`).forEach((item) => item.classList.toggle("is-active", item === tab));
      document.querySelectorAll(`[data-subpanel="${group}"]`).forEach((panel) => {
        panel.classList.toggle("is-active", panel.dataset.panel === tab.dataset.panel);
      });
    });
  });
  if (els.historyMore) {
    els.historyMore.addEventListener("click", () => {
      state.historyExpanded = !state.historyExpanded;
      if (state.snapshot) renderHistory(state.snapshot.history || []);
    });
  }
  if (els.heroSwitches) {
    els.heroSwitches.addEventListener("click", (ev) => {
      const btn = ev.target.closest("[data-hero-switch]");
      if (btn) doAction(btn.dataset.heroSwitch);
    });
  }
  if (els.speedtestList) {
    els.speedtestList.addEventListener("click", async (ev) => {
      const stest = ev.target.closest("[data-speedtest]");
      if (!stest) return;
      stest.disabled = true;
      stest.textContent = t("speedtestRunning");
      try {
        await api("/api/v1/speedtest", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ interface: stest.dataset.speedtest }),
        });
        toast(t("speedtestDone"));
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
        await refresh();
      }
    });
  }
}

function renderChain(st) {
  const root = document.getElementById("priority-chain");
  if (!root) return;
  root.innerHTML = (st.interfaces || []).map((iface) => {
    const active = iface.name === st.active ? " is-active" : "";
    return `<li class="chain-step${active}"><strong>${ltr(String(iface.priority || ""))}</strong><span>${ltr(iface.name)}</span><span class="muted">${roleLabel(iface.role)}</span></li>`;
  }).join("");
}

function renderHooks(st) {
  const hooks = st.hooks || {};
  const pill = document.getElementById("hooks-pill");
  if (pill) {
    pill.textContent = hooks.enabled ? t("on") : t("off");
    pill.className = "pill " + (hooks.enabled ? "pill-active" : "pill-standby");
  }
  if (state.hooksDirty) return;
  const enabled = document.getElementById("hooks-enabled");
  if (enabled && document.activeElement !== enabled) enabled.checked = !!hooks.enabled;
  const setVal = (id, value) => {
    const el = document.getElementById(id);
    if (el && document.activeElement !== el) el.value = value || "";
  };
  setVal("hook-failover", hooks.on_failover);
  setVal("hook-failback", hooks.on_failback);
  setVal("hook-degraded", hooks.on_degraded);
  setVal("hook-timeout", hooks.timeout || "15s");
}

function dnsModeLabel(mode) {
  return mode === "off" ? t("dnsOff") : t("dnsAuto");
}

function dnsMetaText(dns) {
  const parts = [];
  if (dns.backend) parts.push(t("dnsBackend") + ": " + dns.backend);
  if (dns.active_interface) parts.push(dns.active_interface);
  if ((dns.servers || []).length) parts.push((dns.servers || []).join(", "));
  if ((dns.mode || "auto").toLowerCase() !== "off") {
    parts.push(dns.healthy ? t("dnsHealthy") : t("dnsUnhealthy"));
  }
  if (dns.fallback_active) parts.push(t("dnsFallback"));
  if (dns.last_error) parts.push(dns.last_error);
  return parts.join(" · ");
}

function renderDNS(st) {
  const dns = (st && st.dns) || {};
  const mode = (dns.mode || "auto").toLowerCase();
  document.querySelectorAll("#dns-modes [data-dns-mode]").forEach((btn) => {
    btn.classList.toggle("is-active", btn.dataset.dnsMode === mode);
  });
  const label = dnsModeLabel(mode);
  ["dns-compat-pill", "dns-pill"].forEach((id) => {
    const pill = document.getElementById(id);
    if (!pill) return;
    pill.textContent = label;
    pill.className = "pill " + (mode === "off" ? "pill-standby" : (dns.healthy ? "pill-active" : "pill-standby"));
  });
  const meta = dnsMetaText(dns);
  ["dns-compat-meta", "dns-panel-meta"].forEach((id) => {
    const el = document.getElementById(id);
    if (el) el.textContent = meta;
  });
}

function bindDNS() {
  document.querySelectorAll("#dns-modes [data-dns-mode]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      try {
        const st = await api("/api/v1/dns", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ mode: btn.dataset.dnsMode }),
        });
        renderDNS({ dns: st });
        toast(t("dnsSaved"));
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
      }
    });
  });
  const flush = document.getElementById("dns-flush");
  if (flush) flush.addEventListener("click", async () => {
    try {
      const st = await api("/api/v1/dns", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action: "flush" }),
      });
      renderDNS({ dns: st });
      toast(t("dnsFlushed"));
      await refresh();
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
    }
  });
}

function conntrackModeLabel(mode) {
  return mode === "off" ? t("conntrackOff") : t("conntrackAuto");
}

function conntrackMetaText(ct) {
  const parts = [];
  const bridges = (ct && ct.detected_bridges) || [];
  if (bridges.length) {
    parts.push(t("conntrackBridges") + ": " + bridges.join(", "));
  } else {
    parts.push(t("conntrackNone"));
  }
  if (ct && ct.available === false) parts.push(t("conntrackUnavailable"));
  if (ct && ct.last_flush_ip) {
    parts.push(t("conntrackLastFlush") + ": " + ct.last_flush_ip + " (" + String(ct.last_flushed_count || 0) + ")");
  }
  if (ct && ct.last_error) parts.push(ct.last_error);
  return parts.join(" · ");
}

function renderConntrack(st) {
  const ct = (st && st.conntrack) || {};
  const mode = (ct.mode || "auto").toLowerCase();
  document.querySelectorAll("#conntrack-modes [data-conntrack-mode]").forEach((btn) => {
    btn.classList.toggle("is-active", btn.dataset.conntrackMode === mode);
  });
  const pill = document.getElementById("conntrack-pill");
  if (pill) {
    pill.textContent = conntrackModeLabel(mode);
    pill.className = "pill " + (mode === "off" ? "pill-standby" : "pill-active");
  }
  const meta = document.getElementById("conntrack-meta");
  if (meta) meta.textContent = conntrackMetaText(ct);
}

function bindConntrack() {
  document.querySelectorAll("#conntrack-modes [data-conntrack-mode]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      try {
        const st = await api("/api/v1/conntrack", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ mode: btn.dataset.conntrackMode }),
        });
        renderConntrack({ conntrack: st });
        toast(t("conntrackSaved"));
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
      }
    });
  });
  const flush = document.getElementById("conntrack-flush");
  if (flush) flush.addEventListener("click", async () => {
    try {
      const st = await api("/api/v1/conntrack", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action: "flush" }),
      });
      renderConntrack({ conntrack: st });
      toast(t("conntrackFlushed"));
      await refresh();
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
    }
  });
}

function ipv6ModeLabel(mode) {
  return mode === "off" ? t("ipv6Off") : t("ipv6Auto");
}

function ipv6MetaText(v6) {
  const parts = [];
  if (!v6 || v6.available === false) {
    parts.push(t("ipv6Unavailable"));
    return parts.join(" · ");
  }
  const ifaces = (v6 && v6.interfaces) || [];
  if (!ifaces.length) {
    parts.push(t("ipv6None"));
    return parts.join(" · ");
  }
  ifaces.forEach((iface) => {
    const bits = [iface.name];
    if (iface.address) bits.push(iface.address);
    if (iface.gateway) bits.push(t("ipv6Gateway") + " " + iface.gateway);
    if (iface.suppressed) bits.push(t("ipv6Suppressed"));
    else if (iface.default_active) bits.push(t("ipv6Active"));
    parts.push(bits.join(" "));
  });
  return parts.join(" · ");
}

function renderIPv6(st) {
  const v6 = (st && st.ipv6) || {};
  const mode = (v6.mode || "auto").toLowerCase();
  document.querySelectorAll("#ipv6-modes [data-ipv6-mode]").forEach((btn) => {
    btn.classList.toggle("is-active", btn.dataset.ipv6Mode === mode);
  });
  const pill = document.getElementById("ipv6-pill");
  if (pill) {
    pill.textContent = ipv6ModeLabel(mode);
    pill.className = "pill " + (mode === "off" ? "pill-standby" : "pill-active");
  }
  const meta = document.getElementById("ipv6-meta");
  if (meta) meta.textContent = ipv6MetaText(v6);
}

function bindIPv6() {
  document.querySelectorAll("#ipv6-modes [data-ipv6-mode]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      try {
        const st = await api("/api/v1/ipv6", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ mode: btn.dataset.ipv6Mode }),
        });
        renderIPv6({ ipv6: st });
        toast(t("ipv6Saved"));
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
      }
    });
  });
}

function rpfilterModeLabel(mode) {
  return mode === "off" ? t("rpfilterOff") : t("rpfilterAuto");
}

function rpfilterMetaText(rp) {
  const parts = [];
  parts.push("all=" + String(rp.all ?? "—"));
  (rp.interfaces || []).forEach((iface) => {
    let bit = String(iface.name || "") + " " + String(iface.value ?? "—") + "/" + String(iface.effective ?? "—");
    if (iface.adjusted) bit += " " + t("rpfilterAdjusted");
    parts.push(bit);
  });
  if (rp.last_error) parts.push(rp.last_error);
  else if (rp.healthy === false) parts.push(t("rpfilterStrict"));
  else parts.push(t("rpfilterHealthy"));
  return parts.join(" · ");
}

function renderRPFilter(st) {
  const rp = (st && st.rp_filter) || {};
  const mode = (rp.mode || "auto").toLowerCase();
  document.querySelectorAll("#rpfilter-modes [data-rpfilter-mode]").forEach((btn) => {
    btn.classList.toggle("is-active", btn.dataset.rpfilterMode === mode);
  });
  const pill = document.getElementById("rpfilter-pill");
  if (pill) {
    pill.textContent = rpfilterModeLabel(mode);
    pill.className = "pill " + (rp.healthy === false ? "pill-degraded" : (mode === "off" ? "pill-standby" : "pill-active"));
  }
  const meta = document.getElementById("rpfilter-meta");
  if (meta) meta.textContent = rpfilterMetaText(rp);
}

function recoveryStateLabel(state) {
  switch (String(state || "")) {
    case "watching": return t("recoveryWatching");
    case "cooldown": return t("recoveryCooldownState");
    case "paused":
    case "manually-disconnected": return t("recoveryManualDisconnect");
    case "recovering": return t("recoveryRecovering");
    case "disabled": return t("recoveryDisabled");
    case "skipped": return t("recoverySkipped");
    default: return t("recoveryIdle");
  }
}

function renderRecovery(st) {
  const rec = (st && st.recovery) || {};
  const enabled = rec.enabled !== false;
  const toggle = document.getElementById("recovery-enabled");
  if (toggle && document.activeElement !== toggle) toggle.checked = enabled;
  const after = document.getElementById("recovery-after");
  const cooldown = document.getElementById("recovery-cooldown");
  const scope = document.getElementById("recovery-scope");
  const max = document.getElementById("recovery-max");
  const hook = document.getElementById("recovery-hook");
  if (after && document.activeElement !== after) after.value = rec.after || "30s";
  if (cooldown && document.activeElement !== cooldown) cooldown.value = rec.cooldown || "120s";
  if (scope && document.activeElement !== scope) scope.value = rec.scope || "usb";
  if (max && document.activeElement !== max) max.value = String(rec.max_attempts || 5);
  if (hook && document.activeElement !== hook) hook.value = rec.hook_command || "";
  const meta = document.getElementById("recovery-meta");
  if (meta) {
    meta.textContent = enabled ? t("recoveryOnMeta") : t("recoveryOffMeta");
  }
  const links = document.getElementById("recovery-links");
  if (links) {
    links.innerHTML = (rec.links || []).map((link) => {
      const bits = [recoveryStateLabel(link.state)];
      if (link.reason) bits.push(link.reason);
      if (link.last_step) bits.push(link.last_step);
      if (link.last_result) bits.push(link.last_result);
      bits.push(t("recoveryAttempts") + " " + String(link.consecutive_attempts || 0));
      if (link.next_eligible_at) bits.push(t("recoveryNext") + " " + new Date(link.next_eligible_at).toLocaleTimeString());
      return `<div class="recovery-link"><div><strong>${escapeHtml(link.name || "")}</strong><div class="muted">${escapeHtml(bits.join(" · "))}</div></div><button class="btn" type="button" data-recovery-trigger="${escapeHtml(link.name || "")}">${escapeHtml(t("recoveryNow"))}</button></div>`;
    }).join("");
  }
  const events = document.getElementById("recovery-events");
  if (events) {
    const rows = (rec.events || []).slice(-8).reverse();
    events.innerHTML = rows.map((ev) => {
      const when = ev.time ? new Date(ev.time).toLocaleTimeString() : "";
      return `<li>${escapeHtml([when, ev.iface, ev.step, ev.result, ev.reason].filter(Boolean).join(" · "))}</li>`;
    }).join("");
  }
}

function bindRecovery() {
  const toggle = document.getElementById("recovery-enabled");
  if (toggle) {
    toggle.addEventListener("change", async () => {
      try {
        const st = await api("/api/v1/recovery", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ enabled: !!toggle.checked }),
        });
        renderRecovery({ recovery: st });
        toast(t("recoverySaved"));
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
        await refresh();
      }
    });
  }
  const apply = document.getElementById("recovery-apply");
  if (apply) {
    apply.addEventListener("click", async () => {
      try {
        const st = await api("/api/v1/recovery", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            enabled: !!(document.getElementById("recovery-enabled") || {}).checked,
            after: (document.getElementById("recovery-after") || {}).value,
            cooldown: (document.getElementById("recovery-cooldown") || {}).value,
            scope: (document.getElementById("recovery-scope") || {}).value,
            max_attempts: Number((document.getElementById("recovery-max") || {}).value || 5),
            hook_command: (document.getElementById("recovery-hook") || {}).value,
          }),
        });
        renderRecovery({ recovery: st });
        toast(t("recoverySaved"));
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
      }
    });
  }
  const links = document.getElementById("recovery-links");
  if (links) {
    links.addEventListener("click", async (ev) => {
      const btn = ev.target.closest("[data-recovery-trigger]");
      if (!btn) return;
      try {
        const st = await api("/api/v1/recovery", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ trigger: btn.dataset.recoveryTrigger }),
        });
        renderRecovery({ recovery: st });
        toast(t("recoveryTriggered"));
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
      }
    });
  }
}

function bindRPFilter() {
  document.querySelectorAll("#rpfilter-modes [data-rpfilter-mode]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      try {
        const st = await api("/api/v1/rpfilter", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ mode: btn.dataset.rpfilterMode }),
        });
        renderRPFilter({ rp_filter: st });
        toast(t("rpfilterSaved"));
        await refresh();
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
      }
    });
  });
}

function doctorStatusClass(status) {
  switch (String(status || "").toUpperCase()) {
    case "FAIL": return "doctor-fail";
    case "WARN": return "doctor-warn";
    default: return "doctor-pass";
  }
}

function doctorStatusLabel(status) {
  switch (String(status || "").toUpperCase()) {
    case "FAIL": return t("doctorFail");
    case "WARN": return t("doctorWarn");
    default: return t("doctorPass");
  }
}

function doctorCheckName(check) {
  const keys = {
    daemon: "doctorCheckDaemon",
    wan: "doctorCheckWAN",
    rp_filter: "doctorCheckRPFilter",
    firewall: "doctorCheckFirewall",
    vpn: "doctorCheckVPN",
    dns: "doctorCheckDNS",
    netmgr: "doctorCheckNetmgr",
    conntrack: "doctorCheckConntrack",
    ipv6: "doctorCheckIPv6",
    recovery: "doctorCheckRecovery",
  };
  const key = keys[String(check.id || "")];
  if (key) return t(key);
  return String(check.name || check.id || "");
}

function revealDoctorCard() {
  const category = document.querySelector('[data-category="network"]');
  const toggle = category && category.querySelector(".category-toggle");
  const body = document.getElementById("cat-network");
  if (toggle && body && body.hidden) {
    body.hidden = false;
    toggle.setAttribute("aria-expanded", "true");
    try { localStorage.setItem("netshift.cat.network", "1"); } catch (_) {}
  }
  document.querySelectorAll('.subtabs .tab[data-sub="network"]').forEach((tab) => {
    tab.classList.toggle("is-active", tab.dataset.panel === "interfaces");
  });
  document.querySelectorAll('[data-subpanel="network"]').forEach((panel) => {
    panel.classList.toggle("is-active", panel.dataset.panel === "interfaces");
  });
}

function renderDoctor(rep) {
  const summary = document.getElementById("doctor-summary");
  const list = document.getElementById("doctor-list");
  const pill = document.getElementById("doctor-pill");
  if (!rep) {
    if (summary) summary.textContent = t("doctorEmpty");
    if (list) list.replaceChildren();
    return;
  }
  if (summary) {
    summary.textContent = t("doctorSummary")
      .replace("{passed}", String(rep.passed || 0))
      .replace("{warned}", String(rep.warned || 0))
      .replace("{failed}", String(rep.failed || 0));
  }
  if (pill) {
    pill.textContent = (rep.failed || 0) > 0 ? t("doctorFail") : ((rep.warned || 0) > 0 ? t("doctorWarn") : t("doctorPass"));
    pill.className = "pill " + ((rep.failed || 0) > 0 ? "pill-down" : ((rep.warned || 0) > 0 ? "pill-degraded" : "pill-active"));
  }
  if (!list) return;
  list.replaceChildren();
  (rep.checks || []).forEach((check) => {
    const item = document.createElement("li");
    item.className = "doctor-item";
    const title = document.createElement("strong");
    title.className = doctorStatusClass(check.status);
    title.textContent = doctorStatusLabel(check.status) + " · " + doctorCheckName(check);
    const detail = document.createElement("span");
    detail.className = "muted";
    detail.textContent = String(check.detail || "");
    item.append(title, detail);
    if (check.hint) {
      const hint = document.createElement("span");
      hint.className = "muted";
      hint.textContent = t("doctorHint") + ": " + String(check.hint);
      item.append(hint);
    }
    list.append(item);
  });
}

async function runDoctor() {
  try {
    revealDoctorCard();
    const rep = await api("/api/v1/doctor");
    state.doctorReport = rep;
    renderDoctor(rep);
    const card = document.getElementById("doctor-card");
    if (card && card.scrollIntoView) card.scrollIntoView({ behavior: "smooth", block: "nearest" });
  } catch (err) {
    if (err.message !== "auth") toast(err.message);
  }
}

function bindDoctor() {
  const run = document.getElementById("doctor-run");
  if (run) run.addEventListener("click", () => { runDoctor(); });
  const open = document.getElementById("doctor-open");
  if (open) open.addEventListener("click", () => { runDoctor(); });
}

function renderSafeApply(st) {
  const banner = document.getElementById("safe-apply-banner");
  const countdown = document.getElementById("safe-apply-countdown");
  const pending = st && st.config_apply && st.config_apply.pending;
  if (!banner) return;
  banner.hidden = !pending;
  if (pending && countdown) {
    const secs = Math.max(0, Math.ceil(Number(st.config_apply.remaining_seconds || 0)));
    countdown.textContent = t("safeApplyCountdown").replace("{seconds}", String(secs));
  }
}

async function loadConfigEditor() {
  const area = document.getElementById("config-yaml");
  const status = document.getElementById("config-status");
  if (!area || document.activeElement === area) return;
  try {
    const doc = await api("/api/v1/config");
    if (document.activeElement !== area) area.value = doc.yaml || "";
  } catch (err) {
    if (err.message === "auth") return;
    area.value = "";
    area.placeholder = err.message || t("configPasswordRequired");
    if (status) {
      status.hidden = false;
      status.textContent = err.message || t("configPasswordRequired");
    }
  }
}

function bindTrustUSB() {
  const trustUsb = document.getElementById("trust-usb");
  if (!trustUsb || trustUsb.dataset.bound === "1") return;
  trustUsb.dataset.bound = "1";
  trustUsb.addEventListener("change", async () => {
    const status = document.getElementById("trust-usb-status");
    try {
      await api("/api/v1/trust-usb", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled: trustUsb.checked }),
      });
      if (status) {
        status.hidden = false;
        status.textContent = t("trustUsbTetherSaved");
        status.className = "channel-status ok";
      }
      toast(t("trustUsbTetherSaved"));
      await refresh();
    } catch (err) {
      trustUsb.checked = !trustUsb.checked;
      if (status) {
        status.hidden = false;
        status.textContent = err.message;
        status.className = "channel-status bad";
      }
      if (err.message !== "auth") toast(err.message);
    }
  });
}

function bindReliability() {
  const confirmBtn = document.getElementById("safe-apply-confirm");
  const rollbackBtn = document.getElementById("safe-apply-rollback");
  const validateBtn = document.getElementById("config-validate");
  const saveBtn = document.getElementById("config-save");
  const bundleBtn = document.getElementById("support-bundle");
  const status = document.getElementById("config-status");
  if (confirmBtn) confirmBtn.addEventListener("click", async () => {
    try {
      await api("/api/v1/config/confirm", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
      toast(t("safeApplyConfirmed"));
      const status = document.getElementById("config-status");
      if (status) { status.hidden = false; status.textContent = t("safeApplyConfirmed"); }
      await refresh();
      await loadConfigEditor();
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
    }
  });
  if (rollbackBtn) rollbackBtn.addEventListener("click", async () => {
    try {
      await api("/api/v1/config/rollback", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
      toast(t("safeApplyRolledBack"));
      const status = document.getElementById("config-status");
      if (status) { status.hidden = false; status.textContent = t("safeApplyRolledBack"); }
      await refresh();
      await loadConfigEditor();
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
    }
  });
  if (validateBtn) validateBtn.addEventListener("click", async () => {
    const yaml = (document.getElementById("config-yaml") || {}).value || "";
    try {
      await api("/api/v1/config/validate", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ yaml }) });
      if (status) { status.hidden = false; status.textContent = t("configValid"); }
    } catch (err) {
      if (status) { status.hidden = false; status.textContent = err.message; }
      if (err.message !== "auth") toast(err.message);
    }
  });
  if (saveBtn) saveBtn.addEventListener("click", async () => {
    const yaml = (document.getElementById("config-yaml") || {}).value || "";
    const safe = !!(document.getElementById("safe-apply-toggle") || {}).checked;
    try {
      await api("/api/v1/config/apply", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ yaml, confirm: safe, timeout: "60s" }),
      });
      toast(safe ? t("safeApplyStarted") : t("configSaved"));
      if (status) { status.hidden = false; status.textContent = safe ? t("safeApplyStarted") : t("configSaved"); }
      await refresh();
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
    }
  });
  if (bundleBtn) bundleBtn.addEventListener("click", async () => {
    try {
      const res = await fetch("/api/v1/support-bundle", { credentials: "same-origin", headers: authHeaders() });
      if (res.status === 401) throw new Error("auth");
      if (!res.ok) throw new Error(await res.text());
      const blob = await res.blob();
      const disp = res.headers.get("Content-Disposition") || "";
      const match = disp.match(/filename="([^"]+)"/);
      const name = match ? match[1] : "netshift-support.tar.gz";
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      toast(t("supportBundleReady"));
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
    }
  });
  loadConfigEditor();
}

function renderIntegrations(st) {
  const integ = st.integrations || {};
  const prom = document.getElementById("prom-url");
  const ha = document.getElementById("ha-url");
  const yaml = document.getElementById("ha-yaml");
  if (prom) prom.textContent = integ.prometheus_url || (location.origin + "/metrics");
  if (ha) ha.textContent = integ.homeassistant_url || (location.origin + "/api/v1/integrations/homeassistant");
  if (yaml && document.activeElement !== yaml) {
    yaml.value = integ.homeassistant_yaml || "";
    if (!yaml.value) {
      api("/api/v1/integrations").then((view) => {
        yaml.value = view.homeassistant_yaml || "";
        if (prom && view.prometheus_url) prom.textContent = view.prometheus_url;
        if (ha && view.homeassistant_url) ha.textContent = view.homeassistant_url;
      }).catch(() => {});
    }
  }
}

function bindExpand(btnId, bodyId) {
  const btn = document.getElementById(btnId);
  const body = document.getElementById(bodyId);
  if (!btn || !body) return;
  btn.addEventListener("click", () => {
    const open = body.hidden;
    body.hidden = !open;
    btn.setAttribute("aria-expanded", open ? "true" : "false");
  });
}

function currentIfaceNames() {
  return ((state.snapshot && state.snapshot.status && state.snapshot.status.interfaces) || []).map((iface) => iface.name);
}

async function reorderChain(name, dir) {
  const names = currentIfaceNames();
  const idx = names.indexOf(name);
  const swap = dir === "up" ? idx - 1 : idx + 1;
  if (idx < 0 || swap < 0 || swap >= names.length) return;
  const next = names.slice();
  const tmp = next[idx];
  next[idx] = next[swap];
  next[swap] = tmp;
  await api("/api/v1/interfaces/reorder", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ interfaces: next }),
  });
  toast(t("reordered"));
  await refresh();
}

function bindWave2() {
  bindExpand("hooks-expand", "hooks-body");
  bindExpand("integrations-expand", "integrations-body");
  ["hooks-enabled", "hook-failover", "hook-failback", "hook-degraded", "hook-timeout"].forEach((id) => {
    const el = document.getElementById(id);
    if (el) el.addEventListener("input", () => { state.hooksDirty = true; });
    if (el) el.addEventListener("change", () => { state.hooksDirty = true; });
  });
  const hooksApply = document.getElementById("hooks-apply");
  if (hooksApply) hooksApply.addEventListener("click", async () => {
    try {
      await api("/api/v1/hooks", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          enabled: document.getElementById("hooks-enabled").checked,
          on_failover: document.getElementById("hook-failover").value,
          on_failback: document.getElementById("hook-failback").value,
          on_degraded: document.getElementById("hook-degraded").value,
          timeout: document.getElementById("hook-timeout").value,
        }),
      });
      state.hooksDirty = false;
      toast(t("hooksSaved"));
      await refresh();
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
    }
  });
  const hooksTest = document.getElementById("hooks-test");
  if (hooksTest) hooksTest.addEventListener("click", async () => {
    try {
      const res = await api("/api/v1/hooks", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ test: "failover" }),
      });
      toast(t("hookTested") + (res.output ? ": " + res.output : ""));
    } catch (err) {
      if (err.message !== "auth") toast(err.message);
    }
  });
  const copyBtn = document.getElementById("ha-copy");
  if (copyBtn) copyBtn.addEventListener("click", async () => {
    const yaml = document.getElementById("ha-yaml");
    try {
      await navigator.clipboard.writeText(yaml ? yaml.value : "");
      toast(t("yamlCopied"));
    } catch (_) {
      if (yaml) {
        yaml.select();
        document.execCommand("copy");
        toast(t("yamlCopied"));
      }
    }
  });

  if (els.grid) {
    els.grid.addEventListener("click", async (ev) => {
      const sw = ev.target.closest("[data-switch-iface]");
      const stest = ev.target.closest("[data-speedtest]");
      const move = ev.target.closest("[data-move]");
      try {
        if (sw) {
          await doAction(sw.dataset.switchIface);
        } else if (stest) {
          stest.disabled = true;
          stest.textContent = t("speedtestRunning");
          await api("/api/v1/speedtest", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ interface: stest.dataset.speedtest }),
          });
          toast(t("speedtestDone"));
          await refresh();
        } else if (move) {
          await reorderChain(move.dataset.iface, move.dataset.move);
        }
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
        await refresh();
      }
    });
    els.grid.addEventListener("change", async (ev) => {
      const saver = ev.target.closest("[data-saver-iface]");
      const cap = ev.target.closest("[data-cap-iface]");
      const st = (state.snapshot && state.snapshot.status) || {};
      try {
        if (saver) {
          const selected = new Set((st.cellular_saver && st.cellular_saver.interfaces) || []);
          if (saver.checked) selected.add(saver.dataset.saverIface);
          else selected.delete(saver.dataset.saverIface);
          await api("/api/v1/eco-standby", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ enabled: !!(st.cellular_saver && st.cellular_saver.enabled), interfaces: Array.from(selected) }),
          });
          toast(t("saverSaved"));
          await refresh();
        } else if (cap) {
          const selected = new Set((st.data_cap && st.data_cap.interfaces) || []);
          if (cap.checked) selected.add(cap.dataset.capIface);
          else selected.delete(cap.dataset.capIface);
          await api("/api/v1/data-cap", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ interfaces: Array.from(selected) }),
          });
          toast(t("capSaved"));
          await refresh();
        }
      } catch (err) {
        if (err.message !== "auth") toast(err.message);
        await refresh();
      }
    });
  }
}

boot();

if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/sw.js").catch(() => {});
}
