// Package version holds product identity constants shared by the app and tools.
package version

const (
	AppName    = "被控守卫"
	AppNameEn  = "UURemoteGuard"
	Company    = "UURemoteGuard"
	Copyright  = "Copyright (c) 2026 nattreidadottir"
	RepoURL    = "https://github.com/Nattreidadottir/uuremote-guard"
	Tagline    = "给网易 UU远程 补一个被控强提醒"
	ConfigDir  = "UURemoteGuard"
	RunKeyName = "UURemoteGuard"
)

// Version is a var so release/test builds can override it with -ldflags -X.
var Version = "1.3.0"
