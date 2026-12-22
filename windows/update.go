package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"uurguard/internal/version"
)

// Auto-update via GitHub Releases.
//
// Flow: GET the latest release (GitHub API, with a raw update.json fallback) ->
// compare semver with version.Version -> download the portable exe asset ->
// verify size, SHA-256 digest (when GitHub provides it), PE magic and the
// embedded ProductVersion resource -> wait until idle (not controlled, no alert
// showing) -> rename current exe to .old, place the new exe at the same path,
// release the single-instance mutex, launch the new exe with the same args and
// exit the old process. The new process deletes the .old backup on startup.

const (
	updateRepoSlug     = "Nattreidadottir/uuremote-guard"
	updateAPIEndpoint  = "https://api.github.com/repos/" + updateRepoSlug + "/releases/latest"
	updateManifestRaw  = "https://raw.githubusercontent.com/" + updateRepoSlug + "/main/update.json"
	updateReleasesPage = "https://github.com/" + updateRepoSlug + "/releases/latest"
	updateInterval     = 6 * time.Hour
)

// UpdateState is shared between the UI thread and the background update worker.
type UpdateState struct {
	Status      string // "" | checking | downloading | ready | applying | uptodate | error
	Latest      string
	Notes       string
	HTMLURL     string
	DownloadURL string
	Digest      string // hex sha256 without the "sha256:" prefix
	Total       int64
	Done        int64
	TempPath    string
	Err         string
	Manual      bool
	CheckedAt   time.Time
}

type updateCandidate struct {
	Version   string
	Tag       string
	Notes     string
	HTMLURL   string
	AssetName string
	AssetURL  string
	Size      int64
	Digest    string
	Source    string
}

type ghAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

type ghRelease struct {
	TagName    string    `json:"tag_name"`
	Name       string    `json:"name"`
	Body       string    `json:"body"`
	HTMLURL    string    `json:"html_url"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Assets     []ghAsset `json:"assets"`
}

type updateManifest struct {
	Version   string `json:"version"`
	Tag       string `json:"tag"`
	Notes     string `json:"notes"`
	HTMLURL   string `json:"html_url"`
	ExeURL    string `json:"exe_url"`
	ExeSize   int64  `json:"exe_size"`
	ExeSHA256 string `json:"exe_sha256"`
}

// ---------------------------------------------------------------------------
// HTTP client (honours Windows system proxy, env proxy, then direct)
// ---------------------------------------------------------------------------

func regQueryDWORD(subkey, value string) (uint32, bool) {
	var hkey uintptr
	disp, _, _ := pRegOpenKeyExW.Call(0x80000001, uintptr(unsafe.Pointer(u16p(subkey))), 0, 0x0001, uintptr(unsafe.Pointer(&hkey)))
	if disp != 0 || hkey == 0 {
		return 0, false
	}
	defer pRegCloseKey.Call(hkey)
	var typ, data uint32
	sz := uint32(4)
	r, _, _ := pRegQueryValueExW.Call(hkey, uintptr(unsafe.Pointer(u16p(value))), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&sz)))
	if r != 0 {
		return 0, false
	}
	return data, true
}

// parseProxySetting parses "host:port" or "http=host:port;https=host:port;socks=host:port".
func parseProxySetting(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.Contains(raw, "=") {
		pick := ""
		for _, want := range []string{"https", "http", "socks"} {
			for _, part := range strings.Split(raw, ";") {
				kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
				if len(kv) == 2 && strings.EqualFold(kv[0], want) && strings.TrimSpace(kv[1]) != "" {
					pick = strings.TrimSpace(kv[1])
					break
				}
			}
			if pick != "" {
				break
			}
		}
		raw = pick
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	return u
}

// windowsStoredProxyURL reads HKCU Internet Settings ProxyServer (even when
// ProxyEnable is 0; it is used as fallback / acceleration candidate).
func windowsStoredProxyURL() *url.URL {
	if os.Getenv("UUG_UPDATE_NO_PROXY") == "1" {
		return nil
	}
	srv, ok := regQueryString(`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, "ProxyServer")
	if !ok {
		return nil
	}
	return parseProxySetting(srv)
}

// windowsSystemProxy returns the active Windows system proxy (e.g. Clash /
// Mihomo system proxy), so auto-update works when launched from Explorer
// where proxy environment variables are usually absent.
func windowsSystemProxy() func(*http.Request) (*url.URL, error) {
	if os.Getenv("UUG_UPDATE_NO_PROXY") == "1" {
		return nil
	}
	on, ok := regQueryDWORD(`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, "ProxyEnable")
	if !ok || on == 0 {
		return nil
	}
	u := windowsStoredProxyURL()
	if u == nil {
		return nil
	}
	return http.ProxyURL(u)
}

func envUpdateProxyURL() *url.URL {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "HTTP_PROXY", "http_proxy"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			if u := parseProxySetting(v); u != nil {
				return u
			}
		}
	}
	return nil
}

func updateHTTPProxy() func(*http.Request) (*url.URL, error) {
	if os.Getenv("UUG_UPDATE_NO_PROXY") == "1" {
		return nil
	}
	if p := windowsSystemProxy(); p != nil {
		return p
	}
	return http.ProxyFromEnvironment
}

func newUpdateHTTPClientProxy(timeout time.Duration, proxy func(*http.Request) (*url.URL, error)) *http.Client {
	tr := &http.Transport{
		Proxy:                 proxy,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   12 * time.Second,
		ResponseHeaderTimeout: 25 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{Timeout: timeout, Transport: tr}
}

func newUpdateHTTPClient(timeout time.Duration) *http.Client {
	return newUpdateHTTPClientProxy(timeout, updateHTTPProxy())
}

// updateFetchClients returns ordered metadata clients: configured system/env
// proxy first, then the stored ProxyServer (even if ProxyEnable=0), then direct.
func updateFetchClients() []*http.Client {
	var out []*http.Client
	seen := map[string]bool{}
	add := func(proxy func(*http.Request) (*url.URL, error), key string) {
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, newUpdateHTTPClientProxy(15*time.Second, proxy))
	}
	primary := updateHTTPProxy()
	primaryKey := "direct"
	if os.Getenv("UUG_UPDATE_NO_PROXY") != "1" {
		if windowsSystemProxy() != nil {
			primaryKey = "win:" + proxyKey(windowsStoredProxyURL())
		} else if ep := envUpdateProxyURL(); ep != nil {
			primaryKey = "env:" + proxyKey(ep)
		}
	}
	add(primary, primaryKey)
	if os.Getenv("UUG_UPDATE_NO_PROXY") != "1" {
		if u := windowsStoredProxyURL(); u != nil {
			add(http.ProxyURL(u), "win:"+proxyKey(u))
		}
		add(nil, "direct")
	}
	return out
}

func proxyKey(u *url.URL) string {
	if u == nil {
		return "direct"
	}
	return u.String()
}

func proxyLabel(u *url.URL) string {
	if u == nil {
		return "direct"
	}
	return u.String()
}

// downloadProxyChoices returns ordered download routes: a stored Windows proxy
// (fast path on machines with a local Clash/Mihomo proxy), env proxy, then direct.
func downloadProxyChoices() []*url.URL {
	if os.Getenv("UUG_UPDATE_NO_PROXY") == "1" {
		return []*url.URL{nil}
	}
	if v := strings.TrimSpace(os.Getenv("UUG_UPDATE_PROXY")); v != "" {
		if v == "direct" || v == "none" {
			return []*url.URL{nil}
		}
		if u := parseProxySetting(v); u != nil {
			return []*url.URL{u}
		}
	}
	var out []*url.URL
	seen := map[string]bool{}
	add := func(u *url.URL) {
		k := proxyKey(u)
		if !seen[k] {
			seen[k] = true
			out = append(out, u)
		}
	}
	if u := windowsStoredProxyURL(); u != nil {
		add(u)
	}
	if u := envUpdateProxyURL(); u != nil {
		add(u)
	}
	add(nil)
	return out
}

// ---------------------------------------------------------------------------
// Version helpers
// ---------------------------------------------------------------------------

func parseSemver(s string) ([3]int, bool) {
	var v [3]int
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if i := strings.IndexAny(s, "-+ "); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return v, false
	}
	for i := 0; i < len(parts) && i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func compareSemver(a, b [3]int) int {
	for i := 0; i < 3; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

func normalizeDigest(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "sha256:")
	if len(s) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(s); err != nil {
		return ""
	}
	return s
}

func safeFileVersion(s string) string {
	s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "v"), "V")
	var b strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// Release metadata
// ---------------------------------------------------------------------------

func compileErrString(err error) string {
	if err == nil {
		return ""
	}
	s := strings.ReplaceAll(err.Error(), "\n", " ")
	s = strings.TrimSpace(s)
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

func pickReleaseAsset(assets []ghAsset) (ghAsset, error) {
	best := -1
	bestRank := 0
	for i, a := range assets {
		if a.BrowserDownloadURL == "" || a.Size <= 0 {
			continue
		}
		ln := strings.ToLower(strings.TrimSpace(a.Name))
		if !strings.HasSuffix(ln, ".exe") {
			continue
		}
		if strings.Contains(ln, "setup") || strings.Contains(ln, "install") || strings.Contains(ln, "uninstall") {
			continue
		}
		rank := 0
		switch {
		case ln == "uuremoteguard.exe":
			rank = 5
		case ln == "被控守卫.exe":
			rank = 4
		case strings.Contains(ln, "uuremoteguard"), strings.Contains(ln, "被控守卫"):
			rank = 3
		case strings.Contains(ln, "guard"):
			rank = 2
		}
		if rank > bestRank {
			bestRank = rank
			best = i
		}
	}
	if best < 0 {
		return ghAsset{}, errors.New("最新 Release 中没有可用的便携版 exe 资源（应上传 UURemoteGuard.exe）")
	}
	return assets[best], nil
}

func fetchFromGitHubAPI(client *http.Client) (updateCandidate, error) {
	var cand updateCandidate
	endpoint := updateAPIEndpoint
	if v := os.Getenv("UUG_UPDATE_API"); v != "" {
		endpoint = v
	}
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return cand, fmt.Errorf("更新地址无效：%v", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "UURemoteGuard/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return cand, fmt.Errorf("无法连接 GitHub（%s）", compileErrString(err))
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 404:
		return cand, errors.New("GitHub 仓库尚未发布 Release")
	case 403, 429:
		return cand, fmt.Errorf("GitHub API 限流或拒绝访问（HTTP %d）", resp.StatusCode)
	default:
		return cand, fmt.Errorf("GitHub API 返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return cand, fmt.Errorf("读取 GitHub 响应失败：%v", err)
	}
	var rel ghRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return cand, errors.New("GitHub API 返回的数据无法解析")
	}
	if rel.Draft || rel.Prerelease {
		return cand, errors.New("最新发布为预发布版本，已跳过")
	}
	tag := strings.TrimSpace(rel.TagName)
	ver := strings.TrimPrefix(strings.TrimPrefix(tag, "v"), "V")
	if _, ok := parseSemver(ver); !ok {
		return cand, fmt.Errorf("最新 Release 版本号无效：%s", tag)
	}
	asset, err := pickReleaseAsset(rel.Assets)
	if err != nil {
		return cand, err
	}
	return updateCandidate{
		Version:   ver,
		Tag:       tag,
		Notes:     strings.TrimSpace(rel.Body),
		HTMLURL:   rel.HTMLURL,
		AssetName: asset.Name,
		AssetURL:  asset.BrowserDownloadURL,
		Size:      asset.Size,
		Digest:    normalizeDigest(asset.Digest),
		Source:    "api",
	}, nil
}

func fetchFromManifest(client *http.Client) (updateCandidate, error) {
	var cand updateCandidate
	u := updateManifestRaw
	if v := os.Getenv("UUG_UPDATE_MANIFEST"); v != "" {
		u = v
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return cand, fmt.Errorf("备用清单地址无效：%v", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("User-Agent", "UURemoteGuard/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return cand, fmt.Errorf("无法获取备用清单（%s）", compileErrString(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return cand, fmt.Errorf("备用清单返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return cand, fmt.Errorf("读取备用清单失败：%v", err)
	}
	var m updateManifest
	if err := json.Unmarshal(body, &m); err != nil {
		return cand, errors.New("备用清单无法解析")
	}
	ver := strings.TrimSpace(m.Version)
	if _, ok := parseSemver(ver); !ok {
		return cand, fmt.Errorf("备用清单版本号无效：%s", m.Version)
	}
	exeURL := strings.TrimSpace(m.ExeURL)
	if !strings.HasPrefix(exeURL, "https://") {
		return cand, errors.New("备用清单缺少可用的 exe_url")
	}
	if m.ExeSize <= 0 {
		return cand, errors.New("备用清单缺少有效的 exe_size")
	}
	tag := strings.TrimSpace(m.Tag)
	if tag == "" {
		tag = "v" + ver
	}
	html := strings.TrimSpace(m.HTMLURL)
	if html == "" {
		html = updateReleasesPage
	}
	return updateCandidate{
		Version:   ver,
		Tag:       tag,
		Notes:     strings.TrimSpace(m.Notes),
		HTMLURL:   html,
		AssetName: "UURemoteGuard.exe",
		AssetURL:  exeURL,
		Size:      m.ExeSize,
		Digest:    normalizeDigest(m.ExeSHA256),
		Source:    "manifest",
	}, nil
}

func (a *App) fetchLatestUpdate() (updateCandidate, error) {
	clients := updateFetchClients()
	var lastErr error
	for i, c := range clients {
		cand, err := fetchFromGitHubAPI(c)
		if err == nil {
			return cand, nil
		}
		logf("update-api-attempt-failed idx=%d err=%s", i, compileErrString(err))
		lastErr = err
	}
	for i, c := range clients {
		cand, err := fetchFromManifest(c)
		if err == nil {
			return cand, nil
		}
		logf("update-manifest-attempt-failed idx=%d err=%s", i, compileErrString(err))
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("无可用更新源")
	}
	return updateCandidate{}, lastErr
}

// ---------------------------------------------------------------------------
// State helpers & UI status text
// ---------------------------------------------------------------------------

func (a *App) updateSnapshot() UpdateState {
	a.updMu.Lock()
	defer a.updMu.Unlock()
	return a.upd
}

func (a *App) updSet(fn func(*UpdateState)) {
	a.updMu.Lock()
	fn(&a.upd)
	a.updMu.Unlock()
}

func (a *App) postTrayUpdate(kind uintptr) {
	if a.hwndTray != 0 {
		pPostMessageW.Call(a.hwndTray, WM_APP+11, kind, 0)
	}
}

func (a *App) updateUIInvalidate() {
	if a.hwndMain != 0 && a.mainVisible {
		pInvalidateRect.Call(a.hwndMain, 0, 0)
	}
}

func updateStartDelay() time.Duration {
	if v := os.Getenv("UUG_UPDATE_START_DELAY_MS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return time.Duration(n) * time.Millisecond
		}
	}
	return 6 * time.Second
}

func (a *App) updateStatusForUI() (string, uint32, string, bool) {
	snap := a.updateSnapshot()
	switch snap.Status {
	case "checking":
		return "正在检查 GitHub 上的最新版本…", colTextDim, "检查中…", false
	case "downloading":
		pct := 0
		if snap.Total > 0 {
			pct = int(float64(snap.Done) * 100 / float64(snap.Total))
			if pct > 100 {
				pct = 100
			}
			if pct < 0 {
				pct = 0
			}
		}
		txt := fmt.Sprintf("正在下载 v%s（%d%% · %.1f / %.1f MB）", snap.Latest, pct, float64(snap.Done)/(1<<20), float64(snap.Total)/(1<<20))
		return txt, colBlue, "下载中…", false
	case "ready":
		return fmt.Sprintf("新版本 v%s 已下载完成，点击「立即更新」或等待空闲时自动重启安装", snap.Latest), colGreen, "立即更新", true
	case "applying":
		return fmt.Sprintf("正在安装 v%s 并重启…", snap.Latest), colGreen, "更新中…", false
	case "uptodate":
		return fmt.Sprintf("已是最新版本（v%s）", version.Version), colTextDim, "检查更新", true
	case "error":
		msg := snap.Err
		if msg == "" {
			msg = "未知错误"
		}
		return "更新失败：" + msg, 0xFFFF7478, "重试", true
	default:
		return "尚未检查更新 · 当前版本 v" + version.Version, colTextDim, "检查更新", true
	}
}

// ---------------------------------------------------------------------------
// Check & download worker
// ---------------------------------------------------------------------------

func (a *App) startUpdateCheck(manual bool) {
	if a.exiting {
		return
	}
	if a.updBusy {
		if manual {
			a.setNote("正在检查或下载更新，请稍候…")
		}
		return
	}
	cur := a.updateSnapshot()
	if cur.Status == "applying" {
		return
	}
	if cur.Status == "ready" && cur.TempPath != "" {
		a.requestApplyUpdate()
		return
	}
	a.updBusy = true
	a.updSet(func(u *UpdateState) {
		*u = UpdateState{Status: "checking", Manual: manual, CheckedAt: time.Now()}
	})
	logf("update-check-start manual=%v current=%s", manual, version.Version)
	a.updateUIInvalidate()
	go a.updateWorker(manual)
}

func (a *App) updateWorker(manual bool) {
	cand, err := a.fetchLatestUpdate()
	if err != nil {
		logf("update-check-failed manual=%v err=%s", manual, compileErrString(err))
		a.updSet(func(u *UpdateState) {
			u.Status = "error"
			u.Err = compileErrString(err)
			u.Manual = manual
			u.CheckedAt = time.Now()
		})
		a.postTrayUpdate(2)
		return
	}
	curV, curOK := parseSemver(version.Version)
	latV, _ := parseSemver(cand.Version)
	if curOK && compareSemver(latV, curV) <= 0 {
		logf("update-check-result uptodate current=%s latest=%s source=%s", version.Version, cand.Version, cand.Source)
		a.updSet(func(u *UpdateState) {
			u.Status = "uptodate"
			u.Latest = cand.Version
			u.HTMLURL = cand.HTMLURL
			u.Manual = manual
			u.CheckedAt = time.Now()
			u.Err = ""
		})
		a.postTrayUpdate(1)
		return
	}
	logf("update-available current=%s latest=%s tag=%s asset=%s size=%d digest=%v source=%s",
		version.Version, cand.Version, cand.Tag, cand.AssetName, cand.Size, cand.Digest != "", cand.Source)
	a.updSet(func(u *UpdateState) {
		*u = UpdateState{
			Status: "downloading", Latest: cand.Version, Notes: cand.Notes, HTMLURL: cand.HTMLURL,
			DownloadURL: cand.AssetURL, Digest: cand.Digest, Total: cand.Size, Manual: manual, CheckedAt: time.Now(),
		}
	})
	a.postTrayUpdate(0)

	path, err := a.downloadUpdate(cand)
	if err != nil {
		logf("update-download-failed latest=%s err=%s", cand.Version, compileErrString(err))
		a.updSet(func(u *UpdateState) {
			u.Status = "error"
			u.Err = compileErrString(err)
			u.Manual = manual
			u.TempPath = ""
		})
		a.postTrayUpdate(2)
		return
	}
	logf("update-downloaded version=%s path=%s", cand.Version, path)
	a.updSet(func(u *UpdateState) {
		u.Status = "ready"
		u.TempPath = path
		u.Done = u.Total
	})
	a.postTrayUpdate(1)
}

func (a *App) downloadUpdate(cand updateCandidate) (string, error) {
	dir := filepath.Join(appDataDir(), "updates")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("无法创建更新目录：%v", err)
	}
	final := filepath.Join(dir, "UURemoteGuard-"+safeFileVersion(cand.Version)+".exe")
	part := final + ".part"
	var lastErr error
	for _, pu := range downloadProxyChoices() {
		path, err := a.downloadUpdateVia(cand, final, part, pu)
		if err == nil {
			return path, nil
		}
		lastErr = err
		_ = os.Remove(part)
		logf("update-download-attempt-failed route=%s err=%s", proxyLabel(pu), compileErrString(err))
	}
	if lastErr == nil {
		lastErr = errors.New("下载失败")
	}
	return "", lastErr
}

func (a *App) downloadUpdateVia(cand updateCandidate, final, part string, proxyURL *url.URL) (string, error) {
	_ = os.Remove(part)
	var proxyFn func(*http.Request) (*url.URL, error)
	if proxyURL != nil {
		proxyFn = http.ProxyURL(proxyURL)
	}
	client := newUpdateHTTPClientProxy(12*time.Minute, proxyFn)
	req, err := http.NewRequest(http.MethodGet, cand.AssetURL, nil)
	if err != nil {
		return "", fmt.Errorf("下载地址无效：%v", err)
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "UURemoteGuard/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载失败（%s）", compileErrString(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("下载地址返回 HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(part)
	if err != nil {
		return "", fmt.Errorf("无法写入更新文件：%v", err)
	}
	h := sha256.New()
	buf := make([]byte, 64*1024)
	var done int64
	lastSave := time.Time{}
	lastPost := time.Time{}
	cleanupFail := func(e error) (string, error) {
		_ = f.Close()
		_ = os.Remove(part)
		return "", e
	}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return cleanupFail(fmt.Errorf("写入更新文件失败：%v", werr))
			}
			_, _ = h.Write(buf[:n])
			done += int64(n)
			now := time.Now()
			if now.Sub(lastSave) >= 120*time.Millisecond {
				lastSave = now
				a.updSet(func(u *UpdateState) { u.Done = done })
				if now.Sub(lastPost) >= 100*time.Millisecond {
					lastPost = now
					a.postTrayUpdate(0)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return cleanupFail(fmt.Errorf("下载中断：%s", compileErrString(rerr)))
		}
	}
	if err := f.Sync(); err != nil {
		return cleanupFail(fmt.Errorf("写入更新文件失败：%v", err))
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(part)
		return "", fmt.Errorf("写入更新文件失败：%v", err)
	}
	if cand.Size > 0 && done != cand.Size {
		_ = os.Remove(part)
		return "", fmt.Errorf("下载大小不符（期望 %d 字节，实际 %d 字节）", cand.Size, done)
	}
	if done < 512*1024 {
		_ = os.Remove(part)
		return "", errors.New("下载的更新文件过小，已拒绝安装")
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if cand.Digest != "" && !strings.EqualFold(cand.Digest, sum) {
		_ = os.Remove(part)
		return "", errors.New("SHA-256 校验失败，已拒绝安装（下载可能损坏或被篡改）")
	}
	if cand.Digest == "" {
		logf("update-digest-missing version=%s (verified by PE version resource only)", cand.Version)
	}
	if err := verifyUpdateExe(part, cand.Version); err != nil {
		_ = os.Remove(part)
		return "", err
	}
	_ = os.Remove(final)
	if err := os.Rename(part, final); err != nil {
		if cerr := copyFileExact(part, final); cerr != nil {
			_ = os.Remove(part)
			_ = os.Remove(final)
			return "", fmt.Errorf("保存更新文件失败：%v", cerr)
		}
		_ = os.Remove(part)
	}
	return final, nil
}

// ---------------------------------------------------------------------------
// PE version verification
// ---------------------------------------------------------------------------

var (
	versionDLL               = syscall.NewLazyDLL("version.dll")
	pGetFileVersionInfoSizeW = versionDLL.NewProc("GetFileVersionInfoSizeW")
	pGetFileVersionInfoW     = versionDLL.NewProc("GetFileVersionInfoW")
	pVerQueryValueW          = versionDLL.NewProc("VerQueryValueW")
)

func readExeProductVersion(path string) ([3]int, error) {
	var out [3]int
	f, err := os.Open(path)
	if err != nil {
		return out, fmt.Errorf("无法读取更新文件：%v", err)
	}
	var mz [2]byte
	_, rerr := f.Read(mz[:])
	_ = f.Close()
	if rerr != nil || mz[0] != 'M' || mz[1] != 'Z' {
		return out, errors.New("更新文件不是有效的 Windows 程序")
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return out, errors.New("更新文件路径无效")
	}
	sz, _, _ := pGetFileVersionInfoSizeW.Call(uintptr(unsafe.Pointer(p)), 0)
	if sz == 0 || sz > 1<<20 {
		return out, errors.New("更新文件缺少版本信息，已拒绝安装")
	}
	buf := make([]byte, sz)
	r, _, _ := pGetFileVersionInfoW.Call(uintptr(unsafe.Pointer(p)), 0, sz, uintptr(unsafe.Pointer(&buf[0])))
	if r == 0 {
		return out, errors.New("无法读取更新文件的版本信息")
	}
	sub, _ := syscall.UTF16PtrFromString(`\`)
	var val uintptr
	var n uint32
	r2, _, _ := pVerQueryValueW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(sub)), uintptr(unsafe.Pointer(&val)), uintptr(unsafe.Pointer(&n)))
	if r2 == 0 || val == 0 || n < 52 {
		return out, errors.New("更新文件版本信息无效")
	}
	dw := unsafe.Slice((*uint32)(unsafe.Pointer(val)), 13)
	if dw[0] != 0xFEEF04BD {
		return out, errors.New("更新文件版本签名无效")
	}
	ms := dw[4] // dwProductVersionMS
	ls := dw[5] // dwProductVersionLS
	out[0] = int(ms >> 16)
	out[1] = int(ms & 0xffff)
	out[2] = int(ls >> 16)
	return out, nil
}

func verifyUpdateExe(path, want string) error {
	got, err := readExeProductVersion(path)
	if err != nil {
		return err
	}
	w, ok := parseSemver(want)
	if !ok {
		return fmt.Errorf("目标版本号无效：%s", want)
	}
	if got != w {
		return fmt.Errorf("更新文件版本不匹配（文件为 %d.%d.%d，期望 %d.%d.%d），已拒绝安装", got[0], got[1], got[2], w[0], w[1], w[2])
	}
	return nil
}

// ---------------------------------------------------------------------------
// Applying the update
// ---------------------------------------------------------------------------

// Take a snapshot for UUG_UPDATE_NO_APPLY etc. via canApplyUpdateNow:
// never restart while a remote session is active (this PC controlled or
// controlling another PC) or while any alert/demo overlay is on screen.
func (a *App) canApplyUpdateNow() bool {
	return !a.exiting && !a.mon.Controlled && !a.mon.Controlling && !a.alert.Active
}

func (a *App) onUpdateEvent(kind int) {
	switch kind {
	case 0:
		a.updateUIInvalidate()
	case 1:
		a.updBusy = false
		snap := a.updateSnapshot()
		a.updateUIInvalidate()
		switch snap.Status {
		case "ready":
			logf("update-ready latest=%s manual=%v", snap.Latest, snap.Manual)
			a.trayBalloon("发现新版本 v"+snap.Latest, "更新已下载完成，空闲时将自动重启并安装")
			a.maybeApplyUpdate()
		case "uptodate":
			if snap.Manual {
				a.setNote("当前已是最新版本 v" + version.Version)
			}
		}
	case 2:
		a.updBusy = false
		snap := a.updateSnapshot()
		a.updateUIInvalidate()
		if snap.Manual && snap.Err != "" {
			a.setNote("检查更新失败：" + snap.Err)
		}
	case 3:
		a.applyPendingUpdate()
	}
}

func (a *App) maybeApplyUpdate() {
	if a.exiting {
		return
	}
	snap := a.updateSnapshot()
	if snap.Status != "ready" || snap.TempPath == "" {
		return
	}
	if os.Getenv("UUG_UPDATE_NO_APPLY") == "1" {
		return
	}
	if !a.canApplyUpdateNow() {
		return // housekeeping retries after the current remote session/alert ends
	}
	a.updSet(func(u *UpdateState) { u.Status = "applying"; u.Err = "" })
	logf("update-applying version=%s", snap.Latest)
	a.updateUIInvalidate()
	time.AfterFunc(700*time.Millisecond, func() {
		if a.hwndTray != 0 {
			pPostMessageW.Call(a.hwndTray, WM_APP+11, 3, 0)
		}
	})
}

func (a *App) requestApplyUpdate() {
	snap := a.updateSnapshot()
	if snap.Status != "ready" || snap.TempPath == "" {
		return
	}
	if a.canApplyUpdateNow() {
		a.maybeApplyUpdate()
	} else {
		a.setNote("当前正在远控或显示提醒，将在结束后自动更新")
	}
}

func (a *App) applyPendingUpdate() {
	snap := a.updateSnapshot()
	if snap.Status != "applying" {
		return
	}
	if !a.canApplyUpdateNow() {
		a.updSet(func(u *UpdateState) { u.Status = "ready" })
		logf("update-apply-deferred")
		a.updateUIInvalidate()
		return
	}
	from := version.Version
	if err := a.selfReplaceAndRelaunch(snap.TempPath); err != nil {
		logf("update-apply-failed err=%s", compileErrString(err))
		msg := compileErrString(err)
		a.updSet(func(u *UpdateState) { u.Status = "error"; u.Err = msg; u.Manual = true; u.TempPath = "" })
		a.updateUIInvalidate()
		a.setNote("更新失败：" + msg)
		a.trayBalloon("自动更新失败", msg)
		return
	}
	logf("update-applied from=%s to=%s", from, snap.Latest)
	a.quitApp()
}

func copyFileExact(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

func (a *App) selfReplaceAndRelaunch(newExe string) error {
	if _, err := os.Stat(newExe); err != nil {
		return fmt.Errorf("更新文件不存在：%v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位当前程序：%v", err)
	}
	if resolved, e := filepath.EvalSymlinks(exe); e == nil {
		exe = resolved
	}
	old := exe + ".old"
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return fmt.Errorf("无法替换正在运行的程序（目录可能不可写，请用安装包覆盖安装）：%v", err)
	}
	restore := func() {
		_ = os.Remove(exe)
		_ = os.Rename(old, exe)
	}
	if err := os.Rename(newExe, exe); err != nil {
		// Different volume or sharing violation: copy instead.
		if cerr := copyFileExact(newExe, exe); cerr != nil {
			restore()
			return fmt.Errorf("写入新版本失败：%v", cerr)
		}
		_ = os.Remove(newExe)
	}
	// Release the single-instance mutex so the new process can initialize.
	if a.singleMutex != 0 {
		pCloseHandle.Call(a.singleMutex)
		a.singleMutex = 0
	}
	args := os.Args[1:]
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		restore()
		if m, _, _ := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16p(`Local\UURemoteGuard_Win_SingleInstance`)))); m != 0 {
			a.singleMutex = m
		}
		return fmt.Errorf("启动新版本失败：%v", err)
	}
	return nil
}

// initUpdateCleanup remembers a leftover <exe>.old backup from a previous
// self-update so housekeeping can remove it once the old process exits.
func (a *App) initUpdateCleanup() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, e := filepath.EvalSymlinks(exe); e == nil {
		exe = resolved
	}
	old := exe + ".old"
	if _, err := os.Stat(old); err == nil {
		a.oldExeCleanup = old
	}
}

// updateHousekeeping runs on the UI thread every 200ms with the rest of
// housekeeping: cleans the old exe backup, retries deferred apply and triggers
// the periodic automatic check.
func (a *App) updateHousekeeping(now time.Time) {
	if a.oldExeCleanup != "" {
		if err := os.Remove(a.oldExeCleanup); err == nil || os.IsNotExist(err) {
			a.oldExeCleanup = ""
		}
	}
	if a.exiting {
		return
	}
	snap := a.updateSnapshot()
	if snap.Status == "ready" {
		a.maybeApplyUpdate()
		return
	}
	if snap.Status == "applying" || a.updBusy {
		return
	}
	if !a.cfg.AutoUpdate {
		return
	}
	if a.updNextAutoCheck.IsZero() {
		a.updNextAutoCheck = now.Add(updateStartDelay())
		return
	}
	if now.Before(a.updNextAutoCheck) {
		return
	}
	a.updNextAutoCheck = now.Add(updateInterval)
	a.startUpdateCheck(false)
}

// trayBalloon shows a non-modal tray notification (best effort).
func (a *App) trayBalloon(title, body string) {
	if a.hwndTray == 0 || !a.trayAdded {
		return
	}
	var nid notifyIconDataW
	a.fillNid(&nid, NIF_INFO|NIF_ICON|NIF_TIP, a.trayIcons[0], "被控守卫")
	nid.dwInfoFlags = 0x00000001 // NIIF_INFO
	copyUTF16(nid.szInfoTitle[:], title)
	copyUTF16(nid.szInfo[:], body)
	pShell_NotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(&nid)))
}
