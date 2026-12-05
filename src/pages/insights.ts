import type { LanguageStat, ProjectCardEx, Stage, StageStat, TagStat } from "../bridge";
import { icon } from "../icons";
import {
  attentionReason,
  escapeHTML,
  healthScore,
  healthTone,
  projectTimestamp,
  stageMeta,
} from "../format";
import {
  celestialRepoGlyph,
  emptyState,
  healthTrendDelta,
  languageSpectrum,
  maintenanceBadge,
  noticeHTML,
  rhythmChart,
} from "../components/charts";
import { countLocalBound, countLocalDirty, localStatusFor, state } from "../state";
import { loadingPage } from "./states";

function computeLanguages(projects: ProjectCardEx[]): LanguageStat[] {
  const counts = new Map<string, number>();
  const bytes = new Map<string, number>();
  for (const project of projects) {
    const name = project.language || "未标注";
    counts.set(name, (counts.get(name) ?? 0) + 1);
    if (project.language) {
      bytes.set(name, (bytes.get(name) ?? 0) + (project.languages?.[project.language] ?? 0));
    }
  }
  const denom = Math.max(1, projects.length);
  return Array.from(counts.entries())
    .map(([name, count]) => ({
      name,
      bytes: bytes.get(name) ?? 0,
      count,
      percent: (count / denom) * 100,
    }))
    .sort((a, b) => b.count - a.count || b.bytes - a.bytes || a.name.localeCompare(b.name, "zh-CN"));
}

function computeStages(projects: ProjectCardEx[]): StageStat[] {
  const counts = new Map<Stage, number>();
  for (const project of projects) {
    counts.set(project.stage, (counts.get(project.stage) ?? 0) + 1);
  }
  return (Object.keys(stageMeta) as Stage[]).map((stage) => ({
    stage,
    count: counts.get(stage) ?? 0,
  }));
}

function computeTags(projects: ProjectCardEx[]): TagStat[] {
  const counts = new Map<string, number>();
  for (const project of projects) {
    for (const tag of project.tags) {
      counts.set(tag, (counts.get(tag) ?? 0) + 1);
    }
  }
  return Array.from(counts.entries())
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name, "zh-CN"))
    .slice(0, 12);
}

export function insightsPage(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return loadingPage();

  const allProjects = snapshot.projects;
  const hasForks = allProjects.some((project) => project.fork);
  const excludeForks = hasForks && state.insightsExcludeForks;
  const projects = excludeForks ? allProjects.filter((project) => !project.fork) : allProjects;

  const ranking = projects
    .filter((project) => project.healthQuality === "complete")
    .sort((a, b) => b.health - a.health);
  const healthEvaluated = ranking.length;
  const avgHealth =
    healthEvaluated > 0
      ? Math.floor((ranking.reduce((sum, project) => sum + project.health, 0) + Math.floor(healthEvaluated / 2)) / healthEvaluated)
      : 0;

  const now = new Date();
  let activityEvaluated = 0;
  let active30 = 0;
  for (const project of projects) {
    if (project.repoQuality === "confirmed") {
      const pushed = projectTimestamp(project.pushedAt, now);
      if (pushed !== null) {
        activityEvaluated++;
        const days = Math.floor((now.getTime() - pushed) / 86_400_000);
        if (days <= 30) active30++;
      }
    }
  }

  const verifiedActivity = projects.filter((project) => project.commitsQuality === "confirmed");
  const attention = projects
    .filter((project) => project.blocked || project.needsAttention)
    .sort((a, b) => {
      if (Boolean(a.blocked) !== Boolean(b.blocked)) return a.blocked ? -1 : 1;
      return (healthScore(a) ?? 101) - (healthScore(b) ?? 101);
    });
  const totals = Array.from({ length: 12 }, (_, index) =>
    verifiedActivity.reduce((sum, project) => sum + (project.activity[index] ?? 0), 0),
  );
  const totalCommits12w = totals.reduce((sum, v) => sum + v, 0);
  const documented = projects.filter((p) => p.hasReadme && p.description).length;
  const localBound = countLocalBound(projects);
  const localDirty = countLocalDirty(projects);
  const languages = computeLanguages(projects);
  const stages = computeStages(projects);
  const tags = computeTags(projects);

  const hasForkCommits =
    !excludeForks &&
    verifiedActivity.some((project) => project.fork && project.activity.reduce((sum, v) => sum + v, 0) > 0);
  const rhythmMeta = verifiedActivity.length
    ? excludeForks
      ? `合计 ${totalCommits12w} 次 · 仅自建 · 周一起算`
      : hasForkCommits
        ? `合计 ${totalCommits12w} 次 · 含 Fork · 周一起算`
        : `合计 ${totalCommits12w} 次 · 周一起算`
    : "暂未核验";

  return `<div class="page insights-page">
    <header class="desk-head">
      <div class="desk-head-copy">
        <h1>节奏洞察</h1>
        <p class="desk-sub">仅使用已核验的提交、推送与文档证据统计，未知字段从不伪装为零。</p>
      </div>
      <div class="desk-head-actions">
        ${
          hasForks
            ? `<div class="segmented segmented-compact" role="group" aria-label="统计仓库范围">
                <button class="${!excludeForks ? "active" : ""}" type="button" data-action="set-insights-forks" data-exclude="0" aria-pressed="${!excludeForks}">全部仓库</button>
                <button class="${excludeForks ? "active" : ""}" type="button" data-action="set-insights-forks" data-exclude="1" aria-pressed="${excludeForks}">不含 Fork</button>
              </div>`
            : ""
        }
        <button class="btn btn-ghost" type="button" data-action="go-projects">${icon("projects", 15)} 全部项目</button>
      </div>
    </header>

    ${noticeHTML(snapshot)}

    <section class="pulse-ledger" aria-label="洞察核心指标">
      <div class="pulse-cell">
        <span class="pulse-label">完整评估均值</span>
        <strong class="pulse-val">${healthEvaluated ? `${avgHealth}<small>/100</small>` : "—"}</strong>
        <span class="pulse-note">${healthEvaluated} / ${projects.length} 个项目有完整证据</span>
      </div>
      <div class="pulse-cell">
        <span class="pulse-label">12 周已核验提交</span>
        <strong class="pulse-val">${verifiedActivity.length ? String(totalCommits12w) : "—"}</strong>
        <span class="pulse-note">${verifiedActivity.length ? `来自 ${verifiedActivity.length} 个已核验仓库` : "暂无已核验提交"}</span>
      </div>
      <div class="pulse-cell">
        <span class="pulse-label">近 30 天有推送</span>
        <strong class="pulse-val">${activityEvaluated ? `${active30}<small>/${activityEvaluated}</small>` : "—"}</strong>
        <span class="pulse-note">${activityEvaluated ? `推送时间已核验（共 ${projects.length} 个）` : "暂无已核验推送时间"}</span>
      </div>
      <div class="pulse-cell">
        <span class="pulse-label">文档与本地覆盖</span>
        <strong class="pulse-val">${documented}<small>/${projects.length}</small></strong>
        <span class="pulse-note">有简介和 README · 本地已绑 ${localBound}/${projects.length}${localDirty > 0 ? `（${localDirty} 待处理）` : ""}</span>
      </div>
    </section>

    <div class="insight-grid">
      <section class="surface-panel insight-rhythm" aria-labelledby="ins-rhythm">
        <div class="panel-head">
          <h2 id="ins-rhythm">迷跡波 · 近 12 周提交节奏</h2>
          <span class="panel-meta">${rhythmMeta}</span>
        </div>
        ${
          verifiedActivity.length
            ? rhythmChart(verifiedActivity, totals)
            : emptyState("暂无已核验提交记录", "执行一次 GitHub 同步后将按本地周一对齐展示 12 周提交节奏。")
        }
      </section>

      <section class="surface-panel insight-language" aria-labelledby="ins-lang">
        <div class="panel-head">
          <h2 id="ins-lang">主语言分布</h2>
          <span class="panel-meta">${languages.length} 种</span>
        </div>
        ${
          languages.length
            ? languageSpectrum(languages, projects.length)
            : emptyState("暂无语言数据", "同步 GitHub 后按各仓库主语言统计。")
        }
      </section>

      <section class="surface-panel insight-ranking" aria-labelledby="ins-rank">
        <div class="panel-head">
          <h2 id="ins-rank">维护健康排行</h2>
          <span class="panel-meta">仅计完整核验</span>
        </div>
        <div class="ranking-list">
          ${
            ranking.length === 0
              ? emptyState("暂无完整评估项目", "仓库四项明细全部核验后进入排行。")
              : ranking
                  .map(
                    (project, index) => `<button class="ranking-row" type="button" data-action="open-project" data-id="${project.id}">
                      <span class="rank">${String(index + 1).padStart(2, "0")}</span>
                      <span class="ranking-name"><b>${escapeHTML(project.name)}</b><small>${escapeHTML(project.language || "未标注")}</small></span>
                      <span class="ranking-bar"><i class="score-bg-${healthTone(project.health)}" style="width:${project.health}%"></i></span>
                      <span class="ranking-result"><b class="ranking-score score-${healthTone(project.health)}">${project.health}</b>${healthTrendDelta(project.healthDelta, project.healthDeltaKnown)}</span>
                    </button>`,
                  )
                  .join("")
          }
        </div>
      </section>

      <section class="surface-panel insight-stages" aria-labelledby="ins-stage">
        <div class="panel-head">
          <h2 id="ins-stage">生命周期阶段分布</h2>
          <span class="panel-meta">点击直达筛选</span>
        </div>
        <div class="stage-rows">
          ${(Object.entries(stageMeta) as Array<[Stage, (typeof stageMeta)[Stage]]>)
            .map(([stage, meta]) => {
              const count = stages.find((item) => item.stage === stage)?.count ?? 0;
              const percent = projects.length ? Math.round((count / projects.length) * 100) : 0;
              return `<button class="stage-row-btn" type="button" data-action="filter-stage" data-stage="${stage}">
                <span class="stage-dot stage-${meta.tone}"></span>
                <span class="stage-row-name">${meta.label}</span>
                <span class="stage-row-bar"><i class="stage-${meta.tone}" style="width:${percent}%"></i></span>
                <b class="stage-row-count">${count}</b>
              </button>`;
            })
            .join("")}
        </div>
      </section>

      <section class="surface-panel insight-tags" aria-labelledby="ins-tags">
        <div class="panel-head">
          <h2 id="ins-tags">常用标签索引</h2>
          <span class="panel-meta">${tags.length} 个</span>
        </div>
        <div class="tag-cloud">
          ${
            tags.length
              ? tags
                  .map(
                    (tag) =>
                      `<button type="button" class="tag-chip" data-action="filter-tag" data-tag="${escapeHTML(tag.name)}">#${escapeHTML(tag.name)}<b>${tag.count}</b></button>`,
                  )
                  .join("")
              : emptyState("还没有标签", "在任意项目详情页的「整理与决策」中添加标签即可分组。")
          }
        </div>
      </section>

      <section class="surface-panel insight-attention" aria-labelledby="ins-attention">
        <div class="panel-head">
          <h2 id="ins-attention">优先照顾清单</h2>
          <span class="count-pill ${attention.length > 0 ? "is-warm" : ""}">${attention.length}</span>
        </div>
        ${
          attention.length
            ? `<div class="ledger-list">${attention
                .slice(0, 6)
                .map((project) => {
                  const score = healthScore(project);
                  return `<div class="ledger-row ${project.blocked ? "is-blocked-row" : ""}">
                    <span class="row-glyph-slot">${celestialRepoGlyph(project, localStatusFor(project.id), { size: 24 })}</span>
                    <div class="ledger-copy">
                      <button class="ledger-title-btn" type="button" data-action="open-project" data-id="${project.id}">${escapeHTML(project.name)}</button>
                      <p class="ledger-reason">${escapeHTML(attentionReason(project))}</p>
                    </div>
                    <div class="ledger-right">
                      ${maintenanceBadge(project)}
                      <span class="ledger-score ${project.healthQuality === "complete" && score !== null ? `score-${healthTone(score)}` : ""}">${project.healthQuality === "complete" && score !== null ? score : "—"}</span>
                    </div>
                  </div>`;
                })
                .join("")}</div>`
            : `<div class="all-clear">${icon("check", 16)}<span>所有活跃仓库都在正常节奏上。</span></div>`
        }
      </section>
    </div>
  </div>`;
}
