# v1.1-A 开发任务书：工程可靠性

- 状态：**提案，待确认**；不得据此开始编码。
- 前置阅读：`docs/SPEC-v1.1.md`。
- 目标：在不动产品主流程的前提下，把同步、数据、锁、Token、测试做成可交付的工程底座。
- 门禁：A1–A7 全部验收通过后，才允许开始 B1。A 阶段不实现 Inbox、目标/周计划、四维 UI。

---

## 0. 通用规则

### 0.1 工作方式

- 使用 A 阶段分支 `feat/v1.1-a`，每个任务独立提交；未经用户授权不推送、不创建 PR。
- 不直接提交 `main`；不在任务中顺手重构无关文件。
- 任务串行执行：A1 → A2 → A3 → A4 → A5 → A6 → A7。共享文件较多，禁止并行改 `github.go`/`service.go`/`model.go`。
- 每个 PR 必须包含：变更说明、测试命令与结果、手动验证记录、剩余风险。
- 不新增 npm 依赖；Go 依赖只允许 A4 将已有的 `golang.org/x/sys` 变为直接依赖。应用不新增 cgo 源码或依赖；Windows amd64 的 `go test -race` 验证环境使用 `CGO_ENABLED=1` 与 GCC。
- 不修改用户真实数据；测试使用临时目录/fixture。迁移测试使用仓库内副本。

### 0.2 固定接口契约

后续任务不得另造同义类型：

| 类型 | 定义任务 | 用途 |
|---|---|---|
| `FetchStatus`/`FetchMeta`/`DataAction` | A1 | HTTP 业务状态与数据动作 |
| `ETagEntry` | A2 | 条件请求缓存 |
| `FieldState`/`DataQuality`/`MetricInt` | A3 | 字段可信度 |
| `State`/`Project`/`ProjectManual`/`ProjectSync` | A5 | v2 持久化 |
| `DataLock`/`ReadOnlyReason` | A4 | 跨进程写锁 |

A1–A3 可以先在扁平 `Project` 上工作；A5 再映射到嵌套 v2。但类型名、JSON 名、语义必须与 SPEC 一致，A5 只做搬迁，不改行为。

### 0.3 测试环境

- Go 1.27.4；`GOROOT=<workspace>\tools\goroot`；`GOPATH=<workspace>\.gopath`；`GOCACHE=<workspace>\.gocache`。
- 当前环境 `C:\Users\45181\AppData\Local\Temp` 被拒绝，测试必须设 `GOTMPDIR`/`TMP`/`TEMP` 到工作区 `.gotmp`。
- `go test ./...`、`go test -race ./...`、`go vet ./...`、`gofmt -l .` 必须干净。
- 前端验收至少跑 `npm run typecheck`；A1–A3 不改 UI。A4 的只读提示/交互须先确认 D10 和修改范围；A5 只允许必要的启动错误提示，A6 限 Token 设置。A 阶段不做产品新视图。

---

## 1. 任务依赖

```text
A1 HTTP 语义/FetchResult
  └─> A2 ETag/重试/取消
        └─> A3 字段质量/合并/同步覆盖
              └─> A4 单实例/数据锁/只读
                    └─> A5 Store v2/迁移/导入导出
                          └─> A6 Token 最小权限/来源同意
                                └─> A7 测试矩阵/种子隐私/验收
```

A4 依赖 A3 的数据路径/状态；A5 迁移必须使用 A4 的锁。不得调换 A4/A5。

---

## 2. A1：HTTP 语义与 FetchResult

### 目标

消除“404/403/5xx 直接清空旧数据”的路径；所有 GitHub 请求返回统一的业务状态 + 原始 HTTP 状态 + 数据动作。

### 允许修改

- 新增：`fetchresult.go`、`http_semantics.go`、`http_semantics_test.go`、`github_fetch_test.go`。
- 修改：`github.go`、`service.go`（仅同步结果处理）、`model.go`（仅新增同步警告类型，如需要）。
- 不修改：`store.go`、`model.go` 的持久化 schema、前端、Token 逻辑。

### 必须实现

1. `FetchStatus` 具名类型 + 全部常量：`ok/not_modified/absent_confirmed/unauthorized/forbidden/rate_limited/transient_error/unavailable/empty_confirmed/moved`。
2. `DataAction`：`replace/keep/clear_confirmed/mark_unavailable/metadata_only/noop`。
3. `FetchMeta`：HTTPStatus、ETag、Last-Modified、RetryAfter、RateResetAt、Location、Message、RequestID、FetchedAt。
4. `FetchResult[T]` 内部泛型；`Valid()`/`IsAuthoritative()`/`DefaultAction()` 唯一映射入口。
5. 按 SPEC 4.2 实现每个 endpoint 的映射：repo/readme/commits/releases/languages/search 骨架（Search 可只定义类型，v1.2 接入）。
6. README 404 默认 `Keep`。若 D7 经确认，才按 SPEC §4.3 启用同仓库/同引用的完整 Contents 探测；只有确认根目录、`.github`、`docs` 均无候选才 `clear_confirmed`，任何探测不完整或失败均保留。
7. 404/409/422/403/429/5xx 一律不得删除项目或手动字段。Commits 409 不证明空仓库；可解析的成功空数组/空对象按相应端点的成功结果处理，`null`/截断/格式错误不视为确认空。
8. 完整列表同范围缺失：保留项目并报告 `MissingFromList`；A3 再持久化字段/仓库质量。分页不完整或 fork 过滤不推断缺失；同步不增加 `SyncReport.Removed`。
9. 错误消息脱敏；`SyncWarning` 带 endpoint/status/requestID（可选）。
10. 旧调用点全部迁移到新类型；删除 `isNotFound` 驱动的清空分支。

### 不能破坏

- 成功路径仍能显示 README/commits/releases/languages。
- 已有手动字段完全保留。
- GitHub API version/User-Agent/Accept 行为不变。
- 现有 `go test`/typecheck 通过。

### 测试

- 表驱动：每个 endpoint × 200/304/401/403/404/409/422/429/500/超时，断言 `Status`、`Action`、是否保留旧值。A1 的裸 304 仅保留，不发条件请求或更新验证时间。
- README：默认 404 → keep；D7 获确认后按 SPEC §4.3 验证完整缺失才 clear。401/403/404/429、任一目录仍有候选或探测不完整、repo/ref 不符均 keep。
- 列表缺失项目 → 保留；显式删除才移除。
- 错误消息不含 token。
- `httptest.Server` mock；不得访问真实 GitHub。

### 验收

- 任一非权威状态都不会把旧 `Readme/Commits/Releases/Languages` 置空。
- 所有状态都有唯一动作；无裸 `if status == 404 { clear }`。
- `go test ./...` 与 `-race` 通过；新增测试覆盖矩阵至少 20 个用例。

### 交付格式

- PR 描述列出状态表实现位置、旧清空点清单、测试统计。
- 附一个“部分失败保留旧数据”的测试输出。

---

## 3. A2：ETag、重试、退避、取消

### 目标

减少请求、避免 304 破坏数据、避免限流下重复全量请求；同步可取消。

### 允许修改

- 新增：`etag_cache.go`、`etag_cache_test.go`、`retry.go`、`retry_test.go`。
- 修改：`github.go`、`service.go`、`model.go`（仅 `ETagEntry` / `SyncRun`）、`fetchresult.go`。
- 不修改：Store v2 迁移、前端、Token。

### 必须实现

1. `ETagEntry` 按 SPEC 6.1：Key、RepoID、Endpoint、URL、AuthID、Accept、APIVersion、ETag、LastModified、ValueHash、ValuePresent、FetchedAt、LastStatus。
2. 条件请求：仅当值存在且 hash 匹配、AuthID/URL/参数匹配时发送 `If-None-Match`。
3. 304 处理：有效缓存 → keep + 更新 `LastVerifiedAt` + confirmed；缓存缺失/损坏 → 无条件 GET 一次；仍 304 → `TransientError`，不清空。
4. 失效：token/账号变化、导入/替换、仓库重命名、默认分支/ref 变化、API version/Accept/query 变化、schema 迁移、强制刷新。
5. 分页：仓库列表/搜索按“完整清单”提交；任一分页失败保留旧清单；不得因部分页删除项目。
6. 重试：429/5xx/超时/网络错误指数退避 + jitter；尊重 `Retry-After` / `X-RateLimit-Reset`；401/403 权限不重试。
7. 取消：现有 `context.Context` 贯穿请求、退避和 worker 调度，不在 A2 新增前端取消控件。提交点前取消时停止新请求并丢弃已完成的本轮暂存结果，旧内存/磁盘状态不变（含错误状态和缓存）；提交点后不承诺回滚。
8. 同步预算/并发：默认 4 worker；可配置；不得对 Search 与 REST 共用同一限流桶的假设。
9. 同步进度：每个 repo 完成原子递增；进度回调加锁或串行化；修复 `lastAt` data race。
10. `SyncRun` 记录开始/结束、覆盖状态、错误数、是否完成；仅完整成功可标记 `Complete`。

### 不能破坏

- 首次同步、无 Token 公开同步、私有仓库同步仍可用。
- 分页 100/页、最多 10 页的边界；超过 10 页时明确警告，不静默截断。
- 旧数据在 304 后仍可读。

### 测试

- ETag 命中 → 304；无缓存 → 200；hash 损坏 → 200；token 变化 → 不发送旧 ETag。
- 重命名/URL 参数变化 → 失效。
- 分页：第 1 页 304、第 2 页 200 变化；第 2 页失败保留旧清单。
- 429 带 Retry-After/Reset；5xx 重试；401 不重试。
- context 取消：在请求中取消，断言不再发新请求、旧数据不变。
- `go test -race` 覆盖进度并发。

### 验收

- 304 永不触发删除；无有效缓存时不发条件请求。
- 限流不产生请求风暴；可用重置时间传到现有诊断输出，不新增 UI。
- 提交前取消不写盘、不发布新状态；进度不倒退。
- 新增测试覆盖 15+ 场景。

---

## 4. A3：字段质量、合并、同步覆盖

### 目标

把“零值/未知/过期”变成一等公民；同步失败不得清空旧数据，也不得让 Health 突然下降。

### 允许修改

- 新增：`fieldstate.go`、`merge.go`、`merge_test.go`、`quality_test.go`。
- 修改：`model.go`（新增 FieldState/MetricInt/Quality 字段）、`github.go`（返回 FetchResult 后的 detail）、`service.go`（合并与保存）、`score.go`（只改“未知不当零”的最小逻辑；v2 公式在 B2）。
- 不修改：Store 版本/迁移（A5）、锁（A4）、前端（B）。

### 必须实现

1. `DataQuality` 四值 + `FieldState`；字段至少覆盖 `repo/readme/commits/releases/languages`。
2. `FieldState` 时间语义：LastAttemptAt / LastSuccessAt / LastVerifiedAt / Message / RequestID。
3. `merge.go`：旧 Project + 新 FetchResult → 新 Project；规则：
   - authoritative 200 → 替换字段；
   - 304 → 保留 + verified；
   - absent/empty confirmed → 清除对应字段（只清该字段）；
   - 非权威 → 保留旧值，质量 stale/unknown；
   - 手动字段永远保留；
   - 列表缺失 → 保留项目，标记 unavailable。
4. 空切片/nil 语义：unknown 用 nil + state；confirmed 空用 `[]` + confirmed；不得互相覆盖。
5. 健康计算：
   - 未知字段不得按 0 计入；
   - 同步失败时沿用旧值/旧评分，不得因空值重算下降；
   - 旧公式可继续使用，但必须跳过 unknown 或保留旧 Health；B2 再替换为 v2。
6. 同步警告结构化：endpoint/status/message/requestID；UI 可读；最多 20 条。
7. 修复 `findLocked` 的 nil 解引用：未 Init 时返回明确错误，不 panic。
8. `runSync` 不再用 `projectFromGitHub` 无条件覆盖；统一走 merge。
9. 保存失败时不得把内存状态标记成已同步；保留旧文件。

### 不能破坏

- 成功同步后数据与 v1 一致（除新增质量字段）。
- 手动 stage/tags/notes/nextStep/pinned 保留。
- 现有测试全部通过；旧 JSON 仍可加载（A5 前用扁平结构兼容）。

### 测试

- 200 替换；304 保留；404 保留；空确认清空；部分失败保留。
- unknown 不按 0：空 README unknown vs confirmed empty；commits nil vs []。
- Health 在失败后不下降（同一旧值）。
- 列表缺失保留项目。
- 并发调用 `GetProject` before Init 返回 error，不 panic。
- `go test -race`。

### 验收

- 构造“README 200 后下一次 500”：旧 README 仍在，质量 stale，Health 不降。
- 构造“repo 200 + commits 500”：旧 commits 保留，新项目 commits unknown，Health 不把 0 当真实。
- 所有手动字段保留。

---

## 5. A4：单实例、数据锁、只读模式

### 目标

防止两个进程同时改同一份 JSON；MyGo 锁失效时也不破坏数据；迁移/保存有独占保证。

### 允许修改

- 新增：`data_lock.go`、`data_lock_windows.go`、`data_lock_unix.go`、`readonly.go`、`data_lock_test.go`。
- 修改：`main.go`、`service.go`、`store.go`（仅保存入口/锁检查）、`model.go`（ReadOnlyReason/Snapshot 字段）。
- 新增直接依赖：`golang.org/x/sys`（已在 go.sum，不新增模块）。
- 不修改：HTTP 语义、ETag、迁移内容（A5）。

### 必须实现

1. `main.go`：`mygo.App.RequestSingleInstanceLock()`；false 时退出；`OnSecondInstance` 聚焦已有窗口。
2. 数据锁接口：
   ```go
   type DataLock interface {
       Acquire(ctx context.Context) error
       Release() error
       Path() string
   }
   ```
   Windows：`LockFileEx`（独占、非阻塞）；Unix：`flock(LOCK_EX|LOCK_NB)`；锁文件 `<data>/.vibedeck.lock`。
3. 锁失败：进入只读模式，不写、不迁移、不同步写数据；UI 横幅；保存/同步/设置返回明确错误。
4. 只读模式仍允许：浏览、查看详情、导出、复制路径；不显示会误导的“保存成功”。
5. 保存前检查锁仍持有 + 文件 `mtime/size` 与加载时一致；不一致拒绝覆盖，提示重新加载。
6. MyGo 锁正常但数据锁失败：只读，不退出；MyGo 锁 false：退出。
7. 路径规范化：`filepath.Abs` + 尽量 `EvalSymlinks`；不同数据目录可并行；同一目录别名识别。
8. 迁移（A5）在锁内；A4 提供接口，不写迁移逻辑。
9. 崩溃或退出时由 OS 释放锁。A-FIX 使用独立暂存名，遗留暂存文件不影响立即重启；仅持有独占锁时回收超过 1 小时、明确由应用命名的暂存文件。锁文件保留。
10. 错误分类：`ErrLocked`、`ErrReadOnly`、`ErrDataChanged`；UI 可区分。

### 不能破坏

- 正常启动、窗口打开、自动化测试可运行。
- 数据目录覆盖仍有效；`VIBEDECK_DATA_DIR` 同时重定向 WebView2 缓存的现有行为。
- 单实例第二启动不产生第二个写者。

### 测试

- 子进程 A 持锁；B 启动 → 只读；A 退出 → B 重试可写。
- 崩溃 kill 后锁释放。
- 保存时外部改文件 → 拒绝覆盖。
- 不同数据目录并行可写；同一目录别名只读。
- 迁移占位测试（A5 前可测锁被调用）。
- Windows 冒烟：双击第二次，第一窗口聚焦，第二进程退出。

### 验收

- 两个进程不可能同时写同一文件（测试证明）。
- 锁不可用时不会写入/迁移，只读提示清楚。
- 崩溃不留下需要手动删除的锁。
- `go test -race` 通过。

---

## 6. A5：Store v2、迁移、导入导出

### 目标

把扁平 v1 数据安全迁移到嵌套 v2；损坏文件不再被 seed 覆盖；导入/导出可回滚。

### 允许修改

- 新增：`json_store.go`、`migrate.go`、`migrate_test.go`、`store_v2_test.go`。
- 修改：`model.go`（State/Project 嵌套）、`store.go`、`service.go`、`main.go`。
- 修改 `docs/` 仅在用户确认后；任务本身不要求改文档。

### 必须实现

1. `State{Version:2,...}`、`Project{GitHub,Content,Manual,Sync}`、`ProjectManual`、`ProjectSync`、`WeeklyPlans []WeeklyPlan`（空数组即可）、`InboxItem` 骨架（空）。
2. `Store` 接口 + `JSONStore`；Load/Save/Close；路径/权限/原子写 + fsync。
3. 迁移：
   - `Version==2` 加载；
   - `Version>2` 拒绝写；
   - `Version==0/1` 备份 → 映射 → 临时写 → 读回校验 → rename → 保留备份；
   - 字段质量按 SPEC §7.2：保留有效 A3 字段状态；原始 v1 有可辨识旧值标 stale，缺失/空值证据不足标 unknown；不从全局 `SyncStatus=="ok"` 推断 confirmed。旧值原样保留，ETag 清空；
   - 保留已有合法快照/计划，但不生成新 Health 趋势点，也不把旧 `Health` 当作 v2 的确认分数；B6/D19 再决定迁移基线；
   - 幂等；失败回滚；不得半写。
4. 损坏文件：备份 `.corrupt-*`，**不得 re-seed 覆盖**；返回可恢复错误；UI 至少显示备份路径（最小实现可错误弹窗）。
5. `dataVersion` 常量从 1 → 2；禁止静默降级。
6. 导入：
   - 校验 schemaVersion/结构/ID 唯一/字段范围；
   - 预览项目数；
   - 备份当前；
   - 替换 + 清 ETag + 重建统计/健康；
   - 失败回滚。
7. 导出：schemaVersion/appVersion/exportedAt；不含 token/ETag/日志/缓存；0600。
8. 旧 v1 导出无版本：拒绝自动导入，提示仅查看。
9. `State` 保存前验证：重复 ID、空 stage、超长 notes/tags、重复周计划、Inbox ID 冲突。
10. 读取后 `normalize` 只补默认值，不修改手动内容。

### 不能破坏

- 首次启动无文件仍从 seed 创建 v2。
- 现有项目、手动字段、README/commits/releases 不丢。
- 前端 `ProjectCard` 字段兼容（A5 只改后端投影，不改 UI 依赖字段名）。
- 旧测试可迁移为 v2 fixture；不得删测试覆盖。

### 测试

- v1 fixture → v2：项目数、ID、manual 字段、README/commits、stage/tags/notes 保留。
- Version 2 加载幂等；Version 3 拒绝。
- 迁移写入失败/rename 失败 → 原文件不变，备份存在。
- 损坏 JSON → 备份且不覆盖。
- 导入校验失败 → 当前数据不变；导入成功 → ETag 清空。
- 导出无 token/ETag。
- 并发迁移由 A4 锁保护（集成测试）。

### 验收

- 任意迁移失败都不丢原始 v1 文件。
- 损坏文件不会被 seed 覆盖。
- v1→v2→重启→数据一致。
- 导入/导出可逆（导出再导入，除 ETag/时间戳）。

---

## 7. A6：Token 最小权限与来源同意

### 目标

不再静默使用高权限 Token；明确来源/权限/失效；不泄露。

### 允许修改

- 新增：`token_policy.go`、`token_policy_test.go`。
- 修改：`token.go`、`service.go`、`model.go`（SettingsView/ConnectionInfo 增加来源/警告字段）、`src/app.ts`（设置页文案/按钮）、`src/mygo.ts`（生成）。
- 不修改：同步语义、Store v2。

### 必须实现

1. Token 来源：keychain / `VIBEDECK_GITHUB_TOKEN` / env `GITHUB_TOKEN`/`GH_TOKEN` / `gh auth token` / none。
2. 优先级：keychain > 专用 env > 显式同意的通用 env/gh；未同意的通用 env/gh 不用于私有同步。
3. 首次检测到 env/gh：设置页/横幅要求选择“使用（权限较大）”或“改用细粒度 Token”；选择持久化在 Settings（`AllowExternalToken bool`），但不存 token。
4. `gh auth token` 不静默：未同意时只允许公开数据；`gh` 调用有超时，失败不阻塞启动。
5. 细粒度权限指引：v1.1 使用 Metadata/Contents Read；Issues/Pull requests Read 仅在 v1.2 Inbox 启用时说明；明确不需要 delete_repo/workflow/admin/security。
6. Classic token/宽权限警告：可保存但显示风险；不自动推荐。
7. 401：标记 invalid，保留 secret，提示重新授权；不自动清除。
8. Token 不可写日志/JSON/导出；掩码仅末 4 位；错误脱敏。
9. SettingsView 增加：`TokenSource`、`TokenExternal`、`TokenWarning`、`TokenValid`（不返回 token）。
10. 设置页只对 keychain token 显示“删除”；外部 token 显示“来源”与“停止使用”说明。

### 不能破坏

- 现有 keychain token 用户无感。
- `gh auth token` 公开仓库路径仍可用。
- 无 Token 公开同步仍可用。

### 测试

- 来源优先级；未同意 env/gh 不用于私有；同意后可用。
- 401 不清 secret；日志/JSON 不含 token。
- SettingsView 不泄漏 token；外部来源无删除按钮。
- `gh` 超时降级不阻塞。

### 验收

- 任何路径都不会静默用 `gh` 高权限 token 同步私有数据。
- 设置页清楚显示来源/风险/权限建议。
- 测试覆盖 6 种来源组合。

---

## 8. A7：测试矩阵、种子隐私、验收

### 目标

让接手者能重复验证 A 阶段；移除真实私有 README 的随包分发风险；形成验收记录。

### 允许修改

- 新增/修改：`*_test.go`、`testdata/`、`seed/repos.json`（仅脱敏/替换）、`seed/README.md`（说明）、`main.go`（日志脱敏）、`docs/TEST-MATRIX-v1.1.md`（用户确认后）。
- 不修改：业务行为；A1–A6 的接口。

### 必须实现

1. 种子隐私：
   - 移除 `seed/repos.json` 中真实私有仓库 README/提交内容；
   - 私有项目用占位描述/空 README，或改为合成示例；
   - 保留真实公开项目可展示，但需确认无敏感信息；
   - 首启仍能展示 8 个项目卡片与健康度。
2. 日志脱敏：Authorization/token/敏感 query 不落盘；错误信息统一过滤。
3. 测试矩阵落地：A1–A6 的单元/集成/Windows 冒烟用例全部有对应测试或手动记录。
4. `go test -race ./...`、`go vet ./...`、`gofmt -l .`、`npm run typecheck`。
5. Windows 冒烟脚本/步骤：双实例、只读、迁移、损坏恢复、WebView2 启动。
6. 性能基线：8/50/200 项目同步的请求数、耗时、内存；不得明显退化。
7. 验收记录模板：命令、环境、结果、截图/日志路径、未覆盖项。

### 不能破坏

- 首启演示仍可看；现有公开项目截图可复现（可接受数据变化）。
- 不把测试 fixture 提交为真实用户数据。
- 不引入外部服务依赖。

### 验收

- 种子中不再含真实私有 README/commit 内容。
- 测试矩阵所有 P0 项通过；P1 项有明确豁免记录。
- 双实例/迁移/损坏恢复手动验证通过。
- 交付验收报告，A 阶段可移交 B。

---

## 9. A 阶段完成标准

- A1–A7 全部验收；无 P0 缺陷。
- 非权威 HTTP 状态不会清空数据；README 404 不误删。
- 304 不破坏完整性；ETag 错配可恢复。
- 两进程不能同时写；锁失败只读。
- v1→v2 迁移可回滚；损坏不覆盖。
- Token 不静默、不泄露。
- 测试矩阵/冒烟记录齐全；种子隐私清理完成。
- 用户确认 A 验收后，才允许开始 B1。
