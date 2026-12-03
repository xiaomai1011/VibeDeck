import type { ConnectionInfo, LocalMatchReport, SettingsInput, SnapshotEx, SyncProgress, TestConnectionOptions } from "../bridge";
import { icon, mygoCompassEmblem, mygoFiveMarks } from "../icons";
import { escapeHTML, messageOf } from "../format";
import { avatarHTML, externalLink } from "./charts";
import { countLocalBound, isSyncing, readOnlyReason, state } from "../state";

export type OnboardingStep = 1 | 2 | 3;
export type OnboardingAuthMethod = "cli" | "pat";

export interface OnboardingCallbacks {
  getSnapshot: () => SnapshotEx | null;
  testConnection: (username: string, token: string, options?: TestConnectionOptions) => Promise<ConnectionInfo>;
  saveSettings: (input: SettingsInput) => Promise<void>;
  setLocalTools: (editor: string, terminal: string) => Promise<void>;
  autoMatchLocal: () => Promise<LocalMatchReport | null>;
  triggerSync: () => Promise<{ ok: boolean; error?: string }>;
  copyText: (text: string, successMessage: string) => Promise<void>;
  markSeen: (reason: "completed" | "dismissed") => void;
  onClose: () => void;
  navigateOverview: () => void;
}

interface OnboardingDraft {
  step: OnboardingStep;
  authMethod: OnboardingAuthMethod;
  username: string;
  token: string;
  allowExternalToken: boolean;
  confirmLegacyOwner: boolean;
  includeForks: boolean;
  syncOnStart: boolean;
  testing: boolean;
  testResult: ConnectionInfo | null;
  testError: string;
  saving: boolean;
  saveError: string;
  savedNow: boolean;
  matchingLocal: boolean;
  matchReport: LocalMatchReport | null;
  matchError: string;
  syncingInWizard: boolean;
  syncFinished: boolean;
  syncError: string;
}

let draft: OnboardingDraft | null = null;
let returnFocus: HTMLElement | null = null;
let activeRoot: HTMLElement | null = null;
let activeCb: OnboardingCallbacks | null = null;
let testSeq = 0;

const EDITOR_OPTIONS: Array<[string, string]> = [
  ["auto", "自动探测（推荐）"],
  ["code", "VS Code (code)"],
  ["cursor", "Cursor (cursor)"],
  ["windsurf", "Windsurf (windsurf)"],
  ["antigravity", "Antigravity (antigravity)"],
  ["trae", "Trae (trae)"],
];

const TERMINAL_OPTIONS: Array<[string, string]> = [
  ["auto", "自动探测（推荐）"],
  ["wt", "Windows Terminal (wt.exe)"],
  ["pwsh", "PowerShell 7 (pwsh.exe)"],
  ["powershell", "Windows PowerShell"],
  ["cmd", "命令提示符 (cmd.exe)"],
];

export function shouldAutoOpenOnboarding(snapshot: SnapshotEx | null, hasSeen: boolean): boolean {
  if (!snapshot || hasSeen) return false;
  if (readOnlyReason() || !snapshot.settings.canConfigureToken) return false;
  const accountState = snapshot.settings.accountState;
  return (
    accountState === "unbound" ||
    accountState === "legacy-confirmable" ||
    accountState === "legacy-recoverable" ||
    accountState === "import-pending"
  );
}

function createInitialDraft(snapshot: SnapshotEx | null, initialStep?: OnboardingStep): OnboardingDraft {
  const settings = snapshot?.settings;
  const hasCLIHint =
    settings?.tokenSource === "GitHub CLI" || settings?.tokenConsentSource === "GitHub CLI";
  const hasSavedKeychain = Boolean(settings?.tokenSaved && settings?.tokenSource === "系统凭据");
  const authMethod: OnboardingAuthMethod = hasSavedKeychain && !hasCLIHint ? "pat" : "cli";
  const isLegacyRecoverable = settings?.accountState === "legacy-recoverable";
  const initialUsername = isLegacyRecoverable
    ? settings?.accountLogin || settings?.username || ""
    : settings?.username || settings?.accountLogin || "";
  return {
    step: initialStep ?? 1,
    authMethod,
    username: initialUsername,
    token: "",
    // Never auto-opt-in to external credentials without explicit user consent.
    allowExternalToken: Boolean(settings?.allowExternalToken),
    confirmLegacyOwner: false,
    includeForks: settings?.includeForks ?? true,
    syncOnStart: settings?.syncOnStart ?? true,
    testing: false,
    testResult: null,
    testError: "",
    saving: false,
    saveError: "",
    savedNow: false,
    matchingLocal: false,
    matchReport: null,
    matchError: "",
    syncingInWizard: false,
    syncFinished: false,
    syncError: "",
  };
}

export function openOnboardingView(
  root: HTMLElement,
  cb: OnboardingCallbacks,
  initialStep?: OnboardingStep,
): void {
  if (!state.onboardingOpen) {
    returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  }
  activeRoot = root;
  activeCb = cb;
  state.onboardingOpen = true;
  testSeq++;
  draft = createInitialDraft(cb.getSnapshot(), initialStep);
  renderOnboarding("#ob-username");
}

export function closeOnboardingView(reason: "completed" | "dismissed"): void {
  if (!state.onboardingOpen) return;
  testSeq++;
  activeCb?.markSeen(reason);
  state.onboardingOpen = false;
  draft = null;
  if (activeRoot) activeRoot.innerHTML = "";
  const cb = activeCb;
  activeRoot = null;
  activeCb = null;
  cb?.onClose();
  const focusTarget =
    (returnFocus?.isConnected ? returnFocus : null) ??
    document.querySelector<HTMLElement>('[data-action="open-onboarding"]') ??
    document.querySelector<HTMLElement>(".top-nav-link.active") ??
    document.querySelector<HTMLElement>("#main");
  returnFocus = null;
  focusTarget?.focus();
}

export function syncOnboardingProgress(progress: SyncProgress | null): void {
  if (!state.onboardingOpen || !draft || !activeRoot || draft.step !== 3) return;
  const slot = activeRoot.querySelector<HTMLElement>("#ob-sync-progress");
  if (!slot) return;
  slot.innerHTML = renderSyncProgressStrip(progress);
}

export function refreshOnboardingAfterSync(): void {
  if (!state.onboardingOpen || !draft || !activeRoot) return;
  if (!draft.syncingInWizard) renderOnboarding();
}

export function handleOnboardingKeydown(event: KeyboardEvent): boolean {
  if (!state.onboardingOpen || !activeRoot) return false;
  if (event.key === "Escape") {
    event.preventDefault();
    if (!draft?.saving && !draft?.syncingInWizard) {
      closeOnboardingView("dismissed");
    }
    return true;
  }
  if (event.key === "Tab") {
    const focusables = Array.from(
      activeRoot.querySelectorAll<HTMLElement>(
        'button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    ).filter((el) => el.offsetParent !== null);
    if (focusables.length === 0) {
      event.preventDefault();
      return true;
    }
    const first = focusables[0];
    const last = focusables[focusables.length - 1];
    const current = document.activeElement as HTMLElement | null;
    if (event.shiftKey) {
      if (!current || current === first || !activeRoot.contains(current)) {
        event.preventDefault();
        last.focus();
      }
    } else if (!current || current === last || !activeRoot.contains(current)) {
      event.preventDefault();
      first.focus();
    }
    return true;
  }
  return false;
}

export function handleOnboardingClick(target: HTMLElement): boolean {
  if (!state.onboardingOpen || !draft || !activeCb) return false;
  if (target.classList.contains("ob-backdrop")) {
    if (!draft.saving && !draft.syncingInWizard) {
      closeOnboardingView("dismissed");
    }
    return true;
  }
  const actionEl = target.closest<HTMLElement>("[data-ob-action]");
  if (!actionEl) return false;
  const action = actionEl.dataset.obAction;
  const busy = draft.saving || draft.syncingInWizard;
  switch (action) {
    case "close":
    case "skip":
      if (!busy) closeOnboardingView("dismissed");
      return true;
    case "goto-step": {
      const nextStep = Number(actionEl.dataset.step) as OnboardingStep;
      if ((nextStep === 1 || nextStep === 2 || nextStep === 3) && !busy && !draft.testing) {
        draft.step = nextStep;
        draft.saveError = "";
        renderOnboarding(defaultFocusForStep(nextStep));
      }
      return true;
    }
    case "auth-method": {
      const method = actionEl.dataset.method as OnboardingAuthMethod | undefined;
      if ((method === "cli" || method === "pat") && !busy && !draft.testing) {
        if (method === "cli") draft.token = "";
        draft.authMethod = method;
        testSeq++;
        draft.testResult = null;
        draft.testError = "";
        draft.saveError = "";
        renderOnboarding(`[data-ob-action="auth-method"][data-method="${method}"]`);
      }
      return true;
    }
    case "copy-cmd": {
      const cmd = actionEl.dataset.cmd ?? "";
      if (cmd) void activeCb.copyText(cmd, "命令已复制到剪贴板");
      return true;
    }
    case "test-connection":
      void runWizardTestConnection();
      return true;
    case "step1-next":
      void runStep1SaveAndNext();
      return true;
    case "step2-prev":
      if (!busy) {
        draft.step = 1;
        renderOnboarding(defaultFocusForStep(1));
      }
      return true;
    case "step2-next":
      if (!busy) {
        draft.step = 3;
        renderOnboarding(defaultFocusForStep(3));
      }
      return true;
    case "step3-prev":
      if (!busy) {
        draft.step = 2;
        renderOnboarding(defaultFocusForStep(2));
      }
      return true;
    case "auto-match-local":
      void runWizardAutoMatch();
      return true;
    case "finish-sync":
      void runWizardFinishSync();
      return true;
    case "finish-enter": {
      const cb = activeCb;
      const ready = canStartSync(cb.getSnapshot());
      closeOnboardingView(ready ? "completed" : "dismissed");
      cb.navigateOverview();
      return true;
    }
    default:
      return false;
  }
}

export function handleOnboardingInput(target: HTMLElement): boolean {
  if (!state.onboardingOpen || !draft) return false;
  if (!(target instanceof HTMLInputElement)) return false;
  if (!target.closest(".ob-dialog")) return false;
  switch (target.name) {
    case "obUsername":
      draft.username = target.value;
      draft.saveError = "";
      return true;
    case "obToken":
      draft.token = target.value;
      draft.saveError = "";
      return true;
    default:
      return false;
  }
}

export function handleOnboardingChange(target: HTMLElement): boolean {
  if (!state.onboardingOpen || !draft || !activeCb) return false;
  if (target instanceof HTMLInputElement && target.closest(".ob-dialog")) {
    if (target.name === "obAllowExternal") {
      draft.allowExternalToken = target.checked;
      draft.saveError = "";
      return true;
    }
    if (target.name === "obConfirmLegacy") {
      draft.confirmLegacyOwner = target.checked;
      draft.saveError = "";
      return true;
    }
    if (target.name === "obIncludeForks") {
      draft.includeForks = target.checked;
      return true;
    }
    return false;
  }
  if (target instanceof HTMLSelectElement && target.closest(".ob-dialog")) {
    const kind = target.dataset.obLocalTool;
    if (kind === "editor" || kind === "terminal") {
      const editorEl = activeRoot?.querySelector<HTMLSelectElement>("#ob-editor");
      const terminalEl = activeRoot?.querySelector<HTMLSelectElement>("#ob-terminal");
      const editor = editorEl?.value || "auto";
      const terminal = terminalEl?.value || "auto";
      const cb = activeCb;
      void cb.setLocalTools(editor, terminal).catch(() => {
        const s = cb.getSnapshot()?.settings;
        if (s && editorEl) editorEl.value = s.preferredEditor || "auto";
        if (s && terminalEl) terminalEl.value = s.preferredTerminal || "auto";
      });
      return true;
    }
  }
  return false;
}

function defaultFocusForStep(step: OnboardingStep): string {
  if (step === 1) return "#ob-username";
  if (step === 2) return '#ob-editor, [data-ob-action="auto-match-local"], [data-ob-action="step2-next"]';
  return '[data-ob-action="finish-sync"], [data-ob-action="finish-enter"]';
}

function isAccountBound(snapshot: SnapshotEx | null): boolean {
  if (!snapshot) return false;
  return snapshot.settings.accountState === "bound" && Boolean(snapshot.settings.username);
}

function canStartSync(snapshot: SnapshotEx | null): boolean {
  if (!snapshot) return false;
  const s = snapshot.settings;
  if (s.accountState === "bound") return true;
  if (s.accountState === "unbound") {
    return Boolean(s.username || s.tokenHint || s.allowExternalToken);
  }
  return false;
}

async function runWizardTestConnection(): Promise<void> {
  if (!draft || !activeCb || draft.testing || draft.saving) return;
  const snapshot = activeCb.getSnapshot();
  const hasOwnerHint = Boolean(
    snapshot &&
      ["legacy-confirmable", "legacy-recoverable", "import-pending"].includes(snapshot.settings.accountState),
  );
  const seq = ++testSeq;
  draft.testing = true;
  draft.testError = "";
  draft.testResult = null;
  renderOnboarding();
  try {
    const token = draft.authMethod === "pat" ? draft.token.trim() : "";
    const options: TestConnectionOptions = {
      allowExternalToken: draft.authMethod === "cli" ? draft.allowExternalToken : snapshot?.settings.allowExternalToken ?? false,
      ...(hasOwnerHint ? { confirmLegacyOwner: draft.confirmLegacyOwner } : {}),
    };
    const info = await activeCb.testConnection(draft.username.trim(), token, options);
    if (!draft || seq !== testSeq) return;
    draft.testResult = info;
  } catch (error) {
    if (!draft || seq !== testSeq) return;
    draft.testError = messageOf(error);
  } finally {
    if (draft && seq === testSeq) {
      draft.testing = false;
      renderOnboarding('[data-ob-action="test-connection"]');
    }
  }
}

async function runStep1SaveAndNext(): Promise<void> {
  if (!draft || !activeCb || draft.saving || draft.testing) return;
  const snapshot = activeCb.getSnapshot();
  const settings = snapshot?.settings;
  const username = draft.username.trim();
  const patToken = draft.authMethod === "pat" ? draft.token.trim() : "";
  const wantExternal = draft.authMethod === "cli" ? draft.allowExternalToken : Boolean(settings?.allowExternalToken);
  const hasOwnerHint = Boolean(
    settings && ["legacy-confirmable", "legacy-recoverable", "import-pending"].includes(settings.accountState),
  );

  // If the account is already bound and the user is just replaying the guide with no edits, advance smoothly.
  const unchangedBound =
    settings?.accountState === "bound" &&
    username.toLowerCase() === (settings.username || "").toLowerCase() &&
    patToken === "" &&
    wantExternal === Boolean(settings.allowExternalToken) &&
    draft.includeForks === Boolean(settings.includeForks);
  if (unchangedBound) {
    draft.token = "";
    draft.step = 2;
    renderOnboarding(defaultFocusForStep(2));
    return;
  }

  if (!username && !patToken && !wantExternal) {
    draft.saveError = "请先填写 GitHub 用户名，或点击左下角「先逛逛演示星盘」稍后配置。";
    renderOnboarding("#ob-username");
    return;
  }
  if (hasOwnerHint && !draft.confirmLegacyOwner) {
    draft.saveError = `请先勾选确认此工作区属于 @${settings?.accountLogin || username}，再继续保存。`;
    renderOnboarding('input[name="obConfirmLegacy"]');
    return;
  }

  draft.saving = true;
  draft.saveError = "";
  renderOnboarding();
  try {
    await activeCb.saveSettings({
      username,
      token: patToken,
      clearToken: false,
      includeForks: draft.includeForks,
      syncOnStart: draft.syncOnStart,
      allowExternalToken: wantExternal,
      confirmLegacyOwner: hasOwnerHint ? draft.confirmLegacyOwner : false,
    });
    if (!draft) return;
    draft.token = "";
    draft.savedNow = true;
    draft.step = 2;
  } catch (error) {
    if (!draft) return;
    draft.saveError = messageOf(error);
  } finally {
    if (draft) {
      draft.saving = false;
      renderOnboarding(draft.step === 2 ? defaultFocusForStep(2) : '[data-ob-action="step1-next"]');
    }
  }
}

async function runWizardAutoMatch(): Promise<void> {
  if (!draft || !activeCb || draft.matchingLocal) return;
  draft.matchingLocal = true;
  draft.matchError = "";
  renderOnboarding();
  try {
    const report = await activeCb.autoMatchLocal();
    if (!draft) return;
    if (report) draft.matchReport = report;
  } catch (error) {
    if (!draft) return;
    draft.matchError = messageOf(error);
  } finally {
    if (draft) {
      draft.matchingLocal = false;
      renderOnboarding('[data-ob-action="step2-next"]');
    }
  }
}

async function runWizardFinishSync(): Promise<void> {
  if (!draft || !activeCb || draft.syncingInWizard || isSyncing()) return;
  draft.syncingInWizard = true;
  draft.syncError = "";
  renderOnboarding();
  try {
    const cb = activeCb;
    const outcome = await cb.triggerSync();
    if (!draft) return;
    if (outcome.ok) {
      draft.syncFinished = true;
      closeOnboardingView("completed");
      cb.navigateOverview();
      return;
    }
    draft.syncError = outcome.error || cb.getSnapshot()?.lastSyncError || "同步未完全成功，你可以先进入星盘，稍后在右上角重新同步。";
  } catch (error) {
    if (!draft) return;
    draft.syncError = messageOf(error);
  } finally {
    if (draft) {
      draft.syncingInWizard = false;
      renderOnboarding('[data-ob-action="finish-sync"], [data-ob-action="finish-enter"]');
    }
  }
}

function renderOnboarding(focusSelector?: string): void {
  if (!activeRoot || !draft || !activeCb) return;
  const snapshot = activeCb.getSnapshot();
  const step = draft.step;
  const busy = draft.saving || draft.testing || draft.syncingInWizard;

  const stepsMeta: Array<{ num: OnboardingStep; label: string }> = [
    { num: 1, label: "登录 GitHub" },
    { num: 2, label: "绑定本地目录" },
    { num: 3, label: "同步与启航" },
  ];

  const mainHTML =
    step === 1
      ? renderStep1(snapshot, draft)
      : step === 2
        ? renderStep2(snapshot, draft)
        : renderStep3(snapshot, draft);

  const asideHTML =
    step === 1
      ? renderStep1Schematic(snapshot, draft)
      : step === 2
        ? renderStep2Schematic()
        : renderStep3Schematic();

  const footerHTML = renderFooter(snapshot, draft);

  activeRoot.innerHTML = `<div class="ob-backdrop">
    <div class="ob-dialog" role="dialog" aria-modal="true" aria-labelledby="onboarding-title">
      <header class="ob-head">
        <div class="ob-brand">
          ${mygoCompassEmblem(24)}
          <div class="ob-title-group">
            <h2 id="onboarding-title">开始使用 VibeDeck</h2>
            ${mygoFiveMarks("ob-marks")}
          </div>
        </div>
        <nav class="ob-steps" aria-label="引导步骤">
          ${stepsMeta
            .map((item) => {
              const isActive = item.num === step;
              const isDone = item.num < step || (item.num === 1 && canStartSync(snapshot));
              return `<button type="button" class="ob-step-pill ${isActive ? "is-active" : ""} ${isDone && !isActive ? "is-done" : ""}" data-ob-action="goto-step" data-step="${item.num}" ${isActive ? 'aria-current="step"' : ""} ${busy ? "disabled" : ""}>
                <span class="ob-step-num">${isDone && !isActive ? icon("check", 11) : item.num}</span>
                <span>${item.label}</span>
              </button>`;
            })
            .join('<span class="ob-step-sep" aria-hidden="true"></span>')}
        </nav>
        <button class="icon-btn ob-close" type="button" data-ob-action="close" title="关闭引导（ESC）" aria-label="关闭引导" ${draft.saving || draft.syncingInWizard ? "disabled" : ""}>
          ${icon("close", 15)}
        </button>
      </header>

      <div class="ob-body">
        <div class="ob-main">${mainHTML}</div>
        <aside class="ob-aside" aria-hidden="false">${asideHTML}</aside>
      </div>

      <footer class="ob-foot">${footerHTML}</footer>
    </div>
  </div>`;

  if (focusSelector) {
    const rootRef = activeRoot;
    requestAnimationFrame(() => {
      if (!state.onboardingOpen || activeRoot !== rootRef) return;
      const target =
        rootRef.querySelector<HTMLElement>(focusSelector) ??
        rootRef.querySelector<HTMLElement>(".ob-dialog button:not([disabled]), .ob-dialog input:not([disabled]), .ob-dialog select:not([disabled])");
      target?.focus();
    });
  }
}

function renderStep1(snapshot: SnapshotEx | null, d: OnboardingDraft): string {
  const settings = snapshot?.settings;
  const verified = settings?.accountState === "bound";
  const hasOwnerHint = Boolean(
    settings && ["legacy-confirmable", "legacy-recoverable", "import-pending"].includes(settings.accountState),
  );
  const cliDetected =
    settings?.tokenSource === "GitHub CLI" || settings?.tokenConsentSource === "GitHub CLI";
  const tokenSaved = Boolean(settings?.tokenHint);

  const authDetailHTML =
    d.authMethod === "cli"
      ? `<div class="ob-auth-panel">
          ${
            cliDetected
              ? `<div class="ob-detect-row is-ready">
                  ${icon("check", 14)}
                  <span>已检测到本机 GitHub CLI，勾选下方授权即可直接复用当前登录会话，无需手动复制密钥。</span>
                </div>`
              : `<div class="ob-detect-row">
                  ${icon("terminal", 14)}
                  <span>如果尚未安装或登录 GitHub CLI，在终端执行这两条命令即可完成浏览器授权：</span>
                </div>`
          }
          <div class="ob-cmd-list">
            ${
              cliDetected
                ? `<span class="ob-cmd-hint">若本机尚未登录 GitHub CLI，可先在终端执行：</span>`
                : `<div class="ob-cmd-row">
                    <code>winget install --id GitHub.cli -e</code>
                    <button class="icon-btn" type="button" data-ob-action="copy-cmd" data-cmd="winget install --id GitHub.cli -e" title="复制安装命令" aria-label="复制安装命令">${icon("copy", 13)}</button>
                  </div>`
            }
            <div class="ob-cmd-row">
              <code>gh auth login --web -h github.com</code>
              <button class="icon-btn" type="button" data-ob-action="copy-cmd" data-cmd="gh auth login --web -h github.com" title="复制登录命令" aria-label="复制登录命令">${icon("copy", 13)}</button>
            </div>
          </div>
          <label class="check-field ob-check">
            <input type="checkbox" name="obAllowExternal" ${d.allowExternalToken ? "checked" : ""}/>
            <span>允许 VibeDeck 复用本机 GitHub CLI / 环境变量令牌（可同步私有仓库，速率 5000 次/小时）</span>
          </label>
        </div>`
      : `<div class="ob-auth-panel">
          <ol class="ob-mini-steps">
            <li>点击 ${externalLink("https://github.com/settings/personal-access-tokens/new", "打开 GitHub 细粒度令牌页")}，仓库范围选择 <strong>All repositories</strong>（或自选）。</li>
            <li>在 <strong>Repository permissions</strong> 仅开启 <code>Metadata: Read-only</code> 与 <code>Contents: Read-only</code>。</li>
            <li>生成后将 <code>github_pat_…</code> 粘贴至下方；令牌只加密存入本机 Windows 凭据库。</li>
          </ol>
          <label class="field">
            <span>个人访问令牌 <small>可选，留空仅同步公开仓库</small></span>
            <input name="obToken" id="ob-token" type="password" value="${escapeHTML(d.token)}" placeholder="${tokenSaved ? "已配置凭据，留空保留当前令牌" : "github_pat_…"}" autocomplete="off" spellcheck="false"/>
          </label>
        </div>`;

  const testResultHTML = d.testing
    ? `<div class="connection-result is-loading"><span class="spinner"></span> 正在向 GitHub 验证身份与仓库权限…</div>`
    : d.testError
      ? `<div class="connection-result is-error">${icon("alert", 15)}<div><b>连接验证未通过</b><p>${escapeHTML(d.testError)}</p></div></div>`
      : d.testResult
        ? renderInlineTestResult(d.testResult)
        : "";

  return `<div class="ob-step-body">
    <h3 class="ob-heading">连接你的 GitHub 账号与令牌</h3>
    <p class="ob-lead">填好用户名并选择一种授权方式，即可同步公开与私有仓库、提交节奏和 README，数据全部保存在本机。</p>

    <div class="ob-form-stack">
      <label class="field">
        <span>GitHub 用户名</span>
        <input name="obUsername" id="ob-username" type="text" value="${escapeHTML(d.username)}" placeholder="your-github-login" autocomplete="username" spellcheck="false"/>
      </label>

      ${
        hasOwnerHint
          ? `<div class="legacy-confirm-box is-highlighted">
              <label class="check-field">
                <input type="checkbox" name="obConfirmLegacy" ${d.confirmLegacyOwner ? "checked" : ""}/>
                <span>${(snapshot?.projects.length ?? 0) > 0 ? `我确认已有工作区项目属于 @${escapeHTML(settings?.accountLogin || d.username)}` : `我确认此工作区归属于 @${escapeHTML(settings?.accountLogin || d.username)}`}</span>
              </label>
              <p class="field-note">这是旧版本工作区留下的归属线索，勾选后保存即可完成绑定并解锁实时同步。</p>
            </div>`
          : verified
            ? `<p class="field-note ob-bound-note">${icon("check", 13)} 当前工作区已绑定至 <code>@${escapeHTML(settings?.accountLogin || settings?.username || "")}</code>${tokenSaved ? ` · ${escapeHTML(settings?.tokenSource || "")} ${escapeHTML(settings?.tokenHint || "")}` : ""}。</p>`
            : ""
      }

      <div class="ob-method-head">
        <span class="ob-field-label">Git 令牌获取方式</span>
        <div class="segmented segmented-compact" role="group" aria-label="选择令牌授权方式">
          <button type="button" class="${d.authMethod === "cli" ? "active" : ""}" data-ob-action="auth-method" data-method="cli" aria-pressed="${d.authMethod === "cli"}" ${d.testing || d.saving ? "disabled" : ""}>GitHub CLI（推荐）</button>
          <button type="button" class="${d.authMethod === "pat" ? "active" : ""}" data-ob-action="auth-method" data-method="pat" aria-pressed="${d.authMethod === "pat"}" ${d.testing || d.saving ? "disabled" : ""}>细粒度 PAT</button>
        </div>
      </div>

      ${authDetailHTML}

      <div class="ob-inline-actions">
        <button class="btn btn-ghost btn-small" type="button" data-ob-action="test-connection" ${d.testing || d.saving ? "disabled" : ""}>
          ${icon("key", 14)} ${d.testing ? "验证中…" : "测试连接"}
        </button>
        <label class="check-field ob-inline-check">
          <input type="checkbox" name="obIncludeForks" ${d.includeForks ? "checked" : ""}/>
          <span>同步时包含 Fork 仓库</span>
        </label>
      </div>

      ${testResultHTML}
      ${d.saveError ? `<div class="inline-warning" role="status">${icon("alert", 15)}<p>${escapeHTML(d.saveError)}</p></div>` : ""}
    </div>
  </div>`;
}

function renderInlineTestResult(info: ConnectionInfo): string {
  const ok = info.login !== "" && info.message === "连接成功";
  if (!ok) {
    return `<div class="connection-result is-error">${icon("alert", 15)}<div><b>连接验证未通过</b><p>${escapeHTML(info.message)}</p></div></div>`;
  }
  const privatePart =
    info.privateRepos > 0
      ? ` · ${info.privateRepos}${info.privateReposKnown === false ? "+" : ""} 个私有仓库`
      : info.hasPrivateAccess && !info.privateReposKnown
        ? " · 已获私有仓库权限"
        : info.privateReposKnown
          ? " · 0 个私有仓库"
          : "";
  const sourcePart = info.hasToken && info.tokenSource ? ` · ${escapeHTML(info.tokenSource)}` : "";
  return `<div class="connection-result is-ok">
    ${avatarHTML({ login: info.login, name: info.name, bio: info.bio, avatarURL: info.avatarURL, publicRepos: info.publicRepos, privateRepos: info.privateRepos }, 32)}
    <div><b>${escapeHTML(info.login)}</b><p>${escapeHTML(info.message)} · ${info.publicRepos} 个公开仓库${privatePart}${sourcePart}</p>${info.tokenWarning ? `<p>${escapeHTML(info.tokenWarning)}</p>` : ""}</div>
    <span class="connection-check">${icon("check", 14)}</span>
  </div>`;
}

function renderStep2(snapshot: SnapshotEx | null, d: OnboardingDraft): string {
  const settings = snapshot?.settings;
  const projects = snapshot?.projects ?? [];
  const localBound = countLocalBound(projects);
  const currentEditor = settings?.preferredEditor || "auto";
  const currentTerminal = settings?.preferredTerminal || "auto";
  const canManageLocal = Boolean(snapshot?.canManageLocal);

  const matchSummaryHTML = d.matchError
    ? `<div class="inline-warning" role="status">${icon("alert", 15)}<p>${escapeHTML(d.matchError)}</p></div>`
    : d.matchReport
      ? `<div class="ob-match-result">
          <div class="ob-match-head">
            ${icon(d.matchReport.matched > 0 ? "check" : "folder", 14)}
            <strong>${
              d.matchReport.matched > 0
                ? `已自动绑定 ${d.matchReport.matched} 个本地仓库（扫描 ${d.matchReport.scanned} 个目录）`
                : `扫描了 ${d.matchReport.scanned} 个目录，未发现尚未绑定的匹配仓库`
            }</strong>
          </div>
          ${
            d.matchReport.matches.length > 0
              ? `<ul class="ob-match-list">
                  ${d.matchReport.matches
                    .slice(0, 5)
                    .map((m) => `<li><span>${escapeHTML(m.fullName)}</span><code>${escapeHTML(m.path)}</code></li>`)
                    .join("")}
                </ul>`
              : `<p class="field-note">如果仓库刚克隆或还没同步，完成第 3 步首次同步后，随时可在星盘右上角点「匹配本地」再次扫描。</p>`
          }
        </div>`
      : "";

  return `<div class="ob-step-body">
    <h3 class="ob-heading">把本机代码目录连上星盘</h3>
    <p class="ob-lead">VibeDeck 可自动检索本机常见代码目录的 Git <code>origin</code>，确定匹配的直接绑定，有重名或远端不确定的会列出来交由你选择。</p>

    <div class="ob-form-stack">
      ${
        canManageLocal
          ? `<div class="local-tools-grid">
              <label class="field">
                <span>默认编辑器</span>
                <div class="field-select-wrap">
                  <select id="ob-editor" data-ob-local-tool="editor">
                    ${EDITOR_OPTIONS.map(([val, label]) => `<option value="${val}" ${currentEditor === val ? "selected" : ""}>${label}</option>`).join("")}
                  </select>
                  ${icon("down", 14)}
                </div>
              </label>
              <label class="field">
                <span>默认终端</span>
                <div class="field-select-wrap">
                  <select id="ob-terminal" data-ob-local-tool="terminal">
                    ${TERMINAL_OPTIONS.map(([val, label]) => `<option value="${val}" ${currentTerminal === val ? "selected" : ""}>${label}</option>`).join("")}
                  </select>
                  ${icon("down", 14)}
                </div>
              </label>
            </div>`
          : ""
      }

      <div class="ob-scan-bar">
        <div class="ob-scan-copy">
          <strong>${
            snapshot?.exampleMode
              ? "先选好工具，首次同步后即可一键匹配真实仓库"
              : `当前已绑定 ${localBound} / ${projects.length} 个仓库`
          }</strong>
          <span>${
            snapshot?.exampleMode
              ? "当前工作区尚未拉取你的真实仓库列表；完成第 3 步同步后，随时可在星盘右上角点「匹配本地」自动扫描。"
              : "绑定后可在星盘实时看到未提交改动与领先/落后分支，并一键唤起编辑器或终端。"
          }</span>
        </div>
        ${
          canManageLocal && !snapshot?.exampleMode
            ? `<button class="btn btn-primary btn-small" type="button" data-ob-action="auto-match-local" ${d.matchingLocal ? "disabled" : ""}>
                ${icon("folder", 14)} ${d.matchingLocal ? "自动检索中…" : "自动检索并匹配本地"}
              </button>`
            : canManageLocal
              ? `<span class="badge">同步后自动可用</span>`
              : `<span class="field-note">仅桌面模式支持本地目录扫描。</span>`
        }
      </div>

      ${matchSummaryHTML}

      <p class="field-note">本地路径仅保存在当前机器；导出工作区 JSON 备份时会自动剥离本机路径，不泄露隐私。</p>
    </div>
  </div>`;
}

function renderStep3(snapshot: SnapshotEx | null, d: OnboardingDraft): string {
  const settings = snapshot?.settings;
  const projects = snapshot?.projects ?? [];
  const bound = isAccountBound(snapshot);
  const readyToSync = canStartSync(snapshot);
  const localBound = countLocalBound(projects);
  const login = settings?.accountLogin || settings?.username || "";
  const accountDesc = bound
    ? `<code>@${escapeHTML(login)}</code> · 已确认归属`
    : readyToSync
      ? login
        ? `<code>@${escapeHTML(login)}</code> · 首次同步时核验`
        : "由本机令牌自动识别账号"
      : "尚未绑定（演示模式）";
  const tokenDesc = settings?.tokenHint
    ? `${settings.tokenSource} ${settings.tokenHint}`
    : settings?.allowExternalToken
      ? "GitHub CLI / 外部令牌"
      : "公开仓库只读（未配置令牌）";

  return `<div class="ob-step-body">
    <h3 class="ob-heading">${readyToSync ? "准备就绪，开始首次同步" : "一切就绪，随时启航"}</h3>
    <p class="ob-lead">${
      readyToSync
        ? "点击下方按钮拉取你的真实仓库、最近 12 周提交波形与 README；同步完成后将直接进入点亮的迷星星盘。"
        : "你暂未绑定 GitHub 账号，可先体验内置演示星盘，之后随时在「设置 → 开始使用教程」中接入。"
    }</p>

    <dl class="ob-summary-ledger">
      <div>
        <dt>GitHub 账号</dt>
        <dd>${accountDesc}</dd>
      </div>
      <div>
        <dt>访问凭据</dt>
        <dd>${escapeHTML(tokenDesc)}</dd>
      </div>
      <div>
        <dt>本地工作树</dt>
        <dd>${localBound > 0 ? `已关联 ${localBound} 个本地 Git 目录` : "暂未绑定（同步后随时可点「匹配本地」）"}</dd>
      </div>
    </dl>

    <div id="ob-sync-progress">${renderSyncProgressStrip(d.syncingInWizard || isSyncing() ? state.sync : null)}</div>
    ${d.syncError ? `<div class="inline-warning" role="status">${icon("alert", 15)}<p>${escapeHTML(d.syncError)}</p></div>` : ""}

    <div class="ob-shortcuts-strip" aria-label="常用快捷操作">
      <span><kbd>Ctrl K</kbd> 全局跳转与命令</span>
      <span><kbd>/</kbd> 检索全部项目</span>
      <span><kbd>速记</kbd> 星盘底部写下一步</span>
    </div>
  </div>`;
}

function renderSyncProgressStrip(progress: SyncProgress | null): string {
  if (!progress || (progress.status !== "connecting" && progress.status !== "running")) return "";
  const pct = progress.total > 0 ? Math.max(8, Math.min(100, Math.round((progress.done / progress.total) * 100))) : 24;
  return `<div class="ob-sync-box" role="status" aria-live="polite">
    <div class="ob-sync-head">
      <span class="spinner"></span>
      <span>${escapeHTML(progress.message || "正在同步 GitHub 仓库…")}</span>
      <b>${progress.total > 0 ? `${progress.done}/${progress.total}` : ""}</b>
    </div>
    <div class="ob-sync-track"><i style="width:${pct}%"></i></div>
  </div>`;
}

function renderStep1Schematic(snapshot: SnapshotEx | null, d: OnboardingDraft): string {
  const cliActive = d.authMethod === "cli";
  const hasCli =
    snapshot?.settings.tokenSource === "GitHub CLI" ||
    snapshot?.settings.tokenConsentSource === "GitHub CLI";
  return `<div class="ob-schematic">
    <svg class="ob-diagram" viewBox="0 0 216 146" width="216" height="146" aria-hidden="true">
      <circle cx="108" cy="68" r="56" fill="none" stroke="var(--border)" stroke-dasharray="3 4"/>
      <circle cx="108" cy="68" r="35" fill="none" stroke="var(--reticle)" stroke-opacity="0.45"/>
      <path d="M44 68h128" stroke="var(--border-subtle)"/>
      <circle cx="44" cy="68" r="17" fill="var(--surface)" stroke="${cliActive ? "var(--reticle)" : "var(--mygo-tomori)"}" stroke-width="1.4"/>
      <circle cx="108" cy="68" r="20" fill="var(--surface)" stroke="var(--mygo-rana)" stroke-width="1.5"/>
      <circle cx="172" cy="68" r="17" fill="var(--surface)" stroke="var(--fg-muted)" stroke-width="1.3"/>
      <text x="44" y="71.5" text-anchor="middle" fill="var(--fg)" font-size="9.5" font-family="var(--font-mono)">${cliActive ? "gh" : "PAT"}</text>
      <text x="108" y="71.5" text-anchor="middle" fill="var(--ok-ink)" font-size="9" font-family="var(--font-mono)">DPAPI</text>
      <text x="172" y="71.5" text-anchor="middle" fill="var(--fg-secondary)" font-size="9" font-family="var(--font-mono)">API</text>
      <text x="44" y="104" text-anchor="middle" fill="var(--fg-muted)" font-size="9.5">凭据来源</text>
      <text x="108" y="104" text-anchor="middle" fill="var(--fg-muted)" font-size="9.5">本机加密库</text>
      <text x="172" y="104" text-anchor="middle" fill="var(--fg-muted)" font-size="9.5">GitHub</text>
    </svg>
    <div class="ob-aside-notes">
      <strong>隐私与安全边界</strong>
      <ul>
        <li>令牌绝不写入 <code>vibedeck.json</code>，仅由系统凭据库或本机 <code>gh</code> 托管。</li>
        <li>只读同步仓库元数据、提交记录、Release 与 README，不会修改你的代码。</li>
        ${hasCli ? "<li>已检测到 <code>gh</code> CLI，推荐直接复用，30 秒即可完成接入。</li>" : "<li>无令牌也可同步公开仓库（60 次/小时），配置令牌后支持私有仓库。</li>"}
      </ul>
    </div>
  </div>`;
}

function renderStep2Schematic(): string {
  return `<div class="ob-schematic">
    <svg class="ob-diagram" viewBox="0 0 216 146" width="216" height="146" aria-hidden="true">
      <circle cx="108" cy="72" r="46" fill="none" stroke="var(--border)" stroke-dasharray="2.5 4"/>
      <circle cx="108" cy="72" r="18" fill="none" stroke="var(--border-strong)" stroke-opacity="0.5"/>
      <circle cx="108" cy="72" r="9" fill="var(--mygo-tomori)"/>
      <circle cx="126" cy="59" r="3.4" fill="var(--mygo-rana)"/>
      <circle cx="88" cy="84" r="3.8" fill="var(--mygo-anon)"/>
      <circle cx="88" cy="84" r="7.5" fill="none" stroke="var(--mygo-anon)" stroke-opacity="0.45" stroke-dasharray="2 2"/>
      <circle cx="124" cy="87" r="3.2" fill="var(--mygo-soyo)"/>
      <text x="108" y="133" text-anchor="middle" fill="var(--fg-muted)" font-size="10">恒星 = GitHub · 伴星 = 本地 Git</text>
    </svg>
    <div class="ob-aside-notes">
      <strong>星盘伴星含义</strong>
      <ul class="ob-legend-list">
        <li><i style="background:var(--mygo-rana)"></i><span>松绿伴星：工作区干净，与远端一致</span></li>
        <li><i style="background:var(--mygo-soyo)"></i><span>暖金伴星：领先或落后远端待同步</span></li>
        <li><i style="background:var(--mygo-anon)"></i><span>绯红脉冲：未提交改动，自动入内轨</span></li>
      </ul>
    </div>
  </div>`;
}

function renderStep3Schematic(): string {
  return `<div class="ob-schematic">
    <svg class="ob-diagram" viewBox="0 0 216 146" width="216" height="146" aria-hidden="true">
      <circle cx="108" cy="74" r="56" fill="none" stroke="var(--border)" stroke-dasharray="3 4"/>
      <circle cx="108" cy="74" r="42" fill="none" stroke="var(--border)"/>
      <circle cx="108" cy="74" r="28" fill="none" stroke="var(--reticle)" stroke-opacity="0.55"/>
      <circle cx="108" cy="74" r="14" fill="none" stroke="var(--border-strong)"/>
      <path d="M108 68l1.6 4.4L114 74l-4.4 1.6L108 80l-1.6-4.4L102 74l4.4-1.6z" fill="var(--fg)"/>
      <circle cx="122" cy="70" r="4.5" fill="var(--mygo-anon)"/>
      <circle cx="85" cy="58" r="5" fill="var(--mygo-tomori)"/>
      <circle cx="136" cy="96" r="4.2" fill="var(--mygo-rana)"/>
      <circle cx="72" cy="108" r="3.6" fill="var(--mygo-taki)"/>
      <text x="108" y="13" text-anchor="middle" fill="var(--fg-muted)" font-size="9">外缘沉寂 · 30日 · 7日 · 聚焦内轨</text>
    </svg>
    <div class="ob-aside-notes">
      <strong>一分钟看懂迷星星盘</strong>
      <ul>
        <li><strong>距心远近</strong>代表紧迫度：聚焦、阻塞或本地未提交的项目靠近北极星。</li>
        <li><strong>星体色彩</strong>采用 MyGO!!!!! 矿物色：青色开发中、松绿已发布、绯红阻塞。</li>
        <li>点击任意星体即可在底部直接记录「下一步」或一键启动编辑器。</li>
      </ul>
    </div>
  </div>`;
}

function renderFooter(snapshot: SnapshotEx | null, d: OnboardingDraft): string {
  const bound = isAccountBound(snapshot);
  const readyToSync = canStartSync(snapshot);
  const syncActive = d.syncingInWizard || isSyncing();
  if (d.step === 1) {
    return `<button class="text-btn ob-skip" type="button" data-ob-action="skip" ${d.saving ? "disabled" : ""}>先逛逛演示星盘</button>
      <div class="ob-foot-right">
        <button class="btn btn-primary" type="button" data-ob-action="step1-next" ${d.saving || d.testing ? "disabled" : ""}>
          ${d.saving ? "正在核验并保存…" : bound ? "下一步：绑定本地" : "保存并继续"}
          ${d.saving ? "" : icon("arrow", 14)}
        </button>
      </div>`;
  }
  if (d.step === 2) {
    return `<button class="text-btn ob-skip" type="button" data-ob-action="skip">稍后在设置里配置</button>
      <div class="ob-foot-right">
        <button class="btn btn-ghost" type="button" data-ob-action="step2-prev">${icon("back", 14)} 上一步</button>
        <button class="btn btn-primary" type="button" data-ob-action="step2-next">
          ${d.matchReport?.matched || countLocalBound(snapshot?.projects ?? []) > 0 ? "下一步：开始同步" : "稍后再绑，下一步"}
          ${icon("arrow", 14)}
        </button>
      </div>`;
  }
  return `<button class="text-btn ob-skip" type="button" data-ob-action="finish-enter" ${d.syncingInWizard ? "disabled" : ""}>${readyToSync ? "跳过同步，直接进入" : "关闭引导"}</button>
    <div class="ob-foot-right">
      <button class="btn btn-ghost" type="button" data-ob-action="step3-prev" ${d.syncingInWizard ? "disabled" : ""}>${icon("back", 14)} 上一步</button>
      ${
        readyToSync
          ? `<button class="btn btn-primary" type="button" data-ob-action="finish-sync" ${syncActive ? "disabled" : ""}>
              ${icon("sync", 14)} ${d.syncingInWizard ? "同步中…" : syncActive ? "后台同步进行中…" : "立即同步并点亮星盘"}
            </button>`
          : `<button class="btn btn-primary" type="button" data-ob-action="finish-enter">
              进入演示星盘 ${icon("arrow", 14)}
            </button>`
      }
    </div>`;
}
