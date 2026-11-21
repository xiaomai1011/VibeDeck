import DOMPurify from "dompurify";

import { Service, events, type ConnectionInfo, type ProjectCard, type ProjectDetail, type SettingsInput, type Snapshot, type Stage, type SyncProgress, type UserProfile } from "./mygo";
import { brandMark, icon, type IconName } from "./icons";
import {
  attentionReason,
  daysSince,
  donut,
  emptyState,
  escapeHTML,
  externalLink,
  formatBytes,
  formatNumber,
  healthBar,
  healthRing,
  healthTone,
  iconButton,
  initials,
  languageColor,
  longDate,
  monogram,
  relativeTime,
  shortDate,
  sparkline,
  stageBadge,
  stageMeta,
  truncate,
} from "./ui";

type PageName = "overview" | "projects" | "insights" | "settings";
type Visibility = "all" | "public" | "private" | "fork" | "pinned";
type SortKey = "pushed" | "health" | "stars" | "name";
type Theme = "auto" | "light" | "dark";
type Tone = "default" | "error" | "success";

interface ViewState {
  snapshot: Snapshot | null;
  detail: ProjectDetail | null;
  detailLoading: boolean;
  loading: boolean;
  error: string;
  page: PageName;
  detailID: number | null;
  query: string;
  stage: Stage | "all";
  visibility: Visibility;
  sort: SortKey;
  tag: string | null;
  sync: SyncProgress | null;
  syncing: boolean;
  theme: Theme;
  paletteOpen: boolean;
  paletteQuery: string;
  paletteIndex: number;
  toast: { message: string; tone: Tone } | null;
}

interface PaletteItem {
  label: string;
  hint: string;
  icon: IconName;
  group: string;
  run: () => void;
}

const THEME_KEY = "vibedeck:theme";
const NAV: Array<{ page: PageName; label: string; icon: IconName; hint: string }> = [
  { page: "overview", label: "总览", icon: "overview", hint: "今天先做什么" },
  { page: "projects", label: "项目", icon: "projects", hint: "全部仓库与整理" },
  { page: "insights", label: "洞察", icon: "insights", hint: "语言、节奏与健康" },
  { page: "settings", label: "设置", icon: "settings", hint: "连接 GitHub" },
];

const PAGE_TITLE: Record<PageName, string> = {
  overview: "总览",
  projects: "项目",
  insights: "洞察",
  settings: "设置",
};

function readTheme(): Theme {
  try {
    const stored = localStorage.getItem(THEME_KEY);
    if (stored === "light" || stored === "dark" || stored === "auto") return stored;
  } catch {
    // Storage can be unavailable; the system preference still works.
  }
  return "auto";
}

const state: ViewState = {
  snapshot: null,
  detail: null,
  detailLoading: false,
  loading: true,
  error: "",
  page: "overview",
  detailID: null,
  query: "",
  stage: "all",
  visibility: "all",
  sort: "pushed",
  tag: null,
  sync: null,
  syncing: false,
  theme: readTheme(),
  paletteOpen: false,
  paletteQuery: "",
  paletteIndex: 0,
  toast: null,
};

let root: HTMLElement;
let pageEl: HTMLElement;
let paletteRoot: HTMLElement;
let toastRoot: HTMLElement;
let paletteItems: PaletteItem[] = [];
let toastTimer: number | undefined;
let syncClearTimer: number | undefined;
let refreshLock = false;
let detailRequest = 0;

/* ------------------------------------------------------------------ */
/* Boot and shell                                                      */
/* ------------------------------------------------------------------ */

function shell(): string {
  const nav = NAV.map(
    (item) => `<a class="nav-item" href="#/${item.page}" data-nav="${item.page}" title="${item.hint}">
      <span class="nav-icon">${icon(item.icon, 19)}</span>
      <span class="nav-label">${item.label}</span>
      ${item.page === "projects" ? '<span class="nav-count" id="nav-count">—</span>' : ""}
    </a>`,
  ).join("");
  return `<div class="app-shell">
    <header class="titlebar" id="titlebar">
      <div class="titlebar-brand">
        ${brandMark(22)}
        <span class="brand-word">VibeDeck</span>
        <span class="brand-divider"></span>
        <span class="crumb" id="page-crumb">总览</span>
      </div>
      <div class="titlebar-actions">
        <button class="sync-pill" type="button" data-action="sync" id="sync-button" title="从 GitHub 同步项目">
          ${icon("sync", 15)}<span id="sync-label">同步</span>
        </button>
        <button class="icon-btn title-btn" type="button" data-action="toggle-theme" id="theme-button" title="切换深浅色" aria-label="切换深浅色">${icon("moon", 17)}</button>
        <button class="command-pill" type="button" data-action="open-palette" title="打开命令面板（Ctrl+K）">
          ${icon("search", 14)}<span>搜索</span><kbd>Ctrl K</kbd>
        </button>
      </div>
    </header>
    <div class="app-body">
      <aside class="sidebar">
        <div class="sidebar-section-label">工作台</div>
        <nav class="nav">${nav}</nav>
        <div class="sidebar-spacer"></div>
        <div class="sidebar-sync" id="sidebar-sync"></div>
        <a class="user-chip" href="#/settings" data-nav="settings" title="设置与账户">
          <span class="avatar" id="sidebar-avatar"></span>
          <span class="user-copy"><b id="sidebar-login">xiaomai1011</b><small>GitHub workspace</small></span>
          ${icon("settings", 15)}
        </a>
        <p class="sidebar-footnote">本地优先 · 数据留在这台电脑</p>
      </aside>
      <main class="main" id="main"><div class="page-host" id="page"></div></main>
    </div>
    <div id="palette-root"></div>
    <div id="toast-root"></div>
  </div>`;
}

async function boot(): Promise<void> {
  root = document.querySelector<HTMLElement>("#app")!;
  root.innerHTML = shell();
  pageEl = document.querySelector<HTMLElement>("#page")!;
  paletteRoot = document.querySelector<HTMLElement>("#palette-root")!;
  toastRoot = document.querySelector<HTMLElement>("#toast-root")!;
  applyThemeAttribute();
  bindEvents();
  updateChrome();
  render();
  try {
    state.snapshot = await Service.getSnapshot();
    state.error = "";
  } catch (error) {
    state.error = messageOf(error);
  }
  state.loading = false;
  await applyRoute();
  render();
}

function bindEvents(): void {
  document.addEventListener("click", onDocumentClick);
  document.addEventListener("submit", onDocumentSubmit);
  document.addEventListener("input", onDocumentInput);
  document.addEventListener("change", onDocumentChange);
  document.addEventListener("keydown", onDocumentKeydown);
  window.addEventListener("hashchange", () => {
    void applyRoute();
  });
  events.syncProgress.on(onSyncProgress);
  window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => {
    if (state.theme === "auto") {
      applyThemeAttribute();
      updateChrome();
    }
  });
}

/* ------------------------------------------------------------------ */
/* Routing                                                             */
/* ------------------------------------------------------------------ */

function parseHash(): { page: PageName; detailID: number | null } {
  const raw = location.hash.replace(/^#\/?/, "");
  const [segment, second] = raw.split("/");
  if (segment === "project" && second) {
    const id = Number(second);
    if (Number.isFinite(id) && id > 0) return { page: "projects", detailID: id };
  }
  if (segment === "overview" || segment === "projects" || segment === "insights" || segment === "settings") {
    return { page: segment, detailID: null };
  }
  return { page: "overview", detailID: null };
}

async function applyRoute(): Promise<void> {
  const parsed = parseHash();
  state.page = parsed.page;
  if (parsed.detailID) {
    state.detailID = parsed.detailID;
    state.detail = null;
    state.detailLoading = true;
    render();
    await loadDetail(parsed.detailID);
  } else {
    state.detailID = null;
    state.detail = null;
    state.detailLoading = false;
  }
  updateChrome();
  render();
  document.querySelector<HTMLElement>("#main")?.scrollTo({ top: 0 });
}

async function loadDetail(id: number): Promise<void> {
  const request = ++detailRequest;
  state.detailLoading = true;
  try {
    const detail = await Service.getProject(id);
    if (request !== detailRequest) return;
    state.detail = detail;
  } catch (error) {
    if (request !== detailRequest) return;
    state.detail = null;
    state.error = messageOf(error);
  } finally {
    if (request === detailRequest) {
      state.detailLoading = false;
      render();
    }
  }
}

function navigate(page: PageName): void {
  const hash = `#/${page}`;
  if (location.hash === hash) {
    void applyRoute();
  } else {
    location.hash = hash;
  }
}

function openProject(id: number): void {
  location.hash = `#/project/${id}`;
}

function backToProjects(): void {
  const from = state.page;
  if (from === "settings" || from === "insights") {
    location.hash = "#/projects";
    return;
  }
  if (location.hash.startsWith("#/project/")) {
    location.hash = "#/projects";
  } else {
    navigate("projects");
  }
}

/* ------------------------------------------------------------------ */
/* Click / input / keyboard dispatch                                   */
/* ------------------------------------------------------------------ */

function onDocumentClick(event: MouseEvent): void {
  const target = event.target as HTMLElement;
  const external = target.closest<HTMLAnchorElement>("a[data-external]");
  if (external) {
    event.preventDefault();
    void Service.openExternal(external.href).catch((error) => toast(messageOf(error), "error"));
    return;
  }
  const actionEl = target.closest<HTMLElement>("[data-action]");
  if (!actionEl) {
    if (target.classList.contains("palette-backdrop")) closePalette();
    return;
  }
  const action = actionEl.dataset.action ?? "";
  const id = Number(actionEl.dataset.id ?? "0");
  switch (action) {
    case "sync":
      void triggerSync();
      break;
    case "toggle-theme":
      setTheme(effectiveDark() ? "light" : "dark");
      break;
    case "open-palette":
      openPalette();
      break;
    case "close-palette":
      closePalette();
      break;
    case "palette-item": {
      const index = Number(actionEl.dataset.index ?? "-1");
      runPaletteItem(index);
      break;
    }
    case "open-project":
      openProject(id);
      break;
    case "pin-project":
      void togglePin(id);
      break;
    case "back":
      backToProjects();
      break;
    case "go-projects":
      navigate("projects");
      break;
    case "go-insights":
      navigate("insights");
      break;
    case "go-settings":
      navigate("settings");
      break;
    case "retry":
      void reloadEverything();
      break;
    case "test-connection":
      void testConnection();
      break;
    case "clear-token":
      void clearToken();
      break;
    case "export":
      void exportData();
      break;
    case "copy-path":
      void copyPath();
      break;
    case "set-theme": {
      const theme = actionEl.dataset.theme as Theme | undefined;
      if (theme === "auto" || theme === "light" || theme === "dark") setTheme(theme);
      break;
    }
    case "set-visibility": {
      const value = actionEl.dataset.visibility as Visibility | undefined;
      if (value) state.visibility = value;
      renderProjectsPage();
      break;
    }
    case "filter-stage": {
      const stage = actionEl.dataset.stage as Stage | undefined;
      if (stage) {
        state.stage = stage;
        state.query = "";
        state.tag = null;
        state.visibility = "all";
        if (state.page === "projects" && !state.detailID) renderProjectsPage();
        else navigate("projects");
      }
      break;
    }
    case "filter-tag": {
      const tag = actionEl.dataset.tag ?? "";
      state.tag = tag || null;
      state.query = "";
      state.stage = "all";
      state.visibility = "all";
      if (state.page === "projects" && !state.detailID) {
        renderProjectsPage();
        const tagRow = document.querySelector<HTMLElement>(".tag-filter-row");
        if (tagRow) {
          tagRow.querySelectorAll<HTMLElement>(".tag-chip").forEach((chip) => {
            chip.classList.toggle("active", chip.dataset.tag === state.tag);
          });
        }
      } else {
        navigate("projects");
      }
      break;
    }
    case "clear-filters":
      state.query = "";
      state.stage = "all";
      state.visibility = "all";
      state.tag = null;
      render();
      break;
    case "clear-search":
      state.query = "";
      render();
      focusSearch();
      break;
    case "focus-search":
      focusSearch();
      break;
    default:
      break;
  }
}

async function reloadEverything(): Promise<void> {
  state.loading = true;
  state.error = "";
  render();
  try {
    state.snapshot = await Service.getSnapshot();
    await applyRoute();
  } catch (error) {
    state.error = messageOf(error);
  } finally {
    state.loading = false;
    render();
  }
}

function onDocumentSubmit(event: SubmitEvent): void {
  const form = event.target;
  if (!(form instanceof HTMLFormElement)) return;
  event.preventDefault();
  if (form.id === "meta-form") {
    void saveMeta(form);
  } else if (form.id === "settings-form") {
    void saveSettings(form);
  }
}

function onDocumentInput(event: Event): void {
  const target = event.target;
  if (!(target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement)) return;
  if (target.id === "project-search") {
    state.query = target.value;
    updateProjectResults();
  } else if (target.id === "palette-input") {
    state.paletteQuery = target.value;
    state.paletteIndex = 0;
    renderPaletteList();
  }
}

function onDocumentChange(event: Event): void {
  const target = event.target;
  if (!(target instanceof HTMLSelectElement)) return;
  if (target.id === "stage-filter") {
    state.stage = target.value as Stage | "all";
    renderProjectsPage();
  } else if (target.id === "sort-select") {
    state.sort = target.value as SortKey;
    renderProjectsPage();
  }
}

function onDocumentKeydown(event: KeyboardEvent): void {
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
    event.preventDefault();
    state.paletteOpen ? closePalette() : openPalette();
    return;
  }
  if (state.paletteOpen) {
    if (event.key === "Escape") {
      event.preventDefault();
      closePalette();
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      movePalette(1);
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      movePalette(-1);
    } else if (event.key === "Enter") {
      event.preventDefault();
      runPaletteItem(state.paletteIndex);
    }
    return;
  }
  if (event.key === "Escape") {
    const active = document.activeElement;
    if (active instanceof HTMLElement && active.matches("#project-search")) {
      state.query = "";
      active.blur();
      renderProjectsPage();
    }
    return;
  }
  const target = event.target as HTMLElement;
  const isTyping = target.matches("input, textarea, select, [contenteditable=true]");
  if (event.key === "/" && !isTyping && state.page === "projects") {
    event.preventDefault();
    focusSearch();
  }
  if (event.key === "Enter" && target.matches("[data-action=open-project][tabindex]")) {
    event.preventDefault();
    openProject(Number(target.dataset.id));
  }
}

function focusSearch(): void {
  const input = document.querySelector<HTMLInputElement>("#project-search");
  input?.focus();
  input?.setSelectionRange(input.value.length, input.value.length);
}

/* ------------------------------------------------------------------ */
/* Rendering                                                           */
/* ------------------------------------------------------------------ */

function render(): void {
  if (!pageEl) return;
  pageEl.innerHTML = renderPage();
  updateChrome();
  renderPalette();
}

function renderPage(): string {
  if (state.loading) return loadingPage();
  if (state.error && !state.snapshot) return errorPage(state.error);
  if (state.page === "projects" && state.detailID) return detailPage();
  switch (state.page) {
    case "projects":
      return projectsPage();
    case "insights":
      return insightsPage();
    case "settings":
      return settingsPage();
    default:
      return overviewPage();
  }
}

function updateChrome(): void {
  const snapshot = state.snapshot;
  const crumb = document.querySelector<HTMLElement>("#page-crumb");
  if (crumb) {
    crumb.textContent = state.detailID ? "项目 / 详情" : PAGE_TITLE[state.page];
  }
  document.querySelectorAll<HTMLElement>("[data-nav]").forEach((item) => {
    const page = item.dataset.nav;
    const active = page === state.page || (state.page === "projects" && page === "projects");
    item.classList.toggle("active", Boolean(active && !state.detailID) || Boolean(state.detailID && page === "projects"));
  });
  const count = document.querySelector<HTMLElement>("#nav-count");
  if (count) count.textContent = snapshot ? String(snapshot.projects.length) : "—";
  const login = document.querySelector<HTMLElement>("#sidebar-login");
  if (login) login.textContent = snapshot?.user.login || "未连接";
  const avatar = document.querySelector<HTMLElement>("#sidebar-avatar");
  if (avatar) avatar.innerHTML = avatarHTML(snapshot?.user ?? null, 30);
  renderSyncWidgets();
  const syncLabel = document.querySelector<HTMLElement>("#sync-label");
  if (syncLabel) syncLabel.textContent = syncStatusLabel();
  const syncButton = document.querySelector<HTMLButtonElement>("#sync-button");
  if (syncButton) {
    syncButton.classList.toggle("is-busy", isSyncing());
    syncButton.disabled = isSyncing();
  }
  const themeButton = document.querySelector<HTMLElement>("#theme-button");
  if (themeButton) {
    themeButton.innerHTML = icon(effectiveDark() ? "sun" : "moon", 17);
    themeButton.setAttribute("title", `当前${state.theme === "auto" ? "跟随系统" : state.theme === "dark" ? "深色" : "浅色"}，点击切换`);
  }
  document.title = state.detailID ? "项目详情 · VibeDeck" : `${PAGE_TITLE[state.page]} · VibeDeck`;
  renderToast();
}

function isSyncing(): boolean {
  return state.syncing || state.sync?.status === "running" || state.sync?.status === "connecting" || Boolean(state.snapshot?.syncRunning);
}

function syncStatusLabel(): string {
  if (state.sync && (state.sync.status === "running" || state.sync.status === "connecting")) {
    return state.sync.total > 0 ? `${state.sync.done}/${state.sync.total}` : "连接中";
  }
  return "同步";
}

function renderSyncWidgets(): void {
  const slot = document.querySelector<HTMLElement>("#sidebar-sync");
  if (!slot) return;
  const snapshot = state.snapshot;
  const syncing = isSyncing();
  const status = syncing
    ? state.sync?.total
      ? `正在读取 ${state.sync.done}/${state.sync.total}`
      : state.sync?.message || "正在连接 GitHub…"
    : snapshot
      ? lastSyncLabel(snapshot)
      : "还没有同步";
  const tone = snapshot?.lastSyncStatus === "error" ? "error" : syncing ? "busy" : "idle";
  slot.innerHTML = `<div class="sync-widget">
    <div class="sync-widget-row"><span class="status-dot ${tone}"></span><span>${escapeHTML(status)}</span></div>
    <div class="sync-track"><i style="width:${syncPercent()}%"></i></div>
    <button class="text-btn" type="button" data-action="sync" ${syncing ? "disabled" : ""}>${syncing ? "同步中…" : "立即同步"}</button>
  </div>`;
}

function syncPercent(): number {
  if (!state.sync || state.sync.total === 0) return isSyncing() ? 12 : 0;
  return Math.max(4, Math.min(100, Math.round((state.sync.done / state.sync.total) * 100)));
}

function lastSyncLabel(snapshot: Snapshot): string {
  if (snapshot.lastSyncStatus === "seed") return "内置示例 · 可同步最新";
  if (!snapshot.lastSync) return "还没有同步";
  return `同步于 ${relativeTime(snapshot.lastSync)}`;
}

/* ------------------------------------------------------------------ */
/* Theme, toast, palette                                               */
/* ------------------------------------------------------------------ */

function effectiveDark(): boolean {
  if (state.theme === "dark") return true;
  if (state.theme === "light") return false;
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

function applyThemeAttribute(): void {
  const resolved = state.theme === "auto" ? (window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light") : state.theme;
  document.documentElement.dataset.theme = resolved;
  document.documentElement.dataset.themeMode = state.theme;
  document.documentElement.style.colorScheme = resolved;
}

function setTheme(theme: Theme): void {
  state.theme = theme;
  applyThemeAttribute();
  try {
    localStorage.setItem(THEME_KEY, theme);
  } catch {
    // Not critical.
  }
  updateChrome();
  if (state.page === "settings") render();
}

function toast(message: string, tone: Tone = "default"): void {
  state.toast = { message, tone };
  renderToast();
  if (toastTimer) window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    state.toast = null;
    renderToast();
  }, 4200);
}

function renderToast(): void {
  if (!toastRoot) return;
  if (!state.toast) {
    toastRoot.innerHTML = "";
    return;
  }
  const tone = state.toast.tone;
  toastRoot.innerHTML = `<div class="toast toast-${tone}" role="status">
    <span class="toast-icon">${icon(tone === "error" ? "alert" : tone === "success" ? "check" : "spark", 17)}</span>
    <span>${escapeHTML(state.toast.message)}</span>
  </div>`;
}

function paletteCandidates(): PaletteItem[] {
  const actions: PaletteItem[] = [
    ...NAV.map((item) => ({
      label: `打开${item.label}`,
      hint: item.hint,
      icon: item.icon,
      group: "页面",
      run: () => navigate(item.page),
    })),
    { label: "同步 GitHub", hint: "拉取仓库、README、提交与 releases", icon: "sync", group: "操作", run: () => void triggerSync() },
    { label: "导出工作区数据", hint: "保存为一份 JSON", icon: "download", group: "操作", run: () => void exportData() },
    {
      label: effectiveDark() ? "切换到浅色" : "切换到深色",
      hint: "外观会在本地记住",
      icon: effectiveDark() ? "sun" : "moon",
      group: "操作",
      run: () => setTheme(effectiveDark() ? "light" : "dark"),
    },
  ];
  const projects = state.snapshot?.projects ?? [];
  const projectItems: PaletteItem[] = projects.map((project) => ({
    label: project.name,
    hint: project.description || project.fullName,
    icon: "projects",
    group: "项目",
    run: () => openProject(project.id),
  }));
  return [...actions, ...projectItems];
}

function filteredPalette(): PaletteItem[] {
  const query = state.paletteQuery.trim().toLowerCase();
  const all = paletteCandidates();
  if (!query) return all.slice(0, 12);
  return all
    .filter((item) => `${item.label} ${item.hint} ${item.group}`.toLowerCase().includes(query))
    .slice(0, 12);
}

function openPalette(): void {
  if (!paletteRoot) return;
  state.paletteOpen = true;
  state.paletteQuery = "";
  state.paletteIndex = 0;
  paletteRoot.innerHTML = `<div class="palette-backdrop">
    <div class="palette" role="dialog" aria-modal="true" aria-label="命令面板">
      <div class="palette-search">${icon("search", 18)}<input id="palette-input" type="text" placeholder="搜索项目或输入命令…" autocomplete="off" spellcheck="false"/><kbd>ESC</kbd></div>
      <div class="palette-list" id="palette-list"></div>
      <div class="palette-foot"><span><kbd>↑</kbd><kbd>↓</kbd> 选择</span><span><kbd>↵</kbd> 打开</span><span>VibeDeck</span></div>
    </div>
  </div>`;
  renderPaletteList();
  requestAnimationFrame(() => document.querySelector<HTMLInputElement>("#palette-input")?.focus());
}

function closePalette(): void {
  state.paletteOpen = false;
  state.paletteQuery = "";
  if (paletteRoot) paletteRoot.innerHTML = "";
}

function renderPalette(): void {
  if (state.paletteOpen) renderPaletteList();
}

function renderPaletteList(): void {
  const list = document.querySelector<HTMLElement>("#palette-list");
  if (!list) return;
  paletteItems = filteredPalette();
  if (paletteItems.length === 0) {
    list.innerHTML = `<div class="palette-empty">${icon("search", 22)}<p>没有匹配的项目或命令</p><small>试试项目名、语言或标签</small></div>`;
    return;
  }
  if (state.paletteIndex >= paletteItems.length) state.paletteIndex = 0;
  list.innerHTML = paletteItems
    .map(
      (item, index) => `<button type="button" class="palette-item ${index === state.paletteIndex ? "active" : ""}" data-action="palette-item" data-index="${index}">
        <span class="palette-icon">${icon(item.icon, 16)}</span>
        <span class="palette-copy"><b>${escapeHTML(item.label)}</b><small>${escapeHTML(truncate(item.hint, 72))}</small></span>
        <span class="palette-group">${item.group}</span>
        <kbd class="palette-enter">↵</kbd>
      </button>`,
    )
    .join("");
  const active = list.querySelector<HTMLElement>(".palette-item.active");
  active?.scrollIntoView({ block: "nearest" });
}

function movePalette(direction: number): void {
  if (paletteItems.length === 0) return;
  state.paletteIndex = (state.paletteIndex + direction + paletteItems.length) % paletteItems.length;
  const items = document.querySelectorAll<HTMLElement>(".palette-item");
  items.forEach((item, index) => item.classList.toggle("active", index === state.paletteIndex));
  items[state.paletteIndex]?.scrollIntoView({ block: "nearest" });
}

function runPaletteItem(index: number): void {
  const item = paletteItems[index];
  if (!item) return;
  closePalette();
  item.run();
}

/* ------------------------------------------------------------------ */
/* Data actions                                                        */
/* ------------------------------------------------------------------ */

async function triggerSync(): Promise<void> {
  if (isSyncing()) return;
  state.syncing = true;
  state.sync = { status: "connecting", done: 0, total: 0, message: "正在连接 GitHub…", at: new Date().toISOString() };
  updateChrome();
  if (state.page === "settings" || state.page === "overview") render();
  try {
    await Service.syncNow();
  } catch (error) {
    if (state.sync?.status !== "error") {
      state.sync = { status: "error", done: 0, total: 0, message: messageOf(error), at: new Date().toISOString() };
      toast(messageOf(error), "error");
      updateChrome();
    }
  } finally {
    state.syncing = false;
    updateChrome();
    scheduleSyncClear();
  }
}

function onSyncProgress(progress: SyncProgress): void {
  state.sync = progress;
  state.syncing = progress.status === "connecting" || progress.status === "running";
  if (progress.status === "error") {
    toast(progress.message || "同步失败", "error");
  }
  updateChrome();
  if (progress.status === "done" || progress.status === "error") {
    if (progress.status === "done") toast(progress.message || "同步完成", "success");
    void refreshAfterSync();
  }
}

async function refreshAfterSync(): Promise<void> {
  if (refreshLock) return;
  refreshLock = true;
  try {
    state.snapshot = await Service.getSnapshot();
    state.error = "";
    if (state.detailID) {
      try {
        state.detail = await Service.getProject(state.detailID);
      } catch {
        state.detail = null;
        location.hash = "#/projects";
      }
    }
    render();
  } catch (error) {
    toast(messageOf(error), "error");
  } finally {
    refreshLock = false;
    state.syncing = false;
    updateChrome();
  }
}

function scheduleSyncClear(): void {
  if (syncClearTimer) window.clearTimeout(syncClearTimer);
  syncClearTimer = window.setTimeout(() => {
    if (!isSyncing()) {
      state.sync = null;
      updateChrome();
    }
  }, 5000);
}

async function togglePin(id: number): Promise<void> {
  const card = state.snapshot?.projects.find((project) => project.id === id);
  if (!card) return;
  try {
    const detail = await Service.saveProjectMeta({
      id,
      stage: card.stage,
      tags: card.tags,
      notes: card.notes,
      nextStep: card.nextStep,
      pinned: !card.pinned,
    });
    replaceProject(detail.project);
    if (state.detail?.project.id === id) state.detail = detail;
    toast(detail.project.pinned ? `已把 ${detail.project.name} 放到甲板顶部` : `已取消置顶 ${detail.project.name}`, "success");
    render();
    void quietlyRefreshSnapshot();
  } catch (error) {
    toast(messageOf(error), "error");
  }
}

async function saveMeta(form: HTMLFormElement): Promise<void> {
  const id = Number(form.dataset.id ?? "0");
  if (!id) return;
  const data = new FormData(form);
  const tags = String(data.get("tags") ?? "")
    .split(/[,，、;；\n]/)
    .map((tag) => tag.trim())
    .filter(Boolean);
  const stage = String(data.get("stage") ?? "building") as Stage;
  const button = form.querySelector<HTMLButtonElement>("button[type=submit]");
  if (button) {
    button.disabled = true;
    button.textContent = "保存中…";
  }
  try {
    const detail = await Service.saveProjectMeta({
      id,
      stage,
      tags,
      notes: String(data.get("notes") ?? ""),
      nextStep: String(data.get("nextStep") ?? ""),
      pinned: data.get("pinned") === "on",
    });
    state.detail = detail;
    replaceProject(detail.project);
    toast("已保存这次整理", "success");
    render();
    void quietlyRefreshSnapshot();
  } catch (error) {
    toast(messageOf(error), "error");
    if (button) {
      button.disabled = false;
      button.textContent = "保存整理";
    }
  }
}

function replaceProject(card: ProjectCard): void {
  if (!state.snapshot) return;
  const index = state.snapshot.projects.findIndex((project) => project.id === card.id);
  if (index >= 0) state.snapshot.projects[index] = card;
}

async function quietlyRefreshSnapshot(): Promise<void> {
  try {
    state.snapshot = await Service.getSnapshot();
    updateChrome();
  } catch {
    // The saved card is already on screen; a failed refresh is not worth a toast.
  }
}

async function testConnection(): Promise<void> {
  const form = document.querySelector<HTMLFormElement>("#settings-form");
  const result = document.querySelector<HTMLElement>("#connection-result");
  if (!form || !result) return;
  const data = new FormData(form);
  const username = String(data.get("username") ?? "").trim();
  const token = String(data.get("token") ?? "").trim();
  result.innerHTML = `<div class="connection-result is-loading"><span class="spinner"></span> 正在和 GitHub 握手…</div>`;
  try {
    const info = await Service.testConnection(username, token);
    result.innerHTML = connectionResultHTML(info);
  } catch (error) {
    result.innerHTML = `<div class="connection-result is-error">${icon("alert", 16)}<p>${escapeHTML(messageOf(error))}</p></div>`;
  }
}

function connectionResultHTML(info: ConnectionInfo): string {
  const ok = info.login !== "" && info.message === "连接成功";
  if (!ok) {
    return `<div class="connection-result is-error">${icon("alert", 17)}<div><b>连接没有通过</b><p>${escapeHTML(info.message)}</p></div></div>`;
  }
  return `<div class="connection-result is-ok">
    ${avatarHTML({ login: info.login, name: info.name, bio: info.bio, avatarURL: info.avatarURL, publicRepos: info.publicRepos, privateRepos: info.privateRepos }, 36)}
    <div><b>${escapeHTML(info.login)}</b><p>${escapeHTML(info.message)} · ${info.publicRepos} 个公开仓库${info.privateRepos ? ` · ${info.privateRepos} 个私有仓库` : ""}</p></div>
    <span class="connection-check">${icon("check", 14)}</span>
  </div>`;
}

async function saveSettings(form: HTMLFormElement): Promise<void> {
  const data = new FormData(form);
  const input: SettingsInput = {
    username: String(data.get("username") ?? "").trim(),
    includeForks: data.get("includeForks") === "on",
    syncOnStart: data.get("syncOnStart") === "on",
    token: String(data.get("token") ?? "").trim(),
    clearToken: false,
  };
  if (!input.username) {
    toast("请填写 GitHub 用户名", "error");
    return;
  }
  const button = form.querySelector<HTMLButtonElement>("button[type=submit]");
  if (button) {
    button.disabled = true;
    button.textContent = input.token ? "验证并保存…" : "保存中…";
  }
  try {
    await Service.saveSettings(input);
    state.snapshot = await Service.getSnapshot();
    toast("设置已保存", "success");
    render();
  } catch (error) {
    toast(messageOf(error), "error");
    if (button) {
      button.disabled = false;
      button.textContent = "保存设置";
    }
  }
}

async function clearToken(): Promise<void> {
  if (!window.confirm("清除保存在系统凭据里的 GitHub Token？环境变量或 gh CLI 提供的 Token 不受影响。")) return;
  const snapshot = state.snapshot;
  if (!snapshot) return;
  try {
    await Service.saveSettings({
      username: snapshot.settings.username,
      includeForks: snapshot.settings.includeForks,
      syncOnStart: snapshot.settings.syncOnStart,
      token: "",
      clearToken: true,
    });
    state.snapshot = await Service.getSnapshot();
    render();
    toast("已清除保存的 Token", "success");
  } catch (error) {
    toast(messageOf(error), "error");
  }
}

async function exportData(): Promise<void> {
  try {
    const path = await Service.exportData();
    if (path) toast(`已导出到 ${path}`, "success");
  } catch (error) {
    toast(messageOf(error), "error");
  }
}

async function copyPath(): Promise<void> {
  const path = state.snapshot?.dataPath;
  if (!path) return;
  try {
    await navigator.clipboard.writeText(path);
    toast("数据路径已复制", "success");
  } catch {
    toast(path);
  }
}

/* ------------------------------------------------------------------ */
/* Page: overview                                                      */
/* ------------------------------------------------------------------ */

function overviewPage(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return loadingPage();
  const projects = snapshot.projects;
  if (projects.length === 0) return emptyWorkspacePage();
  const stats = snapshot.stats;
  const pinned = projects.filter((project) => project.pinned);
  const focus = pinned.find((project) => project.nextStep.trim()) ?? projects.find((project) => project.nextStep.trim()) ?? pinned[0] ?? projects[0]!;
  const attention = projects
    .filter((project) => project.openIssues > 0 || daysSince(project.pushedAt) > 60 || project.health < 60)
    .sort((a, b) => a.health - b.health)
    .slice(0, 4);
  const averageHealth = Math.round(projects.reduce((sum, project) => sum + project.health, 0) / projects.length);
  const commits = projects
    .flatMap((project) => (project.latestCommit ? [{ project, commit: project.latestCommit }] : []))
    .sort((a, b) => new Date(b.commit.date).getTime() - new Date(a.commit.date).getTime())
    .slice(0, 6);
  const weekNow = projects.reduce((sum, project) => sum + (project.activity.at(-1) ?? 0), 0);
  const weekBefore = projects.reduce((sum, project) => sum + (project.activity.at(-2) ?? 0), 0);

  return `<div class="page overview-page">
    ${noticeHTML(snapshot)}
    <section class="hero">
      <div class="hero-copy">
        <p class="eyebrow"><span class="live-dot"></span>${escapeHTML(longDate())} · 项目甲板</p>
        <h1>让每个项目<br>都有<span class="mark">下一手</span>。</h1>
        <p class="hero-sub">${escapeHTML(snapshot.user.name || snapshot.user.login)} 的 ${stats.total} 个项目在甲板上，${stats.active30} 个最近还在发热。先从最小的一步开始。</p>
        <div class="hero-actions">
          <button class="btn btn-primary" type="button" data-action="go-projects">${icon("projects", 16)} 浏览项目</button>
          <button class="btn btn-ghost" type="button" data-action="sync" ${isSyncing() ? "disabled" : ""}>${icon("sync", 15)} ${isSyncing() ? "同步中…" : "同步 GitHub"}</button>
        </div>
      </div>
      <aside class="focus-card">
        <div class="focus-top">
          <span class="kicker">NEXT MOVE</span>
          ${healthRing(focus.health, 62)}
        </div>
        <p class="focus-label">今天可以推进</p>
        <h2>${escapeHTML(focus.name)}</h2>
        <p class="focus-next">${escapeHTML(focus.nextStep.trim() || "还没有写下下一步。打开项目，给它留一句话。")}</p>
        <div class="focus-foot">
          ${stageBadge(focus.stage)}
          <button class="focus-link" type="button" data-action="open-project" data-id="${focus.id}">打开项目 ${icon("arrow", 14)}</button>
        </div>
        <span class="focus-orb"></span>
      </aside>
    </section>

    <section class="stat-grid">
      ${statCard("projects", "项目", stats.total, `${stats.public} 公开 · ${stats.private} 私有`, "projects")}
      ${statCard("activity", "近 30 天活跃", stats.active30, `本周 ${weekNow} 次提交${deltaLabel(weekNow, weekBefore)}`, "spark")}
      ${statCard("stars", "标星总数", stats.stars, `${stats.totalForks} 次 fork · ${stats.openIssues} 个 open issue`, "star")}
      ${statCard("attention", "需要关注", stats.needsAttention, `平均健康度 ${averageHealth} / 100`, "alert", stats.needsAttention > 0 ? "warm" : "")}
    </section>

    <section class="section">
      <div class="section-head">
        <div><p class="kicker">PINNED · ${pinned.length}</p><h2>钉在甲板上的项目</h2></div>
        <button class="text-link" type="button" data-action="go-projects">全部项目 ${icon("arrow", 14)}</button>
      </div>
      ${pinned.length > 0 ? `<div class="pin-grid">${pinned.slice(0, 3).map(pinCard).join("")}</div>` : emptyState("还没有置顶项目", "在项目列表里按下图钉，把最重要的放到这里。", `<button class="btn btn-ghost" data-action="go-projects" type="button">去挑一个</button>`)}
    </section>

    <div class="split-grid">
      <section class="panel attention-panel">
        <div class="panel-head">
          <div><p class="kicker">LOOK BACK</p><h2>需要你回头</h2></div>
          <span class="count-chip">${attention.length}</span>
        </div>
        ${attention.length > 0 ? `<div class="attention-list">${attention.map(attentionRow).join("")}</div>` : `<div class="all-clear">${icon("check", 18)}<p>暂时没有掉队的项目。</p></div>`}
        <div class="panel-foot"><button class="text-link" type="button" data-action="go-insights">看完整洞察 ${icon("arrow", 14)}</button></div>
      </section>

      <section class="panel language-panel">
        <div class="panel-head">
          <div><p class="kicker">STACK</p><h2>语言构成</h2></div>
          <span class="muted-label">${stats.languages.length} 种</span>
        </div>
        ${stats.languages.length > 0 ? donut(stats.languages, stats.total) : emptyState("还没有语言数据", "同步一次 GitHub 就能看到。")}
      </section>
    </div>

    <div class="split-grid split-grid-wide">
      <section class="panel commits-panel">
        <div class="panel-head">
          <div><p class="kicker">LATEST COMMITS</p><h2>最近提交</h2></div>
          <span class="muted-label">跨 ${new Set(commits.map((item) => item.project.id)).size} 个项目</span>
        </div>
        ${commits.length > 0 ? `<div class="commit-list">${commits.map(commitRow).join("")}</div>` : emptyState("还没有提交记录", "同步 GitHub 后，这里会出现最近的动作。")}
      </section>

      <section class="panel stage-panel">
        <div class="panel-head">
          <div><p class="kicker">PIPELINE</p><h2>项目阶段</h2></div>
          <span class="muted-label">${stats.total} 个</span>
        </div>
        <div class="stage-bar">${stats.stages.map((item) => item.count > 0 ? `<i class="stage-seg stage-${stageMeta[item.stage].tone}" style="width:${(item.count / stats.total) * 100}%" title="${stageMeta[item.stage].label} ${item.count}"></i>` : "").join("")}</div>
        <div class="stage-legend">${stats.stages.map((item) => `<div class="stage-legend-row"><span class="stage-dot stage-${stageMeta[item.stage].tone}"></span><span>${stageMeta[item.stage].label}</span><b>${item.count}</b></div>`).join("")}</div>
        <div class="panel-foot"><button class="text-link" type="button" data-action="go-insights">阶段与健康 ${icon("arrow", 14)}</button></div>
      </section>
    </div>
  </div>`;
}

function noticeHTML(snapshot: Snapshot): string {
  if (snapshot.lastSyncError) {
    return `<div class="notice notice-warn">${icon("alert", 16)}<p>${escapeHTML(snapshot.lastSyncError)}</p><a href="#/settings">查看设置</a></div>`;
  }
  if (snapshot.lastSyncStatus === "seed") {
    return `<div class="notice">${icon("spark", 16)}<p>当前展示的是内置示例数据。同步一次 GitHub，就会换成你仓库的实时状态。</p><button type="button" data-action="sync">现在同步</button></div>`;
  }
  return "";
}

function deltaLabel(now: number, before: number): string {
  if (before === 0 && now === 0) return "";
  if (before === 0) return " · 新的一周开张";
  const diff = now - before;
  if (diff === 0) return " · 与上周持平";
  return ` · 较上周 ${diff > 0 ? "+" : ""}${diff}`;
}

function statCard(key: string, label: string, value: number, hint: string, iconName: IconName, extra = ""): string {
  return `<article class="stat-card stat-${key} ${extra}">
    <div class="stat-top"><span class="stat-icon">${icon(iconName, 17)}</span><span class="stat-label">${label}</span></div>
    <strong class="stat-value">${formatNumber(value)}</strong>
    <p class="stat-hint">${hint}</p>
  </article>`;
}

function pinCard(project: ProjectCard): string {
  return `<article class="pin-card" data-action="open-project" data-id="${project.id}" tabindex="0" role="button" aria-label="打开 ${escapeHTML(project.name)}">
    <div class="pin-top">
      ${stageBadge(project.stage)}
      ${iconButton("pin", project.pinned ? "取消置顶" : "置顶", "pin-project", `data-id="${project.id}"`, "pin-toggle is-pinned")}
    </div>
    <h3>${escapeHTML(project.name)}</h3>
    <p class="pin-desc">${escapeHTML(project.description || "还没有简介，打开项目补一句。")}</p>
    <div class="next-line"><span>下一步</span><p>${escapeHTML(project.nextStep || "留一句话给下一次打开的自己。")}</p></div>
    <div class="pin-foot">
      ${healthRing(project.health, 46)}
      <div class="pin-meta"><span>${escapeHTML(project.language || "未标注语言")}</span><small>${relativeTime(project.pushedAt)}更新</small></div>
      ${sparkline(project.activity, { width: 64, height: 24 })}
    </div>
  </article>`;
}

function attentionRow(project: ProjectCard): string {
  return `<button class="attention-row" type="button" data-action="open-project" data-id="${project.id}">
    <span class="attention-mark" style="--tone:${languageColor(project.language || project.name)}">${monogram(project.name)}</span>
    <span class="attention-copy"><b>${escapeHTML(project.name)}</b><small>${escapeHTML(attentionReason(project))}</small></span>
    <span class="attention-health health-${healthTone(project.health)}">${project.health}</span>
    ${icon("arrow", 15)}
  </button>`;
}

function commitRow(item: { project: ProjectCard; commit: NonNullable<ProjectCard["latestCommit"]> }): string {
  return `<button class="commit-row" type="button" data-action="open-project" data-id="${item.project.id}">
    <span class="commit-mark" style="--tone:${languageColor(item.project.language || item.project.name)}"></span>
    <span class="commit-copy"><b>${escapeHTML(truncate(item.commit.message, 74))}</b><small>${escapeHTML(item.project.name)} · ${escapeHTML(item.commit.author)} · ${relativeTime(item.commit.date)}</small></span>
    <code>${escapeHTML(item.commit.sha.slice(0, 7))}</code>
  </button>`;
}

/* ------------------------------------------------------------------ */
/* Page: projects                                                      */
/* ------------------------------------------------------------------ */

function projectsPage(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return loadingPage();
  return `<div class="page projects-page">
    <header class="page-head">
      <div>
        <p class="eyebrow">PROJECTS · ${snapshot.projects.length}</p>
        <h1>项目档案</h1>
        <p class="page-sub">每个仓库的简介、健康度、节奏和下一手，都在同一张卡片上。</p>
      </div>
      <div class="page-head-actions">
        <button class="btn btn-ghost" type="button" data-action="sync" ${isSyncing() ? "disabled" : ""}>${icon("sync", 15)} ${isSyncing() ? "同步中…" : "同步"}</button>
        <button class="btn btn-primary" type="button" data-action="open-palette">${icon("search", 15)} 搜索 <kbd>Ctrl K</kbd></button>
      </div>
    </header>
    ${noticeHTML(snapshot)}
    <section class="filter-bar">
      <div class="search-box">
        ${icon("search", 17)}
        <input id="project-search" type="search" placeholder="搜索项目、描述、标签或语言…" value="${escapeHTML(state.query)}" autocomplete="off" spellcheck="false"/>
        ${state.query ? `<button class="search-clear" type="button" data-action="clear-search" aria-label="清空搜索">${icon("close", 14)}</button>` : `<kbd>/</kbd>`}
      </div>
      <div class="filter-row">
        <div class="chip-row" role="group" aria-label="可见性筛选">
          ${visibilityChip("all", "全部")}
          ${visibilityChip("pinned", "置顶")}
          ${visibilityChip("public", "公开")}
          ${visibilityChip("private", "私有")}
          ${visibilityChip("fork", "Fork")}
        </div>
        <div class="select-row">
          <label class="select-wrap"><span>阶段</span><select id="stage-filter">${stageFilterOptions()}</select>${icon("down", 14)}</label>
          <label class="select-wrap"><span>排序</span><select id="sort-select">${sortOptions()}</select>${icon("down", 14)}</label>
        </div>
      </div>
      ${snapshot.stats.tags.length > 0 ? `<div class="tag-filter-row">${snapshot.stats.tags.map((tag) => `<button class="tag-chip ${state.tag === tag.name ? "active" : ""}" type="button" data-action="filter-tag" data-tag="${escapeHTML(tag.name)}">#${escapeHTML(tag.name)} <b>${tag.count}</b></button>`).join("")}</div>` : ""}
    </section>
    <div class="results-head"><span id="project-count">${projectsCountText()}</span><span class="results-hint">按 ${sortLabel()} 排列 · 置顶优先</span></div>
    <div id="project-results">${projectResultsHTML()}</div>
  </div>`;
}

function renderProjectsPage(): void {
  if (state.page !== "projects" || state.detailID) return;
  const results = document.querySelector<HTMLElement>("#project-results");
  const count = document.querySelector<HTMLElement>("#project-count");
  if (results) results.innerHTML = projectResultsHTML();
  if (count) count.textContent = projectsCountText();
  document.querySelectorAll<HTMLElement>(".chip").forEach((chip) => {
    chip.classList.toggle("active", chip.dataset.visibility === state.visibility);
  });
  document.querySelectorAll<HTMLElement>(".tag-chip").forEach((chip) => {
    chip.classList.toggle("active", chip.dataset.tag === state.tag);
  });
}

function updateProjectResults(): void {
  const results = document.querySelector<HTMLElement>("#project-results");
  const count = document.querySelector<HTMLElement>("#project-count");
  if (results) results.innerHTML = projectResultsHTML();
  if (count) count.textContent = projectsCountText();
  const slot = document.querySelector<HTMLElement>(".search-box");
  if (slot) {
    const existing = slot.querySelector(".search-clear");
    if (state.query && !existing) {
      const button = document.createElement("button");
      button.className = "search-clear";
      button.type = "button";
      button.dataset.action = "clear-search";
      button.setAttribute("aria-label", "清空搜索");
      button.innerHTML = icon("close", 14);
      slot.querySelector("kbd")?.remove();
      slot.appendChild(button);
    } else if (!state.query) {
      existing?.remove();
      if (!slot.querySelector("kbd")) {
        const kbd = document.createElement("kbd");
        kbd.textContent = "/";
        slot.appendChild(kbd);
      }
    }
  }
}

function visibilityChip(value: Visibility, label: string): string {
  return `<button class="chip ${state.visibility === value ? "active" : ""}" type="button" data-action="set-visibility" data-visibility="${value}">${label}</button>`;
}

function stageFilterOptions(): string {
  return `<option value="all" ${state.stage === "all" ? "selected" : ""}>全部阶段</option>` +
    (Object.entries(stageMeta) as Array<[Stage, (typeof stageMeta)[Stage]]>)
      .map(([stage, meta]) => `<option value="${stage}" ${state.stage === stage ? "selected" : ""}>${meta.label}</option>`)
      .join("");
}

function sortOptions(): string {
  const options: Array<[SortKey, string]> = [
    ["pushed", "最近推送"],
    ["health", "健康度"],
    ["stars", "Star 数"],
    ["name", "名称"],
  ];
  return options.map(([value, label]) => `<option value="${value}" ${state.sort === value ? "selected" : ""}>${label}</option>`).join("");
}

function sortLabel(): string {
  return { pushed: "最近推送", health: "健康度", stars: "Star 数", name: "名称" }[state.sort];
}

function filteredProjects(): ProjectCard[] {
  if (!state.snapshot) return [];
  const query = state.query.trim().toLowerCase();
  let list = state.snapshot.projects.filter((project) => {
    if (state.visibility === "public" && project.private) return false;
    if (state.visibility === "private" && !project.private) return false;
    if (state.visibility === "fork" && !project.fork) return false;
    if (state.visibility === "pinned" && !project.pinned) return false;
    if (state.stage !== "all" && project.stage !== state.stage) return false;
    if (state.tag && !project.tags.some((tag) => tag === state.tag)) return false;
    if (!query) return true;
    const haystack = [
      project.name,
      project.fullName,
      project.description,
      project.language,
      project.notes,
      project.nextStep,
      ...project.tags,
      ...project.topics,
    ]
      .join(" ")
      .toLowerCase();
    return haystack.includes(query);
  });
  list = [...list].sort((a, b) => {
    if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
    switch (state.sort) {
      case "health":
        return b.health - a.health || a.name.localeCompare(b.name, "zh-CN");
      case "stars":
        return b.stars - a.stars || a.name.localeCompare(b.name, "zh-CN");
      case "name":
        return a.name.localeCompare(b.name, "zh-CN");
      default:
        return new Date(b.pushedAt).getTime() - new Date(a.pushedAt).getTime();
    }
  });
  return list;
}

function projectsCountText(): string {
  const total = state.snapshot?.projects.length ?? 0;
  const shown = filteredProjects().length;
  return shown === total ? `${total} 个项目` : `${shown} / ${total} 个项目`;
}

function projectResultsHTML(): string {
  const list = filteredProjects();
  if (list.length === 0) {
    return emptyState("没有匹配的项目", "换个关键词，或者清掉筛选条件看看。", `<button class="btn btn-ghost" type="button" data-action="clear-filters">清空筛选</button>`);
  }
  return `<div class="project-list">${list.map(projectRow).join("")}</div>`;
}

function projectRow(project: ProjectCard): string {
  const tags = project.tags.slice(0, 4);
  return `<article class="project-row ${project.archived ? "is-archived" : ""}" data-action="open-project" data-id="${project.id}" tabindex="0" role="button" aria-label="打开 ${escapeHTML(project.name)}">
    <span class="project-mark" style="--tone:${languageColor(project.language || project.name)}">${monogram(project.name)}</span>
    <div class="project-copy">
      <div class="project-heading">
        <h3>${escapeHTML(project.name)}</h3>
        ${project.private ? '<span class="badge badge-private">私有</span>' : ""}
        ${project.fork ? '<span class="badge">Fork</span>' : ""}
        ${project.archived ? '<span class="badge">归档</span>' : ""}
        ${project.pinned ? `<span class="pinned-mark" title="已置顶">${icon("pin", 13)}</span>` : ""}
      </div>
      <p class="project-desc">${escapeHTML(project.description || "还没有简介，打开项目补一句。")}</p>
      <div class="project-meta">
        ${stageBadge(project.stage)}
        <span class="meta-dot"></span>
        <span>${escapeHTML(project.language || "未标注语言")}</span>
        <span class="meta-dot"></span>
        <span>${relativeTime(project.pushedAt)}更新</span>
        ${project.stars > 0 ? `<span class="meta-item">${icon("star", 13)} ${project.stars}</span>` : ""}
        ${project.openIssues > 0 ? `<span class="meta-item warn">${icon("issue", 13)} ${project.openIssues}</span>` : ""}
      </div>
      ${tags.length > 0 ? `<div class="row-tags">${tags.map((tag) => `<span>#${escapeHTML(tag)}</span>`).join("")}</div>` : ""}
    </div>
    <div class="project-signal">
      ${sparkline(project.activity, { width: 82, height: 26 })}
      <small>12 周节奏</small>
    </div>
    <div class="project-score">${healthRing(project.health, 48)}<small>${project.healthGrade} 级</small></div>
    ${iconButton("pin", project.pinned ? "取消置顶" : "置顶", "pin-project", `data-id="${project.id}"`, `pin-toggle ${project.pinned ? "is-pinned" : ""}`)}
  </article>`;
}

/* ------------------------------------------------------------------ */
/* Page: project detail                                                */
/* ------------------------------------------------------------------ */

function detailPage(): string {
  if (state.detailLoading) return detailSkeleton();
  if (state.error && !state.detail) return errorPage(state.error, true);
  const detail = state.detail;
  if (!detail) return errorPage("找不到这个项目，可能刚刚被移除了。", true);
  const project = detail.project;
  const readme = project.hasReadme ? DOMPurify.sanitize(detail.readmeHTML, { ADD_ATTR: ["target", "rel"] }) : "";
  const info = [
    ["创建于", shortDate(project.createdAt)],
    ["最近推送", relativeTime(project.pushedAt)],
    ["默认分支", project.defaultBranch],
    ["体积", formatBytes(project.sizeKB)],
    ["许可证", project.license || "未声明"],
    ["主页", project.homepage ? "有" : "未设置"],
  ];
  return `<div class="page detail-page">
    <button class="back-link" type="button" data-action="back">${icon("back", 15)} 返回项目</button>
    <header class="detail-head">
      <div class="detail-title">
        <span class="project-mark project-mark-lg" style="--tone:${languageColor(project.language || project.name)}">${monogram(project.name)}</span>
        <div class="detail-title-copy">
          <p class="eyebrow">${escapeHTML(project.fullName)}</p>
          <h1>${escapeHTML(project.name)}</h1>
          <p class="detail-desc">${escapeHTML(project.description || "还没有简介。")}</p>
          <div class="detail-badges">
            ${stageBadge(project.stage)}
            ${project.private ? '<span class="badge badge-private">私有</span>' : '<span class="badge">公开</span>'}
            ${project.fork ? '<span class="badge">Fork</span>' : ""}
            ${project.archived ? '<span class="badge">已归档</span>' : ""}
            ${project.license ? `<span class="badge">${escapeHTML(project.license)}</span>` : ""}
          </div>
        </div>
      </div>
      <div class="detail-actions">
        ${iconButton("pin", project.pinned ? "取消置顶" : "置顶", "pin-project", `data-id="${project.id}"`, `pin-toggle detail-pin ${project.pinned ? "is-pinned" : ""}`)}
        ${externalLink(project.url, "在 GitHub 打开", "btn btn-ghost")}
      </div>
    </header>
    ${project.tags.length > 0 ? `<div class="detail-tags">${project.tags.map((tag) => `<span>#${escapeHTML(tag)}</span>`).join("")}</div>` : ""}

    <div class="detail-grid">
      <section class="readme-card">
        <header class="readme-head">
          <span class="kicker">README</span>
          <span class="readme-source">${project.hasReadme ? `${escapeHTML(project.defaultBranch)} 分支` : "还没有 README"}</span>
        </header>
        ${readme ? `<div class="markdown" id="readme">${readme}</div>` : emptyState("这个项目还没有 README", "写一份简单的说明，别人（和三个月后的你）会轻松很多。")}
      </section>

      <aside class="detail-side">
        <section class="panel health-card">
          <div class="panel-head"><div><p class="kicker">HEALTH</p><h2>项目健康</h2></div><span class="grade-badge health-${healthTone(project.health)}">${project.healthGrade}</span></div>
          <div class="health-hero">
            ${healthRing(project.health, 96, { showGrade: false })}
            <div><strong>${project.health}<small>/100</small></strong><p>${healthSummary(project.health)}</p></div>
          </div>
          <div class="health-parts">${detail.healthParts.map(healthBar).join("")}</div>
        </section>

        <section class="panel editor-card">
          <div class="panel-head"><div><p class="kicker">CURATE</p><h2>整理这个项目</h2></div></div>
          <form id="meta-form" data-id="${project.id}">
            <label class="field"><span>阶段</span><select name="stage">${(Object.entries(stageMeta) as Array<[Stage, (typeof stageMeta)[Stage]]>).map(([stage, meta]) => `<option value="${stage}" ${project.stage === stage ? "selected" : ""}>${meta.label} — ${meta.description}</option>`).join("")}</select></label>
            <label class="field"><span>标签 <small>逗号分隔，最多 12 个</small></span><input name="tags" type="text" value="${escapeHTML(project.tags.join(", "))}" placeholder="校园工具, Go, 自动化"/></label>
            <label class="field"><span>下一步 <small>留给下一次打开</small></span><input name="nextStep" type="text" maxlength="300" value="${escapeHTML(project.nextStep)}" placeholder="例如：补一段安装说明"/></label>
            <label class="field"><span>备注</span><textarea name="notes" rows="5" maxlength="5000" placeholder="踩过的坑、想法、需要记住的决定…">${escapeHTML(project.notes)}</textarea></label>
            <label class="check-field"><input type="checkbox" name="pinned" ${project.pinned ? "checked" : ""}/><span>置顶到总览甲板</span></label>
            <button class="btn btn-primary btn-block" type="submit">保存整理</button>
          </form>
        </section>

        <section class="panel info-card">
          <div class="panel-head"><div><p class="kicker">FACTS</p><h2>项目信息</h2></div></div>
          <dl class="info-grid">${info.map(([label, value]) => `<div><dt>${label}</dt><dd>${escapeHTML(value)}</dd></div>`).join("")}</dl>
          ${project.homepage ? `<div class="info-link">${externalLink(project.homepage, "打开项目主页")}</div>` : ""}
          <div class="info-counts">
            <span>${icon("star", 14)} <b>${project.stars}</b> stars</span>
            <span>${icon("fork", 14)} <b>${project.forks}</b> forks</span>
            <span>${icon("issue", 14)} <b>${project.openIssues}</b> issues</span>
          </div>
        </section>

        <section class="panel commits-card">
          <div class="panel-head"><div><p class="kicker">COMMITS</p><h2>最近提交</h2></div><span class="muted-label">${detail.commits.length}</span></div>
          ${detail.commits.length > 0 ? `<div class="commit-list compact">${detail.commits.slice(0, 6).map((commit) => `<a class="commit-row commit-link" href="${escapeHTML(commit.url)}" data-external><span class="commit-mark"></span><span class="commit-copy"><b>${escapeHTML(truncate(commit.message, 60))}</b><small>${escapeHTML(commit.author)} · ${relativeTime(commit.date)}</small></span><code>${escapeHTML(commit.sha.slice(0, 7))}</code></a>`).join("")}</div>` : emptyState("还没有提交", "第一次 push 之后，这里会留下痕迹。")}
        </section>

        ${detail.releases.length > 0 ? `<section class="panel releases-card"><div class="panel-head"><div><p class="kicker">RELEASES</p><h2>发布的版本</h2></div></div><div class="release-list">${detail.releases.map((release) => `<a href="${escapeHTML(release.url)}" data-external class="release-row"><span class="release-tag">${escapeHTML(release.tag)}</span><span>${escapeHTML(release.name)}</span><small>${relativeTime(release.publishedAt)}</small></a>`).join("")}</div></section>` : ""}
      </aside>
    </div>
  </div>`;
}

function healthSummary(score: number): string {
  if (score >= 85) return "状态很好，继续保持这个节奏。";
  if (score >= 70) return "整体健康，补齐一两个细节会更好。";
  if (score >= 55) return "还在运转，但有一段时间没照顾了。";
  if (score >= 40) return "需要一次整理，先从 README 或下一步开始。";
  return "暂时有点安静。决定继续、暂停，或者归档它。";
}

/* ------------------------------------------------------------------ */
/* Page: insights                                                      */
/* ------------------------------------------------------------------ */

function insightsPage(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return loadingPage();
  const projects = snapshot.projects;
  const sorted = [...projects].sort((a, b) => b.health - a.health);
  const average = projects.length ? Math.round(projects.reduce((sum, project) => sum + project.health, 0) / projects.length) : 0;
  const attention = projects
    .filter((project) => project.openIssues > 0 || daysSince(project.pushedAt) > 60 || project.health < 60)
    .sort((a, b) => a.health - b.health);
  const totals = Array.from({ length: 12 }, (_, index) => projects.reduce((sum, project) => sum + (project.activity[index] ?? 0), 0));
  return `<div class="page insights-page">
    <header class="page-head">
      <div><p class="eyebrow">INSIGHTS · ${projects.length} REPOS</p><h1>把项目放在一张图里</h1><p class="page-sub">语言、节奏和健康度，帮你决定下一步把时间放到哪里。</p></div>
      <div class="page-head-actions"><button class="btn btn-ghost" type="button" data-action="go-projects">${icon("projects", 15)} 项目列表</button></div>
    </header>
    ${noticeHTML(snapshot)}
    <section class="insight-stats">
      ${miniStat("平均健康", String(average), "满分 100", "spark")}
      ${miniStat("12 周提交", String(totals.reduce((sum, value) => sum + value, 0)), "所有项目合计", "activity")}
      ${miniStat("活跃项目", `${snapshot.stats.active30}/${snapshot.stats.total}`, "近 30 天有推送", "clock")}
      ${miniStat("资料完整", `${projects.filter((project) => project.hasReadme && project.description).length}/${projects.length}`, "有简介且有 README", "note")}
    </section>

    <div class="insight-grid">
      <section class="panel language-panel insight-language">
        <div class="panel-head"><div><p class="kicker">STACK MAP</p><h2>语言版图</h2></div><span class="muted-label">按主语言</span></div>
        ${snapshot.stats.languages.length ? donut(snapshot.stats.languages, snapshot.stats.total, 196) : emptyState("还没有语言数据", "同步一次 GitHub 后出现。")}
      </section>

      <section class="panel rhythm-panel">
        <div class="panel-head"><div><p class="kicker">RHYTHM · 12 WEEKS</p><h2>提交节奏</h2></div><span class="muted-label">${totals.reduce((sum, value) => sum + value, 0)} 次</span></div>
        ${rhythmChart(projects, totals)}
      </section>

      <section class="panel health-ranking">
        <div class="panel-head"><div><p class="kicker">HEALTH RANKING</p><h2>健康度排行</h2></div><span class="muted-label">越高越省心</span></div>
        <div class="ranking-list">${sorted.map((project, index) => `<button class="ranking-row" type="button" data-action="open-project" data-id="${project.id}"><span class="rank">${String(index + 1).padStart(2, "0")}</span><span class="ranking-name">${escapeHTML(project.name)}<small>${escapeHTML(project.language || "未标注")}</small></span><span class="ranking-bar"><i class="health-${healthTone(project.health)}" style="width:${project.health}%"></i></span><b class="health-${healthTone(project.health)}">${project.health}</b></button>`).join("")}</div>
      </section>

      <section class="panel stage-panel insight-stages">
        <div class="panel-head"><div><p class="kicker">LIFECYCLE</p><h2>阶段分布</h2></div><span class="muted-label">${projects.length} 个</span></div>
        <div class="stage-stack">${(Object.entries(stageMeta) as Array<[Stage, (typeof stageMeta)[Stage]]>).map(([stage, meta]) => {
          const count = snapshot.stats.stages.find((item) => item.stage === stage)?.count ?? 0;
          const percent = projects.length ? Math.round((count / projects.length) * 100) : 0;
          return `<button class="stage-stack-row" type="button" data-action="filter-stage" data-stage="${stage}"><span class="stage-dot stage-${meta.tone}"></span><span class="stage-stack-label">${meta.label}</span><span class="stage-stack-bar"><i class="stage-${meta.tone}" style="width:${percent}%"></i></span><b>${count}</b></button>`;
        }).join("")}</div>
        <p class="stage-note">阶段只是标签，不是进度条。允许一个项目停在“暂停”很久。</p>
      </section>

      <section class="panel tag-panel">
        <div class="panel-head"><div><p class="kicker">TAGS</p><h2>常用标签</h2></div><span class="muted-label">${snapshot.stats.tags.length}</span></div>
        <div class="tag-cloud">${snapshot.stats.tags.length ? snapshot.stats.tags.map((tag) => `<button type="button" class="tag-chip big" data-action="filter-tag" data-tag="${escapeHTML(tag.name)}">#${escapeHTML(tag.name)}<b>${tag.count}</b></button>`).join("") : emptyState("还没有标签", "在项目详情里给它们分组。")}</div>
      </section>

      <section class="panel attention-panel insight-attention">
        <div class="panel-head"><div><p class="kicker">ACTION LIST</p><h2>如果只做一件事</h2></div><span class="count-chip">${attention.length}</span></div>
        ${attention.length ? `<div class="attention-list">${attention.slice(0, 5).map(attentionRow).join("")}</div>` : `<div class="all-clear">${icon("check", 18)}<p>所有项目都在轨道上。</p></div>`}
      </section>
    </div>
  </div>`;
}

function miniStat(label: string, value: string, hint: string, iconName: IconName): string {
  return `<article class="mini-stat"><span class="mini-stat-icon">${icon(iconName, 16)}</span><strong>${value}</strong><span>${label}</span><small>${hint}</small></article>`;
}

function rhythmChart(projects: ProjectCard[], totals: number[]): string {
  const max = Math.max(1, ...totals);
  const today = new Date();
  const monday = new Date(today);
  monday.setHours(0, 0, 0, 0);
  const day = (monday.getDay() + 6) % 7;
  monday.setDate(monday.getDate() - day);
  const labels = totals.map((_, index) => {
    const date = new Date(monday);
    date.setDate(date.getDate() - (11 - index) * 7);
    return `${date.getMonth() + 1}/${date.getDate()}`;
  });
  const top = [...projects].sort((a, b) => b.activity.reduce((sum, value) => sum + value, 0) - a.activity.reduce((sum, value) => sum + value, 0)).slice(0, 3);
  return `<div class="rhythm-wrap">
    <div class="rhythm-chart" role="img" aria-label="最近 12 周每周提交数">
      ${totals.map((value, index) => `<div class="rhythm-col ${index === totals.length - 1 ? "is-current" : ""}" title="${labels[index]} 当周 ${value} 次提交"><span class="rhythm-value">${value || ""}</span><i style="height:${Math.max(3, (value / max) * 100)}%"></i><small>${index % 3 === 0 || index === 11 ? labels[index] : ""}</small></div>`).join("")}
    </div>
    <div class="rhythm-top">${top.map((project) => `<span><i style="background:${languageColor(project.language || project.name)}"></i>${escapeHTML(project.name)} <b>${project.activity.reduce((sum, value) => sum + value, 0)}</b></span>`).join("")}</div>
    <p class="rhythm-note">柱子的高度是每周提交数；空的一周不代表失败，只代表那周在别处。</p>
  </div>`;
}

/* ------------------------------------------------------------------ */
/* Page: settings                                                      */
/* ------------------------------------------------------------------ */

function settingsPage(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return loadingPage();
  const settings = snapshot.settings;
  const user = snapshot.user;
  const tokenActive = settings.tokenHint !== "";
  const tokenState = tokenActive ? `${settings.tokenSource} ${settings.tokenHint}` : "未配置 Token";
  const themes: Array<[Theme, string]> = [
    ["auto", "跟随系统"],
    ["light", "浅色"],
    ["dark", "深色"],
  ];
  return `<div class="page settings-page">
    <header class="page-head">
      <div><p class="eyebrow">SETTINGS · LOCAL FIRST</p><h1>把 GitHub 接上</h1><p class="page-sub">项目元数据会保存在本机；Token 只写进系统凭据，不会进入 JSON。</p></div>
    </header>
    ${noticeHTML(snapshot)}
    <div class="settings-grid">
      <section class="panel profile-card">
        <div class="profile-main">
          ${avatarHTML(user, 64)}
          <div><p class="kicker">GITHUB ACCOUNT</p><h2>${escapeHTML(user.name || user.login)}</h2><p class="profile-bio">${escapeHTML(user.bio || "还没有填写简介。")}</p></div>
        </div>
        <div class="profile-stats">
          <div><b>${user.publicRepos}</b><span>公开仓库</span></div>
          <div><b>${user.privateRepos || "—"}</b><span>私有仓库</span></div>
          <div><b>${snapshot.stats.stars}</b><span>标星</span></div>
          <div><b>${snapshot.stats.total}</b><span>已整理</span></div>
        </div>
        <div class="profile-links">${externalLink(`https://github.com/${user.login}`, `github.com/${user.login}`)}<span>·</span><span>${tokenActive ? `${settings.tokenSource} 已连接` : "仅公开数据"}</span></div>
      </section>

      <section class="panel form-card">
        <div class="panel-head"><div><p class="kicker">CONNECTION</p><h2>GitHub 连接</h2></div><span class="token-badge ${tokenActive ? "saved" : ""}">${icon("key", 13)} ${escapeHTML(settings.tokenSource)}</span></div>
        <form id="settings-form">
          <label class="field"><span>GitHub 用户名</span><input name="username" type="text" value="${escapeHTML(settings.username)}" placeholder="xiaomai1011" autocomplete="username" spellcheck="false"/></label>
          <label class="field"><span>个人访问令牌 <small>PAT，可选；填写后会保存到系统凭据</small></span>
            <div class="input-action"><input name="token" id="token-input" type="password" placeholder="${tokenActive ? `${escapeHTML(tokenState)}，留空则不修改` : "ghp_… 或 github_pat_…"}" autocomplete="off" spellcheck="false"/><button class="btn btn-ghost btn-small" type="button" data-action="test-connection">测试连接</button></div>
            <small class="field-note">${tokenActive ? `当前可用：${escapeHTML(tokenState)}。${settings.tokenSaved ? "Token 保存在系统凭据中。" : "Token 来自外部来源，不会写进应用数据。"}` : "当前没有可用 Token；私有仓库需要 Token 才能读取。"}</small>
          </label>
          <div id="connection-result"></div>
          <div class="check-grid">
            <label class="check-field"><input type="checkbox" name="includeForks" ${settings.includeForks ? "checked" : ""}/><span>同步时包含 fork 仓库</span></label>
            <label class="check-field"><input type="checkbox" name="syncOnStart" ${settings.syncOnStart ? "checked" : ""}/><span>打开应用时自动同步</span></label>
          </div>
          <div class="form-actions"><button class="btn btn-primary" type="submit">保存设置</button>${settings.tokenSaved ? `<button class="text-btn danger" type="button" data-action="clear-token">清除保存的 Token</button>` : ""}</div>
        </form>
      </section>

      <section class="panel sync-card">
        <div class="panel-head"><div><p class="kicker">SYNC</p><h2>同步与数据</h2></div><span class="status-dot ${snapshot.lastSyncStatus === "error" ? "error" : "idle"}"></span></div>
        <dl class="settings-list">
          <div><dt>上次同步</dt><dd>${snapshot.lastSync ? `${relativeTime(snapshot.lastSync)} · ${shortDate(snapshot.lastSync)}` : "还没有"}</dd></div>
          <div><dt>同步状态</dt><dd>${syncStatusText(snapshot.lastSyncStatus)}</dd></div>
          <div><dt>数据文件</dt><dd class="path-cell"><code>${escapeHTML(snapshot.dataPath)}</code><button class="copy-btn" type="button" data-action="copy-path" title="复制路径">${icon("note", 14)}</button></dd></div>
        </dl>
        ${snapshot.lastSyncError ? `<div class="inline-warning">${icon("alert", 15)}<p>${escapeHTML(snapshot.lastSyncError)}</p></div>` : ""}
        <div class="sync-actions"><button class="btn btn-primary" type="button" data-action="sync" ${isSyncing() ? "disabled" : ""}>${icon("sync", 15)} ${isSyncing() ? "同步中…" : "立即同步"}</button><button class="btn btn-ghost" type="button" data-action="export">${icon("download", 15)} 导出 JSON</button></div>
        <p class="field-note">整理结果保存在 <code>vibedeck.json</code>；同步会保留你的阶段、标签、备注、下一步和置顶。</p>
      </section>

      <section class="panel theme-card">
        <div class="panel-head"><div><p class="kicker">APPEARANCE</p><h2>外观</h2></div></div>
        <div class="segmented">${themes.map(([value, label]) => `<button class="${state.theme === value ? "active" : ""}" type="button" data-action="set-theme" data-theme="${value}">${value === "dark" ? icon("moon", 14) : value === "light" ? icon("sun", 14) : icon("laptop", 14)} ${label}</button>`).join("")}</div>
        <p class="field-note">深色模式会跟随 <code>prefers-color-scheme</code>，也可以手动固定。</p>
      </section>

      <section class="panel about-card">
        <div class="panel-head"><div><p class="kicker">ABOUT</p><h2>关于 VibeDeck</h2></div><span class="version-chip">v${escapeHTML(snapshot.appVersion)}</span></div>
        <p class="about-copy">一个把 GitHub 仓库整理成“项目甲板”的本地应用：看得见状态，也记得下一步。</p>
        <div class="about-meta"><span>${icon("laptop", 15)} Go + MyGo</span><span>${icon("note", 15)} 数据本地优先</span><span>${icon("github", 15)} xiaomai1011</span></div>
        <div class="about-links">${externalLink("https://github.com/xiaomai1011", "GitHub 主页")}<span>·</span><span>MIT License</span></div>
      </section>
    </div>
  </div>`;
}

function syncStatusText(status: string): string {
  switch (status) {
    case "ok":
      return "同步正常";
    case "error":
      return "上次同步失败";
    case "seed":
      return "内置示例数据";
    default:
      return "还没有同步过";
  }
}

/* ------------------------------------------------------------------ */
/* Shared pieces                                                       */
/* ------------------------------------------------------------------ */

function avatarHTML(user: UserProfile | null, size: number): string {
  if (!user) return `<span class="avatar-fallback" style="width:${size}px;height:${size}px">?</span>`;
  const fallback = `<span class="avatar-fallback" style="width:${size}px;height:${size}px;font-size:${Math.round(size * 0.34)}px">${escapeHTML(initials(user.name || user.login))}</span>`;
  if (!user.avatarURL) return fallback;
  return `<span class="avatar-img" style="width:${size}px;height:${size}px">${fallback}<img src="${escapeHTML(user.avatarURL)}" alt="" width="${size}" height="${size}" loading="lazy"/></span>`;
}

function loadingPage(): string {
  return `<div class="page loading-page">
    <div class="skeleton skeleton-eyebrow"></div>
    <div class="skeleton skeleton-title"></div>
    <div class="skeleton skeleton-sub"></div>
    <div class="skeleton-grid"><div class="skeleton skeleton-card"></div><div class="skeleton skeleton-card"></div><div class="skeleton skeleton-card"></div><div class="skeleton skeleton-card"></div></div>
    <div class="skeleton skeleton-block"></div>
  </div>`;
}

function errorPage(message: string, back = false): string {
  return `<div class="page error-page"><div class="error-mark">${icon("alert", 28)}</div><p class="eyebrow">SOMETHING WENT SIDEWAYS</p><h1>暂时没读出来</h1><p class="error-copy">${escapeHTML(message)}</p><div class="error-actions"><button class="btn btn-primary" type="button" data-action="retry">再试一次</button>${back ? `<button class="btn btn-ghost" type="button" data-action="back">返回项目</button>` : ""}</div></div>`;
}

function emptyWorkspacePage(): string {
  return `<div class="page empty-page"><div class="empty-mark">${brandMark(54)}</div><p class="eyebrow">A CLEAN DECK</p><h1>甲板还是空的</h1><p class="error-copy">同步 GitHub 之后，你的仓库会出现在这里。</p><button class="btn btn-primary" type="button" data-action="sync">${icon("sync", 15)} 同步 GitHub</button></div>`;
}

function detailSkeleton(): string {
  return `<div class="page detail-page"><div class="skeleton skeleton-back"></div><div class="detail-head"><div class="skeleton skeleton-avatar"></div><div class="detail-title-copy"><div class="skeleton skeleton-eyebrow"></div><div class="skeleton skeleton-title"></div><div class="skeleton skeleton-sub"></div></div></div><div class="detail-grid"><div class="skeleton skeleton-readme"></div><div class="detail-side"><div class="skeleton skeleton-card"></div><div class="skeleton skeleton-card"></div></div></div></div>`;
}

function messageOf(error: unknown): string {
  if (error instanceof Error) return error.message;
  if (typeof error === "string") return error;
  if (error && typeof error === "object" && "message" in error) return String((error as { message: unknown }).message);
  return "发生了一个未知错误";
}

void boot();
