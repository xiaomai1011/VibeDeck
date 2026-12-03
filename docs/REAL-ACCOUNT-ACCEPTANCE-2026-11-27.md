# VibeDeck 真实账号验收记录

**日期：** 2026-11-27  
**验收对象：** `build/ra-candidate/windows-amd64/VibeDeck.exe`  
**SHA-256：** `30CA0C6967DAE61D8267BB2520C286061150278BEA757EF831DD2F06A9357FF3`  
**系统：** Windows 11 25H2 / WebView2 158.0.4370.33  
**验收账号：** GitHub `xiaomai1011`  
**验收方式：** 隔离工作区、真实 GitHub API、CDP 自动化与截图  
**正式数据：** 未触碰 `vibedeck/userdata`  
**结论：** 本文覆盖的本地验收项通过；存在一项持续为“部分同步”的产品限制，见第 4 节。

## 1. 身份与权限

| 项目 | 结果 |
|---|---|
| GitHub 登录身份 | 通过，`xiaomai1011` |
| 凭据来源 | 进程环境变量 `VIBEDECK_GITHUB_TOKEN`，仅在验收进程内存在 |
| Token 类型提示 | 应用检测到较宽权限并给出使用 fine-grained Metadata/Contents 的建议 |
| 公开仓库数 | 7 |
| 私有仓库数 | 2 |
| 导入项目数 | 9 |

`gh auth status --hostname github.com` 显示的账号为 `xiaomai1011`，工作区设置为该账号。Token 未打印、未写入项目源文件。

## 2. 隔离工作区与真实同步

- 验收工作区：`build/live-acceptance/20261126-233055/data`
- 真实同步运行 1：`listed=9`、`read=9`、`verifiedFields=35`、`failedFields=1`、`coverage=partial`、`complete=false`、`added=9`
- 运行时间：约 12 秒
- 项目：StudyNext、VibeDeck、GZIST-DormSignin-Baiyun、code、pedagogy-harness、mytoken、seekdb-amd-600072、GZIST-Hotspot、GZIST-NetKeeper

展示结果：9 个项目卡片、7 个公开/2 个私有仓库、22 个标星、关注项 1 个。页面截图：`build/live-acceptance/dashboard-after-sync.png`。

## 3. 数据与安全场景

### 3.1 手动数据保留：通过

在 `StudyNext` 上写入：

- 备注：`真实账号验收：这条手动备注应在同步后保留。`
- 下一步：`验收测试-20261126-2334`

第二次真实同步后两项均保留。同步运行 2 仍为 `listed=9/read=9/verified=35/failed=1/partial`，没有重复新增。详情截图：`build/live-acceptance/detail-StudyNext-after-sync.png`。

### 3.2 Token 不落盘：通过

对验收工作区 184 个文件扫描 `ghp_*`、`github_pat_*`、`gho_*` 模式，匹配数为 0。`vibedeck.json` 中没有 `token` 字段，只有 Token 来源与掩码展示。

### 3.3 只读模式：通过

在独立副本中持有 `.vibedeck.lock` 后启动。UI 显示：

> 工作区当前为只读；另一个实例正在使用此工作区；你可以浏览和导出，不能保存或同步。

同步按钮均被禁用，主 JSON 修改前后 SHA-256 均为 `73202910E28CC7B3A414F0D8E06BE27FC043537B4EB1257C2CCC6A3CC77BC450`。截图：`build/live-acceptance/readonly-overview.png`。

### 3.4 备份与恢复：通过

在副本工作区故意破坏主 JSON 后启动：

1. 错误页显示“工作区无法读取；原文件未修改，备份位于 ... .corrupt-*”
2. 点击“恢复上次良好数据”
3. 从 `.last-good` 恢复，生成 `.restore-before-*`
4. 恢复后 9 个项目与手动下一步均存在，损坏文件和恢复前文件都保留

### 3.5 重复打开：通过（环境一致时）

在同一工作区、同一 `XDG_RUNTIME_DIR` 和同一启动包装下：

- 第一个实例运行
- 第二个实例退出代码 0，耗时约 64 ms
- VibeDeck 进程数保持不变，说明第二次启动激活了已有窗口，而非新开实例

这是同工作区单实例行为，不是“不同工作区也禁止打开”。

## 4. 残余限制与产品发现

1. **无 README 的仓库导致永久部分同步。** `xiaomai1011/code` 根目录确实没有 README（通过 GitHub contents API 核对），应用将 README 标为 `unknown/unavailable/404`，因此每次同步都是 `coverage=partial`，不会出现“上次完整同步”。数据没有丢失；这是保守策略的 UX 后果，需要产品决定是否把“已确认无 README”视为可接受，还是继续保留未知状态。
2. **宽权限 Token。** 验收使用环境变量 Token，应用提示建议改用 fine-grained Metadata/Contents。此次未使用 OAuth 或 GitHub CLI 凭据路径。
3. **网络故障与真实 API 异常未覆盖。** 离线 smoke 已覆盖网络失败、401/403/404、取消和备份；真实账号只验证了正常网络与一个真实 404。
4. **本轮验收候选早于图标修复。** `build/ra-candidate` 的标题栏仍是旧 SVG；源码已修复为 `src/assets/icon.png`，已通过 `build/icon-check` 的截图验证，并重新打包为 `build/ra-candidate-final`（仅品牌资源和前端打包变化，见第 5 节）。
5. **B1–B6 未验收。** 本次只覆盖 A 阶段本地运行范围，不构成 A 阶段正式签收或发布验收。

## 5. 最终候选

验收功能对象为 `build/ra-candidate`（SHA-256 见文首）。验收完成后修复标题栏旧 SVG，并重新打包出包含真实图标的候选：

- `build/ra-candidate-final/windows-amd64/VibeDeck.exe`，14,393,344 bytes，SHA-256 `2B4242D4B199EA74241330192C7223EE7FE66FD22674DBA59DAC9252A2BC92D9`
- `build/ra-candidate-final/windows-amd64/vibedeck-setup-1.0.0-amd64.exe`，4,529,862 bytes，SHA-256 `5AE4C555C642394B75C1CBE63DDEDC106DBFA995B34496CB2D423C3AD313737D`

该重建只改标题栏品牌资源和前端打包，不改测试覆盖的存储、同步和恢复逻辑；图标截图见 `build/live-acceptance/icon-titlebar.png`。

## 6. 证据文件

- `build/live-acceptance/dashboard-after-sync.png`
- `build/live-acceptance/settings-after-sync.png`
- `build/live-acceptance/detail-StudyNext-after-sync.png`
- `build/live-acceptance/readonly-overview.png`
- `build/live-acceptance/icon-titlebar.png`
- `build/live-acceptance/20261126-233055/data/vibedeck.json`

## 7. 最终判定

**通过（带限制）：** 身份、隔离工作区、真实同步、项目展示、手动数据保留、Token 不落盘、只读模式、备份恢复、单实例行为均通过本地真实账号验收。

**未通过：** 无不涉及数据丢失的功能性失败。

**重要限制：** 无 README 仓库使同步长期显示“部分同步成功”，需产品/策略确认。独立审查和正式发布验收仍需单独完成。
