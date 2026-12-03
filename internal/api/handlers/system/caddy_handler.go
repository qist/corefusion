package system

import (
	"context"
	"fmt"

	"corefusion/internal/api/response"
	"corefusion/internal/model/entity"
	"corefusion/internal/service/proxy"
	"strconv"

	"github.com/gin-gonic/gin"
)

// CaddyHandler handles Caddy-specific HTTP requests.
type CaddyHandler struct {
	caddyMgr *proxy.CaddyManager
	proxyMgr *proxy.Manager
	nodeOp   NodeOperator
	// wafProvisioner 为「转发」类站点（面板/门户/订阅）生成站点级 WAF 配置（由 router 注入）。
	wafProvisioner func(ctx context.Context, serverID int64, template, domain string)
}

// NewCaddyHandler creates a new Caddy handler.
func NewCaddyHandler(caddyMgr *proxy.CaddyManager, proxyMgr *proxy.Manager) *CaddyHandler {
	return &CaddyHandler{caddyMgr: caddyMgr, proxyMgr: proxyMgr}
}

// SetWAFProvisioner 注入转发站点 WAF 配置生成器（面板=独立 URL 白名单；门户/订阅=独立站点级配置）。
func (h *CaddyHandler) SetWAFProvisioner(fn func(ctx context.Context, serverID int64, template, domain string)) {
	h.wafProvisioner = fn
}

// SetNodeOperator sets the node operator for remote proxy operations.
func (h *CaddyHandler) SetNodeOperator(op NodeOperator) {
	h.nodeOp = op
}

// applyServerID extracts the server ID from the URL and reports whether it is
// the local node. 节点归属由调用方按参数传给 manager，manager 不再保存共享状态。
func (h *CaddyHandler) applyServerID(c *gin.Context) (int64, bool) {
	serverID := parseServerID(c)
	// 0 不再视为本地节点：否则非法/缺失的 :id 会把请求落到面板本机。
	isLocal := serverID == localServerID
	if !isLocal && serverID > 0 && h.nodeOp != nil {
		isLocal = h.nodeOp.IsLocalServer(c.Request.Context(), serverID)
	}
	return serverID, isLocal
}

// ImportSites handles POST /api/v1/node-servers/:id/caddy/import.
//
// 把现网 Caddyfile 文本解析成站点；dry_run=true 只返回预览（不落库）。
// 用途：从旧服务器迁移到面板托管生成 Caddyfile 时，避免手抄每个 site 块。
func (h *CaddyHandler) ImportSites(c *gin.Context) {
	serverID, _ := h.applyServerID(c)
	var req struct {
		Content string `json:"content" binding:"required"`
		DryRun  bool   `json:"dry_run"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	res := proxy.ParseCaddyfileSites(req.Content)
	if req.DryRun {
		response.OK(c, gin.H{
			"dry_run":  true,
			"sites":    res.Sites,
			"warnings": res.Warnings,
		})
		return
	}

	created := 0
	skipped := make([]string, 0)
	for i := range res.Sites {
		site := res.Sites[i]
		site.ServerID = serverID
		if id, dup := caddyLocationConflict(c.Request.Context(), h.caddyMgr, serverID, site.Domain, site.Path, site.Template, 0); dup {
			skipped = append(skipped, fmt.Sprintf("%s %s 已存在（站点 id=%d）", site.Domain, site.Path, id))
			continue
		}
		if err := h.caddyMgr.CreateSite(c.Request.Context(), serverID, &site); err != nil {
			skipped = append(skipped, fmt.Sprintf("%s %s 创建失败：%v", site.Domain, site.Path, err))
			continue
		}
		created++
	}
	response.OK(c, gin.H{
		"created":  created,
		"skipped":  skipped,
		"warnings": res.Warnings,
	})
}

// caddyLocationConflict 检查是否已存在「同域名 + 同 location」的启用站点，返回其 id。
func caddyLocationConflict(ctx context.Context, mgr *proxy.CaddyManager, serverID int64, domain, path, template string, excludeID int64) (int64, bool) {
	if !httpTemplateHasLocation(template) {
		return 0, false
	}
	sites, err := mgr.ListSites(ctx, serverID)
	if err != nil {
		return 0, false
	}
	nd := proxy.NormalizeGroupDomain(domain)
	np := proxy.NormalizeLocationPath(path)
	for _, s := range sites {
		if !s.Enabled || s.ID == excludeID {
			continue
		}
		if proxy.NormalizeGroupDomain(s.Domain) == nd && proxy.NormalizeLocationPath(s.Path) == np {
			return s.ID, true
		}
	}
	return 0, false
}

// --- Site Management ---
func (h *CaddyHandler) ListSites(c *gin.Context) {
	sid, _ := h.applyServerID(c)
	sites, err := h.caddyMgr.ListSites(c.Request.Context(), sid)
	if err != nil {
		response.InternalError(c, "LIST_FAILED", err.Error())
		return
	}
	if sites == nil {
		sites = []entity.CaddySite{}
	}
	response.OK(c, sites)
}
func (h *CaddyHandler) CreateSite(c *gin.Context) {
	sid, _ := h.applyServerID(c)
	var req struct {
		Domain               string `json:"domain" binding:"required"`
		Upstream             string `json:"upstream"`
		Template             string `json:"template"`
		Path                 string `json:"path"`
		CertPath             string `json:"cert_path"`
		KeyPath              string `json:"key_path"`
		ProxyConfig          string `json:"proxy_config"`
		CustomConfig         string `json:"custom_config"`
		WafEnabled           *bool  `json:"waf_enabled"`
		RedirectHTTPS        *bool  `json:"redirect_https"`     // HTTP→HTTPS 跳转开关 ✓（nil=开 ✓；生成器还会判 80 端口是否开启 ✓）
		RedirectKeepPort     bool   `json:"redirect_keep_port"` // 跳转是否保留内部监听端口（默认 false = 只跳 443）
		LbPolicy             string `json:"lb_policy"`
		LogEnabled           bool   `json:"log_enabled"`
		LogPath              string `json:"log_path"`
		LogFormat            string `json:"log_format"`
		L4Protocol           string `json:"l4_protocol"`
		SNITarget            string `json:"sni_target"`
		UpstreamSNI          string `json:"upstream_sni"`
		SingboxListenPort    string `json:"singbox_listen_port"`
		UpstreamTLS          bool   `json:"upstream_tls"`
		LocalPort            string `json:"local_port"`
		ProxyProtocol        bool   `json:"proxy_protocol"`
		ProxyProtocolVersion string `json:"proxy_protocol_version"`
		IsPanel              bool   `json:"is_panel"`
		DualCert             *bool  `json:"dual_cert"` // 是否挂同域名的多张证书（ECC+RSA）；nil=是
		Priority             int    `json:"priority"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	if !proxy.IsValidProxyProtocolVersion(req.ProxyProtocolVersion) {
		response.BadRequest(c, "INVALID_PROXY_PROTOCOL_VERSION", "proxy_protocol_version 只支持 off / v1 / v2")
		return
	}
	if id, dup := caddyLocationConflict(c.Request.Context(), h.caddyMgr, sid, req.Domain, req.Path, req.Template, 0); dup {
		response.BadRequest(c, "LOCATION_CONFLICT", fmt.Sprintf("域名 %s 已存在相同 location（站点 id=%d）；同一域名下 location 不能重复", proxy.NormalizeGroupDomain(req.Domain), id))
		return
	}
	// Auto-generate log path from domain (without port) if not provided
	logPath := req.LogPath
	if logPath == "" && req.LogEnabled {
		logPath = proxy.SanitizeLogName(proxy.StripPort(req.Domain))
		if logPath == "default" {
			logPath = "logs/default.log"
		} else {
			logPath = "logs/" + logPath + ".log"
		}
	}
	site := &entity.CaddySite{
		Domain:               req.Domain,
		Upstream:             req.Upstream,
		Template:             req.Template,
		Path:                 req.Path,
		CertPath:             req.CertPath,
		KeyPath:              req.KeyPath,
		ProxyConfig:          req.ProxyConfig,
		CustomConfig:         req.CustomConfig,
		WafEnabled:           req.WafEnabled,
		RedirectHTTPS:        req.RedirectHTTPS,
		RedirectKeepPort:     req.RedirectKeepPort,
		LbPolicy:             req.LbPolicy,
		LogEnabled:           req.LogEnabled,
		LogPath:              logPath,
		LogFormat:            req.LogFormat,
		L4Protocol:           req.L4Protocol,
		SNITarget:            req.SNITarget,
		UpstreamSNI:          req.UpstreamSNI,
		SingboxListenPort:    req.SingboxListenPort,
		UpstreamTLS:          req.UpstreamTLS,
		LocalPort:            req.LocalPort,
		ProxyProtocol:        req.ProxyProtocol,
		ProxyProtocolVersion: proxy.NormalizeProxyProtocolVersion(req.ProxyProtocolVersion),
		Enabled:              true,
		IsPanel:              req.IsPanel,
		DualCert:             req.DualCert,
		Priority:             req.Priority,
	}
	if err := h.caddyMgr.CreateSite(c.Request.Context(), sid, site); err != nil {
		response.InternalError(c, "CREATE_FAILED", err.Error())
		return
	}
	switch site.Template {
	case "panel_forward", "portal_forward", "subscription_forward":
		if h.wafProvisioner != nil {
			h.wafProvisioner(c.Request.Context(), sid, site.Template, site.Domain)
		}
	}
	if h.nodeOp != nil {
		h.nodeOp.SyncMirrorsData(c.Request.Context(), sid)
	}
	response.Created(c, site)
}
func (h *CaddyHandler) UpdateSite(c *gin.Context) {
	sid, _ := h.applyServerID(c)
	id, err := strconv.ParseInt(c.Param("siteId"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid id")
		return
	}
	existing, err := h.caddyMgr.GetSite(c.Request.Context(), id)
	if err != nil {
		response.NotFound(c, "NOT_FOUND", "site not found")
		return
	}
	var req struct {
		Domain               *string `json:"domain"`
		Upstream             *string `json:"upstream"`
		Template             *string `json:"template"`
		Path                 *string `json:"path"`
		CertPath             *string `json:"cert_path"`
		KeyPath              *string `json:"key_path"`
		ProxyConfig          *string `json:"proxy_config"`
		CustomConfig         *string `json:"custom_config"`
		WafEnabled           *bool   `json:"waf_enabled"`
		RedirectHTTPS        *bool   `json:"redirect_https"`     // HTTP→HTTPS 跳转开关 ✓（nil=不改 ✓）
		RedirectKeepPort     *bool   `json:"redirect_keep_port"` // 跳转是否保留端口（nil=不改；false=只跳 443）
		LbPolicy             *string `json:"lb_policy"`
		LogEnabled           *bool   `json:"log_enabled"`
		LogPath              *string `json:"log_path"`
		LogFormat            *string `json:"log_format"`
		L4Protocol           *string `json:"l4_protocol"`
		SNITarget            *string `json:"sni_target"`
		UpstreamSNI          *string `json:"upstream_sni"`
		SingboxListenPort    *string `json:"singbox_listen_port"`
		UpstreamTLS          *bool   `json:"upstream_tls"`
		LocalPort            *string `json:"local_port"`
		ProxyProtocol        *bool   `json:"proxy_protocol"`
		ProxyProtocolVersion *string `json:"proxy_protocol_version"`
		Enabled              *bool   `json:"enabled"`
		IsPanel              *bool   `json:"is_panel"`
		DualCert             *bool   `json:"dual_cert"`
		Priority             *int    `json:"priority"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	if req.ProxyProtocolVersion != nil && !proxy.IsValidProxyProtocolVersion(*req.ProxyProtocolVersion) {
		response.BadRequest(c, "INVALID_PROXY_PROTOCOL_VERSION", "proxy_protocol_version 只支持 off / v1 / v2")
		return
	}
	if req.Domain != nil || req.Path != nil || req.Template != nil {
		nd, np, nt := existing.Domain, existing.Path, existing.Template
		if req.Domain != nil {
			nd = *req.Domain
		}
		if req.Path != nil {
			np = *req.Path
		}
		if req.Template != nil {
			nt = *req.Template
		}
		if id, dup := caddyLocationConflict(c.Request.Context(), h.caddyMgr, sid, nd, np, nt, existing.ID); dup {
			response.BadRequest(c, "LOCATION_CONFLICT", fmt.Sprintf("域名 %s 已存在相同 location（站点 id=%d）；同一域名下 location 不能重复", proxy.NormalizeGroupDomain(nd), id))
			return
		}
	}
	if req.Domain != nil {
		existing.Domain = *req.Domain
	}
	if req.Upstream != nil {
		existing.Upstream = *req.Upstream
	}
	if req.Template != nil {
		existing.Template = *req.Template
	}
	if req.Path != nil {
		existing.Path = *req.Path
	}
	if req.CertPath != nil {
		existing.CertPath = *req.CertPath
	}
	if req.KeyPath != nil {
		existing.KeyPath = *req.KeyPath
	}
	if req.ProxyConfig != nil {
		existing.ProxyConfig = *req.ProxyConfig
	}
	if req.CustomConfig != nil {
		existing.CustomConfig = *req.CustomConfig
	}
	if req.WafEnabled != nil {
		existing.WafEnabled = req.WafEnabled
	}
	if req.RedirectHTTPS != nil {
		existing.RedirectHTTPS = req.RedirectHTTPS
	}
	if req.RedirectKeepPort != nil {
		existing.RedirectKeepPort = *req.RedirectKeepPort
	}
	if req.LbPolicy != nil {
		existing.LbPolicy = *req.LbPolicy
	}
	if req.LogEnabled != nil {
		existing.LogEnabled = *req.LogEnabled
	}
	if req.LogPath != nil {
		existing.LogPath = *req.LogPath
	} else if req.Domain != nil && existing.LogPath == "" && existing.LogEnabled {
		// Auto-generate log path from domain (without port) if not provided
		lp := proxy.SanitizeLogName(proxy.StripPort(*req.Domain))
		if lp == "default" {
			existing.LogPath = "logs/default.log"
		} else {
			existing.LogPath = "logs/" + lp + ".log"
		}
	}
	if req.LogFormat != nil {
		existing.LogFormat = *req.LogFormat
	}
	if req.L4Protocol != nil {
		existing.L4Protocol = *req.L4Protocol
	}
	if req.SNITarget != nil {
		existing.SNITarget = *req.SNITarget
	}
	if req.UpstreamSNI != nil {
		existing.UpstreamSNI = *req.UpstreamSNI
	}
	if req.SingboxListenPort != nil {
		existing.SingboxListenPort = *req.SingboxListenPort
	}
	// 回源 TLS ✓（grpc_pass grpc:// ↔ grpcs:// ✓）：显式传了才改 ✓，避免把已有设置冲掉 ✗
	if req.UpstreamTLS != nil {
		existing.UpstreamTLS = *req.UpstreamTLS
	}
	if req.LocalPort != nil {
		existing.LocalPort = *req.LocalPort
	}
	if req.ProxyProtocol != nil {
		existing.ProxyProtocol = *req.ProxyProtocol
	}
	if req.ProxyProtocolVersion != nil {
		existing.ProxyProtocolVersion = proxy.NormalizeProxyProtocolVersion(*req.ProxyProtocolVersion)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.IsPanel != nil {
		existing.IsPanel = *req.IsPanel
	}
	if req.DualCert != nil {
		existing.DualCert = req.DualCert
	}
	if req.Priority != nil {
		existing.Priority = *req.Priority
	}
	if err := h.caddyMgr.UpdateSite(c.Request.Context(), existing); err != nil {
		response.InternalError(c, "UPDATE_FAILED", err.Error())
		return
	}
	// 转发站点常常先以「仅端口」(:80) 创建、随后才编辑成真实域名 —— 创建时的
	// WAF 配置生成会因域名为空被跳过，故更新后必须再补齐站点级配置（面板转发=白名单）。
	switch existing.Template {
	case "panel_forward", "portal_forward", "subscription_forward":
		if h.wafProvisioner != nil {
			h.wafProvisioner(c.Request.Context(), sid, existing.Template, existing.Domain)
		}
	}
	if h.nodeOp != nil {
		h.nodeOp.SyncMirrorsData(c.Request.Context(), sid)
	}
	response.OK(c, existing)
}
func (h *CaddyHandler) DeleteSite(c *gin.Context) {
	sid, _ := h.applyServerID(c)
	id, err := strconv.ParseInt(c.Param("siteId"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid id")
		return
	}
	if err := h.caddyMgr.DeleteSite(c.Request.Context(), id); err != nil {
		response.InternalError(c, "DELETE_FAILED", err.Error())
		return
	}
	if h.nodeOp != nil {
		h.nodeOp.SyncMirrorsData(c.Request.Context(), sid)
	}
	response.OK(c, gin.H{"message": "deleted"})
}

// --- Config ---
func (h *CaddyHandler) GenerateConfig(c *gin.Context) {
	serverID, isLocal := h.applyServerID(c)
	config, err := h.caddyMgr.GenerateConfig(c.Request.Context(), serverID)
	if err != nil {
		response.InternalError(c, "GENERATE_FAILED", err.Error())
		return
	}
	if isLocal {
		h.proxyMgr.WriteConfigFile(proxy.ProxyCaddy, config)
		// Push config to mirror nodes so they get the updated Caddyfile.
		// For local primary, the handler writes config directly to disk,
		// bypassing nodeOp — so we explicitly sync to mirrors here.
		if h.nodeOp != nil {
			h.nodeOp.SyncMirrorsProxyConfig(c.Request.Context(), serverID, "caddy", []byte(config))
		}
	} else if h.nodeOp != nil {
		if err := h.nodeOp.SyncProxyConfig(c.Request.Context(), serverID, "caddy", []byte(config)); err != nil {
			response.InternalError(c, "SYNC_FAILED", err.Error())
			return
		}
	}
	response.OK(c, gin.H{"config": config})
}
func (h *CaddyHandler) SaveAndApply(c *gin.Context) {
	serverID, isLocal := h.applyServerID(c)
	config, err := h.caddyMgr.SaveAndApply(c.Request.Context(), serverID)
	if err != nil {
		response.InternalError(c, "SAVE_FAILED", err.Error())
		return
	}
	if isLocal {
		// 与 nginx 保持一致：只写文件不重载 = 接口名不副实，配置要等下次重启才生效
		// （新增的监听端口/路由完全不起作用）。这里真正触发一次 reload。
		if h.proxyMgr != nil {
			if err := h.proxyMgr.ReloadProxy(c.Request.Context(), proxy.ProxyCaddy); err != nil {
				response.InternalError(c, "RELOAD_FAILED", err.Error())
				return
			}
		}
		// Push config to mirror nodes so they get the updated Caddyfile.
		if h.nodeOp != nil {
			h.nodeOp.SyncMirrorsProxyConfig(c.Request.Context(), serverID, "caddy", []byte(config))
		}
	} else if h.nodeOp != nil {
		if err := h.nodeOp.SyncProxyConfig(c.Request.Context(), serverID, "caddy", []byte(config)); err != nil {
			response.InternalError(c, "SYNC_FAILED", err.Error())
			return
		}
	}
	response.OK(c, gin.H{"config": config})
}

// --- SNI ---
func (h *CaddyHandler) GetSNISettings(c *gin.Context) {
	serverID, _ := h.applyServerID(c)
	settings, err := h.caddyMgr.GetSNISettings(c.Request.Context(), serverID)
	if err != nil {
		response.InternalError(c, "FETCH_FAILED", err.Error())
		return
	}
	response.OK(c, settings)
}
func (h *CaddyHandler) SaveSNISettings(c *gin.Context) {
	serverID, _ := h.applyServerID(c)
	var settings proxy.SNISettings
	if err := c.ShouldBindJSON(&settings); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	if err := h.caddyMgr.SaveSNISettings(c.Request.Context(), serverID, &settings); err != nil {
		response.InternalError(c, "SAVE_FAILED", err.Error())
		return
	}
	// Sync DB changes to mirror nodes so their local DBs match the primary's SNI state
	if h.nodeOp != nil {
		h.nodeOp.SyncMirrorsData(c.Request.Context(), serverID)
	}
	response.OK(c, settings)
}
func (h *CaddyHandler) ToggleSNI(c *gin.Context) {
	serverID, _ := h.applyServerID(c)
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	count, err := h.caddyMgr.ToggleSNIEnabled(c.Request.Context(), serverID, req.Enabled)
	if err != nil {
		response.InternalError(c, "TOGGLE_FAILED", err.Error())
		return
	}
	// Sync DB changes to mirror nodes so their local DBs match the primary's SNI state
	if h.nodeOp != nil {
		h.nodeOp.SyncMirrorsData(c.Request.Context(), serverID)
	}
	response.OK(c, gin.H{"updated": count})
}
func (h *CaddyHandler) DeleteAllSNI(c *gin.Context) {
	serverID, _ := h.applyServerID(c)
	count, err := h.caddyMgr.DeleteAllSNI(c.Request.Context(), serverID)
	if err != nil {
		response.InternalError(c, "DELETE_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"deleted": count})
}
func (h *CaddyHandler) BatchUpdatePorts(c *gin.Context) {
	serverID, _ := h.applyServerID(c)
	var req struct {
		Port     string `json:"port" binding:"required"`
		FromPort string `json:"from_port"`
		Enable   bool   `json:"enable"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	count, err := h.caddyMgr.BatchUpdatePortsFrom(c.Request.Context(), serverID, req.Port, req.FromPort, req.Enable)
	if err != nil {
		response.InternalError(c, "UPDATE_FAILED", err.Error())
		return
	}
	// Sync DB changes to mirror nodes so their local DBs match the primary's site ports
	if h.nodeOp != nil {
		h.nodeOp.SyncMirrorsData(c.Request.Context(), serverID)
	}
	response.OK(c, gin.H{"updated": count})
}

// BatchUpdateLogEnabled updates the log_enabled flag for all HTTP Caddy sites.
func (h *CaddyHandler) BatchUpdateLogEnabled(c *gin.Context) {
	serverID, _ := h.applyServerID(c)
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	count, err := h.caddyMgr.BatchUpdateLogEnabled(c.Request.Context(), serverID, req.Enabled)
	if err != nil {
		response.InternalError(c, "UPDATE_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"updated": count})
}

// --- L4 ---
func (h *CaddyHandler) DeleteAllL4(c *gin.Context) {
	serverID, _ := h.applyServerID(c)
	count, err := h.caddyMgr.DeleteAllL4(c.Request.Context(), serverID)
	if err != nil {
		response.InternalError(c, "DELETE_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"deleted": count})
}

// PreviewSite 用「库里已有站点 + 当前草稿」生成完整 Caddyfile，供前端预览。
func (h *CaddyHandler) PreviewSite(c *gin.Context) {
	sid, _ := h.applyServerID(c)
	var site entity.CaddySite
	if err := c.ShouldBindJSON(&site); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	cfg, err := h.caddyMgr.PreviewSiteConfig(c.Request.Context(), sid, site)
	if err != nil {
		response.InternalError(c, "PREVIEW_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"config": cfg})
}
