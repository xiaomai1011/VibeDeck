import { icon, mygoCompassEmblem } from "../icons";
import { escapeHTML } from "../format";

export function loadingPage(): string {
  return `<div class="page loading-page">
    <div class="skeleton skeleton-title"></div>
    <div class="skeleton skeleton-sub"></div>
    <div class="skeleton-strip">
      <div class="skeleton skeleton-cell"></div>
      <div class="skeleton skeleton-cell"></div>
      <div class="skeleton skeleton-cell"></div>
      <div class="skeleton skeleton-cell"></div>
    </div>
    <div class="skeleton-dock">
      <div class="skeleton skeleton-card"></div>
      <div class="skeleton skeleton-card"></div>
      <div class="skeleton skeleton-card"></div>
    </div>
    <div class="skeleton skeleton-block"></div>
  </div>`;
}

export function detailSkeleton(): string {
  return `<div class="page detail-page">
    <div class="skeleton skeleton-back"></div>
    <div class="detail-head-skel">
      <div class="skeleton skeleton-avatar"></div>
      <div class="skeleton-head-lines">
        <div class="skeleton skeleton-title"></div>
        <div class="skeleton skeleton-sub"></div>
      </div>
    </div>
    <div class="detail-grid">
      <div class="skeleton skeleton-readme"></div>
      <div class="detail-side">
        <div class="skeleton skeleton-card"></div>
        <div class="skeleton skeleton-card"></div>
      </div>
    </div>
  </div>`;
}

export function errorPage(message: string, back = false): string {
  const canRestore = /工作区无法读取|无法打开工作区|vibedeck\.json/.test(message);
  return `<div class="page error-page">
    <div class="error-mark">${icon("alert", 26)}</div>
    <h1>暂时无法读取工作区</h1>
    <p class="error-copy">${escapeHTML(message)}</p>
    <div class="error-actions">
      <button class="btn btn-primary" type="button" data-action="retry">重新读取</button>
      ${canRestore ? `<button class="btn btn-ghost" type="button" data-action="restore-last-good">恢复上次完整备份</button>` : ""}
      ${back ? `<button class="btn btn-ghost" type="button" data-action="back">返回项目列表</button>` : ""}
    </div>
  </div>`;
}

export function emptyWorkspacePage(): string {
  return `<section class="empty-page">
    <div class="empty-mark">${mygoCompassEmblem(48)}</div>
    <h1>工作区暂无仓库记录</h1>
    <p class="error-copy">前往设置绑定你的 GitHub 账号并执行一次同步，所有仓库、README 与迷跡波提交节奏会立刻汇总到这里。</p>
    <div class="error-actions">
      <button class="btn btn-primary" type="button" data-action="sync">${icon("sync", 15)} 立即同步 GitHub</button>
      <button class="btn btn-ghost" type="button" data-action="go-settings">${icon("settings", 15)} 前往设置</button>
    </div>
  </section>`;
}
