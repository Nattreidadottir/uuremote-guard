# 被控守卫 · Windows 版（源码，免编译免安装）

给 Windows 上的 **网易 UU远程** 补一个“被控强提醒”：当别的设备连进来控制这台电脑时，
在**所有显示器**弹出全屏红色警告（计时 + 滚动警示条 + 呼吸边框），托盘图标红色闪烁，
点掉后顶部保留红色胶囊，每 60 秒若仍在被控会再次全屏提醒。
**纯视觉、完全静音、不联网、不读屏幕内容、不修改音量。**

> 实现语言：Windows PowerShell 5.1（Windows 10/11 自带，无需安装任何 SDK/运行时）
> 界面：WinForms 自绘（内嵌 C#，运行时在内存中 `Add-Type` 编译，不落盘 exe）
> 这是 Mac 版 `被控守卫` 的 Windows 移植版，检测思路一致：盯被控端 helper 进程 `UURemoteServer.exe`。

---

## 一、文件说明

| 文件 | 作用 |
|---|---|
| `UURemoteGuard.ps1` | **主程序源码**（监控逻辑 + 托盘菜单 + 状态机 + UI 调度；内嵌 C# 负责 Win32 采样和自绘窗口） |
| `启动被控守卫.vbs` | 双击启动（隐藏控制台，无黑框） |
| `Demo-演示提醒.cmd` | 双击播放一次 8 秒静音演示（看界面效果；若正式实例在跑，会让它播放） |
| `Probe-信号探针.cmd` | **调试/校准用**：控制台每秒打印 `cpu / udp / tcp / baseline / score`，不建托盘不弹窗，可与正式实例并行 |
| `README.md` | 本文件 |

日志：`%LOCALAPPDATA%\UURemoteGuard\guard.log`（托盘菜单「打开运行日志」可直接定位）

---

## 二、快速开始

1. 把整个文件夹拷到 Windows 电脑（任意目录，建议 `D:\UURemoteGuard\`）
2. 双击 **`启动被控守卫.vbs`** → 托盘出现盾牌图标即启动成功
3. 右键托盘图标：
   - `测试提醒（8 秒演示，静音）` → 验证全屏红屏效果
   - `登录时自动启动` → 勾上后写入 `HKCU\...\Run`（`wscript` 静默拉起 vbs），下次登录自动运行
   - `退出被控守卫（停止守护）` → 手动退出
> 第一次运行**不会**自动写开机自启，调试期间不会污染系统；确认好用后再勾「登录时自动启动」。

> 若双击没反应：在该目录打开 PowerShell 执行
> `powershell -NoProfile -ExecutionPolicy Bypass -STA -File .\UURemoteGuard.ps1 -Trace`
> 看控制台报错和 `guard.log`。

---

## 三、在 Windows 实机调试 / 校准（重要）

### 1) 先跑信号探针，确认真机信号长什么样

双击 `Probe-信号探针.cmd`，或：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -STA -File .\UURemoteGuard.ps1 -Probe
```

探针会先列出所有 UU远程 相关进程（pid / 进程名 / 路径），然后每秒打印一行：

```
[00:12:01] pid=12345  cpu=  0.00%  udp=0  tcp=1  base=1  extra=0  score=0.0   ← 空闲基线
[00:13:20] pid=12345  cpu= 12.40%  udp=2  tcp=3  base=1  extra=2  score=7.0   ← 被控中
```

**用手机/另一台电脑连一次这台 Windows**，对比连接前后的数值，确认真机上：
- 被控端 helper 是不是 `UURemoteServer.exe`（探针第一段会列出，若名字不同告诉我）
- 空闲时 `udp / tcp` 基线是多少
- 被控时 `udp` 是否 > 0、`tcp` 是否比基线多、`cpu` 大概多少

### 2) 按真机数据调参数

`UURemoteGuard.ps1` 顶部 `$Config` 集中了所有阈值（不用改逻辑）：

```powershell
WeightUdp          = 3.0   # 出现 UDP 套接字 → +3
WeightExtraConn    = 2.0   # TCP 比基线多 1 条 → +2（多 ≥2 条再 +1）
CpuHigh = 0.15 / CpuMid = 0.05 / CpuLow = 0.02   # CPU 档位 +3/+2/+1
EnterScoreImmediate = 5.0  # 单 tick 达到立刻判被控
EnterScoreSustain   = 4.0  # 连续 2 个 tick 达到判被控
ExitScore           = 1.5  # 连续 4 个 tick <= 此值解除
DefaultBaselineInet = 2    # 空闲 TCP 基线初值（运行中会自动取更小空闲值）
```

### 3) 带日志运行

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -STA -File .\UURemoteGuard.ps1 -Trace
```
每个 tick 都会写入日志（含 `score/cpu/udp/tcp/baseline`），把日志或探针截图发我即可继续迭代。
调试时可在代码里直接打断点/改完重新双击 vbs 即可（无编译步骤）。

---

## 四、检测原理（与 Mac 版对应）

监控对象：**`UURemoteServer.exe`**（UU远程 被控端负责抓屏/编码/推流的 helper 进程；空闲常驻，控制别人时忙的是主程序 `UURemote.exe`，所以不会误报）。
每 1 秒采样（全部进程内 Win32 API，不启子进程）：

| 信号 | Windows 实现 | 空闲基线 | 含义 | 权重 |
|---|---|---|---|---|
| UDP 套接字 | `iphlpapi` `GetExtendedUdpTable(AF_INET/AF_INET6)` 按 OwningPid 过滤 | 0 | WebRTC 媒体流 | +3 |
| TCP 连接数 | `GetExtendedTcpTable(TCP_TABLE_OWNER_PID_ALL)`，排除 LISTEN | 约 1 条 | 会话建立 | 超出基线 +2（≥2 条 +3） |
| CPU 占用 | `OpenProcess` + `GetProcessTimes` 两次差分 | ≈0% | 正在编码 | >2% +1 / >5% +2 / >15% +3 |

评分 ≥5 立即判被控；连续 2 秒 ≥4 也判被控；连续 4 秒 ≤1.5 解除。

**提醒行为**：全屏红屏（所有显示器、TopMost、覆盖任务栏）→「立即断开远控」= `Stop-Process -Force` 结束 `UURemoteServer.exe`（UU 守护进程会自动重启它，实测 Mac 版约 3 秒）；
「我知道了，继续」/ Esc → 隐藏全屏，顶部红色胶囊，默认 60 秒复提醒。**无任何声音/语音代码。**

---

## 五、已做的静态校验（在 macOS 上）

- `UURemoteGuard.ps1` 整体通过 PowerShell 语法解析：**0 错误**（4458 tokens）
- 内嵌 C# 代码以 `LangVersion 5`、`net8.0-windows / WinForms` 单独编译通过：**0 警告 0 错误**（确保 PowerShell 5.1 自带的老 csc 也能编译）
- ⚠️ 但**界面与检测逻辑尚未在 Windows 实机运行过**（无 Windows 环境），所以请先跑 `Probe-信号探针.cmd` 确认信号，再启动正式实例；有任何报错把控制台输出或 `guard.log` 发回即可。

## 六、已知差异 / 待实机确认

- 本源码在 macOS 上编写，**尚未在 Windows 实机运行过**；首次运行若报错请把控制台错误或 `guard.log` 发回。
- Windows 版暂未加入 Mac 版的「休眠断言」「浮层窗口」两个辅助信号（Mac 实测也几乎不触发，主战力是套接字），需要的话可按探针数据再加。
- 全屏窗口对独占全屏游戏/DirectX 全屏可能被盖住（Windows 限制），桌面/普通全屏应用无碍。
- 托盘图标是运行时绘制的，形态与 Mac 版盾牌图标略有差异；后续可用 `ps2exe`/WiX 等包装成 `被控守卫.exe`（需要时再加）。
- 系统通知横幅：Windows 版未做（避免可能的通知提示音），以全屏红屏 + 托盘闪烁 + 顶部胶囊为准。
