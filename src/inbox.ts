import type { LocalRepoStatus, ProjectCardEx } from "./bridge";
import { deriveMaintenanceStatus, projectPushLabel } from "./format";

export type InboxFilter = "all" | "local" | "attention" | "issues" | "dismissed";

const kinds = {
  blocked: { severity: "high", filter: "attention", label: "阻塞" },
  "local-error": { severity: "high", filter: "local", label: "目录异常" },
  "local-dirty": { severity: "high", filter: "local", label: "未提交" },
  "local-drift": { severity: "medium", filter: "local", label: "上游差异" },
  "remote-missing": { severity: "medium", filter: "attention", label: "远端缺失" },
  "open-issues": { severity: "medium", filter: "issues", label: "开放 Issue / PR" },
  "fork-behind": { severity: "low", filter: "attention", label: "上游有更新" },
  drifting: { severity: "low", filter: "attention", label: "停滞" },
} as const;

export type InboxKind = keyof typeof kinds;
const priority = Object.keys(kinds);

export interface InboxEntry {
  project: ProjectCardEx;
  kind: InboxKind;
  severity: "high" | "medium" | "low";
  filter: "local" | "attention" | "issues";
  label: string;
  reason: string;
  fingerprint: string;
}

export function deriveInboxEntries(
  projects: readonly ProjectCardEx[],
  localMap: ReadonlyMap<number, LocalRepoStatus>,
  now = new Date(),
): InboxEntry[] {
  const entries: InboxEntry[] = [];
  for (const project of projects) {
    const add = (kind: InboxKind, reason: string, fingerprint: string) => {
      entries.push({ project, kind, ...kinds[kind], reason, fingerprint: `${kind}:${fingerprint}` });
    };
    if (project.blocked) {
      add("blocked", project.blockerNote?.trim() || "已标记为阻塞状态", project.blockerNote || "1");
    }
    const local = localMap.get(project.id);
    if (local && project.localPath?.trim()) {
      if (!local.exists || !local.isGit || local.error) {
        const reason = !local.exists ? "绑定的目录不存在" : "绑定的目录不是 Git 仓库";
        add("local-error", local.error || reason, local.error || (!local.exists ? "missing" : "not-git"));
      } else if (local.dirty) {
        add(
          "local-dirty",
          `已暂存 ${local.staged} · 未暂存 ${local.unstaged} · 未跟踪 ${local.untracked}`,
          `${local.staged}:${local.unstaged}:${local.untracked}:${local.headSHA}`,
        );
      } else if (local.ahead > 0 || local.behind > 0) {
        const changes: string[] = [];
        if (local.ahead > 0) changes.push(`${local.ahead} 个提交待推送`);
        if (local.behind > 0) changes.push(`落后上游 ${local.behind} 个提交`);
        add("local-drift", changes.join(" · "), `${local.ahead}:${local.behind}:${local.headSHA}`);
      }
    }
    if (project.remoteMissing) {
      add("remote-missing", "GitHub 的完整仓库列表未返回此项目", "1");
    }
    if (!project.archived && project.stage !== "paused") {
      if (project.repoQuality === "confirmed" && project.openIssues > 0) {
        add("open-issues", `${project.openIssues} 个未关闭的 Issue / PR`, String(project.openIssues));
      }
      const upstream = project.upstream;
      if (project.fork && upstream?.quality === "confirmed" && upstream.behindBy > 0) {
        add("fork-behind", `落后上游 ${upstream.behindBy} 个提交`, `${upstream.parentFullName}:${upstream.parentBranch}:${upstream.aheadBy}:${upstream.behindBy}`);
      }
      if (!project.blocked && deriveMaintenanceStatus(project, now) === "drifting") {
        add("drifting", `近期未推进 · ${projectPushLabel(project)}`, project.pushedAt || "none");
      }
    }
  }
  return entries.sort((a, b) => priority.indexOf(a.kind) - priority.indexOf(b.kind) || a.project.id - b.project.id);
}

function storageKey(dataPath: string): string {
  return `vibedeck:inbox-dismissed:${dataPath}`;
}

function entryKey(entry: InboxEntry): string {
  return `${entry.project.id}:${entry.kind}`;
}

export function readDismissedInbox(dataPath: string): Record<string, string> {
  try {
    const parsed: unknown = JSON.parse(localStorage.getItem(storageKey(dataPath)) ?? "{}");
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
      return Object.fromEntries(Object.entries(parsed).filter(([, value]) => typeof value === "string"));
    }
  } catch {
    // A restricted renderer or invalid storage starts with an empty inbox history.
  }
  return {};
}

export function isInboxDismissed(entry: InboxEntry, dismissed: Readonly<Record<string, string>>): boolean {
  return dismissed[entryKey(entry)] === entry.fingerprint;
}

export function dismissInboxItem(dataPath: string, entry: InboxEntry): void {
  const dismissed = readDismissedInbox(dataPath);
  dismissed[entryKey(entry)] = entry.fingerprint;
  localStorage.setItem(storageKey(dataPath), JSON.stringify(dismissed));
}

export function restoreInboxItem(dataPath: string, entry: InboxEntry): void {
  const dismissed = readDismissedInbox(dataPath);
  delete dismissed[entryKey(entry)];
  localStorage.setItem(storageKey(dataPath), JSON.stringify(dismissed));
}

export function clearDismissedInbox(dataPath: string): void {
  localStorage.removeItem(storageKey(dataPath));
}
