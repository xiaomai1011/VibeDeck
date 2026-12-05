import type {
  DataQuality,
  HealthPart,
  HealthPoint,
  LanguageStat,
  LocalRepoStatus,
  ProjectCardEx,
  SnapshotEx,
  Stage,
  UserProfile,
} from "../bridge";
import { icon } from "../icons";
import {
  deriveMaintenanceStatus,
  escapeHTML,
  formatLocalChangeSummary,
  healthLabel,
  healthScore,
  healthTone,
  initials,
  languageColor,
  maintenanceMeta,
  stageMeta,
} from "../format";

export function stageBadge(stage: Stage, extra = ""): string {
  const meta = stageMeta[stage] ?? stageMeta.building;
  return `<span class="stage-chip stage-${meta.tone} ${extra}"><i aria-hidden="true"></i>${meta.label}</span>`;
}

export function stagePigmentVar(project: ProjectCardEx, local: LocalRepoStatus | null): string {
  const dirty = Boolean(project.localPath?.trim() && local && local.exists && local.isGit && !local.error && local.dirty);
  if (project.blocked || dirty) return "var(--danger)";
  if (project.archived) return "var(--fg-muted)";
  switch (project.stage) {
    case "released":
      return "var(--mygo-rana)";
    case "idea":
    case "prototype":
      return "var(--mygo-soyo)";
    case "maintaining":
      return "var(--mygo-taki)";
    case "paused":
      return "var(--fg-muted)";
    default:
      return "var(--mygo-tomori)";
  }
}

/**
 * Bespoke astronomical star-node emblem shared across Planetarium, Projects, Detail, and Insights.
 * Replaces generic monogram letter-boxes and plain CSS circles with data-driven orbital craft:
 * - Pigment: MyGO!!!!! mineral stage pigment (rose if blocked or local dirty)
 * - Outer track: dashed survey orbit when unverified, split rose ring when blocked, fine solid orbit when verified
 * - Inner ring: Taki Twilight for private repositories
 * - Core body: 4-point Polaris star when focused, calibrated survey reticle when unverified, solid star sphere when verified
 * - Orbiting satellite: bound local Git directory (pine clean / amber ahead-behind / rose dirty / hollow rose error / muted pending)
 */
export function celestialRepoGlyph(
  project: ProjectCardEx,
  local: LocalRepoStatus | null,
  options: { size?: number; selected?: boolean; extraClass?: string } = {},
): string {
  const size = options.size ?? 26;
  const selected = Boolean(options.selected);
  const hasLocal = Boolean(project.localPath?.trim());
  const localPending = Boolean(hasLocal && !local);
  const localError = Boolean(hasLocal && local && (!local.exists || !local.isGit || local.error));
  const dirty = Boolean(hasLocal && local && local.exists && local.isGit && !local.error && local.dirty);
  const ahead = Boolean(hasLocal && local && local.exists && local.isGit && !local.error && local.ahead > 0);
  const behind = Boolean(hasLocal && local && local.exists && local.isGit && !local.error && local.behind > 0);
  const unverified = project.commitsQuality !== "confirmed" && project.healthQuality !== "complete";
  const remoteMissing = Boolean(project.remoteMissing);
  const isStar = Boolean(project.focus);
  const pigment = stagePigmentVar(project, local);
  const ringColor = selected ? "var(--reticle)" : pigment;
  const moonColor = localPending
    ? "var(--fg-muted)"
    : dirty
      ? "var(--danger)"
      : ahead || behind
        ? "var(--warn)"
        : "var(--ok)";

  const outerRing =
    project.blocked || dirty
      ? `<circle cx="13" cy="13" r="10.2" stroke="${ringColor}" stroke-opacity="0.72" stroke-width="1.1" stroke-dasharray="3.4 2.4"/>`
      : remoteMissing
        ? `<circle cx="13" cy="13" r="10.2" stroke="var(--warn)" stroke-opacity="0.55" stroke-width="1.1" stroke-dasharray="1.6 2.8"/>`
        : selected || project.focus
        ? `<circle cx="13" cy="13" r="10.2" stroke="${ringColor}" stroke-opacity="0.62" stroke-width="1.15"/>`
        : unverified
          ? `<circle cx="13" cy="13" r="10.2" stroke="${ringColor}" stroke-opacity="0.34" stroke-width="1" stroke-dasharray="2.2 3.2"/>`
          : `<circle cx="13" cy="13" r="10.2" stroke="${ringColor}" stroke-opacity="0.34" stroke-width="1"/>`;

  const privateRing = project.private
    ? `<circle cx="13" cy="13" r="7.6" stroke="var(--mygo-taki)" stroke-opacity="0.68" stroke-width="1"/>`
    : "";

  const core = isStar
    ? unverified
      ? `<path d="M13 6.2 14.5 11.5 19.8 13 14.5 14.5 13 19.8 11.5 14.5 6.2 13 11.5 11.5Z" fill="none" stroke="${pigment}" stroke-width="1.35" stroke-linejoin="round"/><circle cx="13" cy="13" r="1.25" fill="${pigment}"/>`
      : `<path d="M13 5.8 14.6 11.4 20.2 13 14.6 14.6 13 20.2 11.4 14.6 5.8 13 11.4 11.4Z" fill="${pigment}"/><circle cx="13" cy="13" r="1.3" fill="var(--bg)"/>`
    : unverified
      ? `<circle cx="13" cy="13" r="4.3" fill="none" stroke="${pigment}" stroke-width="1.4"/><circle cx="13" cy="13" r="1.25" fill="${pigment}"/><path d="M13 6.4v1.7M13 17.9v1.7M6.4 13h1.7M17.9 13h1.7" stroke="${pigment}" stroke-opacity="0.5" stroke-width="1" stroke-linecap="round"/>`
      : `<circle cx="13" cy="13" r="4.8" fill="${pigment}"/><circle cx="11.6" cy="11.6" r="1.15" fill="var(--bg)" fill-opacity="0.35"/>`;

  const satellite = hasLocal
    ? localError
      ? `<circle cx="20.4" cy="5.8" r="2.7" fill="var(--bg)"/><circle cx="20.4" cy="5.8" r="1.9" fill="none" stroke="var(--danger)" stroke-width="1.2"/>`
      : `<circle cx="20.4" cy="5.8" r="2.7" fill="var(--bg)"/><circle cx="20.4" cy="5.8" r="1.9" fill="${moonColor}"/>`
    : "";

  return `<svg class="repo-glyph ${selected ? "is-selected" : ""} ${remoteMissing ? "is-missing" : ""} ${options.extraClass ?? ""}" width="${size}" height="${size}" viewBox="0 0 26 26" fill="none" aria-hidden="true">${outerRing}${privateRing}${core}${satellite}</svg>`;
}

export function maintenanceBadge(project: ProjectCardEx, extra = ""): string {
  const status = deriveMaintenanceStatus(project);
  const meta = maintenanceMeta[status];
  return `<span class="maint-chip maint-${meta.tone} ${extra}">${meta.label}</span>`;
}

export function provenanceTick(quality: DataQuality | undefined, absentConfirmed = false): string {
  if (absentConfirmed) {
    return `<span class="prov-tick prov-confirmed" title="已通过仓库目录核验无 README">已确认无文档</span>`;
  }
  switch (quality) {
    case "confirmed":
      return `<span class="prov-tick prov-confirmed" title="本轮同步已核验">已核验</span>`;
    case "stale":
      return `<span class="prov-tick prov-stale" title="保留上次同步快照，本轮未更新">旧快照</span>`;
    case "not_applicable":
      return `<span class="prov-tick prov-na">不适用</span>`;
    default:
      return `<span class="prov-tick prov-unknown" title="尚未获取有效证据，不按零处理">未测绘</span>`;
  }
}

export function localGitBadge(localPath: string | undefined, status: LocalRepoStatus | null): string {
  if (!localPath?.trim()) return "";
  if (!status) {
    return `<span class="git-pill git-pending" title="${escapeHTML(localPath)}">${icon("branch", 12)}<span>本地已绑定</span></span>`;
  }
  if (!status.exists) {
    return `<span class="git-pill git-danger" title="目录不存在：${escapeHTML(localPath)}">${icon("alert", 12)}<span>路径缺失</span></span>`;
  }
  if (!status.isGit) {
    return `<span class="git-pill git-warn" title="目录不含 Git 信息：${escapeHTML(localPath)}">${icon("folder", 12)}<span>非 Git 目录</span></span>`;
  }
  if (status.error) {
    return `<span class="git-pill git-warn" title="${escapeHTML(status.error)}">${icon("alert", 12)}<span>巡检异常</span></span>`;
  }
  const branchText = status.detached
    ? `detached@${status.headSHA.slice(0, 7) || "HEAD"}`
    : status.branch || "HEAD";
  const summary = formatLocalChangeSummary(status);
  const tone = status.dirty ? "git-dirty" : status.ahead > 0 || status.behind > 0 ? "git-sync" : "git-clean";
  const detail = [
    `目录：${localPath}`,
    `分支：${branchText}`,
    status.staged > 0 ? `暂存 ${status.staged}` : "",
    status.unstaged > 0 ? `未暂存 ${status.unstaged}` : "",
    status.untracked > 0 ? `未跟踪 ${status.untracked}` : "",
    status.ahead > 0 ? `领先远端 ${status.ahead}` : "",
    status.behind > 0 ? `落后远端 ${status.behind}` : "",
  ]
    .filter(Boolean)
    .join(" · ");
  return `<span class="git-pill ${tone}" title="${escapeHTML(detail)}">${icon("branch", 12)}<code>${escapeHTML(branchText)}</code><span class="git-delta">${escapeHTML(summary)}</span></span>`;
}

/**
 * 12-week Meisekiha (迷跡波) symmetrical acoustic-waveform cadence strip:
 * - confirmed: MyGO!!!!! sky-blue symmetrical wave bars scaled by weekly commits
 * - stale: Soyo warm amber wave indicating cached snapshot
 * - unknown: hollow dashed star-nodes along the baseline (unknown never masquerades as 0)
 */
export function cadenceStrip(
  values: number[],
  quality: DataQuality,
  options: { width?: number; height?: number; showLabel?: boolean; compactLabel?: boolean } = {},
): string {
  const width = options.width ?? 96;
  const height = options.height ?? 24;
  const slots = 12;
  const gap = 3;
  const barW = Math.max(2.6, (width - gap * (slots - 1)) / slots);
  const midY = height / 2;

  if (quality !== "confirmed" && quality !== "stale") {
    const dashed = Array.from({ length: slots }, (_, index) => {
      const x = index * (barW + gap);
      const y = midY - 2.5;
      return `<rect x="${x.toFixed(2)}" y="${y.toFixed(2)}" width="${barW.toFixed(2)}" height="5" rx="1.2" fill="none" stroke="var(--border-strong)" stroke-dasharray="1.5 1.5" stroke-width="0.95"/>`;
    }).join("");
    return `<div class="cadence-wrap cadence-unknown" title="提交记录未核验，不显示为 0">
      <svg class="cadence-svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" aria-hidden="true">
        <line x1="0" y1="${midY.toFixed(1)}" x2="${width}" y2="${midY.toFixed(1)}" stroke="var(--border-subtle)" stroke-width="1"/>
        ${dashed}
      </svg>
      ${options.showLabel === false ? "" : `<span class="cadence-caption">${options.compactLabel ? "待测绘" : "提交未测绘"}</span>`}
    </div>`;
  }

  const series = values.length === slots ? values : Array.from({ length: slots }, (_, i) => values[i] ?? 0);
  const max = Math.max(1, ...series);
  const total = series.reduce((sum, n) => sum + n, 0);
  const stale = quality === "stale";

  const bars = series
    .map((val, index) => {
      const ratio = val / max;
      const h = val === 0 ? 2.5 : Math.max(5.5, ratio * (height - 2));
      const x = index * (barW + gap);
      const y = midY - h / 2;
      const depthStep = val === 0 ? "zero" : ratio >= 0.72 ? "deep" : ratio >= 0.35 ? "mid" : "shallow";
      const isCurrent = index === slots - 1;
      return `<rect class="cadence-bar cadence-${depthStep} ${isCurrent ? "is-current" : ""}" x="${x.toFixed(2)}" y="${y.toFixed(2)}" width="${barW.toFixed(2)}" height="${h.toFixed(2)}" rx="${(barW / 2).toFixed(2)}"/>`;
    })
    .join("");

  const labelText = options.compactLabel
    ? total > 0
      ? `${total} 次`
      : "无提交"
    : stale
      ? `${total} 次 · 旧快照`
      : total > 0
        ? `迷跡波 ${total} 次`
        : "12 周无提交";
  return `<div class="cadence-wrap ${stale ? "cadence-stale" : "cadence-confirmed"}" title="近 12 周提交波形：${series.join(", ")}${stale ? "（上次同步快照）" : ""}">
    <svg class="cadence-svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" aria-hidden="true">
      <line x1="0" y1="${midY.toFixed(1)}" x2="${width}" y2="${midY.toFixed(1)}" stroke="var(--border-subtle)" stroke-width="1"/>
      ${bars}
    </svg>
    ${options.showLabel === false ? "" : `<span class="cadence-caption">${labelText}</span>`}
  </div>`;
}

export function upstreamPulseBadge(project: ProjectCardEx, compact = false): string {
  const { upstream } = project;
  if (!project.fork || !upstream?.quality || upstream.quality === "unknown") return "";

  const { status, aheadBy, behindBy } = upstream;
  const states = {
    identical: { label: "与上游同步", tone: "ok" },
    behind: { label: `落后上游 ${behindBy}`, tone: "warn" },
    ahead: { label: `领先上游 ${aheadBy}`, tone: "info" },
    diverged: { label: `领先 ${aheadBy} · 落后 ${behindBy}`, tone: "warn" },
  };
  if (!status || !Object.hasOwn(states, status)) return "";
  const { label, tone } = states[status as keyof typeof states];
  const text = upstream.quality === "stale" ? `${label} · 旧快照` : label;
  const tooltip = [upstream.parentFullName, text].filter(Boolean).join(" · ");
  return `<span class="badge upstream-pulse is-${tone}${compact ? " is-compact" : ""}" title="${escapeHTML(tooltip)}">${compact ? "" : icon("fork", 13)}${escapeHTML(text)}</span>`;
}

let healthGradientID = 0;

function healthTrendTone(delta: number): string {
  return delta > 0 ? "up" : delta < 0 ? "down" : "flat";
}

export function healthTrendDelta(delta = 0, deltaKnown?: boolean): string {
  if (!deltaKnown || !Number.isFinite(delta)) return "";
  const label = delta > 0 ? `+${delta}` : String(delta);
  return `<span class="health-delta trend-${healthTrendTone(delta)}" title="健康分变化 ${label}"><span class="visually-hidden">健康分变化 </span>${label}</span>`;
}

export function healthTrendSparkline(
  points: HealthPoint[] | undefined,
  delta: number | undefined,
  deltaKnown: boolean | undefined,
  options: { width?: number; height?: number; showDelta?: boolean } = {},
): string {
  if (!points || points.length < 2 || !deltaKnown) return "";
  // The backend omits a zero delta in JSON, even when it is known.
  const change = delta ?? 0;
  if (!Number.isFinite(change) || points.some(({ score }) => !Number.isFinite(score))) return "";
  const width = Math.max(8, options.width ?? 60);
  const height = Math.max(8, options.height ?? 20);
  const scores = points.map(({ score }) => score);
  const min = Math.min(...scores);
  const max = Math.max(...scores);
  const range = Math.max(max - min, 4);
  const center = (min + max) / 2;
  const first = Date.parse(points[0].date);
  const span = Date.parse(points[points.length - 1].date) - first;
  const line = points.map(({ date, score }, index) => {
    const elapsed = Date.parse(date) - first;
    const fraction = span > 0 && Number.isFinite(elapsed) ? elapsed / span : index / (points.length - 1);
    const x = 2 + fraction * (width - 4);
    const y = height / 2 - ((score - center) / range) * (height - 6);
    return `${x.toFixed(2)},${y.toFixed(2)}`;
  }).join(" ");
  const id = `health-trend-gradient-${++healthGradientID}`;

  return `<span class="health-trend trend-${healthTrendTone(change)}">
    <svg class="health-trend-line" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" role="img" aria-label="维护健康分走势，从 ${scores[0]} 到 ${scores[scores.length - 1]}">
      <defs><linearGradient id="${id}" x1="0%" x2="0%" y1="0%" y2="100%"><stop offset="0%" stop-color="currentColor" stop-opacity="0.24"/><stop offset="100%" stop-color="currentColor" stop-opacity="0"/></linearGradient></defs>
      <polygon points="${line} ${width - 2},${height} 2,${height}" fill="url(#${id})"/>
      <polyline points="${line}" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/>
    </svg>
    ${options.showDelta === false ? "" : healthTrendDelta(change, true)}
  </span>`;
}

export function projectScoreCell(project: ProjectCardEx): string {
  const score = healthScore(project);
  const label = escapeHTML(healthLabel(project));
  const trend = healthTrendSparkline(project.healthTrend, project.healthDelta, project.healthDeltaKnown);
  return `<div class="project-score ${score === null ? "score-none is-unscored" : `score-${healthTone(score)}`}" title="维护健康评估：${label}">
    ${score === null ? `<span class="score-status">${label}</span>` : `<strong class="score-num">${score}</strong><span class="score-meta">${label}</span>`}
    ${trend}
  </div>`;
}

export function healthBar(part: HealthPart): string {
  const percent = part.max > 0 ? Math.round((part.score / part.max) * 100) : 0;
  return `<div class="health-part">
    <div class="health-part-head">
      <span>${escapeHTML(part.label)}</span>
      <b>${part.max > 0 ? `${part.score}<small>/${part.max}</small>` : "—"}</b>
    </div>
    ${part.max > 0 ? `<div class="meter-track"><i style="width:${percent}%"></i></div>` : `<div class="meter-track is-unknown"></div>`}
    <p>${escapeHTML(part.detail)}</p>
  </div>`;
}

export function languageSpectrum(languages: LanguageStat[], totalProjects: number): string {
  const top = languages.slice(0, 6);
  const rest = languages.slice(6);
  const slices = [...top];
  if (rest.length > 0) {
    slices.push({
      name: "其他",
      bytes: rest.reduce((sum, item) => sum + item.bytes, 0),
      count: rest.reduce((sum, item) => sum + item.count, 0),
      percent: rest.reduce((sum, item) => sum + item.percent, 0),
    });
  }
  const total = slices.reduce((sum, item) => sum + item.count, 0) || totalProjects || 1;
  const bar = slices
    .map((item) => {
      const pct = (item.count / total) * 100;
      return `<i style="width:${pct.toFixed(2)}%;background:${languageColor(item.name)}" title="${escapeHTML(item.name)} · ${item.count} 个 (${Math.round(pct)}%)"></i>`;
    })
    .join("");
  const rows = slices
    .map((item) => {
      const pct = Math.round((item.count / total) * 100);
      return `<li class="lang-row">
        <span class="lang-name"><i style="background:${languageColor(item.name)}"></i>${escapeHTML(item.name)}</span>
        <span class="lang-nums"><b>${item.count}</b><small>${pct}%</small></span>
      </li>`;
    })
    .join("");
  return `<div class="lang-spectrum">
    <div class="spectrum-bar" role="img" aria-label="主语言占比条">${bar}</div>
    <ul class="lang-list">${rows}</ul>
  </div>`;
}

export function rhythmChart(projects: ProjectCardEx[], totals: number[]): string {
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
  const top = [...projects]
    .map((project) => ({ project, sum: project.activity.reduce((acc, v) => acc + v, 0) }))
    .sort((a, b) => b.sum - a.sum)
    .slice(0, 3);
  return `<div class="rhythm-wrap">
    <div class="rhythm-chart" role="img" aria-label="迷跡波 · 近 12 周每周提交波形">
      ${totals
        .map((value, index) => {
          const ratio = value / max;
          const pct = value === 0 ? 7 : Math.max(18, ratio * 96);
          const intensity = value === 0 ? "is-zero" : ratio >= 0.72 ? "is-deep" : ratio >= 0.35 ? "is-mid" : "is-shallow";
          return `<div class="rhythm-col ${index === totals.length - 1 ? "is-current" : ""} ${intensity}" title="${labels[index]} 当周 ${value} 次提交">
            <span class="rhythm-value">${value || ""}</span>
            <div class="rhythm-bar-box"><i style="height:${pct.toFixed(1)}%"></i></div>
            <small>${index % 2 === 0 || index === 11 ? labels[index] : ""}</small>
          </div>`;
        })
        .join("")}
    </div>
    ${
      top.length > 0
        ? `<div class="rhythm-top">${top
            .map(({ project, sum }) => {
              const capped = sum >= 100;
              const countText = capped ? "100+" : String(sum);
              const titleAttr = capped
                ? ` title="GitHub API 单仓最近提交采样上限 100 条（近 12 周采样 ${sum} 条）"`
                : "";
              const forkTag = project.fork ? `<em class="rhythm-fork-tag">Fork</em>` : "";
              return `<button type="button" class="rhythm-chip" data-action="open-project" data-id="${project.id}"${titleAttr}><i style="background:${languageColor(project.language || project.name)}"></i><span>${escapeHTML(project.name)}</span>${forkTag}<b>${countText}</b></button>`;
            })
            .join("")}</div>`
        : ""
    }
  </div>`;
}

function isOnlyMissingSyncError(message: string): boolean {
  const parts = message
    .split("；")
    .map((p) => p.trim())
    .filter(Boolean);
  return (
    parts.length > 0 &&
    parts.every((part) => /^仓库 #\d+ list \(unavailable\)：.*MissingFromList/u.test(part))
  );
}

export function remoteMissingNoticeHTML(
  snapshot: SnapshotEx,
  options: { showFilterLink?: boolean } = {},
): string {
  const count = snapshot.stats.remoteMissing ?? snapshot.projects.filter((p) => p.remoteMissing).length;
  if (count <= 0) return "";
  const canRemove = Boolean(snapshot.canManageLocal) && !snapshot.readOnlyReason;
  const publicOnly = snapshot.settings.tokenHint === "";
  const canEnableToken = publicOnly && snapshot.settings.canConfigureToken && !snapshot.readOnlyReason;
  const copy = publicOnly
    ? `同步列表未返回 ${count} 个仓库，已保留本地记录。当前仅同步公开仓库，转为私有的仓库需要令牌才能读取。`
    : `同步列表未返回 ${count} 个仓库，已保留本地记录。`;
  return `<div class="notice notice-warn remote-missing-notice" role="status">
    ${icon("alert", 16)}
    <p>${copy}</p>
    ${canEnableToken ? `<a class="notice-link" href="#/settings">去启用令牌</a>` : ""}
    ${options.showFilterLink ? `<button class="notice-link" type="button" data-action="filter-missing">查看缺失项目</button>` : ""}
    ${canRemove ? `<button class="notice-link is-danger-link" type="button" data-action="remove-missing-projects">批量移除…</button>` : ""}
  </div>`;
}

export function noticeHTML(snapshot: SnapshotEx, options: { onSettings?: boolean } = {}): string {
  if (snapshot.exampleReviews?.length) {
    return `<div class="notice notice-warn" role="status">${icon("alert", 16)}<p>${snapshot.exampleReviews.length} 个历史项目的来源尚未核对，暂不计入列表与统计（资料仍可导出）。</p><a class="notice-link" href="#/settings">去核对</a></div>`;
  }
  if (["legacy-confirmable", "legacy-recoverable", "import-pending"].includes(snapshot.settings.accountState)) {
    const login = snapshot.settings.accountLogin || snapshot.settings.username;
    const loginPart = login ? `（@${escapeHTML(login)}）` : "";
    const ctaLabel = options.onSettings ? "定位到确认项" : "前往确认归属";
    return `<div class="notice notice-warn" role="status">${icon("alert", 16)}<p>旧工作区归属尚未确认${loginPart}，确认后即可同步最新仓库数据。</p><button class="notice-link" type="button" data-action="goto-legacy-confirm">${ctaLabel}</button></div>`;
  }
  const remoteMissingCount = snapshot.stats.remoteMissing ?? snapshot.projects.filter((p) => p.remoteMissing).length;
  if (
    snapshot.lastSyncError &&
    (options.onSettings || remoteMissingCount === 0 || !isOnlyMissingSyncError(snapshot.lastSyncError))
  ) {
    return `<div class="notice notice-warn" role="status">${icon("alert", 16)}<p>${escapeHTML(snapshot.lastSyncError)}</p><a class="notice-link" href="#/settings">查看同步诊断</a></div>`;
  }
  if (snapshot.exampleMode) {
    const startBtn =
      snapshot.settings.canConfigureToken && !snapshot.readOnlyReason && !options.onSettings
        ? `<button class="notice-link" type="button" data-action="open-onboarding">开始使用引导</button>`
        : `<a class="notice-link" href="#/settings">连接 GitHub</a>`;
    return `<div class="notice notice-info" role="status">${icon("star-compass", 16)}<p>当前展示内置演示工作区（8 个样例仓库）。连接 GitHub 账号后即可切换为你的真实仓库。</p>${startBtn}</div>`;
  }
  if (snapshot.archivedExamples > 0) {
    return `<div class="notice notice-info" role="status">${icon("archive", 16)}<p>已保留 ${snapshot.archivedExamples} 个编辑过的示例档案，可在设置中导出完整工作区查看。</p><a class="notice-link" href="#/settings">前往设置</a></div>`;
  }
  return "";
}

export function avatarHTML(user: UserProfile | null, size: number): string {
  if (!user) return `<span class="avatar-fallback" style="width:${size}px;height:${size}px">MG</span>`;
  const fallback = `<span class="avatar-fallback" style="width:${size}px;height:${size}px;font-size:${Math.round(size * 0.36)}px">${escapeHTML(initials(user.name || user.login))}</span>`;
  if (!user.avatarURL) return fallback;
  return `<span class="avatar-img" style="width:${size}px;height:${size}px">${fallback}<img src="${escapeHTML(user.avatarURL)}" alt="" width="${size}" height="${size}" loading="lazy"/></span>`;
}

export function externalLink(url: string, label: string, className = ""): string {
  return `<a class="external ${className}" href="${escapeHTML(url)}" target="_blank" rel="noreferrer" data-external>${escapeHTML(label)}${icon("external", 14)}</a>`;
}

export function emptyState(title: string, detail: string, action = ""): string {
  return `<div class="empty-box"><div class="empty-icon">${icon("star-compass", 24)}</div><h3>${escapeHTML(title)}</h3><p>${escapeHTML(detail)}</p>${action}</div>`;
}
