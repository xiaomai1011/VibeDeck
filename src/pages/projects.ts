import type { ProjectCardEx, Stage } from "../bridge";
import { icon } from "../icons";
import {
  deriveMaintenanceStatus,
  escapeHTML,
  languageColor,
  projectPushLabel,
  stageMeta,
  truncate,
} from "../format";
import {
  cadenceStrip,
  celestialRepoGlyph,
  emptyState,
  localGitBadge,
  maintenanceBadge,
  noticeHTML,
  projectScoreCell,
  remoteMissingNoticeHTML,
  stageBadge,
} from "../components/charts";
import {
  filteredProjects,
  hasActiveProjectFilters,
  localStatusFor,
  projectsCountText,
  readOnlyReason,
  sortLabel,
  state,
  type SortKey,
  type Visibility,
} from "../state";
import { loadingPage } from "./states";

export function projectsPage(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return loadingPage();
  const ro = Boolean(readOnlyReason());
  const remoteMissingCount = snapshot.stats.remoteMissing ?? 0;

  return `<div class="page projects-page">
    <header class="desk-head">
      <div class="desk-head-copy">
        <h1>全部项目</h1>
        <p class="desk-sub">按阶段、提交节律与本地 Git 检索仓库。</p>
      </div>
      ${
        snapshot.canManageLocal
          ? `<div class="desk-head-actions">
              <button class="btn btn-ghost btn-small" type="button" data-action="auto-match-local" ${ro ? "disabled" : ""}>${icon("folder", 14)} 匹配本地目录</button>
            </div>`
          : ""
      }
    </header>

    ${noticeHTML(snapshot)}
    ${remoteMissingNoticeHTML(snapshot)}

    <section class="filter-bar" aria-label="筛选与排序">
      <div class="filter-top-row">
        <div class="search-box">
          ${icon("search", 15)}
          <input id="project-search" type="search" placeholder="搜索仓库名、描述、下一步、语言、标签或本地分支…" value="${escapeHTML(state.query)}" autocomplete="off" spellcheck="false"/>
          ${state.query ? `<button class="search-clear" type="button" data-action="clear-search" aria-label="清空搜索">${icon("close", 14)}</button>` : `<kbd>/</kbd>`}
        </div>
        <div class="select-row">
          <label class="select-wrap">
            <span>阶段</span>
            <select id="stage-filter">${stageFilterOptions()}</select>
            ${icon("down", 13)}
          </label>
          <label class="select-wrap">
            <span>排序</span>
            <select id="sort-select">${sortOptions()}</select>
            ${icon("down", 13)}
          </label>
        </div>
      </div>

      <div class="filter-chip-row" role="group" aria-label="快捷范围筛选">
        ${visibilityChip("all", "全部")}
        ${visibilityChip("focus", "聚焦")}
        ${visibilityChip("blocked", "阻塞")}
        ${visibilityChip("local", "已绑本地")}
        ${visibilityChip("dirty", "有改动")}
        ${remoteMissingCount > 0 ? visibilityChip("missing", `远端缺失 ${remoteMissingCount}`) : ""}
        <span class="scope-divider" aria-hidden="true"></span>
        ${visibilityChip("pinned", "置顶")}
        ${visibilityChip("public", "公开")}
        ${visibilityChip("private", "私有")}
        ${visibilityChip("fork", "Fork")}
      </div>

      ${
        snapshot.stats.tags.length > 0
          ? `<div class="tag-filter-row" aria-label="标签筛选">${snapshot.stats.tags
              .map(
                (tag) =>
                  `<button class="tag-chip ${state.tag === tag.name ? "active" : ""}" type="button" data-action="filter-tag" data-tag="${escapeHTML(tag.name)}" aria-pressed="${state.tag === tag.name}">#${escapeHTML(tag.name)}<b>${tag.count}</b></button>`,
              )
              .join("")}</div>`
          : ""
      }
    </section>

    <div class="results-head">
      <span id="project-count">${projectsCountText()}</span>
      <span class="results-meta">
        <button class="results-clear" id="results-clear" type="button" data-action="clear-filters" ${hasActiveProjectFilters() ? "" : "hidden"}>清空筛选</button>
        <span class="results-hint" id="results-hint">按 ${sortLabel()} 排列</span>
      </span>
    </div>

    <div id="project-results">${projectResultsHTML()}</div>
  </div>`;
}

export function renderProjectsListInPlace(): void {
  if (state.page !== "projects" || state.detailID) return;
  const results = document.querySelector<HTMLElement>("#project-results");
  const count = document.querySelector<HTMLElement>("#project-count");
  const hint = document.querySelector<HTMLElement>("#results-hint");
  const clear = document.querySelector<HTMLButtonElement>("#results-clear");
  const stageSelect = document.querySelector<HTMLSelectElement>("#stage-filter");
  const sortSelect = document.querySelector<HTMLSelectElement>("#sort-select");
  if (results) results.innerHTML = projectResultsHTML();
  if (count) count.textContent = projectsCountText();
  if (hint) hint.textContent = `按 ${sortLabel()} 排列`;
  if (clear) clear.hidden = !hasActiveProjectFilters();
  if (stageSelect) stageSelect.value = state.stage;
  if (sortSelect) sortSelect.value = state.sort;
  document.querySelectorAll<HTMLElement>(".filter-chip").forEach((chip) => {
    const active = chip.dataset.visibility === state.visibility;
    chip.classList.toggle("active", active);
    chip.setAttribute("aria-pressed", String(active));
  });
  document.querySelectorAll<HTMLElement>(".tag-chip").forEach((chip) => {
    const active = chip.dataset.tag === state.tag;
    chip.classList.toggle("active", active);
    chip.setAttribute("aria-pressed", String(active));
  });
}

export function updateProjectSearchInPlace(): void {
  const results = document.querySelector<HTMLElement>("#project-results");
  const count = document.querySelector<HTMLElement>("#project-count");
  const clear = document.querySelector<HTMLButtonElement>("#results-clear");
  if (results) results.innerHTML = projectResultsHTML();
  if (count) count.textContent = projectsCountText();
  if (clear) clear.hidden = !hasActiveProjectFilters();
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
  return `<button class="filter-chip ${state.visibility === value ? "active" : ""}" type="button" data-action="set-visibility" data-visibility="${value}" aria-pressed="${state.visibility === value}">${label}</button>`;
}

function stageFilterOptions(): string {
  return (
    `<option value="all" ${state.stage === "all" ? "selected" : ""}>全部阶段</option>` +
    (Object.entries(stageMeta) as Array<[Stage, (typeof stageMeta)[Stage]]>)
      .map(([stage, meta]) => `<option value="${stage}" ${state.stage === stage ? "selected" : ""}>${meta.label}</option>`)
      .join("")
  );
}

function sortOptions(): string {
  const options: Array<[SortKey, string]> = [
    ["pushed", "最近推送"],
    ["maintenance", "维护状态"],
    ["health", "健康度"],
    ["stars", "Star 数"],
    ["name", "名称"],
  ];
  return options
    .map(([value, label]) => `<option value="${value}" ${state.sort === value ? "selected" : ""}>${label}</option>`)
    .join("");
}

export function projectResultsHTML(): string {
  const list = filteredProjects();
  if (list.length === 0) {
    return emptyState(
      "没有符合条件的项目",
      "换一个关键词，或者清空当前筛选条件查看全部仓库。",
      `<button class="btn btn-ghost" type="button" data-action="clear-filters">清空全部筛选</button>`,
    );
  }
  return `<div class="project-list" role="list">${list.map(projectRow).join("")}</div>`;
}

function projectRow(project: ProjectCardEx): string {
  const tags = project.tags.slice(0, 4);
  const local = localStatusFor(project.id);
  const hasLocal = Boolean(project.localPath?.trim());
  const ro = Boolean(readOnlyReason());
  const canRemove = Boolean(state.snapshot?.canManageLocal) && !ro;
  const maint = deriveMaintenanceStatus(project);
  const showMaint = maint === "blocked" || maint === "drifting" || maint === "paused";
  const desc = project.description?.trim() ?? "";

  return `<article class="project-row ${project.archived ? "is-archived" : ""} ${project.blocked ? "is-blocked" : ""} ${project.focus ? "is-focused" : ""} ${project.remoteMissing ? "is-missing" : ""}" role="listitem">
    <div class="row-identity">
      <span class="row-glyph-slot">${celestialRepoGlyph(project, local, { size: 26 })}</span>
      <div class="row-main">
        <div class="row-title-line">
          <button class="project-title-btn" type="button" data-action="open-project" data-id="${project.id}">${escapeHTML(project.name)}</button>
          ${project.focus ? `<span class="badge badge-focus">聚焦</span>` : ""}
          ${project.private ? `<span class="badge badge-private">私有</span>` : ""}
          ${project.fork ? `<span class="badge">Fork</span>` : ""}
          ${project.archived ? `<span class="badge badge-archived">已归档</span>` : ""}
          ${project.remoteMissing ? `<span class="badge badge-missing" title="${escapeHTML(project.remoteNotice ?? "")}">远端已缺失</span>` : ""}
          ${project.latestRelease ? `<span class="badge badge-mono">${escapeHTML(project.latestRelease.tag)}</span>` : ""}
        </div>

        ${desc ? `<p class="row-desc">${escapeHTML(desc)}</p>` : ""}

        ${
          project.blocked && project.blockerNote?.trim()
            ? `<p class="row-blocker">${icon("bandaid", 13)} <span>${escapeHTML(truncate(project.blockerNote.trim(), 96))}</span></p>`
            : project.nextStep.trim()
              ? `<p class="row-next"><span class="row-next-tag">下一步</span><span>${escapeHTML(truncate(project.nextStep.trim(), 96))}</span></p>`
              : ""
        }

        <div class="row-meta">
          ${stageBadge(project.stage, "is-quiet")}
          ${showMaint ? maintenanceBadge(project) : ""}
          ${
            project.language
              ? `<span class="meta-lang"><i style="background:${languageColor(project.language)}"></i>${escapeHTML(project.language)}</span>`
              : ""
          }
          <span class="meta-text">${escapeHTML(projectPushLabel(project, false))}</span>
          ${project.repoQuality === "confirmed" && project.stars > 0 ? `<span class="meta-num" title="GitHub Stars">${icon("star", 12)} ${project.stars}</span>` : ""}
          ${project.repoQuality === "confirmed" && project.openIssues > 0 ? `<span class="meta-num is-warn" title="开放 Issue 与 PR 合计">${icon("issue", 12)} ${project.openIssues}</span>` : ""}
          ${hasLocal ? localGitBadge(project.localPath, local) : ""}
          ${tags.length > 0 ? `<span class="row-tags">${tags.map((tag) => `<button type="button" class="inline-tag" data-action="filter-tag" data-tag="${escapeHTML(tag)}">#${escapeHTML(tag)}</button>`).join("")}</span>` : ""}
        </div>
      </div>
    </div>

    <div class="row-cadence">
      ${cadenceStrip(project.activity, project.commitsQuality, { width: 96, height: 22, compactLabel: true })}
    </div>

    ${projectScoreCell(project)}

    <div class="row-actions">
      ${
        hasLocal
          ? `<button class="icon-btn is-ghost-icon" type="button" data-action="open-local" data-target="terminal" data-id="${project.id}" title="打开本地终端" aria-label="打开本地终端">${icon("terminal", 15)}</button>
             <button class="icon-btn is-ghost-icon" type="button" data-action="open-local" data-target="editor" data-id="${project.id}" title="在编辑器中打开" aria-label="在编辑器中打开">${icon("code", 15)}</button>`
          : ""
      }
      <button class="icon-btn is-ghost-icon ${project.focus ? "is-active" : ""}" type="button" data-action="toggle-focus" data-id="${project.id}" title="${project.focus ? "移出今日聚焦" : "加入今日聚焦"}" aria-label="${project.focus ? "移出今日聚焦" : "加入今日聚焦"}" ${ro ? "disabled" : ""}>${icon("focus", 15)}</button>
      <button class="icon-btn is-ghost-icon pin-toggle ${project.pinned ? "is-pinned" : ""}" type="button" data-action="pin-project" data-id="${project.id}" title="${project.pinned ? "取消置顶" : "置顶项目"}" aria-label="${project.pinned ? "取消置顶" : "置顶项目"}" ${ro ? "disabled" : ""}>${icon("pin", 15)}</button>
      ${canRemove ? `<button class="icon-btn is-ghost-icon is-danger-icon" type="button" data-action="remove-project" data-id="${project.id}" title="从工作区移除（不删除 GitHub 仓库或本地文件）" aria-label="从工作区移除">${icon("trash", 15)}</button>` : ""}
    </div>
  </article>`;
}
