import type { ProjectDetailEx, Stage } from "../bridge";
import { webURL } from "../readme";
import { manualValues, type ProjectDraft } from "../project-draft";
import { icon } from "../icons";
import {
  escapeHTML,
  formatBytes,
  healthLabel,
  healthScore,
  healthSummary,
  healthTone,
  projectPushLabel,
  relativeTime,
  shortDate,
  stageMeta,
  truncate,
} from "../format";
import {
  cadenceStrip,
  celestialRepoGlyph,
  emptyState,
  externalLink,
  healthBar,
  healthTrendSparkline,
  localGitBadge,
  maintenanceBadge,
  provenanceTick,
  stageBadge,
  upstreamPulseBadge,
} from "../components/charts";
import { localStatusFor, readOnlyReason, state } from "../state";
import { detailSkeleton, errorPage } from "./states";

export interface DetailRenderContext {
  projectDraft: ProjectDraft | null;
  editorUnavailable: boolean;
}

export function detailPage(ctx: DetailRenderContext): string {
  if (state.detailLoading) return detailSkeleton();
  if (state.error && !state.detail) return errorPage(state.error, true);
  const detail = state.detail;
  if (!detail) return errorPage("找不到这个项目，可能刚刚被移除了。", true);

  const project = detail.project;
  const draft = ctx.projectDraft?.id === project.id ? ctx.projectDraft : null;
  const manual = draft?.values ?? manualValues(project);
  const local = localStatusFor(project.id);
  const hasLocal = Boolean(project.localPath?.trim());
  const canManageLocal = Boolean(state.snapshot?.canManageLocal);
  const ro = Boolean(readOnlyReason());
  const canRemove = canManageLocal && !ro;
  const settings = state.snapshot?.settings;
  const publicOnly = settings?.tokenHint === "";
  const canEnableToken = publicOnly && settings.canConfigureToken && !ro;
  const missingNotice = publicOnly
    ? "当前仅同步公开仓库。若仓库已转为私有，配置有访问权限的 GitHub 令牌后重新同步即可恢复。本地笔记与绑定已保留。"
    : detail.remoteNotice || project.remoteNotice ||
      "GitHub 列表未返回该仓库，可能已删除、转为私有或当前令牌无权限。本地笔记与绑定已保留。";

  const score = healthScore(project);
  const points = project.healthTrend;
  const trend = healthTrendSparkline(points, project.healthDelta, project.healthDeltaKnown, { width: 210, height: 55 });
  const upstreamPulse = upstreamPulseBadge(project);
  const compareURL = webURL(project.upstream?.compareURL ?? null);

  const info: Array<[string, string]> = [
    ["创建日期", shortDate(project.createdAt)],
    ["最近推送", projectPushLabel(project)],
    ["默认分支", project.defaultBranch || "main"],
    ["仓库体积", formatBytes(project.sizeKB)],
    ["许可证", project.license || "未声明"],
    ["最新版本", project.latestRelease ? project.latestRelease.tag : project.releasesQuality === "unknown" ? "未测绘" : "无发布"],
  ];

  return `<div class="page detail-page">
    <div class="detail-nav-row">
      <button class="back-link" type="button" data-action="back">${icon("back", 15)} 返回全部项目</button>
      <div class="detail-nav-tools">
        <button class="btn btn-ghost btn-small" type="button" data-action="copy-ai-context" data-id="${project.id}" title="复制结构化 Markdown 上下文给 AI 编程助手">${icon("copy", 14)} 复制 AI 上下文</button>
        <button class="btn btn-ghost btn-small ${project.focus ? "is-active-btn" : ""}" type="button" data-action="toggle-focus" data-id="${project.id}" title="${project.focus ? "移出今日聚焦" : "加入今日聚焦（最多 3 项，进星盘优先轨并置前）"}" ${ro ? "disabled" : ""}>${icon("focus", 14)} ${project.focus ? "已聚焦" : "加入聚焦"}</button>
        ${externalLink(project.url, "GitHub 原页", "btn btn-ghost btn-small")}
        ${canRemove && !project.remoteMissing ? `<button class="btn btn-ghost btn-small is-danger-btn" type="button" data-action="remove-project" data-id="${project.id}" title="仅从 VibeDeck 移除记录，不删除 GitHub 仓库或本地文件">${icon("trash", 14)} 从工作区移除</button>` : ""}
      </div>
    </div>

    ${
      project.remoteMissing
        ? `<div class="notice notice-warn remote-missing-banner" role="status">
            ${icon("alert", 16)}
            <div class="remote-missing-copy">
              <strong>同步列表未返回此仓库</strong>
              <p>${escapeHTML(missingNotice)}</p>
            </div>
            ${canEnableToken || canRemove ? `<div class="remote-missing-actions">
              ${canEnableToken ? `<a class="btn btn-primary btn-small" href="#/settings">去启用令牌</a>` : ""}
              ${canRemove ? `<button class="btn btn-danger btn-small" type="button" data-action="remove-project" data-id="${project.id}">${icon("trash", 14)} 从工作区移除</button>` : ""}
            </div>` : ""}
          </div>`
        : ""
    }

    <header class="detail-head">
      <span class="detail-glyph-slot">${celestialRepoGlyph(project, local, { size: 42 })}</span>
      <div class="detail-title-copy">
        <div class="detail-title-row">
          <h1>${escapeHTML(project.name)}</h1>
          <code class="detail-fullname">${escapeHTML(project.fullName)}</code>
        </div>
        <p class="detail-desc">${escapeHTML(project.description || "这个仓库还没有填写 GitHub 简介。")}</p>
        <div class="detail-badges">
          ${stageBadge(project.stage)}
          ${maintenanceBadge(project)}
          ${project.focus ? '<span class="badge badge-focus">聚焦</span>' : ""}
          ${project.private ? '<span class="badge badge-private">私有</span>' : '<span class="badge">公开</span>'}
          ${project.fork ? '<span class="badge">Fork</span>' : ""}
          ${project.hasAIRules ? '<span class="badge">AI 规则</span>' : ""}
          ${project.archived ? '<span class="badge badge-archived">已归档</span>' : ""}
          ${project.remoteMissing ? '<span class="badge badge-missing">远端已缺失</span>' : ""}
          ${project.license ? `<span class="badge badge-mono">${escapeHTML(project.license)}</span>` : ""}
          ${project.tags.map((tag) => `<button type="button" class="inline-tag" data-action="filter-tag" data-tag="${escapeHTML(tag)}">#${escapeHTML(tag)}</button>`).join("")}
        </div>
      </div>
    </header>

    ${
      hasLocal || canManageLocal
        ? `<section class="local-workspace-bar ${local && !local.exists ? "is-missing" : local?.dirty ? "is-dirty" : ""}" aria-label="本地 Git 工作区">
            <div class="local-bar-info">
              <span class="local-bar-label">${icon("folder", 15)} 本地工作区</span>
              ${
                hasLocal
                  ? `<code class="local-path-code" title="${escapeHTML(project.localPath ?? "")}">${escapeHTML(project.localPath ?? "")}</code>
                     <button class="icon-btn" type="button" data-action="copy-local-path" data-path="${escapeHTML(project.localPath ?? "")}" title="复制本地路径" aria-label="复制本地路径">${icon("copy", 14)}</button>
                     ${localGitBadge(project.localPath, local)}`
                  : `<span class="local-unbound-text">尚未绑定本机目录。绑定后可直接查看分支脏态并一键启动终端或编辑器。</span>`
              }
            </div>
            <div class="local-bar-actions">
              ${
                hasLocal
                  ? (() => {
                      const missingLocal = Boolean(local && !local.exists);
                      const disabledAttr = missingLocal ? ' disabled title="本地目录不存在，请重新绑定或检查路径"' : "";
                      return `<button class="btn btn-ghost btn-small" type="button" data-action="open-local" data-target="folder" data-id="${project.id}"${disabledAttr}>${icon("folder", 14)} 目录</button>
                     <button class="btn btn-ghost btn-small" type="button" data-action="open-local" data-target="terminal" data-id="${project.id}"${disabledAttr}>${icon("terminal", 14)} 终端</button>
                     <button class="btn btn-primary btn-small" type="button" data-action="open-local" data-target="editor" data-id="${project.id}"${disabledAttr}>${icon("code", 14)} 编辑器</button>
                     <button class="icon-btn" type="button" data-action="inspect-local" title="重新巡检本地 Git 状态" aria-label="重新巡检本地 Git 状态">${icon("sync", 14)}</button>
                     ${canManageLocal && !ro ? `<button class="icon-btn" type="button" data-action="pick-local" data-id="${project.id}" title="更换本地目录" aria-label="更换本地目录">${icon("edit", 14)}</button><button class="icon-btn" type="button" data-action="clear-local" data-id="${project.id}" title="解除目录绑定" aria-label="解除目录绑定">${icon("unlink", 14)}</button>` : ""}`;
                    })()
                  : `<button class="btn btn-ghost btn-small" type="button" data-action="pick-local" data-id="${project.id}" ${ro ? "disabled" : ""}>${icon("folder", 14)} 绑定本地目录</button>`
              }
            </div>
          </section>`
        : ""
    }

    <div class="detail-grid">
      <section id="detail-reader" class="readme-card surface-panel" aria-labelledby="readme-heading">${detailReaderHTML(detail)}</section>

      <aside class="detail-side">
        <section class="surface-panel editor-card" aria-labelledby="curate-heading">
          <div class="panel-head">
            <h2 id="curate-heading">整理与决策</h2>
            <span class="curation-pill">仅本机策展</span>
          </div>

          ${
            ctx.editorUnavailable
              ? `<div class="project-edit-alert" role="status"><p>暂时无法读取最新项目信息，你的草稿仍在，请重新读取后再保存。</p><button class="btn btn-ghost btn-small" type="button" data-action="retry">重新读取</button></div>`
              : draft?.newer
                ? `<div class="project-edit-alert" role="status"><p><strong>此项目在编辑期间已更新。</strong>可以选择载入已保存内容，或保留你的修改重新提交。</p><div class="project-draft-actions"><button class="btn btn-ghost btn-small" type="button" data-action="resolve-project-reload">载入已保存内容</button><button class="btn btn-primary btn-small" type="button" data-action="resolve-project-keep">保留我的修改</button></div></div>`
                : ""
          }

          <form id="meta-form" data-id="${project.id}">
            <label class="field">
              <span>生命周期阶段</span>
              <div class="field-select-wrap">
                <select name="stage">
                  ${(Object.entries(stageMeta) as Array<[Stage, (typeof stageMeta)[Stage]]>)
                    .map(([stage, meta]) => `<option value="${stage}" ${manual.stage === stage ? "selected" : ""}>${meta.label} — ${meta.description}</option>`)
                    .join("")}
                </select>
                ${icon("down", 14)}
              </div>
            </label>

            <label class="field">
              <span>下一步计划 <small>最多 300 字</small></span>
              <input name="nextStep" type="text" maxlength="300" value="${escapeHTML(manual.nextStep)}" placeholder="例如：补全安装文档并打 v0.2.0 tag"/>
            </label>

            <label class="field">
              <span>自定义标签 <small>逗号分隔，最多 12 个</small></span>
              <input name="tags" type="text" value="${escapeHTML(manual.tags)}" placeholder="CLI, 个人工具, 待重构"/>
            </label>

            <div class="curation-checks">
              <label class="check-field"><input type="checkbox" name="focus" ${manual.focus ? "checked" : ""}/><span>加入今日聚焦（最多 3 项，进星盘优先轨并置前）</span></label>
              <label class="check-field"><input type="checkbox" name="blocked" ${manual.blocked ? "checked" : ""}/><span>标记为阻塞状态</span></label>
            </div>

            <label class="field blocker-note-field" id="blocker-note-wrap" ${manual.blocked ? "" : "hidden"}>
              <span>阻塞原因 <small>最多 300 字</small></span>
              <input name="blockerNote" type="text" maxlength="300" value="${escapeHTML(manual.blockerNote)}" placeholder="例如：等上游 API 变更，或待定交互方案"/>
            </label>

            <label class="field">
              <span>项目备注</span>
              <textarea name="notes" rows="5" maxlength="5000" placeholder="记录踩过的坑、架构取舍、待验证边界…">\n${escapeHTML(manual.notes)}</textarea>
            </label>

            <button class="btn btn-primary btn-block" type="submit">保存整理</button>
          </form>
        </section>

        <section class="surface-panel health-card" aria-labelledby="health-heading">
          <div class="panel-head">
            <h2 id="health-heading">维护证据拆解</h2>
            <span class="grade-chip ${project.healthQuality === "complete" ? `score-${healthTone(project.health)}` : ""}">${escapeHTML(healthLabel(project))}</span>
          </div>
          <div class="health-hero">
            <div class="health-summary-copy">
              <div class="health-score-row">
                <strong class="${score === null ? "score-none" : `score-${healthTone(score)}`}">${score ?? "—"}${score === null ? "" : "<small>/100</small>"}</strong>
                <span class="health-weight-badge">证据权重 ${project.healthKnownWeight}/100</span>
              </div>
              <p>${project.healthQuality === "complete" ? healthSummary(project.health) : `暂不输出总分${project.healthQuality === "stale" ? "（含旧快照）" : "（部分维度未核验）"}`}</p>
            </div>
            ${
              score === null
                ? `<div class="health-overview-bar is-unknown" role="img" aria-label="证据未完整"></div>`
                : `<div class="health-overview-bar" role="img" aria-label="维护健康分 ${score} / 100"><i class="score-bg-${healthTone(score)}" style="width:${score}%"></i></div>`
            }
          </div>
          ${trend && points ? `<div class="detail-health-trend">
            <div><span>健康分趋势</span><span class="readme-source">${escapeHTML(points[0].date)} 至 ${escapeHTML(points[points.length - 1].date)}</span></div>
            ${trend}
          </div>` : ""}
          <div class="detail-cadence-bar">
            <span>近 12 周提交节律</span>
            ${cadenceStrip(project.activity, project.commitsQuality, { width: 112, height: 22 })}
          </div>
          <div class="health-parts">${detail.healthParts.map(healthBar).join("")}</div>
        </section>

        <section class="surface-panel info-card" aria-labelledby="facts-heading">
          <div class="panel-head">
            <h2 id="facts-heading">仓库档案事实</h2>
            ${provenanceTick(project.repoQuality)}
          </div>
          <dl class="info-grid">
            ${info.map(([label, value]) => `<div><dt>${label}</dt><dd>${escapeHTML(value)}</dd></div>`).join("")}
          </dl>
          ${project.fork && (upstreamPulse || compareURL) ? `<div class="detail-upstream">${upstreamPulse}${compareURL ? externalLink(compareURL.href, "对比上游") : ""}</div>` : ""}
          ${project.homepage ? `<div class="info-homepage">${externalLink(project.homepage, "打开项目主页")}</div>` : ""}
          <div class="info-counts">
            <span>${icon("star", 13)} <b>${project.repoQuality === "confirmed" || project.repoQuality === "stale" ? project.stars : "—"}</b> Stars</span>
            <span>${icon("fork", 13)} <b>${project.repoQuality === "confirmed" || project.repoQuality === "stale" ? project.forks : "—"}</b> Forks</span>
            <span>${icon("issue", 13)} <b>${project.repoQuality === "confirmed" ? project.openIssues : "—"}</b> Issue/PR</span>
          </div>
        </section>

        <section class="surface-panel commits-card" aria-labelledby="detail-commits-heading">
          <div class="panel-head">
            <h2 id="detail-commits-heading">最近提交</h2>
            ${provenanceTick(project.commitsQuality)}
          </div>
          ${
            detail.commits.length > 0
              ? `<div class="commit-feed compact">${detail.commits
                  .slice(0, 6)
                  .map(
                    (commit) => `<a class="commit-item commit-link" href="${escapeHTML(commit.url)}" data-external>
                      <span class="commit-dot"></span>
                      <div class="commit-body">
                        <strong>${escapeHTML(truncate(commit.message, 58))}</strong>
                        <span class="commit-meta">${escapeHTML(commit.author)} · ${relativeTime(commit.date)}</span>
                      </div>
                      <code class="commit-sha">${escapeHTML(commit.sha.slice(0, 7))}</code>
                    </a>`,
                  )
                  .join("")}</div>`
              : emptyState(
                  project.commitsQuality === "unknown" ? "提交记录未核验" : "暂无提交记录",
                  project.commitsQuality === "unknown" ? "本轮未能拉取提交列表，未按零处理。" : "第一次推送后，这里会记录最近的提交。",
                )
          }
        </section>

        <section class="surface-panel releases-card" aria-labelledby="detail-releases-heading">
          <div class="panel-head">
            <h2 id="detail-releases-heading">发布版本${detail.releases.length >= 5 ? `<span class="readme-source"> · 最近 ${detail.releases.length} 个</span>` : ""}</h2>
            ${provenanceTick(project.releasesQuality ?? (detail.releases.length > 0 ? "confirmed" : "unknown"))}
          </div>
          ${
            detail.releases.length > 0
              ? `<div class="release-list">${detail.releases
                  .map(
                    (release) => `<a href="${escapeHTML(release.url)}" data-external class="release-row">
                      <span class="release-tag">${escapeHTML(release.tag)}</span>
                      <span class="release-name">${escapeHTML(release.name)}</span>
                      <small>${relativeTime(release.publishedAt)}</small>
                    </a>`,
                  )
                  .join("")}</div>`
              : `<p class="quiet-empty">${project.releasesQuality === "unknown" ? "发布列表暂未核验。" : "该仓库尚未发布 GitHub Release。"}</p>`
          }
        </section>
      </aside>
    </div>
  </div>`;
}

export function selectedAIRule(detail: ProjectDetailEx) {
  return detail.aiRules?.find((file) => file.path === state.detailAIRulePath) ?? detail.aiRules?.[0];
}

export function detailReaderHTML(detail: ProjectDetailEx): string {
  const { project, aiRules, readmeHTML, readmeNotice, readmePreviewNotice } = detail;
  const readmeAbsent = Boolean(project.readmeAbsentConfirmed);
  const rule = state.detailDocTab === "ai-rules" ? selectedAIRule(detail) : undefined;
  const originalReadme = webURL(project.url) ? externalLink(project.url, "在 GitHub 查看原文", "btn btn-ghost") : "";
  const readmeStatus = readmeAbsent ? "已核验无 README"
    : readmeNotice ? (project.hasReadme ? "保留上次快照" : "暂未读取")
    : project.hasReadme ? `${project.defaultBranch || "main"} 分支` : "暂无内容";

  return `<header class="readme-head">
    <div class="readme-head-left">
      <h2 id="readme-heading">项目说明</h2>
      ${!rule ? `<span class="readme-source">${escapeHTML(readmeStatus)}</span>` : ""}
    </div>
    ${aiRules?.length ? `<div class="segmented-control" role="group" aria-label="项目文档">
      <button type="button" class="segmented-tab" data-action="set-detail-doc-tab" data-tab="readme" aria-pressed="${!rule}">README</button>
      <button type="button" class="segmented-tab" data-action="set-detail-doc-tab" data-tab="ai-rules" aria-pressed="${Boolean(rule)}">AI 规则 (${aiRules.length})</button>
    </div>` : provenanceTick(project.readmeQuality ?? (project.hasReadme ? "confirmed" : "unknown"), readmeAbsent)}
  </header>
  ${rule ? `<div class="ai-rule-head">
    ${aiRules && aiRules.length > 1 ? `<div class="ai-rule-tabs" role="group" aria-label="AI 规则文件">${aiRules.map((file) =>
      `<button type="button" class="filter-chip ${file.path === rule.path ? "active" : ""}" data-action="select-ai-rule" data-path="${escapeHTML(file.path)}" aria-pressed="${file.path === rule.path}">${escapeHTML(file.path)}</button>`,
    ).join("")}</div>` : ""}
    <div class="ai-rule-meta"><code>${escapeHTML(rule.path)}</code><span class="readme-source">本机文件</span>
      <button class="btn btn-ghost btn-small" type="button" data-action="copy-ai-rule">${icon("copy", 14)} 复制规则</button>
    </div>
    ${rule.truncated ? `<div class="inline-warning" role="status">${icon("note", 15)}<p>文件超过 128 KiB，已截断显示前段</p></div>` : ""}
  </div>
  <div class="markdown" id="ai-rule-view"></div>` : `
    ${aiRules?.length ? `<div class="readme-provenance">${provenanceTick(project.readmeQuality ?? (project.hasReadme ? "confirmed" : "unknown"), readmeAbsent)}</div>` : ""}
    ${readmeNotice && (readmeHTML || readmePreviewNotice) ? `<div class="inline-warning" role="status">${icon("note", 15)}<p>${escapeHTML(readmeNotice)}</p></div>` : ""}
    ${readmeHTML ? `<div class="markdown" id="readme"></div>`
      : readmePreviewNotice ? emptyState("README 无法在本地安全预览", readmePreviewNotice, originalReadme)
      : readmeAbsent ? emptyState("已核验该仓库暂无 README 文件", "已通过 GitHub 目录接口确认默认分支下无 README，不会再拖累同步状态。", originalReadme)
      : emptyState(readmeNotice ? "暂未读取 README" : "暂无 README 内容", readmeNotice || "可以前往 GitHub 查看该仓库的完整文件列表。", originalReadme)}
  `}`;
}
