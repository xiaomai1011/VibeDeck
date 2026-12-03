# RA-TOCTOU-001 技术确认（开发方）

**对应记录：** [RA-TOCTOU-001](RA-TOCTOU-001.md)  
**状态：** LOCAL SYNTHETIC VERIFICATION PASS — independent review pending  
**日期：** 2026-11-25

## 1. 写入路径清单

正式工作区写入统一由 `Service.commitStateLocked`（`service.go:157`）调用 `JSONStore.Save`（`json_store.go:93`）。生产构造路径 `Service.openWorkspaceLocked`（`service.go:124`）总会创建 `JSONStore`；没有正式写入入口使用裸 `saveState`。

| 入口 | 代码位置 | 保存路径 |
|---|---|---|
| 项目手动信息 | `service.go:369` | `commitStateLocked` → `JSONStore.Save` |
| 关闭到托盘偏好 | `service.go:442` | 同上 |
| 设置保存 | `service.go:465` | 同上 |
| GitHub 同步结果 | `service.go:742` | 同上 |
| 历史示例确认/保留 | `example_review.go:12` | `commitStateLocked` |
| 工作区导入 | `workspace_transfer.go:196` | 先 `.import.bak-`，再 `JSONStore.Save` |
| v1/v2 迁移 | `json_store.go:75–87` | 先 `.v1.bak-` / `.examples.bak-`，再 `JSONStore.Save` |
| 最后良好恢复 | `service.go:174` → `json_store.go:124` | `RestoreLastGood`（先保留当前文件） |

## 2. 锁覆盖

- `openWorkspaceGuard`（`readonly.go:83`）在打开工作区时调用 `newDataLock` 并 `Acquire`；Windows 实现 `data_lock_windows.go:27–38` 使用 `LockFileEx` 对锁文件持有独占区间。
- `JSONStore.Save` 开始时调用 `workspaceGuard.check`；`saveStateChecked`（`store.go:166`）在最终替换前调用 `workspaceGuard.checkDestination`。锁一直持有到 `JSONStore.Close`（`json_store.go:229`），覆盖打开、读取、备份、暂存、读回、最终检查、重命名和关闭。
- 锁获取失败时 `openWorkspaceGuard` 设置 `ErrReadOnly`（`readonly.go:93–99`）；`Service.checkWritableLocked` 和所有 `commitStateLocked`、导入、恢复入口都会拒绝写入；只读时 UI 保持浏览和导出，写入按钮禁用。
- 前端按钮禁用和 `Service.mu` 只是额外的人机/进程内保护，不被当作跨进程锁的证据。

## 3. 备份与恢复

- 普通保存前，`JSONStore.writeLastGood`（`json_store.go:177`）读取并完整解码当前有效目标，将精确字节写入 `vibedeck.json.last-good`。写入使用独立临时文件、`Sync`、读回逐字节校验和原子改名；失败会中止保存，不改变目标。
- 备份失败、暂存写入失败、暂存读回/校验失败、最终替换失败均在替换前返回错误，原文件保持不变，内存状态不发布（`TestRAStageWriteFailureAndFinalReplaceFailureKeepOriginal`、`TestRALastGoodBackupSurvivesFailedSave`）。
- 迁移保留 `.v1.bak-` / `.examples.bak-`；损坏文件保留 `.corrupt-`，绝不以 seed 覆盖（已有 `TestLoadStatePreservesCorruptFile`）；导入保留 `.import.bak-`。
- `JSONStore.RestoreLastGood`（`json_store.go:124`）只接受可解码的最后良好备份；先把当前文件完整保留为 `.restore-before-*`，再走同一暂存/读回/最终检查/原子替换路径。恢复失败时当前文件和最后良好备份都保留。`Service.RestoreLastGood` 在 `service.go:174` 提供应用层入口，错误页在匹配工作区读取错误时显示“恢复上次良好数据”。
- 恢复后重新打开 `JSONStore` 并 `Load` 的测试：`TestRARestoreLastGoodAfterCorruptPrimary`。

## 4. 故障注入证据

新增测试 `vibedeck/ra_toctou_test.go`：

| 场景 | 测试 |
|---|---|
| 正常保存生成最后良好备份；备份失败不改变原件、不损坏旧备份 | `TestRALastGoodBackupSurvivesFailedSave` |
| 暂存写入失败、最终替换失败均保持原件且不遗留暂存文件 | `TestRAStageWriteFailureAndFinalReplaceFailureKeepOriginal` |
| 损坏主文件后从有效备份恢复；恢复前原损坏字节保全；重开读取 | `TestRARestoreLastGoodAfterCorruptPrimary` |
| 应用初始化失败后通过 Service 恢复并重新加载 | `TestRAServiceRestoreLastGoodAfterInitFailure` |
| 恢复替换失败时损坏主文件和最后良好备份均不被覆盖 | `TestRARestoreFailurePreservesCorruptPrimaryAndLastGood` |
| 保存事务中进程异常退出，重启仍能读取原文件 | `TestRACrashDuringSaveLeavesReadablePrimary` |

已有补充：`vibedeck/af2_storage_windows_test.go` 覆盖最终检查后的外部替换/删除仍提交的剩余窗口；`vibedeck/readonly_test.go` 覆盖只读、外部变更和拒绝 seed；`vibedeck/workspace_transfer_test.go` 覆盖导入失败备份。

本地运行（Windows amd64，Go 1.27.4，合成目录，未使用真实数据）：

- `go test -mod=readonly ./... -count=1`
- `go test -mod=readonly ./... -race -count=1`
- `go vet -mod=readonly ./...`
- `go test -mod=readonly . -count=1 -run '^TestRA'`
- `node scripts/test-readme-sanitizer.mjs`（前置 UI 回归的一部分，见 R2 报告）
- `npm run typecheck`
- `git diff --check`

最终本地结果：完整 Go 回归 **14.160s PASS**；`-race` **21.162s PASS**；覆盖率 **80.2%**；`go vet`、格式检查和 `git diff --check` 通过。具体测试清单和输出由交付记录附带；本文件不替代独立复核。

## 5. 剩余窗口声明

`saveStateChecked` 的最后一次 `checkDestination` 与 `os.Rename` 之间仍有不可消除的短窗口。RA-TOCTOU-001 接受的是该窗口内同用户、非协作、已拥有工作区写权限的本地进程造成的最后写入者获胜/数据丢失风险；不承诺阻止该进程直接改写文件，也不覆盖 OneDrive、网络盘、多设备并发或设备/操作系统损坏。

**技术确认结论：** 3.1 的正式写入路径清单和锁覆盖、3.2 的最后良好备份/恢复路径已具备本地合成证据；P1-11 仍为 `CONDITIONAL ACCEPTANCE / PENDING VERIFICATION`，等待独立审查复核，不将本文件单独视为 A 阶段签收。

## 6. 本地验证构建

`build/ra-candidate/windows-amd64/VibeDeck.exe` 为本地未签名验证构建（14,376,448 字节，SHA-256 `30CA0C6967DAE61D8267BB2520C286061150278BEA757EF831DD2F06A9357FF3`）；安装器 `vibedeck-setup-1.0.0-amd64.exe`（4,527,775 字节，SHA-256 `49A1638DE4D0683F9A71D30CE80A9956B09A090E43C64F6749D5B37DD416512D`）。构建元数据为 Go 1.27.4、Windows amd64、CGO=0、`mygo_nodownload,mygo_noinspector`，未安装、未签名、未使用真实数据。

同一源码离线 WebView2 `scripts/smoke-stage-a.ps1 -AllowTraySimulation` PASS，覆盖独立工作区、只读 v1、迁移、README 政策、草稿、托盘和日志脱敏，运行目录 `build/stage-a-smoke/runs/db43fc9ff9894019af74c4431291973f`。
