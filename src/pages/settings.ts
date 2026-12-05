import type { SettingsViewEx, SnapshotEx, UpdateStatus } from "../bridge";
import { icon, mygoFiveMarks } from "../icons";
import { escapeHTML, relativeTime, shortDate, syncAttemptLabel } from "../format";
import { avatarHTML, externalLink, noticeHTML } from "../components/charts";
import {
  countLocalBound,
  countLocalDirty,
  isSyncing,
  readOnlyReason,
  state,
  tokenWarningSignature,
  type Theme,
} from "../state";
import { loadingPage } from "./states";

export function renderTokenWarningHTML(settings: SettingsViewEx): string {
  if (!settings.tokenWarning) return "";
  if (settings.tokenInvalid) {
    return `<div class="inline-warning token-warning-box" role="status">${icon("alert", 15)}<p>${escapeHTML(settings.tokenWarning)}</p></div>`;
  }
  const sig = tokenWarningSignature(settings.tokenSource, settings.tokenWarning);
  if (state.dismissedTokenWarning === sig) {
    return `<p class="field-note token-warning-collapsed">已收起 ${escapeHTML(settings.tokenSource)} 权限提醒 · <button class="text-btn" type="button" data-action="restore-token-warning">展开查看</button></p>`;
  }
  return `<div class="inline-warning token-warning-box">${icon("alert", 15)}<p>${escapeHTML(settings.tokenWarning)}</p><button class="text-btn token-warning-dismiss" type="button" data-action="dismiss-token-warning">收起</button></div>`;
}

export function renderSettingsSyncPanel(snapshot: SnapshotEx): string {
  const syncing = isSyncing();
  const disabled = syncing || readOnlyReason() ? "disabled" : "";
  const progress = state.sync;
  const coverage = progress?.report?.run.coverage ?? snapshot.lastSyncStatus;
  return `<section class="surface-panel sync-card" aria-labelledby="set-sync">
    <div class="panel-head">
      <h2 id="set-sync">同步与工作区备份</h2>
      <span class="status-dot dot-${coverage === "failed" ? "error" : "ok"}"></span>
    </div>
    <dl class="settings-list">
      <div><dt>最近同步尝试</dt><dd>${escapeHTML(syncAttemptLabel(snapshot, progress))}</dd></div>
      <div><dt>上次完整核验</dt><dd>${snapshot.lastSync ? `${relativeTime(snapshot.lastSync)} · ${shortDate(snapshot.lastSync)}` : "尚无完整核验记录"}</dd></div>
      <div><dt>本地数据目录</dt><dd class="path-cell"><code>${escapeHTML(snapshot.dataPath)}</code><button class="icon-btn" type="button" data-action="copy-path" title="复制数据路径" aria-label="复制数据路径">${icon("copy", 14)}</button></dd></div>
    </dl>
    ${snapshot.lastSyncError ? `<div class="inline-warning">${icon("alert", 15)}<p>${escapeHTML(snapshot.lastSyncError)}</p></div>` : ""}
    <div class="sync-actions">
      <button class="btn btn-primary" type="button" data-action="sync" ${disabled}>${icon("sync", 15)} ${syncing ? "同步中…" : "立即同步"}</button>
      <button class="btn btn-ghost" type="button" data-action="export">${icon("download", 15)} 导出 JSON</button>
      ${snapshot.canImport ? `<button class="btn btn-ghost" type="button" data-action="import-workspace" ${disabled}>${icon("upload", 15)} 导入 JSON</button>` : ""}
    </div>
    <p class="field-note">导出仅包含项目与策展记录，不含凭据和本机目录路径。导入仅接受 VibeDeck v2 导出，确认后先自动备份再整体替换。</p>
  </section>`;
}

const releasesURL = "https://github.com/xiaomai1011/VibeDeck/releases";

export function renderUpdateCard(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return "";
  const u = state.update;
  const version = u?.currentVersion || snapshot.appVersion;
  const status = u?.status ?? "idle";
  const percent = Math.round(Math.min(100, Math.max(0, u?.percent ?? 0)));
  const busy = status === "checking" || status === "downloading";
  const ro = Boolean(readOnlyReason());
  const labels: Record<UpdateStatus, string> = {
    idle: u?.lastCheckedAt ? "已是最新" : u?.canCheck ? "尚未检查" : "无法检查",
    checking: "检查中…",
    available: `发现 v${u?.availableVersion ?? ""}`,
    downloading: `下载并验签 ${percent}%`,
    ready: "已就绪 · 待重启",
    error: "检查失败",
  };
  const showRelease = u?.availableVersion && (status === "available" || status === "downloading" || status === "ready");
  const displayTime = u?.lastCheckedAt ? new Date(u.lastCheckedAt).toLocaleString("zh-CN", { hour12: false }) : "尚未检查";
  const downloadedMB = ((u?.downloadedBytes ?? 0) / (1024 * 1024)).toFixed(1);
  const totalMB = u?.totalBytes ? ` / ${(u.totalBytes / (1024 * 1024)).toFixed(1)}` : "";
  const disablePreferences = ro || !u?.canCheck;

  return `<section class="surface-panel update-card" id="set-update" aria-labelledby="set-update-title">
    <div class="panel-head">
      <h2 id="set-update-title">应用版本与自动更新</h2>
      <span class="version-chip">v${escapeHTML(version)}</span>
    </div>
    <div class="update-meta">
      <span class="update-status" data-update-status="${status}" ${status === "downloading" ? "" : 'role="status"'}>${escapeHTML(labels[status])}</span>
      <span class="field-note">上次检查 · ${escapeHTML(displayTime)}</span>
    </div>
    <div class="check-grid">
      <label class="check-field"><input type="checkbox" name="autoCheckUpdates" ${(u?.autoCheck ?? snapshot.settings.autoCheckUpdates) ? "checked" : ""} ${disablePreferences ? "disabled" : ""}/><span>启动应用时自动检查更新</span></label>
      <label class="check-field"><input type="checkbox" name="updateIncludePrerelease" ${(u?.includePrerelease ?? snapshot.settings.updateIncludePrerelease) ? "checked" : ""} ${disablePreferences ? "disabled" : ""}/><span>接收预发布版本（Preview）</span></label>
    </div>
    ${showRelease ? `<div class="update-release-box">
      <div class="update-meta"><strong>v${escapeHTML(u.availableVersion ?? "")}</strong>${u.publishedAt ? `<span class="field-note">${escapeHTML(shortDate(u.publishedAt))}</span>` : ""}</div>
      ${u.releaseNotes ? `<div class="update-notes" tabindex="0" role="region" aria-label="更新说明">${escapeHTML(u.releaseNotes)}</div>` : ""}
      ${status === "downloading" ? `<div class="update-progress-track" role="progressbar" aria-label="更新下载进度" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${percent}"><div class="update-progress-fill" style="width:${percent}%"></div></div>
      <span class="field-note">${downloadedMB}${totalMB} MB</span>` : ""}
    </div>` : ""}
    ${u?.error ? `<div class="inline-warning" role="status">${icon("alert", 15)}<p>${escapeHTML(u.error)}</p></div>` : ""}
    ${!u?.canSelfUpdate ? `<p class="field-note">${escapeHTML(u?.disabledReason || "当前运行环境无法检查或安装更新。")}</p>` : ""}
    <div class="sync-actions">
      <button class="btn btn-ghost" type="button" data-action="check-update" ${!u?.canCheck || busy ? "disabled" : ""}>检查更新</button>
      ${status === "available" && u?.canSelfUpdate ? `
        <button class="btn btn-primary" type="button" data-action="install-and-relaunch">一键更新并重启</button>
        <button class="btn btn-ghost" type="button" data-action="download-update">仅下载更新</button>` : ""}
      ${status === "ready" ? `<button class="btn btn-primary" type="button" data-action="relaunch-update">立即重启生效</button>` : ""}
      ${externalLink(u?.releaseURL || releasesURL, "查看 Releases")}
    </div>
  </section>`;
}

export function settingsPage(): string {
  const snapshot = state.snapshot;
  if (!snapshot) return loadingPage();

  const settings = snapshot.settings;
  const user = snapshot.user;
  const ro = Boolean(readOnlyReason());
  const tokenActive = settings.tokenHint !== "";
  const tokenState = tokenActive ? `${settings.tokenSource} ${settings.tokenHint}` : "未配置 Token";
  const tokenStatus = settings.tokenInvalid ? "需要重新授权" : settings.tokenValid ? "已验证" : "待验证";
  const showConsent = settings.canConfigureToken;
  const verified = settings.accountState === "bound";
  const hasOwnerHint = ["legacy-confirmable", "legacy-recoverable", "import-pending"].includes(settings.accountState);
  const localBound = countLocalBound(snapshot.projects);
  const localDirty = countLocalDirty(snapshot.projects);
  const localIssues = snapshot.projects.filter((p) => {
    if (!p.localPath?.trim()) return false;
    const s = state.localMap.get(p.id);
    return Boolean(s && (!s.exists || !s.isGit || s.error));
  }).length;

  const ownerNotice = verified
    ? `<p class="field-note">此工作区已绑定到 <code>@${escapeHTML(settings.accountLogin)}</code>。</p>`
    : hasOwnerHint
      ? `<div class="legacy-confirm-box" id="legacy-confirm-box">
          <label class="check-field"><input type="checkbox" name="confirmLegacyOwner"/><span>我确认此工作区属于 @${escapeHTML(settings.accountLogin)}</span></label>
          <p class="field-note">${
            settings.accountState === "legacy-recoverable"
              ? `原归属线索为 @${escapeHTML(settings.accountLogin)}。请恢复该用户名并勾选确认。`
              : "这是旧工作区留下的归属线索，请先核对。"
          }保存时会向 GitHub 验证账号身份。</p>
        </div>`
      : settings.accountState === "legacy-unknown"
        ? `<div class="inline-warning" role="status">${icon("alert", 15)}<p>无法确认已有项目的账号归属。你可以继续浏览或导出原件；如需连接新账号，请使用独立数据目录。</p></div>`
        : settings.accountState === "historical-review"
          ? `<p class="field-note">连接 GitHub 前，请先核对下方历史项目来源。</p>`
          : "";

  const profileTitle = verified
    ? user.name || user.login
    : settings.username
      ? `@${settings.username}`
      : snapshot.exampleMode
        ? "内置演示工作区"
        : "尚未连接 GitHub";
  const profileStatus = verified
    ? user.bio || "未填写个人简介。"
    : settings.username
      ? "已设为同步目标，账号尚未核验。"
      : "填写你的 GitHub 用户名后即可核验并同步仓库。";

  const reviews = snapshot.exampleReviews ?? [];
  const themes: Array<[Theme, string]> = [
    ["auto", "跟随系统"],
    ["light", "碧天浅色"],
    ["dark", "天文馆深色"],
  ];
  const editorOptions: Array<[string, string]> = [
    ["auto", "自动探测（推荐）"],
    ["code", "VS Code (code)"],
    ["cursor", "Cursor (cursor)"],
    ["windsurf", "Windsurf (windsurf)"],
    ["antigravity", "Antigravity (antigravity)"],
    ["trae", "Trae (trae)"],
  ];
  const terminalOptions: Array<[string, string]> = [
    ["auto", "自动探测（推荐）"],
    ["wt", "Windows Terminal (wt.exe)"],
    ["pwsh", "PowerShell 7 (pwsh.exe)"],
    ["powershell", "Windows PowerShell"],
    ["cmd", "命令提示符 (cmd.exe)"],
  ];
  const currentEditor = settings.preferredEditor || "auto";
  const currentTerminal = settings.preferredTerminal || "auto";
  const currentCloseAction =
    (settings as { closeAction?: string }).closeAction || (settings.closeToTray ? "tray" : "exit");
  const closeActions: Array<["tray" | "ask" | "exit", string]> = [
    ["tray", "收进系统托盘"],
    ["ask", "每次关闭询问"],
    ["exit", "直接退出程序"],
  ];

  return `<div class="page settings-page">
    <header class="desk-head">
      <div class="desk-head-copy">
        <h1>同步与设置</h1>
        <p class="desk-sub">项目数据保存在本机 JSON，GitHub 令牌仅存入操作系统凭据库，绝不写入工作区文件。</p>
      </div>
      ${
        settings.canConfigureToken && !ro
          ? `<div class="desk-head-actions">
              <button class="btn btn-ghost" type="button" data-action="open-onboarding">${icon("star-compass", 15)} 开始使用教程</button>
            </div>`
          : ""
      }
    </header>

    ${noticeHTML(snapshot, { onSettings: true })}

    <div class="settings-grid">
      <div class="settings-col">
        <section class="surface-panel profile-card" aria-labelledby="set-account">
          <div class="profile-main">
            ${avatarHTML(user, 56)}
            <div class="profile-copy">
              <h2 id="set-account">${escapeHTML(profileTitle)}</h2>
              <p class="profile-bio">${escapeHTML(profileStatus)}</p>
            </div>
          </div>
          <div class="profile-stats">
            <div><b>${verified ? user.publicRepos : "—"}</b><span>公开仓库</span></div>
            <div><b>${verified ? user.privateRepos : "—"}</b><span>私有仓库</span></div>
            <div><b>${snapshot.stats.repoMetricsCount > 0 ? snapshot.stats.stars : "—"}</b><span>已核验标星</span></div>
            <div><b>${snapshot.stats.total}</b><span>工作区仓库</span></div>
          </div>
          <div class="profile-links">
            ${verified ? externalLink(`https://github.com/${encodeURIComponent(user.login)}`, `github.com/${user.login}`) : "<span>账号未核验</span>"}
            <span aria-hidden="true">·</span>
            <span>${tokenActive ? tokenStatus : "未启用令牌"}</span>
          </div>
        </section>

        <section class="surface-panel local-settings-card" aria-labelledby="set-local">
          <div class="panel-head">
            <h2 id="set-local">本地 Git 仓库绑定</h2>
            <span class="panel-meta">已绑定 ${localBound}/${snapshot.stats.total}</span>
          </div>
          <p class="field-note">选择一个本机代码总目录，VibeDeck 会只读扫描两层子目录的 <code>origin</code> 远端地址，自动为尚未绑定的仓库建立关联（不覆盖已有绑定，导出备份时自动剥离本机路径）。</p>
          <dl class="settings-list">
            <div><dt>当前绑定数</dt><dd>${localBound} 个仓库${localBound > 0 ? `（${localDirty} 个含未提交改动或待同步分支${localIssues > 0 ? `，${localIssues} 个目录异常` : ""}）` : ""}</dd></div>
            <div><dt>上次本地巡检</dt><dd>${state.localCheckedAt ? relativeTime(state.localCheckedAt) : "尚未巡检"}</dd></div>
          </dl>
          ${
            snapshot.canManageLocal
              ? `<div class="local-tools-grid">
                  <label class="field">
                    <span>默认编辑器</span>
                    <div class="field-select-wrap">
                      <select id="preferred-editor" data-local-tool="editor" ${ro ? "disabled" : ""}>
                        ${editorOptions
                          .map(([val, label]) => `<option value="${val}" ${currentEditor === val ? "selected" : ""}>${label}</option>`)
                          .join("")}
                      </select>
                      ${icon("down", 14)}
                    </div>
                  </label>
                  <label class="field">
                    <span>默认终端</span>
                    <div class="field-select-wrap">
                      <select id="preferred-terminal" data-local-tool="terminal" ${ro ? "disabled" : ""}>
                        ${terminalOptions
                          .map(([val, label]) => `<option value="${val}" ${currentTerminal === val ? "selected" : ""}>${label}</option>`)
                          .join("")}
                      </select>
                      ${icon("down", 14)}
                    </div>
                  </label>
                </div>`
              : ""
          }
          <div class="sync-actions">
            ${
              snapshot.canManageLocal
                ? `<button class="btn btn-primary" type="button" data-action="auto-match-local" ${ro ? "disabled" : ""}>${icon("folder", 15)} 扫描并自动匹配目录</button>`
                : `<span class="field-note">仅桌面原生模式支持本地目录选择与启动。</span>`
            }
            ${
              localBound > 0
                ? `<button class="btn btn-ghost" type="button" data-action="inspect-local" ${state.localScanning ? "disabled" : ""}>${icon("branch", 15)} ${state.localScanning ? "巡检中…" : "立即巡检本地 Git"}</button>`
                : ""
            }
          </div>
        </section>

        <section class="surface-panel theme-card" aria-labelledby="set-appearance">
          <div class="panel-head">
            <h2 id="set-appearance">${settings.canCloseToTray ? "外观与窗口行为" : "外观主题"}</h2>
          </div>
          <div class="segmented" role="group" aria-label="界面主题">
            ${themes
              .map(
                ([value, label]) =>
                  `<button class="${state.theme === value ? "active" : ""}" type="button" data-action="set-theme" data-theme-choice="${value}" aria-pressed="${state.theme === value}">${
                    value === "dark" ? icon("moon", 14) : value === "light" ? icon("sun", 14) : icon("laptop", 14)
                  } ${label}</button>`,
              )
              .join("")}
          </div>
          <p class="field-note">可自动跟随系统深浅色，也可固定为「碧天浅色」或「天文馆深色」配色。</p>
          ${
            settings.canCloseToTray
              ? `<div class="window-preference">
                  <span class="window-pref-label">点击窗口关闭按钮时</span>
                  <div class="segmented" role="group" aria-label="关闭窗口行为">
                    ${closeActions
                      .map(
                        ([value, label]) =>
                          `<button class="${currentCloseAction === value ? "active" : ""}" type="button" data-action="set-close-action" data-close-action="${value}" aria-pressed="${currentCloseAction === value}" ${ro ? "disabled" : ""}>${label}</button>`,
                      )
                      .join("")}
                  </div>
                  <label class="visually-hidden"><input type="checkbox" id="close-to-tray" tabindex="-1" aria-describedby="close-to-tray-note"/><span>关闭窗口时自动收进系统托盘</span></label>
                  <p id="close-to-tray-note" class="field-note">${ro ? "工作区处于只读状态，暂时无法更改此设置。" : "选择「收进系统托盘」后关闭窗口会在右下角常驻图标，单击恢复、右键可切换方式或退出；选择「每次关闭询问」可按次决定。"}</p>
                </div>`
              : ""
          }
        </section>

        <section class="surface-panel about-card" aria-labelledby="set-about">
          <div class="panel-head">
            <h2 id="set-about">关于 VibeDeck ${mygoFiveMarks()}</h2>
            <span class="version-chip">v${escapeHTML(snapshot.appVersion)}</span>
          </div>
          <p class="about-copy">本地优先的个人 GitHub 项目指挥台，致敬《BanG Dream! It's MyGO!!!!!》与 MyGo 桌面框架——迷子でもいい、前へ進め，让每个暂停或推进中的项目都能找到下一手。</p>
          <div class="about-meta">
            <span>${icon("laptop", 14)} Go + MyGo WebView2</span>
            <span>${icon("note", 14)} JSON v2 原子存储</span>
            <span>${icon("github", 14)} MIT License</span>
          </div>
          <div class="member-palette-row" aria-label="MyGO!!!!! 五人色彩图例">
            <span class="member-chip"><i style="background:var(--mygo-tomori)"></i>灯 · 开发中</span>
            <span class="member-chip"><i style="background:var(--mygo-anon)"></i>爱音 · 阻塞/脏改动</span>
            <span class="member-chip"><i style="background:var(--mygo-rana)"></i>乐奈 · 已发布/核验</span>
            <span class="member-chip"><i style="background:var(--mygo-soyo)"></i>爽世 · 原型/旧快照</span>
            <span class="member-chip"><i style="background:var(--mygo-taki)"></i>立希 · 维护/私有</span>
          </div>
        </section>
      </div>

      <div class="settings-col">
        <section class="surface-panel form-card" aria-labelledby="set-conn">
          <div class="panel-head">
            <h2 id="set-conn">GitHub 连接与凭据</h2>
            <span class="token-badge ${tokenActive ? "saved" : ""}">${icon("key", 13)} ${escapeHTML(settings.tokenSource)}</span>
          </div>
          <form id="settings-form">
            <label class="field">
              <span>GitHub 用户名</span>
              <input name="username" type="text" value="${escapeHTML(settings.username)}" placeholder="your-github-login" autocomplete="username" spellcheck="false"/>
            </label>
            ${ownerNotice}

            ${
              settings.canConfigureToken
                ? `<label class="field">
                    <span>个人访问令牌 <small>可选，存入系统凭据</small></span>
                    <div class="input-action">
                      <input name="token" id="token-input" type="password" placeholder="${tokenActive ? "留空则保留当前令牌" : "github_pat_…"}" autocomplete="off" spellcheck="false"/>
                      <button class="btn btn-ghost btn-small" type="button" data-action="test-connection">测试连接</button>
                    </div>
                    <small class="field-note">${tokenActive ? `${escapeHTML(tokenState)} · ${tokenStatus}` : "未配置令牌时仅同步公开仓库（60 次/小时速率限制）。"}</small>
                  </label>
                  <p class="field-note">${externalLink("https://github.com/settings/personal-access-tokens/new", "创建细粒度令牌")}，授予所选仓库的 Metadata 与 Contents 只读权限即可。</p>
                  ${settings.tokenInvalid ? `<div class="inline-warning" role="status">${icon("alert", 15)}<p>GitHub 已拒绝当前令牌，请更新令牌并保存后再同步。</p></div>` : ""}
                  ${settings.tokenWarning ? `<div id="token-warning-slot">${renderTokenWarningHTML(settings)}</div>` : ""}
                  ${
                    showConsent
                      ? `<label class="check-field"><input type="checkbox" name="allowExternalToken" ${settings.allowExternalToken ? "checked" : ""}/><span>允许使用 GitHub 通用环境变量或 GitHub CLI 的令牌</span></label>
                         <p class="field-note">${
                           settings.allowExternalToken
                             ? "取消勾选并保存可停用外部来源；应用自有系统凭据始终优先。"
                             : settings.tokenConsentSource
                               ? `检测到本机存在 ${escapeHTML(settings.tokenConsentSource)}，勾选并保存后才会启用。`
                               : "外部通用令牌权限可能较宽，请确认后再启用。"
                         }</p>`
                      : ""
                  }
                  ${
                    settings.tokenExternal && settings.tokenSource === "VIBEDECK_GITHUB_TOKEN"
                      ? `<p class="field-note">当前来自专用环境变量 VIBEDECK_GITHUB_TOKEN，移除该变量并重启即可停用。</p>`
                      : ""
                  }`
                : `<p class="field-note">当前处于离线预览模式，使用内置演示数据。</p>`
            }

            <div id="connection-result" aria-live="polite"></div>

            <div class="check-grid">
              <label class="check-field"><input type="checkbox" name="includeForks" ${settings.includeForks ? "checked" : ""}/><span>同步时包含 Fork 仓库</span></label>
              <label class="check-field"><input type="checkbox" name="syncOnStart" ${settings.syncOnStart ? "checked" : ""}/><span>启动应用时自动同步</span></label>
              <label class="check-field"><input type="checkbox" name="includeOrgRepos" ${settings.includeOrgRepos ? "checked" : ""}/><span>同步组织与协作者仓库（需配置 Token）</span></label>
            </div>
            <label class="field">
              <span>后台自动同步频率</span>
              <select name="syncIntervalMinutes">
                ${[
                  [0, "仅手动 / 启动时（关闭）"],
                  [15, "每 15 分钟"],
                  [30, "每 30 分钟"],
                  [60, "每 1 小时"],
                  [180, "每 3 小时"],
                ].map(([minutes, label]) => `<option value="${minutes}" ${(settings.syncIntervalMinutes ?? 0) === minutes ? "selected" : ""}>${label}</option>`).join("")}
              </select>
            </label>

            <div class="form-actions">
              <button class="btn btn-primary" type="submit">保存设置</button>
              ${
                settings.canConfigureToken && (settings.tokenSaved || tokenActive)
                  ? `<button class="text-btn danger" type="button" data-action="clear-token">停用此工作区的 Token</button>`
                  : ""
              }
            </div>
          </form>
        </section>

        ${renderSettingsSyncPanel(snapshot)}

        ${renderUpdateCard()}

        ${
          reviews.length
            ? `<section class="surface-panel review-card" aria-labelledby="example-review-title">
                <div class="panel-head"><h2 id="example-review-title">核对历史项目来源</h2></div>
                <p class="field-note">以下记录与历史内置示例相似，也可能是你的真实项目。不确定时请选择「保留为项目」。</p>
                <ul class="historical-review-list">
                  ${reviews
                    .map(
                      (review) => `<li>
                        <strong>${escapeHTML(review.fullName)}</strong>
                        <div class="project-draft-actions">
                          <button class="btn btn-ghost btn-small" type="button" data-action="keep-historical-example" data-id="${review.id}" ${ro ? "disabled" : ""}>保留为项目</button>
                          <button class="btn btn-ghost btn-small" type="button" data-action="confirm-historical-example" data-id="${review.id}" ${ro ? "disabled" : ""}>确认是示例</button>
                        </div>
                      </li>`,
                    )
                    .join("")}
                </ul>
              </section>`
            : ""
        }
      </div>
    </div>
  </div>`;
}
