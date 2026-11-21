<div align="center">

<img src="resources/icon.png" width="128" alt="VibeDeck">

# VibeDeck

**把 GitHub 上的 vibe coding 项目整理成一张每天都能看一眼的甲板**

![Version](https://img.shields.io/badge/version-1.0.0-C9EF63?labelColor=11261E)
[![License](https://img.shields.io/badge/license-MIT-7777AA)](LICENSE)
<br>
![Windows](https://img.shields.io/badge/Windows-10%20%2F%2011-0078D4?logo=windows&logoColor=white)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
[![MyGo](https://img.shields.io/badge/built%20with-MyGo-C9EF63?labelColor=11261E)](https://github.com/egoist/mygo)
![Local-first](https://img.shields.io/badge/local--first-100%25-2F6B4F)

**[项目说明](docs/PROJECT.md) · [功能](#-能做什么) · [快速开始](#-快速开始) · [接入 GitHub](#-接入-github) · [数据与隐私](#-数据与隐私) · [构建安装包](#-构建安装包)**

</div>

---

项目一多，GitHub 首页只能告诉你「最近推了什么」，却很难回答：哪些项目还在推进？哪些只是 fork？哪个该先做？VibeDeck 把仓库、README、提交、Release、语言和手写备注收进一张甲板，给每个项目一个可解释的健康度和下一步。

完整的产品目的、当前边界和 P0/P1/P2 路线图见 **[docs/PROJECT.md](docs/PROJECT.md)**。

界面使用中文，基于 **Go + [MyGo](https://github.com/egoist/mygo)**；前端是运行在系统 WebView 里的 TypeScript 页面，没有 Electron，也没有前端框架。

<p align="center">
  <img src="docs/screenshots/overview.png" width="760" alt="VibeDeck 总览">
</p>
<p align="center"><sub>总览：今天可以推进的项目、置顶项目、语言分布和最近提交。截图数据来自 2026-11-20 的示例快照。</sub></p>

## 🧭 能做什么

- **总览**：项目数、近 30 天活跃、标星、需要关注的数量；自动挑出一个今天可以推进的项目；置顶项目、语言分布、最近提交和阶段流水线。
- **项目档案**：全文搜索，按置顶 / 公开 / 私有 / Fork、阶段、标签筛选，支持最近推送、健康度、Star、名称排序。
- **项目详情**：渲染 GitHub README（含图片、徽章、表格），查看提交与 Release；维护阶段、标签、备注、下一步和置顶。
- **洞察**：主语言分布、12 周提交节奏、健康度排行、阶段分布、标签云和行动清单。
- **整理同步**：从 GitHub 拉取仓库、README、语言、最近提交和 Release；按仓库 ID 合并，**不会覆盖**手写的阶段、标签、备注、下一步和置顶。
- **本地优先**：深浅色主题、`Ctrl K` 命令面板、JSON 导出、本地持久化；Token 只进系统凭据，不写进数据文件。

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

第一次启动如果还没有数据文件，会载入内置的示例快照（`seed/repos.json`，8 个真实仓库，抓取于 2026-11-20），所以界面不会是空的。点击「同步」即可换成当前 GitHub 状态。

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

安装包没有购买商业代码签名证书。Windows SmartScreen 如果提示「未知发布者」，选择「更多信息 → 仍要运行」即可，只需要做一次。

## 🔐 接入 GitHub

Token 不是必需的：公开仓库可以直接读取。

私有仓库需要 token。按优先级，应用会尝试：

1. 设置页中保存的 token（写入 **Windows 凭据管理器**，不进入 JSON）
2. 环境变量 `GITHUB_TOKEN` 或 `GH_TOKEN`
3. 本机 `gh auth token`（已登录 GitHub CLI 时自动复用）

设置页会显示当前 token 来源，例如「来自 GitHub CLI」。经典 PAT 需要 `repo` 读权限；fine-grained token 至少需要目标仓库的 **Metadata: Read** 和 **Contents: Read**。

未认证请求受 GitHub 60 次/小时限制；认证后为 5000 次/小时。仓库较多时，首次同步可能因限流留下「部分内容没有读取成功」的提示，稍后重试即可。

## 💾 数据与隐私

- 项目数据保存在 MyGo 的用户数据目录，文件名 `vibedeck.json`；设置页会显示实际路径。
- 开发或便携场景可以设置 `VIBEDECK_DATA_DIR` 覆盖数据目录；WebView2 缓存会自动放到 `<目录>\webview2`，不需要再单独设置 `WEBVIEW2_USER_DATA_FOLDER`。
- 数据先写临时文件再原子重命名；损坏的旧文件会备份为 `vibedeck.json.corrupt-<时间戳>`。
- Token 只存系统凭据（MyGo `Secrets`），导出的 JSON 不包含 token。
- README 由 goldmark 转成 HTML，再移除脚本、iframe、表单和事件属性；外链统一用系统浏览器打开。
- 应用本身不发送遥测，只访问 `api.github.com` 和 README 里的图片地址。
- 内置的 `seed/repos.json` 只是首次启动的演示快照；点一次「同步」后就会以 GitHub 当前数据为准。

## 🩺 健康度怎么算

健康度是辅助判断，不是 KPI：

| 维度 | 分值 | 说明 |
| --- | --- | --- |
| 最近更新 | 40 | 7 天内满分，30/90/180 天递减 |
| 社区反馈 | 20 | Star 与 Fork，设有上限 |
| 资料完整 | 25 | 简介、README、License、Topics/标签、主页 |
| 近期提交 | 15 | 最近 30 天提交次数 |

归档项目最高 45 分，暂停项目最高 55 分，避免「很久没动的 fork」排在正在推进的项目前面。等级为 A/B/C/D/E。

阶段是手写标签，不会被健康度自动改写；同步时也始终保留。

## 🧪 测试

```bash
# Go：解析、评分、种子、存储、README 清洗
go test ./...

# 前端类型检查与生产构建
npm run typecheck
npm run build:web
```

端到端截图使用 MyGo automation：

```powershell
$env:GOFLAGS="-tags=e2e"
go tool mygo build -debug -o build-e2e
$env:MYGO_AUTOMATION="tcp:127.0.0.1:9000"
.\build-e2e\windows-amd64\VibeDeck.exe
```

然后另开一个终端运行：

```bash
node scripts/capture.mjs '#/overview' docs/screenshots/overview.png dark
```

## 📁 项目结构

```text
main.go            应用入口、窗口、数据目录覆盖
service.go         绑定给前端的服务：快照、详情、保存、同步、导出
store.go           JSON 持久化、种子数据、恢复与规范化
github.go          GitHub REST 客户端、分页、README 编码修复、并发同步
model.go           前后端共享的数据结构
score.go           健康度与统计
render.go          README Markdown 渲染与 HTML 清洗
token.go           Token 解析（凭据 / 环境变量 / gh CLI）
src/               前端（TypeScript + Vite，无框架）
  app.ts           路由、页面、交互
  ui.ts            徽章、甜甜圈、健康环、相对时间等
  style.css        纸张 / 深林配色与响应式布局
seed/repos.json    首次启动的示例快照
docs/screenshots/  README 截图
scripts/           图标、截图与自动化脚本
```

## 🗺️ 接下来

VibeDeck 现在解决「看清楚」，下一步补「处理」：

- **收件箱**：把 issue、PR、通知、安全告警、停滞项目汇总成可处理列表
- **趋势**：保存健康度、Star、提交和 issue 的历史快照，区分「变好」还是「变差」
- **目标 / 周计划**：给项目加目标、里程碑和本周聚焦，避免同时推进太多
- **Fork 上游追踪**：显示领先 / 落后上游多少，避免把 fork 误判成自己的活跃项目

完整的版本节奏、验收标准和「不建议做」的方向见 [docs/PROJECT.md](docs/PROJECT.md)。

## ⚠️ 说明与限制

- 当前整理的是配置用户名**自己拥有**的仓库，不包含组织仓库和 Star 项目。
- Fork 默认会同步，可在设置里关闭；关闭后已有的 fork 会在下次同步时从列表移除（本地手写字段随项目 ID 保留在数据文件中，但不再展示）。
- README 里的远程图片直接加载自 `raw.githubusercontent.com`，离线时可能显示为空。
- 健康度是启发式评分，不适合作为绩效或项目价值的唯一依据。
- 安装包没有代码签名，也还没有自动更新；发布新版本需要重新运行 `npm run build`。

<p align="center">
  <img src="docs/screenshots/overview-light.png" width="760" alt="VibeDeck 浅色主题">
</p>
<p align="center"><sub>浅色主题：同样的信息密度，换成纸张底色。</sub></p>

MIT © 2026 xiaomai1011
