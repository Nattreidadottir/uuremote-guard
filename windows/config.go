package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"uurguard/internal/version"
)

// ---------------------------------------------------------------------------
// Config
// ---------------------------------------------------------------------------

type Config struct {
	AlertMode          string `json:"alert_mode"` // "full" | "edge" | "corner"
	EdgeWidth          int    `json:"edge_width"` // logical px @96dpi
	FullDurationSec    int    `json:"full_duration_sec"`
	EdgeDurationSec    int    `json:"edge_duration_sec"`
	SoundDurationSec   int    `json:"sound_duration_sec"` // 0 = keep ringing until the alert is dismissed
	CornerDots         bool   `json:"corner_dots"`        // persistent blinking dots in the four screen corners while controlled
	CornerSize         int    `json:"corner_size"`        // logical px diameter
	CornerMask         int    `json:"corner_mask"`        // corners to show: 1=TL 2=TR 4=BL 8=BR (default 15 = all four)
	TakeFocus          bool   `json:"take_focus"`         // take mouse/keyboard focus during alert
	AllMonitors        bool   `json:"all_monitors"`       // alert on every monitor
	ReAlert            bool   `json:"re_alert"`           // alert again after dismiss while still controlled
	ReAlertIntervalSec int    `json:"re_alert_interval_sec"`
	SoundEnabled       bool   `json:"sound_enabled"`
	Volume             int    `json:"volume"` // 0..100
	LaunchAtLogin      bool   `json:"launch_at_login"`
	StartMinimized     bool   `json:"start_minimized"` // do not open the main window on manual launch
	CloseBehavior      string `json:"close_behavior"`  // "tray" | "exit"
	FirstRunDone       bool   `json:"first_run_done"`
	// LegacyDurationSec is the v1.0 single duration; migrated into Full/Edge on load.
	LegacyDurationSec int `json:"duration_sec,omitempty"`
}

func defaultConfig() Config {
	return Config{
		AlertMode:          "full",
		EdgeWidth:          56,
		FullDurationSec:    0,
		EdgeDurationSec:    0,
		SoundDurationSec:   0,
		CornerDots:         true,
		CornerSize:         16,
		CornerMask:         15,
		TakeFocus:          true,
		AllMonitors:        true,
		ReAlert:            true,
		ReAlertIntervalSec: 60,
		SoundEnabled:       true,
		Volume:             70,
		LaunchAtLogin:      false,
		StartMinimized:     false,
		CloseBehavior:      "tray",
		FirstRunDone:       false,
	}
}

func appDataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, version.ConfigDir)
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func configPath() string  { return filepath.Join(appDataDir(), "settings.json") }
func historyPath() string { return filepath.Join(appDataDir(), "history.jsonl") }
func historyCSVPath() string {
	return filepath.Join(appDataDir(), "history.csv")
}
func logPath() string { return filepath.Join(appDataDir(), "guard.log") }

func (c *Config) sanitize() {
	if c.AlertMode != "full" && c.AlertMode != "edge" && c.AlertMode != "corner" {
		c.AlertMode = "full"
	}
	if c.EdgeWidth < 12 {
		c.EdgeWidth = 12
	}
	if c.EdgeWidth > 220 {
		c.EdgeWidth = 220
	}
	for _, p := range []*int{&c.FullDurationSec, &c.EdgeDurationSec, &c.SoundDurationSec} {
		if *p < 0 {
			*p = 0
		}
		if *p > 3600 {
			*p = 3600
		}
	}
	if c.CornerSize < 8 {
		c.CornerSize = 8
	}
	if c.CornerSize > 64 {
		c.CornerSize = 64
	}
	c.CornerMask &= 15
	if c.CornerMask == 0 {
		c.CornerMask = 15
	}
	if c.ReAlertIntervalSec < 10 {
		c.ReAlertIntervalSec = 10
	}
	if c.ReAlertIntervalSec > 3600 {
		c.ReAlertIntervalSec = 3600
	}
	if c.Volume < 0 {
		c.Volume = 0
	}
	if c.Volume > 100 {
		c.Volume = 100
	}
	if c.CloseBehavior != "tray" && c.CloseBehavior != "exit" {
		c.CloseBehavior = "tray"
	}
}

func loadConfig() Config {
	c := defaultConfig()
	b, err := os.ReadFile(configPath())
	if err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.LegacyDurationSec > 0 {
		if c.FullDurationSec == 0 {
			c.FullDurationSec = c.LegacyDurationSec
		}
		if c.EdgeDurationSec == 0 {
			c.EdgeDurationSec = c.LegacyDurationSec
		}
	}
	c.LegacyDurationSec = 0
	c.sanitize()
	return c
}

func saveConfigToDisk(c Config) error {
	c.sanitize()
	b, _ := json.MarshalIndent(c, "", "  ")
	tmp := configPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, configPath())
}

// ---------------------------------------------------------------------------
// Registry helpers (HKCU only, no admin required)
// ---------------------------------------------------------------------------

func regSetString(subkey, value string, data string) error {
	var hkey uintptr
	sub := u16p(subkey)
	disp, _, _ := pRegCreateKeyExW.Call(
		uintptr(0x80000001), // HKEY_CURRENT_USER
		uintptr(unsafe.Pointer(sub)),
		0, 0, 0, uintptr(0x0002|0x0100), // KEY_SET_VALUE | KEY_WOW64_64KEY? use KEY_SET_VALUE
		0, uintptr(unsafe.Pointer(&hkey)), 0,
	)
	// retry without WOW64 flag variation if failed
	if disp != 0 {
		disp, _, _ = pRegCreateKeyExW.Call(0x80000001, uintptr(unsafe.Pointer(sub)), 0, 0, 0, 0x0002, 0, uintptr(unsafe.Pointer(&hkey)), 0)
		if disp != 0 {
			return fmt.Errorf("RegCreateKeyEx failed: %d", disp)
		}
	}
	defer pRegCloseKey.Call(hkey)
	u := syscall.StringToUTF16(data)
	r, _, _ := pRegSetValueExW.Call(hkey, uintptr(unsafe.Pointer(u16p(value))), 0, 1 /*REG_SZ*/, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2))
	if r != 0 {
		return fmt.Errorf("RegSetValueEx failed: %d", r)
	}
	return nil
}

func regDeleteValue(subkey, value string) {
	var hkey uintptr
	disp, _, _ := pRegOpenKeyExW.Call(0x80000001, uintptr(unsafe.Pointer(u16p(subkey))), 0, 0x0002, uintptr(unsafe.Pointer(&hkey)))
	if disp != 0 || hkey == 0 {
		return
	}
	pRegDeleteValueW.Call(hkey, uintptr(unsafe.Pointer(u16p(value))))
	pRegCloseKey.Call(hkey)
}

func regQueryString(subkey, value string) (string, bool) {
	var hkey uintptr
	disp, _, _ := pRegOpenKeyExW.Call(0x80000001, uintptr(unsafe.Pointer(u16p(subkey))), 0, 0x0001, uintptr(unsafe.Pointer(&hkey)))
	if disp != 0 || hkey == 0 {
		return "", false
	}
	defer pRegCloseKey.Call(hkey)
	var typ uint32
	buf := make([]uint16, 1024)
	sz := uint32(len(buf) * 2)
	r, _, _ := pRegQueryValueExW.Call(hkey, uintptr(unsafe.Pointer(u16p(value))), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)))
	if r != 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

const runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`

// ---------------------------------------------------------------------------
// Logging (append only, rotates at 2 MB)
// ---------------------------------------------------------------------------

var (
	logMu sync.Mutex
)

func appendLog(line string) {
	logMu.Lock()
	defer logMu.Unlock()
	p := logPath()
	if st, err := os.Stat(p); err == nil && st.Size() > 2<<20 {
		_ = os.Rename(p, p+".old")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	ts := time.Now().Format("2006-01-02 15:04:05.000")
	_, _ = f.WriteString("[" + ts + "] " + line + "\n")
	_ = f.Close()
}

func logf(format string, args ...any) {
	appendLog(fmt.Sprintf(format, args...))
}

func shortPath(p string) string {
	if len(p) > 60 {
		return "..." + p[len(p)-57:]
	}
	return p
}

var _ = strings.TrimSpace
