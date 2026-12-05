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
  localGitBadge,
  maintenanceBadge,
  noticeHTML,
  remoteMissingNoticeHTML,
  stageBadge,
  upstreamPulseBadge,
} from "../components/charts";
import { computeStarMap, matchesLegend, type StarOrbitMeta } from "../components/planetarium";
import {
  countLocalBound,
  countLocalDirty,
  focusQueueProjects,
  localStatusFor,
  readOnlyReason,
  state,
  type OverviewFilter,
} from "../state";
import { emptyWorkspacePage, loadingPage } from "./states";

export function resolveSelectedStar(projects: ProjectCardEx[]): ProjectCardEx | null {
  if (projects.length === 0) return null;
  if (state.selectedStarId !== null) {
    const found = projects.find((p) => p.id === state.selectedStarId);
    if (found) return found;
  }
  const focus = focusQueueProjects(projects);
  return focus[0]?.project ?? projects[0] ?? null;
}

function filterOverviewRepos(projects: ProjectCardEx[], filter: OverviewFilter): ProjectCardEx[] {
  switch (filter) {
    case "focus":
      return projects.filter((p) => p.focus);
    case "attention":
      return projects.filter((p) => {
        const hasLocal = Boolean(p.localPath?.trim());
        const local = localStatusFor(p.id);
        const localProblem = Boolean(hasLocal && local && (!local.exists || !local.isGit || local.error));
        const localDrift = Boolean(
          hasLocal && local && local.exists && local.isGit && !local.error && (local.dirty || local.ahead > 0 || local.behind > 0),
        );
        return Boolean(p.blocked || p.needsAttention || localProblem || localDrift);
      });
    case "local":
      return projects.filter((p) => Boolean(p.localPath?.trim()));
    default:
      return projects;
  }
}

export function renderLockedStarDock(
  project: ProjectCardEx,
  meta: StarOrbitMeta | undefined,
  canManageLocal: boolean,
  readOnly: boolean,
): string {
  const local = localStatusFor(project.id);
  const editing = !readOnly && state.inlineEditId === project.id;
  const hasLocal = Boolean(project.localPath?.trim());
  const isBlocked = Boolean(project.blocked);
  const maint = deriveMaintenanceStatus(project);
  const explicit = Boolean(project.focus);

  const isStale = project.repoQuality === "stale";
  const remoteMissing = Boolean(project.remoteMissing);
  const canRemove = canManageLocal && !readOnly;
  const orbitTag = meta ? `${meta.tierLabel}轨` : "星轨";
  const statusReason = meta?.stalled
    ? { text: "阻塞中", cls: "is-danger" }
    : meta?.moonDirty
      ? { text: "本地有未提交改动", cls: "is-danger" }
      : meta?.moonError
        ? { text: "本地目录异常", cls: "is-danger" }
        : meta?.moonAhead
          ? { text: "本地与上游有差异", cls: "is-warn" }
          : meta?.hollow
            ? { text: "提交待核验", cls: "is-warn" }
            : null;

  return `<article class="focus-slot ${isBlocked ? "is-blocked" : ""} ${explicit ? "is-explicit" : ""}" data-locked-id="${project.id}">
    <div class="focus-slot-top">
      <span class="focus-glyph-slot">${celestialRepoGlyph(project, local, { size: 24, selected: true })}</span>
      <div class="focus-slot-title">
        <button class="project-title-btn" type="button" data-action="open-project" data-id="${project.id}">${escapeHTML(project.name)}</button>
        <div class="focus-meta-row">
          <span class="focus-orbit-tag">${escapeHTML(orbitTag)}</span>
          ${
            project.language
              ? `<span class="meta-lang"><i style="background:${languageColor(project.language)}"></i>${escapeHTML(project.language)}</span>`
              : ""
          }
          ${statusReason ? `<span class="focus-meta-reason ${statusReason.cls}">${escapeHTML(statusReason.text)}</span>` : ""}
          <span class="focus-meta-item">${escapeHTML(projectPushLabel(project, false))}</span>
          ${upstreamPulseBadge(project, true)}
          ${isStale && !remoteMissing ? `<span class="focus-meta-stale">旧快照</span>` : ""}
          ${remoteMissing ? `<span class="badge badge-missing" title="${escapeHTML(project.remoteNotice ?? "")}">远端已缺失</span>` : ""}
        </div>
      </div>
      <div class="focus-slot-badges">
        ${project.private ? `<span class="badge badge-private">${icon("lock", 11)} 私有</span>` : ""}
        ${stageBadge(project.stage, "is-quiet")}
        ${isBlocked ? maintenanceBadge(project) : ""}
      </div>
      <div class="focus-slot-tools">
        ${remoteMissing && canRemove ? `<button class="icon-btn is-ghost-icon is-danger-icon" type="button" data-action="remove-project" data-id="${project.id}" title="从工作区移除（不删除 GitHub 仓库或本地文件）" aria-label="从工作区移除">${icon("trash", 15)}</button>` : ""}
        <button class="icon-btn is-ghost-icon ${explicit ? "is-active" : ""}" type="button" data-action="toggle-focus" data-id="${project.id}" title="${explicit ? "移出今日聚焦" : "加入今日聚焦（最多 3 项，进星盘优先轨并置前）"}" aria-label="${explicit ? "移出今日聚焦" : "加入今日聚焦"}" ${readOnly ? "disabled" : ""}>${icon("focus", 15)}</button>
      </div>
    </div>

    ${
      isBlocked && project.blockerNote?.trim()
        ? `<div class="blocker-callout" role="status">${icon("bandaid", 14)}<span>${escapeHTML(project.blockerNote.trim())}</span></div>`
        : ""
    }

    ${
      editing
        ? `<form class="inline-curation-form" data-inline-curation="${project.id}">
            <label class="visually-hidden" for="inline-next-${project.id}">下一步计划</label>
            <input id="inline-next-${project.id}" name="nextStep" type="text" maxlength="300" value="${escapeHTML(project.nextStep)}" placeholder="写下今天最具体的一步…" autofocus />
            <div class="inline-curation-row">
              <select name="stage" aria-label="项目阶段">
                ${(Object.entries(stageMeta) as Array<[Stage, (typeof stageMeta)[Stage]]>)
                  .map(([st, info]) => `<option value="${st}" ${project.stage === st ? "selected" : ""}>${info.label}</option>`)
                  .join("")}
              </select>
              <button class="btn btn-primary btn-xs" type="submit">保存</button>
              <button class="btn btn-ghost btn-xs" type="button" data-action="cancel-inline-edit">取消</button>
            </div>
          </form>`
        : `<div class="curation-register">
            <span class="curation-tag">下一步</span>
            <p class="curation-text ${project.nextStep.trim() ? "" : "is-empty"}">${escapeHTML(project.nextStep.trim() || "暂未记录下一步，点击右侧速记。")}</p>
            ${
              !readOnly
                ? `<button class="inline-edit-trigger" type="button" data-action="start-inline-edit" data-id="${project.id}" title="原地修改下一步或阶段">${icon("edit", 13)} 速记</button>`
                : ""
            }
          </div>`
    }

    <div class="focus-slot-foot">
      <div class="focus-signal">
        ${cadenceStrip(project.activity, project.commitsQuality, { width: 80, height: 18, showLabel: false })}
        ${hasLocal ? localGitBadge(project.localPath, local) : `<span class="orbit-reason">${escapeHTML(meta?.tierReason ?? "")}</span>`}
      </div>
      <div class="focus-launch">
        ${
          hasLocal
            ? `<button class="launch-btn is-primary-launch" type="button" data-action="open-local" data-target="editor" data-id="${project.id}" title="在编辑器中打开本地目录">${icon("code", 13)}<span>编辑器</span></button>
               <button class="launch-btn" type="button" data-action="open-local" data-target="terminal" data-id="${project.id}" title="在终端中打开本地目录">${icon("terminal", 13)}<span>终端</span></button>`
            : canManageLocal && !readOnly
              ? `<button class="launch-btn" type="button" data-action="pick-local" data-id="${project.id}" title="绑定本地 Git 目录">${icon("folder", 13)}<span>绑定本地</span></button>`
              : ""
        }
        <button class="launch-btn is-subtle-launch" type="button" data-action="open-project" data-id="${project.id}"><span>进入详情</span>${icon("chevron-right", 13)}</button>
      </div>
    </div>
    ${maint === "archived" ? `<span class="archived-stamp">已归档</span>` : ""}
  </article>`;
}

function focusPill(project: ProjectCardEx, selected: boolean): string {
  const local = localStatusFor(project.id);
  const next = project.nextStep.trim();
  const missing = local?.exists === false;
  const name = escapeHTML(project.name);
  return `<div class="focus-pill" data-star-hover="${project.id}">
    <button class="focus-pill-select" type="button" data-action="select-star" data-id="${project.id}" aria-pressed="${selected}" title="${escapeHTML(next || project.name)}">
      ${celestialRepoGlyph(project, local, { size: 23 })}
      <span class="focus-pill-copy"><strong>${name}</strong><small>${next ? escapeHTML(truncate(next, 48)) : "暂无下一步"}</small></span>
    </button>
    <div class="focus-pill-actions">
      ${project.localPath?.trim() ? `<button class="icon-btn is-ghost-icon focus-pill-local" type="button" data-action="open-local" data-target="editor" data-id="${project.id}" title="编辑器" aria-label="在编辑器中打开 ${name}" ${missing ? "disabled" : ""}>${icon("code", 14)}</button>
      <button class="icon-btn is-ghost-icon focus-pill-local" type="button" data-action="open-local" data-target="terminal" data-id="${project.id}" title="终端" aria-label="在终端中打开 ${name}" ${missing ? "disabled" : ""}>${icon("terminal", 14)}</button>` : ""}
      <button class="icon-btn is-ghost-icon" type="button" data-action="open-project" data-id="${project.id}" title="项目详情" aria-label="打开 ${name} 详情">${icon("chevron-right", 14)}</button>
    </div>
  </div>`;
}

export function overviewPage(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return loadingPage();
  const projects = snapshot.projects;
  if (projects.length === 0) {
    return `<div class="page overview-page">${noticeHTML(snapshot)}${emptyWorkspacePage()}</div>`;
  }

  const stats = snapshot.stats;
  const starMap = computeStarMap(projects, state.localMap);
  const selected = resolveSelectedStar(projects)!;
  if (state.selectedStarId !== selected.id) {
    state.selectedStarId = selected.id;
  }

  const blockedCount = projects.filter((p) => p.blocked).length;
  const localBound = countLocalBound(projects);
  const localDirty = countLocalDirty(projects);
  const localIssues = projects.filter((p) => {
    if (!p.localPath?.trim()) return false;
    const s = localStatusFor(p.id);
    return Boolean(s && (!s.exists || !s.isGit || s.error));
  }).length;
  const localChecked = projects.filter((p) => Boolean(p.localPath?.trim()) && localStatusFor(p.id) !== null).length;
  const canManageLocal = Boolean(snapshot.canManageLocal);
  const ro = Boolean(readOnlyReason());

  const sortedIndex = [...filterOverviewRepos(projects, state.overviewFilter)].sort((a, b) => {
    const ma = starMap.get(a.id);
    const mb = starMap.get(b.id);
    const ta = ma?.tier ?? 3;
    const tb = mb?.tier ?? 3;
    if (ta !== tb) return ta - tb;
    if (Boolean(a.blocked) !== Boolean(b.blocked)) return a.blocked ? -1 : 1;
    if (Boolean(a.focus) !== Boolean(b.focus)) return a.focus ? -1 : 1;
    return a.name.localeCompare(b.name, "zh-CN");
  });

  const localSummary =
    localBound === 0
      ? ""
      : localIssues > 0 && localDirty > 0
        ? `${localDirty} 本地待处理 · ${localIssues} 目录异常`
        : localIssues > 0
          ? `${localIssues} 本地目录异常`
          : localDirty > 0
            ? `${localDirty} 本地待处理`
            : localChecked < localBound
              ? `${localBound} 本地待检`
              : `${localBound} 本地干净`;

  const summaryBits = [
    stats.activityEvaluated > 0 ? `${stats.active30}/${stats.activityEvaluated} 活跃` : `${stats.total} 仓库`,
    blockedCount > 0 ? `${blockedCount} 阻塞` : stats.needsAttention > 0 ? `${stats.needsAttention} 待跟进` : "节奏平稳",
    localSummary,
  ].filter(Boolean);

  const filterTabs: Array<{ key: OverviewFilter; label: string; count: number }> = [
    { key: "all", label: "全部", count: projects.length },
    { key: "focus", label: "聚焦", count: projects.filter((p) => p.focus).length },
    { key: "attention", label: "待跟进", count: filterOverviewRepos(projects, "attention").length },
    { key: "local", label: "本地", count: localBound },
  ];

  const metas = Array.from(starMap.values());
  const legendCounts = {
    inner: metas.filter((m) => matchesLegend(m, "inner")).length,
    blocked: metas.filter((m) => matchesLegend(m, "blocked")).length,
    local: metas.filter((m) => matchesLegend(m, "local")).length,
    private: metas.filter((m) => matchesLegend(m, "private")).length,
    unverified: metas.filter((m) => matchesLegend(m, "unverified")).length,
  };

  const explicitFocused = projects.filter((project) => project.focus).slice(0, 3);

  return `<div class="page overview-page planetarium-page">
    ${explicitFocused.length ? `<section class="focus-pill-strip" aria-label="今日聚焦">${explicitFocused.map((project) => focusPill(project, selected.id === project.id)).join("")}</section>` : ""}
    ${noticeHTML(snapshot)}
    ${remoteMissingNoticeHTML(snapshot, { showFilterLink: true })}

    <div class="planetarium-layout">
      <section class="planetarium-stage" aria-label="迷星叫星轨星盘">
        <header class="planet-stage-head">
          <div class="planet-title-row">
            <h1>迷星星盘</h1>
            <div class="planet-telemetry">
              ${summaryBits.map((bit) => `<span>${escapeHTML(bit)}</span>`).join("")}
            </div>
          </div>
          <div class="planet-stage-actions">
            ${
              canManageLocal && !ro
                ? `<button class="stage-ghost-btn" type="button" data-action="auto-match-local">${icon("folder", 14)}<span>匹配本地</span></button>`
                : ""
            }
            <button class="stage-ghost-btn" type="button" data-action="go-insights">${icon("insights", 14)}<span>洞察</span></button>
          </div>
        </header>

        <div class="planet-canvas-wrap">
          <canvas id="planetarium-canvas" class="planet-canvas" aria-label="仓库星轨星盘交互画布"></canvas>
          <div class="planet-help-popover" id="planet-help-popover" role="region" aria-label="星盘图例说明" hidden>
            <div class="planet-help-row"><strong>轨道</strong><span>越靠中心越优先（优先 → 7日 → 30日 → 沉寂）</span></div>
            <div class="planet-help-row"><strong>形状</strong><span>四角星＝今日聚焦（最多 3 项） · 空心＝提交与健康度待核验</span></div>
            <div class="planet-help-row"><strong>光环</strong><span>暮紫细环＝私有仓库 · 绯红虚环＝阻塞 · 暖金点环＝远端缺失</span></div>
            <div class="planet-help-row"><strong>小点</strong><span>本地 Git：绿干净 · 黄与上游有差异 · 红未提交 · 红圈目录异常 · 灰待巡检</span></div>
          </div>
        </div>

        <div class="focus-dock" id="locked-star-dock">
          ${renderLockedStarDock(selected, starMap.get(selected.id), canManageLocal, ro)}
        </div>

        <div class="planet-legend" aria-label="星盘筛选与图例">
          <div class="planet-legend-chips">
            <button type="button" class="legend-chip ${state.legendHighlight === "inner" ? "is-on" : ""}" data-legend-filter="inner" title="最内圈：聚焦、阻塞、本地有未提交改动或目录异常">
              ${icon("legend-orbit", 14, "lg-icon is-reticle")}<span>优先处理</span><span class="legend-chip-count">${legendCounts.inner}</span>
            </button>
            <button type="button" class="legend-chip ${state.legendHighlight === "blocked" ? "is-on" : ""}" data-legend-filter="blocked" title="红色警示：被标记阻塞，或本地 Git 有未提交改动/目录异常">
              ${icon("legend-alert", 14, "lg-icon is-rose")}<span>未提交 / 阻塞</span><span class="legend-chip-count">${legendCounts.blocked}</span>
            </button>
            <button type="button" class="legend-chip ${state.legendHighlight === "local" ? "is-on" : ""}" data-legend-filter="local" title="星旁小圆点表示已绑定本机目录">
              ${icon("legend-moon", 14, "lg-icon is-tomori")}<span>本地仓库</span><span class="legend-chip-count">${legendCounts.local}</span>
            </button>
            ${
              legendCounts.private > 0
                ? `<button type="button" class="legend-chip ${state.legendHighlight === "private" ? "is-on" : ""}" data-legend-filter="private" title="暮紫细环表示私有仓库">
                    ${icon("legend-private", 14, "lg-icon is-taki")}<span>私有仓库</span><span class="legend-chip-count">${legendCounts.private}</span>
                  </button>`
                : ""
            }
            <button type="button" class="legend-chip ${state.legendHighlight === "unverified" ? "is-on" : ""}" data-legend-filter="unverified" title="空心环表示提交与健康度待核验">
              ${icon("legend-survey", 14, "lg-icon is-muted")}<span>待核验</span><span class="legend-chip-count">${legendCounts.unverified}</span>
            </button>
          </div>
          <div class="planet-legend-right">
            <div class="planet-git-key" aria-label="本地小圆点状态">
              <span><i class="is-clean"></i>干净</span>
              <span><i class="is-ahead"></i>与上游有差异</span>
              <span><i class="is-dirty"></i>未提交</span>
            </div>
            <button type="button" class="planet-help-btn" id="planet-help-btn" data-action="toggle-planet-help" title="查看星盘编码说明" aria-label="查看星盘编码说明" aria-expanded="false" aria-controls="planet-help-popover">?</button>
          </div>
        </div>
      </section>

      <aside class="planetarium-index" aria-label="星目索引">
        <div class="index-head">
          <div class="index-tabs" role="tablist" aria-label="星目筛选">
            ${filterTabs
              .map(
                (t) => `<button type="button" role="tab" aria-selected="${state.overviewFilter === t.key ? "true" : "false"}" class="index-tab ${state.overviewFilter === t.key ? "is-active" : ""}" data-action="set-overview-filter" data-filter="${t.key}">
                  <span>${t.label}</span><small>${t.count}</small>
                </button>`,
              )
              .join("")}
          </div>
          <button class="text-link index-all-link" type="button" data-action="go-projects">全部列表</button>
        </div>

        <div class="star-catalog" id="star-catalog">
          ${
            sortedIndex.length > 0
              ? sortedIndex.map((p) => starCatalogRow(p, starMap.get(p.id), p.id === selected.id)).join("")
              : `<div class="catalog-empty">当前筛选下没有仓库，可切回「全部」查看完整星盘。</div>`
          }
        </div>
      </aside>
    </div>
  </div>`;
}

function starCatalogRow(
  project: ProjectCardEx,
  meta: StarOrbitMeta | undefined,
  selected: boolean,
): string {
  const local = localStatusFor(project.id);
  const hasLocal = Boolean(project.localPath?.trim());
  const localProblem = Boolean(hasLocal && local && (!local.exists || !local.isGit || local.error));
  const dirty = Boolean(hasLocal && local && local.exists && local.isGit && !local.error && local.dirty);

  let statusText = meta?.tierLabel ?? "";
  let statusClass = "";

  if (project.blocked) {
    statusText = "阻塞";
    statusClass = "is-danger";
  } else if (project.remoteMissing) {
    statusText = "远端缺失";
    statusClass = "is-warn";
  } else if (hasLocal) {
    if (!local) {
      statusText = "本地待检";
      statusClass = "";
    } else if (!local.exists) {
      statusText = "路径缺失";
      statusClass = "is-danger";
    } else if (!local.isGit) {
      statusText = "非 Git 目录";
      statusClass = "is-warn";
    } else if (local.error) {
      statusText = "巡检异常";
      statusClass = "is-danger";
    } else if (local.dirty) {
      statusText = "未提交";
      statusClass = "is-danger";
    } else if (local.ahead > 0) {
      statusText = `待推送 ↑${local.ahead}`;
      statusClass = "is-warn";
    } else if (local.behind > 0) {
      statusText = `落后 ↓${local.behind}`;
      statusClass = "is-warn";
    } else {
      statusText = "本地干净";
      statusClass = "is-local";
    }
  }

  return `<div class="star-row ${selected ? "is-selected" : ""} ${project.remoteMissing ? "is-missing" : ""} ${project.blocked || dirty || localProblem ? "is-alert" : ""}" data-action="select-star" data-star-hover="${project.id}" data-id="${project.id}" role="button" tabindex="0">
    <span class="star-glyph-slot">${celestialRepoGlyph(project, local, { size: 20, selected })}</span>
    <div class="star-row-main">
      <span class="star-row-name-line">
        <span class="star-row-name">${escapeHTML(project.name)}</span>
        ${project.private ? `<span class="star-private-mark" title="私有仓库" aria-label="私有仓库">${icon("lock", 11)}</span>` : ""}
      </span>
      <span class="star-row-meta">
        ${
          project.language
            ? `<span class="meta-lang"><i style="background:${languageColor(project.language)}"></i>${escapeHTML(project.language)}</span>`
            : ""
        }
        <span>${escapeHTML(projectPushLabel(project, false))}</span>
      </span>
    </div>
    <span class="star-row-state ${statusClass}">${escapeHTML(statusText)}</span>
    <button class="star-row-open" type="button" data-action="open-project" data-id="${project.id}" title="打开项目详情" aria-label="打开 ${escapeHTML(project.name)} 详情">${icon("chevron-right", 14)}</button>
  </div>`;
}
