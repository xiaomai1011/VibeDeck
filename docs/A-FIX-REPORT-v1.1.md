# VibeDeck v1.1-A 集中修复报告

2026-11-24 · Windows x64 本地候选 · 开发方自测完成，待独立复测与签收。

本轮完成 AF1–AF6，逐组运行针对性回归。输入是 `feat/v1.1-a` 上包含 A2–A7、托盘及试验入口的完整工作区。提交 `c2876add5b5960cca29c7c70ff6494a4c2185afc` 只包含 A1。开始时 `git status --short` 有 69 项，记录了 101 个跟踪或未忽略文件的哈希。现有改动随候选保留，B1–B6 保持待签收。测试使用合成文件、隔离目录和 mock，Go 漏洞检查访问官方漏洞数据库。真实工作区、GitHub 账号、Windows 凭据、系统设置和正式桌面入口均未用于测试。分支、提交和暂存区保持原状。[工作区基线](../build/a-fix-baseline/source-before.json) · [独立审查报告](../../vibedeck-independent-audit-report.md) · [R2 复测修复报告](A-FIX-R2-REPORT-v1.1.md)

## 审查问题处理矩阵

`P1-*`、`P2-*` 和 `P3-*` 均对应审查报告的 `VIBE-*` 编号。同一编号分行时，每行的状态仅适用于该行所列行为。复现栏区分修复前的实测、原报告的静态结论和本轮验证。

| 审查 ID | 对应 A 任务 | 原问题 | 复现结果 | 实际修复或处理 | 回归证据 | 当前状态 |
|---|---|---|---|---|---|---|
| P1-01 | AF1.1 / A7 | 首次同步后示例混入真实项目 | 修复前 8 + 1 成为 9，空账号仍有 8 个 | 新示例带来源标记。旧本地候选仅按内置远程资料及内容精确匹配。清单和身份可靠时同一次写入切换项目集，已编辑示例进可导出的归档。导入不推断示例身份 | [首轮、空账号、失败、归档、导入及重启](../af1_sync_test.go) | FIXED |
| P1-02、P2-35 | AF1.2 / A1–A3 | 明细全部失败仍是 `ok`，前端只看完成事件 | 修复前全失败仍推进成功时间，部分失败也显示成功 | 统一 `complete`、`partial`、`failed`、`cancelled`。前端消费实际终态报告。明细全失败保留旧内容，状态为失败。只有完整成功推进完整同步时间 | [结果、时间及取消回归](../af1_sync_test.go) · [终态 UI](../src/app.ts#L980) | FIXED |
| P1-03 | AF1.3 / A3 | 未知证据得 100/A，无效时间显示极大天数 | 评分红测复现 100/A 与无效时间参与评分 | 分数、覆盖权重和质量分别计算。证据低于 50/100 显示未评估，部分证据不授等级。上次可信结果标过期，正常平均仅用完整数据 | [评分、时钟和统计回归](../af1_health_test.go) | FIXED |
| P1-04、P3-02 | AF2.1 / A4–A5 | 固定临时名阻塞启动、迁移和保存，Stat 失败遗留文件 | 三种立即重启场景修复前失败 | 独立唯一暂存文件。独占数据锁下识别并回收属于应用的暂存件。失败时关闭句柄并按文件身份清理，原文件和已校验备份保留 | [立即恢复、清理和 Stat 失败](../af2_storage_test.go) | FIXED |
| P1-05 | AF2.2 / A4 | 应用名级单实例阻断两个独立目录 | 旧原生构建第二个目录进程直接退出 | 先解析目录，按稳定目录身份请求 MyGo 单实例，立即恢复产品名和凭据标识。OS 数据锁仍独立控制写入 | [原生双目录和 junction](../scripts/smoke-stage-a.ps1) · [进程锁](../data_lock_test.go) | FIXED |
| P1-06、P1-10、P2-13、P2-27、P2-36 | AF3 / A2、A5、A6 | 用户名、Token、持久化及 UI 归属可错位 | 红测复现改用户名悄然接受其他身份和旧数据未知仍请求清单 | 工作区绑定 GitHub 稳定 ID。清单和详情之前校验身份，兼容经证实的同 ID 改名。新 Token 写入未引用的 OS 槽后才提交 JSON，失败保留旧选择。变更撤销旧范围并作废 ETag | [拒绝串号及未知归属](../af3_identity_test.go) · [轮换、失败、重启和改名](../af3_save_test.go) · [撤销在途请求](../service_sync_policy_test.go#L159) | FIXED |
| P1-07、P2-19（基础数据） | AF1.3 / A3 | 未核验活动、归档/暂停和 Issue/PR 合计触发误报 | 红测覆盖无证据、归档、暂停和合计计数 | 关注按可信证据计算且每仓库只计一次。Fork 单独保留项目属性。界面标为开放 Issue/PR 合计，合计不触发关注 | [关注及平均值回归](../af1_health_test.go#L62) | FIXED |
| P1-07、P2-19（推荐产品规则） | B2–B4 | NEXT MOVE 候选资格、Fork 策略和解释不足 | 审查案例保留 | 延至 B 阶段确定推荐资格和解释 | [B 任务边界](TASKS-v1.1-B.md) | DEFERRED |
| P1-08 | AF5 / A5 | 置顶、同步或重绘丢备注与下一步，离开无确认 | 原生 WebView2 修复前复现置顶丢草稿 | 独立草稿保留编辑，离开可保存、放弃或继续编辑。保存失败保留草稿，手动字段版本不同时须显式处理冲突 | [原生草稿流程](../scripts/smoke-stage-a.ps1#L390) · [并发保存回归](../af5_meta_test.go) | FIXED |
| P1-09 | AF1.4 / A1–A2 | 超过 10 页上限时不能可靠确认清单 | mock 复现上限诊断缺少明确数量 | 明确提示 10 页/1,000 仓，截断时不发布半清单或推断缺失。明确末页的正好 1,000 仓仍可完成 | [10 页边界](../af1_http_test.go#L125) | FIXED |
| P1-09（规模） | 后续规模评估 | >1,000 仓的全量同步 | 上限仍可到达 | 保留安全上限 | [边界测试](../af1_http_test.go#L125) | DEFERRED |
| P1-11 | AF2.3 / A4–A5 | 最后检查到替换之间的 TOCTOU | Windows 子进程在最终检查之后替换或删除目标，实际 rename 均成功。拒绝删除共享的文件占用则返回 `Access is denied.` | 保存前核验原件身份、哈希和状态，临近替换再查目标，协作写入全程独占。剩余窗口详见本文 | [外部修改和 Windows 文件占用](../af2_storage_windows_test.go) | REMAINING RISK |
| P2-01 | AF1.2 / A1–A2 | 分页重复仍报告完整 | 既有分页测试原先接受无提示 | 明确部分成功与清单重复，保留旧项目，禁止发布完整缺失证明 | [分页与保留规则](../github_fetch_test.go#L273) | FIXED |
| P2-02 | AF1.2 / A1、A3 | README 404 未进入总体部分成功 | 审查日志与原生详情核实保留内容 | 本轮状态为部分成功，保留旧 README 和字段证据，继续使用项目级 404 提示 | [README 404 回归](../service_sync_policy_test.go#L16) · [原生项目页](../scripts/smoke-stage-a.ps1#L350) | FIXED |
| P2-03（本轮诊断） | AF1.2 / A1、A6 | 容易混淆 403 权限不足与 403 限流 | 现有分类已按限流响应信息区分 | 复核字段级错误与同步报告，显示权限提示或重试/重置时间 | [分类](../http_semantics.go#L32) · [权限及重试回归](../retry_test.go#L96) | ALREADY FIXED |
| P2-03（详情呈现） | A3 后续呈现 | 项目详情缺通用的 403 字段诊断列表 | 同步报告含项目 ID、端点和原因，专门的详情提示仍集中在 README 404 | 本轮保留字段证据和同步诊断 | [现有详情呈现](../src/app.ts#L1716) | DEFERRED |
| P2-04 | AF1.2 / A2–A3 | 有效 304 也增加更新项目数 | 审查代码显示每个已存在项目均自增 | 内容变化才计更新，有效 304 只计验证，失败单独计数 | [验证和更新计数](../af1_sync_test.go#L73) | FIXED |
| P2-05、P2-06、P2-07 | 既有数据范围 | 活动最多抓 100 提交、停抓的 Fork 保留、本地仓库计数可能被理解为 GitHub 总数 | 审查源码确认当前范围 | 保留现有上限、Fork 策略和本地计数口径。身份校验以稳定 ID 为准 | [同步范围和计数](../service.go#L858) | DEFERRED |
| P2-08、P2-09（状态）、P3-07、P3-08 | AF1.2 / A2–A3、A5 | 运行历史未落盘、失败时间不可信、失败诊断写盘错误被忽略 | 旧时间回归复现误报 | 保留最近 20 次已提交尝试和独立的完整成功时间。取消返回终态但不写盘。失败诊断保存失败时明确返回错误。`Removed` 恒为 0 | [状态、历史与错误](../sync_outcome.go) · [失败回归](../af1_sync_test.go#L73) | FIXED |
| P2-09（HTTP 变体）、P3-04、P3-06 | A1 后续兼容 | 307/308 无专门的同 ID 复查，重定向聚合隐藏其他诊断 | 301/302 有同 ID 复查，其他状态按不可验证保留 | 保留旧值及保守路由策略，未扩大跟随范围或回显错误正文 | [重定向证据回归](../github_fetch_test.go#L408) · [告警聚合](../fieldstate.go#L155) | DEFERRED |
| P2-10 | AF2.4 / A5 | `projects:null` 静默解释为空项目列表 | V1/V2 修复前皆接受 null | `[]` 是合法空项目集，缺失或 null 拒绝加载/导入，写入端统一编码数组 | [V1/V2 空值契约](../af2_settings_test.go#L54) | FIXED |
| P2-11（原生） | AF6 / A5、A7 | 未验证原生损坏件处理 | 隔离原生窗口显示错误，原件和备份哈希一致 | 验证既有 MyGo 错误 UI 及备份行为 | [原生损坏件](../scripts/smoke-stage-a.ps1) | ALREADY FIXED |
| P2-11、P2-38（Electron） | 试验模式 | 启动错误退出，实时宿主拒绝条件请求头 | 现有支持范围为离线预览，原生验收独立执行 | 保留离线桥接与宿主策略回归。实时 Electron 待确认支持范围 | [预览范围](../README.md#windows-electron-本地预览实验) · [离线桥接](../electron/backend-smoke.cjs) | DEFERRED |
| P2-12 | AF2.4 / A5–A6 | 并发设置保存覆盖另一修改 | 合成竞态红测丢 `SyncOnStart` | 独立设置版本检查，旧设置输入返回冲突；托盘偏好沿用已提交值 | [并发表单保存](../af2_settings_test.go#L9) | FIXED |
| P2-14 | AF2 / A4–A5 | 新数据目录创建权限过宽 | 旧调用以 0755 创建 | 新目录 0700、暂存 0600；Windows 继续使用宿主继承 ACL，旧目录权限保持原状 | [目录初始化](../main.go#L226) · [暂存写入](../store.go) | FIXED |
| P2-15 | A4 后续交互 | 只读后无自动恢复/重试按钮 | 暂时持锁时只读；释放锁后重开可写 | 保留只读与重开路径 | [读写锁回归](../readonly_test.go#L13) | DEFERRED |
| P2-16 | AF2.4 / A5 | 导入接收危险链接或超长字段 | 红测复现不合法协议、相对链接与超长描述被接受 | 严格导入数据范围和 HTTP(S) URL，导入预览校验失败就终止 | [导入字段回归](../af2_settings_test.go#L69) | FIXED |
| P2-17 | 文档 / B5 | “全文搜索”与实现不符 | 当前搜索为项目数据字段 | 修正 README，全文搜索继续延后 | [项目档案说明](../README.md#-能做什么) | FIXED |
| P2-18、P2-20–26 | B5–B6 及后续体验 | 筛选、引导、计数视图、面板、布局和键盘等体验 | 原审查证据仍适用 | 本轮保留现有界面，修复重点是数据和安全 | [原审查报告](../../vibedeck-independent-audit-report.md#33-p2下版本优先) | DEFERRED |
| P2-28–30、P3（清洗与外链） | AF4.1–4.2 / A1、A6 | README 样式覆盖、未经清洗的输出、自动加载外部资源、锚点劫持 | 合成清洗红测失败，审查截图显示覆盖；修复后原生未挂载可自动加载节点 | Go 与 DOM 各用显式允许列表，清洗失败时显示安全提示。本地锚点停留在项目页，外链经校验走系统浏览器。受信图片仅手动加载 | [Go 安全回归](../af4_render_test.go) · [原生 WebView2](../scripts/smoke-stage-a.ps1#L352) · [前端资源策略](../src/readme.ts) | FIXED |
| P2-31 | AF4.3 / A1、A5 | 长 README 解析和全局锁阻塞 | 复测合成 100/200/400/800 KiB，用同一 fixture 对比 | 正常 README 从已提交快照取出后锁外解析。限输入 256 KiB、输出 2 MiB 及表格预算，超限提示和原页入口 | [解析上限与基准](../af4_render_test.go) | FIXED |
| P2-32 | AF4.4 / A6 | `x/net` 依赖有安全公告 | 升级前扫描显示 0 条符号级可达、2 条包级、5 条模块级 | `x/net` 升至 v0.62.0，保留其最低依赖要求，完整回归并复扫 | [Go 依赖](../go.mod) · [官方漏洞库](https://vuln.go.dev/) | FIXED |
| P2-33 | AF1.4 / A2 | HTTP 200 响应体中断未重试 | 修复前短响应只请求一次 | 可暂时恢复的网络读失败走原有有界重试；完整的非法 JSON、超限响应不盲重试 | [响应体中断、上限与取消](../af1_http_test.go#L18) · [重试预算](../retry_test.go) | FIXED |
| P2-34、P2-09（缓存） | AF1.4 / A2 | README 跳至 raw 后没有条件缓存 | mock 确认直达表示可复验、跳转后表示不缓存 | 保留安全边界。Raw 请求无 GitHub Token 或原 API ETag，缓存缺失不作为故障 | [重定向与缓存](../af1_http_test.go#L179) | DEFERRED |
| P2-37（公开范围） | AF1.4 / A1、A2 | 重启后没有同范围缺失证据 | 测试覆盖重启、同公开范围和不同 Fork 范围 | 无秘密的账号 ID、Fork 选项和完整清单 ID 支持同范围提示。缺失项目始终保留 | [跨重启范围回归](../af1_sync_test.go#L236) | FIXED |
| P2-37（认证范围） | AF1.4 / A2、A6 | 重启后无法证明前后认证授权范围相同 | 合成重启验证不会产生缺失结论 | 认证范围证据留在同进程，未将 Token 指纹落盘 | [跨重启范围回归](../af1_sync_test.go#L236) | REMAINING RISK |
| P3-01、P3-09 | AF1.3 / A3 | 读取修改状态；统计假定已评分 | 新测试无需先写分数便验证统计和关注计数 | 快照计算独立于已提交内容，过期和未知不当作零分 | [统计回归](../af1_health_test.go#L178) · [详情只读快照](../service.go#L287) | FIXED |
| P3-03 | A5 后续兼容 | 旧版历史集合未统一裁剪 | 审查源码确认遗留助手未用于正式加载 | 保留历史内容；只规范化本轮明确的空项目数组契约 | [工作区 codec](../migrate.go) | DEFERRED |
| P3-05 | A2 | 304 构造分页响应头没有请求 ID | 实际 304 的 ID 已独立放入 `FetchMeta` | 缓存只补分页 Link，诊断使用实际响应的元数据 | [分类](../http_semantics.go#L13) · [缓存复验](../etag_cache.go#L207) | ALREADY FIXED |
| 原生启动（审查 §5） | AF6 / A7 | 审查环境中 WebView2 报 `HRESULT 0x8000ffff` | 新旧构建在同主机的干净 profile 均正常启动。把各自 profile 路径换成普通文件时，两者均复现同一错误码 | 恢复干净 profile 后复验新候选，未改 WebView2 或系统配置。审查现场的具体诱因仍未知 | [五轮原生启动对照](../build/a-fix-baseline/launch-960a3d4a18024cadbb899aa6a1145308/observations.json) | NOT REPRODUCED |

其余未编号 P3 中，旧种子说明已更正。固定启动日志命名、缺席样式及其余文案等没有在本轮扩展处理。原 A 阶段矩阵中依赖真实授权、发布环境或未确认 D7 探测的条目保持待核验。[A1–A7 矩阵](TEST-MATRIX-v1.1.md)

## 行为与兼容性

- JSON `version: 2` 保持不变。新增字段可选，包括示例及归档、同步尝试和已验证的完整时间、工作区 GitHub ID、无秘密的公开清单证据，以及只在本机有意义的凭据引用。旧 `ok` 时间不能证明某一轮完整成功。变更提交前取消不会改变文件、已发布内容或缓存。
- 首次退出示例需要身份和完整清单成立。本轮所有明细都失败时继续保留示例。真实数据不会因清单遗漏被删除，已经编辑的示例可通过导出读取归档。
- 同一身份有效更换 Token 或改名能继续同步。本机凭据中的实际 Token 不写 JSON。导出会剥离凭据引用、外部授权和来源范围证据，导入后从断开状态开始。已有真实项目但归属不明时保留工作区，阻止合并。若旧记录的属主一致，设置中的显式确认还需结合 GitHub 返回的身份。
- 现有 `SaveProjectMeta` 调用方式保留。新界面传可选 `ifUnchanged` 以检测手动信息竞争。冲突或保存失败保留草稿，普通同步更新不改草稿。
- README 允许常规 Markdown，包括表格、代码、标题、列表和链接。自动资源请求关闭。受信的 GitHub HTTPS 栅格图片可主动加载，限制为 4 MiB 和 10 秒。拒绝重定向，不携带 Token、Cookie 或 Referer。其它有效网页链接由系统浏览器打开。大文档可打开原页，保留磁盘里的原始 Markdown。

## 回归与测量

| 检查 | 结果 |
|---|---|
| `go test -mod=readonly ./... -count=1` | PASS，13.074 s |
| `go test -race -mod=readonly ./... -count=1` | PASS，18.258 s，`CGO_ENABLED=1` |
| `go test -mod=readonly ./... -count=1 -cover` | PASS，80.7%，13.458 s |
| `go vet -mod=readonly ./...`、项目 Go `gofmt -l`、`git diff --check` | PASS |
| `npm run typecheck`、`npm run build:web`、`npm run build -- -o build/a-fix-candidate` | PASS，产生无 `e2e` 标签的 Windows 应用和安装包 |
| 原 A1–A7 自动化回归 | 覆盖退出示例、分页和身份、网络重试与 304、字段保留、锁/崩溃恢复、v1 迁移、导入/导出、凭据策略和脱敏；人工或外部授权条目见剩余验证 |
| `govulncheck v1.1.4 -show verbose ./...` | 修复前 2 条包级警告 GO-2026-6860 / GO-2026-6866、5 条模块级 HTTP/2 公告、0 条符号级可达。将 `x/net` v0.59.0 更新为兼容的 v0.62.0，其要求的 `x/sys` v0.49.0、`x/crypto` v0.58.0 一同更新。修复后输出 `No vulnerabilities found.` |
| `node --test electron/host-policy.test.cjs`、Go `js/wasm` 构建及离线桥接 | PASS，8 项宿主检查，桥接验证读、保存、导出和离线隔离 |

### 覆盖率对照

Windows amd64、Go 1.27.4、无 build tags、`CGO_ENABLED=0`，使用 `go test -mod=readonly ./... -count=1 -cover -coverprofile …`。本轮修改前复现审查的 **77.5%**，原始覆盖记录为 1,947/2,513（77.4771%）。保持其它命中计数固定，排除 Windows 托盘文件中的 0/85 语句后为 **80.1895%**，解释约 2.71 个百分点。再排除可定位的托盘挂接及设置入口后为 **80.2653%**。交接中的 **80.4%** 来自带有同一 HEAD 的更早未提交工作区。早期候选二进制哈希吻合，完整早期测试树和原始覆盖文件不可得。以上归因使用同一份命中计数，不能当作早期源码实测。最终候选覆盖率为 **80.7%**。[修复前记录](../build/a-fix-baseline/coverage-before.out) · [修复后记录](../build/a-fix-baseline/coverage-after.out) · [历史交接](HANDOFF-v1.1.md#20-a7-与-a-阶段本地验收2026-11-24)

### README 对照

同一组合成 Markdown 分别运行修复前、后的 Go 基准。原审查临时 fixture 已清理。各档表格是中位耗时与每次累计分配，超限档测的是拒绝路径。正常大小的 README 未观察到解析提速，响应时间由上限及锁外执行约束。[基准源码](../af4_render_test.go)

| 大小 | 修复前 | 修复后 |
|---|---|---|
| 100 KiB | 6.88 ms，8.28 MB | 7.48 ms，8.20 MB |
| 200 KiB | 13.35 ms，16.49 MB | 14.25 ms，16.33 MB |
| 400 KiB | 27.33 ms，32.88 MB | 入口拒绝，0 堆分配 |
| 800 KiB | 58.83 ms，65.64 MB | 入口拒绝，0 堆分配 |

### A7 同步基准

同一 Windows 主机，Ryzen 7 9800X3D，回环 mock HTTP 和实际临时磁盘提交，每场景 8 轮、重复 3 次。保持原请求预算。304 节省响应正文，固定请求数随清单页数变化；本机耗时和分配仅代表本 fixture。 [原始结果](../build/a-fix-baseline/sync-benchmark-after.txt)

| 仓库 | 请求/轮 | 复验 304/轮 | 全量中位 ms / MB | 复验中位 ms / MB |
|---|---|---|---|---|
| 8 | 34 | 33 | 9.95 / 3.68 | 9.43 / 4.05 |
| 50 | 202 | 201 | 28.87 / 21.96 | 30.25 / 24.03 |
| 200 | 803 | 802 | 94.20 / 86.61 | 99.66 / 93.71 |

## Windows 原生验证与已知边界

- Windows 11 25H2 build 26200.9974，实际启用了 WebView2 158.0.4370.33。旧版和普通 A-FIX 候选都在同等干净隔离条件下出现真实窗口并初始化 WebView2。将各自专用 profile 路径设置为普通文件后，两个版本均记录 `HRESULT 0x8000ffff` 且未初始化 WebView2。候选换回干净配置后恢复。五轮用外部锁保持工作区只读，数据 SHA-256 一致。这证明该环境故障可以解释错误码，独立审查当时的具体环境原因仍未确定。[原生启动对照](../build/a-fix-baseline/launch-960a3d4a18024cadbb899aa6a1145308/observations.json)
- 原生 `e2e` 构建实测首启八例、不同目录并行、同目录及 junction 激活既有实例、文件锁只读、v1 备份和迁移、v2 重启、README 安全、编辑草稿、损坏备份与日志脱敏。测试环境的 Explorer 拒绝注册托盘。本轮检查了拒绝时窗口保留与再次关闭退出，托盘恢复和退出使用原生窗口生命周期，模拟部分仅为托盘注册。复查实际渲染时修正了详情中健康等级标签换行，并重新构建及跑完冒烟。[原生冒烟](../scripts/smoke-stage-a.ps1) · [草稿确认与健康等级截图](../build/a-fix-baseline/visual-a579b0825c1344cb9e96e34d69f6dd9e/draft-dark.png)
- 真正的 Windows SaveFile/OpenFile 由 VibeDeck Settings 打开，脚本只向所启动测试进程的窗口提交合成路径。在独立进程持有数据锁时也能通过原生选择器完成只读导出，源文件哈希不变。测试读取应用生成的导入预览与确认文本，并在隔离 WebView2 测试渲染器提供确认响应。取消时原件和备份数不变，确认后原工作区备份与替换前 SHA-256 相同，导入停用原凭据，导出无凭据或缓存。[原生选择器回归](../scripts/smoke-workspace-dialogs.ps1)
- TOCTOU 的最终检查前，目标被编辑、替换、删除或创建时回归验证拒绝覆盖。占用目标且未开放删除共享时，Windows 拒绝替换，释放占用后正常保存。可控地让独立子进程在最终检查之后、`os.Rename` 之前替换或删除目标，Windows 上两种情况均可继续提交。这是平台替换没有比较并交换语义的边界。现有写锁隔离协作实例，临近提交的复查缩小外部程序可介入的时间窗口。未验证 OneDrive、网络盘及断电后的目录持久性。[Windows 文件系统回归](../af2_storage_windows_test.go) · [写入保护](../readonly.go)

### 签收前仍待核验

- 真实 GitHub 权限矩阵与 README 404、已登录 `gh`、原生 Windows 凭据实际读写，需要明确授权或独立合成账号环境。D7 Contents 探测和自动清除未启用。Windows 符号链接测试因当前用户无创建权限跳过，junction 已实测。资源管理器前台激活权限、普通桌面托盘可见性、OneDrive/网络盘仍需独立验证。
- OS 凭据和 JSON 分两次写入。进程在提交前崩溃或系统拒绝清理时，可能留下未引用的凭据槽。重新启动只读取已提交的引用；不会拾取孤立槽继续同步。共享旧凭据保留以免影响其他旧工作区。
- 低权限测试进程可以启动和使用原生应用。签收不包括系统信任、SmartScreen、安装器安装/升级或外部发布。候选应用和安装器皆 `NotSigned`，待授权的发布签名与正式验收另外处理。

## 候选构建

源码为 `feat/v1.1-a`、`c2876add5b5960cca29c7c70ff6494a4c2185afc+dirty`，含本轮前候选和上述修复。产品版本 **1.0.0**、JSON v2。Go 1.27.4 / MyGo 0.10.0 / Node 24.19.0 / npm 12.0.2，原生 Windows amd64，`CGO_ENABLED=0`，生产标签 `mygo_nodownload,mygo_noinspector`。两份产物未安装，供本地独立复测。

| 文件 | 大小（字节） | SHA-256 |
|---|---:|---|
| [VibeDeck.exe](../build/a-fix-candidate/windows-amd64/VibeDeck.exe) | 14,328,832 | `BEC0A6B3AD9A868453E71FE6E4DEC9DDE8724D4E580E396E8C0653A1BD37131F` |
| [vibedeck-setup-1.0.0-amd64.exe](../build/a-fix-candidate/windows-amd64/vibedeck-setup-1.0.0-amd64.exe) | 4,512,858 | `E9EA3A3BB140162EA7408383ACE0A6DAD7B4F0B692E1D743F788A99E69B65D8A` |

[产物校验值](../build/a-fix-candidate/SHA256SUMS.txt)

R2 复测修复的新候选见 [A-FIX-R2 复测修复报告](A-FIX-R2-REPORT-v1.1.md)；本文件的 A-FIX 候选保留作对比基线。

## 工作区改动记录

最终清单覆盖 124 个跟踪或未忽略文件，其中 23 个本轮新增、43 个内容修改，初始文件均仍存在。`git status --short` 从 69 项增至 95 项，暂存区为空。报告和测试文件一并列出，候选采用本轮末尾重新构建的生产源码。[逐文件基线、变动及 SHA-256](../build/a-fix-candidate/SOURCE-MANIFEST.json)

- 同步、状态和示例来源由 [github.go](../github.go)、[github_identity.go](../github_identity.go)、[retry.go](../retry.go)、[sync_outcome.go](../sync_outcome.go)、[example_data.go](../example_data.go)、[model.go](../model.go)、[service.go](../service.go)、[score.go](../score.go) 实现。
- 原子保存、同目录实例、迁移与传输使用 [main.go](../main.go)、[Windows 目录身份](../workspace_instance_windows.go)、[其他平台目录身份](../workspace_instance_other.go)、[Windows 文件替换检查](../workspace_file_windows.go)、[其他平台文件检查](../workspace_file_other.go)、[store.go](../store.go)、[json_store.go](../json_store.go)、[readonly.go](../readonly.go)、[migrate.go](../migrate.go)、[portable_fields.go](../portable_fields.go)、[workspace_transfer.go](../workspace_transfer.go)。
- 按工作区选择凭据由 [token.go](../token.go)、[token_policy.go](../token_policy.go)、[MyGo 适配](../platform_mygo.go) 和 [离线预览适配](../platform_electron.go) 实现。README 与编辑草稿更新位于 [render.go](../render.go)、[前端清洗与资源策略](../src/readme.ts)、[project-draft.ts](../src/project-draft.ts)、[app.ts](../src/app.ts)、[ui.ts](../src/ui.ts)、[style.css](../src/style.css)、[生成的绑定](../src/mygo.ts) 和 [离线预览 IPC](../electron/host-policy.cjs)。
- 新增 AF1–AF5 Go 回归和原生冒烟，用稳定身份更新了原 A 测试的 mock 输入。工具链和依赖修改集中在 [go.mod](../go.mod)、[go.sum](../go.sum)。用户说明见 [README](../README.md)，历史版本与规划见 [开发交接](HANDOFF-v1.1.md) 和 [原项目简介](PROJECT.md)。

本轮结果交给独立复测。只有正式签收后才接续 B 阶段。
