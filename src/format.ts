import type {
  LocalRepoStatus,
  MaintenanceStatus,
  ProjectCardEx,
  ProjectDetailEx,
  SnapshotEx,
  Stage,
  SyncProgress,
} from "./bridge";

export const stageMeta: Record<Stage, { label: string; short: string; tone: string; description: string }> = {
  idea: { label: "构想", short: "构想", tone: "slate", description: "记录方案，尚未开工" },
  prototype: { label: "原型", short: "原型", tone: "amber", description: "快速验证核心方向" },
  building: { label: "开发中", short: "开发", tone: "teal", description: "正在推进主要功能" },
  released: { label: "已发布", short: "发布", tone: "emerald", description: "已交付可用版本" },
  maintaining: { label: "维护中", short: "维护", tone: "ocean", description: "稳定迭代与缺陷修复" },
  paused: { label: "已暂停", short: "暂停", tone: "muted", description: "阶段性搁置，留档备查" },
};

export const maintenanceMeta: Record<MaintenanceStatus, { label: string; tone: string; rank: number }> = {
  blocked: { label: "阻塞", tone: "coral", rank: 0 },
  active: { label: "活跃", tone: "teal", rank: 1 },
  steady: { label: "平稳", tone: "emerald", rank: 2 },
  drifting: { label: "久未推送", tone: "amber", rank: 3 },
  paused: { label: "暂停", tone: "muted", rank: 4 },
  archived: { label: "已归档", tone: "archived", rank: 5 },
  unknown: { label: "状态未知", tone: "unknown", rank: 6 },
};

export function escapeHTML(value: string): string {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

export function healthTone(score: number): string {
  if (score >= 85) return "a";
  if (score >= 70) return "b";
  if (score >= 55) return "c";
  if (score >= 40) return "d";
  return "e";
}

export function languageColor(name: string): string {
  const colors: Record<string, string> = {
    Go: "#0e8ea8",
    TypeScript: "#2969b0",
    JavaScript: "#b8961f",
    Python: "#3c77a8",
    Rust: "#b96a45",
    HTML: "#c84b2c",
    CSS: "#6c54a8",
    SCSS: "#a8467a",
    Shell: "#4d8a3f",
    PowerShell: "#3d6a9c",
    "C++": "#bf3f69",
    C: "#5c6870",
    "C#": "#247a37",
    Java: "#9c621b",
    Ruby: "#b5332d",
    PHP: "#5d6fa8",
    Swift: "#cc4e35",
    Kotlin: "#7e5cc4",
    Vue: "#2f9468",
    Svelte: "#cc441b",
    Dart: "#0f8c85",
    "Jupyter Notebook": "#b8581c",
    Dockerfile: "#3f6370",
    Makefile: "#5a7a3e",
    Lua: "#4d5da6",
    Nix: "#5c64b5",
    Haskell: "#5b4d82",
    Zig: "#c47539",
    MDX: "#2c3a42",
    未标注: "#7c8d93",
  };
  if (colors[name]) return colors[name];
  let hash = 0;
  for (const char of name) hash = (hash * 31 + char.codePointAt(0)!) % 360;
  return `hsl(${hash} 42% 42%)`;
}

export function monogram(name: string): string {
  const cleaned = name.replace(/^demo[-_]/i, "");
  const parts = cleaned.split(/[-_.\s]+/).filter(Boolean);
  if (parts.length === 0) return "··";
  if (parts.length === 1) {
    return Array.from(parts[0]!).slice(0, 2).join("").toUpperCase();
  }
  return parts
    .slice(0, 2)
    .map((part) => Array.from(part)[0] ?? "")
    .join("")
    .toUpperCase();
}

const HAS_LATIN = /[A-Za-z]/;
const HAS_CJK = /[\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff]/;

function latinWordInitials(word: string): string {
  const subParts = word.split(/[-_.]+/).filter(Boolean);
  if (subParts.length > 1) {
    return (Array.from(subParts[0]!)[0]! + Array.from(subParts[1]!)[0]!).toUpperCase();
  }
  const camelParts = word.match(/[A-Z][a-z0-9]*|[a-z0-9]+/g);
  if (camelParts && camelParts.length > 1) {
    return (camelParts[0]![0]! + camelParts[1]![0]!).toUpperCase();
  }
  return Array.from(word).slice(0, 2).join("").toUpperCase();
}

export function initials(name: string): string {
  const trimmed = name.trim();
  if (!trimmed) return "VD";
  const parts = trimmed.split(/\s+/).filter(Boolean);
  if (parts.length > 1) {
    const first = parts[0]!;
    const second = parts[1]!;
    const firstLatin = HAS_LATIN.test(first) && !HAS_CJK.test(first);
    const secondLatin = HAS_LATIN.test(second) && !HAS_CJK.test(second);
    const firstCjk = HAS_CJK.test(first) && !HAS_LATIN.test(first);
    const secondCjk = HAS_CJK.test(second) && !HAS_LATIN.test(second);

    if (firstLatin && secondLatin) {
      return (Array.from(first)[0]! + Array.from(second)[0]!).toUpperCase();
    }
    if (firstCjk && secondCjk) {
      return (Array.from(first)[0]! + Array.from(second)[0]!).toUpperCase();
    }
    if (firstLatin && Array.from(first).length > 1) {
      return latinWordInitials(first);
    }
    if (firstCjk && Array.from(first).length > 1) {
      return Array.from(first).slice(0, 2).join("");
    }
    return (Array.from(first)[0]! + Array.from(second)[0]!).toUpperCase();
  }
  const only = parts[0]!;
  if (HAS_LATIN.test(only) && !HAS_CJK.test(only)) {
    return latinWordInitials(only);
  }
  return Array.from(only).slice(0, 2).join("").toUpperCase();
}

export function relativeTime(iso: string | null | undefined, now = new Date()): string {
  if (!iso) return "尚未记录";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "时间未知";
  const diff = now.getTime() - date.getTime();
  const future = diff < -60_000;
  const abs = Math.abs(diff);
  const minute = 60_000;
  const hour = 60 * minute;
  const day = 24 * hour;
  const suffix = future ? "后" : "前";
  if (abs < minute) return future ? "马上" : "刚刚";
  if (abs < hour) return `${Math.round(abs / minute)} 分钟${suffix}`;
  if (abs < day) return `${Math.round(abs / hour)} 小时${suffix}`;
  if (abs < 2 * day) return future ? "明天" : "昨天";
  if (abs < 7 * day) return `${Math.round(abs / day)} 天${suffix}`;
  if (abs < 30 * day) return `${Math.round(abs / (7 * day))} 周${suffix}`;
  if (abs < 365 * day) return `${Math.round(abs / (30 * day))} 个月${suffix}`;
  return `${(abs / (365 * day)).toFixed(1)} 年${suffix}`;
}

export function longDate(date = new Date()): string {
  return new Intl.DateTimeFormat("zh-CN", { month: "long", day: "numeric", weekday: "long" }).format(date);
}

export function shortDate(iso: string): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "—";
  return new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit" }).format(date);
}

export function formatNumber(value: number): string {
  if (value >= 10_000) return `${(value / 1000).toFixed(value >= 100_000 ? 0 : 1)}k`;
  return new Intl.NumberFormat("zh-CN").format(value);
}

export function formatBytes(kb: number): string {
  if (kb >= 1024 * 1024) return `${(kb / (1024 * 1024)).toFixed(1)} GB`;
  if (kb >= 1024) return `${(kb / 1024).toFixed(1)} MB`;
  return `${Math.max(1, Math.round(kb))} KB`;
}

export function truncate(text: string, max: number): string {
  const chars = Array.from(text);
  return chars.length > max ? `${chars.slice(0, max).join("")}…` : text;
}

export function projectTimestamp(iso: string, now = new Date()): number | null {
  const value = Date.parse(iso);
  return Number.isFinite(value) && value > 0 && value <= now.getTime() ? value : null;
}

export function projectPushLabel(p: ProjectCardEx, includeStale = true): string {
  if ((p.repoQuality !== "confirmed" && p.repoQuality !== "stale") || projectTimestamp(p.pushedAt) === null) {
    return "推送时间未知";
  }
  return `${relativeTime(p.pushedAt)}推送${includeStale && p.repoQuality === "stale" ? " · 旧快照" : ""}`;
}

export function deriveMaintenanceStatus(p: ProjectCardEx, now = new Date()): MaintenanceStatus {
  if (p.maintenanceStatus && p.maintenanceStatus in maintenanceMeta) {
    return p.maintenanceStatus;
  }
  if (p.archived) return "archived";
  if (p.blocked) return "blocked";
  if (p.stage === "paused") return "paused";
  const pushed = p.repoQuality === "confirmed" ? projectTimestamp(p.pushedAt, now) : null;
  const recentCommits = p.commitsQuality === "confirmed" ? (p.commits30 ?? (p.activity.slice(-4).reduce((a, b) => a + b, 0))) : 0;
  if (pushed !== null) {
    const days = Math.floor((now.getTime() - pushed) / 86_400_000);
    if (days <= 30 || recentCommits > 0) return "active";
    if (days <= 90) return "steady";
    return "drifting";
  }
  if (recentCommits > 0) return "active";
  return "unknown";
}

export function attentionReason(p: ProjectCardEx): string {
  if (p.blocked) {
    return p.blockerNote?.trim() ? `阻塞：${p.blockerNote.trim()}` : "已标记阻塞，等待处理";
  }
  const now = new Date();
  const value = projectTimestamp(p.pushedAt, now);
  if (p.repoQuality === "confirmed" && value !== null) {
    const days = Math.floor((now.getTime() - value) / 86_400_000);
    if (days > 60) return `已 ${days} 天未推送更新`;
  }
  if (p.healthQuality === "complete" && p.health < 60) {
    return `综合维护分 ${p.health}，建议补齐文档或下一步`;
  }
  return "建议确认项目近况";
}

export function healthScore(p: ProjectCardEx): number | null {
  return p.healthQuality === "complete" ? p.health : null;
}

export function healthLabel(p: ProjectCardEx): string {
  switch (p.healthQuality) {
    case "complete":
      return `${p.healthGrade} 级`;
    case "partial":
      return "部分核验";
    case "stale":
      return p.healthGrade ? `${p.healthGrade} 级 · 旧快照` : "旧快照";
    default:
      return "未测绘";
  }
}

export function healthSummary(score: number): string {
  if (score >= 85) return "节奏与文档完整度都很稳健，保持推进即可。";
  if (score >= 70) return "整体运行良好，补齐少量说明或发布节奏会更扎实。";
  if (score >= 55) return "仍在推进，但近期活跃度或文档覆盖偏弱。";
  if (score >= 40) return "需要一次整理：写清下一步，或确认是否暂停。";
  return "长期静默，建议决定重启、暂停或归档。";
}

export function syncStatusText(status: string): string {
  switch (status) {
    case "complete":
      return "完整核验";
    case "partial":
      return "部分核验";
    case "failed":
      return "同步失败";
    case "cancelled":
      return "同步已取消";
    case "legacy":
      return "旧版记录（未经核验）";
    case "seed":
      return "内置演示工作区";
    default:
      return "尚未同步";
  }
}

export function lastSyncLabel(snapshot: SnapshotEx, liveSync: SyncProgress | null): string {
  const status = liveSync?.report?.run.coverage ?? snapshot.lastSyncStatus;
  if (snapshot.exampleMode && status === "seed") return "示例数据 · 可连接 GitHub";
  if (status === "complete" && snapshot.lastSync) return `已核验 · ${relativeTime(snapshot.lastSync)}`;
  return syncStatusText(status);
}

export function syncAttemptLabel(snapshot: SnapshotEx, liveSync: SyncProgress | null): string {
  const run = liveSync?.report?.run ?? snapshot.lastSyncRun;
  const label = syncStatusText(run?.coverage ?? snapshot.lastSyncStatus);
  if (!run) return label;
  const totalFields = (run.verifiedFields ?? 0) + (run.failedFields ?? 0);
  const counts = run.read ? ` · 已核验 ${run.verifiedFields ?? 0}/${totalFields} 项明细` : "";
  return `${label} · ${relativeTime(run.endedAt)}${counts}`;
}

export function deltaLabel(now: number, before: number): string {
  if (before === 0 && now === 0) return "";
  if (before === 0) return " · 本周新开张";
  const diff = now - before;
  if (diff === 0) return " · 与上周持平";
  return ` · 较上周 ${diff > 0 ? "+" : ""}${diff}`;
}

export function messageOf(error: unknown): string {
  if (error instanceof Error) return error.message;
  if (typeof error === "string") return error;
  if (error && typeof error === "object" && "message" in error) {
    return String((error as { message: unknown }).message);
  }
  return "发生了一个未知错误";
}

export function formatLocalChangeSummary(status: LocalRepoStatus): string {
  const parts: string[] = [];
  const modified = status.staged + status.unstaged;
  if (modified > 0) parts.push(`+${modified}M`);
  if (status.untracked > 0) parts.push(`+${status.untracked}?`);
  if (status.ahead > 0) parts.push(`↑${status.ahead}`);
  if (status.behind > 0) parts.push(`↓${status.behind}`);
  return parts.length > 0 ? parts.join(" ") : "干净";
}

export function buildAIContextMarkdown(detail: ProjectDetailEx, local: LocalRepoStatus | null): string {
  const p = detail.project;
  const lines: string[] = [
    `# 项目上下文：${p.fullName}`,
    "",
    `- **阶段**：${stageMeta[p.stage]?.label ?? p.stage}${p.focus ? " · 今日聚焦" : ""}${p.blocked ? " · 阻塞" : ""}${p.archived ? " · 已归档" : ""}`,
    `- **维护态**：${maintenanceMeta[deriveMaintenanceStatus(p)].label}`,
    `- **主语言**：${p.language || "未标注"} · 默认分支 \`${p.defaultBranch || "main"}\``,
    `- **仓库地址**：${p.url}`,
  ];
  if (p.description) lines.push(`- **简介**：${p.description}`);
  if (p.nextStep.trim()) lines.push(`- **下一步计划**：${p.nextStep.trim()}`);
  if (p.blocked && p.blockerNote?.trim()) lines.push(`- **当前阻塞**：${p.blockerNote.trim()}`);
  if (p.tags.length > 0) lines.push(`- **标签**：${p.tags.join(", ")}`);
  if (p.localPath) {
    const gitSummary = local
      ? !local.exists
        ? "路径不存在"
        : !local.isGit
          ? "非 Git 目录"
          : `${local.detached ? `detached@${local.headSHA.slice(0, 7)}` : local.branch} (${formatLocalChangeSummary(local)})`
      : "未巡检";
    lines.push(`- **本地目录**：\`${p.localPath}\` · Git: ${gitSummary}`);
  }
  if (p.notes.trim()) {
    lines.push("", "## 个人备注", p.notes.trim());
  }
  if (detail.commits.length > 0) {
    lines.push("", "## 最近提交");
    for (const commit of detail.commits.slice(0, 5)) {
      lines.push(`- \`${commit.sha.slice(0, 7)}\` ${commit.message} (${shortDate(commit.date)})`);
    }
  }
  if (detail.releases.length > 0) {
    lines.push("", "## 近期发布");
    for (const rel of detail.releases.slice(0, 3)) {
      lines.push(`- \`${rel.tag}\` ${rel.name} (${shortDate(rel.publishedAt)})`);
    }
  }
  return lines.join("\n");
}
