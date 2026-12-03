# VibeDeck v1.1 开发交接说明

- 当前进度为 v1.1-A 集中修复候选。开发方自测已完成，等待独立复测与 A 阶段签收。[A-FIX 修复报告](A-FIX-REPORT-v1.1.md)
- 读者为接手 v1.1 的开发者。
- 当前仓库为 `D:\Documents\deepseek-harness\default-workspace\vibedeck`，分支 `feat/v1.1-a`，远程 `origin` 指向私有仓库。
- 已安装版仍使用 v1.0.0 版本号。A 阶段候选保留这个版本号，正式版本号由 B6 处理。

---

## 1. 一句话目标

把 VibeDeck 从“GitHub 项目展示盘”升级为“个人开发项目的决策层”：

> 哪些项目值得继续投入、哪些正在停滞、今天最该推进什么。

v1.1 不扩展成 Issue 管理器、代码编辑器、CI 面板或通用 AI 聊天工具。

---

## 2. v1.0 基线与文档索引

### 2.1 基线功能

- Go 1.27 + MyGo 0.10 桌面壳，TypeScript/Vite WebView 前端。
- GitHub 仓库同步：公开/私有/ Fork，README、语言、最近 commits、releases、12 周活动。
- 项目列表、搜索/筛选/排序、详情 README、阶段/标签/备注/下一步/置顶。
- v1 健康分、统计、语言分布、活动图、JSON 导出、Windows 凭据管理器保存 Token。
- seed 首启数据、深浅主题、自定义标题栏、Ctrl+K 命令面板。
- 历史记录已有 Windows 构建与截图；本轮 A0 复测的 Go 全包语句覆盖率为 **30.4%**，详见 §7.5。

### 2.2 已知关键缺陷（v1.1-A 要修）

1. `fetchDetail` 某个 endpoint 失败时返回空字段，`runSync` 仍用 `projectFromGitHub` 全量替换，可能把旧 README/commits/releases 清空。
2. GitHub 404 被当作“资源不存在”，没有区分权限不足、私有资源、空仓库、重命名、限流。
3. 没有 ETag/If-None-Match、重试/退避、取消；每次同步固定 4 个详情请求/仓库。
4. 没有跨进程数据锁；只靠 `os.Rename` 原子写，两个实例仍可能互相覆盖。
5. `dataVersion=1`，没有 v1→v2 迁移；损坏 JSON 会被 seed 覆盖。
6. `findLocked` 在 `Init` 前调用可能 nil panic。
7. 进度回调 `lastAt` 被 4 个 worker 共享，存在数据竞争。
8. 当前 `open_issues_count` 含 PR，却按 Issue 展示/计健康。
9. 发布包种子含真实私有仓库 README，存在隐私风险。
10. 测试只覆盖 score/store/render；GitHub client、sync merge、service、token、前端、race 均无测试。

### 2.3 规划材料状态

- `docs/SPEC-v1.1.md`：完整技术规格，**提案待确认**。
- `docs/TASKS-v1.1-A.md`：A1–A7 工程可靠性任务书。
- `docs/TASKS-v1.1-B.md`：B1–B6 产品功能任务书。
- `docs/TEST-MATRIX-v1.1.md`：单元/集成/Windows 冒烟/人工验收矩阵。
- `docs/DECISIONS-RISKS-v1.1.md`：D1–D22 决策与 R1–R22 风险。
- `docs/HANDOFF-v1.1.md`：本文件。
- `docs/PROJECT.md`：**旧版路线图，已过时**；在用户确认前不要改，也不要把它当作 v1.1 依据。

A1 已本地提交。A2–A7 与六份 v1.1 文档在当前工作树中，验收结果见 §15–§20。

---

## 3. 已确认与待确认

### 3.1 已确认（可直接作为开发约束）

- 四维独立：Health / Reach / Momentum / Priority，不合并总分。
- v1.1 拆 A（工程可靠性）与 B（项目管理和 UI）；A 通过后才做 B。
- JSON v2 + `Store` 接口；SQLite 延后。
- Priority 人工设置，默认未分级；不自动赋值。
- 数据质量四态：Confirmed / Stale / Unknown / NotApplicable；未知不按 0。
- FetchResult 状态机；非权威状态不清空旧数据。
- 单实例 + OS 文件锁 + 失败只读。
- 细粒度 Token 最小权限；不静默使用高权限 `gh` token。
- Inbox 放 v1.2；Action 与 Watch 分离；通知/安全/Dependabot 延后。
- NEXT MOVE 多因子、可解释、允许手动覆盖。
- AI 默认关闭、元数据优先、不自动写入。
- Agent 成本 v1.4 PoC，不进入 v1.1。
- 发布种子不得包含真实私有数据。

### 3.2 仍需用户确认的提案

- Health v2 具体权重 35/25/20/20（D2）。
- README 404 的 Contents 探测与自动清空（D7）；未确认前保留旧值。
- ETag 绑定字段与分页清单（D9）已于 2026-11-24 决定：仅进程内缓存；实现与验收见 §15。
- NEXT MOVE 的具体权重（D13；原则和因子已确认）。
- 里程碑硬删除（D18）。
- 快照每日 1 条/180 天（D19）。
- MyGo 锁失效时只读而不是退出（D10 的具体 UX）。
- B 阶段各任务是否逐项停点验收，还是一次性交付后统一验收。

开发 Agent **不得**把“提案”自行升级为已确认；遇到冲突时按 SPEC 的“待确认”标记停下来问。

---

## 4. 必读顺序

按以下顺序读，不要先改代码：

1. `README.md`：产品定位、现有功能、构建方式。
2. `docs/SPEC-v1.1.md`：权威技术规格；先读第 1–3 章和数据模型/HTTP 语义。
3. `docs/DECISIONS-RISKS-v1.1.md`：为什么这样定、哪些还没定。
4. `docs/TASKS-v1.1-A.md`：先做哪些、每项验收。
5. `docs/TEST-MATRIX-v1.1.md`：怎么证明做对了。
6. `docs/TASKS-v1.1-B.md`：A 通过后再读。
7. 源码：
   - `main.go`、`service.go`、`store.go`、`github.go`、`model.go`、`score.go`、`render.go`、`token.go`。
   - `src/app.ts`、`src/ui.ts`、`src/style.css`、`src/mygo.ts`。
   - `score_test.go`、`store_test.go`。
8. `git log --oneline -5` 与 `git status`，确认基线。

`docs/PROJECT.md` 只用于了解历史，不作为当前计划。

---

## 5. 开发顺序与停止点

### 5.1 总体门禁

```text
A0 预检
  → A1 HTTP 语义
  → A2 ETag/重试/取消
  → A3 数据质量/字段合并
  → A4 单实例/文件锁/只读
  → A5 Store v2/迁移/导入导出
  → A6 Token 策略
  → A7 测试矩阵/种子隐私
  → A 阶段验收（必须通过）
  → B1 手动数据/API
  → B2 四维视图/Health v2
  → B3 周计划/WIP
  → B4 NEXT MOVE
  → B5 列表/详情 UI
  → B6 总览/洞察/趋势
  → v1.1.0 回归/发布候选
```

A 不通过，不允许开始 B。B 的每项都必须保持 A 的数据语义，不得绕回“失败即清空”。

### 5.2 硬停止点

在每个停止点提交实现报告，等待确认后再继续：

| 停止点 | 完成后必须证明 |
|---|---|
| S1：A1+A2 | 状态表、404 保留（D7 获确认才验正向探测）、ETag/304/重试/取消的单测+集成测试通过 |
| S2：A3 | 部分失败不丢旧数据；字段质量、服务输出及 Health 回归通过；持久化仍兼容扁平数据，不要求修改 UI |
| S3：A4+A5 | 双实例/崩溃/锁失败只读；v1→v2 备份/读回/回滚通过 |
| S4：A6+A7 | Token 最小权限/泄露测试；种子脱敏；A 阶段全量回归 |
| S5：B2 | Health/Reach/Momentum/Priority 四维可解释；未知不作为 0 |
| S6：B4 | NEXT MOVE 因子、理由、WIP/阻塞/手动覆盖边界通过 |
| S7：B6 | 全量验收、截图、性能基线、发布候选 |

S1/S2 可以合并评审，但不得跳过测试；S3 之前不得改用户真实数据。

### 5.3 每个任务的完成定义

- 只改任务书“允许修改范围”内的文件。
- 新增/修改的导出类型、接口、错误码在 SPEC 中同步记录。
- 单测覆盖新增分支；关键路径有集成测试。
- `go test ./... -count=1`、`go vet ./...`、`gofmt -l .`、`npm run typecheck` 全绿。
- 关键并发代码跑 `go test -race`。
- 不破坏旧 JSON 读取；迁移失败可回滚。
- 报告中列出命令、结果、剩余风险；不隐藏跳过项。

---

## 6. Git 工作区要求

- 从最新 `main` 开分支：`feat/v1.1-a`；B 阶段另开 `feat/v1.1-b`。
- 一个任务一个 commit，提交信息：`feat(a1): ...` / `fix(a3): ...` / `test(a2): ...`。
- 不把 A/B/文档/格式化混在一个 commit。
- 不提交：`build/`、`build-e2e/`、`node_modules/`、`dist/`、`.data*/`、`.webview2*/`、`.gotmp/`、日志、Token、真实用户数据。
- 不执行 `git push --force`；不改远程默认分支；不删除 tag/release。
- 推送前必须跑完整测试并检查 `git diff --stat`；未经用户授权不创建 PR。
- 规划文档的提交单独一个 `docs(v1.1): ...`，不和代码混提。
- 若工作区有用户未提交改动，先停下询问，不能覆盖。

---

## 7. 测试环境与命令

### 7.1 Go

当前环境的 AppData Temp 被拒绝，必须把临时目录放到工作区：

```powershell
$env:GOROOT = "D:\Documents\deepseek-harness\default-workspace\tools\goroot"
$env:PATH = "$env:GOROOT\bin;" + $env:PATH
$env:GOPATH = "D:\Documents\deepseek-harness\default-workspace\.gopath"
$env:GOMODCACHE = "$env:GOPATH\pkg\mod"
$env:GOCACHE = "D:\Documents\deepseek-harness\default-workspace\.gocache"
$env:GOTMPDIR = "D:\Documents\deepseek-harness\default-workspace\.gotmp"
$env:TMP = $env:GOTMPDIR
$env:TEMP = $env:GOTMPDIR
$env:GOTOOLCHAIN = "auto"
```

命令：

```powershell
go test ./... -count=1
go test ./... -race -count=1
go vet ./...
gofmt -l .
```

### 7.2 前端

```powershell
$env:npm_config_cache = "D:\Documents\deepseek-harness\default-workspace\.npm-cache"
npm install --no-audit --no-fund
npm run typecheck
npm run build:web
```

### 7.3 MyGo / Windows 冒烟

```powershell
$env:GOFLAGS = "-tags=e2e"
go tool mygo build -debug -o build-e2e
```

启动（仅本地验证）：

```powershell
$env:VIBEDECK_DATA_DIR = "...\vibedeck\.data-test"
$env:MYGO_AUTOMATION = "tcp:127.0.0.1:9000"
& ".\build-e2e\windows-amd64\VibeDeck.exe"
```

- `VIBEDECK_DATA_DIR` 会同时重定向 WebView2 缓存（当前 `main.go` 逻辑）。
- 自动化 socket 仅用于测试；生产构建不得依赖。
- Windows 冒烟至少覆盖：首启 seed、二次启动聚焦、强制结束再启动、只读目录启动、迁移中断、双实例、同步失败保留旧数据。
- 测试后删除 `.data-test`/`.webview2*`/`build-e2e`，不要留在仓库。

### 7.4 当前已知测试缺口

- 无 `httptest` GitHub client 测试。
- 无 sync merge/partial failure 测试。
- 无 service/token/permission 测试。
- 无 frontend/e2e 自动断言（此前只有截图人工检查）。
- `-race` 基线已跑通，但未覆盖 GitHub worker/进度回调，不表明该路径无竞态。
- A 阶段目标为关键路径覆盖率 ≥60%；现有全包语句覆盖率仅作基线，不能替代场景覆盖。

### 7.5 A0 基线记录（2026-11-23）

- 基线：`main` / `1860acb`（v1.0.0）；六份 v1.1 规划文档原本未跟踪。Windows amd64 / Go 1.27.4 / Node.js 24.19.0 / npm 12.0.2 / GCC 16.2.0；Go 从工作区 `tools/goroot` 调用，使用 `.gopath`、`.gocache`、`.gotmp`，测试时关闭 Go 模块代理和工具链自动下载。`-race` 使用 `CGO_ENABLED=1` 与本地 GCC。
- **通过**：`go test -mod=readonly ./... -count=1`、`go test -mod=readonly ./... -cover -count=1`（**30.4% of statements**）、`go vet -mod=readonly ./...`、`gofmt -l`（Git 跟踪的 Go 文件，无输出）、`go test -mod=readonly ./... -race -count=1`。
- **通过**：`npm.cmd run typecheck`、`npm.cmd run build:web -- --outDir <隔离临时目录>`（Vite 8.3.8，生成入口与资源；未覆盖仓库现有构建输出）。
- **未验证**：真实 GitHub 权限/404、同步并发路径、MyGo 打包/WebView2 桌面冒烟、双实例与迁移；本轮未启动桌面应用、未访问 GitHub、未读取系统凭据、未操作真实应用数据。现有测试通过不等于 S1/A 阶段验收。

---

## 8. 禁止事项

1. 未获确认前，不开始 A1–A7/B1–B6 的实现。
2. 不修改 `seed/repos.json` 中的真实私有数据，除非 A7 任务明确授权；不得把私有 README 提交到 git。
3. 不修改用户真实 `.data`/JSON、不执行迁移、不改 GitHub Token/权限。
4. 不引入新依赖（包括 SQLite、状态库、UI 框架）除非任务书明确批准。
5. 不静默读取/使用 `gh auth token`；不把 Token 写入日志、导出、错误信息。
6. 不把 404/403/429/5xx 一律当成删除；不允许“解析失败就清空”。
7. 不绕过 `Store` 直接写 JSON；不删除 `.corrupt-*` 备份。
8. 不为了“看起来整洁”重构 `service.go`/`app.ts` 的大结构；v1.1 只做任务书范围。
9. 不覆盖 `docs/PROJECT.md`；如需更新，先提交变更说明。
10. 不把截图/构建产物/测试数据提交到仓库。

---

## 9. 实现报告模板

每次停止点提交：

```md
## 任务
A1 / S1 ...

## 分支与提交
branch: feat/v1.1-a
commit: <hash>
base: <main hash>

## 改动
- 文件：...
- 新增类型/接口：...
- 未改但受影响的模块：...

## 行为
- 正常路径：
- 404/403/429/5xx：
- 部分失败：
- 旧数据兼容：

## 测试
- `go test ./... -count=1`：通过/失败（附失败输出）
- `go test -race ./...`：...
- `npm run typecheck`：...
- Windows 冒烟：步骤/结果
- 未覆盖/跳过：原因

## 风险与决策
- 新增风险：
- 需要用户确认的偏差：
- 对 SPEC/DECISIONS 的修改：有/无

## 下一步
建议进入 ...，等待确认。
```

报告必须区分“已验证”“推断”“未验证”。没有测试结果的“完成”不算完成。

---

## 10. 新 Agent 的已知未知

在对应任务的验证记录中明确区分已验证与未验证，不能假设：

1. 细粒度 Token 缺 Contents 时，README 404 与 contents 403/404 的真实组合（D7 独立实验，须另行授权；不阻塞拟议的保守保留路径）。
2. `LockFileEx` 在 OneDrive/网络盘/只读目录的可用性；失败时只读模式是否可接受。
3. v1→v2 迁移在真实 8 项目/大 README 上的耗时、内存、回滚。
4. Health 权重在真实项目上的可解释性；用户是否接受 Release 不适用。
5. mytoken SQLite schema 版本/表名稳定性；ccusage `--instances` 的 Claude JSON。
6. Windows 第二实例/崩溃/迁移中断后的锁释放。
7. 50/200 项目下 GetSnapshot/推荐/趋势性能。
8. 非中国时区/DST 的周归属（当前仅 Asia/Shanghai 验证）。
9. `open_issues_count` 含 PR 的 UI 文案在全页面的一致性。
10. 截图中的旧文案/图可能与当前二进制不完全一致，发布前重拍。

---

## 11. 建议的 PROJECT.md 更新（未应用）

用户要求修改现有文档前先说明。建议在获批后对 `docs/PROJECT.md` 做以下替换，而不是覆盖全文：

1. **版本路线图**：把“v1.1 收件箱 / v1.2 趋势目标 / v1.3 Fork 本地 Agent / v2.0 SQLite”替换为：
   - v1.1-A 工程可靠性（A1–A7）
   - v1.1-B 项目管理（B1–B6）
   - v1.2 收件箱/保存视图
   - v1.3 趋势复盘/本地仓库/Fork 上游
   - v1.4 Agent 成本 PoC
   - v1.5 AI 周报
   - v2.0 规模/多账号/SQLite 评估
2. **P0 列表**：从六项改为 A1–A7 的可靠性门禁 + B1–B6 的最小闭环，并注明“Inbox 不在 v1.1”。
3. **健康度**：改为 v2 的 35/25/20/20，明确 Health 只衡量维护质量；stars/forks 移到 Reach；增加“未知不按 0/同步失败不降分”。
4. **产品边界**：增加“不是 Issue 管理器/编辑器/CI/通用 AI 聊天”，以及“AI 默认关闭、元数据优先”。
5. **Token/隐私**：写明细粒度最小权限、keychain 优先、不静默 gh、种子不含私有数据。
6. **文档索引**：增加 SPEC/A/B/TEST/DECISIONS/HANDOFF 链接；把本文件标为“提案待确认”。
7. **验收**：增加“A 通过才做 B”“关键路径 ≥60% 覆盖”“Windows 双实例/迁移/只读冒烟”。

未获确认前，`PROJECT.md` 保持原样。

---

## 12. 交接检查清单

- [x] SPEC、A/B 任务书、测试矩阵、决策/风险、交接说明已写入 `docs/`。
- [x] 规划/A0 阶段未修改 Go/TS/CSS/JSON/seed/Token/GitHub 设置；A1 修改见 §14。
- [x] 旧 `PROJECT.md` 未覆盖；更新建议已列出。
- [x] 当前分支/远程/构建基线已记录。
- [ ] 确认 B 阶段产品范围、健康权重、README 探测、快照和里程碑删除提案。
- [x] A0 本地基线及 A1 保守保留方案已验证，见 §7.5、§13–§14。
- [x] D9 采用进程内 ETag 与分页清单，见 §15。
- [x] A2–A7 已产出 Windows 本地候选，自动化和隔离桌面验收见 §15–§20。
- [ ] 真实环境联测与 A 阶段签收见 §20。B1 在签收后开始。

## 13. A1 实施计划（已执行）

建议先做 **A1 的保守保留路径**：修复现有数据丢失点，不启用 README 自动清空，不提前做 A2 缓存或 A3 schema。

1. **先写失败回归。** 针对 [详情抓取](../github.go#L386) 和 [同步合并](../service.go#L670)，用 `httptest.Server`、合成旧项目和隔离数据目录覆盖：README 成功后失败；commits 409 后保留历史和 activity；混合成功/失败；仓库未列出或被 fork 过滤；旧项目手动字段（含显式空 tags）不因同步而改写。旧版还会为旧项目的空 tags 自动补标签，[回归](../github_fetch_test.go#L57) 明确区分了已有项目与首次发现的新项目。
2. **收口请求语义。** 按 [A1 任务书](TASKS-v1.1-A.md#2-a1http-语义与-fetchresult) 的文件白名单，新建 `FetchResult[T]`、`FetchMeta` 和集中分类/动作；保留 HTTP 状态及脱敏诊断。生产地址固定，测试实例可注入 mock 端点；保持现有 API 版本、媒体类型、User-Agent 及验证连接行为。表驱动覆盖 ≥20 场景，包括空成功响应、`null`/非法/截断 JSON、限流 vs 权限、同 ID 移动、裸 304 等。
3. **将动作接入原 v1 同步。** 以仓库 ID 为稳定键，按字段应用结果：有效成功可替换；非权威状态保留旧字段；commits 与 activity 同步处理；新项目失败字段不伪造确认空。完整列表缺失只报告，分页失败/截断不提交半份清单，过滤不判缺失；不在同步中删除项目。不改既有 JSON schema、Token、种子或前端。
4. **验证并交付。** 按 [测试矩阵](TEST-MATRIX-v1.1.md#1-http-状态与数据动作a1) 记录“状态/动作/旧值”输出，复跑 §7.5 的 Go 测试、race、vet、格式与前端 typecheck；逐一列出已覆盖/延后的矩阵 ID。D7 不启用时将正向清空用例标为待批准，不当作已完成；A2 方可加条件请求、重试、取消，且开始前确认 D9。

## 14. A1 实施与验收记录（2026-11-23）

A1 代码本地提交：`feat/v1.1-a` · `c2876ad`。未推送，未创建 PR；本交接记录未混入代码提交。

- **抓取语义。** [集中状态动作](../fetchresult.go#L45) 和 [HTTP 分类](../http_semantics.go#L13) 区分普通 403、限流 403/429、401、裸 304、404/409 和暂时失败。非权威响应不写详情。只允许有效的 200 空正文/数组/对象替换为明确空值；拒绝 JSON `null`、错形、截断及超限正文。不转发错误正文、请求 URL 或凭据；只显示已校验的请求 ID。
- **同步合并。** [同步处理](../service.go#L670) 对同 ID 项目保留人工字段（含显式空标签）并独立应用有效详情，旧提交和周活动一起保留。401 中止整轮；分页失败、裸 304 或上限截断不提交清单。缺失只在同进程已观察到相同账号/凭据下的完整无交叠列表时报告 `MissingFromList`；换凭据、未建立范围证据和排除的 fork 均不推断，`Removed` 始终为 0。重定向仅以独立同 ID 元数据更新名称/URL，不沿用未验证的目标详情；同仓库 raw README 仅接受受信主机最终 200，不转发 Token。
- **覆盖范围。** A1 阶段已验证 A1-R-01–10、A1-D-01/02（裸 304）/03（默认 404 保留且不探测）/08/09、A1-C-01–09 和 A1-G-01–04。A1-D-04–06、D-10 的 Contents 探测及 D-03 正向清除等 D7 待确认；D-07 的专门 metadata 404 组合未单测（普通 404 保留已有 mock）。有效缓存、重试、验证时间和持久化质量分别待 A2/A3；Search 请求/解析和 Inbox 集成待 v1.2（A1-S-01–03），本阶段不发 Search 请求。
- **本地验证。** [部分同步回归](../github_fetch_test.go#L57) 在旧代码上先复现 README、提交/活动清空和空标签被替换，修复后通过；第二条先失败回归确认 fork 过滤和列表缺失曾会删除项目。最终 Go 全包测试 **62.5%** 语句覆盖率（A0 为 30.4%）；`go test -mod=readonly ./... -count=1 -cover`、`CGO_ENABLED=1 go test -mod=readonly ./... -race -count=1`（实际执行同步 worker）、`go vet -mod=readonly ./...`、`gofmt -l` 和 `npm run typecheck` 均通过。只用合成数据、临时文件和本地 HTTP 测试服务；未访问真实 GitHub、未运行桌面冒烟、未改前端或持久化 schema。

**A1 之后：D9 已确定，A2 见下文。README 自动清除仍不启用。**

## 15. A2 实施与验收记录（2026-11-24）

- **缓存。** [实现](../etag_cache.go) 仅缓存进程内经过校验的表示，包含页链接证据和已提交详情字段哈希。非匹配表示不发送 ETag；异常 304 至多再发一次无条件 GET。列表逐页走到末页，详情独立校验；未完整验证不发布新清单，不删除旧项目。缓存只随成功写入提交；本轮未访问的条目不延续。A5 加接真实导入/迁移失效；强制全量已有内部入口，不提前增加 UI。
- **请求控制。** [重试](../retry.go) 普通 REST 同轮共享限流门；单请求最多三次尝试、累计等待最多 4 秒，指数退避带抖动并尊重服务端给出的更晚时间。长限流直接返回安全提示；401/权限 403 不重试；Search 仍未启用。详情默认 4 worker，进度串行，支持请求/退避/调度取消。
- **提交。** [同步](../service.go) 直到提交点前仍可取消，不改变旧磁盘、内存快照、错误状态或已发布缓存。先写成功再替换内存；内部 `SyncRun` 区分 failed/partial/complete，不增加磁盘字段。`LastVerifiedAt` 在缓存中更新，字段质量落盘留给 A3。
- **本地验证。** [缓存与集成回归](../etag_cache_test.go) 及 [退避与竞态回归](../retry_test.go) 使用合成数据和本地 mock；覆盖无缓存、有效/无效 304、本地值篡改、Token/路径/分支变化、替换/强制失效、混合分页、限流、401/403、取消和 8/50 仓库预算。Go 全包测试 **68.7%**，`go vet`、`go test -race`、`gofmt`、TypeScript typecheck、`git diff --check` 通过。未触达真实 GitHub、真实数据、桌面入口或发布流程。

## 16. A3 实施与验收记录（2026-11-24）

- [字段质量](../fieldstate.go) 分别保留仓库、README、提交/活动、发布、语言的尝试、成功与验证时间。合法 200 写入，验证过的 304 只推进验证时间；失败保留旧值并标为 stale，首次失败标为 unknown。完整同范围列表中证实缺失的仓库只标记，不删除；D7 仍不启用自动探测/清空。
- [合并](../merge.go) 保留人工字段（含显式空标签）；未知集合以 `null` 保存，确认空以 `[]`/`{}` 保存，旧界面投影保持原数组/映射。暂用向后兼容的扁平 JSON 扩展，版本不变，A5 再迁移。
- [旧版 Health](../score.go) 对已确认数据保留算法，对未知数据不按零计分，对过期字段保留可信旧评分；确认的空提交仍用原公式。B2 之前不引入新权重。
- [同步服务](../service.go) 保留旧文本提示并附结构化条目（最多 20），未初始化返回错误，手动项目修改及同步先写盘再发布。仅使用本地 mock 和隔离文件；[回归](../quality_test.go) 与完整 Go 测试（**72.8%**）、vet、race、TypeScript typecheck、`git diff --check` 均通过。

## 17. A4 实施与验收记录（2026-11-24）

- [Windows/Unix 文件锁](../data_lock_file.go) 随写实例持有；冲突时只读，不开 Token、同步或迁移路径。临时文件只能由独占锁持有者清理。MyGo 常规二次启动交给第一窗口，文件锁另保留数据目录级隔离。
- [写入保护](../readonly.go) 在发布前检查文件身份、长度、mtime 和 SHA-256；同长度且 mtime 被恢复的外部修改也拒写。[UI](../src/app.ts) 复用警告样式，禁止设置/保存/同步但仍可浏览和导出。当前只读需关闭重开；D10 的重试按钮和网络盘语义不提前承诺。
- [Go 跨进程锁回归](../data_lock_test.go) 和 [工作区回归](../readonly_test.go) 验证冲突、正常退出和 kill 释放、独立目录以及外部修改；全量 Go 覆盖 **75.3%**、vet、race、TypeScript、Vite、diff 检查通过。Windows 权限限制的 symlink 子场景跳过，未验证 OneDrive/网络盘。
- Windows 本地 MyGo 测试构建中，外部测试进程持有合成工作区锁时横幅可见、同步按钮禁用，第二个实例正常退出、首个未退出、合成数据哈希不变。未通过资源管理器双击验证前台焦点，不改正式入口或真实数据。

## 18. A5 实施与验收记录（2026-11-24）

- [编解码](../migrate.go) 将状态存为嵌套 JSON v2（`github/content/manual/sync`）；旧同步质量没有证据则标为陈旧或未知，已记录的质量、人工字段、历史记录和数据均保留。旧 UI 仍用扁平投影。
- [JSON Store](../json_store.go) 只在持有工作区锁时迁移；先用独占创建写入逐字节备份、校验读回，再检查目标身份、原子替换。拒绝错误和更新版本文件，损坏不会用种子覆盖；只读可浏览旧版本而不迁移。重复打开 v2 不重写。
- [导出／导入](../workspace_transfer.go) 使用 v2 信封，显式选文件、预览项目数量、再次确认；先备份，再整体替换并作废同步缓存。取消、重复确认或预览后已有新写入均无效。导出不含凭据缓存，也不覆盖已有文件；项目资料仍可能私密。离线 WASM 预览不开放导入。
- [回归](../workspace_transfer_test.go) 覆盖备份、锁冲突、迁移失败、较新版本、预览取消/失效/重放、原样备份与导出校验。Go 全包测试 **76.6%**，vet、race、MyGo 绑定生成、TypeScript、Vite、隔离 Electron/Go WASM 和 diff 检查通过。未迁移真实工作区；原生导入对话框和迁移/损坏的整窗冒烟归入 A7。

## 19. A6 与 README 提示（2026-11-24）

- 优先读取系统凭据和 VibeDeck 专用变量。通用 GitHub 环境变量及 `gh` 需要显式授权。撤销授权会终止旧范围的在途请求并作废缓存。GitHub CLI 最多等待两秒，应用启动时跳过 CLI 查询。[令牌策略](../token_policy.go) · [凭据调用](../token.go)
- 设置页显示来源、最多末四位、权限提示和验证状态。401 提示重新授权并保留已保存的凭据。v1.1 读仓库所需权限为 Metadata 和 Contents 的 Read。[设置界面](../src/app.ts)
- 当 README 返回 404、同仓库的提交查询成功或得到经校验的 304，提示移到项目详情，保留上次内容并把字段记为陈旧或未知。本轮仍计为部分同步。提交也不可读时保留全局告警，显式 403 和 401 保留原有提示。自动探测和自动清空由 D7 另行决定。[字段提示](../fieldstate.go)
- 仓库重定向后按原 ID 复查失败时，保留旧元数据及内容，并在仓库字段中记录复查状态。README 和仓库复查均为 404 时，原记录完整保留。[身份复查回归](../github_fetch_test.go#L447)
- 合成回归验证各个凭据来源、限时调用、撤销后停止在途同步、401 保留凭据、错误脱敏、README 404 后的旧值保留及恢复。[来源测试](../token_policy_test.go) · [同步回归](../service_sync_policy_test.go)

## 20. A7 与 A 阶段本地验收（2026-11-24）

- 已生成 Windows x64 本地候选，大小 14,175,232 字节，SHA-256 为 `2BCD0FBE630A820967BDE7860ED634F8EDAE4A808B9F71FE4A86780CD8F535DA`。候选包含 A1–A7 与仓库身份复查修复，产品版本号为 1.0.0。[候选程序](../build/stage-a-final/windows-amd64/VibeDeck.exe)
- 内置数据为八个虚构示例，覆盖六个生命周期阶段。隐私回归校验演示资料、链接和渲染后的 README。此前生成的构建产物仍按其原始种子来源管理。[种子说明](../seed/README.md) · [隐私回归](../seed_privacy_test.go)
- Windows amd64 / Go 1.27.4 / MyGo 0.10.0 / Node 24.19.0 / WebView2。Go 全包语句覆盖率 **80.4%**。`go test -mod=readonly ./... -count=1 -cover`、`CGO_ENABLED=1 go test -mod=readonly ./... -race -count=1`、`go vet -mod=readonly ./...`、`gofmt -l`、TypeScript、Vite 和普通 MyGo 构建均通过。离线 Electron 预览的七项宿主测试与最终代码的 Go WASM 桥接通过。
- Windows 隔离冒烟验证首启八个示例和健康度、同工作区第二个实例退出、只读浏览和导出按钮、v1 原样备份和 v2 重启、README 404 项目提示、损坏件保留及其备份、启动参数脱敏。临时数据文件在提交前被截断或替换时会拒绝保存，原件保持完整。[Windows 冒烟脚本](../scripts/smoke-stage-a.ps1) · [保存回归](../store_test.go#L148) · [本机冒烟日志样例](../build/stage-a-smoke/runs/2c4f618f473f4e889d2052946d495246/first-launch/temp/vibedeck-a-smoke.log)
- 本机性能基线使用 Ryzen 7 9800X3D、合成 HTTP 服务与独占锁下的实际 JSON 提交。`go test -mod=readonly ./... -run '^$' -bench '^BenchmarkStageASync$' -benchmem -benchtime=8x -count=3` 的中位数据见下。分配量为每轮累计分配，使用十进制 MB。[基准测试](../stage_a_benchmark_test.go)
  - 8 项目每轮 34 次请求。全量约 10.0 ms、3.66 MB；复验约 9.2 ms、4.01 MB，33 个 304。
  - 50 项目每轮 202 次请求。全量约 26.4 ms、21.90 MB；复验约 28.1 ms、24.01 MB，201 个 304。
  - 200 项目每轮 803 次请求。全量约 89.4 ms、86.78 MB；复验约 180.9 ms、93.64 MB，802 个 304。复验实测 109–304 ms，首次长跑曾遇到一次暂时连接失败，固定轮数重跑通过。304 节省响应正文。跨版本性能对比留待具备同等测试基线时进行。
- 本节记录集中修复前的 A1–A7 候选。原生选择器及后续回归以 A-FIX 的验收记录为准。[验收矩阵](TEST-MATRIX-v1.1.md#71-a-阶段本机验证记录)

## 21. A-FIX 集中修复候选（2026-11-24）

- AF1–AF5 已按顺序修复并逐组回归。AF6 完成完整 Go、竞态、前端、MyGo Windows 构建、原生隔离冒烟与导入导出选择器验证。最新 Go 语句覆盖率 **80.7%**。[修复与验证报告](A-FIX-REPORT-v1.1.md)
- 候选产品版本为 **1.0.0**，使用 JSON v2。正常 Windows x64 程序和安装包的字节数、SHA-256 与已知边界见报告。真实账号联测、桌面托盘和系统层剩余验证仍待安排。[候选构建](A-FIX-REPORT-v1.1.md#候选构建)
- 当前由开发方交接给独立复测。收到正式签收后才进入 B 阶段。
