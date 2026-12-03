# VibeDeck v1.1-A-FIX-R2 复测修复报告

2026-11-25 · Windows x64 本地候选 · 开发方自测完成，待独立复测与签收。

本报告只覆盖独立审查提出的 A-FIX 阻断项以及明确授权的 R2-01 至 R2-07。工作区仍为 `feat/v1.1-a`，A1 提交 `c2876add5b5960cca29c7c70ff6494a4c2185afc`，其余改动保持未提交。测试使用合成工作区、mock HTTP、隔离原生目录和本地 WebView2；未使用真实 GitHub 账号、真实用户数据、真实凭据、系统安全设置或正式桌面入口。上一轮 A-FIX 候选保留在 `build/a-fix-candidate`，本报告只描述 R2 新候选。

## R2 修复矩阵

| ID | 对应独立审查 | 修复前复现 | 修复内容 | 回归证据 | 状态 |
|---|---|---|---|---|---|
| R2-01 | AF1-01、AF1-N4、AF1-N5、D16 | 旧 v1 内置示例 0/8 被识别，编辑后无法归档；nil/空集合比较不稳定 | 历史示例指纹只从 GitHub 元数据、提交/发布/语言等富证据生成 8 个规范化 SHA-256；精确匹配只生成 `pending`，不自动标记、不删除。用户可保留或确认；确认的已编辑示例进入导出归档，真实工作区不被混入 | `r2_example_classification_test.go`、旧种子原字节隔离探针、`TestR2HistoricalReviewDoesNotInferExampleProvenance` | FIXED |
| R2-02 | AF2-01、P2-27 | v1 缺少 `Settings.Username`/`User.Login` 回退；未验证的旧工作区改用户名会串号或保留旧用户卡 | v1 迁移分别回退两个旧字段；`legacy-recoverable` 保留线索和一致属主，显式确认后才绑定；`import-pending` 保留稳定 ID 但要求重新验证；未验证目标修改在请求前拒绝，旧资料不显示 | `TestAF2IndLegacyIdentityDefaults`、`TestAF3ReviewLegacyConfirmableUsernameChangeWithoutToken`、`TestR2LegacyIdentityMigrationAndReopen` | FIXED |
| R2-03 | AF5-01、AF5-02 | 窗口关闭/托盘退出丢失未保存备注和下一步；Electron 正常关闭直接退出 | 原生 `window_exit.go` 统一 `OnClose`/`OnBeforeQuit`/`OnQuitCanceled`/导航；托盘隐藏与正式退出分流；前端统一保存/放弃/继续编辑，保存失败保留窗口和草稿；Electron 宿主新增退出请求/授权桥接 | 原生 [smoke-r2-quit.ps1](../scripts/smoke-r2-quit.ps1) 全部 PASS（run `c719a17f50794a128d1dcd91d7296065`）；`node --test electron/exit-guard.test.cjs electron/host-policy.test.cjs` 11/11 PASS | FIXED |
| R2-04 | AF4-P2-01、AF4-P2-02 | 精确 256 KiB 深嵌套列表 22.9869 s、blockquote 8.1467 s；无 JS 清洗回归入口 | `render.go` 增加 64 层嵌套/缩进预检和结构提示；保留 256 KiB 输入、2 MiB 输出及表格预算。新增真实 `src/readme.ts` 浏览器回归，覆盖危险标签、属性、URL、SVG、嵌套 HTML、安全链接和本地锚点 | `r2_readme_test.go`：各病理输入 0–72 ms；`node scripts/test-readme-sanitizer.mjs` PASS | FIXED |
| R2-05 | P1-11 | 最终检查后、`os.Rename` 前替换或删除目标仍可提交 | 不伪装原子 CAS。保留锁、暂存读回、最终身份检查和备份；已补普通保存的 `.last-good` 备份、损坏工作区恢复入口和故障注入测试 | [RA-TOCTOU-001](RA-TOCTOU-001.md)、[技术确认](RA-TOCTOU-001-TECHNICAL-CONFIRMATION.md)、`ra_toctou_test.go` | CONDITIONAL ACCEPTANCE / PENDING INDEPENDENT REVIEW |
| R2-06 | AF1-N1、AF1-N2、AF1-N3 | 合法 301/302 moved 被计 4 个明细失败；unknown/partial 覆盖旧验证 Health 为 0；本地手动 Tags 虚增 Docs | 合法重定向改名按已核验字段计数，状态 partial；`computeHealth` 在未知/部分证据时保留此前已验证分数；Docs 只使用 GitHub Topics，不使用本地 Tags | `TestR2LegalRenameIsPartialNotFailed`、`r2_health_test.go`、`score_test.go` 更新后的回归 | FIXED |
| R2-07 | 审查 §5.1 Windows 环境 | 独立审查在自身环境得到 WebView2 `HRESULT 0x8000ffff`，不能复现原生窗口 | 同主机对比旧/新构建：干净 profile 均正常；仅把各自 profile 路径变成普通文件时两者都复现同一错误码；恢复干净 profile 后新构建正常。保留本机限制说明和手工复现步骤 | [R2 原生启动对照](../build/r2-native/launch-70a9d9417f864d4da848871fef143c69/observations.json) | LOCAL VERIFIED / 独立环境待复测 |

## R2-05 威胁模型与有条件接受记录

正式记录见 [RA-TOCTOU-001](RA-TOCTOU-001.md)，开发方技术确认见 [RA-TOCTOU-001-TECHNICAL-CONFIRMATION.md](RA-TOCTOU-001-TECHNICAL-CONFIRMATION.md)。核心结论是：同一 Windows 用户下的非协作本地程序若在最终检查后替换或删除工作区文件，应用仍会在 `os.Rename` 提交自己的 JSON；这属于最后写入者获胜和数据丢失风险，不提供跨用户提权。应用现有 OS 锁、唯一暂存、读回哈希、最终身份检查降低概率，不能消除。

产品负责人已给出 **ACCEPTED WITH CONDITIONS**；开发方已补充正式写入路径清单、最后良好备份（`vibedeck.json.last-good`）、恢复入口和隔离故障注入证据。当前仍为 `CONDITIONAL ACCEPTANCE / PENDING INDEPENDENT REVIEW`，不标记 `FULLY RESOLVED`，也不单独作为 A 阶段签收。

## 回归与测量

| 检查 | 结果 |
|---|---|
| `go test -mod=readonly ./... -count=1` | PASS，13.686 s |
| `go test -race -mod=readonly ./... -count=1` | PASS，19.346 s，`CGO_ENABLED=1` |
| `go test -mod=readonly ./... -count=1 -cover` | PASS，80.3%，13.493 s |
| `go vet -mod=readonly ./...`、`gofmt -l`、`git diff --check` | PASS |
| `npm run typecheck`、`npm run build:web` | PASS；dist JS 115.40 kB / gzip 39.82 kB，CSS 56.93 kB / gzip 11.38 kB |
| `node scripts/test-readme-sanitizer.mjs` | PASS（真实 `src/readme.ts` 经 headless Edge） |
| `node --test electron/exit-guard.test.cjs electron/host-policy.test.cjs` | PASS 11/11 |
| `scripts/smoke-r2-quit.ps1` | PASS；run `c719a17f50794a128d1dcd91d7296065` |
| `scripts/smoke-stage-a.ps1` | PASS；run `4bca3b540287457985639414b5bd36bd` |
| `scripts/smoke-workspace-dialogs.ps1` | PASS；dialog run `ce1c125a305549c08c85e78d357f5afc` |
| A7 8/50/200 同步基准 | PASS；中位全量/复验：8 仓 10.65/10.42 ms、50 仓 33.22/33.43 ms、200 仓 95.29/98.61 ms |
| `govulncheck` | 上一轮 `x/net` v0.62.0 修复后 `No vulnerabilities found.`；本轮未改依赖 |

### RA-TOCTOU 补丁后的复测

RA-TOCTOU-001 技术确认新增工作区备份/恢复后，按同一合成环境复测：`go test -mod=readonly ./... -count=1` PASS **14.160 s**；`-race` PASS **21.162 s**；`-cover` PASS **80.2%**；`go vet`、`gofmt -l`、`git diff --check`、`npm run typecheck` 与 `npm run build:web` 通过。新增 `TestRA*` 故障注入测试全部 PASS；详见 [技术确认](RA-TOCTOU-001-TECHNICAL-CONFIRMATION.md)。

## Windows 环境比较与手工步骤

本机为 Windows 11 25H2 build 26200.9974，WebView2 Evergreen 158.0.4370.33。对照结果见 [启动证据](../build/r2-native/launch-70a9d9417f864d4da848871fef143c69/observations.json)：

1. 旧 A-FIX 构建和 R2 构建在各自干净、独立的 WebView2 用户数据目录下均创建了 `VibeDeck` 窗口，`MainWindow=True`、`ProfileInitialized=True`，都加载 WebView2 158.0.4370.33。
2. 仅把 profile 路径替换成普通文件后，两者均记录 `HRESULT 0x8000ffff` 且 `ProfileInitialized=False`，说明该错误码可由不合法 profile 路径解释。
3. 恢复干净目录后 R2 新构建正常；工作区在外部锁下保持只读且哈希不变。证据中五个场景的合成 fixture 全部 `FixtureUnchanged=True`。

独立复测建议在干净 Windows 账户或隔离虚拟机执行：

1. 确认 WebView2 Evergreen 已安装，记录 Windows build、WebView2 版本和数据目录路径类型。
2. 使用 `--data-dir` 指向一个空的合成目录，确认出现 VibeDeck 窗口且存在 `msedgewebview2` 子进程。
3. 若出现 `0x8000ffff`，先检查 `VIBEDECK_WEBVIEW2_USER_DATA_FOLDER` 或其他 profile 路径是否指向文件、无权限目录或被占用的目录，不要修改系统安全策略。
4. 保留启动日志；日志只记录安全阶段和错误分类，不包含凭据、原始参数或用户数据。
5. 在独立环境复测真实安装器、托盘可见性、系统前台激活和凭据管理器；这些不属于本轮本地证据。

## 候选构建

源码为 `feat/v1.1-a`、`c2876add5b5960cca29c7c70ff6494a4c2185afc+dirty`，产品版本 **1.0.0**、JSON v2。Go 1.27.4 / MyGo 0.10.0 / Node 24.19.0 / npm 12.0.2，原生 Windows amd64，`CGO_ENABLED=0`，生产标签 `mygo_nodownload,mygo_noinspector`。两份产物未安装，供本地独立复测。

| 文件 | 大小（字节） | SHA-256 |
|---|---:|---|
| [VibeDeck.exe](../build/r2-candidate/windows-amd64/VibeDeck.exe) | 14,367,232 | `99A63B1D738BDA7D2A583ED3B468F61CF966B8F4C8FF1E76A0DC075F6EB2618A` |
| [vibedeck-setup-1.0.0-amd64.exe](../build/r2-candidate/windows-amd64/vibedeck-setup-1.0.0-amd64.exe) | 4,527,074 | `CCB66CA2212FC6094DF85624F35D2B25DBD4305ED2BF0341FB79C9E8B8E36222` |

[产物校验值](../build/r2-candidate/SHA256SUMS.txt)

RA-TOCTOU-001 技术确认补丁后的本地验证构建在 `build/ra-candidate/windows-amd64/VibeDeck.exe`（14,376,448 字节，SHA-256 `30CA0C6967DAE61D8267BB2520C286061150278BEA757EF831DD2F06A9357FF3`；安装器 4,527,775 字节，SHA-256 `49A1638DE4D0683F9A71D30CE80A9956B09A090E43C64F6749D5B37DD416512D`）。上一节 `build/r2-candidate` 保留为 R2 检查点，不作为 RA 补丁后的最终候选。RA 补丁后工作区清单覆盖 140 个文件：新增 39、修改 49、未变 52、缺失 0；`git status --short` 110 项，暂存区为空，`docs/PROJECT.md` 无差异。[逐文件清单](../build/ra-candidate/SOURCE-MANIFEST.json)

## 工作区改动记录

当前清单覆盖 137 个跟踪或未忽略文件，相对输入基线新增 36 个、内容修改 49 个、未变 52 个，基线文件无缺失。`git status --short` 为 107 项，暂存区为空，`docs/PROJECT.md` 无差异。[逐文件基线和 SHA-256](../build/r2-candidate/SOURCE-MANIFEST.json)

本轮新增和修改集中在 README 预览、历史示例审查、旧身份恢复、窗口退出、健康/重命名计数和相应测试。原 A-FIX 候选保留在 `build/a-fix-candidate`，不与本候选混用。
