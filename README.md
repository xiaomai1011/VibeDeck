<div align="center">

<img src="resources/icon.png" width="128" alt="VibeDeck">

# VibeDeck

**把 GitHub 上的 vibe coding 项目整理成一张每天都能看一眼的甲板**

![Version](https://img.shields.io/badge/version-1.0.0-3388BB?labelColor=162A42)
[![License](https://img.shields.io/badge/license-MIT-7777AA)](LICENSE)
<br>
![Windows](https://img.shields.io/badge/Windows-10%20%2F%2011-246F9E?logo=windows&logoColor=white)
![Go](https://img.shields.io/badge/Go-1.27-77BBDD?logo=go&logoColor=white)
[![MyGo](https://img.shields.io/badge/built%20with-MyGo-3388BB?labelColor=162A42)](https://github.com/egoist/mygo)
![Local-first](https://img.shields.io/badge/local--first-100%25-1E7C44)

**[项目说明](docs/PROJECT.md) · [设计规范](DESIGN.md) · [功能](#-能做什么) · [快速开始](#-快速开始) · [接入 GitHub](#-接入-github) · [数据与隐私](#-数据与隐私) · [构建安装包](#-构建安装包)**

</div>

---

项目一多，GitHub 首页只能告诉你「最近推了什么」，却很难回答：哪些项目还在推进？哪些本地工作树还有未提交改动？哪些被卡住了？今天最该先动哪 1～3 个？VibeDeck 把远端 GitHub 仓库事实（元数据、README、提交、Release、语言）、本地 Git 目录状态与个人轻量策展收进一张本地工作台，以 **《BanG Dream! It's MyGO!!!!!》** 碧天浅色 / 池袋天文馆深色双主题视觉呈现——迷子でもいい、前へ進め。

完整的产品定位见 **[PRODUCT.md](PRODUCT.md)**，完整设计系统与 Token 规范见 **[DESIGN.md](DESIGN.md)**，历史阶段范围与路线图见 **[docs/PROJECT.md](docs/PROJECT.md)**。

界面使用简体中文，基于 **Go + [MyGo](https://github.com/egoist/mygo)**；前端是运行在系统 WebView2 里的无框架模块化 TypeScript + 7 层 CSS（离线自托管 `M PLUS 2` + `JetBrains Mono` 字体），无云端依赖。

<p align="center">
  <img src="docs/screenshots/overview.png" width="760" alt="VibeDeck 天文馆深色总览">
</p>
<p align="center"><sub>总览（天文馆深色）：工作区脉冲账本、今日伴走 3 槽聚焦行动坞（高松灯横线歌词本速记 + 爱音创可贴阻塞提示 + 本地 Git 分支脏态 + 迷跡波声波）以及待跟进脉络。</sub></p>

## 🧭 能做什么

- **工作台总览 & 今日伴走聚焦坞**：4 栏脉冲账本一目了然呈现近 30 天活跃、阻塞与滞后、本地 Git 脏态、完整测绘覆盖；3 槽「今日伴走」聚焦行动坞支持原地速记下一步/阶段、醒目展示阻塞原因、查看本地分支状态并一键拉起目录、终端或编辑器。
- **全部项目高密度档案**：支持名称/简介/下一步/标签/本地分支全文检索（`/` 聚焦、`Esc` 清空），按全部 / 聚焦 / 置顶 / 阻塞 / 已绑本地 / 本地有改动 / 公开 / 私有 / Fork、阶段与标签多维筛选，按最近推送、维护状态、健康度、Star、名称排序；每行固定列对齐展示 12 周对称「迷跡波」声波与维护分。
- **项目详情 & 安全 README 阅览**：支持 GitHub 风格中文/Unicode 锚点跳转与 UTF-16BE 自动解码，双层消毒零自动外联资源（受信图片按需点击加载）；内置一键复制结构化 Markdown 上下文给 AI 编程助手；右侧「整理与决策」维护阶段、下一步、标签、聚焦（上限 3）、置顶、阻塞原因与横线笔记，离开或退出前具备未保存草稿冲突保护。
- **本地 Git 工作区联动**：支持单仓库绑定与代码总目录自动按 `origin` 扫描匹配（深度 2 层、不覆盖已有绑定），只读巡检分支、暂存/未暂存/未跟踪与领先落后提交数，支持在设置页自定义默认编辑器（VS Code / Cursor / Windsurf / Antigravity / Trae）与默认终端（Windows Terminal / PowerShell 7 / Windows PowerShell / CMD），窗口切回焦点自动静默刷新；导出工作区备份时自动剥离本机路径与工具偏好。
- **节奏洞察**：12 周周一对齐（本地时区 + DST 安全）对称「迷跡波」总提交声波、主语言构成、仅计完整核验的维护健康排行、阶段分布、标签索引与优先照顾清单；未知与未核验字段以 `—` 和虚线诚实标注，绝不伪装为零。
- **整理同步 & D7 严格核验**：ETag / 304 增量验证，README 返回 404 时通过 Contents API 严格核验无文档并标记 `已确认无文档` 不再拖累同步完整度；按仓库 ID 合并，绝不覆盖手写策展字段。
- **本地优先 & 双主题**：碧天浅色 / 池袋天文馆深色 / 跟随系统切换、`Ctrl K` 全局命令面板、JSON v2 原子持久化与便携导入/导出；Token 仅存入操作系统凭据库，绝不写入数据文件。

| 项目档案 | 项目详情 |
|:---:|:---:|
| ![项目档案](docs/screenshots/projects.png) | ![项目详情](docs/screenshots/detail.png) |

| 洞察 | 设置 |
|:---:|:---:|
| ![洞察](docs/screenshots/insights.png) | ![设置](docs/screenshots/settings.png) |

## 🚀 快速开始

### 环境要求

- Go **1.27+**
- Node.js **20+** 与 npm
- Windows 10/11 需要 **WebView2 Runtime**（多数系统已自带）
- 当前只在 Windows 上做过完整验证；MyGo 本身支持其他平台，需要自行构建

### 开发模式

```bash
cd VibeDeck
npm install
npm run dev
```

`npm run dev` 会通过 MyGo 启动 Vite 和桌面窗口开发模式。

第一次启动时，空目录会载入八个虚构项目供离线浏览。同步确认 GitHub 身份和完整仓库清单后，工作区会切到真实项目。已有人工编辑的示例会归档，可通过工作区导出找回。[种子说明](seed/README.md)

## 📦 构建安装包

```bash
npm run build
```

产物在：

```text
build/windows-amd64/VibeDeck.exe
build/windows-amd64/vibedeck-setup-1.0.0-amd64.exe
```

需要保留 WebView 调试器时使用 `go tool mygo build -debug`。其他平台可加 `-platform`，具体见 `go tool mygo build -help`。

### Windows 本地构建与直开

在仓库根目录、使用已配置好 Go 和 Node.js 的 PowerShell 运行：

```powershell
.\scripts\build-windows-local.ps1
```

脚本会在 `build/windows-local/` 下生成独立候选目录，输出 EXE、测试快捷方式、隔离数据目录和 EXE 的 SHA-256。用资源管理器双击测试快捷方式或 EXE 都会直接运行同一个程序；不经过 PowerShell、CMD 或计划任务。候选默认只打开不自动同步的空白测试工作区，不复制真实数据、不安装、不改桌面入口。测试只处理启动；不要在候选版手动同步真实 GitHub 账户。

候选版验收通过后，如需绑定已有工作区，可在 EXE 同级的 `VibeDeck.workspace` 中写入包含 `vibedeck.json` 的目录。使用 UTF-8，写一行绝对路径或相对于 EXE 的路径，不加引号。已有正式入口不会随重新构建而更换。

### Windows 窗口与系统托盘

在「设置 → 外观与窗口」勾选「关闭窗口时收进系统托盘」。开关默认关闭，勾选后立即保存。点击窗口右上角的 × 时，窗口隐藏，VibeDeck 继续运行。单击任务栏通知区域的 VibeDeck 图标可恢复窗口。要彻底退出，请右键点击图标并选择「退出 VibeDeck」。图标也可能出现在任务栏右侧的隐藏图标列表中。

托盘偏好保存在本机工作区，导入项目会沿用当前偏好。Windows 无法添加托盘图标时，窗口会保持打开并显示提示。再次关闭窗口即可退出。

### Windows Electron 本地预览（实验）

此候选参考 StudyNext：快捷方式直接启动未修改的 Electron，参数是 VibeDeck 的应用目录。现有前端运行在 Electron 窗口，原有 Go 服务编译成 WASM 在主进程运行；不会调用旧的 `VibeDeck.exe`。MyGo 仍是默认构建与正式入口。

使用 Go、Node.js、已安装的前端依赖和本机标准 x64 Electron 运行时（已验证 45.3.0）：

```powershell
.\scripts\build-windows-electron-preview.ps1 -ElectronDist 'D:\路径\electron\dist'
```

脚本输出 `build/windows-electron/` 下的新候选目录、测试快捷方式和运行时 SHA-256。和 StudyNext 的开发快捷方式一样，预览依赖给定位置的 Electron，既不复制也不修改运行时。用资源管理器双击测试快捷方式验证实际启动。不改桌面快捷方式、Windows 防护或信任设置；也不能保证任意机器都不显示 Windows 安全提示。

预览只加载两条合成项目记录，使用独立的 Chromium 配置目录，不读取真实工作区、环境令牌或 GitHub CLI，也不访问 GitHub。可看详情、编辑演示项目和导出新的 JSON 至预览内的 `exports` 目录；同步及外链在预览中禁用。可用 `node --test electron/host-policy.test.cjs` 和 `node electron/backend-smoke.cjs <候选应用目录>` 复查宿主边界及 WASM 读写。

2026-11-24 本机验收：Electron 窗口、前端与 Go WASM 调用已通过功能验证；通过资源管理器双击预览快捷方式仍出现 SmartScreen。复核确认预览与 StudyNext 指向同一份 Electron，两个快捷方式都没有 `Zone.Identifier`。结果未说明 SmartScreen 判定不同的具体原因，也不能用此预览替换正式桌面入口。

### Windows SmartScreen

默认构建不签名，直接运行 EXE 或安装包都可能显示「未知发布者」。这不等于检出病毒；SmartScreen 会根据发布者和该文件版本的信誉进行判断。重新构建的文件如果没有签名，可能再次提示。

如果这是你从本仓库自行构建并确认来源的文件，可在提示中选择「更多信息 → 仍要运行」；如果来源不明，不要继续。无需关闭 SmartScreen 或调整系统信任设置。

对外发布时，将本地测试版与发布产物分开。用 MyGo 的 `windows.certificate` 或 `windows.signCommand` 接入受信的 Authenticode 签名；不要提交证书私钥或密码。先输出到单独的候选目录，再用发布者证书的 40 位十六进制指纹验收：

```powershell
$candidate = "build/release-candidate-$([guid]::NewGuid().ToString('N'))"
go tool mygo build -platform windows/amd64 -o $candidate
if ($LASTEXITCODE -ne 0) { throw 'MyGo build failed' }
.\scripts\verify-windows-release.ps1 -Directory (Join-Path $candidate 'windows-amd64') -PublisherThumbprint $env:VIBEDECK_PUBLISHER_THUMBPRINT
```

校验检查主程序和安装包的嵌入签名、证书指纹以及时间戳，任一不合格就拒绝，并仅在全部通过后列出 SHA-256。普通 `npm run build` 的未签名产物仍可用于本地开发，但不视为对外发布版。通过校验意味着该机器能验证这两个文件的发布者，**不代表 SmartScreen 已认可该版本**。参见 [Microsoft SmartScreen 开发者说明](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation)。

如果改走 [Microsoft Store 的 MSIX 渠道](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/choose-distribution-path)，需要使用 Partner Center 分配的包名称和发布者标识，由商店认证并签名。用 MakeAppx 验证本地封包格式，不等于已安装或通过商店认证。当前 A 阶段源码使用经过检查的合成种子。分享早期构建产物前，先核对其内置快照是否包含真实仓库资料。[种子说明](seed/README.md)

## 🔐 接入 GitHub

工作区通过 GitHub 返回的稳定用户 ID 确认归属。同一账号改名后仍可使用原工作区。设置里的用户名或令牌与已绑定账号不匹配时，应用会拒绝同步。旧项目的归属不明确时，可保留原工作区并在独立目录连接。

保存在系统凭据中的令牌优先。沿用外部来源时，VibeDeck 专用变量 `VIBEDECK_GITHUB_TOKEN` 优先于通用来源。设置中勾选并保存授权后，才会使用 `GITHUB_TOKEN`、`GH_TOKEN` 或 GitHub CLI。取消勾选即可停用通用来源。在设置中停用此工作区的 Token 后，只读取已绑定账号的公开仓库。

在「设置 → GitHub 连接」输入[细粒度令牌](https://github.com/settings/personal-access-tokens/new)。选择要同步的仓库，授予 **Metadata: Read** 和 **Contents: Read**。本版的同步只读取项目数据。设置会显示令牌来源、末四位和验证状态。遇到 401 时会提示重新授权，已保存的令牌保留。

单个 README 返回 404 时，已有内容仍可查看。如果同仓库的提交可读，项目详情会说明本次未读取到 README。若 GitHub 仓库首页有 README，请核对该仓库和 Contents 是否在令牌授权范围内。

未认证请求受 GitHub 60 次/小时限制；认证后为 5000 次/小时。仓库较多时，首次同步可能因限流留下「部分内容没有读取成功」的提示，稍后重试即可。

## 💾 数据与隐私

- 项目数据保存在 MyGo 的用户数据目录，文件名 `vibedeck.json`；设置页会显示实际路径。
- Windows 桌面快捷方式可直接指向 `VibeDeck.exe`，在目标后附加 `--data-dir "D:\路径\userdata"`，固定打开该文件夹中已有的 `vibedeck.json`。文件找不到时不会切回其他工作区；启动错误见 `%TEMP%\vibedeck-startup.log`。
- 未传 `--data-dir` 时，依次检查 EXE 同级的 `VibeDeck.workspace`、`VIBEDECK_DATA_DIR`（开发环境可以指向新目录）、EXE 同级的 `userdata/vibedeck.json`，都没有才使用系统默认位置。不向上自动搜索工作区；定位文件存在但无效时停止启动，不回退。指定数据目录时，WebView2 缓存默认也放在该目录的 `webview2` 下。
- 独立数据目录可分别打开。每个目录的写入实例持有数据锁，目录被占用时可只读浏览和导出。保存使用独立暂存文件，读回校验后替换原文件。
- 首次打开 v1 工作区时会先创建 `vibedeck.json.v1.bak-<时间戳>`，再迁移到 JSON v2。损坏的文件原样保留，同时创建 `vibedeck.json.corrupt-<时间戳>` 备份。
- 导出包含项目资料，排除令牌、凭据引用及缓存。导入先预览项目数量，经确认后备份并替换当前工作区，导入后外部凭据保持断开。
- README 在 Go 和前端分别按允许列表处理。文内链接在详情页定位，合法外链用系统浏览器打开。README 资源默认不加载，受信 GitHub 图片经主动点击才会请求。
- 应用本身不发送遥测。GitHub 同步访问官方 API，资料头像和用户选择加载的 README 图片可能产生额外网络请求。

## 🩺 健康度怎么算

健康度是辅助判断，不是 KPI：

| 维度 | 分值 | 说明 |
| --- | --- | --- |
| 最近更新 | 40 | 7 天内满分，30/90/180 天递减 |
| 社区反馈 | 20 | Star 与 Fork，设有上限 |
| 资料完整 | 25 | 简介、README、License、Topics/标签、主页 |
| 近期提交 | 15 | 最近 30 天提交次数 |

归档项目最高 45 分，暂停项目最高 55 分。证据完整时显示 A/B/C/D/E，计入正常平均值。部分证据单独标明覆盖程度，证据不足时显示未评估。上次可信结果过期时会附有标记。

阶段由用户维护。同步保留手动字段，置顶、切换主题和成功同步均保留正在编辑的备注和下一步。离开详情时可以保存、放弃或继续编辑。

## 🧪 测试

```bash
# Go：解析、评分、种子、存储、README 清洗
go test ./...

# 前端类型检查与生产构建
npm run typecheck
npm run build:web
```

Windows 的 A 阶段冒烟脚本使用合成工作区验证原生首启、实例隔离、锁、迁移、README 和编辑草稿。选择器脚本在隔离进程中验证原生导入、导出及只读导出。[A 阶段冒烟](scripts/smoke-stage-a.ps1) · [选择器回归](scripts/smoke-workspace-dialogs.ps1)

```powershell
$env:GOFLAGS = '-tags=e2e'
go tool mygo build -debug -platform windows/amd64 -skip-installer -o build/stage-a-smoke
Remove-Item Env:GOFLAGS
.\scripts\smoke-stage-a.ps1
.\scripts\smoke-workspace-dialogs.ps1
```

如果自动化进程无法向 Explorer 注册托盘图标，可用 `-AllowTraySimulation` 验证登记失败时的提示，以及模拟登记后的真实窗口恢复和退出。托盘图标的可见性由普通 Windows 桌面验证。

需要截图时，可用同一测试构建打开单独的示例目录。

```powershell
$env:VIBEDECK_DATA_DIR = Join-Path (Get-Location) 'build/stage-a-smoke/screenshot-demo'
$env:MYGO_AUTOMATION = 'tcp:127.0.0.1:9000'
.\build\stage-a-smoke\windows-amd64\VibeDeck.exe
```

另开一个终端把截图输出到本地 `shots` 目录。

```bash
node scripts/capture.mjs '#/overview' 'shots/stage-a-overview.png' dark
```

## 📁 项目结构

```text
main.go                  应用入口、窗口、数据目录与单实例隔离
service.go               绑定给前端的服务：快照、详情、保存、同步、导出
store.go / migrate.go    JSON v2 原子持久化、种子数据、恢复与规范化
github.go                GitHub REST 客户端、ETag/304、D7 Contents 探测、并发同步
local_repo.go            本地 Git 绑定、origin 自动匹配、只读巡检
local_tools.go           本地默认编辑器与终端偏好校验及持久化
local_launch_windows.go  Windows 目录/终端/编辑器启动器
model.go                 前后端共享的数据结构
score.go                 维护状态、健康度与统计
render.go                README Markdown 渲染、Unicode 锚点与 HTML 清洗
token.go                 Token 解析（系统凭据 / 环境变量 / gh CLI）
src/                     前端（无框架模块化 TypeScript + Vite）
  app.ts                 路由、草稿/退出守卫、事件与状态协调
  bridge.ts / mygo.ts    前后端桥接与类型定义
  state.ts / format.ts   筛选排序、聚焦队列与格式化工具
  components/            导轨/顶栏、迷跡波声波/徽章、Ctrl+K 命令面板
  pages/                 总览、全部项目、项目详情、节奏洞察、设置、异常空态
  styles/                7 层 CSS（MyGO!!!!! 双主题 Token、基础、壳层、组件、页面、Markdown、响应式）
  assets/fonts/          离线自托管变量 WOFF2 字体（M PLUS 2 + JetBrains Mono）
DESIGN.md                MyGO!!!!! 主题设计系统与 Token 规范
PRODUCT.md               产品定位、运行约束与安全原则
seed/repos.json          首次启动的合成示例快照
docs/screenshots/        README 实机截图
scripts/                 MyGO!!!!! 图标生成、冒烟脚本与本地构建脚本
```

## 🗺️ 接下来

VibeDeck 现在解决「看清楚」，下一步补「处理」：

- **收件箱**：把 issue、PR、通知、安全告警、停滞项目汇总成可处理列表
- **趋势**：保存健康度、Star、提交和 issue 的历史快照，区分「变好」还是「变差」
- **目标 / 周计划**：给项目加目标、里程碑和本周聚焦，避免同时推进太多
- **Fork 上游追踪**：显示领先 / 落后上游多少，避免把 fork 误判成自己的活跃项目

v1.1 的当前候选、逐项证据和待签收事项见 [A-FIX 修复报告](docs/A-FIX-REPORT-v1.1.md)、[R2 复测修复报告](docs/A-FIX-R2-REPORT-v1.1.md) 与[开发交接](docs/HANDOFF-v1.1.md)。保存替换的正式风险记录见 [RA-TOCTOU-001](docs/RA-TOCTOU-001.md)，开发方技术确认见[技术确认](docs/RA-TOCTOU-001-TECHNICAL-CONFIRMATION.md)。历史版本节奏和产品范围见[项目简介](docs/PROJECT.md)。

## ⚠️ 说明与限制

- 当前同步配置账号拥有的仓库。已保存的本地记录继续可见。
- Fork 默认参与同步。关闭后，后续同步会跳过 Fork 的详情请求，已保存的项目和手写字段会保留。
- README 超过 256 KiB 或达到解析预算时，可通过原页查看完整内容。第三方徽章和图片可以在系统浏览器打开。
- 健康度是启发式评分，不适合作为绩效或项目价值的唯一依据。
- 默认构建没有代码签名，也还没有自动更新；发布新版本需要重新构建。

<p align="center">
  <img src="docs/screenshots/overview-light.png" width="760" alt="VibeDeck 碧天浅色主题">
</p>
<p align="center"><sub>碧天浅色主题：阳光城深蓝导轨配清透碧天纸底与高松灯暖米横线笔记区。</sub></p>

MIT © 2026 xiaomai1011
