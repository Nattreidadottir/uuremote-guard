# 被控守卫 · UURemoteGuard

给 **网易 UU远程** 补一个“被控强提醒”的跨平台开源小工具。

UU远程 本身在被控时只有一个很容易忽略的「本机被控中」小界面，没有全屏提醒、没有提示音设置。
**被控守卫** 常驻后台，一旦检测到本机正在被别人远程控制，立刻在你的屏幕上弹出醒目提醒（全屏红屏 / 屏幕边缘警示框 / 屏幕角落闪烁红点，可选警报音），
托盘 / 菜单栏同步红色闪烁；提醒关闭后本次被控期间不再自动弹窗，顶部保留红色胶囊 + 角落红点（可点击胶囊或按热键手动重开），下一次新的被控再提醒。

![macOS 全屏提醒效果](docs/mac-overlay.jpg)

> 纯本地守护、不读屏幕内容；Windows 版仅自动更新检查/下载时访问 GitHub Releases（可在设置关闭）；Windows 为单文件原生 exe（约 6.4 MB，无 .NET / 运行时依赖），
> macOS 为原生菜单栏 App（实测常驻 0.07% 单核 CPU / 13 MB）。

![Windows 全屏提醒效果](docs/windows-alert.png)
![Windows 提醒设置](docs/windows-settings.png)
![Windows 自动更新（常规页）](docs/windows-update.png)

---

## 🖥 平台支持

| 平台 | 形态 | 技术栈 | 状态 |
|---|---|---|---|
| **macOS** 11+ | 原生菜单栏 App（`被控守卫.app`，无 Dock 图标），**v1.4.1**，提供 DMG 安装包（GitHub Releases） | Swift + AppKit + CoreGraphics + IOKit + Carbon + libproc | ✅ 已构建、实机验证（含一次真实被控 2~3 秒触发）；v1.4.0 对齐 Windows 核心功能，v1.4.1 新增 DMG 安装包 |
| **Windows** 10/11 x64 | 原生桌面软件（安装包 / 绿色版 zip / 单文件 exe），**v1.3.0** | Go 1.23 + Win32 + GDI+（无第三方运行时） | ✅ 已构建、实机验证并发布 GitHub Release；真实被控阈值待校准 |

两套实现**检测思路一致**：盯住 UU远程 被控端负责抓屏/编码/推流的 helper 进程
（macOS `UURemoteServer`；Windows 旧版 `UURemoteServer.exe` / 新版 `GameViewerServer.exe`）。
> 你主动去控制别的电脑时，忙的是主程序（macOS `UURemote` / Windows `GameViewer.exe` 或 `UURemote.exe`），
> 这个 helper 保持空闲 → 不会误报。

---

## 🪟 Windows 版（原生 v1.3.0）

完整说明见 [`windows/README.md`](windows/README.md) 与 [`windows/packaging/使用说明.txt`](windows/packaging/使用说明.txt)。

### 功能特性

- 🚨 **三种提醒样式**
  - `全屏提醒`：所有显示器红屏 + 径向呼吸光晕 + 滚动黄黑警示条 + 呼吸边框 + 计时 + 信号说明 + 双按钮
  - `屏幕边缘提醒`：四周警示边框（per-pixel alpha 分层窗口），中间完全透明不遮挡画面；**提醒栏宽度 12–220 px** 可调
  - `屏幕角落提醒`：屏幕角落闪烁小红点（完全鼠标穿透、不抢焦点）
- 🔴 **屏幕角落常驻红点**：被控时在所选角落闪烁；**全屏/边缘提醒被收起、或倒计时自动结束后仍保留**，直到被控结束（顶部同时保留 HUD 胶囊）
  - **红点大小 8–64 px** 可调；**显示角落可选** 四角全部 / 左上 / 右上 / 左下 / 右下，支持多选（至少保留一个角）
  - 选择「屏幕角落提醒」样式时自动开启
- ⏱ **各自独立的提醒时长**（步进 5 秒，0–600 秒）：全屏提醒 / 屏幕边缘提醒 / 警报音各自设置自动结束时间（角落样式下警报音到点结束，角落红点继续常驻）
- 🔁 **关闭后本次被控不再自动弹窗**：同一次被控期间只要关闭提醒（手动点「我知道了」/ Esc / Ctrl+Alt+G，或到达时长自动收起），就不会再自动弹出提醒窗口；顶部胶囊与角落红点保留，可点击胶囊或按 Ctrl+Alt+G 手动重新打开；远控断开后下一次新被控才会重新提醒
- 🖱 **是否接管鼠标键盘焦点**：可关闭，让提醒只显示画面、鼠标点击穿透，键鼠输入留在你的游戏窗口里
- 🖥 **自适应分辨率与缩放**：PerMonitorV2，布局/字号按显示器 DPI 与分辨率实时矢量重绘，1080p/4K、100%–200% 清晰不变形
- 🔊 **警报音**：开关 + 独立音量 0–100%（waveOut 合成 + 软件增益，不改系统音量）+ 试听 + 定时静音
- 🚀 **开机自启 / 后台无感驻留**：当前用户启动项 `HKCU\...\Run`（免管理员）；关闭主窗口可选最小化托盘继续守护
- 🔄 **自动更新（GitHub Releases）**：默认启动约 6 秒后及每 6 小时检查最新正式版（`api.github.com` 的 latest Release，失败回退仓库根 `update.json` 清单）；发现新版本自动下载便携版 `UURemoteGuard.exe`，校验大小 / SHA-256（GitHub 提供 digest 时强制校验）/ PE `ProductVersion` 资源；仅在空闲（未被控、未控制他人、无提醒显示）时原地替换并重启，远控或提醒中会等待结束后执行；失败自动回滚并显示原因；支持 Windows 系统代理 / 系统保存的 ProxyServer / `HTTPS_PROXY` 环境变量多路由自动回退；`常规 → 软件更新` 可关闭自动检查或手动检查（就绪时按钮变「立即更新」）；托盘右键「检查软件更新…」；新进程启动后自动清理 `.old` 备份
- 🧾 **历史记录**：自动记录「本机被控」「控制他人」会话，滚轮浏览、导出 CSV、二次确认清空
- 🛑 **立即断开远控**：结束 helper 进程；权限不足时自动走 UAC 提权
- 🧭 **托盘 + 热键**：空闲绿盾 / 被控红闪 / 控他蓝盾；`Ctrl+Alt+G` 收起或重新弹出提醒
- 📦 **交付形态**：图形安装包（`--silent` 静默安装、写入「应用」卸载项）、绿色版 zip、单文件绿色版
- 🔒 **隐私**：仅读 OS 公开的进程 / 套接字 / CPU 元数据；守护与提醒不联网、不读屏幕、不读 UU 日志；仅自动更新检查/下载时访问 GitHub Releases（不上传本机数据，可在常规页关闭自动检查）

### 构建

需要 Go 1.23+、`goversioninfo`、python3（用于清理输出与打 zip）。在仓库根目录执行：

```bash
cd windows
./build.sh          # 产物输出到 windows/dist/
```

> 本地开发若 `../dev/toolchain/go` 与 `../dev/gopath/bin/goversioninfo.exe` 存在会自动使用便携工具链；
> 否则回退到 `PATH` 中的 `go` / `goversioninfo`（`go install github.com/josephspurrier/goversioninfo/cmd/goversioninfo@latest`）。

### 快速开始

1. 运行安装包（或绿色版 `被控守卫.exe`），托盘出现盾牌图标即守护中。
2. 右键托盘图标 →「测试提醒：全屏 / 屏幕边缘 / 屏幕角落红点」看 8 秒演示。
3. 在「提醒」页选择样式、各自时长、红点大小与显示角落、是否接管焦点等；确认后开启「开机自动启动」。
4. 被控时自动提醒；可在全屏提醒上点「立即断开远控」（会弹 UAC 确认）。

### 跨电脑兼容性（安装位置 / 配置目录 / 版本号）

- **不读取 UU远程 的安装目录、注册表、配置文件或版本号**：只按进程名识别，同时支持 `UURemote*` / `GameViewer*`
  两代进程名与大小写/分隔符/后缀变体；UU 装在哪个盘、哪个用户、哪个版本都一样。
- **基线不写死**：每次启动现场学习该机空闲基线（UDP 端口、已建立连接、线程数），自动适配不同电脑与版本。
- **自身数据固定**：`%LOCALAPPDATA%\UURemoteGuard\`（按 Windows 用户隔离，自动创建）；安装到 `%LOCALAPPDATA%\Programs\UURemoteGuard`。
- **前提**：64 位 Windows 10/11；启动后前 6 秒为空闲基线学习期（建议开机自启，登录后空闲即完成学习）。
  若未来 UU 大改版更换了完全不同的进程名或传输特征，需要更新匹配或按探针实测调权重。

### 检测原理与待校准

- 信号与权重：UDP 新套接字 +3；已建立 TCP 超过基线 +2（≥2 条 +3）；CPU >2%/+5%/+15% → +1/+2/+3；
  线程比基线多 6/+12 → +1/+2；helper 小窗口或含「被控」等标题窗口 +1.5。
- 判定：单次 ≥5 立即被控；或连续 2 秒 ≥4；解除：连续 4 秒 ≤1.5。
- ⚠️ **真实被控会话阈值尚未实测**：请空闲运行 `信号探针.exe --probe` 8 秒后，用另一台设备通过 UU远程 连入本机约 20 秒，
  观察 `score` 是否达到阈值；把探针输出与 `%LOCALAPPDATA%\UURemoteGuard\guard.log` 发 Issue 即可校准（权重集中在 `windows/monitor.go` 顶部）。

### 已完成的实机验证

- **自动更新端到端（v1.3.0，真实 GitHub Release `v1.3.0`，资产带 SHA-256 digest）**：`Version=1.2.0` 旧版测试 exe 放入隔离目录（独立 `LOCALAPPDATA`）→ 启动 1.2 秒后检查 API 发现 v1.3.0 → 下载 `UURemoteGuard.exe`（`source=api`、`digest=true`；经已保存 ProxyServer 约 4.6 秒完成 6.4 MB，环境代理被阻断时自动切换路由）→ 校验大小 / SHA-256 / PE `ProductVersion` → 日志 `update-applying` → 旧 exe 改名 `.old`、写入新 exe、释放单实例互斥 → 以相同参数启动新版本 → `update-applied from=1.2.0 to=1.3.0`、`app-start version=1.3.0`、随后 `update-check-result uptodate`；`.old` 被新进程自动清理，updates 目录清空
- 备用清单回退：将 API 指向不存在的 Release（全部路由失败）→ 自动回退 `raw.githubusercontent.com/.../main/update.json`（经已保存 ProxyServer）→ 日志 `source=manifest` → 同样完成下载 / SHA-256 + PE 版本校验 / 原地替换 / 重启（`update-applied from=1.2.0 to=1.3.0`）
- 更新界面：常规页「软件更新」卡片 idle / 下载 41% / ready（立即更新）/ error / uptodate 离屏渲染检查通过
- 编译与打包：主程序 / 探针 / 安装包 v1.3.0（内嵌图标、PerMonitorV2 manifest、1.3.0 版本信息；单文件 exe 约 6.4 MB）；1.3.0 静默安装 / 静默卸载复测通过，绿色版 zip 内容校验通过
- 真实桌面 3840×1600 @150%：全屏/边缘提醒、主界面 6 页、安装向导、角落红点位掩码；模拟点击写入 `corner_mask`（15 → 14 → 15 → 7）
- v1.2.1 修复：提醒滚动页遮挡侧栏（只 Blit 内容列）；滚动后绘制/命中统一单次偏移（滚到底点击「接管鼠标键盘焦点」只切换 `take_focus`、红点开关正常）；同一次被控关闭提醒后不再自动弹窗（带旧间隔 10s 配置跑 15s 仅 1 次 `alert-shown`）
- 模拟被控（`--test-controlled`）：时长自动收起后 HUD 胶囊 + 红点保留；关闭后本次被控不再自动弹窗；测试残留已清理
- 已知限制：独占全屏 DirectX 游戏可能盖住全屏提醒（请用边缘/角落样式）；「立即断开远控」需 UAC；未签名可能触发 SmartScreen；自动更新需要能访问 GitHub（本机网络受限时需开启系统代理或设置 `HTTPS_PROXY` / `UUG_UPDATE_PROXY`）

---

## 🍎 macOS 版（原生 v1.4.1）

完整说明见 [`macos/README.md`](macos/README.md)。

### 下载安装（DMG）

从 [GitHub Releases](https://github.com/Nattreidadottir/uuremote-guard/releases/latest) 下载 **`UURemoteGuard-1.4.1-macOS.dmg`**（约 1.4 MB）：

1. 双击打开 DMG，把「被控守卫」拖入右侧 Applications 文件夹
2. 首次打开：安装包为临时签名（ad-hoc，未使用 Apple 开发者证书、未公证），系统可能提示“无法打开”/“未验证开发者”，请到 **系统设置 → 隐私与安全性 → 仍要打开**；或执行：
   ```bash
   xattr -dr com.apple.quarantine "/Applications/被控守卫.app"
   ```
3. 启动后菜单栏出现盾牌图标即开始守护（无 Dock 图标），首次约 6 秒学习本机空闲基线

> 系统要求：macOS 11 Big Sur 或更高版本（Apple Silicon / arm64）。DMG 内附 `安装说明.txt`。

![macOS DMG 安装界面](docs/mac-dmg.png)

### 功能特性

- 🚨 **三种提醒样式**
  - `全屏提醒`：所有显示器红屏 + 径向呼吸光晕 + 滚动黄黑警示条 + 呼吸边框 + 计时 + 信号说明 + 双按钮
  - `屏幕边缘提醒`：四周黄黑警示边框 + 向内渐隐红光，**中间完全透明、鼠标点击穿透**；宽度 24–220 pt 可选（默认 56）
  - `屏幕角落提醒`：仅在屏幕角落显示闪烁小红点（鼠标穿透、不抢焦点）
- 🔴 **屏幕角落常驻红点**：被控时在所选角落闪烁；全屏/边缘提醒被收起或到点自动收起后仍保留，直到被控结束（顶部同时保留 HUD 胶囊）；大小 8–64 pt、显示角落可多选（至少保留一个角）
- ⏱ **各自独立的提醒时长**：全屏提醒时长 / 边缘提醒时长（0=直到手动关闭；5~300 秒可选），到点自动收起并保留 HUD + 角落红点
- 🔁 **关闭后本次被控不再自动弹窗**：手动（「我知道了」/ Esc / Alt+F4 / `⌃⌥G` / 到时自动）/ 同一次被控期间不再自动弹出提醒窗口；HUD 胶囊与角落红点保留，点击胶囊或按 `⌃⌥G` 可手动重新打开；远控断开后下一次新被控再提醒
- 🖱 **是否接管鼠标键盘焦点**：可关闭（不抢焦点、点击穿透，只能 `⌃⌥G` 或到时收起）；红点始终不抢焦点
- 🖥 **自适应分辨率/缩放**：全屏与边缘按矢量实时绘制，Retina 清晰
- 🎯 **现场学习空闲基线（6 秒）**：按 UDP 端口集合 / 已建立 TCP / 线程数现场学习本机基线，空闲时自动收紧、UDP 端口漂移 8 秒后自动采纳；同时兼容 `UURemoteServer` 与新版 `GameViewerServer` 进程名及变体（不依赖安装路径/版本号）
- 🧭 **菜单栏 + 全局热键**：盾牌（空闲）/ 红色闪烁「⚠ 被控中」/ 橙色「演示中」/ 灰色「已暂停」；`⌃⌥G` 收起或重新弹出提醒
- ⏸ **暂停守护**：临时停止判定与提醒
- 🛑 **立即断开远控**：`kill -9` 被控端 helper（UU 守护进程约 3 秒内自动重启，不影响后续使用）
- 🧾 **历史记录**：自动记录本机被控会话（JSONL），菜单导出 CSV / 清空
- 🔒 **纯视觉静音**：无警报音/语音/音量修改（按使用者要求移除）；不联网、不读屏幕内容、不读 UU 日志
- ⚡ **极低占用**：常驻 ~0.07% 单核 CPU / 13 MB / 零子进程（全部采样走进程内 API）

### 安装 / 构建

```bash
cd macos
./build.sh               # 编译 Swift → 生成图标/Info.plist → 安装到 ~/Applications/被控守卫.app → 写 LaunchAgent → 启动
./build.sh --no-install  # 只编译出 build/被控守卫.app，不改动本机安装
./package-dmg.sh         # 打包安装镜像 → dist/UURemoteGuard-1.4.1-macOS.dmg（不改动本机安装）
./package-dmg.sh --plain # 纯 hdiutil 打包（无背景/图标排版，离线可用）
```

- 应用：`~/Applications/被控守卫.app`（菜单栏盾牌图标，`LSUIElement`，无 Dock 图标）
- 登录自启：`~/Library/LaunchAgents/com.local.uuremoteguard.plist`（菜单里「登录时自动启动」可开关）
- 日志：`~/Library/Logs/UURemoteGuard/guard.log`；历史：`~/Library/Application Support/UURemoteGuard/history.jsonl`
- 依赖：macOS 11+、Xcode Command Line Tools（`swiftc`、`iconutil`、`codesign`），无第三方运行时依赖。
- 打包 DMG：需要 `python3`；`package-dmg.sh` 首次运行会在 `macos/build/.dmgvenv` 自动安装 [dmgbuild](https://pypi.org/project/dmgbuild/) 写入背景图与图标位置（失败自动回退纯 hdiutil）。DMG 内含 App、Applications 快捷方式、`安装说明.txt`、背景图与卷图标。

### 菜单说明

点菜单栏盾牌图标（每次打开动态刷新）：

| 菜单项 | 说明 |
|---|---|
| 状态 / 信号 | 守护中 / ⚠️ 本机正在被远程控制（已持续 00:00:00）/ 已暂停 / 演示中；基线学习中… 或 CPU / UDP新 / TCP超 / 线程 / 评分 |
| 测试提醒（8 秒演示，静音） | 子菜单：全屏提醒 / 屏幕边缘提醒 / 屏幕角落红点（纯视觉、不发声、不改音量） |
| 停止当前提醒（⌃⌥G）/ 立即断开远控 | 仅提醒/被控时出现；断开 = `kill -9` helper，面板状态变为「已发送断开指令，正在等待远控结束…」 |
| 提醒样式 | 全屏 / 屏幕边缘 / 屏幕角落红点（持久化） |
| 屏幕边缘宽度 | 24 / 40 / 56 / 80 / 120 / 160 / 220 pt（立即重建当前边缘提醒） |
| 全屏提醒时长 / 边缘提醒时长 | 0（直到手动关闭）/ 5 / 10 / 15 / 30 / 60 / 120 / 300 秒 |
| 角落红点 | 被控时常驻角落红点 开关；红点大小；显示角落（左上/右上/左下/右下 可多选） |
| 提醒时接管鼠标键盘焦点 / 在所有显示器上提醒 | 开关，默认开 |
| 暂停守护 / 记录每 tick 信号日志（调试） | 暂停判定与提醒；`tick` 全量日志（等价 `--trace`） |
| 登录时自动启动 / 打开运行日志 / 导出历史 CSV… / 清空历史记录 / 重新加载监控进程 | — |
| 退出被控守卫（停止守护） | 手动退出（彻底停用请先取消登录自启） |

### 命令行调试 / 自测

```bash
BIN="/Users/$USER/Applications/被控守卫.app/Contents/MacOS/UURemoteGuard"
"$BIN" --demo --silent                 # 全屏演示（8 秒）
"$BIN" --demo --silent --mode edge     # 屏幕边缘演示（也支持 --edge）
"$BIN" --demo --silent --mode corner   # 角落红点演示（也支持 --corner）
"$BIN" --demo --silent --hud           # 全屏演示 2.6 秒后模拟「我知道了」
"$BIN" --test-controlled [--hud] [--mode edge|corner]   # 模拟 20 秒“本机被控”，验证 全屏→HUD→角落红点→历史记录 全链路
```

### macOS 检测原理

监测对象：UU远程 / GameViewer 被控端 helper 进程（`UURemoteServer` / `GameViewerServer` 及变体；按进程名规则识别，排除 guard/probe/setup/uninstall）。
全部采样走进程内 API，每秒 1 tick：

| 信号 | 采集方式 | 权重 |
|---|---|---|
| UDP 新端口 | `proc_pidinfo/proc_pidfdinfo` 读 `insi_lport`，端口不在 6 秒学习到的空闲基线集合内 | +3 |
| 已建立 TCP 超出基线 | `tcpsi_state == 4`，比基线多 1 条 +2 / ≥2 条 +3 | +2 / +3 |
| CPU 占用 | `proc_pid_rusage` 时间差分 | >2% +1 / >5% +2 / >15% +3 |
| 线程数超出基线 | `PROC_PIDTASKINFO` `pti_threadnum` | ≥6 +1 / ≥12 +2 |
| 被控状态窗口 | `CGWindowList`（helper 小窗 / GUI 浮层小窗 / 标题含「被控」） | +1.5 |
| 休眠断言（macOS 辅助） | `IOPMCopyAssertionsByProcess` | +2（不单独触发） |

- 启动后 **6 秒现场学习本机空闲基线**（最少已建立 TCP → 最少 UDP → 最少线程），空闲时自动缓慢收紧；UDP 端口漂移（无新 TCP 且 CPU <2% 持续 8 tick）自动采纳
- 判定：单 tick ≥5 立即进入；或连续 2 秒 ≥4。解除：连续 4 秒 ≤1.5
- 只采样被控端 helper；主程序忙（你控制别人时）不会误报
- 实测：2026-12-21 23:21 真实被控会话连上后约 2~3 秒触发全屏提醒（当时旧算法 `inet 1→3→2`、`udp 0→1`）；v1.4.0 基线学习实测空闲 `udp=1 ports=[7136] estab=1 threads=22`（空闲已有 1 个 UDP 端口，新算法按端口集合排除，不再误报）

### 已知限制（macOS）

- 判定依赖网络/CPU/线程/窗口信号；若 UU 大改版更换完全不同的进程名或传输特征，需按 `guard.log` 的 `tick` 记录重新校准权重（权重集中在 `macos/Sources/main.swift` 的 `GuardMonitor` 顶部常量区）
- 若启动时本机**已经**处于被控中，6 秒基线学习可能把被控端口当成基线而漏掉本次；建议登录自启（空闲时完成学习）；学习期间不触发提醒
- 全屏/边缘提醒在独占全屏游戏/全屏视频下可能被盖住（macOS 限制）：可用「屏幕角落红点」样式
- 全屏警告远程端同样可见，对方也可点掉「我知道了」（有意设计：让对方知道本机在报警）；点掉后 HUD + 角落红点仍在，同一次被控不再自动弹窗，`⌃⌥G` 或点 HUD 可重开
- `launchctl bootstrap` 在部分环境返回 error 5，构建脚本自动回退 `open -g`；登录自启依赖 LaunchAgent 文件（重启后若未自启手动开一次 App 即可）
- 安装包为临时签名（ad-hoc）、未公证：从网络下载后首次打开会被 Gatekeeper 拦截，需在「系统设置 → 隐私与安全性」点「仍要打开」，或执行 `xattr -dr com.apple.quarantine` 移除隔离属性
- 通知中心权限在 ad-hoc 签名下可能被系统拒绝，已用 `osascript` 通知兜底（无声音）
- **纯视觉静音**：无警报音/语音/音量修改（按用户要求移除；Windows 版有可选声音，macOS 版不启用）
- 未移植 Windows 的「控制他人」检测、GitHub Releases 自动更新、图形化设置主窗口（macOS 用菜单栏设置；安装包由 `package-dmg.sh` 生成 DMG）

---

## 📁 目录结构

```text
.
├── README.md                    # 本文件
├── LICENSE                      # MIT
├── docs/
│   ├── mac-overlay.jpg          # macOS 全屏提醒效果
│   ├── mac-dmg.png              # macOS DMG 安装界面
│   ├── windows-alert.png        # Windows 全屏提醒渲染效果
│   ├── windows-settings.png     # Windows 提醒设置页
│   └── windows-update.png       # Windows 常规页「软件更新」界面
├── update.json                  # 自动更新回退清单（GitHub API 不可达时使用）
├── macos/                       # macOS 原生版（Swift）
│   ├── Sources/main.swift       # 监控（基线学习）/状态机/菜单栏/全屏+边缘+角落提醒/HUD/热键/历史
│   ├── Sources/icon.swift       # 代码生成 App 图标 iconset
│   ├── Sources/dmgbg.swift      # DMG 安装窗口背景图生成（1x + @2x）
│   ├── build.sh                 # 编译并安装（--no-install 只构建）
│   ├── package-dmg.sh           # 打包 DMG（dmgbuild 排版 / --plain 纯 hdiutil）
│   └── README.md
└── windows/                     # Windows 原生版（Go + Win32 + GDI+）
    ├── *.go                     # 主程序、提醒覆盖层、设置界面、监控、自动更新、安装器、卸载器等
    ├── internal/art             # 程序化图标绘制
    ├── internal/version         # 版本常量
    ├── tools/icongen            # 多尺寸 .ico 生成器
    ├── packaging/               # manifest / versioninfo / 使用说明.txt
    ├── build.sh                 # 一键构建 → windows/dist/
    ├── README.md                # Windows 详细说明
    └── legacy-ps1/              # 早期 PowerShell 5.1 原型（历史存档）
```

---

## 📊 性能实测（macOS，M1 Pro / macOS 27.3）

| 项目 | 数值 |
|---|---|
| 常驻 CPU（12~15 秒窗口均值） | **0.07% 单核**（≈ 整机算力的 0.007%） |
| 物理内存 | **13.3 MB** |
| 子进程 | **0**（所有采样走进程内 API） |
| 网络 | 无任何主动连接 |
| 磁盘写入 | 每 2 分钟一行心跳日志 |
| 被控判定延迟 | 约 2~3 秒 |
| 提醒界面动画 | 仅在红屏显示期间有 CoreAnimation 呼吸/条纹动画，结束即销毁窗口 |

---

## 🗺 路线图 / 待办

- [x] Windows：在 GitHub Releases 发布预编译安装包 / 绿色版（v1.3.0，含 `SHA256SUMS.txt` 与回退清单 `update.json`）
- [x] Windows：GitHub Releases 自动更新（校验 SHA-256 / PE 版本、空闲时原地替换重启、代理回退）
- [x] macOS v1.4.0：对齐 Windows 核心能力（6 秒基线学习、GameViewer 进程名、三种提醒样式 + 独立时长、关闭后不复弹、⌃⌥G 热键、暂停守护、历史记录/CSV、`--test-controlled`）
- [x] macOS v1.4.1：新增 DMG 安装包（拖拽安装界面 + 背景图 + 卷图标 + 安装说明），发布 GitHub Releases
- [ ] Windows：真实被控会话用 `信号探针.exe --probe` 校准阈值；确认真实「控制他人」与 UAC 断开路径
- [ ] macOS：开机自启在全新机器上的首次验证
- [ ] 可选：统一配置文件 / 中英双语界面；macOS 版图形化设置窗口（目前为菜单栏设置）

---

## ⚠️ 免责声明

- 本项目为个人自用安全提醒工具，与网易 / UU远程 官方无关，未使用其任何私有协议或破解手段，仅读取操作系统公开可见的进程/网络元数据。
- 「立即断开远控」会强制结束 UU远程 被控端 helper 进程，可能导致当前远控会话中断，请在确认被控非本人授权时使用。
- 该工具是**提醒与威慑**，不能替代系统级安全设置；请同时在 UU远程 安全设置里合理配置「允许本设备被控」「单向远控」「远程结束锁屏」等选项。

---

## 关于 AI 编程

本项目由作者借助 AI 编程工具完成开发与发布：代码、文档与 Release 说明由 AI 生成或经 AI 修订，作者负责提出需求、实机验证与最终审核。AI 生成内容可能存在疏漏，使用前请自行评估；发现问题欢迎提交 Issue。

## 📄 License

[MIT](LICENSE) © 2026 nattreidadottir
