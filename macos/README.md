# 被控守卫 · macOS 版（UURemoteGuard for macOS v1.4.1）

给 **网易 UU远程 / GameViewer** 补一个「被控强提醒」的原生 macOS 菜单栏应用（`LSUIElement`，无 Dock 图标）。
当本机正在被外部设备远程控制时，立即按你选择的提醒样式提醒：**全屏红屏 / 屏幕边缘警示框（中间透明）/ 屏幕角落闪烁红点**，并可选屏幕角落常驻红点；
**纯视觉、完全静音、不联网、不读屏幕内容、不修改系统音量**；常驻约 **0.07% 单核 CPU / 13 MB 内存 / 零子进程**。

> v1.4.0 对齐 Windows 原生版（v1.3.0）的核心能力：现场学习空闲基线、`GameViewerServer` 新进程名兼容、三种提醒样式 + 独立时长、
> 关闭后同次被控不再自动弹窗、全局热键 `⌃⌥G`、暂停守护、历史记录（JSONL / CSV 导出）、`--test-controlled` 开发自测。
>
> **v1.4.1** 新增 DMG 安装包（`package-dmg.sh` 生成，含拖拽安装界面、背景图、卷图标与安装说明），已发布到 GitHub Releases。

---

## 一、功能清单

- **三种提醒样式**
  - `全屏提醒`：所有显示器红屏 + 径向呼吸光晕 + 滚动黄黑警示条 + 呼吸边框 + 计时 + 信号说明 + 双按钮
  - `屏幕边缘提醒`：屏幕四周黄黑警示边框 + 向内渐隐红光，**中间完全透明不遮挡画面、鼠标点击穿透**；提醒栏宽度 24–220 pt 可选（默认 56）
  - `屏幕角落提醒`：仅在屏幕角落显示闪烁小红点（鼠标穿透、不抢焦点）
- **屏幕角落常驻红点**：被控时在所选角落闪烁；全屏/边缘提醒被收起或到点自动收起后仍保留，直到被控结束（顶部同时保留 HUD 胶囊）
  - 红点大小 8–64 pt 可选；显示角落可多选（左上/右上/左下/右下，至少保留一个角）；`角落提醒`样式下自动只留红点
- **各自独立的提醒时长**：全屏提醒时长 / 边缘提醒时长可分别设置（0=直到手动关闭；5/10/15/30/60/120/300 秒），到点自动收起并保留 HUD + 角落红点
- **关闭后本次被控不再自动弹窗**：同一次被控期间只要关闭提醒（「我知道了」/ Esc / Alt+F4 / `⌃⌥G` / 到时自动收起），不再自动弹出提醒窗口；顶部胶囊与角落红点保留，可点击胶囊或按 `⌃⌥G` 手动重新打开；远控断开后下一次新被控才重新提醒
- **是否接管鼠标键盘焦点**：开启 → 激活窗口、按钮可点、Esc 收起；关闭 → 不抢焦点、鼠标穿透（只能 `⌃⌥G` 或自动收起）；角落红点始终不抢焦点
- **全局热键 `⌃⌥G`**：收起当前提醒 / 已收起时重新弹出
- **暂停守护**：临时暂停判定与提醒（托盘变灰「已暂停」），再点恢复
- **立即断开远控**：`kill -9` 被控端 helper（`UURemoteServer` / `GameViewerServer`，UU 守护进程随后自动重启它）
- **历史记录**：自动记录每次「本机被控」会话（开始/结束/时长/峰值评分/峰值 CPU/检测信号/结束方式 `remote_end` / `manual_disconnect`）到 `history.jsonl`，菜单可导出 CSV（带 BOM，Excel 直接打开）或清空
- **菜单栏**：盾牌图标（空闲）/ 闪烁红色「⚠ 被控中」/ 橙色「演示中」/ 灰色「已暂停」；点开显示实时信号（CPU / UDP 新端口 / TCP 超出 / 线程 / 评分）
- **通知**：系统横幅通知（无声音；UN 被拒时用 `osascript` 兜底）
- **纯本地**：不联网、不读屏幕内容、不读 UU 加密日志、不改系统音量/静音；磁盘写入仅每 2 分钟一行心跳 + 历史记录

---

## 二、下载安装（DMG）

从 [GitHub Releases](https://github.com/Nattreidadottir/uuremote-guard/releases/latest) 下载 **`UURemoteGuard-1.4.1-macOS.dmg`**（约 1.4 MB）：

1. 双击打开 DMG，将「被控守卫」拖入右侧 `Applications` 文件夹
2. 首次打开：本安装包为临时签名（ad-hoc，未使用 Apple 开发者证书、未公证），从网络下载后系统会拦截，任选其一放行：
   - 图形界面：**系统设置 → 隐私与安全性 → 仍要打开**
   - 终端：`xattr -dr com.apple.quarantine "/Applications/被控守卫.app"`
3. 启动后菜单栏出现盾牌图标即开始守护（无 Dock 图标），首次约 6 秒学习本机空闲基线

- 系统要求：macOS 11 Big Sur 或更高版本，Apple Silicon（arm64）
- 校验：`shasum -a 256 UURemoteGuard-1.4.1-macOS.dmg`（Release 页同时附 `.sha256` 文件）
- DMG 内附 `安装说明.txt`；窗口背景与图标位置由 `package-dmg.sh`（dmgbuild）生成

**自行打包 / 构建**

```bash
cd macos
./build.sh               # 编译并安装到 ~/Applications + 注册 LaunchAgent + 启动
./build.sh --no-install  # 只编译 build/被控守卫.app，不改动本机
./package-dmg.sh         # 生成 dist/UURemoteGuard-1.4.1-macOS.dmg（不改动本机；首次自动装 dmgbuild）
./package-dmg.sh --plain # 纯 hdiutil 打包（无背景/排版，离线可用）
```

> `package-dmg.sh` 需要 `python3`；缺少 dmgbuild 时会在 `build/.dmgvenv` 自动 `pip install dmgbuild`（失败则回退纯 hdiutil，不影响生成可用 DMG）。

---

## 三、安装位置

| 项目 | 路径 |
|---|---|
| 安装包 | `dist/UURemoteGuard-<版本>-macOS.dmg`（`./package-dmg.sh` 生成；含 App、Applications 快捷方式、安装说明） |
| 应用（脚本安装） | `~/Applications/被控守卫.app`（`./build.sh`；菜单栏盾牌图标，无 Dock 图标） |
| 登录自启动 | `~/Library/LaunchAgents/com.local.uuremoteguard.plist`（菜单「登录时自动启动」开关） |
| 运行日志 | `~/Library/Logs/UURemoteGuard/guard.log` |
| 历史记录 | `~/Library/Application Support/UURemoteGuard/history.jsonl` / 导出 `history.csv` |
| 配置 | `UserDefaults` domain `com.local.uuremoteguard`（菜单里改，或 `defaults write`） |
| 源码 | 仓库 `macos/`（`build.sh` 编译安装；`package-dmg.sh` 打包 DMG；`Sources/dmgbg.swift` 生成 DMG 背景） |

依赖：macOS 11+、Xcode Command Line Tools（`swiftc` / `iconutil` / `codesign`），无第三方依赖。链接框架：Cocoa、CoreGraphics、UserNotifications、IOKit、Carbon（热键）。

---

## 四、菜单说明

点菜单栏盾牌图标（`菜单` 每次打开动态刷新）：

| 菜单项 | 说明 |
|---|---|
| 状态 / 信号 | 守护中 / ⚠️ 本机正在被远程控制（已持续 00:00:00）/ 已暂停 / 演示中；基线学习中… 或 CPU / UDP新 / TCP超 / 线程 / 评分 |
| 测试提醒（8 秒演示，静音） | 子菜单：全屏提醒 / 屏幕边缘提醒 / 屏幕角落红点（纯视觉、不发声、不改音量） |
| 停止当前提醒（⌃⌥G） | 仅提醒/演示显示时出现 |
| 立即断开远控 | 仅被控时出现；`kill -9` helper，全屏上状态变为「已发送断开指令，正在等待远控结束…」 |
| 提醒样式 | 全屏 / 屏幕边缘 / 屏幕角落红点（单选，持久化） |
| 屏幕边缘宽度 | 24 / 40 / 56 / 80 / 120 / 160 / 220 pt（更换后立即重建当前边缘提醒） |
| 全屏提醒时长 / 边缘提醒时长 | 0（直到手动关闭）/ 5 / 10 / 15 / 30 / 60 / 120 / 300 秒（修改立即作用于当前提醒） |
| 角落红点 | 被控时常驻角落红点 开关；红点大小 8/12/16/24/32/48/64 pt；显示角落 左上/右上/左下/右下（可多选） |
| 提醒时接管鼠标键盘焦点 | 默认开；关闭=不抢焦点、点击穿透 |
| 在所有显示器上提醒 | 默认开；关闭=仅主屏 |
| 暂停守护 | 抑制新进入/解除判定与提醒，角落红点隐藏 |
| 记录每 tick 信号日志（调试） | 等价 `--trace`，每个采样 tick 写一行完整信号 |
| 登录时自动启动 / 打开运行日志 / 导出历史 CSV… / 清空历史记录 / 重新加载监控进程 | — |
| 退出被控守卫（停止守护） | 手动退出（彻底停用请先取消登录自启） |

---

## 五、检测原理（与 Windows 版 `windows/monitor.go` 对齐）

监测对象：UU远程 被控端 helper 进程（新版 `GameViewerServer` / 旧版 `UURemoteServer`；按进程名规则匹配，容忍大小写/分隔符/变体，排除 guard/probe/setup/uninstall，同时不依赖安装路径或版本号）。
空闲时它只保持信令连接；本机被控时会新增 UDP 媒体流端口、新增已建立 TCP 连接、CPU 升高、线程数增加、或被控状态窗口出现。

### 信号与权重（每秒 1 tick）

| 信号 | macOS 采集方式（全部进程内 API） | 权重 |
|---|---|---|
| UDP 新端口 | `proc_pidinfo(PROC_PIDLISTFDS)` + `proc_pidfdinfo(PROC_PIDFDSOCKETINFO)`，读 `insi_lport@268`；端口不在学习到的空闲基线集合内 | **+3** |
| 已建立 TCP 超出基线 | 同上 `tcpsi_state@344 == 4 (ESTABLISHED)` 计数 | 多 1 条 **+2** / ≥2 条 **+3** |
| CPU 占用 | `proc_pid_rusage` 时间差分 | >2% +1 / >5% +2 / >15% +3 |
| 线程数超出基线 | `proc_pidinfo(PROC_PIDTASKINFO)` 读 `pti_threadnum@84` | 多 ≥6 +1 / ≥12 +2 |
| 被控状态窗口 | `CGWindowListCopyWindowInfo`：helper 小窗口、GUI 小窗/浮层、标题含「被控」 | +1.5 |
| 休眠断言（macOS 独有辅助） | `IOPMCopyAssertionsByProcess` | +2（不会单独触发） |

- **启动后 6 秒现场学习本机空闲基线**（取最安静的 tick：最少已建立 TCP → 最少 UDP → 最少线程），记录 UDP 端口集合 / 已建立 TCP 数 / 线程数；空闲时自动缓慢收紧基线
- UDP 端口漂移（无新 TCP 且 CPU < 2% 持续 8 个 tick）自动采纳为新基线，避免偶发端口变化造成噪声
- **判定**：单次评分 ≥ 5 立即被控；或连续 2 秒 ≥ 4。**解除**：连续 4 秒 ≤ 1.5（防抖）
- 只采样被控端 helper 进程；主程序（`UURemote` / `GameViewer`）仅在窗口启发式中作为「本机被控中」浮层来源参考，你主动控制别人时 helper 空闲 → 不误报
- 若 helper 进程重启（更换 PID），CPU 差分自动重置；基线保留

**真实被控实测**（2026-12-21 23:21，旧算法）：连上后约 2~3 秒触发全屏提醒（`inet 1→3→2`、`udp 0→1`）。
新算法（v1.4.0）基线学习实测：`udp=1 ports=[7136] estab=1 threads=22`（本机空闲曾有 1 个 UDP 端口，旧版「UDP>0 即 +3」会误报，现已按端口集合排除）。

---

## 六、命令行调试 / 自测

```bash
BIN="/Users/$USER/Applications/被控守卫.app/Contents/MacOS/UURemoteGuard"

# 静默演示三种样式（8 秒，纯视觉）
"$BIN" --demo --silent                 # 全屏
"$BIN" --demo --silent --mode edge     # 屏幕边缘（也支持 --edge）
"$BIN" --demo --silent --mode corner   # 角落红点（也支持 --corner）
"$BIN" --demo --silent --hud           # 全屏演示 2.6 秒后模拟「我知道了」

# 模拟一次 20 秒的“本机被控”（不依赖真实远控会话，用于验证完整链路：全屏→HUD→角落红点→历史记录）
"$BIN" --test-controlled               # 按当前提醒样式
"$BIN" --test-controlled --hud         # 2.6 秒后自动“我知道了”，保留 HUD + 角落红点
"$BIN" --test-controlled --mode edge
"$BIN" --test-controlled --mode corner

# 配置（UserDefaults；不带 -g 的 defaults 命令请加域）
defaults write com.local.uuremoteguard alertMode -string edge     # full | edge | corner
defaults write com.local.uuremoteguard edgeWidth -int 80          # 12..220
defaults write com.local.uuremoteguard fullDurationSec -int 15    # 0..3600
defaults write com.local.uuremoteguard cornerMask -int 5          # 1 左上 | 2 右上 | 4 左下 | 8 右下
defaults write com.local.uuremoteguard takeFocus -bool false
defaults write com.local.uuremoteguard trace -bool true
```

日志：`~/Library/Logs/UURemoteGuard/guard.log`（`ENTRY/EXIT-CONTROLLED`、`baseline-learning/learned`、`alert-shown/dismissed`、`corner-dots built`、`history added`、`hotkey registered` 等）。

---

## 七、性能开销（本机实测，M1 Pro / macOS 27.3）

- 常驻进程：平均 **~0.07% 单核 CPU**、物理内存 **~13 MB**、**零子进程**（不做任何 fork/exec；全屏/边缘演示期间另有约 0.1~0.2% 单核的绘制开销，结束即停）
- 采样全部进程内 API：`proc_pidinfo` / `proc_pidfdinfo` / `proc_pid_rusage` / `IOPMCopyAssertionsByProcess` / `CGWindowListCopyWindowInfo` / `proc_listallpids`
- 角落红点闪烁使用 CoreAnimation opacity 动画（合成器驱动，不占主线程）
- 不联网、不读屏幕内容、不加载 GPU；常驻磁盘写入仅每 2 分钟一行心跳日志（+ 每次被控历史一行）
- 对比：早期版本每 2 秒拉起 `lsof` + `pmset` 子进程约 1.65% 单核，已重构为进程内调用 → 0.07%

---

## 八、已知限制

- 判定依赖网络/CPU/线程/窗口信号；若 UU 未来大改版更换完全不同的进程名或传输特征，需按 `guard.log` 的 `tick` 记录重新校准权重（权重集中在 `Sources/main.swift` 的 `GuardMonitor` 顶部常量区）
- 若启动时本机**已经**处于被控中且 UDP 端口已出现，6 秒基线学习可能把被控端口当成基线而漏掉本次；建议登录自启（空闲时即完成学习）
- 启动前 6 秒学习期内不触发提醒（正常）；学习完成后才进入判定
- 全屏/边缘提醒在独占全屏游戏/全屏视频下可能被盖住（macOS 限制）：可用「屏幕角落红点」样式，或保证「在所有显示器上提醒」+ 普通桌面/全屏应用
- 全屏警告远程端同样可见，对方也可点掉「我知道了」（有意设计：让对方知道本机在报警）；点掉后 HUD + 角落红点仍在，但**同一次被控不再自动弹窗**（按 `⌃⌥G` 或点 HUD 可重开）
- `launchctl bootstrap` 在部分环境返回 error 5，`build.sh` 会自动回退 `open -g` 拉起；登录自启依赖 LaunchAgent 文件（重启后若未自启，手动开一次 App 即可）
- 安装包为临时签名（ad-hoc）、未公证：从网络下载后首次打开会被 Gatekeeper 拦截，需在「系统设置 → 隐私与安全性」点「仍要打开」，或 `xattr -dr com.apple.quarantine` 移除隔离属性
- 通知中心权限在 ad-hoc 签名下可能被系统拒绝，已用 `osascript` 通知兜底（无声音）
- **静音**：无警报音/语音播报代码（按用户要求移除；Windows 版有可选声音，macOS 版不启用）
- 未移植：Windows 的「控制他人」检测（蓝盾/历史）、自动更新（GitHub Releases）、图形化设置主窗口（macOS 用菜单栏设置；安装包由 `package-dmg.sh` 生成 DMG）
