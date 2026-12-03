# VibeDeck v1.1 测试与审查矩阵

- A 阶段本机验证记录见 §7.1，B 阶段用例待实施。
- 范围：v1.1-A（A1–A7）+ v1.1-B（B1–B6）。
- 目标：把“不会误删、不会误算、不会并发覆盖、不会泄密”变成可重复验证的用例，而不是口头保证。
- 原则：默认使用 `httptest`/fixture/伪造时钟；不访问真实 GitHub，不写真实用户数据。

---

## 0. 测试层级

| 代号 | 层级 | 工具/方式 | 何时跑 |
|---|---|---|---|
| U | 单元测试 | `go test` / Vitest 不引入，前端用 typecheck + 手动 | 每次提交 |
| I | 集成测试 | `go test` + `httptest.Server` + 临时数据目录 | 每个 PR |
| W | Windows 冒烟 | 真实 exe/WebView2，脚本 + 手工 | A4/A5/A7/B6 |
| M | 人工验收 | 按步骤操作 UI，记录截图 | 每阶段结束 |
| R | 回归 | 全量 `go test -race ./...`、typecheck、build | 合并前 |

环境：

- Go 1.27.4；`GOTMPDIR`/`TMP`/`TEMP` 指向工作区 `.gotmp`。
- 数据目录使用 `t.TempDir()` 或 `VIBEDECK_DATA_DIR=.data-test`；测试后清理。
- 时间使用可注入 `now`，禁止依赖真实日期；周测试固定 `Asia/Shanghai`。
- 网络 mock 返回固定 JSON/headers；真实网络测试不进入 CI。

优先级：P0 阻断发布；P1 应在 v1.1 修；P2 记录后可延后。

---

## 1. HTTP 状态与数据动作（A1）

本节保留既有用例 ID。A1 只验状态、动作和数据保留；涉及有效缓存、重试的增强断言在 A2 复用；字段质量、验证时间持久化在 A3 验收。A 阶段不验新增的字段质量 UI。D7 的正向自动清空是提案验收，不是已获批准的行为。

### 1.1 Repository metadata / 列表

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A1-R-01 | 列表 200 正常 | U/I | mock 2 页仓库 | 合并、去重、更新元数据 | P0 |
| A1-R-02 | 列表 304 | U/I | A1：裸 304；A2：有效列表 ETag，详情已变化 | A1 保留旧列表；A2 独立校验详情并接收新值，不能因列表 304 跳过 | P0 |
| A1-R-03 | 列表 401 | U/I | token 无效 | 停止同步，保留旧数据，标记 unauthorized | P0 |
| A1-R-04 | 列表 403 权限/限流 | U/I | 403 有/无限流证据 | 区分权限/限流；不删项目 | P0 |
| A1-R-05 | 列表 429 | U/I | Retry-After | 返回限流与可用时间元数据；保留旧列表。退避转 A2 | P0 |
| A1-R-06 | 列表 500/超时 | U/I | 5xx/timeout | transient；保留旧列表。重试转 A2 | P0 |
| A1-R-07 | 分页第 2 页失败 | I | 第 1 页 200、第 2 页 500 | 不提交半份清单；不删缺失项目 | P0 |
| A1-R-08 | 完整列表中某项目消失 | I | 上次有 A/B，本次同一范围仅有 A | B 保留并报告缺失，不增加 Removed；过滤掉的 fork 不误报缺失 | P0 |
| A1-R-09 | 仓库重命名 301 | I | 最终 metadata 200；分别测试同一 ID / 不同 ID | 同一 ID 才更新名称/URL；不同 ID 保留原记录；手动数据不动 | P1 |
| A1-R-10 | 触及 10 页上限未到末页 | I | 第 10 页后仍有分页或无法确认结束 | 警告“结果截断”，不提交为完整清单，不判项目缺失 | P1 |

### 1.2 README

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A1-D-01 | README 200 | U/I | 正常 markdown | 替换内容；ReadmePresent=true；confirmed | P0 |
| A1-D-02 | README 304 | U/I | 有效 ETag | 保留内容；LastVerifiedAt 更新 | P0 |
| A1-D-03 | README 404，完整 Contents 均无候选 | I | 同一 repo/ref；根目录、`.github`、`docs` 均有有效缺失证据 | D7 未确认：保留。确认后才可 `AbsentConfirmed/ClearConfirmed`，只清 README | P0 |
| A1-D-04 | README 404 + contents 401/403 | I | Contents 未授权/无权限 | 保留旧 README；分类为未授权/拒绝等相应状态 | P0 |
| A1-D-05 | README 404 + contents 404 | I | 根目录/任一必要子目录不可读；含 `size==0` 且空 `pushed_at` | 保留旧 README；不得判 absent/empty | P0 |
| A1-D-06 | README 404 + contents 429/5xx | I | 探测限流或失败 | 保留旧 README；`RateLimited`/`TransientError` | P0 |
| A1-D-07 | README 404 + repo 404 | I | README 404，仓库重定向后按原 ID 复查也返回 404 | 保留旧项目、元数据和 README，仓库标记不可用 | P0 |
| A1-D-08 | README 200 后下一次 500 | I | 先成功再失败 | 旧 README 保留；A3 验证质量 stale | P0 |
| A1-D-09 | 空 README 文件 | I | 200 + 空 body | `OK/Replace`，文件存在且内容空，不判 absent | P1 |
| A1-D-10 | README 候选、引用或目录证据不完整 | I | `docs/readme.md`、`.github/README.md`、ref 不符、截断/无效 200 | 均保留旧 README；不能从未完成的探测判 absent | P0 |

### 1.3 Commits / Releases / Languages

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A1-C-01 | commits 200 | U/I | 100 条 | 保留 30 条；activity 12 周；confirmed | P0 |
| A1-C-02 | commits 304 | U/I | ETag | 保留；verified | P0 |
| A1-C-03 | commits 404/409 与 200 空列表 | I | 固定同一旧值；分别返回 404、409、`200 []` 和 `200 null` | 404/409/`null` 保留旧 commits 与 activity；只有有效空数组替换为空 | P0 |
| A1-C-04 | commits 403/429/5xx | I | 各类失败 | 保留旧 commits；stale/unknown | P0 |
| A1-C-05 | releases 200/304 | I | 5 条 | 替换/保留；draft 过滤 | P0 |
| A1-C-06 | releases 404/5xx | I | 失败 | 保留旧 releases；不把“无 release”与未知混淆 | P0 |
| A1-C-07 | languages 200/304 | I | 正常 | 替换/保留；主语言统计算法用新值 | P0 |
| A1-C-08 | languages 5xx | I | 失败 | 保留旧语言；不把项目变“未标注” | P0 |
| A1-C-09 | 部分字段成功、部分失败 | I | README 200 + commits 500 | README 更新，commits 保留；质量分别标记 | P0 |

### 1.4 Search（v1.2 接口，v1.1 只测不发）

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A1-S-01 | Search 200 | U | mock | 解析结果，不据此判定仓库存在 | P1 |
| A1-S-02 | Search 404/422 | U | 无结果/查询非法 | 不等于仓库不存在；不删数据 | P0 |
| A1-S-03 | Search 403/429 | U | 权限/限流 | 标记失败；不影响 REST 列表 | P1 |

### 1.5 通用

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A1-G-01 | 非权威状态 | U | 遍历所有状态 | `DefaultAction` 唯一且不删除 | P0 |
| A1-G-02 | 错误消息脱敏 | U | 401/403/异常 | 不含 token/Authorization | P0 |
| A1-G-03 | 旧调用点 | U | grep `isNotFound`/空值赋值 | 无“404 即清空”残留 | P0 |
| A1-G-04 | 请求 ID | U | 带 `x-github-request-id` | 警告/日志包含 requestID，便于诊断 | P1 |

---

## 2. ETag、缓存与重试（A2）

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A2-E-01 | 首次无缓存 | U/I | 无 ETag | 无条件 GET；不发送 If-None-Match | P0 |
| A2-E-02 | 有效 304 | U/I | 缓存 + ETag | 保留数据；更新 verified；不重算空值 | P0 |
| A2-E-03 | 304 但本地缓存缺失 | I | 删值/损坏 hash | 无条件 GET 一次；仍 304 → transient，不清空 | P0 |
| A2-E-04 | ETag 存在但 hash 不匹配 | I | 篡改 ValueHash | 视为无效；完整 GET | P0 |
| A2-E-05 | 账号/Token 切换 | I | 同 URL 不同 AuthID | 不发送旧 ETag；重新获取 | P0 |
| A2-E-06 | API URL/参数变化 | U | ref/path/query 变 | ETag key 失效 | P0 |
| A2-E-07 | 仓库重命名 | I | 301/新 full_name | 旧 ETag 失效；新 URL 全量 | P0 |
| A2-E-08 | 数据集替换导致缓存失效 | I | A2 模拟数据集替换；A5 加实际导入回归 | 清空对应缓存；不得复用旧 ETag 或旧表示 | P0 |
| A2-E-09 | 分页 ETag | I | 第 1 页有效 304；第 2 页分别返回变化的 200 / 500 | 只在分页链验证至末页后发布新清单；第 2 页失败则保留旧清单 | P0 |
| A2-E-10 | 304 + 旧值 stale | I | 旧值 + 304 | 标记 confirmed/verified，不误判 stale | P1 |
| A2-R-01 | 429 Retry-After | U | 秒数/HTTP date | 等待/退避；不立即重试 | P0 |
| A2-R-02 | 429 RateLimit-Reset | U | epoch | 返回可供现有提示消费的重置时间；不要求改 UI | P0 |
| A2-R-03 | 5xx 指数退避 | U | 连续失败 | 有上限；不无限重试 | P0 |
| A2-R-04 | 401/403 不重试 | U | 权限失败 | 立即失败，保留数据 | P0 |
| A2-R-05 | 提交前取消 | I | 请求中、退避中及获取结果后/提交前 `context` 取消 | 停止新请求；不发布项目、诊断/缓存等半同步状态；内存及文件保持原状态 | P0 |
| A2-R-06 | 进度并发 | U | 4 worker | `-race` 无竞态；进度单调 | P0 |
| A2-R-07 | 同步预算 | I | 8/50 项目 | 请求数符合预期；无重复详情 | P1 |

---

## 3. 字段质量、合并、未知/过期（A3）

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A3-Q-01 | 200 替换 | U | 旧值 + 200 | 值/质量 confirmed；时间正确 | P0 |
| A3-Q-02 | 304 保留 | U | 旧值 + 304 | 值不变；verified 更新 | P0 |
| A3-Q-03 | 404 保留 | U | 旧值 + 404 | 值不变；stale/unavailable | P0 |
| A3-Q-04 | 确认空 vs 未知 | U | `[]` confirmed vs nil unknown | 服务输出可区分 `Known=true, Value=0` 和 `Known=false`；显示规则由 B 验证 | P0 |
| A3-Q-05 | 空 README 确认 | U | contents 确认无 | ReadmePresent=false；非 unknown | P0 |
| A3-Q-06 | 同步失败 Health 不降 | U | 先完整再失败 | 旧 Health/旧值保留；不重算为空 | P0 |
| A3-Q-07 | partial 计算 | U | 1 个字段 unknown | knownMax 正确；不把 unknown 当 0 | P0 |
| A3-Q-08 | 列表缺失 | I | 上次 A/B，本次 A | B 保留标 unavailable，不删 | P0 |
| A3-Q-09 | 手动字段保留 | I | 改 stage/tags/notes/priority | 同步后仍保留 | P0 |
| A3-Q-10 | 保存失败 | I | 磁盘只读/锁失败 | 内存不改“已同步”；旧文件不变 | P0 |
| A3-Q-11 | 未 Init 调用 | U | GetProject before Init | 返回错误，不 panic | P0 |
| A3-Q-12 | 空提交但 confirmed | U | commits=[] | 显示 0 次，不是未知 | P1 |

---

## 4. 单实例、数据锁、写入安全（A4）

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A4-L-01 | 单实例正常 | W | 启动两次 | 第二次退出/聚焦第一窗口 | P0 |
| A4-L-02 | MyGo 锁失效 | I/W | 模拟锁不可用 | 进入数据锁/只读，不双写 | P0 |
| A4-L-03 | 数据锁被占用 | I | 子进程持锁 | 第二进程只读，有横幅 | P0 |
| A4-L-04 | 崩溃释放 | W | kill 持锁进程 | 锁自动释放；可重启写入 | P0 |
| A4-L-05 | 外部改文件 | I | 保存前 mtime/size 变 | 拒绝覆盖；提示重新加载 | P0 |
| A4-L-06 | 不同数据目录 | I | 两个目录 | 可并行写；互不影响 | P1 |
| A4-L-07 | 路径别名 | I | 相对/绝对/符号链接 | 识别同一目录；不双写 | P1 |
| A4-L-08 | 只读能力 | M | 锁失败打开 | 浏览/导出可用；保存/同步禁用 | P0 |
| A4-L-09 | 迁移独占 | I | A5 迁移时启动第二实例 | 第二实例只读/等待；不半迁移 | P0 |
| A4-L-10 | 遗留暂存文件 | I | 留下新旧应用暂存件及其他 `.tmp` 后重启 | 立即可打开并保存。仅独占锁持有者回收超过 1 小时且符合命名规则的应用文件 | P2 |
| A4-L-11 | 凭据管理器 + 数据目录 | W | keychain 读取 + 覆盖目录 | 无异常；锁路径随数据目录 | P1 |

---

## 5. Store v2、迁移、导入导出（A5）

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A5-M-01 | v1→v2 正常 | U | 8 项目 v1 fixture | 项目/手动字段/README/commits 保留；version=2 | P0 |
| A5-M-02 | 迁移幂等 | U | 连续加载 | 不重复迁移；数据不变 | P0 |
| A5-M-03 | 写入失败回滚 | I | 模拟 rename/写入失败 | 原文件不变；备份存在 | P0 |
| A5-M-04 | 读回校验失败 | I | 截断临时文件 | 回滚；不替换 | P0 |
| A5-M-05 | 版本 3 | U | Version=3 | 拒绝写；提示升级 | P0 |
| A5-M-06 | 损坏 JSON | I | 非法 JSON | 备份 `.corrupt-*`；**不 re-seed 覆盖** | P0 |
| A5-M-07 | 缺失文件 | I | 无 state | 从 seed 创建 v2；状态 seed | P0 |
| A5-M-08 | 导入非法 | I | 缺字段/重复 ID | 拒绝；当前不变 | P0 |
| A5-M-09 | 导入成功 | I | 合法 v2 | 备份当前；替换；清 ETag；统计重建 | P0 |
| A5-M-10 | 导出 | U | 正常/只读 | 无 token/ETag；0600；schemaVersion | P0 |
| A5-M-11 | v1 导出导入 | I | 无版本 | 拒绝自动替换；可查看 | P1 |
| A5-M-12 | 快照/计划保留 | I | 有 weekly/snapshots | 迁移保留；无则空数组 | P0 |
| A5-M-13 | 权限 0600 | I | 保存后检查 | 文件权限正确（Windows ACL 尽力） | P1 |
| A5-M-14 | 迁移全局 `SyncStatus=ok` 但没有字段证据 | U/I | fixture 包含已有值、疑似空值以及显式 A3 `FieldState` | 值原样保留；缺字段证据时分别为 stale/unknown；有效 A3 状态不被覆盖；ETag 清空 | P0 |

---

## 6. Token 与安全（A6）

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A6-T-01 | keychain 优先 | U | 多来源 | keychain 胜出 | P0 |
| A6-T-02 | 专用 env | U | `VIBEDECK_GITHUB_TOKEN` | 使用；显示来源 | P0 |
| A6-T-03 | 通用 env 未同意 | U | GITHUB_TOKEN/gh | 不用于私有；提示同意 | P0 |
| A6-T-04 | 通用 env 已同意 | U | AllowExternalToken=true | 可使用；显示风险 | P0 |
| A6-T-05 | gh 未同意 | W | gh 已登录 | 不静默同步私有；公开可同步 | P0 |
| A6-T-06 | 401 | I | token 失效 | 标记 invalid；保留 secret；提示重授权 | P0 |
| A6-T-07 | 日志脱敏 | U | 触发错误/调试 | 无 token/Authorization | P0 |
| A6-T-08 | JSON/导出 | U | 导出 | 无 token/secret | P0 |
| A6-T-09 | SettingsView | U | 各来源 | 不返回 token；清按钮仅 keychain | P0 |
| A6-T-10 | 细粒度指引 | M | 设置页 | v1.1 提示 Metadata / Contents Read；Issues / Pull requests Read 留给 v1.2 Inbox | P1 |
| A6-T-11 | 宽权限警告 | M | classic token | 警告但不阻断 | P1 |

---

## 7. 种子、日志、A 验收（A7）

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| A7-S-01 | 合成种子 | U | 扫描并渲染内置数据 | 仓库、README、提交和链接均为合成 | P0 |
| A7-S-02 | 首启展示 | W | 启动至新建的隔离目录 | 8 个项目与健康度可见 | P0 |
| A7-L-01 | 日志无敏感信息 | U | 运行同步 | 无 token/Authorization/敏感 query | P0 |
| A7-T-01 | 全量测试 | R | `go test -race ./...` | 通过 | P0 |
| A7-T-02 | 静态检查 | R | `go vet`/`gofmt -l` | 干净 | P0 |
| A7-T-03 | 前端 | R | typecheck/build | 通过 | P0 |
| A7-P-01 | 性能基线 | I | 8/50/200 项目 | 记录请求数、时延和分配量。具备可比基线后评估退化 | P1 |
| A7-A-01 | A 验收 | M | 按 A 清单签收 | 记录本地结果、待联测项和签收决定 | P0 |

### 7.1 A 阶段本机验证记录

A-FIX 的逐项证据、完整回归、原生文件选择器、新候选哈希和待联测项见 [A-FIX 修复报告](A-FIX-REPORT-v1.1.md)。原生选择器已实测普通与只读导出，以及导入后的确认分支与备份。A7-A-01 仍待独立签收。

2026-11-24 集中修复前已产出 Windows x64 本地候选。Go 全包覆盖率为 80.4%，竞态检查、静态检查、格式、TypeScript、Vite 和离线 WebView2 冒烟通过。基准结果及候选校验值见[交接记录](HANDOFF-v1.1.md#20-a7-与-a-阶段本地验收2026-11-24)。

- A1–A3 的主路径由合成 HTTP 与隔离磁盘测试覆盖，包括失败保留、同范围缺失、逐页复验、取消与回滚、未知/确认空及 Health 保留。README 404 覆盖同仓库提交可读、提交也不可读、身份复查 404、403、401 与后续恢复。[抓取回归](../github_fetch_test.go) · [ETag 回归](../etag_cache_test.go) · [重试回归](../retry_test.go) · [质量回归](../quality_test.go) · [README 和凭据回归](../service_sync_policy_test.go)
- A4-L-01 验证第二实例退出且第一窗口仍可用，前台焦点留待联测。A4-L-02/L-03/L-08/L-09 验证外部进程持锁时只读打开且跳过迁移，界面仍可浏览并保留导出入口。A4-L-04–06 通过跨进程释放锁、不同目录及外部改写回归验证。[桌面冒烟](../scripts/smoke-stage-a.ps1) · [文件锁回归](../data_lock_test.go) · [工作区回归](../readonly_test.go)
- A5 验证 v1 原样备份、v2 重开幂等、较新版本拒绝覆盖、临时件截断或替换时回滚、非法导入、确认后替换和缓存失效。A5-M-10 已校验导出格式、凭据排除、禁止覆盖、真实 Windows 选择器及只读导出。[原生选择器回归](../scripts/smoke-workspace-dialogs.ps1)[迁移编解码](../migrate_test.go) · [导入导出回归](../workspace_transfer_test.go) · [保存回归](../store_test.go)
- A6-T-01–04/T-06–09 与宽权限分类使用模拟凭据来源、本地服务和启动日志检查。Windows 原生凭据和已登录 `gh` 实测仍需真实环境（A4-L-11、A6-T-05）。[令牌策略回归](../token_policy_test.go) · [同步回归](../service_sync_policy_test.go) · [日志冒烟](../scripts/smoke-stage-a.ps1)
- A7-S-01/S-02/L-01/T-01–03 通过隐私回归、离线 Windows 冒烟和全量检查。A7-P-01 已记录 8/50/200 项目的请求、时延及分配。跨版本退化判断待可比基线。[种子回归](../seed_privacy_test.go) · [性能基准](../stage_a_benchmark_test.go)
- 发布前还需验证真实 GitHub 权限/404、资源管理器前台焦点、OneDrive/网络盘、Windows 符号链接、普通桌面托盘及 §14 的其余发布场景。A1-D-03–06/10 与 A3-Q-05 的 Contents 探测依赖 D7 决策。Search 和新增评分界面分别留给 v1.2 与 B 阶段。A7-A-01 签收后接续 B1。

---

## 8. B1 人工数据

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| B1-01 | 新字段 round-trip | U | 保存 P0/goal/date/milestones | 读取一致；重启保留 | P0 |
| B1-02 | 默认未分级 | U | 旧项目加载 | Priority=""；显示未分级 | P0 |
| B1-03 | 非法 priority/date | U | 非法值 | 拒绝；无部分保存 | P0 |
| B1-04 | 里程碑完成/重开 | U | toggle | CompletedAt 写入/清零 | P0 |
| B1-05 | 里程碑上限 | U | 21 个 | 拒绝；20 个可 | P1 |
| B1-06 | 未知 milestone ID | U | 提交不存在 ID | 拒绝；不静默新增 | P0 |
| B1-07 | 旧 SaveProjectMeta | U | 旧调用 | 只改旧字段；新字段保留 | P0 |
| B1-08 | 同步保留手动 | I | 同步 fixture | 新字段不变 | P0 |
| B1-09 | 只读保存 | I | 只读模式 | 返回错误；不写盘 | P0 |
| B1-10 | 生成类型 | R | mygo generate/typecheck | 新字段存在 | P0 |

---

## 9. B2 四维与 Health v2

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| B2-H-01 | Recency 边界 | U | 7/30/90/180/365 | 35/30/24/16/8/0 | P0 |
| B2-H-02 | Cadence | U | active 0/4/8，项目 4/8 周 | `round(active/available*25)` | P0 |
| B2-H-03 | Docs | U | 描述/README/license/topics/homepage | 5/7/3/3/3/2 边界 | P0 |
| B2-H-04 | Release | U | 30/90/180/365/无 | 20/15/10/5/0 | P0 |
| B2-H-05 | 早期项目 | U | idea/prototype | release 不适用；归一化 | P0 |
| B2-H-06 | building 无 release | U | building | release 不适用；有 release 适用 | P0 |
| B2-H-07 | maintaining | U | pushed 旧/release 新 | Recency 取较新 | P0 |
| B2-H-08 | paused/archived | U | 高分项目 | 上限 55/45 | P0 |
| B2-H-09 | unknown 不按 0 | U | README unknown | Docs 分项 unknown；不扣 7 | P0 |
| B2-H-10 | knownMax 阈值 | U | 80/60/40 | normal/partial/unknown | P0 |
| B2-H-11 | stale | U | 旧值 + 失败 | 参与 + quality stale + “上次同步” | P0 |
| B2-H-12 | 同步失败不降 | I | 完整→失败 | 保留旧 Health；不重算 | P0 |
| B2-V-01 | Reach 不影响 Health | U | stars 100 | Health 不变 | P0 |
| B2-V-02 | OpenIssues 含 PR | U | issues=3 | 文案“含 PR”；不进 Health | P0 |
| B2-V-03 | Momentum 截断 | U | 100 条都在 30 天 | Truncated=true | P0 |
| B2-V-04 | 无 release | U | 确认无 | 0 分，不是 unknown | P1 |
| B2-V-05 | Explanation | U | 各阶段 | 含阶段/缺失/过期说明 | P1 |
| B2-V-06 | 评分 fixture | U | 12 个 fixture | 期望值逐项一致 | P0 |

---

## 10. B3 周计划与聚焦

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| B3-W-01 | 周一边界 | U | 周日 23:59/周一 00:00 | WeekStart 正确（本地） | P0 |
| B3-W-02 | 跨年/闰日 | U | 2027-01-01/2028-02-29 | 正确 | P1 |
| B3-W-03 | 最多 3 项 | U | 4 个项目 | 拒绝；3 个可 | P0 |
| B3-W-04 | 重复项目 | U | 同一 ID 两次 | 拒绝/去重（明确一种） | P0 |
| B3-W-05 | 归档项目 | U | 加入计划 | 拒绝 | P0 |
| B3-W-06 | 沿用上周 | U | 有/无上周；已有本周 | 复制项目/目标；不复制 review；冲突拒绝 | P0 |
| B3-W-07 | 复盘窗口 | U | 当前/4 周前/5 周前 | 可编辑/只读 | P1 |
| B3-W-08 | 历史保留 | U | 105 周 | 保留 104；排序正确 | P1 |
| B3-W-09 | 时区变化 | U | 改本地时区 | 已存不变；当前重算；冲突提示 | P1 |
| B3-F-01 | 聚焦当天 | U | 设置 | 生效；Manual 标记 | P0 |
| B3-F-02 | 次日失效 | U | 次日 now | 不生效 | P0 |
| B3-F-03 | 每天一条 | U | 两次设置 | 覆盖/拒绝（明确） | P1 |
| B3-F-04 | 归档项目 | U | 聚焦归档 | 拒绝 | P0 |
| B3-F-05 | WIP 满 | U | 3 项 | WIPFull=true；B4 不推荐新项 | P0 |

---

## 11. B4 NEXT MOVE

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| B4-N-01 | P0 vs P3 | U | 无其他因子 | P0 胜 | P0 |
| B4-N-02 | 本周 +40 | U | P2 本周 vs P1 非本周 | 计算正确 | P0 |
| B4-N-03 | 逾期封顶 | U | 逾期 1/100 天 | +50 不增长 | P0 |
| B4-N-04 | 今天/3/7/30 | U | 边界 | 35/20/8 | P0 |
| B4-N-05 | Blocked | U | 候选阻塞 | 不自动推荐 | P0 |
| B4-N-06 | 全部阻塞 | U | 所有候选 | 空状态+阻塞原因 | P0 |
| B4-N-07 | WIP 满 | U | 3 项且候选在外 | 不推荐；提示 | P0 |
| B4-N-08 | 手动聚焦 | U | 设置 override | 绝对置顶；Manual=true；次日失效 | P0 |
| B4-N-09 | 无优先级/目标 | U | 全部未分级 | 引导；不伪造 | P0 |
| B4-N-10 | 同分稳定 | U | 同分项目 | 按 Priority/日期/pushed/ID | P1 |
| B4-N-11 | Health 不影响 | U | 低 Health 高 Priority | 只按规则；不编造理由 | P0 |
| B4-N-12 | Action +25 | U | v1.2 接口 mock | 有 Action 加分；Watch 不加 | P1 |
| B4-N-13 | 归档/暂停 | U | 候选 | 不自动进入 | P0 |
| B4-N-14 | 理由排序 | U | 多因子 | 前 3 条按影响；不显示总分 | P1 |

---

## 12. B5 UI

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| B5-U-01 | 默认排序 | M | 8 项目 | P0→P3→未分级；日期/pushed | P0 |
| B5-U-02 | 未分级最后 | M | 有未分级 | 最后；不自动 P2 | P0 |
| B5-U-03 | 保存人工字段 | M | 设 P0/目标/里程碑/阻塞 | 刷新/重启保留 | P0 |
| B5-U-04 | 未知显示 | M | 同步失败 | `—`，不是 0 | P0 |
| B5-U-05 | 过期显示 | M | stale | 值 + 上次同步标记 | P0 |
| B5-U-06 | 排序提示 | M | 改排序 | 文案同步更新 | P1 |
| B5-U-07 | 未保存离开 | M | 编辑后切换路由 | 拦截/提示 | P0 |
| B5-U-08 | 键盘 | M | Tab/Enter/Ctrl+K | 可达；焦点陷阱 | P1 |
| B5-U-09 | 响应式 | M | 980/720 | 不破版 | P1 |
| B5-U-10 | 搜索筛选 | M | 组合 | 结果正确；标签不丢 | P0 |
| B5-U-11 | 截图 | M | 列表/详情/未知/移动 | 视觉一致 | P1 |

---

## 13. B6 快照与集成

| ID | 场景 | 层 | 步骤 | 期望 | 优先级 |
|---|---|---|---|---|---|
| B6-S-01 | 每日快照 | U | 同一天两次 | 最多一条 | P0 |
| B6-S-02 | unknown 快照 | U | 字段未知 | Known=false；不写 0 | P0 |
| B6-S-03 | 断点 | M | 缺一天/未知 | 趋势断开；不插值 | P0 |
| B6-S-04 | 180 天 | U | 181 天 | 清理最老；归档保留但不默认图 | P1 |
| B6-S-05 | 删除级联 | U | 删项目 | 快照删除 | P1 |
| B6-I-01 | 完整流程 | M | 设优先级→周计划→推荐→复盘 | 全链路成功 | P0 |
| B6-I-02 | 部分失败 | M | 同步部分 500 | 四维/推荐/趋势可用；标注过期 | P0 |
| B6-I-03 | 跨周 | M | 周切换 | 历史计划可查；不自动复制 | P0 |
| B6-I-04 | A 回归 | R | A 全部测试 | 无退化 | P0 |
| B6-I-05 | 性能 | I | 50/200 项目 | 可接受；无 N+1 | P1 |
| B6-I-06 | 空状态 | M | 无项目/无计划/无推荐 | 不伪造 | P1 |

---

## 14. Windows 冒烟与人工验收

### 14.1 Windows 冒烟（W）

1. 干净数据目录启动 → 首次 seed → 总览可见。
2. 第二实例 → 第一窗口聚焦，第二退出。
3. 锁被占用 → 只读横幅；浏览/导出可用；保存禁用。
4. v1 数据迁移 → 重启 → 数据一致；备份存在。
5. 损坏 JSON → 启动提示备份路径；不覆盖。
6. 同步中断/断网 → 旧数据保留，质量标记。
7. 主题切换/重启 → 保持。
8. 1304×851 与 1024×680 窗口无破版。
9. 卸载/重装 → 数据目录仍在；Token 不丢（keychain）。

### 14.2 人工验收记录模板

```text
日期/版本：
环境：Windows 11 / WebView2 x.y / exe path
步骤：
结果：
截图/日志：
未覆盖/风险：
```

### 14.3 发布门禁

- P0 全绿；P1 有明确豁免与 issue。
- A 回归全绿；B 全链路通过。
- 无 token 泄漏、无数据覆盖、无未知按 0。
- 验收报告归档；用户确认后才可发布 v1.1.0。
