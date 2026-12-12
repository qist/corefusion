package proxy

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"corefusion/internal/runtime/healthcheck"
	"corefusion/internal/runtime/process"
	"corefusion/internal/util/safepath"

	"corefusion/internal/model/entity"
	systemSvc "corefusion/internal/service/system"
	"corefusion/internal/store/repository"
	"corefusion/pkg/netutil"
)

// notifyProxyCrash 把代理进程（Caddy/Nginx）崩溃接到 admin 模板「核心进程异常告警」
// （未启用时 NotifyTemplate 静默 no-op，与核心进程崩溃通知共用同一模板）。
func notifyProxyCrash(core string, attempt, maxRestarts int) {
	go systemSvc.NotifyTemplate(context.Background(), "核心进程异常告警", map[string]string{
		"core":     core,
		"restarts": fmt.Sprintf("%d", attempt),
		"max":      fmt.Sprintf("%d", maxRestarts),
		"time":     time.Now().Format("2006-01-02 15:04:05"),
	})
}

// ProxyGuardianConfig holds persisted guardian settings for a proxy.
type ProxyGuardianConfig struct {
	AutoStart   bool
	AutoRestart bool
	MaxRestarts int
}

// ProxyType represents the type of reverse proxy.
type ProxyType string

const (
	ProxyNginx ProxyType = "nginx"
	ProxyCaddy ProxyType = "caddy"
)

// ProxyInfo contains information about a proxy installation.
type ProxyInfo struct {
	Type       ProxyType `json:"type"`
	Name       string    `json:"name"`
	Installed  bool      `json:"installed"`
	Version    string    `json:"version"`
	Path       string    `json:"path"`
	ConfigPath string    `json:"config_path"`
	Status     string    `json:"status"`
	Managed    bool      `json:"managed"`
	// Capabilities 是代理二进制的可选编译能力（nginx: stream_pp_var 等），
	// 前端据此判断能否在同一个 443 上按域名分别发/不发 PROXY Protocol。
	Capabilities []string `json:"capabilities,omitempty"`
}

// SettingStore provides access to system settings.
type SettingStore interface {
	GetByKey(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
}

// CrashLogInserter inserts crash log records. Implemented by repository.CrashLogRepository.
type CrashLogInserter interface {
	InsertCrashLog(ctx context.Context, proxyType string, attempt, maxRestarts int)
}

// SetCrashLogRepo sets the crash log repository for recording proxy crash events.
func (m *Manager) SetCrashLogRepo(repo CrashLogInserter) {
	m.crashLogRepo = repo
}

// Manager handles proxy program management.
type Manager struct {
	dataDir      string
	binDir       string
	configDir    string
	siteRepo     *repository.ProxySiteRepository
	settingStore SettingStore
	crashLogRepo CrashLogInserter
	// Config generators (set by router to use new separated managers)
	caddyConfigGen func(ctx context.Context) (string, error)
	nginxConfigGen func(ctx context.Context) (string, error)
	// onProxyInstalled is called after a proxy binary is installed/updated.
	// Used to re-sync WAF configs from DB so user customizations survive
	// the tar.gz overwrite during nginx reinstall.
	onProxyInstalled func(ctx context.Context, proxyType string)
	// siteCountFn 返回某代理（caddy/nginx）已启用的站点数：开机自启时用于判断
	// 「谁才是真正配置过的代理」，两者共用 80/443 只能启动一个。
	siteCountFn func(ctx context.Context, proxyType string) (int, error)
	// Stdout log broker for real-time log viewing
	logBrokers map[ProxyType]*LogBroker
	// Process guardian for auto-restart on crash (shared healthcheck)
	guardians map[ProxyType]*healthcheck.Guardian
	// Tracked PIDs for precise process killing (avoids pkill -f killing wrong processes)
	processPIDs map[ProxyType]int
	// restarting marks a proxy type that is currently undergoing an async
	// restart (RestartProxy). While true, StartProxy called from an external
	// caller (e.g. the HTTP handler) will be skipped to prevent starting a
	// duplicate process.
	restarting map[ProxyType]bool
	// mu protects logBrokers, guardians, processPIDs and restarting from
	// concurrent access (StartProxy can be called from Guardian's crash-recovery
	// goroutine)
	mu sync.Mutex
}

// 节点归属（serverID / isLocal）一律由调用方**按参数**传入，manager 不再保存
// 每请求可变的共享状态：handlers 是按请求改状态的，共享单例在并发访问不同节点时
// 会互相覆盖，把 A 节点的状态串到 B 节点的请求上。

// SetCaddyConfigGen sets the Caddy config generator function.
func (m *Manager) SetCaddyConfigGen(fn func(ctx context.Context) (string, error)) {
	m.caddyConfigGen = fn
}

// SetNginxConfigGen sets the Nginx config generator function.
func (m *Manager) SetNginxConfigGen(fn func(ctx context.Context) (string, error)) {
	m.nginxConfigGen = fn
}

// GenerateProxyConfig 用已注入的生成器重新生成指定代理的完整配置。
//
// 用途：入站配置变化（REALITY 的 serverNames 改了）后，把派生出来的 SNI 转发
// 规则立刻落到 nginx/caddy 配置里，不需要用户再去「代理」页手工保存一次。
func (m *Manager) GenerateProxyConfig(ctx context.Context, proxyType ProxyType) (string, error) {
	switch proxyType {
	case ProxyNginx:
		if m.nginxConfigGen != nil {
			return m.nginxConfigGen(ctx)
		}
	case ProxyCaddy:
		if m.caddyConfigGen != nil {
			return m.caddyConfigGen(ctx)
		}
	}
	return "", fmt.Errorf("proxy %s config generator not configured", proxyType)
}

// SetOnProxyInstalled sets a callback invoked after a proxy binary install.
// The router wires this to WAF service LandRulesForServer so that user's
// custom WAF config (stored in DB) overwrites the tar.gz default config.lua.
func (m *Manager) SetOnProxyInstalled(fn func(ctx context.Context, proxyType string)) {
	m.onProxyInstalled = fn
}

// getNginxAccessLogPath returns the nginx access log path from settings.
func (m *Manager) getNginxAccessLogPath() string {
	if m.settingStore == nil {
		return filepath.Join(m.dataDir, "logs", "access.log")
	}
	v, err := m.settingStore.GetByKey(context.Background(), "proxy.nginx_settings")
	if err != nil || v == "" {
		return filepath.Join(m.dataDir, "logs", "access.log")
	}
	var settings struct {
		AccessLog     bool   `json:"access_log"`
		AccessLogPath string `json:"access_log_path"`
	}
	if json.Unmarshal([]byte(v), &settings) == nil && settings.AccessLog && settings.AccessLogPath != "" {
		if filepath.IsAbs(settings.AccessLogPath) {
			return settings.AccessLogPath
		}
		return filepath.Join(m.dataDir, settings.AccessLogPath)
	}
	return filepath.Join(m.dataDir, "logs", "access.log")
}

// getNginxStdoutAccessLogPath 返回 nginx stdout 模式的真实访问日志文件
// （旧版本是 -> /dev/stdout 软链，面板重启后既读不到也写不进）。
func (m *Manager) getNginxStdoutAccessLogPath() string {
	return filepath.Join(m.dataDir, "logs", "stdout_access.log")
}

// getCaddyAccessLogPath 返回 caddy 统一访问日志文件（file/stdout 模式共用）。
func (m *Manager) getCaddyAccessLogPath() string {
	return filepath.Join(m.dataDir, "logs", "caddy_access.log")
}

// proxyAccessLogPath 返回某个代理在当前日志模式下应被 tail 的访问日志；
// off 模式返回空串（不采集）。标准输出模式已下线，file 模式一律走各自的真实文件。
func (m *Manager) proxyAccessLogPath(proxyType ProxyType, logMode string) string {
	if logMode == "off" {
		return ""
	}
	switch proxyType {
	case ProxyNginx:
		return m.getNginxAccessLogPath()
	case ProxyCaddy:
		return m.getCaddyAccessLogPath()
	}
	return ""
}

// normalizeProxyLogMode 归一化代理日志输出模式。
// 标准输出模式已下线：代理一律写真实文件、由 LogBroker tail 采集，
// 历史配置里的 stdout 统一按 file 处理，只保留 file / off。
func normalizeProxyLogMode(mode string) string {
	if mode == "off" {
		return "off"
	}
	return "file"
}

// getProxyLogMode 读取某个代理的日志输出模式（默认 file）。
func (m *Manager) getProxyLogMode(proxyType ProxyType) string {
	logMode := "file"
	if m.settingStore == nil {
		return logMode
	}
	v, err := m.settingStore.GetByKey(context.Background(), "proxy.log_output_config")
	if err != nil || v == "" {
		return logMode
	}
	var cfg struct {
		Nginx struct {
			Mode string `json:"mode"`
		} `json:"nginx"`
		Caddy struct {
			Mode string `json:"mode"`
		} `json:"caddy"`
	}
	if json.Unmarshal([]byte(v), &cfg) != nil {
		return logMode
	}
	switch proxyType {
	case ProxyNginx:
		if cfg.Nginx.Mode != "" {
			logMode = cfg.Nginx.Mode
		}
	case ProxyCaddy:
		if cfg.Caddy.Mode != "" {
			logMode = cfg.Caddy.Mode
		}
	}
	return normalizeProxyLogMode(logMode)
}

// isLegacyStdoutPipeProxy 判断运行中的代理是否仍使用旧版 stdout 管道/软链日志：
// 这类进程的日志 fd 已绑在旧父进程的管道/软链上，必须重启一次才能切到真实文件；
// 切换之后再次重启面板就可以正常接管，无需再重启代理。
func (m *Manager) isLegacyStdoutPipeProxy(proxyType ProxyType) bool {
	switch proxyType {
	case ProxyNginx:
		if fi, err := os.Lstat(m.getNginxStdoutAccessLogPath()); err == nil {
			return fi.Mode()&os.ModeSymlink != 0
		}
		return false
	case ProxyCaddy:
		data, err := os.ReadFile(filepath.Join(m.configDir, "Caddyfile"))
		if err != nil {
			return false
		}
		return strings.Contains(string(data), "output stdout")
	}
	return false
}

// proxyTimezone 返回注入给代理进程的 TZ 值：优先面板设置「时区」(panel.timezone)，
// 回退到面板进程自身的 TZ 环境变量；两者都没有时返回空串（调用方不做覆盖，
// 让子进程沿用系统默认时区）。
func (m *Manager) proxyTimezone(ctx context.Context) string {
	if m.settingStore != nil {
		if v, err := m.settingStore.GetByKey(ctx, "panel.timezone"); err == nil {
			if tz := strings.TrimSpace(v); tz != "" {
				return tz
			}
		}
	}
	return strings.TrimSpace(os.Getenv("TZ"))
}

// GetLogBroker returns the log broker for a proxy type, or nil if not running.
func (m *Manager) GetLogBroker(proxyType ProxyType) *LogBroker {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.logBrokers == nil {
		return nil
	}
	return m.logBrokers[proxyType]
}

// githubAccelDomain reads the active GitHub acceleration domain from settings.
func (m *Manager) githubAccelDomain() string {
	if m.settingStore == nil {
		return ""
	}
	val, err := m.settingStore.GetByKey(context.Background(), "github.acceleration")
	if err != nil || val == "" {
		return ""
	}
	var cfg struct {
		Enabled bool `json:"enabled"`
		Domains []struct {
			URL     string `json:"url"`
			Enabled bool   `json:"enabled"`
		} `json:"domains"`
	}
	if json.Unmarshal([]byte(val), &cfg) != nil || !cfg.Enabled {
		return ""
	}
	for _, d := range cfg.Domains {
		if d.Enabled && d.URL != "" {
			return d.URL
		}
	}
	return ""
}

// githubProxyURL reads the optional HTTP/SOCKS proxy URL from the GitHub
// acceleration settings. Returns "" when unset.
func (m *Manager) githubProxyURL() string {
	if m.settingStore == nil {
		return ""
	}
	val, err := m.settingStore.GetByKey(context.Background(), "github.acceleration")
	if err != nil || val == "" {
		return ""
	}
	var cfg struct {
		ProxyURL string `json:"proxy_url"`
	}
	if json.Unmarshal([]byte(val), &cfg) != nil {
		return ""
	}
	return cfg.ProxyURL
}

// githubHTTPClient creates an HTTP client with GitHub acceleration and proxy.
func (m *Manager) githubHTTPClient(timeout time.Duration) *http.Client {
	return netutil.GitHubHTTPClientWithProxy(timeout, m.githubAccelDomain(), m.githubProxyURL())
}

// lookupNginxUser returns the UID and GID of the nginx user.
func lookupNginxUser() (int, int, error) {
	u, err := user.Lookup("nginx")
	if err != nil {
		return 0, 0, err
	}
	uid := 0
	gid := 0
	fmt.Sscanf(u.Uid, "%d", &uid)
	fmt.Sscanf(u.Gid, "%d", &gid)
	return uid, gid, nil
}

// NewManager creates a new proxy manager.
func NewManager(dataDir string, siteRepo *repository.ProxySiteRepository, settingStore SettingStore) *Manager {
	absDir := dataDir
	if !filepath.IsAbs(dataDir) {
		if abs, err := filepath.Abs(dataDir); err == nil {
			absDir = abs
		}
	}
	return &Manager{
		dataDir:      absDir,
		binDir:       filepath.Join(absDir, "binaries", "proxy"),
		configDir:    filepath.Join(absDir, "proxy"),
		siteRepo:     siteRepo,
		settingStore: settingStore,
		logBrokers:   make(map[ProxyType]*LogBroker),
		guardians:    make(map[ProxyType]*healthcheck.Guardian),
		processPIDs:  make(map[ProxyType]int),
		restarting:   make(map[ProxyType]bool),
	}
}

// proxyProcessName returns the binary base name used for precise process
// detection. For managed binaries this is the platform-specific name (e.g.
// "caddy-linux-amd64"), which avoids false positives from pgrep -f matching
// unrelated processes that merely contain "caddy" in their path. For
// system-installed binaries it returns the short name (e.g. "caddy").
func (m *Manager) proxyProcessName(proxyType ProxyType) string {
	name := string(proxyType)
	path, _, _ := m.detectBinary(name)
	if path != "" {
		return filepath.Base(path)
	}
	return name
}

// DetectProxy checks if a proxy is installed and returns its info.
func (m *Manager) DetectProxy(proxyType ProxyType) *ProxyInfo {
	info := &ProxyInfo{
		Type: proxyType,
		Name: string(proxyType),
	}

	switch proxyType {
	case ProxyNginx:
		info.Name = "Nginx"
		info.ConfigPath = m.toRelative(filepath.Join(m.configDir, "nginx.conf"))
		path, version, managed := m.detectBinary("nginx")
		info.Path = m.toRelative(path)
		info.Version = version
		info.Installed = path != ""
		info.Managed = managed
		info.Status = m.getProcessStatus(m.proxyProcessName(ProxyNginx))
	case ProxyCaddy:
		info.Name = "Caddy"
		info.ConfigPath = m.toRelative(filepath.Join(m.configDir, "Caddyfile"))
		path, version, managed := m.detectBinary("caddy")
		info.Path = m.toRelative(path)
		info.Version = version
		info.Installed = path != ""
		info.Managed = managed
		info.Status = m.getProcessStatus(m.proxyProcessName(ProxyCaddy))
	}

	return info
}

// toRelative converts an absolute path to relative from dataDir.
func (m *Manager) toRelative(path string) string {
	if path == "" {
		return path
	}
	if rel, err := filepath.Rel(m.dataDir, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return path
}

// detectBinary finds a binary, checking managed dir first, then system paths.
func (m *Manager) detectBinary(name string) (path, version string, managed bool) {
	managedPath := filepath.Join(m.binDir, m.binaryName(name))
	if _, err := os.Stat(managedPath); err == nil {
		return managedPath, m.getVersion(managedPath), true
	}

	for _, p := range m.systemPaths(name) {
		if _, err := os.Stat(p); err == nil {
			return p, m.getVersion(p), false
		}
	}

	if p, err := exec.LookPath(name); err == nil {
		return p, m.getVersion(p), false
	}

	return "", "", false
}

func (m *Manager) binaryName(name string) string {
	if runtime.GOOS == "windows" {
		return name + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".exe"
	}
	return name + "-" + runtime.GOOS + "-" + runtime.GOARCH
}

func (m *Manager) systemPaths(name string) []string {
	switch runtime.GOOS {
	case "linux":
		return []string{
			"/usr/sbin/" + name, "/usr/bin/" + name,
			"/usr/local/bin/" + name, "/usr/local/sbin/" + name,
		}
	case "darwin":
		return []string{"/usr/local/bin/" + name, "/opt/homebrew/bin/" + name}
	case "windows":
		exe := name + ".exe"
		return []string{
			filepath.Join(os.Getenv("ProgramFiles"), name, exe),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), name, exe),
		}
	}
	return nil
}

func (m *Manager) getVersion(path string) string {
	for _, flag := range []string{"version", "-v", "--version"} {
		cmd := exec.Command(path, flag)
		// Use separate stdout/stderr buffers because nginx writes its version
		// to stderr (not stdout), while caddy writes to stdout but may emit
		// JSON-formatted warning logs on stderr when HOME/XDG_CONFIG_HOME are
		// unset (common in systemd service environments).
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err != nil {
			continue
		}
		// Combine stdout and stderr, then let parseProxyVersion find the
		// version line among any JSON log noise.
		raw := stdout.String()
		if strings.TrimSpace(raw) == "" {
			raw = stderr.String()
		} else if strings.TrimSpace(stderr.String()) != "" {
			// Prepend stderr in case stdout only has log output (unlikely
			// but keeps the search robust).
			raw = raw + "\n" + stderr.String()
		}
		v := parseProxyVersion(raw)
		if v != "" {
			return v
		}
	}
	return "unknown"
}

// parseProxyVersion extracts a clean version string from proxy version output.
//
// nginx -v stderr:  "nginx version: nginx/1.24.0"
// caddy version:    "v2.11.4 h1:XKxkMTgNSizEvKG6QHue6cAsFOteU2qA61w2tKkCWi0="
//
// In systemd service environments, caddy may also emit JSON log warnings on
// stderr (zerolog format), e.g.:
//
//	{"level":"warn","ts":...,"msg":"unable to determine directory ..."}
//
// These lines must be skipped to find the actual version line.
func parseProxyVersion(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	// Scan lines, skip JSON log lines and empty lines, find the version line.
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Skip JSON log lines (caddy zerolog output starts with '{')
		if line[0] == '{' {
			continue
		}

		// nginx: "nginx version: nginx/1.24.0" → "1.24.0"
		if strings.HasPrefix(line, "nginx version:") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "nginx version:"))
			if idx := strings.Index(rest, "/"); idx >= 0 {
				return rest[idx+1:]
			}
			return rest
		}

		// caddy: "v2.11.4 h1:hash..." → "v2.11.4" (take first token)
		if idx := strings.Index(line, " "); idx > 0 {
			return line[:idx]
		}

		// Single-token line — return as-is with length guard.
		if len(line) > 40 {
			line = line[:40]
		}
		return line
	}
	return ""
}

func (m *Manager) getProcessStatus(name string) string {
	switch runtime.GOOS {
	case "windows":
		cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq "+name+".exe", "/NH")
		out, err := cmd.Output()
		if err == nil && strings.Contains(string(out), name+".exe") {
			return "running"
		}
		return "stopped"
	default:
		cmd := exec.Command("pgrep", "-f", name)
		out, err := cmd.Output()
		if err != nil {
			return "stopped"
		}
		for _, pidStr := range strings.Fields(strings.TrimSpace(string(out))) {
			statPath := fmt.Sprintf("/proc/%s/stat", pidStr)
			data, err := os.ReadFile(statPath)
			if err != nil {
				continue
			}
			str := string(data)
			if idx := strings.LastIndex(str, ")"); idx >= 0 && idx+2 < len(str) {
				state := str[idx+2 : idx+3]
				if state != "Z" {
					return "running"
				}
			}
		}
		return "stopped"
	}
}

// GenerateConfig assembles the full Caddyfile from all enabled caddy sites.
// serverID/isLocal 本次调用的目标节点（不再读共享状态）。
func (m *Manager) GenerateConfig(ctx context.Context, serverID int64, isLocal bool) (string, error) {
	sites, err := m.siteRepo.ListEnabledByType(ctx, serverID, "caddy")
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	var httpSites []entity.ProxySite
	var l4Sites []entity.ProxySite
	sniByPort := make(map[string][]entity.ProxySite) // port -> SNI sites

	// Separate L4/SNI sites from HTTP sites
	for _, site := range sites {
		if site.Template == "sni" {
			port := site.Path
			if port == "" {
				port = "443"
			}
			sniByPort[port] = append(sniByPort[port], site)
		} else if site.Template == "l4" {
			l4Sites = append(l4Sites, site)
		} else {
			// portal_forward: only valid on the panel node (isLocal). Remote
			// nodes have no panel process, so skip generating it for them.
			if site.Template == "portal_forward" {
				if !isLocal {
					continue
				}
				site.Upstream = m.portalAddr(ctx)
				// If portal has a dedicated port, no path needed (whole domain forwards).
				// If portal shares the panel port, use /p path.
				if site.Path == "" {
					portalPort := ""
					if m.settingStore != nil {
						if v, err := m.settingStore.GetByKey(ctx, "panel.portal_port"); err == nil {
							portalPort = strings.TrimSpace(v)
						}
					}
					listenPort := ""
					if m.settingStore != nil {
						if v, err := m.settingStore.GetByKey(ctx, "panel.listen_port"); err == nil {
							listenPort = strings.TrimSpace(v)
						}
					}
					// 空 / 0 / 与面板同端口 → 共用主端口，需要 /p；只有真正的独立端口才直通根路径。
					if portalPort == "" || portalPort == "0" || portalPort == listenPort {
						site.Path = "/p"
					}
				}
				// 这里曾有一个 else-if 判断 subscription_forward 的分支：它嵌在
				// portal_forward 判断之内，条件恒为假，是不可达死代码，已删除。
				// （该方法已无生产调用路径：生成职责由 CaddyManager/NginxManager 承担，
				//   仅在 caddyConfigGen==nil 的兜底分支可达。）
			}
			httpSites = append(httpSites, site)
		}
	}

	hasL4 := len(l4Sites) > 0 || len(sniByPort) > 0

	// Check if any SNI/L4 site has proxy_protocol enabled
	needPP := false
	for _, site := range l4Sites {
		if site.ProxyProtocol {
			needPP = true
			break
		}
	}
	if !needPP {
		for _, sites := range sniByPort {
			for _, site := range sites {
				if site.ProxyProtocol {
					needPP = true
					break
				}
			}
			if needPP {
				break
			}
		}
	}

	// Global options block (includes layer4 if needed)
	sb.WriteString("{\n")
	sb.WriteString("\tauto_https off\n")
	if needPP {
		sb.WriteString("\n\tservers {\n")
		sb.WriteString("\t\tlistener_wrappers {\n")
		sb.WriteString("\t\t\tproxy_protocol {\n")
		sb.WriteString("\t\t\t\tallow 127.0.0.0/8\n")
		sb.WriteString("\t\t\t\tallow 10.0.0.0/8\n")
		sb.WriteString("\t\t\t\tallow 172.16.0.0/12\n")
		sb.WriteString("\t\t\t\tallow 192.168.0.0/16\n")
		sb.WriteString("\t\t\t\tfallback_policy ignore\n")
		sb.WriteString("\t\t\t}\n")
		sb.WriteString("\t\t\ttls\n")
		sb.WriteString("\t\t}\n")
		sb.WriteString("\t\tprotocols h1 h2\n")
		sb.WriteString("\t}\n")
	} else if hasL4 {
		sb.WriteString("\n\tservers {\n")
		sb.WriteString("\t\tprotocols h1 h2\n")
		sb.WriteString("\t}\n")
	}
	// Log configuration - 只看本节点的日志模式，缺失用默认 file
	caddyLogMode := "file"
	if m.settingStore != nil {
		logKey := "proxy.log_output_config"
		if serverID > 1 {
			logKey = fmt.Sprintf("%s.%d", logKey, serverID)
		}
		v, err := m.settingStore.GetByKey(ctx, logKey)
		if err == nil && v != "" {
			var cfg struct {
				Caddy struct {
					Mode string `json:"mode"`
				} `json:"caddy"`
			}
			if json.Unmarshal([]byte(v), &cfg) == nil && cfg.Caddy.Mode != "" {
				caddyLogMode = cfg.Caddy.Mode
			}
		}
	}
	// Global named logger: all sites share a single access log file.
	switch caddyLogMode {
	case "off":
		// no global logger
	default: // "file"（stdout 已下线，统一落真实文件）
		sb.WriteString("\n\tlog default {\n")
		sb.WriteString("\t\toutput file logs/caddy_access.log\n")
		sb.WriteString("\t\tformat json\n")
		sb.WriteString("\t}\n")
	}
	if hasL4 {
		sb.WriteString("\n\tlayer4 {\n")
		// L4 sites - each is its own block
		for _, site := range l4Sites {
			block := m.generateL4Block(&site)
			for _, line := range strings.Split(strings.TrimRight(block, "\n"), "\n") {
				sb.WriteString("\t\t" + line + "\n")
			}
		}
		// SNI sites - grouped by port, matchers first then fallback at end
		for port, sniSites := range sniByPort {
			localPort := sniSites[0].LocalPort
			if localPort == "" {
				localPort = "8443"
			}
			sb.WriteString(fmt.Sprintf("\t\t:%s {\n", port))
			// Collect fallback rules and matcher rules separately
			var fallbackTarget string
			var fallbackPP bool
			for _, site := range sniSites {
				domain := site.Domain
				target := site.SNITarget
				if target == "" {
					target = site.Upstream
				}
				if target == "" {
					target = "127.0.0.1:443"
				}
				// "fallback" domain = catch-all rule (no SNI matcher)
				if domain == "fallback" || domain == "" {
					fallbackTarget = target
					fallbackPP = site.ProxyProtocol
					continue
				}
				matcher := strings.ReplaceAll(domain, ".", "_")
				matcher = strings.ReplaceAll(matcher, "*", "wildcard")
				sb.WriteString(fmt.Sprintf("\t\t\t# SNI: %s -> %s\n", domain, target))
				sb.WriteString(fmt.Sprintf("\t\t\t@%s tls sni %s\n", matcher, domain))
				sb.WriteString(fmt.Sprintf("\t\t\troute @%s {\n", matcher))
				if site.ProxyProtocol {
					sb.WriteString(fmt.Sprintf("\t\t\t\tproxy %s {\n", target))
					sb.WriteString("\t\t\t\t\tproxy_protocol v2\n")
					sb.WriteString("\t\t\t\t}\n")
				} else {
					sb.WriteString(fmt.Sprintf("\t\t\t\tproxy %s\n", target))
				}
				sb.WriteString("\t\t\t}\n")
			}
			// Fallback route at the end - no SNI matcher, catches all unmatched
			if fallbackTarget == "" {
				fallbackTarget = fmt.Sprintf("127.0.0.1:%s", localPort)
			}
			sb.WriteString(fmt.Sprintf("\t\t\t# fallback -> %s\n", fallbackTarget))
			sb.WriteString("\t\t\troute {\n")
			if fallbackPP {
				sb.WriteString(fmt.Sprintf("\t\t\t\tproxy %s {\n", fallbackTarget))
				sb.WriteString("\t\t\t\t\tproxy_protocol v2\n")
				sb.WriteString("\t\t\t\t}\n")
			} else {
				sb.WriteString(fmt.Sprintf("\t\t\t\tproxy %s\n", fallbackTarget))
			}
			sb.WriteString("\t\t\t}\n")
			sb.WriteString("\t\t}\n")
		}
		sb.WriteString("\t}\n")
	}
	sb.WriteString("}\n\n")

	if len(httpSites) == 0 && !hasL4 {
		sb.WriteString(":80 {\n")
		if isLocal {
			sb.WriteString("\t# ACME HTTP-01 challenge support\n")
			sb.WriteString("\t@acme path /.well-known/acme-challenge/*\n")
			sb.WriteString("\thandle @acme {\n")
			sb.WriteString(fmt.Sprintf("\t\treverse_proxy %s\n", m.panelAddr(ctx)))
			sb.WriteString("\t}\n")
		}
		sb.WriteString("\trespond \"CoreFusion\" 200\n")
		sb.WriteString("}\n")
		return sb.String(), nil
	}

	// Group HTTP sites by domain — 键归一化 + 排序，保证生成结果确定
	domainSites := make(map[string][]entity.ProxySite)
	domainOrder := make([]string, 0)
	for _, site := range httpSites {
		key := normalizeGroupDomain(site.Domain)
		if _, ok := domainSites[key]; !ok {
			domainOrder = append(domainOrder, key)
		}
		domainSites[key] = append(domainSites[key], site)
	}
	sort.Strings(domainOrder)

	for _, domain := range domainOrder {
		siteList := domainSites[domain]
		// Check if this domain has TLS certificates
		hasCert := false
		for _, site := range siteList {
			if site.CertPath != "" && site.KeyPath != "" {
				hasCert = true
				break
			}
		}
		// When layer4 is active, non-TLS sites must use :80 to avoid
		// conflicting with layer4's :443 listener (SO_REUSEPORT causes
		// ~50% of connections to bypass layer4 and return empty responses).
		// Skip domains that already specify a port (e.g. ":80", "0.0.0.0:8080").
		siteAddr := domain
		if hasL4 && !hasCert && !strings.HasPrefix(domain, ":") {
			siteAddr = domain + ":80"
		}
		sb.WriteString(fmt.Sprintf("# %s\n", domain))
		sb.WriteString(fmt.Sprintf("%s {\n", siteAddr))

		// TLS from first site that has it
		for _, site := range siteList {
			if site.CertPath != "" && site.KeyPath != "" {
				sb.WriteString(fmt.Sprintf("\ttls %s %s\n", stripDataDirPrefix(site.CertPath, m.dataDir), stripDataDirPrefix(site.KeyPath, m.dataDir)))
				break
			}
		}

		// ACME HTTP-01 challenge support (local node only)
		if isLocal {
			sb.WriteString("\t# ACME HTTP-01 challenge support\n")
			sb.WriteString("\t@acme path /.well-known/acme-challenge/*\n")
			sb.WriteString("\thandle @acme {\n")
			sb.WriteString(fmt.Sprintf("\t\treverse_proxy %s\n", m.panelAddr(ctx)))
			sb.WriteString("\t}\n")
		}

		// Path-based routing（去重：同域名同 location 仅保留第一个）
		seenLoc := make(map[string]bool)
		for _, site := range siteList {
			loc := normalizeLocationPath(site.Path)
			if seenLoc[loc] {
				log.Printf("[ProxyManager] %s: duplicate location %q (id=%d) skipped", domain, loc, site.ID)
				continue
			}
			seenLoc[loc] = true
			// Static file server: root + file_server instead of reverse_proxy
			if site.Template == "static" {
				rootDir := strings.TrimSpace(site.Upstream)
				if rootDir == "" {
					rootDir = "/var/www"
				}
				sb.WriteString(fmt.Sprintf("\troot * %s\n", rootDir))
				sb.WriteString("\tfile_server\n")
				if site.CustomConfig != "" {
					for _, line := range strings.Split(strings.TrimSpace(site.CustomConfig), "\n") {
						sb.WriteString("\t" + strings.TrimSpace(line) + "\n")
					}
				}
				continue
			}
			// 回源 TLS 时给上游加 `https://` ✓（Caddy 见此前缀即启用 TLS ✓）；
			// grpc 走 proxyHeaders 的 transport 控制 ✓ 不加前缀 ✗。
			caddyUpstream := site.Upstream
			if site.UpstreamTLS && site.Template != "grpc" && !strings.Contains(caddyUpstream, "://") {
				caddyUpstream = "https://" + caddyUpstream
			}
			if site.Path == "" || site.Path == "/" {
				sb.WriteString(fmt.Sprintf("\treverse_proxy %s {\n", caddyUpstream))
				sb.WriteString(m.proxyHeaders(&site))
				sb.WriteString("\t}\n")
			} else {
				sb.WriteString(fmt.Sprintf("\t@%s {\n", pathToMatcher(loc, site.ID)))
				sb.WriteString(fmt.Sprintf("\t\tpath %s*\n", loc))
				sb.WriteString("\t}\n")
				sb.WriteString(fmt.Sprintf("\treverse_proxy @%s %s {\n", pathToMatcher(loc, site.ID), caddyUpstream))
				sb.WriteString(m.proxyHeaders(&site))
				sb.WriteString("\t}\n")
			}
			// Site-level custom directives (outside reverse_proxy)
			if site.CustomConfig != "" {
				for _, line := range strings.Split(strings.TrimSpace(site.CustomConfig), "\n") {
					sb.WriteString("\t" + strings.TrimSpace(line) + "\n")
				}
			}
		}

		sb.WriteString("}\n\n")
	}

	return sb.String(), nil
}

// stripDataDirPrefix removes the dataDir base name prefix from a path.
// e.g., dataDir="/opt/corefusion/data", path="data/certs/x.pem" -> "certs/x.pem"
// e.g., dataDir="/opt/corefusion/data", path="/opt/corefusion/data/certs/x.pem" -> "certs/x.pem"
func stripDataDirPrefix(path, dataDir string) string {
	if path == "" {
		return path
	}
	// Handle absolute paths: strip dataDir prefix if the path is inside dataDir
	if filepath.IsAbs(path) {
		if rel, err := filepath.Rel(dataDir, path); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
		return path
	}
	// Handle relative paths: strip "data/" prefix if it matches dataDir's base name
	base := filepath.Base(dataDir)
	if strings.HasPrefix(path, base+"/") {
		return strings.TrimPrefix(path, base+"/")
	}
	return path
}

func (m *Manager) proxyHeaders(site *entity.ProxySite) string {
	var sb strings.Builder
	switch site.Template {
	case "static":
		// no proxy headers for static file server
	case "websocket":
		sb.WriteString("\t\theader_up Upgrade {>Upgrade}\n")
		sb.WriteString("\t\theader_up Connection {>Connection}\n")
		sb.WriteString("\t\theader_up Host {hostport}\n")
		sb.WriteString("\t\theader_up X-Real-IP {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-For {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Host {host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Proto {scheme}\n")
	case "grpc":
		sb.WriteString("\t\ttransport http {\n")
		if site.UpstreamTLS {
			// 回源走 TLS ✓（Caddy 的 transport http 默认含 h2 ✓，适合 grpc over TLS ✓）
			sb.WriteString("\t\t\ttls\n")
			sni := strings.TrimSpace(site.SNITarget)
			if sni == "" {
				sni = strings.TrimSpace(site.Domain)
			}
			if sni != "" {
				sb.WriteString("\t\t\ttls_server_name " + sni + "\n")
			}
			// 回源是本机内核 ✓，证书多为自签/内部签发 ✓ → 默认跳过链校验 ✓
			sb.WriteString("\t\t\ttls_insecure_skip_verify\n")
		} else {
			sb.WriteString("\t\t\tversions h2c\n")
		}
		sb.WriteString("\t\t}\n")
		sb.WriteString("\t\theader_up X-Real-IP {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-For {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Host {host}\n")
	default:
		sb.WriteString("\t\theader_up X-Real-IP {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-For {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Host {host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Proto {scheme}\n")
	}
	// Note: proxy_protocol is only for layer4 blocks, not reverse_proxy
	// HTTP sites don't support proxy_protocol in Caddy reverse_proxy directive
	return sb.String()
}

// generateL4Block generates a layer4 block for L4 sites.
func (m *Manager) generateL4Block(site *entity.ProxySite) string {
	var sb strings.Builder
	port := site.Path
	if port == "" {
		port = "443"
	}
	port = site.Path
	if port == "" {
		port = "443"
	}
	upstream := site.Upstream
	if upstream == "" {
		upstream = m.panelAddr(context.Background())
	}
	proto := site.L4Protocol
	if proto == "" {
		proto = "tcp"
	}
	sb.WriteString(fmt.Sprintf("# L4 %s forward on :%s\n", proto, port))
	sb.WriteString(fmt.Sprintf(":%s {\n", port))
	sb.WriteString("\troute {\n")
	if site.ProxyProtocol {
		sb.WriteString(fmt.Sprintf("\t\tproxy %s {\n", upstream))
		sb.WriteString("\t\t\tproxy_protocol v2\n")
		sb.WriteString("\t\t}\n")
	} else {
		sb.WriteString(fmt.Sprintf("\t\tproxy %s\n", upstream))
	}
	sb.WriteString("\t}\n")
	sb.WriteString("}\n")
	return sb.String()
}

// normalizeGroupDomain 归一化「按域名分组」的键：去空白、去结尾点、转小写。
// 使 A.com / a.com. / a.com 归入同一组（nginx server_name 大小写不敏感）。
// 不剥离端口：nginx 端口由 listen 决定；Caddy 地址里的端口是有效的
// （如 ":80" / "p.x.top:8443"），必须保留。
func normalizeGroupDomain(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	return strings.TrimSuffix(d, ".")
}

// SplitDomains 把一个站点的域名串拆成规范化列表。
//
// 一个站点经常要绑多个域名（实测现网 nginx 里同一 server 块有 4 个 server_name）：
// 支持用逗号、分号、空格、换行分隔，允许带 http(s):// 前缀或路径（会被去掉），
// 统一转小写、去尾部点、去重。返回空切片表示"未填域名"（生成 server_name _）。
func SplitDomains(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ',', ';', ' ', '\t', '\r', '\n':
			return true
		}
		return false
	})
	seen := make(map[string]struct{}, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		d := strings.ToLower(strings.TrimSpace(f))
		d = strings.TrimPrefix(d, "https://")
		d = strings.TrimPrefix(d, "http://")
		if i := strings.IndexAny(d, "/?#"); i >= 0 {
			d = d[:i]
		}
		d = strings.TrimSuffix(d, ".")
		if d == "" {
			continue
		}
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	return out
}

// DomainGroupKey 生成"域名组"键：同一组域名无论书写顺序都归到同一个 server 块。
// 排序后 join，避免 a.com,b.com 与 b.com,a.com 生成两套互相抢请求的 server 块。
func DomainGroupKey(domains []string) string {
	if len(domains) == 0 {
		return ""
	}
	sorted := append([]string(nil), domains...)
	sort.Strings(sorted)
	return strings.Join(sorted, ",")
}

// NormalizeDomainField 把用户输入的域名串规范化后落库（多域名用 ", " 连接）。
// 空输入保持为空（默认 server / :80 这类特殊站点）。
func NormalizeDomainField(raw string) string {
	return strings.Join(SplitDomains(raw), ", ")
}

// normalizeLocationPath 规范化 location 路径：
//   - 空 → "/"
//   - 保留 nginx location 修饰符（= ~ ~* ^~ @），原样返回
//   - 其它确保以 "/" 开头（避免生成非法的 `location api`）
func normalizeLocationPath(path string) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return "/"
	}
	switch p[0] {
	case '=', '~', '^', '@':
		return p
	}
	if !strings.HasPrefix(p, "/") {
		return "/" + p
	}
	return p
}

// NormalizeGroupDomain / NormalizeLocationPath 为 handler 写入前冲突预检提供的导出包装。
func NormalizeGroupDomain(d string) string  { return normalizeGroupDomain(d) }
func NormalizeLocationPath(p string) string { return normalizeLocationPath(p) }

// pathToMatcher 把路径归一成 Caddy 命名 matcher（@name）。
// id 作为后缀保证唯一：/a-b 与 /a_b 归一后同为 a_b，若不加 id，同一站点块内会
// 重复定义同名 @name → Caddyfile adapt 失败（或后者覆盖前者）。
func pathToMatcher(path string, id int64) string {
	s := strings.TrimPrefix(path, "/")
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "-", "_")
	if id > 0 {
		return fmt.Sprintf("%s_%d", s, id)
	}
	return s
}

// ListSites returns all proxy sites from the database.
func (m *Manager) ListSites(ctx context.Context, serverID int64) ([]entity.ProxySite, error) {
	return m.siteRepo.List(ctx, serverID)
}

// ListSitesByType returns proxy sites filtered by proxy type.
func (m *Manager) ListSitesByType(ctx context.Context, serverID int64, proxyType string) ([]entity.ProxySite, error) {
	return m.siteRepo.ListByType(ctx, serverID, proxyType)
}

// CreateSite creates a new proxy site in the database.
func (m *Manager) CreateSite(ctx context.Context, serverID int64, isLocal bool, site *entity.ProxySite) error {
	if (site.Template == "portal_forward" || site.Template == "subscription_forward") && !isLocal {
		return fmt.Errorf("%s sites can only be created on the panel node", site.Template)
	}
	if site.ServerID == 0 {
		site.ServerID = serverID
	}
	return m.siteRepo.Create(ctx, site)
}

// GetSite returns a proxy site by ID.
func (m *Manager) GetSite(ctx context.Context, id int64) (*entity.ProxySite, error) {
	return m.siteRepo.GetByID(ctx, id)
}

// UpdateSite updates a proxy site in the database.
func (m *Manager) UpdateSite(ctx context.Context, site *entity.ProxySite) error {
	return m.siteRepo.Update(ctx, site)
}

// DeleteSite deletes a proxy site from the database.
func (m *Manager) DeleteSite(ctx context.Context, id int64) error {
	return m.siteRepo.Delete(ctx, id)
}

// SaveAndApply saves config to file and returns it.
func (m *Manager) SaveAndApply(ctx context.Context, serverID int64, isLocal bool) (string, error) {
	config, err := m.GenerateConfig(ctx, serverID, isLocal)
	if err != nil {
		return "", err
	}

	path := filepath.Join(m.configDir, "Caddyfile")
	os.MkdirAll(m.configDir, 0755)
	if err := os.WriteFile(path, []byte(config), 0644); err != nil {
		return "", err
	}

	return config, nil
}

// SaveAndApplyProxy regenerates and writes the config for the specified proxy type.
func (m *Manager) SaveAndApplyProxy(ctx context.Context, serverID int64, isLocal bool, proxyType ProxyType) error {
	switch proxyType {
	case ProxyCaddy:
		// Use caddyConfigGen (set to CaddyManager.GenerateConfigForServer) if available,
		// as it includes WAF (caddyguard) block generation logic.
		var config string
		var err error
		if m.caddyConfigGen != nil {
			config, err = m.caddyConfigGen(ctx)
		} else {
			config, err = m.GenerateConfig(ctx, serverID, isLocal)
		}
		if err != nil {
			return err
		}
		path := filepath.Join(m.configDir, "Caddyfile")
		os.MkdirAll(m.configDir, 0755)
		return os.WriteFile(path, []byte(config), 0644)
	case ProxyNginx:
		// Nginx config is generated by NginxManager, not here.
		return nil
	}
	return fmt.Errorf("unsupported proxy type: %s", proxyType)
}

// InstallProxy installs a proxy using system package manager or download.
func (m *Manager) InstallProxy(ctx context.Context, proxyType ProxyType) error {
	switch proxyType {
	case ProxyNginx:
		return m.installNginx(ctx)
	case ProxyCaddy:
		return m.installCaddy(ctx)
	}
	return fmt.Errorf("unsupported proxy type: %s", proxyType)
}

// DownloadAndInstallProxy downloads a specific proxy binary version via the given URL,
// installs it, and restarts the proxy if it is running.
func (m *Manager) DownloadAndInstallProxy(ctx context.Context, proxyType ProxyType, downloadURL string) error {
	// Download the specific version
	if _, err := m.DownloadAsset(ctx, downloadURL, string(proxyType)); err != nil {
		return fmt.Errorf("download %s: %w", proxyType, err)
	}

	// ⚠ 运行状态必须在**下载完成后**再判断：面板「代理管理」页下载成功会紧接着
	// 调 start，下载期间旧二进制可能已经被拉起来了。若用下载前的状态，替换完成后
	// 不会重启，出现「文件是新版本、进程还跑着旧版本」。
	if m.DetectProxy(proxyType).Status == "running" {
		log.Printf("proxy %s: running after version update, restarting to load the new binary", proxyType)
		if err := m.RestartProxy(ctx, proxyType); err != nil {
			return fmt.Errorf("restart %s after update: %w", proxyType, err)
		}
	}

	return nil
}

func (m *Manager) installNginx(ctx context.Context) error {
	releases, err := m.ListNginxReleases("qist/nginx-binaries")
	if err != nil {
		return fmt.Errorf("list nginx releases: %w", err)
	}
	if len(releases) == 0 || len(releases[0].Assets) == 0 {
		return fmt.Errorf("no matching nginx release found for %s/%s", detectNginxDistro(), runtime.GOARCH)
	}

	asset := releases[0].Assets[0]
	if _, err = m.DownloadAsset(ctx, asset.BrowserDownloadURL, "nginx"); err != nil {
		return fmt.Errorf("download nginx: %w", err)
	}

	// Generate config from DB (database = source of truth).
	// On Panel mode, nginxConfigGen generates from DB.
	// On Agent mode, config is synced by panel via RPC — skip generation.
	if m.nginxConfigGen != nil {
		config, err := m.nginxConfigGen(ctx)
		if err != nil {
			return fmt.Errorf("generate nginx config: %w", err)
		}
		if err := m.WriteConfigFile(ProxyNginx, config); err != nil {
			return fmt.Errorf("write nginx config: %w", err)
		}
	}

	return nil
}

func (m *Manager) installCaddy(ctx context.Context) error {
	releases, err := m.ListReleases("qist/caddy-binaries")
	if err != nil {
		return fmt.Errorf("list releases: %w", err)
	}
	if len(releases) == 0 || len(releases[0].Assets) == 0 {
		return fmt.Errorf("no matching release found")
	}

	asset := releases[0].Assets[0]
	if _, err = m.DownloadAsset(ctx, asset.BrowserDownloadURL, "caddy"); err != nil {
		return fmt.Errorf("download caddy: %w", err)
	}

	// Generate config from DB (database = source of truth).
	// On Panel mode, caddyConfigGen generates from DB.
	// On Agent mode, config is synced by panel via RPC — skip generation.
	if m.caddyConfigGen != nil {
		config, err := m.caddyConfigGen(ctx)
		if err != nil {
			return fmt.Errorf("generate caddy config: %w", err)
		}
		if err := m.WriteConfigFile(ProxyCaddy, config); err != nil {
			return fmt.Errorf("write caddy config: %w", err)
		}
	}

	return nil
}

// checkNginxUser verifies the nginx system user exists, creating it if missing.
//
// ⚠ 必须区分「用户」和「组」✗：`useradd -r nginx` 会**顺带尝试创建同名组** ✓，
// 而现实里常见「组已存在、用户不存在」（例如系统包只建了组、或上一次创建只完成了组 ✓）——
// 此时 useradd 会以 `group nginx already exists` 失败 ✗，把整个 nginx 安装卡死 ✗。
// 所以：用户已存在直接返回 ✓；用户不存在时**先探测组** ✓，组在就用 `-g nginx` 加入既有组 ✓，
// 组不在才让 useradd 自建 ✓；最后再兜底复核一次（并发建号的竞态）✓。
func checkNginxUser() error {
	if _, err := user.Lookup("nginx"); err == nil {
		return nil // 用户已存在 → 不重复创建 ✓
	}

	args := []string{"-r", "-s", "/sbin/nologin"}
	if _, gerr := user.LookupGroup("nginx"); gerr == nil {
		// 组已存在 → 加入既有 nginx 组，别再让 useradd 建组 ✗
		args = append(args, "-g", "nginx")
	}
	args = append(args, "nginx")

	if out, err := exec.Command("useradd", args...).CombinedOutput(); err != nil {
		// 竞态兜底：可能刚被并发安装/其它进程建好了 → 复核一次，存在即算成功 ✓
		if _, lerr := user.Lookup("nginx"); lerr == nil {
			return nil
		}
		return fmt.Errorf("nginx user not found and creation failed: %s (run: useradd -r -s /sbin/nologin nginx)", strings.TrimSpace(string(out)))
	}
	log.Println("created nginx system user")
	return nil
}

// ensureNginxDependencies checks and creates required Nginx files/directories.
func (m *Manager) ensureNginxDependencies() error {
	// Create required directories
	dirs := []string{
		filepath.Join(m.dataDir, "logs"),
		filepath.Join(m.dataDir, "runtime"),
		filepath.Join(m.dataDir, "proxy"),
		filepath.Join(m.dataDir, "proxy", "lua"),
		filepath.Join(m.dataDir, "temp"),
		filepath.Join(m.dataDir, "temp", "client_body_temp"),
		filepath.Join(m.dataDir, "temp", "proxy_temp"),
		filepath.Join(m.dataDir, "temp", "fastcgi_temp"),
		filepath.Join(m.dataDir, "temp", "uwsgi_temp"),
		filepath.Join(m.dataDir, "temp", "scgi_temp"),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("create dir %s: %w", dir, err)
		}
	}
	// Ensure proxy directory is accessible by nginx worker (0755, not 0750)
	// nginx.conf and lua files live here; worker process (user nginx) must be
	// able to read them. Without this, access_by_lua_file fails with Permission denied.
	proxyDir := filepath.Join(m.dataDir, "proxy")
	os.Chmod(proxyDir, 0755)

	// Set temp directory, lua directory, and logs directory ownership to nginx user
	if nginxUID, nginxGID, err := lookupNginxUser(); err == nil {
		// Chown logs directory to nginx user so WAF (running as nginx) can create
		// daily log files via io.open(). Don't chown existing log files — xray/caddy
		// logs are written by root and should stay root-owned.
		logsDir := filepath.Join(m.dataDir, "logs")
		os.MkdirAll(logsDir, 0775)
		os.Chown(logsDir, nginxUID, nginxGID)
		// Chown temp directory tree
		tempDir := filepath.Join(m.dataDir, "temp")
		filepath.Walk(tempDir, func(path string, info os.FileInfo, err error) error {
			if err == nil {
				if chownErr := os.Chown(path, nginxUID, nginxGID); chownErr != nil {
					log.Printf("proxy nginx: failed to chown %s to %d:%d: %v", path, nginxUID, nginxGID, chownErr)
				}
			}
			return nil
		})
		// Chown lua directory tree so nginx worker can read lua/waf files
		luaDir := filepath.Join(proxyDir, "lua")
		filepath.Walk(luaDir, func(path string, info os.FileInfo, err error) error {
			if err == nil {
				if chownErr := os.Chown(path, nginxUID, nginxGID); chownErr != nil {
					log.Printf("proxy nginx: failed to chown %s to %d:%d: %v", path, nginxUID, nginxGID, chownErr)
				}
			}
			return nil
		})
	}

	// Ensure mime.types exists in proxy config directory (same as nginx.conf)
	mimePath := filepath.Join(proxyDir, "mime.types")
	if _, err := os.Stat(mimePath); os.IsNotExist(err) {
		if err := os.WriteFile(mimePath, []byte(defaultMimeTypes), 0644); err != nil {
			return fmt.Errorf("create mime.types: %w", err)
		}
		log.Println("created default mime.types")
	}

	return nil
}

const defaultMimeTypes = `types {
    text/html                             html htm shtml;
    text/css                              css;
    text/xml                              xml;
    image/gif                             gif;
    image/jpeg                            jpeg jpg;
    application/javascript                js;
    application/atom+xml                  atom;
    application/rss+xml                   rss;
    text/plain                            txt;
    application/json                      json;
    application/octet-stream              bin exe dll;
    image/png                             png;
    image/svg+xml                         svg svgz;
    image/webp                            webp;
    application/x-font-ttf               ttf;
    application/font-woff                 woff;
    application/font-woff2                woff2;
}
`

// StartProxy starts a proxy service.
func (m *Manager) StartProxy(ctx context.Context, proxyType ProxyType) error {
	// Skip if an async restart is already in progress for this proxy type.
	// This prevents the HTTP start handler from launching a duplicate process
	// while RestartProxy's goroutine is between kill and start.
	// RestartProxy's own goroutine calls startProxyInternal to bypass this check.
	m.mu.Lock()
	if m.restarting[proxyType] {
		m.mu.Unlock()
		log.Printf("proxy %s: restart in progress, skipping StartProxy", proxyType)
		return nil
	}
	m.mu.Unlock()

	return m.startProxyInternal(ctx, proxyType)
}

// startProxyInternal is the actual start logic without the restarting guard.
// It is called by StartProxy (normal path) and RestartProxy's goroutine
// (which has already set restarting=true and needs to bypass the guard).
func (m *Manager) startProxyInternal(ctx context.Context, proxyType ProxyType) error {
	info := m.DetectProxy(proxyType)
	if !info.Installed {
		return fmt.Errorf("%s is not installed", proxyType)
	}

	// 每次启动前都校正一次：二进制/lua 可能是刚解压的（root 0600），
	// 不补权限会让 WAF 在 worker 里读不到脚本而静默失效。
	_ = EnsureRuntimePermissions(m.dataDir)

	// Prevent nginx and caddy from running simultaneously — they share ports 80/443.
	var otherType ProxyType
	switch proxyType {
	case ProxyNginx:
		otherType = ProxyCaddy
	case ProxyCaddy:
		otherType = ProxyNginx
	}
	otherInfo := m.DetectProxy(otherType)
	if otherInfo.Status == "running" {
		return fmt.Errorf("%s is running, please stop it first (ports 80/443 conflict)", otherType)
	}

	// Check if already running
	if info.Status == "running" {
		// If guardian already exists, just skip
		m.mu.Lock()
		_, hasGuardian := m.guardians[proxyType]
		m.mu.Unlock()
		if hasGuardian {
			log.Printf("proxy %s: already running with guardian, skipping start", proxyType)
			return nil
		}

		// Process is running but no guardian (e.g. panel restarted while proxy kept running).
		logMode := m.getProxyLogMode(proxyType)

		pid := m.findProxyPID(m.proxyProcessName(proxyType))
		if pid > 0 {
			if m.isLegacyStdoutPipeProxy(proxyType) {
				// 旧版 stdout 是 /dev/stdout 软链或进程管道，父进程重启后日志已断；
				// 重启一次切到真实文件，之后再重启面板即可直接接管。
				log.Printf("proxy %s: already running (pid %d) with legacy stdout pipe, restarting once to migrate to file logging", proxyType, pid)
				m.stopExisting(proxyType)
				time.Sleep(1 * time.Second)
				// Fall through to normal startup below
			} else {
				// 日志都已落真实文件：直接接管，不再因为 stdout 模式重启代理。
				log.Printf("proxy %s: already running (pid %d), attaching guardian", proxyType, pid)
				m.attachGuardian(proxyType, pid)
				broker := NewLogBroker()
				if logPath := m.proxyAccessLogPath(proxyType, logMode); logPath != "" {
					broker.TailFile(logPath)
				}
				m.mu.Lock()
				m.logBrokers[proxyType] = broker
				m.mu.Unlock()
				return nil
			}
		} else {
			log.Printf("proxy %s: already running, skipping start", proxyType)
			return nil
		}
	}

	// Ensure nginx dependencies before starting
	if proxyType == ProxyNginx {
		if err := checkNginxUser(); err != nil {
			return err
		}
		if err := m.ensureNginxDependencies(); err != nil {
			return fmt.Errorf("nginx dependencies: %w", err)
		}
	}

	// Clear manually stopped flag when user explicitly starts
	m.ClearManuallyStopped(ctx, proxyType)
	m.stopExisting(proxyType)

	// Generate config from database and write to file (database = source of truth).
	// On the Panel (local node), config generators are wired and generate from DB.
	// On the Agent (remote node), config generators are NOT set — the config file
	// was already synced by the panel via SyncProxyConfig RPC. In that case, only
	// write a default config if no config file exists yet (first run).
	bgCtx := context.Background()
	switch proxyType {
	case ProxyNginx:
		if m.nginxConfigGen != nil {
			// Panel mode: generate config from DB (database = source of truth)
			config, err := m.nginxConfigGen(bgCtx)
			if err != nil {
				return fmt.Errorf("generate nginx config: %w", err)
			}
			m.WriteConfigFile(ProxyNginx, config)
		} else {
			// Agent mode: config file is synced by panel via RPC.
			// If it doesn't exist, the panel hasn't synced yet — refuse to start.
			configPath := filepath.Join(m.dataDir, m.GetConfigPath(ProxyNginx))
			if _, err := os.Stat(configPath); os.IsNotExist(err) {
				return fmt.Errorf("nginx config not yet synced by panel, cannot start")
			}
		}
	default:
		if m.caddyConfigGen != nil {
			// Panel mode: generate config from DB (database = source of truth)
			config, err := m.caddyConfigGen(bgCtx)
			if err != nil {
				return fmt.Errorf("generate caddy config: %w", err)
			}
			m.WriteConfigFile(ProxyCaddy, config)
		} else {
			// Agent mode: config file is synced by panel via RPC.
			// If it doesn't exist, the panel hasn't synced yet — refuse to start.
			configPath := filepath.Join(m.dataDir, m.GetConfigPath(ProxyCaddy))
			if _, err := os.Stat(configPath); os.IsNotExist(err) {
				return fmt.Errorf("caddy config not yet synced by panel, cannot start")
			}
		}
	}

	configPath := m.GetConfigPath(proxyType)

	var args []string
	switch proxyType {
	case ProxyNginx:
		args = []string{"-c", configPath}
	case ProxyCaddy:
		args = []string{"run", "--config", configPath, "--adapter", "caddyguardfile"}
	}

	// Use relative binary path from dataDir
	binPath := info.Path
	if strings.HasPrefix(binPath, m.dataDir) {
		binPath, _ = filepath.Rel(m.dataDir, binPath)
	}
	cmd := exec.Command(binPath, args...)
	cmd.Dir = m.dataDir
	// Caddy 依据 TZ 环境变量确定本地时区（日志时间戳等）。面板设置里的
	// 「时区」(panel.timezone) 之前只存不生效 —— 启动 caddy 时显式注入 TZ，
	// 未配置时回退到进程自身环境变量 TZ，仍未设置则不做覆盖（沿用系统默认）。
	if proxyType == ProxyCaddy {
		if tz := m.proxyTimezone(bgCtx); tz != "" {
			cmd.Env = append(os.Environ(), "TZ="+tz)
		}
	}

	// Create log broker for real-time viewing
	broker := NewLogBroker()
	m.mu.Lock()
	m.logBrokers[proxyType] = broker
	m.mu.Unlock()

	// Check log output mode
	logMode := m.getProxyLogMode(proxyType)

	// caddy 的运行日志（启动错误、端口占用、配置解析失败等）默认走 stderr；
	// file 模式下不落盘就彻底丢失。统一追加到 logs/caddy-process.log 便于排查。
	var procLogFile *os.File
	if proxyType == ProxyCaddy {
		procLogPath := filepath.Join(m.dataDir, "logs", "caddy-process.log")
		if f, err := os.OpenFile(procLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0640); err == nil {
			procLogFile = f
			cmd.Stdout = f
			cmd.Stderr = f
		}
	}

	// 所有模式的访问日志都落真实文件，统一用 TailFile 采集：不再用父进程管道
	// 或 /dev/stdout 软链，面板/Agent 重启后文件仍可读、日志不中断。
	if logPath := m.proxyAccessLogPath(proxyType, logMode); logPath != "" {
		broker.TailFile(logPath)
	}

	if err := cmd.Start(); err != nil {
		if procLogFile != nil {
			_ = procLogFile.Close()
		}
		return fmt.Errorf("start: %w", err)
	}
	if procLogFile != nil {
		_ = procLogFile.Close() // 子进程已持有 dup，父进程这份可以关掉
	}

	go func() { cmd.Wait() }()

	time.Sleep(500 * time.Millisecond)
	if cmd.Process != nil && runtime.GOOS != "windows" {
		if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
			return fmt.Errorf("process exited immediately")
		}
	}

	// Start guardian for crash detection and auto-restart
	proxyTypeStr := string(proxyType)
	guardian := healthcheck.New(
		healthcheck.DefaultConfig(proxyTypeStr, 0),
		func() bool {
			info := m.DetectProxy(proxyType)
			return info.Status == "running"
		},
		func(ctx context.Context) error {
			return m.StartProxy(ctx, proxyType)
		},
	)
	// Apply persisted guardian settings from DB
	_, autoRestart, maxRestarts := m.GetProxyGuardianSettings(context.Background(), proxyType)
	guardian.SetMaxRestarts(maxRestarts)
	guardian.SetAutoRestart(autoRestart)
	// Register crash callback for logging
	guardian.OnCrash(func(name string, attempt, maxRestarts int) {
		log.Printf("proxy %s: crash detected (attempt %d/%d)", name, attempt, maxRestarts)
		if m.crashLogRepo != nil {
			m.crashLogRepo.InsertCrashLog(context.Background(), name, attempt, maxRestarts)
		}
		notifyProxyCrash(name, attempt, maxRestarts)
	})
	// Stop old guardian (if any) before registering the new one.
	// This prevents duplicate monitorLoop goroutines when StartProxy is
	// called from a guardian's restartFn (the old guardian's monitorLoop
	// would keep running alongside the new one).
	var oldGuardian *healthcheck.Guardian
	m.mu.Lock()
	if g, ok := m.guardians[proxyType]; ok {
		oldGuardian = g
	}
	m.guardians[proxyType] = guardian
	m.processPIDs[proxyType] = cmd.Process.Pid
	m.mu.Unlock()
	if oldGuardian != nil {
		oldGuardian.Stop()
	}
	guardian.Start(cmd.Process.Pid)
	log.Printf("proxy %s: guardian started (pid %d)", proxyType, cmd.Process.Pid)

	return nil
}

func (m *Manager) stopExisting(proxyType ProxyType) {
	procName := m.proxyProcessName(proxyType)
	switch runtime.GOOS {
	case "windows":
		exec.Command("taskkill", "/IM", procName+".exe", "/F").Run()
	default:
		// First try graceful stop via signal
		exec.Command("pkill", "-f", procName).Run()
		time.Sleep(1 * time.Second)
		// Force kill any remaining processes
		exec.Command("pkill", "-9", "-f", procName).Run()
		time.Sleep(500 * time.Millisecond)
	}
	// Wait for process to fully exit
	time.Sleep(1 * time.Second)
}

// StopProxy stops a proxy service and marks it as manually stopped.
func (m *Manager) StopProxy(ctx context.Context, proxyType ProxyType) error {
	// If an async restart is in progress, wait for it to finish before stopping.
	// This prevents a race where stop kills the newly-started process while the
	// restart goroutine is still running.
	m.mu.Lock()
	for m.restarting[proxyType] {
		m.mu.Unlock()
		log.Printf("proxy %s: restart in progress, waiting before stop", proxyType)
		time.Sleep(200 * time.Millisecond)
		m.mu.Lock()
	}
	// Stop guardian to prevent auto-restart
	if g, ok := m.guardians[proxyType]; ok {
		g.Stop()
		delete(m.guardians, proxyType)
	}
	m.mu.Unlock()

	if m.settingStore != nil {
		m.settingStore.Set(ctx, "proxy."+string(proxyType)+".manually_stopped", "true")
	}
	return m.killProxyProcess(proxyType)
}

// StopProxyForShutdown stops a proxy without marking as manually stopped.
// Used when the panel exits so proxy can auto-start on next panel start.
func (m *Manager) StopProxyForShutdown(ctx context.Context, proxyType ProxyType) error {
	// Stop guardian
	m.mu.Lock()
	if g, ok := m.guardians[proxyType]; ok {
		g.Stop()
		delete(m.guardians, proxyType)
	}
	m.mu.Unlock()
	return m.killProxyProcess(proxyType)
}

// killProxyProcess stops the proxy process. If a tracked PID is available
// (from StartProxy), it uses a precise PID-based kill to avoid accidentally
// killing other processes whose command line contains the proxy type name.
// Falls back to pkill -f if no PID is tracked.
func (m *Manager) killProxyProcess(proxyType ProxyType) error {
	// Try precise PID kill first
	m.mu.Lock()
	pid, hasPID := m.processPIDs[proxyType]
	if hasPID {
		delete(m.processPIDs, proxyType)
	}
	m.mu.Unlock()

	if hasPID && pid > 0 {
		if isProcessAlive(pid) {
			log.Printf("proxy %s: killing process by PID %d", proxyType, pid)
			syscall.Kill(pid, syscall.SIGTERM)
			// Wait for graceful exit (up to 5 seconds)
			deadline := time.Now().Add(5 * time.Second)
			for isProcessAlive(pid) && time.Now().Before(deadline) {
				time.Sleep(100 * time.Millisecond)
			}
			if isProcessAlive(pid) {
				log.Printf("proxy %s: force killing PID %d", proxyType, pid)
				syscall.Kill(pid, syscall.SIGKILL)
			}
			return nil
		}
		log.Printf("proxy %s: tracked PID %d is no longer alive, falling back to pkill", proxyType, pid)
	}

	// Fallback: pkill using precise binary name
	procName := m.proxyProcessName(proxyType)
	switch runtime.GOOS {
	case "windows":
		return exec.Command("taskkill", "/IM", procName+".exe", "/F").Run()
	default:
		return exec.Command("pkill", "-f", procName).Run()
	}
}

// isProcessAlive checks if a process with the given PID is still running.
func isProcessAlive(pid int) bool {
	if runtime.GOOS == "windows" {
		return true // simplified: always fallback on Windows
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// Signal 0 doesn't kill the process, just checks if it exists
	err = proc.Signal(syscall.Signal(0))
	return err == nil
}

// ClearManuallyStopped clears the manually stopped flag.
func (m *Manager) ClearManuallyStopped(ctx context.Context, proxyType ProxyType) {
	if m.settingStore != nil {
		m.settingStore.Set(ctx, "proxy."+string(proxyType)+".manually_stopped", "false")
	}
	// Guardian will be recreated on next start
}

// GetGuardianStatus returns the guardian status for a proxy type.
func (m *Manager) GetGuardianStatus(proxyType ProxyType) map[string]interface{} {
	// Read persisted settings so they are available even when guardian is not running
	autoStart, autoRestart, maxRestarts := m.GetProxyGuardianSettings(context.Background(), proxyType)

	m.mu.Lock()
	defer m.mu.Unlock()
	if g, ok := m.guardians[proxyType]; ok {
		status := g.Status()
		status["auto_start"] = autoStart
		status["auto_restart"] = autoRestart
		status["max_restarts"] = maxRestarts
		// Add CPU and memory stats if process is running
		if pid, ok := status["pid"]; ok {
			if pidInt, ok := pid.(int); ok && pidInt > 0 {
				cpu, mem := process.GetProcessStats(pidInt)
				status["cpu"] = cpu
				status["mem"] = mem
			}
		}
		return status
	}
	return map[string]interface{}{
		"proxy_type":       string(proxyType),
		"state":            "no_guardian",
		"current_restarts": 0,
		"max_restarts":     maxRestarts,
		"auto_start":       autoStart,
		"auto_restart":     autoRestart,
	}
}

// GetGuardian returns the guardian for a proxy type.
func (m *Manager) GetGuardian(proxyType ProxyType) (*healthcheck.Guardian, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.guardians[proxyType]
	return g, ok
}

// GetProxyGuardianSettings reads guardian settings (auto_start, auto_restart,
// max_restarts) from the settings DB. Returns defaults if not set.
func (m *Manager) GetProxyGuardianSettings(ctx context.Context, proxyType ProxyType) (autoStart, autoRestart bool, maxRestarts int) {
	autoStart = true // default: auto-start enabled
	autoRestart = false
	maxRestarts = 5

	if m.settingStore == nil {
		return
	}
	// auto_start: default true unless explicitly set to "false"
	if v, err := m.settingStore.GetByKey(ctx, "proxy."+string(proxyType)+".auto_start"); err == nil {
		autoStart = v != "false"
	} else {
		// Fall back to manually_stopped (inverse) for backward compat
		autoStart = !m.IsManuallyStopped(ctx, proxyType)
	}
	if v, err := m.settingStore.GetByKey(ctx, "proxy."+string(proxyType)+".auto_restart"); err == nil {
		autoRestart = v == "true"
	}
	if v, err := m.settingStore.GetByKey(ctx, "proxy."+string(proxyType)+".max_restarts"); err == nil {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			maxRestarts = n
		}
	}
	return
}

// SetProxyGuardianSettings persists guardian settings to the settings DB.
func (m *Manager) SetProxyGuardianSettings(ctx context.Context, proxyType ProxyType, autoStart, autoRestart bool, maxRestarts int) error {
	if m.settingStore == nil {
		return nil
	}
	if err := m.settingStore.Set(ctx, "proxy."+string(proxyType)+".auto_start", fmt.Sprintf("%v", autoStart)); err != nil {
		return err
	}
	if err := m.settingStore.Set(ctx, "proxy."+string(proxyType)+".auto_restart", fmt.Sprintf("%v", autoRestart)); err != nil {
		return err
	}
	if err := m.settingStore.Set(ctx, "proxy."+string(proxyType)+".max_restarts", strconv.Itoa(maxRestarts)); err != nil {
		return err
	}
	// Also update manually_stopped for backward compat with AutoStartManaged
	if !autoStart {
		m.settingStore.Set(ctx, "proxy."+string(proxyType)+".manually_stopped", "true")
	} else {
		m.settingStore.Set(ctx, "proxy."+string(proxyType)+".manually_stopped", "false")
	}
	return nil
}

// GetSetting reads a setting value from the store.
func (m *Manager) GetSetting(ctx context.Context, key string) (string, error) {
	if m.settingStore == nil {
		return "", nil
	}
	return m.settingStore.GetByKey(ctx, key)
}

// panelScheme 返回访问面板本地监听应使用的协议。
// 面板开启 TLS（panel.tls_enabled=true）时只有一个 HTTPS 监听（没有并行的 HTTP 端口），
// 用 http:// 回源会握手失败（ACME 挑战 502、面板转发不通）。
func panelScheme(store SettingStore) string {
	if store != nil {
		if v, err := store.GetByKey(context.Background(), "panel.tls_enabled"); err == nil {
			if strings.EqualFold(strings.TrimSpace(v), "true") {
				return "https"
			}
		}
	}
	return "http"
}

// panelAddr returns the panel address (host:port) for reverse_proxy directives.
// It reads panel.listen_port from settings, defaulting to 8080.
func (m *Manager) panelAddr(ctx context.Context) string {
	port := "8080"
	if m.settingStore != nil {
		if v, err := m.settingStore.GetByKey(ctx, "panel.listen_port"); err == nil && v != "" {
			port = v
		}
	}
	return "127.0.0.1:" + port
}

// portalAddr returns the portal address (host:port) for portal_forward template.
// Reads panel.portal_port from settings; falls back to panel.listen_port.
func (m *Manager) portalAddr(ctx context.Context) string {
	port := ""
	if m.settingStore != nil {
		if v, err := m.settingStore.GetByKey(ctx, "panel.portal_port"); err == nil && v != "" {
			port = v
		}
	}
	if port == "" || port == "0" {
		return m.panelAddr(ctx)
	}
	return "127.0.0.1:" + port
}

// SetSetting writes a setting value to the store.
func (m *Manager) SetSetting(ctx context.Context, key, value string) error {
	if m.settingStore == nil {
		return nil
	}
	return m.settingStore.Set(ctx, key, value)
}

// IsManuallyStopped checks if a proxy was manually stopped.
func (m *Manager) IsManuallyStopped(ctx context.Context, proxyType ProxyType) bool {
	if m.settingStore == nil {
		return false
	}
	v, err := m.settingStore.GetByKey(ctx, "proxy."+string(proxyType)+".manually_stopped")
	return err == nil && v == "true"
}

// RestartProxy restarts the proxy process asynchronously.
// It stops the Guardian first (to prevent interference), then runs stop + start
// in a goroutine. This avoids blocking the caller for 3+ seconds and aligns
// with process.Manager.Restart() which is also async.
func (m *Manager) RestartProxy(ctx context.Context, proxyType ProxyType) error {
	// 「不该重启的就不重启」——重启的前提是：装着、本来就在跑、且用户没有手动停掉它。
	// 不满足就直接 no-op 返回：不 kill、不启动，尤其**不动 manually_stopped**。
	//   ① 没在跑的核心去「重启」只会被 startProxyInternal 的端口冲突守卫拒绝
	//      （nginx/caddy 共用 80/443），落一条假失败日志 —— 历史上每次证书落库都报一次；
	//   ② 手动停掉的核心是用户的显式状态，自动路径（证书刷新 / 日志模式切换 / 版本更新）
	//      不得把它复活，更不能把 manually_stopped 清成 false 等于撤销用户的停止操作。
	// 口径与 ReloadProxy 的既有判断一致（未运行则跳过）。
	// 注：auto_start 只管「开机是否拉起」（见 AutoStartManaged），不作为重启门槛 ——
	// 正在跑的核心必须能被重启，否则证书轮换后它会一直用旧证书。
	if m.IsManuallyStopped(ctx, proxyType) {
		log.Printf("proxy %s: manually stopped by user, skipping restart", proxyType)
		return nil
	}
	info := m.DetectProxy(proxyType)
	if !info.Installed {
		log.Printf("proxy %s: not installed, skipping restart", proxyType)
		return nil
	}
	if info.Status != "running" {
		log.Printf("proxy %s: not running (status=%s), skipping restart", proxyType, info.Status)
		return nil
	}

	// Stop guardian to prevent auto-restart during restart sequence
	m.mu.Lock()
	if g, ok := m.guardians[proxyType]; ok {
		g.Stop()
		delete(m.guardians, proxyType)
	}
	// Mark restarting so that concurrent StartProxy calls (e.g. from the
	// HTTP start handler) are skipped while the async restart is in flight.
	m.restarting[proxyType] = true
	m.mu.Unlock()

	// Clear manually_stopped flag so the new process can be guarded
	if m.settingStore != nil {
		m.settingStore.Set(ctx, "proxy."+string(proxyType)+".manually_stopped", "false")
	}

	// Run stop + start asynchronously
	go func() {
		defer func() {
			m.mu.Lock()
			m.restarting[proxyType] = false
			m.mu.Unlock()
		}()
		log.Printf("proxy %s: async restart begin", proxyType)
		m.killProxyProcess(proxyType)
		time.Sleep(time.Second)
		if err := m.startProxyInternal(context.Background(), proxyType); err != nil {
			log.Printf("proxy %s: async restart failed: %v", proxyType, err)
		} else {
			log.Printf("proxy %s: async restart completed", proxyType)
		}
	}()

	return nil
}

func (m *Manager) GetConfigPath(proxyType ProxyType) string {
	// Return relative path (resolved from cmd.Dir = dataDir)
	switch proxyType {
	case ProxyNginx:
		return "proxy/nginx.conf"
	case ProxyCaddy:
		return "proxy/Caddyfile"
	}
	return ""
}

// findProxyPID finds the PID of a running proxy process by name.
func (m *Manager) findProxyPID(name string) int {
	cmd := exec.Command("pgrep", "-f", name)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	for _, pidStr := range strings.Fields(strings.TrimSpace(string(out))) {
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid <= 0 {
			continue
		}
		// Skip zombie processes
		statPath := fmt.Sprintf("/proc/%d/stat", pid)
		data, err := os.ReadFile(statPath)
		if err != nil {
			continue
		}
		str := string(data)
		if idx := strings.LastIndex(str, ")"); idx >= 0 && idx+2 < len(str) {
			state := str[idx+2 : idx+3]
			if state != "Z" {
				return pid
			}
		}
	}
	return 0
}

// attachGuardian creates a guardian for an already-running proxy process.
func (m *Manager) attachGuardian(proxyType ProxyType, pid int) {
	proxyTypeStr := string(proxyType)
	guardian := healthcheck.New(
		healthcheck.DefaultConfig(proxyTypeStr, 0),
		func() bool {
			info := m.DetectProxy(proxyType)
			return info.Status == "running"
		},
		func(ctx context.Context) error {
			return m.StartProxy(ctx, proxyType)
		},
	)
	_, autoRestart, maxRestarts := m.GetProxyGuardianSettings(context.Background(), proxyType)
	guardian.SetMaxRestarts(maxRestarts)
	guardian.SetAutoRestart(autoRestart)
	guardian.OnCrash(func(name string, attempt, maxRestarts int) {
		log.Printf("proxy %s: crash detected (attempt %d/%d)", name, attempt, maxRestarts)
		if m.crashLogRepo != nil {
			m.crashLogRepo.InsertCrashLog(context.Background(), name, attempt, maxRestarts)
		}
		notifyProxyCrash(name, attempt, maxRestarts)
	})
	// Stop old guardian (if any) before registering the new one.
	var oldGuardian *healthcheck.Guardian
	m.mu.Lock()
	if g, ok := m.guardians[proxyType]; ok {
		oldGuardian = g
	}
	m.guardians[proxyType] = guardian
	m.processPIDs[proxyType] = pid
	m.mu.Unlock()
	if oldGuardian != nil {
		oldGuardian.Stop()
	}
	guardian.Start(pid)
	// Override startedAt with the real process start time from /proc/<pid>/stat
	// so that uptime is accurate even when the panel restarts while proxy keeps running.
	if startTime := process.GetProcessStartTime(pid); !startTime.IsZero() {
		guardian.SetStartedAt(startTime)
	}
	log.Printf("proxy %s: guardian attached to existing process (pid %d)", proxyType, pid)
}

// SetSiteCountFunc 注入「已启用站点数」查询（开机自启时区分谁真正配置过）。
func (m *Manager) SetSiteCountFunc(fn func(ctx context.Context, proxyType string) (int, error)) {
	m.siteCountFn = fn
}

// countEnabledSites 返回某代理已启用站点数；未注入或查询失败返回 0。
func (m *Manager) countEnabledSites(ctx context.Context, proxyType ProxyType) int {
	if m.siteCountFn == nil {
		return 0
	}
	n, err := m.siteCountFn(ctx, string(proxyType))
	if err != nil {
		return 0
	}
	return n
}

// autoStartCandidate 是开机自启的候选代理（已安装、托管且 auto_start 开启）。
type autoStartCandidate struct {
	proxyType ProxyType
	sites     int
	running   bool
}

// pickAutoStartProxy 从候选中选出唯一要启动的代理（caddy/nginx 共用 80/443）：
//  1. 已经在运行的优先（面板重启但代理进程保留时保持现状）；
//  2. 否则启动「已启用站点数」更多的那个；
//  3. 平局按传入顺序（Caddy 在前），保持确定性。
func pickAutoStartProxy(candidates []autoStartCandidate) (autoStartCandidate, bool) {
	if len(candidates) == 0 {
		return autoStartCandidate{}, false
	}
	pick := candidates[0]
	for _, c := range candidates[1:] {
		switch {
		case c.running && !pick.running:
			pick = c
		case c.running == pick.running && c.sites > pick.sites:
			pick = c
		}
	}
	return pick, true
}

// AutoStartManaged syncs config from DB and starts managed proxies.
// Skips proxies that have auto_start disabled.
//
// caddy 与 nginx 共用 80/443 等监听端口，**只能运行一个**：
//   - 已有一个在运行（面板重启但代理进程保留）→ 保持它，不再拉起另一个；
//   - 都没在运行 → 优先启动「已配置站点」的代理（站点数多者），避免先装的
//     空代理抢到端口，导致真正配置的代理起不来、整站代理失联。
func (m *Manager) AutoStartManaged() {
	time.Sleep(2 * time.Second)
	ctx := context.Background()

	var candidates []autoStartCandidate
	for _, proxyType := range []ProxyType{ProxyCaddy, ProxyNginx} {
		info := m.DetectProxy(proxyType)
		if !info.Installed || !info.Managed {
			continue
		}
		autoStart, _, _ := m.GetProxyGuardianSettings(ctx, proxyType)
		if !autoStart {
			log.Printf("proxy %s: auto_start disabled, skipping", proxyType)
			continue
		}
		candidates = append(candidates, autoStartCandidate{
			proxyType: proxyType,
			sites:     m.countEnabledSites(ctx, proxyType),
			running:   info.Status == "running",
		})
	}
	pick, ok := pickAutoStartProxy(candidates)
	if !ok {
		return
	}

	for _, c := range candidates {
		if c.proxyType == pick.proxyType {
			continue
		}
		log.Printf("proxy %s: skipped auto-start (port conflict with %s: both listen on 80/443; %s has %d enabled sites)",
			c.proxyType, pick.proxyType, pick.proxyType, pick.sites)
	}

	if pick.running {
		// 进程还活着（面板重启且 unit 用 KillMode=process）：不能直接 return ✗，
		// 否则新面板既没有 Guardian，也不会重建 LogBroker（日志页一直空）。
		// StartProxy 的“已运行”分支只做接管：attach guardian + tail 日志文件，不重启代理。
		log.Printf("proxy %s: already running, adopting it (guardian + log tail, no restart)", pick.proxyType)
		if err := m.StartProxy(ctx, pick.proxyType); err != nil {
			log.Printf("adopt running %s failed: %v", pick.proxyType, err)
		}
		return
	}
	log.Printf("proxy %s: managed (%d enabled sites), syncing config and starting", pick.proxyType, pick.sites)
	if err := m.StartProxy(ctx, pick.proxyType); err != nil {
		log.Printf("auto-start %s failed: %v", pick.proxyType, err)
	} else {
		log.Printf("auto-start %s succeeded", pick.proxyType)
	}
}

// --- GitHub Release ---

type GitHubRelease struct {
	TagName    string        `json:"tag_name"`
	Prerelease bool          `json:"prerelease"`
	Assets     []GitHubAsset `json:"assets"`
}

type GitHubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// ListReleases fetches caddy releases from GitHub, filtering by the local platform.
func (m *Manager) ListReleases(repo string) ([]GitHubRelease, error) {
	return m.ListReleasesForPlatform(repo, runtime.GOOS, runtime.GOARCH)
}

// ListReleasesForPlatform fetches caddy releases from GitHub,
// filtering assets by the specified OS/arch.
func (m *Manager) ListReleasesForPlatform(repo, osName, archName string) ([]GitHubRelease, error) {
	apiURL := netutil.AccelerateGitHubURL(
		fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=10", repo),
		m.githubAccelDomain(),
	)
	req, _ := http.NewRequest("GET", apiURL, nil)
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := m.githubHTTPClient(30 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub API returned %d", resp.StatusCode)
	}

	var releases []GitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, err
	}

	for i := range releases {
		var filtered []GitHubAsset
		for _, a := range releases[i].Assets {
			if m.isMatchingBinary(a.Name, osName, archName) {
				filtered = append(filtered, a)
			}
		}
		releases[i].Assets = filtered
	}

	return releases, nil
}

func (m *Manager) isMatchingBinary(name, osName, archName string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".sig") || strings.HasSuffix(lower, ".pem") ||
		strings.HasSuffix(lower, ".sbom") || strings.HasSuffix(lower, ".txt") ||
		strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".dgst") {
		return false
	}
	// Check OS
	if !proxyAssetMatchesOS(lower, osName) {
		return false
	}
	// Check arch
	if !proxyAssetMatchesArch(lower, archName) {
		return false
	}
	ext := filepath.Ext(lower)
	return ext == "" || ext == ".exe" || strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".zip")
}

// proxyAssetMatchesOS checks if the asset name contains the target OS.
func proxyAssetMatchesOS(lowerName, osName string) bool {
	osAliases := map[string][]string{
		"linux":   {"linux"},
		"darwin":  {"darwin", "macos", "mac"},
		"windows": {"windows", "win"},
		"freebsd": {"freebsd"},
	}
	aliases, ok := osAliases[osName]
	if !ok {
		aliases = []string{osName}
	}
	for _, a := range aliases {
		if strings.Contains(lowerName, a) {
			return true
		}
	}
	return false
}

// proxyAssetMatchesArch checks if the asset name contains the target architecture.
// Handles naming variants: amd64/x86_64/64, arm64/aarch64, arm/armv7/armhf, etc.
func proxyAssetMatchesArch(lowerName, archName string) bool {
	// Try exact arch name first
	if strings.Contains(lowerName, "_"+archName) ||
		strings.Contains(lowerName, "-"+archName) ||
		strings.Contains(lowerName, "."+archName) ||
		strings.HasSuffix(lowerName, archName) {
		return true
	}
	archAliases := map[string][]string{
		"amd64": {"x86_64", "x86-64"},
		"arm64": {"aarch64", "arm64-v8a", "armv8"},
		"arm":   {"armv7", "armhf", "armv7hl"},
		"386":   {"i386", "i686", "x86"},
	}
	aliases, ok := archAliases[archName]
	if !ok {
		return false
	}
	for _, a := range aliases {
		if strings.Contains(lowerName, a) {
			return true
		}
	}
	// Special case: amd64 can match "64" but NOT "arm64" or "386"
	// Check that "64" appears as a distinct segment (not part of arm64/386)
	if archName == "amd64" {
		// Look for patterns like _64, -64, or .64
		if strings.Contains(lowerName, "_64") || strings.Contains(lowerName, "-64") {
			// Make sure it's not arm64 or arm32-v7a etc
			if !strings.Contains(lowerName, "arm64") {
				return true
			}
		}
	}
	// Special case: 386 can match "32"
	if archName == "386" {
		if strings.Contains(lowerName, "_32") || strings.Contains(lowerName, "-32") || strings.Contains(lowerName, "32.") || strings.HasSuffix(lowerName, "32") {
			if !strings.Contains(lowerName, "arm32") {
				return true
			}
		}
	}
	return false
}

// parseOSReleaseID extracts the ID value from /etc/os-release content.
func parseOSReleaseID(content string) string {
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "ID=") {
			id := strings.TrimPrefix(line, "ID=")
			id = strings.Trim(id, "\"")
			return strings.ToLower(id)
		}
	}
	return ""
}

// detectNginxDistro returns the distro identifier matching nginx binary naming convention.
// The qist/nginx-binaries repo uses glibc/musl libc as the distro tag:
//   - glibc  — all glibc-based Linux (debian, ubuntu, RHEL, centos, rocky, almalinux, fedora, etc.)
//     Built on CentOS 7 (glibc 2.17), compatible with any glibc distro.
//   - musl   — Alpine / OpenWrt
//   - macos  — macOS
//   - windows — Windows
func detectNginxDistro() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	case "linux":
		// Read /etc/os-release to determine libc variant
		data, err := os.ReadFile("/etc/os-release")
		if err != nil {
			return "glibc" // fallback: most common
		}
		id := parseOSReleaseID(string(data))
		switch id {
		case "alpine", "openwrt":
			return "musl"
		default:
			// All other distros (debian, ubuntu, centos, rhel, rocky, almalinux, fedora, etc.)
			// are glibc-based and share the same glibc binary.
			return "glibc"
		}
	}
	return "glibc"
}

// isMatchingNginxBinary checks if an asset name matches the target platform for nginx binaries.
// nginx binary naming: nginx_{version}_{glibc|musl|macos|windows}_{arch}.tar.gz
// distroHint (from Agent heartbeat) is a raw distro ID like "ubuntu", "alpine", "redhat";
// it is normalized to glibc/musl by detectNginxDistroForOS.
func (m *Manager) isMatchingNginxBinary(name, osName, archName, distroHint string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".sig") || strings.HasSuffix(lower, ".pem") ||
		strings.HasSuffix(lower, ".sbom") || strings.HasSuffix(lower, ".txt") ||
		strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".dgst") {
		return false
	}
	// 只认标准命名 nginx_{version}_{distro}_{arch}.(tar.gz|zip)。
	// 上游从 v1.31.11 起同时发布 nginx_{version}_{apps|bt|fhs}_glibc_{arch}.tar.gz
	// 等变体：它们是多段名（5 段），解压布局与面板预期不同，装完直接报错。
	// 旧实现用 strings.Contains(name, "glibc") 会把它们当成 glibc 包，而 GitHub
	// API 返回顺序里变体排在标准包之前 —— "安装最新"必然选错。
	distro, _, ok := standardNginxAssetName(name)
	if !ok || distro != detectNginxDistroForOS(osName, distroHint) {
		return false
	}
	return proxyAssetMatchesArch(lower, archName)
}

// standardNginxAssetName 解析标准 nginx 资产名，返回 libc/distro 与 arch。
// 只接受恰为 4 段的 nginx_{version}_{glibc|musl|macos|windows}_{arch}.*，
// 因此 apps / bt / fhs 等一行多变体包（5 段）会被拒绝。
func standardNginxAssetName(name string) (distro, arch string, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.HasSuffix(lower, ".tar.gz"):
		lower = strings.TrimSuffix(lower, ".tar.gz")
	case strings.HasSuffix(lower, ".zip"):
		lower = strings.TrimSuffix(lower, ".zip")
	default:
		return "", "", false
	}
	parts := strings.Split(lower, "_")
	if len(parts) != 4 || parts[0] != "nginx" {
		return "", "", false
	}
	switch parts[2] {
	case "glibc", "musl", "macos", "windows":
	default:
		return "", "", false
	}
	return parts[2], parts[3], true
}

// detectNginxDistroForOS returns the distro identifier for nginx binary naming.
// For non-linux OS, returns the OS name directly (macos, windows).
// For linux, normalizes the distroHint (raw distro ID from Agent heartbeat, e.g.
// "ubuntu", "debian", "alpine", "redhat") to glibc or musl.
// If distroHint is empty, reads local /etc/os-release as fallback.
func detectNginxDistroForOS(osName, distroHint string) string {
	switch osName {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	case "linux":
		// If Agent reported a distro, normalize to glibc/musl
		if distroHint != "" {
			switch distroHint {
			case "alpine", "openwrt":
				return "musl"
			default:
				// All other Linux distros (debian, ubuntu, redhat, centos, rocky, etc.)
				// are glibc-based and share the same glibc binary.
				return "glibc"
			}
		}
		// Fallback: read local /etc/os-release
		data, err := os.ReadFile("/etc/os-release")
		if err != nil {
			return "glibc" // fallback: most common
		}
		id := parseOSReleaseID(string(data))
		switch id {
		case "alpine", "openwrt":
			return "musl"
		default:
			return "glibc"
		}
	}
	return "glibc"
}

// ListNginxReleases fetches nginx releases from qist/nginx-binaries with local platform filtering.
func (m *Manager) ListNginxReleases(repo string) ([]GitHubRelease, error) {
	return m.ListNginxReleasesForPlatform(repo, runtime.GOOS, runtime.GOARCH, "")
}

// ListNginxReleasesForPlatform fetches nginx releases, filtering by the specified OS/arch/distro.
func (m *Manager) ListNginxReleasesForPlatform(repo, osName, archName, distro string) ([]GitHubRelease, error) {
	apiURL := netutil.AccelerateGitHubURL(
		fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=10", repo),
		m.githubAccelDomain(),
	)
	req, _ := http.NewRequest("GET", apiURL, nil)
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := m.githubHTTPClient(30 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub API returned %d", resp.StatusCode)
	}

	var releases []GitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, err
	}

	for i := range releases {
		var filtered []GitHubAsset
		for _, a := range releases[i].Assets {
			if m.isMatchingNginxBinary(a.Name, osName, archName, distro) {
				filtered = append(filtered, a)
			}
		}
		releases[i].Assets = filtered
	}

	return releases, nil
}

func (m *Manager) DownloadAsset(ctx context.Context, downloadURL, name string) (string, error) {
	// 安全审计 v6 H-3：name 来自请求体，必须白名单化后再拼路径 ——
	// 否则 `name=../../../../etc/cron.d/x` 会以 root 写任意文件。
	if name != string(ProxyNginx) && name != string(ProxyCaddy) {
		return "", fmt.Errorf("unsupported proxy type %q", name)
	}
	// nginx 只允许标准命名的包：apps / bt / fhs 等变体解压布局不同，装完直接报错。
	// 列表接口已经过滤，这里再挡一次手填 download_url 的绕过。
	if name == string(ProxyNginx) {
		base := downloadURL
		if i := strings.LastIndex(base, "/"); i >= 0 {
			base = base[i+1:]
		}
		if i := strings.IndexAny(base, "?#"); i >= 0 {
			base = base[:i]
		}
		if _, _, ok := standardNginxAssetName(base); !ok {
			return "", fmt.Errorf("unsupported nginx package %q: only nginx_{version}_{libc}_{arch} assets are supported", base)
		}
	}
	os.MkdirAll(m.binDir, 0750)
	binaryName := m.binaryName(name)
	destPath, err := safepath.ResolveUnder(m.binDir, binaryName)
	if err != nil {
		return "", err
	}

	accelURL := netutil.AccelerateGitHubURL(downloadURL, m.githubAccelDomain())
	req, _ := http.NewRequestWithContext(ctx, "GET", accelURL, nil)
	// 二进制包有十几到几十 MB，直连 GitHub 实测只有约 80KB/s，5 分钟会在下载
	// 中途超时（任务报 "download caddy: context deadline exceeded"，界面却已提示成功）。
	// 与 Agent 自更新一致，给到 30 分钟。
	client := m.githubHTTPClient(30 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return "", fmt.Errorf("download returned %d", resp.StatusCode)
	}

	if strings.HasSuffix(strings.ToLower(downloadURL), ".tar.gz") {
		return m.extractFromTarGz(resp.Body, name, destPath)
	}

	tmpPath := destPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return "", err
	}
	f.Close()

	if err := os.Rename(tmpPath, destPath); err != nil {
		os.Remove(tmpPath)
		return "", err
	}
	os.Chmod(destPath, 0755)
	return destPath, nil
}

func (m *Manager) extractFromTarGz(reader io.Reader, name, destPath string) (string, error) {
	gz, err := gzip.NewReader(reader)
	if err != nil {
		return "", err
	}
	defer gz.Close()

	var binaryFound bool
	tr := tar.NewReader(gz)

	// For nginx: track whether lua/conf directories were extracted
	var luaExtracted bool

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		// 只接受普通文件：symlink/hardlink/设备文件可直接逃出目标目录或改写系统文件。
		if header.Typeflag != tar.TypeReg {
			continue
		}

		baseName := filepath.Base(header.Name)

		// Extract binary
		if baseName == name || baseName == name+".exe" || strings.HasPrefix(baseName, name+"-") {
			tmpPath := destPath + ".tmp"
			f, err := os.Create(tmpPath)
			if err != nil {
				return "", err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				os.Remove(tmpPath)
				return "", err
			}
			f.Close()
			if err := os.Rename(tmpPath, destPath); err != nil {
				os.Remove(tmpPath)
				return "", err
			}
			os.Chmod(destPath, 0755)
			binaryFound = true
		}

		// Extract nginx lua/ directory to dataDir/proxy/lua/
		if name == "nginx" && strings.Contains(header.Name, "/lua/") {
			// Determine the sub-path after "nginx/lua/"
			idx := strings.Index(header.Name, "/lua/")
			if idx >= 0 {
				subPath := header.Name[idx+len("/lua/"):]
				if subPath != "" {
					// 安全审计 v6 H-3：tar 条目名可含 `..`，必须解析到 proxy/lua 之下。
					luaRoot := filepath.Join(m.dataDir, "proxy", "lua")
					outPath, perr := safepath.ResolveUnder(luaRoot, subPath)
					if perr != nil {
						log.Printf("proxy %s: skip unsafe lua entry %q: %v", name, header.Name, perr)
						continue
					}
					if err := os.MkdirAll(filepath.Dir(outPath), 0755); err == nil {
						if f, err := os.Create(outPath); err == nil {
							io.Copy(f, tr)
							f.Close()
							luaExtracted = true
						}
					}
				}
			}
		}

		// Extract mime.types for nginx (to proxy config dir)
		if name == "nginx" && baseName == "mime.types" {
			mimePath := filepath.Join(m.dataDir, "proxy", "mime.types")
			if err := os.MkdirAll(filepath.Dir(mimePath), 0750); err == nil {
				if f, err := os.Create(mimePath); err == nil {
					io.Copy(f, tr)
					f.Close()
					log.Printf("extracted mime.types to proxy/")
				}
			}
		}

	}

	// Patch WAF config.lua with correct paths after lua extraction
	if name == "nginx" && luaExtracted {
		m.patchWAFConfig()
		// Remove the old rule-config directory from proxy/lua/waf/ —
		// rules are now unified under proxy/waf-rules/ (pushed by WAF syncer).
		// The nginx tar.gz still includes rule-config, so delete it after extraction.
		oldRuleDir := filepath.Join(m.dataDir, "proxy", "lua", "waf", "rule-config")
		if _, err := os.Stat(oldRuleDir); err == nil {
			os.RemoveAll(oldRuleDir)
			log.Printf("removed obsolete proxy/lua/waf/rule-config/ directory")
		}
		// WAF 配置/规则的重新落地统一放在解包末尾（nginx/caddy 共用）。
		// Chown lua directory to nginx user so worker process can read files
		luaDir := filepath.Join(m.dataDir, "proxy", "lua")
		if nginxUID, nginxGID, err := lookupNginxUser(); err == nil {
			filepath.Walk(luaDir, func(path string, info os.FileInfo, err error) error {
				if err == nil {
					os.Chown(path, nginxUID, nginxGID)
				}
				return nil
			})
			log.Printf("chown proxy/lua/ to nginx user (%d:%d)", nginxUID, nginxGID)
		}
		// Ensure proxy dir is accessible (0755, not 0750)
		os.Chmod(filepath.Join(m.dataDir, "proxy"), 0755)
		// Ensure logs dir is owned by nginx so WAF can create log files
		logsDir := filepath.Join(m.dataDir, "logs")
		os.MkdirAll(logsDir, 0775)
		if nginxUID, nginxGID, err := lookupNginxUser(); err == nil {
			os.Chown(logsDir, nginxUID, nginxGID)
		}
	}

	// nginx/caddy 安装或更新完成：立即触发 WAF 规则下载与落地。
	// 用户要求"装了代理就自动有完整规则"，不再依赖手动点同步。
	if m.onProxyInstalled != nil && (name == "nginx" || name == "caddy") {
		m.onProxyInstalled(context.Background(), name)
		log.Printf("re-synced WAF rules/config from DB after %s install", name)
	}

	// 解包后必须再校正一次权限：lua 是随 nginx 包一起更新落盘的（root:root 0600），
	// 只靠启动时修一次不够 —— 换包/重装后 WAF 会在 worker 里读不到脚本。
	if name == "nginx" || name == "caddy" {
		if err := EnsureRuntimePermissions(m.dataDir); err != nil {
			log.Printf("proxy %s: ensure runtime permissions after extract: %v", name, err)
		}
	}

	if !binaryFound {
		return "", fmt.Errorf("binary %q not found in archive", name)
	}
	return destPath, nil
}

// ReadConfigFile reads the config file from disk.
func (m *Manager) ReadConfigFile(proxyType ProxyType) (string, error) {
	relPath := m.GetConfigPath(proxyType)
	if relPath == "" {
		return "", fmt.Errorf("unknown proxy type")
	}
	fullPath := filepath.Join(m.dataDir, relPath)
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return "", nil
	}
	return string(data), nil
}

// WriteConfigFile writes config to disk file only.
func (m *Manager) WriteConfigFile(proxyType ProxyType, config string) error {
	relPath := m.GetConfigPath(proxyType)
	if relPath == "" {
		return fmt.Errorf("unknown proxy type")
	}
	fullPath := filepath.Join(m.dataDir, relPath)
	os.MkdirAll(filepath.Dir(fullPath), 0750)
	return os.WriteFile(fullPath, []byte(config), 0644)
}

// ValidateConfig validates a proxy config file content.
func (m *Manager) ValidateConfig(proxyType ProxyType, config string) error {
	// Write to temp file and validate.
	// ⚠ 必须放在代理配置目录（data/proxy）而不是 data/tmp ✗：生成的配置里有
	// `include mime.types`、`ssl_dhparam ../ssl/dhparam.pem` 这类**相对路径**，
	// nginx/caddy 按配置文件所在目录解析 → 放在 tmp 下会永远报找不到文件，
	// 导致「自定义配置」保存校验必然失败 ✓。
	tmpDir := m.configDir
	if tmpDir == "" {
		tmpDir = filepath.Join(m.dataDir, "proxy")
	}
	os.MkdirAll(tmpDir, 0755)
	tmpFile := filepath.Join(tmpDir, string(proxyType)+"_validate.conf")
	if err := os.WriteFile(tmpFile, []byte(config), 0644); err != nil {
		return err
	}
	defer os.Remove(tmpFile)

	info := m.DetectProxy(proxyType)
	if !info.Installed {
		return nil // Can't validate without binary
	}

	var cmd *exec.Cmd
	switch proxyType {
	case ProxyNginx:
		cmd = exec.Command(info.Path, "-t", "-c", tmpFile)
	case ProxyCaddy:
		cmd = exec.Command(info.Path, "validate", "--config", tmpFile, "--adapter", "caddyguardfile")
	default:
		return nil
	}
	// 与真实启动保持一致的工作目录：配置里的 logs/、runtime/、../ssl/ 等相对路径
	// 都按 dataDir 解析（面板进程自身 cwd 是 /opt/corefusion，不是 data）。
	cmd.Dir = m.dataDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return nil
}

// ReloadProxy sends reload signal to running proxy.
func (m *Manager) ReloadProxy(ctx context.Context, proxyType ProxyType) error {
	switch proxyType {
	case ProxyNginx:
		// Test config first, then reload
		info := m.DetectProxy(proxyType)
		if !info.Installed {
			// Not installed — silently skip. This happens when WAF changes
			// trigger reload for both nginx and caddy but only one is installed.
			log.Printf("proxy %s: not installed, skipping reload", proxyType)
			return nil
		}
		if info.Status != "running" {
			// Not running — config is on disk, will take effect on next start.
			log.Printf("proxy %s: not running (state=%s), skipping reload", proxyType, info.Status)
			return nil
		}
		binPath := info.Path
		configPath := m.GetConfigPath(proxyType) // 面板托管：相对 dataDir 的 proxy/nginx.conf ✓
		cmdDir := m.dataDir
		// ⚠ 节点上跑的可能是**外部 nginx**（非面板托管）✗：它的配置文件不在 dataDir/proxy 下，
		// 例如系统自带 `/apps/nginx/sbin/nginx -c /etc/nginx/nginx.conf` ✓。
		// 这时拿面板托管的 proxy/nginx.conf 去测只会报"配置文件不存在"✗，任务直接失败 ✓。
		// 因此优先采用**运行中 nginx 自己的**二进制与配置文件 ✓（真机踩到过 ✓）。
		if rbin, rconf, rcwd := detectRunningNginx(); rbin != "" {
			binPath = rbin
			if rcwd != "" {
				cmdDir = rcwd
			}
			// 运行中的 nginx 带 `-c` 就用它的配置文件 ✓；没带（用编译默认配置启动）则取
			// `nginx -V` 里的 `--conf-path=` ✓。二者都拿不到时才回退面板托管路径 ✓。
			if rconf != "" {
				configPath = rconf
			} else if compiled := nginxCompiledConfPath(rbin); compiled != "" {
				configPath = compiled
			}
			log.Printf("proxy nginx: reloading running nginx (bin=%s) with config %s", binPath, configPath)
		} else if strings.HasPrefix(binPath, m.dataDir) {
			// 找不到运行中的 nginx（异常）→ 沿用托管口径：二进制按 dataDir 相对路径执行 ✓
			binPath, _ = filepath.Rel(m.dataDir, binPath)
		}
		// Test config
		testCmd := exec.Command(binPath, "-t", "-c", configPath)
		testCmd.Dir = cmdDir
		if out, err := testCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("nginx config test failed: %s", strings.TrimSpace(string(out)))
		}
		// Reload with config file
		reloadCmd := exec.Command(binPath, "-c", configPath, "-s", "reload")
		reloadCmd.Dir = cmdDir
		return reloadCmd.Run()
	case ProxyCaddy:
		// Caddy supports in-process hot config reload via "caddy reload" command.
		info := m.DetectProxy(proxyType)
		if !info.Installed {
			// Not installed — silently skip.
			log.Printf("proxy %s: not installed, skipping reload", proxyType)
			return nil
		}
		if info.Status != "running" {
			// Not running — config is on disk, will be picked up on next start.
			log.Printf("proxy %s: not running (state=%s), skipping reload", proxyType, info.Status)
			return nil
		}
		binPath := info.Path
		if strings.HasPrefix(binPath, m.dataDir) {
			binPath, _ = filepath.Rel(m.dataDir, binPath)
		}
		configPath := m.GetConfigPath(proxyType)
		reloadCmd := exec.Command(binPath, "reload", "--config", configPath, "--adapter", "caddyguardfile")
		reloadCmd.Dir = m.dataDir
		if out, err := reloadCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("caddy reload failed: %s", strings.TrimSpace(string(out)))
		}
		return nil
	}
	return fmt.Errorf("unsupported proxy type")
}

// patchWAFConfig rewrites the WAF config.lua with paths matching this installation.
// Uses relative paths (relative to the nginx working directory = dataDir) so the
// same config.lua works on both the panel and remote Agents without modification.
// - "logs" resolves to dataDir/logs (CWD = dataDir when nginx starts)
// - "proxy/waf-rules" resolves to dataDir/proxy/waf-rules (unified rule dir)
//
// Note: config.lua lives at proxy/lua/waf/config.lua (part of the Lua source
// tree), but config_rule_dir inside it points to the unified rule directory.
func (m *Manager) patchWAFConfig() {
	configPath := filepath.Join(m.dataDir, "proxy", "lua", "waf", "config.lua")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return
	}
	content := string(data)
	// Replace log dir with relative path (works on panel AND agent)
	content = strings.Replace(content,
		"config_log_dir = \"/apps/nginx/log/\"",
		"config_log_dir = \"logs\"",
		1)
	// Replace rule dir with unified relative path
	content = strings.Replace(content,
		"config_rule_dir = \"/apps/nginx/conf/waf/rule-config\"",
		"config_rule_dir = \"proxy/waf-rules\"",
		1)
	// Also handle previously-patched configs that used the old path
	content = strings.Replace(content,
		"config_rule_dir = \"proxy/lua/waf/rule-config\"",
		"config_rule_dir = \"proxy/waf-rules\"",
		1)
	if err := os.WriteFile(configPath, []byte(content), 0644); err == nil {
		log.Printf("patched WAF config.lua with relative paths (log_dir=logs, rule_dir=proxy/waf-rules)")
	}
	// Remove the old rule-config directory — rules are now unified under
	// proxy/waf-rules/. The nginx tar.gz still includes rule-config, so
	// delete it here as a safety net (also catches upgrades from old versions).
	oldRuleDir := filepath.Join(m.dataDir, "proxy", "lua", "waf", "rule-config")
	if _, err := os.Stat(oldRuleDir); err == nil {
		os.RemoveAll(oldRuleDir)
		log.Printf("removed obsolete proxy/lua/waf/rule-config/ directory (patchWAFConfig)")
	}
}

// SNISettings contains SNI routing configuration.
type SNISettings struct {
	Enabled    bool   `json:"enabled"`
	ListenPort string `json:"listen_port"`
	LocalPort  string `json:"local_port"`
	// DefaultTarget 是 SNI 未匹配时的默认后端（未知 SNI 的 TLS 流量）。
	// 空 = 使用 fallback 规则；再空 = 127.0.0.1:<LocalPort>。
	DefaultTarget      string   `json:"default_target"`
	ProxyProtocolRules []string `json:"proxy_protocol_rules"`
}

// BatchUpdatePorts updates HTTPS site listen ports and domain suffixes.
// Caddy: adds/removes :port suffix on domain (e.g. example.com -> example.com:8443).
// Nginx: only changes listen_port, domain stays unchanged.
// Only affects sites with TLS (cert_path set) — port 80 HTTP sites are untouched.
// publicHTTPSPort 是**公网 HTTPS 的入口端口** ✓ —— 一键迁移只针对监听它的站点 ✓。
//
// ⚠ 不能用设置里的 `default_https_port` 当判断依据 ✗：前端点「一键迁移」会**先把它改成**
// 迁移目标端口（如 8443 ✓）再调本接口 ✓ → 那时它已不是"源端口" ✗，结果"一个站点都迁不动" ✗
// （真机实测踩到 ✓：443 的站点没被迁移 ✓、日志却是 updated:1 ✗）。所以这里用字面 443 ✓。
const publicHTTPSPort = "443"

// BatchUpdatePorts updates HTTPS site listen ports and proxy_protocol.
//
// 迁移（enable=true）针对当前监听公网 443、或 fromPort（旧本地 HTTPS 端口）的站点；
// l4/sni/reality 与其它自定义端口的站点不动。
// 回滚（enable=false）只还原"当前正监听迁移端口"的那批。
func (m *Manager) BatchUpdatePorts(ctx context.Context, serverID int64, port string, enable bool) (int, error) {
	return m.BatchUpdatePortsFrom(ctx, serverID, port, "", enable)
}

// BatchUpdatePortsFrom 支持显式指定源端口 fromPort（见 NginxManager 同名方法说明）。
func (m *Manager) BatchUpdatePortsFrom(ctx context.Context, serverID int64, port, fromPort string, enable bool) (int, error) {
	sites, err := m.siteRepo.List(ctx, serverID)
	if err != nil {
		return 0, err
	}

	count := 0
	for _, site := range sites {
		// l4/sni/**Reality** 这些模板本来就不监听 443 ✓（Reality 固定用 9443 之类 ✓），
		// 一起改会把站点直接搞坏 ✗（用户报的 bug ✓）。
		if site.Template == "l4" || site.Template == "sni" || site.Template == "reality" {
			continue
		}
		// Only migrate HTTPS sites (have TLS cert), skip plain HTTP
		if site.CertPath == "" {
			continue
		}

		if site.ProxyType == "nginx" {
			// Nginx: change listen_port and proxy_protocol
			if enable {
				// 已在目标端口且已开 PROXY → 幂等跳过。
				if site.ListenPort == port && site.ProxyProtocol {
					continue
				}
				// 迁 443 或 fromPort（旧的本地 HTTPS 端口，如 8443 → 7443）；
				// fromPort 为空时迁所有有证书的非特殊站点。
				if fromPort != "" && site.ListenPort != publicHTTPSPort && site.ListenPort != fromPort {
					continue
				}
				site.ListenPort = port
				site.ProxyProtocol = true
			} else {
				// 回滚只还原当初被迁移的（现在正监听迁移端口 ✓），别的站点不碰 ✓
				if site.ListenPort != port {
					continue
				}
				site.ListenPort = publicHTTPSPort
				site.ProxyProtocol = false
			}
		} else {
			// Caddy: add/remove :port suffix on domain
			domain := site.Domain
			if enable {
				// 已在目标端口 → 幂等跳过。
				if strings.HasSuffix(domain, ":"+port) {
					continue
				}
				if fromPort != "" {
					switch {
					case !strings.Contains(domain, ":"):
						// 公网 443，直接迁移
					case strings.HasSuffix(domain, ":"+fromPort):
						domain = strings.TrimSuffix(domain, ":"+fromPort)
					default:
						// 自定义端口 / Reality 的 `:9443` 等 → 跳过
						continue
					}
				} else if strings.Contains(domain, ":") {
					continue
				}
				site.Domain = domain + ":" + port
			} else {
				// 回滚只去掉**正是这次迁移加上的**后缀 ✓
				//（原来无脑去掉最后一个 `:xx` ✗ → 会把 `:9443` 这类站点改坏 ✗）
				suffix := ":" + port
				if !strings.HasSuffix(domain, suffix) {
					continue
				}
				site.Domain = strings.TrimSuffix(domain, suffix)
			}
		}

		if err := m.siteRepo.Update(ctx, &site); err != nil {
			continue
		}
		count++
	}
	return count, nil
}

// DeleteAllSNI deletes all SNI template sites from the database.
func (m *Manager) DeleteAllSNI(ctx context.Context, serverID int64) (int, error) {
	return m.DeleteByTemplate(ctx, serverID, "sni")
}

// ToggleSNIEnabled enables or disables all SNI template sites without deleting them.
// When disabled, rules stay in DB but won't be used in config generation.
func (m *Manager) ToggleSNIEnabled(ctx context.Context, serverID int64, proxyType string, enabled bool) (int, error) {
	sites, err := m.siteRepo.List(ctx, serverID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, site := range sites {
		if site.Template == "sni" && (proxyType == "" || site.ProxyType == proxyType) {
			site.Enabled = enabled
			if err := m.siteRepo.Update(ctx, &site); err != nil {
				continue
			}
			count++
		}
	}
	return count, nil
}

// DeleteAllL4 deletes all L4 template sites from the database.
func (m *Manager) DeleteAllL4(ctx context.Context, serverID int64) (int, error) {
	return m.DeleteByTemplate(ctx, serverID, "l4")
}

// DeleteByTemplate deletes all sites with the given template.
func (m *Manager) DeleteByTemplate(ctx context.Context, serverID int64, template string) (int, error) {
	sites, err := m.siteRepo.List(ctx, serverID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, site := range sites {
		if site.Template == template {
			if err := m.siteRepo.Delete(ctx, site.ID); err != nil {
				continue
			}
			count++
		}
	}
	return count, nil
}

// GetL4Enabled reads L4 enabled state from database for a specific server.
// 每个节点只读自己的键，缺失即关闭。
func (m *Manager) GetL4Enabled(ctx context.Context, serverID int64) bool {
	if m.settingStore == nil {
		return false
	}
	key := "proxy.l4_enabled"
	if serverID > 1 {
		key = fmt.Sprintf("proxy.l4_enabled.%d", serverID)
	}
	v, err := m.settingStore.GetByKey(ctx, key)
	return err == nil && v == "true"
}

// SetL4Enabled saves L4 enabled state to database for a specific server.
func (m *Manager) SetL4Enabled(ctx context.Context, serverID int64, enabled bool) error {
	if m.settingStore == nil {
		return nil
	}
	key := "proxy.l4_enabled"
	if serverID > 1 {
		key = fmt.Sprintf("proxy.l4_enabled.%d", serverID)
	}
	v := "false"
	if enabled {
		v = "true"
	}
	return m.settingStore.Set(ctx, key, v)
}

// isHTTPStatusCode 判断字符串是否为合法 HTTP 状态码（100-599）。
// 用于 return_code 模板：非法输入一律回退 204，避免生成非法 nginx/caddy 配置。
func isHTTPStatusCode(code string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(code))
	if err != nil {
		return false
	}
	return n >= 100 && n <= 599
}
