import { icon, type IconName } from "../icons";
import { escapeHTML, stageMeta, truncate } from "../format";
import { localStatusFor, NAV, PAGE_TITLE, readOnlyReason, state, type PageName, type Theme } from "../state";

export interface PaletteItem {
  label: string;
  hint: string;
  keywords?: string;
  icon: IconName;
  group: string;
  projectId?: number;
  run: () => void;
}

export interface PaletteCallbacks {
  navigate: (page: PageName) => void;
  openProject: (id: number) => void;
  openOnboarding: () => void;
  triggerSync: () => void;
  inspectLocal: () => void;
  autoMatchLocal: () => void;
  exportData: () => void;
  setTheme: (theme: Theme) => void;
  effectiveDark: () => boolean;
}

let currentItems: PaletteItem[] = [];
let returnFocus: HTMLElement | null = null;

function buildCandidates(cb: PaletteCallbacks): PaletteItem[] {
  const ro = Boolean(readOnlyReason());
  const actions: PaletteItem[] = [
    ...NAV.map((item) => ({
      label: `切换到${item.page === "inbox" ? PAGE_TITLE.inbox : item.label}`,
      hint: item.hint,
      icon: item.icon,
      group: "视图",
      run: () => cb.navigate(item.page),
    })),
    {
      label: "切换到节奏洞察",
      hint: "查看 12 周提交趋势、语言分布与仓库健康度统计",
      keywords: "insights stats chart 洞察 统计 趋势",
      icon: "insights",
      group: "视图",
      run: () => cb.navigate("insights"),
    },
    ...(ro
      ? []
      : [
          {
            label: "同步 GitHub 仓库",
            hint: "拉取最新元数据、README、提交与发行记录",
            keywords: "sync github refresh",
            icon: "sync" as IconName,
            group: "操作",
            run: cb.triggerSync,
          },
        ]),
    {
      label: "巡检已绑定的本地 Git 仓库",
      hint: "刷新分支名、未提交改动和领先/落后提交数",
      keywords: "git local status dirty branch",
      icon: "branch",
      group: "操作",
      run: cb.inspectLocal,
    },
    ...(state.snapshot?.canManageLocal && !ro
      ? [
          {
            label: "自动扫描匹配本地代码目录",
            hint: "选择一个代码目录，按 origin 远端自动绑定仓库",
            keywords: "local folder match scan bind",
            icon: "folder" as IconName,
            group: "操作",
            run: cb.autoMatchLocal,
          },
        ]
      : []),
    ...(state.snapshot?.settings.canConfigureToken && !ro
      ? [
          {
            label: "打开《开始使用》教程与绑定引导",
            hint: "一步步完成 GitHub 令牌登录、本地代码目录扫描与首次同步",
            keywords: "onboarding start guide tutorial login token git bind 开始使用 新手 引导 教程 登录 绑定",
            icon: "star-compass" as IconName,
            group: "引导",
            run: cb.openOnboarding,
          },
        ]
      : []),
    {
      label: "导出工作区 JSON 备份",
      hint: "保存为便携式 VibeDeck v2 备份（不含凭据和本机路径）",
      keywords: "export backup json",
      icon: "download",
      group: "操作",
      run: cb.exportData,
    },
    {
      label: cb.effectiveDark() ? "切换为暖瓷浅色主题" : "切换为黑曜石深色主题",
      hint: "主题选择会自动保存在本机",
      keywords: "theme dark light mygo",
      icon: cb.effectiveDark() ? "sun" : "moon",
      group: "外观",
      run: () => cb.setTheme(cb.effectiveDark() ? "light" : "dark"),
    },
  ];

  const projects = state.snapshot?.projects ?? [];
  const projectItems: PaletteItem[] = projects.map((project) => {
    const local = localStatusFor(project.id);
    const localTag = local?.exists && local.isGit ? ` · ${local.branch}${local.dirty ? " (有改动)" : ""}` : "";
    return {
      label: project.name,
      hint: `${project.description || project.fullName}${localTag}`,
      keywords: [
        project.fullName,
        project.language,
        stageMeta[project.stage]?.label ?? "",
        project.focus ? "聚焦 focus" : "",
        project.blocked ? `阻塞 blocked ${project.blockerNote ?? ""}` : "",
        local?.branch ?? "",
        ...project.tags,
        ...project.topics,
      ]
        .filter(Boolean)
        .join(" "),
      icon: project.focus ? "focus" : "projects",
      group: project.focus ? "聚焦项目" : "项目",
      projectId: project.id,
      run: () => cb.openProject(project.id),
    };
  });

  return [...actions, ...projectItems];
}

export function openPaletteView(paletteRoot: HTMLElement, cb: PaletteCallbacks): void {
  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  state.paletteOpen = true;
  state.paletteQuery = "";
  state.paletteIndex = 0;
  paletteRoot.innerHTML = `<div class="palette-backdrop">
    <div class="palette-dialog" role="dialog" aria-modal="true" aria-label="命令面板">
      <div class="palette-search">
        ${icon("search", 17)}
        <input id="palette-input" type="text" placeholder="搜索项目名、语言、标签、分支或命令…" autocomplete="off" spellcheck="false"/>
      </div>
      <div class="palette-list" id="palette-list"></div>
      <div class="palette-foot">
        <span><kbd>Enter</kbd> <span id="palette-enter-label">执行</span></span>
        <span><kbd>Ctrl+E</kbd> 编辑器</span>
        <span><kbd>Ctrl+T</kbd> 终端</span>
        <span><kbd>Ctrl+F</kbd> 聚焦</span>
        <span><kbd>Esc</kbd> 关闭</span>
      </div>
    </div>
  </div>`;
  renderPaletteItems(cb);
  requestAnimationFrame(() => document.querySelector<HTMLInputElement>("#palette-input")?.focus());
}

export function closePaletteView(paletteRoot: HTMLElement): void {
  state.paletteOpen = false;
  state.paletteQuery = "";
  currentItems = [];
  paletteRoot.innerHTML = "";
  if (returnFocus?.isConnected) returnFocus.focus();
  returnFocus = null;
}

export function renderPaletteItems(cb: PaletteCallbacks, preserveProject = true): void {
  const list = document.querySelector<HTMLElement>("#palette-list");
  if (!list) return;
  const focusedItem = list.contains(document.activeElement);
  const selectedProject = highlightedPaletteProjectId();
  const query = state.paletteQuery.trim().toLowerCase();
  const all = buildCandidates(cb);
  currentItems = query
    ? all
        .map((item) => {
          const labelLower = item.label.toLowerCase();
          const hintLower = item.hint.toLowerCase();
          const kwLower = (item.keywords ?? "").toLowerCase();
          const groupLower = item.group.toLowerCase();
          let rank = -1;
          if (labelLower.startsWith(query)) rank = 0;
          else if (labelLower.includes(query)) rank = 1;
          else if (hintLower.includes(query)) rank = 2;
          else if (`${kwLower} ${groupLower}`.includes(query)) rank = 3;
          return { item, rank };
        })
        .filter((entry) => entry.rank >= 0)
        .sort((a, b) => a.rank - b.rank)
        .slice(0, 12)
        .map((entry) => entry.item)
    : all.slice(0, 12);

  if (currentItems.length === 0) {
    list.innerHTML = `<div class="palette-empty">${icon("search", 20)}<p>没有找到匹配的项目或命令</p><small>可以搜索仓库名、语言、标签、阶段或分支名</small></div>`;
    syncPaletteSelection(0);
    if (focusedItem) document.querySelector<HTMLInputElement>("#palette-input")?.focus();
    return;
  }
  const selectedIndex = preserveProject && selectedProject !== undefined
    ? currentItems.findIndex((item) => item.projectId === selectedProject)
    : -1;
  if (selectedIndex >= 0) state.paletteIndex = selectedIndex;
  else if (state.paletteIndex >= currentItems.length) state.paletteIndex = 0;
  list.innerHTML = currentItems
    .map(
      (item, index) => `<button type="button" class="palette-item ${index === state.paletteIndex ? "active" : ""}" data-action="palette-item" data-index="${index}">
        <span class="palette-icon">${icon(item.icon, 15)}</span>
        <span class="palette-copy"><b>${escapeHTML(item.label)}</b><small>${escapeHTML(truncate(item.hint, 76))}</small></span>
        <span class="palette-group">${escapeHTML(item.group)}</span>
        <kbd class="palette-enter">↵</kbd>
      </button>`,
    )
    .join("");
  syncPaletteSelection(state.paletteIndex);
  if (focusedItem) list.querySelector<HTMLElement>(".palette-item.active")?.focus({ preventScroll: true });
}

export function movePaletteSelection(direction: number): void {
  if (currentItems.length === 0) return;
  const focusedItem = document.activeElement?.matches(".palette-item");
  syncPaletteSelection((state.paletteIndex + direction + currentItems.length) % currentItems.length);
  if (focusedItem) document.querySelector<HTMLElement>(".palette-item.active")?.focus({ preventScroll: true });
}

export function syncPaletteSelection(index: number): void {
  if (index < 0 || (index >= currentItems.length && index !== 0)) return;
  state.paletteIndex = index;
  const hint = document.querySelector<HTMLElement>("#palette-enter-label");
  if (hint) hint.textContent = highlightedPaletteProjectId() === undefined ? "执行" : "详情";
  const nodes = document.querySelectorAll<HTMLElement>(".palette-item");
  nodes.forEach((node, idx) => node.classList.toggle("active", idx === state.paletteIndex));
  nodes[state.paletteIndex]?.scrollIntoView({ block: "nearest" });
}

export function highlightedPaletteProjectId(): number | undefined {
  return currentItems[state.paletteIndex]?.projectId;
}

export function executePaletteItem(index: number, paletteRoot: HTMLElement): void {
  const item = currentItems[index];
  if (!item) return;
  closePaletteView(paletteRoot);
  item.run();
}
