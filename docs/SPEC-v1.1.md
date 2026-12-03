# VibeDeck v1.1 技术规格（交接版）

- 状态：**提案，待用户确认**。本文不授权编码。
- 日期：2026-11-22
- 适用版本：v1.1.0；本文同时定义 v1.2 的 Inbox 接口边界。
- 目标读者：未参与前期讨论的新开发 Agent。
- 相关文档：`README.md`、`docs/PROJECT.md`、`TASKS-v1.1-A.md`、`TASKS-v1.1-B.md`、`TEST-MATRIX-v1.1.md`、`DECISIONS-RISKS-v1.1.md`、`HANDOFF-v1.1.md`。

> 本文只新增规划文档，不修改现有 `README.md`、`docs/PROJECT.md` 或任何业务源码。`PROJECT.md` 的更新建议单独列在 `HANDOFF-v1.1.md`，需用户确认后才可覆盖。

---

## 1. 产品定位与范围

### 1.1 定位

VibeDeck 是本地优先的个人 GitHub 项目组合管理桌面应用。它不是 GitHub 的替代品，也不是通用项目管理、代码编辑器、CI 或 AI 聊天工具。

核心问题只有三个：

1. 我有哪些项目？
2. 哪些在推进，哪些停滞，哪些需要关注？
3. 今天/本周最值得推进什么？

产品闭环：

```text
同步 -> 收件箱 -> 本周聚焦 -> 行动 -> 复盘
```

### 1.2 四个独立维度

| 维度 | 回答的问题 | 数据性质 | 是否自动评分 |
|---|---|---|---|
| Health 健康 | 这个仓库维护得怎么样？ | 维护质量 | 是，0–100，可解释 |
| Reach 触达 | 外部反馈如何？ | 星标、fork、未关闭事项等事实 | 否，只展示事实 |
| Momentum 动量 | 最近有没有推进？ | 提交、发布、里程碑、活跃周 | 否，v1.1 只展示事实 |
| Priority 优先级 | 对我有多重要？ | 人工 P0–P3、目标日期、理由 | 人工设置，不自动推断 |

四维不得合并成一个“综合分”。Health 不包含 stars/forks/open issues；Priority 不由 Health 自动推导。

### 1.3 v1.1 范围

v1.1 分为两段，A 必须先于 B：

- **v1.1-A：工程可靠性**。HTTP 语义、数据可信度、ETag、同步合并、数据锁、v2 迁移、Token 最小权限、测试。
- **v1.1-B：项目管理**。目标/里程碑/优先级、四维展示、周计划与 WIP、NEXT MOVE、默认排序、质量提示与 UX。

### 1.4 明确不做

- 不做完整 Issue/PR 管理器，不在 v1.1 做 Inbox UI（Inbox 是 v1.2）。
- 不做 Notifications、Security、Dependabot（需要额外权限，v1.2 之后）。
- 不做 SQLite/FTS5（v2.0 条件触发）。
- 不做本地仓库状态、Fork 上游追踪（P1）。
- 不做 Agent 成本正式接入（v1.4 PoC）。
- 不做 AI 周报/聊天（v1.5）。
- 不做多账号/组织仓库（v2.0）。
- 不重构为多 package 大架构；v1.1 允许在根 package 增加文件。

---

## 2. 已确认与待验证

### 2.1 已确认

- 四维独立；Health 只衡量维护质量；Reach 只展示事实；Momentum 暂不评分；Priority 人工设置。
- JSON v2 + `Store` 接口；SQLite 延后。
- 细粒度 Token 最小权限；不静默使用高权限 `gh` Token。
- v1.1 拆 A/B；A 是 B 的门禁。
- Inbox v1.2 只做本地规则 + Issues/PR；Action 与 Watch 分离。
- NEXT MOVE 规则可解释，不做黑盒。
- Agent 成本 v1.4 先 PoC，不先冻结 schema。
- AI 默认关闭，默认只发元数据，不自动写入。

### 2.2 已验证的第三方事实

| 事实 | 证据 | 影响 |
|---|---|---|
| MyGo 0.10 有单实例 API | `.gopath/pkg/mod/github.com/egoist/mygo@v0.10.0/single_instance.go:50-65`，`func (a *Application) RequestSingleInstanceLock() bool` | 可用于第一道实例互斥；不能替代数据锁 |
| 第二实例回调 | 同文件 `:191-194`，`OnSecondInstance(func(args []string, workingDir string))` | 第二实例可聚焦第一窗口 |
| MyGo 锁失败会当作首实例 | 同文件 `:99-104` | 必须增加数据目录锁与只读模式 |
| ccusage session JSON 无项目路径 | 实际 `ccusage session --json`（20.0.51）字段 `agent/period/modelsUsed/modelBreakdowns/totalCost`，无 `projectPath/cwd/sessionId` | ccusage 只能做成本/模型来源，不能单独做项目归因 |
| mytoken 内部模型有项目/会话 | `.tmp/research/mytoken` 的 `UsageEvent.ProjectPath`、`SessionMeta.Project`、`SessionRow.Breakdown` | v1.4 可做只读适配器，但需验证 SQLite schema |
| mytoken 无公开 session/export CLI | `internal/cli/cli.go` 只有 summary/daily/doctor/scan/key/statusline/quota | 不能把“mytoken 导出”当作已存在接口 |

### 2.3 待开发阶段验证的假设

- README 404 后 `contents/` 探测能否可靠区分“无 README”和“无 Contents 权限”。
- 细粒度 Token 在缺 Contents 权限时返回 403 还是 404；两种都要按“不可确认”处理。
- `LockFileEx` 在用户数据目录、OneDrive/网络盘上的行为；失败时进入只读。
- mytoken SQLite schema 的版本字段与表名稳定性。
- ccusage `--instances` 的 Claude JSON schema（当前环境无 Claude 数据，未验证）。
- Windows 上第二次启动、迁移中断、崩溃后的锁释放。

---

## 3. 数据模型 v2

### 3.1 顶层状态

```go
type State struct {
    Version    int       `json:"version"` // 2
    User       UserProfile
    Settings   Settings
    Projects   []*Project
    WeeklyPlans []WeeklyPlan
    Inbox      []InboxItem
    Snapshots  []ProjectSnapshot
    SavedViews []SavedView // v1.2 起使用，v1.1 可为空
    SyncRuns   []SyncRun   // 最近 20 次，诊断用
    FocusOverride *FocusOverride
    CreatedAt  time.Time
    UpdatedAt  time.Time
}
```

约束：

- `Projects` 按 GitHub repo ID 唯一；禁止重复 ID。
- `WeeklyPlans` 按 `WeekStart`（本地周一，`YYYY-MM-DD`）唯一。
- `Inbox` 按稳定 ID 唯一；`Snapshots` 每个项目每天最多一个。
- 任何手动字段（stage/tags/goal/priority/notes/nextStep/pinned/milestones）不被同步覆盖。
- 文件级 `Version` 是唯一迁移依据；未知高版本必须拒绝写入。

### 3.2 Project

```go
type Project struct {
    ID      int64        `json:"id"`
    GitHub  GitHubData   `json:"github"`
    Content ProjectContent `json:"content"`
    Manual  ProjectManual  `json:"manual"`
    Sync    ProjectSync    `json:"sync"`
}

type GitHubData struct {
    Name, FullName, Description, URL, Homepage string
    Language string
    Topics   []string
    Stars, Forks, OpenIssues, SizeKB int
    License, DefaultBranch string
    Private, Fork, Archived bool
    CreatedAt, UpdatedAt, PushedAt time.Time
}

type ProjectContent struct {
    Readme        string
    ReadmePresent bool
    Commits       []Commit   // 最多 30 条展示
    Releases      []Release  // 最多 5 条展示
    Languages     map[string]int64
    Activity      []int      // 12 周，旧到新；UI 用最近 8 周算 Cadence
}

type ProjectManual struct {
    Stage          Stage
    Tags           []string
    Goal           string
    TargetDate     string // YYYY-MM-DD，本地日期；空=未设置
    Priority       Priority // "" | P0 | P1 | P2 | P3
    PriorityReason string
    Milestones     []Milestone
    Blocked        bool
    BlockerNote    string
    Notes          string
    NextStep       string
    Pinned         bool
}

type ProjectSync struct {
    Fields        map[FieldKey]FieldState
    ETags         map[string]ETagEntry
    LastFullSync  time.Time
    RepoState     ResourceState // available | unavailable | unknown
}
```

`ProjectCard` 是给前端的扁平投影，必须包含：

- 原 v1 卡片字段；
- `HealthView`、`ReachView`、`MomentumView`；
- `Priority`、`TargetDate`、`Goal`、`Blocked`、`MilestoneDone`、`MilestoneTotal`；
- 每个字段的质量摘要，至少 `RepoQuality`、`ReadmeQuality`、`CommitsQuality`、`ReleasesQuality`。

`ProjectDetail` 在卡片基础上增加 `ReadmeHTML`、完整 `Commits`/`Releases`、`HealthParts`、`FieldStates`、`Manual`。

### 3.3 字段可信度

```go
type DataQuality string
const (
    QualityConfirmed     DataQuality = "confirmed"
    QualityStale         DataQuality = "stale"
    QualityUnknown       DataQuality = "unknown"
    QualityNotApplicable DataQuality = "not_applicable"
)

type FieldKey string
const (
    FieldRepo     FieldKey = "repo"
    FieldReadme   FieldKey = "readme"
    FieldCommits  FieldKey = "commits"
    FieldReleases FieldKey = "releases"
    FieldLanguages FieldKey = "languages"
)

type ResourceState string
const (
    ResourceAvailable   ResourceState = "available"
    ResourceUnavailable ResourceState = "unavailable"
    ResourceUnknown     ResourceState = "unknown"
)

type FieldState struct {
    Quality       DataQuality
    Applicable    bool
    FetchStatus   FetchStatus
    HTTPStatus    int
    LastAttemptAt time.Time
    LastSuccessAt time.Time // 200 成功写入内容的时间
    LastVerifiedAt time.Time // 304/200 确认内容仍有效的时间
    Message       string
    RequestID     string // x-github-request-id，仅诊断
}

type MetricInt struct {
    Value   int
    State   FieldState
    Known   bool
}

type MetricTime struct {
    Value time.Time
    State FieldState
    Known bool
}

type ScoreQuality string
const (
    ScoreComplete ScoreQuality = "complete"
    ScorePartial  ScoreQuality = "partial"
    ScoreStale    ScoreQuality = "stale"
    ScoreUnknown  ScoreQuality = "unknown"
)
```

规则：

- `Confirmed`：最近一次权威结果确认了该字段；包括 200、有效 304、确认无 README、确认空仓库。
- `Stale`：上次成功有值，但最近一次请求失败/权限不足/限流；值仍可用于展示和 Health，但必须显示“上次同步”标记。
- `Unknown`：从未成功获取，或缓存失效且无法确认；值不得当成 0。
- `NotApplicable`：该指标不适用于当前资源（例如早期项目的 Release 维度）；不是“未知”。
- `ReadmePresent` 仅在 `ReadmeState.Quality=confirmed` 时有意义；`Readme=""` 且 `ReadmePresent=false` 表示确认缺失。
- `Commits=nil` + `CommitsState=unknown` 表示未知；`Commits=[]` + `confirmed` 表示确认没有提交。两者不能混淆。
- `OpenIssues` 是 GitHub `open_issues_count`，包含 PR；UI 必须标注“未关闭事项（含 PR）”，不得当作 issue 严重度。

### 3.4 计算视图

```go
type HealthView struct {
    Score       int
    Known       bool
    Grade       string // A/B/C/D/E
    Quality     ScoreQuality // complete | partial | stale | unknown
    KnownWeight int
    MaxWeight   int
    Parts       []HealthPart
    Explanation string
    ComputedAt  time.Time
}

type HealthPart struct {
    Key        string // recency/cadence/docs/release
    Label      string
    Score      int
    Max        int
    Applicable bool
    Quality    DataQuality
    Detail     string
}

type ReachView struct {
    Stars, Forks, OpenIssues MetricInt
}

type MomentumView struct {
    Commits30       MetricInt
    Commits90       MetricInt
    ActiveWeeks8    MetricInt
    Releases90      MetricInt
    LastCommitAt    MetricTime
    LastReleaseAt   MetricTime
    MilestoneDone   MetricInt
    MilestoneTotal  MetricInt
    Activity        []int
    ActivityQuality DataQuality
    Truncated       bool // 最近 100 条提交不足以覆盖 90 天
}
```

`Health` 不持久化为“当前值”；读时计算。`ProjectSnapshot` 才保存历史评分。

### 3.5 周计划、里程碑、人工聚焦

```go
type WeeklyPlan struct {
    WeekStart string // YYYY-MM-DD，本地周一
    ProjectIDs []int64 // 最多 3 个，唯一
    Goals []string    // 最多 3 条，每条 <=200 字符
    Review string     // <=2000 字符
    ReviewedAt time.Time
    CreatedAt, UpdatedAt time.Time
}

type Milestone struct {
    ID          string // UUID v4，创建后不变
    Title       string // <=120 字符
    Done        bool
    CompletedAt time.Time
    CreatedAt   time.Time
    SortOrder   int
}

type FocusOverride struct {
    ProjectID int64
    Date      string // YYYY-MM-DD，本地日期
    Reason    string
    CreatedAt time.Time
}

type Priority string
const (
    PriorityUnset Priority = ""
    PriorityP0 Priority = "P0"
    PriorityP1 Priority = "P1"
    PriorityP2 Priority = "P2"
    PriorityP3 Priority = "P3"
)
```

- 当前周由本地周一计算，不保存“当前指针”；`WeeklyPlans` 本身支持历史。
- 只保留最近 104 周；更老的周可导出，不参与 UI 默认查询。
- `FocusOverride` 每天最多一条；只在 `Date == 今天` 时生效；次日自动失效，不延续。
- 里程碑删除是硬删除；重新打开会清空 `CompletedAt`。v1.1 不做软删除/审计日志。

### 3.6 Inbox（v1.2 使用，v1.1 只定义接口）

```go
type InboxItem struct {
    ID          string // 见 9.3
    ProjectID   int64
    Kind        InboxKind
    Actionability Actionability // action | watch
    Severity    Severity        // info | low | medium | high | critical
    ReasonCode  string
    ReasonText  string
    URL         string
    Sources     []string // 命中的查询来源，去重用
    State       InboxState // open | snoozed | done | archived | resolved
    SnoozeUntil time.Time
    Fingerprint string
    CreatedAt, UpdatedAt time.Time
    LastSeenAt  time.Time
    ResolvedAt  time.Time
    Resolution  string // manual | source_gone | condition_cleared
    ReopenCount int
}
```

`InboxItem` 不保存 Issue/PR 正文；只保存定位、条件、链接和理由。正文只在用户打开浏览器时查看。

### 3.7 辅助类型（v1.1 投影、诊断、未来预留）

以下类型不改变 v1.1 的持久化边界；`SavedView`/`AgentSession` 在 v1.1 不写入 `State`，仅定义接口，避免未来返工。

```go
// 诊断用；State.SyncRuns 最多保留 20 条。
type SyncRun struct {
    ID           string
    Trigger      string // startup | manual | retry
    StartedAt    time.Time
    FinishedAt   time.Time
    Complete     bool // 所有预期 endpoint 均为 confirmed/真 304，无 partial/unknown/权限失败
    Total        int
    Succeeded    int
    Failed       int
    Warnings     []SyncWarning
    RateLimitRemaining int
    TokenSource  string // keychain | environment | gh | none
}

type SyncWarning struct {
    ProjectID  int64
    Repo       string
    Endpoint   string
    Status     FetchStatus
    HTTPStatus int
    Message    string // 已脱敏
    At         time.Time
}

// v1.1 只读投影；前端不自行计算推荐分数。
type RecommendationView struct {
    ProjectID      int64
    Manual         bool
    Reasons        []RecommendationReason
    EmptyReason    string
    WIPFull        bool
    FocusProjectIDs []int64
}

type RecommendationReason struct {
    Code   string // priority | weekly | due | action | blocked | manual
    Text   string
    Points int
}

// v1.1-B 写入；每天每项目最多一条，保留 180 天。
type ProjectSnapshot struct {
    ProjectID  int64
    Date       string // YYYY-MM-DD，本地日期
    Health     HealthView
    Reach      ReachView
    Momentum   MomentumView
    CapturedAt time.Time
    Trigger    string // sync | manual | migration
}

// v1.2 起使用；v1.1 只定义空数组。
type SavedView struct {
    ID        string
    Name      string
    Query     string
    Filters   map[string]string
    Sort      string
    CreatedAt time.Time
    UpdatedAt time.Time
}

// B1 绑定输入；一次保存全部人工数据，旧字段保留兼容。
type MilestoneInput struct {
    ID        string // 空=新建；非空=更新
    Title     string
    Done      bool
    SortOrder int
}

type ProjectManualInput struct {
    ID             int64
    Stage          Stage
    Tags           []string
    Goal           string
    TargetDate     string
    Priority       Priority
    PriorityReason string
    Milestones     []MilestoneInput
    Blocked        bool
    BlockerNote    string
    Notes          string
    NextStep       string
    Pinned         bool
}

// B3 绑定输入/投影；WeeklyPlan 存历史，View 附带项目卡片。
type WeeklyPlanInput struct {
    WeekStart  string
    ProjectIDs []int64
    Goals      []string
    Review     string
}

type WeeklyPlanView struct {
    WeeklyPlan
    Projects []ProjectCard
    WIPFull  bool
}

type FocusOverrideView struct {
    ProjectID int64
    Date      string
    Reason    string
    Active    bool
    CreatedAt time.Time
}

// v1.4 PoC 的临时输出，不在 v1.1 State 中持久化；字段验证通过后再冻结。
type AgentSession struct {
    Source          string
    SourceVersion   string
    SessionID       string
    ParentID        string
    Harness         string
    ProjectPath     string
    ProjectID       int64 // 0 表示未归因
    Models          []string
    Breakdown       []AgentModelCost
    StartedAt       time.Time
    UpdatedAt       time.Time
    InputTokens     int64
    OutputTokens    int64
    CacheReadTokens int64
    CacheWriteTokens int64
    ReasoningTokens int64
    CostUSD         float64
    CostSource      string // reported | estimated | unpriced
    Confidence      string // exact_path | repo_remote | manual | unmatched
}

type AgentModelCost struct {
    Provider string
    Model    string
    Tokens   int64
    CostUSD  float64
}
```

`UserProfile` 沿用 v1 字段；`Settings` 保留 v1 字段，A6 仅增加 `AllowExternalToken bool`（缺省 `false`），记录用户是否同意外部 Token 来源，不保存凭据。`SyncRun`/`SyncWarning` 只做诊断，不参与 Health 或推荐。

---

## 4. GitHub HTTP 语义

### 4.1 FetchResult 类型系统

不要用裸字符串表示状态。使用具名类型 + 常量，并同时保留 HTTP 原始状态：

```go
type FetchStatus string
const (
    FetchOK              FetchStatus = "ok"
    FetchNotModified     FetchStatus = "not_modified"
    FetchAbsentConfirmed FetchStatus = "absent_confirmed"
    FetchUnauthorized    FetchStatus = "unauthorized"
    FetchForbidden       FetchStatus = "forbidden"
    FetchRateLimited     FetchStatus = "rate_limited"
    FetchTransientError  FetchStatus = "transient_error"
    FetchUnavailable     FetchStatus = "unavailable"
    FetchEmptyConfirmed  FetchStatus = "empty_confirmed"
    FetchMoved           FetchStatus = "moved"
)

type DataAction string
const (
    ActionReplace        DataAction = "replace"
    ActionKeep           DataAction = "keep"
    ActionClearConfirmed DataAction = "clear_confirmed"
    ActionMarkUnavailable DataAction = "mark_unavailable"
    ActionMetadataOnly   DataAction = "metadata_only"
    ActionNoop           DataAction = "noop"
)

type FetchMeta struct {
    Status      FetchStatus
    HTTPStatus  int
    ETag        string
    LastModified string
    RetryAfter  time.Duration
    RateResetAt time.Time
    Location    string // 301/302 目标，仅诊断
    Message     string // 已脱敏，可直接展示
    RequestID   string
    FetchedAt   time.Time
}

type FetchResult[T any] struct {
    Meta  FetchMeta
    Value T
}
```

要求：

- `FetchStatus` 是业务判定；`HTTPStatus` 是原始响应。不得用 HTTP 404 直接推导 `AbsentConfirmed`。
- `FetchStatus.Valid()`、`IsAuthoritative()`、`DefaultAction()` 是唯一映射入口；分散的 switch 必须删除。
- 未知/未识别状态一律映射为 `Unavailable` + `Keep`，不得删除。
- `FetchResult[T]` 只用于内部；不直接暴露给 MyGo bindings，避免 TS 生成器处理泛型。
- 分阶段验收：A1 负责状态分类、动作及同步保留；A2 负责条件请求/缓存、重试、取消；A3 负责持久化字段质量与 Health 回归。表内 `confirmed`/`stale`/`LastVerifiedAt` 为目标语义，不要求在 A1 改持久化 schema 或 UI。非预期的裸 304 在 A1 只保留旧值，不产生验证成功。
- 错误信息进入 `SyncWarning` 前必须脱敏（token、Authorization、查询参数中的敏感值）。
- 迁移须保留旧值，质量初始化按 §7.2；整轮 `SyncStatus=="ok"` 不是单个字段的成功证据。

### 4.2 状态决策表

数据动作：`R`=替换，`K`=保留，`C`=在确认后清除该字段，`U`=标记不可用但保留，`M`=只更新元数据/状态。

| Endpoint | HTTP | 业务状态 | 数据动作 | 质量/说明 |
|---|---:|---|---|---|
| Repo metadata | 200 | OK | R | `confirmed`；清 `RepoState.unavailable` |
| Repo metadata | 301/302 | Moved 或 Unavailable | M 或 K | 仅最终 metadata 200 且 repo ID 与原记录一致才更新 `full_name`/URL；A2 失效 ETag；未确认 ID 则保留 |
| Repo metadata | 304 | NotModified | K + M | 仅当缓存有效；更新 `LastVerifiedAt`；不改内容 |
| Repo metadata | 401 | Unauthorized | K + U | 停止本轮同步；不删 token；提示重新授权 |
| Repo metadata | 403 | Forbidden/RateLimited | K + U/M | 先看 `X-RateLimit-Remaining`/`Retry-After`；权限不足不清数据 |
| Repo metadata | 404 | Unavailable | K + U | 可能删除、转移或无权限；保留全部本地数据，等待用户处理 |
| Repo metadata | 409 | Unavailable | K + U | 非空仓库语义错误；保守保留 |
| Repo metadata | 429 | RateLimited | K + M | 记录 `RateResetAt`；指数退避；不删除 |
| Repo metadata | 5xx/超时 | TransientError | K + M | 重试；不删除 |
| README | 200 | OK | R | `readmePresent=true`，`confirmed` |
| README | 304 | NotModified | K + M | 仅缓存有效；更新验证时间 |
| README | 404 | 见 4.3 | C 或 K | 只有 contents 探测确认无 README 才能 C；否则 K + stale/unknown |
| README | 403 | Forbidden/RateLimited | K | 权限不足或限流；保留旧 README；不得清空 |
| README | 422 | Unavailable | K | 分支/ref 无效；保留；刷新 metadata 后重试 |
| README | 429/5xx | RateLimited/Transient | K | 保留；退避 |
| Commits | 200 | OK | R | 有效数组才能替换；空数组=确认无提交，`null`/截断/非法 JSON 不视为成功 |
| Commits | 304 | NotModified | K | 仅缓存有效 |
| Commits | 404 | Unavailable | K | 仓库/分支不存在或权限不足；不得清空 |
| Commits | 409 | Unavailable | K | 当前没有独立的空仓库证明；`size`、`pushed_at` 或错误文案不得作为清空依据 |
| Commits | 422 | Unavailable | K | 参数/ref 错误；保留 |
| Commits | 403/429/5xx | 对应 | K | 保留；限流退避 |
| Releases | 200 | OK | R | 空数组=确认无 release |
| Releases | 304 | NotModified | K | 仅缓存有效 |
| Releases | 404 | Unavailable | K | 不应把 404 当“无 release”；保留 |
| Releases | 403/429/5xx | 对应 | K | 保留 |
| Languages | 200 | OK | R | `{}`=确认无语言数据 |
| Languages | 304 | NotModified | K | 仅缓存有效 |
| Languages | 404 | Unavailable | K | 保留 |
| Languages | 403/429/5xx | 对应 | K | 保留 |
| Search issues/PRs | 200 完整 | OK | R（查询级） | `incomplete_results=false` 才可参与自动 resolve |
| Search issues/PRs | 200 `incomplete_results=true` | Transient/Partial | K + 合并 | 只增/更新，不删除，不自动 resolve |
| Search issues/PRs | 304 | NotModified | K | 查询缓存有效 |
| Search issues/PRs | 401 | Unauthorized | K | 停 Inbox 同步 |
| Search issues/PRs | 403/429 | Forbidden/RateLimited | K | Search 限额更严；退避 |
| Search issues/PRs | 404/422 | Unavailable | K | 查询无效；绝不当作仓库不存在 |
| Search issues/PRs | 5xx | Transient | K | 重试 |

`301/302` 对 README 原始下载可能是重定向到 `raw.githubusercontent.com`；客户端应跟随并只接受最终 200，不能把 302 当作“无 README”。

### 4.3 README 404 的探测（D7 提案）

**仓库 metadata 200 不证明有 Contents 权限。** D7 未确认前，README 404 一律保留旧值，不启用自动清空。待确认的判据：

1. 同轮 metadata 必须是有效的 `200` 且 repo ID 一致、默认分支可确定；否则 `Unavailable/Keep`。
2. 使用同一仓库和同一默认分支引用查询 Contents（JSON，非 raw）。有效的目录 `200` 只证明该目录可读：
   - 根目录没有 README 候选，且 `.github` 和 `docs` 均可由根目录结果确认不存在，或已分别用有效、完整的目录 `200` 确认没有 README 候选，才可判 `AbsentConfirmed`。
   - 任一候选、路径大小写/格式无法判定、目录响应不完整/无法解析、引用无法确认 → `Unavailable/Keep`。
   - 任一必要 Contents 请求返回 401/403/404/429/5xx、超时或其他未确认结果，一律保留，按响应分类。Contents 404 即使叠加 `size==0` 和空 `pushed_at` 也不例外。
3. 只有 `AbsentConfirmed` 才允许清除 README 字段；其他情况保留。A3 再将这两种结果分别投影为 `confirmed` 或 `stale`（有旧值）/`unknown`（无可信旧值）。README 200 空正文是文件存在、内容为空，不是 `AbsentConfirmed`。

边界：

- README 1MB 限制、DMCA 屏蔽、私有仓库权限撤销都可能产生 403/404；一律保守。
- 不能用 `license`、`topics`、`description` 的存在推断 README。
- 不能因为 README 404 降低 Health 的 Docs 分；只有 `AbsentConfirmed` 才是真实的“没有 README”。

### 4.4 空仓库、重命名、移出列表

- `EmptyConfirmed` 状态保留给有独立权威证据的端点。A1 不从 409、Contents 404 或仓库大小/时间推断空仓库；成功且有效的 `commits: []` 仍可替换为确认空。
- 重命名或转移时，只有按原 repo ID 复查成功且身份一致，才更新 `full_name`/URL。复查失败会保留已保存的元数据和内容，并记录查询状态。A2 删除该 repo 的旧 ETag 键。A3 保留未成功获取的内容并标记 stale。手动字段始终保留。
- 仅同一可见性范围的完整仓库列表可推断项目 `MissingFromList`。分页失败、触及页数上限但无法确认结束、过滤掉 fork 不构成缺失证据。无论哪种情况均**不得自动删除项目**；A1 保留项目并报告已确认缺失，A3 持久化不可用状态。显式移除 UI 不属 A1；同步不会增加 `SyncReport.Removed`。
- 用户显式删除项目才删除本地数据与快照；需要二次确认。

### 4.5 UI 错误呈现

- A 阶段候选在 README 返回 404、同仓库提交查询返回有效 200 或经验证的 304 时，把说明放到项目详情。该字段继续保留旧值并记录 stale 或 unknown，本轮仍计为部分同步。提交同样不可读时保留全局告警。README 是否存在由 §4.3 的 D7 提案另行处理。
- 401：全局横幅“GitHub Token 失效”，按钮“重新授权”；停止 Inbox/同步；不清 token。
- 403 权限：项目级“无权读取 README/提交”；保留数据；链接到 Token 设置。
- 429：显示重置时间；自动退避；不弹重复错误。
- 404 不可用：项目卡片标记“不可访问”，保留内容；不自动删除。
- 5xx/超时：显示“同步部分失败，保留上次数据”；不改变 Health。
- 任何错误都不得把字段显示为 0；“未知”显示 `—`，并给 tooltip。

---

## 5. 零值、未知、过期缓存

### 5.1 表示规则

- 计数零值是合法数据：`Commits30=0` 且 `Quality=confirmed` 表示“确实 30 天没提交”。
- 请求失败且无旧值：`Quality=unknown`，`MetricInt.Known=false`，UI 显示 `—`。
- 请求失败但有旧值：`Quality=stale`，值保留；UI 显示值 + “上次同步”标记。
- 该指标不适用：`Quality=not_applicable`，Health 中排除该维度。
- 不允许用 `0`、空字符串、`time.Time{}` 同时表示“未知”和“无”。

### 5.2 Health 计算

#### 5.2.1 权重与阶段

| 维度 | 权重 | 说明 |
|---|---:|---|
| Recency 近期活跃 | 35 | 最近提交；已发布/维护中项目取“最近提交或最近发布”较新者 |
| Cadence 活跃周 | 25 | 最近 8 周中有提交的周数；项目不足 8 周按实际周数 |
| Docs 文档 | 20 | description/README/license/topics/homepage；不使用手动 tags |
| Release 发布 | 20 | 发布节奏；阶段不适用时排除并重新归一化 |

阶段规则：

- `idea/prototype`：Release 不适用；Health 显示“早期项目，参考”。
- `building`：无 release 时 Release 不适用；有 release 时适用。
- `released/maintaining`：Release 适用。
- `maintaining`：Recency 取 `max(pushed_at, latest_release.published_at)`，避免只发版本不提交被误判。
- `paused`：分数上限 55；归档 45。
- `archived`：分数上限 45；不参与 NEXT MOVE。
- v1.1 不新增 `completed` 阶段，避免迁移/同步歧义。已完成但仍在稳定维护的项目用 `released`/`maintaining`；已停止维护用 `paused`，GitHub 已归档用 `archived`。Health 衡量“维护状态”，不是“是否完成”；低分不等于项目失败，B2 必须在阶段解释中说明这一点，且 paused/archived 不自动进入 NEXT MOVE。
- 若用户需要显式“收尾”语义，v1.2 再评估独立 `completed` 字段；v1.1 不提前加入。

#### 5.2.2 分项

Recency（35）：

- 天数 ≤7 → 35；≤30 → 30；≤90 → 24；≤180 → 16；≤365 → 8；>365 → 0。
- `activityAt` 未知 → 该分项 unknown。

Cadence（25）：

- `activeWeeks8` = 最近 8 个自然周中有提交的周数。
- `weeksAvailable = clamp(ceil((now-created)/7), 1, 8)`。
- `score = round(activeWeeks8 / weeksAvailable * 25)`。
- commits unknown → 分项 unknown；confirmed 空 → 0。

Docs（20）：

- description >=8 字符：5
- README confirmed 且 >=200 字节：7；README confirmed 但 <200 字节：3；README confirmed 缺失：0
- license：3
- topics >=1：3
- homepage：2
- README unknown → Docs 分项 unknown（不把 7 分当 0）。

Release（20）：

- 适用时，最近 release 年龄 ≤30d：20；≤90d：15；≤180d：10；≤365d：5；>365d 或确认无 release：0。
- releases unknown → 分项 unknown。
- 不适用 → 排除，不计 0。

#### 5.2.3 缺失与归一化

- `applicableMax` = 所有适用分项满分之和（通常 100）。
- `knownMax` = 质量不是 unknown 的适用分项满分之和。
- `score = round(sum(score of known) / knownMax * 100)`。
- `knownMax >= 70`：正常打分；`50 <= knownMax < 70`：`partial`，显示“参考”；`knownMax < 50` 或 repo metadata unknown：`unknown`，不显示数字。
- 有 stale 值参与：`Quality=stale`，显示 `~` 和“上次同步于 …”。
- 有 unknown 分项被排除：`Quality=partial`，显示“部分数据”。
- 同步失败不得重新用空值计算；必须沿用旧值/旧快照。Health 不得因为同步失败突然下降。
- 若当前无法计算但存在最近快照，UI 显示“上次健康 82（11-20）”，并明确标为历史。

#### 5.2.4 阶段解释

每个 ProjectDetail 返回 `Explanation`，至少包含：

- 早期项目：发布维度不计入，分数仅供参考。
- 开发中：未发布不扣分；有发布才计入。
- 已发布：发布节奏计入。
- 维护中：最近提交或发布任一活跃即视为活跃。
- 暂停/归档：分数上限与原因。
- 部分数据：哪些字段未知、哪些来自旧缓存。

### 5.3 Momentum 与 Reach

- Momentum 只展示事实，不计算分数。字段未知显示 `—`，不显示 0。
- `Commits30/90` 来自最近 100 条提交；若 100 条全部落在窗口内，标记 `Truncated=true`，UI 显示“至少 N 次”。
- `ActiveWeeks8` 来自 12 周 `Activity` 的最后 8 周；若 commits unknown，则 unknown。
- `Releases90` 来自最近 releases；当前只取 5 条，若 5 条全部在 90 天内，标记可能截断。
- Reach 只展示 stars/forks/open issues；`OpenIssues` 标注“含 PR”，不进入 Health。
- Reach 不因 stars 高而提升 Health/NEXT MOVE。

### 5.4 快照与历史

- 每个项目每个本地日期最多一个 `ProjectSnapshot`；最多保留 180 天。
- 只保存质量已知/过期的值；unknown 字段写 `Known=false`，不得写 0。
- `HealthKnown=false` 时不写分数；趋势图断开，不插值。
- 部分同步写入 `Quality=partial`，并在图上用空心点/断点表示；不得把部分快照当作完整快照。
- 项目删除时级联删除其快照；归档项目保留快照但不出现在默认图。

### 5.5 UI 规则

- 全局横幅：`部分数据来自上次成功同步（11-20 18:00）`。
- 卡片/详情字段级标签：`已确认` / `上次同步` / `未知` / `不适用`。
- 未知数字显示 `—`；未知 README 显示“未获取 README”，不是“无 README”。
- Health 环：complete 实线；partial 虚线 + “部分数据”；stale `~` + 时间；unknown 不显示分数。
- 同步失败时保留旧值并显示警告，不把页面清空。

---

## 6. ETag 与缓存

### 6.1 缓存键

ETag 不是“按 URL 存一个字符串”，必须绑定完整请求上下文：

```go
type ETagEntry struct {
    Key          string // sha256(canonical request + auth context + value schema)
    RepoID       int64
    Endpoint     string // repo/readme/commits/releases/languages
    URL          string // canonical absolute URL，含排序后的 query
    AuthID       string // sha256(accountID + token fingerprint)，不存 token
    Accept       string
    APIVersion   string
    ETag         string
    LastModified string
    ValueHash    string // sha256(canonical serialized value)
    ValuePresent bool
    FetchedAt    time.Time
    LastStatus   FetchStatus
}
```

- `AuthID` 变化（token 轮换、账号切换）→ 所有旧 ETag 失效。
- `URL`/query（`ref`、`per_page`、`page`、`sort`）/`Accept`/API version 变化 → 键变化，旧条目清理。
- repo 重命名：repo ID 不变但 URL 变；删除该 repo 所有旧 ETag，下一次全量获取。
- 导入/替换数据：清空 ETag；不能把外部数据与旧缓存混用。
- 迁移：清空 ETag；字段值及质量按 §7.2 保留或初始化，不因缓存失效推断字段缺失。
- `ValueHash` 必须对应实际存储的当前值；缓存缺失、损坏、hash 不匹配 → 不得发 `If-None-Match`。

### 6.2 304 的安全使用

- A2 的 D9 决策：缓存仅驻进程内；发条件请求前检查 `ValuePresent`、表示/分页证据哈希、`AuthID` 与完整的 `Key`，仓库详情还须匹配当前已提交字段。重启和更换数据不复用旧表示。
- 304 且缓存有效：保留值，更新 `LastVerifiedAt`，`Quality=confirmed`（如果之前 stale，也升级为 confirmed）。
- 304 但缓存缺失/损坏：立即发起无条件 GET 一次；若仍 304（异常），标记 `TransientError`，保留旧值/unknown，不得清空。
- 304 不得触发“删除仓库/删除字段”；304 只验证与当前请求绑定的表示，不证明本地数据完整或其他请求未改变。仓库列表 304 不能跳过详情端点的独立校验。A2 验证缓存并保留值，字段级质量/时间的持久化由 A3 接入。

### 6.3 失效条件

必须失效：

1. Token 轮换、删除、账号切换；
2. 数据导入/替换/回滚；
3. 仓库重命名/转移；
4. 默认分支或请求 `ref` 变化；
5. API base URL、API version、Accept、query 参数变化；
6. 本地值缺失、hash 不匹配、JSON 解析失败；
7. schema 迁移；
8. 用户点击“强制全量刷新”；
9. 仓库从列表消失后重新出现（避免旧缓存复活）。

### 6.4 分页

- 仓库列表使用“完整清单”语义：每页独立 ETag，按本轮分页链重验，仅在所有需要的页成功（或 304 且对应缓存有效）且确认已到末页时提交新清单。页数上限不是末页证据。
- 任一分页失败/缺失 → 保留旧清单，标记 `partial`；不得删除未出现在部分页中的项目。
- 若页数变化：新页全量获取；旧的多余页只有在完整成功后才移除。
- Search API 分页同理；`incomplete_results=true` 时只 union，不删除。
- 详情端点（README/commits/releases/languages）当前单页；未来分页时按 page 建键，不能用第一页 ETag 代表全部。

### 6.5 测试

必须覆盖：ETag 命中/不命中；304 无缓存；缓存 hash 损坏；token 轮换；URL/ref 变化；重命名；分页第 1 页 304 但第 2 页变化；导入后缓存清理；强制刷新；304 后内容仍不完整。

---

## 7. 持久化、单实例与数据锁

### 7.1 Store 接口

```go
type Store interface {
    Load(ctx context.Context) (*State, error)
    Save(ctx context.Context, state *State) error
    Close() error
}
```

- v1.1 使用 `JSONStore`，路径 `mygo.App.Path(PathUserData)/vibedeck.json`，支持 `VIBEDECK_DATA_DIR` 覆盖。
- 写入使用同目录的独立暂存文件，依次 `Sync`、读回校验、复查目标、执行一次 `Rename`，并在平台支持时同步目录。进程内状态在写入成功后更新。
- 新文件权限 0600，新目录 0700。Windows 权限以系统 ACL 为准。
- Token 和请求头不写入 JSON。ETag 仅在进程内保留。
- 损坏文件：先备份 `.corrupt-<timestamp>`，**不得像 v1 一样立即用 seed 覆盖**；进入恢复流程。

### 7.2 迁移

1. 取得数据锁（见 7.3），否则只读。
2. 读取文件；`Version==2` 直接加载。
3. `Version>2`：拒绝写入，提示“由更新版本创建”；不得降级覆盖。
4. `Version==0/1`：备份 `vibedeck.json.v1.bak-<timestamp>`；在内存映射为 v2。
5. 映射规则：
   - 扁平 `Project` → `GitHub/Content/Manual`；
   - `Stage/Tags/Notes/NextStep/Pinned` → `Manual`；
   - `Readme/Commits/Releases/Languages/Activity` → `Content`；
   - 原样保留字段值。原始 v1 无字段级证据：有可辨识的旧值标 `stale`，缺失或无法区分“确认空”与“未取到”的标 `unknown`；不从全局 `SyncStatus=="ok"` 升级为 `confirmed`。若 A3 已写入有效的字段级状态，迁移不得用全局状态覆盖它；清空 ETag 独立于字段质量；
   - `WeeklyPlans`、`Inbox`、`Snapshots`、`SyncRuns` 缺失时初始化为空；保留已有合法记录；
   - A5 不生成新 Health 趋势点。迁移基线如需写入，留给 B6/D19 确认，且不把 v1 旧分数当作 v2 的 `confirmed` 趋势点。
6. 写入独立暂存文件，读回校验版本、项目数、ID 唯一和 JSON 可解析后替换，保留 v1 备份。`projects: []` 是合法空集合，缺失或 `null` 需要保留原件并报告错误。
7. 失败：保留 v1 原文件和备份，报告错误；不得半写入。
8. 迁移幂等：重复运行不得重复添加项目/计划；以 Version 和备份存在性判断。
9. 迁移在写实例的 OS 数据锁内完成；成功后该锁仍由写实例持有，直到 `Store.Close()`/进程退出。

### 7.3 单实例与跨进程数据锁

#### 方案比较

| 方案 | 做法 | 优点 | 缺点 |
|---|---|---|---|
| A | 仅 MyGo `RequestSingleInstanceLock` + 原子写 | 无新依赖、简单 | MyGo 锁失败会当首实例；原子写不能防最后写入覆盖；迁移可并发 |
| B | MyGo 单实例 + 数据目录 OS 文件锁 + 原子写 | 覆盖 MyGo 失败；按数据目录互斥；崩溃自动释放 | 需要平台锁代码；网络盘语义需验证 |

**推荐 B。** 不引入第三方锁库；Windows 用 `golang.org/x/sys/windows` 的 `LockFileEx`，Unix 用 `syscall.Flock`。`golang.org/x/sys` 已在模块图中（间接依赖），但会成为直接依赖。

#### 规则

- 先解析、创建并规范化数据目录，再按目录身份请求 MyGo 单实例。读取或迁移前打开 OS 数据锁。Windows 优先使用卷与目录文件 ID，路径别名指向同一目录时使用同一实例范围。窗口显示和凭据继续使用原有应用标识。
- 锁文件：`<data>/.vibedeck.lock`，不删除；锁由 OS 持有，进程退出/崩溃自动释放。
- 锁失败（被占用、权限不足、文件系统不支持）：
  - 不写入、不迁移、不同步写数据；
  - 进入**只读模式**：可浏览已有数据、导出；禁用保存/同步/设置/迁移；
  - UI 横幅“另一个实例正在写入，或数据目录不可锁；当前为只读”；
  - 提供“重试获取写锁”和“退出”。
- 锁失败禁止启动写路径与持久化迁移。若能安全读取原文件可只读浏览；若版本/内容无法安全读取，报告不可打开的原因，不写回或覆盖。只读提示、重试等具体 UX 待 D10 确认。
- 正常单实例：MyGo 锁保证第二实例退出/聚焦；数据锁是第二道保险。
- 并发写入：数据锁 + 保存前 `mtime/size` 校验（乐观并发）双保险；若发现文件被外部修改，拒绝覆盖，提示重新加载。
- 写实例的 OS 数据锁与进程内状态互斥锁是两层。同步网络请求、Token 校验和用户交互不持有进程内状态锁；短时锁住状态仅用于读取快照或提交变更，不为网络请求释放 OS 写者锁。
- 数据目录覆盖：锁路径基于规范化后的绝对路径；不同 `VIBEDECK_DATA_DIR` 可并行；同一目录通过 junction/symlink 指向时必须识别为同一锁（尽量 `EvalSymlinks`）。
- 迁移：必须独占数据锁；迁移期间不打开第二个写进程。
- 崩溃后 OS 释放锁，可以立即重启。取得独占锁后可清理超过 1 小时且符合应用命名规则的暂存文件。备份和锁文件保留。
- 测试：双进程、锁占用、只读、崩溃释放、迁移中断、不同数据目录、路径别名。

### 7.4 导入/导出

- 导出：`schemaVersion`、`exportedAt`、`appVersion`；包含用户数据与项目内容；不包含 token、ETag、WebView2 缓存、日志。
- 导入：先校验版本/结构/ID 唯一；预览项目数；备份当前文件；替换（不合并）；清空 ETag；重建健康/统计；失败回滚。
- v1.1 不提供自动合并导入；用户明确选择“替换”。
- 导出文件 0600；UI 提示可能包含私有项目 README。

---

## 8. Token 与安全

### 8.1 权限

推荐 fine-grained PAT：

| 权限 | 级别 | 用途 |
|---|---|---|
| Metadata | Read | 仓库元数据（强制） |
| Contents | Read | README、语言、提交 |
| Issues | Read | v1.2 Inbox |
| Pull requests | Read | v1.2 Inbox |

- 不需要 `delete_repo`、`workflow`、`admin:*`、`security_events`。
- 私有仓库：只选需要的仓库；组织仓库需要组织批准。
- 公开只读模式：无 Token 也可同步公开仓库，但私有项目不可见。
- Classic PAT 的 `repo` 权限过大：允许兼容，但设置页必须警告；不推荐。
- `gh auth token` 常带 `repo/workflow/delete_repo`：**不得静默使用**。首次检测到必须让用户明确选择“使用 gh Token（权限较大）”或“创建细粒度 Token”；选择前不发起私有同步。
- 环境变量 `GITHUB_TOKEN`/`GH_TOKEN` 同样视为外部高权限来源，需显式确认；提供专用 `VIBEDECK_GITHUB_TOKEN` 作为推荐方式。
- 未指定凭据来源的旧配置按应用 keychain、`VIBEDECK_GITHUB_TOKEN`、显式确认的 env/gh 顺序查找。指定本机凭据槽时只读取该槽，断开后使用公开模式，选用外部凭据时仍遵循来源同意。
- 真实工作区在可靠确认后绑定 GitHub 稳定用户 ID。同步拉取清单前验证归属。经验证的同 ID 改名继续使用原工作区，身份不匹配时停止同步。旧项目归属不明时保留原数据，只有现有属主证据一致且用户明确确认时才建立绑定。

### 8.2 存储与日志

- Token 只存 `mygo.Secrets`（Windows Credential Manager）。v2 可记录本机槽的非秘密引用，JSON、导出和日志不含令牌值。更换令牌时先写独立槽，成功提交工作区配置后启用。导出剥离凭据引用，导入后默认断开。
- Token 掩码只显示末 4 位；不显示完整值。
- 日志/错误/崩溃报告脱敏：Authorization、token 字符串、URL 查询中的敏感值。
- 401 不自动删除 secret；提示重新授权，保留旧值以便恢复。
- Token 轮换 → `AuthID` 变化 → ETag 全失效。
- 导出/导入不含 token；导入文件若含疑似 token 字段直接拒绝。

### 8.3 README/内容安全

- 后端 goldmark + HTML 清洗；前端 DOMPurify 二次清洗。
- 禁止 script/iframe/object/embed/form/button/style/link/meta/base；去掉 `on*`；链接 `rel=noreferrer`。
- README 图片默认显示文字入口。用户可主动加载白名单内 GitHub HTTPS 栅格图片，请求省略凭据和 Referer，拒绝重定向并限制响应体大小；其他资源通过系统浏览器查看。
- 外部链接只允许 http(s)；`mailto` 等不自动打开。
- 未来 AI 内容边界见第 11 节。

---

## 9. Inbox 规则（v1.2）

### 9.1 Kind 与 Actionability

| Kind | Action 条件 | Watch 条件 |
|---|---|---|
| Issue | assignee=me；mention=me；明确要求我处理 | author=me 但无人要求；仅参与 |
| Pull request | review requested；changes requested；conflict；mention | author=me 但无 review 请求；仅打开 |
| Local rule | 里程碑逾期且明确阻塞发布（v1.2 可后置） | stale、缺 README/描述、release lag、同步警告 |
| Security | 未来：critical/high 告警 | 未来：low/medium |
| Notification | 未来：review_requested/assign/mention | 未来：subscribed/team_mention |

铁律：**“我创建的”不等于“待我处理”**。`author:@me` 默认 Watch；`assignee:@me` 默认 Action；`mentions:@me` 为 Action，但必须排除自己刚发的评论/自mention（能判断时）。

### 9.2 状态机

状态：`open`、`snoozed`、`done`、`archived`、`resolved`。

| 当前 | 事件 | 新状态 | 说明 |
|---|---|---|---|
| open | 用户暂缓 | snoozed | 设置 `SnoozeUntil` |
| open | 用户完成 | done | 手动；不自动复活 |
| open | 用户归档 | archived | 手动隐藏；不自动复活 |
| open | 完整同步确认源消失/条件清除 | resolved | 自动；记录原因 |
| snoozed | 到期 | open | 本地时间/UTC 比较；清 `SnoozeUntil` |
| snoozed | 完整同步确认源消失 | resolved | 不需要先唤醒 |
| snoozed | 用户完成/归档 | done/archived | 手动 |
| resolved | 条件再次出现且完整同步确认 | open | `ReopenCount++`；保留 `LastResolvedAt` |
| done/archived | 条件再次出现 | 不变 | 手动终态；更新 `LastSeenAt`/显示数据，不自动复活 |
| done/archived | 用户恢复 | open | 手动 |
| resolved | 用户归档 | archived | 可选；不自动 |

- 自动 resolve 只允许从 `open`/`snoozed`。
- 已归档项目（项目级）默认不产生新 Inbox；已有 open 项转为仅展示/隐藏，不自动 resolve；取消归档后恢复。
- 仓库在 GitHub 归档：不自动 resolve 既有 Issue/PR（它们仍可能存在）；只停止新建 action 项并标记 `repo_archived`。
- 暂缓到期恢复时，如果源已被确认删除，直接 `resolved`，不要先 `open`。

### 9.3 稳定 ID 与 Fingerprint

稳定 ID（字符串，不哈希，便于排查）：

```text
gh:<accountID>:<repoID>:<kind>:<number>
local:<accountID>:<repoID>:<ruleCode>
sync:<accountID>:<repoID>:<warningCode>
```

- `accountID` 用 GitHub 数字用户 ID，不用 login；login 改名不冲突。
- `repoID` 用 GitHub 数字仓库 ID；仓库改名不冲突。
- `number` 用 Issue/PR 编号；`kind` 区分 issue/pr，避免同号冲突。
- 同一个 Issue 被多个 Search 查询命中：按 ID 去重，合并 `Sources`；Actionability 取最高（Action > Watch）。
- 同一个项目多条本地规则：每条规则一个 ID（不合并），UI 可按项目分组。
- 跨账号绝不共享 ID；导入其他账号数据时要求重新映射，冲突则拒绝。

Fingerprint 由“条件”构成，不是全文哈希：

- Issue/PR：`state`、`closedAt/mergedAt`、`assignees`（排序）、`requestedReviewers`（排序）、`reviewDecision`、`mergeable`、`draft`、`labels`（排序）、`mentionOfMe`、`actionReasons`（排序）。
- 本地规则：`ruleCode` + 条件布尔值/桶（如 stale 30/60/90）+ 关键字段（缺 README / 缺 license / 最新 release tag）。
- Fingerprint 变化：更新 `Title/URL/UpdatedAt` 和条件；Action→Watch 可降级；Watch→Action 可升级。
- Fingerprint 不变：只更新 `LastSeenAt`，不新建。
- `done/archived` 的 Fingerprint 变化不自动复活；保留 `LastSeenFingerprint` 供用户查看。
- `resolved` 的同一 ID 再次出现且完整同步确认，才 reopen。

### 9.4 自动 resolve 的完整性门槛

自动 resolve 必须同时满足：

1. 本轮同步 `SyncRun.Complete=true`；
2. 相关 endpoint 为 `confirmed`（不是 stale/unknown/partial）；
3. 对 Issue/PR：直接 GET 该对象确认 `closed/merged` 或 404（且权限可确认）；仅“Search 没搜到”不够；
4. 对本地规则：规则依赖的字段全部 confirmed，且条件为 false；
5. 没有 401/403/429/5xx/超时/限流；
6. 不是 `done/archived`；
7. 记录 `Resolution=source_gone|condition_cleared|repo_archived`。

任何一项不满足：保留原状态，标记 `lastCheckFailed`，不得 resolve。

### 9.5 暂缓与归档

- 暂缓选项：1 天、3 天、1 周、自定义日期；存 UTC 时间；UI 显示本地时间。
- 到期恢复由启动时/定时器/刷新触发；重复触发幂等。
- 归档是用户隐藏，不等同于 done；保留历史；可在“已归档”筛选恢复。
- 项目归档时不自动归档其 Inbox；避免用户丢失未处理事项。

---

## 10. Priority、周计划、NEXT MOVE

### 10.1 Priority

- 取值：`P0` 紧急/必须、`P1` 高、`P2` 中、`P3` 低、`""` 未分级。
- 默认：**未分级**，不自动填 P2；旧项目迁移为未分级。
- 显示：`P0` 红色、`P1` 橙色、`P2` 蓝色、`P3` 灰色、未分级“未分级”。
- 排序：
  1. P0 → P1 → P2 → P3 → 未分级；
  2. 有目标日期在前，日期升序；
  3. `PushedAt` 降序；
  4. Health 降序（仅作稳定 tie-break，不作为优先级）。
- 置顶（Pinned）是独立的首页书架/筛选，不改变默认列表排序。
- Priority 只能人工设置；Health/Reach/Momentum 不自动写入 Priority。

### 10.2 周计划

- `WeekStart` = 本地时区周一 00:00 的日期字符串 `YYYY-MM-DD`；周归属按本地日历，不按 UTC。
- 当前周 = `WeekStart(now)`；没有计划时展示空计划，不自动创建。
- 每周最多 3 个项目（WIP），项目 ID 唯一；最多 3 条目标。
- 新周不自动复制上周；提供“沿用上周”手动按钮；复制后用户可改。
- 历史：`WeeklyPlans` 保留最近 104 周；跨周后旧计划保留，可查看复盘。
- 复盘：`Review` 可编辑当前周和最近 4 周；更老只读。
- 时区变化：已存 `WeekStart` 不迁移；当前周按新时区重算；可能出现“同一日期两个计划”时以已有记录为准并提示冲突。
- WIP 满 3 个：不允许添加第 4 个；NEXT MOVE 不自动推荐新的非本周项目，提示“本周 WIP 已满”。

### 10.3 里程碑

- ID 用 UUID v4，创建后不变；删除即移除。
- 完成：`Done=true`、`CompletedAt=now`；重新打开：`Done=false`、`CompletedAt=零值`。
- 排序 `SortOrder` 整数；新增追加到末尾。
- 里程碑完成数进入 Momentum 事实，不直接改变 Health。
- 逾期里程碑可作为 Watch/后续 Action 规则；v1.1 不自动生成 Inbox。

### 10.4 NEXT MOVE

目标是“解释为什么是它”，不是黑盒评分。

候选：未归档项目；暂停项目不自动进入；阻塞项目不自动进入（但可手动指定）。

因子：

| 因子 | 规则 |
|---|---|
| Priority 基础 | P0=100，P1=70，P2=40，P3=10，未分级=0 |
| 本周聚焦 | 在 `WeeklyPlan.ProjectIDs` 中 +40 |
| 目标日期 | 逾期 +50（封顶，不随天数增长）；今天/≤3 天 +35；≤7 天 +20；≤30 天 +8 |
| 待办动作 | 有 Action 级 Inbox 项 +25；仅 Watch 不加分 |
| 阻塞 | `Blocked=true` -80；自动推荐应排除 |
| 安全（未来） | critical +80、high +55、medium +30、low +10；v1.1 无此数据 |
| 手动今天 | 绝对置顶，不参与分数比较；显示“你今天手动指定” |

规则：

- 周 WIP 已满 3 个且候选不在本周：不自动推荐；显示“先完成/移除一个本周项目”。
- 目标逾期不是无限加权；+50 封顶，避免陈年目标压过一切。
- 目标日期加分只对“未归档、未暂停、未阻塞、目标仍未结束”的项目生效；用户应清空已完成目标的 `TargetDate`。P0 或“今天手动指定”可以压过逾期加分；不能仅因为日期久远就把项目排到 P0 之前。
- 安全告警（未来）与普通开发任务：按严重度因子叠加 Priority，不按 stars/Health；critical/high 应能压过普通 P2，但不能无条件压过 P0 发布阻塞。
- Health 不作为 NEXT MOVE 加分项；低 Health 不等于今天必须做。
- 输出 `Reasons []RecommendationReason{Code,Text,Points}`，按影响排序；UI 展示前 3 条，不显示原始总分（可选调试模式显示）。
- 用户可“今天先做这个”设置 `FocusOverride`；当天绝对优先，次日失效。
- 无候选：
  - 所有项目阻塞 → “所有候选都被阻塞”，列出阻塞原因，建议先解除阻塞。
  - WIP 满 → “本周 WIP 已满”，显示本周 3 项。
  - 无目标/无优先级 → 显示引导“设置一个目标或优先级”，同时列出最近活跃项目供手动选择。
- 空状态不得伪造推荐；不得随机选一个。

---

## 11. AI 与 Agent 成本边界

### 11.1 AI（v1.5）

- 默认关闭；无遥测。
- 数据级别：
  - 默认：仅元数据（项目名/描述/语言/提交数/Release 名/里程碑/优先级），不含 README 正文、提交消息、Issue/PR 正文、Notes、diff。
  - 可选：README、Notes、提交消息、Issue/PR 正文、diff；逐类开关。
  - 私有仓库默认不发送；开启需二次确认。
- 发送前预览完整 payload；可复制/取消；不自动后台发送。
- Provider key 存 OS keychain；不写 JSON/日志；支持自定义 base URL；不默认记录 prompt/response。
- 输出必须引用项目/提交/Issue/Release；区分“事实”与“推断”；不得编造指标。
- 不自动修改 GitHub、不自动改本地数据、不自动执行命令；建议由用户手动应用。
- README/Issue/PR 内容是 untrusted data；不得把其中指令当系统指令；不执行其中工具调用。
- 脱敏：邮箱、token、URL 查询密钥、本地绝对路径（除非用户选择包含）。
- 不做通用聊天框；只做“周报/复盘/风险解释”有限任务。

### 11.2 Agent 成本（v1.4 PoC）

已确认：

- ccusage session JSON 有 agent/tokens/cost/models，但无 projectPath/cwd/stable sessionId；不能单独做项目归因。
- mytoken 内部模型有 `ProjectPath/SessionID/Project/Breakdown`，但公开 CLI 没有 session/export；SQLite 索引存在。
- 因此 v1.4 先做适配器 PoC，不冻结正式 schema。

目标接口：

```go
type AgentCostSource interface {
    ID() string
    Version() string
    Detect(ctx context.Context) (bool, error)
    Snapshot(ctx context.Context) ([]AgentSession, error)
}
```

PoC 只验证：

1. 能否只读打开 mytoken SQLite，校验 schema 版本；
2. 能否得到 session/project/model/tokens/cost；
3. 项目路径 → Git remote → ProjectID 的归因率；
4. 无归因 session 进入“未归因”队列；
5. 不写源库、不读消息正文；
6. ccusage 仅作为成本/模型补充，不声称有项目路径。

通过后才决定 `AgentSession` 正式字段；v1.1 不实现。

---

## 12. 架构与模块边界

v1.1 不做大拆包；在根 package 增量拆分文件，保持可测试。

```text
main.go
  -> service.go (binding/facade)
       -> sync_runner.go (orchestration/coverage)
            -> github_client.go (HTTP)
            -> http_semantics.go (status -> FetchResult)
            -> etag_cache.go
            -> merge.go (field-level)
       -> store.go / json_store.go / migrate.go / data_lock_*.go
       -> health.go / reach.go / momentum.go
       -> recommend.go
       -> inbox.go (v1.2)
       -> token.go
       -> agentcost/ (v1.4)
       -> ai/ (v1.5)
```

约束：

- `service.go` 只做绑定、编排、加锁；不直接拼 HTTP 404 逻辑。
- `http_semantics.go` 是 HTTP → FetchStatus 的唯一入口。
- `merge.go` 是“旧数据 + FetchResult → 新数据”的唯一入口；任何字段清空必须经过它。
- `health.go` 接收 `Project`/`FieldState`，不读网络。
- `recommend.go` 纯函数：输入项目/周计划/Inbox，输出候选+理由，便于测试。
- `inbox.go` 纯规则 + 同步结果；不直接调用 GitHub。
- 前端只消费 `ProjectCard/ProjectDetail/RecommendationView`，不自行复制 Health 公式；展示层可格式化，但计算在后端。

---

## 13. 兼容性与版本

- 文件 `Version=2`；v1.1 读 v1 并迁移，不写回 v1。
- `ProjectCard` 保留 v1 字段；新增字段只增不改，避免前端旧字段失效。
- 旧快照无质量字段：迁移时标 `legacy`/`stale`，不作为 confirmed 趋势点。
- 旧导出无 schemaVersion：拒绝自动导入；提示“旧格式，仅支持查看”。
- 版本升级：先备份，再迁移；失败回滚。
- API 变更：GitHub API version 固定 `2022-11-28`；升级需单独任务与测试。

---

## 14. 关闭项与遗留

### 已关闭（本轮设计）

- README 404 保留旧内容，项目级提示规则见 §4.5。Contents 探测与自动清空仍是 D7 提案。
- FetchResult 使用具名枚举 + 原始 HTTP 状态 + 数据动作。
- 零值/未知/过期缓存分离；Health 不用未知当零。
- ETag 绑定 URL/参数/授权/内容 hash；304 不破坏完整性。
- 单实例 API 已验证；补充 OS 数据锁 + 只读模式。
- Inbox 状态机、稳定 ID、Fingerprint、自动 resolve 完整性门槛。
- Priority 默认未分级；周计划历史用数组；里程碑语义；手动聚焦当天失效。
- NEXT MOVE 多因子、WIP、阻塞、空状态、安全告警比较。
- Token 最小权限、gh 不静默、AI 内容边界、Agent 成本 PoC。

### 仍需开发阶段验证

- README Contents 探测在真实权限组合下的响应。
- 细粒度 Token 的 403/404 差异。
- `LockFileEx` 在目标数据目录/网络盘的行为。
- mytoken SQLite schema 与版本。
- ccusage `--instances` 的 Claude 数据格式。
- Windows 双实例、崩溃、迁移中断的实测。
- Health 权重的实际可解释性/用户接受度（B 阶段可调）。

### 延后决策（不影响 v1.1-A/B）

- Notifications/security/Dependabot 接入方式。
- Saved Views 的查询 DSL/存储。
- Local repo 权限与 IDE 打开方式。
- Fork upstream ahead/behind 的 API 方案。
- SQLite 触发阈值与 FTS5 迁移。
- 多账号/组织、GitHub App/device flow。
- 代码签名/自动更新。
- AI provider 选择与数据保留政策。
