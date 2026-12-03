# v1.1-B 开发任务书：项目管理

- 状态：**提案，待确认**；不得据此开始编码。
- 前置阅读：`docs/SPEC-v1.1.md`、`docs/TASKS-v1.1-A.md`。
- 门禁：A1–A7 全部验收通过；B 阶段只消费 A 的接口，不得重写 HTTP/锁/迁移。
- 目标：让 VibeDeck 从“项目看板”变成“可解释的项目决策层”：四维评价、人工优先级、目标/里程碑、周计划/WIP、NEXT MOVE。
- 不做：Inbox UI（v1.2）、AI、Agent 成本、SQLite、本地仓库、Fork 上游、多账号。

---

## 0. 通用规则

### 0.1 工作方式

- 使用 B 阶段分支 `feat/v1.1-b`，每个任务独立提交；串行 B1 → B2 → B3 → B4 → B5 → B6。未经用户授权不推送、不创建 PR。
- 不直接提交 `main`；不顺手重构 A 的同步/存储/锁。
- 每个 PR 附：测试命令、截图/录屏、手动验收步骤、已知限制。
- 前端无框架，继续使用 `src/app.ts` + `ui.ts` + `style.css`；不引入 React/Vue/状态库。
- 所有新增时间/日期按本地时区；存储日期用 `YYYY-MM-DD`，时间戳用 RFC3339。
- 不新增 Go/npm 依赖，除非任务明确说明并获得确认。

### 0.2 固定接口

| 类型/接口 | 定义任务 | 使用方 |
|---|---|---|
| `ProjectManualInput`/`MilestoneInput` | B1 | B5 |
| `SaveProjectManual` | B1 | B5 |
| `HealthView`/`ReachView`/`MomentumView` | B2 | B4/B5/B6 |
| `WeeklyPlan`/`WeeklyPlanView`/`FocusOverride` | B3 | B4/B5/B6 |
| `RecommendationView` | B4 | B5/B6 |
| `ProjectSnapshot` | B6 | B6 |

后续任务不得重复定义同义类型；字段名必须与 SPEC 一致。

### 0.3 数据兼容

- B1/B2 对 v2 只做**新增字段**，不升版本；旧 v2 文件必须能加载，新字段取零值/默认。
- B3/B6 新增数组/对象字段同样只增不改；旧 v2 仍可加载。
- 禁止在 B 阶段改变 A 的 `FetchStatus`/`FieldState`/`ETagEntry` 语义。
- 任何 UI 改动不得删除既有手动字段；旧 `SaveProjectMeta` 至少保留一个版本兼容。

---

## 1. 依赖关系

```text
B1 人工数据/API
  └─> B2 四维计算/Health v2
        └─> B3 周计划/WIP/聚焦
              └─> B4 NEXT MOVE
                    └─> B5 项目列表/详情 UI
                          └─> B6 总览/洞察/周计划 UI + 快照 + 验收
```

B4 消费 B3 的周计划、WIP 与手动覆盖接口，须等 B3 验收后实施；B5 依赖 B3/B4 完成。B6 最后做集成与验收。B 阶段的启动与验收节奏仍按交接门禁确认。

---

## 2. B1：人工项目数据与 API

### 目标

把目标、目标日期、优先级、优先级理由、里程碑、阻塞状态纳入项目人工数据，并提供稳定、可校验、向后兼容的保存/读取接口。

### 允许修改

- 新增：`manual.go`、`milestone.go`、`manual_test.go`、`milestone_test.go`。
- 修改：`model.go`（新增字段/输入 DTO）、`service.go`（保存/读取/校验）、`json_store.go`（仅校验钩子，如需）、`src/mygo.ts`（生成）。
- 不修改：`score.go`、`github.go`、`sync` 语义、`src/app.ts`（UI 在 B5）。

### 必须实现

1. `ProjectManual` 新增：`Goal string`、`TargetDate string`、`Priority Priority`、`PriorityReason string`、`Milestones []Milestone`、`Blocked bool`、`BlockerNote string`。
2. `Priority` 枚举：`""`、`P0`、`P1`、`P2`、`P3`；默认 `""`（未分级），不自动填 P2。
3. `Milestone{ID, Title, Done, CompletedAt, CreatedAt, SortOrder}`：
   - 新 ID 用 UUID v4，创建后不变；
   - `Title` 1–120 字符；最多 20 个/项目；
   - `Done` 从 false→true 写 `CompletedAt=now`；true→false 清零；
   - `SortOrder` 唯一；新增追加末尾。
4. `ProjectManualInput` 包含旧字段（stage/tags/notes/nextStep/pinned）+ 新字段；前端一次保存全部人工数据。
5. 绑定方法：
   ```go
   SaveProjectManual(input ProjectManualInput) (ProjectDetail, error)
   SetMilestoneDone(projectID int64, milestoneID string, done bool) (ProjectDetail, error)
   ```
6. `SaveProjectMeta` 保留兼容：内部转调 `SaveProjectManual`，只更新旧字段，不覆盖新字段。
7. 校验：
   - `Goal` ≤500 字符；`PriorityReason` ≤300；`BlockerNote` ≤500；
   - `TargetDate` 必须为空或合法 `YYYY-MM-DD`；允许过去日期；
   - `Priority` 必须为枚举值；`Stage` 必须合法；
   - `Milestones` ID 不得重复；未知 ID 视为新增/拒绝（二选一，选“拒绝未知 ID”，避免静默改写）；
   - `SortOrder` 重复时按数组顺序重排并保存。
8. 保存前必须经过 A4 的写锁/只读检查；保存失败返回明确错误，不返回成功。
9. `GetSnapshot`/`GetProject` 包含新字段；`ProjectCard` 增加 `Priority`、`TargetDate`、`Goal`、`Blocked`、`MilestoneDone`、`MilestoneTotal`。
10. 同步合并不触碰 `ProjectManual`；A3 的 merge 必须保留全部新字段。
11. 日期计算辅助：`todayLocal()`、`parseLocalDate()`、`isValidDate()`；统一本地时区。

### 不能破坏

- 旧项目（无 priority/target/goal/milestones）加载后显示“未分级/未设置”，不报错。
- `SaveProjectMeta` 的旧调用仍工作。
- 手动字段在同步、重启、导出/导入后保留。
- `go test`、typecheck 通过。

### 测试

- 新字段 round-trip；空值默认。
- `Priority` 非法值拒绝；`TargetDate` 非法/闰年/过去日期。
- 里程碑新增 ID 稳定；完成/重开时间语义；超过 20 个拒绝；重复 ID/排序修复。
- `SaveProjectMeta` 不覆盖新字段；`SaveProjectManual` 保留 tags/notes。
- 同步 fixture 后新字段不变。
- 只读模式保存返回错误（A4 集成）。

### 验收

- 8 个种子项目全部可保存新字段并重启保留。
- 旧 v2 文件无新字段也能加载。
- 所有校验有中文错误消息；无部分保存。
- 生成 TS 类型包含新字段，typecheck 通过。

### 交付

- PR 描述：字段表、API 签名、校验表、测试输出。
- 一段手动验证记录（设置 P0/目标日期/里程碑，重启后仍在）。

---

## 3. B2：四维视图与 Health v2

### 目标

实现独立、可解释的 Health/Reach/Momentum 计算，质量缺失不按 0，UI 可直接消费结构化结果；Priority 不由算法生成。

### 允许修改

- 新增：`health.go`、`views.go`、`health_test.go`、`views_test.go`。
- 修改：`score.go`（保留旧兼容入口，新增 v2 计算）、`model.go`（视图类型）、`service.go`（投影）、`src/mygo.ts`（生成）。
- 不修改：`github.go`/sync 行为、`app.ts`（B5）、A 的字段质量类型。

### 必须实现

1. `HealthView{Score, Known, Grade, Quality, KnownWeight, MaxWeight, Parts, Explanation, ComputedAt}`；`ScoreQuality = complete|partial|stale|unknown`。
2. `HealthPart{Key,Label,Score,Max,Applicable,Quality,Detail}`；key 固定 `recency/cadence/docs/release`。
3. `ReachView{Stars,Forks,OpenIssues MetricInt}`；`MomentumView{Commits30,Commits90,ActiveWeeks8,Releases90,LastCommitAt,LastReleaseAt,MilestoneDone,MilestoneTotal,Activity,ActivityQuality,Truncated}`。
4. Health v2 精确规则（SPEC 5.2）：
   - 权重 35/25/20/20；
   - Recency 天数 ≤7=35、≤30=30、≤90=24、≤180=16、≤365=8、>365=0；maintaining 取 `max(pushed, latest release)`；
   - Cadence = `round(activeWeeks8 / weeksAvailable * 25)`，`weeksAvailable=clamp(ceil((now-created)/7),1,8)`；
   - Docs：description≥8=5、README confirmed≥200B=7（<200B=3，确认缺失=0）、license=3、topics≥1=3、homepage=2；
   - Release：≤30d=20、≤90d=15、≤180d=10、≤365d=5、>365/确认无=0；
   - 阶段：idea/prototype release 不适用；building 无 release 不适用；released/maintaining 适用；paused 上限 55；archived 上限 45；
   - 归一化：`score=round(knownScore/knownMax*100)`；`knownMax≥70` 正常，50–69 partial，<50 或 repo unknown 为 unknown；
   - unknown 不参与分母；stale 可参与但 Mark `Quality=stale`；
   - 同步失败不得用空值重算；保留旧 Health/旧快照。
5. Grade：A≥85、B≥70、C≥55、D≥40、E；unknown 不给 Grade。
6. Reach 只展示事实：stars/forks/open issues；`OpenIssues` 标签“未关闭事项（含 PR）”；不进入 Health。
7. Momentum 只展示事实，不评分；`Truncated=true` 当 100 条提交全部落在窗口内；releases 取 5 条且全在 90 天内也标记可能截断。
8. `ProjectCard` 增加 `HealthView`、`ReachView`、`MomentumView`；`ProjectDetail` 增加 `FieldStates`、`HealthParts`（可复用）。
9. 旧字段 `Health`/`HealthGrade` 保留一版兼容，但必须由 `HealthView` 派生，禁止两套公式并存；B5 迁移后删除旧展示。
10. Explanation 至少覆盖 SPEC 5.2.4 的阶段/缺失/过期说明。
11. 不改 Priority；不用 stars/Health 自动写 Priority。

### 不能破坏

- 旧 UI 仍能读取 `health`/`healthGrade` 和 `healthParts`（派生兼容）。
- 现有 `ScoreProject` 测试若仍被引用，保留适配层或迁移测试；不得降低覆盖。
- 项目排序仍可用旧字段；B5 再切换默认排序。

### 测试

- 每个阶段/分项边界（7/30/90/180/365 天；README 200B；release 30/90/180/365）。
- `idea`/`prototype`/`building` 无 release：release 不适用，分数按已知权重归一化。
- 部分 unknown：knownMax=80/60/40 的三种结果；不把 unknown 当 0。
- stale：值参与，Quality=stale，说明“上次同步”。
- paused/archived 上限；archived 不推荐（B4）。
- Reach 不影响 Health；OpenIssues 含 PR 文案。
- 100 条提交截断标记。
- 快照缺失时 unknown 不显示数字。

### 验收

- 给定 fixture 的期望分数逐项一致（至少 12 个 fixture）。
- 无 stars/forks 进入 Health；无未知按 0。
- `ProjectDetail.Explanation` 可直接展示，不拼接前端猜测。
- 生成类型/typecheck 通过。

### 交付

- 一张评分样例表（项目、阶段、各分项、knownMax、总分、grade）。
- 单元测试清单与覆盖边界。

---

## 4. B3：周计划、WIP、聚焦覆盖

### 目标

支持“本周最多 3 个项目”的计划、目标、复盘、历史，以及当天手动聚焦；跨周/时区/冲突行为明确。

### 允许修改

- 新增：`weekly.go`、`focus.go`、`weekly_test.go`、`focus_test.go`。
- 修改：`model.go`（`WeeklyPlan`/`FocusOverride` 已在 v2）、`service.go`、`json_store.go`（校验）、`src/mygo.ts`。
- 不修改：`app.ts`（B6 UI）、B2 评分、B1 人工字段。

### 必须实现

1. `WeekStart(now) string`：本地时区周一 00:00，`YYYY-MM-DD`；不按 UTC。
2. `GetWeeklyPlan(weekStart string) (WeeklyPlanView, error)`；空周返回空计划，不自动创建。
3. `SaveWeeklyPlan(input WeeklyPlanInput) (WeeklyPlanView, error)`：
   - `ProjectIDs` ≤3、唯一、必须存在且未归档；允许空；
   - `Goals` ≤3、每条 ≤200；
   - `Review` ≤2000；当前周和最近 4 周可编辑，更老只读；
   - 保存 upsert，`CreatedAt` 保留，`UpdatedAt` 更新。
4. `CopyPreviousWeeklyPlan(weekStart string) (WeeklyPlanView,error)`：复制上周项目/目标，不复制 review；目标周已有计划时拒绝覆盖。
5. `GetWeeklyPlans(limit int) ([]WeeklyPlanView,error)`：默认 8，最大 104；按 WeekStart 降序。
6. `FocusOverride`：
   - `SetFocusOverride(projectID int64, date, reason string) (FocusOverrideView,error)`；
   - `ClearFocusOverride(date string) (FocusOverrideView,error)`；
   - 每天最多一条；`date` 必须为今天（本地）；reason ≤200；项目必须存在且未归档；
   - 只当天生效，次日自动失效，不延续。
7. 保留最近 104 周；更老计划可导出，不参与默认查询；清理不得删除有 Review 的记录（超过 104 周可只读归档）。
8. 时区变化：已存 `WeekStart` 不迁移；当前周按新时区重算；同一日期冲突时保留已有并返回冲突警告。
9. 周计划不自动复制；UI 提供手动“沿用上周”。
10. WIP 满 3 时，B4 不自动推荐新项目；B3 提供 `WIPFull bool`/`WIPCount` 给 B4。

### 不能破坏

- 旧项目无周计划时正常加载。
- 手动字段、同步不受影响。
- 周计划保存受 A4 锁/只读限制。

### 测试

- 周一/周日/跨年/闰日；Asia/Shanghai 本地时区；伪造 `now`。
- 空周、已有计划、复制冲突。
- 3 个项目/目标上限；重复项目；不存在/归档项目拒绝。
- Review 编辑窗口（当前/最近 4 周/更老）。
- 104 周保留；排序；清理。
- FocusOverride 当天/次日/重复/清除；归档项目拒绝。
- 时区切换冲突。

### 验收

- 跨周后旧计划仍可查看；不自动复制。
- WIP 不能超 3；`WIPFull` 正确。
- 手动聚焦仅当天生效，次日不推荐。
- 所有错误消息明确，无部分保存。

### 交付

- 周计划 JSON 样例、跨周测试输出、WIP/聚焦验收记录。

---

## 5. B4：NEXT MOVE 推荐

### 目标

用可解释的多因子规则推荐“今天/本周先做什么”，并处理 WIP 满、阻塞、无候选、手动覆盖等边界；不做黑盒分数。

### 允许修改

- 新增：`recommend.go`、`recommend_test.go`。
- 修改：`model.go`（`RecommendationView`/`RecommendationReason`）、`service.go`（Snapshot 中投影）、`src/mygo.ts`。
- 不修改：`app.ts`（B5/B6 UI）、B2 健康公式、B3 周计划逻辑。

### 必须实现

1. `RecommendationView{ProjectID, Manual, Reasons []RecommendationReason, EmptyReason, WIPFull, FocusProjectIDs}`。
2. 候选：未归档；`paused` 不自动进入；`Blocked=true` 不自动进入；WIP 满 3 时只允许本周项目。
3. 因子精确：
   - Priority 基础：P0=100、P1=70、P2=40、P3=10、未分级=0；
   - 本周聚焦 +40；
   - 目标日期：逾期 +50（封顶）、今天/≤3 天 +35、≤7 天 +20、≤30 天 +8；
   - 待办 Action +25（v1.1 Inbox 为空，保留接口；Watch 不加）；
   - 阻塞 -80（仅用于解释手动/候选，不自动推荐）；
   - 手动今天：绝对置顶，不参与分数比较。
4. 选择：最高分；同分按 Priority、目标日期、PushedAt、ID 稳定排序；只返回一个主推荐，可附 2 个备选（可选）。
5. Reasons：`{Code,Text,Points}`，按影响降序；UI 只显示前 3；不展示原始总分（调试模式除外）。
6. 空状态：
   - 全部阻塞 → “所有候选都被阻塞”，列出原因，建议先解除阻塞；
   - WIP 满 → “本周 WIP 已满”，列出 3 项；
   - 无目标/无优先级 → 引导设置，列出最近活跃项目；
   - 无项目 → 空状态，不伪造。
7. 手动覆盖：`FocusOverride` 当天优先；输出 `Manual=true`、原因“你今天手动指定”，不再计算其他因子。
8. Health 不参与加分；Reach/stars 不参与；安全因子保留字段但 v1.1 无数据。
9. 推荐为纯函数：输入 Snapshot + Weekly + Focus + Inbox，输出确定性结果；便于测试。
10. 若 B2 Health unknown，不影响推荐可用性（以 Priority/日期/周计划为主），但理由中不得编造健康分。

### 不能破坏

- 默认排序（B5）与 NEXT MOVE 相互独立；推荐不修改项目/计划。
- 不做自动写入、不自动设 Priority、不自动加周计划。

### 测试

- 每个因子边界（P0/P3/未分级；逾期/今天/3/7/30；周聚焦；Action；Blocked）。
- WIP 满；全部阻塞；无候选；手动覆盖；同日多次设置。
- 同分稳定排序；确定性（同一输入同输出）。
- 归档/暂停不自动推荐；Blocked 不自动推荐。
- Reasons 排序/文案；不泄露 Health 假数据。

### 验收

- 8 个种子项目 + 多种 fixture 的推荐结果可解释。
- 手动覆盖当天绝对优先，次日恢复自动。
- 空状态文案覆盖 4 种情况。
- 单元测试覆盖所有因子组合，`-race` 通过。

### 交付

- 决策表（输入→推荐→理由）与 10 个 fixture 输出。

---

## 6. B5：项目列表与详情 UI

### 目标

让四维、人工优先级、目标/里程碑、质量提示在现有 UI 中可用；默认排序符合 SPEC；不破坏现有设计语言。

### 允许修改

- `src/app.ts`、`src/ui.ts`、`src/style.css`、`src/icons.ts`、`src/mygo.ts`（生成）、`index.html`（仅如需）。
- 后端仅允许 B1–B4 已定义字段的投影修补；不得改评分/推荐逻辑。
- 不修改：`github.go`、`store.go`、`main.go`、A 的锁/迁移。

### 必须实现

1. 项目列表默认排序：
   - Priority P0→P1→P2→P3→未分级；
   - 有目标日期在前、日期升序；
   - `PushedAt` 降序；
   - Health 降序仅 tie-break；
   - Pinned 仅作筛选/书架，不改变默认排序。
2. 列表卡片/行展示：Priority pill、目标日期（逾期红色）、Health 环（质量态）、Reach 事实、Momentum 最近提交/活跃周、质量徽标（已确认/上次同步/未知/部分）。
3. 详情页：
   - 展示四维分离，不出现“综合分”；
   - Health 分项/Explanation；未知显示 `—`，不显示 0；
   - 编辑 goal/target/priority/reason/blocked/blocker note/milestones；
   - 里程碑完成/重开；完成数/总数；
   - 保留 stage/tags/notes/nextStep/pinned；
   - 保存成功 toast，失败明确错误；无未保存离开保护则必须加（至少 `beforeunload`/路由拦截）。
4. 质量提示：字段级标签、全局“部分数据来自上次同步”；同步失败不清空页面。
5. 排序提示实时更新（修复旧 bug）。
6. 可访问性：项目行不要 `role=button` 嵌套按钮；用链接/覆盖层；键盘可达；调色板焦点陷阱。
7. 空状态：无项目、无筛选结果、无 README（未获取 vs 确认无）区分。
8. 不新增前端依赖；不引入图表库。
9. 保持 CSS 变量/主题/标题栏；响应式 980/720 不破。

### 不能破坏

- 现有搜索/筛选/标签/置顶/同步/导出可用。
- 旧字段仍显示；旧 localStorage 主题有效。
- 详情 README 仍 sanitize；图片/链接仍工作。
- typecheck/build 通过。

### 测试

- 排序 fixture：priority + target + pushed + health tie。
- 保存/重开/里程碑；刷新后保留。
- 未知/过期质量显示；同步失败保留。
- 搜索/筛选/标签组合；排序提示更新。
- 键盘 Tab/Enter；调色板焦点陷阱。
- 截图：列表、详情、质量/未知、移动宽度。

### 验收

- 8 个项目默认顺序符合规则；未分级在最后。
- 详情可完成“设 P0 + 目标日期 + 2 个里程碑 + 阻塞”并持久化。
- 未知不显示 0；过期有标记。
- 无未保存静默丢失。
- 视觉与现有 VibeDeck 一致；typecheck/build 通过。

### 交付

- 前后对比截图、排序 fixture 输出、手动验收清单。

---

## 7. B6：总览/洞察/周计划 UI、快照与验收

### 目标

把周计划、NEXT MOVE、四维趋势接入总览/洞察；完成 B 阶段端到端验收与 v1.1.0 交付。

### 允许修改

- `src/app.ts`、`src/ui.ts`、`src/style.css`、`src/mygo.ts`（生成）。
- 新增：`snapshot.go`、`snapshot_test.go`、`docs/TEST-MATRIX-v1.1.md`（用户确认后）。
- 后端：仅快照写入/读取、B1–B4 的投影整合；不改 A 的 HTTP/迁移/锁。
- 不修改：`seed/repos.json`（A7 已完成）。

### 必须实现

1. 总览：
   - 本周计划卡：3 项、目标、WIP、复盘入口；
   - NEXT MOVE 卡：主推荐 + 前 3 理由 + 手动“今天先做这个”/清除；
   - 四维摘要：Health（质量态）、Reach、Momentum、Priority 分布；
   - 质量横幅。
2. 周计划面板：
   - 选项目（搜索、最多 3）、目标、复盘；
   - “沿用上周”；WIP 满禁用第 4 个；
   - 历史周切换（最近 8/104）。
3. 洞察：
   - 四维分开展示，不合并；
   - 质量/未知/过期提示；
   - 快照趋势：Health 断点、不插值；部分快照空心/断点；最多 180 天；
   - 不把 stars 当 Health。
4. 快照：
   - 每个项目每个本地日期最多一个；同步/手动保存后写入；
   - 只写 known/stale 值；unknown 写 `Known=false`，不写 0；
   - 项目删除级联；归档保留但不进默认图；
   - 保留 180 天。
5. 总览/洞察空状态：无周计划、无推荐、无趋势、无项目。
6. 全链路验收：
   - A 回归（HTTP/锁/迁移/Token）不退化；
   - B 手动流程：设优先级/目标/里程碑→加入周计划→推荐→复盘；
   - 同步部分失败后四维/推荐/趋势仍可用且标注过期；
   - 跨周后历史计划可查看。
7. v1.1.0 交付：版本号、README 更新建议、变更记录、已知限制；**不直接覆盖 PROJECT.md，先提案**。
8. 性能：50/200 项目快照/推荐/总览加载可接受；无 N+1 请求。

### 不能破坏

- 旧总览统计/项目列表/详情/设置仍可用。
- 同步/导出/主题/快捷键。
- 不引入 AI/Inbox/Agent 成本半成品入口。

### 测试

- 总览/周计划/推荐/趋势截图（dark/light，1304×851）。
- 跨周、WIP 满、全部阻塞、无候选空状态。
- 快照写入/去重/断点/180 天清理。
- 部分同步后 UI 标注正确。
- A 回归测试全绿；Windows 冒烟。
- `go test -race`、`go vet`、typecheck、build。

### 验收

- 用户可完成：看四维 → 设优先级/目标 → 加入本周 → 得到 NEXT MOVE → 周末复盘。
- 所有未知/过期/部分数据不伪装成 0/完整。
- 无阻断性 bug；A 回归通过；v1.1.0 可交付。
- 验收记录与截图归档。

### 交付

- 发布说明、验收报告、截图、已知限制、回滚方式（保留 v1.1-A 构建）。

---

## 8. B 阶段完成标准

- B1–B6 全部验收；A 回归无退化。
- 四维严格分离；默认排序符合规则；Priority 仅人工。
- 周计划最多 3 项、历史可查、跨周不自动复制。
- NEXT MOVE 可解释、可覆盖、空状态完整。
- 未知/过期/部分数据在 UI 中明确区分，不按 0。
- 周计划/目标/里程碑/优先级持久化并跨同步保留。
- 前后端测试、Windows 冒烟、性能基线通过。
- 用户确认后，才进入 v1.2 Inbox。
