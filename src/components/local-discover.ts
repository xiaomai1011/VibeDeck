import type { LocalMatchReport, ProjectDetailEx } from "../bridge";
import { escapeHTML } from "../format";
import { icon } from "../icons";

export interface LocalDiscoverCallbacks {
  bindCandidate: (projectId: number, candidatePath: string) => Promise<ProjectDetailEx>;
  pickManual: (projectId: number) => Promise<ProjectDetailEx>;
  scanCustomRoot: () => Promise<LocalMatchReport>;
  onResolved: () => Promise<void>;
  onError: (msg: string) => void;
  onSuccess: (msg: string) => void;
}

interface DiscoverModalState {
  scanning: boolean;
  scanLabel: string;
  report: LocalMatchReport | null;
  boundByUser: Map<number, string>; // projectId -> bound path confirmed inside this dialog
  busyProjectId: number | null;
  error: string;
}

let activeRoot: HTMLElement | null = null;
let activeCb: LocalDiscoverCallbacks | null = null;
let modal: DiscoverModalState | null = null;
let returnFocus: HTMLElement | null = null;

export function isLocalDiscoverOpen(): boolean {
  return modal !== null;
}

export function openLocalDiscoverLoading(root: HTMLElement, cb: LocalDiscoverCallbacks, scanLabel = "正在自动检索本机常见代码目录…"): void {
  if (!modal) {
    returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  }
  activeRoot = root;
  activeCb = cb;
  modal = {
    scanning: true,
    scanLabel,
    report: null,
    boundByUser: new Map(),
    busyProjectId: null,
    error: "",
  };
  renderDiscoverModal();
}

export function showLocalDiscoverReport(root: HTMLElement, cb: LocalDiscoverCallbacks, report: LocalMatchReport): void {
  if (!modal) {
    returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  }
  activeRoot = root;
  activeCb = cb;
  const prevBound = modal?.boundByUser ?? new Map<number, string>();
  modal = {
    scanning: false,
    scanLabel: "",
    report,
    boundByUser: prevBound,
    busyProjectId: null,
    error: "",
  };
  renderDiscoverModal();
}

export function closeLocalDiscoverModal(): void {
  if (!modal) return;
  modal = null;
  if (activeRoot) activeRoot.innerHTML = "";
  activeRoot = null;
  activeCb = null;
  const target = returnFocus?.isConnected ? returnFocus : document.querySelector<HTMLElement>("#main");
  returnFocus = null;
  target?.focus();
}

export function handleLocalDiscoverKeydown(event: KeyboardEvent): boolean {
  if (!modal) return false;
  if (event.key === "Escape") {
    event.preventDefault();
    if (!modal.scanning) closeLocalDiscoverModal();
    return true;
  }
  return false;
}

export function handleLocalDiscoverClick(target: HTMLElement): boolean {
  if (!modal || !activeRoot || !activeCb) return false;
  if (target.closest("[data-ld-backdrop]") && target.hasAttribute("data-ld-backdrop")) {
    if (!modal.scanning) closeLocalDiscoverModal();
    return true;
  }
  const btn = target.closest<HTMLElement>("[data-ld-action]");
  if (!btn) return Boolean(target.closest(".ld-dialog"));

  const action = btn.dataset.ldAction;
  if (action === "close") {
    if (!modal.scanning) closeLocalDiscoverModal();
    return true;
  }
  if (action === "bind-candidate") {
    const projectId = Number(btn.dataset.projectId ?? "0");
    const candidatePath = btn.dataset.path ?? "";
    if (projectId > 0 && candidatePath) {
      void runBindCandidate(projectId, candidatePath);
    }
    return true;
  }
  if (action === "pick-manual") {
    const projectId = Number(btn.dataset.projectId ?? "0");
    if (projectId > 0) {
      void runPickManual(projectId);
    }
    return true;
  }
  if (action === "scan-custom-root") {
    void runScanCustomRoot();
    return true;
  }
  return true;
}

async function runBindCandidate(projectId: number, candidatePath: string): Promise<void> {
  if (!modal || !activeCb || modal.busyProjectId !== null) return;
  modal.busyProjectId = projectId;
  modal.error = "";
  renderDiscoverModal();
  try {
    const detail = await activeCb.bindCandidate(projectId, candidatePath);
    if (modal && detail.project.localPath) {
      modal.boundByUser.set(projectId, detail.project.localPath);
      activeCb.onSuccess(`已绑定 ${detail.project.name} → ${detail.project.localPath}`);
      await activeCb.onResolved();
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    if (modal) modal.error = msg;
    activeCb.onError(msg);
  } finally {
    if (modal) {
      modal.busyProjectId = null;
      renderDiscoverModal();
    }
  }
}

async function runPickManual(projectId: number): Promise<void> {
  if (!modal || !activeCb || modal.busyProjectId !== null) return;
  modal.busyProjectId = projectId;
  modal.error = "";
  renderDiscoverModal();
  try {
    const detail = await activeCb.pickManual(projectId);
    if (modal && detail.project.localPath) {
      modal.boundByUser.set(projectId, detail.project.localPath);
      activeCb.onSuccess(`已绑定 ${detail.project.name} → ${detail.project.localPath}`);
      await activeCb.onResolved();
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    if (modal) modal.error = msg;
    activeCb.onError(msg);
  } finally {
    if (modal) {
      modal.busyProjectId = null;
      renderDiscoverModal();
    }
  }
}

async function runScanCustomRoot(): Promise<void> {
  if (!modal || !activeCb || modal.scanning || modal.busyProjectId !== null) return;
  modal.error = "";
  modal.scanning = true;
  modal.scanLabel = "请在系统目录选择框中指定代码根目录…";
  renderDiscoverModal();
  try {
    const nextReport = await activeCb.scanCustomRoot();
    if (!modal) return;
    if (nextReport.rootPath) {
      modal.report = nextReport;
      if (nextReport.matched > 0) {
        activeCb.onSuccess(`已在选定目录自动绑定 ${nextReport.matched} 个仓库。`);
        await activeCb.onResolved();
      }
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    if (modal) modal.error = msg;
    activeCb.onError(msg);
  } finally {
    if (modal) {
      modal.scanning = false;
      modal.scanLabel = "";
      renderDiscoverModal();
    }
  }
}

function renderDiscoverModal(): void {
  if (!activeRoot || !modal) return;
  const st = modal;

  if (st.scanning) {
    activeRoot.innerHTML = `<div class="ob-backdrop" data-ld-backdrop role="dialog" aria-modal="true" aria-labelledby="ld-title">
      <div class="ld-dialog">
        <header class="ld-head">
          <div class="ld-head-title">
            ${icon("folder", 16)}
            <h2 id="ld-title">自动检索本地仓库</h2>
          </div>
        </header>
        <div class="ld-body ld-loading">
          <span class="spinner"></span>
          <div>
            <strong>${escapeHTML(st.scanLabel)}</strong>
            <p class="field-note">只读检查本机常见代码目录的 Git <code>origin</code>，确定匹配的将自动绑定，不确定的会列出来交由你选择。</p>
          </div>
        </div>
      </div>
    </div>`;
    return;
  }

  const report = st.report;
  if (!report) {
    closeLocalDiscoverModal();
    return;
  }

  const autoMatched = report.matches ?? [];
  const uncertain = report.uncertain ?? [];
  const unmatched = report.unmatched ?? [];
  const remainingUncertain = uncertain.filter((u) => !st.boundByUser.has(u.projectId));
  const remainingUnmatched = unmatched.filter((u) => !st.boundByUser.has(u.projectId));
  const totalBoundThisRound = autoMatched.length + st.boundByUser.size;

  const summaryHTML = `<div class="ld-summary">
    <span class="ld-stat is-ok">${icon("check", 13)} 已绑定 ${totalBoundThisRound}</span>
    ${remainingUncertain.length > 0 ? `<span class="ld-stat is-warn">${icon("alert", 13)} 待确认 ${remainingUncertain.length}</span>` : ""}
    ${remainingUnmatched.length > 0 ? `<span class="ld-stat is-muted">${icon("folder", 13)} 未发现 ${remainingUnmatched.length}</span>` : ""}
    <span class="ld-scan-meta">扫描 ${report.scanned} 个目录</span>
  </div>`;

  const autoMatchedHTML =
    autoMatched.length > 0
      ? `<section class="ld-section">
          <h3 class="ld-section-title">已高置信自动绑定（${autoMatched.length}）</h3>
          <ul class="ld-bound-list">
            ${autoMatched
              .map(
                (item) => `<li>
                  <span class="ld-bound-name">${icon("check", 13)} ${escapeHTML(item.fullName)}</span>
                  <code class="ld-path" title="${escapeHTML(item.path)}">${escapeHTML(item.path)}</code>
                </li>`,
              )
              .join("")}
          </ul>
        </section>`
      : "";

  const uncertainHTML =
    uncertain.length > 0
      ? `<section class="ld-section">
          <h3 class="ld-section-title">不确定的候选目录 — 请由你确认（${remainingUncertain.length} 待处理）</h3>
          <div class="ld-uncertain-list">
            ${uncertain
              .map((item) => {
                const confirmedPath = st.boundByUser.get(item.projectId);
                const busy = st.busyProjectId === item.projectId;
                if (confirmedPath) {
                  return `<div class="ld-card is-done">
                    <div class="ld-card-head">
                      <strong>${escapeHTML(item.name)}</strong>
                      <span class="ld-badge is-ok">${icon("check", 12)} 已绑定</span>
                    </div>
                    <code class="ld-path">${escapeHTML(confirmedPath)}</code>
                  </div>`;
                }
                return `<div class="ld-card">
                  <div class="ld-card-head">
                    <div>
                      <strong>${escapeHTML(item.name)}</strong>
                      <span class="ld-fullname">${escapeHTML(item.fullName)}</span>
                    </div>
                    <button class="btn btn-ghost btn-small" type="button" data-ld-action="pick-manual" data-project-id="${item.projectId}" ${busy || st.busyProjectId !== null ? "disabled" : ""}>手动选其他…</button>
                  </div>
                  <p class="ld-reason">${escapeHTML(item.reason)}</p>
                  <div class="ld-candidates">
                    ${item.candidates
                      .map(
                        (c) => `<div class="ld-candidate-row">
                          <div class="ld-candidate-info">
                            <code class="ld-path" title="${escapeHTML(c.path)}">${escapeHTML(c.path)}</code>
                            <span class="ld-cand-meta">${escapeHTML(c.reason)}</span>
                          </div>
                          <button class="btn btn-primary btn-small" type="button" data-ld-action="bind-candidate" data-project-id="${item.projectId}" data-path="${escapeHTML(c.path)}" ${busy || st.busyProjectId !== null ? "disabled" : ""}>${busy ? "绑定中…" : "绑定此目录"}</button>
                        </div>`,
                      )
                      .join("")}
                  </div>
                </div>`;
              })
              .join("")}
          </div>
        </section>`
      : "";

  const unmatchedHTML =
    unmatched.length > 0
      ? `<section class="ld-section">
          <h3 class="ld-section-title">尚未在本机常见目录找到（${remainingUnmatched.length}）</h3>
          <div class="ld-unmatched-list">
            ${unmatched
              .map((item) => {
                const confirmedPath = st.boundByUser.get(item.projectId);
                const busy = st.busyProjectId === item.projectId;
                if (confirmedPath) {
                  return `<div class="ld-unmatched-row is-done">
                    <div>
                      <strong>${escapeHTML(item.name)}</strong>
                      <code class="ld-path">${escapeHTML(confirmedPath)}</code>
                    </div>
                    <span class="ld-badge is-ok">${icon("check", 12)} 已绑定</span>
                  </div>`;
                }
                return `<div class="ld-unmatched-row">
                  <div>
                    <strong>${escapeHTML(item.name)}</strong>
                    <span class="ld-fullname">${escapeHTML(item.fullName)}</span>
                  </div>
                  <button class="btn btn-ghost btn-small" type="button" data-ld-action="pick-manual" data-project-id="${item.projectId}" ${busy || st.busyProjectId !== null ? "disabled" : ""}>${icon("folder", 13)} 手动选择目录</button>
                </div>`;
              })
              .join("")}
          </div>
        </section>`
      : "";

  activeRoot.innerHTML = `<div class="ob-backdrop" data-ld-backdrop role="dialog" aria-modal="true" aria-labelledby="ld-title">
    <div class="ld-dialog">
      <header class="ld-head">
        <div class="ld-head-title">
          ${icon("folder", 16)}
          <h2 id="ld-title">本地仓库自动检索结果</h2>
        </div>
        <button class="icon-btn" type="button" data-ld-action="close" aria-label="关闭">${icon("close", 15)}</button>
      </header>
      <div class="ld-body">
        ${summaryHTML}
        ${st.error ? `<div class="inline-warning" role="status">${icon("alert", 15)}<p>${escapeHTML(st.error)}</p></div>` : ""}
        ${uncertainHTML}
        ${autoMatchedHTML}
        ${unmatchedHTML}
      </div>
      <footer class="ld-foot">
        <button class="btn btn-ghost btn-small" type="button" data-ld-action="scan-custom-root" ${st.busyProjectId !== null ? "disabled" : ""}>${icon("folder", 14)} 指定其他根目录扫描…</button>
        <button class="btn btn-primary btn-small" type="button" data-ld-action="close">完成</button>
      </footer>
    </div>
  </div>`;
}
