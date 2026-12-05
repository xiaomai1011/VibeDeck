import { celestialRepoGlyph, emptyState, externalLink } from "../components/charts";
import { escapeHTML } from "../format";
import { icon } from "../icons";
import { webURL } from "../readme";
import { deriveInboxEntries, isInboxDismissed, readDismissedInbox, type InboxEntry, type InboxFilter } from "../inbox";
import { countLocalBound, localStatusFor, readOnlyReason, state } from "../state";
import { loadingPage } from "./states";

export const inboxFilters = {
  all: "全部待办",
  local: "本地工作区",
  attention: "待跟进",
  issues: "Issue 与 PR",
  dismissed: "已忽略",
} satisfies Record<InboxFilter, string>;

const severityTone = { high: "danger", medium: "warn", low: "info" } as const;

export function inboxPage(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return loadingPage();
  const byFilter: Record<InboxFilter, InboxEntry[]> = { all: [], local: [], attention: [], issues: [], dismissed: [] };
  const dismissed = readDismissedInbox(snapshot.dataPath);
  for (const entry of deriveInboxEntries(snapshot.projects, state.localMap)) {
    if (isInboxDismissed(entry, dismissed)) byFilter.dismissed.push(entry);
    else {
      byFilter.all.push(entry);
      byFilter[entry.filter].push(entry);
    }
  }
  const filter = state.inboxFilter;
  const rows = byFilter[filter];
  const readOnly = Boolean(readOnlyReason());
  const canManage = Boolean(snapshot.canManageLocal) && !readOnly;
  const filters = (Object.keys(inboxFilters) as InboxFilter[]).map((key) =>
    `<button class="filter-chip ${key === filter ? "active" : ""}" type="button" data-action="set-inbox-filter" data-filter="${key}" aria-pressed="${key === filter}">${inboxFilters[key]} <span class="inbox-count">${byFilter[key].length}</span></button>`,
  ).join("");

  return `<div class="page inbox-page">
    <header class="desk-head">
      <div class="desk-head-copy">
        <h1>待办收件箱</h1>
        <p class="desk-sub">汇总阻塞、本地工作区改动、开放 Issue/PR、上游更新与停滞仓库。</p>
      </div>
      <div class="desk-head-actions">
        ${countLocalBound(snapshot.projects) ? `<button class="btn btn-ghost btn-small" type="button" data-action="inspect-local" ${state.localScanning ? "disabled" : ""}>${icon("branch", 14)} ${state.localScanning ? "巡检中…" : "刷新本地 Git"}</button>` : ""}
        ${filter === "dismissed" ? `<button class="btn btn-ghost btn-small" type="button" data-action="clear-inbox-dismissed" ${!readOnly && Object.keys(dismissed).length ? "" : "disabled"}>${icon("trash", 14)} 清空已忽略</button>` : ""}
      </div>
    </header>
    <div class="filter-chip-row" role="group" aria-label="待办筛选">${filters}</div>
    ${rows.length
      ? `<ul class="inbox-list" aria-label="${inboxFilters[filter]}">${rows.map((entry) => inboxRow(entry, filter === "dismissed", canManage, readOnly)).join("")}</ul>`
      : inboxEmpty(filter, byFilter.all.length)}
  </div>`;
}

function inboxEmpty(filter: InboxFilter, activeCount: number): string {
  if (filter === "dismissed") return emptyState("没有已忽略的事项", "暂缓的事项会在这里显示。");
  if (activeCount) return emptyState("此筛选下没有待办", "可以查看其他分类中的待办事项。");
  return emptyState("今天没有待处理事项", "当前工作区没有需要跟进的事项。",
    '<a class="btn btn-ghost btn-small" href="#/overview">返回迷星星盘</a>');
}

function inboxRow(entry: InboxEntry, dismissed: boolean, canManage: boolean, readOnly: boolean): string {
  const { project, kind, severity } = entry;
  const nextStep = project.nextStep?.trim();
  return `<li class="inbox-row">
    <span class="inbox-glyph">${celestialRepoGlyph(project, localStatusFor(project.id), { size: 26 })}</span>
    <div class="inbox-row-main">
      <div class="inbox-row-title">
        <button class="project-title-btn" type="button" data-action="open-project" data-id="${project.id}" title="${escapeHTML(project.fullName)}">${escapeHTML(project.fullName || project.name)}</button>
        ${project.private ? `<span class="badge badge-private">${icon("lock", 11)} 私有</span>` : ""}
        <span class="badge inbox-badge is-${severityTone[severity]}">${entry.label}</span>
      </div>
      <p class="inbox-reason">${escapeHTML(entry.reason)}</p>
      ${nextStep ? `<p class="inbox-next">下一步 · ${escapeHTML(nextStep)}</p>` : ""}
    </div>
    <div class="inbox-actions">
      ${primaryActions(entry, canManage, readOnly)}
      <button class="icon-btn is-ghost-icon inbox-secondary" type="button" data-action="${dismissed ? "restore-inbox" : "dismiss-inbox"}" data-id="${project.id}" data-kind="${kind}" title="${dismissed ? "恢复" : "暂缓"}" aria-label="${dismissed ? "恢复" : "暂缓"}" ${readOnly ? "disabled" : ""}>${icon(dismissed ? "sync" : "clock", 15)}</button>
    </div>
  </li>`;
}

function primaryActions({ project, kind }: InboxEntry, canManage: boolean, readOnly: boolean): string {
  const id = project.id;
  switch (kind) {
    case "local-dirty":
    case "local-drift":
      return `<button class="btn btn-ghost btn-small" type="button" data-action="open-local" data-id="${id}" data-target="editor">${icon("code", 14)} 编辑器</button>
        <button class="btn btn-ghost btn-small" type="button" data-action="open-local" data-id="${id}" data-target="terminal">${icon("terminal", 14)} 终端</button>`;
    case "local-error":
      return canManage ? `<button class="btn btn-ghost btn-small" type="button" data-action="pick-local" data-id="${id}">${icon("folder", 14)} 重新绑定</button>` : "";
    case "open-issues":
      return project.url ? externalLink(`${project.url.replace(/\/+$/, "")}/issues`, "Issues", "btn btn-ghost btn-small") : "";
    case "fork-behind": {
      const compare = webURL(project.upstream?.compareURL ?? null);
      const url = compare ?? webURL(project.upstream?.parentURL ?? null);
      return url ? externalLink(url.href, compare ? "对比上游" : "查看上游", "btn btn-ghost btn-small") : "";
    }
    case "blocked":
    case "drifting":
      return `<button class="btn btn-ghost btn-small ${project.focus ? "is-active" : ""}" type="button" data-action="toggle-focus" data-id="${id}" aria-pressed="${Boolean(project.focus)}" ${readOnly ? "disabled" : ""}>${icon("focus", 14)} ${project.focus ? "已聚焦" : "加入聚焦"}</button>`;
    case "remote-missing":
      return canManage ? `<button class="btn btn-ghost btn-small is-danger-btn" type="button" data-action="remove-project" data-id="${id}">${icon("trash", 14)} 从工作区移除</button>` : "";
  }
}
