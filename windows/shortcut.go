package main

import (
	"syscall"
	"unsafe"
)

// Minimal COM vtable helper for IShellLinkW / IPersistFile (creating .lnk files).

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidShellLink = guid{0x00021401, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIShellLinkW = guid{0x000214F9, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIPersistFile = guid{0x0000010B, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

func comCall(obj uintptr, idx int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(idx)*8))
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, obj)
	all = append(all, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

const (
	csidlDesktop      = 0x0010
	csidlPrograms     = 0x0002
	csidlLocalAppData = 0x001C
)

func knownFolder(csidl int) string {
	buf := make([]uint16, 260)
	pSHGetFolderPathW.Call(0, uintptr(csidl), 0, 0, uintptr(unsafe.Pointer(&buf[0])))
	return syscall.UTF16ToString(buf)
}

// createShortcut creates a Windows .lnk shortcut file.
func createShortcut(lnkPath, target, args, desc, workDir, iconPath string, iconIdx int) bool {
	pCoInitializeEx.Call(0, 2)
	var psl uintptr
	r, _, _ := pCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1,
		uintptr(unsafe.Pointer(&iidIShellLinkW)), uintptr(unsafe.Pointer(&psl)),
	)
	if r != 0 || psl == 0 {
		return false
	}
	defer comCall(psl, 2) // Release
	comCall(psl, 20, uintptr(unsafe.Pointer(u16p(target)))) // SetPath
	if args != "" {
		comCall(psl, 11, uintptr(unsafe.Pointer(u16p(args)))) // SetArguments
	}
	if desc != "" {
		comCall(psl, 7, uintptr(unsafe.Pointer(u16p(desc)))) // SetDescription
	}
	if workDir != "" {
		comCall(psl, 9, uintptr(unsafe.Pointer(u16p(workDir)))) // SetWorkingDirectory
	}
	if iconPath != "" {
		comCall(psl, 17, uintptr(unsafe.Pointer(u16p(iconPath))), uintptr(iconIdx)) // SetIconLocation
	}
	var ppf uintptr
	r2 := comCall(psl, 0, uintptr(unsafe.Pointer(&iidIPersistFile)), uintptr(unsafe.Pointer(&ppf)))
	if r2 != 0 || ppf == 0 {
		return false
	}
	defer comCall(ppf, 2)
	r3 := comCall(ppf, 6, uintptr(unsafe.Pointer(u16p(lnkPath))), 1) // Save
	return r3 == 0
}

// writeShortcuts creates the desktop + start menu shortcuts for an installation.
func writeShortcuts(dir string, desktop bool) {
	exe := dir + `\被控守卫.exe`
	if desktop {
		if d := knownFolder(csidlDesktop); d != "" {
			createShortcut(d+`\被控守卫.lnk`, exe, "", "被控守卫 — UU远程被控强提醒", dir, exe, 0)
		}
	}
	if p := knownFolder(csidlPrograms); p != "" {
		createShortcut(p+`\被控守卫.lnk`, exe, "", "被控守卫 — UU远程被控强提醒", dir, exe, 0)
		createShortcut(p+`\卸载 被控守卫.lnk`, dir+`\uninstall.exe`, "--uninstall", "卸载 被控守卫", dir, exe, 0)
	}
}

func removeShortcuts() {
	for _, d := range []string{knownFolder(csidlDesktop), knownFolder(csidlPrograms)} {
		if d == "" {
			continue
		}
		_ = removeIfExists(d + `\被控守卫.lnk`)
		_ = removeIfExists(d + `\卸载 被控守卫.lnk`)
	}
}

func removeIfExists(path string) error {
	return syscall.DeleteFile(u16p(path))
}
