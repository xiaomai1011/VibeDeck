import type { ProjectCardEx, SnapshotEx } from "../bridge";
import { escapeHTML } from "../format";
import { icon } from "../icons";

/**
 * One project record the confirmation dialog may remove. Only workspace
 * metadata is described here; the GitHub repository and local files are never
 * part of the removal.
 */
export interface RemoveTarget {
  id: number;
  name: string;
  fullName: string;
  notes: string;
  nextStep: string;
  tags: string[];
  blockerNote: string;
  localPath: string;
}

export interface RemoveProjectCallbacks {
  removeProject: (id: number) => Promise<SnapshotEx>;
  removeMissingProjects: () => Promise<SnapshotEx>;
  onSuccess: (snapshot: SnapshotEx, removed: RemoveTarget[], message: string) => void;
  onError: (message: string) => void;
}

type RemoveMode = "single" | "missing";

interface RemoveModalState {
  mode: RemoveMode;
  targets: RemoveTarget[];
  busy: boolean;
  error: string;
}

let activeRoot: HTMLElement | null = null;
let activeCb: RemoveProjectCallbacks | null = null;
let modal: RemoveModalState | null = null;
let returnFocus: HTMLElement | null = null;

export function targetFromCard(project: ProjectCardEx): RemoveTarget {
  return {
    id: project.id,
    name: project.name,
    fullName: project.fullName,
    notes: project.notes ?? "",
    nextStep: project.nextStep ?? "",
    tags: project.tags ?? [],
    blockerNote: project.blockerNote ?? "",
    localPath: project.localPath ?? "",
  };
}

export function isRemoveModalOpen(): boolean {
  return modal !== null;
}

export function openRemoveProjectModal(
  root: HTMLElement,
  cb: RemoveProjectCallbacks,
  project: ProjectCardEx,
): void {
  if (!modal) returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  activeRoot = root;
  activeCb = cb;
  modal = { mode: "single", targets: [targetFromCard(project)], busy: false, error: "" };
  renderRemoveModal();
}

export function openRemoveMissingModal(
  root: HTMLElement,
  cb: RemoveProjectCallbacks,
  projects: ProjectCardEx[],
): void {
  const targets = projects.filter((p) => p.remoteMissing).map(targetFromCard);
  if (targets.length === 0) return;
  if (!modal) returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  activeRoot = root;
  activeCb = cb;
  modal = { mode: "missing", targets, busy: false, error: "" };
  renderRemoveModal();
}

export function closeRemoveModal(): void {
  if (!modal) return;
  modal = null;
  if (activeRoot) activeRoot.innerHTML = "";
  activeRoot = null;
  activeCb = null;
  const target = returnFocus?.isConnected ? returnFocus : document.querySelector<HTMLElement>("#main");
  returnFocus = null;
  target?.focus();
}

export function handleRemoveKeydown(event: KeyboardEvent): boolean {
  if (!modal) return false;
  if (event.key === "Escape") {
    event.preventDefault();
    if (!modal.busy) closeRemoveModal();
    return true;
  }
  if (event.key === "Tab") {
    const dialog = activeRoot?.querySelector<HTMLElement>(".rm-dialog");
    const focusable = dialog
      ? Array.from(
          dialog.querySelectorAll<HTMLElement>(
            'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
          ),
        )
      : [];
    if (focusable.length > 0) {
      event.preventDefault();
      const current = focusable.indexOf(document.activeElement as HTMLElement);
      const next =
        current < 0 ? 0 : (current + (event.shiftKey ? -1 : 1) + focusable.length) % focusable.length;
      focusable[next]?.focus();
    }
    return true;
  }
  return false;
}

export function handleRemoveClick(target: HTMLElement): boolean {
  if (!modal || !activeRoot || !activeCb) return false;
  if (target.hasAttribute("data-rm-backdrop")) {
    if (!modal.busy) closeRemoveModal();
    return true;
  }
  const btn = target.closest<HTMLElement>("[data-rm-action]");
  if (!btn) return Boolean(target.closest(".rm-dialog"));
  const action = btn.dataset.rmAction;
  if (action === "cancel") {
    if (!modal.busy) closeRemoveModal();
    return true;
  }
  if (action === "confirm") {
    void confirmRemoval();
    return true;
  }
  return true;
}

async function confirmRemoval(): Promise<void> {
  if (!modal || !activeCb || modal.busy || modal.targets.length === 0) return;
  const cb = activeCb;
  const mode = modal.mode;
  const targets = modal.targets;
  modal.busy = true;
  modal.error = "";
  renderRemoveModal();
  try {
    const snapshot = mode === "missing" ? await cb.removeMissingProjects() : await cb.removeProject(targets[0].id);
    // Close before handing control back so the app can route safely.
    modal = null;
    if (activeRoot) activeRoot.innerHTML = "";
    activeRoot = null;
    activeCb = null;
    const focusTarget = returnFocus?.isConnected ? returnFocus : document.querySelector<HTMLElement>("#main");
    returnFocus = null;
    focusTarget?.focus();
    const message =
      mode === "missing"
        ? `已从工作区移除 ${targets.length} 个远端缺失项目；GitHub 仓库与本地文件均未改动。`
        : `已从工作区移除「${targets[0].name}」的记录；GitHub 仓库与本地文件均未改动。`;
    cb.onSuccess(snapshot, targets, message);
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    if (modal) {
      modal.busy = false;
      modal.error = message;
      renderRemoveModal();
    }
    cb.onError(message);
  }
}

function discardedMetadata(target: RemoveTarget): string[] {
  const items: string[] = [];
  if (target.notes.trim()) items.push(`备注（${Array.from(target.notes.trim()).length} 字）`);
  if (target.nextStep.trim()) items.push("下一步计划");
  if (target.tags.length > 0) items.push(`标签 ${target.tags.map((tag) => `#${tag}`).join(" ")}`);
  if (target.blockerNote.trim()) items.push("阻塞原因");
  if (target.localPath.trim()) items.push(`本地目录绑定（磁盘上的 ${target.localPath} 仍会保留）`);
  return items;
}

function renderTarget(target: RemoveTarget): string {
  const discarded = discardedMetadata(target);
  return `<li class="rm-target">
    <div class="rm-target-head">
      <strong>${escapeHTML(target.name)}</strong>
      <code class="rm-fullname">${escapeHTML(target.fullName)}</code>
    </div>
    ${
      discarded.length > 0
        ? `<p class="rm-discard-label">将丢弃的本地 VibeDeck 元数据：</p>
           <ul class="rm-discard-list">${discarded
             .map((item) => `<li>${escapeHTML(item)}</li>`)
             .join("")}</ul>`
        : `<p class="rm-discard-label is-quiet">该项目没有手动编辑的本地元数据。</p>`
    }
  </li>`;
}

function renderRemoveModal(): void {
  if (!activeRoot || !modal) return;
  const st = modal;
  const batch = st.mode === "missing";
  const title = batch ? `批量移除 ${st.targets.length} 个远端缺失项目` : "从工作区移除项目";
  const confirmLabel = st.busy ? "正在移除…" : batch ? "确认批量移除" : "确认移除";

  activeRoot.innerHTML = `<div class="ob-backdrop" data-rm-backdrop role="dialog" aria-modal="true" aria-labelledby="rm-title" aria-describedby="rm-desc">
    <div class="rm-dialog" tabindex="-1">
      <header class="rm-head">
        <div class="rm-head-title">
          ${icon("trash", 16)}
          <h2 id="rm-title">${escapeHTML(title)}</h2>
        </div>
        <button class="icon-btn" type="button" data-rm-action="cancel" aria-label="取消" ${st.busy ? "disabled" : ""}>${icon("close", 15)}</button>
      </header>
      <div class="rm-body">
        <p class="rm-warning" id="rm-desc">${icon("alert", 15)}<span>仅从 VibeDeck 工作区移除记录，不会删除 GitHub 仓库或本机磁盘目录。</span></p>
        <p class="rm-explanation">${
          batch
            ? "这些仓库在最近一次完整 GitHub 列表中已不存在。移除后如需恢复，只能重新同步或导入备份。"
            : "移除后如需恢复，只能重新同步或导入备份。"
        }</p>
        ${st.error ? `<div class="inline-warning" role="status">${icon("alert", 15)}<p>${escapeHTML(st.error)}</p></div>` : ""}
        <ul class="rm-target-list">${st.targets.map(renderTarget).join("")}</ul>
      </div>
      <footer class="rm-foot">
        <button class="btn btn-ghost" type="button" data-rm-action="cancel" ${st.busy ? "disabled" : ""} ${st.busy ? "" : "autofocus"}>取消</button>
        <button class="btn btn-danger" type="button" data-rm-action="confirm" ${st.busy ? "disabled" : ""}>${confirmLabel}</button>
      </footer>
    </div>
  </div>`;

  requestAnimationFrame(() => {
    if (!activeRoot) return;
    const focus = st.busy
      ? activeRoot.querySelector<HTMLElement>(".rm-dialog")
      : activeRoot.querySelector<HTMLElement>('[data-rm-action="cancel"]');
    focus?.focus({ preventScroll: true });
  });
}
