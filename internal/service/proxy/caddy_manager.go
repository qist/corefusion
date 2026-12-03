package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"corefusion/internal/model/entity"
	"corefusion/internal/store/repository"
)

// CaddyManager handles Caddy-specific site management and config generation.
type CaddyManager struct {
	dataDir   string
	configDir string
	siteRepo  *repository.CaddySiteRepository
	// certRepo 用于把同域名的**多张**证书一起挂到站点上 ✓（ECC + RSA 双证书 ✓）。
	// 允许为 nil ✓（未注入时退化为"只用站点自配的那组" ✓）。
	certRepo     *repository.CertificateRepository
	settingStore SettingStore
	// nodeServerRepo is used to detect mirror nodes and resolve their primary
	// server ID for config generation. When set, GenerateConfigForServer checks
	// if the target is a mirror and uses the primary's server_id to query sites.
	nodeServerRepo *repository.NodeServerRepository
	// inboundRepo 用于把「被 SNI 前置代理承载的 REALITY 入站」的 serverNames
	// 自动派生为 SNI 转发规则（见 sni_from_reality.go）。可为 nil。
	inboundRepo *repository.InboundConfigRepository
}

// SetInboundConfigRepo 注入入站仓储（REALITY serverNames → SNI 规则自动派生）。
func (m *CaddyManager) SetInboundConfigRepo(repo *repository.InboundConfigRepository) {
	m.inboundRepo = repo
}

// 节点归属（serverID）一律由调用方按参数传入，manager 不保存每请求可变的共享状态。
// 原因见 isLocalTarget 的注释：handlers 曾用 SetServerID/SetIsLocal 改共享单例，
// 并发访问不同节点时会互相覆盖。

// SetCertificateRepo 注入证书仓储 ✓（用于生成"双证书"配置 ✓）。
func (m *CaddyManager) SetCertificateRepo(repo *repository.CertificateRepository) {
	m.certRepo = repo
}

// SetNodeServerRepo sets the node server repository for mirror node detection.
// When set, GenerateConfigForServer will check if the target is a mirror node
// and use its primary's server_id to query caddy_sites, SNI settings, and WAF.
func (m *CaddyManager) SetNodeServerRepo(repo *repository.NodeServerRepository) {
	m.nodeServerRepo = repo
}

// NewCaddyManager creates a new CaddyManager.
func NewCaddyManager(dataDir string, siteRepo *repository.CaddySiteRepository, settingStore SettingStore) *CaddyManager {
	absDir := dataDir
	if !filepath.IsAbs(dataDir) {
		if abs, err := filepath.Abs(dataDir); err == nil {
			absDir = abs
		}
	}
	return &CaddyManager{
		dataDir:      absDir,
		configDir:    filepath.Join(absDir, "proxy"),
		siteRepo:     siteRepo,
		settingStore: settingStore,
	}
}

// --- Site CRUD ---

func (m *CaddyManager) ListSites(ctx context.Context, serverID int64) ([]entity.CaddySite, error) {
	return m.siteRepo.List(ctx, serverID)
}

func (m *CaddyManager) CreateSite(ctx context.Context, serverID int64, site *entity.CaddySite) error {
	// ⚠ 用按参数判断的 isLocalTarget ✓，**不是**共享的 m.isLocal ✗（见其注释 ✓）。
	if (site.Template == "portal_forward" || site.Template == "subscription_forward" || site.Template == "panel_forward") && !m.isLocalTarget(ctx, serverID) {
		return fmt.Errorf("%s sites can only be created on the panel node", site.Template)
	}
	if site.ServerID == 0 {
		site.ServerID = serverID
	}
	// 派生字段落地 DB ✓：portal_forward/subscription_forward 的 upstream/path 由系统设置派生，
	// 以前只在生成配置时临时注入 → DB 永远为空 ✗。此处统一落地 ✓。
	m.fillForwardDerivedFields(ctx, site)
	normalizeCaddySiteDomain(site)
	return m.siteRepo.Create(ctx, site)
}

func (m *CaddyManager) GetSite(ctx context.Context, id int64) (*entity.CaddySite, error) {
	return m.siteRepo.GetByID(ctx, id)
}

func (m *CaddyManager) UpdateSite(ctx context.Context, site *entity.CaddySite) error {
	// 派生字段落地 DB ✓（同 CreateSite）。
	m.fillForwardDerivedFields(ctx, site)
	normalizeCaddySiteDomain(site)
	return m.siteRepo.Update(ctx, site)
}

func (m *CaddyManager) DeleteSite(ctx context.Context, id int64) error {
	return m.siteRepo.Delete(ctx, id)
}

// --- Config Generation ---

// GenerateConfig assembles the full Caddyfile from all enabled sites.
func (m *CaddyManager) GenerateConfig(ctx context.Context, serverID int64) (string, error) {
	return m.GenerateConfigForServer(ctx, serverID)
}

// resolveSourceServerID checks if the given serverID is a mirror node.
// If it is, returns the primary server's ID and true.
// Otherwise, returns the original serverID and false.
func (m *CaddyManager) resolveSourceServerID(ctx context.Context, serverID int64) (int64, bool) {
	if m.nodeServerRepo == nil {
		return serverID, false
	}
	server, err := m.nodeServerRepo.GetByID(ctx, serverID)
	if err != nil || server == nil {
		return serverID, false
	}
	if server.NodeType == entity.NodeTypeMirror && server.PartnerServerID > 0 {
		return server.PartnerServerID, true
	}
	return serverID, false
}

// isLocalTarget 判断「**这份配置要落到哪个节点**」是不是本机（面板）✓。
//
// ⚠ 不能用共享状态 ✗：历史上 handlers 每请求调 SetIsLocal 改写单例 ✓，本机/远程请求
// **交错**时会互相覆盖 ✗（实测踩到 ✓：对 node 1 生成配置时被别的请求置为 false ✗，
// 文件校验没生效 ✗，缺文件的证书照样写进配置 ✗）。该字段已彻底移除 ✓。
//
// 判断只认**本次调用的 serverID 参数** ✓，与任何共享状态无关 ✓。
func (m *CaddyManager) isLocalTarget(ctx context.Context, serverID int64) bool {
	if serverID == 1 { // NodeServer 表里 id=1 就是 "Local (Panel)" ✓
		return true
	}
	if m.nodeServerRepo == nil {
		return false
	}
	srv, err := m.nodeServerRepo.GetByID(ctx, serverID)
	if err != nil || srv == nil {
		return false
	}
	return srv.IsLocal
}

// GenerateConfigForServer assembles the full Caddyfile from all enabled sites for a specific server.
// If the target server is a mirror node, sites and settings are fetched from
// the primary server's data (partner_server_id). This ensures mirrors get the
// same Caddyfile as the primary without needing separate DB records.
func (m *CaddyManager) GenerateConfigForServer(ctx context.Context, serverID int64) (string, error) {
	// Determine the source server ID for site/SNI/WAF queries.
	// For mirror nodes, use the primary's server_id.
	sourceServerID, isMirror := m.resolveSourceServerID(ctx, serverID)
	if isMirror {
		log.Printf("[CaddyManager] server %d is mirror, using source server %d for sites", serverID, sourceServerID)
	}

	sites, err := m.siteRepo.ListEnabled(ctx, sourceServerID)
	if err != nil {
		return "", err
	}
	sites = m.withDerivedSNISites(ctx, sourceServerID, sites)
	return m.GenerateConfigForSites(ctx, serverID, sourceServerID, sites)
}

// withDerivedSNISites 把 REALITY 入站的 serverNames 补进 SNI 转发规则（不落库，
// 显式站点优先）。与 nginx 侧同一口径，见 sni_from_reality.go。
func (m *CaddyManager) withDerivedSNISites(ctx context.Context, serverID int64, sites []entity.CaddySite) []entity.CaddySite {
	if m.inboundRepo == nil {
		return sites
	}
	// SNI 总开关关闭时不派生任何规则（派生规则只在 443 SNI 分流里才有意义）。
	sniSettings, err := m.GetSNISettingsForServer(ctx, serverID)
	if err != nil || sniSettings == nil || !sniSettings.Enabled {
		return sites
	}
	cfgs, err := m.inboundRepo.ListByServerID(ctx, serverID)
	if err != nil {
		log.Printf("[CaddyManager] list inbounds for SNI derivation failed: %v", err)
		return sites
	}
	var rules []derivedSNIRule
	for _, cfg := range cfgs {
		rules = append(rules, SNIRulesFromInbound(cfg)...)
	}
	return mergeDerivedCaddySNISites(serverID, sites, rules)
}

// PreviewSiteConfig 用「已有站点 + 正在编辑的草稿」生成完整 Caddyfile，
// 与真实落盘同源（前端不再自己拼预览，避免预览与实际不一致）。
func (m *CaddyManager) PreviewSiteConfig(ctx context.Context, serverID int64, draft entity.CaddySite) (string, error) {
	sourceServerID, _ := m.resolveSourceServerID(ctx, serverID)
	sites, err := m.siteRepo.ListEnabled(ctx, sourceServerID)
	if err != nil {
		return "", err
	}
	merged := make([]entity.CaddySite, 0, len(sites)+1)
	for _, s := range sites {
		// 编辑已有站点：按 ID 替换。若按 domain/path/template 匹配，改了域名或路径后
		// 旧行匹配不上 → 预览里新旧两份配置同时出现（与 nginx 侧同一问题）。
		if draft.ID > 0 {
			if s.ID == draft.ID {
				continue
			}
		} else if s.Domain == draft.Domain && s.Path == draft.Path && s.Template == draft.Template {
			continue
		}
		merged = append(merged, s)
	}
	draft.ServerID = sourceServerID
	draft.Enabled = true
	merged = append(merged, draft)
	return m.GenerateConfigForSites(ctx, serverID, sourceServerID, merged)
}

// caddySiteProxyProtocolVersion 返回该站点实际要发送的 PROXY Protocol 版本：
// "off" / "v1" / "v2"。
//
// 优先级：显式版本（off/v1/v2）> 旧布尔开关（true = v2，保持升级前行为）。
// Caddy 的 PP 属于单条 layer4 路由，因此每个 SNI/L4 站点可以独立选择。
func caddySiteProxyProtocolVersion(site entity.CaddySite) string {
	switch NormalizeProxyProtocolVersion(site.ProxyProtocolVersion) {
	case "off":
		return "off"
	case "v1":
		return "v1"
	case "v2":
		return "v2"
	}
	if site.ProxyProtocol {
		return "v2"
	}
	return "off"
}

// GenerateConfigForSites 是 Caddyfile 生成主体：预览与正式生成共用。
func (m *CaddyManager) GenerateConfigForSites(ctx context.Context, serverID, sourceServerID int64, sites []entity.CaddySite) (string, error) {
	// Read SNI settings for proxy_protocol rules from the primary
	sniSettings, _ := m.GetSNISettingsForServer(ctx, sourceServerID)

	var sb strings.Builder
	var httpSites []entity.CaddySite
	var l4Sites []entity.CaddySite
	var realitySites []entity.CaddySite
	sniByPort := make(map[string][]entity.CaddySite)

	for _, site := range sites {
		if site.Template == "sni" {
			// SNI 总开关关闭时，库里的 sni 规则（含显式规则）一律不生成；
			// 关闭状态下只保留 L4 等非 SNI 规则。
			if sniSettings == nil || !sniSettings.Enabled {
				continue
			}
			// Caddy 的 layer4 站点地址只接受 `:端口`。迁移/复用 nginx 规则时 Path 里
			// 可能带 IP（如 203.0.113.10:443 / [::]:443）——直接拼会生成
			// `:203.0.113.10:443` 这种非法地址，且同一端口的等价写法会被拆成多个
			// layer4 server。这里统一归一成端口（Caddy 默认监听全部地址）。
			port := listenPortOnly(canonicalListenAddr(site.Path))
			if port == "" {
				port = "443"
			}
			sniByPort[port] = append(sniByPort[port], site)
		} else if site.Template == "l4" {
			l4Sites = append(l4Sites, site)
		} else if site.Template == "reality" {
			realitySites = append(realitySites, site)
		} else {
			// portal_forward / subscription_forward：仅面板节点有效 ✓（远程节点没有
			// 面板/门户进程 ✗）。派生字段（upstream/path）统一走 fillForwardDerivedFields ✓。
			//
			// ⚠ 用按参数判断的 isLocalTarget ✓，**不是**共享的 m.isLocal ✗
			//   （m.isLocal 每请求被改写 ✓ → 本机/远程请求交错时会误跳过本机站点 ✗，
			//    表现为门户转发配置时有时无、重置或换端口访问又正常 ✗）。
			if site.Template == "portal_forward" || site.Template == "subscription_forward" || site.Template == "panel_forward" {
				if !m.isLocalTarget(ctx, serverID) {
					continue
				}
				m.fillForwardDerivedFields(ctx, &site)
			}
			httpSites = append(httpSites, site)
		}
	}

	hasL4 := len(l4Sites) > 0 || len(sniByPort) > 0

	// Check proxy_protocol for SNI/L4
	needPP := false
	for _, site := range l4Sites {
		if caddySiteProxyProtocolVersion(site) != "off" {
			needPP = true
			break
		}
	}
	if !needPP {
		for _, sites := range sniByPort {
			for _, site := range sites {
				if caddySiteProxyProtocolVersion(site) != "off" {
					needPP = true
					break
				}
			}
			if needPP {
				break
			}
		}
	}

	// Global options
	sb.WriteString("{\n")
	sb.WriteString("\tauto_https off\n")

	// CaddyGuard WAF global config — only generated when WAF is enabled for this node.
	// The caddyguardfile adapter injects the Guard handler into every HTTP server.
	// Use relative path so it works on both panel and remote Agents.
	wafEnabled := m.isWAFEnabledForServer(ctx, sourceServerID)
	if wafEnabled {
		sb.WriteString("\tcaddyguard {\n")
		sb.WriteString("\t\trule_dir proxy/waf-rules\n")
		sb.WriteString("\t}\n")
	}
	// When layer4 SNI is active, listener_wrappers (proxy_protocol + tls)
	// are needed for the backend HTTPS server to receive real client IP.
	// We no longer force protocols h1: the real fix for the empty response
	// bug is ensuring non-TLS sites use :80 so layer4 owns :443 exclusively.
	// Keep h1 h2 (no h3) to avoid UDP 443 conflict with layer4.
	if needPP {
		sb.WriteString("\n\tservers {\n")
		sb.WriteString("\t\tlistener_wrappers {\n")
		sb.WriteString("\t\t\tproxy_protocol {\n")
		for _, rule := range sniSettings.ProxyProtocolRules {
			sb.WriteString(fmt.Sprintf("\t\t\t\tallow %s\n", rule))
		}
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
	if hasL4 {
		sb.WriteString("\n\tlayer4 {\n")
		for _, site := range l4Sites {
			block := m.generateL4Block(&site)
			for _, line := range strings.Split(strings.TrimRight(block, "\n"), "\n") {
				sb.WriteString("\t\t" + line + "\n")
			}
		}
		// 固定端口顺序，避免 map 随机迭代导致每次生成的 Caddyfile 顺序抖动。
		sniPorts := make([]string, 0, len(sniByPort))
		for port := range sniByPort {
			sniPorts = append(sniPorts, port)
		}
		sort.Strings(sniPorts)
		for _, port := range sniPorts {
			sniSites := sniByPort[port]
			// 本地 HTTPS 端口优先级：规则自身 local_port > 设置里的 local_port > 8443。
			// 以前只看第一条规则，设置里改了端口却没建 fallback 规则时不生效。
			localPort := sniSites[0].LocalPort
			if localPort == "" {
				localPort = strings.TrimSpace(sniSettings.LocalPort)
			}
			if localPort == "" {
				localPort = "8443"
			}
			sb.WriteString(fmt.Sprintf("\t\t:%s {\n", port))
			// fallback 目标不写死：优先本节点设置里的默认后端，没有才用本节点
			// 的本地 HTTPS 端口（sni_local_port）。绝不读面板/其它节点的值。
			localFallbackTarget := strings.TrimSpace(sniSettings.DefaultTarget)
			if localFallbackTarget == "" {
				localFallbackTarget = fmt.Sprintf("127.0.0.1:%s", localPort)
			}
			var ruleFallback []string
			fallbackPP := "off"
			for _, site := range sniSites {
				domain := site.Domain
				raw := site.SNITarget
				if raw == "" {
					raw = site.Upstream
				}
				targets := splitCaddyTargets(raw)
				if len(targets) == 0 {
					if domain == "fallback" || domain == "" {
						// 兜底规则未填目标：交由本节点默认后端处理，这里不写死。
						fallbackPP = caddySiteProxyProtocolVersion(site)
						continue
					}
					targets = []string{localFallbackTarget}
				}
				if domain == "fallback" || domain == "" {
					ruleFallback = targets
					fallbackPP = caddySiteProxyProtocolVersion(site)
					continue
				}
				matcher := strings.ReplaceAll(domain, ".", "_")
				matcher = strings.ReplaceAll(matcher, "*", "wildcard")
				sb.WriteString(fmt.Sprintf("\t\t\t# SNI: %s -> %s\n", domain, strings.Join(targets, ", ")))
				sb.WriteString(fmt.Sprintf("\t\t\t@%s tls sni %s\n", matcher, domain))
				sb.WriteString(fmt.Sprintf("\t\t\troute @%s {\n", matcher))
				writeCaddyProxyBlock(&sb, "\t\t\t\t", targets, caddySiteProxyProtocolVersion(site), site.LbPolicy)
				sb.WriteString("\t\t\t}\n")
			}
			// 优先级与 nginx 一致：fallback 规则显式目标 > 设置里的默认后端 > 本地 HTTPS 端口。
			fallbackTargets := ruleFallback
			if len(fallbackTargets) == 0 {
				if dt := strings.TrimSpace(sniSettings.DefaultTarget); dt != "" {
					fallbackTargets = splitCaddyTargets(dt)
				}
			}
			if len(fallbackTargets) == 0 {
				fallbackTargets = splitCaddyTargets(fmt.Sprintf("127.0.0.1:%s", localPort))
			}
			sb.WriteString(fmt.Sprintf("\t\t\t# fallback -> %s\n", strings.Join(fallbackTargets, ", ")))
			sb.WriteString("\t\t\troute {\n")
			writeCaddyProxyBlock(&sb, "\t\t\t\t", fallbackTargets, fallbackPP, "")
			sb.WriteString("\t\t\t}\n")
			sb.WriteString("\t\t}\n")
		}
		sb.WriteString("\t}\n")
	}

	// Global named logger: all sites share a single access log file.
	// Sites reference this logger by name ("log default") instead of each
	// creating their own file. This is the recommended Caddy pattern.
	caddyLogMode := m.getCaddyLogModeForServer(ctx, serverID)
	switch caddyLogMode {
	case "off":
		// no global logger
	default: // "file"（stdout 已下线，配置生成端归一为文件）
		sb.WriteString("\n\tlog default {\n")
		sb.WriteString("\t\toutput file logs/caddy_access.log\n")
		sb.WriteString("\t\tformat json\n")
		sb.WriteString("\t}\n")
	}

	// Reality: add servers block with listener_wrappers (proxy_protocol + tls) and protocols h1 h2
	if len(realitySites) > 0 {
		for _, rs := range realitySites {
			port := strings.TrimPrefix(rs.Domain, ":")
			if port == "" {
				port = "9443"
			}
			sb.WriteString(fmt.Sprintf("\tservers 127.0.0.1:%s {\n", port))
			sb.WriteString("\t\tlistener_wrappers {\n")
			sb.WriteString("\t\t\tproxy_protocol {\n")
			sb.WriteString("\t\t\t\tallow 127.0.0.1/32\n")
			sb.WriteString("\t\t\t}\n")
			sb.WriteString("\t\t\ttls\n")
			sb.WriteString("\t\t}\n")
			sb.WriteString("\t\tprotocols h1 h2\n")
			sb.WriteString("\t}\n")
			// sing-box 入口：单独的端口，**不挂 proxy_protocol wrapper**
			// （sing-box 的 REALITY handshake 只支持 host:port，且不发 PROXY protocol）。
			if sbPort := strings.TrimSpace(rs.SingboxListenPort); sbPort != "" && sbPort != port {
				sb.WriteString(fmt.Sprintf("\tservers 127.0.0.1:%s {\n", sbPort))
				sb.WriteString("\t\tprotocols h1 h2\n")
				sb.WriteString("\t}\n")
			}
		}
	}
	sb.WriteString("}\n\n")

	// Reality: generate independent server blocks (bind 127.0.0.1, tls, no domain required)
	for _, rs := range realitySites {
		port := strings.TrimPrefix(rs.Domain, ":")
		if port == "" {
			port = "9443"
		}
		sbPort := strings.TrimSpace(rs.SingboxListenPort)
		if sbPort == port {
			sbPort = ""
		}
		sb.WriteString(fmt.Sprintf("# Reality :%s\n", port))
		if sbPort != "" {
			// 同一个站点块绑定两个本地地址：带 PP 的给 Xray，不带 PP 的给 sing-box。
			sb.WriteString(fmt.Sprintf("# Reality sing-box :%s (no proxy_protocol)\n", sbPort))
			sb.WriteString(fmt.Sprintf(":%s, :%s {\n", port, sbPort))
		} else {
			sb.WriteString(fmt.Sprintf(":%s {\n", port))
		}
		sb.WriteString("\tbind 127.0.0.1\n")
		if rs.CertPath != "" && rs.KeyPath != "" {
			sb.WriteString(fmt.Sprintf("\ttls %s %s\n", m.resolvePath(rs.CertPath), m.resolvePath(rs.KeyPath)))
		}
		if rs.CustomConfig != "" {
			for _, line := range strings.Split(strings.TrimSpace(rs.CustomConfig), "\n") {
				sb.WriteString("\t" + strings.TrimSpace(line) + "\n")
			}
		}
		sb.WriteString("}\n\n")
	}

	if len(httpSites) == 0 && !hasL4 {
		sb.WriteString(":80 {\n")
		m.writeACMEHandler(&sb, ctx, serverID, "\t")
		sb.WriteString("\trespond \"CoreFusion Proxy - OK\" 200\n")
		sb.WriteString("}\n")
		return sb.String(), nil
	}

	// Group HTTP sites by domain set — 一个站点可绑多个域名 ✓
	// 键 = 排序后的域名组（与书写顺序无关），同组站点合并到一个 Caddy site block。
	domainSites := make(map[string][]entity.CaddySite)
	domainOrder := make([]string, 0)
	groupDomains := make(map[string][]string)
	for _, site := range httpSites {
		domains := SplitDomains(site.Domain)
		key := DomainGroupKey(domains)
		if _, ok := domainSites[key]; !ok {
			domainOrder = append(domainOrder, key)
			groupDomains[key] = domains
		}
		domainSites[key] = append(domainSites[key], site)
	}
	sort.Strings(domainOrder)

	// 80 端口是否开启 ✓：存在绑定 :80 的**启用**站点 ✓
	//（domain=":80" ✓ / 以 ":80" 结尾 ✓ / 非证书站点未写端口（自动落 :80 ✓））。
	// 没开 80 就**不生成** HTTP→HTTPS 跳转 ✓（跳转块抢不到 :80、跳了也白跳 ✗）。
	port80Open := false
	for _, s := range httpSites {
		if s.Domain == ":80" || strings.HasSuffix(s.Domain, ":80") ||
			(s.CertPath == "" && s.KeyPath == "" && !strings.Contains(s.Domain, ":")) {
			port80Open = true
			break
		}
	}

	for _, groupKey := range domainOrder {
		siteList := domainSites[groupKey]
		domains := groupDomains[groupKey]
		primary := ""
		if len(domains) > 0 {
			primary = domains[0]
		}
		// Check if this domain has TLS certificates
		hasCert := false
		for _, site := range siteList {
			if site.CertPath != "" && site.KeyPath != "" {
				hasCert = true
				break
			}
		}
		// HTTP → HTTPS 自动跳转 ✓ —— 三个条件**同时满足**才生成 ✓：
		//   ① 域名有 TLS 证书（HTTPS 站点 ✓）；② 节点开了 80 端口 ✓；③ 站点开关打开 ✓（nil=开 ✓）。
		// ⚠ 全局 `auto_https off` ✓ → Caddy 不会自动生成跳转 ✗，不手动生成的话
		//   http://域名 会掉进 :80 兜底块被送到面板 ✗（真机现象：看到管理端登录页 ✗）。
		// ⚠ ACME HTTP-01 挑战必须留在 :80 ✓（CA 只走明文 80 验证 ✓），其余请求 302 到 https ✓。
		// ⚠ 跳转目标域名原样保留端口 ✓（如 domain=p.xxx.top:8443 → https://p.xxx.top:8443{uri} ✓）。
		redirectEnabled := false
		keepPort := false
		for _, s := range siteList {
			if s.RedirectHTTPS == nil || *s.RedirectHTTPS {
				redirectEnabled = true
			}
			if s.RedirectKeepPort {
				keepPort = true
			}
		}
		if hasCert && port80Open && redirectEnabled && !strings.HasSuffix(primary, ":80") {
			// 多域名：跳转块同样列出全部域名（http://a.com, http://b.com）
			redirectAddrs := make([]string, 0, len(domains))
			for _, d := range domains {
				h := d
				if cut, _, ok := strings.Cut(d, ":"); ok {
					h = cut
				}
				redirectAddrs = append(redirectAddrs, "http://"+h)
			}
			sb.WriteString("# HTTP → HTTPS redirect (auto_https is off — generated manually)\n")
			sb.WriteString(fmt.Sprintf("%s {\n", strings.Join(redirectAddrs, ", ")))
			m.writeACMEHandler(&sb, ctx, serverID, "\t")
			// 跳转必须放在 handle 兜底块里：Caddy 的指令排序中 `redir` 在 `handle` 之前，
			// 直接写 redir 会先执行、把 ACME 挑战请求也 302 掉（adapt 后 acme 路由会被丢弃）。
			// 默认剥掉站点地址里的内部端口（如 sub.example.com:8443 → sub.example.com）：
			// 客户端只会走 443，带 8443 既暴露内部端口、又会让 CDN 后面的访问失败。
			redirectHost := primary
			if !keepPort {
				redirectHost = StripPort(primary)
			}
			sb.WriteString("\thandle {\n")
			sb.WriteString(fmt.Sprintf("\t\tredir https://%s{uri} 302\n", redirectHost))
			sb.WriteString("\t}\n")
			sb.WriteString("}\n\n")
		}
		// When layer4 is active, non-TLS sites must use :80 to avoid
		// conflicting with layer4's :443 listener (SO_REUSEPORT causes
		// ~50% of connections to bypass layer4 and return empty responses).
		// Skip domains that already specify a port (e.g. ":80", "0.0.0.0:8080").
		// 多域名地址：Caddyfile 支持 `a.com, b.com { ... }` ✓
		addrs := make([]string, 0, len(domains))
		for _, d := range domains {
			if hasL4 && !hasCert && !strings.HasPrefix(d, ":") {
				addrs = append(addrs, d+":80")
			} else {
				addrs = append(addrs, d)
			}
		}
		siteAddr := strings.Join(addrs, ", ")
		sb.WriteString(fmt.Sprintf("# %s\n", primary))
		sb.WriteString(fmt.Sprintf("%s {\n", siteAddr))

		// ✅ 双证书 ✓：把同域名的多张证书（ECC + RSA ✓）写进**同一条** tls 指令 ✓，
		// Caddy 会按客户端支持能力自动挑一组 ✓。
		// ⚠ 以前取到第一条带证书的站点就 break ✗ → 另一张虽然签出来了却**白签** ✗。
		pc, pk := "", ""
		dual := true // 缺省开 ✓（entity 的 nil 语义 = true ✓）
		for _, site := range siteList {
			if site.CertPath != "" && site.KeyPath != "" {
				pc, pk = site.CertPath, site.KeyPath
				if site.DualCert != nil {
					dual = *site.DualCert
				}
				break
			}
		}
		// 双证书写法（caddy v2.11 实测确认 ✓，**两种错写法都别再试** ✗）：
		//   ✗ `tls a b c d`（4 个参数）→ adapt 报 `wrong argument count` ✗
		//   ✗ `tls { load a b }`        → load 只认**目录** ✓（源码 builtins.go:255
		//      把参数全塞进 folderLoader ✓），且目录方式要求"证书+私钥打包在同一 .pem" ✓
		//      → 我们的 cert.pem/key.pem 是分开的 ✗，provision 报
		//      `unable to open root directory ...cert.pem: not a directory` ✗
		//   ✓ **每张证书写一条 `tls <cert> <key>`** ✓ —— tls 指令在该块内可重复 ✓，
		//      两对都会进 tls app 的 `load_files`（全局累加 ✓），Caddy 按
		//      SNI + 客户端能力自动挑 ✓（`caddy validate` = adapt+provision 实测通过 ✓）。
		var checker certPairChecker
		// ⚠ 用按参数判断的 isLocalTarget ✓，**不是**共享的 m.isLocal ✗（见其注释 ✓）
		if m.isLocalTarget(ctx, serverID) {
			checker = localCertPairChecker(m.dataDir)
		}
		for _, p := range collectCertPairsForDomains(ctx, m.certRepo, domains, pc, pk, dual, checker) {
			sb.WriteString("\ttls " + m.resolvePath(p.Cert) + " " + m.resolvePath(p.Key) + "\n")
		}

		// 隐藏服务器指纹：Caddy 2.11 会写 `Server: Caddy`，reverseproxy 还会在响应头
		// 追加 `Via: 1.1 Caddy`（浏览器 DevTools / 抓包直接暴露"这是 Caddy"）。
		// `header` 的响应头删除对本 site block 的所有响应生效（reverse_proxy /
		// file_server / respond / redir 都走同一个 response writer）。
		sb.WriteString("\theader {\n")
		sb.WriteString("\t\t-Server\n")
		sb.WriteString("\t\t-Via\n")
		sb.WriteString("\t}\n")

		// ACME HTTP-01 挑战只在**该 site block 真的监听 80** 时生成：
		// CA 的 http-01 校验只访问 80，带证书的块（443）或显式非 80 端口的块里
		// 写挑战处理是死代码，还会让人误以为“已经配好了”。
		// 未生成时签发仍可用：Agent 会自检，80 空闲就临时起服务，被 nginx/caddy
		// 占用就临时加一份只服务挑战的配置（见 cmd/agent/acme_webserver.go）。
		//
		// 本机（面板）→ 挑战代理回面板；远程节点 → 服务节点本地挑战目录。
		if caddyGroupListens80(addrs, hasCert) {
			m.writeACMEHandler(&sb, ctx, serverID, "\t")
		}

		// Per-site log configuration:
		// - LogEnabled=true + LogPath=""  → use global "default" logger (unified file)
		// - LogEnabled=true + LogPath!=""  → custom per-site log file (overrides global)
		// - LogEnabled=false              → no logging for this site
		if caddyLogMode != "off" {
			siteHasLog := false
			for _, site := range siteList {
				if site.LogEnabled {
					siteHasLog = true
					if site.LogPath != "" {
						// Custom per-site log file（stdout 已下线，统一落真实文件）
						sb.WriteString("\tlog {\n")
						sb.WriteString(fmt.Sprintf("\t\toutput file %s\n", site.LogPath))
						if site.LogFormat == "json" {
							sb.WriteString("\t\tformat json\n")
						}
						sb.WriteString("\t}\n")
					} else {
						// Reference the global named logger
						sb.WriteString("\tlog default\n")
					}
					break
				}
			}
			_ = siteHasLog
		}

		seenLoc := make(map[string]bool)
		for _, site := range siteList {
			loc := normalizeLocationPath(site.Path)
			if seenLoc[loc] {
				log.Printf("[CaddyManager] %s: duplicate location %q (id=%d) skipped", primary, loc, site.ID)
				continue
			}
			seenLoc[loc] = true
			// Per-site WAF switch: when WafEnabled is explicitly false,
			// inject `caddyguard waf_enable off` into the site's route block.
			wafBypass := false
			if site.WafEnabled != nil && !*site.WafEnabled {
				wafBypass = true
			}
			// Static file server: root + file_server instead of reverse_proxy
			if site.Template == "static" {
				rootDir := strings.TrimSpace(site.Upstream)
				if rootDir == "" {
					rootDir = "/var/www"
				}
				sb.WriteString(fmt.Sprintf("\troot * %s\n", rootDir))
				sb.WriteString("\tfile_server\n")
				// Site-level custom config
				if site.CustomConfig != "" {
					for _, line := range strings.Split(strings.TrimSpace(site.CustomConfig), "\n") {
						sb.WriteString("\t" + strings.TrimSpace(line) + "\n")
					}
				}
				continue
			}
			// 回显真实客户端 IP（落地页/探测页，等价 nginx 的 echo $clientRealIp）
			if site.Template == "echo_ip" {
				sb.WriteString("\trespond \"{remote_host}\" 200\n")
				if site.CustomConfig != "" {
					for _, line := range strings.Split(strings.TrimSpace(site.CustomConfig), "\n") {
						sb.WriteString("\t" + strings.TrimSpace(line) + "\n")
					}
				}
				continue
			}
			// 直接返回状态码（探测页常用 204）
			if site.Template == "return_code" {
				code := strings.TrimSpace(site.BackendPath)
				if code == "" {
					code = strings.TrimSpace(site.Upstream)
				}
				if !isHTTPStatusCode(code) {
					code = "204"
				}
				sb.WriteString(fmt.Sprintf("\trespond \"\" %s\n", code))
				if site.CustomConfig != "" {
					for _, line := range strings.Split(strings.TrimSpace(site.CustomConfig), "\n") {
						sb.WriteString("\t" + strings.TrimSpace(line) + "\n")
					}
				}
				continue
			}
			// 整站跳转（目标放 backend_path，其次 upstream；都空则跳 https://同域名）
			if site.Template == "redirect" {
				target := strings.TrimSpace(site.BackendPath)
				if target == "" {
					target = strings.TrimSpace(site.Upstream)
				}
				if target == "" {
					target = "https://{host}"
				}
				sb.WriteString(fmt.Sprintf("\tredir %s{uri} 301\n", target))
				if site.CustomConfig != "" {
					for _, line := range strings.Split(strings.TrimSpace(site.CustomConfig), "\n") {
						sb.WriteString("\t" + strings.TrimSpace(line) + "\n")
					}
				}
				continue
			}
			// Build reverse_proxy block
			backendPath := site.BackendPath
			if backendPath == "" {
				backendPath = "/"
			}
			useRouteWrap := false  // wraps in route { ... } for WAF bypass
			useHandlePath := false // uses handle_path to strip prefix
			if loc == "/" {
				if wafBypass {
					sb.WriteString("\troute {\n")
					sb.WriteString("\t\tcaddyguard waf_enable off\n")
					sb.WriteString("\t\treverse_proxy {\n")
					useRouteWrap = true
				} else {
					sb.WriteString("\treverse_proxy {\n")
				}
			} else if backendPath == "/" {
				// Backend expects root path: use handle_path to strip the location prefix
				if wafBypass {
					sb.WriteString(fmt.Sprintf("\t@%s {\n", pathToMatcher(loc, site.ID)))
					sb.WriteString(fmt.Sprintf("\t\tpath %s*\n", loc))
					sb.WriteString("\t}\n")
					sb.WriteString(fmt.Sprintf("\troute @%s {\n", pathToMatcher(loc, site.ID)))
					sb.WriteString("\t\tcaddyguard waf_enable off\n")
					sb.WriteString(fmt.Sprintf("\t\thandle_path %s/* {\n", strings.TrimSuffix(loc, "/")))
					sb.WriteString("\t\t\treverse_proxy {\n")
					useRouteWrap = true
				} else {
					sb.WriteString(fmt.Sprintf("\thandle_path %s/* {\n", strings.TrimSuffix(loc, "/")))
					sb.WriteString("\t\treverse_proxy {\n")
				}
				useHandlePath = true
			} else {
				if wafBypass {
					sb.WriteString(fmt.Sprintf("\t@%s {\n", pathToMatcher(loc, site.ID)))
					sb.WriteString(fmt.Sprintf("\t\tpath %s*\n", loc))
					sb.WriteString("\t}\n")
					sb.WriteString(fmt.Sprintf("\troute @%s {\n", pathToMatcher(loc, site.ID)))
					sb.WriteString("\t\tcaddyguard waf_enable off\n")
					sb.WriteString(fmt.Sprintf("\t\treverse_proxy @%s {\n", pathToMatcher(loc, site.ID)))
					useRouteWrap = true
				} else {
					sb.WriteString(fmt.Sprintf("\t@%s {\n", pathToMatcher(loc, site.ID)))
					sb.WriteString(fmt.Sprintf("\t\tpath %s*\n", loc))
					sb.WriteString("\t}\n")
					sb.WriteString(fmt.Sprintf("\treverse_proxy @%s {\n", pathToMatcher(loc, site.ID)))
				}
			}
			// Multiple upstream targets
			for _, up := range strings.Split(site.Upstream, ",") {
				up = strings.TrimSpace(up)
				if up != "" {
					toUpstream := up
					if site.UpstreamTLS && site.Template != "grpc" && !strings.Contains(toUpstream, "://") {
						toUpstream = "https://" + toUpstream
					}
					sb.WriteString(fmt.Sprintf("\t\tto %s\n", toUpstream))
				}
			}
			// 回源 TLS：显式写 transport http + tls_server_name。
			// 不写的话 Caddy 会用 to 里的主机（多为 127.0.0.1）当 SNI，
			// 上游按 SNI 选证书时会拿错证书（证书域名可能是另一个名字）。
			if site.UpstreamTLS && site.Template != "grpc" && !strings.Contains(site.ProxyConfig, "transport") {
				sb.WriteString("\t\ttransport http {\n")
				sb.WriteString("\t\t\ttls\n")
				if sni := caddyUpstreamSNI(&site); sni != "" {
					sb.WriteString("\t\t\ttls_server_name " + sni + "\n")
				}
				// 回源对象多为本机内核（自签/内部签发），与 nginx 的 proxy_ssl_verify off 对齐。
				sb.WriteString("\t\t\ttls_insecure_skip_verify\n")
				sb.WriteString("\t\t}\n")
			}
			// Load balancing policy
			if site.LbPolicy != "" {
				sb.WriteString(fmt.Sprintf("\t\tlb_policy %s\n", site.LbPolicy))
			}
			sb.WriteString(m.proxyHeaders(&site))
			// Proxy-level custom config (inside reverse_proxy)
			if site.ProxyConfig != "" {
				for _, line := range strings.Split(strings.TrimSpace(site.ProxyConfig), "\n") {
					sb.WriteString("\t\t" + strings.TrimSpace(line) + "\n")
				}
			}
			if useHandlePath {
				sb.WriteString("\t\t}\n") // close reverse_proxy
				sb.WriteString("\t}\n")   // close handle_path
			} else {
				sb.WriteString("\t}\n") // close reverse_proxy
			}
			if useRouteWrap {
				sb.WriteString("\t}\n") // close route block (WAF bypass wrapper)
			}
			// Site-level custom config (outside reverse_proxy)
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

// panelAddr returns the panel address (host:port) for reverse_proxy directives.
// It reads panel.listen_port from settings, defaulting to 8080.
func (m *CaddyManager) panelAddr(ctx context.Context) string {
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
func (m *CaddyManager) portalAddr(ctx context.Context) string {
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

// independentForwardPort 返回真正独立的自定义端口：非空、非 "0"，且不同于面板主端口。
// 与 cmd/corefusion 启动逻辑一致 —— 只有该条件成立才会另起独立服务，且该服务在**根路径**对外
// （订阅 /:token、门户 /），故反代必须整域名直通、不能再带 /sub 或 /p 前缀（否则 404）。
func (m *CaddyManager) independentForwardPort(ctx context.Context, key string) string {
	if m.settingStore == nil {
		return ""
	}
	port := ""
	if v, err := m.settingStore.GetByKey(ctx, key); err == nil {
		port = strings.TrimSpace(v)
	}
	if port == "" || port == "0" {
		return ""
	}
	if lp, err := m.settingStore.GetByKey(ctx, "panel.listen_port"); err == nil && strings.TrimSpace(lp) == port {
		return ""
	}
	return port
}

// subscriptionAddr returns the subscription address (host:port) for subscription_forward.
// 有独立订阅端口 → 127.0.0.1:<port>（独立订阅引擎）；否则回退面板主端口。
func (m *CaddyManager) subscriptionAddr(ctx context.Context) string {
	if p := m.independentForwardPort(ctx, "panel.subscription_port"); p != "" {
		return "127.0.0.1:" + p
	}
	return m.panelAddr(ctx)
}

// fillForwardDerivedFields 计算并落地 portal_forward / subscription_forward 模板的**派生字段**
// （upstream 与 path）。这些字段完全由系统设置派生（panel.portal_port / panel.listen_port），
// 不依赖用户输入 ✓。
//
// ⚠ 以前它们只在生成 Caddyfile 时临时注入 ✗ → DB 里 upstream/path 永远为空 ✗
// （用户反馈"数据库没落地" ✓）。现在创建/更新/生成三处统一调用本方法 ✓，
// 保证 DB 记录与生成的 Caddyfile 一致 ✓。
func (m *CaddyManager) fillForwardDerivedFields(ctx context.Context, site *entity.CaddySite) {
	switch site.Template {
	case "portal_forward":
		site.Upstream = m.portalAddr(ctx)
		// 有独立门户端口 → 整域名直通，path 留空 ✓；
		// 否则门户与面板共用主端口 → 走 /p 路径 ✓。
		// ⚠ 独立端口判定须与启动一致（同面板端口不算独立），否则会漏掉 /p。
		if m.independentForwardPort(ctx, "panel.portal_port") != "" {
			site.Path = ""
		} else {
			site.Path = "/p"
		}
	case "subscription_forward":
		// 有独立订阅端口 → 独立订阅引擎在**根路径**服务（/:token）→ 整域名直通，path 留空 ✓；
		// 否则订阅由面板进程在主端口的 /sub 路径提供 → path "/sub" ✓。
		// ⚠ 独立端口判定须与启动一致，否则反代会挂 /sub 打到根路径服务 → 404 ✗。
		site.Upstream = m.subscriptionAddr(ctx)
		if m.independentForwardPort(ctx, "panel.subscription_port") != "" {
			site.Path = ""
		} else {
			site.Path = "/sub"
		}
	case "panel_forward":
		// 面板转发：整域名直通面板主端口（根路径）。upstream 由 panel.listen_port 派生。
		site.Upstream = m.panelAddr(ctx)
		site.Path = ""
	}
}

// isWAFEnabledForServer checks if WAF is enabled for a specific server.
// Reads the per-node WAF switch from settings (proxy.waf_enabled.<serverID>).
// When WAF is disabled, no caddyguard block is generated in the Caddyfile.
func (m *CaddyManager) isWAFEnabledForServer(ctx context.Context, serverID int64) bool {
	if m.settingStore == nil {
		return false
	}
	key := "proxy.waf_enabled"
	if serverID > 1 {
		key = fmt.Sprintf("proxy.waf_enabled.%d", serverID)
	}
	v, err := m.settingStore.GetByKey(ctx, key)
	if err != nil || v == "" {
		return false
	}
	return v == "true"
}

func (m *CaddyManager) resolvePath(path string) string {
	if path == "" {
		return path
	}
	// Return relative path so config is portable across local and remote nodes.
	// Caddy runs with cmd.Dir = dataDir, so relative paths resolve correctly.
	if filepath.IsAbs(path) {
		if rel, err := filepath.Rel(m.dataDir, path); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
		return path
	}
	base := filepath.Base(m.dataDir)
	if strings.HasPrefix(path, base+"/") {
		return strings.TrimPrefix(path, base+"/")
	}
	return path
}

func (m *CaddyManager) proxyHeaders(site *entity.CaddySite) string {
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
			// 回源走 TLS ✓（入站自带 TLS 时必须 ✗，否则 grpc 握手失败 ✓）
			sb.WriteString("\t\t\ttls\n")
			// SNI：优先站点显式配置（证书域名可能不是站点域名）→ sni_target（旧配置）→ 站点域名。
			if sni := caddyUpstreamSNI(site); sni != "" {
				sb.WriteString("\t\t\ttls_server_name " + sni + "\n")
			}
			sb.WriteString("\t\t\ttls_insecure_skip_verify\n")
		} else {
			sb.WriteString("\t\t\tversions h2c\n")
		}
		sb.WriteString("\t\t}\n")
		sb.WriteString("\t\theader_up X-Real-IP {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-For {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Host {host}\n")
	case "xhttp", "httpupgrade":
		sb.WriteString("\t\theader_up Upgrade {>Upgrade}\n")
		sb.WriteString("\t\theader_up Connection {>Connection}\n")
		sb.WriteString("\t\theader_up Host {hostport}\n")
		sb.WriteString("\t\theader_up X-Real-IP {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-For {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Host {host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Proto {scheme}\n")
	case "panel_forward":
		sb.WriteString("\t\theader_up X-Real-IP {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-For {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Host {host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Proto {scheme}\n")
		// 面板实时日志等 SSE 长连接：立即刷新，不缓冲上游响应。（Caddy 默认即 -1，显式声明防回退。）
		sb.WriteString("\t\tflush_interval -1\n")
	default:
		sb.WriteString("\t\theader_up X-Real-IP {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-For {remote_host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Host {host}\n")
		sb.WriteString("\t\theader_up X-Forwarded-Proto {scheme}\n")
	}
	return sb.String()
}

func (m *CaddyManager) generateL4Block(site *entity.CaddySite) string {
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
	upstream = caddyProxyTarget(upstream)
	proto := site.L4Protocol
	if proto == "" {
		proto = "tcp"
	}
	sb.WriteString(fmt.Sprintf("# L4 %s forward on :%s\n", proto, port))
	sb.WriteString(fmt.Sprintf(":%s {\n", port))
	sb.WriteString("\troute {\n")
	if ppVersion := caddySiteProxyProtocolVersion(*site); ppVersion != "off" {
		sb.WriteString(fmt.Sprintf("\t\tproxy %s {\n", upstream))
		sb.WriteString(fmt.Sprintf("\t\t\tproxy_protocol %s\n", ppVersion))
		sb.WriteString("\t\t}\n")
	} else {
		sb.WriteString(fmt.Sprintf("\t\tproxy %s\n", upstream))
	}
	sb.WriteString("\t}\n")
	sb.WriteString("}\n")
	return sb.String()
}

// SaveAndApply generates config and writes to disk.
func (m *CaddyManager) SaveAndApply(ctx context.Context, serverID int64) (string, error) {
	config, err := m.GenerateConfig(ctx, serverID)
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

// --- SNI Management ---

func (m *CaddyManager) ToggleSNIEnabled(ctx context.Context, serverID int64, enabled bool) (int, error) {
	sites, err := m.siteRepo.List(ctx, serverID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, site := range sites {
		if site.Template == "sni" {
			site.Enabled = enabled
			if err := m.siteRepo.Update(ctx, &site); err != nil {
				continue
			}
			count++
		}
	}
	return count, nil
}

func (m *CaddyManager) DeleteAllSNI(ctx context.Context, serverID int64) (int, error) {
	return m.deleteByTemplate(ctx, serverID, "sni")
}

func (m *CaddyManager) DeleteAllL4(ctx context.Context, serverID int64) (int, error) {
	return m.deleteByTemplate(ctx, serverID, "l4")
}

func (m *CaddyManager) deleteByTemplate(ctx context.Context, serverID int64, template string) (int, error) {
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

// BatchUpdatePorts updates HTTPS site domains to add/remove port suffix.
func (m *CaddyManager) BatchUpdatePorts(ctx context.Context, serverID int64, port string, enable bool) (int, error) {
	return m.BatchUpdatePortsFrom(ctx, serverID, port, "", enable)
}

// BatchUpdatePortsFrom 支持指定源端口 fromPort（旧本地 HTTPS 端口），
// 这样把本地 HTTPS 端口从 8443 改到 7443 时能迁移已经带 `:8443` 的站点。
func (m *CaddyManager) BatchUpdatePortsFrom(ctx context.Context, serverID int64, port, fromPort string, enable bool) (int, error) {
	sites, err := m.siteRepo.List(ctx, serverID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, site := range sites {
		// l4/sni/**Reality** 这些模板本来就不监听 443 ✓（Reality 固定用 9443 之类 ✓），一起改会把站点搞坏 ✗
		if site.Template == "l4" || site.Template == "sni" || site.Template == "reality" {
			continue
		}
		if site.CertPath == "" {
			continue
		}
		domain := site.Domain
		if enable {
			// 已经在目标端口：幂等跳过，避免重复写库/计数。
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
			// 回滚只去掉**正是这次迁移加上的**后缀 ✓（原来无脑去掉最后一个 `:xx` ✗ 会改坏 `:9443` 之类 ✗）
			suffix := ":" + port
			if !strings.HasSuffix(domain, suffix) {
				continue
			}
			site.Domain = strings.TrimSuffix(domain, suffix)
		}
		if err := m.siteRepo.Update(ctx, &site); err != nil {
			continue
		}
		count++
	}
	return count, nil
}

// perNodeSNISettingsKey returns the settings key for a server ID.
// Local node (serverID=1) uses the legacy global key for backward compatibility.
// Remote nodes use a per-node key.
func perNodeSNISettingsKey(baseKey string, serverID int64) string {
	if serverID <= 1 {
		return baseKey
	}
	return fmt.Sprintf("%s.%d", baseKey, serverID)
}

// GetSNISettings reads SNI settings from database for a specific server.
func (m *CaddyManager) GetSNISettings(ctx context.Context, serverID int64) (*SNISettings, error) {
	return m.GetSNISettingsForServer(ctx, serverID)
}

// GetSNISettingsForServer reads SNI settings from database for a specific server.
func (m *CaddyManager) GetSNISettingsForServer(ctx context.Context, serverID int64) (*SNISettings, error) {
	settings := &SNISettings{
		Enabled:            false,
		ListenPort:         "443",
		LocalPort:          "8443",
		ProxyProtocolRules: []string{"127.0.0.0/8", "::1/128"},
	}
	if m.settingStore == nil {
		return settings, nil
	}

	// Try per-node keys first.
	// IMPORTANT: if the per-node key exists (even if value is "false"), use it.
	// Only fall back to the global key when the per-node key does NOT exist.
	// This prevents a remote node from inheriting the local node's "true" when
	// the remote node has explicitly disabled SNI.
	enabledKey := perNodeSNISettingsKey("proxy.sni_enabled", serverID)
	if v, err := m.settingStore.GetByKey(ctx, enabledKey); err == nil {
		// per-node key exists — use its value directly
		settings.Enabled = v == "true"
	}
	// 缺失时保持默认 false：绝不继承面板/其它节点的开关。

	listenPortKey := perNodeSNISettingsKey("proxy.sni_listen_port", serverID)
	if v, err := m.settingStore.GetByKey(ctx, listenPortKey); err == nil && v != "" {
		settings.ListenPort = v
	}

	localPortKey := perNodeSNISettingsKey("proxy.sni_local_port", serverID)
	if v, err := m.settingStore.GetByKey(ctx, localPortKey); err == nil && v != "" {
		settings.LocalPort = v
	}

	// 默认后端：per-node 键存在（含空值）就以它为准，避免远程节点继承本机旧值。
	defaultKey := perNodeSNISettingsKey("proxy.sni_default_target", serverID)
	if v, err := m.settingStore.GetByKey(ctx, defaultKey); err == nil {
		settings.DefaultTarget = v
	}

	rulesKey := perNodeSNISettingsKey("proxy.proxy_protocol_rules", serverID)
	if v, err := m.settingStore.GetByKey(ctx, rulesKey); err == nil && v != "" {
		var rules []string
		if json.Unmarshal([]byte(v), &rules) == nil && len(rules) > 0 {
			settings.ProxyProtocolRules = rules
		}
	}
	return settings, nil
}

// SaveSNISettings saves SNI settings to database for a specific server.
func (m *CaddyManager) SaveSNISettings(ctx context.Context, serverID int64, settings *SNISettings) error {
	if m.settingStore == nil {
		return nil
	}
	enabled := "false"
	if settings.Enabled {
		enabled = "true"
	}

	enabledKey := perNodeSNISettingsKey("proxy.sni_enabled", serverID)
	if err := m.settingStore.Set(ctx, enabledKey, enabled); err != nil {
		return err
	}
	if settings.ListenPort == "" {
		settings.ListenPort = "443"
	}
	if settings.LocalPort == "" {
		settings.LocalPort = "8443"
	}

	listenPortKey := perNodeSNISettingsKey("proxy.sni_listen_port", serverID)
	if err := m.settingStore.Set(ctx, listenPortKey, settings.ListenPort); err != nil {
		return err
	}

	localPortKey := perNodeSNISettingsKey("proxy.sni_local_port", serverID)
	if err := m.settingStore.Set(ctx, localPortKey, settings.LocalPort); err != nil {
		return err
	}

	// 默认后端：写空也要落库（表示清空、回落到 fallback 规则）。
	defaultKey := perNodeSNISettingsKey("proxy.sni_default_target", serverID)
	if err := m.settingStore.Set(ctx, defaultKey, strings.TrimSpace(settings.DefaultTarget)); err != nil {
		return err
	}

	// Save proxy_protocol rules
	if len(settings.ProxyProtocolRules) > 0 {
		data, _ := json.Marshal(settings.ProxyProtocolRules)
		rulesKey := perNodeSNISettingsKey("proxy.proxy_protocol_rules", serverID)
		return m.settingStore.Set(ctx, rulesKey, string(data))
	}
	return nil
}

// SanitizeLogName converts a domain to a clean log file name.
// :80 -> default, _ -> default, www.example.com -> www.example.com
func SanitizeLogName(domain string) string {
	if domain == "" || domain == "_" || domain == ":80" || domain == ":443" {
		return "default"
	}
	// Remove leading colon-port for port-only domains like ":8080"
	if strings.HasPrefix(domain, ":") {
		return "port" + domain[1:]
	}
	return domain
}

// getCaddyLogModeForServer reads the caddy log output mode for a specific server.
// 只读该节点自己的键；缺失用默认 file，绝不回落到面板/其它节点。
func (m *CaddyManager) getCaddyLogModeForServer(ctx context.Context, serverID int64) string {
	caddyLogMode := "file"
	if m.settingStore == nil {
		return caddyLogMode
	}
	key := perNodeSNISettingsKey("proxy.log_output_config", serverID)
	v, err := m.settingStore.GetByKey(ctx, key)
	if err != nil || v == "" {
		return caddyLogMode
	}
	var cfg struct {
		Caddy struct {
			Mode string `json:"mode"`
		} `json:"caddy"`
	}
	if json.Unmarshal([]byte(v), &cfg) == nil && cfg.Caddy.Mode != "" {
		caddyLogMode = cfg.Caddy.Mode
	}
	return caddyLogMode
}

// BatchUpdateLogEnabled updates the log_enabled flag for all HTTP sites of a server.
// When log output mode is "off", all sites should have log_enabled=false.
// When log output mode is "file", all sites should have log_enabled=true.
func (m *CaddyManager) BatchUpdateLogEnabled(ctx context.Context, serverID int64, enabled bool) (int, error) {
	sites, err := m.siteRepo.List(ctx, serverID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, site := range sites {
		if site.Template == "sni" || site.Template == "l4" {
			continue
		}
		if site.LogEnabled == enabled {
			continue
		}
		site.LogEnabled = enabled
		if err := m.siteRepo.Update(ctx, &site); err != nil {
			continue
		}
		count++
	}
	return count, nil
}

// --- WAF Management moved to service/waf/ ---
// All WAF rule management (ReadWAFConfig, SaveWAFConfig, ListWAFRules, etc.)
// has been moved to internal/service/waf/service.go.
// The manager only retains wafBaseDir/wafRuleDir for config generation path references.

// StripPort removes the port from a domain string (e.g. "example.com:8443" -> "example.com").
// CaddyGuard's getDomain() strips port from r.Host before matching against domain.json,
// so domain.json keys must not contain ports.
func StripPort(domain string) string {
	if idx := strings.LastIndex(domain, ":"); idx > 0 {
		return domain[:idx]
	}
	return domain
}

// normalizeCaddySiteDomain 同 nginx：普通站点支持多域名，sni/l4 保持原值。
func normalizeCaddySiteDomain(site *entity.CaddySite) {
	switch site.Template {
	case "sni", "l4":
		return
	}
	if normalized := NormalizeDomainField(site.Domain); normalized != "" {
		site.Domain = normalized
	}
}

// splitCaddyTargets 拆分逗号分隔的多个后端，逐个补 scheme（caddy proxy 支持多 upstream）。
func splitCaddyTargets(raw string) []string {
	var out []string
	for _, t := range strings.Split(raw, ",") {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		out = append(out, caddyProxyTarget(t))
	}
	return out
}

// writeCaddyProxyBlock 生成 proxy 指令：单目标且不需要 proxy_protocol 时保持单行；
// 多目标时展开成块，按需写 lb_policy（空 = caddy 默认随机）。
// ppVersion 为 "off"（或空）时不发 PROXY 头；否则写 v1/v2。
func writeCaddyProxyBlock(sb *strings.Builder, indent string, targets []string, ppVersion, lb string) {
	if len(targets) == 0 {
		return
	}
	if ppVersion == "" {
		ppVersion = "off"
	}
	if len(targets) == 1 && ppVersion == "off" {
		sb.WriteString(fmt.Sprintf("%sproxy %s\n", indent, targets[0]))
		return
	}
	sb.WriteString(fmt.Sprintf("%sproxy %s {\n", indent, strings.Join(targets, " ")))
	if ppVersion != "off" {
		sb.WriteString(fmt.Sprintf("%s\tproxy_protocol %s\n", indent, ppVersion))
	}
	if len(targets) > 1 && lb != "" {
		sb.WriteString(fmt.Sprintf("%s\tlb_policy %s\n", indent, lb))
	}
	sb.WriteString(indent + "}\n")
}

// caddyUpstreamSNI 返回回源 TLS 的 SNI / TLS Server Name：
// 站点显式 upstream_sni → sni_target（兼容旧配置）→ 站点域名（去端口）。
func caddyUpstreamSNI(site *entity.CaddySite) string {
	if site == nil {
		return ""
	}
	if s := strings.TrimSpace(site.UpstreamSNI); s != "" {
		return s
	}
	if site.Template != "sni" && site.Template != "l4" {
		if s := strings.TrimSpace(site.SNITarget); s != "" {
			return s
		}
	}
	return strings.TrimSpace(StripPort(site.Domain))
}

// caddyAddrPort 取出 Caddy 站点地址里的显式端口（无端口返回 ""）。
func caddyAddrPort(addr string) string {
	a := strings.TrimSpace(addr)
	if i := strings.Index(a, "://"); i >= 0 {
		a = a[i+3:]
	}
	if a == "" {
		return ""
	}
	if strings.HasPrefix(a, "[") {
		// [::1]:8080 / [::1]
		if i := strings.LastIndex(a, "]"); i >= 0 {
			rest := a[i+1:]
			if strings.HasPrefix(rest, ":") {
				return rest[1:]
			}
		}
		return ""
	}
	if strings.Count(a, ":") != 1 {
		return "" // 裸域名 / IPv4 无端口 / 裸 IPv6
	}
	port := a[strings.LastIndex(a, ":")+1:]
	if port == "" {
		return ""
	}
	for _, r := range port {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return port
}

// caddyGroupListens80 判断该域名组的 site block 是否真的监听 80：
// Caddy 对裸域名默认走 443（即使 auto_https off），只有显式 `http://` 或 `:80` 才是 80。
// 带证书的块也视为 443。
func caddyGroupListens80(addrs []string, hasCert bool) bool {
	if hasCert {
		return false
	}
	for _, a := range addrs {
		la := strings.ToLower(strings.TrimSpace(a))
		if strings.HasPrefix(la, "http://") {
			return true
		}
		if caddyAddrPort(a) == "80" {
			return true
		}
	}
	return false
}

// writeACMEHandler 写 ACME HTTP-01 挑战处理（调用方保证该块真的监听 80）。
// 本机（面板）→ 反代回面板；面板开启 TLS 时走 https 且跳过回环证书校验。
// 远程节点 → 服务节点本地挑战目录（签发由 Agent 本机完成，面板没有挑战记录）。
func (m *CaddyManager) writeACMEHandler(sb *strings.Builder, ctx context.Context, serverID int64, indent string) {
	if !m.isLocalTarget(ctx, serverID) {
		sb.WriteString(indent + "# ACME HTTP-01 challenge support (node-local, served from disk)\n")
		sb.WriteString(indent + "@acme path /.well-known/acme-challenge/*\n")
		sb.WriteString(indent + "handle @acme {\n")
		sb.WriteString(indent + "\troot * /var/lib/corefusion-agent/acme-challenge\n")
		sb.WriteString(indent + "\tfile_server\n")
		sb.WriteString(indent + "}\n")
		return
	}
	sb.WriteString(indent + "# ACME HTTP-01 challenge support\n")
	sb.WriteString(indent + "@acme path /.well-known/acme-challenge/*\n")
	sb.WriteString(indent + "handle @acme {\n")
	if panelScheme(m.settingStore) == "https" {
		sb.WriteString(indent + "\treverse_proxy https://" + m.panelAddr(ctx) + " {\n")
		sb.WriteString(indent + "\t\ttransport http {\n")
		sb.WriteString(indent + "\t\t\ttls_insecure_skip_verify\n")
		sb.WriteString(indent + "\t\t}\n")
		sb.WriteString(indent + "\t}\n")
	} else {
		sb.WriteString(indent + "\treverse_proxy " + m.panelAddr(ctx) + "\n")
	}
	sb.WriteString(indent + "}\n")
}
