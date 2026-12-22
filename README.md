# 被控守卫 · UURemoteGuard

给 **网易 UU远程** 补一个“被控强提醒”的跨平台开源小工具。

UU远程 本身在被控时只有一个很容易忽略的「本机被控中」小界面，没有全屏提醒、没有提示音设置。
**被控守卫** 常驻后台，一旦检测到本机正在被别人远程控制，立刻在**所有显示器**弹出全屏红色警告（大标题 + 警示条 + 60fps 级呼吸边框 + 持续计时），托盘/菜单栏同步红色闪烁；点「我知道了」后顶部保留红色胶囊，每 60 秒若仍在被控会再次全屏提醒。

> 纯视觉、**完全静音**、纯本地、极低占用（macOS 实测常驻 **0.07% 单核 CPU / 13 MB 内存 / 零子进程 / 不联网 / 不读屏幕内容**）。

![macOS 全屏提醒效果](docs/mac-overlay.jpg)

---

## ✨ 功能特性

- 🚨 **全屏强提醒**：所有屏幕覆盖（屏蔽级窗口层级，盖过菜单栏/全屏应用），黄黑警示条滚动、红黄呼吸边框、检测信号说明、已持续计时
- 🧭 **菜单栏 / 托盘常驻**：被控时红色闪烁「被控中」；空闲是盾牌图标；点开可看实时信号、做测试、切换开关、退出
- 🛑 **一键紧急断开**：全屏界面点「立即断开远控」直接结束被控端推流进程（`UURemoteServer`，UU 守护进程会自动重启它，不影响以后使用）
- ⏱ **忽略后复提醒**：点「我知道了，继续」/ Esc 后收起全屏，顶部保留「● 本机被控中 00:00:00 · 点击查看」红色胶囊；默认每 60 秒仍在被控则再次全屏提醒
- 🔒 **纯本地、零联网、零采集**：只读取被控端 helper 进程的 OS 可见元数据（套接字数量、CPU、电源断言、窗口列表），不读屏幕内容、不解析 UU 加密日志、不发送任何数据
- 🔇 **静音设计**：没有任何警报音/语音播报/音量修改（项目早期版本曾支持，已按使用者要求移除）
- ⚡ **极低占用**：macOS 全部走进程内 API（无子进程）；Windows 版同样为进程内 Win32 API
- 🎛 **可调阈值**：评分权重、进入/退出条件、复提醒间隔全部集中在一个配置区

---

## 🖥 平台支持

| 平台 | 形态 | 技术栈 | 状态 |
|---|---|---|---|
| **macOS** 11+ | 原生菜单栏 App (`被控守卫.app`，无 Dock 图标) | Swift + AppKit + CoreGraphics + IOKit + libproc | ✅ 已构建、实机验证（含一次真实被控 2~3 秒触发） |
| **Windows** 10/11 | 免编译源码（PowerShell 5.1 + 内嵌 C# WinForms） | PowerShell + Add-Type（`iphlpapi` / `kernel32` / WinForms 自绘） | 🧪 源码完成，已通过语法与 C# 编译校验，待 Windows 实机校准 |

两套实现**检测思路一致**：盯住 UU远程 被控端负责抓屏/编码/推流的 helper 进程 **`UURemoteServer`**。
> 你主动去控制别的电脑时，忙的是主程序（macOS `UURemote` / Windows `UURemote.exe`），这个 helper 保持空闲 → 不会误报。

---

## 🔍 检测原理

### 监测对象

`UURemoteServer`（macOS：`/Applications/UURemote.app/Contents/Helpers/UURemoteServer`；Windows：`UURemoteServer.exe`）。
它常驻运行，只有**本机被控**时才真正开始抓屏、编码、推流。被控会话建立时，它的系统可见特征会立刻变化。

### 信号与权重

| 信号 | macOS 实现 | Windows 实现 | 空闲基线 | 被控时（实测/预期） | 权重 |
|---|---|---|---|---|---|
| **UDP 套接字** | `proc_pidinfo(PROC_PIDLISTFDS)` + `proc_pidfdinfo(PROC_PIDFDSOCKETINFO)` | `GetExtendedUdpTable(AF_INET/AF_INET6)` 按 OwningPid 过滤 | 0 | **0 → 1+**（WebRTC 媒体流） | **+3** |
| **TCP 连接数** | 同上，按 family 统计 inet 句柄 | `GetExtendedTcpTable(TCP_TABLE_OWNER_PID_ALL)`（排除 LISTEN） | 1 条长连接 | **1 → 2~3** | 超出基线 +2（≥2 条再 +1） |
| **电源/休眠断言** | `IOPMCopyAssertionsByProcess`（IOKit） | —（Windows 无对应） | 无 | 备用（实测未触发） | +4 |
| **CPU 占用** | `proc_pid_rusage` CPU 时间差分 | `GetProcessTimes` CPU 时间差分 | ≈0% | 0.3%~0.66%（硬件编码，较低） | >2% +1 / >5% +2 / >15% +3 |
| **被控浮层窗口** | `CGWindowListCopyWindowInfo`（排除主窗口） | —（未实现） | 仅主窗口 | 备用（实测未触发） | +1.5 |

> 主战力是 **套接字信号**（真实会话实测：`inet 1→3→2`、`udp 0→1`）；其他信号作为加分项/辅助。

### 评分与状态机（每秒 1 tick）

- **进入被控**：单 tick 总分 **≥ 5** 立即判定；或连续 2 个 tick **≥ 4**
- **解除被控**：总分 **≤ 1.5** 连续 4 秒（去抖动，避免红屏反复闪）
- 评分实时展示在面板的「检测信号：…」一行和菜单状态里

真实会话日志（macOS，2026-12-21 23:21）：

```text
23:21:32.069 tick score=2.0 cpu=0.66% inet=3 udp=0   ← TCP 先变多
23:21:32.946 tick score=2.0 cpu=0.33% inet=3 udp=0
23:21:33.977 tick score=5.0 cpu=0.01% inet=2 udp=1   ← UDP 出现，单次≥5
23:21:34.955 ENTER-CONTROLLED                         ← 判定被控
23:21:34.977 overlay shown on 1 screen(s)             ← 全屏红屏弹出（连上到弹屏约 2~3 秒）
23:21:50.951 EXIT-CONTROLLED  (16.0s)                 ← 会话结束，4 秒后解除
```

### 防误报

- 只采样被控端 helper 进程，不看主程序/主窗口（主窗口在窗口检测中被显式排除）
- 空闲基线运行时自动校准（记录见过的最小空闲 TCP 数）
- 进入需要高分或连续达标，退出需要连续低分
- 演示模式（`--demo`/`-Demo`）只弹界面，不走判定

### 隐私

- 不解析 UU 的加密日志（SLOG/xlog），不读屏幕内容，不联网上传，不写系统音量/静音设置
- 常驻磁盘写入仅每 2 分钟一行心跳日志；日志文件在你本机（`~/Library/Logs/UURemoteGuard/guard.log` 或 `%LOCALAPPDATA%\UURemoteGuard\guard.log`）

---

## 🍎 macOS 版

### 安装 / 构建

```bash
cd macos
./build.sh        # 编译 Swift → 生成图标/Info.plist → 安装到 ~/Applications/被控守卫.app → 写 LaunchAgent → 启动
```

- 应用：`~/Applications/被控守卫.app`（菜单栏盾牌图标，`LSUIElement`，无 Dock 图标）
- 登录自启：`~/Library/LaunchAgents/com.local.uuremoteguard.plist`（菜单里「登录时自动启动」可开关）
- 日志：`~/Library/Logs/UURemoteGuard/guard.log`
- 依赖：macOS 11+、Xcode Command Line Tools（`swiftc`、`iconutil`、`codesign`）。无第三方依赖。

### 菜单说明

点菜单栏盾牌图标：

| 菜单项 | 说明 |
|---|---|
| 状态 / 信号 | 守护中 / ⚠️ 本机正在被远程控制（已持续 00:00:00）；CPU / 连接 / 断言 / 窗口 / 评分 |
| 测试提醒（8 秒演示，静音） | 走完整提醒流程（不发声、不改音量） |
| 停止当前提醒 / 立即断开远控 | 仅被控或演示时出现；断开 = `kill -9 UURemoteServer`（守护进程约 3 秒内自动重启） |
| 忽略后每分钟重复提醒 | 开关，默认开 |
| 登录时自动启动 | 写/删 LaunchAgent plist |
| 打开运行日志 / 重新加载监控进程 | 调试用 |
| 退出被控守卫（停止守护） | 手动退出（彻底不要再取消登录自启） |

### 命令行调试

```bash
BIN="/Users/$USER/Applications/被控守卫.app/Contents/MacOS/UURemoteGuard"
"$BIN" --demo --silent              # 静音演示全屏界面（8 秒）
"$BIN" --demo --silent --hud       # 额外演示「我知道了」→ 顶部胶囊流程
```

### 已知限制（macOS）

- 判定依赖网络/CPU 信号；UU 改版换进程结构时需按日志重新校准
- 全屏警告远程端同样可见，对方也可点掉「我知道了」（有意设计：让对方知道本机在报警）；点掉后 HUD 仍在并每分钟复提醒
- 当前环境 `launchctl bootstrap` 偶发 error 5，构建脚本会自动回退到 `open -g` 拉起；登录自启依赖 LaunchAgent 文件（重启后若未自启手动开一次 App 即可）
- 通知中心权限在 ad-hoc 签名下可能被系统拒绝，已用 `osascript` 通知兜底（无声音）

---

## 🪟 Windows 版

源码在 `windows/`，**免编译、免安装、无需 .NET/Node**：Windows 10/11 自带的 Windows PowerShell 5.1 直接运行（内嵌 C# 在内存中 `Add-Type` 编译，不落盘 exe）。

### 快速开始

1. 把 `windows/` 整个文件夹拷到 Windows 任意目录（如 `D:\UURemoteGuard\`）
2. 双击 **`启动被控守卫.vbs`** → 托盘出现盾牌图标即启动成功
3. 右键托盘图标：`测试提醒（8 秒演示，静音）` 看效果；确认好用后勾选 `登录时自动启动`（写入 `HKCU\...\Run`，通过 `wscript` 静默拉起）
4. 退出：托盘菜单 `退出被控守卫（停止守护）`

### 实机调试 / 校准

```powershell
# 信号探针：列出 UU 相关进程 + 每秒打印 pid/cpu/udp/tcp/base/extra/score（可与正式实例并行）
powershell -NoProfile -ExecutionPolicy Bypass -STA -File .\UURemoteGuard.ps1 -Probe
# 演示 + 全量日志
powershell -NoProfile -ExecutionPolicy Bypass -STA -File .\UURemoteGuard.ps1 -Demo -Trace
```

- 阈值全部集中在 `UURemoteGuard.ps1` 顶部 `$Config`（UDP 权重、TCP 基线、CPU 档位、进入/退出分数、复提醒秒数等），改完重新双击 vbs 即可生效
- 详细说明与调试步骤见 [`windows/README.md`](windows/README.md)
- 验证状态：PS 语法解析 0 错误；内嵌 C# 以 `LangVersion 5` + `net8.0-windows` 编译 0 警告 0 错误；**尚未在 Windows 实机运行**，欢迎用 `-Probe` 实测后反馈（Issue / PR）

### Windows 版差异

- 无「休眠断言」「浮层窗口」两个辅助信号（Mac 实测也几乎不触发）
- 无系统通知横幅（纯视觉：全屏红屏 + 托盘闪烁 + 顶部胶囊）
- 全屏窗口对独占全屏 DirectX 游戏可能无效（Windows 限制），桌面/普通全屏应用无碍

---

## 📁 目录结构

```text
.
├── README.md                    # 本文件
├── LICENSE                      # MIT
├── docs/
│   └── mac-overlay.jpg          # macOS 全屏提醒效果截图
├── macos/                       # macOS 原生版（Swift）
│   ├── Sources/
│   │   ├── main.swift           # 监控/状态机/托盘/全屏警告/HUD/警报（已移除声音）
│   │   └── icon.swift           # 代码生成 App 图标 iconset
│   ├── build.sh                 # 编译 + 打包 + 安装 + LaunchAgent
│   └── README.md                # macOS 详细说明
└── windows/                     # Windows 源码版（PowerShell 5.1 + 内嵌 C#）
    ├── UURemoteGuard.ps1        # 主程序（配置区 / 监控 / 状态机 / 托盘 / 内嵌 C# 自绘窗体）
    ├── 启动被控守卫.vbs          # 双击启动（无黑框）
    ├── Probe-信号探针.cmd        # 控制台实时信号（校准用）
    ├── Demo-演示提醒.cmd         # 8 秒静音演示
    └── README.md                # Windows 详细说明与调试指南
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

> 优化前每 2 秒 `fork lsof + pmset`（约 1.65% 单核）已重构为 `proc_pidinfo` + `IOPMCopyAssertionsByProcess` 进程内调用，CPU 降为 0.07%。

---

## 🗺 路线图 / 待办

- [ ] Windows 实机用 `-Probe` 校准权重、确认 `UURemoteServer.exe` 在真机上的连接基线
- [ ] Windows 版可选打包成单文件 `被控守卫.exe`（ps2exe / .NET 8 自包含）
- [ ] Windows 版补充浮层窗口/覆盖层辅助信号
- [ ] macOS 版开机自启在全新机器上的首次验证
- [ ] 可选：统一配置文件 / 中英双语界面

---

## ⚠️ 免责声明

- 本项目为个人自用安全提醒工具，与网易 / UU远程 官方无关，未使用其任何私有协议或破解手段，仅读取操作系统公开可见的进程/网络元数据。
- 「立即断开远控」会强制结束 `UURemoteServer` 进程，可能导致当前远控会话中断，请在确认被控非本人授权时使用。
- 该工具是**提醒与威慑**，不能替代系统级安全设置；请同时在 UU远程 安全设置里合理配置「允许本设备被控」「单向远控」「远程结束锁屏」等选项。

---

## 📄 License

[MIT](LICENSE) © 2026 nattreidadottir
