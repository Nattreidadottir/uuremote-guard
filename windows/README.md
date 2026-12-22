# 被控守卫 · Windows 原生版（UURemoteGuard for Windows）

给 **网易 UU远程** 补一个「被控强提醒」的原生 Windows 桌面软件（当前版本 **v1.3.0**）：
当本机正在被他人通过 UU远程 控制时，立即按你选择的方式提醒——全屏红屏、屏幕四周警示边框、
或屏幕角落闪烁红点（可选角落与大小），并可选警报音；全程纯本地运行。

- 实测空闲基线（本机 Windows 11 + 网易 GameViewer）：`GameViewerServer.exe` 常驻，UDP 1 个（端口 62355）、
  已建立 TCP 1 条、CPU ≈0%、线程 ≈100。
- 同时支持旧版 `UURemoteServer.exe` / `UURemote.exe` 与新版 `GameViewerServer.exe` / `GameViewer.exe`
  两代进程名（容忍大小写、分隔符、版本后缀变体），不依赖安装路径、配置目录或版本号。

![Windows 全屏提醒](../docs/windows-alert.png)
![Windows 常规页「软件更新」](../docs/windows-update.png)

---

## 一、功能清单

- **原生 Windows 软件**：Win32 原生窗口 + GDI+ 抗锯齿文字（不依赖系统 ClearType），PerMonitorV2 高 DPI
- **三种提醒样式**：
  - `全屏提醒`：所有显示器红屏 + 径向呼吸光晕 + 滚动黄黑警示条 + 呼吸边框 + 计时 + 信号说明 + 双按钮
  - `屏幕边缘提醒`：四周警示边框（per-pixel alpha 分层窗口），中间完全透明不遮挡画面；**提醒栏宽度 12–220 px** 可调
  - `屏幕角落提醒`：闪烁小红点（分层窗口、完全鼠标穿透、不抢焦点）
- **屏幕角落常驻红点**：被控时在所选角落闪烁；**全屏/边缘提醒被收起、或倒计时自动结束后仍保留**，直到被控结束（顶部同时保留 HUD 胶囊）
  - **红点大小 8–64 px** 可调
  - **显示角落可自定义**：四角全部 / 左上 / 右上 / 左下 / 右下，可多选（至少保留一个角）
  - 仅角落样式时自动开启
- **各自独立的提醒时长**（步进 5 秒，0–600 秒）：
  - 全屏提醒持续时长（0 = 直到手动关闭；到点自动收起并保留胶囊+红点）
  - 屏幕边缘提醒持续时长（同上）
  - 警报音持续时长（0 = 随提醒持续；到点自动静音，画面不受影响；角落样式下到点结束本次响铃，角落红点继续常驻）
- **关闭后本次被控不再自动弹窗**：同一次被控期间关闭提醒（手动点「我知道了」/ Esc / Ctrl+Alt+G / 设置时长自动收起）后，不再自动弹出提醒窗口；顶部胶囊与角落红点保留，可点击胶囊或按 Ctrl+Alt+G 手动重新打开；远控断开后下一次新被控再提醒
- **是否接管鼠标键盘焦点**：开启 → 激活窗口、按钮可点、Esc 收起；关闭 → 不抢焦点、鼠标点击穿透，键鼠留在游戏窗口（角落红点始终不抢焦点）
- **自适应分辨率与缩放**：所有布局/字号按显示器 DPI 与分辨率实时计算（矢量重绘），1080p/4K、100%–200% 缩放下清晰不模糊、不变形
- **声音**：开关 + 独立音量 0–100%（waveOut 合成警报音 + 软件增益，不改系统音量）+ 试听
- **开机自启 / 后台无感驻留**：写 `HKCU\...\Run`（`"<exe>" --autostart`，登录后静默驻留托盘）；关闭主窗口可选「最小化托盘继续守护 / 直接退出」
- **自动更新（GitHub Releases）**：启动约 6 秒后自动检查一次，此后每 6 小时一次；`常规 → 软件更新` 可关闭自动检查或手动检查，托盘右键「检查软件更新…」。检查 `api.github.com/.../releases/latest`（失败回退 `main/update.json`），发现新版本自动下载便携版 `UURemoteGuard.exe` 到 `%LOCALAPPDATA%\UURemoteGuard\updates\`，依次校验大小、SHA-256（GitHub digest）、PE 头与内嵌 `ProductVersion` 资源；校验通过后仅在空闲（本机未被控、未控制他人、无提醒显示）时原地替换并重启，远控/提醒期间延后到结束后执行；失败自动回滚并在状态行/日志报错。代理路由依次尝试系统保存的 ProxyServer（即使「使用代理服务器」未开启）、`HTTPS_PROXY`/`HTTP_PROXY`、直连；可用 `UUG_UPDATE_PROXY` 强制指定或 `UUG_UPDATE_NO_PROXY=1` 强制直连
- **历史记录**：自动记录「本机被控」「控制他人」会话（时间/时长/信号/结束方式），可滚动、导出 CSV、二次确认清空
- **托盘**：自绘盾牌图标（空闲绿 / 被控红闪 / 控他蓝）；右键菜单（状态、打开主界面、立即断开远控、停止当前提醒、测试全屏/边缘/角落、暂停守护、开机自启、退出）
- **全局热键** `Ctrl+Alt+G`：收起当前提醒 / 已收起时重新弹出
- **立即断开远控**：结束 `GameViewerServer.exe` / `UURemoteServer.exe`，权限不足自动走 UAC 提权（`--kill-server`）
- **单实例**：重复启动唤起主界面（`--demo`/`--demo-edge`/`--demo-corner` 转发给已有实例）
- **隐私**：仅读 OS 公开的进程/套接字/CPU 元数据；守护与提醒不联网、不读屏幕内容、不读 UU 日志；仅自动更新检查/下载时访问 GitHub Releases（不上传任何本机数据，可在常规页关闭自动检查）
- **设置页滚动**：`提醒` 页内容较多，支持鼠标滚轮滚动（层渲染 + 裁剪 + 细滚动条）

---

## 二、交付产物

构建后输出目录（默认 `windows/dist/`，本工作区 `dist/`）：

| 产物 | 说明 |
|---|---|
| `被控守卫-Setup-1.3.0.exe`（约 12.9 MB） | 安装包：中文向导（安装位置 / 桌面快捷方式 / 开机自启 / 立即启动）；当前用户安装免 UAC；注册「应用」卸载项并生成 `uninstall.exe`；支持 `--silent [--dir=路径] [--no-desktop] [--no-autostart]` |
| `被控守卫-绿色版-1.3.0.zip`（约 5.5 MB） | 绿色版压缩包：`被控守卫.exe` + `信号探针.exe` + `运行信号探针.bat` + `使用说明.txt` |
| `被控守卫.exe` | 单文件绿色版（约 6.4 MB，含自动更新网络模块）：拷走即用，设置/历史存 `%LOCALAPPDATA%\UURemoteGuard\` |
| `信号探针.exe` | 控制台信号探针，用于采集真实被控数据来校准阈值 |
| `使用说明.txt` | 完整使用说明（功能、检测原理、校准步骤、FAQ） |

---

## 三、构建

依赖：Go 1.23+、[`goversioninfo`](https://github.com/josephspurrier/goversioninfo)、python3（仅用于清理输出目录与打 zip）。
如需从源码构建，先进入本仓库的 `windows/` 目录：

```bash
cd windows
./build.sh
```

- 本地开发若 `../dev/toolchain/go` 与 `../dev/gopath/bin/goversioninfo.exe` 存在会自动使用便携工具链（可用 `UUG_DEV` 覆盖）；
  否则回退到 `PATH` 中的 `go` 与 `goversioninfo`（`go install github.com/josephspurrier/goversioninfo/cmd/goversioninfo@latest`）。
- 产物输出到 `$UUG_DIST`（默认 `windows/dist/`）。
- 图标由 `tools/icongen` 程序化生成，`rsrc.syso` / `payload/app.exe` 每次构建时重新生成，均无需提交。
- 自动更新使用 Go 标准库 `net/http`（无第三方依赖），因此单文件 exe 从约 2.8 MB 增至约 6.4 MB。

### 发布新版本（维护者清单）

1. 同时更新版本号：`internal/version/version.go`、`packaging/versioninfo.json`、`packaging/versioninfo-setup.json`、`build.sh` 的 `VER`；
2. `./build.sh` 构建；
3. 在 GitHub 创建正式 Release（tag `vX.Y.Z`），上传并固定使用以下 ASCII 资源名：
   - `UURemoteGuard.exe`（自动更新只选择这个便携版 exe 资源）
   - `UURemoteGuard-Setup-X.Y.Z.exe`
   - `UURemoteGuard-portable-X.Y.Z.zip`
   - `SHA256SUMS.txt`
4. 把新版本号、`exe_size`、`exe_sha256` 与资源下载链接写入仓库根 `update.json`（GitHub API 不可达时的回退清单）；
5. 不要将 draft / prerelease 作为最新发布（客户端会跳过预发布版）。

开发自测参数：

```text
被控守卫.exe --render-ui=out.png --page=0..5 [--state=controlled] [--scale=1.5]
被控守卫.exe --demo --run-seconds=8 --shot=out.png --shot-delay-ms=1500
被控守卫.exe --demo-edge / --demo-corner
被控守卫.exe --test-controlled [--corner-mask=1..15]   # 模拟被控状态，验证 HUD / 红点 / 时长
被控守卫.exe --render-ui=out.png --page=3 --upd-status=idle|downloading|ready|error|uptodate [--upd-ver=1.4.0] [--upd-pct=42]
被控守卫.exe --trace                                    # 每秒采样写入 guard.log

更新调试环境变量：UUG_UPDATE_NO_APPLY=1（只下载不替换）、UUG_UPDATE_START_DELAY_MS=6000、
UUG_UPDATE_API=<url> / UUG_UPDATE_MANIFEST=<url>、UUG_UPDATE_NO_PROXY=1、
UUG_UPDATE_PROXY=http://host:port
```

---

## 四、检测原理与跨电脑兼容性

监测对象：UU远程 被控端 helper 进程（新版 `GameViewerServer.exe` / 旧版 `UURemoteServer.exe`）。
空闲时它只保持信令连接；本机被控时会新增 UDP 媒体流套接字、新增已建立 TCP 连接、CPU 占用升高、线程数增加。

| 信号 | 空闲基线（本机实测） | 被控时变化 | 权重 |
|---|---|---|---|
| UDP 新套接字 | 1 个（基线端口，如 62355） | 出现基线之外的新端口 | +3 |
| 已建立 TCP（非 LISTEN） | 1 条（如 `42.186.98.140:443`） | 比基线多 1 条 +2；≥2 条 +3 | +2 / +3 |
| CPU 占用 | ≈0% | >2% +1 / >5% +2 / >15% +3 | +1/+2/+3 |
| 线程数 | 约 100 | 比基线多 6 +1；多 12 +2 | +1 / +2 |
| 被控状态窗口 | 无 | helper 小窗口或标题含「被控」等字样 +1.5 | +1.5 |

- 判定：单次评分 ≥ 5 立即被控；或连续 2 秒 ≥ 4；解除：连续 4 秒 ≤ 1.5（防抖）
- 启动后用 6 秒**现场学习本机空闲基线**（UDP 端口集合、已建立连接、线程数），之后空闲时自动缓慢收紧
- **控制他人**：同思路监测主程序 `GameViewer.exe` / `UURemote.exe` 的 UDP / 新增连接 / CPU
- GameViewerServer 以更高权限运行：CPU/句柄通过 `NtQuerySystemInformation` 读取（普通权限可读）；
  「立即断开远控」普通权限被拒绝时自动走 UAC 提权

### 换一台电脑会失效吗？（安装位置 / 用户目录 / 版本号）

**不会依赖这些差异：**

- **不读 UU 的安装目录 / 注册表 / 配置文件 / 版本号**：只按进程名识别，支持 `UURemote*` 与 `GameViewer*` 两代名称及变体，
  不写死任何盘符或路径；UU 装在哪个盘、哪个用户目录、哪个版本都一视同仁。
- **不写死网络基线**：不同版本/不同机器的空闲 UDP 端口、连接数、线程数都不同，每次启动现场学习本机基线。
- **自身配置按 Windows 用户隔离**：`%LOCALAPPDATA%\UURemoteGuard\`（`settings.json` / `history.jsonl` / `guard.log`），
  不存在会自动创建；安装包默认装到 `%LOCALAPPDATA%\Programs\UURemoteGuard`，当前用户免 UAC。
- **命令行与自启动均用当前 exe 真实路径**（`os.Executable()`），安装目录任意。

**前提与注意：**

- 仅支持 64 位 Windows 10 / 11（`amd64`）。
- 若启动时本机**已经**处于被控中，最初 6 秒基线学习可能把被控状态当成空闲基线而漏掉这一次；
  建议开启开机自动启动（登录后空闲时即完成学习）。
- 若未来 UU远程 大改版换了完全不含 `UURemote` / `GameViewer` 的进程名，或彻底改变连接特征，需要更新名称匹配或按实测调权重。
- 阈值集中在 `windows/monitor.go` 顶部常量区。

### 尚需一次真实被控校准

自动化测试无法伪造他人的 UU远程 会话，**「真实被控」路径的阈值尚未用真实会话验证**。校准方式：

1. 空闲状态运行 `信号探针.exe --probe`（或双击 `运行信号探针.bat`），等约 8 秒看到 `baseline-learned`；
2. 用手机 / 另一台电脑通过 UU远程 连入这台 Windows 约 20 秒；
3. 观察 `server#... score=...` 是否升到 ≥5（或连续两次 ≥4）；若未达标，把探针输出与
   `%LOCALAPPDATA%\UURemoteGuard\guard.log` 反馈到 GitHub Issue，按实测调整权重。

---

## 五、实机验证记录

- ✅ v1.3.0 自动更新端到端（真实 GitHub Release `v1.3.0`，资产带 SHA-256 digest）：
  - 构建 `Version=1.2.0` 的旧版测试 exe 在隔离目录运行：`update-check-start` → `update-available latest=1.3.0 asset=UURemoteGuard.exe digest=true source=api` → 下载（经已保存 ProxyServer 约 4.6 秒下完 6.4 MB；环境代理被阻断时路由自动切换）→ `update-downloaded` → `update-ready` → `update-applying` → `update-applied from=1.2.0 to=1.3.0` → 旧进程退出、新进程 `app-start version=1.3.0`（相同参数继续运行）→ 再次检查 `update-check-result uptodate`；`.old` 自动清理、updates 目录清空
  - 备用清单回退：API 指向不存在的 Release（全部路由失败）→ 自动回退 `raw.githubusercontent.com/.../main/update.json`（经已保存 ProxyServer）→ `source=manifest` → 同样完成下载 / 校验 / 原地替换 / 重启
  - 常规页「软件更新」卡片：idle / downloading 41% / ready（立即更新）/ error / uptodate 状态渲染检查通过；下载完成托盘气泡与 700ms 后应用（空闲时）
  - v1.3.0 静默安装 / 静默卸载复测通过；绿色版 zip 校验通过
- ✅ 编译：主程序 / 探针 / 安装包（v1.3.0）构建通过；exe 内嵌图标、manifest（PerMonitorV2）与 1.3.0 版本信息资源（单文件 exe 约 6.4 MB）
- ✅ v1.2.1 修复：「提醒」滚动页不再覆盖左侧导航（只 Blit 内容列）；滚动页绘制与命中统一单次滚动偏移（滚到底点击「提醒时接管鼠标键盘焦点」仅切换 `take_focus`）；关闭提醒后同一次被控不再自动弹窗（旧间隔 10s 跑 15s 仅 1 次 `alert-shown`）
- ✅ 真实桌面（3840×1600 @150%）：
  - 全屏 / 边缘提醒与主界面 6 页、安装向导
  - 角落红点：四角、仅左上+左下、仅右上+右下、仅左上+右下等位掩码（`--corner-mask`）抓屏验证，日志 `wins=2 mask=...`
  - 模拟点击「左上」「四角全部」「右下」→ `settings.json` 的 `corner_mask` 正确写入（15 → 14 → 15 → 7）
- ✅ 模拟被控（`--test-controlled` 开发验证开关）：
  - 全屏 5 秒自动收起 → 保留 HUD 胶囊 + 四角红点；边缘 3 秒自动收起 → 红点按新尺寸重建
  - 角落样式（无声）仅红点不弹 HUD；角落样式 + 警报音 2 秒 → 到点停铃，间隔后再次响铃
  - 全屏 demo + 警报音 2 秒 → 到点仅停声，画面继续
- ✅ 不接管焦点的边缘提醒（`take_focus=false`）：分层窗口显式 `ShowWindow(SW_SHOWNOACTIVATE)` 后可见
- ✅ 6 秒基线学习（`udp=1 [62355] estab=1 threads=100`）、探针输出、声音 waveOut、模拟点击改设置
- ✅ v1.2.1 静默安装 / 静默卸载复测通过；测试残留数据已清理
- 🔧 加固：进程名匹配改为「精确名 + 变体规则」；窗口启发式仅对 helper 进程的小窗口生效，避免不同版本 GUI 小窗口误报
- ⏳ 待实测：真实被控会话触发阈值（见上「校准」）；「控制他人」阈值；`立即断开远控` 的 UAC 提权路径

---

## 六、已知限制

- 独占全屏 DirectX 游戏上，全屏提醒可能被游戏盖住（Windows 限制）：请用「屏幕边缘提醒 / 屏幕角落提醒」或把游戏设为无边框窗口
- 「立即断开远控」需要 UAC 管理员确认（helper 进程权限更高）
- 未做代码签名：首次运行可能触发 SmartScreen「更多信息 → 仍要运行」
- 「控制他人」检测为启发式，未经真实控他会话校准
- `legacy-ps1/` 为早期 PowerShell 5.1 原型（已被本 Go 原生版取代，仅作历史存档）
- 自动更新依赖 GitHub Releases 可达性（API/download 域名被网络环境阻断时，请开启系统代理、设置 `HTTPS_PROXY` 或 `UUG_UPDATE_PROXY`）；未做 Authenticode 代码签名，安全校验依赖 HTTPS + SHA-256 + PE 版本号

## 七、目录结构

```text
windows/
├── *.go                    ← 主程序源码（入口 app.go / main.go；监控 monitor.go / probe.go）
├── internal/art            ← 程序化图标绘制
├── internal/version        ← 版本常量（var Version，可用 -ldflags -X 覆盖用于测试）
├── update.go               ← GitHub Releases 自动更新（API/manifest、校验、原地替换重启）
├── packaging/              ← manifest、versioninfo、使用说明.txt
├── tools/icongen           ← 多尺寸 .ico 生成器
├── build.sh                ← 一键构建（图标→资源→主程序→探针→安装包→zip）
└── legacy-ps1/             ← 旧版 PowerShell 原型（历史存档）
```
