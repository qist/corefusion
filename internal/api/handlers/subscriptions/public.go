package subscriptions

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"corefusion/internal/domain"
	"corefusion/internal/model/entity"
	"corefusion/internal/service/plan"
	ratelimitsvc "corefusion/internal/service/ratelimit"
	"corefusion/internal/service/shortlink"
	"corefusion/internal/service/traffic"
	"corefusion/internal/store/repository"
	"corefusion/internal/subscription/formatter"
	"corefusion/internal/subscription/mihomoconv"
	"corefusion/internal/subscription/providercfg"
	"corefusion/internal/subscription/sharelink"
	"corefusion/pkg/netutil"
)

// RateLimitPusher pushes IP association to rate limit agents.
// Implemented by ratelimitsvc.Service.
type RateLimitPusher interface {
	PushIPAssociation(ctx context.Context, serverID int64, ip string, subID int64, maxDownMbps, maxUpMbps, connLimit, deviceLimit int32) error
}

// PublicHandler handles public subscription requests.
type PublicHandler struct {
	subRepo           *repository.SubscriptionRepository
	inboundRepo       *repository.InboundConfigRepository
	shareDomainRepo   *repository.ShareDomainConfigRepository
	cfIPEntryRepo     *repository.CFIPEntryRepository
	clientRepo        *repository.ClientRepository
	planSvc           *plan.Service
	extNodeRepo       *repository.ExternalNodeRepository
	mihomoRepo        *repository.MihomoConfigRepository
	mihomoRuleRepo    *repository.MihomoRuleRepository
	metricRepo        *repository.ServerMetricRepository
	systemSettingRepo *repository.SystemSettingRepository
	accessLog         *repository.AccessLogRepository
	rateLimitPusher   RateLimitPusher
	nodeServerRepo    *repository.NodeServerRepository
	networkTracker    *traffic.SubscriptionIPTracker
	// Chain proxy repo for rendering external node servers (design doc §8.2)
	extServerRepo *repository.ExternalNodeServerRepository
	// 订阅端点仓库：动态 proxy-provider 的回源 URL 优先使用启用的独立域名
	subEndpointRepo SubEndpointSource
	// 短链服务：解析 code、全局开关、访问统计、URL 基址。
	shortSvc *shortlink.Service
}

// SetNetworkTracker injects the nftables IP tracker so subscription access records can
// feed the network-layer traffic accounting bridge.
// SetServerMetricRepo 注入节点指标仓储（订阅容量 P2 判定用）。
func (h *PublicHandler) SetServerMetricRepo(repo *repository.ServerMetricRepository) {
	h.metricRepo = repo
}

func (h *PublicHandler) SetNetworkTracker(t *traffic.SubscriptionIPTracker) {
	h.networkTracker = t
}

// NewPublicHandler creates a new public subscription handler.
func NewPublicHandler(
	subRepo *repository.SubscriptionRepository,
	inboundRepo *repository.InboundConfigRepository,
	shareDomainRepo *repository.ShareDomainConfigRepository,
	cfIPEntryRepo *repository.CFIPEntryRepository,
	clientRepo *repository.ClientRepository,
	planSvc *plan.Service,
	extNodeRepo *repository.ExternalNodeRepository,
	mihomoRepo *repository.MihomoConfigRepository,
	mihomoRuleRepo *repository.MihomoRuleRepository,
	systemSettingRepo *repository.SystemSettingRepository,
	accessLog *repository.AccessLogRepository,
) *PublicHandler {
	return &PublicHandler{
		subRepo:           subRepo,
		inboundRepo:       inboundRepo,
		shareDomainRepo:   shareDomainRepo,
		cfIPEntryRepo:     cfIPEntryRepo,
		clientRepo:        clientRepo,
		planSvc:           planSvc,
		extNodeRepo:       extNodeRepo,
		mihomoRepo:        mihomoRepo,
		mihomoRuleRepo:    mihomoRuleRepo,
		systemSettingRepo: systemSettingRepo,
		accessLog:         accessLog,
	}
}

// SetRateLimitPusher injects the rate limit pusher for IP association on subscription access.
func (h *PublicHandler) SetRateLimitPusher(pusher RateLimitPusher, nodeServerRepo *repository.NodeServerRepository) {
	h.rateLimitPusher = pusher
	h.nodeServerRepo = nodeServerRepo
}

// SetChainProxyRepos injects chain exit config and external node server repos
// for filtering relay_only nodes from subscription output (§8.1) and
// rendering external node servers as virtual entries (§8.2).
func (h *PublicHandler) SetChainProxyRepos(
	extServerRepo *repository.ExternalNodeServerRepository,
) {
	h.extServerRepo = extServerRepo
}

// SubEndpointSource 是 PublicHandler 需要的最小订阅端点读取面。
// *repository.SubscriptionEndpointRepository 天然实现（GetEnabled）。
type SubEndpointSource interface {
	GetEnabled(ctx context.Context) ([]entity.SubscriptionEndpoint, error)
}

// SetSubEndpointRepo injects the subscription endpoint repo so the dynamic
// http proxy-provider URL can point at an enabled standalone endpoint domain
// (https://<domain><path>/<token>) instead of the panel /sub/ path.
func (h *PublicHandler) SetSubEndpointRepo(repo SubEndpointSource) {
	h.subEndpointRepo = repo
}

// SetShortLinkService 注入短链服务。
func (h *PublicHandler) SetShortLinkService(svc *shortlink.Service) {
	h.shortSvc = svc
}

// requestDomain 取本次订阅请求的域名（去掉端口与多级代理的逗号列表）。
func requestDomain(c *gin.Context) string {
	host := c.GetHeader("X-Forwarded-Host")
	if host == "" {
		host = c.Request.Host
	}
	if i := strings.Index(host, ","); i >= 0 {
		host = host[:i]
	}
	host = strings.TrimSpace(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host
}

// buildProviderURL returns the back-source URL for an internal http proxy-provider.
// It mirrors clientext buildSubLinks: an enabled standalone endpoint wins
// (https://<domain><path>/<token>), otherwise fall back to the current request's
// scheme://Host + 请求路径（共用面板端口是 /sub/<token>，独立订阅端口是 /<token>）。
//
// 订阅端点可能配了多个域名：优先用本次请求实际使用的那个域名，否则按 ID 取第一个。
// 否则多域名时永远写死第一个（换域名后 provider 里还是旧域名，客户端拉不到节点）。
//
// 只把 format 换成 mihomo_proxies_yaml；config / platform 等主订阅参数必须继承，
// 再追加 provider=<key>（subscription-nodes 为保留 key，不带 provider 参数）。
func (h *PublicHandler) buildProviderURL(c *gin.Context, credential, providerKey string, opts serveOptions) string {
	base := ""
	if h.shortSvc != nil {
		base = h.shortSvc.CredentialURL(c.Request.Context(), credential, requestDomain(c))
	}
	// 兼容未注入短链服务的旧路径/单测：仍优先用启用的独立订阅域名。
	if base == "" && h.subEndpointRepo != nil {
		if endpoints, err := h.subEndpointRepo.GetEnabled(c.Request.Context()); err == nil {
			domain := requestDomain(c)
			var chosen *entity.SubscriptionEndpoint
			for i := range endpoints {
				ep := &endpoints[i]
				if strings.TrimSpace(ep.Domain) == "" {
					continue
				}
				if chosen == nil {
					chosen = ep
				}
				if domain != "" && strings.EqualFold(strings.TrimSpace(ep.Domain), domain) {
					chosen = ep
					break
				}
			}
			if chosen != nil {
				path := strings.TrimRight(chosen.Path, "/")
				if path == "" || path == "/" {
					base = fmt.Sprintf("https://%s/%s", chosen.Domain, credential)
				} else {
					base = fmt.Sprintf("https://%s%s/%s", chosen.Domain, path, credential)
				}
			}
		}
	}
	if base == "" {
		scheme := "http"
		if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		// 反代场景 request.Host 可能是内网地址 → 与 buildSubLinks 一致优先 X-Forwarded-Host
		host := c.GetHeader("X-Forwarded-Host")
		if host == "" {
			host = c.Request.Host
		}
		// 独立订阅端口在根路径服务（/<token>），共用面板端口才是 /sub/<token>；
		// 直接沿用当前请求路径，避免把 /sub 硬编码进独立端口部署。
		path := c.Request.URL.Path
		if path == "" {
			path = "/sub/" + credential
		}
		base = fmt.Sprintf("%s://%s%s", scheme, host, path)
	}
	return base + buildProviderQuery(c, providerKey, opts)
}

// buildProviderQuery 继承主订阅请求的查询参数，仅替换 format 并追加 provider。
// opts 是本次请求**生效后**的参数（短链的预设参数也要带进 provider 回源地址）。
func buildProviderQuery(c *gin.Context, providerKey string, opts serveOptions) string {
	parts := []string{"format=mihomo_proxies_yaml"}
	added := map[string]bool{
		"format":    true,
		"provider":  true,
		"providers": true,
	}
	if value := opts.configName; value != "" {
		parts = append(parts, url.QueryEscape("config")+"="+url.QueryEscape(value))
		added["config"] = true
	}
	if value := opts.platform; value != "" {
		parts = append(parts, url.QueryEscape("platform")+"="+url.QueryEscape(value))
		added["platform"] = true
	}
	extra := make([]string, 0)
	for key := range c.Request.URL.Query() {
		if !added[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	for _, key := range extra {
		for _, value := range c.QueryArray(key) {
			parts = append(parts, url.QueryEscape(key)+"="+url.QueryEscape(value))
		}
	}
	if providerKey != "" && providerKey != providercfg.ReservedAllNodesKey {
		parts = append(parts, subscriptionProviderParam+"="+url.QueryEscape(providerKey))
	}
	return "?" + strings.Join(parts, "&")
}

// mihomoConfigFormatMatches 判断某份共享配置能否用于本次订阅格式。
// provider 数据源（mihomo_proxies_yaml）复用 mihomo_yaml 的配置：
// 主订阅地址里的 config=win 必须能在数据源请求上继续命中。
func mihomoConfigFormatMatches(configFormat, requestFormat string) bool {
	if configFormat == requestFormat {
		return true
	}
	return requestFormat == string(formatter.FormatMihomoProxies) &&
		configFormat == string(formatter.FormatMihomoYAML)
}

// mihomoConfigAllowedForSubscription 判断一份共享配置是否对本订阅的套餐可见。
// PlanIDs 为空 = 通用；否则必须包含客户当前套餐 ID。
// 与 shortlink.combosForSubscription 的可见性口径保持一致：短链生成时按套餐过滤，
// 渲染时也必须同样过滤，否则 ?config=/ ?platform= 可以拿到别的套餐的规则模板
// （安全审计 v8 H-3）。
func (h *PublicHandler) mihomoConfigAllowedForSubscription(ctx context.Context, cfg *entity.MihomoConfig, sub *entity.Subscription) bool {
	if cfg == nil || len(cfg.PlanIDs) == 0 {
		return true
	}
	if h.clientRepo == nil || sub == nil || sub.ClientID <= 0 {
		return false
	}
	cl, err := h.clientRepo.GetByID(ctx, sub.ClientID)
	if err != nil || cl == nil {
		return false
	}
	for _, id := range cfg.PlanIDs {
		if id == cl.PlanID {
			return true
		}
	}
	return false
}

// shareableProtocols are protocols that generate share links.
// shareableProtocols 是「可渲染成订阅节点」的协议全集。
// 注意：这里只判断「有没有能力渲染」，具体某订阅格式是否支持该协议由
// formatSupportedProtocols 决定（例如 anytls 只能进 sing-box/mihomo 格式，
// 不能进 xray_json）。sing-box 专属协议此前被这个 map 直接挡掉，永远不会出现在订阅里。
var shareableProtocols = map[string]bool{
	"vless":           true,
	"vmess":           true,
	"trojan":          true,
	"shadowsocks":     true,
	"shadowsocks2022": true,
	"hysteria":        true,
	"hysteria2":       true,
	"tuic":            true,
	"socks":           true,
	"http":            true,
	"mixed":           true,
	// sing-box 专属（仅 singbox_json / mihomo_yaml 格式支持）
	"anytls": true,
	"naive":  true,
	"snell":  true,
	// masque 只有 **xray_json** 格式能表达（见 formatSupportedProtocols）：
	// 没有任何客户端有 masque:// 之类的 URI 方案，mihomo 的 masque 只认
	// private-key/public-key（mTLS），连不上我们 HTTP Basic 认证的入站，
	// sing-box 压根没有 masque 出站。所以这里只放行"能渲染"，具体格式由矩阵过滤。
	"masque": true,
}

// shareDomainEntry holds a share domain with its ports.
type shareDomainEntry struct {
	Type  string
	Host  string
	Port  int
	Ports []int
	// LatencyMs 是探活延迟（毫秒，0 表示未探测）；用于「超过阈值不进池」的筛选。
	LatencyMs int
	// 前置 TLS 终结参数（见 entity.ShareDomainConfig）：核心没配 TLS、TLS 在
	// CDN/nginx/caddy 上终结时，分享产物必须按 TLS 下发。
	TLSMode     string
	SNI         string
	ALPN        string
	Fingerprint string
}

type renderedSubscriptionNode struct {
	MemberID        int64
	InboundConfigID int64
	ExternalNodeID  int64
	Link            string
	Node            *formatter.Node
	ProxyMap        map[string]interface{}
	// XrayReality：该条目是"xray 服务的 REALITY"。这种节点发给 sing-box 客户端必然连不上
	// （上游 SagerNet/sing-box#4520，见 singboxNodeDropReason），订阅里必须整条剔除。
	// 这里在构造条目时（有 cfg 与 config）就打上，因为后面从链接反解出来的节点**没有**核心信息。
	XrayReality bool
}

type billingTemplateConfig struct {
	UsedTemplate      string
	RemainingTemplate string
	ResetTemplate     string
	ExpiryTemplate    string
	BillingNodeIDs    []int64 // NodeGroupMember IDs from subscription
}

// serveOptions 是本次订阅请求生效后的渲染参数。
//
// 长链接从 query 解析，短链从 DB 预设解析；两条入口最终都走
// serveResolvedSubscription，授权/渲染/日志只有一套。
type serveOptions struct {
	format      string
	configName  string
	platform    string
	providers   *bool
	lockParams  bool
	shortLinkID int64
	via         string // token / short_link
	// credential 是本次请求实际使用的凭证段（token 或短码）。
	// Provider 回源地址必须沿用它，短链请求绝不能回退成 token。
	credential string
}

// ServeSubscription handles GET /sub/:token（独立订阅端口为 GET /:token）。
//
// 短链复用同一个路由：路径段是 20 位 base32 短码时转短链处理，否则按 token 查。
// token 固定 64 位 hex，短码固定 20 位，按长度即可区分。
func (h *PublicHandler) ServeSubscription(c *gin.Context) {
	token := c.Param("token")
	if token == "" {
		h.logDeniedAccess(c, 0, http.StatusBadRequest, "missing_token")
		c.JSON(http.StatusBadRequest, gin.H{"code": "MISSING_TOKEN", "message": "token is required"})
		return
	}

	// 20 位 base32 才可能是短码；未命中时继续按 token 查，
	// 避免历史/手工导入的 20 位 token 被误判成短链。
	if shortlink.IsCode(token) && h.serveShortLink(c, token) {
		return
	}

	ctx := c.Request.Context()
	sub, err := h.subRepo.GetByToken(ctx, token)
	if err != nil {
		// 未知 token 也记一条（subID=0）：扫描/爆破订阅 token 的行为要能看见。
		h.logDeniedAccess(c, 0, http.StatusNotFound, "not_found")
		c.JSON(http.StatusNotFound, gin.H{"code": "SUBSCRIPTION_NOT_FOUND", "message": "subscription not found"})
		return
	}

	opts := serveOptions{
		format:     c.Query("format"),
		configName: c.Query("config"),
		platform:   c.Query("platform"),
		via:        "token",
		credential: token,
	}
	if raw := c.Query(subscriptionProvidersParam); raw != "" {
		v := providersEnabled(raw)
		opts.providers = &v
	}
	h.serveResolvedSubscription(c, sub, opts)
}

// serveShortLink 解析短码并复用完整授权/渲染链路。
//
// 返回 false 表示“不是一条已知短链”（开关未启用 / 短码不存在）：
// 调用方继续按 token 查，兼容历史 20 位 base32 token。
// 返回 true 表示已经处理完响应（成功或已按短链语义拒绝）。
func (h *PublicHandler) serveShortLink(c *gin.Context, code string) bool {
	ctx := c.Request.Context()
	deny := func(subID, linkID int64, status int, reason string) bool {
		h.logDeniedAccessMeta(c, subID, linkID, status, reason)
		c.JSON(status, gin.H{"code": "SUBSCRIPTION_NOT_FOUND", "message": "subscription not found"})
		return true
	}

	if h.shortSvc == nil || !shortSvcEnabled(ctx, h.shortSvc) {
		return false
	}

	link, err := h.shortSvc.GetByCode(ctx, code)
	if err != nil || link == nil {
		return false
	}
	if !link.Enabled || link.RevokedAt != nil ||
		(link.ExpiresAt != nil && !link.ExpiresAt.After(time.Now())) {
		return deny(0, link.ID, http.StatusNotFound, "short_inactive")
	}

	sub, err := h.subRepo.GetByID(ctx, link.SubscriptionID)
	if err != nil || sub == nil {
		return deny(0, link.ID, http.StatusNotFound, "short_subscription_missing")
	}
	// 默认：token 轮换后旧短链一起失效。FollowTokenRotation=true 时不受影响。
	if !link.FollowTokenRotation && link.TokenVersion != sub.TokenVersion {
		return deny(sub.ID, link.ID, http.StatusNotFound, "short_token_rotated")
	}

	opts := serveOptions{
		format:      link.Format,
		configName:  link.ConfigName,
		platform:    link.Platform,
		lockParams:  link.LockParams,
		shortLinkID: link.ID,
		via:         "short_link",
		credential:  link.Code,
	}
	providers := link.Providers
	opts.providers = &providers

	if !link.LockParams {
		if v := c.Query("format"); v != "" {
			opts.format = v
		}
		if v := c.Query("config"); v != "" {
			opts.configName = v
		}
		if v := c.Query("platform"); v != "" {
			opts.platform = v
		}
		if raw := c.Query(subscriptionProvidersParam); raw != "" {
			v := providersEnabled(raw)
			opts.providers = &v
		}
	}

	// Provider 数据源请求（?provider=<key>）是服务端内部回源：必须允许覆盖
	// format=mihomo_proxies_yaml，即使短链锁定了参数，否则 Clash 拉不到节点子集。
	if strings.TrimSpace(c.Query(subscriptionProviderParam)) != "" {
		opts.format = string(formatter.FormatMihomoProxies)
	}

	// 短链按配置 ID 定位，配置改名不影响链接。
	if opts.configName == "" && link.MihomoConfigID != nil && h.mihomoRepo != nil {
		if cfg, cerr := h.mihomoRepo.GetByID(ctx, *link.MihomoConfigID); cerr == nil && cfg != nil {
			opts.configName = cfg.Name
		}
	}

	h.serveResolvedSubscription(c, sub, opts)
	return true
}

func shortSvcEnabled(ctx context.Context, svc *shortlink.Service) bool {
	return svc != nil && svc.Enabled(ctx)
}

// serveResolvedSubscription 是订阅下发的唯一渲染入口（token / 短链共用）。
func (h *PublicHandler) serveResolvedSubscription(c *gin.Context, sub *entity.Subscription, opts serveOptions) {
	ctx := c.Request.Context()

	// 订阅必须每次实时生成：节点/链接生成逻辑更新后，CDN 或反向代理缓存旧响应会让
	// 客户端长期拿到过期链接（实测：面板已修好 TLS 输出，经 CDN 的订阅仍返回旧的
	// security=none 链接）。这里显式禁止缓存。
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("Expires", "0")
	c.Header("X-Robots-Tag", "noindex")

	// Set Subscription-Userinfo header immediately so it's available
	// even on error responses (suspended/expired/inactive).
	// This is critical for compatibility with subscription tools
	// (Clash, V2RayN, Shadowrocket, Surge, Quantumult X, etc.)
	// that display traffic info regardless of subscription status.
	c.Header("Subscription-Userinfo", formatSubscriptionInfo(sub))
	c.Header("Profile-Update-Interval", "6")

	// Build Profile-Title and Profile-Web-Page-Url headers.
	// These are supported by Clash Verge Rev, V2RayN, and other modern
	// subscription tools to display a custom profile name and link.
	profileTitle := "CoreFusion"
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	// Profile-Web-Page-Url：客户端「打开网页」入口，必须是**门户**的真实地址。
	// 订阅域名（如 sub.*）与门户域名/端口是两套独立配置，不能拿订阅请求的 Host 直接拼。
	if u := h.resolvePortalWebPageURL(ctx, scheme, c); u != "" {
		c.Header("Profile-Web-Page-Url", u)
	}

	// Detect client language from Accept-Language header
	lang := detectLanguage(c.GetHeader("Accept-Language"))

	// Load client info once (used for status check, profile title, and plan nodes)
	var clientEmail string
	var tmpl *entity.PlanTemplate
	var members []entity.NodeGroupMember
	// permanentPlan：客户所在规格是「永久有效」。库里可能残留旧的 expires_at
	// （规格改成永久之前的数据）→ 既不显示到期时间，也不因到期拦掉订阅。
	var permanentPlan bool
	if sub.ClientID > 0 && h.clientRepo != nil {
		if cl, err := h.clientRepo.GetByID(ctx, sub.ClientID); err == nil {
			clientEmail = cl.Email
			if clientEmail != "" {
				// ⚠ 不要把邮箱原样写进响应头 ✗（安全审计 v5 P-6）：Profile-Title 会显示在客户端、
				// 也会被中间代理/CDN 记录下来，等于把订阅者邮箱（PII）四处散播；而且邮箱可能含
				// 非 ASCII 或 CR/LF → 头注入/非法头 ✗。改为脱敏 + 强制可打印 ASCII。
				profileTitle = maskEmailForHeader(clientEmail)
			}

			if cl.PlanVariantID > 0 && h.planSvc != nil {
				if v, verr := h.planSvc.GetVariantByID(ctx, cl.PlanVariantID); verr == nil && v != nil && v.IsPermanent() {
					permanentPlan = true
				}
			}

			// Check client status first (client may be suspended while subscription is still active)
			switch {
			case cl.Status == "suspended":
				c.Header("Profile-Title", profileTitle)
				c.Header("Content-Type", "text/plain; charset=utf-8")
				h.logDeniedAccessMeta(c, sub.ID, opts.shortLinkID, http.StatusForbidden, "suspended")
				c.String(http.StatusForbidden, t(lang, "suspended"))
				return
			case cl.Status == "expired" && !permanentPlan:
				c.Header("Profile-Title", profileTitle)
				c.Header("Content-Type", "text/plain; charset=utf-8")
				h.logDeniedAccessMeta(c, sub.ID, opts.shortLinkID, http.StatusForbidden, "expired")
				c.String(http.StatusForbidden, t(lang, "expired"))
				return
			}

			// 用户级 IP 白名单：只拦**订阅拉取**（门户登录/OAuth/其它 client-auth 不拦）。
			// 未配置白名单 → 放行；订阅未绑定客户（sub.ClientID==0）→ 无用户级配置可依 → 放行。
			if !netutil.IPWhitelistAllows(cl.IPWhitelist, netutil.GetRealIP(c.Request)) {
				c.Header("Profile-Title", profileTitle)
				c.Header("Content-Type", "text/plain; charset=utf-8")
				h.logDeniedAccessMeta(c, sub.ID, opts.shortLinkID, http.StatusForbidden, "ip_not_allowed")
				c.String(http.StatusForbidden, t(lang, "ip_not_allowed"))
				return
			}

			if cl.PlanID > 0 && h.planSvc != nil {
				tmpl, _ = h.planSvc.GetTemplateByID(ctx, cl.PlanID)
				if rawMembers, err := h.planSvc.GetTemplateNodeMembers(ctx, cl.PlanID); err == nil {
					for _, m := range rawMembers {
						if m.Enabled {
							members = append(members, m)
						}
					}
				}
			}
		}
	}

	c.Header("Profile-Title", profileTitle)

	if permanentPlan {
		// 永久套餐不显示到期时间（expire=0 是各客户端的「永不过期」约定），
		// 同时忽略库里残留的 expires_at —— 只在本次响应内生效，不写库。
		sub.ExpiresAt = nil
		c.Header("Subscription-Userinfo", formatSubscriptionInfo(sub))
	}

	if sub.Status != "active" && !permanentPlan {
		c.Header("Content-Type", "text/plain; charset=utf-8")
		h.logDeniedAccessMeta(c, sub.ID, opts.shortLinkID, http.StatusForbidden, "inactive")
		c.String(http.StatusForbidden, t(lang, "inactive"))
		return
	}

	shareDomains := h.loadShareDomains(ctx)

	// Format output：短链预设 / query 覆盖已由入口解析进 opts，这里只做兜底。
	formatStr := opts.format
	if formatStr == "" {
		formatStr = sub.Format
	}
	// 归一常见写法（clash/mihomo → mihomo_yaml、xray → xray_json、singbox → singbox_json），
	// 避免未知格式静默回落到 base64（历史上库里就存过 "xray"）。
	formatStr = normalizeSubscriptionFormat(formatStr)
	if formatStr == "" {
		formatStr = "base64_uri"
	}

	billingTemplates := h.loadBillingTemplateConfig(ctx, tmpl)
	billingTemplates.BillingNodeIDs = sub.BillingNodeIDs
	// Fallback: if subscription doesn't specify billing node IDs,
	// use the template's billing node IDs.
	if len(billingTemplates.BillingNodeIDs) == 0 && tmpl != nil {
		billingTemplates.BillingNodeIDs = []int64(tmpl.BillingNodeIDs)
	}
	// 套餐「订阅限量 N 个节点」：按订阅稳定挑选（同一订阅反复拉取结果一致，
	// 轮换周期见 plan_templates.sub_rotate_hours）。详见设计文档
	// /opt/corefusion-private/design/SUBSCRIPTION_NODE_SELECTION.md
	{
		nowSel := time.Now()
		excluded := h.subscriptionCapacityExclusions(ctx, members, nowSel)
		picked, selIDs := selectMembersForSubscription(sub, tmpl, members, excluded, nowSel)
		members = picked
		if selIDs != nil && !sameInt64List(sub.NodeSelectionIDs, selIDs) {
			sub.NodeSelectionIDs = entity.Int64List(selIDs)
			sub.NodeSelectionAt = &nowSel
			if err := h.subRepo.UpdateNodeSelection(ctx, sub.ID, entity.Int64List(selIDs), nowSel); err != nil {
				log.Printf("[subscription] persist node selection failed: sub=%d err=%v", sub.ID, err)
			}
		}
	}
	renderedNodes := h.collectRenderedNodes(ctx, shareDomains, members, clientEmail, billingTemplates)
	// 各订阅格式支持的协议不同：不支持的协议不要写进订阅（客户端会解析失败/忽略）
	renderedNodes = filterRenderedNodesForFormat(renderedNodes, formatStr)
	links := renderedNodeLinks(renderedNodes)
	nodes := renderedFormatterNodes(renderedNodes)
	billingNodes := buildBillingInfoEntries(sub, billingTemplates, renderedNodes)
	billingLinks := renderedNodeLinks(billingNodes)
	billingFormatterNodes := renderedFormatterNodes(billingNodes)

	var data []byte
	contentType := "text/plain"

	// Determine mihomo config: ?config= param > ?platform= match > subscription linked config
	var mihomoConfig *entity.MihomoConfig
	var mihomoRules []entity.MihomoRule

	configName := opts.configName
	platformName := opts.platform
	// 各格式的 config/规则互不互通：config 必须与本次请求的输出格式一致，
	// 否则会把 Mihomo 行格式的规则塞进 sing-box/Xray 的 JSON 数组（反之亦然）。
	if configName != "" && h.mihomoRepo != nil {
		configs, _ := h.mihomoRepo.List(ctx)
		for _, cfg := range configs {
			if cfg.Name == configName && cfg.Enabled && mihomoConfigFormatMatches(cfg.Format, formatStr) &&
				h.mihomoConfigAllowedForSubscription(ctx, &cfg, sub) {
				mihomoConfig = &cfg
				break
			}
		}
	} else if platformName != "" && h.mihomoRepo != nil {
		// Try to find a config matching the requested platform
		configs, _ := h.mihomoRepo.List(ctx)
		for _, cfg := range configs {
			if cfg.Enabled && cfg.Platform == platformName && mihomoConfigFormatMatches(cfg.Format, formatStr) &&
				h.mihomoConfigAllowedForSubscription(ctx, &cfg, sub) {
				mihomoConfig = &cfg
				break
			}
		}
		// Fallback: if no exact platform match, try universal (empty platform)
		if mihomoConfig == nil {
			for _, cfg := range configs {
				if cfg.Enabled && cfg.Platform == "" && mihomoConfigFormatMatches(cfg.Format, formatStr) &&
					h.mihomoConfigAllowedForSubscription(ctx, &cfg, sub) {
					mihomoConfig = &cfg
					break
				}
			}
		}
	} else if sub.MihomoConfigID != nil && h.mihomoRepo != nil {
		// GetByID 出错时返回零值 config（非 nil），必须同时校验 err 与格式，
		// 否则会把一份空 config 的"规则"注入订阅。
		if cfg, err := h.mihomoRepo.GetByID(ctx, *sub.MihomoConfigID); err == nil && cfg != nil && mihomoConfigFormatMatches(cfg.Format, formatStr) {
			mihomoConfig = cfg
		}
	}

	if mihomoConfig != nil && h.mihomoRuleRepo != nil {
		mihomoRules, _ = h.mihomoRuleRepo.ListByConfigID(ctx, mihomoConfig.ID)
	}

	// Build subscription info header (for browser display)
	infoHeader := buildSubscriptionInfoHeader(sub, billingTemplates)

	// Build the Subscription-Userinfo body comment line.
	// 只用于 raw_uri（以 `#` 注释形式，客户端会忽略）；base64_uri 必须保持
	// **纯 base64**：在正文前面塞 "Subscription-Userinfo: ..." 会让标准客户端
	// 的 base64 解码失败（实测 v2rayN/Clash 直接得到 0 个节点）。
	userinfoLine := "Subscription-Userinfo: " + formatSubscriptionInfo(sub)

	switch formatter.Format(formatStr) {
	case formatter.FormatBase64Aggregate:
		joined := strings.Join(append(billingLinks, links...), "\n")
		// 流量信息只走 HTTP 头（Subscription-Userinfo），正文保持纯 base64。
		data = []byte(base64.StdEncoding.EncodeToString([]byte(joined)))
	case formatter.FormatRawURI:
		allLinks := append(billingLinks, links...)
		var headerLines []string
		// Add Subscription-Userinfo as body comment for tools that only read from body
		headerLines = append(headerLines, "# "+userinfoLine)
		if infoHeader != "" {
			headerLines = append(headerLines, infoHeader)
		}
		headerStr := strings.Join(headerLines, "\n") + "\n"
		data = []byte(headerStr + strings.Join(allLinks, "\n"))
	case formatter.FormatMihomoYAML:
		allItems := append(billingNodes, renderedNodes...)
		proxyMaps := buildRenderedMihomoProxyMaps(allItems)
		if mihomoConfig != nil {
			// 默认（不带宽 providers）是原始模式：完整配置 + 顶层 proxies。
			// ?providers=1 才进入 Provider 模式：proxy-providers + 组内 use。
			// provider 全部由套餐的节点组/外部源自动生成，客户端不需要指定。
			plan := h.resolveSubscriptionProviderPlan(ctx, tmpl, members, renderedNodes)
			// 原始模式组内 proxies 引用的节点名必须真实存在于顶层 proxies。
			pruneProviderNodeNames(plan.NodeNames, proxyMaps)
			mOpts := &mihomoRenderOptions{
				ProviderMode:         opts.providers != nil && *opts.providers,
				ProviderNodeNames:    plan.NodeNames,
				GroupUse:             plan.GroupUse,
				SpecificProviderKeys: plan.Keys,
			}
			if mOpts.ProviderMode {
				mOpts.ProviderDefinitions = h.buildProviderDefinitions(c, opts.credential, plan, opts)
			}
			data = h.generateMihomoYAML(mihomoConfig, mihomoRules, proxyMaps, mOpts)
		} else {
			data = generatePlainMihomoYAML(proxyMaps)
		}
		contentType = "text/yaml"
	case formatter.FormatMihomoProxies:
		// **provider 数据源**：只输出 proxies 节点列表（yaml）。
		// 不带 provider → 全部节点 + 计费伪节点（保持旧行为）；
		// 带 provider=<key> → 该来源的节点子集（不含计费伪节点）。
		providerKey := strings.TrimSpace(c.Query(subscriptionProviderParam))
		if providerKey == "" || tmpl == nil {
			allItems := append(billingNodes, renderedNodes...)
			data = []byte(buildMihomoProxiesYAML(buildRenderedMihomoProxyMaps(allItems)))
		} else {
			plan := h.resolveSubscriptionProviderPlan(ctx, tmpl, members, renderedNodes)
			filtered := filterRenderedNodesForProvider(renderedNodes, plan, providerKey)
			data = []byte(buildMihomoProxiesYAML(buildRenderedMihomoProxyMaps(filtered)))
		}
		contentType = "text/yaml"
	case formatter.FormatSingBoxJSON:
		nodes = append(billingFormatterNodes, nodes...)
		f := formatter.GetFormatter(formatter.FormatSingBoxJSON)
		data, _ = f.Format(nodes)
		// 把 config_json 里编辑好的 sing-box 配置段（log/dns/route/experimental）
		// 原样合并进订阅输出（与 Mihomo 的 generateMihomoYAML 同一口径）：
		// 节点（outbounds）由格式化器按套餐动态生成，其余客户端配置段以 config_json 为准。
		data = mergeFormatSections(data, mihomoConfig, "log", "dns", "inbounds", "route", "experimental")
		// 路由规则按格式各存各的原文：这里只把 sing-box 自己的 route 规则
		// 原样注入，不做任何跨格式转换（Mihomo 规则进不了这里，见 config 格式过滤）。
		data = injectJSONRules(data, mihomoRules, "route")
		// 外部规则集与 Clash 引入 rule-providers 的方式一致：定义存 config_json，
		// 这里原样注入到 route.rule_set，规则里用 {"rule_set":["tag"]} 引用。
		data = injectRuleSets(data, mihomoConfig)
		// 固定生成 tag=proxy 的 selector：导入配置的规则/final 常用 proxy 指代
		// 原代理组，没有这个组时只能回落默认节点。
		data = injectProxyGroup(data, "singbox")
		// 出站是订阅动态生成的（节点名 + direct/block），导入配置里的 final/规则/
		// rule_set 出站引用会指向原配置的代理组；悬空引用在 sing-box 上要么启动
		// FATAL，要么命中即断。这里统一清理掉，保证订阅至少能启动。
		data = sanitizeJSONRoute(data, "route", "singbox")
		contentType = f.ContentType()
	case formatter.FormatXrayJSON:
		// 与 sing-box 一致：直接用**配置派生的节点**，不要从链接反解。
		// 链接是**有损中间态**：raw 会被写成 tcp（用户明确要求 xray 的 JSON 保持 raw）、
		// kcp 的 mtu/tti/header/seed（finalmask）、tag 里的空格/中文（会变成 %20 转义）
		// 都会丢或变形 —— 反解出来的节点既对不上弹窗里的片段，也对不上服务端配置。
		nodes = append(billingFormatterNodes, nodes...)
		f := formatter.GetFormatter(formatter.FormatXrayJSON)
		data, _ = f.Format(nodes)
		// 同 sing-box：config_json 里编辑好的 xray 配置段（log/dns/routing/policy）
		// 原样合并进订阅输出。
		data = mergeFormatSections(data, mihomoConfig, "log", "dns", "inbounds", "routing", "policy")
		// xray 自己的 routing 规则原文注入，不转换。
		data = injectJSONRules(data, mihomoRules, "routing")
		// xray 没有 selector 出站：用 random 策略的 balancer 承载 proxy 组，
		// 并把引用 proxy 的规则改成 balancerTag（见 injectProxyGroup）。
		data = injectProxyGroup(data, "xray")
		// 与 sing-box 同理：清理指向不存在出站/负载均衡的悬空引用，
		// 否则命中该规则的连接会被 xray 直接丢弃（non existing outTag）。
		data = sanitizeJSONRoute(data, "routing", "xray")
		contentType = f.ContentType()
	default:
		joined := strings.Join(append(billingLinks, links...), "\n")
		data = []byte(userinfoLine + "\n\n" + base64.StdEncoding.EncodeToString([]byte(joined)))
	}

	// Record access
	if h.accessLog != nil {
		ip, realIP, cdnIP := accessLogIPFields(c.Request)
		ua := c.Request.UserAgent()
		cdnProvider := detectCDNProvider(c)
		go func() {
			h.recordAccessMeta(sub.ID, opts.shortLinkID, opts.via, http.StatusOK, "hit", ip, ua, realIP, cdnIP, cdnProvider)
		}()

		// Feed the network-layer (nftables) accounting bridge: record this
		// subscription's source IP. Only subscriptions NOT already counted by
		// xray are actually billed by the bridge.
		if h.networkTracker != nil {
			h.networkTracker.RecordAccess(sub.ID, sub.ClientID, ip)
		}

		// 限速 IP 关联（默认**不再**按订阅 HTTP IP 推送）：
		// 订阅域名可能走代理/加速器，HTTP 层 IP ≠ 客户端连到节点的源 IP。
		// 权威来源是核心观测 IP（xray GetUsersStats → 面板/Agent 关联），
		// 旧行为只在 CF_RATELIMIT_IP_SOURCE=legacy 时保留，便于紧急回滚。
		if h.rateLimitPusher != nil && sub.ClientID > 0 && ratelimitsvc.LegacyIPSource() {
			clientIP := netutil.GetRealIP(c.Request)
			go h.pushRateLimitAssociation(clientIP, sub, tmpl)
		}
	}

	if opts.shortLinkID > 0 && h.shortSvc != nil {
		id := opts.shortLinkID
		go func() {
			if err := h.shortSvc.RecordAccess(context.Background(), id, time.Now()); err != nil {
				log.Printf("[shortlink] record access failed: link=%d err=%v", id, err)
			}
		}()
	}

	filename := "subscription.txt"
	if opts.via == "short_link" {
		filename = "subscription" + shortlink.FormatExtension(formatStr)
	}
	c.Header("Content-Type", contentType+"; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=\""+filename+"\"")
	c.Header("X-Robots-Tag", "noindex")
	c.Data(http.StatusOK, contentType+"; charset=utf-8", data)
}

// resolvePortalWebPageURL 返回门户对外地址（客户端「打开网页」入口）。
//
// 门户总开关关闭时返回空串（调用方不写 Profile-Web-Page-Url 头）——否则客户端
// 仍会显示一个点不开的门户入口。
//
// 优先级：
//  1. panel.profile_web_page_url：管理员显式配置，原样使用；
//  2. oauth.callback_domain（门户回调域名，独立配置）> panel.external_url：
//     配置了独立门户端口 panel.portal_port → 门户挂在域名根路径 ""，否则挂在 "/p"；
//  3. 请求 Host 兜底（X-Forwarded-Host > Host）：独立门户端口 → 根路径，否则 "/p"。
//
// ⚠ 门户只挂在**域名根路径**（独立端口 → ""，共用面板端口 → "/p"），
// 绝不能带面板的随机 web_path —— 否则等于把后台入口明文下发。
// 因此所有来源的 base 都只保留 scheme + host。
//
// 订阅域名（sub.*）≠ 门户域名，不能用订阅请求的 Host 直接拼门户地址。
func (h *PublicHandler) resolvePortalWebPageURL(ctx context.Context, scheme string, c *gin.Context) string {
	if h.systemSettingRepo != nil {
		if v, err := h.systemSettingRepo.GetByKey(ctx, portalEnabledSettingKey); err == nil &&
			strings.EqualFold(strings.TrimSpace(v), "false") {
			return ""
		}
		if v, err := h.systemSettingRepo.GetByKey(ctx, "panel.profile_web_page_url"); err == nil {
			if u := strings.TrimSpace(v); u != "" {
				return u
			}
		}
		base := ""
		if v, err := h.systemSettingRepo.GetByKey(ctx, "oauth.callback_domain"); err == nil {
			base = strings.TrimSpace(v)
		}
		if base == "" {
			if v, err := h.systemSettingRepo.GetByKey(ctx, "panel.external_url"); err == nil {
				base = strings.TrimSpace(v)
			}
		}
		if base != "" {
			// 门户域名默认 https（与 portal.Service.resolvePortalExternalURL 一致）；
			// 订阅请求本身可能走内网 http，不能拿来决定门户 scheme。
			base = portalBaseURL(base)
			// 与 portal.Service.portalPagePath 同一口径：独立门户端口 → 根路径。
			if !h.portalServesAtRoot(ctx) {
				base += "/p"
			}
			return base
		}
	}
	// 兜底：从订阅请求 Host 推断（门户路径是 /p，不是 /portal；独立门户端口则在根路径）。
	host := c.GetHeader("X-Forwarded-Host")
	if host == "" {
		host = c.Request.Host
	}
	if host == "" {
		return ""
	}
	if h2, _, err := net.SplitHostPort(host); err == nil {
		host = h2
	}
	path := ""
	if !h.portalServesAtRoot(ctx) {
		path = "/p"
	}
	return fmt.Sprintf("%s://%s%s", scheme, host, path)
}

// portalEnabledSettingKey 是客户门户总开关（panel.portal_enabled），缺省视为开启。
const portalEnabledSettingKey = "panel.portal_enabled"

// portalBaseURL 只保留 scheme + host：门户永远在域名根路径下（"" 或 "/p"），
// 传入值即使带了路径（历史 external_url / 误配），也不能把面板随机路径带出去。
func portalBaseURL(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "https://" + base
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return strings.TrimRight(base, "/")
	}
	return u.Scheme + "://" + u.Host
}

// portalServesAtRoot 判断门户是否以独立端口/域名根路径提供。
// 与主启动逻辑一致：panel.portal_port 非空、非 0，且**不同于面板监听端口**
// 才会另起独立门户服务；等于面板端口时仍共用主端口、挂在 /p。
func (h *PublicHandler) portalServesAtRoot(ctx context.Context) bool {
	if h.systemSettingRepo == nil {
		return false
	}
	v, err := h.systemSettingRepo.GetByKey(ctx, "panel.portal_port")
	if err != nil {
		return false
	}
	v = strings.TrimSpace(v)
	if v == "" || v == "0" {
		return false
	}
	listen := ""
	if l, lerr := h.systemSettingRepo.GetByKey(ctx, "panel.listen_port"); lerr == nil {
		listen = strings.TrimSpace(l)
	}
	return v != listen
}

func renderedNodeLinks(items []renderedSubscriptionNode) []string {
	links := make([]string, 0, len(items))
	for _, item := range items {
		if item.Link != "" {
			links = append(links, item.Link)
		}
	}
	return links
}

func renderedFormatterNodes(items []renderedSubscriptionNode) []formatter.Node {
	nodes := make([]formatter.Node, 0, len(items))
	for _, item := range items {
		if item.Node != nil {
			nodes = append(nodes, *item.Node)
		}
	}
	return nodes
}

// isXrayRealityConfig 判断"这个入站是 xray 服务的 REALITY"。
// xray ≥26.9.8 的 REALITY 服务端要求 ClientHello 带 X25519MLKEM768 key share（且排在 X25519
// 之前，xtls/reality 提交 8cdf7bf9c7f0）；sing-box（**含官方构建**，实测 1.14.1）的 uTLS chrome
// 指纹不发它、也没有配置项可绕过 → 服务端静默回落真实目标、客户端报 reality verification failed
// （上游 issue SagerNet/sing-box#4520）。**服务端是 sing-box** 时没有这个校验、能正常连，
// 所以只剔除"xray 服务端"这一类。
// configTransportOf 取入站的传输名：xray 形状在 `streamSettings.network`，
// sing-box 形状在 `transport.type`（面板两种形状都存）。
func configTransportOf(config map[string]interface{}) string {
	if ss := getMap(config, "streamSettings"); ss != nil {
		if net := domain.StreamTransport(ss); net != "" {
			return net
		}
	}
	if tr := getMap(config, "transport"); tr != nil {
		return domain.NormalizeTransport(getString(tr, "type", ""))
	}
	return ""
}

func isXrayRealityConfig(cfg *entity.InboundConfig, config map[string]interface{}) bool {
	if cfg == nil || !strings.EqualFold(cfg.CoreType, "xray") {
		return false
	}
	ss := getMap(config, "streamSettings")
	return strings.EqualFold(getString(ss, "security", ""), "reality")
}

func (h *PublicHandler) collectRenderedNodes(ctx context.Context, shareDomains []shareDomainEntry, members []entity.NodeGroupMember, clientEmail string, templates billingTemplateConfig) []renderedSubscriptionNode {
	var items []renderedSubscriptionNode
	// 节点名/tag 去重表：重名会让 sing-box/xray 整份拒载，mihomo 报 duplicate。
	// 预占 proxy/direct/block，保证注入的 proxy 组不被节点名占用。
	usedNames := newNodeNameRegistry()

	// Preload node servers to filter out non-primary primary_backup nodes.
	// Only the active primary should appear in subscription output.
	// Both "backup" and "backup_recovering" nodes must NOT be returned —
	// they become visible only after failover promotes them to primary.
	backupServerIDs := make(map[int64]bool)
	// Also build mirror node mapping: primaryServerID → []mirrorNodeServer
	// This is used for virtual expansion of mirror nodes in subscription output.
	mirrorMap := make(map[int64][]entity.NodeServer)
	if h.nodeServerRepo != nil {
		if servers, err := h.nodeServerRepo.ListAll(ctx); err == nil {
			for _, s := range servers {
				if s.NodeType == entity.NodeTypePrimaryBackup &&
					(s.FailoverRole == entity.FailoverRoleBackup ||
						s.FailoverRole == entity.FailoverRoleBackupRecovering) {
					backupServerIDs[s.ID] = true
				}
				if s.NodeType == entity.NodeTypeMirror && s.PartnerServerID > 0 && s.Enabled {
					mirrorMap[s.PartnerServerID] = append(mirrorMap[s.PartnerServerID], s)
				}
			}
		}
	}

	inboundMemberIDs := make(map[int64][]int64)
	externalMemberIDs := make(map[int64][]int64)
	if len(members) > 0 {
		for _, member := range members {
			if member.InboundConfigID > 0 {
				inboundMemberIDs[member.InboundConfigID] = append(inboundMemberIDs[member.InboundConfigID], member.ID)
			}
			if member.ExternalNodeID > 0 {
				externalMemberIDs[member.ExternalNodeID] = append(externalMemberIDs[member.ExternalNodeID], member.ID)
			}
		}
	}

	// Build a set of billing-selected inbound config IDs and external node IDs.
	// These nodes should be rendered even if they're not in the plan.
	billingMemberSet := make(map[int64]bool)
	for _, id := range templates.BillingNodeIDs {
		billingMemberSet[id] = true
	}
	billingInboundSet := make(map[int64]bool)
	billingExternalSet := make(map[int64]bool)
	for _, m := range members {
		if billingMemberSet[m.ID] {
			if m.InboundConfigID > 0 {
				billingInboundSet[m.InboundConfigID] = true
			}
			if m.ExternalNodeID > 0 {
				billingExternalSet[m.ExternalNodeID] = true
			}
		}
	}

	for _, coreType := range []string{"xray", "singbox"} {
		configs, err := h.inboundRepo.ListAll(ctx, coreType)
		if err != nil {
			continue
		}
		// 内部入站（被外层 REALITY/TLS 入站的 fallbacks 引用）要按外层入口对外呈现：
		// 地址/端口/security 用入口的，协议/传输/凭据用自己的。
		entryIdx := buildFallbackEntryIndex(configs)
		for _, cfg := range configs {
			if cfg.Port == 0 || !shareableProtocols[cfg.Protocol] {
				continue
			}
			// Skip inbound configs on primary_backup backup nodes.
			// Only the active primary should serve traffic; the backup
			// becomes visible after failover promotes it to primary.
			if backupServerIDs[cfg.ServerID] {
				continue
			}
			// Skip pure exit nodes (relay_only=true) — they must not
			// appear in subscription output (design doc §8.1).
			memberIDs := inboundMemberIDs[cfg.ID]
			isBillingSelected := billingInboundSet[cfg.ID]
			if len(members) > 0 && len(memberIDs) == 0 && !isBillingSelected {
				continue
			}
			if len(memberIDs) == 0 {
				memberIDs = []int64{0}
			}

			var config map[string]interface{}
			if err := json.Unmarshal([]byte(cfg.ConfigJSON), &config); err != nil {
				continue
			}
			// sing-box 入站归一成 xray 形态（否则用户凭证找不到，该节点会被整体跳过）
			if view, skip := subscriptionView(cfg.Tag, config, clientEmail); skip {
				continue
			} else {
				config = view
			}
			// 同上：无接入域名时回退节点地址，不跳过。
			shareCfg, merged, proxyCfg := h.applyFallbackEntry(cfg, config, entryIdx)
			config = merged
			// 上下行分离：按 _downloadInboundId 引用解析目标入站，失效则回退单入口。
			h.resolveDownloadSettings(ctx, cfg, config, configs, shareDomains)
			host, port := h.shareAddress(ctx, shareCfg, config, proxyCfg, shareDomains)
			// 前置 TLS（核心明文、TLS 在 CDN/nginx/caddy 上终结）：订阅里的链接必须与
			// 分享链接接口同口径，否则 raw_uri / base64 订阅里的节点会是 security=none
			// （客户端按明文连 443，直接失败）。必须在取 streamSettings / 构造 Node 之前调用。
			applyFrontTLS(config, host, accessDomainType(config), shareDomains)
			settings := getMap(config, "settings")

			linkSettings := settings
			credExtra := map[string]interface{}{}
			var uuid, password, flow string
			if clientEmail != "" {
				userClient := findClientByEmail(settings, clientEmail, cfg.Tag)
				if userClient == nil {
					// Client has no account on this node → skip (security: never use other users' credentials)
					continue
				}
				linkSettings = map[string]interface{}{
					"clients":    []interface{}{userClient},
					"encryption": getString(settings, "encryption", "none"),
				}
				uuid, _ = userClient["id"].(string)
				password, _ = userClient["password"].(string)
				flow, _ = userClient["flow"].(string)
				// xray 会用入站级 settings.flow 填充 flow 为空的用户（vision 默认流控）。
				// 只读 userClient 会生成不带 flow 的订阅，客户端被服务端以
				// "client flow is empty" 拒绝。用户显式 flow 优先，空则继承。
				if flow == "" {
					flow = getString(settings, "flow", "")
				}
				// vision 只在裸 TCP/raw 下合法（见 formatter.FlowForTransport）
				flow = formatter.FlowForTransport(flow, configTransportOf(config))
				if cfg.Protocol == "vless" && flow != "" {
					// sharelink 从 settings.flow 回退；这里把有效 flow 带进单用户 settings。
					linkSettings["flow"] = flow
				}
				if cfg.Protocol == "hysteria" {
					if auth, ok := userClient["auth"].(string); ok && auth != "" {
						password = auth
					}
				}
				if cfg.Protocol == "snell" {
					// snell 的 psk 在入站**顶层**（不是每个用户一条），客户端出站需要它
					if psk := getString(config, "psk", ""); psk != "" {
						password = psk
					}
				}
			} else {
				// No client email → skip nodes requiring authentication (security)
				continue
			}
			// 凭据字段按协议取（hysteria→auth、http/socks→accounts 的 user/pass、snell→顶层 psk）：
			// 取错字段的节点"看得到、认证过不了"。这里先把用户记录里的凭据规整好，
			// 再算 SS-2022 的多用户密码（`服务端密钥:用户密钥`）。
			applyClientCredentials(cfg.Protocol, firstClient(linkSettings), config, &password, credExtra)
			effectivePassword := ss2022ClientPassword(config, cfg.Protocol, password)

			// 节点名不能回退到入站 tag：tag 形如 inbound-<协议>-<端口>，
			// 会把内网监听端口暴露给订阅用户（详见 nodeDisplayName 注释）。
			nodeName := uniqueNodeName(usedNames, nodeDisplayName(cfg.Remark, cfg.Tag))
			shareNode := sharelink.Node{
				Tag:            nodeName,
				Protocol:       cfg.Protocol,
				Host:           host,
				Port:           port,
				Settings:       linkSettingsForUser(config, linkSettings, cfg.Protocol, password),
				StreamSettings: getMap(config, "streamSettings"),
				FinalMask:      finalMaskWithPortHop(config),
			}
			link := sharelink.Generate(shareNode)

			ss := getMap(config, "streamSettings")
			protocol := cfg.Protocol
			if protocol == "hysteria" {
				protocol = "hysteria2"
			}
			transport := normalizeNodeTransport(domain.StreamTransport(ss))
			// REALITY 的客户端 SNI 由 sharelink 随机挑（serverNames 里可能含空串），
			// 必须与链接用同一个值；getTLSServerName 只认 serverNames[0]。
			serverName := getTLSServerName(ss)
			if getMap(ss, "realitySettings") != nil {
				serverName = sharelink.RealityClientParams(ss).ServerName
			}
			node := &formatter.Node{
				Name:       nodeName,
				CoreType:   cfg.CoreType,
				Protocol:   protocol,
				Host:       host,
				Port:       port,
				Transport:  transport,
				TLS:        getString(ss, "security", "none") != "none",
				ServerName: serverName,
				UUID:       uuid,
				Password:   effectivePassword,
				Flow:       flow,
				Encryption: nodeEncryption(cfg.Protocol, getMap(config, "settings")),
				Extra:      buildExtraWith(config, ss, cfg.Protocol, credExtra),
			}
			for _, memberID := range memberIDs {
				item := renderedSubscriptionNode{
					XrayReality:     isXrayRealityConfig(&cfg, config),
					MemberID:        memberID,
					InboundConfigID: cfg.ID,
					Link:            link,
				}
				nodeCopy := *node
				item.Node = &nodeCopy
				if item.Link == "" && item.Node == nil {
					continue
				}
				items = append(items, item)
			}

			// Virtual expansion: if this inbound belongs to a primary server
			// that has mirror nodes, generate an additional subscription
			// entry for each mirror. The mirror uses the same protocol/port/
			// credentials as the primary, but with its own host address.
			if mirrors, ok := mirrorMap[cfg.ServerID]; ok {
				for _, mirror := range mirrors {
					// 与 shareAddress 同一口径：公网 IP → 主机名 → 内网 IP
					mirrorHost := preferNodeAddress(mirror)
					if mirrorHost == "" {
						continue
					}

					// Deep-copy the config and replace _accessDomain
					mirrorConfig := deepCopyMap(config)
					replaceAccessDomainForMirror(mirrorConfig, mirror)
					frontPort := h.sharePort(ctx, cfg, config)
					mirrorHostResolved, mirrorPort, resolved := resolveAccessDomain(mirrorConfig, frontPort, shareDomains)
					if !resolved {
						// 镜像的 _accessDomain 没被改写成功（类型不认识等）→ 直接用镜像自己的地址
						mirrorHostResolved, mirrorPort = mirrorHost, frontPort
					}
					applyFrontTLS(mirrorConfig, mirrorHostResolved, accessDomainType(mirrorConfig), shareDomains)

					mirrorNodeName := uniqueNodeName(usedNames, fmt.Sprintf("%s (镜像 %s)", nodeName, mirror.Name))
					if mirror.Name == "" {
						mirrorNodeName = fmt.Sprintf("%s (镜像 %d)", nodeName, mirror.ID)
					}

					mirrorShareNode := sharelink.Node{
						Tag:            mirrorNodeName,
						Protocol:       cfg.Protocol,
						Host:           mirrorHostResolved,
						Port:           mirrorPort,
						Settings:       linkSettingsForUser(mirrorConfig, linkSettings, cfg.Protocol, password),
						StreamSettings: getMap(mirrorConfig, "streamSettings"),
						FinalMask:      getFinalMask(mirrorConfig),
					}
					mirrorLink := sharelink.Generate(mirrorShareNode)

					mirrorNode := &formatter.Node{
						Name:       mirrorNodeName,
						CoreType:   cfg.CoreType,
						Protocol:   protocol,
						Host:       mirrorHostResolved,
						Port:       mirrorPort,
						Transport:  transport,
						TLS:        node.TLS,
						ServerName: node.ServerName,
						UUID:       uuid,
						Password:   effectivePassword,
						Flow:       flow,
						Encryption: node.Encryption,
						Extra:      node.Extra,
					}

					for _, memberID := range memberIDs {
						item := renderedSubscriptionNode{
							XrayReality:     isXrayRealityConfig(&cfg, config),
							MemberID:        memberID,
							InboundConfigID: cfg.ID,
							Link:            mirrorLink,
						}
						nodeCopy := *mirrorNode
						item.Node = &nodeCopy
						if item.Link == "" && item.Node == nil {
							continue
						}
						items = append(items, item)
					}
				}
			}
		}
	}

	if h.extNodeRepo == nil {
		return items
	}
	allExternalNodes, err := h.extNodeRepo.ListAll(ctx)
	if err != nil {
		return items
	}
	for _, extNode := range allExternalNodes {
		if !extNode.Enabled {
			continue
		}
		memberIDs := externalMemberIDs[extNode.ID]
		isBillingSelected := billingExternalSet[extNode.ID]
		if len(members) > 0 && len(memberIDs) == 0 && !isBillingSelected {
			continue
		}
		if len(memberIDs) == 0 {
			memberIDs = []int64{0}
		}

		var pm map[string]interface{}
		if json.Unmarshal([]byte(extNode.ProxyJSON), &pm) != nil {
			continue
		}
		applyExternalNodeAccessDomain(pm, &extNode, shareDomains)
		// 外部节点「保留原状」：proxy_json 是用户导入的完整配置（worker 类链接自带
		// sni/servername/指纹/path/early-data），这里不做任何前置 TLS 改写，只在
		// 访问域名里替换 server/port（CDN 优选）。改写 SNI 会让 CDN 回源直接 403。
		node := mihomoProxyMapToNode(pm)
		extName := extNode.Name
		if extName != "" {
			extName = uniqueNodeName(usedNames, extName)
		}
		if node != nil && extName != "" {
			node.Name = extName
		}
		link := formatter.MihomoToURI(pm)
		if link != "" {
			link = renameShareLink(link, extName)
		}
		for _, memberID := range memberIDs {
			item := renderedSubscriptionNode{
				// 外部节点（用户自带的 ProxyJSON）拿不到服务端核心信息 → 不判
				MemberID:       memberID,
				ExternalNodeID: extNode.ID,
				Link:           link,
			}
			if node != nil {
				nodeCopy := *node
				item.Node = &nodeCopy
			}
			item.ProxyMap = cloneProxyMap(pm)
			if item.ProxyMap != nil && extName != "" {
				item.ProxyMap["name"] = extName
			}
			if item.Link == "" && item.Node == nil {
				continue
			}
			items = append(items, item)
		}
	}

	// Render external node servers registered as virtual entries (§8.2).
	// These are external_node_servers records — external nodes that the
	// admin has explicitly registered as "virtual entry" nodes for
	// subscription display. Unlike regular external_nodes (which appear
	// via node group membership), external_node_servers are always shown
	// when enabled and the subscription has no plan restriction on them.
	if h.extServerRepo != nil {
		extServers, err := h.extServerRepo.ListAll(ctx)
		if err == nil {
			for _, es := range extServers {
				if !es.Enabled {
					continue
				}
				// Get the underlying external node for proxy JSON
				extNode, err := h.extNodeRepo.GetByID(ctx, es.ExternalNodeID)
				if err != nil || extNode == nil || !extNode.Enabled {
					continue
				}
				// 同名虚拟入口 = 同一节点的重复登记（虚拟入口的意义是改名/换入口），
				// 该节点已通过节点组成员渲染时直接跳过，避免订阅里出现两条完全相同的节点。
				if virtualEntryIsDuplicate(es.Name, extNode, items) {
					continue
				}

				var pm map[string]interface{}
				if json.Unmarshal([]byte(extNode.ProxyJSON), &pm) != nil {
					continue
				}
				applyExternalNodeAccessDomain(pm, extNode, shareDomains)

				node := mihomoProxyMapToNode(pm)
				esName := es.Name
				if esName != "" {
					esName = uniqueNodeName(usedNames, esName)
				}
				if node != nil && esName != "" {
					node.Name = esName
				}
				link := formatter.MihomoToURI(pm)
				if link != "" {
					link = renameShareLink(link, esName)
				}

				item := renderedSubscriptionNode{
					ExternalNodeID: extNode.ID,
					Link:           link,
				}
				if node != nil {
					nodeCopy := *node
					item.Node = &nodeCopy
				}
				item.ProxyMap = cloneProxyMap(pm)
				if item.ProxyMap != nil && esName != "" {
					item.ProxyMap["name"] = esName
				}
				if item.Link == "" && item.Node == nil {
					continue
				}
				items = append(items, item)
			}
		}
	}

	return items
}

func buildBillingInfoEntries(sub *entity.Subscription, templates billingTemplateConfig, items []renderedSubscriptionNode) []renderedSubscriptionNode {
	if len(templates.BillingNodeIDs) == 0 {
		return nil
	}
	labels := buildBillingInfoLabels(sub, templates)
	if len(labels) == 0 {
		return nil
	}
	// Build source map keyed by MemberID.
	sources := make(map[int64]renderedSubscriptionNode)
	for _, item := range items {
		if item.Link == "" && item.Node == nil {
			continue
		}
		if item.MemberID > 0 {
			if _, exists := sources[item.MemberID]; !exists {
				sources[item.MemberID] = item
			}
		}
	}
	if len(sources) == 0 {
		return nil
	}

	result := make([]renderedSubscriptionNode, 0, len(labels))
	for idx, label := range labels {
		memberID := templates.BillingNodeIDs[idx%len(templates.BillingNodeIDs)]
		source, ok := sources[memberID]
		if !ok {
			continue
		}
		cloned := renderedSubscriptionNode{}
		if source.Link != "" {
			cloned.Link = renameShareLink(source.Link, label)
		}
		if source.Node != nil {
			nodeCopy := *source.Node
			nodeCopy.Name = label
			cloned.Node = &nodeCopy
		} else if cloned.Link != "" {
			cloned.Node = formatter.ParseURIToNode(cloned.Link)
		}
		if source.ProxyMap != nil {
			cloned.ProxyMap = cloneProxyMap(source.ProxyMap)
			if cloned.ProxyMap != nil {
				cloned.ProxyMap["name"] = label
			}
		}
		if cloned.Link == "" && cloned.Node == nil {
			continue
		}
		result = append(result, cloned)
	}
	return result
}

func renameShareLink(link, newName string) string {
	if link == "" || newName == "" {
		return link
	}
	if strings.HasPrefix(link, "vmess://") {
		payload := strings.TrimPrefix(link, "vmess://")
		raw, err := decodeVmessPayload(payload)
		if err == nil {
			var obj map[string]interface{}
			if json.Unmarshal(raw, &obj) == nil {
				obj["ps"] = newName
				if data, err := json.Marshal(obj); err == nil {
					return "vmess://" + base64.StdEncoding.EncodeToString(data)
				}
			}
		}
		return link
	}
	if idx := strings.LastIndex(link, "#"); idx >= 0 {
		return link[:idx+1] + url.PathEscape(newName)
	}
	return link + "#" + url.PathEscape(newName)
}

func decodeVmessPayload(payload string) ([]byte, error) {
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	var lastErr error
	for _, encoding := range encodings {
		raw, err := encoding.DecodeString(payload)
		if err == nil {
			return raw, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// generateMihomoYAML generates a complete mihomo YAML config.
//
// 两种形态：
//   - opts == nil / !ProviderMode：原始模式，节点内联在顶层 proxies，不输出 proxy-providers；
//   - ProviderMode：顶层 proxies 只保留共享配置里的特殊出站，节点由 proxy-providers
//     定时回源拉取，组内用 use 引用（provider 由套餐自动生成）。
//
// 共享 config_json 里的 proxy-providers / 组级 use 一律不输出：
// 一份共享 YAML 会被多个套餐复用，套餐级 provider 写进去会串套餐。
func (h *PublicHandler) generateMihomoYAML(config *entity.MihomoConfig, rules []entity.MihomoRule, proxyMaps []map[string]interface{}, opts *mihomoRenderOptions) []byte {
	var yaml strings.Builder

	// Parse config_json
	var cfg map[string]interface{}
	json.Unmarshal([]byte(config.ConfigJSON), &cfg)
	if cfg == nil {
		cfg = map[string]interface{}{}
	}
	// 历史模板没有 unified-delay：按 mihomo 文档补默认 true（统一 RTT，消除不同
	// 协议握手带来的延迟差异）。模板显式配置 false 时保留 false。
	if _, ok := cfg["unified-delay"]; !ok {
		cfg["unified-delay"] = true
	}

	providerMode := opts != nil && opts.ProviderMode
	groupPlans := buildMihomoGroupPlans(cfg, opts)
	// Provider 模式下，没有具体来源的组会退化为内联节点（不再输出
	// subscription-nodes 分组）；这些节点必须出现在顶层 proxies 里。
	inlineNames := map[string]bool{}
	if providerMode {
		for _, plan := range groupPlans {
			for _, name := range plan.Proxies {
				inlineNames[name] = true
			}
		}
	}

	var staticProxies []interface{}
	for _, key := range getSortedKeys(cfg) {
		value := cfg[key]
		switch key {
		case "rules":
			continue
		case "proxies":
			// 共享配置只允许特殊出站（如 dns-out）；节点由订阅动态生成。
			staticProxies, _ = value.([]interface{})
			continue
		case "proxy-providers":
			log.Printf("[subscription] shared mihomo config contains proxy-providers; ignored (configure providers on the plan)")
			continue
		}
		// Skip empty or disabled fields
		if isEmptyOrDisabled(key, value) {
			continue
		}
		if key == "proxy-groups" {
			writeProxyGroups(&yaml, value, groupPlans)
			continue
		}
		// For DNS, clean up corrupted nameserver-policy
		if key == "dns" {
			value = cleanDNSConfig(value)
		}
		writeYAMLField(&yaml, key, value, 0)
	}

	if providerMode {
		writeMihomoProxyProviders(&yaml, dropReservedAllNodesProvider(opts.ProviderDefinitions))
	}

	writeMihomoProxiesSection(&yaml, staticProxies, proxyMaps, providerMode, inlineNames)

	// Inject rules from database
	if len(rules) > 0 {
		yaml.WriteString("\nrules:\n")
		for _, rule := range rules {
			if rule.Enabled {
				yaml.WriteString("  - " + rule.RuleString + "\n")
			}
		}
	}

	return []byte(yaml.String())
}

// writeMihomoProxiesSection 输出唯一一段顶层 proxies：
//   - 原始模式：共享配置里的特殊出站 + 动态生成的节点（同名时动态节点优先）；
//   - Provider 模式：特殊出站 + 没有具体 provider 来源时内联的节点
//     （provider 已覆盖的节点不能内联，重名会让 mihomo 整份拒载）。
func writeMihomoProxiesSection(yaml *strings.Builder, static []interface{}, generated []map[string]interface{}, providerMode bool, inlineNames map[string]bool) {
	generatedNames := map[string]bool{}
	for _, proxyMap := range generated {
		name, _ := proxyMap["name"].(string)
		if name == "" {
			continue
		}
		if !providerMode || inlineNames[name] {
			generatedNames[name] = true
		}
	}
	entries := make([]map[string]interface{}, 0, len(static)+len(generated))
	for _, raw := range static {
		proxyMap, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if name, _ := proxyMap["name"].(string); name != "" && generatedNames[name] {
			continue
		}
		entries = append(entries, proxyMap)
	}
	if !providerMode {
		entries = append(entries, generated...)
	} else if len(inlineNames) > 0 {
		for _, proxyMap := range generated {
			if name, _ := proxyMap["name"].(string); name != "" && inlineNames[name] {
				entries = append(entries, proxyMap)
			}
		}
	}
	if len(entries) == 0 {
		return
	}
	yaml.WriteString("proxies:\n")
	for _, proxyMap := range entries {
		writeMihomoProxyMap(yaml, proxyMap, 2)
	}
}

func generatePlainMihomoYAML(proxyMaps []map[string]interface{}) []byte {
	return []byte(buildMihomoProxiesYAML(proxyMaps))
}

// mergeFormatSections 把 config_json 里**已编辑好的客户端配置段**合并进生成的订阅 JSON。
//
// 与 Mihomo 的 generateMihomoYAML 同一口径：节点（outbounds）由格式化器按套餐动态
// 生成，其余客户端配置段（sing-box 的 log/dns/route/experimental、xray 的
// log/dns/routing/policy）以 config_json 为准原样透出。
//
//   - 只合并 allow 白名单里的段：sing-box 的 JSON 解码是 DisallowUnknownFields，
//     把 Mihomo 残留字段或未知顶层键塞进去会让客户端**整份拒载**，所以白名单收口；
//   - 带 `_disabled: true` 的段视为停用，跳过（与协议中心的停用语义一致），
//     且无论启用与否都把面板内部标记 `_disabled` 从输出里剥掉（核心不认这个键）；
//   - experimental 里的 v2ray_api **永远剔除**：那是节点侧给面板抓 user>>> 计数的
//     通道，需要 with_v2ray_api 的 sing-box 构建，官方客户端带上会直接启动失败。
//     客户端要控制/看流量走 clash_api（yacd / metacubexd 等第三方面板）；
//   - Mihomo 形状的 `dns` 段要丢掉：sing-box 与 mihomo 都用 "dns" 这个键，但字段
//     完全不同（enhanced-mode/fake-ip-range/nameserver vs servers/strategy）。历史
//     订阅格式曾把整份 Mihomo 配置存进 sing-box 行，直接合并会让客户端 FATAL；
//   - 空对象跳过；解析失败静默返回原数据（一段脏配置不能毁掉整份订阅）。
func mergeFormatSections(data []byte, cfg *entity.MihomoConfig, allow ...string) []byte {
	if cfg == nil || len(data) == 0 || len(allow) == 0 {
		return data
	}
	var raw map[string]interface{}
	if err := json.Unmarshal([]byte(cfg.ConfigJSON), &raw); err != nil {
		return data
	}
	var out map[string]interface{}
	if err := json.Unmarshal(data, &out); err != nil {
		return data
	}
	changed := false
	for _, key := range allow {
		v, ok := raw[key]
		if !ok || v == nil {
			continue
		}
		if key == "dns" && looksLikeMihomoDNS(v) {
			// sing-box / xray 的 dns 段与 Mihomo 完全不同（servers/strategy vs
			// nameserver/enhanced-mode）。历史订阅格式把整份 Mihomo 配置存进过
			// JSON 格式行，直接合并会让客户端因未知字段启动失败。
			log.Printf("[subscription] shared config %q: Mihomo-shaped dns skipped for JSON format", cfg.Name)
			continue
		}
		if m, isMap := v.(map[string]interface{}); isMap {
			if d, has := m["_disabled"]; has && d == true {
				continue
			}
			// 剥掉面板内部标记：sing-box 严格解码，留着 `_disabled` 会整份拒载
			if _, has := m["_disabled"]; has {
				clean := make(map[string]interface{}, len(m))
				for k, vv := range m {
					if k != "_disabled" {
						clean[k] = vv
					}
				}
				m = clean
			}
			// 节点侧统计通道不能下发给客户端（见函数注释）
			if key == "experimental" {
				if _, has := m["v2ray_api"]; has {
					delete(m, "v2ray_api")
				}
			}
			if len(m) == 0 {
				continue
			}
			v = m
		}
		out[key] = v
		changed = true
	}
	if !changed {
		return data
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return data
	}
	return b
}

// injectJSONRules 把某个订阅格式**自己格式的路由规则原文**注入生成的 JSON 配置。
//
// 设计约定（用户明确要求"规则不互通、不转换、上传对应的规则就是了"）：
//   - rule_string 存的就是目标内核的原生规则 JSON：
//     sing-box 例：{"domain_suffix":["cn"],"outbound":"direct"}
//     xray     例：{"type":"field","domain":["geosite:cn"],"outboundTag":"direct"}
//   - 这里只做"塞进 route/routing.rules 数组"这一件事，**不做任何格式转换**——
//     Mihomo 的 DOMAIN-SUFFIX 行语法进不了 JSON 数组，反之亦然，各格式各传各的。
//   - 兼容整段 JSON 数组 / 单个对象 / 每行一条三种粘贴方式；
//     解析失败的条目直接跳过（宁可少一条规则，也不能让一行脏数据
//     毁掉整份订阅输出 —— 客户端拿到坏 JSON 会整个订阅失败）。
//   - section：sing-box 用 "route"，xray 用 "routing"。
func injectJSONRules(data []byte, rules []entity.MihomoRule, section string) []byte {
	if len(rules) == 0 || len(data) == 0 {
		return data
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return data
	}

	parsed := make([]interface{}, 0, len(rules))
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		raw := strings.TrimSpace(r.RuleString)
		if raw == "" {
			continue
		}
		items := parseRuleJSON(raw)
		if len(items) == 0 {
			// 历史/误填的 Mihomo 行语法进不了 JSON 数组，静默丢弃会让用户以为规则生效了。
			log.Printf("[subscription] %s rule skipped (not valid JSON): %.120s", section, raw)
			continue
		}
		parsed = append(parsed, items...)
	}
	if len(parsed) == 0 {
		return data
	}

	sec, _ := cfg[section].(map[string]interface{})
	if sec == nil {
		sec = map[string]interface{}{}
	}
	existing, _ := sec["rules"].([]interface{})
	sec["rules"] = append(existing, parsed...)
	cfg[section] = sec

	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return data
	}
	return out
}

// parseRuleJSON 把一条 rule_string 解析成规则对象列表。
// 依次尝试：整段 JSON（数组/对象）→ 逐行 JSON。都失败则返回空（跳过该条）。
func parseRuleJSON(raw string) []interface{} {
	var v interface{}
	if err := json.Unmarshal([]byte(raw), &v); err == nil {
		if arr, ok := v.([]interface{}); ok {
			return arr
		}
		return []interface{}{v}
	}
	// 逐行：textarea 里每行一条规则
	var out []interface{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ","))
		if line == "" {
			continue
		}
		var one interface{}
		if err := json.Unmarshal([]byte(line), &one); err == nil {
			out = append(out, one)
		}
	}
	return out
}

// injectRuleSets 把配置里定义的**外部规则集**注入生成的 sing-box 订阅。
//
// 关键（实测 sing-box 1.15 严格解码）：rule_set 必须位于 **route 段内**，
// 顶层写 rule_set 会让核心整份配置拒载：
//
//	FATAL: decode config: rule_set: json: unknown field "rule_set"
//
// 引入方式与 Clash 的 rule-providers 完全一致，遵循"规则不互通、不转换"的约定：
//   - 定义来源：优先 route.rule_set（与协议中心 Route 编辑器同一处），
//     兼容历史配置里顶层 rule_set / rule-set 的旧写法
//   - 规则侧由用户自己写 {"rule_set":["geosite-cn"],"outbound":"direct"}，
//     同样走 injectJSONRules 原样注入 route.rules
//   - 兼容数组或单个对象两种值
//   - 按 tag 去重：订阅已带的 tag 不重复追加
//   - 解析失败静默跳过（一段脏配置不能毁掉整份订阅输出）
func injectRuleSets(data []byte, cfg *entity.MihomoConfig) []byte {
	if cfg == nil || len(data) == 0 {
		return data
	}
	var raw map[string]interface{}
	if err := json.Unmarshal([]byte(cfg.ConfigJSON), &raw); err != nil {
		return data
	}
	// 定义优先取 route.rule_set（正确位置），回退顶层旧字段
	var src interface{}
	if route, ok := raw["route"].(map[string]interface{}); ok {
		src = route["rule_set"]
		if src == nil {
			src = route["rule-set"]
		}
	}
	if src == nil {
		src = raw["rule_set"]
	}
	if src == nil {
		src = raw["rule-set"]
	}
	if src == nil {
		return data
	}
	items, ok := src.([]interface{})
	if !ok {
		one, isObj := src.(map[string]interface{})
		if !isObj {
			return data
		}
		items = []interface{}{one}
	}
	if len(items) == 0 {
		return data
	}

	var out map[string]interface{}
	if err := json.Unmarshal(data, &out); err != nil {
		return data
	}
	route, _ := out["route"].(map[string]interface{})
	if route == nil {
		route = map[string]interface{}{}
	}
	existing, _ := route["rule_set"].([]interface{})
	seen := make(map[string]bool, len(existing))
	for _, it := range existing {
		if m, ok := it.(map[string]interface{}); ok {
			if tag, ok := m["tag"].(string); ok {
				seen[tag] = true
			}
		}
	}

	changed := false
	for _, it := range items {
		m, ok := it.(map[string]interface{})
		if !ok {
			continue
		}
		if tag, ok := m["tag"].(string); ok {
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
		}
		existing = append(existing, m)
		changed = true
	}
	// 历史配置里的 `rule-set`（连字符）是 sing-box 不认的字段：merge 会把整段 route
	// 原样带进订阅，只补 rule_set 不删旧键，客户端仍会因 unknown field "rule-set" FATAL。
	if _, has := route["rule-set"]; has {
		delete(route, "rule-set")
		changed = true
	}
	if !changed {
		return data
	}
	route["rule_set"] = existing
	out["route"] = route

	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return data
	}
	return b
}

// proxyGroupTag 是订阅里固定生成的「代理组」标签。
//
// 导入配置的规则/final 习惯用 proxy 指代原配置的代理组，而订阅只生成
// 「节点 tag + direct/block」。没有这个组时这些规则只能回落默认节点
// （等于全部裸连同一台）。固定生成一个 proxy 组，让它们按原意走代理。
const proxyGroupTag = "proxy"

// injectProxyGroup 给生成的订阅补一个 tag=proxy 的出站组：
//   - sing-box：type=selector，成员是全部节点（默认第一个节点，客户端可手选）；
//   - xray：routing.balancers 里加一个 random 策略的 balancer（xray 没有 selector
//     出站），并把 outboundTag=proxy 的规则改写成 balancerTag=proxy。
//
// 已存在同名出站（例如节点备注就叫 proxy）时不动，避免 duplicate tag 让整份配置拒载。
// 必须在 sanitizeJSONRoute 之前调用：否则 proxy 会被当成悬空引用回落默认节点。
func injectProxyGroup(data []byte, core string) []byte {
	if len(data) == 0 {
		return data
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil || cfg == nil {
		return data
	}
	outbounds, _ := cfg["outbounds"].([]interface{})
	nodeTags := make([]string, 0, len(outbounds))
	for _, item := range outbounds {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		tag, _ := m["tag"].(string)
		if tag == "" {
			continue
		}
		if strings.EqualFold(tag, proxyGroupTag) {
			// 节点自己就叫 proxy：再生成同名组会让客户端整份拒载
			return data
		}
		if tag == "direct" || tag == "block" {
			continue
		}
		nodeTags = append(nodeTags, tag)
	}
	if len(nodeTags) == 0 {
		return data
	}
	tags := make([]interface{}, 0, len(nodeTags))
	for _, tag := range nodeTags {
		tags = append(tags, tag)
	}

	if core == "singbox" {
		cfg["outbounds"] = append(outbounds, map[string]interface{}{
			"type":      "selector",
			"tag":       proxyGroupTag,
			"outbounds": tags,
			"default":   nodeTags[0],
		})
		log.Printf("[subscription] singbox: injected selector %q with %d nodes", proxyGroupTag, len(nodeTags))
	} else {
		routing, _ := cfg["routing"].(map[string]interface{})
		if routing == nil {
			routing = map[string]interface{}{}
		}
		balancers, _ := routing["balancers"].([]interface{})
		for _, item := range balancers {
			if m, ok := item.(map[string]interface{}); ok {
				if tag, _ := m["tag"].(string); strings.EqualFold(tag, proxyGroupTag) {
					return data
				}
			}
		}
		balancers = append(balancers, map[string]interface{}{
			"tag":      proxyGroupTag,
			"selector": tags,
			"strategy": map[string]interface{}{"type": "random"},
		})
		routing["balancers"] = balancers
		// xray 的 outboundTag 必须是真实出站，规则引用 proxy 时改成 balancerTag。
		if rules, ok := routing["rules"].([]interface{}); ok {
			for _, item := range rules {
				m, ok := item.(map[string]interface{})
				if !ok {
					continue
				}
				if out, _ := m["outboundTag"].(string); strings.EqualFold(out, proxyGroupTag) {
					delete(m, "outboundTag")
					m["balancerTag"] = proxyGroupTag
				}
			}
		}
		cfg["routing"] = routing
		log.Printf("[subscription] xray: injected balancer %q with %d nodes", proxyGroupTag, len(nodeTags))
	}

	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return data
	}
	return b
}

// looksLikeMihomoDNS 判断 config_json 里的 dns 段是不是 Mihomo 形状。
// 这些键是 Mihomo 独有、sing-box / xray 都不认的字段，命中任意一个就说明
// 这段 dns 不能合并给 JSON 格式（否则客户端会因未知字段拒载）。
func looksLikeMihomoDNS(v interface{}) bool {
	m, ok := v.(map[string]interface{})
	if !ok {
		return false
	}
	for _, key := range []string{
		"enhanced-mode", "fake-ip-range", "fake-ip-filter", "fallback-filter",
		"nameserver-policy", "proxy-server-nameserver", "direct-nameserver",
		"default-nameserver", "fallback",
	} {
		if _, has := m[key]; has {
			return true
		}
	}
	return false
}

// sanitizeJSONRoute 清理合并后的路由段里指向不存在出站 / 规则集的引用。
//
// 为什么必须在服务端做：xray / sing-box 订阅的出站是按套餐动态生成的
// （节点名 + direct / block），而 config_json 与规则里的标签是用户从其它客户端
// 导入的，通常指向原配置的代理组（proxy、🚀 节点选择…）。这些标签不会被生成：
//   - sing-box：route.final 悬空 → 启动 FATAL（default outbound not found）；
//     规则命中悬空出站 → 该连接失败（outbound not found）；
//     rule_set 引用不存在的 tag → 启动 FATAL（rule-set not found）；
//     rule_set.download_detour 悬空 → 启动 FATAL（拉取规则集失败）。
//   - xray：规则命中不存在的 outboundTag → 连接被丢弃（non existing outTag）；
//     规则只剩 outboundTag、没有任何匹配字段 → 启动 FATAL
//     （this rule has no effective fields）。
//
// 策略：
//   - 悬空出站：先做语义明确的别名映射（REJECT/blocked → block、DIRECT → direct），
//     再回落到默认出站（outbounds 第一条 = 节点）。规则保留在原位置，仍按原顺序
//     命中并走代理，避免"删掉规则后被后面的 catch-all 误伤"；
//   - 无法修复的引用（规则集/tag 不存在、final/download_detour 悬空、字段类型非法）
//     直接删除，保证订阅至少能启动；日志保留线索。
//
// core 取 "singbox" 或 "xray"，section 取 "route" 或 "routing"。
func sanitizeJSONRoute(data []byte, section, core string) []byte {
	if len(data) == 0 {
		return data
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil || cfg == nil {
		return data
	}
	sec, _ := cfg[section].(map[string]interface{})
	// sing-box 的 dns 段即使没有 route 也要清理（detour/final 悬空同样 FATAL）。
	if sec == nil && core != "singbox" {
		return data
	}

	outboundTags := map[string]bool{}
	defaultTag := ""
	if outbounds, ok := cfg["outbounds"].([]interface{}); ok {
		for _, item := range outbounds {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if tag, _ := m["tag"].(string); tag != "" {
				outboundTags[tag] = true
				if defaultTag == "" {
					// 未命中任何规则时的默认出站 = outbounds 第一条（客户端语义）。
					defaultTag = tag
				}
			}
		}
	}

	changed := false
	if core == "singbox" {
		dns, _ := cfg["dns"].(map[string]interface{})
		changed = sanitizeSingboxDNS(dns, outboundTags) || changed
		if sec != nil {
			changed = sanitizeSingboxRoute(sec, outboundTags, singboxDNSTags(dns), defaultTag) || changed
		}
	} else {
		changed = sanitizeXrayRoute(sec, outboundTags, defaultTag) || changed
	}
	if !changed {
		return data
	}
	if sec != nil {
		cfg[section] = sec
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return data
	}
	return b
}

// singboxRuleSetUsable 校验一条 rule_set 定义能否随订阅下发给客户端，返回其 tag。
// 只有两种能下发：
//   - remote：必须有 tag + format(source/binary) + url；
//   - inline：必须有 tag + 非空 rules。
//
// local 指向客户端本机文件（订阅不会传文件，启动即 open no such file FATAL），
// 缺 tag/format/url 或 format 非法（如误写成 mihomo 的 yaml）也会让核心拒载整份配置。
func singboxRuleSetUsable(m map[string]interface{}) (string, bool) {
	tag, _ := m["tag"].(string)
	if tag == "" {
		return "", false
	}
	switch typ, _ := m["type"].(string); typ {
	case "remote":
		format, _ := m["format"].(string)
		if format != "source" && format != "binary" {
			return "", false
		}
		if u, _ := m["url"].(string); u == "" {
			return "", false
		}
	case "inline":
		rules, _ := m["rules"].([]interface{})
		if len(rules) == 0 {
			return "", false
		}
	default:
		return "", false
	}
	return tag, true
}

// singboxDNSTags 收集 dns.servers[].tag，用于校验 route.default_domain_resolver。
func singboxDNSTags(dns map[string]interface{}) map[string]bool {
	tags := map[string]bool{}
	if dns == nil {
		return tags
	}
	servers, _ := dns["servers"].([]interface{})
	for _, item := range servers {
		if m, ok := item.(map[string]interface{}); ok {
			if tag, _ := m["tag"].(string); tag != "" {
				tags[tag] = true
			}
		}
	}
	return tags
}

// sanitizeSingboxDNS 清理 DNS 段里指向不存在出站/服务器的引用：
//   - dns.servers[].detour 悬空 → 启动 FATAL（outbound detour not found）；
//   - dns.final 悬空 → 启动 FATAL（default DNS server not found）。
func sanitizeSingboxDNS(dns map[string]interface{}, outboundTags map[string]bool) bool {
	if dns == nil {
		return false
	}
	changed := false
	if servers, ok := dns["servers"].([]interface{}); ok {
		for _, item := range servers {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if detour, _ := m["detour"].(string); detour != "" && !outboundTags[detour] {
				log.Printf("[subscription] singbox: dns server %q detour %q not in outbounds, removed", getString(m, "tag", ""), detour)
				delete(m, "detour")
				changed = true
			}
		}
	}
	tags := singboxDNSTags(dns)
	if final, _ := dns["final"].(string); final != "" && !tags[final] {
		log.Printf("[subscription] singbox: dns.final %q not in dns servers, removed", final)
		delete(dns, "final")
		changed = true
	}
	return changed
}

// jsonOutboundAliases 把各生态里语义明确的等价出站标签映射到订阅生成的标签。
// 只做不会改变分流含义的映射（大小写/常见黑名单 tag），未知 tag 再回落到默认出站。
var jsonOutboundAliases = map[string]string{
	"direct":      "direct",
	"block":       "block",
	"reject":      "block",
	"reject-drop": "block",
	"blocked":     "block",
}

func jsonOutboundAlias(tag string) string {
	return jsonOutboundAliases[strings.ToLower(strings.TrimSpace(tag))]
}

// resolveJSONOutbound 把规则里的出站标签解析成订阅里实际存在的 tag：
// 精确匹配 → 别名（REJECT/blocked → block）→ 大小写不敏感匹配（PROXY → proxy、
// DIRECT → direct）。导入配置里大写写法很常见，直接丢给客户端会 outbound not found。
// 返回空表示解析不到，调用方再回落到默认出站。
func resolveJSONOutbound(tag string, outboundTags map[string]bool) string {
	if outboundTags[tag] {
		return tag
	}
	if mapped := jsonOutboundAlias(tag); mapped != "" && outboundTags[mapped] {
		return mapped
	}
	for existing := range outboundTags {
		if strings.EqualFold(existing, tag) {
			return existing
		}
	}
	return ""
}

func sanitizeSingboxRoute(sec map[string]interface{}, outboundTags, dnsTags map[string]bool, defaultTag string) bool {
	changed := false

	ruleSetTags := map[string]bool{}
	if sets, ok := sec["rule_set"].([]interface{}); ok {
		kept := make([]interface{}, 0, len(sets))
		for _, item := range sets {
			m, ok := item.(map[string]interface{})
			if !ok {
				changed = true
				continue
			}
			tag, ok := singboxRuleSetUsable(m)
			if !ok {
				log.Printf("[subscription] singbox: invalid rule_set %v dropped (need remote+tag+format+url, inline+tag+rules; local has no client file)", m)
				changed = true
				continue
			}
			ruleSetTags[tag] = true
			if detour, _ := m["download_detour"].(string); detour != "" && !outboundTags[detour] {
				log.Printf("[subscription] singbox: rule_set %q download_detour %q not in outbounds, removed", getString(m, "tag", ""), detour)
				delete(m, "download_detour")
				changed = true
			}
			// http_clients 段不会随订阅下发（config_json 的合并白名单里没有它），
			// 悬空引用会让核心启动 FATAL（http_client not found）。
			if hc, _ := m["http_client"].(string); hc != "" {
				log.Printf("[subscription] singbox: rule_set %q http_client %q is not delivered, removed", getString(m, "tag", ""), hc)
				delete(m, "http_client")
				changed = true
			}
			kept = append(kept, m)
		}
		if len(kept) != len(sets) {
			if len(kept) == 0 {
				delete(sec, "rule_set")
			} else {
				sec["rule_set"] = kept
			}
			changed = true
		}
	}

	if final, _ := sec["final"].(string); final != "" && !outboundTags[final] {
		log.Printf("[subscription] singbox: route.final %q not in outbounds, removed", final)
		delete(sec, "final")
		changed = true
	}

	// default_domain_resolver 指向不存在的 DNS server tag 会让核心启动 FATAL
	// （default domain resolver not found）。值既可能是字符串也可能是对象。
	switch v := sec["default_domain_resolver"].(type) {
	case string:
		if v != "" && !dnsTags[v] {
			log.Printf("[subscription] singbox: route.default_domain_resolver %q not in dns servers, removed", v)
			delete(sec, "default_domain_resolver")
			changed = true
		}
	case map[string]interface{}:
		if tag, _ := v["server"].(string); tag != "" && !dnsTags[tag] {
			log.Printf("[subscription] singbox: route.default_domain_resolver.server %q not in dns servers, removed", tag)
			delete(sec, "default_domain_resolver")
			changed = true
		}
	}

	if rules, ok := sec["rules"].([]interface{}); ok {
		kept := make([]interface{}, 0, len(rules))
		for _, item := range rules {
			m, ok := item.(map[string]interface{})
			if !ok {
				log.Printf("[subscription] singbox: non-object route rule skipped")
				changed = true
				continue
			}
			keep, modified := fixSingboxRuleRefs(m, outboundTags, ruleSetTags, defaultTag)
			if !keep {
				log.Printf("[subscription] singbox: route rule references missing rule_set or invalid fields, skipped: %v", m)
				changed = true
				continue
			}
			if modified {
				changed = true
			}
			kept = append(kept, m)
		}
		if len(kept) != len(rules) {
			sec["rules"] = kept
			changed = true
		}
	}
	return changed
}

// fixSingboxRuleRefs 修正/校验一条规则（含 logical 子规则）的出站与规则集引用。
//
// 悬空出站不直接丢规则：先按别名映射（REJECT → block 等），再回落到默认出站
// （outbounds 第一条）。这样原规则仍然按原位置命中、走代理，不会被后面的
// catch-all（例如 MATCH → direct）误伤；只有规则集引用不存在或字段类型非法才丢弃。
func fixSingboxRuleRefs(rule map[string]interface{}, outboundTags, ruleSetTags map[string]bool, defaultTag string) (keep bool, changed bool) {
	// 1.11+ 的 action 规则（reject / sniff / resolve…）不用 outbound。
	action := ""
	if raw, has := rule["action"]; has {
		v, ok := raw.(string)
		if !ok {
			return false, false
		}
		action = v
	}
	if raw, has := rule["outbound"]; has {
		out, ok := raw.(string)
		if !ok {
			return false, false
		}
		if (action == "" || action == "route") && out != "" && !outboundTags[out] {
			target := resolveJSONOutbound(out, outboundTags)
			if target == "" {
				target = defaultTag
			}
			if target == "" {
				return false, false
			}
			log.Printf("[subscription] singbox: route rule outbound %q not in outbounds, rewritten to %q", out, target)
			rule["outbound"] = target
			changed = true
		}
	}
	if raw, has := rule["rule_set"]; has {
		tags, ok := raw.([]interface{})
		if !ok {
			return false, false
		}
		for _, item := range tags {
			tag, _ := item.(string)
			if tag != "" && !ruleSetTags[tag] {
				return false, false
			}
		}
	}
	if raw, has := rule["rules"]; has {
		nested, ok := raw.([]interface{})
		if !ok {
			return false, false
		}
		for _, item := range nested {
			m, ok := item.(map[string]interface{})
			if !ok {
				return false, false
			}
			nestedKeep, nestedChanged := fixSingboxRuleRefs(m, outboundTags, ruleSetTags, defaultTag)
			if !nestedKeep {
				return false, false
			}
			changed = changed || nestedChanged
		}
	}
	return true, changed
}

func sanitizeXrayRoute(sec map[string]interface{}, outboundTags map[string]bool, defaultTag string) bool {
	changed := false

	// 先修剪 balancer 的 selector：指向不存在出站的成员会让该 balancer 永远选不中，
	// 成员全被剪掉时整个 balancer 也没意义。
	balancerTags := map[string]bool{}
	if balancers, ok := sec["balancers"].([]interface{}); ok {
		kept := make([]interface{}, 0, len(balancers))
		for _, item := range balancers {
			m, ok := item.(map[string]interface{})
			if !ok {
				changed = true
				continue
			}
			// xray 对空 selector 直接 FATAL（empty selector list），
			// selector 缺失/类型不对同样会被拒载，必须整条丢弃。
			selector, okSel := m["selector"].([]interface{})
			if !okSel || len(selector) == 0 {
				log.Printf("[subscription] xray: balancer %q has no selector, dropped", getString(m, "tag", ""))
				changed = true
				continue
			}
			keptSel := make([]interface{}, 0, len(selector))
			for _, s := range selector {
				tag, _ := s.(string)
				if tag != "" && outboundTags[tag] {
					keptSel = append(keptSel, s)
				}
			}
			if len(keptSel) == 0 {
				log.Printf("[subscription] xray: balancer %q has no existing outbound, dropped", getString(m, "tag", ""))
				changed = true
				continue
			}
			if len(keptSel) != len(selector) {
				m["selector"] = keptSel
				changed = true
			}
			// fallbackTag 悬空同样会让 xray 启动失败（not all dependencies are resolved）。
			if fb, _ := m["fallbackTag"].(string); fb != "" && !outboundTags[fb] {
				log.Printf("[subscription] xray: balancer %q fallbackTag %q not in outbounds, removed", getString(m, "tag", ""), fb)
				delete(m, "fallbackTag")
				changed = true
			}
			if tag, _ := m["tag"].(string); tag != "" {
				balancerTags[tag] = true
			}
			kept = append(kept, m)
		}
		if len(kept) != len(balancers) {
			sec["balancers"] = kept
			changed = true
		}
	}

	if rules, ok := sec["rules"].([]interface{}); ok {
		kept := make([]interface{}, 0, len(rules))
		for _, item := range rules {
			m, ok := item.(map[string]interface{})
			if !ok {
				log.Printf("[subscription] xray: non-object routing rule skipped")
				changed = true
				continue
			}
			if !xrayRuleHasMatcher(m) {
				log.Printf("[subscription] xray: routing rule has no effective fields, skipped: %v", m)
				changed = true
				continue
			}
			if tag, _ := m["outboundTag"].(string); tag != "" {
				// 语义等价的标签先映射（blocked/REJECT → block、DIRECT → direct）；
				// 其余悬空 tag（原配置的 proxy / 代理组）回落到默认出站，
				// 保持规则仍按原位置命中并走代理，而不是整条丢弃后被 catch-all 误伤。
				if !outboundTags[tag] {
					target := resolveJSONOutbound(tag, outboundTags)
					if target == "" {
						target = defaultTag
					}
					if target == "" {
						log.Printf("[subscription] xray: routing rule outboundTag %q not in outbounds, skipped", tag)
						changed = true
						continue
					}
					log.Printf("[subscription] xray: routing rule outboundTag %q not in outbounds, rewritten to %q", tag, target)
					m["outboundTag"] = target
					changed = true
				}
			}
			if tag, _ := m["balancerTag"].(string); tag != "" && !balancerTags[tag] {
				// balancer 被剪掉后规则不能留着悬空 balancerTag（xray 会报错/丢弃连接），
				// 改成显式默认出站。
				if defaultTag == "" {
					log.Printf("[subscription] xray: routing rule balancerTag %q not in balancers, skipped", tag)
					changed = true
					continue
				}
				log.Printf("[subscription] xray: routing rule balancerTag %q not in balancers, rewritten to outboundTag %q", tag, defaultTag)
				delete(m, "balancerTag")
				m["outboundTag"] = defaultTag
				changed = true
			}
			kept = append(kept, m)
		}
		if len(kept) != len(rules) {
			sec["rules"] = kept
			changed = true
		}
	}
	return changed
}

// xrayMatcherKeys 是 xray 路由规则里真正的匹配字段（见 infra/conf/router.go 的
// FieldRule）。不在这个集合里的键（例如把 Mihomo 的 domain_suffix 直接粘进来）
// xray 会忽略；如果一条规则除了 outboundTag 没有任何有效匹配字段，xray 启动即
// FATAL（this rule has no effective fields），整份订阅会被拒载。
var xrayMatcherKeys = map[string]bool{
	"domain":     true,
	"domains":    true,
	"ip":         true,
	"port":       true,
	"network":    true,
	"sourceIP":   true,
	"source":     true,
	"sourcePort": true,
	"user":       true,
	"vlessRoute": true,
	"inboundTag": true,
	"protocol":   true,
	"attrs":      true,
	"localIP":    true,
	"localPort":  true,
	"process":    true,
	"localOS":    true,
	"webhook":    true,
}

// xrayRuleHasMatcher 判断规则里是否有真正的匹配字段。
func xrayRuleHasMatcher(rule map[string]interface{}) bool {
	for key, value := range rule {
		if !xrayMatcherKeys[key] {
			continue
		}
		switch v := value.(type) {
		case nil:
			continue
		case string:
			if v != "" {
				return true
			}
		case []interface{}:
			if len(v) > 0 {
				return true
			}
		case map[string]interface{}:
			if len(v) > 0 {
				return true
			}
		case bool:
			if v {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// dropReservedAllNodesProvider 防御性移除保留 provider `subscription-nodes`：
// 它是"本套餐全部节点"的兜底来源，节点组/外部源已经覆盖同样的节点；客户端会把
// proxy-provider 当成可见分组，多列一个"全部节点"对使用者没有意义。
func dropReservedAllNodesProvider(defs []mihomoProviderDefinition) []mihomoProviderDefinition {
	out := make([]mihomoProviderDefinition, 0, len(defs))
	for _, def := range defs {
		if def.Key == providercfg.ReservedAllNodesKey {
			continue
		}
		out = append(out, def)
	}
	return out
}

// writeMihomoProxyProviders 输出套餐级 proxy-providers 段。
//
// 定义来自套餐（内部节点组自动生成 + 套餐配置的外部源），不再从共享
// mihomo_configs.config_json 透出 —— 共享 YAML 会被多个套餐复用。
func writeMihomoProxyProviders(yaml *strings.Builder, defs []mihomoProviderDefinition) {
	if len(defs) == 0 {
		return
	}
	yaml.WriteString("\nproxy-providers:\n")
	preferred := []string{
		"type", "url", "path", "interval", "filter", "exclude-filter", "exclude-type",
		"health-check", "override", "header",
	}
	for _, def := range defs {
		yaml.WriteString("  " + formatYAMLString(def.Key) + ":\n")
		seen := map[string]bool{}
		for _, key := range preferred {
			if value, ok := def.Fields[key]; ok {
				writeYAMLField(yaml, key, value, 2)
				seen[key] = true
			}
		}
		for _, key := range getSortedKeys(def.Fields) {
			if seen[key] {
				continue
			}
			writeYAMLField(yaml, key, def.Fields[key], 2)
		}
	}
}

func buildMihomoProxiesYAML(proxyMaps []map[string]interface{}) string {
	var yaml strings.Builder
	yaml.WriteString("proxies:\n")
	for _, proxyMap := range proxyMaps {
		writeMihomoProxyMap(&yaml, proxyMap, 2)
	}
	return yaml.String()
}

func getMihomoProxyNames(proxyMaps []map[string]interface{}) []string {
	names := make([]string, 0, len(proxyMaps))
	for _, proxyMap := range proxyMaps {
		name, _ := proxyMap["name"].(string)
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

// writeProxyGroups writes proxy-groups.
//
// 组的节点来源由 buildMihomoGroupPlans 预先算好：
//   - 原始模式把来源展开成显式节点名（服务端已应用组级 filter/exclude-filter）；
//   - Provider 模式写 use 引用 provider key，filter 等字段原样输出。
//
// 空组补 DIRECT：既没有静态出站、也没有任何来源时，组不能为空。
func writeProxyGroups(yaml *strings.Builder, value interface{}, plans map[string]mihomoGroupPlan) {
	groups, ok := value.([]interface{})
	if !ok || len(groups) == 0 {
		return
	}
	yaml.WriteString("proxy-groups:\n")
	for _, g := range groups {
		group, ok := g.(map[string]interface{})
		if !ok {
			continue
		}
		name := getString(group, "name", "")
		plan := plans[name]
		groupType := getString(group, "type", "select")
		yaml.WriteString("  - name: " + formatYAMLString(name) + "\n")
		yaml.WriteString("    type: " + groupType + "\n")

		// 静态 proxies 原样保留（特别出口如 DIRECT、其它组名等）+ 原始模式注入的节点名
		proxies := dedupeStrings(append(getStringSlice(group, "proxies"), plan.Proxies...))

		if len(proxies) > 0 {
			yaml.WriteString("    proxies:\n")
			for _, p := range proxies {
				yaml.WriteString("      - " + formatYAMLString(p) + "\n")
			}
		}

		// Provider 模式：use 引用套餐自动生成的 provider
		if len(plan.Use) > 0 {
			yaml.WriteString("    use:\n")
			for _, p := range plan.Use {
				yaml.WriteString("      - " + formatYAMLString(p) + "\n")
			}
		}

		// 空组兜底
		if len(proxies) == 0 && len(plan.Use) == 0 {
			yaml.WriteString("    proxies:\n")
			yaml.WriteString("      - " + formatYAMLString("DIRECT") + "\n")
		}

		// 健康检查字段只对会主动探测的组类型有意义：select / relay 默认不探测，
		// 带 url/interval 只会让客户端显示一个永远"超时"的延迟，且会把只承载
		// 内网路由的出站组（如 WireGuard 旁路）误标成故障。
		// 面板 UI 的「健康检查」开关以内部字段 `_healthCheck` 落库：显式 true 时
		// 按用户选择输出（select/relay 也能开），显式 false 时其它类型也一并关闭；
		// 没有该字段的历史模板按类型默认（select/relay 不输出）。
		needsHealthCheck := proxyGroupNeedsHealthCheck(groupType)
		if v, ok := group["_healthCheck"].(bool); ok {
			needsHealthCheck = v
		}
		if needsHealthCheck {
			if url := getString(group, "url", ""); url != "" {
				yaml.WriteString("    url: " + formatYAMLString(url) + "\n")
			}
			if interval := getInt(group, "interval", 0); interval > 0 {
				yaml.WriteString(fmt.Sprintf("    interval: %d\n", interval))
			}
			if lazy, ok := group["lazy"].(bool); ok && lazy {
				yaml.WriteString("    lazy: true\n")
			}
			if timeout := getInt(group, "timeout", 0); timeout > 0 {
				yaml.WriteString(fmt.Sprintf("    timeout: %d\n", timeout))
			}
			if maxFailed := getInt(group, "max-failed-times", 0); maxFailed > 0 {
				yaml.WriteString(fmt.Sprintf("    max-failed-times: %d\n", maxFailed))
			}
		}
		if filter := getString(group, "filter", ""); filter != "" {
			yaml.WriteString("    filter: " + formatYAMLString(filter) + "\n")
		}
		if excludeFilter := getString(group, "exclude-filter", ""); excludeFilter != "" {
			yaml.WriteString("    exclude-filter: " + formatYAMLString(excludeFilter) + "\n")
		}
		if excludeType := getString(group, "exclude-type", ""); excludeType != "" {
			yaml.WriteString("    exclude-type: " + formatYAMLString(excludeType) + "\n")
		}

		// 其余原生字段原样透出（include-all-proxies / include-all-providers /
		// disable-udp / interface-name / routing-mark / tolerance / empty-fallback 等）。
		// `_` 开头是面板 UI 内部字段，不能下发给客户端；proxies/use/name/type 已单独处理。
		handled := map[string]bool{
			"name": true, "type": true, "proxies": true, "use": true,
			"url": true, "interval": true, "lazy": true, "timeout": true,
			"max-failed-times": true, "filter": true, "exclude-filter": true,
			"exclude-type": true, "_hasExternalNodes": true,
		}
		for _, key := range getSortedKeys(group) {
			if handled[key] || strings.HasPrefix(key, "_") {
				continue
			}
			// 探测相关字段与 url/interval 同源：关闭健康检查时一并省略
			if !needsHealthCheck && (key == "tolerance" || key == "expected-status") {
				continue
			}
			writeYAMLField(yaml, key, group[key], 2)
		}
	}
}

// proxyGroupNeedsHealthCheck 判断该代理组类型是否会主动做健康检查。
// mihomo 只有 url-test / fallback / load-balance 等类型会探测，
// select / relay 只按用户选择转发，配置 url/interval 不会生效。
func proxyGroupNeedsHealthCheck(groupType string) bool {
	switch strings.ToLower(strings.TrimSpace(groupType)) {
	case "select", "relay":
		return false
	}
	return true
}

func dedupeStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// itemIndent 是列表项"- "的缩进空格数：顶层 proxies 是 2；provider 的 payload 里要多缩两层（6）。
func writeMihomoProxyMap(yaml *strings.Builder, proxy map[string]interface{}, itemIndent int) {
	if len(proxy) == 0 {
		return
	}
	keys := getOrderedMihomoProxyKeys(proxy)
	if len(keys) == 0 {
		return
	}
	pad := strings.Repeat(" ", itemIndent)
	// 字段行缩进 = 列表项缩进 + 2（writeYAMLField 的 indent 参数是"两格数"）
	fieldIndent := itemIndent/2 + 1
	firstKey := keys[0]
	if value, ok := proxy[firstKey].(string); ok && value != "" {
		yaml.WriteString(pad + "- " + formatYAMLString(firstKey) + ": " + formatYAMLString(value) + "\n")
	} else {
		yaml.WriteString(pad + "-\n")
		writeYAMLField(yaml, firstKey, proxy[firstKey], fieldIndent)
	}
	for _, key := range keys[1:] {
		writeYAMLField(yaml, key, proxy[key], fieldIndent)
	}
}

func getOrderedMihomoProxyKeys(proxy map[string]interface{}) []string {
	preferred := []string{
		"name", "type", "server", "port", "uuid", "password", "cipher", "flow", "tls",
		"servername", "sni", "udp", "network", "alterId", "encryption", "plugin",
		"plugin-opts", "ws-opts", "grpc-opts", "http-opts", "h2-opts", "httpupgrade-opts",
		"xhttp-opts", "reality-opts", "ech-opts", "skip-cert-verify", "client-fingerprint",
		"fingerprint", "alpn",
	}
	seen := make(map[string]bool, len(proxy))
	keys := make([]string, 0, len(proxy))
	for _, key := range preferred {
		if _, ok := proxy[key]; ok {
			keys = append(keys, key)
			seen[key] = true
		}
	}
	for _, key := range getSortedKeys(proxy) {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	return keys
}

// isEmptyOrDisabled checks if a config field should be skipped in output.
// Only skips truly empty values, NOT false/0 which are valid config choices.
func isEmptyOrDisabled(key string, value interface{}) bool {
	if value == nil {
		return true
	}
	switch v := value.(type) {
	case string:
		return v == ""
	case []interface{}:
		return len(v) == 0
	case map[string]interface{}:
		return len(v) == 0
	}
	// bool, int, float64 are always valid (false/0 are explicit choices)
	return false
}

// getSortedKeys returns sorted keys from a map for consistent output.
func getSortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// Simple sort
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[i] > keys[j] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}

// writeYAMLField writes a single YAML field.
func writeYAMLField(yaml *strings.Builder, key string, value interface{}, indent int) {
	// Skip empty keys
	if key == "" {
		return
	}
	prefix := strings.Repeat("  ", indent)
	quotedKey := formatYAMLString(key)

	switch v := value.(type) {
	case map[string]interface{}:
		if len(v) == 0 {
			return
		}
		yaml.WriteString(prefix + quotedKey + ":\n")
		for _, k := range getSortedKeys(v) {
			writeYAMLField(yaml, k, v[k], indent+1)
		}
	case map[string]string:
		if len(v) == 0 {
			return
		}
		yaml.WriteString(prefix + quotedKey + ":\n")
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		for _, k := range keys {
			writeYAMLField(yaml, k, v[k], indent+1)
		}
	case map[string][]string:
		if len(v) == 0 {
			return
		}
		yaml.WriteString(prefix + quotedKey + ":\n")
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		for _, k := range keys {
			writeYAMLField(yaml, k, v[k], indent+1)
		}
	case []interface{}:
		if len(v) == 0 {
			return
		}
		yaml.WriteString(prefix + quotedKey + ":\n")
		for _, item := range v {
			switch i := item.(type) {
			case map[string]interface{}:
				yaml.WriteString(prefix + "  -\n")
				for _, k := range getSortedKeys(i) {
					writeYAMLField(yaml, k, i[k], indent+2)
				}
			default:
				// Always quote string values in arrays for safety
				if s, ok := i.(string); ok {
					yaml.WriteString(prefix + "  - " + formatYAMLValueQuoted(s) + "\n")
				} else {
					yaml.WriteString(prefix + "  - " + formatYAMLValue(i) + "\n")
				}
			}
		}
	case []string:
		if len(v) == 0 {
			return
		}
		yaml.WriteString(prefix + quotedKey + ":\n")
		for _, item := range v {
			yaml.WriteString(prefix + "  - " + formatYAMLValueQuoted(item) + "\n")
		}
	case string:
		if v != "" {
			yaml.WriteString(prefix + quotedKey + ": " + formatYAMLString(v) + "\n")
		}
	case bool:
		yaml.WriteString(prefix + quotedKey + ": " + fmt.Sprintf("%v", v) + "\n")
	case float64:
		yaml.WriteString(prefix + quotedKey + ": " + fmt.Sprintf("%v", v) + "\n")
	case int:
		yaml.WriteString(prefix + quotedKey + ": " + fmt.Sprintf("%d", v) + "\n")
	case nil:
		// Skip nil values
	}
}

func formatYAMLValue(v interface{}) string {
	switch val := v.(type) {
	case string:
		return formatYAMLString(val)
	case bool:
		return fmt.Sprintf("%v", val)
	case float64:
		return fmt.Sprintf("%v", val)
	default:
		return fmt.Sprintf("%v", val)
	}
}

func formatYAMLString(s string) string {
	if s == "" {
		return "\"\""
	}
	// YAML 1.1 把这些字符串当布尔/空值：find-process-mode: off 会被解析成 false，
	// mihomo 直接报 invalid find process mode。统一加引号。
	switch strings.ToLower(s) {
	case "true", "false", "null", "~", "y", "n", "yes", "no", "on", "off", ".inf", "-.inf", ".nan":
		return "\"" + s + "\""
	}
	// Quote if contains special YAML characters or could be ambiguous
	// 控制字符（\n \t \r …）也必须进引号并用 YAML 转义写法，否则会把值折行/写坏：
	// 名称类字段虽然已过 SanitizeNodeName，但密码、SNI、路径等值同样会走这里。
	if strings.ContainsAny(s, ":#{}[]&*!|>'\"@`,?+\\") || strings.ContainsAny(s, "\n\r\t\v\f") ||
		strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") ||
		strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "@") {
		escaped := strings.ReplaceAll(s, "\\", "\\\\")
		escaped = strings.ReplaceAll(escaped, "\"", "\\\"")
		escaped = strings.ReplaceAll(escaped, "\n", "\\n")
		escaped = strings.ReplaceAll(escaped, "\r", "\\r")
		escaped = strings.ReplaceAll(escaped, "\t", "\\t")
		return "\"" + escaped + "\""
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return "\"" + s + "\""
	}
	return s
}

// formatYAMLValueQuoted always wraps string in double quotes
func formatYAMLValueQuoted(s string) string {
	escaped := strings.ReplaceAll(s, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, "\"", "\\\"")
	return "\"" + escaped + "\""
}

// cleanDNSConfig removes corrupted nameserver-policy from DNS config
// and converts list-form nameserver-policy (imported from YAML) into a proper mapping.
func cleanDNSConfig(dns interface{}) interface{} {
	d, ok := dns.(map[string]interface{})
	if !ok {
		return dns
	}
	// Ensure all fake-ip-filter entries are quoted strings
	if filter, ok := d["fake-ip-filter"].([]interface{}); ok {
		quoted := make([]interface{}, len(filter))
		for i, f := range filter {
			quoted[i] = fmt.Sprintf("%v", f)
		}
		d["fake-ip-filter"] = quoted
	}
	// Handle nameserver-policy stored as a list of single-key maps (YAML import issue).
	// mihomo requires nameserver-policy to be a mapping, not a sequence.
	if nspList, ok := d["nameserver-policy"].([]interface{}); ok {
		merged := make(map[string]interface{})
		for _, item := range nspList {
			if m, ok := item.(map[string]interface{}); ok {
				for k, v := range m {
					if strings.Contains(k, "\n") {
						continue
					}
					merged[k] = v
				}
			}
		}
		if len(merged) > 0 {
			d["nameserver-policy"] = merged
		} else {
			delete(d, "nameserver-policy")
		}
	} else if nsp, ok := d["nameserver-policy"].(map[string]interface{}); ok {
		// Keep all keys as-is, only remove truly corrupted ones
		cleaned := make(map[string]interface{})
		for k, v := range nsp {
			if strings.Contains(k, "\n") {
				continue
			}
			cleaned[k] = v
		}
		d["nameserver-policy"] = cleaned
	}
	return d
}

// --- helpers ---

func (h *PublicHandler) loadShareDomains(ctx context.Context) []shareDomainEntry {
	// 只下发「探活健康 + 延迟达标」的条目：
	//   - 判失败的条目一律不进订阅（不再整池失败时回退全量 —— 那等于把坏地址
	//     分发出去，用户口径是「只拿成功的」）；
	//   - 设了延迟阈值时，未测过（latency=0）与超阈值的条目也不进（否则未测过的
	//     会因为延迟 0 被当成"最快"优先分发）。
	entries := make([]shareDomainEntry, 0, 32)
	maxLatency := h.probeMaxLatencyMs(ctx)

	// Load direct and cf_domain from share_domain_configs (NOT cf_ip, that comes from cf_ip_entries)
	if h.shareDomainRepo != nil {
		domains, err := h.shareDomainRepo.List(ctx, "")
		if err == nil {
			for _, d := range domains {
				if !d.Enabled || d.Value == "" {
					continue
				}
				// Skip cf_ip type - those come from cf_ip_entries table
				if d.Type == "cf_ip" {
					continue
				}
				entry := shareDomainEntry{
					Type: d.Type, Host: d.Value, Port: d.Port, LatencyMs: d.LatencyMs,
					TLSMode: d.TLSMode, SNI: d.SNI, ALPN: d.ALPN, Fingerprint: d.Fingerprint,
				}
				if d.Ports != "" {
					json.Unmarshal([]byte(d.Ports), &entry.Ports)
				}
				if len(entry.Ports) == 0 {
					entry.Ports = []int{entry.Port}
				}
				// direct 是直连域名，不参与优选探测（延迟永远是 0），
				// 不能套用「延迟达标」的筛选，否则设了阈值后会被全部误杀。
				if d.Type == "direct" {
					if d.Healthy {
						entries = append(entries, entry)
					}
					continue
				}
				if usableForShare(d.Healthy, entry.LatencyMs, maxLatency) {
					entries = append(entries, entry)
				}
			}
		}
	}

	// Load cf_ip from cf_ip_entries (separate table)
	if h.cfIPEntryRepo != nil {
		ips, err := h.cfIPEntryRepo.List(ctx, 0)
		if err == nil {
			for _, ip := range ips {
				// 只挑用户启用且探活通过的；未探测过（默认 true）照常使用。
				if ip.IP == "" || !ip.Enabled {
					continue
				}
				entry := shareDomainEntry{Type: "cf_ip", Host: ip.IP, Port: 443, LatencyMs: ip.LatencyMs, TLSMode: "auto"}
				if ip.Ports != "" {
					json.Unmarshal([]byte(ip.Ports), &entry.Ports)
				}
				if len(entry.Ports) == 0 {
					entry.Ports = []int{443}
				}
				if usableForShare(ip.Healthy, entry.LatencyMs, maxLatency) {
					entries = append(entries, entry)
				}
			}
		}
	}
	return entries
}

// usableForShare 判断一个优选条目能否下发给客户端：
//   - 必须探活健康（判失败的条目一律不发；不再"整池坏了回退全量"）；
//   - 设了延迟阈值（>0）时必须测过且不超阈值，未测过（0ms）不算达标；
//   - 阈值 0 = 不限制延迟（健康的都发）。
func usableForShare(healthy bool, latencyMs, maxMs int) bool {
	if !healthy {
		return false
	}
	if maxMs <= 0 {
		return true
	}
	return latencyMs > 0 && latencyMs <= maxMs
}

// probeMaxLatencyMs 读取探活延迟阈值（毫秒）；读不到或非法时返回 0（不限制）。
// 与 healthprobe.SettingMaxLatency 同键，探测配置改完对订阅渲染立即生效。
func (h *PublicHandler) probeMaxLatencyMs(ctx context.Context) int {
	if h.systemSettingRepo == nil {
		return 0
	}
	v, err := h.systemSettingRepo.GetByKey(ctx, "cfip.probe.max_latency_ms")
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func resolveHostPort(config map[string]interface{}, listenHost string, listenPort int, shareDomains []shareDomainEntry) (string, int) {
	if host, port, ok := resolveAccessDomain(config, listenPort, shareDomains); ok {
		return host, port
	}
	return fallbackHost(listenHost), listenPort
}

// resolveAccessDomain 解析「接入域名」最终下发给客户端的地址与端口。
//
// 设计语义（与分享域名池一致）：
//   - cf_domain / cf_ip：池是全局的，**指定了就返回指定的**；没指定具体值则从
//     对应池里随机取一个，端口用该条目自己的端口（多条 ports 时随机一条）。
//   - direct：直连域名是**节点级**列表，必须明确选择；没选 → ok=false 回退节点自身地址。
//     不能从全局池随机取 —— 池里可能包含别的节点的直连域名，随机取会得到
//     "界面对应下拉里根本没有" 的域名（2026-09-21 用户报的 server 不对）。
//   - custom：必须填写域名/IP；没填 → 回退。
//   - 未启用 / 类型未知 → ok=false，调用方按 公网IP → 主机名 → 内网IP → 监听地址 回退。
func resolveAccessDomain(config map[string]interface{}, listenPort int, shareDomains []shareDomainEntry) (string, int, bool) {
	ad, ok := config["_accessDomain"].(map[string]interface{})
	if !ok {
		return "", 0, false
	}
	if enabled, _ := ad["enabled"].(bool); !enabled {
		return "", 0, false
	}

	adType, _ := ad["type"].(string)
	portMode, _ := ad["directPortMode"].(string)

	switch adType {
	case "direct":
		domain, _ := ad["directDomain"].(string)
		if domain == "" {
			return "", 0, false
		}
		return domain, resolvePort(ad, portMode, listenPort, shareDomains, "direct", domain), true
	case "cf_domain":
		// cf_domain / cf_ip 用的是 CDN 条目自身配置的端口（界面上这两种类型
		// 没有「端口模式」选项），因此显式传空 portMode —— 否则 direct 类型下
		// 残留的 "inbound" 选择会串到 CDN 域名上，链接端口与界面预览不一致。
		domain, _ := ad["cfDomain"].(string)
		if domain != "" {
			return domain, resolvePort(ad, "", listenPort, shareDomains, "cf_domain", domain), true
		}
		if d := pickRandomShareDomain(shareDomains, "cf_domain"); d != nil {
			return d.Host, resolvePortFromEntry(d, "", listenPort), true
		}
		return "", 0, false
	case "cf_ip":
		ip, _ := ad["cfIP"].(string)
		if ip != "" {
			return ip, resolvePort(ad, "", listenPort, shareDomains, "cf_ip", ip), true
		}
		if d := pickRandomShareDomain(shareDomains, "cf_ip"); d != nil {
			return d.Host, resolvePortFromEntry(d, "", listenPort), true
		}
		return "", 0, false
	case "custom":
		domain, _ := ad["customDomain"].(string)
		if domain == "" {
			return "", 0, false
		}
		// custom 类型自己的「端口模式」：inbound = 用入站监听端口（与界面一致），
		// 否则用自定义端口（默认 443）。此前完全没有读 customPortMode，
		// 导致界面上选了「使用入站端口」也不生效。
		if mode, _ := ad["customPortMode"].(string); mode == "inbound" {
			return domain, listenPort, true
		}
		customPort := 443
		if p, ok := ad["customPort"].(float64); ok && p > 0 {
			customPort = int(p)
		}
		return domain, customPort, true
	}
	return "", 0, false
}

// applyExternalNodeAccessDomain 把外部节点「访问域名」里**明确选择**的域名/IP
// 覆盖到代理配置的 server/port 上（CDN 加速 / 优选 IP）。
//
// 语义与入站 _accessDomain 完全一致：
//   - 未启用 / 选了类型但没选具体域名 → 不改动，保持导入时的 server/port；
//   - SNI / Host 等字段一律不动（这正是 CDN 回源能用的前提）。
//
// 端口为 0（如 hy2 端口跳跃 ports: "40000-50000"）时只换地址、不换端口。
func applyExternalNodeAccessDomain(pm map[string]interface{}, n *entity.ExternalNode, shareDomains []shareDomainEntry) {
	if pm == nil || n == nil || n.AccessDomainJSON == "" {
		return
	}
	ad := n.LoadAccessDomain()
	if len(ad) == 0 {
		return
	}
	listenPort := n.Port
	if listenPort <= 0 {
		switch p := pm["port"].(type) {
		case float64:
			listenPort = int(p)
		case int:
			listenPort = p
		}
	}
	host, port, ok := resolveAccessDomain(map[string]interface{}{"_accessDomain": ad}, listenPort, shareDomains)
	if !ok || host == "" {
		return
	}
	pm["server"] = host
	if port > 0 {
		// 与 JSON 反序列化后的形状保持一致（float64）：mihomoProxyMapToNode
		// 只认 string/float64，写成 int 会让 sing-box/xray 的端口变成 0。
		pm["port"] = float64(port)
	}
}

// preferNodeAddress 按「公网 IP → 主机名 → 内网 IP」挑节点自身的对外地址（空串=都没有）。
//
// ⚠ 主机名必须排在「内网 IP」之前 ✗：很多节点只填了 hostname（或 hostname 本身就是
// 对外可达的地址，如 192.168.2.50），而 public_ip / internal_ip 留空 —— 若跳过 hostname，
// 分享地址会一路落到监听地址兜底（0.0.0.0 → 127.0.0.1），下发给客户端的 server 就变成
// 客户端本机地址，必然连不上（真机现象 ✓）。
func preferNodeAddress(node entity.NodeServer) string {
	if node.PublicIP != "" {
		return node.PublicIP
	}
	if node.Hostname != "" {
		return node.Hostname
	}
	return node.InternalIP
}

// shareAddress 计算「发给客户端的地址」：
//  1. 接入域名里**已明确选择**的域名/IP（resolveAccessDomain）；
//  2. 否则按节点自身地址依次取：**公网 IP → 主机名（Hostname）→ 内网 IP**；
//  3. 都没有才用监听地址兜底（0.0.0.0/:: → 127.0.0.1）。
//
// 关键：第 2 步是必需的 —— 启用了接入域名但下拉没选时，以前会从面板级分享域名列表里
// 随机抓一个（server 与界面选择无关、每次渲染还不同）；现在统一退到节点地址，
// 结果稳定且至少是能连的地址。
func (h *PublicHandler) shareAddress(ctx context.Context, cfg entity.InboundConfig, config, proxyConfig map[string]interface{}, shareDomains []shareDomainEntry) (string, int) {
	// 端口由「承载方式」决定，不由访问域名条目决定：
	//   - SNI 前置代理承载（unix/abstract socket、acceptProxyProtocol）→ 前置端口（默认 443）；
	//   - UDP 协议（hysteria/hysteria2/tuic）：nginx 的 ssl_preread 只分流 TCP，
	//     UDP 只能直连自己的监听端口（端口跳跃时是 cfg.Port/ports 范围）；
	//   - 其余直连入站 → 自己的监听端口。
	// fallback 内部入站的承载方式要看**入口入站**配置（proxyConfig）。
	sniBacked := inboundBehindSNIProxy(cfg, config)
	if !sniBacked && proxyConfig != nil {
		sniBacked = inboundBehindSNIProxy(cfg, proxyConfig)
	}

	port := cfg.Port
	if sniBacked {
		port = h.sharePort(ctx, cfg, config)
		if proxyConfig != nil {
			if p := h.sharePort(ctx, cfg, proxyConfig); p > 0 {
				port = p
			}
		}
	}

	host, entryPort, ok := resolveAccessDomain(config, port, shareDomains)
	if !ok {
		// 没配置访问域名：节点自身地址 + 上面的端口。
		if h.nodeServerRepo != nil {
			if node, err := h.nodeServerRepo.GetByID(ctx, cfg.ServerID); err == nil && node != nil {
				if host := preferNodeAddress(*node); host != "" {
					return host, port
				}
			}
		}
		return fallbackHost(cfg.Listen), port
	}

	// 访问域名只负责换地址；端口按承载方式：
	//   - SNI 承载 / UDP → 固定（前置端口 / 监听端口）；
	//   - 其余（含 CDN 回源、direct/custom 反代）→ 保留访问域名条目里的端口。
	if sniBacked || isUDPShareProtocol(cfg.Protocol) {
		if port <= 0 {
			port = entryPort
		}
		return host, port
	}
	if entryPort > 0 {
		return host, entryPort
	}
	return host, port
}

// isUDPShareProtocol 判断该协议是否走 UDP（SNI 分流不适用，端口必须用自己的监听端口）。
func isUDPShareProtocol(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "hysteria", "hysteria2", "tuic":
		return true
	}
	return false
}

// sharePort 返回入站对客户端应展示的端口。
//
// 面板的分流架构里，一部分入站只监听 unix socket / 抽象 socket，或者要求
// `acceptProxyProtocol`（由 nginx/caddy 在 443 上按 SNI 分流并补 PROXY 头）。
// 这类入站**不能直连自己的端口**：拿 xray 的监听端口生成链接，客户端连上去
// 只会被重置。对外统一用前置 SNI 端口（`proxy.sni_listen_port[.serverID]`，
// 默认 443）。
func (h *PublicHandler) sharePort(ctx context.Context, cfg entity.InboundConfig, config map[string]interface{}) int {
	if !inboundBehindSNIProxy(cfg, config) {
		return cfg.Port
	}
	if h.systemSettingRepo != nil {
		key := "proxy.sni_listen_port"
		if cfg.ServerID > 1 {
			key = fmt.Sprintf("proxy.sni_listen_port.%d", cfg.ServerID)
		}
		// 只读入站所在节点自己的 SNI 端口；缺失用 443，绝不回落到面板设置
		// （不同节点可能监听不同端口，回落到面板会给客户端发错端口）。
		if v, err := h.systemSettingRepo.GetByKey(ctx, key); err == nil {
			if p, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && p > 0 {
				return p
			}
		}
	}
	return 443
}

// inboundBehindSNIProxy 判断入站是否只能经由 SNI 前置代理访问：
//   - listen 是 unix socket 路径（/…）或抽象 socket（@…）：客户端根本连不到；
//   - sockopt.acceptProxyProtocol：必须由 nginx/caddy 补 PROXY 协议头。
func inboundBehindSNIProxy(cfg entity.InboundConfig, config map[string]interface{}) bool {
	listen := strings.TrimSpace(cfg.Listen)
	if strings.HasPrefix(listen, "/") || strings.HasPrefix(listen, "@") {
		return true
	}
	if ss, ok := config["streamSettings"].(map[string]interface{}); ok {
		if so, ok := ss["sockopt"].(map[string]interface{}); ok {
			if b, _ := so["acceptProxyProtocol"].(bool); b {
				return true
			}
		}
	}
	return false
}

// accessDomainType 取入站/外部节点接入域名的类型（direct / cf_domain / cf_ip / custom）。
func accessDomainType(config map[string]interface{}) string {
	if config == nil {
		return ""
	}
	ad, ok := config["_accessDomain"].(map[string]interface{})
	if !ok {
		return ""
	}
	return getString(ad, "type", "")
}

// frontTLSEntry 找到分享地址对应的域名条目；找不到且接入域名类型是 cf_* 时，
// 视为「TLS 在 CDN 上终结」的默认条目（auto）。
func frontTLSEntry(host, adType string, shareDomains []shareDomainEntry) *shareDomainEntry {
	h := strings.ToLower(strings.TrimSpace(host))
	if h != "" {
		for i := range shareDomains {
			if strings.ToLower(strings.TrimSpace(shareDomains[i].Host)) == h {
				return &shareDomains[i]
			}
		}
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(adType)), "cf_") {
		return &shareDomainEntry{Type: adType, Host: host, TLSMode: "auto"}
	}
	return nil
}

// frontTLSConfig 是「访问域名」上的前置 TLS 配置（入站与外部节点通用）。
//
// 配置位置：入口节点 → 入站编辑器 → 访问域名 → 开启 TLS。
// 这是节点侧的事实（同一个域名背后可能是 CF、别的 CDN、也可能是自家 nginx/caddy），
// 所以不再要求用户去 CF 优选域名池里配置。
type frontTLSConfig struct {
	Enabled     bool
	SNI         string
	ALPN        string
	Fingerprint string
	// Path 是外层反向代理给该入站挂的 URL 路径（如 `/apps`、`/apps?ed=2560`）。
	// 入站自己的传输路径是 `/` 时，客户端必须连 `/apps`，否则反代按 location 匹配不上。
	// 只有带 HTTP 路径的传输（ws / httpupgrade / xhttp / h2）与 gRPC 有意义；
	// 空串表示「不改，沿用入站自己的路径」。
	Path string
}

// accessDomainFrontTLS 读取 _accessDomain.tls。第二个返回值为 true 表示用户
// 显式配置过（Enabled=false 即「跟随核心，不覆盖」）。
func accessDomainFrontTLS(config map[string]interface{}) (frontTLSConfig, bool) {
	if config == nil {
		return frontTLSConfig{}, false
	}
	ad, ok := config["_accessDomain"].(map[string]interface{})
	if !ok {
		return frontTLSConfig{}, false
	}
	raw, ok := ad["tls"]
	if !ok || raw == nil {
		return frontTLSConfig{}, false
	}
	tlsMap, ok := raw.(map[string]interface{})
	if !ok {
		return frontTLSConfig{}, false
	}
	cfg := frontTLSConfig{}
	cfg.Enabled, _ = tlsMap["enabled"].(bool)
	cfg.SNI, _ = tlsMap["sni"].(string)
	cfg.ALPN, _ = tlsMap["alpn"].(string)
	cfg.Fingerprint, _ = tlsMap["fingerprint"].(string)
	cfg.Path, _ = tlsMap["path"].(string)
	return cfg, true
}

// applyFrontTLS 给「核心没配 TLS、TLS 在 CDN/nginx/caddy 上终结」的节点补客户端 TLS 参数。
//
// 优先级：
//  1. 入口节点的访问域名显式配置了 tls（_accessDomain.tls）→ 以它为准：
//     enabled=true 强制 TLS（任何类型）；enabled=false 跟随核心、不改。
//  2. 否则沿用旧口径（分享域名条目 tls_mode）：
//     auto=cf_domain/cf_ip 自动 TLS；on=强制；off=不改。
//
// 已有 REALITY 时不覆盖；已有 TLS 时只补缺失的 SNI / ALPN / 指纹。
func applyFrontTLS(config map[string]interface{}, host, adType string, shareDomains []shareDomainEntry) {
	if config == nil {
		return
	}
	if tlsCfg, explicit := accessDomainFrontTLS(config); explicit {
		// 反代挂载路径与「TLS 在哪终结」是两件事：填了就覆盖传输路径，
		// 即使 enabled=false（跟随核心 TLS）也生效。
		applyFrontTLSFrontPath(config, tlsCfg.Path)
		if !tlsCfg.Enabled {
			return // 跟随核心
		}
		applyFrontTLSSettings(config, host, tlsCfg.SNI, tlsCfg.ALPN, tlsCfg.Fingerprint)
		return
	}

	entry := frontTLSEntry(host, adType, shareDomains)
	if entry == nil {
		return
	}
	mode := strings.ToLower(strings.TrimSpace(entry.TLSMode))
	switch mode {
	case "off":
		return
	case "on":
		// 强制 TLS
	default:
		if !strings.HasPrefix(strings.ToLower(entry.Type), "cf_") {
			return
		}
	}
	applyFrontTLSSettings(config, host, entry.SNI, entry.ALPN, entry.Fingerprint)
}

// applyFrontTLSSettings 把 xray 入站的 streamSettings 改成 TLS 并写入 SNI/ALPN/指纹。
func applyFrontTLSSettings(config map[string]interface{}, host, sni, alpn, fingerprint string) {
	ss := getMap(config, "streamSettings")
	if ss == nil {
		ss = map[string]interface{}{}
		config["streamSettings"] = ss
	}
	sec := strings.ToLower(strings.TrimSpace(getString(ss, "security", "")))
	if sec == "reality" {
		return
	}
	if sec != "tls" {
		ss["security"] = "tls"
	}
	tls := getMap(ss, "tlsSettings")
	if tls == nil {
		tls = map[string]interface{}{}
		ss["tlsSettings"] = tls
	}
	if sni != "" {
		tls["serverName"] = sni
	} else if cur, _ := tls["serverName"].(string); cur == "" && !isIPHost(host) {
		// 域名本身就是 SNI；IP 没有可用 SNI 时不瞎写
		tls["serverName"] = host
	}
	if alpns := splitCSV(alpn); len(alpns) > 0 {
		tls["alpn"] = alpns
	}
	if fingerprint != "" {
		tls["settings"] = []interface{}{map[string]interface{}{"fingerprint": fingerprint}}
	}
}

// applyFrontTLSFrontPath 用「外层反代的挂载路径」覆盖客户端传输路径。
//
// 场景：核心入站的路径是 `/`，外面 nginx/caddy 用 `location /apps`（甚至带
// `?ed=2560` 早数据）反代到该入站。客户端如果仍按 `/` 连，请求打不到那个 location，
// 表现就是「订阅能拉、节点连不上」。这里把路径写进 streamSettings，分享链接与
// 三种订阅格式（mihomo / sing-box / xray）都从同一份 streamSettings 取，口径一致。
//
// 只处理带 URL 路径的传输：
//   - ws / httpupgrade / xhttp / h2：直接替换 path；
//   - gRPC：协议没有 URL 前缀概念，客户端路径恒为 `/{serviceName}/…`。
//     这里把前缀并进 serviceName（`apps` + `svc` → `apps/svc`），反代需在
//     `grpc_pass` 上把该前缀去掉（例如 `grpc_pass grpc://127.0.0.1:PORT/;`）；
//   - raw / mkcp / quic 等没有路径：忽略（填了也不会瞎写字段）。
func applyFrontTLSFrontPath(config map[string]interface{}, frontPath string) {
	p := strings.TrimSpace(frontPath)
	if p == "" || config == nil {
		return
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	ss := getMap(config, "streamSettings")
	if ss == nil {
		return
	}
	network := domain.StreamTransport(ss)
	switch network {
	case "ws":
		setTransportPath(ss, "wsSettings", p)
	case "httpupgrade":
		setTransportPath(ss, "httpupgradeSettings", p)
	case "xhttp":
		setTransportPath(ss, "xhttpSettings", p)
	case "h2":
		setTransportPath(ss, "h2Settings", p)
	case "http":
		setTransportPath(ss, "httpSettings", p)
	case "grpc":
		// 查询串（?ed=2560）对 gRPC 没有意义：serviceName 里不能带 `?`。
		prefix := strings.TrimPrefix(p, "/")
		if i := strings.IndexAny(prefix, "?#"); i >= 0 {
			prefix = prefix[:i]
		}
		prefix = strings.Trim(prefix, "/")
		if prefix == "" {
			return
		}
		grpc := getMap(ss, "grpcSettings")
		if grpc == nil {
			grpc = map[string]interface{}{}
			ss["grpcSettings"] = grpc
		}
		cur, _ := grpc["serviceName"].(string)
		cur = strings.Trim(cur, "/")
		if cur == "" {
			grpc["serviceName"] = prefix
		} else if !strings.HasPrefix(cur, prefix+"/") && cur != prefix {
			grpc["serviceName"] = prefix + "/" + cur
		}
		if v, ok := ss["serviceName"].(string); ok && v != "" {
			ss["serviceName"] = grpc["serviceName"]
		}
	}
}

// setTransportPath 写入传输设置里的 path，并同步 sing-box 归一看法的顶层 path
// （singboxToXrayStreamSettings 会同时写 `ss.path` 与 `ss.wsSettings.path`，
// 只改一处会让两条读取路径不一致）。
func setTransportPath(ss map[string]interface{}, key, path string) {
	settings := getMap(ss, key)
	if settings == nil {
		settings = map[string]interface{}{}
		ss[key] = settings
	}
	settings["path"] = path
	if _, ok := ss["path"]; ok {
		ss["path"] = path
	}
}

func isIPHost(h string) bool {
	return net.ParseIP(strings.Trim(strings.TrimSpace(h), "[]")) != nil
}

func splitCSV(s string) []string {
	out := make([]string, 0, 2)
	for _, p := range strings.Split(s, ",") {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func resolvePort(ad map[string]interface{}, portMode string, listenPort int, shareDomains []shareDomainEntry, adType, domain string) int {
	if portMode == "inbound" {
		return listenPort
	}
	for i := range shareDomains {
		if shareDomains[i].Host == domain {
			return resolvePortFromEntry(&shareDomains[i], portMode, listenPort)
		}
	}
	return 443
}

// pickRandomShareDomain 从指定类型的池里随机取一个条目（cf_domain / cf_ip 未指定具体值时用）。
// 池里没有该类型条目时返回 nil，调用方回退节点自身地址。
func pickRandomShareDomain(entries []shareDomainEntry, adType string) *shareDomainEntry {
	candidates := make([]*shareDomainEntry, 0, len(entries))
	for i := range entries {
		if entries[i].Type == adType && entries[i].Host != "" {
			candidates = append(candidates, &entries[i])
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	return candidates[rand.Intn(len(candidates))]
}

// resolvePortFromEntry 取 CDN 条目自己的端口：多条 ports 时随机一条，否则用主端口。
func resolvePortFromEntry(d *shareDomainEntry, portMode string, listenPort int) int {
	if d == nil {
		return 443
	}
	if portMode == "inbound" {
		return listenPort
	}
	if len(d.Ports) > 0 {
		return d.Ports[rand.Intn(len(d.Ports))]
	}
	if d.Port > 0 {
		return d.Port
	}
	return 443
}

func fallbackHost(listenHost string) string {
	if listenHost == "" || listenHost == "0.0.0.0" || listenHost == "::" {
		return "127.0.0.1"
	}
	return listenHost
}

func getMap(m map[string]interface{}, key string) map[string]interface{} {
	if m == nil {
		return nil
	}
	v, ok := m[key].(map[string]interface{})
	if !ok {
		return nil
	}
	return v
}

func getString(m map[string]interface{}, key, def string) string {
	if m == nil {
		return def
	}
	v, ok := m[key].(string)
	if !ok || v == "" {
		return def
	}
	return v
}

func getInt(m map[string]interface{}, key string, def int) int {
	if m == nil {
		return def
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return def
}

func getBool(m map[string]interface{}, key string) bool {
	if m == nil {
		return false
	}
	v, _ := m[key].(bool)
	return v
}

func getStringSlice(m map[string]interface{}, key string) []string {
	if m == nil {
		return nil
	}
	// 同时支持 []string（面板内部构造的视图）与 []interface{}（JSON 反序列化的 xray 配置），
	// 只认后者会让前者静默丢空（REALITY 链接缺 sni/sid、alpn 丢失等）。
	switch v := m[key].(type) {
	case []string:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if item != "" {
				out = append(out, item)
			}
		}
		return out
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// findClientByEmail finds a specific client entry in the inbound config by matching the email pattern.
// The email pattern is: {client_email}_{tag_prefix}
//
// 兜底：入站 tag 被改过（例如 inbound-vmess-28307 → inbound-vmess-36832）时，该入站里
// 存量账号的 email 后缀仍是旧 tag，精确匹配会失败 → 该节点在订阅里直接消失（真机踩到：
// 节点健在、套餐节点组里也有它，订阅就是不输出）。同一入站内某客户的 email 一定等于
// clientEmail 或 clientEmail_<后缀>，因此精确匹配失败时按这个前缀兜底；仍找不到才跳过
// （绝不使用别的客户的凭据）。
func findClientByEmail(settings map[string]interface{}, clientEmail, tag string) map[string]interface{} {
	if settings == nil || clientEmail == "" {
		return nil
	}
	// Generate the expected inbound email (same logic as service/client/inbound_manager.go)
	inboundEmail := generateInboundEmail(clientEmail, tag)
	prefix := clientEmail + "_"

	var fallback map[string]interface{}
	for _, key := range []string{"clients", "users"} {
		arr, ok := settings[key].([]interface{})
		if !ok {
			continue
		}
		for _, u := range arr {
			user, ok := u.(map[string]interface{})
			if !ok {
				continue
			}
			email, _ := user["email"].(string)
			if email == inboundEmail {
				return user
			}
			if fallback == nil && (email == clientEmail || strings.HasPrefix(email, prefix)) {
				fallback = user
			}
		}
	}
	return fallback
}

// virtualEntryIsDuplicate 判断 external_node_servers 虚拟入口是否是同一外部节点的
// 重复登记：名字与原外部节点完全相同（虚拟入口的本意是给同一节点换名字/换入口），
// 且该节点已经通过节点组成员渲染过。这种重复只会生成两个参数完全相同的节点，
// 名字被去重逻辑改成 "xxx 2"，对用户没有意义。
func virtualEntryIsDuplicate(entryName string, extNode *entity.ExternalNode, items []renderedSubscriptionNode) bool {
	if extNode == nil || entryName != extNode.Name {
		return false
	}
	for _, item := range items {
		if item.ExternalNodeID == extNode.ID {
			return true
		}
	}
	return false
}

// generateInboundEmail creates a unique email per inbound (mirrors service/client/inbound_manager.go).
func generateInboundEmail(baseEmail, tag string) string {
	parts := strings.Split(tag, "-")
	if len(parts) >= 3 {
		return fmt.Sprintf("%s_%s%s", baseEmail, parts[1], parts[len(parts)-1])
	}
	return fmt.Sprintf("%s_%s", baseEmail, tag)
}

func convertLinksToMihomoProxyMaps(links []string) []map[string]interface{} {
	if len(links) == 0 {
		return nil
	}
	proxyMaps, err := mihomoconv.ConvertsV2Ray([]byte(strings.Join(links, "\n")))
	if err != nil || len(proxyMaps) == 0 {
		return nil
	}
	result := make([]map[string]interface{}, 0, len(proxyMaps))
	for idx, pm := range proxyMaps {
		if len(pm) == 0 {
			continue
		}
		if idx < len(links) {
			normalizeSubscriptionMihomoProxyMap(links[idx], pm)
		}
		result = append(result, pm)
	}
	return result
}

func buildRenderedMihomoProxyMaps(items []renderedSubscriptionNode) []map[string]interface{} {
	if len(items) == 0 {
		return nil
	}
	result := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		switch {
		case item.ProxyMap != nil:
			pm := cloneProxyMap(item.ProxyMap)
			if len(pm) == 0 {
				continue
			}
			normalizeSubscriptionMihomoProxyMap(item.Link, pm)
			result = append(result, pm)
		case item.Link != "":
			converted := convertLinksToMihomoProxyMaps([]string{item.Link})
			if len(converted) == 0 {
				continue
			}
			result = append(result, converted[0])
		}
	}
	return dedupeMihomoProxyNames(result)
}

// dedupeMihomoProxyNames 保证代理名（mihomo 的 `name`，即"标签"）唯一。
//
// mihomo 对重名是**整份拒绝**（实测 1.10：`proxy trojan-worker is the duplicate name` →
// `configuration file xxx test failed`），不是跳过该条 —— 于是用户导入订阅后"很多节点不显示"
// 甚至一个都没有。重名来源很常见：内部入站重名、外部节点与订阅节点重名、
// 同一节点既直连又走镜像/多来源。
//
// 命名口径与 sing-box / xray 的出站 tag 完全一致（formatter.uniqueNodeTag）：
// 重名时追加 " 2"、" 3"…，这样三种格式里同一个节点名字相同，用户对照时不会困惑。
func dedupeMihomoProxyNames(proxyMaps []map[string]interface{}) []map[string]interface{} {
	used := make(map[string]int, len(proxyMaps))
	for _, pm := range proxyMaps {
		if pm == nil {
			continue
		}
		name, _ := pm["name"].(string)
		pm["name"] = uniqueMihomoName(name, used)
	}
	return proxyMaps
}

// uniqueMihomoName 与 formatter.uniqueNodeTag 同语义（那边未导出，故在此重复一份）。
// 注意：生成出来的新名字也要登记，否则"已有节点本身就叫 X 2"时会与新生成的名字再撞一次。
func uniqueMihomoName(name string, used map[string]int) string {
	// 与 sing-box / xray 的 tag 用同一套清洗（中文保留，控制字符/超长处理掉）
	name = formatter.SanitizeNodeName(name)
	if used[name] == 0 {
		used[name] = 1
		return name
	}
	for n := used[name] + 1; ; n++ {
		candidate := fmt.Sprintf("%s %d", name, n)
		if used[candidate] == 0 {
			used[name] = n
			used[candidate] = 1
			return candidate
		}
	}
}

func parseSubscriptionLinksToFormatterNodes(links []string) []formatter.Node {
	if len(links) == 0 {
		return nil
	}
	nodes := make([]formatter.Node, 0, len(links))
	for _, link := range links {
		node := formatter.ParseURIToNode(link)
		if node == nil {
			continue
		}
		nodes = append(nodes, *node)
	}
	return nodes
}

func normalizeSubscriptionMihomoProxyMap(link string, proxy map[string]interface{}) {
	if len(proxy) == 0 {
		return
	}
	trimEmptyALPN(proxy)

	// mihomo 的 network 取值里**没有** "tcp"/"raw"（裸 TCP 就该省略这个字段）：
	// 外部节点带过来的 ProxyMap 可能写着 `network: raw`/`network: tcp`，
	// 这里直接删掉，避免 YAML 里出现客户端不认识的值。
	if v, ok := proxy["network"].(string); ok {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "tcp", "raw":
			delete(proxy, "network")
		}
	}

	// mihomo **没有** `network: httpupgrade`：它的 vless/vmess 运行时 switch 只认 "ws"，
	// HTTP Upgrade 是 ws 上的开关（ws-opts.v2ray-http-upgrade，见 mihomo docs/config.yaml 与
	// adapter/outbound/vless.go 的 V2rayHttpUpgrade）。写 network: httpupgrade 会被当未知值
	// → 客户端静默回退成裸 TCP → 连不上（e2e 矩阵实测：mihomo 报 connect error，xray/sing-box 正常）。
	// 这里统一改写（链接转换 / 外部节点 ProxyMap 两条路都会经过），并保证 ws-opts 存在。
	if v, ok := proxy["network"].(string); ok && strings.EqualFold(strings.TrimSpace(v), "httpupgrade") {
		proxy["network"] = "ws"
		wsOpts, _ := proxy["ws-opts"].(map[string]interface{})
		if wsOpts == nil {
			wsOpts = map[string]interface{}{}
			proxy["ws-opts"] = wsOpts
		}
		wsOpts["v2ray-http-upgrade"] = true
	}

	proxyType, _ := proxy["type"].(string)
	switch proxyType {
	case "vmess":
		normalizeVMessSubscriptionProxyMap(link, proxy)
	}
}

func cloneProxyMap(src map[string]interface{}) map[string]interface{} {
	if len(src) == 0 {
		return nil
	}
	raw, err := json.Marshal(src)
	if err != nil {
		return nil
	}
	var dst map[string]interface{}
	if err := json.Unmarshal(raw, &dst); err != nil {
		return nil
	}
	return dst
}

// deepCopyMap creates a deep copy of a map[string]interface{} via JSON round-trip.
// Used for cloning inbound config before modifying _accessDomain for mirror nodes.
func deepCopyMap(src map[string]interface{}) map[string]interface{} {
	return cloneProxyMap(src)
}

// replaceAccessDomainForMirror replaces the host/IP in _accessDomain with the
// mirror node's own address. The mirror node uses the same protocol/port/
// credentials as the primary, but users connect to the mirror's IP/domain.
func replaceAccessDomainForMirror(config map[string]interface{}, mirror entity.NodeServer) {
	ad, ok := config["_accessDomain"].(map[string]interface{})
	if !ok {
		ad = map[string]interface{}{}
		config["_accessDomain"] = ad
	}

	// Determine the mirror's address（与 shareAddress 同一口径：公网 IP → 主机名 → 内网 IP）
	mirrorHost := preferNodeAddress(mirror)
	if mirrorHost == "" {
		return
	}

	adType, _ := ad["type"].(string)
	switch adType {
	case "direct":
		ad["directDomain"] = mirrorHost
	case "cf_domain":
		// For CDN-type, use the mirror's IP (may point to different CDN edge)
		ad["cfIP"] = mirrorHost
	case "cf_ip":
		ad["cfIP"] = mirrorHost
	case "custom":
		ad["customDomain"] = mirrorHost
	}
}

func normalizeVMessSubscriptionProxyMap(link string, proxy map[string]interface{}) {
	// Mihomo's converter adds xudp for vmess, but this field is not part of the
	// original Clash-style proxy object we want to preserve for subscription output.
	delete(proxy, "xudp")

	if !strings.HasPrefix(link, "vmess://") {
		return
	}
	payload := strings.TrimPrefix(link, "vmess://")
	raw, err := decodeVmessPayload(payload)
	if err != nil {
		return
	}

	var values map[string]interface{}
	if err := json.Unmarshal(raw, &values); err != nil {
		return
	}

	network, _ := values["net"].(string)
	network = strings.ToLower(network)
	if network != "ws" && network != "httpupgrade" {
		return
	}

	path, _ := values["path"].(string)
	if path == "" {
		return
	}

	wsOpts, _ := proxy["ws-opts"].(map[string]interface{})
	if wsOpts == nil {
		wsOpts = make(map[string]interface{})
		proxy["ws-opts"] = wsOpts
	}
	wsOpts["path"] = path
}

func trimEmptyALPN(proxy map[string]interface{}) {
	alpn, ok := proxy["alpn"]
	if !ok {
		return
	}

	switch values := alpn.(type) {
	case []string:
		for _, value := range values {
			if strings.TrimSpace(value) != "" {
				return
			}
		}
		delete(proxy, "alpn")
	case []interface{}:
		for _, value := range values {
			if s, ok := value.(string); !ok || strings.TrimSpace(s) != "" {
				return
			}
		}
		delete(proxy, "alpn")
	}
}

// mihomoProxyMapToNode converts a mihomo proxy map to formatter.Node.
// Returns nil for unsupported transports (kcp, mkcp, quic, etc.).
func mihomoProxyMapToNode(p map[string]interface{}) *formatter.Node {
	name, _ := p["name"].(string)
	proto, _ := p["type"].(string)
	proto = normalizeMihomoProtocol(proto)
	server, _ := p["server"].(string)

	// Filter unsupported transports for mihomo
	transport := "tcp"
	if v, ok := p["network"].(string); ok && v != "" {
		transport = v
	}
	unsupportedTransports := map[string]bool{"kcp": true, "mkcp": true, "quic": true}
	if unsupportedTransports[transport] {
		return nil
	}
	port := 0
	if v, ok := p["port"].(string); ok {
		fmt.Sscanf(v, "%d", &port)
	} else if v, ok := p["port"].(float64); ok {
		port = int(v)
	} else if v, ok := p["port"].(int); ok {
		// 内部改写（如外部节点访问域名）可能写入 int，不能漏判
		port = v
	}
	uuid, _ := p["uuid"].(string)
	password, _ := p["password"].(string)
	// snell 的凭据字段是 psk（不是 password），不取就永远认不上
	if password == "" {
		password, _ = p["psk"].(string)
	}
	flow, _ := p["flow"].(string)
	encryption, _ := p["encryption"].(string)

	tls := false
	if v, ok := p["tls"].(bool); ok {
		tls = v
	}
	// mihomo 的这几个类型选项里**没有 tls 字段**（协议本身就恒为 TLS），
	// 不补 tls=true 的话 sni/证书校验等参数在后续渲染里会全部丢掉。
	switch proto {
	case "trojan", "hysteria", "hysteria2", "tuic", "anytls":
		tls = true
	}
	sni := ""
	if v, ok := p["servername"].(string); ok && v != "" {
		sni = v
	} else if v, ok := p["sni"].(string); ok && v != "" {
		sni = v
	}

	// Build Extra from all mihomo proxy fields
	extra := make(map[string]interface{})
	copyKeys := []string{
		"alterId", "cipher", "alpn", "fingerprint", "client-fingerprint",
		"skip-cert-verify", "tfo", "mptcp", "routing-mark", "udp", "xudp",
		"reality-opts", "ech-opts", "support-x25519mlkem768",
		"ws-opts", "ws-headers", "grpc-opts", "xhttp-opts", "h2-opts", "http-opts",
		"obfs", "obfs-password", "up", "down", "ports", "hop-interval",
		"bbr-profile", "max-idle-timeout", "keep-alive-period",
		"disable-path-mtu-discovery", "max-incoming-streams",
		"initial-stream-receive-window", "max-stream-receive-window",
		"initial-connection-receive-window", "max-connection-receive-window",
		"realm-opts",
		"packet-addr", "packet-encoding",
		"plugin", "plugin-opts", "udp-over-tcp", "udp-over-tcp-version",
		// TUIC specific
		"token", "congestion-controller", "disable-sni", "udp-relay-mode",
		// Hysteria v1 specific
		"auth_str", "protocol", "auth-str",
		// Socks5/HTTP specific
		"username",
		// SS specific
		"obfs-min-packet-size", "obfs-max-packet-size",
		// Snell specific（psk 是凭据、version 出站必填）
		"psk", "version", "reuse",
		// AnyTLS specific
		"idle-session-check-interval", "idle-session-timeout", "min-idle-session",
		"disable-reuse", "client-metadata",
		// SSH specific
		"private-key", "private-key-passphrase", "host-key", "host-key-algorithms",
		// Hysteria2 / TUIC 扩展
		"cwnd", "udp-mtu", "handshake-timeout", "reduce-rtt", "heartbeat-interval",
		"max-open-streams", "udp-over-stream", "udp-over-stream-version",
		"max-udp-relay-packet-size", "max-datagram-frame-size",
		"recv-window", "recv-window-conn", "fast-open",
		// 安全包装（mihomo / sing-box 都认）
		"shadow-tls-opts", "restls-opts", "jls-opts", "tlsmirror-opts",
	}
	for _, k := range copyKeys {
		if v, ok := p[k]; ok {
			extra[k] = v
		}
	}
	// mihomo 的 httpupgrade = ws + `v2ray-http-upgrade: true`，归一成内部传输名，
	// 否则 xray/sing-box 产物会按普通 ws 生成（握手方式不同，连不上）。
	if wsOpts, ok := extra["ws-opts"].(map[string]interface{}); ok {
		if up, _ := wsOpts["v2ray-http-upgrade"].(bool); up {
			transport = "httpupgrade"
			hu := map[string]interface{}{}
			if path, ok := wsOpts["path"].(string); ok && path != "" {
				hu["path"] = path
			}
			if headers, ok := wsOpts["headers"].(map[string]interface{}); ok {
				if host, ok := headers["Host"].(string); ok && host != "" {
					hu["host"] = host
				}
			}
			if host, ok := wsOpts["host"].(string); ok && host != "" {
				if _, has := hu["host"]; !has {
					hu["host"] = host
				}
			}
			extra["httpupgrade-opts"] = hu
		}
	}
	if len(extra) == 0 {
		extra = nil
	}

	return &formatter.Node{
		Name:       name,
		Protocol:   proto,
		Host:       server,
		Port:       port,
		Transport:  transport,
		TLS:        tls,
		ServerName: sni,
		UUID:       uuid,
		Password:   password,
		Flow:       flow,
		Encryption: encryption,
		Extra:      extra,
	}
}

// normalizeMihomoProtocol 把 mihomo 的代理类型名归一成面板 / 其它核心通用的名字。
// mihomo 与 sing-box 的类型名并不一致（ss / shadowsocks、socks5 / socks、hy2 / hysteria2），
// 原样透传会让外部订阅里的节点在 sing-box 订阅里被当成未知协议整条丢掉。
func normalizeMihomoProtocol(t string) string {
	switch strings.ToLower(t) {
	case "ss":
		return "shadowsocks"
	case "ssr":
		return "shadowsocksr"
	case "socks5", "socks5h":
		return "socks"
	case "https":
		return "http"
	case "hy2":
		return "hysteria2"
	case "any-tls":
		return "anytls"
	}
	return t
}

// tlsFingerprint 取 TLS 客户端指纹：兼容 `settings[0].fingerprint`（面板编辑器 /
// xray 25+ 的写法）与顶层 `fingerprint`（老配置 / 内部视图）。
func tlsFingerprint(tls map[string]interface{}) string {
	if tls == nil {
		return ""
	}
	if settings, ok := tls["settings"].([]interface{}); ok {
		for _, item := range settings {
			if s, ok := item.(map[string]interface{}); ok {
				if fp, ok := s["fingerprint"].(string); ok && fp != "" {
					return fp
				}
			}
		}
	}
	if fp, ok := tls["fingerprint"].(string); ok && fp != "" {
		return fp
	}
	return ""
}

func getTLSServerName(ss map[string]interface{}) string {
	if ss == nil {
		return ""
	}
	// Try tlsSettings.serverName
	if tls := getMap(ss, "tlsSettings"); tls != nil {
		if sni, ok := tls["serverName"].(string); ok && sni != "" {
			return sni
		}
	}
	// Try realitySettings.serverNames（跳过空串："" 是"允许无 SNI"的服务端标记，
	// 不是可用的 SNI；以前直接返回 serverNames[0] 会在首项为空时把 SNI 整个丢掉）
	if reality := getMap(ss, "realitySettings"); reality != nil {
		for _, raw := range getStringSlice(reality, "serverNames") {
			if s := strings.TrimSpace(raw); s != "" {
				return s
			}
		}
	}
	return ""
}

// buildExtra extracts all mihomo-relevant fields from xray config into Extra map.
// Only non-empty values are stored. Keys use mihomo YAML field names.
// normalizeNodeTransport **只做命名归一，绝不降级**：
//   - 空 → tcp（老数据没写 network）；
//   - mkcp → kcp（面板内部/编辑器用 "mkcp"，所有客户端格式里的名字都是 "kcp"）；
//   - 其余原样保留 —— 特别是 **raw 保持 raw**（xray 25+ 的正式名；用户明确要求
//     xray 的 JSON 里不要换成 tcp）。各格式自己决定怎么呈现：
//     xray 写 raw + rawSettings；mihomo / sing-box 的 network/transport 里没有
//     raw/tcp 这个取值，裸 TCP 就不写这个字段（由各 formatter 负责省略）。
//
// **绝不能**在这里把"表达不了的传输"（kcp / quic / splithttp …）改成 tcp：
// 那会漏出一个"传输参数全丢、但看起来能用"的节点（客户端按裸 TCP 连 → 连不上）。
// 该由各格式自己的支持性判断整条剔除：
// singboxNodeDropReason / mihomoNodeDropReason / filterRenderedNodesForFormat。
func normalizeNodeTransport(network string) string {
	switch strings.ToLower(strings.TrimSpace(network)) {
	case "":
		return "tcp"
	case "mkcp":
		return "kcp"
	default:
		return strings.ToLower(strings.TrimSpace(network))
	}
}

func buildExtra(config, ss map[string]interface{}, protocol string) map[string]interface{} {
	extra := make(map[string]interface{})

	// AlterID (vmess)
	if settings := getMap(config, "settings"); settings != nil {
		for _, key := range []string{"clients", "users"} {
			if arr, ok := settings[key].([]interface{}); ok && len(arr) > 0 {
				if c, ok := arr[0].(map[string]interface{}); ok {
					if aid, ok := c["alterId"].(float64); ok && aid > 0 {
						extra["alterId"] = int(aid)
					}
					// VMess cipher
					if cipher, ok := c["security"].(string); ok && cipher != "" {
						extra["cipher"] = cipher
					}
				}
			}
		}
	}

	// TLS settings
	security := getString(ss, "security", "none")
	if security == "tls" {
		tls := getMap(ss, "tlsSettings")
		if tls != nil {
			if alpn := getStringSlice(tls, "alpn"); len(alpn) > 0 {
				extra["alpn"] = alpn
			}
			// 指纹有两种存法：面板编辑器/xray 25+ 写 `tlsSettings.settings[0].fingerprint`，
			// 老配置/内部视图写顶层 `fingerprint`。以前只认顶层 → 生产入站（settings[] 形态）
			// 的 uTLS 指纹在 sing-box / xray 产物里全部丢失。
			if fp := tlsFingerprint(tls); fp != "" {
				extra["client-fingerprint"] = fp
			}
			extra["skip-cert-verify"] = getBool(tls, "allowInsecure")
			// ECH：归一层（singboxToXrayStreamSettings）把入站公开的 ECHConfigList
			// 放进 tlsSettings.echConfigList（base64）。mihomo 直接透传 ech-opts；
			// sing-box / xray 格式在各自 Formatter 里消费。
			echList := getString(tls, "echConfigList", "")
			if echList == "" {
				// 旧数据曾把 ECHConfigList 写进 tlsSettings.settings[0]
				if settings, ok := tls["settings"].([]interface{}); ok && len(settings) > 0 {
					if s0, ok := settings[0].(map[string]interface{}); ok {
						echList = getString(s0, "echConfigList", "")
					}
				}
			}
			if echList == "" {
				// xray 入站只填了 echServerKeys 时，从 ECH KEYS 里提取公开配置
				// （`xray tls ech` 输出的是裸 base64，sing-box generate 输出 PEM，两种都认）
				echList = echConfigListBase64(getString(tls, "echServerKeys", ""))
			}
			if echList != "" {
				extra["ech-opts"] = map[string]interface{}{"enable": true, "config": echList}
			}
		}
	} else if security == "reality" {
		// 统一取参（兼容 publicKey/shortId 扁平写法与 xray 25+ 的 settings[0].password 写法）。
		// 以前只认扁平字段，面板编辑器存的是 settings[] 形态 → REALITY 参数**全丢**，
		// sing-box 片段退化成 tls.enabled=true、xray 片段退化成 security=tls（普通 TLS 握手），
		// 客户端永远连不上（用户报的 "json 完全生成错误"）。
		if reality := getMap(ss, "realitySettings"); reality != nil {
			rp := sharelink.RealityClientParams(ss)
			ro := make(map[string]interface{})
			if rp.PublicKey != "" {
				ro["public-key"] = rp.PublicKey
			}
			if rp.ShortID != "" {
				ro["short-id"] = rp.ShortID
			}
			if rp.SpiderX != "" {
				ro["spider-x"] = rp.SpiderX
			}
			// 抗量子校验：mihomo / sing-box 都没有这个字段（xray 有），
			// 由 XrayFormatter 单独取用，不影响其它格式。
			if rp.MLDSA65Verify != "" {
				ro["mldsa65-verify"] = rp.MLDSA65Verify
			}
			// mihomo 默认会把 ClientHello 里的 X25519MLKEM768 key share 删掉
			// （component/tls/reality.go 注释：旧 reality 服务端不兼容），而 xray 26 的 REALITY
			// 服务端恰恰按"带 MLKEM 的指纹"校验 → 删掉就认证失败。mihomoconv 由链接转换时会补这个
			// 字段，但**订阅 YAML 是直接由 Node.Extra 渲染的**，不补就只在这一条路径上失效。
			ro["support-x25519mlkem768"] = true
			if len(ro) > 0 {
				extra["reality-opts"] = ro
				// 供 sing-box 格式剔除判定：xray ≥26.9.8 的 REALITY 服务端要求 ClientHello 带
				// X25519MLKEM768 key share，而 sing-box（含官方构建）的 uTLS chrome 指纹不发它、
				// 也无法配置绕过（上游 issue SagerNet/sing-box#4520）→ 发给 sing-box 用户就是死节点。
				// 这里按**配置形状**区分服务端核心：sing-box 入站是 `type` 形状，xray 是 `protocol` 形状。
				if _, isSingboxInbound := config["type"].(string); !isSingboxInbound {
					extra["_xray-reality"] = true
				}
			}
			if rp.Fingerprint != "" {
				extra["client-fingerprint"] = rp.Fingerprint
			}
		}
	}

	// MASQUE：HTTP 请求参数在 streamSettings.masqueSettings，`path` 必须与服务端**完全一致**
	// （RFC 6570 模板，客户端写错或漏写都会被边缘/服务端当普通请求，隧道建不起来）。
	// 只由 XrayFormatter 消费；mihomo / sing-box 都没有对应的出站字段。
	if strings.EqualFold(domain.StreamTransport(ss), "masque") {
		if mq := getMap(ss, "masqueSettings"); mq != nil {
			if path := getString(mq, "path", ""); path != "" {
				extra["masque-path"] = path
			}
		}
	}

	// Transport sub-options (only mihomo-supported transports)
	network := domain.StreamTransport(ss)
	if network == "" {
		network = "raw"
	}
	supportedTransports := map[string]bool{"tcp": true, "raw": true, "ws": true, "grpc": true, "xhttp": true, "h2": true, "http": true, "httpupgrade": true}
	if !supportedTransports[network] {
		// Unsupported transport (kcp, mkcp, quic, etc.) - skip transport sub-options
		network = ""
	}
	// TCP with HTTP header disguise → treat as http transport for mihomo
	if network == "tcp" || network == "raw" {
		rawSettings := getMap(ss, "rawSettings")
		if rawSettings == nil {
			rawSettings = getMap(ss, "tcpSettings")
		}
		if header := getMap(rawSettings, "header"); header != nil && getString(header, "type", "") == "http" {
			network = "http"
			if opts := extractHTTPDisguiseOpts(header); len(opts) > 0 {
				extra["http-opts"] = opts
			}
		}
		network = "tcp"
	}

	// mKCP：xray 表达得了（mihomo 表达不了，会在片段层被整条剔除）。
	// XrayFormatter 从 kcp-settings 读 mtu/tti/... 并原样带上 finalmask（Xray 25+ 的
	// mkcp-legacy header/seed 就在 finalmask.udp 里）——缺了这段，xray 片段就会变成
	// 一个参数全丢的 network: tcp 节点。
	if rawNetwork := domain.StreamTransport(ss); rawNetwork == "kcp" || rawNetwork == "mkcp" {
		if kcp := getMap(ss, "kcpSettings"); kcp != nil {
			ks := map[string]interface{}{}
			for _, key := range []string{"mtu", "tti", "uplinkCapacity", "downlinkCapacity", "congestion", "readBufferSize", "writeBufferSize"} {
				if v, ok := kcp[key]; ok {
					ks[key] = v
				}
			}
			if len(ks) > 0 {
				extra["kcp-settings"] = ks
			}
		}
		if fm := getMap(ss, "finalmask"); fm != nil {
			extra["finalmask"] = fm
		}
	}

	switch network {
	case "ws":
		ws := getMap(ss, "wsSettings")
		if ws != nil {
			opts := make(map[string]interface{})
			if path, ok := ws["path"].(string); ok && path != "" {
				opts["path"] = path
				// Detect early data in path (?ed=2560), set max-early-data to 4096
				if idx := strings.Index(path, "?ed="); idx >= 0 {
					edStr := path[idx+4:]
					if ampIdx := strings.Index(edStr, "&"); ampIdx >= 0 {
						edStr = edStr[:ampIdx]
					}
					if _, err := strconv.Atoi(edStr); err == nil {
						opts["max-early-data"] = 4096
						opts["early-data-header-name"] = "Sec-WebSocket-Protocol"
					}
				}
			}
			if headers := getMap(ws, "headers"); headers != nil {
				opts["headers"] = headers
			}
			if ed, ok := ws["maxEarlyData"].(float64); ok && ed > 0 {
				if _, exists := opts["max-early-data"]; !exists {
					opts["max-early-data"] = int(ed)
				}
			}
			if edhp, ok := ws["earlyDataHeaderName"].(string); ok && edhp != "" {
				opts["early-data-header-name"] = edhp
			}
			if len(opts) > 0 {
				extra["ws-opts"] = opts
			}
		}
		// VLESS ws-headers (top-level in streamSettings)
		if wsHeaders := getMap(ss, "wsHeaders"); wsHeaders != nil {
			extra["ws-headers"] = wsHeaders
		}
	case "grpc":
		grpc := getMap(ss, "grpcSettings")
		if grpc != nil {
			opts := make(map[string]interface{})
			if sn, ok := grpc["serviceName"].(string); ok && sn != "" {
				opts["grpc-service-name"] = sn
			}
			// authority / multiMode 是 xray gRPC 服务端 grpcSettings 的**顶层**字段。
			// 以前只带 serviceName：multiMode 服务端拿到的是普通 gRPC（服务名被当完整路径，
			// 直接连不上）；authority 丢了则 Host 头不对，会被反代按默认站点拒掉。
			if auth, ok := grpc["authority"].(string); ok && auth != "" {
				opts["grpc-authority"] = auth
			}
			if multi, ok := grpc["multiMode"].(bool); ok && multi {
				opts["grpc-multi-mode"] = true
			} else if multi, ok := getMap(grpc, "settings")["multiMode"].(bool); ok && multi {
				// sing-box 形状：transport 的 multiMode 在 settings 里
				opts["grpc-multi-mode"] = true
			}
			// mihomo 不支持 multiMode（没有对应字段），由 mihomoNodeDropReason 整条剔除，
			// 避免发一个服务名对不上的死节点。
			if len(opts) > 0 {
				extra["grpc-opts"] = opts
			}
		}
	case "xhttp":
		xhttp := getMap(ss, "xhttpSettings")
		if xhttp != nil {
			opts := make(map[string]interface{})
			if mode, ok := xhttp["mode"].(string); ok && mode != "" {
				opts["mode"] = mode
			}
			if path, ok := xhttp["path"].(string); ok && path != "" {
				opts["path"] = path
			}
			if host, ok := xhttp["host"].(string); ok && host != "" {
				opts["host"] = host
			}
			if headers := getMap(xhttp, "headers"); headers != nil {
				opts["headers"] = headers
			}
			// xmux / downloadSettings 存在 xhttp.extra 里
			xhttpExtra := getMap(xhttp, "extra")
			if xhttpExtra == nil {
				xhttpExtra = xhttp
			}
			if xmux := getMap(xhttpExtra, "xmux"); len(xmux) > 0 {
				opts["reuse-settings"] = mihomoReuseFromXmux(xmux)
			}
			if dl := getMap(xhttpExtra, "downloadSettings"); len(dl) > 0 {
				if ds := mihomoDownloadFromXray(dl); len(ds) > 1 {
					opts["download-settings"] = ds
				}
			}
			if len(opts) > 0 {
				extra["xhttp-opts"] = opts
			}
		}
	case "httpupgrade":
		hu := getMap(ss, "httpupgradeSettings")
		if hu != nil {
			opts := make(map[string]interface{})
			if path, ok := hu["path"].(string); ok && path != "" {
				opts["path"] = path
				// Detect early data in path (?ed=2560)
				if idx := strings.Index(path, "?ed="); idx >= 0 {
					edStr := path[idx+4:]
					if ampIdx := strings.Index(edStr, "&"); ampIdx >= 0 {
						edStr = edStr[:ampIdx]
					}
					if _, err := strconv.Atoi(edStr); err == nil {
						opts["v2ray-http-upgrade-fast-open"] = true
					}
				}
			}
			if host, ok := hu["host"].(string); ok && host != "" {
				opts["host"] = host
			}
			if len(opts) > 0 {
				extra["httpupgrade-opts"] = opts
			}
		}
	case "h2", "http":
		h2 := getMap(ss, "h2Settings")
		if h2 == nil {
			h2 = getMap(ss, "httpSettings")
		}
		if h2 != nil {
			opts := make(map[string]interface{})
			if path, ok := h2["path"].(string); ok && path != "" {
				opts["path"] = path
			}
			if host, ok := h2["host"].([]interface{}); ok && len(host) > 0 {
				var hosts []string
				for _, h := range host {
					if s, ok := h.(string); ok {
						hosts = append(hosts, s)
					}
				}
				if len(hosts) > 0 {
					opts["host"] = hosts
				}
			}
			if len(opts) > 0 {
				if network == "h2" {
					extra["h2-opts"] = opts
				} else {
					extra["http-opts"] = opts
				}
			}
		}
	}

	// Hysteria2：三种订阅格式（Mihomo / xray / sing-box）都从 Extra 取参数，
	// 而 hy2 的参数在两种核心里放的位置完全不同：
	//   sing-box 放在**顶层**（obfs{type,password} / up_mbps / down_mbps / bbr_profile）；
	//   xray 放在 streamSettings.hysteriaSettings + finalmask（obfs / up / down / quicParams）。
	// 这里统一归一到 mihomo 风格的扁平键（obfs / obfs-password / up / down / ports /
	// hop-interval / bbr-profile / QUIC 窗口…）。缺了这段，服务端开了混淆、指定了 BBR
	// 或开了动态端口时，订阅里拿到的就是"能连但参数不全"的裸节点（分享链接却正常）。
	if protocol == "hysteria" || protocol == "hysteria2" {
		hy := getMap(ss, "hysteriaSettings")
		fm := finalMaskWithPortHop(config) // 已把 _portHop 合成到 quicParams.udpHop
		var qp map[string]interface{}
		if fm != nil {
			extra["finalmask"] = fm
			qp = getMap(fm, "quicParams")
		}

		obfsType := getString(hy, "obfs", "")
		obfsPassword := getString(hy, "obfs_password", "")
		if obfsPassword == "" {
			obfsPassword = getString(hy, "obfsPassword", "")
		}
		// sing-box 入站的 gecko 包长（已在 hysteriaViewSettings 归一到 hysteriaSettings）
		hyMin := getInt(hy, "obfs_min_packet_size", 0)
		hyMax := getInt(hy, "obfs_max_packet_size", 0)
		if hyMin > 0 || hyMax > 0 {
			if hyMin <= 0 {
				hyMin = 512
			}
			if hyMax <= 0 {
				hyMax = 1200
			}
			if hyMin > hyMax {
				hyMin, hyMax = hyMax, hyMin
			}
			if hyMin < 1 {
				hyMin = 1
			}
			if hyMax > 1200 {
				hyMax = 1200
			}
			if hyMin > hyMax {
				hyMin = hyMax
			}
			if obfsType == "" || strings.EqualFold(obfsType, "salamander") {
				obfsType = "gecko"
			}
			extra["obfs-min-packet-size"] = hyMin
			extra["obfs-max-packet-size"] = hyMax
		}
		if fm != nil {
			if udp, ok := fm["udp"].([]interface{}); ok {
				for _, item := range udp {
					entry, ok := item.(map[string]interface{})
					if !ok || entry["type"] != "salamander" {
						continue
					}
					st := getMap(entry, "settings")
					if st == nil {
						continue
					}
					if obfsType == "" {
						obfsType = "salamander"
					}
					if obfsPassword == "" {
						obfsPassword = getString(st, "password", "")
					}
					// xray 的 gecko = salamander + packetSize；sing-box / mihomo 要的是
					// 显式 gecko 类型和包长，只给 salamander 会和开启了 gecko 的服务端对不上。
					if min, max, ok := packetSizeRange(getString(st, "packetSize", "")); ok {
						obfsType = "gecko"
						extra["obfs-min-packet-size"] = min
						extra["obfs-max-packet-size"] = max
					}
				}
			}
		}
		if obfsType != "" {
			extra["obfs"] = obfsType
		}
		if obfsPassword != "" {
			extra["obfs-password"] = obfsPassword
		}

		// 带宽：xray 写 hysteriaSettings.up/down，sing-box 写 up_mbps/down_mbps，
		// brutal 拥塞时又只写在 finalmask.quicParams.brutalUp/Down。
		if up := hysteriaBandwidth(hy, qp, "up", "up_mbps", "brutalUp"); up != "" {
			extra["up"] = up
		}
		if down := hysteriaBandwidth(hy, qp, "down", "down_mbps", "brutalDown"); down != "" {
			extra["down"] = down
		}

		// 动态端口 / 跳跃间隔（xray: hopPorts/hopInterval；finalmask: quicParams.udpHop）
		ports := getString(hy, "hopPorts", "")
		interval := valueToText(hy["hopInterval"])
		if qp != nil {
			if hop := getMap(qp, "udpHop"); hop != nil {
				if ports == "" {
					ports = getString(hop, "ports", "")
				}
				if interval == "" {
					interval = valueToText(hop["interval"])
				}
			}
		}
		if ports != "" {
			extra["ports"] = ports
		}
		if interval != "" {
			extra["hop-interval"] = interval
		}

		// BBR 拥塞控制：xray 在 finalmask.quicParams.bbrProfile，sing-box 在顶层 bbr_profile
		if bbr := getString(hy, "bbr_profile", ""); bbr != "" {
			extra["bbr-profile"] = bbr
		} else if qp != nil {
			if bbr := getString(qp, "bbrProfile", ""); bbr != "" && bbr != "standard" {
				extra["bbr-profile"] = bbr
			}
		}

		// QUIC 窗口等：有值就下发（mihomo / sing-box 的字段名在这些键上是一致的）
		if qp != nil {
			for _, pair := range [][2]string{
				{"initStreamReceiveWindow", "initial-stream-receive-window"},
				{"maxStreamReceiveWindow", "max-stream-receive-window"},
				{"initConnectionReceiveWindow", "initial-connection-receive-window"},
				{"maxConnectionReceiveWindow", "max-connection-receive-window"},
				{"maxIdleTimeout", "max-idle-timeout"},
				{"keepAlivePeriod", "keep-alive-period"},
				{"maxIncomingStreams", "max-incoming-streams"},
			} {
				if v := getInt(qp, pair[0], 0); v > 0 {
					extra[pair[1]] = v
				}
			}
			if v, ok := qp["disablePathMTUDiscovery"].(bool); ok && v {
				extra["disable-path-mtu-discovery"] = true
			}
		}
	}

	// 部分 sing-box 专属协议把参数放在**顶层**（不走 transport / tls），这里按协议透传：
	// 少了它，订阅里的该节点要么缺必填字段（snell 的 version），要么丢可选参数。
	switch protocol {
	case "snell":
		if v := getInt(config, "version", 0); v > 0 {
			extra["version"] = v
		}
	case "tuic":
		if cc := getString(config, "congestion_control", ""); cc != "" {
			extra["congestion-controller"] = cc
		}
		if m := getString(config, "udp_relay_mode", ""); m != "" {
			extra["udp-relay-mode"] = m
		}
		if z, _ := config["zero_rtt_handshake"].(bool); z {
			extra["zero-rtt-handshake"] = true
		}
	case "anytls":
		if v := getString(config, "idle_session_check_interval", ""); v != "" {
			extra["idle-session-check-interval"] = v
		}
		if v := getString(config, "idle_session_timeout", ""); v != "" {
			extra["idle-session-timeout"] = v
		}
		if v := getInt(config, "min_idle_session", 0); v > 0 {
			extra["min-idle-session"] = v
		}
	}

	// Sockopt
	if sockopt := getMap(ss, "sockopt"); sockopt != nil {
		if tfo, ok := sockopt["tcpFastOpen"].(bool); ok && tfo {
			extra["tfo"] = true
		}
		if mark, ok := sockopt["mark"].(float64); ok && mark > 0 {
			extra["routing-mark"] = int(mark)
		}
	}

	// UDP (always true for subscription nodes)
	extra["udp"] = true

	if len(extra) == 0 {
		return nil
	}
	return extra
}

// hysteriaBandwidth 依次从 hysteriaSettings 的两个键、再从 finalmask.quicParams
// 的 brutal 键里取带宽，统一成 "200 Mbps" 文本；都没有返回空串。
func hysteriaBandwidth(hy, qp map[string]interface{}, directKey, mbpsKey, brutalKey string) string {
	for _, key := range []string{directKey, mbpsKey} {
		if v, ok := hy[key]; ok && v != nil {
			if s := bandwidthText(v); s != "" {
				return s
			}
		}
	}
	// finalmask 里的 brutalUp/brutalDown 只在 brutal 拥塞下才有效：用在 BBR 上会让
	// sing-box 客户端反过来请求 brutal，与服务端设定的 bbr_profile 冲突
	//（mihomoconv 也是这个口径）。
	if qp != nil && isBrutalCongestion(qp) {
		if v, ok := qp[brutalKey]; ok && v != nil {
			return bandwidthText(v)
		}
	}
	return ""
}

// isBrutalCongestion 判断 quicParams.congestion 是否为 brutal / force-brutal。
func isBrutalCongestion(qp map[string]interface{}) bool {
	cc := strings.ToLower(getString(qp, "congestion", ""))
	return cc == "brutal" || cc == "force-brutal"
}

// bandwidthText 把带宽值统一成 mihomo / sing-box 都认的 "200 Mbps" 文本。
func bandwidthText(v interface{}) string {
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return ""
		}
		if _, err := strconv.ParseFloat(s, 64); err == nil {
			return s + " Mbps"
		}
		return s
	case float64:
		if t <= 0 {
			return ""
		}
		return strconv.FormatFloat(t, 'f', -1, 64) + " Mbps"
	case int:
		if t <= 0 {
			return ""
		}
		return strconv.Itoa(t) + " Mbps"
	}
	return ""
}

// valueToText 把标量值转成文本（nil / 空串返回空），用于 hopInterval 这类可能是
// 数字也可能是字符串的字段。
func valueToText(v interface{}) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	}
	return ""
}

func extractHTTPDisguiseOpts(header map[string]interface{}) map[string]interface{} {
	request := getMap(header, "request")
	if request == nil {
		return nil
	}

	opts := make(map[string]interface{})
	if paths := normalizeStringList(request["path"]); len(paths) > 0 {
		opts["path"] = paths
	}
	if headers := getMap(request, "headers"); headers != nil {
		normalizedHeaders := make(map[string]interface{})
		for key, value := range headers {
			if items := normalizeStringList(value); len(items) > 0 {
				normalizedHeaders[key] = items
			}
		}
		if len(normalizedHeaders) > 0 {
			opts["headers"] = normalizedHeaders
		}
	}
	if len(opts) == 0 {
		return nil
	}
	return opts
}

func normalizeStringList(value interface{}) []string {
	switch v := value.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	case []string:
		items := make([]string, 0, len(v))
		for _, item := range v {
			if item != "" {
				items = append(items, item)
			}
		}
		return items
	case []interface{}:
		items := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				items = append(items, s)
			}
		}
		return items
	default:
		return nil
	}
}

func getFinalMask(config map[string]interface{}) map[string]interface{} {
	// Try top-level finalmask
	if fm := getMap(config, "finalmask"); fm != nil {
		return fm
	}
	// Try streamSettings.finalmask
	if ss := getMap(config, "streamSettings"); ss != nil {
		return getMap(ss, "finalmask")
	}
	return nil
}

// subscriptionAccessRisk 给出这次拉取的风险等级。
//
// 判据刻意保守（不做黑名单，只分级）：
//   - 失败访问里 not_found（未知 token，多为扫描/爆破）与 rate_limited 记 high；
//   - 其它失败（暂停/到期/IP 不在白名单/订阅未激活）记 medium；
//   - 成功但 UA 为空记 medium（正常客户端都会带 UA）；
//   - 其余记 low。
func subscriptionAccessRisk(statusCode int, hitResult, ua string) string {
	if statusCode >= 400 {
		switch hitResult {
		case "not_found", "rate_limited":
			return "high"
		default:
			return "medium"
		}
	}
	if strings.TrimSpace(ua) == "" {
		return "medium"
	}
	return "low"
}

// recordAccess 写一条订阅访问日志（保持旧签名，供既有调用/测试使用）。
func (h *PublicHandler) recordAccess(subID int64, statusCode int, hitResult, ip, ua, realIP, cdnIP, cdnProvider string) {
	h.recordAccessMeta(subID, 0, "", statusCode, hitResult, ip, ua, realIP, cdnIP, cdnProvider)
}

// recordAccessMeta 在旧日志字段基础上补短链 ID 与入口类型。
func (h *PublicHandler) recordAccessMeta(subID, shortLinkID int64, accessType string, statusCode int, hitResult, ip, ua, realIP, cdnIP, cdnProvider string) {
	if h.accessLog == nil {
		return
	}
	logEntry := &entity.SubscriptionAccessLog{
		SubscriptionID: subID,
		ShortLinkID:    shortLinkID,
		AccessType:     accessType,
		IP:             ip,
		UserAgent:      ua,
		RealIP:         realIP,
		CDNIP:          cdnIP,
		CDNProvider:    cdnProvider,
		StatusCode:     statusCode,
		HitResult:      hitResult,
		RiskLevel:      subscriptionAccessRisk(statusCode, hitResult, ua),
	}
	if err := h.accessLog.Create(context.Background(), logEntry); err != nil {
		log.Printf("sub: failed to record access: %v", err)
	}
}

// logDeniedAccess 记录一次失败/被拒的订阅拉取（400/403/404/429）。
//
// 以前只有成功下发才写库，token 过期/暂停/被限流的请求在管理端完全看不到 ——
// 「curl 拉了一次但日志里没记录」正是这个原因。
func (h *PublicHandler) logDeniedAccess(c *gin.Context, subID int64, statusCode int, hitResult string) {
	h.logDeniedAccessMeta(c, subID, 0, statusCode, hitResult)
}

func (h *PublicHandler) logDeniedAccessMeta(c *gin.Context, subID, shortLinkID int64, statusCode int, hitResult string) {
	if h.accessLog == nil {
		return
	}
	ip, realIP, cdnIP := accessLogIPFields(c.Request)
	ua := c.Request.UserAgent()
	cdnProvider := detectCDNProvider(c)
	accessType := ""
	if shortLinkID > 0 {
		accessType = "short_link"
	}
	go h.recordAccessMeta(subID, shortLinkID, accessType, statusCode, hitResult, ip, ua, realIP, cdnIP, cdnProvider)
}

// RecordDeniedAccess 供订阅限流中间件调用：429 在 handler 之前就返回了，
// 这里补一条访问日志（能按 token 查到订阅就带上 ID，查不到记 0）。
//
// 注意：会查一次库，必须异步，不能阻塞被限流的响应。
func (h *PublicHandler) RecordDeniedAccess(c *gin.Context, statusCode int, hitResult string) {
	if h.accessLog == nil {
		return
	}
	token := c.Param("token")
	ip, realIP, cdnIP := accessLogIPFields(c.Request)
	ua := c.Request.UserAgent()
	cdnProvider := detectCDNProvider(c)
	go func() {
		var subID, linkID int64
		accessType := ""
		if token != "" {
			if shortlink.IsCode(token) && h.shortSvc != nil {
				if link, err := h.shortSvc.GetByCode(context.Background(), token); err == nil && link != nil {
					subID, linkID, accessType = link.SubscriptionID, link.ID, "short_link"
				}
			} else if h.subRepo != nil {
				if sub, err := h.subRepo.GetByToken(context.Background(), token); err == nil && sub != nil {
					subID = sub.ID
				}
			}
		}
		h.recordAccessMeta(subID, linkID, accessType, statusCode, hitResult, ip, ua, realIP, cdnIP, cdnProvider)
	}()
}

// pushRateLimitAssociation pushes the user's IP to all nodes that have rate limiting enabled.
// This is the P0 trigger source: when a user accesses their subscription URL,
// we know their real IP and can associate it with their subscription's speed limit,
// concurrent connection limit, and device limit.
func (h *PublicHandler) pushRateLimitAssociation(clientIP string, sub *entity.Subscription, tmpl *entity.PlanTemplate) {
	if h.rateLimitPusher == nil || h.nodeServerRepo == nil || clientIP == "" {
		return
	}

	ctx := context.Background()

	// Resolve the client's limits (speed, concurrent connections, device count)
	var maxDownMbps, maxUpMbps, connLimit, deviceLimit int32
	if cl, err := h.clientRepo.GetByID(ctx, sub.ClientID); err == nil {
		// Client-level override takes priority
		if cl.SpeedLimitMbps > 0 {
			maxDownMbps = int32(cl.SpeedLimitMbps)
		}
		if cl.SpeedLimitUpMbps > 0 {
			maxUpMbps = int32(cl.SpeedLimitUpMbps)
		}
		if cl.ConcurrentLimit > 0 {
			connLimit = int32(cl.ConcurrentLimit)
		}
		if cl.DeviceLimit > 0 {
			deviceLimit = int32(cl.DeviceLimit)
		}
		// If client has no override, inherit from plan template
		if maxDownMbps == 0 && tmpl != nil && tmpl.SpeedLimitMbps > 0 {
			maxDownMbps = int32(tmpl.SpeedLimitMbps)
		}
		if maxUpMbps == 0 && tmpl != nil && tmpl.SpeedLimitUpMbps > 0 {
			maxUpMbps = int32(tmpl.SpeedLimitUpMbps)
		}
		if connLimit == 0 && tmpl != nil && tmpl.ConcurrentLimit > 0 {
			connLimit = int32(tmpl.ConcurrentLimit)
		}
		if deviceLimit == 0 && tmpl != nil && tmpl.DeviceLimit > 0 {
			deviceLimit = int32(tmpl.DeviceLimit)
		}
	}

	// Find all servers and push association to those with rate limiting enabled
	servers, err := h.nodeServerRepo.ListEnabled(ctx)
	if err != nil {
		return
	}
	for _, server := range servers {
		if server.ID <= 0 {
			continue
		}
		// Push to this server — the rateLimitSvc will check if rate limiting
		// is enabled for this server before actually sending the command
		if err := h.rateLimitPusher.PushIPAssociation(ctx, server.ID, clientIP, sub.ID, maxDownMbps, maxUpMbps, connLimit, deviceLimit); err != nil {
			log.Printf("sub: rate limit push failed for server %d: %v", server.ID, err)
		}
	}
}

// detectCDNProvider checks CDN-specific headers to identify the CDN provider.
// accessLogIPFields 返回订阅访问日志的三个 IP 字段（口径必须与限流/审计一致）：
//
//	ip     —— 可信代理感知后的客户端真实 IP（netutil.GetRealIP）
//	realIP —— 同 ip（历史列保留：API 仍返回 real_ip，但不能落 raw header）
//	cdnIP  —— 直连对端（CDN 边缘节点），仅当它 != ip 且是公网地址时记录
//
// 旧实现把 X-Real-IP / CF-Connecting-IP 原样落库：X-Real-IP 任意来源都能伪造，
// 且在 Cloudflare 直连回源的部署里它是**边缘节点 IP**，管理端「订阅访问日志」
// 于是全列显示 CDN IP（生产环境踩到过）。展示层已改为优先 ip，
// 这里同步纠正落库口径，避免新数据继续写脏。
func accessLogIPFields(r *http.Request) (ip, realIP, cdnIP string) {
	ip = netutil.GetRealIP(r)
	realIP = ip
	peer := r.RemoteAddr
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	if peer != "" && peer != ip && !netutil.IsPrivateIP(peer) {
		cdnIP = peer
	}
	return
}

func detectCDNProvider(c *gin.Context) string {
	if c.GetHeader("CF-Connecting-IP") != "" {
		return "cloudflare"
	}
	if c.GetHeader("True-Client-IP") != "" {
		return "akamai"
	}
	if c.GetHeader("X-Real-IP") != "" {
		return "reverse_proxy"
	}
	return ""
}

// buildSubscriptionInfoHeader builds a human-readable subscription info block.
func buildSubscriptionInfoHeader(sub *entity.Subscription, templates billingTemplateConfig) string {
	if len(templates.BillingNodeIDs) == 0 {
		return ""
	}
	var lines []string
	for _, label := range buildBillingInfoLabels(sub, templates) {
		lines = append(lines, "# "+label)
	}
	return strings.Join(lines, "\n")
}

func buildBillingInfoLabels(sub *entity.Subscription, templates billingTemplateConfig) []string {
	return []string{
		renderBillingTemplate(templates.UsedTemplate, sub),
		renderBillingTemplate(templates.RemainingTemplate, sub),
		renderBillingTemplate(templates.ResetTemplate, sub),
		renderBillingTemplate(templates.ExpiryTemplate, sub),
	}
}

func renderBillingTemplate(template string, sub *entity.Subscription) string {
	if template == "" {
		return ""
	}
	variables := buildBillingTemplateVariables(sub)
	replacements := make([]string, 0, len(variables)*2)
	for _, key := range billingTemplateVariables {
		replacements = append(replacements, "{"+key+"}", variables[key])
	}
	replacer := strings.NewReplacer(replacements...)
	return replacer.Replace(template)
}

var billingTemplateVariables = []string{
	"remaining_human",
	"remaining_bytes",
	"remaining_gb",
	"used_human",
	"used_bytes",
	"used_gb",
	"quota_human",
	"quota_bytes",
	"quota_gb",
	"reset_human",
	"reset_days",
	"reset_at",
	"reset_date",
	"expires_human",
	"expires_at",
	"expires_date",
	"expires_unix",
	"quota_state",
}

func buildBillingTemplateVariables(sub *entity.Subscription) map[string]string {
	remain := sub.QuotaBytes - sub.UsedBytesCache
	if remain < 0 {
		remain = 0
	}
	noResetStr := "No Reset"
	todayStr := "Today"
	daysFmt := "%d Days"
	unlimitedStr := "Unlimited"
	// Determine the effective reset time: use NextResetAt if set, otherwise
	// fall back to ExpiresAt — when the subscription expires and renews,
	// the quota is reset at that point.
	effectiveResetAt := sub.NextResetAt
	if (effectiveResetAt == nil || effectiveResetAt.IsZero()) && sub.ExpiresAt != nil && !sub.ExpiresAt.IsZero() {
		effectiveResetAt = sub.ExpiresAt
	}

	resetHuman := noResetStr
	resetDays := "0"
	resetAt := ""
	resetDate := ""
	if effectiveResetAt != nil && !effectiveResetAt.IsZero() {
		resetAt = effectiveResetAt.Format(time.RFC3339)
		resetDate = effectiveResetAt.Format("2006-01-02")
		remaining := time.Until(*effectiveResetAt)
		if remaining <= 0 {
			resetHuman = todayStr
		} else {
			days := int((remaining + 24*time.Hour - 1) / (24 * time.Hour))
			if days < 1 {
				days = 1
			}
			resetDays = strconv.Itoa(days)
			resetHuman = fmt.Sprintf(daysFmt, days)
		}
	}

	expiresHuman := unlimitedStr
	expiresAt := ""
	expiresDate := ""
	expiresUnix := "0"
	if sub.ExpiresAt != nil && !sub.ExpiresAt.IsZero() {
		expiresAt = sub.ExpiresAt.Format(time.RFC3339)
		expiresDate = sub.ExpiresAt.Format("2006-01-02")
		expiresUnix = strconv.FormatInt(sub.ExpiresAt.Unix(), 10)
		expiresHuman = expiresDate
	}

	remainingHuman := unlimitedStr
	quotaHuman := unlimitedStr
	if sub.QuotaBytes > 0 {
		remainingHuman = humanizeBytesGB(remain)
		quotaHuman = humanizeBytesGB(sub.QuotaBytes)
	}

	return map[string]string{
		"remaining_human": remainingHuman,
		"remaining_bytes": strconv.FormatInt(remain, 10),
		"remaining_gb":    fmt.Sprintf("%.2f", float64(remain)/1073741824),
		"used_human":      humanizeBytesGB(sub.UsedBytesCache),
		"used_bytes":      strconv.FormatInt(sub.UsedBytesCache, 10),
		"used_gb":         fmt.Sprintf("%.2f", float64(sub.UsedBytesCache)/1073741824),
		"quota_human":     quotaHuman,
		"quota_bytes":     strconv.FormatInt(sub.QuotaBytes, 10),
		"quota_gb":        fmt.Sprintf("%.2f", float64(sub.QuotaBytes)/1073741824),
		"reset_human":     resetHuman,
		"reset_days":      resetDays,
		"reset_at":        resetAt,
		"reset_date":      resetDate,
		"expires_human":   expiresHuman,
		"expires_at":      expiresAt,
		"expires_date":    expiresDate,
		"expires_unix":    expiresUnix,
		"quota_state":     sub.QuotaState,
	}
}

func defaultBillingTemplateConfig() billingTemplateConfig {
	return billingTemplateConfig{
		UsedTemplate:      "Used: {used_human}",
		RemainingTemplate: "Remaining: {remaining_human}",
		ResetTemplate:     "Reset In: {reset_human}",
		ExpiryTemplate:    "Expires: {expires_human}",
	}
}

func (h *PublicHandler) loadBillingTemplateConfig(ctx context.Context, tmpl *entity.PlanTemplate) billingTemplateConfig {
	config := defaultBillingTemplateConfig()
	if h.systemSettingRepo != nil {
		settings, err := h.systemSettingRepo.GetByPrefix(ctx, "subscription.billing_template.")
		if err == nil {
			if v := strings.TrimSpace(settings["subscription.billing_template.default_used"]); v != "" {
				config.UsedTemplate = v
			}
			if v := strings.TrimSpace(settings["subscription.billing_template.default_remaining"]); v != "" {
				config.RemainingTemplate = v
			}
			if v := strings.TrimSpace(settings["subscription.billing_template.default_reset"]); v != "" {
				config.ResetTemplate = v
			}
			if v := strings.TrimSpace(settings["subscription.billing_template.default_expiry"]); v != "" {
				config.ExpiryTemplate = v
			}
		}
	}
	if tmpl != nil {
		if v := strings.TrimSpace(tmpl.BillingUsedTemplate); v != "" {
			config.UsedTemplate = v
		}
		if v := strings.TrimSpace(tmpl.BillingRemainingTemplate); v != "" {
			config.RemainingTemplate = v
		}
		if v := strings.TrimSpace(tmpl.BillingResetTemplate); v != "" {
			config.ResetTemplate = v
		}
		if v := strings.TrimSpace(tmpl.BillingExpiryTemplate); v != "" {
			config.ExpiryTemplate = v
		}
	}
	return config
}

func humanizeBytesGB(v int64) string {
	return fmt.Sprintf("%.2f GB", float64(v)/1073741824)
}

func formatSubscriptionInfo(sub *entity.Subscription) string {
	upload := sub.UploadBytesCache
	download := sub.DownloadBytesCache
	total := sub.QuotaBytes
	expires := int64(0)
	if sub.ExpiresAt != nil && !sub.ExpiresAt.IsZero() {
		expires = sub.ExpiresAt.Unix()
	}
	return fmt.Sprintf("upload=%d; download=%d; total=%d; expire=%d", upload, download, total, expires)
}

// --- i18n ---

var messages = map[string]map[string]string{
	"zh": {
		"suspended":      "订阅已暂停 - 流量已用完，请联系客服续费",
		"expired":        "订阅已到期 - 请续费后使用",
		"inactive":       "订阅未激活",
		"ip_not_allowed": "当前 IP 不在订阅 IP 白名单内 - 请到门户安全设置添加本机 IP",
	},
	"en": {
		"suspended":      "Subscription suspended - Traffic exhausted, please contact support",
		"expired":        "Subscription expired - Please renew",
		"inactive":       "Subscription inactive",
		"ip_not_allowed": "Your IP is not in the subscription IP whitelist - add it in the portal security settings",
	},
	"ja": {
		"suspended":      "サブスペンション停止 - トラフィック使い切り、サポートにお問い合わせください",
		"expired":        "サブスペンション期限切れ - 更新してください",
		"inactive":       "サブスペンション未アクティブ",
		"ip_not_allowed": "現在の IP はサブスクリプション IP ホワイトリストにありません - ポータルのセキュリティ設定で追加してください",
	},
	"ko": {
		"suspended":      "구독 일시 중지 - 트래픽 소진, 고객센터에 문의하세요",
		"expired":        "구독 만료 - 갱신해 주세요",
		"inactive":       "구독 비활성",
		"ip_not_allowed": "현재 IP가 구독 IP 허용 목록에 없습니다 - 포털 보안 설정에서 추가하세요",
	},
	"ru": {
		"suspended":      "Подписка приостановлена - Трафик исчерпан, обратитесь в поддержку",
		"expired":        "Подписка истекла - Продлите подписку",
		"inactive":       "Подписка не активна",
		"ip_not_allowed": "Ваш IP отсутствует в белом списке подписки - добавьте его в настройках безопасности портала",
	},
}

// maskEmailForHeader 把邮箱脱敏成可安全写进 HTTP 头的形式。
//
// 例：alice@example.com → a****@example.com
//   - 本地部分只保留首字符，其余打码（不泄漏完整邮箱）；
//   - 域名保留（客户端里仍能认出是哪个订阅）；
//   - 只保留可打印 ASCII（非 ASCII/控制字符一律替换成 `*`）→ 避免 CRLF 头注入与非法头。
func maskEmailForHeader(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	at := strings.LastIndex(email, "@")
	local, domain := email, ""
	if at > 0 {
		local, domain = email[:at], email[at:]
	}

	var b strings.Builder
	for i, r := range local {
		if r < 0x21 || r > 0x7e {
			b.WriteByte('*')
			continue
		}
		if i == 0 {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('*')
	}
	out := b.String()
	for _, r := range domain {
		if r < 0x21 || r > 0x7e {
			out += "*"
			continue
		}
		out += string(r)
	}
	return out
}

// detectLanguage detects language from Accept-Language header.
func detectLanguage(acceptLang string) string {
	if acceptLang == "" {
		return "en"
	}
	// Check for zh, ja, ko, ru prefix
	for _, lang := range []string{"zh", "ja", "ko", "ru"} {
		if len(acceptLang) >= 2 && acceptLang[:2] == lang {
			return lang
		}
	}
	return "en"
}

// t returns translated message for the given language and key.
func t(lang, key string) string {
	if msgs, ok := messages[lang]; ok {
		if msg, ok := msgs[key]; ok {
			return msg
		}
	}
	// Fallback to English
	if msgs, ok := messages["en"]; ok {
		if msg, ok := msgs[key]; ok {
			return msg
		}
	}
	return key
}

// ClientVisibleNode represents a node visible to a client, with its share link.
type ClientVisibleNode struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Transport  string `json:"transport"`
	TLS        bool   `json:"tls"`
	Region     string `json:"region,omitempty"`
	GroupName  string `json:"group_name,omitempty"`
	Link       string `json:"link,omitempty"`
	InboundID  int64  `json:"inbound_id,omitempty"`
	ExternalID int64  `json:"external_id,omitempty"`
}

// ListClientVisibleNodes returns all nodes visible to the given client,
// based on the client's plan template and node group membership.
// This reuses the same logic as ServeSubscription but returns structured data.
func (h *PublicHandler) ListClientVisibleNodes(ctx context.Context, clientID int64) ([]ClientVisibleNode, error) {
	if h.clientRepo == nil || clientID == 0 {
		return nil, nil
	}

	client, err := h.clientRepo.GetByID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("client not found: %w", err)
	}

	// Security: only return node connection details for clients with an active subscription.
	// Suspended/expired/no-plan clients get an empty list — they can still see node names
	// via the /plans API, but not the connection links.
	if client.Status != "active" || client.PlanID == 0 {
		return []ClientVisibleNode{}, nil
	}
	// 安全审计 v7 M-3：订阅被吊销/停用后客户 PlanID 可能仍然保留 → 必须要求
	// 存在生效订阅，否则门户仍会下发真实节点链接（与 /sub 已返回 403 的语义不一致）。
	var activeSub *entity.Subscription
	if h.subRepo != nil {
		if sub, err := h.subRepo.GetActiveByClientID(ctx, clientID); err == nil {
			activeSub = sub
		}
		if activeSub == nil {
			return []ClientVisibleNode{}, nil
		}
	}

	clientEmail := client.Email

	var members []entity.NodeGroupMember
	// 下面在取到 tmpl 后再做「订阅限量 N 个节点」的选择（与订阅接口保持同一批节点）。
	if client.PlanID > 0 && h.planSvc != nil {
		if rawMembers, err := h.planSvc.GetTemplateNodeMembers(ctx, client.PlanID); err == nil {
			for _, m := range rawMembers {
				if m.Enabled {
					members = append(members, m)
				}
			}
		}
	}

	shareDomains := h.loadShareDomains(ctx)
	var tmpl *entity.PlanTemplate
	if client.PlanID > 0 && h.planSvc != nil {
		tmpl, _ = h.planSvc.GetTemplateByID(ctx, client.PlanID)
	}
	// 与订阅接口保持一致：套餐限量 N 个节点时，门户也只展示同一批节点。
	// 用该客户的生效订阅做选择（同一 subID → 与订阅接口结果完全一致）。
	if activeSub != nil {
		sub := activeSub
		nowSel := time.Now()
		excluded := h.subscriptionCapacityExclusions(ctx, members, nowSel)
		picked, selIDs := selectMembersForSubscription(sub, tmpl, members, excluded, nowSel)
		members = picked
		if selIDs != nil && !sameInt64List(sub.NodeSelectionIDs, selIDs) {
			sub.NodeSelectionIDs = entity.Int64List(selIDs)
			sub.NodeSelectionAt = &nowSel
			if err := h.subRepo.UpdateNodeSelection(ctx, sub.ID, entity.Int64List(selIDs), nowSel); err != nil {
				log.Printf("[subscription] persist node selection (portal) failed: sub=%d err=%v", sub.ID, err)
			}
		}
	}

	billingTemplates := h.loadBillingTemplateConfig(ctx, tmpl)

	rendered := h.collectRenderedNodes(ctx, shareDomains, members, clientEmail, billingTemplates)

	nodes := make([]ClientVisibleNode, 0, len(rendered))
	for _, r := range rendered {
		n := ClientVisibleNode{
			ID:         r.MemberID,
			InboundID:  r.InboundConfigID,
			ExternalID: r.ExternalNodeID,
			Link:       r.Link,
		}
		if r.Node != nil {
			n.Name = r.Node.Name
			n.Protocol = r.Node.Protocol
			n.Host = r.Node.Host
			n.Port = r.Node.Port
			n.Transport = r.Node.Transport
			n.TLS = r.Node.TLS
		}
		nodes = append(nodes, n)
	}
	return nodes, nil
}

// subscriptionCapacityExclusions 计算本轮因节点容量/冷却被排除的订阅成员。
// 阈值来自 node_servers.sub_max_connections / sub_max_bandwidth_mbps（0=不限），
// 实时值来自 server_metrics 最近一条；首次超限的节点写 30 分钟冷却。
func (h *PublicHandler) subscriptionCapacityExclusions(ctx context.Context, members []entity.NodeGroupMember, now time.Time) map[int64]bool {
	if h.metricRepo == nil || h.nodeServerRepo == nil || h.inboundRepo == nil || len(members) == 0 {
		return nil
	}
	servers, err := h.nodeServerRepo.ListAll(ctx)
	if err != nil {
		return nil
	}
	in := nodeCapacityInput{
		memberServer: make(map[int64]int64, len(members)),
		servers:      make(map[int64]entity.NodeServer, len(servers)),
	}
	for _, srv := range servers {
		in.servers[srv.ID] = srv
	}
	if metrics, err := h.metricRepo.LatestByServer(ctx); err == nil {
		in.metrics = metrics
	}
	for _, m := range members {
		if m.InboundConfigID <= 0 {
			continue
		}
		if cfg, err := h.inboundRepo.GetByID(ctx, m.InboundConfigID); err == nil && cfg != nil {
			in.memberServer[m.ID] = cfg.ServerID
		}
	}
	excluded, cooldownUpdates := capacityExcludedMembers(in, now)
	for serverID, until := range cooldownUpdates {
		if err := h.nodeServerRepo.UpdateSubCooldown(ctx, serverID, until); err != nil {
			log.Printf("[subscription] persist capacity cooldown failed: server=%d err=%v", serverID, err)
		}
	}
	return excluded
}

// mihomoReuseFromXmux 把 xray 的 xmux 转成 mihomo 的 reuse-settings。
func mihomoReuseFromXmux(xmux map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(xmux))
	pairs := map[string]string{
		"maxConcurrency":   "max-concurrency",
		"maxConnections":   "max-connections",
		"cMaxReuseTimes":   "c-max-reuse-times",
		"hMaxRequestTimes": "h-max-request-times",
		"hMaxReusableSecs": "h-max-reusable-secs",
		"hKeepAlivePeriod": "h-keep-alive-period",
	}
	for k, v := range xmux {
		if dst, ok := pairs[k]; ok {
			out[dst] = v
		}
	}
	return out
}

// mihomoDownloadFromXray 把 xray 的 downloadSettings 转成 mihomo 的
// xhttp-opts.download-settings（字段名见 mihomo XHTTPDownloadSettings）。
func mihomoDownloadFromXray(dl map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{})
	if v, ok := dl["address"].(string); ok && v != "" {
		out["server"] = v
	}
	switch v := dl["port"].(type) {
	case float64:
		if v > 0 {
			out["port"] = int(v)
		}
	case int:
		if v > 0 {
			out["port"] = v
		}
	}
	security, _ := dl["security"].(string)
	if security == "tls" || security == "reality" {
		out["tls"] = true
	}
	if tls := getMap(dl, "tlsSettings"); tls != nil {
		if sni, _ := tls["serverName"].(string); sni != "" {
			out["servername"] = sni
		}
		if alpn := getStringSlice(tls, "alpn"); len(alpn) > 0 {
			out["alpn"] = alpn
		}
		if fp, _ := tls["fingerprint"].(string); fp != "" {
			out["client-fingerprint"] = fp
		}
	}
	if reality := getMap(dl, "realitySettings"); reality != nil {
		if sni, _ := reality["serverName"].(string); sni != "" {
			out["servername"] = sni
		}
		if fp, _ := reality["fingerprint"].(string); fp != "" {
			out["client-fingerprint"] = fp
		}
		ro := map[string]interface{}{}
		if pk, _ := reality["password"].(string); pk != "" {
			ro["public-key"] = pk
		}
		if sid, _ := reality["shortId"].(string); sid != "" {
			ro["short-id"] = sid
		}
		if len(ro) > 0 {
			out["reality-opts"] = ro
		}
	}
	if xh := getMap(dl, "xhttpSettings"); xh != nil {
		if path, _ := xh["path"].(string); path != "" {
			out["path"] = path
		}
		if host, _ := xh["host"].(string); host != "" {
			out["host"] = host
		}
		if headers := getMap(xh, "headers"); headers != nil && len(headers) > 0 {
			out["headers"] = headers
		}
		if xhx := getMap(xh, "extra"); xhx != nil {
			if xmux := getMap(xhx, "xmux"); len(xmux) > 0 {
				out["reuse-settings"] = mihomoReuseFromXmux(xmux)
			}
		}
	}
	return out
}
