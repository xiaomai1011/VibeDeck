import { mountReadme as mountReadmeHTML, webURL } from "./readme";
import {
  acceptOwnSave,
  draftDirty,
  newProjectDraft,
  observeManualUpdate,
  projectMetaInput,
  rebaseDraft,
  type ProjectDraft,
} from "./project-draft";
import {
  Service,
  events,
  autoMatchLocalReposSafe,
  bindLocalCandidateSafe,
  checkForUpdateSafe,
  clearLocalRepoSafe,
  discoverLocalReposSafe,
  downloadAndInstallUpdateSafe,
  getProjectEx,
  getSnapshotEx,
  getUpdateStateSafe,
  inspectLocalReposSafe,
  onUpdateStatus,
  openLocalTargetSafe,
  pickLocalRepoSafe,
  relaunchForUpdateSafe,
  removeMissingProjectsSafe,
  removeProjectSafe,
  saveProjectMetaEx,
  setCloseActionSafe,
  setLocalToolsSafe,
  setUpdatePreferencesSafe,
  type CloseAction,
  type ConnectionInfo,
  type LocalMatchReport,
  type LocalOpenTarget,
  type ProjectCardEx,
  type ProjectDetailEx,
  type SettingsInputEx,
  type Stage,
  type SyncProgress,
  type SyncReport,
  type TestConnectionOptions,
  type UpdateState,
} from "./bridge";
import { icon } from "./icons";
import { buildAIContextMarkdown, escapeHTML, messageOf } from "./format";
import { avatarHTML } from "./components/charts";
import { renderShell, updateChromeView } from "./components/chrome";
import {
  closeLocalDiscoverModal,
  handleLocalDiscoverClick,
  handleLocalDiscoverKeydown,
  isLocalDiscoverOpen,
  openLocalDiscoverLoading,
  showLocalDiscoverReport,
  type LocalDiscoverCallbacks,
} from "./components/local-discover";
import {
  closeOnboardingView,
  handleOnboardingChange,
  handleOnboardingClick,
  handleOnboardingInput,
  handleOnboardingKeydown,
  openOnboardingView,
  refreshOnboardingAfterSync,
  shouldAutoOpenOnboarding,
  syncOnboardingProgress,
  type OnboardingCallbacks,
  type OnboardingStep,
} from "./components/onboarding";
import {
  closePaletteView,
  executePaletteItem,
  highlightedPaletteProjectId,
  movePaletteSelection,
  openPaletteView,
  renderPaletteItems,
  syncPaletteSelection,
  type PaletteCallbacks,
} from "./components/palette";
import {
  handleRemoveClick,
  handleRemoveKeydown,
  isRemoveModalOpen,
  openRemoveMissingModal,
  openRemoveProjectModal,
  type RemoveProjectCallbacks,
} from "./components/remove-project";
import { clearDismissedInbox, deriveInboxEntries, dismissInboxItem, restoreInboxItem, type InboxFilter } from "./inbox";
import { inboxFilters, inboxPage } from "./pages/inbox";
import { overviewPage, renderLockedStarDock, resolveSelectedStar } from "./pages/overview";
import { computeStarMap, mountPlanetarium, type LegendFilter, type PlanetariumController } from "./components/planetarium";
import { projectsPage, renderProjectsListInPlace, updateProjectSearchInPlace } from "./pages/projects";
import { detailPage, detailReaderHTML, selectedAIRule } from "./pages/detail";
import { insightsPage } from "./pages/insights";
import { renderSettingsSyncPanel, renderTokenWarningHTML, renderUpdateCard, settingsPage } from "./pages/settings";
import { errorPage, loadingPage } from "./pages/states";
import {
  countLocalBound,
  DISMISSED_TOKEN_WARNING_KEY,
  hasSeenOnboarding,
  isSyncing,
  localStatusFor,
  markOnboardingSeen,
  readOnlyReason,
  state,
  THEME_KEY,
  tokenWarningSignature,
  type OverviewFilter,
  type PageName,
  type SortKey,
  type Theme,
  type Tone,
  type Visibility,
} from "./state";

let root: HTMLElement;
let pageEl: HTMLElement;
let paletteRoot: HTMLElement;
let onboardingRoot: HTMLElement;
let discoverRoot: HTMLElement;
let removeRoot: HTMLElement;
let toastRoot: HTMLElement;
let toastTimer: number | undefined;
let syncClearTimer: number | undefined;
let lastPresentedSync = "";
let refreshInFlight: Promise<void> | null = null;
let detailRequest = 0;
let detailInFlight: number | null = null;
let projectDraft: ProjectDraft | null = null;
let editorUnavailable = false;
let writingProject: number | null = null;
let deferredProjectRefresh: number | null = null;
let leavePromptOpen = false;
let exitGuardReady = false;
let handlingExitRequest = false;
let exitApproved = false;
let importingWorkspace = false;
let disposeReadme: (() => void) | undefined;
let planetariumCtrl: PlanetariumController | null = null;
let legendPinned: LegendFilter = "";
let lastAutoLocalInspect = 0;
let pendingFocusLegacyConfirm = false;
let pendingScrollToUpdate = false;
let savingUpdatePreferences = false;
let updateActionInFlight = false;
let restartingForUpdate = false;
const closeToTray = { saved: null as boolean | null, pending: null as boolean | null };

const paletteCallbacks: PaletteCallbacks = {
  navigate: (page) => navigate(page),
  openProject: (id) => openProject(id),
  openOnboarding: () => openOnboarding(),
  triggerSync: () => void triggerSync(),
  inspectLocal: () => void runLocalInspection(true),
  autoMatchLocal: () => void autoMatchLocalRepos(),
  exportData: () => void exportData(),
  setTheme: (theme) => setTheme(theme),
  effectiveDark: () => effectiveDark(),
};

const onboardingCallbacks: OnboardingCallbacks = {
  getSnapshot: () => state.snapshot,
  testConnection: (username, token, options) =>
    options ? Service.testConnectionWithOptions(username, token, options) : Service.testConnection(username, token),
  saveSettings: async (input) => {
    await Service.saveSettings(input);
    state.snapshot = await getSnapshotEx();
    toast("GitHub 连接配置已保存", "success");
    updateChrome();
    render();
  },
  setLocalTools: async (editor, terminal) => {
    try {
      const view = await setLocalToolsSafe(editor, terminal);
      if (state.snapshot) state.snapshot.settings = view;
      toast("默认编辑器与终端偏好已保存", "success");
    } catch (error) {
      toast(messageOf(error), "error");
      throw error;
    }
  },
  autoMatchLocal: async (): Promise<LocalMatchReport | null> => {
    if (readOnlyReason()) return null;
    const report = await discoverLocalReposSafe();
    state.snapshot = await getSnapshotEx();
    if (report.matched > 0) {
      toast(`自动检索完成：已自动绑定 ${report.matched} 个仓库。`, "success");
      await runLocalInspection(false);
    }
    const uncertainCount = report.uncertain?.length ?? 0;
    const unmatchedCount = report.unmatched?.length ?? 0;
    if (discoverRoot && (uncertainCount > 0 || (report.matched === 0 && unmatchedCount > 0))) {
      showLocalDiscoverReport(discoverRoot, localDiscoverCallbacks, report);
    }
    render();
    return report;
  },
  triggerSync: () => runSyncForOnboarding(),
  copyText: (text, msg) => copyTextToClipboard(text, msg),
  markSeen: (reason) => markOnboardingSeen(state.snapshot?.dataPath ?? "", reason),
  onClose: () => {
    updateChrome();
  },
  navigateOverview: () => navigate("overview"),
};

const localDiscoverCallbacks: LocalDiscoverCallbacks = {
  bindCandidate: (projectId, candidatePath) => bindLocalCandidateSafe(projectId, candidatePath),
  pickManual: (projectId) => pickLocalRepoSafe(projectId),
  scanCustomRoot: () => autoMatchLocalReposSafe(),
  onResolved: async () => {
    state.snapshot = await getSnapshotEx();
    await runLocalInspection(false);
    render();
  },
  onError: (msg) => toast(msg, "error"),
  onSuccess: (msg) => toast(msg, "success"),
};

const removeProjectCallbacks: RemoveProjectCallbacks = {
  removeProject: (id) => removeProjectSafe(id),
  removeMissingProjects: () => removeMissingProjectsSafe(),
  onSuccess: (snapshot, removed, message) => {
    const removedIds = new Set(removed.map((target) => target.id));
    state.snapshot = snapshot;
    for (const id of removedIds) state.localMap.delete(id);
    if (state.selectedStarId !== null && removedIds.has(state.selectedStarId)) {
      state.selectedStarId = null;
    }
    if (state.visibility === "missing" && (snapshot.stats.remoteMissing ?? 0) === 0) {
      state.visibility = "all";
    }
    if (state.detailID !== null && removedIds.has(state.detailID)) {
      detailRequest++;
      detailInFlight = null;
      state.detail = null;
      state.detailID = null;
      state.detailDocTab = "readme";
      state.detailAIRulePath = "";
      state.detailLoading = false;
      state.inlineEditId = null;
      state.page = "projects";
      projectDraft = null;
      editorUnavailable = false;
      history.replaceState(history.state, "", "#/projects");
    } else if (state.detailID !== null) {
      void loadDetail(state.detailID);
    }
    toast(message, "success");
    render();
  },
  onError: (message) => toast(message, "error"),
};

function openRemoveProject(id: number): void {
  if (id <= 0 || !removeRoot || readOnlyReason() || !state.snapshot?.canManageLocal) return;
  if (state.snapshot.syncRunning) {
    toast("正在同步 GitHub，请等待同步完成后再移除项目。", "default");
    return;
  }
  const card =
    state.snapshot.projects.find((p) => p.id === id) ?? (state.detail?.project.id === id ? state.detail.project : null);
  if (!card) {
    toast("找不到这个项目", "error");
    return;
  }
  openRemoveProjectModal(removeRoot, removeProjectCallbacks, card);
}

function openRemoveMissingProjects(): void {
  if (!removeRoot || readOnlyReason() || !state.snapshot?.canManageLocal) return;
  if (state.snapshot.syncRunning) {
    toast("正在同步 GitHub，请等待同步完成后再移除项目。", "default");
    return;
  }
  const missing = state.snapshot.projects.filter((p) => p.remoteMissing);
  if (missing.length === 0) {
    toast("当前没有远端缺失的项目。", "default");
    return;
  }
  openRemoveMissingModal(removeRoot, removeProjectCallbacks, missing);
}

function openOnboarding(initialStep?: OnboardingStep): void {
  if (!onboardingRoot || !state.snapshot || readOnlyReason() || !state.snapshot.settings.canConfigureToken) return;
  if (state.paletteOpen) closePaletteView(paletteRoot);
  openOnboardingView(onboardingRoot, onboardingCallbacks, initialStep);
}

async function boot(): Promise<void> {
  root = document.querySelector<HTMLElement>("#app")!;
  root.innerHTML = renderShell();
  pageEl = document.querySelector<HTMLElement>("#page")!;
  paletteRoot = document.querySelector<HTMLElement>("#palette-root")!;
  onboardingRoot = document.querySelector<HTMLElement>("#onboarding-root")!;
  discoverRoot = document.querySelector<HTMLElement>("#discover-root")!;
  removeRoot = document.querySelector<HTMLElement>("#remove-root")!;
  toastRoot = document.querySelector<HTMLElement>("#toast-root")!;
  applyThemeAttribute();
  bindEvents();
  updateChrome();
  render();

  try {
    exitGuardReady = await Service.enableExitGuard();
  } catch {
    exitGuardReady = false;
  }

  try {
    state.snapshot = await getSnapshotEx();
    if (state.snapshot.settings.canCloseToTray) {
      events.trayUnavailable.on((message) => toast(message, "error"));
    }
    state.error = "";
  } catch (error) {
    state.error = messageOf(error);
  }

  const updateAtBoot = state.update;
  void getUpdateStateSafe().then((update) => {
    if (update && state.update === updateAtBoot) applyUpdateState(update);
  });
  state.loading = false;
  await applyRoute();
  render();

  if (state.snapshot && countLocalBound(state.snapshot.projects) > 0) {
    void runLocalInspection(false);
  }
  if (state.snapshot?.syncRunning) {
    window.setTimeout(() => {
      if (state.snapshot?.syncRunning && !state.sync) {
        void refreshAfterSync();
      }
    }, 3500);
  }
  if (!state.error && shouldAutoOpenOnboarding(state.snapshot, hasSeenOnboarding(state.snapshot?.dataPath ?? ""))) {
    openOnboarding(1);
  }
}

function bindEvents(): void {
  document.addEventListener("click", onDocumentClick);
  document.addEventListener("submit", onDocumentSubmit);
  document.addEventListener("input", onDocumentInput);
  document.addEventListener("change", onDocumentChange);
  document.addEventListener("keydown", onDocumentKeydown);
  document.addEventListener("mousedown", onDocumentMouseDown);
  document.addEventListener("mouseover", onDocumentMouseOver);
  document.addEventListener("mouseout", onDocumentMouseOut);
  window.addEventListener("hashchange", () => {
    if (state.onboardingOpen) closeOnboardingView("dismissed");
    void applyRoute();
  });
  events.syncProgress.on(onSyncProgress);
  onUpdateStatus(applyUpdateState);
  events.desktopExitRequested.on((request: number) => {
    void onDesktopExitRequested(request);
  });
  const rawMygo = (globalThis as { mygo?: { on?: (event: string, fn: (data: unknown) => void) => () => void } }).mygo;
  rawMygo?.on?.("desktop:close-action-changed", (data) => {
    const action = (data as { action?: CloseAction } | null)?.action;
    if (action !== "ask" && action !== "tray" && action !== "exit") return;
    closeToTray.saved = action === "tray";
    if (state.snapshot) {
      state.snapshot.settings.closeToTray = action === "tray";
      (state.snapshot.settings as { closeAction?: CloseAction }).closeAction = action;
    }
    updateCloseToTrayControl();
    updateCloseActionUI(action);
  });
  window.addEventListener("beforeunload", (event) => {
    if (!exitApproved && (projectHasDraft() || writingProject !== null)) {
      event.preventDefault();
      event.returnValue = true;
    }
  });
  window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => {
    if (state.theme === "auto") {
      applyThemeAttribute();
      updateChrome();
    }
  });
  window.addEventListener("focus", () => {
    const now = Date.now();
    if (
      now - lastAutoLocalInspect < 10_000 ||
      state.localScanning ||
      isSyncing() ||
      !state.snapshot ||
      countLocalBound(state.snapshot.projects) === 0 ||
      projectHasDraft()
    ) {
      return;
    }
    lastAutoLocalInspect = now;
    void runLocalInspection(false);
  });
}

function callWindowControl(cmd: string): void {
  const host = (globalThis as { mygo?: { windowControl?: (c: string) => void } }).mygo;
  host?.windowControl?.(cmd);
}

function onDocumentMouseDown(event: MouseEvent): void {
  if (event.button !== 0 || !document.documentElement.classList.contains("is-frameless-host")) return;
  const target = event.target as HTMLElement | null;
  if (!target) return;
  const resizeEl = target.closest<HTMLElement>("[data-win-resize]");
  if (resizeEl?.dataset.winResize) {
    event.preventDefault();
    callWindowControl(`resize-${resizeEl.dataset.winResize}`);
    return;
  }
  const dragZone = target.closest<HTMLElement>(".topbar");
  if (!dragZone) return;
  if (target.closest("button, a, input, select, textarea, label, [data-no-drag]")) return;
  event.preventDefault();
  if (event.detail >= 2) {
    callWindowControl("toggle-maximize");
  } else {
    callWindowControl("drag");
  }
}

function selectStarInPlace(id: number, pulse = false): void {
  if (!state.snapshot) return;
  if (state.inlineEditId !== null && state.inlineEditId !== id) {
    state.inlineEditId = null;
  }
  state.selectedStarId = id;
  if (pulse) planetariumCtrl?.triggerPulse();
  const projects = state.snapshot.projects;
  const project = projects.find((p) => p.id === id);
  if (!project) return;

  document.querySelectorAll<HTMLElement>("#star-catalog .star-row").forEach((row) => {
    row.classList.toggle("is-selected", Number(row.dataset.id) === id);
  });
  document.querySelectorAll<HTMLButtonElement>(".focus-pill-select").forEach((button) => {
    button.setAttribute("aria-pressed", String(Number(button.dataset.id) === id));
  });

  const dock = document.querySelector<HTMLElement>("#locked-star-dock");
  if (dock) {
    const starMap = computeStarMap(projects, state.localMap);
    dock.innerHTML = renderLockedStarDock(
      project,
      starMap.get(project.id),
      Boolean(state.snapshot.canManageLocal),
      Boolean(readOnlyReason()),
    );
  }
}

function setPlanetHelpOpen(open: boolean): void {
  const pop = document.querySelector<HTMLElement>("#planet-help-popover");
  const btn = document.querySelector<HTMLButtonElement>("#planet-help-btn");
  if (!pop || !btn) return;
  pop.hidden = !open;
  btn.classList.toggle("is-on", open);
  btn.setAttribute("aria-expanded", String(open));
}

function closePlanetHelpIfOpen(): boolean {
  const pop = document.querySelector<HTMLElement>("#planet-help-popover");
  if (!pop || pop.hidden) return false;
  setPlanetHelpOpen(false);
  return true;
}

function updateLegendChipsUI(): void {
  document.querySelectorAll<HTMLElement>("[data-legend-filter]").forEach((btn) => {
    btn.classList.toggle("is-on", btn.dataset.legendFilter === state.legendHighlight && state.legendHighlight !== "");
  });
}

function onDocumentMouseOver(event: MouseEvent): void {
  const target = event.target instanceof Element ? event.target : null;
  if (!target) return;
  const starRow = target.closest<HTMLElement>("[data-star-hover]");
  if (starRow && state.inlineEditId === null) {
    const id = Number(starRow.dataset.starHover);
    if (id > 0) {
      planetariumCtrl?.setExternalHover(id);
    }
    return;
  }
  const legendBtn = target.closest<HTMLElement>("[data-legend-filter]");
  if (legendBtn) {
    const filter = (legendBtn.dataset.legendFilter ?? "") as LegendFilter;
    state.legendHighlight = filter;
    updateLegendChipsUI();
  }
}

function onDocumentMouseOut(event: MouseEvent): void {
  const target = event.target instanceof Element ? event.target : null;
  if (!target) return;
  const related = event.relatedTarget instanceof Element ? event.relatedTarget : null;
  const starRow = target.closest<HTMLElement>("[data-star-hover]");
  if (starRow) {
    if (!related || !related.closest("[data-star-hover]")) {
      planetariumCtrl?.setExternalHover(null);
    }
    return;
  }
  const legendBtn = target.closest<HTMLElement>("[data-legend-filter]");
  if (legendBtn) {
    if (!related || !related.closest("[data-legend-filter]")) {
      state.legendHighlight = legendPinned;
      updateLegendChipsUI();
    }
  }
}

/* ------------------------------------------------------------------ */
/* Routing & Draft Guard                                               */
/* ------------------------------------------------------------------ */

function parseHash(): { page: PageName; detailID: number | null } {
  const raw = location.hash.replace(/^#\/?/, "");
  const [segment, second] = raw.split("/");
  if (segment === "project" && second) {
    const id = Number(second);
    if (Number.isFinite(id) && id > 0) return { page: "projects", detailID: id };
  }
  if (segment === "overview" || segment === "inbox" || segment === "projects" || segment === "insights" || segment === "settings") {
    return { page: segment, detailID: null };
  }
  return { page: "overview", detailID: null };
}

async function applyRoute(): Promise<void> {
  const parsed = parseHash();
  if (state.detailID && parsed.detailID !== state.detailID && (projectHasDraft() || writingProject === state.detailID)) {
    const target = location.hash;
    history.replaceState(history.state, "", `#/project/${state.detailID}`);
    if (!(await permitProjectLeave())) return;
    history.replaceState(history.state, "", target || "#/overview");
  }
  const changedProject = state.detailID !== parsed.detailID;
  if (changedProject) {
    state.detailDocTab = "readme";
    state.detailAIRulePath = "";
    detailRequest++;
    detailInFlight = null;
    state.detail = null;
    projectDraft = null;
    editorUnavailable = false;
  }
  state.inlineEditId = null;
  state.page = parsed.page;
  state.detailID = parsed.detailID;
  state.detailLoading = Boolean(parsed.detailID && !state.detail);
  render();
  if (parsed.detailID) await loadDetail(parsed.detailID);
  if (state.detailID === parsed.detailID && state.page === parsed.page) {
    if (pendingFocusLegacyConfirm && state.page === "settings" && !state.detailID) {
      pendingFocusLegacyConfirm = false;
      focusLegacyConfirm();
    } else if (pendingScrollToUpdate && state.page === "settings" && !state.detailID) {
      pendingScrollToUpdate = false;
      scrollToUpdate();
    } else {
      document.querySelector<HTMLElement>("#main")?.scrollTo({ top: 0 });
    }
  }
}

function acceptProjectDetail(detail: ProjectDetailEx): void {
  state.detail = detail;
  if (!detail.aiRules?.length) state.detailDocTab = "readme";
  state.detailAIRulePath = selectedAIRule(detail)?.path ?? "";
  editorUnavailable = false;
  projectDraft = projectDraft ? observeManualUpdate(projectDraft, detail.project) : newProjectDraft(detail.project);
}

async function loadDetail(id: number): Promise<void> {
  if (state.detailID !== id) return;
  if (writingProject === id) {
    deferredProjectRefresh = id;
    return;
  }
  const request = ++detailRequest;
  detailInFlight = id;
  state.detailLoading = !state.detail;
  try {
    const detail = await getProjectEx(id);
    if (request !== detailRequest || state.detailID !== id) return;
    acceptProjectDetail(detail);
  } catch (error) {
    if (request !== detailRequest || state.detailID !== id) return;
    state.error = messageOf(error);
    editorUnavailable = true;
  } finally {
    if (request === detailRequest && state.detailID === id) {
      detailInFlight = null;
      state.detailLoading = false;
      render();
    }
  }
}

async function navigateTo(hash: string): Promise<void> {
  if (location.hash === hash) return;
  if (state.detailID && hash !== `#/project/${state.detailID}` && !(await permitProjectLeave())) return;
  location.hash = hash;
}

function navigate(page: PageName): void {
  void navigateTo(`#/${page}`);
}

function openProject(id: number): void {
  if (id > 0) void navigateTo(`#/project/${id}`);
}

function projectHasDraft(): boolean {
  return Boolean(projectDraft && projectDraft.id === state.detailID && draftDirty(projectDraft));
}

async function onDesktopExitRequested(request: number): Promise<void> {
  if (!Number.isSafeInteger(request) || request <= 0 || handlingExitRequest) return;
  handlingExitRequest = true;
  try {
    try {
      exitApproved = await permitProjectLeave(true);
    } catch (error) {
      exitApproved = false;
      toast(messageOf(error), "error");
    }
    updateProjectWriteControls();
    if (!(await Service.resolveExit(request, exitApproved))) {
      exitApproved = false;
      toast("退出请求已失效，请重试。编辑内容仍在。", "error");
    }
  } catch {
    exitApproved = false;
    toast("未能退出。编辑内容仍在，请重试。", "error");
  } finally {
    handlingExitRequest = false;
    updateProjectWriteControls();
  }
}

async function permitProjectLeave(exiting = false): Promise<boolean> {
  if (writingProject !== null && (exiting || writingProject === state.detailID)) {
    toast(exiting ? "正在保存项目，请稍后再退出。" : "正在保存项目，请稍后再离开。", "default");
    return false;
  }
  if (!projectHasDraft()) return true;
  if (leavePromptOpen) return false;
  leavePromptOpen = true;
  try {
    const choice = await askAboutProjectDraft(exiting);
    if (choice === "discard") {
      if (!exiting) projectDraft = null;
      return true;
    }
    return choice === "save" && (await persistProjectDraft()) && !projectHasDraft();
  } finally {
    leavePromptOpen = false;
  }
}

function askAboutProjectDraft(exiting: boolean): Promise<string> {
  const dialog = document.createElement("dialog");
  dialog.id = "project-draft-dialog";
  dialog.className = "project-draft-dialog";
  dialog.setAttribute("aria-labelledby", "project-draft-title");
  dialog.setAttribute("aria-describedby", "project-draft-explanation");
  const cannotSave = Boolean(
    projectDraft?.newer || editorUnavailable || readOnlyReason() || !hasManualRevision(projectDraft?.base.revision),
  );
  const action = exiting ? "退出" : "离开";
  dialog.innerHTML = `<h2 id="project-draft-title">还有未保存的编辑</h2>
    <p id="project-draft-explanation">${
      projectDraft?.newer
        ? "请返回项目处理保存冲突，或放弃本次编辑。"
        : cannotSave
          ? "当前无法保存。你可以继续编辑或放弃本次编辑。"
          : exiting
            ? "退出 VibeDeck 前，可以先保存这次编辑。"
            : "离开项目前，可以先保存这次编辑。"
    }</p>
    <div class="project-draft-actions">
      <button class="btn btn-ghost" type="button" data-leave="stay" autofocus>继续编辑</button>
      <button class="btn btn-ghost" type="button" data-leave="discard">放弃并${action}</button>
      <button class="btn btn-primary" type="button" data-leave="save" ${cannotSave ? "disabled" : ""}>保存并${action}</button>
    </div>`;
  document.body.append(dialog);
  return new Promise((resolve) => {
    dialog.addEventListener(
      "close",
      () => {
        const result = dialog.returnValue;
        dialog.remove();
        resolve(result);
      },
      { once: true },
    );
    dialog.addEventListener("click", (event) => {
      const choice = (event.target as HTMLElement).closest<HTMLButtonElement>("button[data-leave]");
      if (choice && !choice.disabled) dialog.close(choice.dataset.leave);
    });
    dialog.showModal();
  });
}

/* ------------------------------------------------------------------ */
/* Events                                                              */
/* ------------------------------------------------------------------ */

function onDocumentClick(event: MouseEvent): void {
  const target = event.target as HTMLElement;
  const external = target.closest<HTMLAnchorElement>("a[data-external]");
  if (external) {
    event.preventDefault();
    const url = webURL(external.getAttribute("href"));
    if (!url) {
      toast("只支持有效的 HTTP(S) 网页链接。", "error");
      return;
    }
    void Service.openExternal(url.href).catch((error) => toast(messageOf(error), "error"));
    return;
  }

  if (isRemoveModalOpen() && handleRemoveClick(target)) {
    return;
  }

  if (isLocalDiscoverOpen() && handleLocalDiscoverClick(target)) {
    return;
  }

  if (state.onboardingOpen && handleOnboardingClick(target)) {
    return;
  }

  const route = target.closest<HTMLAnchorElement>('a[href^="#/"]');
  if (route && event.button === 0 && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
    event.preventDefault();
    void navigateTo(route.hash);
    return;
  }

  const helpBtn = target.closest<HTMLElement>('[data-action="toggle-planet-help"]');
  if (helpBtn) {
    const pop = document.querySelector<HTMLElement>("#planet-help-popover");
    setPlanetHelpOpen(Boolean(pop && pop.hidden));
    return;
  }
  if (!target.closest("#planet-help-popover")) {
    closePlanetHelpIfOpen();
  }

  const legendBtn = target.closest<HTMLElement>("[data-legend-filter]");
  if (legendBtn) {
    const f = (legendBtn.dataset.legendFilter ?? "") as LegendFilter;
    legendPinned = legendPinned === f ? "" : f;
    state.legendHighlight = legendPinned;
    updateLegendChipsUI();
    return;
  }

  const actionEl = target.closest<HTMLElement>("[data-action]");
  if (!actionEl) {
    if (target.classList.contains("palette-backdrop")) closePaletteView(paletteRoot);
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
      openPaletteView(paletteRoot, paletteCallbacks);
      break;
    case "open-onboarding":
      openOnboarding(1);
      break;
    case "close-palette":
      closePaletteView(paletteRoot);
      break;
    case "palette-item":
      executePaletteItem(Number(actionEl.dataset.index ?? "-1"), paletteRoot);
      break;
    case "open-project":
      openProject(id);
      break;
    case "set-inbox-filter": {
      const filter = actionEl.dataset.filter;
      if (filter && Object.hasOwn(inboxFilters, filter)) {
        state.inboxFilter = filter as InboxFilter;
        render();
        pageEl.querySelector<HTMLElement>(`[data-filter="${filter}"]`)?.focus();
      }
      break;
    }
    case "dismiss-inbox":
    case "restore-inbox":
    case "clear-inbox-dismissed": {
      const snapshot = state.snapshot;
      if (!snapshot || readOnlyReason()) break;
      try {
        if (action === "clear-inbox-dismissed") clearDismissedInbox(snapshot.dataPath);
        else {
          const entry = deriveInboxEntries(snapshot.projects, state.localMap).find(
            (item) => item.project.id === id && item.kind === actionEl.dataset.kind,
          );
          if (!entry) break;
          const change = action === "dismiss-inbox" ? dismissInboxItem : restoreInboxItem;
          change(snapshot.dataPath, entry);
        }
        render();
        pageEl.querySelector<HTMLElement>('.inbox-page [aria-pressed="true"]')?.focus();
      } catch {
        toast("无法在此设备保存待办暂缓状态。", "error");
      }
      break;
    }
    case "toggle-focus":
      void toggleQuickFlag(id);
      break;
    case "start-inline-edit":
      if (readOnlyReason()) break;
      state.inlineEditId = id;
      render();
      requestAnimationFrame(() => document.querySelector<HTMLInputElement>(`#inline-next-${id}`)?.focus());
      break;
    case "cancel-inline-edit":
      state.inlineEditId = null;
      render();
      break;
    case "inspect-local":
      void runLocalInspection(true);
      break;
    case "auto-match-local":
      void autoMatchLocalRepos();
      break;
    case "pick-local":
      void pickLocalRepo(id);
      break;
    case "clear-local":
      void clearLocalRepo(id);
      break;
    case "open-local": {
      const targetKind = actionEl.dataset.target as LocalOpenTarget | undefined;
      if (targetKind === "folder" || targetKind === "terminal" || targetKind === "editor") {
        void openLocalTarget(id, targetKind);
      }
      break;
    }
    case "set-detail-doc-tab": {
      const tab = actionEl.dataset.tab;
      if ((tab === "readme" || tab === "ai-rules") && state.detail?.aiRules?.length && tab !== state.detailDocTab) {
        state.detailDocTab = tab;
        updateDetailReader('[data-action="set-detail-doc-tab"][aria-pressed="true"]');
      }
      break;
    }
    case "select-ai-rule": {
      const path = actionEl.dataset.path;
      if (path && state.detailDocTab === "ai-rules" && state.detail?.aiRules?.some((rule) => rule.path === path)) {
        state.detailAIRulePath = path;
        updateDetailReader('[data-action="select-ai-rule"][aria-pressed="true"]');
      }
      break;
    }
    case "copy-ai-rule": {
      const rule = state.detail && state.detailDocTab === "ai-rules" ? selectedAIRule(state.detail) : undefined;
      if (rule) void copyTextToClipboard(rule.content, "AI 规则已复制");
      break;
    }
    case "copy-ai-context":
      void copyAIContext(id);
      break;
    case "copy-local-path":
      void copyTextToClipboard(actionEl.dataset.path ?? "", "本地目录路径已复制");
      break;
    case "resolve-project-keep":
      resolveProjectConflict(true);
      break;
    case "resolve-project-reload":
      resolveProjectConflict(false);
      break;
    case "back":
      navigate("projects");
      break;
    case "go-projects":
      navigate("projects");
      break;
    case "filter-missing":
      state.visibility = "missing";
      state.query = "";
      state.stage = "all";
      state.tag = null;
      navigate("projects");
      break;
    case "remove-project":
      openRemoveProject(id);
      break;
    case "remove-missing-projects":
      openRemoveMissingProjects();
      break;
    case "go-insights":
      navigate("insights");
      break;
    case "go-settings":
      navigate("settings");
      break;
    case "goto-legacy-confirm":
      void gotoLegacyConfirm();
      break;
    case "goto-update":
      void gotoUpdate();
      break;
    case "check-update":
    case "download-update":
    case "install-and-relaunch":
      void runUpdateAction(action);
      break;
    case "relaunch-update":
      void restartForUpdate(true);
      break;
    case "set-insights-forks": {
      const exclude = actionEl.dataset.exclude === "1";
      if (state.insightsExcludeForks !== exclude) {
        state.insightsExcludeForks = exclude;
        render();
      }
      break;
    }
    case "dismiss-token-warning": {
      const s = state.snapshot?.settings;
      if (s?.tokenWarning) {
        const sig = tokenWarningSignature(s.tokenSource, s.tokenWarning);
        state.dismissedTokenWarning = sig;
        try {
          localStorage.setItem(DISMISSED_TOKEN_WARNING_KEY, sig);
        } catch {
          // Non-critical.
        }
        const slot = document.querySelector<HTMLElement>("#token-warning-slot");
        if (slot) slot.innerHTML = renderTokenWarningHTML(s);
        else render();
      }
      break;
    }
    case "restore-token-warning": {
      state.dismissedTokenWarning = "";
      try {
        localStorage.removeItem(DISMISSED_TOKEN_WARNING_KEY);
      } catch {
        // Non-critical.
      }
      const s = state.snapshot?.settings;
      const slot = document.querySelector<HTMLElement>("#token-warning-slot");
      if (s && slot) slot.innerHTML = renderTokenWarningHTML(s);
      else render();
      break;
    }
    case "retry":
      void reloadEverything();
      break;
    case "restore-last-good":
      void restoreLastGood();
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
    case "import-workspace":
      void importWorkspace();
      break;
    case "keep-historical-example":
    case "confirm-historical-example":
      void resolveHistoricalExample(id, action === "keep-historical-example", actionEl);
      break;
    case "copy-path":
      void copyPath();
      break;
    case "set-theme": {
      const theme = actionEl.dataset.themeChoice as Theme | undefined;
      if (theme === "auto" || theme === "light" || theme === "dark") setTheme(theme);
      break;
    }
    case "set-close-action": {
      const closeAction = actionEl.dataset.closeAction as CloseAction | undefined;
      if (closeAction === "ask" || closeAction === "tray" || closeAction === "exit") {
        void saveCloseAction(closeAction);
      }
      break;
    }
    case "win-minimize":
      callWindowControl("minimize");
      break;
    case "win-maximize":
      callWindowControl("toggle-maximize");
      break;
    case "win-close":
      callWindowControl("close");
      break;
    case "select-star":
      if (id > 0) selectStarInPlace(id, true);
      break;
    case "set-overview-filter": {
      const f = actionEl.dataset.filter as OverviewFilter | undefined;
      if (f === "all" || f === "focus" || f === "attention" || f === "local") {
        state.overviewFilter = f;
        render();
      }
      break;
    }
    case "set-visibility": {
      const value = actionEl.dataset.visibility as Visibility | undefined;
      if (value) state.visibility = value;
      renderProjectsListInPlace();
      break;
    }
    case "filter-stage": {
      const stage = actionEl.dataset.stage as Stage | undefined;
      if (stage) {
        state.stage = stage;
        state.query = "";
        state.tag = null;
        state.visibility = "all";
        if (state.page === "projects" && !state.detailID) renderProjectsListInPlace();
        else navigate("projects");
      }
      break;
    }
    case "filter-tag": {
      const tag = actionEl.dataset.tag ?? "";
      if (state.page === "projects" && !state.detailID) {
        state.tag = tag && state.tag !== tag ? tag : null;
        renderProjectsListInPlace();
      } else {
        state.tag = tag || null;
        state.query = "";
        state.stage = "all";
        state.visibility = "all";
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
    default:
      break;
  }
}

function onDocumentSubmit(event: SubmitEvent): void {
  const form = event.target;
  if (!(form instanceof HTMLFormElement)) return;
  event.preventDefault();
  if (readOnlyReason()) return;
  if (form.id === "meta-form") {
    void saveMeta(form);
  } else if (form.id === "settings-form") {
    void saveSettings(form);
  } else if (form.dataset.inlineCuration) {
    const id = Number(form.dataset.inlineCuration);
    if (id > 0) void saveInlineCuration(id, form);
  }
}

function updateProjectInput(event: Event): void {
  const target = event.target;
  if (
    !(target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement || target instanceof HTMLSelectElement) ||
    target.form?.id !== "meta-form" ||
    !projectDraft ||
    projectDraft.id !== state.detailID
  ) {
    return;
  }
  const values = projectDraft.values;
  switch (target.name) {
    case "stage":
      values.stage = target.value as Stage;
      break;
    case "tags":
      values.tags = target.value;
      break;
    case "notes":
      values.notes = target.value;
      break;
    case "nextStep":
      values.nextStep = target.value;
      break;
    case "blockerNote":
      values.blockerNote = target.value;
      break;
    case "focus":
      if (target instanceof HTMLInputElement) values.focus = target.checked;
      break;
    case "blocked":
      if (target instanceof HTMLInputElement) {
        values.blocked = target.checked;
        const wrap = document.querySelector<HTMLElement>("label#blocker-note-wrap");
        if (wrap) wrap.hidden = !target.checked;
      }
      break;
  }
}

function onDocumentInput(event: Event): void {
  const target = event.target;
  if (target instanceof HTMLElement && handleOnboardingInput(target)) return;
  updateProjectInput(event);
  if (!(target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement)) return;
  if (target.id === "project-search") {
    state.query = target.value;
    updateProjectSearchInPlace();
  } else if (target.id === "palette-input") {
    state.paletteQuery = target.value;
    state.paletteIndex = 0;
    renderPaletteItems(paletteCallbacks, false);
  }
}

function onDocumentChange(event: Event): void {
  const target = event.target;
  if (target instanceof HTMLElement && handleOnboardingChange(target)) return;
  updateProjectInput(event);
  if (target instanceof HTMLInputElement && target.id === "close-to-tray") {
    void saveCloseToTray(target.checked);
    return;
  }
  if (target instanceof HTMLInputElement && (target.name === "autoCheckUpdates" || target.name === "updateIncludePrerelease")) {
    void saveUpdatePreferences();
    return;
  }
  if (!(target instanceof HTMLSelectElement)) return;
  if (target.id === "stage-filter") {
    state.stage = target.value as Stage | "all";
    renderProjectsListInPlace();
  } else if (target.id === "sort-select") {
    state.sort = target.value as SortKey;
    renderProjectsListInPlace();
  } else if (target.dataset.localTool) {
    void saveLocalToolsPreference();
  }
}

function onDocumentKeydown(event: KeyboardEvent): void {
  if (leavePromptOpen) return;
  if (isRemoveModalOpen()) {
    handleRemoveKeydown(event);
    return;
  }
  if (isLocalDiscoverOpen()) {
    handleLocalDiscoverKeydown(event);
    return;
  }
  if (state.onboardingOpen) {
    handleOnboardingKeydown(event);
    return;
  }
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
    event.preventDefault();
    state.paletteOpen ? closePaletteView(paletteRoot) : openPaletteView(paletteRoot, paletteCallbacks);
    return;
  }
  if (state.paletteOpen) {
    if (event.isComposing) return;
    const key = event.key.toLowerCase();
    const projectId = highlightedPaletteProjectId();
    if (projectId !== undefined && event.ctrlKey && !event.altKey && !event.shiftKey && !event.metaKey && (key === "e" || key === "t" || key === "f")) {
      event.preventDefault();
      if (event.repeat) return;
      if (key === "f") {
        if (!readOnlyReason()) void toggleQuickFlag(projectId);
      } else {
        const project = state.snapshot?.projects.find((candidate) => candidate.id === projectId);
        if (project?.localPath?.trim() && localStatusFor(projectId)?.exists !== false) {
          closePaletteView(paletteRoot);
          void openLocalTarget(projectId, key === "e" ? "editor" : "terminal");
        }
      }
      return;
    }
    if (event.key === "Escape") {
      event.preventDefault();
      closePaletteView(paletteRoot);
    } else if (event.key === "Tab") {
      const dialog = paletteRoot.querySelector<HTMLElement>(".palette-dialog");
      const focusable = dialog ? Array.from(dialog.querySelectorAll<HTMLElement>("input, button:not([disabled])")) : [];
      if (focusable.length > 0) {
        event.preventDefault();
        const currentIndex = focusable.indexOf(document.activeElement as HTMLElement);
        const nextIndex =
          currentIndex < 0 ? 0 : (currentIndex + (event.shiftKey ? -1 : 1) + focusable.length) % focusable.length;
        const nextEl = focusable[nextIndex];
        nextEl?.focus();
        if (nextEl?.classList.contains("palette-item")) {
          const itemIdx = Number(nextEl.dataset.index ?? "-1");
          if (itemIdx >= 0) syncPaletteSelection(itemIdx);
        }
      }
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      movePaletteSelection(1);
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      movePaletteSelection(-1);
    } else if (event.key === "Enter") {
      event.preventDefault();
      executePaletteItem(state.paletteIndex, paletteRoot);
    }
    return;
  }
  if (event.key === "Escape") {
    if (closePlanetHelpIfOpen()) {
      event.preventDefault();
      return;
    }
    if (state.inlineEditId !== null) {
      state.inlineEditId = null;
      render();
      return;
    }
    const active = document.activeElement;
    if (active instanceof HTMLInputElement && active.matches("#project-search")) {
      state.query = "";
      active.value = "";
      updateProjectSearchInPlace();
      active.blur();
    }
    return;
  }
  const rawTarget = event.target;
  const target = rawTarget instanceof Element ? rawTarget : null;
  if (
    (event.key === "Enter" || event.key === " ") &&
    target instanceof HTMLElement &&
    target.matches('.star-row[data-action="select-star"]')
  ) {
    event.preventDefault();
    const starId = Number(target.dataset.id ?? "0");
    if (starId > 0) selectStarInPlace(starId, true);
    return;
  }
  const isTyping = Boolean(target?.matches("input, textarea, select, [contenteditable=true]"));
  if (event.key === "/" && !isTyping && state.page === "projects" && !state.detailID) {
    event.preventDefault();
    focusSearch();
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
  const focused = document.activeElement;
  const form = pageEl.querySelector<HTMLFormElement>("form#meta-form");
  const field =
    focused instanceof HTMLInputElement || focused instanceof HTMLTextAreaElement || focused instanceof HTMLSelectElement
      ? focused
      : null;
  const restoreFocus = field && form && field.form === form && Number(form.dataset.id) === state.detailID;
  const selection =
    restoreFocus && (field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement)
      ? ([field.selectionStart, field.selectionEnd] as const)
      : null;

  disposeReadme?.();
  disposeReadme = undefined;
  planetariumCtrl?.dispose();
  planetariumCtrl = null;
  if (
    (legendPinned === "private" || state.legendHighlight === "private") &&
    state.snapshot && !state.snapshot.projects.some((project) => project.private)
  ) {
    if (legendPinned === "private") legendPinned = "";
    if (state.legendHighlight === "private") state.legendHighlight = legendPinned;
  }
  pageEl.innerHTML = renderPage();

  const planetCanvas = pageEl.querySelector<HTMLCanvasElement>("#planetarium-canvas");
  if (planetCanvas && state.snapshot) {
    planetariumCtrl = mountPlanetarium(planetCanvas, {
      getProjects: () => state.snapshot?.projects ?? [],
      getLocalMap: () => state.localMap,
      getSelectedId: () => resolveSelectedStar(state.snapshot?.projects ?? [])?.id ?? null,
      getLegendFilter: () => state.legendHighlight,
      isSyncing: () => isSyncing(),
      isDark: () => effectiveDark(),
      onSelect: (projectId) => selectStarInPlace(projectId, true),
      onOpen: (projectId) => openProject(projectId),
    });
  }

  if (restoreFocus && !leavePromptOpen) {
    const current = pageEl.querySelector<HTMLFormElement>("form#meta-form")?.elements.namedItem(field.name);
    if (current instanceof HTMLElement) current.focus({ preventScroll: true });
    if (
      selection?.[0] != null &&
      selection[1] != null &&
      (current instanceof HTMLInputElement || current instanceof HTMLTextAreaElement)
    ) {
      current.setSelectionRange(selection[0], selection[1]);
    }
  }

  updateProjectWriteControls();

  mountDetailReader();
  updateChrome();
  if (state.paletteOpen) renderPaletteItems(paletteCallbacks);
}

function updateDetailReader(focusSelector: string): void {
  const reader = pageEl.querySelector<HTMLElement>("#detail-reader");
  if (!reader || !state.detail) return;
  disposeReadme?.();
  disposeReadme = undefined;
  reader.innerHTML = detailReaderHTML(state.detail);
  mountDetailReader();
  reader.querySelector<HTMLElement>(focusSelector)?.focus({ preventScroll: true });
}

function mountDetailReader(): void {
  const detail = state.detail;
  const root = pageEl.querySelector<HTMLElement>("#readme, #ai-rule-view");
  if (!detail || !root) return;
  const isReadme = root.id === "readme";
  const rule = isReadme ? undefined : selectedAIRule(detail);
  const markup = rule
    ? rule.renderHTML || (rule.content.trim() ? "<p>此规则暂时无法预览，可复制原文。</p>" : "<p>此规则文件为空。</p>")
    : detail.readmeHTML;
  disposeReadme = mountReadmeHTML(root, markup, {
    open: (url) => Service.openExternal(url),
    notify: (message) => toast(message, "error"),
    original: isReadme ? webURL(detail.project.url) : null,
    unavailableMessage: isReadme ? undefined : "AI 规则暂时无法预览。",
  });
}

function renderPage(): string {
  if (state.loading) return loadingPage();
  if (state.error && !state.snapshot) return errorPage(state.error);
  if (state.page === "projects" && state.detailID) {
    return detailPage({ projectDraft, editorUnavailable });
  }
  switch (state.page) {
    case "inbox":
      return inboxPage();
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
  updateChromeView(effectiveDark());
  renderReadOnlyNotice();
  updateCloseToTrayControl();
  renderToast();
}

function renderReadOnlyNotice(): void {
  const reason = readOnlyReason();
  if (!reason) return;
  const page = pageEl?.querySelector(".page");
  if (page && !page.querySelector("#workspace-read-only")) {
    page.insertAdjacentHTML(
      "afterbegin",
      `<div id="workspace-read-only" class="notice notice-warn" role="status">${icon("alert", 16)}<p>${escapeHTML(reason)}</p></div>`,
    );
  }
  document
    .querySelectorAll<HTMLButtonElement | HTMLInputElement | HTMLSelectElement>(
      'button[data-action="sync"], button[data-action="toggle-focus"], button[data-action="pick-local"], button[data-action="clear-local"], button[data-action="auto-match-local"], button[data-action="clear-token"], button[data-action="test-connection"], button[data-action="set-close-action"], button[data-action="remove-project"], button[data-action="remove-missing-projects"], #preferred-editor, #preferred-terminal, #settings-form input, #settings-form select, #settings-form button[type="submit"], #meta-form button[type="submit"]',
    )
    .forEach((control) => {
      control.disabled = true;
    });
}

/* ------------------------------------------------------------------ */
/* Theme & Toast                                                       */
/* ------------------------------------------------------------------ */

function effectiveDark(): boolean {
  if (state.theme === "dark") return true;
  if (state.theme === "light") return false;
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

function applyThemeAttribute(): void {
  const resolved =
    state.theme === "auto"
      ? window.matchMedia("(prefers-color-scheme: dark)").matches
        ? "dark"
        : "light"
      : state.theme;
  document.documentElement.dataset.theme = resolved;
  document.documentElement.dataset.themeMode = state.theme;
  document.documentElement.style.colorScheme = resolved;
  const meta = document.querySelector<HTMLMetaElement>("#theme-color-meta");
  if (meta) meta.content = resolved === "dark" ? "#060911" : "#f4f6fa";
  const bridge = (globalThis as { mygo?: { notifyTheme?: (theme: string) => void } }).mygo;
  try {
    bridge?.notifyTheme?.(resolved);
  } catch {
    // Non-critical host theme hint.
  }
}

function setTheme(theme: Theme): void {
  state.theme = theme;
  applyThemeAttribute();
  try {
    localStorage.setItem(THEME_KEY, theme);
  } catch {
    // Non-critical.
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
    <span class="toast-icon">${icon(tone === "error" ? "alert" : tone === "success" ? "check" : "compass", 16)}</span>
    <span>${escapeHTML(state.toast.message)}</span>
  </div>`;
}

/* ------------------------------------------------------------------ */
/* Data & Local Git Actions                                            */
/* ------------------------------------------------------------------ */

async function reloadEverything(): Promise<void> {
  state.loading = true;
  state.error = "";
  render();
  try {
    state.snapshot = await getSnapshotEx();
    await applyRoute();
  } catch (error) {
    state.error = messageOf(error);
  } finally {
    state.loading = false;
    render();
  }
}

async function restoreLastGood(): Promise<void> {
  state.loading = true;
  state.error = "";
  render();
  try {
    await Service.restoreLastGood();
    state.snapshot = await getSnapshotEx();
    await applyRoute();
    toast("已恢复上次完整保存的数据，原文件和备份均已保留。", "success");
  } catch (error) {
    state.error = messageOf(error);
  } finally {
    state.loading = false;
    render();
  }
}

async function runSyncForOnboarding(): Promise<{ ok: boolean; error?: string }> {
  if (readOnlyReason()) return { ok: false, error: readOnlyReason() };
  if (isSyncing()) return { ok: false, error: "已有同步任务正在后台进行，请稍候完成。" };
  state.syncing = true;
  state.sync = { status: "connecting", done: 0, total: 0, message: "正在连接 GitHub…", at: new Date().toISOString() };
  updateChrome();
  syncOnboardingProgress(state.sync);
  planetariumCtrl?.triggerPulse();
  try {
    const report = await Service.syncNow();
    presentSyncReport(report);
    await refreshAfterSync();
    const ok = report.run.coverage === "complete" || report.run.coverage === "partial";
    return ok ? { ok: true } : { ok: false, error: report.message || state.snapshot?.lastSyncError || "同步未完成。" };
  } catch (error) {
    const msg = messageOf(error);
    if (!state.sync?.report) {
      state.sync = { status: "failed", done: 0, total: 0, message: msg, at: new Date().toISOString() };
      toast(msg, "error");
    }
    if (state.snapshot) state.snapshot.syncRunning = false;
    await refreshAfterSync();
    return { ok: false, error: state.snapshot?.lastSyncError || msg };
  } finally {
    state.syncing = false;
    if (state.sync && (state.sync.status === "connecting" || state.sync.status === "running")) {
      state.sync = null;
    }
    if (state.snapshot) state.snapshot.syncRunning = false;
    updateChrome();
    syncOnboardingProgress(null);
    scheduleSyncClear();
  }
}

async function triggerSync(): Promise<void> {
  if (isSyncing() || readOnlyReason()) return;
  state.syncing = true;
  state.sync = { status: "connecting", done: 0, total: 0, message: "正在连接 GitHub…", at: new Date().toISOString() };
  updateChrome();
  planetariumCtrl?.triggerPulse();
  if (state.page === "settings") render();
  try {
    presentSyncReport(await Service.syncNow());
  } catch (error) {
    const msg = messageOf(error);
    if (!state.sync?.report) {
      state.sync = { status: "failed", done: 0, total: 0, message: msg, at: new Date().toISOString() };
      toast(msg, "error");
    }
    if (state.snapshot) state.snapshot.syncRunning = false;
  } finally {
    state.syncing = false;
    if (state.sync && (state.sync.status === "connecting" || state.sync.status === "running")) {
      state.sync = null;
    }
    if (state.snapshot) state.snapshot.syncRunning = false;
    updateChrome();
    if (state.page === "settings") render();
    scheduleSyncClear();
  }
}

function onSyncProgress(progress: SyncProgress): void {
  if (progress.background) {
    if (progress.report) void refreshAfterSync(true);
    return;
  }
  if (progress.report) {
    presentSyncReport(progress.report);
    syncOnboardingProgress(null);
  } else if (progress.status === "connecting" || progress.status === "running") {
    state.sync = progress;
    state.syncing = true;
    updateChrome();
    syncOnboardingProgress(progress);
  }
}

function presentSyncReport(report: SyncReport): void {
  const run = report.run;
  const key = `${run.startedAt}/${run.endedAt}`;
  if (lastPresentedSync === key) return;
  lastPresentedSync = key;
  state.sync = { status: run.coverage, done: run.read, total: run.read, message: report.message, at: run.endedAt, report };
  state.syncing = false;
  const diagnostic = report.warnings?.[0];
  const counts =
    run.coverage === "partial" && (run.added || run.updated)
      ? ` 新增 ${run.added ?? 0} 个，更新 ${run.updated ?? 0} 个。`
      : "";
  toast(
    `${report.message}${counts}${diagnostic ? ` ${diagnostic}` : ""}`,
    run.coverage === "complete" ? "success" : run.coverage === "failed" ? "error" : "default",
  );
  updateChrome();
  void refreshAfterSync();
  scheduleSyncClear();
}

function refreshAfterSync(background = false): Promise<void> {
  if (refreshInFlight) return refreshInFlight;
  refreshInFlight = (async () => {
    try {
      state.snapshot = await getSnapshotEx();
      state.error = "";
      if (state.detailID) await loadDetail(state.detailID);
      else if (background && state.page === "settings") {
        const panel = pageEl.querySelector(".sync-card");
        if (panel) panel.outerHTML = renderSettingsSyncPanel(state.snapshot);
      } else render();
      if (!background) refreshOnboardingAfterSync();
    } catch (error) {
      if (!background) toast(messageOf(error), "error");
    } finally {
      refreshInFlight = null;
      if (!background) state.syncing = false;
      updateChrome();
    }
  })();
  return refreshInFlight;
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

async function runLocalInspection(notify: boolean): Promise<void> {
  if (state.localScanning) return;
  state.localScanning = true;
  if (state.page === "inbox") render();
  else updateChrome();
  try {
    const statuses = await inspectLocalReposSafe();
    const map = new Map(state.localMap);
    map.clear();
    for (const item of statuses) map.set(item.projectId, item);
    state.localMap = map;
    state.localCheckedAt = new Date().toISOString();
    if (notify) {
      const issues = statuses.filter((s) => !s.exists || !s.isGit || Boolean(s.error)).length;
      const dirty = statuses.filter(
        (s) => s.exists && s.isGit && !s.error && (s.dirty || s.ahead > 0 || s.behind > 0),
      ).length;
      const parts: string[] = [];
      if (issues > 0) parts.push(`${issues} 个目录异常`);
      if (dirty > 0) parts.push(`${dirty} 个有待处理改动`);
      toast(
        statuses.length === 0
          ? "当前还没有绑定本地 Git 目录。"
          : `已完成 ${statuses.length} 个本地仓库巡检${parts.length > 0 ? `，${parts.join("，")}` : "，工作树均干净"}。`,
        issues > 0 ? "default" : "success",
      );
    }
  } catch (error) {
    if (notify) toast(messageOf(error), "error");
  } finally {
    state.localScanning = false;
    render();
  }
}

async function autoMatchLocalRepos(): Promise<void> {
  if (readOnlyReason()) return;
  const projects = state.snapshot?.projects ?? [];
  if (projects.length > 0 && projects.every((p) => Boolean(p.localPath?.trim()))) {
    toast("所有项目均已绑定本地目录，如需更换请进入项目详情调整。", "default");
    return;
  }
  if (discoverRoot) {
    openLocalDiscoverLoading(discoverRoot, localDiscoverCallbacks);
  }
  try {
    const report = await discoverLocalReposSafe();
    state.snapshot = await getSnapshotEx();
    if (report.matched > 0) {
      await runLocalInspection(false);
    }
    const uncertainCount = report.uncertain?.length ?? 0;
    const unmatchedCount = report.unmatched?.length ?? 0;
    if (uncertainCount === 0 && unmatchedCount === 0) {
      closeLocalDiscoverModal();
      toast(
        report.matched > 0
          ? `自动检索完成：扫描 ${report.scanned} 个目录，已全部绑定 ${report.matched} 个仓库。`
          : "所有项目均已绑定本地目录。",
        "success",
      );
    } else if (discoverRoot) {
      showLocalDiscoverReport(discoverRoot, localDiscoverCallbacks, report);
      if (report.matched > 0) {
        toast(`已自动绑定 ${report.matched} 个确定仓库，其余 ${uncertainCount + unmatchedCount} 个可在弹窗中确认或手动选择。`, "success");
      }
    }
    render();
  } catch (error) {
    closeLocalDiscoverModal();
    toast(messageOf(error), "error");
  }
}

async function pickLocalRepo(id: number): Promise<void> {
  if (readOnlyReason() || id <= 0) return;
  const prevPath = (
    state.snapshot?.projects.find((p) => p.id === id)?.localPath ??
    (state.detailID === id ? state.detail?.project.localPath : "") ??
    ""
  ).trim();
  try {
    const detail = await pickLocalRepoSafe(id);
    replaceProject(detail.project);
    if (state.detailID === id) {
      const saved = newProjectDraft(detail.project);
      projectDraft = projectDraft ? rebaseDraft(projectDraft, saved.base, true) : saved;
      acceptProjectDetail(detail);
    }
    const nextPath = (detail.project.localPath ?? "").trim();
    if (nextPath && nextPath !== prevPath) {
      state.localMap.delete(id);
      toast(`已绑定本地目录：${nextPath}`, "success");
      await runLocalInspection(false);
    }
    render();
    void quietlyRefreshSnapshot();
  } catch (error) {
    toast(messageOf(error), "error");
  }
}

async function clearLocalRepo(id: number): Promise<void> {
  if (readOnlyReason() || id <= 0) return;
  try {
    const detail = await clearLocalRepoSafe(id);
    state.localMap.delete(id);
    replaceProject(detail.project);
    if (state.detailID === id) {
      const saved = newProjectDraft(detail.project);
      projectDraft = projectDraft ? rebaseDraft(projectDraft, saved.base, true) : saved;
      acceptProjectDetail(detail);
    }
    toast("已解除本地目录绑定。", "success");
    render();
    void quietlyRefreshSnapshot();
  } catch (error) {
    toast(messageOf(error), "error");
  }
}

async function openLocalTarget(id: number, target: LocalOpenTarget): Promise<void> {
  try {
    await openLocalTargetSafe(id, target);
  } catch (error) {
    toast(messageOf(error), "error");
  }
}

async function copyAIContext(id: number): Promise<void> {
  const detail = state.detail?.project.id === id ? state.detail : null;
  if (!detail) return;
  const text = buildAIContextMarkdown(detail, localStatusFor(id));
  try {
    await navigator.clipboard.writeText(text);
    toast("已复制项目 Markdown 上下文，可直接粘贴给 AI 助手。", "success");
  } catch {
    toast("无法访问系统剪贴板。", "error");
  }
}

/* ------------------------------------------------------------------ */
/* Project Metadata Writes & Draft Conflict Resolution                 */
/* ------------------------------------------------------------------ */

function hasManualRevision(revision: string | undefined): boolean {
  return typeof revision === "string" && /^[0-9a-f]{64}$/.test(revision);
}

function beginProjectWrite(id: number): boolean {
  if (!exitGuardReady || exitApproved || writingProject !== null || readOnlyReason()) return false;
  writingProject = id;
  if (detailInFlight === id) {
    detailRequest++;
    detailInFlight = null;
    deferredProjectRefresh = id;
  }
  updateProjectWriteControls();
  return true;
}

function finishProjectWrite(id: number, refresh: boolean): void {
  writingProject = null;
  const refreshDetail = deferredProjectRefresh === id || refresh;
  deferredProjectRefresh = null;
  render();
  if (refreshDetail && state.detailID === id) void loadDetail(id);
  void quietlyRefreshSnapshot();
}

function updateProjectWriteControls(): void {
  const form = document.querySelector<HTMLFormElement>("form#meta-form");
  const unavailable = !exitGuardReady || exitApproved;
  if (form) {
    const disabled = unavailable || Boolean(readOnlyReason());
    form.querySelectorAll<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>("input, textarea, select").forEach((control) => {
      control.disabled = disabled;
    });
    const save = form.querySelector<HTMLButtonElement>("button[type=submit]");
    if (save) {
      save.disabled =
        disabled ||
        writingProject !== null ||
        editorUnavailable ||
        Boolean(projectDraft?.newer) ||
        !hasManualRevision(projectDraft?.base.revision);
      save.textContent = writingProject === projectDraft?.id ? "正在保存…" : "保存整理";
    }
  }
  document.querySelectorAll<HTMLButtonElement>('button[data-action="toggle-focus"]').forEach((button) => {
    const currentDetail = Number(button.dataset.id) === state.detailID;
    button.disabled =
      unavailable ||
      writingProject !== null ||
      Boolean(readOnlyReason()) ||
      (currentDetail && (editorUnavailable || Boolean(projectDraft?.newer)));
  });
}

async function toggleQuickFlag(id: number): Promise<void> {
  const card = state.detail?.project.id === id ? state.detail.project : state.snapshot?.projects.find((p) => p.id === id);
  if (!card || (state.detailID === id && (editorUnavailable || projectDraft?.newer))) return;
  if (!hasManualRevision(card.manualRevision)) {
    toast("未读取到项目的保存版本，请重新读取后再试。", "error");
    return;
  }
  if (!beginProjectWrite(id)) return;
  let refresh = false;
  try {
    const payload = {
      id,
      stage: card.stage,
      tags: card.tags,
      notes: card.notes,
      nextStep: card.nextStep,
      pinned: Boolean(card.pinned),
      ifUnchanged: card.manualRevision,
      focus: !card.focus,
    };
    const detail = await saveProjectMetaEx(payload);
    replaceProject(detail.project);
    if (state.detailID === id) {
      const saved = newProjectDraft(detail.project);
      projectDraft = projectDraft ? rebaseDraft(projectDraft, saved.base, true) : saved;
      acceptProjectDetail(detail);
    }
    toast(detail.project.focus ? `已将 ${detail.project.name} 加入今日聚焦` : `已将 ${detail.project.name} 移出今日聚焦`, "success");
  } catch (error) {
    refresh = messageOf(error).includes("保存冲突");
    toast(messageOf(error), "error");
  } finally {
    finishProjectWrite(id, refresh);
  }
}

async function saveInlineCuration(id: number, form: HTMLFormElement): Promise<void> {
  const card = state.snapshot?.projects.find((p) => p.id === id);
  if (!card) return;
  if (!hasManualRevision(card.manualRevision)) {
    toast("未读取到项目版本，请刷新后重试。", "error");
    return;
  }
  const data = new FormData(form);
  const nextStep = String(data.get("nextStep") ?? "").trim();
  const stage = (String(data.get("stage") ?? card.stage) as Stage) || card.stage;
  if (!beginProjectWrite(id)) return;
  let refresh = false;
  try {
    const detail = await saveProjectMetaEx({
      id,
      stage,
      tags: card.tags,
      notes: card.notes,
      nextStep,
      pinned: card.pinned,
      ifUnchanged: card.manualRevision,
    });
    replaceProject(detail.project);
    state.inlineEditId = null;
    toast(`已更新 ${detail.project.name} 的下一步计划`, "success");
  } catch (error) {
    refresh = messageOf(error).includes("保存冲突");
    toast(messageOf(error), "error");
  } finally {
    finishProjectWrite(id, refresh);
  }
}

async function persistProjectDraft(): Promise<boolean> {
  const draft = projectDraft;
  const card = state.detail?.project;
  if (!draft || draft.id !== state.detailID || card?.id !== draft.id || draft.newer || editorUnavailable) return false;
  if (!hasManualRevision(draft.base.revision)) {
    toast("未读取到项目的保存版本，请重新读取后再试。", "error");
    return false;
  }
  if (!beginProjectWrite(draft.id)) return false;
  const submitted = { ...draft.values };
  let refresh = false;
  try {
    const detail = await saveProjectMetaEx(
      projectMetaInput(draft.id, submitted, draft.base.revision, draft.base.values, Boolean(card.pinned)),
    );
    replaceProject(detail.project);
    if (state.detailID === draft.id && projectDraft) {
      projectDraft = acceptOwnSave(projectDraft, detail.project, submitted);
      acceptProjectDetail(detail);
    }
    toast("已保存项目整理", "success");
    return true;
  } catch (error) {
    refresh = messageOf(error).includes("保存冲突");
    toast(messageOf(error), "error");
    return false;
  } finally {
    finishProjectWrite(draft.id, refresh);
  }
}

async function saveMeta(form: HTMLFormElement): Promise<void> {
  if (Number(form.dataset.id) === projectDraft?.id) await persistProjectDraft();
}

function resolveProjectConflict(keepEdits: boolean): void {
  if (!projectDraft?.newer || writingProject !== null) return;
  projectDraft = rebaseDraft(projectDraft, projectDraft.newer, keepEdits);
  render();
  document.querySelector<HTMLElement>(keepEdits ? "#meta-form button[type=submit]" : "#meta-form [name=stage]")?.focus();
}

function replaceProject(card: ProjectCardEx): void {
  if (!state.snapshot) return;
  const index = state.snapshot.projects.findIndex((p) => p.id === card.id);
  if (index >= 0) state.snapshot.projects[index] = card;
}

async function quietlyRefreshSnapshot(): Promise<void> {
  try {
    state.snapshot = await getSnapshotEx();
    updateChrome();
  } catch {
    // Non-critical background refresh.
  }
}

/* ------------------------------------------------------------------ */
/* Settings & Workspace Transfer                                       */
/* ------------------------------------------------------------------ */

function preferredScrollBehavior(): ScrollBehavior {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth";
}

function scrollToUpdate(): void {
  document.querySelector("#set-update")?.scrollIntoView({ behavior: preferredScrollBehavior(), block: "start" });
}

async function gotoUpdate(): Promise<void> {
  if (state.page === "settings" && !state.detailID) {
    scrollToUpdate();
    return;
  }
  pendingScrollToUpdate = true;
  await navigateTo("#/settings");
  if (location.hash !== "#/settings") pendingScrollToUpdate = false;
}

function renderUpdateCardInPlace(): void {
  if (state.page !== "settings" || state.detailID) return;
  const card = pageEl.querySelector("#set-update");
  if (!card) return;
  const active = document.activeElement;
  const control = active instanceof HTMLElement && card.contains(active) ? active : null;
  const name = control instanceof HTMLInputElement ? control.name : "";
  const action = control?.dataset.action;
  const link = control instanceof HTMLAnchorElement;
  const notes = card.querySelector(".update-notes");
  const notesScroll = notes?.scrollTop;
  card.outerHTML = renderUpdateCard();
  const updated = pageEl.querySelector("#set-update");
  const updatedNotes = updated?.querySelector(".update-notes");
  if (updatedNotes && notesScroll !== undefined) updatedNotes.scrollTop = notesScroll;
  if (savingUpdatePreferences) {
    updated?.querySelectorAll<HTMLInputElement>('input[type="checkbox"]').forEach((input) => { input.disabled = true; });
  }
  const focus = name ? `input[name="${CSS.escape(name)}"]`
    : action ? `[data-action="${CSS.escape(action)}"]`
    : link ? "a[data-external]"
    : control && control === notes ? ".update-notes" : "";
  if (focus) updated?.querySelector<HTMLElement>(focus)?.focus({ preventScroll: true });
}

function applyUpdateState(update: UpdateState): void {
  state.update = update;
  if (state.snapshot) {
    state.snapshot.settings.autoCheckUpdates = update.autoCheck;
    state.snapshot.settings.updateIncludePrerelease = update.includePrerelease;
  }
  updateChrome();
  renderUpdateCardInPlace();
}

async function saveUpdatePreferences(): Promise<void> {
  if (savingUpdatePreferences || readOnlyReason()) return;
  const card = pageEl.querySelector("#set-update");
  const autoCheck = card?.querySelector<HTMLInputElement>('input[name="autoCheckUpdates"]');
  const prerelease = card?.querySelector<HTMLInputElement>('input[name="updateIncludePrerelease"]');
  if (!autoCheck || !prerelease) return;
  savingUpdatePreferences = true;
  autoCheck.disabled = prerelease.disabled = true;
  const previous = state.update;
  try {
    const update = await setUpdatePreferencesSafe(autoCheck.checked, prerelease.checked);
    if (state.update === previous) applyUpdateState(update);
  } catch (error) {
    toast(messageOf(error), "error");
  } finally {
    savingUpdatePreferences = false;
    renderUpdateCardInPlace();
  }
}

async function runUpdateAction(action: "check-update" | "download-update" | "install-and-relaunch"): Promise<void> {
  if (updateActionInFlight || restartingForUpdate) return;
  updateActionInFlight = true;
  const previous = state.update;
  try {
    const update = await (action === "check-update" ? checkForUpdateSafe() : downloadAndInstallUpdateSafe());
    if (state.update === previous || state.update?.status === "checking" || state.update?.status === "downloading") {
      applyUpdateState(update);
    }
    switch (update.status) {
      case "idle":
        if (update.lastCheckedAt) toast(`已是最新版本 v${update.currentVersion}`, "success");
        break;
      case "available":
        toast(`发现新版本 v${update.availableVersion}`, "success");
        break;
      case "ready":
        if (action === "install-and-relaunch") {
          await restartForUpdate(false);
        } else {
          toast("更新已就绪，重启 VibeDeck 后生效。", "success");
        }
        break;
    }
  } catch (error) {
    toast(messageOf(error), "error");
  } finally {
    updateActionInFlight = false;
  }
}

async function restartForUpdate(confirmDraft: boolean): Promise<void> {
  if (restartingForUpdate || handlingExitRequest) return;
  restartingForUpdate = true;
  try {
    if (!confirmDraft && (projectHasDraft() || writingProject !== null)) {
      toast("更新已就绪。请先保存项目编辑，再重启应用。", "default");
      return;
    }
    if (!(await permitProjectLeave(true))) return;
    exitApproved = true;
    updateProjectWriteControls();
    toast("更新已就绪，正在重启 VibeDeck…", "success");
    await relaunchForUpdateSafe();
  } catch (error) {
    exitApproved = false;
    updateProjectWriteControls();
    toast(messageOf(error), "error");
  } finally {
    restartingForUpdate = exitApproved;
  }
}

function focusLegacyConfirm(): void {
  requestAnimationFrame(() => {
    const input = document.querySelector<HTMLInputElement>('#settings-form input[name="confirmLegacyOwner"]');
    if (!input) return;
    const box = input.closest<HTMLElement>("#legacy-confirm-box") ?? input.closest<HTMLElement>(".check-field") ?? input;
    box.scrollIntoView({ behavior: preferredScrollBehavior(), block: "center" });
    input.focus({ preventScroll: true });
    box.classList.remove("is-highlighted");
    void box.offsetWidth;
    box.classList.add("is-highlighted");
    window.setTimeout(() => box.classList.remove("is-highlighted"), 1800);
  });
}

async function gotoLegacyConfirm(): Promise<void> {
  if (state.page === "settings" && !state.detailID) {
    focusLegacyConfirm();
    return;
  }
  pendingFocusLegacyConfirm = true;
  await navigateTo("#/settings");
  if (location.hash !== "#/settings") {
    pendingFocusLegacyConfirm = false;
  }
}

async function testConnection(): Promise<void> {
  const form = document.querySelector<HTMLFormElement>("#settings-form");
  const result = document.querySelector<HTMLElement>("#connection-result");
  if (!form || !result) return;
  const data = new FormData(form);
  const username = String(data.get("username") ?? "").trim();
  const token = String(data.get("token") ?? "").trim();
  const allowExternalEl = form.querySelector<HTMLInputElement>('input[name="allowExternalToken"]');
  const confirmLegacyEl = form.querySelector<HTMLInputElement>('input[name="confirmLegacyOwner"]');
  const options: TestConnectionOptions = {
    ...(allowExternalEl ? { allowExternalToken: allowExternalEl.checked } : {}),
    ...(confirmLegacyEl ? { confirmLegacyOwner: confirmLegacyEl.checked } : {}),
  };
  const hasOptions = Object.keys(options).length > 0;
  result.innerHTML = `<div class="connection-result is-loading"><span class="spinner"></span> 正在向 GitHub 验证凭据…</div>`;
  try {
    const info = await (hasOptions
      ? Service.testConnectionWithOptions(username, token, options)
      : Service.testConnection(username, token));
    result.innerHTML = connectionResultHTML(info);
  } catch (error) {
    result.innerHTML = `<div class="connection-result is-error">${icon("alert", 16)}<p>${escapeHTML(messageOf(error))}</p></div>`;
  }
}

function connectionResultHTML(info: ConnectionInfo): string {
  const ok = info.login !== "" && info.message === "连接成功";
  if (!ok) {
    return `<div class="connection-result is-error">${icon("alert", 16)}<div><b>连接验证未通过</b><p>${escapeHTML(info.message)}</p></div></div>`;
  }
  const privatePart =
    info.privateRepos > 0
      ? ` · ${info.privateRepos}${info.privateReposKnown === false ? "+" : ""} 个私有仓库`
      : info.hasPrivateAccess && !info.privateReposKnown
        ? " · 已获私有仓库权限"
        : info.privateReposKnown
          ? " · 0 个私有仓库"
          : "";
  const sourcePart = info.hasToken && info.tokenSource ? ` · ${escapeHTML(info.tokenSource)}` : "";
  return `<div class="connection-result is-ok">
    ${avatarHTML({ login: info.login, name: info.name, bio: info.bio, avatarURL: info.avatarURL, publicRepos: info.publicRepos, privateRepos: info.privateRepos }, 34)}
    <div><b>${escapeHTML(info.login)}</b><p>${escapeHTML(info.message)} · ${info.publicRepos} 个公开仓库${privatePart}${sourcePart}</p>${info.tokenWarning ? `<p>${escapeHTML(info.tokenWarning)}</p>` : ""}</div>
    <span class="connection-check">${icon("check", 14)}</span>
  </div>`;
}

function updateCloseToTrayControl(): void {
  const control = document.querySelector<HTMLInputElement>("#close-to-tray");
  if (!control) return;
  control.checked = closeToTray.pending ?? closeToTray.saved ?? Boolean(state.snapshot?.settings.closeToTray);
  control.disabled = Boolean(readOnlyReason());
  if (closeToTray.pending === null) control.removeAttribute("aria-disabled");
  else control.setAttribute("aria-disabled", "true");
}

function updateCloseActionUI(activeAction: CloseAction): void {
  document.querySelectorAll<HTMLButtonElement>('button[data-action="set-close-action"]').forEach((btn) => {
    const active = btn.dataset.closeAction === activeAction;
    btn.classList.toggle("active", active);
    btn.setAttribute("aria-pressed", String(active));
    btn.disabled = closeToTray.pending !== null || Boolean(readOnlyReason());
  });
}

async function saveCloseToTray(enabled: boolean): Promise<void> {
  if (closeToTray.pending !== null || readOnlyReason()) {
    updateCloseToTrayControl();
    return;
  }
  closeToTray.pending = enabled;
  updateCloseToTrayControl();
  updateCloseActionUI(enabled ? "tray" : "exit");
  try {
    await Service.setCloseToTray(enabled);
    closeToTray.saved = enabled;
    if (state.snapshot) {
      state.snapshot.settings.closeToTray = enabled;
      (state.snapshot.settings as { closeAction?: CloseAction }).closeAction = enabled ? "tray" : "exit";
    }
    toast(enabled ? "关闭窗口时将收进系统托盘" : "关闭窗口时将退出 VibeDeck", "success");
  } catch (error) {
    toast(messageOf(error), "error");
    void quietlyRefreshSnapshot();
  } finally {
    closeToTray.pending = null;
    updateCloseToTrayControl();
    const settled =
      ((state.snapshot?.settings as { closeAction?: CloseAction } | undefined)?.closeAction) ??
      (closeToTray.saved ? "tray" : "exit");
    updateCloseActionUI(settled);
  }
}

async function saveCloseAction(action: CloseAction): Promise<void> {
  if (closeToTray.pending !== null || readOnlyReason()) return;
  closeToTray.pending = action === "tray";
  updateCloseToTrayControl();
  updateCloseActionUI(action);
  try {
    const view = await setCloseActionSafe(action);
    const savedAction = (view.closeAction as CloseAction | undefined) || action;
    closeToTray.saved = savedAction === "tray";
    if (state.snapshot) state.snapshot.settings = view;
    const msg =
      savedAction === "tray"
        ? "关闭窗口时将自动收进系统托盘"
        : savedAction === "ask"
          ? "关闭窗口时将弹出选项由你决定"
          : "关闭窗口时将直接退出 VibeDeck";
    toast(msg, "success");
  } catch (error) {
    toast(messageOf(error), "error");
    void quietlyRefreshSnapshot();
  } finally {
    closeToTray.pending = null;
    updateCloseToTrayControl();
    const settled =
      ((state.snapshot?.settings as { closeAction?: CloseAction } | undefined)?.closeAction) ??
      (closeToTray.saved ? "tray" : "exit");
    updateCloseActionUI(settled);
  }
}

async function saveLocalToolsPreference(): Promise<void> {
  if (readOnlyReason()) return;
  const editorEl = document.querySelector<HTMLSelectElement>("#preferred-editor");
  const terminalEl = document.querySelector<HTMLSelectElement>("#preferred-terminal");
  if (!editorEl || !terminalEl) return;
  editorEl.disabled = true;
  terminalEl.disabled = true;
  try {
    const view = await setLocalToolsSafe(editorEl.value, terminalEl.value);
    if (state.snapshot) state.snapshot.settings = view;
    editorEl.value = view.preferredEditor || "auto";
    terminalEl.value = view.preferredTerminal || "auto";
    toast("本地打开工具偏好已保存（仅保存在本机）", "success");
  } catch (error) {
    toast(messageOf(error), "error");
    if (state.snapshot) {
      editorEl.value = state.snapshot.settings.preferredEditor || "auto";
      terminalEl.value = state.snapshot.settings.preferredTerminal || "auto";
    }
  } finally {
    const ro = Boolean(readOnlyReason());
    editorEl.disabled = ro;
    terminalEl.disabled = ro;
  }
}

async function saveSettings(form: HTMLFormElement): Promise<void> {
  const data = new FormData(form);
  const input: SettingsInputEx = {
    username: String(data.get("username") ?? "").trim(),
    includeForks: data.get("includeForks") === "on",
    syncOnStart: data.get("syncOnStart") === "on",
    includeOrgRepos: data.get("includeOrgRepos") === "on",
    syncIntervalMinutes: Number(data.get("syncIntervalMinutes") ?? 0),
    token: String(data.get("token") ?? "").trim(),
    clearToken: false,
  };
  const externalConsent = form.querySelector<HTMLInputElement>("input[name=allowExternalToken]");
  if (externalConsent) input.allowExternalToken = externalConsent.checked;
  if (data.get("confirmLegacyOwner") === "on") input.confirmLegacyOwner = true;
  const button = form.querySelector<HTMLButtonElement>("button[type=submit]");
  if (button) {
    button.disabled = true;
    button.textContent = input.token ? "验证并保存…" : "保存中…";
  }
  try {
    await Service.saveSettings(input);
    state.snapshot = await getSnapshotEx();
    toast("设置已保存", "success");
    render();
  } catch (error) {
    toast(messageOf(error), "error");
    void quietlyRefreshSnapshot();
    if (button) {
      button.disabled = false;
      button.textContent = "保存设置";
    }
  }
}

async function clearToken(): Promise<void> {
  if (!window.confirm("在此工作区停用 GitHub Token？之后将仅同步已绑定账号的公开仓库。")) return;
  const snapshot = state.snapshot;
  if (!snapshot) return;
  try {
    await Service.saveSettings({
      username: snapshot.settings.username,
      includeForks: snapshot.settings.includeForks,
      syncOnStart: snapshot.settings.syncOnStart,
      // Omit the optional scope and schedule fields to retain their saved values.
      token: "",
      clearToken: true,
    });
    state.snapshot = await getSnapshotEx();
    render();
    toast("此工作区已停用 Token", "success");
  } catch (error) {
    toast(messageOf(error), "error");
  }
}

async function resolveHistoricalExample(id: number, keep: boolean, action: HTMLElement): Promise<void> {
  if (readOnlyReason() || !(action instanceof HTMLButtonElement)) return;
  if (!keep && !window.confirm("确认这是历史示例？完整同步后，它会移入示例归档，原有备注和资料仍可导出。")) return;
  action.disabled = true;
  try {
    await Service.resolveHistoricalExample(id, keep);
    state.snapshot = await getSnapshotEx();
    render();
    toast(keep ? "已保留为项目" : "已确认为历史示例", "success");
  } catch (error) {
    toast(messageOf(error), "error");
  } finally {
    action.disabled = Boolean(readOnlyReason());
  }
}

async function exportData(): Promise<void> {
  try {
    const path = await Service.exportData();
    if (path) toast(`已导出工作区到 ${path}`, "success");
  } catch (error) {
    toast(messageOf(error), "error");
  }
}

async function importWorkspace(): Promise<void> {
  if (!state.snapshot?.canImport || isSyncing() || readOnlyReason() || importingWorkspace) return;
  importingWorkspace = true;
  try {
    const preview = await Service.previewImport();
    if (!preview.id) return;
    const replace = window.confirm(
      `从「${preview.fileName}」导入 ${preview.projectCount} 个项目？\n\n这会替换当前工作区（不会合并）。VibeDeck 会先备份当前数据，且不会覆盖系统凭据。`,
    );
    await Service.confirmImport(preview.id, replace);
    if (replace) {
      await reloadEverything();
      toast("工作区已替换，原数据已自动备份。", "success");
    }
  } catch (error) {
    toast(messageOf(error), "error");
  } finally {
    importingWorkspace = false;
  }
}

async function copyPath(): Promise<void> {
  const path = state.snapshot?.dataPath;
  if (!path) return;
  await copyTextToClipboard(path, "数据目录路径已复制");
}

async function copyTextToClipboard(text: string, successMessage: string): Promise<void> {
  if (!text) return;
  try {
    await navigator.clipboard.writeText(text);
    toast(successMessage, "success");
  } catch {
    toast(text);
  }
}

void boot();
