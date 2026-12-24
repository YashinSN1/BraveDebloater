const app = window.go?.gui?.App;

let boot = null;
let activeNav = "home";
let searchQuery = "";
let expandedDescs = new Set();
let pendingChanges = [];

const navIcons = {
  home: "⌂",
  mysetup: "★",
  telemetry: "◔",
  privacy: "🛡",
  permissions: "⚙",
  access: "🔒",
  features: "◈",
  shields: "⛨",
  performance: "⚡",
  appearance: "◫",
  dns: "⇄",
  all: "☰",
};

async function init() {
  if (!app) {
    document.getElementById("simple-brave-status").textContent = "Backend not attached.";
    return;
  }
  boot = await app.GetBootstrap();
  pendingChanges = (await app.GetPendingChanges()) || [];
  renderSimple();
  renderNav();
  renderContent();
  renderDrawer();
}

function renderSimple() {
  const statusEl = document.getElementById("simple-brave-status");
  if (boot.channels && boot.channels.length > 0) {
    statusEl.textContent = boot.channels.map((c) => `${c.name} (${c.version || "detected"})`).join(" • ");
  } else {
    statusEl.textContent = "Brave was not detected yet — install Brave first.";
  }

  document.getElementById("brave-running-banner").hidden = !boot.brave_running;
  document.getElementById("btn-simple-undo").hidden = !boot.has_backup;

  const grid = document.getElementById("simple-preset-grid");
  const others = (boot.presets || []).filter((p) => p.name !== "My Setup");
  grid.innerHTML = others.map((p) => `
    <div class="preset-mini">
      <strong>${esc(p.name)}</strong>
      <p>${esc(p.description)}</p>
      <div class="preset-mini-actions">
        <button class="btn" type="button" data-simple-apply="${esc(p.name)}">Apply</button>
        <button class="btn" type="button" data-simple-edit="${esc(p.name)}">Customize</button>
      </div>
    </div>
  `).join("");

  grid.querySelectorAll("[data-simple-apply]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      await applyPresetOneClick(btn.dataset.simpleApply);
    });
  });
  grid.querySelectorAll("[data-simple-edit]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      applyActionResult(await app.LoadPreset(btn.dataset.simpleEdit, false));
      switchMode(true);
    });
  });
}

async function applyPresetOneClick(presetName) {
  const fb = document.getElementById("simple-feedback");
  const stCheck = await app.CheckStatus();
  if (!stCheck.ok) {
    boot.brave_running = true;
    renderSimple();
    fb.textContent = stCheck.message;
    return;
  }
  fb.textContent = `Applying ${presetName}...`;
  applyActionResult(await app.LoadPreset(presetName, false));
  const nextId = document.getElementById("simple-nextdns").value.trim();
  if (presetName === "My Setup" && nextId) {
    await app.SetDNS("secure", `https://dns.nextdns.io/${nextId}`, nextId);
  }
  const res = await app.Apply();
  applyActionResult(res);
  fb.textContent = res.message || "";
  if (res.verify) {
    boot = await app.GetBootstrap();
    renderSimple();
    showVerifyModal(res.verify);
  }
}

function switchMode(advanced) {
  document.getElementById("simple-view").hidden = advanced;
  document.getElementById("advanced-view").hidden = !advanced;
}

document.getElementById("btn-mode-advanced").addEventListener("click", () => switchMode(true));
document.getElementById("btn-mode-simple").addEventListener("click", () => switchMode(false));

document.getElementById("btn-refresh-status").addEventListener("click", async () => {
  boot = await app.GetBootstrap();
  renderSimple();
});
document.getElementById("btn-banner-recheck").addEventListener("click", async () => {
  boot = await app.GetBootstrap();
  renderSimple();
});

document.getElementById("btn-simple-apply").addEventListener("click", () => applyPresetOneClick("My Setup"));

document.getElementById("btn-simple-undo").addEventListener("click", async () => {
  const fb = document.getElementById("simple-feedback");
  fb.textContent = "Restoring backup...";
  const res = await app.UndoBackup();
  fb.textContent = res.message;
  boot = await app.GetBootstrap();
  renderSimple();
});

document.getElementById("btn-simple-reset").addEventListener("click", async () => {
  if (!confirm("Remove all Brave policies set by this tool?")) return;
  const fb = document.getElementById("simple-feedback");
  await app.ResetStaged();
  const res = await app.Apply();
  fb.textContent = res.message;
  boot = await app.GetBootstrap();
  renderSimple();
});

function renderNav() {
  const nav = document.getElementById("nav-list");
  const items = [
    { id: "home", label: "Overview" },
    { id: "mysetup", label: "My Setup" },
    ...boot.catalog.categories.map((c) => ({ id: c.id, label: c.name })),
    { id: "dns", label: "DNS Over HTTPS" },
    { id: "all", label: "All Options" },
  ];
  nav.innerHTML = "";
  for (const it of items) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "nav-item" + (activeNav === it.id && !searchQuery ? " active" : "");
    btn.innerHTML = `<span>${navIcons[it.id] || "•"}</span><span>${esc(it.label)}</span>`;
    btn.addEventListener("click", () => {
      activeNav = it.id;
      searchQuery = "";
      document.getElementById("search-input").value = "";
      renderNav();
      renderContent();
    });
    nav.appendChild(btn);
  }
}

function renderContent() {
  const el = document.getElementById("content");
  if (searchQuery.trim()) { renderSearch(el, searchQuery.trim()); return; }
  if (activeNav === "home") { renderHome(el); return; }
  if (activeNav === "mysetup") { renderCategory(el, null, "My Setup"); return; }
  if (activeNav === "dns") { renderDNS(el); return; }
  if (activeNav === "all") { renderAll(el); return; }
  const cat = boot.catalog.categories.find((c) => c.id === activeNav);
  renderCategory(el, activeNav, cat ? cat.name : activeNav);
}

function renderHome(el) {
  const managedCount = Object.keys(boot.state.Features || {}).length +
    Object.values(boot.state.Preferences || {}).filter(Boolean).length +
    (boot.state.DnsMode && boot.state.DnsMode !== "unmanaged" ? 1 : 0);

  const chHtml = (boot.channels || []).length
    ? boot.channels.map((c) => `<div class="card"><h3>${esc(c.name)}</h3><p>Version: ${esc(c.version || "unknown")}<br/>Type: ${esc(c.install_kind)}</p></div>`).join("")
    : `<div class="card"><h3>No Brave detected</h3><p>Install Brave Browser to detect channels automatically.</p></div>`;

  const presetCards = boot.presets.map((p) => {
    const count = Object.keys(p.Features || {}).length + (p.Preferences ? p.Preferences.length : 0) + (p.DnsMode ? 1 : 0);
    return `<div class="card">
      <h3>${esc(p.name)}</h3>
      <p>${esc(p.description)}</p>
      <div style="display:flex;justify-content:space-between;align-items:center;">
        <span class="badge">${count} settings</span>
        <button class="btn btn-primary" type="button" data-preset="${esc(p.name)}">Load Preset</button>
      </div>
    </div>`;
  }).join("");

  el.innerHTML = `
    <h2>Overview</h2>
    <p style="color:var(--muted)">Currently managed settings: <strong>${managedCount}</strong></p>
    <div class="grid-cards">${chHtml}</div>
    <h2 style="margin-top:24px">Presets</h2>
    <div class="grid-cards">${presetCards}</div>
  `;
  el.querySelectorAll("[data-preset]").forEach((btn) => {
    btn.addEventListener("click", async () => applyActionResult(await app.LoadPreset(btn.dataset.preset, false)));
  });
}

function renderCategory(el, catID, title) {
  let html = `<h2>${esc(title)}</h2>`;
  if (catID === null) {
    html += `<p style="color:var(--muted)">Keeps tabs &amp; logins, vertical right tabs, mouseover left sidebar, aggressive Shields, DuckDuckGo, Proton Pass, Speedreader off.</p>
      <p><button id="load-mysetup-btn" class="btn btn-primary" type="button">Load My Setup Preset</button></p>`;
  }
  const pols = boot.catalog.policies.filter((p) => (catID === null ? isMySetupKey(p.key) : p.category === catID));
  const prefs = boot.catalog.preferences.filter((pr) => (catID === null ? true : pr.category === catID));
  const manuals = boot.catalog.manual_steps.filter((m) => (catID === null ? true : m.category === catID));

  el.innerHTML = html;
  if (catID === null) {
    document.getElementById("load-mysetup-btn").addEventListener("click", async () => {
      applyActionResult(await app.LoadPreset("My Setup", false));
    });
  }
  pols.forEach((p) => el.appendChild(buildPolicyRow(p)));
  prefs.forEach((pr) => el.appendChild(buildPrefRow(pr)));
  manuals.forEach((m) => el.appendChild(buildManualRow(m)));
}

function renderDNS(el) {
  const mode = boot.state.DnsMode || "unmanaged";
  const tmpl = boot.state.DnsTemplates || "";
  const nextid = boot.state.NextDNSID || "";
  el.innerHTML = `
    <h2>DNS Over HTTPS</h2>
    <div class="row">
      <div class="row-main">
        <div class="row-title">DNS Mode <span class="badge">Policy</span></div>
        <div class="row-desc">unmanaged = user-controlled. secure and custom require a DoH template URL.</div>
      </div>
      <div class="row-control">
        <select id="dns-mode">
          ${["unmanaged", "automatic", "off", "secure", "custom"].map((m) => `<option value="${m}" ${m === mode ? "selected" : ""}>${m}</option>`).join("")}
        </select>
      </div>
    </div>
    <div class="row">
      <div class="row-main">
        <div class="row-title">DoH Template URL</div>
        <div class="row-desc">Custom DoH resolver endpoint (e.g. https://cloudflare-dns.com/dns-query).</div>
      </div>
      <div class="row-control"><input id="dns-tmpl" type="text" value="${esc(tmpl)}" placeholder="https://..." size="34" /></div>
    </div>
    <div class="row">
      <div class="row-main">
        <div class="row-title">Optional NextDNS Profile ID</div>
        <div class="row-desc">Enter your own NextDNS ID to use https://dns.nextdns.io/&lt;ID&gt; in secure mode.</div>
      </div>
      <div class="row-control"><input id="dns-nextdns" type="text" value="${esc(nextid)}" placeholder="e.g. abc123" size="18" /></div>
    </div>
  `;
  const syncDNS = async () => {
    applyActionResult(await app.SetDNS(
      document.getElementById("dns-mode").value,
      document.getElementById("dns-tmpl").value,
      document.getElementById("dns-nextdns").value.trim()
    ));
  };
  document.getElementById("dns-mode").addEventListener("change", syncDNS);
  document.getElementById("dns-tmpl").addEventListener("change", syncDNS);
  document.getElementById("dns-nextdns").addEventListener("change", syncDNS);
}

function renderAll(el) {
  el.innerHTML = `<h2>All Options</h2>`;
  for (const c of boot.catalog.categories) {
    const h = document.createElement("h3");
    h.textContent = c.name;
    h.style.marginTop = "20px";
    el.appendChild(h);
    boot.catalog.policies.filter((p) => p.category === c.id).forEach((p) => el.appendChild(buildPolicyRow(p)));
    boot.catalog.preferences.filter((pr) => pr.category === c.id).forEach((pr) => el.appendChild(buildPrefRow(pr)));
  }
}

function renderSearch(el, q) {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  const score = (title, key, cat, desc) => {
    const t = title.toLowerCase();
    const rest = (key + " " + cat + " " + desc).toLowerCase();
    if (!words.every((w) => (t + " " + rest).includes(w))) return 0;
    return words.every((w) => t.includes(w)) ? 2 : 1;
  };
  const matches = [];
  for (const p of boot.catalog.policies) {
    const s = score(p.title, p.key, p.category, p.description);
    if (s > 0) matches.push({ s, node: buildPolicyRow(p) });
  }
  for (const pr of boot.catalog.preferences) {
    const s = score(pr.title, pr.id, pr.category, pr.description);
    if (s > 0) matches.push({ s, node: buildPrefRow(pr) });
  }
  matches.sort((a, b) => b.s - a.s);
  el.innerHTML = `<h2>Search results (${matches.length})</h2>`;
  matches.forEach((m) => el.appendChild(m.node));
}

function buildPolicyRow(p) {
  const inert = boot.only_origin && p.origin_inert;
  const supported = !p.platforms || p.platforms.includes(boot.os);
  const div = document.createElement("div");
  div.className = "row" + (inert || !supported ? " row-inert" : "");
  const expanded = expandedDescs.has(p.id);
  const warnBadge = p.warning ? `<span class="badge badge-warn">Warning</span>` : "";
  const inertBadge = inert ? `<span class="badge">Built into Origin</span>` : "";

  div.innerHTML = `
    <div class="row-main">
      <div class="row-title">${esc(p.title)} <span class="badge">Policy</span> ${warnBadge} ${inertBadge}</div>
      <div class="row-desc ${expanded ? "" : "collapsed"}">${esc(p.description)}${p.warning ? " — " + esc(p.warning) : ""}</div>
      <button class="expand-btn" type="button">${expanded ? "Show less" : "Details"}</button>
    </div>
    <div class="row-control"></div>
  `;
  div.querySelector(".expand-btn").addEventListener("click", () => {
    if (expandedDescs.has(p.id)) expandedDescs.delete(p.id); else expandedDescs.add(p.id);
    renderContent();
  });

  const ctrl = div.querySelector(".row-control");
  if (p.control === "select") {
    const sel = document.createElement("select");
    sel.disabled = inert || !supported;
    const curVal = boot.state.Features?.[p.key];
    for (const opt of p.options) {
      const o = document.createElement("option");
      o.textContent = opt.label;
      o.value = opt.value === null ? "" : String(opt.value);
      if (opt.value === null && curVal === undefined) o.selected = true;
      if (opt.value !== null && curVal === opt.value) o.selected = true;
      sel.appendChild(o);
    }
    sel.addEventListener("change", async () => {
      const val = sel.value === "" ? null : Number(sel.value);
      applyActionResult(await app.SetSelectPolicy(p.id, val));
    });
    ctrl.appendChild(sel);
  } else {
    const active = isPolicyActive(p);
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "toggle";
    btn.disabled = inert || !supported;
    btn.setAttribute("role", "switch");
    btn.setAttribute("aria-checked", active ? "true" : "false");
    btn.setAttribute("aria-label", p.title);
    btn.addEventListener("click", async () => applyActionResult(await app.TogglePolicy(p.id)));
    ctrl.appendChild(btn);
  }
  return div;
}

function buildPrefRow(pr) {
  const div = document.createElement("div");
  div.className = "row";
  const active = Boolean(boot.state.Preferences?.[pr.id]);
  div.innerHTML = `
    <div class="row-main">
      <div class="row-title">${esc(pr.title)} <span class="badge">Preference</span></div>
      <div class="row-desc">${esc(pr.description)}</div>
    </div>
    <div class="row-control">
      <button type="button" class="toggle" role="switch" aria-checked="${active}" aria-label="${esc(pr.title)}"></button>
    </div>
  `;
  div.querySelector(".toggle").addEventListener("click", async () => applyActionResult(await app.TogglePref(pr.id)));
  return div;
}

function buildManualRow(m) {
  const div = document.createElement("div");
  div.className = "row";
  div.innerHTML = `
    <div class="row-main">
      <div class="row-title">${esc(m.title)} <span class="badge">Manual</span></div>
      <div class="row-desc">${esc(m.description)}</div>
    </div>
  `;
  return div;
}

function isPolicyActive(p) {
  const v = boot.state.Features?.[p.key];
  if (v === undefined) return false;
  return JSON.stringify(v) === JSON.stringify(p.value);
}

function isMySetupKey(key) {
  const ms = boot.presets.find((p) => p.name === "My Setup");
  return ms && ms.Features && Object.prototype.hasOwnProperty.call(ms.Features, key);
}

function applyActionResult(res) {
  if (!res) return;
  if (res.state) boot.state = res.state;
  if (res.changes) pendingChanges = res.changes;
  const st = document.getElementById("status-text");
  st.textContent = res.message || (res.warnings?.length ? res.warnings[0] : "");
  renderContent();
  renderDrawer();
}

function renderDrawer() {
  document.getElementById("pending-badge").textContent = String(pendingChanges.length);
  const body = document.getElementById("drawer-body");
  if (!pendingChanges.length) {
    body.innerHTML = `<p style="color:var(--muted)">No pending changes.</p>`;
    return;
  }
  body.innerHTML = pendingChanges.map((c) => `
    <div class="change-item">
      <div><strong>${esc(c.key)}</strong> <span class="badge">${esc(c.kind)}</span></div>
      <div style="color:var(--muted)">${esc(c.old)} → <strong style="color:var(--accent)">${esc(c.new)}</strong></div>
    </div>
  `).join("");
}

function showVerifyModal(rep) {
  const mb = document.getElementById("modal-backdrop");
  const ok = rep.fail === 0;
  document.getElementById("modal-title").textContent = ok
    ? "All done! Open Brave to see your changes."
    : `Applied with ${rep.fail} issue(s)`;

  const details = [
    ...(rep.policies || []).map((p) => `<div><span class="badge badge-${p.status.toLowerCase()}">${p.status}</span> <strong>${esc(p.name)}</strong>: ${esc(p.detail)}</div>`),
    ...(rep.prefs || []).map((p) => `<div><span class="badge badge-${p.status.toLowerCase()}">${p.status}</span> <strong>${esc(p.id)}</strong>: ${esc(p.detail)}</div>`),
    ...(rep.manual || []).map((m) => `<div><span class="badge">MANUAL</span> <strong>${esc(m.title)}</strong>: ${esc(m.description)}</div>`),
  ].join("");

  document.getElementById("modal-body").innerHTML = `
    <p><strong>${rep.pass}</strong> settings verified, <strong>${rep.fail}</strong> failed, <strong>${rep.manual_count}</strong> optional manual checks.</p>
    <p style="color:var(--muted)">Tip: You can open <code>brave://policy</code> inside Brave anytime to double-check active policies.</p>
    <details style="margin-top:12px">
      <summary style="cursor:pointer;color:var(--accent)">Show full verification details</summary>
      <div style="display:flex;flex-direction:column;gap:6px;margin-top:10px">${details}</div>
    </details>
  `;
  document.getElementById("modal-actions").innerHTML = `<button id="modal-ok" class="btn btn-primary" type="button">Done</button>`;
  mb.hidden = false;
  document.getElementById("modal-ok").onclick = () => { mb.hidden = true; };
}

document.getElementById("drawer-toggle").addEventListener("click", () => {
  const d = document.getElementById("drawer");
  d.hidden = !d.hidden;
});
document.getElementById("drawer-close").addEventListener("click", () => {
  document.getElementById("drawer").hidden = true;
});
document.getElementById("search-input").addEventListener("input", (e) => {
  searchQuery = e.target.value;
  renderNav();
  renderContent();
});

document.addEventListener("keydown", (e) => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
    e.preventDefault();
    document.getElementById("search-input").focus();
  } else if (e.key === "Escape") {
    const mb = document.getElementById("modal-backdrop");
    if (!mb.hidden) { mb.hidden = true; return; }
    if (searchQuery) {
      searchQuery = "";
      document.getElementById("search-input").value = "";
      renderNav();
      renderContent();
    }
  }
});

document.getElementById("btn-export").addEventListener("click", async () => applyActionResult(await app.ExportConfig()));
document.getElementById("btn-import").addEventListener("click", async () => applyActionResult(await app.ImportConfig()));
document.getElementById("btn-resync").addEventListener("click", async () => applyActionResult(await app.Resync()));
document.getElementById("btn-reset").addEventListener("click", async () => {
  if (confirm("Clear all staged settings? Click Apply afterwards to remove policies from the system.")) {
    applyActionResult(await app.ResetStaged());
  }
});
document.getElementById("btn-apply").addEventListener("click", async () => {
  document.getElementById("status-text").textContent = "Applying...";
  const res = await app.Apply();
  applyActionResult(res);
  if (res.verify) showVerifyModal(res.verify);
});

function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

init();
