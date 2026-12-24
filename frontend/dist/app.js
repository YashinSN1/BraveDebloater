const app = window.go?.gui?.App;

let boot = null;
let activeNav = "presets";
let searchQuery = "";
let expandedDescs = new Set();
let pendingChanges = [];

const navIcons = {
  presets: "🎓",
  all: "☰",
  mysetup: "★",
  telemetry: "◔",
  privacy: "🔒",
  permissions: "☰",
  access: "🗝",
  shields: "☆",
  features: "🛡",
  performance: "▤",
  appearance: "◫",
  dns: "⛨",
};

async function init() {
  if (!app) {
    document.getElementById("status-text").textContent = "Backend not attached.";
    return;
  }
  boot = await app.GetBootstrap();
  pendingChanges = (await app.GetPendingChanges()) || [];
  updateTopStatus();
  renderNav();
  renderContent();
  renderDrawer();
}

function updateTopStatus() {
  document.getElementById("brave-running-banner").hidden = !boot.brave_running;
  document.getElementById("btn-undo").hidden = !boot.has_backup;

  const polCount = Object.keys(boot.state.Features || {}).length;
  const prefCount = Object.values(boot.state.Preferences || {}).filter(Boolean).length;
  const chText = (boot.channels || []).length
    ? boot.channels.map((c) => `${c.name} ${c.version || ""}`).join(", ")
    : "No Brave detected";
  document.getElementById("status-text").textContent =
    `${chText} — ${polCount} policies, ${prefCount} prefs active`;
}

function renderNav() {
  const nav = document.getElementById("nav-list");
  const items = [
    { id: "presets", label: "Quick Presets" },
    { id: "all", label: "All Options" },
    { id: "mysetup", label: "My Setup" },
    ...boot.catalog.categories.map((c) => ({ id: c.id, label: c.name })),
    { id: "dns", label: "DNS Over HTTPS" },
  ];
  nav.innerHTML = "";
  for (const it of items) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "nav-item" + (activeNav === it.id && !searchQuery ? " active" : "");
    btn.innerHTML = `<span class="nav-icon">${navIcons[it.id] || "•"}</span><span>${esc(it.label)}</span>`;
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
  const crumb = document.getElementById("breadcrumb");
  const title = document.getElementById("page-title");

  if (searchQuery.trim()) {
    crumb.textContent = "Brave Debloater > Search";
    title.textContent = "Search Results";
    renderSearch(el, searchQuery.trim());
    return;
  }

  if (activeNav === "presets") {
    crumb.textContent = "Brave Debloater > Quick Presets";
    title.textContent = "Quick Presets";
    renderPresets(el);
    return;
  }
  if (activeNav === "all") {
    const total = boot.catalog.policies.length + boot.catalog.preferences.length;
    crumb.textContent = `Brave Debloater > All Options • ${total} settings in one list`;
    title.textContent = "All Options";
    renderAll(el);
    return;
  }
  if (activeNav === "mysetup") {
    crumb.textContent = "Brave Debloater > My Setup";
    title.textContent = "My Setup";
    renderCategory(el, null);
    return;
  }
  if (activeNav === "dns") {
    crumb.textContent = "Brave Debloater > DNS Over HTTPS";
    title.textContent = "DNS Over HTTPS";
    renderDNS(el);
    return;
  }

  const cat = boot.catalog.categories.find((c) => c.id === activeNav);
  const name = cat ? cat.name : activeNav;
  crumb.textContent = `Brave Debloater > ${name}`;
  title.textContent = name;
  renderCategory(el, activeNav);
}

function renderPresets(el) {
  const cards = boot.presets.map((p) => {
    const count = Object.keys(p.Features || {}).length + (p.Preferences ? p.Preferences.length : 0) + (p.DnsMode ? 1 : 0);
    const isMySetup = p.name === "My Setup";
    return `<div class="card ${isMySetup ? "featured" : ""}">
      <h3>${esc(p.name)} ${isMySetup ? '<span class="badge badge-pass">Recommended</span>' : ""}</h3>
      <p>${esc(p.description)}</p>
      <div class="card-foot">
        <span class="badge">${count} settings</span>
        <div style="display:flex;gap:6px">
          <button class="btn ${isMySetup ? "btn-primary" : ""}" type="button" data-load-preset="${esc(p.name)}">Load</button>
          ${isMySetup ? `<button class="btn btn-primary" type="button" data-apply-preset="My Setup">Load &amp; Apply</button>` : ""}
        </div>
      </div>
    </div>`;
  }).join("");

  el.innerHTML = `<div class="preset-grid">${cards}</div>`;
  el.querySelectorAll("[data-load-preset]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      applyActionResult(await app.LoadPreset(btn.dataset.loadPreset, false));
    });
  });
  el.querySelectorAll("[data-apply-preset]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      applyActionResult(await app.LoadPreset(btn.dataset.applyPreset, false));
      await triggerApply();
    });
  });
}

function renderCategory(el, catID) {
  el.innerHTML = "";
  if (catID === null) {
    const top = document.createElement("div");
    top.style.marginBottom = "12px";
    top.innerHTML = `<button id="load-mysetup-btn" class="btn btn-primary" type="button">Load My Setup Preset</button>`;
    el.appendChild(top);
    document.getElementById("load-mysetup-btn").addEventListener("click", async () => {
      applyActionResult(await app.LoadPreset("My Setup", false));
    });
  }
  const pols = boot.catalog.policies.filter((p) => (catID === null ? isMySetupKey(p.key) : p.category === catID));
  const prefs = boot.catalog.preferences.filter((pr) => (catID === null ? true : pr.category === catID));
  const manuals = boot.catalog.manual_steps.filter((m) => (catID === null ? true : m.category === catID));

  pols.forEach((p) => el.appendChild(buildPolicyRow(p)));
  prefs.forEach((pr) => el.appendChild(buildPrefRow(pr)));
  manuals.forEach((m) => el.appendChild(buildManualRow(m)));
}

function renderDNS(el) {
  const mode = boot.state.DnsMode || "unmanaged";
  const tmpl = boot.state.DnsTemplates || "";
  const nextid = boot.state.NextDNSID || "";
  el.innerHTML = `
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
      <div class="row-control"><input id="dns-nextdns" type="text" value="${esc(nextid)}" placeholder="Leave blank if unused" size="22" /></div>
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
  el.innerHTML = "";
  for (const c of boot.catalog.categories) {
    const pols = boot.catalog.policies.filter((p) => p.category === c.id);
    const prefs = boot.catalog.preferences.filter((pr) => pr.category === c.id);
    const count = pols.length + prefs.length;
    if (count === 0) continue;

    const hdr = document.createElement("div");
    hdr.className = "section-header";
    hdr.innerHTML = `<span>${esc(c.name)}</span><span class="section-count">${count}</span><span class="section-line"></span>`;
    el.appendChild(hdr);
    pols.forEach((p) => el.appendChild(buildPolicyRow(p)));
    prefs.forEach((pr) => el.appendChild(buildPrefRow(pr)));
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
  el.innerHTML = "";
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
  const active = isPolicyActive(p);

  div.innerHTML = `
    <div class="row-main">
      <div class="row-title">${esc(p.title)} <span class="badge">Policy</span> ${warnBadge} ${inertBadge}</div>
      <div class="row-desc ${expanded ? "" : "collapsed"}">${esc(p.description)}${p.warning ? " — " + esc(p.warning) : ""}</div>
    </div>
    <div class="row-control">
      <button class="chevron-btn" type="button" aria-label="Expand description">${expanded ? "⌃" : "⌄"}</button>
    </div>
  `;
  div.querySelector(".chevron-btn").addEventListener("click", () => {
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
    const lbl = document.createElement("span");
    lbl.className = "state-label";
    lbl.textContent = active ? "On" : "Off";
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "toggle";
    btn.disabled = inert || !supported;
    btn.setAttribute("role", "switch");
    btn.setAttribute("aria-checked", active ? "true" : "false");
    btn.setAttribute("aria-label", p.title);
    btn.addEventListener("click", async () => applyActionResult(await app.TogglePolicy(p.id)));
    ctrl.appendChild(lbl);
    ctrl.appendChild(btn);
  }
  return div;
}

function buildPrefRow(pr) {
  const div = document.createElement("div");
  div.className = "row";
  const active = Boolean(boot.state.Preferences?.[pr.id]);
  const expanded = expandedDescs.has(pr.id);
  div.innerHTML = `
    <div class="row-main">
      <div class="row-title">${esc(pr.title)} <span class="badge">Pref</span></div>
      <div class="row-desc ${expanded ? "" : "collapsed"}">${esc(pr.description)}</div>
    </div>
    <div class="row-control">
      <button class="chevron-btn" type="button" aria-label="Expand description">${expanded ? "⌃" : "⌄"}</button>
      <span class="state-label">${active ? "On" : "Off"}</span>
      <button type="button" class="toggle" role="switch" aria-checked="${active}" aria-label="${esc(pr.title)}"></button>
    </div>
  `;
  div.querySelector(".chevron-btn").addEventListener("click", () => {
    if (expandedDescs.has(pr.id)) expandedDescs.delete(pr.id); else expandedDescs.add(pr.id);
    renderContent();
  });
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
  updateTopStatus();
  if (res.message) {
    document.getElementById("status-text").textContent = res.message;
  } else if (res.warnings?.length) {
    document.getElementById("status-text").textContent = res.warnings[0];
  }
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
  document.getElementById("modal-title").textContent = rep.fail === 0
    ? `Applied cleanly — ${rep.pass} verified`
    : `Applied with ${rep.fail} issue(s)`;

  const details = [
    ...(rep.policies || []).map((p) => `<div><span class="badge badge-${p.status.toLowerCase()}">${p.status}</span> <strong>${esc(p.name)}</strong>: ${esc(p.detail)}</div>`),
    ...(rep.prefs || []).map((p) => `<div><span class="badge badge-${p.status.toLowerCase()}">${p.status}</span> <strong>${esc(p.id)}</strong>: ${esc(p.detail)}</div>`),
    ...(rep.manual || []).map((m) => `<div><span class="badge">MANUAL</span> <strong>${esc(m.title)}</strong>: ${esc(m.description)}</div>`),
  ].join("");

  document.getElementById("modal-body").innerHTML = `
    <p>Restart Brave and open <code>brave://policy</code> to confirm active policies.</p>
    <p><strong>${rep.pass}</strong> PASS • <strong>${rep.fail}</strong> FAIL • <strong>${rep.manual_count}</strong> MANUAL</p>
    <div style="display:flex;flex-direction:column;gap:6px;margin-top:8px">${details}</div>
  `;
  document.getElementById("modal-actions").innerHTML = `<button id="modal-ok" class="btn btn-primary" type="button">Close</button>`;
  mb.hidden = false;
  document.getElementById("modal-ok").onclick = () => { mb.hidden = true; };
}

async function triggerApply() {
  document.getElementById("status-text").textContent = "Applying...";
  const res = await app.Apply();
  boot = await app.GetBootstrap();
  applyActionResult(res);
  if (res.verify) showVerifyModal(res.verify);
}

document.getElementById("btn-banner-recheck").addEventListener("click", async () => {
  boot = await app.GetBootstrap();
  updateTopStatus();
});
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

document.getElementById("btn-undo").addEventListener("click", async () => {
  const res = await app.UndoBackup();
  boot = await app.GetBootstrap();
  applyActionResult(res);
});
document.getElementById("btn-export").addEventListener("click", async () => applyActionResult(await app.ExportConfig()));
document.getElementById("btn-import").addEventListener("click", async () => applyActionResult(await app.ImportConfig()));
document.getElementById("btn-resync").addEventListener("click", async () => applyActionResult(await app.Resync()));
document.getElementById("btn-reset").addEventListener("click", async () => {
  if (confirm("Clear all staged settings? Click Apply Settings afterwards to remove policies from the system.")) {
    applyActionResult(await app.ResetStaged());
  }
});
document.getElementById("btn-apply").addEventListener("click", triggerApply);

function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

init();
