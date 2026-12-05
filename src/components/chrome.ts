import { icon, mygoCompassEmblem, mygoFiveMarks } from "../icons";
import { deriveInboxEntries, isInboxDismissed, readDismissedInbox } from "../inbox";
import { countLocalBound, countLocalDirty, isSyncing, NAV, state } from "../state";

export function renderShell(): string {
  const nav = NAV.map(
    (item) => `<a class="top-nav-link" href="#/${item.page}" data-nav="${item.page}" title="${item.hint}">
      <span>${item.label}</span>
      ${item.page === "inbox" ? '<span class="top-nav-count" id="nav-inbox-count" hidden>0</span>' : ""}
      ${item.page === "projects" ? '<span class="top-nav-count" id="nav-count">—</span>' : ""}
      ${item.page === "overview" ? '<span class="top-nav-dot" id="nav-focus-count" hidden>0</span>' : ""}
    </a>`,
  ).join("");

  return `<div class="app-shell">
    <div class="frameless-resize-strip" aria-hidden="true">
      <span class="fr-nw" data-win-resize="nw"></span>
      <span class="fr-n" data-win-resize="n"></span>
      <span class="fr-ne" data-win-resize="ne"></span>
    </div>

    <header class="topbar" id="titlebar">
      <div class="topbar-brand">
        <a class="brand-link" href="#/overview" title="返回迷星星盘">
          ${mygoCompassEmblem(22)}
          <strong class="brand-word">VibeDeck</strong>
          ${mygoFiveMarks("rail-marks")}
        </a>
        <span class="topbar-sep" aria-hidden="true">/</span>
        <span class="topbar-meta" id="topbar-meta">正在读取本地工作区…</span>
      </div>

      <nav class="top-nav" aria-label="主导航">${nav}</nav>

      <div class="topbar-actions">
        <button class="top-icon-btn" type="button" data-action="open-palette" title="快速跳转与命令（Ctrl+K）" aria-label="快速跳转">
          ${icon("search", 15)}
        </button>
        <button class="top-icon-btn" type="button" data-action="inspect-local" id="local-scan-button" title="巡检已绑定的本地 Git 仓库状态" aria-label="巡检本地 Git" hidden>
          ${icon("branch", 15)}
        </button>
        <button class="top-icon-btn" type="button" data-action="toggle-theme" id="theme-button" title="切换星图深色 / 晴空蓝图浅色" aria-label="切换浅色/深色主题">
          ${icon("moon", 15)}
        </button>
        <button class="btn btn-ghost btn-small" type="button" id="update-pill" hidden><span></span></button>
        <button class="btn btn-primary btn-small sync-pill" type="button" data-action="sync" id="sync-button" title="从 GitHub 同步仓库与明细">
          ${icon("sync", 13)}<span id="sync-label">同步</span>
        </button>
        <div class="window-controls" aria-label="窗口控制">
          <button class="win-ctrl-btn" type="button" data-action="win-minimize" title="最小化" aria-label="最小化">
            <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M1 5h8" stroke="currentColor" stroke-width="1.15" stroke-linecap="round"/></svg>
          </button>
          <button class="win-ctrl-btn" type="button" data-action="win-maximize" id="win-maximize-btn" title="最大化" aria-label="最大化">
            <svg class="win-icon-max" width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><rect x="1.25" y="1.25" width="7.5" height="7.5" rx="0.8" fill="none" stroke="currentColor" stroke-width="1.1"/></svg>
            <svg class="win-icon-restore" width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M2.8 3.2V1.8a.6.6 0 0 1 .6-.6h4.8a.6.6 0 0 1 .6.6v4.8a.6.6 0 0 1-.6.6H6.8" fill="none" stroke="currentColor" stroke-width="1.05"/><rect x="1.2" y="3.2" width="5.6" height="5.6" rx="0.6" fill="none" stroke="currentColor" stroke-width="1.05"/></svg>
          </button>
          <button class="win-ctrl-btn is-close" type="button" data-action="win-close" title="关闭" aria-label="关闭">
            <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M1.5 1.5l7 7M8.5 1.5l-7 7" stroke="currentColor" stroke-width="1.15" stroke-linecap="round"/></svg>
          </button>
        </div>
      </div>
      <div class="topbar-sync-track" id="topbar-sync-track" hidden><i id="topbar-sync-fill" style="width:0%"></i></div>
    </header>

    <main class="main" id="main">
      <div class="page-host" id="page"></div>
    </main>

    <div id="palette-root"></div>
    <div id="onboarding-root"></div>
    <div id="discover-root"></div>
    <div id="remove-root"></div>
    <div id="toast-root"></div>
  </div>`;
}

export function syncPercent(): number {
  if (!state.sync || state.sync.total === 0) return isSyncing() ? 18 : 0;
  return Math.max(6, Math.min(100, Math.round((state.sync.done / state.sync.total) * 100)));
}

export function syncStatusLabel(): string {
  if (state.sync && (state.sync.status === "running" || state.sync.status === "connecting")) {
    return state.sync.total > 0 ? `${state.sync.done}/${state.sync.total}` : "同步中…";
  }
  return "同步";
}

export function updateChromeView(effectiveDark: boolean): void {
  const snapshot = state.snapshot;
  const syncing = isSyncing();

  const meta = document.querySelector<HTMLElement>("#topbar-meta");
  if (meta) {
    if (!snapshot) {
      meta.textContent = state.loading ? "正在读取…" : "离线";
    } else if (state.detailID && state.detail?.project.name) {
      meta.textContent = state.detail.project.name;
    } else {
      const bound = countLocalBound(snapshot.projects);
      const dirty = countLocalDirty(snapshot.projects);
      const parts = [
        `${snapshot.stats.total} 星`,
        dirty > 0 ? `${dirty} 待提交` : bound > 0 ? `${bound} 已绑本地` : "",
      ].filter(Boolean);
      meta.textContent = parts.join(" · ");
    }
  }

  document.querySelectorAll<HTMLElement>("[data-nav]").forEach((item) => {
    const page = item.dataset.nav;
    const active = Boolean((page === state.page && !state.detailID) || (state.detailID && page === "projects"));
    item.classList.toggle("active", active);
    if (active) item.setAttribute("aria-current", "page");
    else item.removeAttribute("aria-current");
  });

  const count = document.querySelector<HTMLElement>("#nav-count");
  if (count) count.textContent = snapshot ? String(snapshot.projects.length) : "—";

  const inboxCount = document.querySelector<HTMLElement>("#nav-inbox-count");
  if (inboxCount) {
    const dismissed = snapshot ? readDismissedInbox(snapshot.dataPath) : {};
    const active = deriveInboxEntries(snapshot?.projects ?? [], state.localMap)
      .filter((entry) => !isInboxDismissed(entry, dismissed)).length;
    inboxCount.hidden = active === 0;
    inboxCount.textContent = String(active);
  }

  const focusCount = document.querySelector<HTMLElement>("#nav-focus-count");
  if (focusCount && snapshot) {
    const focused = snapshot.projects.filter((p) => p.focus).length;
    focusCount.hidden = focused === 0;
    focusCount.textContent = String(focused);
  }

  document.querySelector(".rail-marks")?.classList.toggle("is-pulsing", syncing);

  const track = document.querySelector<HTMLElement>("#topbar-sync-track");
  const fill = document.querySelector<HTMLElement>("#topbar-sync-fill");
  if (track && fill) {
    track.hidden = !syncing;
    fill.style.width = `${syncPercent()}%`;
  }

  const updatePill = document.querySelector<HTMLButtonElement>("#update-pill");
  if (updatePill) {
    const update = state.update;
    const ready = update?.status === "ready";
    const downloading = update?.status === "downloading";
    const available = update?.status === "available";
    updatePill.hidden = !ready && !downloading && !available;
    updatePill.disabled = downloading;
    updatePill.dataset.action = ready ? "relaunch-update" : "goto-update";
    updatePill.classList.toggle("btn-primary", ready);
    updatePill.classList.toggle("btn-ghost", !ready);
    const label = ready ? "重启更新" : downloading ? `更新中 ${update.percent ?? 0}%` : `新版本 v${update?.availableVersion ?? ""}`;
    updatePill.title = label;
    const text = updatePill.querySelector("span");
    if (text) text.textContent = label;
  }

  const syncLabel = document.querySelector<HTMLElement>("#sync-label");
  if (syncLabel) syncLabel.textContent = syncStatusLabel();

  const syncButton = document.querySelector<HTMLButtonElement>("#sync-button");
  if (syncButton) {
    syncButton.classList.toggle("is-busy", syncing);
    syncButton.disabled = syncing;
  }

  const localScanBtn = document.querySelector<HTMLButtonElement>("#local-scan-button");
  if (localScanBtn) {
    const bound = snapshot ? countLocalBound(snapshot.projects) : 0;
    localScanBtn.hidden = !snapshot?.canManageLocal || bound === 0;
    localScanBtn.disabled = state.localScanning;
    localScanBtn.classList.toggle("is-busy", state.localScanning);
  }

  const themeBtn = document.querySelector<HTMLButtonElement>("#theme-button");
  if (themeBtn) {
    themeBtn.innerHTML = icon(effectiveDark ? "sun" : "moon", 15);
    themeBtn.title = effectiveDark ? "切换到晴空蓝图浅色模式" : "切换到天文馆星图深色模式";
  }

  document.title =
    state.detailID && state.detail?.project.name ? `${state.detail.project.name} — VibeDeck` : "VibeDeck";
}
