package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// attachConsole makes stdout usable for GUI-subsystem builds started from cmd,
// while leaving normal console / pipe / file redirection untouched.
func attachConsole() {
	pSetConsoleOutputCP.Call(65001)
	if _, err := os.Stdout.Stat(); err == nil {
		return
	}
	if r, _, _ := pAttachConsole.Call(^uintptr(0)); r == 0 { // ATTACH_PARENT_PROCESS
		pAllocConsole.Call()
	}
	pSetConsoleOutputCP.Call(65001)
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
	}
}

func baseFromSignal(b *Signal) BaseState {
	base := BaseState{Has: true}
	base.UDPCount = b.ServerUDP
	base.UDPPorts = map[int]bool{}
	for _, p := range b.ServerUDPPorts {
		base.UDPPorts[p] = true
	}
	base.EstabCount = b.ServerEstab
	base.EstabRemotes = map[string]bool{}
	for _, r := range b.ServerEstabRemotes {
		base.EstabRemotes[r] = true
	}
	base.Threads = b.ServerThreads
	base.GuiEstab = b.GuiEstab
	base.GuiThreads = b.GuiThreads
	base.GuiEstabRemotes = map[string]bool{}
	for _, r := range b.GuiEstabRemotes {
		base.GuiEstabRemotes[r] = true
	}
	return base
}

// runProbe implements --probe: live console signal probe for calibration.
func runProbe(args []string) int {
	secs := argIntDefault(args, "--probe-seconds", 0) // 0 = until Ctrl+C
	brief := hasArg(args, "--probe-brief")
	fmt.Println("== 被控守卫 · 信号探针 (Ctrl+C 退出) ==")
	fmt.Println("监测: GameViewerServer.exe / UURemoteServer.exe（被控端 helper）· GameViewer.exe / UURemote.exe（主程序）")
	fmt.Println("用法: 先空闲观察 8 秒学习基线，再用另一台设备连入本机，对比前后 UDP / ESTAB / CPU / 线程 变化。")
	fmt.Println()
	sm := newSampler()
	learned := 0
	var best *Signal
	var base BaseState
	for i := 0; secs == 0 || i < secs; i++ {
		now := time.Now()
		sig := sm.Sample(now)
		if learned < learnTicks {
			learned++
			if sig.ServerFound && (best == nil || sig.ServerEstab < best.ServerEstab || (sig.ServerEstab == best.ServerEstab && sig.ServerUDP < best.ServerUDP)) {
				c := sig
				best = &c
			}
			if learned == learnTicks && best != nil {
				base = baseFromSignal(best)
			}
		}
		var d ScoreDetail
		if base.Has {
			d = computeScore(sig, &base)
		}
		line := fmt.Sprintf("[%s] ", now.Format("15:04:05"))
		if sig.ServerFound {
			thrBase := 0
			estBase := 0
			udpBasePorts := "…"
			if base.Has {
				thrBase = base.Threads
				estBase = base.EstabCount
				udpBasePorts = fmt.Sprintf("%v", keysInt(base.UDPPorts))
			}
			line += fmt.Sprintf("server#%d %s cpu=%5.2f%% udp=%d(base %s) estab=%d(base %d) other=%d thr=%d(base %d) | score=%.1f [udp %.0f tcp %.0f cpu %.0f thr %.0f win %.1f]",
				sig.ServerPID, trimExe(sig.ServerName), sig.ServerCPU*100, sig.ServerUDP, udpBasePorts, sig.ServerEstab, estBase, sig.ServerTCPOther, sig.ServerThreads, thrBase,
				d.Total, d.UDPPts, d.TCPPts, d.CPUPts, d.ThrPts, d.WinPts)
			if learned < learnTicks {
				line += " (learning…)"
				d.Total, d.UDPPts, d.TCPPts = 0, 0, 0
				line = strings.Replace(line, "score=5.0", "score=learning", 1)
			}
		} else {
			line += "未找到 GameViewerServer / UURemoteServer 进程"
		}
		if sig.GuiFound {
			cs, _ := computeCtrlScore(sig, &base)
			if !base.Has {
				cs = -1
			}
			line += fmt.Sprintf(" || gui#%d %s cpu=%5.2f%% udp=%d estab=%d(non443 %d) thr=%d ctrlScore=%.0f",
				sig.GuiPID, trimExe(sig.GuiName), sig.GuiCPU*100, sig.GuiUDP, sig.GuiEstab, sig.GuiEstabNonWeb, sig.GuiThreads, cs)
		}
		fmt.Println(line)
		if !brief {
			if sig.ServerFound {
				if sig.SuspWin {
					fmt.Printf("           windows: %s\n", sig.WinDesc)
				}
			}
		}
		// sleep to next second boundary
		if el := time.Since(now); el < time.Second {
			time.Sleep(time.Second - el)
		}
	}
	return 0
}
