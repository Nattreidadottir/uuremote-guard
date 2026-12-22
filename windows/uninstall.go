package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"uurguard/internal/version"
)

const uninstallKeyPath = `Software\Microsoft\Windows\CurrentVersion\Uninstall\UURemoteGuard`

var pRegDeleteTreeW = advapi32.NewProc("RegDeleteTreeW")

func regDeleteTree(subkey string) {
	pRegDeleteTreeW.Call(0x80000001, uintptr(unsafe.Pointer(u16p(subkey))))
}

func regSetDWORD(subkey, value string, data uint32) {
	var hkey uintptr
	disp, _, _ := pRegCreateKeyExW.Call(0x80000001, uintptr(unsafe.Pointer(u16p(subkey))), 0, 0, 0, 0x0002, 0, uintptr(unsafe.Pointer(&hkey)), 0)
	if disp != 0 || hkey == 0 {
		return
	}
	defer pRegCloseKey.Call(hkey)
	pRegSetValueExW.Call(hkey, uintptr(unsafe.Pointer(u16p(value))), 0, 4 /*REG_DWORD*/, uintptr(unsafe.Pointer(&data)), 4)
}

// registerUninstallEntry writes the "Apps & features" (Add/Remove Programs) entry for per-user installs.
func registerUninstallEntry(dir string) {
	exe := dir + `\被控守卫.exe`
	uninst := dir + `\uninstall.exe`
	_ = regSetString(uninstallKeyPath, "DisplayName", "被控守卫 UURemoteGuard")
	_ = regSetString(uninstallKeyPath, "DisplayVersion", version.Version)
	_ = regSetString(uninstallKeyPath, "Publisher", "UURemoteGuard")
	_ = regSetString(uninstallKeyPath, "DisplayIcon", exe+",0")
	_ = regSetString(uninstallKeyPath, "InstallLocation", dir)
	_ = regSetString(uninstallKeyPath, "UninstallString", `"`+uninst+`" --uninstall`)
	_ = regSetString(uninstallKeyPath, "QuietUninstallString", `"`+uninst+`" --uninstall --silent`)
	_ = regSetString(uninstallKeyPath, "URLInfoAbout", version.RepoURL)
	_ = regSetString(uninstallKeyPath, "InstallDate", time.Now().Format("20060102"))
	regSetDWORD(uninstallKeyPath, "NoModify", 1)
	regSetDWORD(uninstallKeyPath, "NoRepair", 1)
	regSetDWORD(uninstallKeyPath, "EstimatedSize", 3200) // KB
	regSetDWORD(uninstallKeyPath, "VersionMajor", 1)
	regSetDWORD(uninstallKeyPath, "VersionMinor", 1)
}

// uninstallFiles are the only files the uninstaller will remove from the install folder.
var uninstallFiles = []string{
	"被控守卫.exe", "uninstall.exe", "使用说明.txt", "README.txt", "LICENSE",
	"信号探针.exe", "信号探针.bat", "signal-probe.exe",
}

func dataDirFilesToRemove() []string {
	d := appDataDir()
	return []string{
		filepath.Join(d, "settings.json"),
		filepath.Join(d, "history.jsonl"),
		filepath.Join(d, "history.csv"),
		filepath.Join(d, "guard.log"),
		filepath.Join(d, "guard.log.old"),
	}
}

// runUninstallCLI implements "--uninstall" (run from the copied uninstall.exe).
func runUninstallCLI(silent bool) int {
	// ask a running instance to quit
	if hw := findTrayWindow(); hw != 0 {
		pPostMessageW.Call(hw, WM_APP+3, 0, 0)
		time.Sleep(900 * time.Millisecond)
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)

	if !silent {
		r := messageBox(0, "确定要卸载「被控守卫」吗？\n\n将移除：程序文件、桌面与开始菜单快捷方式、开机自动启动项。\n卸载后如需重新安装，可再次运行安装包。", "卸载 被控守卫", 0x00000004|0x00000020|0x00000100) // MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2
		if r != 6 { // IDYES
			return 1
		}
	}

	// remove autostart + uninstall registration + shortcuts
	regDeleteValue(runKeyPath, version.RunKeyName)
	regDeleteTree(uninstallKeyPath)
	removeShortcuts()

	// remove known program files (except the running uninstaller itself)
	selfBase := strings.ToLower(filepath.Base(exe))
	for _, name := range uninstallFiles {
		if strings.ToLower(name) == selfBase {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}

	// optionally remove user data (settings / history / logs)
	if !silent {
		r := messageBox(0, "是否同时删除本机保存的设置、历史记录与运行日志？\n\n选择「否」将保留它们，方便以后重装继续使用。\n数据位置："+appDataDir(), "卸载 被控守卫", 0x00000004|0x00000020|0x00000100)
		if r == 6 {
			for _, f := range dataDirFilesToRemove() {
				_ = os.Remove(f)
			}
			_ = os.Remove(appDataDir())
		}
	}

	// if we are the copied uninstall.exe inside the install dir, schedule self + folder removal
	if selfBase == "uninstall.exe" {
		cmd := fmt.Sprintf(`/c ping 127.0.0.1 -n 3 >nul & del /f /q "%s" & rmdir "%s" 2>nul`, exe, dir)
		shellExecute(0, "open", "cmd.exe", cmd, SW_HIDE)
	}
	if !silent {
		messageBox(0, "「被控守卫」已从本机卸载。\n\n感谢使用，欢迎在 GitHub 反馈建议。", "卸载 被控守卫", 0x00000040) // MB_ICONINFORMATION
	}
	return 0
}
