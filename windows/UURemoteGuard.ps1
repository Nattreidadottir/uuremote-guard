#requires -Version 5.1
<#
================================================================================
 被控守卫 · Windows 版（源码 / 免安装，Windows PowerShell 5.1 直接运行）
--------------------------------------------------------------------------------
 作用：网易 UU远程 被控端（UURemoteServer.exe）接入远程控制时，
       弹出全屏红色警告（覆盖所有显示器）+ 托盘红色闪烁 + 顶部红色胶囊提醒。
       纯视觉、静音、不联网、不读屏幕内容、不修改任何系统音量/注册表音量设置。

 文件结构（全部在本目录）：
   UURemoteGuard.ps1          主程序（本文件：监控逻辑 + 托盘 + 界面调度）
   UURemoteGuard.ps1 内嵌 C#：  GuardNet（Win32 API：套接字表 / 进程 CPU）
                               GuardOverlayForm（全屏红屏自绘窗体）
                               GuardHudForm（顶部胶囊）
                               GuardIcons（托盘图标）
   启动被控守卫.vbs            双击启动（无黑框，隐藏控制台）
   Probe-信号探针.cmd           调试用：控制台实时打印信号（方便在真机校准）
   README.md                  使用与调试说明

 调试常用命令（在 PowerShell 里执行）：
   powershell -NoProfile -ExecutionPolicy Bypass -STA -File .\UURemoteGuard.ps1 -Probe
   powershell -NoProfile -ExecutionPolicy Bypass -STA -File .\UURemoteGuard.ps1 -Demo -Trace
   powershell -NoProfile -ExecutionPolicy Bypass -STA -File .\UURemoteGuard.ps1 -Trace

 日志：%LOCALAPPDATA%\UURemoteGuard\guard.log
================================================================================
#>
param(
    [switch]$Probe,   # 只做信号探针，不建托盘/弹窗（可与正式实例同时运行）
    [switch]$Demo,    # 启动后自动播放一次 8 秒演示；若已有实例在跑，则让它播放演示
    [switch]$Trace    # 每个采样 tick 都写日志（校准信号用）
)

$ErrorActionPreference = 'Stop'

# ============================================================================
# 0. 可按真机情况微调的参数（都集中在这里）
# ============================================================================
$Config = @{
    # 被控端负责抓屏/推流的进程名（Windows 版 UU远程 实测为 UURemoteServer.exe）
    ProcessNames        = @('UURemoteServer')

    # ---- 评分权重（对应 Mac 版，Windows 第一版先用同一套，真机可按 Probe 校准）----
    WeightUdp           = 3.0   # 该进程出现 UDP 套接字（WebRTC 媒体流）→ +3
    WeightExtraConn     = 2.0   # TCP 连接数比空闲基线多 1 条 → +2
    WeightExtraConn2    = 1.0   # 多 ≥2 条时再追加 +1（额外连接共 +3）
    WeightCpuHigh       = 3.0   # CPU > CpuHigh → +3
    CpuHigh             = 0.15  # 15%（占单核）
    WeightCpuMid        = 2.0   # CPU > CpuMid → +2
    CpuMid              = 0.05
    WeightCpuLow        = 1.0   # CPU > CpuLow → +1
    CpuLow              = 0.02

    # ---- 状态机阈值 ----
    EnterScoreImmediate = 5.0   # 单个 tick 达到即立刻判被控
    EnterScoreSustain   = 4.0   # 连续 2 个 tick 达到即判被控
    ExitScore           = 1.5   # 连续 4 个 tick <= 此值才解除

    # ---- 基线 ----
    DefaultBaselineInet = 2     # 空闲 TCP 基线初始猜测（运行中会按空闲样本自动取更小值）

    # ---- 其它 ----
    ReAlertSeconds      = 60    # 忽略后若仍在被控，每隔多少秒再次弹出全屏提醒
    DemoSeconds         = 8     # 演示持续秒数
    SampleIntervalMs    = 500   # UI tick；每 2 个 tick 做一次 1 秒监控采样
}

# ============================================================================
# 1. 日志
# ============================================================================
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$LogDir    = Join-Path $env:LOCALAPPDATA 'UURemoteGuard'
if (-not (Test-Path $LogDir)) { New-Item -ItemType Directory -Path $LogDir -Force | Out-Null }
$script:LogFile = Join-Path $LogDir 'guard.log'
$script:TraceMode = [bool]$Trace
$script:ProbeMode = [bool]$Probe

# 日志超过 1MB 时轮转一次
try {
    if ((Test-Path $script:LogFile) -and ((Get-Item $script:LogFile).Length -gt 1048576)) {
        Move-Item -Path $script:LogFile -Destination ($script:LogFile + '.old') -Force
    }
} catch { }

function Write-GuardLog {
    param([string]$Message)
    $ts = Get-Date -Format 'yyyy-MM-dd HH:mm:ss.fff'
    $line = "[$ts] $Message"
    try { Add-Content -Path $script:LogFile -Value $line -Encoding UTF8 } catch { }
    if ($script:TraceMode -or $script:ProbeMode) { Write-Host $line }
}

# ============================================================================
# 2. 内嵌 C#：Win32 套接字/CPU 采样 + 自绘界面（C# 5 语法，兼容 PowerShell 5.1 的 csc）
# ============================================================================
$script:NativeCode = @'
using System;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Text;
using System.Runtime.InteropServices;
using System.Windows.Forms;

namespace UURemoteGuardWin
{
    // ------------------------------------------------------------------
    // 读取指定进程的 UDP / TCP 套接字数（IP Helper API，全程进程内，不启动子进程）
    // ------------------------------------------------------------------
    public static class NetStat
    {
        [DllImport("iphlpapi.dll", SetLastError = true)]
        private static extern uint GetExtendedUdpTable(IntPtr pUdpTable, ref int pdwSize, bool bOrder, int ulAf, int tableClass, uint reserved);
        [DllImport("iphlpapi.dll", SetLastError = true)]
        private static extern uint GetExtendedTcpTable(IntPtr pTcpTable, ref int pdwSize, bool bOrder, int ulAf, int tableClass, uint reserved);

        private const int AF_INET = 2;
        private const int AF_INET6 = 23;
        private const int UDP_TABLE_OWNER_PID = 1;
        private const int TCP_TABLE_OWNER_PID_ALL = 5;
        private const uint ERROR_INSUFFICIENT_BUFFER = 122;

        // 返回 int[2]：{ udp, tcp }
        public static int[] GetCounts(int pid)
        {
            int udp = CountUdp(pid, AF_INET) + CountUdp(pid, AF_INET6);
            int tcp = CountTcp(pid, AF_INET) + CountTcp(pid, AF_INET6);
            return new int[] { udp, tcp };
        }

        private static int CountUdp(int pid, int af)
        {
            int size = 0;
            uint ret = GetExtendedUdpTable(IntPtr.Zero, ref size, false, af, UDP_TABLE_OWNER_PID, 0);
            if (ret != ERROR_INSUFFICIENT_BUFFER || size <= 0) { return 0; }
            IntPtr buf = Marshal.AllocHGlobal(size);
            try
            {
                ret = GetExtendedUdpTable(buf, ref size, false, af, UDP_TABLE_OWNER_PID, 0);
                if (ret != 0) { return 0; }
                int num = Marshal.ReadInt32(buf, 0);
                // MIB_UDPROW_OWNER_PID: dwLocalAddr(4) dwLocalPort(4) dwOwningPid(4) = 12
                // MIB_UDP6ROW_OWNER_PID: ucLocalAddr[16] dwLocalScopeId(4) dwLocalPort(4) dwOwningPid(4) = 28
                int rowSize = (af == AF_INET) ? 12 : 28;
                int pidOffset = (af == AF_INET) ? 8 : 24;
                int count = 0;
                IntPtr p = IntPtr.Add(buf, 4);
                for (int i = 0; i < num; i++)
                {
                    if (Marshal.ReadInt32(p, pidOffset) == pid) { count++; }
                    p = IntPtr.Add(p, rowSize);
                }
                return count;
            }
            finally { Marshal.FreeHGlobal(buf); }
        }

        private static int CountTcp(int pid, int af)
        {
            int size = 0;
            uint ret = GetExtendedTcpTable(IntPtr.Zero, ref size, false, af, TCP_TABLE_OWNER_PID_ALL, 0);
            if (ret != ERROR_INSUFFICIENT_BUFFER || size <= 0) { return 0; }
            IntPtr buf = Marshal.AllocHGlobal(size);
            try
            {
                ret = GetExtendedTcpTable(buf, ref size, false, af, TCP_TABLE_OWNER_PID_ALL, 0);
                if (ret != 0) { return 0; }
                int num = Marshal.ReadInt32(buf, 0);
                // MIB_TCPROW_OWNER_PID: dwState(0) dwLocalAddr(4) dwLocalPort(8) dwRemoteAddr(12) dwRemotePort(16) dwOwningPid(20) = 24
                // MIB_TCP6ROW_OWNER_PID: ucLocalAddr[16] scope(4) port(4) ucRemoteAddr[16] scope(4) port(4) dwState(48) dwOwningPid(52) = 56
                int rowSize = (af == AF_INET) ? 24 : 56;
                int pidOffset = (af == AF_INET) ? 20 : 52;
                int stateOffset = (af == AF_INET) ? 0 : 48;
                int count = 0;
                IntPtr p = IntPtr.Add(buf, 4);
                for (int i = 0; i < num; i++)
                {
                    int state = Marshal.ReadInt32(p, stateOffset);
                    if (state != 2 && Marshal.ReadInt32(p, pidOffset) == pid) { count++; } // 2 = LISTEN，不计
                    p = IntPtr.Add(p, rowSize);
                }
                return count;
            }
            finally { Marshal.FreeHGlobal(buf); }
        }
    }

    // ------------------------------------------------------------------
    // 进程 CPU 时间（100ns 单位累计）——两次采样求差得到 CPU 占用率
    // ------------------------------------------------------------------
    public static class ProcInfo
    {
        [StructLayout(LayoutKind.Sequential)]
        private struct FILETIME { public uint Low; public uint High; }

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern IntPtr OpenProcess(uint access, bool inherit, int pid);
        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool GetProcessTimes(IntPtr h, out FILETIME creation, out FILETIME exit, out FILETIME kernel, out FILETIME user);
        [DllImport("kernel32.dll")]
        private static extern bool CloseHandle(IntPtr h);

        private static double ToSeconds(FILETIME ft)
        {
            ulong v = (((ulong)ft.High) << 32) | ((ulong)ft.Low);
            return (double)v * 1e-7;
        }

        // 返回累计 CPU 秒数（内核+用户）；进程不可访问时返回 -1
        public static double GetCpuSeconds(int pid)
        {
            IntPtr h = OpenProcess(0x1000, false, pid); // PROCESS_QUERY_LIMITED_INFORMATION
            if (h == IntPtr.Zero) { return -1.0; }
            try
            {
                FILETIME c, e, k, u;
                if (!GetProcessTimes(h, out c, out e, out k, out u)) { return -1.0; }
                return ToSeconds(k) + ToSeconds(u);
            }
            finally { CloseHandle(h); }
        }
    }

    // ------------------------------------------------------------------
    // 托盘图标：程序内绘制（无需外部 .ico 文件）
    // ------------------------------------------------------------------
    public static class GuardIcons
    {
        public static readonly Icon Idle = Make(0);
        public static readonly Icon Alert = Make(1);
        public static readonly Icon AlertDim = Make(2);

        public static GraphicsPath RoundRect(RectangleF r, float radius)
        {
            float d = radius * 2f;
            if (d > r.Width) { d = r.Width; }
            if (d > r.Height) { d = r.Height; }
            GraphicsPath p = new GraphicsPath();
            p.AddArc(r.X, r.Y, d, d, 180f, 90f);
            p.AddArc(r.Right - d, r.Y, d, d, 270f, 90f);
            p.AddArc(r.Right - d, r.Bottom - d, d, d, 0f, 90f);
            p.AddArc(r.X, r.Bottom - d, d, d, 90f, 90f);
            p.CloseFigure();
            return p;
        }

        private static Icon Make(int kind)
        {
            Bitmap bmp = new Bitmap(32, 32);
            using (Graphics g = Graphics.FromImage(bmp))
            {
                g.SmoothingMode = SmoothingMode.AntiAlias;
                g.Clear(Color.Transparent);
                Color bg;
                if (kind == 0) { bg = Color.FromArgb(30, 58, 84); }
                else if (kind == 1) { bg = Color.FromArgb(190, 24, 38); }
                else { bg = Color.FromArgb(96, 12, 20); }
                using (GraphicsPath rp = RoundRect(new RectangleF(1f, 1f, 30f, 30f), 8f))
                using (SolidBrush b = new SolidBrush(bg)) { g.FillPath(b, rp); }

                if (kind == 0)
                {
                    // 盾牌
                    PointF[] sh = new PointF[] {
                        new PointF(16f, 5f), new PointF(25f, 8.5f), new PointF(25f, 16.5f),
                        new PointF(16f, 27f), new PointF(7f, 16.5f), new PointF(7f, 8.5f)
                    };
                    using (SolidBrush b = new SolidBrush(Color.FromArgb(150, 210, 255))) { g.FillPolygon(b, sh); }
                }
                else
                {
                    PointF[] tri = new PointF[] { new PointF(16f, 5f), new PointF(28.5f, 26.5f), new PointF(3.5f, 26.5f) };
                    using (SolidBrush b = new SolidBrush(Color.FromArgb(255, 214, 10))) { g.FillPolygon(b, tri); }
                    using (SolidBrush b = new SolidBrush(Color.FromArgb(20, 4, 4)))
                    {
                        g.FillRectangle(b, 14.4f, 11.5f, 3.2f, 8.3f);
                        g.FillEllipse(b, 14.2f, 21.2f, 3.6f, 3.6f);
                    }
                }
            }
            IntPtr h = bmp.GetHicon();
            return Icon.FromHandle(h);
        }
    }

    // ------------------------------------------------------------------
    // 全屏红色警告窗体（Borderless + TopMost，整窗自绘）
    // ------------------------------------------------------------------
    public class GuardOverlayForm : Form
    {
        public bool Primary;
        public string Elapsed = "00:00:00";
        public string Evidence = "分析中…";
        public event EventHandler DisconnectClicked;
        public event EventHandler DismissClicked;

        private Timer animTimer;
        private double phase = 0;
        private int hover = 0;
        private bool allowClose = false;
        private bool buttonsActive = false;
        private RectangleF rectDisconnect = RectangleF.Empty;
        private RectangleF rectDismiss = RectangleF.Empty;
        private Font fTitle, fSub, fTimer, fEvidence, fFooter, fBtnBig, fBtnSmall;

        public GuardOverlayForm(Screen screen, bool primary)
        {
            Primary = primary;
            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            TopMost = true;
            StartPosition = FormStartPosition.Manual;
            Bounds = screen.Bounds;
            BackColor = Color.Black;
            KeyPreview = true;
            DoubleBuffered = true;
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint | ControlStyles.OptimizedDoubleBuffer | ControlStyles.ResizeRedraw, true);

            fTitle = new Font("Microsoft YaHei UI", primary ? 52f : 36f, FontStyle.Bold, GraphicsUnit.Point);
            fSub = new Font("Microsoft YaHei UI", primary ? 17f : 13f, FontStyle.Regular, GraphicsUnit.Point);
            fTimer = new Font("Consolas", primary ? 26f : 19f, FontStyle.Bold, GraphicsUnit.Point);
            fEvidence = new Font("Microsoft YaHei UI", 10.5f, FontStyle.Regular, GraphicsUnit.Point);
            fFooter = new Font("Microsoft YaHei UI", 10f, FontStyle.Regular, GraphicsUnit.Point);
            fBtnBig = new Font("Microsoft YaHei UI", 19f, FontStyle.Bold, GraphicsUnit.Point);
            fBtnSmall = new Font("Microsoft YaHei UI", 15f, FontStyle.Regular, GraphicsUnit.Point);

            animTimer = new Timer();
            animTimer.Interval = 60;
            animTimer.Tick += delegate { phase += 0.09; Invalidate(); };
            animTimer.Start();
        }

        protected override void OnShown(EventArgs e)
        {
            base.OnShown(e);
            TopMost = true;
            Activate();
            BringToFront();
        }

        protected override void OnFormClosing(FormClosingEventArgs e)
        {
            if (!allowClose && e.CloseReason == CloseReason.UserClosing)
            {
                // Alt+F4 视作“我知道了”，而不是退出
                e.Cancel = true;
                if (DismissClicked != null) { DismissClicked(this, EventArgs.Empty); }
                return;
            }
            base.OnFormClosing(e);
        }

        protected override void OnFormClosed(FormClosedEventArgs e)
        {
            try { animTimer.Stop(); animTimer.Dispose(); } catch { }
            base.OnFormClosed(e);
        }

        public void ForceClose()
        {
            allowClose = true;
            Close();
        }

        protected override void OnKeyDown(KeyEventArgs e)
        {
            if (e.KeyCode == Keys.Escape && DismissClicked != null)
            {
                DismissClicked(this, EventArgs.Empty);
            }
            base.OnKeyDown(e);
        }

        private static bool Hit(RectangleF r, MouseEventArgs e)
        {
            return r.Contains(new PointF((float)e.X, (float)e.Y));
        }

        protected override void OnMouseMove(MouseEventArgs e)
        {
            int nh = 0;
            if (buttonsActive)
            {
                if (Hit(rectDisconnect, e)) { nh = 1; }
                else if (Hit(rectDismiss, e)) { nh = 2; }
            }
            if (nh != hover)
            {
                hover = nh;
                Cursor = (nh != 0) ? Cursors.Hand : Cursors.Default;
                Invalidate();
            }
            base.OnMouseMove(e);
        }

        protected override void OnMouseClick(MouseEventArgs e)
        {
            if (e.Button == MouseButtons.Left && buttonsActive)
            {
                if (Hit(rectDisconnect, e))
                {
                    if (DisconnectClicked != null) { DisconnectClicked(this, EventArgs.Empty); }
                    return;
                }
                if (Hit(rectDismiss, e))
                {
                    if (DismissClicked != null) { DismissClicked(this, EventArgs.Empty); }
                    return;
                }
            }
            base.OnMouseClick(e);
        }

        private void FillRound(Graphics g, RectangleF r, float rad, Color c)
        {
            using (GraphicsPath p = GuardIcons.RoundRect(r, rad))
            using (SolidBrush b = new SolidBrush(c))
            {
                g.FillPath(b, p);
            }
        }

        private void DrawStripes(Graphics g, float y, float h, float w, double ph)
        {
            float stripe = h;
            float period = stripe * 2f;
            float offset = (float)(((ph % period) + period) % period);
            using (SolidBrush yellow = new SolidBrush(Color.FromArgb(255, 214, 10)))
            {
                g.FillRectangle(yellow, 0f, y, w, h);
            }
            using (SolidBrush dark = new SolidBrush(Color.FromArgb(20, 20, 20)))
            {
                for (float x = -h - period + offset; x < w + period; x += period)
                {
                    PointF[] poly = new PointF[] {
                        new PointF(x, y), new PointF(x + stripe, y),
                        new PointF(x + stripe + h, y + h), new PointF(x + h, y + h)
                    };
                    g.FillPolygon(dark, poly);
                }
            }
        }

        private void DrawWarningTriangle(Graphics g, float cx, float topY, float H)
        {
            float side = H * 1.08f;
            PointF[] pts = new PointF[] {
                new PointF(cx, topY + H * 0.06f),
                new PointF(cx + side / 2f, topY + H),
                new PointF(cx - side / 2f, topY + H)
            };
            using (SolidBrush yb = new SolidBrush(Color.FromArgb(255, 214, 10)))
            using (Pen yp = new Pen(Color.FromArgb(255, 214, 10), side * 0.13f))
            {
                yp.LineJoin = LineJoin.Round;
                g.FillPolygon(yb, pts);
                g.DrawPolygon(yp, pts);
            }
            float barW = side * 0.115f;
            float barTop = topY + H * 0.36f;
            float barH = H * 0.32f;
            using (SolidBrush dk = new SolidBrush(Color.FromArgb(20, 4, 4)))
            {
                using (GraphicsPath rp = GuardIcons.RoundRect(new RectangleF(cx - barW / 2f, barTop, barW, barH), barW / 2f))
                {
                    g.FillPath(dk, rp);
                }
                float dotD = barW * 1.15f;
                g.FillEllipse(dk, cx - dotD / 2f, barTop + barH + H * 0.055f, dotD, dotD);
            }
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.TextRenderingHint = TextRenderingHint.ClearTypeGridFit;

            int w = ClientSize.Width;
            int h = ClientSize.Height;
            if (w <= 0 || h <= 0) { return; }
            float cx = w / 2f;

            // ---- 背景红黑渐变 ----
            using (LinearGradientBrush bg = new LinearGradientBrush(new Rectangle(0, 0, w, h), Color.FromArgb(18, 1, 3), Color.FromArgb(22, 2, 6), 35f))
            {
                ColorBlend cb = new ColorBlend(3);
                cb.Colors = new Color[] { Color.FromArgb(18, 1, 3), Color.FromArgb(61, 5, 13), Color.FromArgb(22, 2, 6) };
                cb.Positions = new float[] { 0f, 0.55f, 1f };
                bg.InterpolationColors = cb;
                g.FillRectangle(bg, 0, 0, w, h);
            }

            // ---- 红色呼吸光晕 ----
            using (GraphicsPath gp = new GraphicsPath())
            {
                gp.AddEllipse(-w * 0.25f, -h * 0.35f, w * 1.5f, h * 1.7f);
                Color[] surround = new Color[gp.PointCount];
                for (int i = 0; i < surround.Length; i++) { surround[i] = Color.FromArgb(0, 212, 19, 47); }
                using (PathGradientBrush pg = new PathGradientBrush(gp))
                {
                    int a = (int)(45 + 50 * (0.5 + 0.5 * Math.Sin(phase)));
                    pg.CenterColor = Color.FromArgb(a, 212, 19, 47);
                    pg.SurroundColors = surround;
                    g.FillPath(pg, gp);
                }
            }

            // ---- 尺寸度量（跟随字体/DPI，自适应任意分辨率）----
            float hTitle = fTitle.GetHeight(g);
            float hSub = fSub.GetHeight(g);
            float hTimer = fTimer.GetHeight(g);
            float hEv = fEvidence.GetHeight(g);
            float hFoot = fFooter.GetHeight(g);
            float iconH = hTitle * (Primary ? 1.22f : 1.08f);
            float gap1 = hTitle * 0.10f;
            float gap2 = hTitle * 0.20f;
            float gap3 = hSub * 0.80f;
            float gap4 = hEv * 1.05f;
            float gap5 = hEv * 1.9f;
            float gap6 = hFoot * 1.6f;
            float btnW = Math.Max(300f, Math.Min(w * 0.45f, hTitle * 4.6f));
            float btnH1 = Primary ? fBtnBig.GetHeight(g) * 2.35f : 0f;
            float btnH2 = Primary ? fBtnSmall.GetHeight(g) * 2.55f : 0f;
            float betweenBtn = Primary ? btnH2 * 0.28f : 0f;
            float total = iconH + gap1 + hTitle + gap2 + hSub + gap3 + hTimer + gap4 + hEv;
            if (Primary) { total += gap5 + btnH1 + betweenBtn + btnH2; }
            total += gap6 + hFoot;
            float y = (h - total) / 2f - h * 0.015f;

            // ---- 上下黄黑警示条 ----
            float stripeH = Math.Max(16f, Math.Min(44f, hTitle * 0.30f));
            DrawStripes(g, 0f, stripeH, w, phase * 24.0);
            DrawStripes(g, h - stripeH, stripeH, w, -phase * 24.0);

            // ---- 呼吸边框（红 <-> 黄）----
            float pulse = 0.5f + 0.5f * (float)Math.Sin(phase * 1.1);
            int borderG = (int)(46 + 168 * pulse);
            int borderB = (int)(62 - 52 * pulse);
            Color bc = Color.FromArgb(255, borderG, borderB);
            using (Pen bp = new Pen(bc, Math.Max(4f, hTitle * 0.075f)))
            {
                bp.Alignment = PenAlignment.Inset;
                g.DrawRectangle(bp, 0f, 0f, w - 1f, h - 1f);
            }

            StringFormat sf = new StringFormat();
            sf.Alignment = StringAlignment.Center;
            sf.LineAlignment = StringAlignment.Center;

            // ---- 警告三角 ----
            DrawWarningTriangle(g, cx, y, iconH);
            y += iconH + gap1;

            // ---- 标题 ----
            using (SolidBrush shadow = new SolidBrush(Color.FromArgb(150, 0, 0, 0)))
            using (SolidBrush white = new SolidBrush(Color.White))
            {
                float sh = Math.Max(2f, hTitle * 0.045f);
                g.DrawString("本机正在被远程控制", fTitle, shadow, new RectangleF(0f, y + sh, w, hTitle), sf);
                g.DrawString("本机正在被远程控制", fTitle, white, new RectangleF(0f, y, w, hTitle), sf);
            }
            y += hTitle + gap2;

            // ---- 副标题 ----
            using (SolidBrush sub = new SolidBrush(Color.FromArgb(255, 233, 168)))
            {
                g.DrawString("检测到 UU远程 正在由外部设备操控这台电脑", fSub, sub, new RectangleF(0f, y, w, hSub), sf);
            }
            y += hSub + gap3;

            // ---- 已持续计时 ----
            using (SolidBrush tb = new SolidBrush(Color.FromArgb(255, 214, 10)))
            {
                g.DrawString("已持续 " + Elapsed, fTimer, tb, new RectangleF(0f, y, w, hTimer), sf);
            }
            y += hTimer + gap4;

            // ---- 检测信号说明 ----
            using (SolidBrush ev = new SolidBrush(Color.FromArgb(150, 255, 255, 255)))
            {
                g.DrawString("检测信号：" + Evidence, fEvidence, ev, new RectangleF(0f, y, w, hEv), sf);
            }
            y += hEv;

            // ---- 按钮（仅主屏）----
            buttonsActive = false;
            if (Primary)
            {
                y += gap5;
                rectDisconnect = new RectangleF(cx - btnW / 2f, y, btnW, btnH1);
                Color cDisc = (hover == 1) ? Color.FromArgb(236, 58, 70) : Color.FromArgb(213, 31, 43);
                FillRound(g, rectDisconnect, btnH1 * 0.24f, cDisc);
                using (SolidBrush b = new SolidBrush(Color.White))
                {
                    g.DrawString("立即断开远控", fBtnBig, b, rectDisconnect, sf);
                }
                y += btnH1 + betweenBtn;

                rectDismiss = new RectangleF(cx - btnW / 2f, y, btnW, btnH2);
                Color cDis = (hover == 2) ? Color.FromArgb(70, 255, 255, 255) : Color.FromArgb(36, 255, 255, 255);
                FillRound(g, rectDismiss, btnH2 * 0.26f, cDis);
                using (Pen p = new Pen(Color.FromArgb(130, 255, 255, 255), Math.Max(1.5f, btnH2 * 0.03f)))
                using (GraphicsPath rp = GuardIcons.RoundRect(rectDismiss, btnH2 * 0.26f))
                {
                    g.DrawPath(p, rp);
                }
                using (SolidBrush b = new SolidBrush(Color.White))
                {
                    g.DrawString("我知道了，继续", fBtnSmall, b, rectDismiss, sf);
                }
                buttonsActive = true;
                y += btnH2;
            }
            else
            {
                rectDisconnect = RectangleF.Empty;
                rectDismiss = RectangleF.Empty;
            }

            // ---- 底部说明 ----
            y += gap6;
            string footer = Primary
                ? "纯视觉静音提醒 · 关闭后若仍被控将每 60 秒再次提醒 · 提醒覆盖所有屏幕"
                : "请查看主屏幕上的提醒";
            using (SolidBrush ft = new SolidBrush(Color.FromArgb(128, 255, 255, 255)))
            {
                g.DrawString(footer, fFooter, ft, new RectangleF(0f, y, w, hFoot), sf);
            }
            sf.Dispose();
        }
    }

    // ------------------------------------------------------------------
    // 顶部红色胶囊（点“我知道了”后保留；点击可重新打开全屏提醒）
    // ------------------------------------------------------------------
    public class GuardHudForm : Form
    {
        public string Info = "本机被控中 00:00:00 · 点击查看";
        public event EventHandler Clicked;

        private Timer blinkTimer;
        private bool blinkOn = true;
        private Font fHud;

        public GuardHudForm(Screen screen)
        {
            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            TopMost = true;
            StartPosition = FormStartPosition.Manual;
            BackColor = Color.FromArgb(24, 24, 28);
            DoubleBuffered = true;
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint | ControlStyles.OptimizedDoubleBuffer, true);

            fHud = new Font("Microsoft YaHei UI", 12f, FontStyle.Bold, GraphicsUnit.Point);
            Width = 440;
            Height = 46;
            ApplyRegion();
            PlaceOnPrimaryScreen();

            blinkTimer = new Timer();
            blinkTimer.Interval = 500;
            blinkTimer.Tick += delegate { blinkOn = !blinkOn; Invalidate(); };
            blinkTimer.Start();
        }

        private void ApplyRegion()
        {
            using (GraphicsPath rp = GuardIcons.RoundRect(new RectangleF(0f, 0f, Width, Height), Height / 2f))
            {
                Region = new Region(rp);
            }
        }

        private void PlaceOnPrimaryScreen()
        {
            Rectangle b = Screen.PrimaryScreen.Bounds;
            Location = new Point(b.Left + (b.Width - Width) / 2, b.Top + 12);
        }

        public void UpdateInfo(string s)
        {
            if (s == Info) { return; }
            Info = s;
            Size measured = TextRenderer.MeasureText(Info, fHud);
            int newW = Math.Max(320, measured.Width + 76);
            if (newW != Width)
            {
                Width = newW;
                ApplyRegion();
                PlaceOnPrimaryScreen();
            }
            Invalidate();
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.TextRenderingHint = TextRenderingHint.ClearTypeGridFit;
            g.Clear(Color.FromArgb(24, 24, 28));

            RectangleF r = new RectangleF(1f, 1f, Width - 2f, Height - 2f);
            int alpha = blinkOn ? 255 : 70;
            using (SolidBrush dot = new SolidBrush(Color.FromArgb(alpha, 255, 59, 48)))
            {
                g.FillEllipse(dot, new RectangleF(20f, Height / 2f - 6f, 12f, 12f));
            }
            StringFormat sf = new StringFormat();
            sf.Alignment = StringAlignment.Center;
            sf.LineAlignment = StringAlignment.Center;
            using (SolidBrush tb = new SolidBrush(Color.White))
            {
                g.DrawString(Info, fHud, tb, new RectangleF(36f, 0f, Width - 52f, Height), sf);
            }
            sf.Dispose();
            using (Pen p = new Pen(Color.FromArgb(230, 255, 59, 48), 2f))
            using (GraphicsPath rp = GuardIcons.RoundRect(r, (Height - 2f) / 2f))
            {
                g.DrawPath(p, rp);
            }
        }

        protected override void OnFormClosed(FormClosedEventArgs e)
        {
            try { blinkTimer.Stop(); blinkTimer.Dispose(); } catch { }
            base.OnFormClosed(e);
        }

        protected override void OnMouseClick(MouseEventArgs e)
        {
            if (e.Button == MouseButtons.Left && Clicked != null)
            {
                Clicked(this, EventArgs.Empty);
            }
            base.OnMouseClick(e);
        }

        public void ForceClose()
        {
            Close();
        }
    }
}
'@

# ============================================================================
# 3. 加载程序集 + 编译内嵌 C#（只在内存中编译，不落盘 exe）
# ============================================================================
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
try {
    Add-Type -TypeDefinition $script:NativeCode -ReferencedAssemblies @('System.Windows.Forms', 'System.Drawing') -Language CSharp -ErrorAction Stop
} catch {
    Write-Host ('[被控守卫] 内嵌 C# 编译失败: ' + $_.Exception.Message)
    if ($_.Exception.InnerException -ne $null) { Write-Host $_.Exception.InnerException.Message }
    exit 1
}

# ============================================================================
# 4. 单实例 & 演示信号（-Demo 对其他实例发信号）
# ============================================================================
$script:PendingDemo = $false
$script:Mutex = $null
$script:DemoEvent = $null

if (-not $Probe) {
    $createdNew = $false
    $script:Mutex = [System.Threading.Mutex]::new($true, 'Local\UURemoteGuardWin', [ref]$createdNew)
    $script:DemoEvent = [System.Threading.EventWaitHandle]::new($false, [System.Threading.EventResetMode]::AutoReset, 'Local\UURemoteGuardWin_Demo')
    if (-not $createdNew) {
        if ($Demo) {
            try {
                $ev = [System.Threading.EventWaitHandle]::OpenExisting('Local\UURemoteGuardWin_Demo')
                [void]$ev.Set()
                $ev.Dispose()
            } catch { }
        }
        exit 0
    }
    if ($Demo) { $script:PendingDemo = $true }
}

# ============================================================================
# 5. 共用：进程发现、CPU/套接字采样、评分
# ============================================================================
function Get-UuRelatedProcesses {
    # 列出所有 UU远程 相关进程（探针里展示，便于确认真机上的进程名/路径）
    $list = @()
    try {
        $procs = Get-Process -ErrorAction SilentlyContinue | Where-Object {
            try {
                ($_.ProcessName -match 'UURemote|uu_remote|UU远程') -or ($_.Path -and ($_.Path -match 'UURemote|UU远程'))
            } catch { $false }
        }
        foreach ($p in $procs) {
            $path = '?'
            try { if ($p.Path) { $path = $p.Path } } catch { }
            $list += [pscustomobject]@{ Id = $p.Id; Name = $p.ProcessName; Path = $path }
        }
    } catch { }
    return $list
}

function Get-ServerPid {
    # 首选：按 Windows 版 UU远程 被控端 helper 进程名 UURemoteServer 精确查找
    foreach ($n in $Config.ProcessNames) {
        try {
            $p = Get-Process -Name $n -ErrorAction SilentlyContinue | Select-Object -First 1
            if ($p -ne $null) { return [int]$p.Id }
        } catch { }
    }
    # 兜底：按安装路径 + 进程名模糊匹配（以防 UU 某版本改了进程名）
    try {
        $cand = Get-Process -ErrorAction SilentlyContinue | Where-Object {
            try {
                ($_.Path -and ($_.Path -match 'UURemote|UU远程') -and ($_.ProcessName -match 'Server|Stream'))
            } catch { $false }
        } | Select-Object -First 1
        if ($cand -ne $null) { return [int]$cand.Id }
    } catch { }
    return 0
}

function Get-GuardRating {
    param(
        [double]$Cpu,
        [int]$Udp,
        [int]$Tcp,
        [int]$Baseline
    )
    $extra = 0
    if ($Tcp -gt $Baseline) { $extra = $Tcp - $Baseline }
    $score = 0.0
    if ($Udp -gt 0) { $score += $Config.WeightUdp }
    if ($extra -ge 2) { $score += ($Config.WeightExtraConn + $Config.WeightExtraConn2) }
    elseif ($extra -eq 1) { $score += $Config.WeightExtraConn }
    if ($Cpu -gt $Config.CpuHigh) { $score += $Config.WeightCpuHigh }
    elseif ($Cpu -gt $Config.CpuMid) { $score += $Config.WeightCpuMid }
    elseif ($Cpu -gt $Config.CpuLow) { $score += $Config.WeightCpuLow }
    return [pscustomobject]@{ Score = $score; Extra = $extra }
}

# ============================================================================
# 6. 探针模式（-Probe）：控制台实时打印信号，不建托盘/窗体，可与正式实例并行
# ============================================================================
if ($Probe) {
    Write-Host ''
    Write-Host '================ 被控守卫 · 信号探针 (Ctrl+C 退出) ================'
    Write-Host '当前 UU远程 相关进程：'
    $related = @(Get-UuRelatedProcesses)
    if ($related.Count -eq 0) {
        Write-Host '  (没找到 UU远程 相关进程 —— 请确认 UU远程 正在运行)'
    } else {
        foreach ($r in $related) {
            Write-Host ('  pid={0,-7} name={1,-22} path={2}' -f $r.Id, $r.Name, $r.Path)
        }
    }
    Write-Host '提示：正常空闲时 udp 应为 0；被控时通常会出现 udp>0 和/或 tcp 比基线多。'
    Write-Host '--------------------------------------------------------------------'

    $probeBaseline = $Config.DefaultBaselineInet
    $probePid = 0
    $probeLastCpu = 0.0
    $probeLastWall = 0L
    $probeTick = 0
    while ($true) {
        $probeTick++
        if (($probeTick % 5) -eq 1 -or $probePid -le 0) { $probePid = Get-ServerPid }
        if ($probePid -gt 0) {
            try { $null = Get-Process -Id $probePid -ErrorAction Stop }
            catch { $probePid = Get-ServerPid; $probeLastWall = 0L; $probeLastCpu = 0.0 }
        }
        $cpu = 0.0
        $udp = 0
        $tcp = 0
        $nowTicks = [DateTime]::UtcNow.Ticks
        if ($probePid -gt 0) {
            $ct = [UURemoteGuardWin.ProcInfo]::GetCpuSeconds($probePid)
            if ($ct -ge 0) {
                if ($probeLastWall -gt 0) {
                    $dt = ($nowTicks - $probeLastWall) / 10000000.0
                    if ($dt -gt 0.05) { $cpu = [Math]::Max(0.0, ($ct - $probeLastCpu) / $dt) }
                }
                $probeLastCpu = $ct
                $probeLastWall = $nowTicks
            }
            $c = [UURemoteGuardWin.NetStat]::GetCounts($probePid)
            $udp = $c[0]
            $tcp = $c[1]
            if ($udp -eq 0 -and $cpu -lt 0.05) {
                if ($tcp -lt $probeBaseline) { $probeBaseline = $tcp }
            }
        } else {
            $probeLastWall = 0L
            $probeLastCpu = 0.0
        }
        $rate = Get-GuardRating -Cpu $cpu -Udp $udp -Tcp $tcp -Baseline $probeBaseline
        $ts = Get-Date -Format 'HH:mm:ss'
        if ($probePid -le 0) {
            Write-Host ('[{0}] 未找到 UURemoteServer 进程（UU远程 是否在运行？）' -f $ts)
        } else {
            Write-Host ('[{0}] pid={1,-7} cpu={2,6:F2}%  udp={3}  tcp={4}  base={5}  extra={6}  score={7:F1}' -f $ts, $probePid, ($cpu * 100), $udp, $tcp, $probeBaseline, $rate.Extra, $rate.Score)
        }
        Start-Sleep -Milliseconds 1000
    }
}

# ============================================================================
# 7. 正式模式：状态变量
# ============================================================================
$script:Controlled     = $false
$script:DemoMode       = $false
$script:SessionStart   = $null
$script:DemoEnd        = $null
$script:SnoozeUntil    = $null
$script:AwaitingExit   = $false
$script:DisconnectAt   = $null
$script:Overlays       = New-Object System.Collections.ArrayList
$script:OverlayVisible = $false
$script:Hud            = $null
$script:Notify         = $null
$script:Menu           = $null
$script:Timer          = $null
$script:TrayBlink      = $false
$script:Tick           = 0
$script:ServerPid      = 0
$script:LastServerPid  = 0
$script:LastCpuSeconds = 0.0
$script:LastCpuWall    = 0L
$script:BaselineInet   = $Config.DefaultBaselineInet
$script:HighStreak     = 0
$script:LowStreak      = 0
$script:LastCpu        = 0.0
$script:LastUdp        = 0
$script:LastTcp        = 0
$script:LastScore      = 0.0

$script:RegRun = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$script:RegApp = 'HKCU:\Software\UURemoteGuard'
if (-not (Test-Path $script:RegApp)) { New-Item -Path $script:RegApp -Force | Out-Null }
$script:ReAlert = $true
try {
    $v = Get-ItemProperty -Path $script:RegApp -Name 'ReAlert' -ErrorAction SilentlyContinue
    if ($v -ne $null -and $v.ReAlert -ne $null) { $script:ReAlert = ([int]$v.ReAlert -ne 0) }
} catch { }

# ---------------------------------------------------------------- 自动启动 ----
function Test-AutoStart {
    try {
        $v = Get-ItemProperty -Path $script:RegRun -Name 'UURemoteGuard' -ErrorAction SilentlyContinue
        return ($v -ne $null -and $v.UURemoteGuard -ne $null)
    } catch { return $false }
}

function Enable-AutoStart {
    $vbs = Join-Path $ScriptDir '启动被控守卫.vbs'
    if (Test-Path $vbs) {
        $cmd = 'wscript.exe //B //Nologo "' + $vbs + '"'
    } else {
        $cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -STA -WindowStyle Hidden -File "' + (Join-Path $ScriptDir 'UURemoteGuard.ps1') + '"'
    }
    if (-not (Test-Path $script:RegRun)) { New-Item -Path $script:RegRun -Force | Out-Null }
    Set-ItemProperty -Path $script:RegRun -Name 'UURemoteGuard' -Value $cmd
    Write-GuardLog ('autostart enabled: ' + $cmd)
}

function Disable-AutoStart {
    try { Remove-ItemProperty -Path $script:RegRun -Name 'UURemoteGuard' -ErrorAction SilentlyContinue } catch { }
    Write-GuardLog 'autostart disabled'
}

# ---------------------------------------------------------------- 小工具 ----
function Get-ElapsedText {
    if ($script:SessionStart -eq $null) { return '00:00:00' }
    $e = [int][Math]::Max(0, ((Get-Date) - $script:SessionStart).TotalSeconds)
    return ('{0:D2}:{1:D2}:{2:D2}' -f [int]($e / 3600), [int](($e % 3600) / 60), [int]($e % 60))
}

function Get-EvidenceText {
    if ($script:DemoMode) { return '演示模式 · 真实被控时这里会显示检测到的信号' }
    $items = @()
    if ($script:LastUdp -gt 0) { $items += ('UDP 媒体流 ×' + $script:LastUdp) }
    if ($script:LastTcp -gt $script:BaselineInet) { $items += ('额外网络连接 +' + ($script:LastTcp - $script:BaselineInet)) }
    if ($script:LastCpu -gt 0.02) { $items += ('CPU ' + ('{0:F0}%' -f ($script:LastCpu * 100))) }
    if ($items.Count -eq 0) { return ('综合信号评分 ' + ('{0:F1}' -f $script:LastScore)) }
    return ($items -join ' · ')
}

function Get-HudText {
    if ($script:DemoMode) { $prefix = '演示中' }
    elseif ($script:AwaitingExit) { $prefix = '正在断开远控…' }
    else { $prefix = '本机被控中' }
    return ($prefix + ' ' + (Get-ElapsedText) + ' · 点击查看')
}

# ---------------------------------------------------------------- 全屏提醒 ----
function Hide-Overlay {
    foreach ($f in $script:Overlays) {
        try { $f.ForceClose(); $f.Dispose() } catch { }
    }
    $script:Overlays.Clear()
    $script:OverlayVisible = $false
}

function Show-Overlay {
    Hide-Overlay
    $screens = [System.Windows.Forms.Screen]::AllScreens
    $isFirst = $true
    foreach ($scr in $screens) {
        $f = [UURemoteGuardWin.GuardOverlayForm]::new($scr, [bool]$isFirst)
        $f.Elapsed = Get-ElapsedText
        $f.Evidence = Get-EvidenceText
        $f.add_DisconnectClicked({ param($sender, $e) Invoke-GuardAction 'disconnect' })
        $f.add_DismissClicked({ param($sender, $e) Invoke-GuardAction 'dismiss' })
        [void]$script:Overlays.Add($f)
        $f.Show()
        if ($isFirst) {
            $f.Activate()
            $f.Focus()
        }
        $isFirst = $false
    }
    Hide-Hud
    $script:OverlayVisible = $true
    Write-GuardLog ('overlay shown on ' + $script:Overlays.Count + ' screen(s)')
}

# ---------------------------------------------------------------- 顶部胶囊 ----
function Hide-Hud {
    if ($script:Hud -ne $null) {
        try { $script:Hud.ForceClose(); $script:Hud.Dispose() } catch { }
        $script:Hud = $null
    }
}

function Show-Hud {
    if ($script:Hud -ne $null) { $script:Hud.TopMost = $true; return }
    $scr = [System.Windows.Forms.Screen]::PrimaryScreen
    $h = [UURemoteGuardWin.GuardHudForm]::new($scr)
    $h.Info = Get-HudText
    $h.add_Clicked({ param($sender, $e) Invoke-GuardAction 'reopen' })
    $script:Hud = $h
    $h.Show()
}

# ---------------------------------------------------------------- 托盘 ----
function Update-Tray {
    if ($script:Notify -eq $null) { return }
    $active = ($script:Controlled -or $script:DemoMode)
    if ($active) {
        $script:TrayBlink = -not $script:TrayBlink
        if ($script:TrayBlink) { $script:Notify.Icon = [UURemoteGuardWin.GuardIcons]::Alert }
        else { $script:Notify.Icon = [UURemoteGuardWin.GuardIcons]::AlertDim }
        if ($script:DemoMode) { $stateText = '演示中' } else { $stateText = '本机被控中' }
        $script:Notify.Text = '被控守卫：' + $stateText + ' ' + (Get-ElapsedText)
    } else {
        $script:Notify.Icon = [UURemoteGuardWin.GuardIcons]::Idle
        $script:Notify.Text = '被控守卫：守护中（未被控制）'
    }
}

function Add-MenuLabel {
    param($Menu, [string]$Text)
    $it = New-Object System.Windows.Forms.ToolStripMenuItem($Text)
    $it.Enabled = $false
    [void]$Menu.Items.Add($it)
    return $it
}

function Add-MenuAction {
    param($Menu, [string]$Text, [string]$Action)
    $it = New-Object System.Windows.Forms.ToolStripMenuItem($Text)
    $it.Tag = $Action
    $it.add_Click({ param($sender, $e) Invoke-GuardAction ([string]$sender.Tag) })
    [void]$Menu.Items.Add($it)
    return $it
}

function Update-TrayMenu {
    $menu = $script:Menu
    if ($menu -eq $null) { return }
    $menu.Items.Clear()

    if ($script:DemoMode) { $st = '状态：演示中' }
    elseif ($script:Controlled) { $st = '状态：⚠️ 本机正在被远程控制（已持续 ' + (Get-ElapsedText) + '）' }
    else { $st = '状态：守护中 · 未被控制' }
    [void](Add-MenuLabel $menu $st)
    [void](Add-MenuLabel $menu ('信号：CPU {0:F1}% · UDP {1} · TCP {2}（基线 {3}）· 评分 {4:F1}' -f ($script:LastCpu * 100), $script:LastUdp, $script:LastTcp, $script:BaselineInet, $script:LastScore))

    [void]$menu.Items.Add((New-Object System.Windows.Forms.ToolStripSeparator))
    [void](Add-MenuAction $menu '测试提醒（8 秒演示，静音）' 'demo')
    if ($script:Controlled -or $script:DemoMode) {
        [void](Add-MenuAction $menu '停止当前提醒' 'stop')
        [void](Add-MenuAction $menu '立即断开远控' 'disconnect')
    }

    [void]$menu.Items.Add((New-Object System.Windows.Forms.ToolStripSeparator))
    $itRe = Add-MenuAction $menu '忽略后每分钟重复提醒' 'togglereal'
    if ($script:ReAlert) { $itRe.Checked = $true }
    $itLogin = Add-MenuAction $menu '登录时自动启动' 'togglelogin'
    if (Test-AutoStart) { $itLogin.Checked = $true }
    [void](Add-MenuAction $menu '打开运行日志' 'openlog')

    [void]$menu.Items.Add((New-Object System.Windows.Forms.ToolStripSeparator))
    [void](Add-MenuAction $menu '退出被控守卫（停止守护）' 'quit')
}

# ---------------------------------------------------------------- 动作 ----
function Start-Demo {
    if ($script:DemoMode) { return }
    if ($script:Controlled) { Write-GuardLog 'demo skipped: real controlled state active'; return }
    $script:DemoMode = $true
    $script:DemoEnd = (Get-Date).AddSeconds($Config.DemoSeconds)
    $script:SessionStart = Get-Date
    $script:SnoozeUntil = $null
    Write-GuardLog 'DEMO started (visual only, silent)'
    Show-Overlay
    Update-Tray
}

function Stop-Demo {
    if (-not $script:DemoMode) { return }
    $script:DemoMode = $false
    $script:DemoEnd = $null
    Hide-Overlay
    Hide-Hud
    $script:SessionStart = $null
    Update-Tray
    Write-GuardLog 'DEMO stopped'
}

function Dismiss-Alert {
    Write-GuardLog 'alert dismissed by user'
    Hide-Overlay
    if ($script:ReAlert) { $script:SnoozeUntil = (Get-Date).AddSeconds($Config.ReAlertSeconds) }
    else { $script:SnoozeUntil = $null }
    Show-Hud
}

function Disconnect-Controlled {
    Write-GuardLog 'USER REQUESTED DISCONNECT'
    $killIds = @()
    if ($script:ServerPid -gt 0) { $killIds += [int]$script:ServerPid }
    foreach ($n in $Config.ProcessNames) {
        try {
            $ps = Get-Process -Name $n -ErrorAction SilentlyContinue
            if ($ps -ne $null) { foreach ($p in $ps) { $killIds += [int]$p.Id } }
        } catch { }
    }
    foreach ($procId in ($killIds | Select-Object -Unique)) {
        try {
            Stop-Process -Id $procId -Force -ErrorAction Stop
            Write-GuardLog ('killed UURemoteServer pid=' + $procId)
        } catch {
            Write-GuardLog ('kill failed pid=' + $procId + ' : ' + $_.Exception.Message)
        }
    }
    $script:DisconnectAt = Get-Date
    $script:AwaitingExit = $true
    $script:SnoozeUntil = $null
    Hide-Overlay
    Show-Hud
}

function Invoke-GlobalAction {
    param([string]$Action)
    switch ($Action) {
        'quit' {
            Write-GuardLog 'user requested quit'
            Hide-Overlay
            Hide-Hud
            if ($script:Timer -ne $null) { try { $script:Timer.Stop(); $script:Timer.Dispose() } catch { } }
            if ($script:Notify -ne $null) { try { $script:Notify.Visible = $false; $script:Notify.Dispose() } catch { } $script:Notify = $null }
            [System.Windows.Forms.Application]::Exit()
        }
        'openlog' {
            try { Start-Process explorer.exe -ArgumentList ('/select,"' + $script:LogFile + '"') } catch { }
        }
    }
}

function Invoke-GuardAction {
    param([string]$Action)
    switch ($Action) {
        'demo'       { Start-Demo }
        'stop'       { if ($script:DemoMode) { Stop-Demo } elseif ($script:Controlled) { Dismiss-Alert } }
        'disconnect' { if ($script:DemoMode) { Stop-Demo } elseif ($script:Controlled) { Disconnect-Controlled } }
        'dismiss' {
            if ($script:DemoMode) {
                Write-GuardLog 'demo: alert dismissed -> HUD shown'
                Hide-Overlay
                Show-Hud
                $script:DemoEnd = (Get-Date).AddSeconds(5)
            } elseif ($script:Controlled) {
                Dismiss-Alert
            }
        }
        'reopen' {
            if ($script:Controlled -and (-not $script:DemoMode)) {
                Write-GuardLog 'alert reopened from HUD'
                $script:SnoozeUntil = $null
                Show-Overlay
            }
        }
        'togglereal' {
            $script:ReAlert = -not $script:ReAlert
            try { Set-ItemProperty -Path $script:RegApp -Name 'ReAlert' -Value ([int]$script:ReAlert) -Type DWord } catch { }
        }
        'togglelogin' {
            if (Test-AutoStart) { Disable-AutoStart } else { Enable-AutoStart }
        }
        'openlog'    { Invoke-GlobalAction 'openlog' }
        'quit'       { Invoke-GlobalAction 'quit' }
    }
}

# ---------------------------------------------------------------- 被控进入/退出 ----
function Enter-Controlled {
    param([string]$Summary)
    if ($script:DemoMode) { return }
    $script:Controlled = $true
    $script:AwaitingExit = $false
    $script:SessionStart = Get-Date
    $script:SnoozeUntil = $null
    Write-GuardLog ('ALERT: entering controlled state; ' + $Summary)
    Show-Overlay
    Update-Tray
}

function Exit-Controlled {
    param([string]$Summary)
    $dur = 0.0
    if ($script:SessionStart -ne $null) { $dur = ((Get-Date) - $script:SessionStart).TotalSeconds }
    Write-GuardLog ('ALERT: controlled session ended after {0:F1}s; {1}' -f $dur, $Summary)
    $script:Controlled = $false
    $script:AwaitingExit = $false
    $script:SessionStart = $null
    $script:SnoozeUntil = $null
    Hide-Overlay
    Hide-Hud
    Update-Tray
}

# ---------------------------------------------------------------- 监控 tick（每秒） ----
function Invoke-MonitorTick {
    $nowTicks = [DateTime]::UtcNow.Ticks

    if (($script:Tick % 5) -eq 0 -or $script:ServerPid -le 0) {
        $script:ServerPid = Get-ServerPid
    }
    if ($script:ServerPid -gt 0) {
        try { $null = Get-Process -Id $script:ServerPid -ErrorAction Stop }
        catch {
            $script:ServerPid = Get-ServerPid
            $script:LastCpuWall = 0L
            $script:LastCpuSeconds = 0.0
            $script:LastServerPid = 0
        }
    }

    $cpu = 0.0
    $udp = 0
    $tcp = 0
    if ($script:ServerPid -gt 0) {
        $cts = [UURemoteGuardWin.ProcInfo]::GetCpuSeconds($script:ServerPid)
        if ($cts -ge 0) {
            if ($script:LastServerPid -eq $script:ServerPid -and $script:LastCpuWall -gt 0) {
                $dt = ($nowTicks - $script:LastCpuWall) / 10000000.0
                if ($dt -gt 0.05) { $cpu = [Math]::Max(0.0, ($cts - $script:LastCpuSeconds) / $dt) }
            }
            $script:LastCpuSeconds = $cts
            $script:LastCpuWall = $nowTicks
            $script:LastServerPid = $script:ServerPid
        }
        $counts = [UURemoteGuardWin.NetStat]::GetCounts([int]$script:ServerPid)
        $udp = [int]$counts[0]
        $tcp = [int]$counts[1]
    } else {
        $script:LastCpuWall = 0L
        $script:LastCpuSeconds = 0.0
        $script:LastServerPid = 0
    }

    # 基线校准：空闲（无 UDP 且 CPU 很低）时记录见过的最小 TCP 连接数
    if ($script:ServerPid -gt 0 -and $udp -eq 0 -and $cpu -lt 0.05) {
        if ($tcp -lt $script:BaselineInet) { $script:BaselineInet = $tcp }
    }

    $rate = Get-GuardRating -Cpu $cpu -Udp $udp -Tcp $tcp -Baseline $script:BaselineInet
    $score = [double]$rate.Score
    $script:LastCpu = $cpu
    $script:LastUdp = $udp
    $script:LastTcp = $tcp
    $script:LastScore = $score

    $summary = ('score={0:F1} cpu={1:F2}% udp={2} tcp={3} baseline={4}' -f $score, ($cpu * 100), $udp, $tcp, $script:BaselineInet)

    if (-not $script:Controlled) {
        if ($score -ge $Config.EnterScoreSustain) { $script:HighStreak += 1 } else { $script:HighStreak = 0 }
        if ($script:HighStreak -ge 2 -or $score -ge $Config.EnterScoreImmediate) {
            $script:Controlled = $true
            $script:LowStreak = 0
            Enter-Controlled $summary
        } elseif ($script:TraceMode -and $score -gt 0) {
            Write-GuardLog ('tick ' + $summary)
        }
    } else {
        if ($score -le $Config.ExitScore) { $script:LowStreak += 1 } else { $script:LowStreak = 0 }
        if ($script:LowStreak -ge 4) {
            $script:Controlled = $false
            $script:HighStreak = 0
            Exit-Controlled $summary
        }
    }

    if ($script:TraceMode) { Write-GuardLog ('tick ' + $summary + ' controlled=' + $script:Controlled) }
}

# ---------------------------------------------------------------- UI tick（每 500ms） ----
function Invoke-UiTick {
    $now = Get-Date
    $script:Tick += 1

    # 其它进程通过 -Demo 发来的演示信号
    if ($script:DemoEvent -ne $null) {
        try { if ($script:DemoEvent.WaitOne(0)) { Start-Demo } } catch { }
    }
    if ($script:PendingDemo -and $script:Tick -ge 2) {
        $script:PendingDemo = $false
        Start-Demo
    }

    # 每 2 个 tick（=1 秒）做一次监控采样
    if (($script:Tick % 2) -eq 0) { Invoke-MonitorTick }

    # 被控/演示中的界面更新与定时逻辑
    if ($script:SessionStart -ne $null -and ($script:Controlled -or $script:DemoMode)) {
        $elapsed = Get-ElapsedText
        foreach ($f in $script:Overlays) {
            $f.Elapsed = $elapsed
            $f.Evidence = Get-EvidenceText
        }
        if ($script:Hud -ne $null) { $script:Hud.UpdateInfo((Get-HudText)) }

        if ($script:Controlled -and (-not $script:DemoMode) -and $script:SnoozeUntil -ne $null -and $now -ge $script:SnoozeUntil) {
            $script:SnoozeUntil = $now.AddSeconds($Config.ReAlertSeconds)
            Write-GuardLog 'RE-ALERT: still controlled, showing overlay again'
            Show-Overlay
        }
    }

    if ($script:DemoMode -and $script:DemoEnd -ne $null -and $now -ge $script:DemoEnd) { Stop-Demo }

    if ($script:AwaitingExit -and $script:Controlled -and $script:DisconnectAt -ne $null -and (-not $script:OverlayVisible)) {
        if (($now - $script:DisconnectAt).TotalSeconds -gt 4.0) {
            $script:AwaitingExit = $false
            $script:SnoozeUntil = $null
            Write-GuardLog 'disconnect had no effect, re-alerting'
            Show-Overlay
        }
    }

    if ((-not $script:Controlled) -and (-not $script:DemoMode) -and $script:SnoozeUntil -ne $null) {
        $script:SnoozeUntil = $null
        Hide-Hud
    }

    Update-Tray
}

# ============================================================================
# 8. 启动托盘 + 消息循环
# ============================================================================
Write-GuardLog '=== 被控守卫 (Windows) launched ==='

try {
    [System.Windows.Forms.Application]::EnableVisualStyles()
    [System.Windows.Forms.Application]::SetCompatibleTextRenderingDefault($false)

    $script:Notify = New-Object System.Windows.Forms.NotifyIcon
    $script:Notify.Icon = [UURemoteGuardWin.GuardIcons]::Idle
    $script:Notify.Text = '被控守卫：守护中（未被控制）'
    $script:Notify.Visible = $true

    $script:Menu = New-Object System.Windows.Forms.ContextMenuStrip
    $script:Menu.add_Opening({ Update-TrayMenu })
    $script:Notify.ContextMenuStrip = $script:Menu
    $script:Notify.add_DoubleClick({
        param($sender, $e)
        if ($script:Controlled -or $script:DemoMode) { Show-Overlay }
    })

    $script:Timer = New-Object System.Windows.Forms.Timer
    $script:Timer.Interval = $Config.SampleIntervalMs
    $script:Timer.add_Tick({
        try { Invoke-UiTick }
        catch { Write-GuardLog ('tick error: ' + $_.Exception.Message) }
    })
    $script:Timer.Start()

    [System.Windows.Forms.Application]::Run()
} catch {
    Write-GuardLog ('fatal: ' + $_.Exception.Message)
} finally {
    Hide-Overlay
    Hide-Hud
    try { if ($script:Notify -ne $null) { $script:Notify.Visible = $false; $script:Notify.Dispose() } } catch { }
    try { if ($script:Mutex -ne $null) { $script:Mutex.ReleaseMutex() } } catch { }
    try { if ($script:DemoEvent -ne $null) { $script:DemoEvent.Dispose() } } catch { }
}
Write-GuardLog '=== 被控守卫 (Windows) exited ==='
exit 0
