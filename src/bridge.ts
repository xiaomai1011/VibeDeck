import {
  Service,
  events,
  type Commit,
  type ConnectionInfo,
  type DataQuality,
  type ExampleReview,
  type HealthPart,
  type LanguageStat,
  type ProjectCard,
  type ProjectDetail,
  type ProjectMetaInput,
  type Release,
  type SettingsInput,
  type SettingsView,
  type Snapshot,
  type Stage,
  type StageStat,
  type Stats,
  type SyncProgress,
  type SyncReport,
  type SyncRun,
  type TagStat,
  type TestConnectionOptions,
  type UpdateState,
  type UpdateStatus,
  type UserProfile,
} from "./mygo";

export type { AIRuleFile, ForkUpstream, HealthPoint } from "./mygo";

export {
  Service,
  events,
  type Commit,
  type ConnectionInfo,
  type DataQuality,
  type ExampleReview,
  type HealthPart,
  type LanguageStat,
  type Release,
  type SettingsInput,
  type SettingsView,
  type Stage,
  type StageStat,
  type SyncProgress,
  type SyncReport,
  type SyncRun,
  type TagStat,
  type TestConnectionOptions,
  type UpdateState,
  type UpdateStatus,
  type UserProfile,
};

export async function getUpdateStateSafe(): Promise<UpdateState | null> {
  try {
    return (await Service.getUpdateState?.()) ?? null;
  } catch {
    return null;
  }
}

export async function setUpdatePreferencesSafe(autoCheck: boolean, includePrerelease: boolean): Promise<UpdateState> {
  if (!Service.setUpdatePreferences) throw new Error("当前运行环境不支持修改更新设置。");
  return Service.setUpdatePreferences(autoCheck, includePrerelease);
}

export async function checkForUpdateSafe(): Promise<UpdateState> {
  if (!Service.checkForUpdate) throw new Error("当前运行环境不支持检查更新。");
  return Service.checkForUpdate();
}

export async function downloadAndInstallUpdateSafe(): Promise<UpdateState> {
  if (!Service.downloadAndInstallUpdate) throw new Error("当前运行环境不支持安装更新。");
  return Service.downloadAndInstallUpdate();
}

export async function relaunchForUpdateSafe(): Promise<void> {
  if (!Service.relaunchForUpdate) throw new Error("当前运行环境不支持重启应用更新。");
  return Service.relaunchForUpdate();
}

export function onUpdateStatus(listener: (state: UpdateState) => void): void {
  if (events.updateStatus?.on) {
    events.updateStatus.on(listener);
    return;
  }
  const raw = (globalThis as { mygo?: { on?: (event: string, callback: typeof listener) => void } }).mygo;
  raw?.on?.("update:status", listener);
}

export type MaintenanceStatus =
  | "active"
  | "steady"
  | "drifting"
  | "blocked"
  | "paused"
  | "archived"
  | "unknown";

export interface LocalRepoStatus {
  projectId: number;
  path: string;
  exists: boolean;
  isGit: boolean;
  branch: string;
  headSHA: string;
  detached: boolean;
  dirty: boolean;
  staged: number;
  unstaged: number;
  untracked: number;
  ahead: number;
  behind: number;
  hasUpstream: boolean;
  checkedAt: string;
  error?: string;
}

export interface LocalMatchItem {
  projectId: number;
  fullName: string;
  path: string;
}

export interface LocalCandidateOption {
  path: string;
  remote?: string;
  matchKind: "exact-duplicate" | "name-similar";
  reason: string;
}

export interface LocalUncertainMatch {
  projectId: number;
  name: string;
  fullName: string;
  reason: string;
  candidates: LocalCandidateOption[];
}

export interface LocalUnmatchedProject {
  projectId: number;
  name: string;
  fullName: string;
}

export interface LocalMatchReport {
  rootPath: string;
  searchedRoots?: string[];
  scanned: number;
  matched: number;
  skipped: number;
  matches: LocalMatchItem[];
  uncertain?: LocalUncertainMatch[];
  unmatched?: LocalUnmatchedProject[];
}

export type ProjectCardEx = ProjectCard & {
  focus?: boolean;
  blocked?: boolean;
  blockerNote?: string;
  localPath?: string;
  remoteMissing?: boolean;
  remoteNotice?: string;
  readmeQuality?: DataQuality;
  readmeAbsentConfirmed?: boolean;
  releasesQuality?: DataQuality;
  commits30?: number;
  latestRelease?: Release | null;
  maintenanceStatus?: MaintenanceStatus;
};

export type ProjectDetailEx = Omit<ProjectDetail, "project"> & {
  project: ProjectCardEx;
};

export type StatsEx = Stats & {
  focused?: number;
  blocked?: number;
  localBound?: number;
  remoteMissing?: number;
};

export type SnapshotEx = Omit<Snapshot, "projects" | "stats" | "settings"> & {
  projects: ProjectCardEx[];
  stats: StatsEx;
  settings: SettingsViewEx;
  canManageLocal?: boolean;
};

export type ProjectMetaInputEx = ProjectMetaInput & {
  focus?: boolean;
  blocked?: boolean;
  blockerNote?: string;
};

export type LocalOpenTarget = "folder" | "terminal" | "editor";
export type CloseAction = "ask" | "tray" | "exit";

export type SettingsViewEx = Omit<SettingsView, "closeAction" | "syncIntervalMinutes" | "includeOrgRepos"> & {
  closeAction?: CloseAction;
  syncIntervalMinutes?: number;
  includeOrgRepos?: boolean;
};

export type SettingsInputEx = SettingsInput & {
  syncIntervalMinutes?: number;
  includeOrgRepos?: boolean;
};

type ServiceExtensions = {
  pickLocalRepo?: (projectId: number) => Promise<ProjectDetailEx>;
  clearLocalRepo?: (projectId: number) => Promise<ProjectDetailEx>;
  autoMatchLocalRepos?: () => Promise<LocalMatchReport>;
  discoverLocalRepos?: () => Promise<LocalMatchReport>;
  bindLocalCandidate?: (projectId: number, candidatePath: string) => Promise<ProjectDetailEx>;
  inspectLocalRepos?: () => Promise<LocalRepoStatus[]>;
  openLocalTarget?: (projectId: number, target: LocalOpenTarget) => Promise<void>;
  setLocalTools?: (editor: string, terminal: string) => Promise<SettingsView>;
  setCloseAction?: (action: string) => Promise<SettingsView>;
  removeProject?: (projectId: number) => Promise<Snapshot>;
  removeMissingProjects?: () => Promise<Snapshot>;
};

const serviceExt = Service as unknown as typeof Service & ServiceExtensions;

export function hasLocalBridge(): boolean {
  return typeof serviceExt.inspectLocalRepos === "function";
}

export async function getSnapshotEx(): Promise<SnapshotEx> {
  return (await Service.getSnapshot()) as SnapshotEx;
}

export async function getProjectEx(id: number): Promise<ProjectDetailEx> {
  return (await Service.getProject(id)) as ProjectDetailEx;
}

export async function saveProjectMetaEx(input: ProjectMetaInputEx): Promise<ProjectDetailEx> {
  return (await Service.saveProjectMeta(input as ProjectMetaInput)) as ProjectDetailEx;
}

export async function inspectLocalReposSafe(): Promise<LocalRepoStatus[]> {
  if (typeof serviceExt.inspectLocalRepos !== "function") return [];
  try {
    const list = await serviceExt.inspectLocalRepos();
    return Array.isArray(list) ? list : [];
  } catch {
    return [];
  }
}

export async function pickLocalRepoSafe(projectId: number): Promise<ProjectDetailEx> {
  if (typeof serviceExt.pickLocalRepo !== "function") {
    throw new Error("当前运行环境不支持绑定本地仓库目录。");
  }
  return await serviceExt.pickLocalRepo(projectId);
}

export async function clearLocalRepoSafe(projectId: number): Promise<ProjectDetailEx> {
  if (typeof serviceExt.clearLocalRepo !== "function") {
    throw new Error("当前运行环境不支持解绑本地仓库目录。");
  }
  return await serviceExt.clearLocalRepo(projectId);
}

export async function autoMatchLocalReposSafe(): Promise<LocalMatchReport> {
  if (typeof serviceExt.autoMatchLocalRepos !== "function") {
    throw new Error("当前运行环境不支持扫描本地代码目录。");
  }
  return await serviceExt.autoMatchLocalRepos();
}

export async function discoverLocalReposSafe(): Promise<LocalMatchReport> {
  if (typeof serviceExt.discoverLocalRepos === "function") {
    return await serviceExt.discoverLocalRepos();
  }
  return await autoMatchLocalReposSafe();
}

export async function bindLocalCandidateSafe(projectId: number, candidatePath: string): Promise<ProjectDetailEx> {
  if (typeof serviceExt.bindLocalCandidate !== "function") {
    throw new Error("当前运行环境不支持确认候选目录。");
  }
  return await serviceExt.bindLocalCandidate(projectId, candidatePath);
}

export async function openLocalTargetSafe(projectId: number, target: LocalOpenTarget): Promise<void> {
  if (typeof serviceExt.openLocalTarget !== "function") {
    throw new Error("当前运行环境不支持直接打开本地目录或工具。");
  }
  await serviceExt.openLocalTarget(projectId, target);
}

export async function setLocalToolsSafe(editor: string, terminal: string): Promise<SettingsViewEx> {
  if (typeof serviceExt.setLocalTools !== "function") {
    throw new Error("当前运行环境不支持配置本地工具偏好。");
  }
  return (await serviceExt.setLocalTools(editor, terminal)) as SettingsViewEx;
}

export async function setCloseActionSafe(action: CloseAction): Promise<SettingsViewEx> {
  if (typeof serviceExt.setCloseAction === "function") {
    return (await serviceExt.setCloseAction(action)) as SettingsViewEx;
  }
  if (action === "tray" || action === "exit") {
    await Service.setCloseToTray(action === "tray");
    const snap = await getSnapshotEx();
    return snap.settings;
  }
  throw new Error("当前运行环境不支持切换关闭行为。");
}

export async function removeProjectSafe(projectId: number): Promise<SnapshotEx> {
  if (typeof serviceExt.removeProject !== "function") {
    throw new Error("当前运行环境不支持从工作区移除项目。");
  }
  return (await serviceExt.removeProject(projectId)) as SnapshotEx;
}

export async function removeMissingProjectsSafe(): Promise<SnapshotEx> {
  if (typeof serviceExt.removeMissingProjects !== "function") {
    throw new Error("当前运行环境不支持批量移除缺失项目。");
  }
  return (await serviceExt.removeMissingProjects()) as SnapshotEx;
}
