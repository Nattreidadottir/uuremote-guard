package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"time"
)

// HistEvent is one completed "controlled" (this PC was controlled) or
// "controlling" (this PC controlled another device) session.
type HistEvent struct {
	Kind      string  `json:"kind"` // "controlled" | "controlling"
	StartMs   int64   `json:"start_ms"`
	EndMs     int64   `json:"end_ms"`
	DurSec    int     `json:"dur_sec"`
	PeakScore float64 `json:"peak_score,omitempty"`
	PeakCPU   float64 `json:"peak_cpu,omitempty"`
	Detail    string  `json:"detail,omitempty"`
	EndReason string  `json:"end_reason,omitempty"` // remote_end | manual_disconnect | app_exit | ended
}

func (e HistEvent) kindLabel() string {
	if e.Kind == "controlled" {
		return "本机被控"
	}
	return "控制他人"
}

func loadHistory() []HistEvent {
	f, err := os.Open(historyPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []HistEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var e HistEvent
		if json.Unmarshal(line, &e) == nil && e.Kind != "" && e.StartMs > 0 {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartMs > out[j].StartMs })
	return out
}

func appendHistory(e HistEvent) {
	b, _ := json.Marshal(e)
	f, err := os.OpenFile(historyPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

func clearHistoryFile() {
	_ = os.WriteFile(historyPath(), nil, 0o644)
}

// exportHistoryCSV writes a UTF-8 BOM CSV file and returns its path.
func exportHistoryCSV(evs []HistEvent) (string, error) {
	path := historyCSVPath()
	f, err := os.Create(path)
	if err != nil {
		return path, err
	}
	defer f.Close()
	_, _ = f.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(f)
	_ = w.Write([]string{"序号", "类型", "开始时间", "结束时间", "持续(秒)", "峰值评分", "峰值CPU(%)", "结束方式", "信号摘要"})
	sorted := make([]HistEvent, len(evs))
	copy(sorted, evs)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].StartMs < sorted[j].StartMs })
	for i, e := range sorted {
		_ = w.Write([]string{
			strconv.Itoa(i + 1),
			e.kindLabel(),
			time.UnixMilli(e.StartMs).Format("2006-01-02 15:04:05"),
			time.UnixMilli(e.EndMs).Format("2006-01-02 15:04:05"),
			strconv.Itoa(e.DurSec),
			fmt.Sprintf("%.1f", e.PeakScore),
			fmt.Sprintf("%.1f", e.PeakCPU*100),
			endReasonLabel(e.EndReason),
			e.Detail,
		})
	}
	w.Flush()
	return path, w.Error()
}

func endReasonLabel(r string) string {
	switch r {
	case "manual_disconnect":
		return "手动断开"
	case "app_exit":
		return "程序退出"
	case "remote_end", "ended", "":
		return "对方结束"
	}
	return r
}

// fmtDuration formats seconds as 00:00:00 (hours may exceed 99).
func fmtDuration(sec int) string {
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}

func fmtDurationCN(sec int) string {
	if sec < 0 {
		sec = 0
	}
	if sec < 60 {
		return fmt.Sprintf("%d 秒", sec)
	}
	m := sec / 60
	s := sec % 60
	if m < 60 {
		if s == 0 {
			return fmt.Sprintf("%d 分钟", m)
		}
		return fmt.Sprintf("%d 分 %d 秒", m, s)
	}
	h := m / 60
	m = m % 60
	return fmt.Sprintf("%d 小时 %d 分", h, m)
}

// historyStats returns counts for today's events.
func historyStats(evs []HistEvent, now time.Time) (ctrlN, ctrlSec, othersN int) {
	y, m, d := now.Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, now.Location()).UnixMilli()
	for _, e := range evs {
		if e.StartMs < dayStart {
			continue
		}
		if e.Kind == "controlled" {
			ctrlN++
			ctrlSec += e.DurSec
		} else {
			othersN++
		}
	}
	return
}
