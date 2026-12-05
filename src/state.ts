import type { LocalRepoStatus, ProjectCardEx, ProjectDetailEx, SnapshotEx, Stage, SyncProgress, UpdateState } from "./bridge";
import type { LegendFilter } from "./components/planetarium";
import type { IconName } from "./icons";
import type { InboxFilter } from "./inbox";
import { deriveMaintenanceStatus, healthScore, maintenanceMeta, projectTimestamp } from "./format";

export type PageName = "overview" | "inbox" | "projects" | "insights" | "settings";
export type Visibility = "all" | "focus" | "blocked" | "local" | "dirty" | "missing" | "public" | "private" | "fork";
export type SortKey = "pushed" | "maintenance" | "health" | "stars" | "name";
export type Theme = "auto" | "light" | "dark";
export type Tone = "default" | "error" | "success";

export type OverviewFilter = "all" | "focus" | "attention" | "local";

export interface ViewState {
  snapshot: SnapshotEx | null;
  detail: ProjectDetailEx | null;
  detailLoading: boolean;
  detailDocTab: "readme" | "ai-rules";
  detailAIRulePath: string;
  loading: boolean;
  error: string;
  page: PageName;
  detailID: number | null;
  selectedStarId: number | null;
  overviewFilter: OverviewFilter;
  inboxFilter: InboxFilter;
  legendHighlight: LegendFilter;
  query: string;
  stage: Stage | "all";
  visibility: Visibility;
  sort: SortKey;
  tag: string | null;
  sync: SyncProgress | null;
  update: UpdateState | null;
  syncing: boolean;
  localMap: Map<number, LocalRepoStatus>;
  localScanning: boolean;
  localCheckedAt: string | null;
  inlineEditId: number | null;
  insightsExcludeForks: boolean;
  dismissedTokenWarning: string;
  theme: Theme;
  paletteOpen: boolean;
  paletteQuery: string;
  paletteIndex: number;
  onboardingOpen: boolean;
  toast: { message: string; tone: Tone } | null;
}

export const THEME_KEY = "vibedeck:theme";
export const DISMISSED_TOKEN_WARNING_KEY = "vibedeck-dismissed-token-warning";
export const ONBOARDING_KEY_PREFIX = "vibedeck:onboarding:v1:";

// Insights stays reachable via Ctrl+K or #/insights.
export const NAV: Array<{ page: PageName; label: string; icon: IconName; hint: string }> = [
  { page: "overview", label: "星盘", icon: "compass", hint: "迷星叫星轨星盘与今日聚焦" },
  { page: "inbox", label: "待办", icon: "inbox", hint: "阻塞、本地未提交、Issue/PR 与停滞项目汇总" },
  { page: "projects", label: "全部", icon: "projects", hint: "完整仓库列表、搜索与筛选" },
  { page: "settings", label: "设置", icon: "settings", hint: "GitHub 账号、工具与托盘行为" },
];

export const PAGE_TITLE: Record<PageName, string> = {
  overview: "迷星星盘",
  inbox: "待办收件箱",
  projects: "全部项目",
  insights: "节奏洞察",
  settings: "设置",
};

export function readTheme(): Theme {
  try {
    const stored = localStorage.getItem(THEME_KEY);
    if (stored === "light" || stored === "dark" || stored === "auto") return stored;
  } catch {
    // Storage may be unavailable in restricted contexts.
  }
  return "auto";
}

export function readDismissedTokenWarning(): string {
  try {
    return localStorage.getItem(DISMISSED_TOKEN_WARNING_KEY) ?? "";
  } catch {
    return "";
  }
}

export function tokenWarningSignature(tokenSource: string, tokenWarning: string): string {
  return `${tokenSource}:${tokenWarning}`;
}

export function onboardingStorageKey(dataPath = ""): string {
  return `${ONBOARDING_KEY_PREFIX}${dataPath.trim().toLowerCase() || "default"}`;
}

export function hasSeenOnboarding(dataPath = ""): boolean {
  try {
    return Boolean(localStorage.getItem(onboardingStorageKey(dataPath)));
  } catch {
    return false;
  }
}

export function markOnboardingSeen(dataPath = "", reason: "completed" | "dismissed" = "dismissed"): void {
  try {
    const key = onboardingStorageKey(dataPath);
    if (reason === "dismissed" && localStorage.getItem(key) === "completed") {
      return;
    }
    localStorage.setItem(key, reason);
  } catch {
    // Storage may be unavailable in restricted contexts.
  }
}

export const state: ViewState = {
  snapshot: null,
  detail: null,
  detailLoading: false,
  detailDocTab: "readme",
  detailAIRulePath: "",
  loading: true,
  error: "",
  page: "overview",
  detailID: null,
  selectedStarId: null,
  overviewFilter: "all",
  inboxFilter: "all",
  legendHighlight: "",
  query: "",
  stage: "all",
  visibility: "all",
  sort: "pushed",
  tag: null,
  sync: null,
  update: null,
  syncing: false,
  localMap: new Map<number, LocalRepoStatus>(),
  localScanning: false,
  localCheckedAt: null,
  inlineEditId: null,
  insightsExcludeForks: false,
  dismissedTokenWarning: readDismissedTokenWarning(),
  theme: readTheme(),
  paletteOpen: false,
  paletteQuery: "",
  paletteIndex: 0,
  onboardingOpen: false,
  toast: null,
};

export function readOnlyReason(): string {
  return (state.snapshot as (SnapshotEx & { readOnlyReason?: string }) | null)?.readOnlyReason ?? "";
}

export function isSyncing(): boolean {
  return (
    state.syncing ||
    state.sync?.status === "running" ||
    state.sync?.status === "connecting" ||
    Boolean(state.snapshot?.syncRunning)
  );
}

export function localStatusFor(projectId: number): LocalRepoStatus | null {
  return state.localMap.get(projectId) ?? null;
}

export function countLocalBound(projects: ProjectCardEx[]): number {
  return projects.filter((p) => Boolean(p.localPath?.trim())).length;
}

export function countRemoteMissing(projects: ProjectCardEx[]): number {
  return projects.filter((p) => Boolean(p.remoteMissing)).length;
}

export function countLocalDirty(projects: ProjectCardEx[]): number {
  let count = 0;
  for (const p of projects) {
    const s = state.localMap.get(p.id);
    if (s && s.exists && s.isGit && (s.dirty || s.ahead > 0 || s.behind > 0)) count++;
  }
  return count;
}

export function hasActiveProjectFilters(): boolean {
  return Boolean(state.query.trim() || state.visibility !== "all" || state.stage !== "all" || state.tag !== null);
}

export function sortLabel(sort = state.sort): string {
  return {
    pushed: "最近推送",
    maintenance: "维护状态",
    health: "健康度",
    stars: "Star 数",
    name: "名称",
  }[sort];
}

export function filteredProjects(): ProjectCardEx[] {
  if (!state.snapshot) return [];
  const query = state.query.trim().toLowerCase();
  const list = state.snapshot.projects.filter((project) => {
    if (state.visibility === "focus" && !project.focus) return false;
    if (state.visibility === "blocked" && !project.blocked) return false;
    if (state.visibility === "local" && !project.localPath?.trim()) return false;
    if (state.visibility === "dirty") {
      const local = state.localMap.get(project.id);
      if (!local || !local.exists || !local.isGit || (!local.dirty && local.ahead === 0 && local.behind === 0)) {
        return false;
      }
    }
    if (state.visibility === "missing" && !project.remoteMissing) return false;
    if (state.visibility === "public" && project.private) return false;
    if (state.visibility === "private" && !project.private) return false;
    if (state.visibility === "fork" && !project.fork) return false;
    if (state.stage !== "all" && project.stage !== state.stage) return false;
    if (state.tag && !project.tags.some((tag) => tag.toLowerCase() === state.tag!.toLowerCase())) return false;
    if (!query) return true;
    const local = state.localMap.get(project.id);
    const haystack = [
      project.name,
      project.fullName,
      project.description,
      project.language,
      project.notes,
      project.nextStep,
      project.blockerNote ?? "",
      local?.branch ?? "",
      ...project.tags,
      ...project.topics,
    ]
      .join(" ")
      .toLowerCase();
    return haystack.includes(query);
  });
  return [...list].sort((a, b) => {
    if (Boolean(a.focus) !== Boolean(b.focus)) return a.focus ? -1 : 1;
    switch (state.sort) {
      case "maintenance": {
        const ra = maintenanceMeta[deriveMaintenanceStatus(a)].rank;
        const rb = maintenanceMeta[deriveMaintenanceStatus(b)].rank;
        return ra - rb || (projectTimestamp(b.pushedAt) ?? 0) - (projectTimestamp(a.pushedAt) ?? 0);
      }
      case "health":
        return (healthScore(b) ?? -1) - (healthScore(a) ?? -1) || a.name.localeCompare(b.name, "zh-CN");
      case "stars":
        return b.stars - a.stars || a.name.localeCompare(b.name, "zh-CN");
      case "name":
        return a.name.localeCompare(b.name, "zh-CN");
      default:
        return (projectTimestamp(b.pushedAt) ?? 0) - (projectTimestamp(a.pushedAt) ?? 0);
    }
  });
}

export function projectsCountText(): string {
  const total = state.snapshot?.projects.length ?? 0;
  const shown = filteredProjects().length;
  return shown === total ? `共 ${total} 个项目` : `筛选结果 ${shown} / ${total} 个项目`;
}

export interface FocusSlotItem {
  project: ProjectCardEx;
  explicit: boolean;
}

export function focusQueueProjects(projects: ProjectCardEx[]): FocusSlotItem[] {
  const explicit = projects.filter((p) => Boolean(p.focus)).slice(0, 3);
  const chosenIds = new Set(explicit.map((p) => p.id));
  const result: FocusSlotItem[] = explicit.map((project) => ({ project, explicit: true }));
  if (result.length >= 3) return result;

  const candidates = projects
    .filter((p) => !chosenIds.has(p.id) && !p.archived && p.stage !== "paused")
    .sort((a, b) => {
      const aDirty = Number(Boolean(state.localMap.get(a.id)?.dirty));
      const bDirty = Number(Boolean(state.localMap.get(b.id)?.dirty));
      if (aDirty !== bDirty) return bDirty - aDirty;
      if (Boolean(a.blocked) !== Boolean(b.blocked)) return a.blocked ? -1 : 1;
      const aNext = Number(Boolean(a.nextStep.trim()));
      const bNext = Number(Boolean(b.nextStep.trim()));
      if (aNext !== bNext) return bNext - aNext;
      return (projectTimestamp(b.pushedAt) ?? 0) - (projectTimestamp(a.pushedAt) ?? 0);
    });

  for (const project of candidates) {
    if (result.length >= 3) break;
    result.push({ project, explicit: false });
  }
  return result;
}
