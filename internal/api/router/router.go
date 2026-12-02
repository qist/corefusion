package router

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	extNodeHandler "corefusion/internal/api/handlers"
	agentHandler "corefusion/internal/api/handlers/agent"
	authHandler "corefusion/internal/api/handlers/auth"
	backupsHandler "corefusion/internal/api/handlers/backups"
	chainlinkHandler "corefusion/internal/api/handlers/chainlink"

	certsHandler "corefusion/internal/api/handlers/certificates"
	cfipHandler "corefusion/internal/api/handlers/cfip"
	chargeHandler "corefusion/internal/api/handlers/charge"
	clientHandler "corefusion/internal/api/handlers/client"
	clientauthHandler "corefusion/internal/api/handlers/clientauth"
	clientextHandler "corefusion/internal/api/handlers/clientext"
	endpointconfigHandler "corefusion/internal/api/handlers/endpointconfig"
	geoRuleHandler "corefusion/internal/api/handlers/georule"
	inboundconfigHandler "corefusion/internal/api/handlers/inboundconfig"
	logManageHandler "corefusion/internal/api/handlers/logmanage"
	metricsHandler "corefusion/internal/api/handlers/metrics"
	mihomoHandler "corefusion/internal/api/handlers/mihomo"
	nodesHandler "corefusion/internal/api/handlers/nodes"
	nodeServerHandler "corefusion/internal/api/handlers/nodeserver"
	oauthHandler "corefusion/internal/api/handlers/oauth"
	outboundconfigHandler "corefusion/internal/api/handlers/outboundconfig"
	passkeyHandler "corefusion/internal/api/handlers/passkey"
	planHandler "corefusion/internal/api/handlers/plan"
	portalHandler "corefusion/internal/api/handlers/portal"
	rateLimitHandler "corefusion/internal/api/handlers/ratelimit"
	routingpresetHandler "corefusion/internal/api/handlers/routingpreset"
	runtimecfgHandler "corefusion/internal/api/handlers/runtimecfg"
	securityHandler "corefusion/internal/api/handlers/security"
	servicesHandler "corefusion/internal/api/handlers/services"
	sharedomainconfigHandler "corefusion/internal/api/handlers/sharedomainconfig"
	subendHandler "corefusion/internal/api/handlers/subendpoint"
	subsHandler "corefusion/internal/api/handlers/subscriptions"
	systemHandler "corefusion/internal/api/handlers/system"
	toolsHandler "corefusion/internal/api/handlers/tools"
	trafficHandler "corefusion/internal/api/handlers/traffic"
	twofaHandler "corefusion/internal/api/handlers/twofa"
	usersHandler "corefusion/internal/api/handlers/users"
	wafHandler "corefusion/internal/api/handlers/waf"
	warpHandler "corefusion/internal/api/handlers/warp"
	xrayControlHandler "corefusion/internal/api/handlers/xraycontrol"
	xrayStatsHandler "corefusion/internal/api/handlers/xraystats"
	"corefusion/internal/api/middleware"
	"corefusion/internal/api/response"
	"corefusion/internal/app/embed"
	"corefusion/internal/coredata"
	domainuser "corefusion/internal/domain/user"
	"corefusion/internal/model/entity"
	"corefusion/internal/runtime/agent"
	agentpb "corefusion/internal/runtime/agent/proto"
	agentratelimit "corefusion/internal/runtime/agent/ratelimit"
	"corefusion/internal/runtime/cert"
	"corefusion/internal/runtime/firewall"
	"corefusion/internal/runtime/healthcheck"
	"corefusion/internal/runtime/process"
	"corefusion/internal/service/audit"
	authService "corefusion/internal/service/auth"
	backupService "corefusion/internal/service/backup"
	binariesSvc "corefusion/internal/service/binaries"
	bootstrapSvc "corefusion/internal/service/bootstrap"
	certService "corefusion/internal/service/certificate"
	cfipSvc "corefusion/internal/service/cfip"
	clientSvc "corefusion/internal/service/client"
	clientauthSvc "corefusion/internal/service/clientauth"
	configsyncSvc "corefusion/internal/service/configsync"
	coreconfigSvc "corefusion/internal/service/coreconfig"
	dnsrecordSvc "corefusion/internal/service/dnsrecord"
	endpointconfigSvc "corefusion/internal/service/endpointconfig"
	geoRuleSvc "corefusion/internal/service/georule"
	"corefusion/internal/service/healthprobe"
	inboundconfigSvc "corefusion/internal/service/inboundconfig"
	logManageSvc "corefusion/internal/service/logmanage"
	mihomoSvc "corefusion/internal/service/mihomo"
	nodeService "corefusion/internal/service/node"
	nodecheckupSvc "corefusion/internal/service/nodecheckup"
	nodeServerSvc "corefusion/internal/service/nodeserver"
	oauthService "corefusion/internal/service/oauth"
	outboundconfigSvc "corefusion/internal/service/outboundconfig"
	passkeySvc "corefusion/internal/service/passkey"
	planSvc "corefusion/internal/service/plan"
	portalSvc "corefusion/internal/service/portal"
	proxySvc "corefusion/internal/service/proxy"
	rateLimitSvc "corefusion/internal/service/ratelimit"
	runtimeapplySvc "corefusion/internal/service/runtimeapply"
	svcService "corefusion/internal/service/service"
	sharedomainconfigSvc "corefusion/internal/service/sharedomainconfig"
	shortlinkSvc "corefusion/internal/service/shortlink"
	subendSvc "corefusion/internal/service/subendpoint"
	subfmtSvc "corefusion/internal/service/subformat"
	subService "corefusion/internal/service/subscription"
	systemSvc "corefusion/internal/service/system"
	trafficSvc "corefusion/internal/service/traffic"
	trafficsyncSvc "corefusion/internal/service/trafficsync"
	twofaSvc "corefusion/internal/service/twofa"
	userService "corefusion/internal/service/user"
	wafSvc "corefusion/internal/service/waf"
	warpSvc "corefusion/internal/service/warp"
	"corefusion/internal/store/repository"
)

// --- Network-layer (nftables) traffic accounting ----------------------------------
// Shares one IP tracker + bridge across the whole process. The bridge only accounts
// for subscriptions whose traffic is NOT already counted by xray itself.
var (
	networkTrafficTracker *trafficSvc.SubscriptionIPTracker
	networkBridgeOnce     sync.Once
)

// initNetworkTrafficAccounting returns the shared nftables tracker (nil if disabled)
// and starts the accounting bridge exactly once.
func initNetworkTrafficAccounting(subRepo *repository.SubscriptionRepository, clientRepo *repository.ClientRepository, inboundRepo *repository.InboundConfigRepository) *trafficSvc.SubscriptionIPTracker {
	if os.Getenv("CF_NETWORK_TRAFFIC_ACCOUNTING") == "0" {
		return nil
	}
	if networkTrafficTracker == nil {
		table := os.Getenv("CF_NETWORK_TRAFFIC_TABLE")
		if table == "" {
			table = "cf_traffic"
		}
		networkTrafficTracker = trafficSvc.NewSubscriptionIPTracker(table)
	}
	tracker := networkTrafficTracker
	networkBridgeOnce.Do(func() {
		bridge := trafficSvc.NewNetworkTrafficBridge(tracker, subRepo, clientRepo, inboundRepo)
		go bridge.Run(context.Background(), 30*time.Second)
	})
	return tracker
}

// binaryListerAdapter adapts binaries.Installer to nodeserver.BinaryLister interface.
type binaryListerAdapter struct {
	installer *binariesSvc.Installer
}

func (a *binaryListerAdapter) ListReleases(ctx context.Context, coreType string) ([]struct {
	Version    string `json:"version"`
	Prerelease bool   `json:"prerelease"`
}, error) {
	releases, err := a.installer.ListReleases(ctx, coreType)
	if err != nil {
		return nil, err
	}
	var result []struct {
		Version    string `json:"version"`
		Prerelease bool   `json:"prerelease"`
	}
	for _, r := range releases {
		result = append(result, struct {
			Version    string `json:"version"`
			Prerelease bool   `json:"prerelease"`
		}{
			Version:    r.Version,
			Prerelease: r.Prerelease,
		})
	}
	return result, nil
}

func (a *binaryListerAdapter) ListReleasesForPlatform(ctx context.Context, coreType, osName, archName string) ([]struct {
	Version    string `json:"version"`
	Prerelease bool   `json:"prerelease"`
}, error) {
	releases, err := a.installer.ListReleasesForPlatform(ctx, coreType, osName, archName)
	if err != nil {
		return nil, err
	}
	var result []struct {
		Version    string `json:"version"`
		Prerelease bool   `json:"prerelease"`
	}
	for _, r := range releases {
		result = append(result, struct {
			Version    string `json:"version"`
			Prerelease bool   `json:"prerelease"`
		}{
			Version:    r.Version,
			Prerelease: r.Prerelease,
		})
	}
	return result, nil
}

// RandomEphemeralSecret 生成一次性随机 JWT 密钥（32 字节 → 64 hex）。
func RandomEphemeralSecret() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic("corefusion: cannot generate JWT secret: " + err.Error())
	}
	return hex.EncodeToString(buf)
}

// processMgr is the global process manager for graceful shutdown.
var processMgr *process.Manager

// proxyMgr is the global proxy manager for graceful shutdown.
var proxyMgr *proxySvc.Manager

// certRefreshAction 返回证书刷新后**面板本机**代理应执行的动作。
//
// nginx：reload 就会重新读取 ssl_certificate 文件（真机验证：renew 后 reload 即吐新证书），
// 用 reload 可以做到零中断，不必为换证书重启代理。
//
// caddy：证书被**缓存在内存**里，reload 后握手仍吐旧证书（实测文件序列号已变、caddy 还是旧的），
// 只有重启进程才会重新读文件。
func certRefreshAction(pt proxySvc.ProxyType) string {
	if pt == proxySvc.ProxyNginx {
		return "reload"
	}
	return "restart"
}

// reloadLocalProxiesAfterCertRefresh 让**面板本机**的代理重新加载证书。
//
// 只在"本机在用的证书被续期"时触发（每张证书 ~60 天一次）：
//   - nginx → reload（不中断连接）
//   - caddy → restart（内存缓存，必须重启，1~2 秒中断）
func reloadLocalProxiesAfterCertRefresh(certID int64) {
	if proxyMgr == nil {
		return
	}
	ctx := context.Background()
	for _, pt := range []proxySvc.ProxyType{proxySvc.ProxyCaddy, proxySvc.ProxyNginx} {
		action := certRefreshAction(pt)
		var rerr error
		if action == "reload" {
			// 「该不该 reload」由 ReloadProxy 自己判断（未安装 / 未运行 / 手动停掉 → no-op）。
			rerr = proxyMgr.ReloadProxy(ctx, pt)
		} else {
			// 「该不该重启」统一由 RestartProxy 自己判断（未安装 / 未在运行 / 用户手动停掉 → no-op）。
			rerr = proxyMgr.RestartProxy(ctx, pt)
		}
		if rerr != nil {
			log.Printf("[cert] 证书 %d 刷新后 %s 本机代理 %s 失败：%v", certID, action, pt, rerr)
			continue
		}
		// 注意：跳过（no-op）也是 nil，所以这行只说"请求已处理"，
		// 实际动作与跳过原因由 proxy 自己记日志，别在这里把跳过说成已执行。
		log.Printf("[cert] 证书 %d 刷新：本机代理 %s %s 请求已处理（实际动作见 proxy 日志）", certID, pt, action)
	}
}

// caService is the global CA service for Agent mTLS certificate management.
var caService *agent.CertificateAuthority

// sharedNodeMgr is the global NodeServerManager shared between main.go and router.
// This is set from main.go to ensure the gRPC server (Agent connections) and
// the HTTP API (status queries, commands) use the same instance.
var sharedNodeMgr *agent.NodeServerManager

// parseIPBlacklistEntries 解析 panel.ip_blacklist 设置原文为条目列表
// （每行/逗号分隔，支持单 IP 与 CIDR，# 注释；与 middleware 黑名单解析同语义）。
func parseIPBlacklistEntries(raw string) []string {
	var entries []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ' ' || r == ';'
	}) {
		entry := strings.TrimSpace(part)
		if entry == "" || strings.HasPrefix(entry, "#") {
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

// SetCAService sets the CA service for the router (called from main.go before NewWithFullConfig).
func SetCAService(ca *agent.CertificateAuthority) {
	caService = ca
}

// SetNodeServerManager sets the shared NodeServerManager (called from main.go before NewWithFullConfig).
// This ensures that the gRPC server (which receives Agent connections) and the HTTP API
// (which queries Agent status) share the same instance and connection map.
func SetNodeServerManager(mgr *agent.NodeServerManager) {
	sharedNodeMgr = mgr
}

// SetProcessManager sets the process manager (called from main.go before NewWithFullConfig).
// If set, the router will reuse this instance instead of creating a new one.
// This ensures that LocalAgent and HTTP API handlers share the same process.Manager.
func SetProcessManager(pm *process.Manager) {
	processMgr = pm
}

// sharedLocalAgent is the global LocalAgent shared between main.go and router.
// Set from main.go to ensure there is only one LocalAgent instance with all
// dependencies (ProxyManager, BinaryInstaller) properly injected.
var sharedLocalAgent *agent.LocalAgent

// SetLocalAgent sets the shared LocalAgent (called from main.go before NewWithFullConfig).
// This ensures that both the gRPC server and HTTP API use the same LocalAgent
// with all dependencies (ProxyManager, BinaryInstaller) properly injected,
// instead of creating a second incomplete instance.
func SetLocalAgent(la *agent.LocalAgent) {
	sharedLocalAgent = la
}

// sharedUserSyncer is the global UserSyncer shared between main.go and router.
// Set from main.go to ensure that CommerceService can sync user credentials
// to all nodes (local + remote) when a plan is activated or refunded.
var sharedUserSyncer clientauthSvc.UserSyncer

// sharedAccountSyncer is the global AccountSyncer shared between NewWithFullConfig
// and NewPortalEngine. Set in NewWithFullConfig after planSvcInst is created,
// so that the portal engine's CommerceService can also trigger account sync.
var sharedAccountSyncer clientauthSvc.AccountSyncer

// SetUserSyncer sets the shared UserSyncer (called from main.go before NewWithFullConfig).
// This enables CommerceService to sync user accounts to nodes after plan activation
// and remove them on refund.
func SetUserSyncer(syncer clientauthSvc.UserSyncer) {
	sharedUserSyncer = syncer
}

// configSyncHookAdapter adapts configsync.Service to the ConfigSyncHook interface
// used by inboundconfig and outboundconfig handlers.
// When triggerMirrorSync is true (inbound changes), it also triggers mirror node
// sync so that mirrors take effect at the same time as the primary.
// Outbound changes do NOT trigger mirror sync — mirrors only replicate inbounds
// and caddy/nginx proxy configs.
// proxySNIReloadAdapter 把「入站变化 → 重新生成并平滑重载 SNI 代理」接到
// inboundconfig.Handler。
//
// 规则本体不在这里：proxy.GenerateConfigForServer 会从「被 SNI 前置代理承载的
// REALITY 入站」的 serverNames 派生 SNI 转发规则（见 service/proxy/sni_from_reality.go）。
// 这里只负责在入站保存/删除后把新配置落盘并 reload，避免用户还要去「代理」页
// 手工保存一次才生效。
type proxySNIReloadAdapter struct {
	mgr *proxySvc.Manager
	// nodeSvc 用于判断 serverID 是否本机；延迟注入（启动期赋值，早于任何请求）。
	nodeSvc *nodeServerSvc.Service
	// genNginx / genCaddy 按**目标节点**生成配置（远程节点必须用 serverID 维度，
	// 不能用面板本机的 GenerateProxyConfig）。
	genNginx func(ctx context.Context, serverID int64) (string, error)
	genCaddy func(ctx context.Context, serverID int64) (string, error)
}

func (a *proxySNIReloadAdapter) ReloadProxyForInbound(ctx context.Context, serverID int64) {
	if a.mgr == nil {
		return
	}
	local := a.nodeSvc == nil || a.nodeSvc.IsLocalServer(ctx, serverID)

	type proxyTarget struct {
		kind string
		gen  func(ctx context.Context, serverID int64) (string, error)
	}
	for _, target := range []proxyTarget{
		{kind: "nginx", gen: a.genNginx},
		{kind: "caddy", gen: a.genCaddy},
	} {
		proxyType := proxySvc.ProxyType(target.kind)
		if local {
			info := a.mgr.DetectProxy(proxyType)
			if !info.Installed || info.Status != "running" {
				continue
			}
			config, err := a.mgr.GenerateProxyConfig(ctx, proxyType)
			if err != nil {
				log.Printf("[router] regenerate %s config after inbound change failed: %v", proxyType, err)
				continue
			}
			if err := a.mgr.WriteConfigFile(proxyType, config); err != nil {
				log.Printf("[router] write %s config after inbound change failed: %v", proxyType, err)
				continue
			}
			if err := a.mgr.ReloadProxy(ctx, proxyType); err != nil {
				log.Printf("[router] reload %s after inbound change failed: %v", proxyType, err)
			}
			continue
		}

		// 远程节点：Agent 不自己生成代理配置（cmd/agent 没注入 configGen），
		// 必须由面板按该节点的站点数据生成后推送；Agent 只写盘，reload 要单独发。
		if a.nodeSvc == nil || target.gen == nil {
			continue
		}
		config, err := target.gen(ctx, serverID)
		if err != nil {
			log.Printf("[router] generate %s config for server %d failed: %v", proxyType, serverID, err)
			continue
		}
		if err := a.nodeSvc.SyncProxyConfig(ctx, serverID, target.kind, []byte(config)); err != nil {
			log.Printf("[router] push %s config to server %d failed: %v", proxyType, serverID, err)
			continue
		}
		// Agent 收到配置只落盘；不 reload 的话运行中的进程还用旧 SNI 映射。
		if err := a.nodeSvc.ControlProxy(ctx, serverID, target.kind, "reload"); err != nil {
			log.Printf("[router] reload %s on server %d failed: %v", proxyType, serverID, err)
		}
	}
}

type configSyncHookAdapter struct {
	syncSvc           *configsyncSvc.Service
	nodeServerSvc     *nodeServerSvc.Service
	triggerMirrorSync bool
}

func (a *configSyncHookAdapter) SyncServerConfig(_ context.Context, serverID int64, coreType string) {
	a.syncServerConfig(serverID, coreType, false)
}

// SyncServerConfigHotApplied 与 SyncServerConfig 相同，但声明「该核心的改动已经通过核心
// API 热下发到运行中的进程」——xray 的入站/出站/路由都是这样（面板改完会立刻调
// xray/control/inbound|outbound|routing）。此时本地节点只写盘、不重启核心，避免把
// 该核心的全部在线连接踢掉；配置写盘保证下次重启后仍然一致。
//
// 远端节点无需特殊处理：SyncData 默认 reload_strategy=NONE（已运行时只写文件不重启）。
// 目前只有 xray 具备热下发能力：sing-box 的 v2ray API 仅注册 StatsService，没有
// AlterInbound，入站/用户变更必须重启核心才能生效。
func (a *configSyncHookAdapter) SyncServerConfigHotApplied(_ context.Context, serverID int64, coreType string) {
	a.syncServerConfig(serverID, coreType, true)
}

func (a *configSyncHookAdapter) syncServerConfig(serverID int64, coreType string, hotApplied bool) {
	if a.syncSvc != nil {
		var err error
		if hotApplied {
			err = a.syncSvc.SyncNowOpts(context.Background(), configsyncSvc.NoRestart(coreType))
		} else {
			err = a.syncSvc.SyncNow(context.Background())
		}
		if err != nil {
			log.Printf("[router] configSyncHook: SyncNow failed for server %d: %v", serverID, err)
		}
	}
	// For remote nodes (serverID > 1), also trigger SyncData to push
	// inbound_configs to the Agent's local SQLite and—crucially—land
	// TLS certificate PEM files on disk. SyncNow only pushes the xray
	// config file, but certificates referenced in the config are only
	// sent via SyncData's collectCertificates step.
	if a.nodeServerSvc != nil && serverID > 1 {
		go func() {
			if _, err := a.nodeServerSvc.SyncServerData(context.Background(), serverID, true); err != nil {
				log.Printf("[router] configSyncHook: SyncData failed for server %d: %v", serverID, err)
			} else {
				log.Printf("[router] configSyncHook: SyncData success for server %d", serverID)
			}
		}()
	}
	// Only trigger mirror sync for inbound changes (not outbound).
	// Mirrors only replicate inbounds and caddy/nginx proxy configs.
	if a.triggerMirrorSync && a.nodeServerSvc != nil {
		a.nodeServerSvc.SyncMirrorsForPrimary(context.Background(), serverID)
	}
}

// xrayUserAPIAdapter 把 xraycontrol.Handler 的共享控制层适配为 client.XrayUserAPI。
// InboundManager 的用户热增删与 HTTP 管理接口因此共用同一套实现：
// 本地节点直连 xray gRPC，远端节点经 Agent 转发——不再走面板自身的 HTTP 回环。
type xrayUserAPIAdapter struct {
	h *xrayControlHandler.Handler
}

func (a *xrayUserAPIAdapter) AddUser(ctx context.Context, serverID int64, tag, protocol, email, id, password, flow, method string) error {
	return a.h.Control().AddUser(ctx, serverID, tag, protocol, email, id, password, flow, method)
}

func (a *xrayUserAPIAdapter) RemoveUser(ctx context.Context, serverID int64, tag, email string) error {
	return a.h.Control().RemoveUser(ctx, serverID, tag, email)
}

// trafficResetHookAdapter combines inboundconfig.Service (for resetting user traffic)
// with configsync.Service (for triggering remote sync) and nodeserver.Service
// (for SyncData) to implement the TrafficResetHook interface.
type trafficResetHookAdapter struct {
	inboundSvc    *inboundconfigSvc.Service
	syncSvc       *configsyncSvc.Service
	nodeServerSvc *nodeServerSvc.Service
}

func (a *trafficResetHookAdapter) ResetUserTrafficByEmail(ctx context.Context, email string) ([]int64, error) {
	return a.inboundSvc.ResetUserTrafficByEmail(ctx, email)
}

func (a *trafficResetHookAdapter) SyncServerConfig(_ context.Context, serverID int64, coreType string) {
	if a.syncSvc != nil {
		if err := a.syncSvc.SyncNow(context.Background()); err != nil {
			log.Printf("[router] trafficResetHook: SyncNow failed for server %d: %v", serverID, err)
		}
	}
	// Also trigger SyncData to push the updated inbound_configs (with reset
	// _usedUp/_usedDown) to the remote Agent's local SQLite DB.
	if a.nodeServerSvc != nil && serverID > 1 {
		go func() {
			if _, err := a.nodeServerSvc.SyncServerData(context.Background(), serverID, true); err != nil {
				log.Printf("[router] trafficResetHook: SyncData failed for server %d: %v", serverID, err)
			} else {
				log.Printf("[router] trafficResetHook: SyncData success for server %d", serverID)
			}
		}()
	}
}

// syncDataHookAdapter adapts nodeserver.Service to the SyncDataHook interface.
type syncDataHookAdapter struct {
	nodeServerSvc *nodeServerSvc.Service
}

func (a *syncDataHookAdapter) SyncServerData(_ context.Context, serverID int64) {
	if a.nodeServerSvc != nil && serverID > 1 {
		go func() {
			if _, err := a.nodeServerSvc.SyncServerData(context.Background(), serverID, true); err != nil {
				log.Printf("[router] syncDataHook: SyncData failed for server %d: %v", serverID, err)
			} else {
				log.Printf("[router] syncDataHook: SyncData success for server %d", serverID)
			}
		}()
	}
}

// mirrorCheckerAdapter adapts nodeserver.Service to the MirrorChecker interface.
// It checks if a server is a mirror node to enforce read-only constraints.
type mirrorCheckerAdapter struct {
	nodeServerSvc *nodeServerSvc.Service
}

func (a *mirrorCheckerAdapter) IsMirrorNode(ctx context.Context, serverID int64) bool {
	if a.nodeServerSvc == nil {
		return false
	}
	srv, err := a.nodeServerSvc.GetByID(ctx, serverID)
	if err != nil || srv == nil {
		return false
	}
	return srv.NodeType == "mirror"
}

// Shutdown releases the panel's hold on local services. Call this when the panel exits.
//
// ⚠ 这里**不杀任何进程**：代理（caddy/nginx）和核心（xray/sing-box）都是数据面
// 服务，不应随管理面（面板）重启/升级而中断。unit 配了 KillMode=process，
// systemd 只回收主进程；新面板启动时 StartProxy / Reconcile 会按 PID 校验后
// 接管（adopt），流量不中断。
func Shutdown() {
	ctx := context.Background()
	// Detach core processes (keep them running for adoption by the next panel process)
	if processMgr != nil {
		processMgr.DetachAll(ctx)
	}
}

// adminContentSecurityPolicy 构造管理端 SPA 的 CSP（安全审计 v6 L-5）。
//
// 管理端 token 存在 localStorage，CSP 是"出现 XSS 后别让它升级为任意脚本执行"的
// 最后一道闸：只允许同源脚本 + 明确列出的内联脚本哈希。
//   - 'unsafe-eval' 不能省：vue-i18n 的消息编译器用 new Function 生成渲染函数，
//     去掉它界面文案会整体失效；
//   - worker-src 放 'self' 与 blob:：代码编辑器（CodeMirror）用 Web Worker 跑语法分析；
//   - 图片/字体/连接不设指令，保持默认放行，避免打断既有功能。
func adminContentSecurityPolicy(inlineScripts ...string) string {
	srcs := []string{"'self'", "'unsafe-eval'"}
	for _, s := range inlineScripts {
		if s == "" {
			continue
		}
		sum := sha256.Sum256([]byte(s))
		srcs = append(srcs, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return "script-src " + strings.Join(srcs, " ") +
		"; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'"
}

// setAdminSecurityHeaders 给管理端 HTML 响应加安全头。
// inlineScripts 是本页会用到的内联脚本**内容**（不含 <script> 标签），用于 CSP 哈希白名单。
func setAdminSecurityHeaders(c *gin.Context, inlineScripts ...string) {
	c.Header("Content-Security-Policy", adminContentSecurityPolicy(inlineScripts...))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "same-origin")
}

// NewWithFullConfig creates a new Gin engine with full config including data directory and version.
// legalPageHandler 处理合规文档（隐私政策 / 服务条款）的独立页面。
// doc ∈ {"privacy","terms"}；backURL 为「返回门户」链接（主引擎 "/p"、门户引擎 "/"）。
func legalPageHandler(svc *portalSvc.Service, doc, backURL string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("Expires", "0")
		// 主面板的「返回门户」指向 /p；门户总开关关闭时 /p 返回 404，
		// 这里直接不渲染返回链接，避免合规页上出现一个点进去就报错的死链。
		back := backURL
		if back == "/p" && !svc.PortalEnabled(c.Request.Context()) {
			back = ""
		}
		body, status := svc.RenderLegalPage(c.Request.Context(), doc, c.Query("lang"), c.GetHeader("Accept-Language"), back)
		if status != http.StatusOK {
			c.Status(status)
			return
		}
		for k, v := range portalSvc.BaseSecurityHeaders() {
			c.Header(k, v)
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
	}
}

func NewWithFullConfig(database *gorm.DB, jwtSecret string, webPath string, dataDir string, version string, listenPort ...string) *gin.Engine {
	r := gin.New()

	// Global middleware
	// 访问日志：gin 默认会把完整 query 写进日志，而管理端鉴权支持 `?token=`（前端下载/日志 SSE 流在用）
	// → 会把手里的 JWT 明文落到日志文件里。改用带脱敏的 formatter（不改变鉴权行为）。
	r.Use(gin.LoggerWithFormatter(middleware.AccessLogFormatter))
	r.Use(gin.Recovery())
	r.Use(middleware.RequestID())
	// 请求体上限：多数 handler 直接 io.ReadAll，原先没有任何上限（multipart 上传/还原走流式，内部跳过）。
	r.Use(middleware.BodyLimit(middleware.DefaultMaxBodyBytes))
	// Note: MaintenanceGuard is NOT mounted on the admin panel engine.
	// It is only mounted on the subscription and portal engines so that
	// admins can always access the panel to toggle maintenance on/off.

	if dataDir == "" {
		dataDir = "data"
	}

	// 启动时探测一次本机防火墙（firewalld / ufw / nftables / iptables），
	// 入站编辑器的「自动创建防火墙放行规则」与启动恢复都依赖它。
	firewall.Init()

	// Initialize repositories
	userRepo := repository.NewUserRepository(database)
	nodeRepo := repository.NewNodeRepository(database)
	svcRepo := repository.NewServiceRepository(database)
	endpointRepo := repository.NewEndpointRepository(database)
	subRepo := repository.NewSubscriptionRepository(database)
	accessLogRepo := repository.NewAccessLogRepository(database)
	rotationRepo := repository.NewRotationRepository(database)
	certRepo := repository.NewCertificateRepository(database)
	ruleSourceRepo := repository.NewRuleSourceRepository(database)
	geoRuleRepo := repository.NewGeoRuleRepository(database)
	warpRepo := repository.NewWarpRepository(database)
	guardianRepo := repository.NewProcessGuardianRepository(database)
	crashLogRepo := repository.NewCrashLogRepository(database)
	dnsChannelRepo := repository.NewDNSChannelRepository(database)
	// EAB 独立配置（Google / ZeroSSL 必填 ✓）：和 DNS 通道一样单独管理 ✓
	eabConfigRepo := repository.NewEABConfigRepository(database)
	acmeAccountRepo := repository.NewACMEAccountConfigRepository(database)
	systemSettingRepo := repository.NewSystemSettingRepository(database)
	notifTmplRepo := repository.NewNotificationTemplateRepository(database)
	backupRepo := repository.NewBackupRepository(database)
	subfmtRepo := repository.NewSubscriptionFormatRepository(database)
	subfmtRuleRepo := repository.NewSubscriptionRuleRepository(database)
	subendRepo := repository.NewSubscriptionEndpointRepository(database)
	shareDomainRepo := repository.NewShareDomainConfigRepository(database)
	clientRepo := repository.NewClientRepository(database)

	coreConfigRepo := repository.NewCoreConfigRepository(database)
	coreConfigSvc := coreconfigSvc.NewService(coreConfigRepo)
	if err := coreConfigSvc.SeedDefaults(context.Background(), 1); err != nil {
		log.Printf("WARNING: seed core configs failed: %v", err)
	}
	// 给存量节点一次性补默认路由基线（写 core_configs，用户可编辑/删除）。
	// 只在首次启动执行：之后用户删掉的规则不会被重新加回。
	seedBaselineRoutingOnce(context.Background(), coreConfigSvc, database, systemSettingRepo)
	// 给存量 xray 路由里缺 ruleTag 的规则补名字（地区一键导入的历史数据没有名字）。
	backfillXrayRuleTagsOnce(context.Background(), coreConfigSvc, database, systemSettingRepo)
	// Google 连通性探测直连（gstatic/googleapis）移到规则最前面（只重排，不新增）。
	reorderBaselineGoogleFirstOnce(context.Background(), coreConfigSvc, database, systemSettingRepo)

	// Inbound config service (separate table for inbound configurations)
	inboundConfigRepo := repository.NewInboundConfigRepository(database)

	// Plan v2: templates, variants, node groups, promotions, orders (created early, many services depend on planSvc)
	planTmplRepo := repository.NewPlanTemplateRepository(database)
	planVariantRepo := repository.NewPlanVariantRepository(database)
	nodeGroupRepo := repository.NewNodeGroupRepository(database)
	nodeGroupMemberRepo := repository.NewNodeGroupMemberRepository(database)
	promoRepo := repository.NewPromotionRepository(database)
	planOrderRepo := repository.NewPlanOrderRepository(database)
	extNodeRepo := repository.NewExternalNodeRepository(database)
	planSvcInst := planSvc.NewService(database, planTmplRepo, planVariantRepo, nodeGroupRepo, nodeGroupMemberRepo, promoRepo, planOrderRepo, clientRepo, inboundConfigRepo, extNodeRepo)
	// Scheduler start is deferred until after systemSettingSvc is created (below)
	// to allow reading configurable intervals from DB.

	inboundConfigSvc := inboundconfigSvc.NewService(inboundConfigRepo, database, repository.NewInboundUserTrafficRepository(database))
	outboundConfigRepo := repository.NewOutboundConfigRepository(database)
	outboundConfigSvc := outboundconfigSvc.NewService(outboundConfigRepo)
	endpointConfigRepo := repository.NewEndpointConfigRepository(database)
	endpointConfigSvc := endpointconfigSvc.NewService(endpointConfigRepo)

	// Config sync service (periodically syncs DB configs to disk)
	configSyncSvc := configsyncSvc.NewService(coreConfigSvc, inboundConfigSvc, outboundConfigSvc, dataDir, 5*time.Minute)

	// Inject process.Manager as the config writer so configsync uses the same
	// mutex-protected write path as LocalAgent.SyncConfig, avoiding race conditions.
	if processMgr != nil {
		configSyncSvc.SetConfigWriter(processMgr)
		// 本地节点写盘后重启核心：xray/sing-box 均不支持配置热加载（远端由 Agent 重启）
		configSyncSvc.SetLocalCoreRestarter(processMgr)
	}

	// Inject NodeServerRepository as the server lister so configsync can
	// discover all registered servers (local + remote) for multi-node sync.
	nodeServerRepoForSync := repository.NewNodeServerRepository(database)
	configSyncSvc.SetServerLister(nodeServerRepoForSync)

	// Inject serverRepo into inboundConfigSvc so that List queries for
	// mirror nodes resolve to the primary's inbound configs.
	inboundConfigSvc.SetServerRepo(nodeServerRepoForSync)

	// 存量 REALITY 入站：dest 是公网站点却留着 xver>0 的行，节点会完全连不通
	// （REALITY 把已认证连接也判 invalid）。落库口已拦截新增/编辑，这里幂等修正历史数据。
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if n, err := inboundConfigSvc.NormalizeRealityXverAll(ctx); err != nil {
			log.Printf("[router] normalize REALITY xver failed: %v", err)
		} else if n > 0 {
			log.Printf("[router] normalized REALITY xver for %d inbounds", n)
		}
	}()

	// Runtime config workflow (snapshot / dry-run / apply / rollback / disable-proxy)
	var runtimeApplyWriter runtimeapplySvc.ConfigWriter
	if processMgr != nil {
		runtimeApplyWriter = processMgr
	}
	runtimeApplySvcInst := runtimeapplySvc.NewService(database, dataDir, configSyncSvc, runtimeApplyWriter, nodeServerRepoForSync, sharedNodeMgr)

	// Initialize services
	authSvc := authService.NewService(userRepo, jwtSecret)
	// 让鉴权中间件能校验令牌版本（登出即吊销旧 token，M8）
	middleware.SetTokenVersionProvider(userRepo)
	// 一次性短时票据（M10）：SSE/下载这类无法自定义 Header 的场景用它替代 URL 里的长期 token
	middleware.InitTicketStore(60 * time.Second)
	userSvc := userService.NewService(userRepo)
	nodeSvc := nodeService.NewService(nodeRepo, sharedNodeMgr, subRepo, clientRepo, planTmplRepo)
	// 「实时连接」需要判断节点是否本机（sing-box clash_api 只在回环）。
	nodeSvc.SetNodeServerRepo(nodeServerRepoForSync)
	// 在线列表显示「连接的是哪个入口」：按账号名后缀反查入站。
	nodeSvc.SetInboundRepo(inboundConfigRepo)
	// 「实时连接」按运行中配置里的 clash_api 地址读取（用户可能改过端口）。
	nodeSvc.SetClashAPIAddr(func() string { return singboxClashAPIListen(dataDir) })
	nodeSvc.SetClashAPISecret(func() string { return singboxClashAPISecret(dataDir) })
	// 未开启 clash_api 时直接显示「关闭」，不再盲连默认 9090。
	nodeSvc.SetClashAPIEnabled(func() bool { return singboxClashAPIEnabled(dataDir) })
	svcSvc := svcService.NewService(svcRepo, endpointRepo)
	subSvc := subService.NewService(subRepo, accessLogRepo, rotationRepo, clientRepo, planSvcInst)
	certSvc := certService.NewService(certRepo, dataDir, "", "lets_encrypt")
	// 重签联动：把「证书内容模式」的入站/端点内嵌 PEM 同步为新内容（文件路径模式
	// 由重签分发更新节点文件，不经过这里）。
	certSvc.SetRenewedHook(func(ctx context.Context, certID int64, certPEM, keyPEM string) (int, error) {
		return repository.SyncEmbeddedCertContent(ctx, database, certID, certPEM, keyPEM)
	})
	// Initialize HTTP-01 challenge provider for ACME certificate issuance
	// This integrates with the Gin router to serve challenges at /.well-known/acme-challenge/
	http01Provider := cert.NewHTTP01Provider()
	certSvc.SetHTTP01Provider(http01Provider)
	// Sync cert content from DB to disk on startup
	certSvc.SyncCertsToDisk(nil)
	// 让节点回传的公网证书（Agent 本机 ACME 签的 ✓）落到本服务的落盘/落库逻辑里 ✓
	if sharedNodeMgr != nil {
		sharedNodeMgr.SetPublicCertSink(publicCertSinkAdapter{svc: certSvc})
	}
	binaryResolver := binariesSvc.NewResolver(dataDir)
	// 让配置校验跑真实核心二进制（sing-box check / xray -test）：
	// 面板拼装配置时写入未知字段（如 dns.servers[].address、route 规则的 strategy）
	// 在 sing-box 上会直接 FATAL，纯 JSON 语法检查发现不了。
	coreConfigSvc.SetBinaryValidator(binariesSvc.NewValidator(binaryResolver))
	// 按目标核心版本决定传输字段写 network 还是 method（xray 26.7.11 起才认 method，
	// 更旧的版本会静默忽略 method 并退化成裸 TCP）。
	coreconfigSvc.SetCoreVersionProvider(func(ctx context.Context, serverID int64, coreType string) string {
		if sharedNodeMgr != nil && !sharedNodeMgr.IsLocalServer(serverID) {
			_, bins, err := sharedNodeMgr.GetRemoteState(ctx, serverID)
			if err != nil {
				return ""
			}
			for _, b := range bins {
				if strings.EqualFold(b.GetCoreType(), coreType) {
					return b.GetVersion()
				}
			}
			return ""
		}
		return binaryResolver.Version(coreType)
	})
	systemSettingSvc := systemSvc.NewSettingService(systemSettingRepo, notifTmplRepo)
	// 存量明文敏感配置（SMTP 密码 / Telegram token / OAuth secret）统一 AES-256-GCM 加密落库，幂等
	if serr := systemSettingSvc.EncryptExistingSecrets(context.Background()); serr != nil {
		log.Printf("[router] encrypt existing secrets skipped: %v", serr)
	}

	// ── Start background schedulers with configurable intervals ──
	// All intervals are read from system_settings (scheduler.* prefix).
	// Defaults are used if settings are missing or invalid.
	schedCfg, _ := systemSettingSvc.GetSchedulerConfig(context.Background())
	// Trial plan auto-convert/expiry scheduler
	planSvcInst.StartTrialScheduler(context.Background(), time.Duration(schedCfg.TrialScanInterval)*time.Minute)
	// Pending downgrade auto-execution scheduler
	planSvcInst.StartDowngradeScheduler(context.Background(), time.Duration(schedCfg.DowngradeScanInterval)*time.Minute)

	geoRuleSvcInst := geoRuleSvc.NewService(ruleSourceRepo, geoRuleRepo, dataDir, systemSettingSvc)
	geoRuleSvcInst.SetTicketIssuer(middleware.TicketStore())

	// WAF Rule Store (unified nginx/caddy rules in database)
	wafRuleRepo := repository.NewWafRuleRepository(database)
	wafCfgRepo := repository.NewWafConfigRepository(database)
	wafDomainCfgRepo := repository.NewWafDomainConfigRepository(database)
	wafSvcInst := wafSvc.NewService(wafRuleRepo, wafCfgRepo, wafDomainCfgRepo, dataDir, systemSettingSvc)
	// 站点级 domain.json 补缺时按本机实际运行的代理取全局基线（键名以 NginxGuard 为准，
	// 值不能拿另一套引擎的全局配置顶，否则会静默改变站点限速/跳转行为）。
	wafSvcInst.SetProxyDetector(func(ctx context.Context, proxyType string) bool {
		mgr := proxyMgr
		if mgr == nil {
			return false
		}
		return mgr.DetectProxy(proxySvc.ProxyType(proxyType)).Status == "running"
	})
	// WAF GitHub 规则源定时同步调度器（sync_cron 此前只有 UI 落库没有执行器 ✗ → 已补）
	wafScheduler := wafSvc.NewScheduler(wafSvcInst)
	wafScheduler.Start()
	// Initialize from GitHub if table is empty (async, non-blocking)
	go func() {
		if err := wafSvcInst.EnsureInitialized(context.Background()); err != nil {
			log.Printf("WARNING: waf rule initialization failed: %v", err)
		} else {
			// Land rules to local disk
			if err := wafSvcInst.LandAllRules(context.Background()); err != nil {
				log.Printf("WARNING: waf rule land to disk failed: %v", err)
			}
			// 启动同步完成后把完整规则推给所有在线节点（含远程），
			// 避免远程节点在首次 24h 调度前没有规则。
			if err := wafSvcInst.SyncToAllNodesFromDB(context.Background()); err != nil {
				log.Printf("WARNING: waf rule push to nodes failed: %v", err)
			}
		}
	}()

	// Traffic sync service (periodically syncs traffic stats to DB)
	trafficSyncSvc := trafficsyncSvc.NewService(systemSettingSvc, inboundConfigSvc, 30*time.Second)
	// 核心未运行/未安装时不去探测其 stats API（避免每 30s 无效连接与日志刷屏）
	if processMgr != nil {
		trafficSyncSvc.SetCoreProbeGate(processMgr.IsCoreRunning)
	}
	geoRuleScheduler := geoRuleSvc.NewScheduler(ruleSourceRepo, geoRuleSvcInst)
	warpSvcInst := warpSvc.NewService(warpRepo)
	// MASQUE 设备注册后可直接生成 xray 出站（旧 WireGuard 路径不受影响）。
	warpSvcInst.SetOutboundRepository(outboundConfigRepo)
	// sing-box 的 WARP 是 wireguard endpoint（路由规则按 endpoint tag 引用）。
	warpSvcInst.SetEndpointRepository(repository.NewEndpointConfigRepository(database))
	rateLimitConfigRepo := repository.NewRateLimitConfigRepository(database)
	rateLimitSvcInst := rateLimitSvc.NewService(rateLimitConfigRepo)
	// 核心观测 IP 归户：邮箱/订阅 → 客户 → 限速参数（按节点下发，不再用订阅 HTTP IP）
	rateLimitSvcInst.SetObservedDeps(clientRepo, planTmplRepo)
	// 本地节点在线速率：trafficsync 每轮把核心计数器 reset 读成增量，
	// 在线视图直接复用这份增量（否则同一份计数器被清零后差分只剩 0）。
	trafficSyncSvc.SetUserDeltaSink(func(users []coredata.UserTraffic, window time.Duration) {
		if rateLimitSvcInst == nil || len(users) == 0 {
			return
		}
		deltas := make([]rateLimitSvc.LocalUserDelta, 0, len(users))
		for _, u := range users {
			deltas = append(deltas, rateLimitSvc.LocalUserDelta{
				Email:  u.Email,
				Up:     u.Uplink,
				Down:   u.Downlink,
				Window: int64(window / time.Second),
			})
		}
		rateLimitSvcInst.SetLocalUserDeltas(deltas)
	})
	dnsChannelSvc := certService.NewDNSChannelService(dnsChannelRepo)
	eabConfigSvc := certService.NewEABConfigService(eabConfigRepo)
	acmeEmailSvc := certService.NewACMEEmailService(acmeAccountRepo)
	notifier := systemSvc.NewNotifier(systemSettingSvc)
	backupSvcInst := backupService.NewService(backupRepo, dataDir, database)
	// Start the backup scheduler so scheduled backups and the retention policy
	// actually run (it was previously defined but never started).
	backupScheduler := backupService.NewBackupScheduler(backupSvcInst, time.Duration(schedCfg.BackupCheckInterval)*time.Minute)
	backupScheduler.Start()
	systemSvc.RegisterNotifier(notifier, repository.NewNotificationTemplateRepository(database))
	audit.Register(database)
	proxySiteRepo := repository.NewProxySiteRepository(database)
	caddySiteRepo := repository.NewCaddySiteRepository(database)
	nginxSiteRepo := repository.NewNginxSiteRepository(database)
	proxyMgr = proxySvc.NewManager(dataDir, proxySiteRepo, systemSettingRepo)
	proxyMgr.SetCrashLogRepo(repository.NewCrashLogRepository(database))
	// 开机自启只能启动一个代理（caddy/nginx 共用 80/443）：按「已启用站点数」判断
	// 谁才是真正配置过的，避免空代理抢端口导致整站代理失联。
	proxyMgr.SetSiteCountFunc(func(ctx context.Context, proxyType string) (int, error) {
		switch proxyType {
		case "caddy":
			sites, err := caddySiteRepo.ListEnabled(ctx, 1)
			return len(sites), err
		case "nginx":
			sites, err := nginxSiteRepo.ListEnabled(ctx, 1)
			return len(sites), err
		}
		return 0, nil
	})
	caddyMgr := proxySvc.NewCaddyManager(dataDir, caddySiteRepo, systemSettingRepo)
	nginxMgr := proxySvc.NewNginxManager(dataDir, nginxSiteRepo, systemSettingRepo)
	// 双证书 ✓：生成器要按域名收集同域名的多张证书（ECC + RSA ✓）
	caddyMgr.SetCertificateRepo(certRepo)
	nginxMgr.SetCertificateRepo(certRepo)
	// REALITY 入站的 serverNames 自动派生为 SNI 转发规则（不落库，显式站点优先）：
	// 改 serverNames 后不必再去「代理」页手工补齐每条 SNI 映射。
	caddyMgr.SetInboundConfigRepo(inboundConfigRepo)
	nginxMgr.SetInboundConfigRepo(inboundConfigRepo)
	// nginx 能力探测：Agent 上报 ProxyInfo.capabilities（解析 `nginx -V`）。
	// 带 stream_pp_var 补丁的 nginx 才能按 SNI 分别发送 PROXY Protocol，
	// 从而让 sing-box 的 REALITY 入站也能映射到同一个 443。
	nginxMgr.SetNginxCapabilityFunc(func(ctx context.Context, serverID int64) ([]string, error) {
		if sharedNodeMgr == nil {
			return nil, fmt.Errorf("node manager not configured")
		}
		resp, err := sharedNodeMgr.GetProxyStatus(ctx, serverID)
		if err != nil {
			return nil, err
		}
		for _, p := range resp.Proxies {
			if p.Type == "nginx" && p.Installed {
				return p.Capabilities, nil
			}
		}
		return nil, nil
	})

	// 节点归属由 handler 按请求把 serverID 传给 manager（manager 不再保存共享状态），
	// 避免并发访问不同节点时状态互相覆盖。

	// 转发站点（面板/门户/订阅）创建时生成站点级 WAF 配置：
	//   - 面板 panel_forward：域名级 URL 白名单（放行会被 WAF 误判的管理 API）
	//   - 门户/订阅 portal_forward/subscription_forward：独立的域名规则目录
	//     （继承全局规则，可做站点级覆盖，互不影响其它站点）
	// 启动时为**既有**站点补建（幂等）；新建站点由 nginx/caddy handler 在创建时触发。
	provisionForwardWAF := func(ctx context.Context, serverID int64, template, domain string) {
		switch template {
		case "panel_forward":
			if err := wafSvcInst.EnsurePanelForwardWhitelist(ctx, serverID, domain); err != nil {
				log.Printf("[WAF] provision panel-forward whitelist for %s failed: %v", domain, err)
			}
		case "portal_forward", "subscription_forward":
			if err := wafSvcInst.EnsureForwardDomainConfig(ctx, serverID, domain); err != nil {
				log.Printf("[WAF] provision %s domain config for %s failed: %v", template, domain, err)
			}
		}
	}
	func() {
		type fwdSite struct{ template, domain string }
		seen := make(map[string]bool)
		var fwds []fwdSite
		collect := func(template, domain string) {
			switch template {
			case "panel_forward", "portal_forward", "subscription_forward":
			default:
				return
			}
			key := template + "|" + domain
			if seen[key] {
				return
			}
			seen[key] = true
			fwds = append(fwds, fwdSite{template, domain})
		}
		if sites, err := nginxSiteRepo.List(context.Background(), 1); err == nil {
			for _, st := range sites {
				collect(st.Template, st.Domain)
			}
		}
		if sites, err := caddySiteRepo.List(context.Background(), 1); err == nil {
			for _, st := range sites {
				collect(st.Template, st.Domain)
			}
		}
		for _, f := range fwds {
			provisionForwardWAF(context.Background(), 1, f.template, f.domain)
		}
	}()

	// 安装/更新 nginx 或 caddy 后：先补齐规则（缺失则自动下载），再把规则与
	// 配置重新落地，避免 tar.gz 覆盖 config.lua 或规则文件还没下载。
	proxyMgr.SetOnProxyInstalled(func(ctx context.Context, proxyType string) {
		if proxyType != "nginx" && proxyType != "caddy" {
			return
		}
		if err := wafSvcInst.EnsureInitialized(ctx); err != nil {
			log.Printf("[WAF] post-install ensure rules failed: %v", err)
		}
		if err := wafSvcInst.LandRulesForServer(ctx, 1); err != nil {
			log.Printf("[WAF] post-install re-sync failed: %v", err)
		}
	})

	// Log management
	logPolicyRepo := repository.NewLogRotationPolicyRepository(database)
	logJobRepo := repository.NewLogRotationJobRepository(database)
	proxyBrokerAdapter := &logManageSvc.ProxyBrokerAdapter{
		GetBrokerFn: func(proxyType string) *logManageSvc.LogBrokerWrapper {
			broker := proxyMgr.GetLogBroker(proxySvc.ProxyType(proxyType))
			if broker == nil {
				return nil
			}
			return &logManageSvc.LogBrokerWrapper{
				SnapshotFn:  broker.Snapshot,
				SubscribeFn: broker.Subscribe,
			}
		},
	}
	logManageSvc := logManageSvc.NewService(logPolicyRepo, logJobRepo, systemSettingRepo, caddySiteRepo, dataDir, proxyBrokerAdapter)

	// Filter discovery by real process state: don't offer logs of uninstalled/
	// stopped cores or proxies (they have no live log output).
	logManageSvc.SetProcessAvailability(&logProcessAvailability{procMgr: processMgr, proxyMgr: proxyMgr})

	// Wire log mode provider so process.Manager knows the log output mode for each core
	processMgr.SetLogModeProvider(logManageSvc)

	// Wire core log broker provider so logmanage can read core process stdout
	logManageSvc.SetCoreLogBrokerProvider(&coreLogBrokerAdapter{processMgr: processMgr})

	// Wire client log packaging dependencies (for subscription user log access)
	clientLogPkgRepo := repository.NewClientLogPackageRepository(database)
	if sharedNodeMgr != nil {
		logManageSvc.InitClientLogDeps(clientLogPkgRepo, clientRepo, planSvcInst, inboundConfigRepo, sharedNodeMgr)
	} else {
		logManageSvc.InitClientLogDeps(clientLogPkgRepo, clientRepo, planSvcInst, inboundConfigRepo, nil)
	}

	// Wire log mode provider to configsync so generated configs include correct log section
	configSyncSvc.SetLogModeProvider(logManageSvc)
	// Wire server repo so configsync can detect mirror nodes and use primary's data
	configSyncSvc.SetServerRepo(nodeServerRepoForSync)

	// 注入链式代理生成器到 configsync（设计文档 §6.3 / §13.2）：入口选出口生成的
	// chain-* outbounds / 路由规则 / balancers / observatory 通过 PrepareFullConfig
	// 合并进每个节点（本地 + 远程）的最终配置。
	chainLinkGen := agent.NewChainLinkGenerator(
		repository.NewChainLinkRepository(database),
		nodeServerRepoForSync,
		extNodeRepo,
	)
	// 链式出口"使用出口节点上已有的入站"这条路径需要读入站配置（协议/端口/传输/凭据）。
	chainLinkGen.SetInboundRepo(repository.NewInboundConfigRepository(database))
	// 外部出口引用的是 external_node_servers.id（注册成虚拟节点的外部节点）→
	// 生成器需要由它跳到 external_nodes 才能拿到协议/地址/凭据（见 buildExternalOutbound）。
	chainLinkGen.SetExtServerRepo(repository.NewExternalNodeServerRepository(database))
	configSyncSvc.SetChainLinkProvider(chainLinkGen)

	// 注入 endpoint provider：让 sing-box 的 WireGuard/Tailscale/OpenConnect/OpenVPN
	// 端点（endpoint_configs 表）真正进入运行时配置的顶层 endpoints[]。
	configSyncSvc.SetEndpointProvider(endpointConfigSvc)

	// Wire core config section getter so logmanage can derive output mode from
	// the actual xray/singbox log section (syncs with protocol center changes)
	logManageSvc.SetCoreConfigSectionGetter(coreConfigSvc)

	// Wire config generators so auto-start uses the new separated managers
	// 兜底生成器只服务本地面板（serverID=1）。
	proxyMgr.SetCaddyConfigGen(func(ctx context.Context) (string, error) {
		return caddyMgr.GenerateConfig(ctx, 1)
	})
	proxyMgr.SetNginxConfigGen(func(ctx context.Context) (string, error) {
		return nginxMgr.GenerateConfig(ctx, 1)
	})

	// Seed default geo rules for local node (server_id=1)
	geoRuleSvcInst.SeedDefaults(nil, 1)

	// Auto-download missing binaries and rules on startup (async, non-blocking).
	// After a backup restore (database-only backup), binaries and rules are
	// absent from disk. This ensures they are re-downloaded automatically so
	// the system can resume normal operation without manual intervention.
	go func() {
		ctx := context.Background()

		// --- 1. Auto-download missing core binaries ---
		// Only download cores that have auto_start=true in inbound_services.
		// Cores that are configured but not enabled don't need their binary on disk.
		startupInstaller := binariesSvc.NewInstaller(dataDir, binaryResolver, systemSettingSvc)
		if processMgr != nil {
			startupInstaller.SetProcessController(processMgr)
		}

		var neededCores []string
		database.Table("inbound_services").
			Joins("JOIN process_guardians ON process_guardians.service_id = inbound_services.id").
			Where("process_guardians.auto_start = ? AND process_guardians.manually_stopped = ?", true, false).
			Distinct("inbound_services.core_type").
			Pluck("inbound_services.core_type", &neededCores)

		installed := binaryResolver.ListInstalled()
		installedMap := make(map[string]bool)
		for _, b := range installed {
			if b.Installed {
				installedMap[b.CoreType] = true
			}
		}

		for _, ct := range neededCores {
			if installedMap[ct] {
				continue
			}
			log.Printf("[startup] auto-downloading missing binary: %s", ct)
			info, err := startupInstaller.InstallForPlatform(ctx, ct, "", "", "", runtime.GOOS, runtime.GOARCH)
			if err != nil {
				log.Printf("[startup] failed to download %s: %v", ct, err)
			} else {
				log.Printf("[startup] successfully downloaded %s (version: %s)", ct, info.Version)
			}
		}

		// --- 2. Auto-download missing proxy binaries (Caddy/Nginx) ---
		// If a proxy has auto_start enabled but its binary is not on disk
		// (e.g. after a database-only restore), download it automatically.
		for _, pt := range []proxySvc.ProxyType{proxySvc.ProxyCaddy, proxySvc.ProxyNginx} {
			info := proxyMgr.DetectProxy(pt)
			if info.Installed {
				continue
			}
			autoStart, _, _ := proxyMgr.GetProxyGuardianSettings(ctx, pt)
			if !autoStart {
				continue
			}
			log.Printf("[startup] auto-downloading missing proxy binary: %s", pt)
			if err := proxyMgr.InstallProxy(ctx, pt); err != nil {
				log.Printf("[startup] failed to download %s: %v", pt, err)
			} else {
				log.Printf("[startup] successfully downloaded %s", pt)
			}
		}

		// --- 2.5 落地首次启动初始化的安装请求（核心 / 代理）---
		// 向导只收集并落库；这里在正式启动后异步安装/启动，失败可重试（不清除标记）。
		if raw, gerr := systemSettingSvc.GetByKey(ctx, bootstrapSvc.PendingApplyKey); gerr == nil && strings.TrimSpace(raw) != "" {
			if p := bootstrapSvc.LoadPendingApply(raw); p != nil {
				ok := true
				if p.ProxyType == "nginx" || p.ProxyType == "caddy" {
					pt := proxySvc.ProxyType(p.ProxyType)
					_ = proxyMgr.SetProxyGuardianSettings(ctx, pt, true, true, 5)
					if !proxyMgr.DetectProxy(pt).Installed {
						log.Printf("[startup] first-boot: installing proxy binary %s", pt)
						if err := proxyMgr.InstallProxy(ctx, pt); err != nil {
							log.Printf("[startup] first-boot: install proxy %s failed: %v", pt, err)
							ok = false
						}
					}
					if proxyMgr.DetectProxy(pt).Installed {
						if err := proxyMgr.StartProxy(ctx, pt); err != nil {
							log.Printf("[startup] first-boot: start proxy %s failed: %v", pt, err)
							ok = false
						}
					}
				}
				for _, ct := range p.Cores {
					if installedMap[ct] {
						continue
					}
					log.Printf("[startup] first-boot: installing core %s", ct)
					if info, err := startupInstaller.InstallForPlatform(ctx, ct, "", "", "", runtime.GOOS, runtime.GOARCH); err != nil {
						log.Printf("[startup] first-boot: install core %s failed: %v", ct, err)
						ok = false
					} else {
						log.Printf("[startup] first-boot: installed core %s (version %s)", ct, info.Version)
					}
				}
				if ok {
					if err := systemSettingSvc.SetByKey(ctx, bootstrapSvc.PendingApplyKey, ""); err != nil {
						log.Printf("[startup] first-boot: clear pending apply failed: %v", err)
					}
				}
			}
		}

		// --- 3. Auto-download missing geo rule files ---
		// 只补「库里仍有记录、磁盘缺失」的文件，**不触发整源同步**：
		// 旧实现发现任意文件缺失就 StartSyncAllByServer(1)，会把用户关掉
		// 定时开关的源也重下一遍，还会把已删除的地区规则复活。
		if n := geoRuleSvcInst.RepairMissingFiles(ctx, 1); n > 0 {
			log.Printf("[startup] repaired %d missing geo rule files", n)
		}
	}()

	// Subscription format service
	subfmtSvcInst := subfmtSvc.NewService(subfmtRepo, subfmtRuleRepo)
	subfmtSvcInst.SeedDefaults(context.Background())

	// Subscription endpoint service
	subendSvcInst := subendSvc.NewService(subendRepo, caddySiteRepo, nginxSiteRepo, func(ctx context.Context, proxyType string) bool {
		info := proxyMgr.DetectProxy(proxySvc.ProxyType(proxyType))
		return info.Status == "running"
	}, "8080", func(proxyType string) {
		if proxyType == "nginx" {
			proxyMgr.ReloadProxy(context.Background(), proxySvc.ProxyNginx)
		} else {
			proxyMgr.ReloadProxy(context.Background(), proxySvc.ProxyCaddy)
		}
	})

	// Client service
	inboundMgr := clientSvc.NewInboundManager(inboundConfigRepo)
	inboundMgr.SetServerRepo(nodeServerRepoForSync)
	clientSvcInst := clientSvc.NewService(clientRepo, planSvcInst, subRepo, inboundConfigRepo, inboundMgr)

	// Inject client service into plan service for account synchronization
	// when new nodes are added to a plan's node group.
	planSvcInst.SetAccountSyncer(clientSvcInst)
	// Inject subscription repo so Renew/Upgrade can update the subscriptions table.
	planSvcInst.SetSubscriptionRepo(subRepo)
	// Inject user syncer so Renew/Upgrade push updated client config to all nodes.
	if sharedUserSyncer != nil {
		planSvcInst.SetUserSyncer(sharedUserSyncer)
	}
	// Inject setting store so plan service can read currency.default from DB.
	planSvcInst.SetSettingStore(systemSettingRepo)

	// 永久规格对账：规格改成「永久有效」后，历史客户/订阅仍带旧的 expires_at
	// （订阅头显示到期时间，过期任务还会停掉账号）。启动时做一次幂等对账。
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if n, err := planSvcInst.ReconcilePermanentExpiry(ctx); err != nil {
			log.Printf("[plan] reconcile permanent expiry on startup failed: %v", err)
		} else if n > 0 {
			log.Printf("[plan] startup reconcile: cleared expiry for %d permanent-plan clients", n)
		}
	}()

	// Mihomo service
	mihomoConfigRepo := repository.NewMihomoConfigRepository(database)
	mihomoGeneralRepo := repository.NewMihomoGeneralRepository(database)
	mihomoDNSRepo := repository.NewMihomoDNSRepository(database)
	mihomoHostRepo := repository.NewMihomoHostRepository(database)
	mihomoTunnelRepo := repository.NewMihomoTunnelRepository(database)
	mihomoSnifferRepo := repository.NewMihomoSnifferRepository(database)
	mihomoExtCtrlRepo := repository.NewMihomoExternalControllerRepository(database)
	mihomoTLSRepo := repository.NewMihomoTLSRepository(database)
	mihomoTunRepo := repository.NewMihomoTunRepository(database)
	mihomoProxyGroupRepo := repository.NewMihomoProxyGroupRepository(database)
	mihomoRuleProviderRepo := repository.NewMihomoRuleProviderRepository(database)
	mihomoRuleRepo := repository.NewMihomoRuleRepository(database)
	mihomoOutboundRepo := repository.NewMihomoSpecialOutboundRepository(database)
	mihomoSvcInst := mihomoSvc.NewService(
		mihomoConfigRepo, mihomoGeneralRepo, mihomoDNSRepo, mihomoHostRepo,
		mihomoTunnelRepo, mihomoSnifferRepo, mihomoExtCtrlRepo, mihomoTLSRepo,
		mihomoTunRepo, mihomoProxyGroupRepo, mihomoRuleProviderRepo, mihomoRuleRepo, mihomoOutboundRepo,
	)

	// Client auth service
	clientauthSvcInst := clientauthSvc.NewService(clientRepo, planTmplRepo, subRepo, systemSettingSvc, jwtSecret)

	// Start rule sync scheduler
	geoRuleScheduler.Start()

	// Initialize handlers
	// 2FA（TOTP）服务：登录两步验证 + 绑定/关闭/恢复码管理。
	twoFASvc := twofaSvc.NewService(userRepo, repository.NewRecoveryCodeRepository(database), "CoreFusion Panel")
	authH := authHandler.NewHandler(authSvc, twoFASvc)
	twofaH := twofaHandler.NewHandler(twoFASvc, authSvc)
	// Passkey（WebAuthn 通行密钥）：注册/登录/白名单管理。
	// RP 显示名用面板品牌名，浏览器授权弹窗展示给用户。
	passkeyH := passkeyHandler.NewHandler(
		passkeySvc.NewService(userRepo, repository.NewWebAuthnCredentialRepository(database), systemSettingRepo, "CoreFusion Panel"),
		authSvc,
	)
	userH := usersHandler.NewHandler(userSvc)
	nodeH := nodesHandler.NewHandler(nodeSvc)
	svcH := servicesHandler.NewHandler(svcSvc)
	subH := subsHandler.NewHandler(subSvc)
	subendH := subendHandler.NewHandler(subendSvcInst)
	cfIPEntryRepo := repository.NewCFIPEntryRepository(database)
	extSrcRepo := repository.NewExternalNodeSourceRepository(database)

	planH := planHandler.NewHandler(planSvcInst)

	publicSubH := subsHandler.NewPublicHandler(subRepo, inboundConfigRepo, shareDomainRepo, cfIPEntryRepo, clientRepo, planSvcInst, extNodeRepo, mihomoConfigRepo, mihomoRuleRepo, systemSettingRepo, accessLogRepo)
	// 订阅被限流（429）也落一条访问日志：429 在 handler 之前返回，
	// 不带这个钩子的话管理端「订阅访问日志」看不到限流记录。
	middleware.SetSubscribeDeniedRecorder(publicSubH.RecordDeniedAccess)
	publicSubH.SetRateLimitPusher(rateLimitSvcInst, nodeServerRepoForSync)
	publicSubH.SetServerMetricRepo(repository.NewServerMetricRepository(database))
	if tracker := initNetworkTrafficAccounting(subRepo, clientRepo, inboundConfigRepo); tracker != nil {
		publicSubH.SetNetworkTracker(tracker)
	}
	clientH := clientHandler.NewHandler(clientSvcInst)
	// 删除客户时**级联清理余额/流水** ✓（不清理会变孤儿 ✗ → 新号撞同 ID 继承旧余额 ✗）
	clientSvcInst.SetBalanceCleaner(struct {
		*repository.ClientBalanceRepository
		*repository.BalanceTransactionRepository
	}{
		ClientBalanceRepository:      repository.NewClientBalanceRepository(database),
		BalanceTransactionRepository: repository.NewBalanceTransactionRepository(database),
	})
	clientauthH := clientauthHandler.NewHandler(clientauthSvcInst)
	clientauthH.SetRateLimitPusher(rateLimitSvcInst, nodeServerRepoForSync, clientRepo, planTmplRepo)
	commerceSvcInst := clientauthSvc.NewCommerceService(
		database, planTmplRepo,
		repository.NewPlanVariantRepository(database),
		repository.NewPlanOrderRepository(database),
		repository.NewPromotionRepository(database),
		clientRepo, subRepo,
		repository.NewChargeSiteRepository(database),
		repository.NewChargeOrderRepository(database),
		repository.NewChargeCardRepository(database),
		repository.NewClientBalanceRepository(database),
		repository.NewBalanceTransactionRepository(database),
		systemSettingSvc, jwtSecret,
	)
	commerceH := clientauthHandler.NewCommerceHandler(commerceSvcInst)

	// Start callback retry scheduler
	commerceSvcInst.StartRetryScheduler(time.Duration(schedCfg.CallbackRetryInterval) * time.Minute)

	// v3.2: Start processing recovery scheduler
	// Recovers stuck processing orders, cleans up nonces (24h) and expired secrets (7d)
	commerceSvcInst.StartProcessingRecovery(time.Duration(schedCfg.ProcessingRecoveryInterval) * time.Minute)

	// Start expired order cleanup scheduler
	commerceSvcInst.StartCleanupScheduler(time.Duration(schedCfg.OrderCleanupInterval) * time.Minute)

	// 周期性配额重置（订阅 quota_reset_cycle=monthly 且 next_reset_at 到期）：
	// 每小时巡检一次，复用 ResetUsage 同时清零节点侧计数。
	subSvc.StartQuotaResetScheduler(time.Hour)

	// P1-P3 extended services
	referralSvcInst := clientauthSvc.NewReferralService(
		database, repository.NewReferralCodeRepository(database),
		repository.NewReferralRecordRepository(database),
		repository.NewReferralWithdrawalRepository(database),
		repository.NewClientBalanceRepository(database),
		repository.NewBalanceTransactionRepository(database),
		clientRepo, systemSettingSvc,
	)
	ticketSvcInst := clientauthSvc.NewTicketService(
		repository.NewTicketRepository(database),
		repository.NewTicketMessageRepository(database),
		clientRepo,
	)
	giftSvcInst := clientauthSvc.NewGiftService(
		repository.NewClientGiftRepository(database),
		clientRepo, subRepo, database,
	)
	articleSvcInst := clientauthSvc.NewArticleService(
		repository.NewArticleRepository(database),
	)
	sharedAcctSvcInst := clientauthSvc.NewSharedAccountService(
		repository.NewSharedAccountRepository(database),
		repository.NewSharedAccountRepairLogRepository(database),
		clientRepo,
	)
	ipWhitelistSvcInst := clientauthSvc.NewIPWhitelistService(
		repository.NewIPWhitelistEntryRepository(database),
		clientRepo,
	)
	selfUnbanSvcInst := clientauthSvc.NewSelfUnbanService(
		repository.NewClientSelfUnbanLogRepository(database),
		clientRepo, systemSettingSvc,
	)
	// 自助解封补全：解封前校验订阅状态；解封后向核心重新下发凭据恢复流量；
	// 登录侧据此对"超流自动封禁"账号放行受限解封分支。
	selfUnbanSvcInst.SetSubRepo(subRepo)
	if sharedUserSyncer != nil {
		selfUnbanSvcInst.SetUserSyncer(sharedUserSyncer)
	}
	clientauthSvcInst.SetSelfUnbanChecker(selfUnbanSvcInst.CanSelfUnban)
	subResetSvcInst := clientauthSvc.NewSubscriptionResetService(subRepo, clientRepo)
	subEndpointRepo := repository.NewSubscriptionEndpointRepository(database)
	publicSubH.SetSubEndpointRepo(subEndpointRepo)
	shortLinkSvcInst := shortlinkSvc.NewService(
		repository.NewSubscriptionShortLinkRepository(database),
		subRepo,
		mihomoConfigRepo,
		repository.NewSubscriptionFormatRepository(database),
		clientRepo,
		subEndpointRepo,
		systemSettingRepo,
	)
	shortLinkSvcInst.SetRevocationRepository(repository.NewSubscriptionShortLinkRevocationRepository(database))
	publicSubH.SetShortLinkService(shortLinkSvcInst)
	subSvc.SetShortLinkHook(shortLinkSvcInst)
	clientauthSvcInst.SetShortLinkService(shortLinkSvcInst)
	shortLinkH := subsHandler.NewShortLinkHandler(subSvc, shortLinkSvcInst)
	clientExtH := clientextHandler.NewHandler(
		referralSvcInst, ticketSvcInst, giftSvcInst, articleSvcInst,
		sharedAcctSvcInst, ipWhitelistSvcInst, selfUnbanSvcInst, subResetSvcInst,
		clientRepo, publicSubH, database,
	)

	// Set balance repo on clientauth service for /me extension
	clientauthSvcInst.SetBalanceRepo(repository.NewClientBalanceRepository(database))

	// P1: 注入 ReferralService — 注册时自动绑定邀请关系 + 套餐激活时触发返利
	clientauthSvcInst.SetReferralService(referralSvcInst)
	commerceSvcInst.SetReferralService(referralSvcInst)

	// 注入 UserSyncer — 退款过期后从节点移除用户凭证
	if sharedUserSyncer != nil {
		commerceSvcInst.SetUserSyncer(sharedUserSyncer)
	}

	// 注入 AccountSyncer — 套餐激活后复用 plan.Service.SyncAccountsForTemplate
	// 为客户端在所有入站创建账号（生成 UUID/Password → 写 config_json → xray gRPC 热添加）
	commerceSvcInst.SetAccountSyncer(planSvcInst)
	sharedAccountSyncer = planSvcInst // 供 NewPortalEngine 使用

	mihomoH := mihomoHandler.NewHandler(mihomoSvcInst)
	certH := certsHandler.NewHandler(certSvc)
	// 证书列表展示"签发节点" ✓：把 issuer_node_id 翻译成节点名 ✓（光秃秃的数字看不出是谁签的 ✗）
	certH.SetNodeNameResolver(repository.NewNodeServerRepository(database))
	// 证书页"选节点签发"：面板在 SNAT 后面时，公网证书只能由节点在本机签 ✓
	if sharedNodeMgr != nil {
		certH.SetNodeIssuer(sharedNodeMgr)
		// IP 证书的"自动获取"必须按**选定节点**探测 ✓：面板自己（尤其配了代理时）
		// 出网看到的是面板/代理的出口 IP ✗，写进远程节点证书就是废证书 ✗。
		certH.SetNodeIPDetector(sharedNodeMgr)
	}
	// 邮箱/CA 归**面板** ✓（`acme_account_configs` 里的 ACME 账号 ✓）→ 必须接线 ✗，
	// 否则节点侧签发会因"没有邮箱"而失败 ✓（真机踩到过：面板日志明确写了
	// `panel did not supply an ACME account email` ✓）。
	if dnsChannelSvc != nil {
		// DNS 通道 → dns-01 提供者配置 ✓（凭据在通道里 ✓，按 ID 解析 ✓）
		certH.SetDNSChannelResolver(dnsChannelSvc)
		// ⚠ 同一个解析器也必须给**证书服务** ✗：续期时服务要按库里记的 `dns_channel_id`
		// **自己**还原凭据 ✓（前端续期不带任何参数 ✓）。
		// 只接给 handler 的话，续期就还是拿不到 DNS 凭据 → 又退化成 http-01 ✗（真机 bug ✓）。
		certSvc.SetDNSChannelResolver(dnsChannelSvc)
	}
	if eabConfigSvc != nil {
		// EAB 独立配置 → 签发时按 eab_config_id 解析出 CA + EAB ✓（不用手填 ✗）
		certH.SetEABConfigResolver(eabConfigAdapter{svc: eabConfigSvc})
	}
	// 面板本机的 ACME 默认邮箱 ✓ —— 否则注册时"没有联系邮箱" ✗（Google 直接拒 ✓）
	if acmeEmailSvc != nil {
		if def, derr := acmeEmailSvc.GetDefault(context.Background()); derr == nil && def != nil {
			certSvc.SetDefaultACMEEmail(def.Email)
			log.Printf("[router] panel ACME default email = %s", def.Email)
		}
	}
	// 节点续期也要能"首次自动注册" ✓ → 把 CA → (邮箱, EAB) 的能力注入给节点管理器 ✓
	if sharedNodeMgr != nil {
		sharedNodeMgr.SetPublicCertIssuanceEnv(publicCertEnvAdapter{acmeSvc: acmeEmailSvc, eabSvc: eabConfigSvc})
	}
	if acmeEmailSvc != nil {
		certH.SetACMEEmailResolver(acmeEmailAdapter{svc: acmeEmailSvc})
		if sharedNodeMgr != nil {
			// 自动续期走的是 manager 的 IssuePublicCert ✓，同样要能解析默认账号邮箱 ✓
			sharedNodeMgr.SetACMEAccountResolver(acmeEmailAdapter{svc: acmeEmailSvc})
		}
	}
	// 面板**本机**签的证书（issuer_node_id<=0、未绑远程节点 ✓）也纳入自动续期 ✓：
	// 续期器在 main 里就启动了，这里（证书服务已接好 DNS 通道/邮箱之后 ✓）把
	// "面板本机续期"能力补挂上去，并立即补跑一轮 ✓。
	// 否则 IP 短时证书（LE 约 6 天 ✓）只能手动点续期，一忘就过期 ✗
	//（真机：2026-11-12 到期的面板 IP 证书一直没续 ✓）。
	if sharedNodeMgr != nil && certSvc != nil {
		sharedNodeMgr.SetPanelCertRenewer(certSvc)
	}
	// Reuse processMgr if injected from main.go (shared with LocalAgent),
	// otherwise create a new one.
	if processMgr == nil {
		processMgr = process.NewManager(dataDir, svcRepo, guardianRepo, crashLogRepo, binaryResolver)
	}

	// Set config generator: reads from core_configs and writes merged config file
	// Uses the shared PrepareFullConfig function to ensure all nodes (local + remote)
	// get identical config generation logic: cleanEmpty, strip _disabled, filter
	// disabled routing rules, API inbound/routing, inbounds/outbounds merge.
	processMgr.SetConfigGenerator(func(ctx context.Context, coreType string, configPath string) error {
		fullConfig, err := coreConfigSvc.GetFull(ctx, 1, coreType)
		if err != nil {
			return err
		}

		// 注入链式代理生成器（§5/§6）：使入口选出口生成的 outbounds/rules/balancers
		// 在 PrepareFullConfig 时合并进最终 xray 配置（复用上面为 configsync 构建的实例）。
		data, err := coreconfigSvc.PrepareFullConfig(coreconfigSvc.PrepareFullConfigOptions{
			Ctx:               ctx,
			ServerID:          1,
			CoreType:          coreType,
			FullConfig:        fullConfig,
			InboundProvider:   inboundConfigSvc,
			OutboundProvider:  outboundConfigSvc,
			EndpointProvider:  endpointConfigSvc,
			ChainLinkProvider: chainLinkGen,
		})
		if err != nil {
			return err
		}

		return os.WriteFile(configPath, data, 0640)
	})
	processH := servicesHandler.NewProcessHandler(processMgr, svcRepo, crashLogRepo, dataDir)
	processH.SetNodeServerRepo(repository.NewNodeServerRepository(database))
	metricsH := metricsHandler.NewHandler(database)
	// 核心服务状态用实时状态（本机进程表 + 远端 Agent 心跳缓存），并且只统计
	// 已安装的核心；不再按库里 process_status 统计（该列远端节点恒为空）。
	metricsH.SetCoreServiceCounter(processH)
	securityH := securityHandler.NewHandler(database)
	backupsH := backupsHandler.NewHandler(database, dataDir, backupSvcInst)
	systemH := systemHandler.NewHandler(database, systemSettingSvc, dataDir, version)
	proxyH := systemHandler.NewProxyHandler(proxyMgr, caddyMgr, nginxMgr)
	caddyH := systemHandler.NewCaddyHandler(caddyMgr, proxyMgr)
	nginxH := systemHandler.NewNginxHandler(nginxMgr, proxyMgr)
	// 节点安全体检：Agent 只读 facts → 面板规则引擎 → 最新结果落库。
	var checkupFetcher nodecheckupSvc.FactsFetcher
	if sharedNodeMgr != nil {
		checkupFetcher = sharedNodeMgr
	}
	nodeCheckupSvcInst := nodecheckupSvc.NewService(checkupFetcher, systemSettingSvc, repository.NewNodeCheckupRepository(database))
	nodeCheckupSvcInst.SetServerIDLister(nodeServerRepoForSync.ListAllServerIDs)
	nodeCheckupSvcInst.StartScheduler(context.Background())
	nodeCheckupH := systemHandler.NewNodeCheckupHandler(nodeCheckupSvcInst)
	geoRuleH := geoRuleHandler.NewHandler(geoRuleSvcInst, geoRuleScheduler)
	wafH := wafHandler.NewHandler(wafSvcInst)
	wafH.SetScheduler(wafScheduler)
	// 面板转发站点启用站点级 WAF 时，自动补面板管理接口白名单。
	wafH.SetPanelForwardChecker(func(ctx context.Context, serverID int64, domain string) bool {
		return panelForwardDomainExists(ctx, caddySiteRepo, nginxSiteRepo, serverID, domain)
	})
	// 转发站点（面板/门户/订阅）创建时生成站点级 WAF 配置（见上方 provisionForwardWAF 定义）。
	caddyH.SetWAFProvisioner(provisionForwardWAF)
	nginxH.SetWAFProvisioner(provisionForwardWAF)
	if sharedNodeMgr != nil {
		geoRuleSvcInst.SetNodeOperator(sharedNodeMgr)
		geoRuleSvcInst.SetNodeLister(nodeServerRepoForSync)
		wafSvcInst.SetSyncer(&wafNodeSyncerAdapter{mgr: sharedNodeMgr})
		// Inject RemoteSyncer so configsync can push configs to remote Agents.
		configSyncSvc.SetRemoteSyncer(sharedNodeMgr)
		// Wire rate limit service so PushIPAssociation can reach remote Agents.
		rateLimitSvcInst.SetNodeOperator(sharedNodeMgr)
		// 远端节点：Agent 上报的 ONLINE_USERS 里就是核心观测到的真实连接 IP，
		// 直接按节点驱动限速关联（订阅 IP 不再参与）。
		sharedNodeMgr.SetOnlineUsersHook(func(serverID int64, users []*agentpb.OnlineUserEntry) {
			observed := rateLimitSvc.ObservedUsersFromProto(users)
			if len(observed) == 0 {
				return
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				rateLimitSvcInst.HandleObservedUsers(ctx, serverID, observed)
			}()
		})
	}
	// 本地节点没有独立 Agent 进程：面板自己轮询 xray GetUsersStats。
	// 远程节点由上面的 ONLINE_USERS 钩子驱动，两者同一套归户/下发逻辑。
	if locals, err := nodeServerRepoForSync.ListLocal(context.Background()); err == nil && len(locals) > 0 {
		localServerID := locals[0].ID
		statsGetter := func(ctx context.Context, key string) (string, error) {
			return systemSettingSvc.GetByKey(ctx, key)
		}
		// 本地节点的「在线订阅人 / 在线用户」：没有 Agent 心跳，必须由面板自己
		// 把观测结果写进在线快照（远端节点走 Agent 的 ONLINE_USERS）。
		if sharedNodeMgr != nil {
			rateLimitSvcInst.SetOnlineUsersSink(sharedNodeMgr.UpdateOnlineUsersSnapshot)
		}
		obs := rateLimitSvcInst.StartLocalObserver(
			localServerID,
			15*time.Second,
			func(ctx context.Context) string {
				return coredata.ResolveStatsAddr(ctx, coredata.StatsAddrDeps{SettingGetter: statsGetter})
			},
			// 门禁只看核心是否在跑：在线用户展示与限速解耦，未开启限速的节点
			// 同样要能看到在线订阅人（限速归户在 HandleObservedUsers 内部自行判断）。
			func() bool {
				if processMgr == nil {
					return true
				}
				return processMgr.IsCoreRunning("xray")
			},
		)
		// sing-box 也接进同一份在线快照：v2ray_api 只有按用户流量、没有连接 IP，
		// 观测器按「最近是否还有流量增量」推断在线（见 singboxIdleTTL），
		// 面板因此能显示「哪个套餐在用 sing-box + 用了多少流量」。
		singboxStatsAddr := func(ctx context.Context) string {
			if v, err := systemSettingSvc.GetByKey(ctx, "singbox.stats_addr"); err == nil && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
			if addr := singboxV2RayAPIListen(dataDir); addr != "" {
				return addr
			}
			return coredata.DefaultSingboxStatsAddr
		}
		obs.EnableSingbox(singboxStatsAddr, func() bool {
			if processMgr == nil {
				return true
			}
			return processMgr.IsCoreRunning("singbox")
		})
	}
	// 客户限速变更 → 推送节点立即生效（Agent action=update）
	clientSvcInst.SetRateLimitUpdater(rateLimitSvcInst)

	// ── 面板级 IP 黑名单下发（节点核心 nft 拦截，与面板面中间件互补）──
	// 提供者：读取并解析 panel.ip_blacklist（Agent 重连补推用，见 manager.go on-connect 步骤 7）
	if sharedNodeMgr != nil {
		sharedNodeMgr.SetIPBlacklistProvider(func() []string {
			raw, _ := systemSettingSvc.GetByKey(context.Background(), "panel.ip_blacklist")
			return parseIPBlacklistEntries(raw)
		})
	}
	// 设置保存钩子：panel.ip_blacklist 变更 → 异步同步到所有启用节点（含本地节点）
	systemH.SetIPBlacklistChangeHook(func(ctx context.Context, raw string) {
		entries := parseIPBlacklistEntries(raw)
		rateLimitSvcInst.SyncIPBlacklistToAll(ctx, nodeServerRepoForSync, entries)
	})
	// 面板启动兜底：本地节点没有 on-connect 事件、启动早于远程节点连接
	// → 延迟推一次全节点（重复下发幂等，Agent 端 flush+重写集合）。
	go func() {
		time.Sleep(30 * time.Second)
		raw, _ := systemSettingSvc.GetByKey(context.Background(), "panel.ip_blacklist")
		rateLimitSvcInst.SyncIPBlacklistToAll(context.Background(), nodeServerRepoForSync, parseIPBlacklistEntries(raw))
	}()

	warpH := warpHandler.NewHandler(warpSvcInst)
	// 服务端自己改出站/路由时用的「进程内热下发」入口：与前端调 /xray/control/*
	// 共用同一套 ControlProvider（本地直连 xray gRPC，远端经 Agent 转发）。
	// control 字段在 xrayControlH 创建后注入（handler 的创建顺序在前）。
	xrayApply := &xrayConfigApplier{}
	rateLimitH := rateLimitHandler.NewHandler(rateLimitSvcInst)
	certChannelH := certsHandler.NewChannelHandler(dnsChannelSvc)
	certEABH := certsHandler.NewEABHandler(eabConfigSvc)
	certEmailH := certsHandler.NewEmailHandler(acmeEmailSvc)
	logManageH := logManageHandler.NewHandler(logManageSvc)
	// Create log cleanup service for DB table cleanup rules
	logCleanupSvc := trafficSvc.NewLogCleanupService(database, time.Duration(schedCfg.LogCleanupInterval)*time.Minute)
	cleanupH := logManageHandler.NewCleanupHandler(logCleanupSvc).WithSettingStore(systemSettingSvc)
	// Wire node log manager for centralized remote node log management
	if sharedNodeMgr != nil {
		logManageHandler.SetNodeLogManager(sharedNodeMgr)
	}

	// Wire proxy log mode applier for remote nodes.
	// When log mode changes on a remote node, the proxy config (Caddyfile/nginx.conf)
	// must be regenerated with new log directives, synced to the agent, and the
	// proxy reloaded/restarted accordingly.
	if sharedNodeMgr != nil {
		logManageHandler.SetProxyLogModeApplier(func(ctx context.Context, serverID int64, proxyType string, newMode string) {
			var config string
			var err error
			switch proxyType {
			case "caddy":
				config, err = caddyMgr.GenerateConfigForServer(ctx, serverID)
			case "nginx":
				config, err = nginxMgr.GenerateConfigForServer(ctx, serverID)
			default:
				return
			}
			if err != nil {
				log.Printf("router: generate %s config for server %d after log mode switch: %v", proxyType, serverID, err)
				return
			}

			// Sync the regenerated config to the remote agent
			if err := sharedNodeMgr.SyncProxyConfig(ctx, serverID, proxyType, []byte(config)); err != nil {
				log.Printf("router: sync %s config to server %d after log mode switch: %v", proxyType, serverID, err)
				return
			}

			// stdout 已改为真实文件 + tail，不再需要为“重新接管道”而重启代理；
			// 切换日志模式只改配置，reload 即可（nginx 会重开日志 fd，caddy 走 admin API）。
			action := "reload"
			if err := sharedNodeMgr.ControlProxy(ctx, serverID, proxyType, action); err != nil {
				log.Printf("router: %s %s on server %d after log mode switch: %v", action, proxyType, serverID, err)
			} else {
				log.Printf("router: %s %s on server %d after log mode switch to %s", action, proxyType, serverID, newMode)
			}
		})
	}

	// Client log handler (for subscription user log packaging)
	clientLogH := clientauthHandler.NewLogHandler(logManageSvc)

	// Health check
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	// ACME HTTP-01 challenge endpoint
	// This serves challenge responses at /.well-known/acme-challenge/<token>
	// Compatible with acme.sh and all ACME clients
	r.GET("/.well-known/acme-challenge/:token", http01Provider.Handler())

	// Serve embedded frontend static files
	adminFSBytes := embed.AdminFSBytes()

	// Normalize web path
	if webPath == "" {
		webPath = "/"
	}
	webPath = strings.TrimRight(webPath, "/")
	if webPath == "/" {
		webPath = ""
	}

	// SPA fallback + static asset serving
	r.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		// 尾斜杠归一化：/clients/ 与 /clients 视为同一 SPA 路由，避免刷新时 404
		if len(path) > 1 {
			path = strings.TrimRight(path, "/")
			if path == "" {
				path = "/"
			}
		}

		// API routes always accessible
		if strings.HasPrefix(path, "/api/") {
			c.JSON(404, gin.H{"code": "NOT_FOUND", "message": "endpoint not found"})
			return
		}

		// 子路径部署（webPath=/h7zgitxltt5z）：直接访问 "/h7zgitxltt5z"（无尾斜杠）
		// 必须跳到 "/h7zgitxltt5z/"。否则该请求会落到下面的 SPA fallback 返回
		// index.html，而前端 vue-router 的 base 是 "/h7zgitxltt5z/"，当前 path
		// 匹配不上 base → 路由表无匹配 → 整页白屏（真机现象：域名转发面板"不跳转、
		// 打不开"）。用 302 避免 webPath 变更后被浏览器永久缓存。
		// ⚠ 必须用未归一化的原始 path：上面的 TrimRight 已把 "/h7zgitxltt5z/" 变成
		// "/h7zgitxltt5z"，拿它判断会把带尾斜杠的请求也 302 到自己 → 无限重定向。
		// ⚠ 站点根 "/" **不跳转**：webPath 是隐藏管理入口（防扫描），根路径一旦
		// 302 到 webPath，等于把随机路径主动告诉任何直连源站/域名根的人（安全审计
		// 口径：/ 与未知路径一律 404）。
		if target, ok := adminBaseRedirectTarget(c.Request.URL.Path, webPath); ok {
			if q := c.Request.URL.RawQuery; q != "" {
				target += "?" + q
			}
			c.Redirect(http.StatusFound, target)
			return
		}

		// 门户静态资源（如 qrcode.min.js）保持公开：门户本身就是公开站点，
		// 这些文件不暴露管理入口路径。
		if strings.HasPrefix(path, "/p/") && !strings.HasSuffix(path, "/p/") {
			filePath := "dist/portal" + strings.TrimPrefix(path, "/p")
			data, err := adminFSBytes.ReadFile(filePath)
			if err != nil {
				c.Status(404)
				return
			}
			ext := strings.ToLower(filepath.Ext(filePath))
			ct := "application/octet-stream"
			switch ext {
			case ".js":
				ct = "application/javascript; charset=utf-8"
			case ".css":
				ct = "text/css; charset=utf-8"
			}
			c.Data(200, ct, data)
			return
		}

		// 嵌入前端静态文件：根部署按原路径服务；配了隐藏路径时只认
		// "<webPath>/assets/..." 与 "<webPath>/<文件名>.<ext>"，根路径下的
		// /assets/*、/favicon.ico 一律 404 —— 否则任何人拿根路径抓一份 JS 包/
		// 图标就能确认这里跑的是 CoreFusion，隐藏入口等于白设。
		if assetPath, ok := adminStaticAssetPath(path, webPath); ok {
			filePath := "dist/" + assetPath
			data, err := adminFSBytes.ReadFile(filePath)
			if err != nil {
				c.Status(404)
				return
			}
			ext := strings.ToLower(filepath.Ext(assetPath))
			var ct string
			switch ext {
			case ".js", ".mjs":
				ct = "application/javascript; charset=utf-8"
			case ".css":
				ct = "text/css; charset=utf-8"
			case ".json":
				ct = "application/json; charset=utf-8"
			case ".svg":
				ct = "image/svg+xml"
			case ".html", ".htm":
				ct = "text/html; charset=utf-8"
			case ".woff", ".woff2":
				ct = "font/" + ext[1:]
			case ".ttf":
				ct = "font/ttf"
			case ".png":
				ct = "image/png"
			case ".jpg", ".jpeg":
				ct = "image/jpeg"
			case ".gif":
				ct = "image/gif"
			case ".ico":
				ct = "image/x-icon"
			default:
				ct = mime.TypeByExtension(ext)
				if ct == "" {
					ct = http.DetectContentType(data)
				}
			}
			c.Data(200, ct, data)
			return
		}

		// If web path is configured
		if webPath != "" {
			// Only serve requests under web path
			if strings.HasPrefix(path, webPath) {
				data, err := adminFSBytes.ReadFile("dist/index.html")
				if err != nil {
					c.Status(500)
					return
				}
				// Inject base path and asset paths when using web path
				html := string(data)
				inlineScript := ""
				if webPath != "" {
					// /assets/*、favicon.ico、icon-*.png 等根绝对引用全部改到
					// <webPath>/ 下 —— 根路径已不再对外提供这些文件（见
					// adminStaticAssetPath），不重写就会 404。
					html = rewriteIndexAssetRefs(html, webPath)
					inlineScript = adminBaseScript(webPath)
					html = strings.Replace(html, "<head>", "<head><script>"+inlineScript+"</script>", 1)
				}
				c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
				// L-5：内联脚本本身要进 CSP 哈希白名单，否则会被 script-src 拦掉
				setAdminSecurityHeaders(c, inlineScript)
				c.Data(200, "text/html; charset=utf-8", []byte(html))
				return
			}

			// Everything else (including /) -> 404
			c.Status(404)
			return
		}

		// No web path: only serve index.html for known SPA routes
		if isSPARoute(path) {
			data, err := adminFSBytes.ReadFile("dist/index.html")
			if err != nil {
				c.Status(500)
				return
			}
			c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
			setAdminSecurityHeaders(c)
			c.Data(200, "text/html; charset=utf-8", data)
			return
		}
		c.Status(404)
	})

	// Portal template service — shared across protected routes, /p page, and portal engine
	portalTmplSvc := portalSvc.NewService(repository.NewPortalTemplateRepository(database))
	portalTmplSvc.WithSettingStore(systemSettingSvc)
	portalTmplSvc.SeedBuiltInTemplate(context.Background())
	// 给库里已有的门户模板打 M7 安全补丁（用户内容不再执行 HTML）——全自动、幂等
	if perr := portalTmplSvc.EnsureSecurityPatches(context.Background()); perr != nil {
		log.Printf("[router] portal security patch skipped: %v", perr)
	}

	// API v1
	v1 := r.Group("/api/v1")
	{
		// Auth (public): only credential exchange belongs here. Anything that
		// resolves the caller's identity must sit behind AuthRequired, or the
		// user_id read from the context is silently 0.
		authGroup := v1.Group("/auth")
		{
			authGroup.POST("/login", middleware.LoginRateLimit(), authH.Login)
			authGroup.POST("/refresh", authH.Refresh)
			// 2FA 第二步：密码通过后凭一次性登录票据验证 TOTP/恢复码换取 token。
			// ⚠ 与密码登录同享登录限流：动态码也是可爆破对象。
			authGroup.POST("/login/2fa", middleware.LoginRateLimit(), twofaH.Login2FA)
			// 登录页查询指定用户名是否已启用 2FA（公开）——据此把输入框切换为
			// "密码"或"动态码/恢复码"。只返回 enabled 布尔，不泄露账号存在性。
			// ⚠ 仍按 IP 限流（安全审计 v6 L-4）：该布尔值可用于缩小用户名枚举范围。
			authGroup.GET("/login/2fa-status", middleware.AuthStatusRateLimit(), authH.Login2FAStatus)
			// Passkey（无密码登录）：
			//   - status：前端据此显示/隐藏登录按钮（未认证阶段只认白名单已有条目）；
			//   - login/begin + login/finish：discoverable 登录仪式。
			// ⚠ 这些接口**不**放在 AuthRequired 后面 —— passkey 本身就是登录入口。
			authGroup.GET("/passkey/status", passkeyH.Status)
			authGroup.POST("/passkey/login/begin", passkeyH.LoginBegin)
			authGroup.POST("/passkey/login/finish", passkeyH.LoginFinish)
		}

		// Auth (authenticated): operates on the calling user.
		authSelfGroup := v1.Group("/auth")
		authSelfGroup.Use(middleware.AuthRequired())
		{
			authSelfGroup.GET("/me", authH.Me)
			authSelfGroup.POST("/change-password", authH.ChangePassword)
			// 登出必须**已认证** ✗：它要按"当前用户"吊销令牌（bump token_version）。
			// 原先注册在公开的 authGroup 里 → handler 拿不到 user_id → 吊销被静默跳过
			// （实测：登出后旧 token 仍然 200，且库里版本没变）。
			authSelfGroup.POST("/logout", authH.Logout)
			// 签发一次性短时票据（M10）：日志 SSE 流与备份下载用它，避免把长期 token 放进 URL
			authSelfGroup.POST("/ticket", authH.IssueTicket)
			// 2FA 管理：绑定/启用/关闭/恢复码/状态（已登录用户管理自己）
			authSelfGroup.GET("/2fa/status", twofaH.Status)
			authSelfGroup.POST("/2fa/setup", twofaH.Setup)
			authSelfGroup.POST("/2fa/enable", twofaH.Enable)
			authSelfGroup.POST("/2fa/disable", twofaH.Disable)
			authSelfGroup.POST("/2fa/recovery-codes", twofaH.RegenerateRecovery)
			// Passkey 管理（已登录用户管理自己的凭证）
			authSelfGroup.POST("/passkey/register/begin", passkeyH.RegisterBegin)
			authSelfGroup.POST("/passkey/register/finish", passkeyH.RegisterFinish)
			authSelfGroup.GET("/passkey/credentials", passkeyH.ListCredentials)
			authSelfGroup.DELETE("/passkey/credentials/:id", passkeyH.DeleteCredential)
			// RP ID 白名单管理（管理员）：设置页"把当前访问域名加入白名单"按钮
			passkeyAdmin := middleware.RequireRole(domainuser.RoleAdmin)
			authSelfGroup.GET("/passkey/rpids", passkeyAdmin, passkeyH.ListRPIDs)
			authSelfGroup.POST("/passkey/rpids", passkeyAdmin, passkeyH.UpdateRPIDs)
		}

		// Protected routes
		//
		// ⚠ `Use()` 必须在**任何路由注册之前**调用 —— Gin 在注册时就把当时的 handler 链快照进去了
		// （`combineHandlers(group.Handlers, handlers)`），之后再 `Use` 对已注册路由**无效** ✗。
		// 这里原本把 `Use(AuthRequired())` 写在 9 条 WAF 路由**之后**，导致它们**完全没有鉴权**：
		// 实测不带任何凭据 `GET /api/v1/waf/rules` 返回 200 与规则内容 ✗（安全审计 v5 C1）。
		protected := v1.Group("")
		protected.Use(middleware.AuthRequired())
		// 管理端写操作审计（POST/PUT/PATCH/DELETE → security_audit_events）。
		// 必须注册在下面任何路由之前，否则 Gin 快照了空的 handler 链。
		protected.Use(middleware.AuditWrites())
		{
			// WAF Rule Library（全局配置，会下发到所有节点）
			//   读：任意已登录用户；写 / 同步 / 下发：管理员（与 charge-sites 等全局配置一致）
			wafWrite := middleware.RequireRole(domainuser.RoleAdmin)
			protected.GET("/waf/rules", wafH.ListRules)
			protected.GET("/waf/rules/:name", wafH.GetRule)
			protected.PUT("/waf/rules/:name", wafWrite, wafH.SaveRule)
			protected.DELETE("/waf/rules/:name", wafWrite, wafH.DeleteRule)
			protected.POST("/waf/sync-github", wafWrite, wafH.SyncFromGitHub)
			protected.POST("/waf/sync-all", wafWrite, wafH.SyncAll)
			protected.GET("/waf/github-source", wafH.GetGitHubSource)
			protected.PUT("/waf/github-source", wafWrite, wafH.SaveGitHubSource)
			protected.POST("/waf/push-all", wafWrite, wafH.PushToAllNodes)

			// Users: administrator account management is super_admin only,
			// otherwise any authenticated principal could mint itself a
			// super_admin account. Listing stays at admin level.
			usersGroup := protected.Group("/users")
			{
				usersGroup.GET("", middleware.RequireRole(domainuser.RoleAdmin), userH.List)
				usersGroup.POST("", middleware.RequireRole(domainuser.RoleSuperAdmin), userH.Create)
				usersGroup.PUT("/:id", middleware.RequireRole(domainuser.RoleSuperAdmin), userH.Update)
				usersGroup.DELETE("/:id", middleware.RequireRole(domainuser.RoleSuperAdmin), userH.Delete)
			}

			// 旧 /nodes CRUD 已于 2026-10-20 下线：管理端统一走 /node-servers，
			// nodeH 仅保留 node-servers 下的 online-users 相关查询。

			// Inbound Configs (moved under /node-servers/:id/)
			inboundCfgH := inboundconfigHandler.NewHandler(inboundConfigSvc)
			// 上下行分离：入站保存后为已有客户补齐下行入站账号。
			inboundCfgH.SetDownloadAccountSyncHook(clientSvcInst)

			// Outbound Configs (moved under /node-servers/:id/)
			outboundCfgH := outboundconfigHandler.NewHandler(outboundConfigSvc)

			// Endpoint Configs (WireGuard/Tailscale/OpenConnect/OpenVPN endpoints)
			endpointCfgH := endpointconfigHandler.NewHandler(endpointConfigSvc)

			// Inject config sync hooks so inbound/outbound/endpoint changes trigger
			// full config sync to remote nodes.
			// Inbound changes also trigger mirror sync (mirrors replicate inbounds
			// and caddy/nginx proxy configs); outbound/endpoint changes do NOT.
			inboundSyncHook := &configSyncHookAdapter{syncSvc: configSyncSvc, triggerMirrorSync: true}
			outboundSyncHook := &configSyncHookAdapter{syncSvc: configSyncSvc, triggerMirrorSync: false}
			endpointSyncHook := &configSyncHookAdapter{syncSvc: configSyncSvc, triggerMirrorSync: false}
			inboundCfgH.SetSyncHook(inboundSyncHook)
			// 入站保存后刷新 REALITY → SNI 转发规则（nodeSvc 稍后延迟注入）。
			sniReloadAdapter := &proxySNIReloadAdapter{
				mgr: proxyMgr,
				genNginx: func(ctx context.Context, serverID int64) (string, error) {
					return nginxMgr.GenerateConfigForServer(ctx, serverID)
				},
				genCaddy: func(ctx context.Context, serverID int64) (string, error) {
					return caddyMgr.GenerateConfigForServer(ctx, serverID)
				},
			}
			inboundCfgH.SetSNIRuleSyncHook(sniReloadAdapter)
			outboundCfgH.SetSyncHook(outboundSyncHook)
			// 出站改动由服务端自己热下发（不再依赖前端补调 /xray/control/outbound）。
			outboundCfgH.SetConfigApplier(xrayApply)
			endpointCfgH.SetSyncHook(endpointSyncHook)
			// WARP 一键创建 MASQUE 出站后需要立即下发（走同一套热下发逻辑）。
			warpH.SetSyncHook(outboundSyncHook)
			warpH.SetOutboundApplier(xrayApply)

			// 路由地区预设导入（CN/RU/IR）：确保规则文件、解析所选出站 tag、
			// 再写入核心路由段并同步配置。只有显式选择 WARP/MASQUE 才会创建出站。
			routingPresetH := routingpresetHandler.NewHandler(coreConfigSvc, geoRuleSvcInst, warpSvcInst, outboundConfigSvc, endpointConfigSvc)
			routingPresetH.SetSyncHook(outboundSyncHook)

			// NOTE: SyncData and traffic reset hooks are injected after
			// nodeServerSvcInst is created (see below).

			// Share Domain Configs
			shareDomainSvc := sharedomainconfigSvc.NewService(shareDomainRepo).
				WithDNSUpdater(dnsrecordSvc.NewService(repository.NewDNSChannelRepository(database)))
			shareDomainH := sharedomainconfigHandler.NewHandler(shareDomainSvc)
			shareDomainGroup := protected.Group("/share-domains")
			{
				shareDomainGroup.GET("", shareDomainH.List)
				shareDomainGroup.GET("/dns-providers", shareDomainH.Providers)
				// 分享域名是全局 CDN 入口，影响所有订阅：写操作仅 Admin（安全审计 v6 H-1）。
				shareDomainWrite := protected.Group("/share-domains").Use(middleware.RequireRole(domainuser.RoleAdmin))
				shareDomainWrite.POST("", shareDomainH.Create)
				shareDomainWrite.PUT("/:id", shareDomainH.Update)
				shareDomainWrite.DELETE("/:id", shareDomainH.Delete)
				shareDomainWrite.DELETE("/all", shareDomainH.ClearAll)
				shareDomainWrite.POST("/seed", shareDomainH.SeedDefaults)
			}

			// CF IP Sources & Entries
			cfipSourceRepo := repository.NewCFIPSourceRepository(database)
			cfipEntryRepo := repository.NewCFIPEntryRepository(database)
			cfipSvcInst := cfipSvc.NewService(cfipSourceRepo, cfipEntryRepo)
			cfipSvcInst.StartScheduler(context.Background(), time.Duration(schedCfg.CFIPCheckInterval)*time.Minute)
			// 优选域名/优选 IP 探活：定时跑 + 管理端手动触发。
			// 连续失败才标记不健康（不改 Enabled），订阅渲染自动跳过不健康/超时延阈值条目。
			// 探测配置（间隔/延迟阈值/入口节点/拨号工具）从 system_settings 读，改完下一轮生效。
			prober := healthprobe.New(cfipEntryRepo, shareDomainRepo, systemSettingRepo, extNodeRepo, binaryResolver, dataDir)
			if sharedNodeMgr != nil {
				prober.SetChainRemoteRunner(func(ctx context.Context, req healthprobe.ChainRemoteRequest) ([]healthprobe.ChainRemoteItem, error) {
					var rawTargets []*agentpb.ChainProbeRawTarget
					if len(req.RawTargets) > 0 {
						rawTargets = make([]*agentpb.ChainProbeRawTarget, len(req.RawTargets))
						for i, t := range req.RawTargets {
							rawTargets[i] = &agentpb.ChainProbeRawTarget{
								Host: t.Host, Port: int32(t.Port), Sni: t.SNI, Mode: t.Mode,
							}
						}
					}
					items, err := sharedNodeMgr.ChainProbe(ctx, req.ServerID, req.Dialer, req.ConfigJSON, req.ProbeURL, req.TimeoutMs, req.Concurrency, rawTargets)
					if err != nil {
						return nil, err
					}
					out := make([]healthprobe.ChainRemoteItem, len(items))
					for i, it := range items {
						out[i] = healthprobe.ChainRemoteItem{
							Success:    it.GetSuccess(),
							Error:      it.GetError(),
							HTTPStatus: int(it.GetHttpStatus()),
							UpBytes:    it.GetUpBytes(),
							DownBytes:  it.GetDownBytes(),
							LatencyMs:  int(it.GetLatencyMs()),
						}
					}
					return out, nil
				})
			}
			// 执行节点能力：拨号核心装在哪台机器上必须问那台机器。
			prober.SetAgentDialerLister(func(ctx context.Context, serverID int64) (healthprobe.AgentDialerInfo, error) {
				if sharedNodeMgr == nil {
					return healthprobe.AgentDialerInfo{}, fmt.Errorf("node manager not initialized")
				}
				resp, err := sharedNodeMgr.ListBinaries(ctx, serverID)
				if err != nil {
					return healthprobe.AgentDialerInfo{}, err
				}
				info := healthprobe.AgentDialerInfo{Versions: map[string]string{}}
				for _, b := range resp.GetBinaries() {
					if !b.GetInstalled() {
						continue
					}
					switch b.GetCoreType() {
					case "xray", "singbox", "mihomo":
						info.Dialers = append(info.Dialers, b.GetCoreType())
						if v := b.GetVersion(); v != "" {
							info.Versions[b.GetCoreType()] = v
						}
					}
				}
				return info, nil
			})
			// 链路探测：复用订阅渲染把入站渲染成客户端出站（含 CDN 地址）。
			prober.SetChainTargetProvider(publicSubH)
			prober.StartScheduler(context.Background())
			// 探活页面的「拨号核心未安装」安装入口：面板本机从 GitHub 选版本安装，
			// 与「二进制管理」共用同一个 Installer（mihomo 也走这里，不用手放文件）。
			probeInstaller := binariesSvc.NewInstaller(dataDir, binaryResolver, systemSettingSvc)
			probeH := systemHandler.NewProbeHandler(prober, extNodeRepo, nodeServerRepoForSync, inboundConfigRepo, binaryResolver, probeInstaller)
			cfipH := cfipHandler.NewHandler(cfipSvcInst)
			cfipGroup := protected.Group("/cfip")
			{
				cfipGroup.GET("/sources", cfipH.ListSources)
				cfipGroup.GET("/entries", cfipH.ListEntries)
				cfipGroup.GET("/probe-config", probeH.GetConfig)
				cfipGroup.GET("/probe-capabilities", probeH.GetProbeCapabilities)
				cfipGroup.GET("/chain-probe-config", probeH.GetChainConfig)
				// CF IP 池是全局出站资源，且 fetch 会发起服务端请求：
				// 写操作仅 Admin（安全审计 v6 H-1/H-2）。
				cfipWrite := protected.Group("/cfip").Use(middleware.RequireRole(domainuser.RoleAdmin))
				cfipWrite.POST("/sources", cfipH.CreateSource)
				cfipWrite.PUT("/sources/:id", cfipH.UpdateSource)
				cfipWrite.DELETE("/sources/:id", cfipH.DeleteSource)
				cfipWrite.POST("/sources/:id/fetch", cfipH.FetchSource)
				cfipWrite.POST("/fetch-all", cfipH.FetchAll)
				cfipWrite.POST("/entries", cfipH.AddEntry)
				cfipWrite.DELETE("/entries/:id", cfipH.DeleteEntry)
				cfipWrite.DELETE("/entries", cfipH.ClearEntries)
				cfipWrite.POST("/seed", cfipH.SeedDefaults)
				cfipWrite.POST("/check", probeH.Check)
				cfipWrite.PUT("/probe-config", probeH.SaveConfig)
				cfipWrite.PUT("/chain-probe-config", probeH.SaveChainConfig)
				cfipWrite.POST("/chain-probe/check", probeH.CheckChain)
				// 拨号核心缺失时从页面直接选版本安装（面板本机，不需要 SSH）。
				cfipWrite.GET("/dialers/releases", probeH.ListDialerReleases)
				cfipWrite.POST("/dialers/install", probeH.InstallDialer)
			}

			// Services (moved under /node-servers/:id/services)
			// Geo Rules (moved under /node-servers/:id/geo-rules)

			// Subscriptions
			subsGroup := protected.Group("/subscriptions")
			{
				subsGroup.GET("", subH.List)
				subsGroup.GET("/:id", subH.GetByID)
				subsGroup.GET("/:id/access-logs", subH.ListAccessLogs)
				subsGroup.GET("/:id/rotations", subH.ListRotations)
				subsGroup.GET("/:id/short-links", shortLinkH.ListBySubscription)
				// 订阅写操作（含 rotate/revoke，会直接影响客户可用性）：
				// 至少 operator；viewer 只读（安全审计 v6 H-1）。
				subsWrite := protected.Group("/subscriptions").Use(middleware.RequireRole(domainuser.RoleOperator))
				subsWrite.POST("", subH.Create)
				subsWrite.PUT("/:id", subH.Update)
				subsWrite.DELETE("/:id", subH.Delete)
				subsWrite.POST("/:id/rotate", subH.Rotate)
				subsWrite.POST("/:id/revoke", subH.Revoke)
				subsWrite.POST("/:id/restore", subH.Restore)
				subsWrite.POST("/:id/enable", subH.Enable)
				subsWrite.POST("/:id/reset-usage", subH.ResetUsage)
				subsWrite.POST("/:id/short-links", shortLinkH.Create)
			}

			// 短链本身的管理（轮换/禁用/删除）。短链等同订阅凭证，写操作至少 Operator。
			shortLinkWrite := protected.Group("/subscription-short-links").Use(middleware.RequireRole(domainuser.RoleOperator))
			{
				shortLinkWrite.PUT("/:id", shortLinkH.Update)
				shortLinkWrite.DELETE("/:id", shortLinkH.Delete)
				shortLinkWrite.POST("/:id/rotate", shortLinkH.Rotate)
			}

			// 管理端 /subscription-formats CRUD 已于 2026-10-20 下线：
			// 管理端实际用 /mihomo/configs 维护订阅格式（SubscriptionCenter.vue）。
			// 注意：service/subformat 的 SeedDefaults 仍在用（公共订阅格式种子数据），
			// 因此只删管理端 CRUD 路由与 handler，不删 service / 表。

			// Subscription Endpoints
			subendGroup := protected.Group("/subscription-endpoints")
			{
				subendGroup.GET("", subendH.List)
				subendGroup.GET("/:id", subendH.GetByID)
				// 订阅入口域名影响所有客户端的订阅地址：写操作仅 Admin。
				subendWrite := protected.Group("/subscription-endpoints").Use(middleware.RequireRole(domainuser.RoleAdmin))
				subendWrite.POST("", subendH.Create)
				subendWrite.PUT("/:id", subendH.Update)
				subendWrite.DELETE("/:id", subendH.Delete)
			}

			// Clients
			clientsGroup := protected.Group("/clients")
			{
				clientsGroup.GET("", clientH.ListClients)
				clientsGroup.GET("/:id", clientH.GetClient)
				clientsGroup.GET("/:id/orders", planH.ListClientOrders)
				// 写操作对齐客户端管理菜单的 operator 角色：viewer 只读
				clientWrite := protected.Group("/clients").Use(middleware.RequireRole(domainuser.RoleOperator))
				{
					clientWrite.POST("", clientH.CreateClient)
					clientWrite.PUT("/:id", clientH.UpdateClient)
					clientWrite.DELETE("/:id", clientH.DeleteClient)
					clientWrite.POST("/:id/suspend", clientH.SuspendClient)
					clientWrite.POST("/:id/restore", clientH.RestoreClient)
					clientWrite.POST("/:id/reset-usage", clientH.ResetUsage)
					clientWrite.POST("/:id/renew", planH.Renew)
					clientWrite.POST("/:id/upgrade", planH.Upgrade)
					clientWrite.POST("/:id/downgrade", planH.Downgrade)
				}
			}

			// Plan Templates (套餐模板)
			planTmplGroup := protected.Group("/plan-templates")
			{
				planTmplGroup.GET("", planH.ListTemplates)
				planTmplGroup.GET("/:id", planH.GetTemplate)
				planTmplGroup.GET("/:id/accessible-nodes", planH.GetAccessibleNodes)
				planTmplGroup.GET("/:id/billing-node-options", planH.GetBillingNodeOptions)
				planTmplGroup.GET("/:id/variants", planH.ListVariants)
				// 套餐价格/配额/节点组属于经济与全局配置：写操作仅 Admin。
				planTmplWrite := protected.Group("/plan-templates").Use(middleware.RequireRole(domainuser.RoleAdmin))
				planTmplWrite.POST("", planH.CreateTemplate)
				planTmplWrite.PUT("/:id", planH.UpdateTemplate)
				planTmplWrite.DELETE("/:id", planH.DeleteTemplate)
				planTmplWrite.PUT("/:id/node-groups", planH.SetTemplateNodeGroups)
				planTmplWrite.POST("/:id/variants", planH.CreateVariant)
				// Account synchronization: manually trigger account creation for existing clients
				planTmplWrite.POST("/sync-all-accounts", planH.SyncAllAccounts)
				planTmplWrite.POST("/:id/sync-accounts", planH.SyncAccountsForTemplate)
			}

			// Plan Variants (套餐规格)
			planVariantGroup := protected.Group("/plan-variants").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				planVariantGroup.PUT("/:id", planH.UpdateVariant)
				planVariantGroup.DELETE("/:id", planH.DeleteVariant)
			}

			// Traffic Packs (独立流量叠加包，不绑定模板，适用全部套餐)
			trafficPackGroup := protected.Group("/traffic-packs")
			{
				trafficPackGroup.GET("", planH.ListTrafficPacks)
				// 流量包价格/配额属经济配置：写操作仅 Admin。
				trafficPackWrite := protected.Group("/traffic-packs").Use(middleware.RequireRole(domainuser.RoleAdmin))
				trafficPackWrite.POST("", planH.CreateTrafficPack)
				trafficPackWrite.PUT("/:id", planH.UpdateTrafficPack)
				trafficPackWrite.DELETE("/:id", planH.DeleteTrafficPack)
			}

			// Charge Sites (充值站点管理)
			chargeAdminH := chargeHandler.NewHandler(
				repository.NewChargeSiteRepository(database),
				repository.NewChargeOrderRepository(database),
				repository.NewChargeCardRepository(database),
				repository.NewClientBalanceRepository(database),
				repository.NewBalanceTransactionRepository(database),
				clientRepo,
				userRepo, // v3.3: 用于查询代理员信息
				systemSettingSvc,
				database,
			)
			// 注入 PlanRefunder — 退款时回退套餐时间 + 移除节点账号
			chargeAdminH.SetPlanRefunder(commerceSvcInst)
			// Charge sites — admin only (includes rotate-secret / clear-prev-secret
			// which expose/rotate signing secrets).
			chargeSiteGroup := protected.Group("/charge-sites").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				chargeSiteGroup.GET("", chargeAdminH.ListSites)
				chargeSiteGroup.GET("/:id", chargeAdminH.GetSite)
				chargeSiteGroup.POST("", chargeAdminH.CreateSite)
				chargeSiteGroup.PUT("/:id", chargeAdminH.UpdateSite)
				// 只切换启用状态（POST 而非 PUT：部分反代/WAF 会拦 PUT，
				// 且开关不该回传整行配置 —— 会误伤 callback_secret）。
				chargeSiteGroup.POST("/:id/enable", chargeAdminH.SetSiteEnabled)
				chargeSiteGroup.DELETE("/:id", chargeAdminH.DeleteSite)
				chargeSiteGroup.POST("/:id/generate-verify-file", chargeAdminH.GenerateVerifyFile)
				chargeSiteGroup.POST("/:id/generate-verify", chargeAdminH.GenerateVerifyFile) // 文档路径别名
				chargeSiteGroup.POST("/:id/verify-domain-http", chargeAdminH.VerifyDomainHTTP)
				chargeSiteGroup.POST("/:id/verify-domain", chargeAdminH.VerifyDomainHTTP) // 文档路径别名
				chargeSiteGroup.POST("/:id/verify-domain-dns", chargeAdminH.VerifyDomainDNS)
				chargeSiteGroup.POST("/:id/verify-dns", chargeAdminH.VerifyDomainDNS) // 文档路径别名
				chargeSiteGroup.GET("/:id/integration-doc", chargeAdminH.GetSiteIntegrationDoc)
				chargeSiteGroup.POST("/:id/rotate-secret", chargeAdminH.RotateSecret)
				chargeSiteGroup.POST("/:id/clear-prev-secret", chargeAdminH.ClearPrevSecret)
			}
			// Charge orders (incl. refund) — admin only (money-affecting).
			chargeOrderGroup := protected.Group("/charge-orders").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				chargeOrderGroup.GET("", chargeAdminH.ListOrders)
				// 导出充值订单 CSV（原来只有列表 ✗）；与 /:id 同级 static+param 共存（gin 支持 ✓）
				chargeOrderGroup.GET("/export-csv", chargeAdminH.ExportOrdersCSV)
				chargeOrderGroup.GET("/:id", chargeAdminH.GetOrder)
				chargeOrderGroup.POST("/:id/refund", chargeAdminH.RefundOrder)
			}
			// Charge cards — admin only (includes CSV export of card data).
			chargeCardGroup := protected.Group("/charge-cards").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				chargeCardGroup.GET("", chargeAdminH.ListCards)
				chargeCardGroup.POST("", chargeAdminH.CreateCard)
				chargeCardGroup.POST("/batch", chargeAdminH.BatchCreateCards)
				chargeCardGroup.GET("/export-csv", chargeAdminH.ExportCardsCSV) // v3.3: CSV 导出（放在 /:id 之前避免路由冲突）
				chargeCardGroup.GET("/:id/usages", chargeAdminH.GetCardUsages)  // v3.3: 使用记录
				chargeCardGroup.DELETE("/:id", chargeAdminH.DeleteCard)
			}
			clientBalanceGroup := protected.Group("/client-balances")
			{
				clientBalanceGroup.GET("", chargeAdminH.ListBalances)
				clientBalanceGroup.GET("/transactions", chargeAdminH.ListBalanceTransactionsAdmin)
				// 导出余额流水 CSV（原来只能在弹窗里逐个客户端看 ✗）
				clientBalanceGroup.GET("/transactions/export-csv", chargeAdminH.ExportBalanceTransactionsCSV)
			}

			// Callback events (v3.1: merged logs into events) & retry management
			callbackEventGroup := protected.Group("/charge-callback-events")
			{
				callbackEventGroup.GET("", chargeAdminH.ListCallbackEvents)
			}
			callbackRetryGroup := protected.Group("/charge-callback-retries")
			{
				callbackRetryGroup.GET("", chargeAdminH.ListCallbackRetries)
				// 支付回调重试属经济操作：仅 Admin
				callbackRetryGroup.POST("/:id/retry", middleware.RequireRole(domainuser.RoleAdmin), chargeAdminH.RetryCallback)
			}

			// P1-P3: Admin routes for extended modules
			// Referral withdrawals (approve/reject payouts) — admin only.
			referralWithdrawalGroup := protected.Group("/referral-withdrawals").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				referralWithdrawalGroup.GET("", clientExtH.AdminListWithdrawals)
				referralWithdrawalGroup.POST("/:id/approve", clientExtH.AdminApproveWithdrawal)
				referralWithdrawalGroup.POST("/:id/reject", clientExtH.AdminRejectWithdrawal)
			}
			referralAdminGroup := protected.Group("/referral")
			{
				referralAdminGroup.GET("/stats", clientExtH.AdminReferralStats)
				referralAdminGroup.GET("/records", clientExtH.AdminListReferralRecords)
				referralAdminGroup.GET("/config", clientExtH.AdminGetReferralConfig)
				// 返佣比例属经济参数：仅 Admin
				referralAdminGroup.PUT("/config", middleware.RequireRole(domainuser.RoleAdmin), clientExtH.AdminSetReferralConfig)
			}
			ipWhitelistAdminGroup := protected.Group("/ip-whitelists")
			{
				ipWhitelistAdminGroup.GET("", clientExtH.AdminListAllIPWhitelists)
			}
			oauthBindingAdminGroup := protected.Group("/client-oauth-bindings")
			{
				oauthBindingAdminGroup.GET("", clientExtH.AdminListClientOAuthBindings)
			}
			ticketAdminGroup := protected.Group("/tickets")
			{
				ticketAdminGroup.GET("", clientExtH.AdminListTickets)
				ticketAdminGroup.GET("/:id", clientExtH.AdminGetTicket)
				// 工单处理对齐工单管理菜单的 operator 角色：viewer 只读
				ticketOps := middleware.RequireRole(domainuser.RoleOperator)
				ticketAdminGroup.POST("/:id/reply", ticketOps, clientExtH.AdminReplyTicket)
				ticketAdminGroup.POST("/:id/close", ticketOps, clientExtH.AdminCloseTicket)
				ticketAdminGroup.POST("/:id/assign", ticketOps, clientExtH.AdminAssignTicket)
			}
			giftAdminGroup := protected.Group("/client-gifts")
			{
				giftAdminGroup.GET("", clientExtH.AdminListGifts)
				// 福利发放属经济操作：仅 Admin（对齐扩展管理菜单角色）
				giftWrite := middleware.RequireRole(domainuser.RoleAdmin)
				giftAdminGroup.POST("", giftWrite, clientExtH.AdminCreateGift)
				giftAdminGroup.POST("/batch", giftWrite, clientExtH.AdminCreateGiftBatch)
				giftAdminGroup.GET("/search-clients", clientExtH.AdminSearchClients)
			}
			articleAdminGroup := protected.Group("/articles")
			{
				articleAdminGroup.GET("", clientExtH.AdminListArticles)
				articleAdminGroup.GET("/:id", clientExtH.AdminGetArticle)
				articleWrite := middleware.RequireRole(domainuser.RoleAdmin)
				articleAdminGroup.POST("", articleWrite, clientExtH.AdminCreateArticle)
				articleAdminGroup.PUT("/:id", articleWrite, clientExtH.AdminUpdateArticle)
				articleAdminGroup.DELETE("/:id", articleWrite, clientExtH.AdminDeleteArticle)
			}
			sharedAccountAdminGroup := protected.Group("/shared-accounts")
			{
				sharedAccountAdminGroup.GET("", clientExtH.AdminListSharedAccounts)
				sharedAccountAdminGroup.GET("/:id", clientExtH.AdminGetSharedAccount)
				sharedAcctWrite := middleware.RequireRole(domainuser.RoleAdmin)
				sharedAccountAdminGroup.POST("", sharedAcctWrite, clientExtH.AdminCreateSharedAccount)
				sharedAccountAdminGroup.PUT("/:id", sharedAcctWrite, clientExtH.AdminUpdateSharedAccount)
				sharedAccountAdminGroup.DELETE("/:id", sharedAcctWrite, clientExtH.AdminDeleteSharedAccount)
				sharedAccountAdminGroup.GET("/:id/repair-logs", clientExtH.AdminRepairLogs)
			}

			// Inbounds with server name (for member management UI)
			protected.GET("/inbounds-with-server", planH.ListAllInboundsWithServer)

			// Node Groups (节点分组)
			nodeGroupRoute := protected.Group("/node-groups")
			{
				nodeGroupRoute.GET("", planH.ListNodeGroups)
				nodeGroupRoute.GET("/:id/members", planH.ListGroupMembers)
				// 节点组变更会同时影响所有引用它的套餐/订阅：写操作仅 Admin。
				nodeGroupWrite := protected.Group("/node-groups").Use(middleware.RequireRole(domainuser.RoleAdmin))
				nodeGroupWrite.POST("", planH.CreateNodeGroup)
				nodeGroupWrite.PUT("/:id", planH.UpdateNodeGroup)
				nodeGroupWrite.DELETE("/:id", planH.DeleteNodeGroup)
				nodeGroupWrite.POST("/:id/members", planH.AddGroupMember)
				nodeGroupWrite.DELETE("/:id/members/:mid", planH.RemoveGroupMember)
			}

			// Promotions (促销优惠)
			promoGroup := protected.Group("/promotions")
			{
				promoGroup.GET("", planH.ListPromotions)
				// validate 只读（计算折扣），保留在登录即可用的读组
				promoGroup.POST("/validate", planH.ValidatePromotion)
				// 优惠码涉及价格：写操作仅 Admin。
				promoWrite := protected.Group("/promotions").Use(middleware.RequireRole(domainuser.RoleAdmin))
				promoWrite.POST("", planH.CreatePromotion)
				promoWrite.PUT("/:id", planH.UpdatePromotion)
				promoWrite.DELETE("/:id", planH.DeletePromotion)
			}

			// Mihomo Config
			mihomoGroup := protected.Group("/mihomo")
			{
				mihomoGroup.GET("/configs", mihomoH.List)
				mihomoGroup.GET("/configs/:id", mihomoH.GetByID)
				mihomoGroup.GET("/configs/:id/rules", mihomoH.ListRules)
				// 共享 YAML / 规则会被所有关联套餐复用：写操作仅 Admin。
				mihomoWrite := protected.Group("/mihomo").Use(middleware.RequireRole(domainuser.RoleAdmin))
				mihomoWrite.POST("/configs", mihomoH.Create)
				mihomoWrite.PUT("/configs/:id", mihomoH.Update)
				mihomoWrite.DELETE("/configs/:id", mihomoH.Delete)
				// proxy-groups / rule-providers / yaml 子资源已于 2026-10-20 下线：
				// 管理端直接编辑 config JSON（SubscriptionCenter.vue），零调用。
				mihomoWrite.POST("/configs/:id/rules", mihomoH.CreateRule)
				mihomoWrite.PUT("/configs/:id/rules/order", mihomoH.ReorderRules)
				mihomoWrite.PUT("/rules/:id", mihomoH.UpdateRule)
				mihomoWrite.DELETE("/rules/:id", mihomoH.DeleteRule)
			}

			// External Nodes
			extNodeH := extNodeHandler.NewExternalNodeHandler(extSrcRepo, extNodeRepo)
			extNodeH.RegisterRoutes(protected)

			// Node Servers (multi-region architecture)
			nodeServerRepo := repository.NewNodeServerRepository(database)
			revocationRepo := repository.NewCertRevocationRepository(database)
			bootstrapTokenMgr := agent.NewBootstrapTokenManager(nodeServerRepo, caService)
			// 安全审计 v7 L-6：Agent 自更新签名器。私钥加密存 system_settings
			// (agent.update_signing_key)，随数据库备份迁移；文件仅作运维物化副本。
			updateSigner, signerErr := agent.LoadOrCreateAgentUpdateSigner(context.Background(), dataDir, systemSettingRepo)
			if signerErr != nil {
				log.Printf("[router] load agent update signing key failed: %v (update signatures disabled)", signerErr)
			}
			// 节点↔证书 多对多 ✓（与 main.go 同一个 DB ✓，多实例无妨 ✓）
			nodeServerSvcInst := nodeServerSvc.NewService(nodeServerRepo, bootstrapTokenMgr, caService).
				WithNodeCertificates(repository.NewNodeCertificateRepository(database)).
				WithUpdatePublicKey(updateSigner.PublicKeyPEM()).
				// 主备热备：主节点配置变更后单向对齐到伙伴（role=backup）并推送。
				WithStandbyReconciler(nodeServerSvc.NewStandbyReconciler(
					nodeServerRepo,
					repository.NewInboundConfigRepository(database),
					repository.NewCoreConfigRepository(database),
					repository.NewNginxSiteRepository(database),
					repository.NewCaddySiteRepository(database),
					repository.NewSystemSettingRepository(database),
					dataDir,
					func(ctx context.Context, id int64) error {
						// SyncDataToServer 内部会在推完 xray 配置后，按核心补推
						// sing-box（见 NodeServerManager.SetCoreSyncer）——这里只负责触发。
						_, err := sharedNodeMgr.SyncDataToServer(ctx, id, true)
						return err
					},
				))
			// 延迟注入：SNI 重载钩子用 nodeSvc 判断本机/远程节点。
			sniReloadAdapter.nodeSvc = nodeServerSvcInst

			// Chain Proxy (chain links, external node servers, topology)
			chainLinkRepo := repository.NewChainLinkRepository(database)
			extNodeServerRepo := repository.NewExternalNodeServerRepository(database)
			inboundConfigRepo := repository.NewInboundConfigRepository(database)
			chainLinkH := chainlinkHandler.NewHandler(chainLinkRepo, extNodeServerRepo, nodeServerRepo, extNodeRepo, inboundConfigRepo)
			chainLinkH.RegisterRoutes(protected)

			// Inject chain proxy repo into public subscription handler so that
			// external node servers are rendered as virtual entries (§8.2).
			publicSubH.SetChainProxyRepos(extNodeServerRepo)

			// Wire up CRL and CertDistributor if CA is available
			if caService != nil {
				certRepoForNodeServer := repository.NewCertificateRepository(database)
				// Use the shared NodeServerManager from main.go (same instance that runs
				// the gRPC server and receives Agent connections). This ensures that
				// HTTP API status queries and commands use the same connection map.
				nodeMgrForCRL := sharedNodeMgr
				crlInst := agent.NewCertRevocationList(revocationRepo, nodeServerRepo, nodeMgrForCRL, caService)
				// 多对多绑定（一个节点多张证书 / 一张证书多个节点）也要参与分发 ✓
				certDistribInst := agent.NewCertDistributor(certRepoForNodeServer, nodeServerRepo, nodeMgrForCRL).
					WithNodeCertificates(repository.NewNodeCertificateRepository(database))
				nodeServerSvcInst.WithCRL(crlInst).WithCertDistributor(certDistribInst)

				// Wire cert update callback: when a certificate is updated/renewed
				// in the certificate center, automatically distribute to all nodes.
				// 把"节点回传落库"这条路也接上分发 ✓（原来只有面板侧更新才会分发 ✗）
				autoDistributeCertFn = func(ctx context.Context, certID int64) {
					if derr := nodeServerSvcInst.DistributeCertificateToAll(ctx, certID); derr != nil {
						log.Printf("[router] auto-distribute cert %d after node report: %v", certID, derr)
					} else {
						log.Printf("[router] auto-distributed cert %d (node-reported) to using nodes", certID)
					}
				}

				certH.OnCertUpdated(func(ctx context.Context, certID int64) {
					if err := nodeServerSvcInst.DistributeCertificateToAll(ctx, certID); err != nil {
						// ⚠ 远端节点离线/分发失败**不能**连累本机 ✓：
						// 以前本机刷新写在 else 里 ✗ → 只要有一个节点离线，本机内核就继续吐旧证书 ✗。
						log.Printf("[router] auto-distribute cert %d after update: %v", certID, err)
					} else {
						log.Printf("[router] auto-distributed cert %d to all associated nodes", certID)
					}
					// 面板本机那份副本同样要刷新 + 重启本机代理 ✓（否则本机内核一直吐旧证书 ✗）
					if certSvc != nil {
						go func(id int64) {
							if lerr := certSvc.SyncLocalCopyIfLanded(context.Background(), id); lerr != nil {
								log.Printf("[cert] 刷新本机证书副本失败（cert %d）：%v", id, lerr)
								return
							}
							reloadLocalProxiesAfterCertRefresh(id)
						}(certID)
					}
				})

				// Inject LocalAgent — use the shared instance from main.go if available.
				// This ensures both the gRPC server and HTTP API use the same LocalAgent
				// with all dependencies (ProxyManager, BinaryInstaller) properly injected,
				// instead of creating a second incomplete instance.
				binaryInstaller := binariesSvc.NewInstaller(dataDir, binaryResolver, systemSettingSvc)
				binaryInstaller.SetProcessController(processMgr) // Enable stop/start during binary updates
				var localAgent *agent.LocalAgent
				if sharedLocalAgent != nil {
					localAgent = sharedLocalAgent
					// main.go 创建的共享实例只挂了限速管理器，而 ProxyManager /
					// BinaryInstaller 的原料只在 router 里才构造得出来 → 这里原地补挂
					//（With* 是原地修改，重复挂载幂等）。
					// 漏挂的症状（两个同源 bug）：
					//   - 本地节点安装核心 POST /binaries/install → 500
					//     "binary installer not configured"
					//   - GET /binaries 返回 {}：ListBinaries 见 binaryInst==nil
					//     直接回空响应 → 前端不显示已安装版本
					localAgent.WithProxyManager(agent.NewProxyManagerAdapter(proxyMgr))
					localAgent.WithBinaryInstaller(agent.NewBinaryInstallerAdapter(binaryInstaller))
					log.Printf("[router] shared LocalAgent: BinaryInstaller/ProxyManager injected")
				} else {
					// Fallback: create a new LocalAgent (backward compatible)
					localAgent = agent.NewLocalAgent(dataDir, processMgr, svcRepo)
					localAgent = localAgent.WithProxyManager(agent.NewProxyManagerAdapter(proxyMgr))
					localAgent = localAgent.WithBinaryInstaller(agent.NewBinaryInstallerAdapter(binaryInstaller))
					// 本地节点限速：fallback 实例同样要挂载管理器与初始化回调，
					// 否则 AssociateIP/ApplyLimits 报 "rate limit manager not configured"。
					localAgent = localAgent.WithRateLimitManager(agentratelimit.NewManager(""))
					localAgent = localAgent.WithRateLimitInitFunc(func(ctx context.Context, maxDown, maxUp int32) error {
						return rateLimitSvc.InitLocalBackend(ctx, database, localAgent, maxDown, maxUp)
					})
					go func() {
						if err := rateLimitSvc.InitLocalBackend(context.Background(), database, localAgent, 0, 0); err != nil {
							log.Printf("[RateLimitService] local rate limit not initialized at startup: %v", err)
						}
					}()
				}
				nodeMgrForCRL.SetLocalAgent(localAgent)
				// Also update the shared NodeServerManager's LocalAgent so the gRPC
				// heartbeat handler (used by remote Agents) has the complete instance
				// with ProxyManager and BinaryInstaller, not the partial one from main.go.
				if sharedNodeMgr != nil {
					sharedNodeMgr.SetLocalAgent(localAgent)
				}
				// Inject sing-box V2Ray API address so the Agent's XrayAPIProxy
				// can serve stats requests for sing-box nodes too.
				sbAddr := coredata.ResolveStatsAddr(context.Background(), coredata.StatsAddrDeps{
					SettingGetter: func(ctx context.Context, key string) (string, error) {
						return systemSettingSvc.GetByKey(ctx, key)
					},
					V2RayAPIListenGetter: func(ctx context.Context) (string, error) {
						full, err := coreConfigSvc.GetFull(ctx, coredata.LocalServerID, "singbox")
						if err != nil {
							return "", err
						}
						expRaw, ok := full["experimental"]
						if !ok {
							return "", fmt.Errorf("no experimental section")
						}
						expMap, ok := expRaw.(map[string]interface{})
						if !ok {
							return "", fmt.Errorf("experimental not map")
						}
						v2apiRaw, ok := expMap["v2ray_api"]
						if !ok {
							return "", fmt.Errorf("no v2ray_api section")
						}
						v2apiMap, ok := v2apiRaw.(map[string]interface{})
						if !ok {
							return "", fmt.Errorf("v2ray_api not map")
						}
						listen, ok := v2apiMap["listen"].(string)
						if !ok || listen == "" {
							return "", fmt.Errorf("no listen")
						}
						return listen, nil
					},
				})
				localAgent.WithSingboxStatsAddr(sbAddr)
				nodeMgrForCRL.SetSettingStore(systemSettingSvc)

				// Set binary lister for node server service (used for ListReleases API)
				// Wrap binaries.Installer to match nodeserver.BinaryLister interface
				nodeServerSvcInst.SetBinaryLister(&binaryListerAdapter{installer: binaryInstaller})

				// Phase 3: Node Types & Chain Proxy wiring
				inboundRepoForNodeServer := repository.NewInboundConfigRepository(database)
				caddySiteRepoForMirror := repository.NewCaddySiteRepository(database)
				nginxSiteRepoForMirror := repository.NewNginxSiteRepository(database)
				nodeMgrForPhase3 := nodeMgrForCRL // reuse the same manager

				// SyncData 的 config_content 只生成 xray（DataSyncBuilder 硬编码 coreType），
				// sing-box 必须由 NodeServerManager 在 SyncData 后按核心补推 —— 否则
				// 主备/镜像节点的 sing-box 入站永远不生效（库里同步了、进程不监听）。
				nodeMgrForPhase3.SetCoreConfigSyncer(configSyncSvc)

				failoverMgr := agent.NewFailoverManager(nodeServerRepo, nodeMgrForPhase3).
					// P2：切换后把入口域名 A 记录指向新 primary（Cloudflare）。
					WithEntryDrift(shareDomainSvc)
				mirrorSyncMgr := agent.NewMirrorSyncManager(nodeServerRepo, inboundRepoForNodeServer, nodeMgrForPhase3).
					SetCaddySiteRepository(caddySiteRepoForMirror).
					SetNginxSiteRepository(nginxSiteRepoForMirror).
					SetSettingRepository(systemSettingRepo)
				chainGen := agent.NewChainConfigGenerator(nodeServerRepo)
				chainHealthRegistry := agent.NewChainHealthMonitorRegistry(nodeMgrForPhase3, nodeServerRepo).WithChainRepos(chainLinkRepo)
				go chainHealthRegistry.StartAll(context.Background())

				// WAF 镜像周期性对账 ✓（兜底：事件驱动 fanout 在"镜像恰好离线"时会漏掉 ✗，
				// 镜像恢复在线后由这里自动补上 ✓；内容没变不会白重启代理 ✓）。
				go wafH.RunMirrorReconcileLoop(context.Background(), 10*time.Minute,
					func(id int64) bool { return nodeMgrForPhase3.IsOnline(id) })
				billingFilter := agent.NewBillingFilter(nodeServerRepo)

				// Inject NodeServerManager as HealthChecker for chain link health API
				chainLinkH.SetHealthChecker(nodeMgrForPhase3)

				nodeServerSvcInst.
					WithInboundRepo(inboundRepoForNodeServer).
					WithNodeManager(nodeMgrForPhase3).
					WithFailoverManager(failoverMgr).
					WithMirrorSync(mirrorSyncMgr).
					WithChainGenerator(chainGen).
					WithChainHealthRegistry(chainHealthRegistry).
					WithBillingFilter(billingFilter)

				// Inject nodeServerRepo into CaddyManager and NginxManager so they
				// can detect mirror nodes and generate config from the primary's data.
				caddyMgr.SetNodeServerRepo(nodeServerRepo)
				nginxMgr.SetNodeServerRepo(nodeServerRepo)
				// Inject nodeServerRepo into WAF Service so it can detect mirror
				// nodes and collect WAF rules from the primary's server_id.
				wafSvcInst.SetNodeServerRepo(nodeServerRepo)

				// Phase 5: Dashboard & Enhancements wiring
				multiHealthChecker := healthcheck.NewMultiServerHealthChecker(nodeMgrForPhase3, nodeServerRepo)
				geoIPResolver := subService.NewSimpleGeoIPResolver()
				regionSelector := subService.NewRegionSelector(geoIPResolver, nodeServerRepo)

				nodeServerSvcInst.
					WithHealthChecker(multiHealthChecker).
					WithRegionSelector(regionSelector)

				// Phase 6: Advanced Features wiring
				metricsCollector := agent.NewMetricsCollector(database, nodeServerRepo, nodeMgrForPhase3)
				// 本地节点（面板自身）主机指标由 StatsService 直接采集，不走独立 agent 的 gRPC 接口
				statsSvc := systemSvc.NewStatsService(version)
				metricsCollector.SetLocalStatsProvider(statsSvc.CollectServerMetric)

				// 注入核心用户流量采集（本地 + 远程），用于实时速率图表
				// 支持 xray 和 sing-box 两种核心类型：
				//   xray:    直连 xray gRPC Stats API (api.listen, 默认 127.0.0.1:10085)
				//   singbox: 直连 sing-box V2Ray API (experimental.v2ray_api.listen, 默认 127.0.0.1:8080)
				// 远程：通过 coredata.Provider → Agent RPC 查询（协议兼容，统一走 XrayAPIOnServer）
				// 仅统计 user>>> 条目，自动排除 inbound>>>api>>> 等 API 流量
				localXrayClient := coredata.NewXrayClient(coredata.ResolveStatsAddr(context.Background(), coredata.StatsAddrDeps{
					SettingGetter: func(ctx context.Context, key string) (string, error) {
						return systemSettingSvc.GetByKey(ctx, key)
					},
					APIListenGetter: func(ctx context.Context) (string, error) {
						full, err := coreConfigSvc.GetFull(ctx, coredata.LocalServerID, "xray")
						if err != nil {
							return "", err
						}
						apiRaw, ok := full["api"]
						if !ok {
							return "", fmt.Errorf("no api section")
						}
						apiMap, ok := apiRaw.(map[string]interface{})
						if !ok {
							return "", fmt.Errorf("api not map")
						}
						listen, ok := apiMap["listen"].(string)
						if !ok || listen == "" {
							return "", fmt.Errorf("no listen")
						}
						return listen, nil
					},
				}))
				// sing-box V2Ray API client。注意：sing-box 与 xray 的 stats protobuf
				// 字段一致，但 gRPC 服务名不同（sing-box 用
				// v2ray.core.app.stats.command.StatsService），必须用 NewV2RayClient，
				// 否则查询一直 Unimplemented，实时速率里 sing-box 部分恒为 0。
				localSingboxClient := coredata.NewV2RayClient(coredata.ResolveStatsAddr(context.Background(), coredata.StatsAddrDeps{
					SettingGetter: func(ctx context.Context, key string) (string, error) {
						return systemSettingSvc.GetByKey(ctx, key)
					},
					V2RayAPIListenGetter: func(ctx context.Context) (string, error) {
						full, err := coreConfigSvc.GetFull(ctx, coredata.LocalServerID, "singbox")
						if err != nil {
							return "", err
						}
						expRaw, ok := full["experimental"]
						if !ok {
							return "", fmt.Errorf("no experimental section")
						}
						expMap, ok := expRaw.(map[string]interface{})
						if !ok {
							return "", fmt.Errorf("experimental not map")
						}
						v2apiRaw, ok := expMap["v2ray_api"]
						if !ok {
							return "", fmt.Errorf("no v2ray_api section")
						}
						v2apiMap, ok := v2apiRaw.(map[string]interface{})
						if !ok {
							return "", fmt.Errorf("v2ray_api not map")
						}
						listen, ok := v2apiMap["listen"].(string)
						if !ok || listen == "" {
							return "", fmt.Errorf("no listen")
						}
						return listen, nil
					},
				}))
				// collectLocalTraffic tries xray first, then sing-box, summing
				// user traffic from whichever core is running. This handles
				// nodes that run xray only, sing-box only, or both.
				collectLocalTraffic := func() (int64, int64) {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					var up, down int64
					// 核心未运行时跳过该核心的探测（本地节点常常只跑其中一个核心）
					xrayRunning := processMgr == nil || processMgr.IsCoreRunning("xray")
					sboxRunning := processMgr == nil || processMgr.IsCoreRunning("singbox")
					// Try xray
					if resp, err := localXrayClient.RawStats(ctx, false); xrayRunning && err == nil {
						if sr, err := coredata.ParseStatsResponse(resp); err == nil {
							for _, u := range sr.Users {
								up += u.Uplink
								down += u.Downlink
							}
						}
					}
					// Try sing-box (V2Ray API is protocol-compatible with xray StatsService)
					if resp, err := localSingboxClient.RawStats(ctx, false); sboxRunning && err == nil {
						if sr, err := coredata.ParseStatsResponse(resp); err == nil {
							for _, u := range sr.Users {
								up += u.Uplink
								down += u.Downlink
							}
						}
					}
					return up, down
				}
				metricsCollector.SetLocalTrafficProvider(collectLocalTraffic)
				// 本地节点的出口网卡累计流量：远程由 Agent 心跳上报，本地没有 Agent，
				// 直接读本机 /proc；节点配置了 egress_interface 就按它取，否则用默认路由网卡。
				metricsCollector.SetLocalEgressProvider(func(serverID int64) (string, int64, int64) {
					iface := ""
					if srv, err := nodeServerRepo.GetByID(context.Background(), serverID); err == nil && srv != nil {
						iface = srv.EgressInterface
					}
					return statsSvc.CollectEgressCounters(iface)
				})
				metricsCollector.SetRemoteTrafficProvider(func(ctx context.Context, serverID int64) (int64, int64) {
					// 通过 coredata.Provider 查询远程节点用户流量
					// 协议兼容：sing-box V2Ray API 使用与 xray 相同的 StatsService protobuf
					p := coredata.NewProvider(serverID, coredata.Options{
						IsLocal: nodeMgrForPhase3.IsLocalServer,
						Remote:  nodeServerSvcInst,
					})
					users, err := p.GetUserTraffic(ctx, serverID)
					if err != nil {
						return 0, 0
					}
					var up, down int64
					for _, u := range users {
						up += u.Uplink
						down += u.Downlink
					}
					return up, down
				})

				go metricsCollector.RunLoop(context.Background())

				// Periodic speed test: run once shortly after startup, then on an
				// interval driven by SPEEDTEST_INTERVAL_MIN (default 5 minutes).
				speedTestMgr := agent.NewSpeedTestManager(nodeServerRepo, nodeMgrForPhase3)
				if iv := os.Getenv("SPEEDTEST_INTERVAL_MIN"); iv != "" {
					if mins, err := strconv.Atoi(iv); err == nil && mins > 0 {
						speedTestMgr = speedTestMgr.WithInterval(time.Duration(mins) * time.Minute)
					}
				}
				go speedTestMgr.RunLoop(context.Background())
				loadBalancer := agent.NewLoadBalancer(nodeServerRepo, nodeMgrForPhase3).WithSpeedTest(speedTestMgr)
				agentUpdater := agent.NewAgentUpdater(nodeServerRepo, nodeMgrForPhase3).WithDataDir(dataDir).WithSettingRepo(systemSettingRepo).WithUpdateSigner(updateSigner)
				// 更新任务看护：卡死任务收割 + 失败自动重试（此前 RunLoop 从未启动，
				// 一旦推送失败任务就永久停在 downloading，且阻塞后续推送）。
				go agentUpdater.RunLoop(context.Background())

				nodeMgrForPhase3.SetMetricsCollector(metricsCollector)
				nodeMgrForPhase3.SetAgentUpdater(agentUpdater)
				nodeMgrForPhase3.SetUpdateSigner(updateSigner)
				nodeMgrForPhase3.SetRateLimitSyncer(rateLimitSvcInst)
				// Wire WAF syncer so remote nodes get WAF rules on reconnect
				nodeMgrForPhase3.SetWAFSyncer(wafSvcInst)
				// Wire geo rule syncer so remote nodes get geoip.dat/geosite.dat on reconnect
				nodeMgrForPhase3.SetGeoRuleSyncer(geoRuleSvcInst)
				// Wire node lister so WAF can push to all nodes
				wafSvcInst.SetNodeLister(nodeServerRepo)
				// NOTE: The automatic migration that flipped node rule merge_mode from
				// "replace" to "append" has been removed. It was overriding the user's
				// explicit merge_mode choice on every restart. The merge_mode is now
				// fully user-controlled and persisted correctly via Upsert.

				// Wire DataSyncBuilder: reads panel DB tables → builds SyncDataRequest → sends to Agent
				// Also generates final runtime config via PrepareFullConfig so Agent
				// doesn't need to re-implement the config preparation pipeline.
				dataSyncProvider := configsyncSvc.NewDataSyncBuilder(
					configsyncSvc.NewRepositoryDataProvider(
						coreConfigRepo,
						inboundConfigRepo,
						outboundConfigRepo,
						warpRepo,
						shareDomainRepo,
					).WithCertificateProvider(certRepoForNodeServer, nodeServerRepo).WithProxySiteProvider(proxySiteRepo, caddySiteRepo, nginxSiteRepo).WithSystemSettingProvider(systemSettingRepo).WithChainRepos(
						repository.NewChainLinkRepository(database),
						repository.NewExternalNodeRepository(database),
					).WithExternalNodeServerRepo(
						repository.NewExternalNodeServerRepository(database),
					).WithCoreGuardianRepos(svcRepo, guardianRepo),
				).WithConfigProviders(coreConfigSvc, inboundConfigSvc, outboundConfigSvc).WithLogModeProvider(logManageSvc).WithServerRepo(nodeServerRepo).WithChainLinkProvider(
					// 必须复用上面（758 行）已注入 inboundRepo / extServerRepo 的那个生成器。
					// 这里曾经**另起了一个没接线的实例**：v2.0 起所有集群出口都要"选出口节点上
					// 已有的入站"，生成时要读 inbound_configs（协议/端口/传输/凭据）—— 未接线时
					// buildOutboundFromExitInbound 直接返回 "inbound repository not wired"，
					// **远程节点（含镜像）的链式出站整段丢失**；入口核心探测也退化成 xray，
					// sing-box 入口被误判成 xray → xray/sing-box 混合链式静默失效。
					chainLinkGen,
				).WithEndpointProvider(endpointConfigSvc).WithRulesDir(filepath.Join(dataDir, "rules"))
				nodeMgrForPhase3.SetDataSyncProvider(dataSyncProvider)
				nodeMgrForPhase3.SetProxyCertCollector(dataSyncProvider)

				// Set proxy settings provider for per-node nginx/caddy settings sync
				nodeMgrForPhase3.SetProxySettingsProvider(&proxySettingsProvider{
					settingStore: systemSettingRepo,
				})

				nodeServerSvcInst.
					WithMetricsCollector(metricsCollector).
					WithSpeedTestManager(speedTestMgr).
					WithLoadBalancer(loadBalancer).
					WithAgentUpdater(agentUpdater)

				// Create and wire the traffic quota service for monthly traffic monitoring
				trafficQuotaSvc := nodeServerSvc.NewNodeTrafficQuotaService(
					database,
					nodeServerRepo,
					nodeMgrForPhase3,
				)
				nodeServerSvcInst.WithTrafficQuotaService(trafficQuotaSvc)
				nodeMgrForPhase3.SetTrafficQuotaProcessor(trafficQuotaSvc)

				// Wire node traffic quota service into client auth for GET /client-auth/traffic-history
				clientauthSvcInst.SetTrafficQuotaSvc(trafficQuotaSvc)

				// Start the traffic quota checker in the background
				go trafficQuotaSvc.Start(context.Background())

				// Wire trafficsync to also accumulate node-level monthly traffic
				trafficSyncSvc.SetNodeAccumulator(trafficQuotaSvc)

				// Inject sing-box V2Ray API address into trafficsync so it can
				// also collect traffic from sing-box inbounds (protocol-compatible
				// with xray's StatsService gRPC).
				sbStatsAddr := coredata.ResolveStatsAddr(context.Background(), coredata.StatsAddrDeps{
					SettingGetter: func(ctx context.Context, key string) (string, error) {
						return systemSettingSvc.GetByKey(ctx, key)
					},
					V2RayAPIListenGetter: func(ctx context.Context) (string, error) {
						full, err := coreConfigSvc.GetFull(ctx, coredata.LocalServerID, "singbox")
						if err != nil {
							return "", err
						}
						expRaw, ok := full["experimental"]
						if !ok {
							return "", fmt.Errorf("no experimental section")
						}
						expMap, ok := expRaw.(map[string]interface{})
						if !ok {
							return "", fmt.Errorf("experimental not map")
						}
						v2apiRaw, ok := expMap["v2ray_api"]
						if !ok {
							return "", fmt.Errorf("no v2ray_api section")
						}
						v2apiMap, ok := v2apiRaw.(map[string]interface{})
						if !ok {
							return "", fmt.Errorf("v2ray_api not map")
						}
						listen, ok := v2apiMap["listen"].(string)
						if !ok || listen == "" {
							return "", fmt.Errorf("no listen")
						}
						return listen, nil
					},
				})
				trafficSyncSvc.SetSingboxStatsAddr(sbStatsAddr)

				// Start traffic event consumer for remote node traffic (Agent → Panel via heartbeat stream)
				// This consumes TrafficEvent from the NodeServerManager's onTraffic channel
				// and persists remote node traffic deltas to the database.
				if sharedNodeMgr != nil {
					trafficEventConsumer := agent.NewTrafficEventConsumer(
						sharedNodeMgr, nil, inboundConfigSvc,
					).WithServerRepo(nodeServerRepo).WithNodeAccumulator(trafficQuotaSvc)
					go trafficEventConsumer.Start(context.Background())
				}

				// Supplementary repos wiring
				auditLogRepo := repository.NewNodeAuditLogRepository(database)
				tagRepo := repository.NewServerTagRepository(database)
				distQueueRepo := repository.NewCertDistributionQueueRepository(database)
				crlRepoForSvc := revocationRepo         // reuse the already-created revocation repo
				certRepoForSvc := certRepoForNodeServer // reuse the already-created cert repo

				nodeServerSvcInst.
					WithAuditLogRepo(auditLogRepo).
					WithTagRepo(tagRepo).
					WithDistQueueRepo(distQueueRepo).
					WithCertRepo(certRepoForSvc).
					WithCRLRepo(crlRepoForSvc).
					WithDB(database)
			}

			nodeServerH := nodeServerHandler.NewHandler(nodeServerSvcInst)
			// 面板本机 = 一个节点 ✓：**关联到它的证书**要落地成文件 ✓（跟 Agent 一样 ✓），
			// 其它证书只留库里那一份 ✓（用户口径：存数据库就是了 ✓）。
			nodeServerHandler.LandLocalCertFilesFn = func(ctx context.Context, certID int64) error {
				_, lerr := certSvc.LandCertificateFiles(ctx, certID)
				return lerr
			}
			// 手动"分发"后刷新面板本机已有副本（仅本机落地过的 ✓）+ 重启本机代理 ✓
			nodeServerHandler.SyncLocalCertCopyFn = func(ctx context.Context, certID int64) {
				if certSvc == nil {
					return
				}
				if lerr := certSvc.SyncLocalCopyIfLanded(ctx, certID); lerr != nil {
					log.Printf("[cert] 刷新本机证书副本失败（cert %d）：%v", certID, lerr)
					return
				}
				reloadLocalProxiesAfterCertRefresh(certID)
			}
			nodeServerH.SetCoreConfigService(coreConfigSvc)
			// routing 段保存后由服务端热下发到运行中的 xray（失败不重启核心）。
			nodeServerH.SetRoutingApplier(xrayApply)
			nodeServerH.SetInboundConfigService(inboundConfigSvc)
			nodeServerH.SetOutboundConfigService(outboundConfigSvc)
			nodeServerH.SetEndpointConfigService(endpointConfigSvc)
			nodeServerH.SetProxyHandler(proxyH)
			nodeServerH.SetGeoRuleService(geoRuleSvcInst)
			nodeServerH.SetChainLinkRepository(repository.NewChainLinkRepository(database))
			// 手动"同步配置"也要带上链式出站（复用上面已接线的生成器）
			nodeServerH.SetChainLinkProvider(chainLinkGen)

			// Wire up NodeOperator so proxy/caddy/nginx handlers can route
			// operations (start/stop/restart/reload, config sync, status)
			// to remote nodes via gRPC.
			proxyH.SetNodeOperator(nodeServerSvcInst)
			caddyH.SetNodeOperator(nodeServerSvcInst)
			nginxH.SetNodeOperator(nodeServerSvcInst)
			processH.SetNodeOperator(nodeServerSvcInst)
			wafH.SetNodeOperator(&wafNodeOperatorAdapter{svc: nodeServerSvcInst, mgr: sharedNodeMgr})
			wafH.SetProxyManager(&wafProxyReloaderAdapter{mgr: proxyMgr})

			// 节点（含远程）安装/更新 nginx 或 caddy 后：补齐规则并立即下发到该节点。
			// 远程安装是异步任务，这里只负责把规则推过去（文件与二进制互不覆盖）。
			nodeServerSvcInst.SetOnProxyInstalled(func(ctx context.Context, serverID int64, proxyType string) {
				if proxyType != "nginx" && proxyType != "caddy" {
					return
				}
				go func() {
					bg, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
					defer cancel()
					if err := wafSvcInst.EnsureInitialized(bg); err != nil {
						log.Printf("[WAF] post-install ensure rules for server %d failed: %v", serverID, err)
					}
					if nodeServerSvcInst.IsLocalServer(bg, serverID) {
						if err := wafSvcInst.LandRulesForServer(bg, 1); err != nil {
							log.Printf("[WAF] post-install land rules (local) failed: %v", err)
						}
						return
					}
					if err := wafSvcInst.SyncToNode(bg, serverID); err != nil {
						log.Printf("[WAF] post-install push rules to server %d failed: %v", serverID, err)
					}
				}()
			})

			// Inject SyncData hook so traffic reset also pushes inbound_configs
			// table to remote Agent's local SQLite DB.
			syncDataHook := &syncDataHookAdapter{nodeServerSvc: nodeServerSvcInst}
			inboundCfgH.SetSyncDataHook(syncDataHook)

			// Inject mirror checker so inbound write operations on mirror
			// nodes are rejected (mirror configs are read-only).
			inboundCfgH.SetMirrorChecker(&mirrorCheckerAdapter{nodeServerSvc: nodeServerSvcInst})

			// Wire nodeServerSvc into the configSyncHookAdapter so that
			// inbound config changes also trigger mirror node sync.
			inboundSyncHook.nodeServerSvc = nodeServerSvcInst
			outboundSyncHook.nodeServerSvc = nodeServerSvcInst

			// 注入「核心重载」能力：sing-box 的 v2ray API 只有 StatsService，
			// 不支持 xray 那样的 AlterInbound 热加用户，用户变更只能
			// 「重新生成并下发配置 + 重启核心」才能生效。
			if inboundMgr != nil {
				inboundMgr.SetCoreReloader(func(ctx context.Context, serverID int64, coreType string) error {
					if coreType == "" {
						coreType = "singbox"
					}
					// 1) 按核心重新生成并下发配置。
					//    注意：SyncServerData(applyAndStart=true) 内部只生成 xray
					//    配置（coreType 硬编码为 xray），sing-box 的配置不会更新，
					//    因此这里必须走 configsync 的按核心同步入口。
					if configSyncSvc == nil {
						return fmt.Errorf("config sync service not available")
					}
					if err := configSyncSvc.SyncServerCore(ctx, serverID, coreType); err != nil {
						return fmt.Errorf("sync %s config for server %d: %w", coreType, serverID, err)
					}
					// 2) 远端节点：SyncConfig 只负责写文件，需要显式重启核心才会
					//    加载新用户（sing-box 的 v2ray API 没有热加接口）。
					//    本地节点在 SyncServerCore 内已 RestartIfRunning，不重复重启。
					if serverID != 1 && nodeServerSvcInst != nil {
						if err := nodeServerSvcInst.ControlCore(ctx, serverID, coreType, "restart"); err != nil {
							return fmt.Errorf("restart core: %w", err)
						}
					}
					return nil
				})
			}

			// Inject config sync hook into chainlink handler so that
			// chain_links mutations automatically
			// trigger config regeneration and push to affected nodes
			// (design doc §13.2).
			chainSyncHook := &configSyncHookAdapter{syncSvc: configSyncSvc, nodeServerSvc: nodeServerSvcInst}
			chainLinkH.SetConfigSyncHook(chainSyncHook)

			// Inject traffic reset hook so subscription/client reset propagates
			// to inbound configs and remote Agent nodes.
			trafficHook := &trafficResetHookAdapter{inboundSvc: inboundConfigSvc, syncSvc: configSyncSvc, nodeServerSvc: nodeServerSvcInst}
			subSvc.SetTrafficResetHook(trafficHook)
			clientSvcInst.SetTrafficResetHook(trafficHook)

			// Inject the user syncer so the quota/expiry enforcer can block users at
			// the proxy cores, and start the periodic enforcement scan.
			if sharedUserSyncer != nil {
				subSvc.SetUserSyncer(sharedUserSyncer)
				subSvc.StartEnforcer(context.Background(), 5*time.Minute)
			}
			// Node servers: administrative surface (delete, certificate
			// distribution, core control, data sync). Gated at admin; the few
			// most destructive routes are additionally restricted to super_admin.
			nodeServersGroup := protected.Group("/node-servers")
			nodeServersGroup.Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				nodeServersGroup.GET("", nodeServerH.List)
				nodeServersGroup.POST("", nodeServerH.Create)
				nodeServersGroup.GET("/ca-cert", nodeServerH.GetCACert)
				nodeServersGroup.GET("/ca-status", nodeServerH.GetCAStatus)
				nodeServersGroup.POST("/distribute-cert", nodeServerH.DistributeCertificateToAll)
				nodeServersGroup.POST("/migrate-cert", nodeServerH.MigrateCertificate)
				nodeServersGroup.GET("/:id", nodeServerH.GetByID)
				nodeServersGroup.PUT("/:id", nodeServerH.Update)
				nodeServersGroup.DELETE("/:id", nodeServerH.Delete)
				nodeServersGroup.POST("/:id/bootstrap-token", nodeServerH.GenerateBootstrapToken)
				nodeServersGroup.POST("/:id/revoke-cert", nodeServerH.RevokeAgentCertificate)
				nodeServersGroup.POST("/:id/distribute-cert", nodeServerH.DistributeCertificate)
				// Phase 3: Node Types & Chain Proxy
				nodeServersGroup.GET("/:id/failover-status", nodeServerH.GetFailoverStatus)
				nodeServersGroup.GET("/:id/recover-mode", nodeServerH.GetServerRecoverMode)
				nodeServersGroup.PUT("/:id/recover-mode", nodeServerH.SetServerRecoverMode)
				nodeServersGroup.POST("/failover-check", nodeServerH.TriggerFailoverCheck)
				nodeServersGroup.POST("/:id/sync-mirror", nodeServerH.SyncMirror)
				nodeServersGroup.GET("/:id/mirror-status", nodeServerH.GetMirrorStatus)
				nodeServersGroup.GET("/:id/chain-config", nodeServerH.GenerateChainConfig)
				nodeServersGroup.GET("/:id/chain-health", nodeServerH.GetChainHealthStatus)
				nodeServersGroup.GET("/billable", nodeServerH.ListBillableServers)
				nodeServersGroup.POST("/validate-chain-config", nodeServerH.ValidateChainConfig)
				// Phase 4: User Sync & Traffic Aggregation
				nodeServersGroup.POST("/users/sync", nodeServerH.SyncUser)
				nodeServersGroup.DELETE("/users/:client_id", nodeServerH.SyncUserRemoval)
				nodeServersGroup.GET("/users/retry-queue", nodeServerH.GetRetryQueueStatus)
				nodeServersGroup.POST("/users/retry-queue/process", nodeServerH.ProcessRetryQueue)
				nodeServersGroup.GET("/traffic/stats", nodeServerH.GetTrafficStats)
				// Phase 5: Dashboard & Enhancements
				nodeServersGroup.GET("/dashboard", nodeServerH.GetDashboardStatus)
				nodeServersGroup.POST("/recommend-region", nodeServerH.RecommendRegion)
				nodeServersGroup.GET("/:id/install-script", nodeServerH.GetAgentInstallScript)

				// Phase 6: Advanced Features
				nodeServersGroup.GET("/:id/metrics-history", nodeServerH.GetMetricsHistory)
				nodeServersGroup.GET("/metrics/aggregated", nodeServerH.GetAggregatedMetrics)
				nodeServersGroup.POST("/:id/speed-test", nodeServerH.TestServerSpeed)
				nodeServersGroup.POST("/speed-test-all", nodeServerH.TestAllServersSpeed)
				nodeServersGroup.GET("/speed-test-results", nodeServerH.GetSpeedTestResults)
				nodeServersGroup.POST("/select-nodes", nodeServerH.SelectNodesForSubscription)
				nodeServersGroup.POST("/:id/update-agent", nodeServerH.UpdateAgent)
				nodeServersGroup.POST("/update-all-agents", nodeServerH.UpdateAllAgents)
				nodeServersGroup.GET("/pending-agent-updates", nodeServerH.GetPendingAgentUpdates)
				// 节点安全体检（只读）
				nodeServersGroup.GET("/checkup/summary", nodeCheckupH.Summary)
				nodeServersGroup.GET("/:id/checkup", nodeCheckupH.GetNodeReport)
				// 完整调优/加固 Markdown（整段复制用）
				nodeServersGroup.GET("/:id/checkup/guide", nodeCheckupH.GetGuide)

				// Supplementary: Server Management
				nodeServersGroup.GET("/:id/status", nodeServerH.GetServerStatus)
				nodeServersGroup.GET("/:id/online-users", nodeH.GetOnlineUsers)
				// sing-box 实时连接（clash_api /connections，仅本机节点）
				nodeServersGroup.GET("/:id/singbox/connections", nodeH.GetSingboxConnections)
				nodeServersGroup.GET("/online-summary", nodeH.GetOnlineSummary)
				nodeServersGroup.GET("/online-users", nodeH.GetAllOnlineUsers)
				// Stop/control the core process — most destructive, super_admin only.
				nodeServersGroup.Group("").Use(middleware.RequireRole(domainuser.RoleSuperAdmin)).POST("/:id/control", nodeServerH.ControlCore)
				nodeServersGroup.POST("/:id/sync", nodeServerH.SyncServerConfig)
				nodeServersGroup.GET("/:id/bootstrap-cmd", nodeServerH.GetBootstrapCommand)
				nodeServersGroup.PUT("/:id/node-type", nodeServerH.UpdateNodeType)
				nodeServersGroup.POST("/:id/failover", nodeServerH.TriggerServerFailover)
				nodeServersGroup.POST("/:id/standby-sync", nodeServerH.SyncStandby)
				nodeServersGroup.GET("/:id/certificates", nodeServerH.ListServerCertificates)
				nodeServersGroup.POST("/:id/certificates/:cid", nodeServerH.AssociateCertificate)
				nodeServersGroup.DELETE("/:id/certificates/:cid", nodeServerH.DissociateCertificate)

				// Rate Limit Config
				nodeServersGroup.GET("/:id/rate-limit", rateLimitH.GetConfig)
				nodeServersGroup.PUT("/:id/rate-limit", rateLimitH.UpdateConfig)
				nodeServersGroup.GET("/:id/rate-limit/status", rateLimitH.GetStatus)

				// Supplementary: Agent Degradation & Reconnect
				nodeServersGroup.GET("/:id/degradation-status", nodeServerH.GetDegradationStatus)
				nodeServersGroup.POST("/:id/force-reconnect", nodeServerH.ForceReconnect)

				// Binary & Proxy Installation (local + remote via Agent)
				nodeServersGroup.POST("/:id/binaries/install", nodeServerH.InstallBinary)
				nodeServersGroup.GET("/:id/binaries", nodeServerH.ListBinaries)
				nodeServersGroup.GET("/:id/binaries/releases", nodeServerH.ListReleases)
				nodeServersGroup.GET("/:id/proxy-status", nodeServerH.GetRemoteProxyStatus)

				// Binary Commands (key generation, interface listing)
				nodeServersGroup.POST("/:id/binaries/x25519-key", nodeServerH.GenerateX25519Key)
				nodeServersGroup.POST("/:id/binaries/reality-key", nodeServerH.GenerateRealityKey)
				// 由已有私钥推导公钥（sing-box 入站只存私钥，编辑器/分享链接需要 pbk）
				nodeServersGroup.POST("/:id/binaries/reality-public-key", nodeServerH.DeriveRealityPublicKey)
				nodeServersGroup.POST("/:id/binaries/mldsa65-key", nodeServerH.GenerateMldsa65Key)
				nodeServersGroup.POST("/:id/binaries/wg-key", nodeServerH.GenerateWgKey)
				nodeServersGroup.POST("/:id/binaries/ech-generate", nodeServerH.GenerateEchKeys)
				// sing-box ECH：generate ech-keypair（ECH CONFIGS 公开配置 + ECH KEYS 服务端密钥）
				nodeServersGroup.POST("/:id/binaries/ech-keypair", nodeServerH.GenerateEchKeypair)
				nodeServersGroup.POST("/:id/binaries/vlessenc", nodeServerH.GenerateVlessEnc)
				nodeServersGroup.GET("/:id/binaries/interfaces", nodeServerH.ListInterfaces)

				// Supplementary: Node Traffic Quota
				nodeServersGroup.GET("/:id/traffic-usage", nodeServerH.GetTrafficUsage)
				nodeServersGroup.GET("/:id/traffic-history", nodeServerH.GetTrafficHistory)
				nodeServersGroup.POST("/:id/traffic-resume", nodeServerH.ResumeTrafficSuspended)

				// Supplementary: Node Tags
				nodeServersGroup.GET("/:id/tags", nodeServerH.ListServerTags)
				nodeServersGroup.POST("/:id/tags", nodeServerH.AddServerTag)
				nodeServersGroup.DELETE("/:id/tags/:tagKey", nodeServerH.RemoveServerTag)

				// Node-server-scoped Protocol Config Management
				// These routes allow managing protocol config per node server.
				// GET operations read from panel DB; Save operations sync to target node.
				nodeServersGroup.GET("/:id/protocols", nodeServerH.ListProtocols)
				nodeServersGroup.GET("/:id/protocols/:coreType", nodeServerH.GetProtocol)
				nodeServersGroup.PUT("/:id/protocols/:coreType", nodeServerH.SaveProtocol)
				nodeServersGroup.GET("/:id/protocols/:coreType/section/:section", nodeServerH.GetProtocolSection)
				nodeServersGroup.PUT("/:id/protocols/:coreType/section/:section", nodeServerH.SaveProtocolSection)
				nodeServersGroup.POST("/:id/protocols/:coreType/validate", nodeServerH.ValidateProtocol)
				// 创建入站/端点时取一个该节点未占用的端口（避免同端口 TCP/UDP 重复）
				nodeServersGroup.GET("/:id/free-port", nodeServerH.GetFreePort)
				nodeServersGroup.GET("/:id/protocols/:coreType/config-file", nodeServerH.GetConfigFile)

				// Node-server-scoped Proxy Management
				// These routes allow managing proxy (Caddy/Nginx) per node server.
				nodeServersGroup.GET("/:id/proxy/status", nodeServerH.GetProxyStatus)
				nodeServersGroup.POST("/:id/proxy/control", nodeServerH.ControlProxy)
				nodeServersGroup.POST("/:id/proxy/sync", nodeServerH.SyncProxyConfig)

				// Node-server-scoped Proxy Site Management (Caddy/Nginx)
				// Proxy sites, SNI, L4, log settings are all per-node now.
				nodeServersGroup.GET("/:id/proxy/sites", proxyH.ListSites)
				nodeServersGroup.POST("/:id/proxy/sites", proxyH.CreateSite)
				nodeServersGroup.PUT("/:id/proxy/sites/:siteId", proxyH.UpdateSite)
				nodeServersGroup.DELETE("/:id/proxy/sites/:siteId", proxyH.DeleteSite)
				nodeServersGroup.POST("/:id/proxy/generate-config", proxyH.GenerateConfig)
				nodeServersGroup.GET("/:id/proxy/config", proxyH.GetConfig)
				nodeServersGroup.PUT("/:id/proxy/config", proxyH.UpdateConfig)
				nodeServersGroup.GET("/:id/proxy/sni-settings", proxyH.GetSNISettings)
				nodeServersGroup.POST("/:id/proxy/sni-settings", proxyH.SaveSNISettings)
				nodeServersGroup.POST("/:id/proxy/batch-update-ports", proxyH.BatchUpdatePorts)
				nodeServersGroup.DELETE("/:id/proxy/sni-rules", proxyH.DeleteAllSNI)
				nodeServersGroup.POST("/:id/proxy/sni-rules/toggle", proxyH.ToggleSNI)
				nodeServersGroup.GET("/:id/proxy/l4-settings", proxyH.GetL4Settings)
				nodeServersGroup.POST("/:id/proxy/l4-settings", proxyH.SaveL4Settings)
				nodeServersGroup.DELETE("/:id/proxy/l4-rules", proxyH.DeleteAllL4)
				nodeServersGroup.POST("/:id/proxy/guardian", proxyH.UpdateGuardian)
				nodeServersGroup.GET("/:id/proxy/log-settings", proxyH.GetLogSettings)
				nodeServersGroup.POST("/:id/proxy/log-settings", proxyH.SaveLogSettings)
				nodeServersGroup.GET("/:id/proxy/nginx-settings", proxyH.GetNginxSettings)
				nodeServersGroup.POST("/:id/proxy/nginx-settings", proxyH.SaveNginxSettings)
				nodeServersGroup.POST("/:id/proxy/install", nodeServerH.InstallProxy)
				nodeServersGroup.GET("/:id/proxy/releases", proxyH.ListReleases)
				nodeServersGroup.POST("/:id/proxy/download", proxyH.DownloadVersion)
				nodeServersGroup.POST("/:id/proxy/start", proxyH.Start)
				nodeServersGroup.POST("/:id/proxy/stop", proxyH.Stop)
				nodeServersGroup.POST("/:id/proxy/restart", proxyH.Restart)
				nodeServersGroup.POST("/:id/proxy/reload", proxyH.Reload)

				// Caddy site management (per node)
				nodeServersGroup.GET("/:id/caddy/sites", caddyH.ListSites)
				nodeServersGroup.POST("/:id/caddy/sites", caddyH.CreateSite)
				nodeServersGroup.POST("/:id/caddy/preview-site", caddyH.PreviewSite)
				nodeServersGroup.PUT("/:id/caddy/sites/:siteId", caddyH.UpdateSite)
				nodeServersGroup.DELETE("/:id/caddy/sites/:siteId", caddyH.DeleteSite)
				nodeServersGroup.POST("/:id/caddy/import", caddyH.ImportSites)
				nodeServersGroup.POST("/:id/caddy/generate-config", caddyH.GenerateConfig)
				nodeServersGroup.POST("/:id/caddy/save-and-apply", caddyH.SaveAndApply)
				nodeServersGroup.GET("/:id/caddy/sni-settings", caddyH.GetSNISettings)
				nodeServersGroup.POST("/:id/caddy/sni-settings", caddyH.SaveSNISettings)
				nodeServersGroup.POST("/:id/caddy/sni-rules/toggle", caddyH.ToggleSNI)
				nodeServersGroup.DELETE("/:id/caddy/sni-rules", caddyH.DeleteAllSNI)
				nodeServersGroup.POST("/:id/caddy/batch-update-ports", caddyH.BatchUpdatePorts)
				nodeServersGroup.POST("/:id/caddy/batch-update-log-enabled", caddyH.BatchUpdateLogEnabled)
				nodeServersGroup.DELETE("/:id/caddy/l4-rules", caddyH.DeleteAllL4)

				// Nginx site management (per node)
				nodeServersGroup.GET("/:id/nginx/sites", nginxH.ListSites)
				nodeServersGroup.POST("/:id/nginx/sites", nginxH.CreateSite)
				nodeServersGroup.POST("/:id/nginx/preview-site", nginxH.PreviewSite)
				nodeServersGroup.PUT("/:id/nginx/sites/:siteId", nginxH.UpdateSite)
				nodeServersGroup.DELETE("/:id/nginx/sites/:siteId", nginxH.DeleteSite)
				nodeServersGroup.POST("/:id/nginx/import", nginxH.ImportSites)
				nodeServersGroup.POST("/:id/nginx/generate-config", nginxH.GenerateConfig)
				nodeServersGroup.POST("/:id/nginx/save-and-apply", nginxH.SaveAndApply)
				nodeServersGroup.GET("/:id/nginx/settings", nginxH.GetSettings)
				nodeServersGroup.POST("/:id/nginx/settings", nginxH.SaveSettings)
				nodeServersGroup.POST("/:id/nginx/ssl/generate", nginxH.GenerateSSLFiles)
				nodeServersGroup.POST("/:id/nginx/sni-rules/toggle", nginxH.ToggleSNI)
				nodeServersGroup.DELETE("/:id/nginx/sni-rules", nginxH.DeleteAllSNI)
				nodeServersGroup.POST("/:id/nginx/batch-update-ports", nginxH.BatchUpdatePorts)
				nodeServersGroup.DELETE("/:id/nginx/l4-rules", nginxH.DeleteAllL4)

				// Unified WAF Management (database-backed, shared nginx/caddy)
				// Per-node WAF config
				nodeServersGroup.GET("/:id/waf/config", wafH.GetConfig)
				nodeServersGroup.PUT("/:id/waf/config", wafH.SaveConfig)
				nodeServersGroup.GET("/:id/waf/rules", wafH.ListNodeRules)
				nodeServersGroup.GET("/:id/waf/rules/:name", wafH.GetNodeRule)
				nodeServersGroup.PUT("/:id/waf/rules/:name", wafH.SaveNodeRule)
				nodeServersGroup.DELETE("/:id/waf/rules/:name", wafH.DeleteNodeRule)
				nodeServersGroup.GET("/:id/waf/domain-config", wafH.ListDomainConfigs)
				nodeServersGroup.PUT("/:id/waf/domain-config", wafH.SaveDomainConfigsBulk)
				nodeServersGroup.GET("/:id/waf/domain-config/:domain", wafH.GetDomainConfig)
				nodeServersGroup.PUT("/:id/waf/domain-config/:domain", wafH.SaveDomainConfig)
				nodeServersGroup.DELETE("/:id/waf/domain-config/:domain", wafH.DeleteDomainConfig)
				nodeServersGroup.GET("/:id/waf/domain-rules", wafH.ListDomainRuleDirs)
				nodeServersGroup.GET("/:id/waf/domain-rules/:domain/:name", wafH.GetDomainRuleFile)
				nodeServersGroup.PUT("/:id/waf/domain-rules/:domain/:name", wafH.SaveDomainRuleFile)
				nodeServersGroup.GET("/:id/waf/domain-status", wafH.GetDomainStatus)
				nodeServersGroup.POST("/:id/waf/enable-domain", wafH.EnableDomain)
				nodeServersGroup.POST("/:id/waf/disable-domain", wafH.DisableDomain)
				nodeServersGroup.POST("/:id/waf/sync", wafH.SyncToNode)
				nodeServersGroup.POST("/:id/waf/push", wafH.PushToNode)
				nodeServersGroup.GET("/:id/waf/status", wafH.GetWAFStatus)
				nodeServersGroup.PUT("/:id/waf/status", wafH.SetWAFStatus)

				// Inbound Configs (per node)
				nodeServersGroup.GET("/:id/inbound-configs", inboundCfgH.List)
				// 该节点上（xray + sing-box）已占用的 Server Names，供编辑器标记「已使用」
				nodeServersGroup.GET("/:id/used-server-names", inboundCfgH.UsedServerNames)
				// 该节点已启用的端口跳跃规则 + 空闲段建议，供编辑器提前标出冲突段
				nodeServersGroup.GET("/:id/port-hop/rules", inboundCfgH.PortHopRules)
				nodeServersGroup.POST("/:id/inbound-configs", inboundCfgH.Create)
				nodeServersGroup.GET("/:id/inbound-configs/:cfgId", inboundCfgH.Get)
				// 该入站逐用户的分享链接（与订阅同源：subscriptionView + resolveHostPort +
				// finalMaskWithPortHop + sharelink.Generate），供编辑器二维码/复制使用
				nodeServersGroup.GET("/:id/inbound-configs/:cfgId/share-links", publicSubH.InboundShareLinks)
				nodeServersGroup.PUT("/:id/inbound-configs/:cfgId", inboundCfgH.Update)
				nodeServersGroup.DELETE("/:id/inbound-configs/:cfgId", inboundCfgH.Delete)
				nodeServersGroup.POST("/:id/inbound-configs/:cfgId/users/:email/pause", inboundCfgH.PauseUser)
				nodeServersGroup.POST("/:id/inbound-configs/:cfgId/users/:email/resume", inboundCfgH.ResumeUser)
				nodeServersGroup.POST("/:id/inbound-configs/reset-all-traffic", inboundCfgH.ResetAllTraffic)

				// Outbound Configs (per node)
				nodeServersGroup.GET("/:id/outbound-configs", outboundCfgH.List)
				nodeServersGroup.POST("/:id/outbound-configs", outboundCfgH.Create)
				nodeServersGroup.GET("/:id/outbound-configs/:cfgId", outboundCfgH.Get)
				nodeServersGroup.PUT("/:id/outbound-configs/:cfgId", outboundCfgH.Update)
				nodeServersGroup.DELETE("/:id/outbound-configs/:cfgId", outboundCfgH.Delete)
				nodeServersGroup.PUT("/:id/outbound-configs/reorder", outboundCfgH.Reorder)

				// 路由地区预设导入（CN/RU/IR → 可选取已存在出站，或显式创建 WARP/MASQUE）
				nodeServersGroup.GET("/:id/routing-presets/outbound-tags", routingPresetH.OutboundTags)
				nodeServersGroup.POST("/:id/routing-presets/import", routingPresetH.Import)

				// Endpoint Configs (per node — WireGuard/Tailscale/OpenConnect/OpenVPN)
				nodeServersGroup.GET("/:id/endpoint-configs", endpointCfgH.List)
				nodeServersGroup.POST("/:id/endpoint-configs", endpointCfgH.Create)
				nodeServersGroup.GET("/:id/endpoint-configs/:cfgId", endpointCfgH.Get)
				nodeServersGroup.PUT("/:id/endpoint-configs/:cfgId", endpointCfgH.Update)
				nodeServersGroup.DELETE("/:id/endpoint-configs/:cfgId", endpointCfgH.Delete)

				// Services (per node) — service management with process control
				nodeServersGroup.GET("/:id/services", svcH.List)
				nodeServersGroup.POST("/:id/services", svcH.Create)
				nodeServersGroup.GET("/:id/services/:serviceId", svcH.GetByID)
				nodeServersGroup.PUT("/:id/services/:serviceId", svcH.Update)
				nodeServersGroup.DELETE("/:id/services/:serviceId", svcH.Delete)
				nodeServersGroup.GET("/:id/services/:serviceId/endpoints", svcH.ListEndpoints)
				nodeServersGroup.POST("/:id/services/:serviceId/endpoints", svcH.CreateEndpoint)
				nodeServersGroup.PUT("/:id/services/:serviceId/endpoints/:endpointId", svcH.UpdateEndpoint)
				nodeServersGroup.DELETE("/:id/services/:serviceId/endpoints/:endpointId", svcH.DeleteEndpoint)

				// Process management (per node service)
				nodeServersGroup.POST("/:id/services/:serviceId/start", processH.Start)
				nodeServersGroup.POST("/:id/services/:serviceId/stop", processH.Stop)
				nodeServersGroup.POST("/:id/services/:serviceId/restart", processH.Restart)
				nodeServersGroup.GET("/:id/services/:serviceId/process-status", processH.GetProcessStatus)
				nodeServersGroup.PUT("/:id/services/:serviceId/guardian", processH.UpdateGuardian)
				nodeServersGroup.GET("/:id/services/:serviceId/crash-logs", processH.GetCrashLogs)
				nodeServersGroup.GET("/:id/services/:serviceId/crash-logs/:logId", processH.GetCrashLog)
				nodeServersGroup.DELETE("/:id/services/:serviceId/crash-logs", processH.ClearCrashLogs)
				nodeServersGroup.GET("/:id/services/process-status", processH.ListAllProcessStatuses)

				// Geo Rules — global rule source and file management (migrated from per-node to global)
				// These are now under /api/v1/geo-rules/* (no node-servers/:id prefix)
				// Per-node push endpoint stays under node-servers for backwards compat
				nodeServersGroup.POST("/:id/geo-rules/push", geoRuleH.PushToNode)

				// WARP (per node) — each node has its own independent WARP configs
				nodeServersGroup.GET("/:id/warp", warpH.List)
				nodeServersGroup.GET("/:id/warp/status", warpH.Status)
				nodeServersGroup.POST("/:id/warp/register", warpH.Register)
				// MASQUE 注册（两步流程）与一键创建出站，和旧 WireGuard 注册并存。
				nodeServersGroup.POST("/:id/warp/masque/register", warpH.RegisterMasque)
				nodeServersGroup.POST("/:id/warp/:warpId/masque-outbound", warpH.CreateMasqueOutbound)
				nodeServersGroup.POST("/:id/warp/generate-config", warpH.GenerateConfig)
				nodeServersGroup.GET("/:id/warp/config", warpH.GetConfig)
				nodeServersGroup.DELETE("/:id/warp/:warpId", warpH.Delete)

				// Share Domain Configs (per node — direct domains only)
				nodeServersGroup.GET("/:id/share-domains", shareDomainH.ListByServer)
				nodeServersGroup.POST("/:id/share-domains", shareDomainH.Create)
				nodeServersGroup.PUT("/:id/share-domains/:domainId", shareDomainH.Update)
				nodeServersGroup.DELETE("/:id/share-domains/:domainId", shareDomainH.Delete)
				nodeServersGroup.DELETE("/:id/share-domains/all", shareDomainH.ClearAll)
			}

			// CA Center (separate group, reuses nodeServerH) — admin only.
			caCenterGroup := protected.Group("/ca").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				caCenterGroup.GET("/status", nodeServerH.GetCAStatus)
				caCenterGroup.GET("/agent-certs", nodeServerH.ListAgentCerts)
				caCenterGroup.POST("/agent-certs/:server_id/renew", nodeServerH.RenewAgentCertificate)
				caCenterGroup.GET("/revocations", nodeServerH.ListRevocations)
				caCenterGroup.GET("/revocations/export", nodeServerH.ExportCRL)
				caCenterGroup.GET("/distribution-queue", nodeServerH.GetDistributionQueue)
				caCenterGroup.POST("/distribution-queue/:id/retry", nodeServerH.RetryDistribution)
				caCenterGroup.DELETE("/distribution-queue/:id", nodeServerH.DeleteDistributionQueueItem)
			}

			// Region Overview (separate group, reuses nodeServerH)
			regionsOverviewGroup := protected.Group("/regions")
			{
				regionsOverviewGroup.GET("/overview", nodeServerH.GetRegionsOverview)
				regionsOverviewGroup.GET("/:region/servers", nodeServerH.ListServersByRegion)
			}

			// Node Audit Logs (separate group, reuses nodeServerH) — admin only.
			nodeAuditGroup := protected.Group("/node-audit-logs").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				nodeAuditGroup.GET("", nodeServerH.ListNodeAuditLogs)
				nodeAuditGroup.GET("/export", nodeServerH.ExportNodeAuditLogs)
			}

			// Certificates — admin only (issue/deploy/delete are high-risk).
			certsGroup := protected.Group("/certificates").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				certsGroup.GET("", certH.List)
				certsGroup.POST("", certH.Create)
				certsGroup.POST("/issue", certH.Issue)
				// 选节点签发：面板在 SNAT 后面时，公网证书只能由节点在本机签 ✓
				certsGroup.POST("/issue-on-node", certH.IssueOnNode)
				certsGroup.GET("/detect-ip", certH.DetectIP)
				certsGroup.GET("/check-port", certH.CheckPort)
				certsGroup.POST("/upload", certH.Upload)
				// 证书下载 / 打包下载 ✓ —— 浏览器无法自定义请求头 ✗，走一次性票据
				// （scope=cert_download ✓，见 middleware 的 ticketRouteScopes ✓）
				certsGroup.GET("/export", certH.Export)
				certsGroup.GET("/:id/download", certH.Download)
				certsGroup.GET("/:id", certH.GetByID)
				certsGroup.PUT("/:id", certH.Update)
				certsGroup.DELETE("/:id", certH.Delete)
				certsGroup.POST("/:id/renew", certH.Renew)
			}

			// 后台签发/续期任务状态 ✓（长任务 → 202 + task_id + 轮询 ✓）。
			// 单独一组，避免与 /certificates/:id 的通配路径混在一起。
			certTasksGroup := protected.Group("/certificate-tasks").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				certTasksGroup.GET("/:id", certH.TaskStatus)
			}

			// DNS Channels — admin only.
			certChannelsGroup := protected.Group("/cert-channels").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				certChannelsGroup.GET("", certChannelH.List)
				certChannelsGroup.POST("", certChannelH.Create)
				certChannelsGroup.GET("/providers", certChannelH.Providers)
				certChannelsGroup.PUT("/:id", certChannelH.Update)
				certChannelsGroup.DELETE("/:id", certChannelH.Delete)
			}

			// EAB 配置 — admin only.
			// EAB（外部账号绑定）独立管理 ✓：Google Public CA / ZeroSSL 必填 ✓，
			// 签发时只选关联 ✓（不用每次手填 EAB-KID / EAB-HMAC-Key ✗）。
			eabConfigsGroup := protected.Group("/eab-configs").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				eabConfigsGroup.GET("", certEABH.List)
				eabConfigsGroup.POST("", certEABH.Create)
				// ZeroSSL 用**邮箱自动领取 EAB** ✓（同 acme.sh 的机制 ✓）→ 之后自动关联 ✓
				eabConfigsGroup.POST("/fetch-zerossl", certEABH.FetchZeroSSL)
				// Google：用 GCP 授权（服务账号 JSON / 临时 token）自动创建 EAB ✓
				eabConfigsGroup.POST("/fetch-google", certEABH.FetchGoogle)
				eabConfigsGroup.PUT("/:id", certEABH.Update)
				eabConfigsGroup.DELETE("/:id", certEABH.Delete)
			}

			// ACME Accounts — admin only.
			acmeAccountsGroup := protected.Group("/acme-accounts").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				acmeAccountsGroup.GET("", certEmailH.List)
				acmeAccountsGroup.POST("", certEmailH.Create)
				acmeAccountsGroup.GET("/default", certEmailH.GetDefault)
				acmeAccountsGroup.PUT("/:id", certEmailH.Update)
				acmeAccountsGroup.DELETE("/:id", certEmailH.Delete)
			}

			// Xray Stats & Control — moved under /node-servers/:id/
			xrayStatsH := xrayStatsHandler.NewHandler(systemSettingSvc)
			xrayStatsH.SetCoreConfigService(coreConfigSvc)
			xrayStatsH.SetNodeOperator(nodeServerSvcInst)
			// 本地节点核心没跑时 stats 接口返回空数据而非 dial 报错；
			// 远程节点由 Agent 侧进程门禁处理（checker 恒 true 放行）
			xrayStatsH.SetCoreRunningChecker(func(serverID int64) bool {
				if serverID != coredata.LocalServerID || processMgr == nil {
					return true
				}
				return processMgr.IsCoreRunning("xray") || processMgr.IsCoreRunning("singbox")
			})
			xrayControlH := xrayControlHandler.NewHandler(systemSettingSvc)
			xrayControlH.SetCoreConfigService(coreConfigSvc)
			// 远端控制调用套一层标记：控制面不可达导致的失败记成「待补下发」，
			// Agent 重连后按数据库期望状态补回来（详见 xray_pending.go）。
			xrayControlH.SetNodeOperator(&xrayPendingRemote{inner: nodeServerSvcInst, mgr: sharedNodeMgr})
			// 进程内热下发入口（出站/路由）在此注入：handler 创建顺序早于 xrayControlH。
			xrayApply.control = xrayControlH.Control()
			if sharedNodeMgr != nil {
				sharedNodeMgr.SetXrayPendingReplayer(&xrayPendingReplayer{
					coreConfigSvc: coreConfigSvc,
					inboundSvc:    inboundConfigSvc,
					outboundSvc:   outboundConfigSvc,
					endpointSvc:   endpointConfigSvc,
					chainLinkSvc:  chainLinkGen,
					control:       xrayControlH.Control(),
				})
			}
			// 入站 tag 常只有端口（inbound-59026）：调用方没传 protocol 时按库里的
			// inbound_configs.protocol 补全，避免把 vless 当 trojan 构造错账号。
			xrayControlH.SetProtocolResolver(func(ctx context.Context, serverID int64, tag string) string {
				inbounds, err := inboundConfigRepo.ListByTag(ctx, tag)
				if err != nil || len(inbounds) == 0 {
					return ""
				}
				for i := range inbounds {
					if inbounds[i].ServerID == serverID {
						return inbounds[i].Protocol
					}
				}
				return inbounds[0].Protocol
			})

			// 用户热同步改为进程内直连（不再走面板自身 HTTP 回环）：
			// 面板开启 TLS 时回环请求会被 HTTPS 监听器 400 拒绝 → 热加必然失败
			// → 回退重载核心 → xray 被频繁重启（线上实际踩到 125 次 400 / 14 次 hot add failed）。
			if inboundMgr != nil {
				inboundMgr.SetUserAPI(&xrayUserAPIAdapter{h: xrayControlH})
				if configSyncSvc != nil {
					inboundMgr.SetConfigPersister(func(ctx context.Context, serverID int64, coreType string) error {
						// 只写盘、不重启：配置落盘后周期性 configsync 不再认为有变化，
						// 从而不会在 5 分钟后把刚热加过用户的 xray 重启一次。
						return configSyncSvc.SyncServerCoreHotApplied(ctx, serverID, coreType)
					})
				}
			}

			nodeServersGroup.GET("/:id/xray/stats", xrayStatsH.GetStats)
			nodeServersGroup.GET("/:id/xray/stats/users", xrayStatsH.GetUserStats)
			nodeServersGroup.POST("/:id/xray/stats/reset/:email", xrayStatsH.ResetUserStats)

			// Xray Control (dynamic inbound/outbound/routing)
			nodeServersGroup.POST("/:id/xray/control/inbound", xrayControlH.AddInbound)
			nodeServersGroup.DELETE("/:id/xray/control/inbound/:tag", xrayControlH.RemoveInbound)
			nodeServersGroup.POST("/:id/xray/control/outbound", xrayControlH.AddOutbound)
			nodeServersGroup.DELETE("/:id/xray/control/outbound/:tag", xrayControlH.RemoveOutbound)
			nodeServersGroup.POST("/:id/xray/control/inbound/:tag/user", xrayControlH.AddUser)
			nodeServersGroup.DELETE("/:id/xray/control/inbound/:tag/user/:email", xrayControlH.RemoveUser)
			nodeServersGroup.POST("/:id/xray/control/firewall/apply", xrayControlH.ApplyFirewallRules)
			nodeServersGroup.POST("/:id/xray/control/firewall/remove", xrayControlH.RemoveFirewallRules)
			// 入站端口放行（firewalld/ufw/nftables/iptables）：编辑器据此决定是否展示
			// 「自动创建防火墙放行规则」，保存入站时按需放行/撤销。
			nodeServersGroup.GET("/:id/firewall/status", xrayControlH.FirewallStatus)
			nodeServersGroup.POST("/:id/firewall/allow-port", xrayControlH.AllowFirewallPort)
			nodeServersGroup.POST("/:id/firewall/remove-port", xrayControlH.RemoveFirewallPort)
			// sing-box 的 hysteria2/hysteria 端口跳跃（端口段 → 入站端口转发）。
			// 防火墙规则本身与核心无关（nft/iptables DNAT），因此复用同一套实现，
			// 只是给 sing-box 编辑器一个同名的调用入口。
			nodeServersGroup.POST("/:id/singbox/control/firewall/apply", xrayControlH.ApplyFirewallRules)
			nodeServersGroup.POST("/:id/singbox/control/firewall/remove", xrayControlH.RemoveFirewallRules)
			nodeServersGroup.POST("/:id/xray/control/routing", xrayControlH.ApplyRouting)
			nodeServersGroup.POST("/:id/xray/control/routing/rule", xrayControlH.AddRoutingRule)
			nodeServersGroup.DELETE("/:id/xray/control/routing/rule/:tag", xrayControlH.RemoveRoutingRule)
			nodeServersGroup.GET("/:id/xray/control/routing/rules", xrayControlH.ListRoutingRules)
			nodeServersGroup.GET("/:id/xray/control/balancer/:tag", xrayControlH.GetBalancerInfo)
			nodeServersGroup.POST("/:id/xray/control/balancer/:tag", xrayControlH.SetBalancerTarget)
			nodeServersGroup.POST("/:id/xray/control/sync", func(c *gin.Context) {
				if err := configSyncSvc.SyncNow(c.Request.Context()); err != nil {
					c.JSON(500, gin.H{"error": err.Error()})
					return
				}
				c.JSON(200, gin.H{"message": "config synced successfully", "last_sync": configSyncSvc.LastSync()})
			})

			// Data sync: push full DB tables to remote Agent (for Agent startup / manual refresh).
			// Most destructive (apply_and_start defaults to true) — super_admin only.
			nodeServersGroup.Group("").Use(middleware.RequireRole(domainuser.RoleSuperAdmin)).POST("/:id/sync-data", func(c *gin.Context) {
				serverID, err := strconv.ParseInt(c.Param("id"), 10, 64)
				if err != nil {
					c.JSON(400, gin.H{"error": "invalid server id"})
					return
				}
				var req struct {
					ApplyAndStart bool `json:"apply_and_start"`
				}
				c.ShouldBindJSON(&req)
				// Default: apply_and_start=true
				if !req.ApplyAndStart {
					req.ApplyAndStart = true
				}
				resp, err := nodeServerSvcInst.SyncServerData(c.Request.Context(), serverID, req.ApplyAndStart)
				if err != nil {
					nodeServerSvcInst.CreateAuditLog(c.Request.Context(), serverID, 0, "sync_data", fmt.Sprintf("apply_and_start=%v", req.ApplyAndStart), c.ClientIP(), c.Request.UserAgent(), false, err.Error())
					c.JSON(500, gin.H{"error": err.Error()})
					return
				}
				nodeServerSvcInst.CreateAuditLog(c.Request.Context(), serverID, 0, "sync_data", fmt.Sprintf("synced data, apply_and_start=%v", req.ApplyAndStart), c.ClientIP(), c.Request.UserAgent(), true, "")
				c.JSON(200, resp)
			})

			// Geo Rules (moved under /node-servers/:id/geo-rules)

			// Metrics — admin only (operational data).
			metricsGroup := protected.Group("/metrics").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				metricsGroup.GET("/overview", metricsH.Overview)
				metricsGroup.GET("/nodes", metricsH.NodeMetrics)
				metricsGroup.GET("/certificates", metricsH.CertMetrics)

			}

			// Security — admin only (audit events).
			securityGroup := protected.Group("/security").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				securityGroup.GET("/audit-events", securityH.ListAuditEvents)
				// 导出 CSV：前端 Security.vue "导出"按钮调的就是这个（原先后端没有 → 404）✓
				securityGroup.GET("/audit-events/export", securityH.ExportAuditEvents)
				// 订阅访问日志：/subscriptions/:id/access-logs 只有单订阅视图，
				// 管理端需要一个全局排查入口（curl 拉订阅后能看到记录）。
				securityGroup.GET("/subscription-access-logs", securityH.ListSubscriptionAccessLogs)
			}

			// Backups — admin for read/manage; destructive restore/delete/upload
			// requires super_admin.
			backupsGroup := protected.Group("/backups")
			backupsGroup.Use(middleware.RequireRole(domainuser.RoleAdmin))
			superAdminBackups := backupsGroup.Group("").Use(middleware.RequireRole(domainuser.RoleSuperAdmin))
			{
				// 整库备份三端点已于 2026-10-20 下线：管理端整库备份统一走
				// /backups/create（全量 tar.gz 内含 DB dump），这三条零调用。

				// Full backup
				backupsGroup.POST("/create", backupsH.CreateFullBackup)
				backupsGroup.GET("/list", backupsH.ListFullBackups)
				backupsGroup.GET("/:id/download", backupsH.DownloadBackup)

				// Schedules
				backupsGroup.GET("/schedules", backupsH.ListSchedules)
				backupsGroup.POST("/schedules", backupsH.CreateSchedule)
				backupsGroup.PUT("/schedules/:id", backupsH.UpdateSchedule)
				backupsGroup.DELETE("/schedules/:id", backupsH.DeleteSchedule)

				// Storages
				backupsGroup.GET("/storages", backupsH.ListStorages)
				backupsGroup.POST("/storages", backupsH.CreateStorage)
				backupsGroup.PUT("/storages/:id", backupsH.UpdateStorage)
				backupsGroup.DELETE("/storages/:id", backupsH.DeleteStorage)
				backupsGroup.GET("/storages/:id/files", backupsH.ListRemoteFiles)

				// Destructive (super_admin only)
				superAdminBackups.POST("/:id/restore", backupsH.RestoreBackup)
				superAdminBackups.DELETE("/:id", backupsH.DeleteBackup)
				superAdminBackups.POST("/upload-restore", backupsH.UploadRestore)
				superAdminBackups.POST("/remote-restore", backupsH.RemoteRestore)
				superAdminBackups.GET("/restore-status", backupsH.GetRestoreStatus)
				superAdminBackups.POST("/:id/upload-ftp", backupsH.UploadToFTP)
				superAdminBackups.POST("/:id/upload-s3", backupsH.UploadToS3)
				superAdminBackups.POST("/:id/upload-webdav", backupsH.UploadToWebDAV)
			}

			// TLS 对端证书指纹探测（pinnedPeerCertSha256 / sing-box certificate_*_sha256 一键生成）
			protected.POST("/tools/tls-cert-hash", middleware.RequireRole(domainuser.RoleAdmin), toolsHandler.New().ProbeCertHash)

			// System — admin for config/management; the most destructive
			// operations (system update/rollback/restart/migrate, db migrate,
			// encryption key generation, reality reset) require super_admin.
			systemGroup := protected.Group("/system")
			systemGroup.Use(middleware.RequireRole(domainuser.RoleAdmin))
			superAdminSystem := systemGroup.Group("").Use(middleware.RequireRole(domainuser.RoleSuperAdmin))
			{
				systemGroup.GET("/stats", systemH.GetSystemStats)
				// 节点安全体检设置（定时默认关闭；阈值可配置）
				systemGroup.GET("/node-checkup", nodeCheckupH.GetSettings)
				systemGroup.PUT("/node-checkup", nodeCheckupH.SaveSettings)
				systemGroup.GET("/bootstrap-state", systemH.GetBootstrapState)
				systemGroup.PUT("/bootstrap-finish", systemH.FinishBootstrap)
				systemGroup.GET("/releases", systemH.ListReleases)
				systemGroup.GET("/update-jobs", systemH.ListUpdateJobs)
				systemGroup.GET("/panel-config", systemH.GetPanelConfig)
				systemGroup.PUT("/panel-config", systemH.UpdatePanelConfig)
				systemGroup.GET("/notification-config", systemH.GetNotificationConfig)
				systemGroup.PUT("/notification-config", systemH.UpdateNotificationConfig)
				systemGroup.POST("/telegram-chat-id", systemH.GetTelegramChatID)
				systemGroup.POST("/test-smtp", systemH.TestSMTP)
				systemGroup.POST("/test-telegram", systemH.TestTelegram)
				systemGroup.POST("/upload-mtls-ca", systemH.UploadMTLSCA)
				systemGroup.GET("/github-config", systemH.GetGitHubConfig)
				systemGroup.PUT("/github-config", systemH.UpdateGitHubConfig)
				systemGroup.GET("/db-config", systemH.GetDBConfig)
				systemGroup.PUT("/db-config", systemH.UpdateDBConfig)
				systemGroup.POST("/db-config/test", systemH.TestDBConnection)
				systemGroup.GET("/db-stats", systemH.GetDBStats)
				systemGroup.POST("/db-stats/reset", systemH.ResetDBStats)
				systemGroup.GET("/db-stats/ping", systemH.PingDB)
				systemGroup.GET("/db-pool-stats", systemH.GetDBPoolStats)
				systemGroup.GET("/subscription-billing-templates", systemH.GetSubscriptionBillingTemplates)
				systemGroup.PUT("/subscription-billing-templates", systemH.UpdateSubscriptionBillingTemplates)
				// 订阅短链全局开关 + 存量收拢
				systemGroup.GET("/subscription-short-link", shortLinkH.GetSettings)
				systemGroup.PUT("/subscription-short-link", shortLinkH.UpdateSettings)
				systemGroup.POST("/subscription-short-link/backfill", shortLinkH.Backfill)
				systemGroup.GET("/notification-templates", systemH.ListTemplates)
				systemGroup.POST("/notification-templates", systemH.CreateTemplate)
				systemGroup.POST("/notification-templates/:id/send", systemH.SendTemplateTest)
				systemGroup.POST("/notification-templates/:id/broadcast", systemH.BroadcastTemplate)
				systemGroup.PUT("/notification-templates/:id", systemH.UpdateTemplate)
				systemGroup.DELETE("/notification-templates/:id", systemH.DeleteTemplate)
				systemGroup.GET("/reality-targets", systemH.GetRealityTargets)
				systemGroup.PUT("/reality-targets", systemH.UpdateRealityTargets)
				systemGroup.GET("/reality-local-sni", systemH.GetRealityLocalSni)
				systemGroup.PUT("/reality-local-sni", systemH.UpdateRealityLocalSni)
				systemGroup.GET("/config-file/:coreType", systemH.GetConfigFile)
				// Generic settings API (used by self-unban, OAuth config, etc.)
				systemGroup.GET("/settings", systemH.GetSettings)
				systemGroup.PUT("/settings/batch", systemH.BatchUpdateSettings)
				systemGroup.GET("/encryption-key-status", systemH.GetEncryptionKeyStatus)
				systemGroup.GET("/jwt-secret-status", systemH.GetJWTSecretStatus)
				systemGroup.GET("/env-config", systemH.GetEnvConfig)
				systemGroup.PUT("/env-config", systemH.UpdateEnvConfig)

				// Maintenance mode (GET is public via v1 group below; PUT requires admin)
				systemGroup.PUT("/maintenance", systemH.UpdateMaintenance)

				// Public maintenance status (no auth, for sub/portal engines)
				v1.GET("/system/maintenance", systemH.GetMaintenance)

				// Destructive (super_admin only)
				superAdminSystem.POST("/update", systemH.SystemUpdate)
				superAdminSystem.POST("/rollback", systemH.SystemRollback)
				superAdminSystem.POST("/restart", systemH.Restart)
				superAdminSystem.POST("/migrate-data", systemH.MigrateData)
				superAdminSystem.POST("/db-config/migrate", systemH.MigrateDBData)
				// 一步切换数据库（迁移 + 写 .env + 校验；失败则 .env 不变）
				superAdminSystem.POST("/db-config/switch", systemH.SwitchDatabase)
				superAdminSystem.POST("/reality-targets/reset", systemH.ResetRealityTargets)
				superAdminSystem.POST("/generate-encryption-key", systemH.GenerateEncryptionKey)
				superAdminSystem.POST("/regenerate-jwt-secret", systemH.RegenerateJWTSecret)
			}

			// Proxy/Caddy/Nginx management routes moved under /node-servers/:id/

			// Log management — admin only (writer takeover, stdout capture).
			logManageGroup := protected.Group("/log-manage").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				logManageGroup.GET("/status", logManageH.GetStatus)
				logManageGroup.GET("/policies", logManageH.ListPolicies)
				logManageGroup.POST("/policies", logManageH.CreatePolicy)
				logManageGroup.GET("/policies/:id", logManageH.GetPolicy)
				logManageGroup.PUT("/policies/:id", logManageH.UpdatePolicy)
				logManageGroup.DELETE("/policies/:id", logManageH.DeletePolicy)
				logManageGroup.POST("/policies/:id/rotate", logManageH.Rotate)
				logManageGroup.GET("/policies/:id/jobs", logManageH.ListPolicyJobs)
				logManageGroup.POST("/discover", logManageH.DiscoverLogs)
				logManageGroup.POST("/sync", logManageH.SyncPolicies)
				logManageGroup.GET("/policies/:id/log", logManageH.GetLog)
				logManageGroup.GET("/policies/:id/log-stream", logManageH.StreamLog)
				logManageGroup.GET("/log-output", logManageH.GetLogOutput)
				logManageGroup.PUT("/log-output", logManageH.SaveLogOutput)
				logManageGroup.GET("/core-log-output", logManageH.GetCoreLogOutput)
				logManageGroup.PUT("/core-log-output", logManageH.SaveCoreLogOutput)
				logManageGroup.GET("/proxy/:type/stdout-log", logManageH.ProxyStdoutLog)
				logManageGroup.GET("/proxy/:type/stdout-stream", logManageH.ProxyStdoutStream)
				logManageGroup.GET("/core/:type/stdout-log", logManageH.ProxyStdoutLog)
				logManageGroup.GET("/core/:type/stdout-stream", logManageH.ProxyStdoutStream)
				// 仅用于列出日志源当前模式；stdout 接管/写入器已下线，不再提供 start/stop/config/files。
				logManageGroup.GET("/writers", logManageH.GetWriterStatus)

				// Database table cleanup rules
				logManageGroup.GET("/cleanup-rules", cleanupH.ListCleanupRules)
				logManageGroup.PUT("/cleanup-rules/:id", cleanupH.UpdateCleanupRule)
				logManageGroup.POST("/cleanup-all", cleanupH.CleanupAll)
				logManageGroup.POST("/cleanup-table/:table", cleanupH.CleanupTable)
				// Scheduler interval configuration
				logManageGroup.GET("/scheduler-config", cleanupH.GetSchedulerConfig)
				logManageGroup.PUT("/scheduler-config", cleanupH.UpdateSchedulerConfig)
				// Node-based centralized log management
				logManageGroup.GET("/nodes/:serverId/logs", logManageH.ListNodeLogs)
				logManageGroup.GET("/nodes/:serverId/logs/:type", logManageH.GetNodeLog)
				logManageGroup.GET("/nodes/:serverId/logs/:type/stream", logManageH.StreamNodeLog)
				logManageGroup.POST("/nodes/:serverId/logs/:type/rotate", logManageH.RotateNodeLog)
			}

			// Agent bootstrap (public — no auth, uses bootstrap token, registered on v1 not protected)
			// ⚠ 加公共限流（安全审计 v6 §5 M4 遗留）：失败分支会写服务端日志，
			// 不限流可被拿来刷日志/放大请求；正常节点的 bootstrap 只有装机时一次。
			v1.POST("/agent/bootstrap", middleware.PublicAPIRateLimit(), func(c *gin.Context) {
				var req struct {
					ServerID       int64  `json:"server_id" binding:"required"`
					BootstrapToken string `json:"bootstrap_token" binding:"required"`
					Hostname       string `json:"hostname"`
					AgentVersion   string `json:"agent_version"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					response.BadRequest(c, "INVALID_BODY", err.Error())
					return
				}
				if bootstrapTokenMgr == nil || caService == nil {
					response.InternalError(c, "NOT_INITIALIZED", "CA or bootstrap manager not initialized")
					return
				}
				certResult, err := bootstrapTokenMgr.ValidateBootstrapToken(c.Request.Context(), req.ServerID, req.BootstrapToken)
				if err != nil {
					// 公开端点：不把具体原因（节点是否存在 / 令牌是否用过 / 是否过期）回给调用方，
					// 否则等于给出一个可枚举服务器 ID 的探针；细节只写服务端日志。
					log.Printf("[Bootstrap] rejected server %d: %v", req.ServerID, err)
					response.BadRequest(c, "BOOTSTRAP_FAILED", "invalid bootstrap credentials")
					return
				}
				// 响应里带 Agent 私钥，绝不允许被任何缓存保存
				c.Header("Cache-Control", "no-store")
				response.OK(c, gin.H{
					"server_id":       req.ServerID,
					"cert_pem":        string(certResult.CertPEM),
					"key_pem":         string(certResult.KeyPEM),
					"ca_cert_pem":     string(certResult.CACertPEM),
					"cert_expires_at": certResult.ExpiresAt.Unix(),
				})
			})

			// Agent download + install script (public — no auth, bootstrap token verifies identity)
			agentH := agentHandler.NewHandler(dataDir, bootstrapTokenMgr).WithSettingStore(systemSettingRepo).WithUpdateSigner(updateSigner)
			// 安全审计 v6 L-3：这三个公开端点会读盘/发外网探测，统一加公共限流，
			// 避免被当成免费 CDN 或探针放大面（正常 Agent 装机/升级频率远低于限制）。
			v1.GET("/agent/download", middleware.PublicAPIRateLimit(), agentH.DownloadAgent)
			// Geo rule file download（安全审计 H-1：不再对匿名开放）— 已移入下方受保护组，
			// Agent 拉取时由面板在下发的相对 URL 里附带一次性票据（?ticket=）。
			v1.GET("/agent/install", middleware.PublicAPIRateLimit(), agentH.GetInstallScript)
			// Public origin discovery for Agents installed before grpc_host
			// existed (their panel.host may be a CDN domain).
			v1.GET("/agent/origin", middleware.PublicAPIRateLimit(), agentH.GetAgentOrigin)
			// Agent version & releases (requires auth — admin only)
			protected.Group("").Use(middleware.RequireRole(domainuser.RoleAdmin)).GET("/agent/version", agentH.GetAgentVersion)
			protected.Group("").Use(middleware.RequireRole(domainuser.RoleAdmin)).GET("/agent/releases", agentH.GetAgentReleases)

			// Auxiliary feature routes (services policies / runtime workflow / traffic quotas)
			registerAuxiliaryRoutes(protected, database, runtimecfgHandler.NewHandler(runtimeApplySvcInst))

			// Geo Rules — global rule source and file management (no node-servers prefix)
			// These routes are public-except-auth (any authenticated user can read, admin can write).
			// 安全审计 v7 L-8：规则库读接口（含 download-file）也只给 Admin，
			// 与写/同步/下发保持同一权限级别。
			geoRuleGlobalGroup := protected.Group("/geo-rules").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				geoRuleGlobalGroup.GET("/github-assets", geoRuleH.FetchGitHubAssets)
				geoRuleGlobalGroup.GET("/sources", geoRuleH.ListSources)
				geoRuleGlobalGroup.GET("/sources/:sourceId/assets", geoRuleH.FetchReleaseAssets)
				geoRuleGlobalGroup.GET("/sync-status/:key", geoRuleH.SyncStatus)
				geoRuleGlobalGroup.GET("/files", geoRuleH.ListFiles)
				// download-file（安全审计 H-1：需鉴权）— 常规 Bearer 头或一次性票据
				// （scope=geo_download，票据由面板推送时签发并拼进 Agent 的下载 URL）。
				geoRuleGlobalGroup.GET("/files/:fileId/download-file", geoRuleH.DownloadFile)
				geoRuleGlobalGroup.GET("/status", geoRuleH.Status)
				// Geo 规则会下发到所有节点：写/同步操作仅 Admin（安全审计 v6 H-1）。
				geoRuleWrite := protected.Group("/geo-rules").Use(middleware.RequireRole(domainuser.RoleAdmin))
				geoRuleWrite.POST("/sources", geoRuleH.CreateSource)
				geoRuleWrite.PUT("/sources/:sourceId", geoRuleH.UpdateSource)
				geoRuleWrite.DELETE("/sources/:sourceId", geoRuleH.DeleteSource)
				geoRuleWrite.POST("/sources/:sourceId/select", geoRuleH.SelectFiles)
				geoRuleWrite.POST("/sources/:sourceId/files", geoRuleH.AddFile)
				geoRuleWrite.POST("/sources/:sourceId/sync", geoRuleH.SyncSource)
				geoRuleWrite.PUT("/sources/:sourceId/schedule", geoRuleH.ToggleSchedule)
				geoRuleWrite.POST("/sync-all", geoRuleH.SyncAll)
				geoRuleWrite.POST("/files/:fileId/download", geoRuleH.Download)
				geoRuleWrite.DELETE("/files/:fileId", geoRuleH.DeleteFile)
				geoRuleWrite.PUT("/files/:fileId/auto-sync", geoRuleH.SetAutoSync)
				geoRuleWrite.POST("/seed", geoRuleH.SeedDefaults)
				geoRuleWrite.POST("/push-all", geoRuleH.PushToAllNodes)
			}

			// Portal template management (admin only)
			portalH := portalHandler.NewHandler(portalTmplSvc)
			portalGroup := protected.Group("/portal/templates").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				portalGroup.GET("", portalH.List)
				portalGroup.POST("", portalH.Create)
				portalGroup.GET("/:id", portalH.Get)
				portalGroup.PUT("/:id", portalH.Update)
				portalGroup.DELETE("/:id", portalH.Delete)
				// 激活会即时切换对外门户：仅 Admin（与下方 /portal active 组一致）
				portalGroup.POST("/:id/activate", portalH.Activate)
			}

			// Portal site management (active config / cache) — admin only.
			portalActiveGroup := protected.Group("/portal").Use(middleware.RequireRole(domainuser.RoleAdmin))
			{
				portalActiveGroup.GET("/active", portalH.GetActive)
				portalActiveGroup.PUT("/active", portalH.UpdateActive)
				portalActiveGroup.POST("/reset", portalH.ResetToDefault)
				// 内置语言包（供「文案」tab 缺失 key 检测 / 一键补齐）
				portalActiveGroup.GET("/lang/builtin", portalH.GetBuiltinLang)
				// Render cache management
				portalActiveGroup.GET("/cache", portalH.CacheStatus)
				portalActiveGroup.DELETE("/cache", portalH.CacheClear)
				portalActiveGroup.POST("/cache/rebuild", portalH.CacheRebuild)
				portalActiveGroup.PUT("/cache/dev-mode", portalH.CacheDevMode)
			}
		}
	}

	// Public subscription endpoint — guarded by maintenance mode
	r.GET("/sub/:token", middleware.MaintenanceGuard(), middleware.IPBlacklistGuard(database), middleware.SubscribeRateLimit(), publicSubH.ServeSubscription)

	// Portal page — served from active custom template (cached)
	// Note: uses /p to avoid collision with admin SPA route /portal (PortalManagement.vue)
	// Guarded by maintenance mode so portal visitors see the maintenance page.
	r.GET("/p", middleware.MaintenanceGuard(), portalGate(systemSettingSvc), func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("Expires", "0")
		html := portalTmplSvc.RenderPage(c.Request.Context())
		// 门户页面的安全响应头（script-src 与本次渲染产物配套，见 portal.ScriptSrcCSP）
		for k, v := range portalTmplSvc.SecurityHeaders() {
			c.Header(k, v)
		}
		c.Data(200, "text/html; charset=utf-8", []byte(html))
	})

	// 合规文档独立页面（隐私政策 / 服务条款）：Google OAuth 验证 / 用户直接访问
	// 支持 ?lang=xx；主面板域名下走 /p/legal/*（门户在 /p）。
	//
	// ⚠ 不受门户总开关限制：门户关闭后这两个页面仍必须能打开（应用商店 / OAuth
	// 审核会直接抓取），否则会返回 PORTAL_DISABLED，等于合规文档失效（用户实测）。
	// 同时补一份根路径 /legal/*：反代只把域名根路径转发到面板时也能访问。
	r.GET("/p/legal/privacy", middleware.MaintenanceGuard(), legalPageHandler(portalTmplSvc, "privacy", "/p"))
	r.GET("/p/legal/terms", middleware.MaintenanceGuard(), legalPageHandler(portalTmplSvc, "terms", "/p"))
	r.GET("/legal/privacy", middleware.MaintenanceGuard(), legalPageHandler(portalTmplSvc, "privacy", "/p"))
	r.GET("/legal/terms", middleware.MaintenanceGuard(), legalPageHandler(portalTmplSvc, "terms", "/p"))

	// Client auth (public)
	clientAuthGroup := r.Group("/api/v1/client-auth")
	// 客户端面 IP 黑名单（订阅拉取/登录/注册/OAuth 一并拦截，管理端 API 不拦防自锁）
	clientAuthGroup.Use(middleware.IPBlacklistGuard(database))
	{
		clientAuthGroup.POST("/register", middleware.RegisterRateLimit(), clientauthH.Register)
		clientAuthGroup.POST("/login", middleware.ClientLoginRateLimit(), clientauthH.Login)
		clientAuthGroup.POST("/refresh", middleware.RegisterRateLimit(), clientauthH.Refresh)

		// OAuth2 login routes (public — no auth required)
		oauthSvcInst := oauthService.NewService(systemSettingSvc, repository.NewClientOAuthBindingRepository(database), clientRepo)
		// OAuth 登录同样要过自解封判定（suspended 账号不得经 OAuth 绕过封禁，见密码登录同段注释）
		oauthSvcInst.SetSelfUnbanChecker(selfUnbanSvcInst.CanSelfUnban)
		oauthH := oauthHandler.NewHandler(oauthSvcInst, jwtSecret)
		clientAuthGroup.GET("/oauth/providers", oauthH.ProvidersStatus)
		clientAuthGroup.GET("/oauth/:provider", oauthH.Authorize)
		clientAuthGroup.GET("/oauth/:provider/callback", oauthH.Callback)
	}

	// Public subscription endpoints (for portal) — guarded by maintenance mode
	// Direct DB read returning a plain array so the portal frontend can consume d.data directly (no pagination wrapper).
	subendRepoPortal := repository.NewSubscriptionEndpointRepository(database)
	r.GET("/api/v1/public/subscription-endpoints", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), func(c *gin.Context) {
		endpoints, err := subendRepoPortal.ListEnabled(c.Request.Context())
		if err != nil {
			response.InternalError(c, "LIST_FAILED", err.Error())
			return
		}
		response.OK(c, publicSubscriptionEndpointItems(endpoints))
	})

	// Public settings (for portal)
	// v3.4: portalTmplSvc used in public/settings to return latest portal config
	r.GET("/api/v1/public/settings", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), func(c *gin.Context) {
		registrationEnabled, _ := systemSettingSvc.GetByKey(c.Request.Context(), "panel.registration_enabled")
		chatProvider, _ := systemSettingSvc.GetByKey(c.Request.Context(), "chat.provider")
		chatSiteID, _ := systemSettingSvc.GetByKey(c.Request.Context(), "chat.site_id")
		result := gin.H{
			"registration_enabled": registrationEnabled == "true",
			"chat_provider":        chatProvider,
			"chat_site_id":         chatSiteID,
		}
		// v3.4: 返回最新 portal 配置，前端可用于热更新模块/导航
		if cfg, err := portalTmplSvc.GetActiveConfig(c.Request.Context()); err == nil && cfg != nil {
			result["portal_config"] = cfg
		}
		response.OK(c, result)
	})

	// Public: effective portal runtime config — lean payload served from the
	// in-memory cache in production (fresh DB read only on cache miss).
	r.GET("/api/v1/public/portal-config", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), func(c *gin.Context) {
		body, err := portalTmplSvc.GetPublicConfigJSON(c.Request.Context())
		if err != nil {
			response.InternalError(c, "PORTAL_CONFIG_FAILED", err.Error())
			return
		}
		c.Data(http.StatusOK, "application/json; charset=utf-8", body)
	})

	// Public articles (no auth required)
	r.GET("/api/v1/public/articles", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), clientExtH.PublicListArticles)
	r.GET("/api/v1/public/articles/:slug", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), clientExtH.PublicGetArticle)

	// Public: list enabled client configs (for portal "more subscriptions" dialog)
	mihomoCfgRepoPublic := repository.NewMihomoConfigRepository(database)
	subFmtRepoPublic := repository.NewSubscriptionFormatRepository(database)
	r.GET("/api/v1/public/client-configs", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), func(c *gin.Context) {
		planIDStr := c.Query("plan_id")
		var planID int64
		if planIDStr != "" {
			planID, _ = strconv.ParseInt(planIDStr, 10, 64)
		}

		items, err := buildPublicClientConfigItems(c.Request.Context(), mihomoCfgRepoPublic, subFmtRepoPublic, planID)
		if err != nil {
			response.InternalError(c, "LIST_FAILED", err.Error())
			return
		}
		response.OK(c, items)
	})

	// Charge callback (public, called by charge sites)
	r.POST("/api/v1/charge/callback/:site_id", middleware.PublicAPIRateLimit(), commerceH.HandleChargeCallback)

	// Client auth (protected) — guarded by maintenance mode
	clientAuthProtected := r.Group("/api/v1/client-auth")
	clientAuthProtected.Use(middleware.MaintenanceGuard())
	clientAuthProtected.Use(clientauthHandler.ClientAuthMiddleware(clientauthSvcInst))
	{
		clientAuthProtected.GET("/me", clientauthH.GetMe)
		// 客户端一次性短时票据（M10）：门户"下载日志包"用（window.open 无法带 Header）
		clientAuthProtected.POST("/ticket", clientauthH.IssueTicket)
		// 客户端登出：令牌版本 +1 → 此前签发的所有 token（含 refresh）立即失效
		clientAuthProtected.POST("/logout", clientauthH.Logout)
		clientAuthProtected.POST("/rotate-token", clientauthH.RotateToken)
		clientAuthProtected.PUT("/settings", clientauthH.UpdateSettings)
		clientAuthProtected.POST("/change-password", clientauthH.ChangePassword)
		clientAuthProtected.GET("/traffic-history", clientauthH.GetTrafficHistory)
		// Client log package endpoints (subscription user log access)
		clientAuthProtected.GET("/logs/types", clientLogH.LogPackageHealthCheck)
		clientAuthProtected.POST("/logs/package", clientLogH.CreateLogPackage)
		clientAuthProtected.GET("/logs/packages", clientLogH.ListLogPackages)
		clientAuthProtected.GET("/logs/packages/:id", clientLogH.GetLogPackage)
		clientAuthProtected.GET("/logs/packages/:id/download", clientLogH.DownloadLogPackage)
		clientAuthProtected.DELETE("/logs/packages/:id", clientLogH.DeleteLogPackage)

		// P0-1: Plan display
		clientAuthProtected.GET("/plans", commerceH.ListPlans)
		clientAuthProtected.GET("/plans/:id", commerceH.GetPlan)

		// Traffic packs (流量叠加包)
		clientAuthProtected.GET("/traffic-packs", commerceH.ListTrafficPacks)
		clientAuthProtected.POST("/traffic-packs/buy", commerceH.BuyTrafficPack)
		// 礼品卡预览：输入卡号后自动带出对应套餐（限流防爆破卡号）
		clientAuthProtected.POST("/gift-cards/preview", middleware.PublicAPIRateLimit(), commerceH.PreviewGiftCard)

		// P0-2: Order management
		clientAuthProtected.POST("/orders", commerceH.CreateOrder)
		clientAuthProtected.GET("/orders", commerceH.ListOrders)
		clientAuthProtected.GET("/orders/:id", commerceH.GetOrder)

		// P0-3: Charging system
		clientAuthProtected.GET("/charge/sites", commerceH.ListChargeSites)
		clientAuthProtected.POST("/charge/create", commerceH.CreateChargeOrder)
		clientAuthProtected.GET("/charge/status/:trade_no", commerceH.GetChargeStatus)
		clientAuthProtected.POST("/charge/redeem-card", commerceH.RedeemCard)
		clientAuthProtected.GET("/charge/orders", commerceH.ListChargeOrders)
		clientAuthProtected.GET("/charge/orders/:id", commerceH.GetChargeOrderDetail)

		// P0-4: Balance system
		clientAuthProtected.GET("/balance", commerceH.GetBalance)
		clientAuthProtected.GET("/balance/transactions", commerceH.ListBalanceTransactions)

		// P1-1: Node list (client visible)
		clientAuthProtected.GET("/nodes", clientExtH.ListClientNodes)
		clientAuthProtected.GET("/nodes/:id/config", clientExtH.GetNodeConfig)
		clientAuthProtected.GET("/nodes/:id/link", clientExtH.GetNodeLink)
		clientAuthProtected.GET("/nodes/:id/qrcode", clientExtH.GetNodeQRCode)

		// P1-2: Referral system
		clientAuthProtected.GET("/referral/code", clientExtH.GetReferralCode)
		clientAuthProtected.GET("/referral/stats", clientExtH.GetReferralStats)
		clientAuthProtected.GET("/referral/records", clientExtH.ListReferralRecords)
		clientAuthProtected.GET("/referral/withdrawals", clientExtH.ListReferralWithdrawals)
		clientAuthProtected.POST("/referral/withdraw", clientExtH.RequestWithdrawal)

		// P1-3: Ticket system
		clientAuthProtected.POST("/tickets", clientExtH.CreateTicket)
		clientAuthProtected.GET("/tickets", clientExtH.ListTickets)
		clientAuthProtected.GET("/tickets/:id", clientExtH.GetTicket)
		clientAuthProtected.POST("/tickets/:id/reply", clientExtH.ReplyTicket)
		clientAuthProtected.POST("/tickets/:id/close", clientExtH.CloseTicket)

		// P1-4: Invoices (reuse plan orders) — 与文档设计统一为 /invoices
		clientAuthProtected.GET("/invoices", commerceH.ListOrders)
		clientAuthProtected.GET("/invoices/:id", commerceH.GetOrder)

		// P2-1: Gift system
		clientAuthProtected.GET("/gifts", clientExtH.ListGifts)
		clientAuthProtected.POST("/gifts/:id/claim", clientExtH.ClaimGift)

		// P2-2: Articles
		clientAuthProtected.GET("/articles", clientExtH.ListArticles)
		clientAuthProtected.GET("/articles/:slug", clientExtH.GetArticle)

		// P2-3: Subscription reset — 与文档设计统一为 /reset-subscription
		clientAuthProtected.POST("/reset-subscription", clientExtH.ResetSubscription)

		// P3-1: Shared accounts
		clientAuthProtected.GET("/shared-accounts", clientExtH.ListSharedAccounts)
		clientAuthProtected.GET("/shared-accounts/:id", clientExtH.GetSharedAccount)
		clientAuthProtected.POST("/shared-accounts/:id/repair", clientExtH.RequestRepair)

		// P3-2: IP whitelist — 与文档设计统一为 /settings/whitelist
		clientAuthProtected.GET("/settings/whitelist", clientExtH.ListIPWhitelist)
		clientAuthProtected.POST("/settings/auto-add-ip", clientExtH.AutoAddIP)
		clientAuthProtected.DELETE("/settings/whitelist/:id", clientExtH.RemoveIPWhitelist)

		// P3-3: Self-unban
		clientAuthProtected.POST("/self-unban", clientExtH.SelfUnban)
		clientAuthProtected.GET("/checktime", clientExtH.CheckTime)
		clientAuthProtected.GET("/connection-info", clientExtH.GetConnectionInfo)

		// P3-22: Shared account apply
		clientAuthProtected.POST("/shared-accounts/:id/apply", clientExtH.ApplySharedAccount)
	}

	// Check panel mode — if management_only, skip local core process startup
	panelMode, _ := systemSettingSvc.GetByKey(context.Background(), "panel.mode")
	if panelMode == "management_only" {
		log.Println("[Panel] Running in MANAGEMENT_ONLY mode — local core processes disabled")
	} else {
		// Seed default cores and reconcile processes on startup
		processMgr.SeedCores(nil)
		go func() {
			processMgr.Reconcile(nil)
			// Restore firewall rules for hysteria port hopping after process reconcile.
			// Rules are lost on machine reboot and need to be re-created from DB config.
			time.Sleep(2 * time.Second) // wait for cores to start
			restoreFirewallRules(context.Background(), inboundConfigRepo)
		}()
	}
	// 进程控制 API 需要实时感知面板模式（保存设置后无需重启即可拦截本地核心 start/restart）
	processH.SetPanelModeFunc(func() string {
		m, _ := systemSettingSvc.GetByKey(context.Background(), "panel.mode")
		return m
	})

	// Set callback to restart proxy when log output mode is switched
	// 模式切换后 reload 代理让新的日志指令生效（不重启进程）
	logManageSvc.SetOnModeSwitch(func(proxyType string) {
		bgCtx := context.Background()

		// Read the new mode to decide action
		logCfg, _ := logManageSvc.GetLogOutput(bgCtx)
		newMode := "file"
		if proxyType == "nginx" && logCfg != nil {
			newMode = logCfg.Nginx.Mode
		} else if proxyType == "caddy" && logCfg != nil {
			newMode = logCfg.Caddy.Mode
		}

		var pType proxySvc.ProxyType
		switch proxyType {
		case "nginx":
			pType = proxySvc.ProxyNginx
			nginxMgr.SaveAndApply(bgCtx, 1)
		case "caddy":
			pType = proxySvc.ProxyCaddy
			caddyMgr.SaveAndApply(bgCtx, 1)
		default:
			return
		}

		// stdout 已是真实文件 + tail，切换模式只需 reload 让配置生效，不再重启代理。
		log.Printf("router: reloading %s after log mode switch to %s", proxyType, newMode)
		proxyMgr.ReloadProxy(bgCtx, pType)
	})

	go func() {
		// 纯管理模式：面板只做管理分发，不自动启动本机代理进程（设计 §4.4）
		if panelMode == "management_only" {
			log.Println("[Panel] MANAGEMENT_ONLY mode — local proxy (caddy/nginx) auto-start skipped")
		} else {
			proxyMgr.AutoStartManaged()
		}
	}()
	logManageSvc.Start(time.Duration(schedCfg.ClientLogCleanupInterval)*time.Minute, time.Duration(schedCfg.WAFLogCleanupInterval)*time.Minute)

	// Start config sync service (periodically syncs DB configs to disk)
	configSyncSvc.Start()

	// 订阅者通知扫描（订阅到期/余额不足，发给客户本人邮箱；与面板使用者通知分离）
	go systemSvc.StartSubscriberNotifyLoop(context.Background(), database, systemSettingSvc)

	// 证书到期监控（每日扫描 7 天内到期的证书，发「证书到期提醒」admin 模板）
	go systemSvc.StartCertExpiryMonitor(context.Background(), database)

	// 节点健康监控（按频率检查心跳，状态变化才发告警，正常静默跳过）
	go systemSvc.StartNodeHealthMonitor(context.Background(), database, systemSettingSvc)

	// Start traffic sync service (periodically syncs local traffic stats to DB)
	trafficSyncSvc.Start()

	// Start log cleanup service (periodically removes old log/event records)
	logCleanupSvc.Start(context.Background())

	return r
}

// registerAuxiliaryRoutes registers routes for auxiliary feature modules
// (runtime config workflow, traffic quota monitoring).
func registerAuxiliaryRoutes(rg *gin.RouterGroup, database *gorm.DB, runtimeH *runtimecfgHandler.Handler) {
	// 辅助功能路由：runtime 配置工作流、traffic 配额监控。
	// ⚠ 历史名 registerPlaceholderRoutes 已废弃——这些路由全部是真实现，并非占位。
	// services/:id/access-policies 与 /:id/ip-bans 已于 2026-10-20 下线：
	// 管理端零调用，且没有任何连接链路消费这些策略（access.Service 无外部使用者）。

	// Runtime config workflow (snapshot / dry-run / apply / rollback / disable-proxy)
	// 安全审计 H-2：apply/rollback/disable-proxy 是全节点下发/停机级操作，仅 Admin；
	// 快照/dry-run/verify 属本地生成不触达节点，保持登录可用。
	runtime := rg.Group("/runtime")
	{
		runtime.GET("/overview", runtimeH.Overview)
		runtime.GET("/snapshots", runtimeH.ListSnapshots)
		runtime.GET("/snapshots/:id", runtimeH.GetSnapshot)
		runtime.GET("/apply-jobs", runtimeH.ListJobs)
		runtime.GET("/apply-jobs/:id", runtimeH.GetJob)
		runtime.POST("/snapshots", runtimeH.CreateSnapshot)
		runtime.POST("/dry-run", runtimeH.DryRun)
		runtime.GET("/nodes", runtimeH.ListNodes)
		runtime.POST("/verify", runtimeH.Verify)

		runtimeAdmin := rg.Group("/runtime").Use(middleware.RequireRole(domainuser.RoleAdmin))
		{
			runtimeAdmin.DELETE("/snapshots/:id", runtimeH.DeleteSnapshot)
			runtimeAdmin.POST("/apply", runtimeH.Apply)
			runtimeAdmin.POST("/apply-jobs/:id/retry", runtimeH.RetryJob)
			runtimeAdmin.POST("/apply-jobs/:id/cancel", runtimeH.CancelJob)
			runtimeAdmin.POST("/rollback", runtimeH.Rollback)
			runtimeAdmin.POST("/disable-proxy", runtimeH.DisableProxy)
		}
	}

	// Traffic Quotas
	trafficNodeServerRepo := repository.NewNodeServerRepository(database)
	trafficH := trafficHandler.NewHandler(trafficNodeServerRepo, repository.NewTrafficQuotaRepository(database))
	traffic := rg.Group("/traffic")
	{
		// Read-only monitoring view. Quota enforcement lives in the
		// subscription/plan engine (subscription.EnforceQuotaAndExpiry,
		// NodeTrafficQuotaService); this surface only observes it.
		traffic.GET("/quotas", trafficH.ListQuotas)
		traffic.GET("/quotas/:id/usage", trafficH.GetQuotaUsage)
		traffic.GET("/usage-history", trafficH.GetUsageHistory)
		traffic.GET("/reset-logs", trafficH.ListResetLogs)
	}

}

// adminBaseRedirectTarget 判断子路径部署时是否需要把当前 path 重定向到管理端根路径。
// path 已去掉尾斜杠。webPath 为空表示部署在站点根，无需重定向。
//
// 背景：webPath="/h7zgitxltt5z" 时前端 vue-router 的 base 是 "/h7zgitxltt5z/"。
// 若直接访问 "/h7zgitxltt5z"（无尾斜杠），SPA fallback 会返回 index.html，
// 但当前 path 匹配不上 base → 路由表无匹配 → 白屏。故需跳到 "/h7zgitxltt5z/"。
//
// ⚠ 站点根 "/" 不属于此列：webPath 是隐藏入口，"/" 必须与其它未知路径一样返回 404，
// 不能把随机路径用 302 主动告诉直连源站/域名根的人（否则隐藏路径形同虚设）。
func adminBaseRedirectTarget(path, webPath string) (string, bool) {
	if webPath == "" || path != webPath {
		return "", false
	}
	return webPath + "/", true
}

// adminStaticAssetPath 判断请求路径能否映射到嵌入前端文件，返回相对 dist 的路径。
//
//   - webPath == ""（根部署）："/assets/..." 与根目录带扩展名的文件按原路径服务；
//   - webPath != ""（隐藏入口）：只接受 "<webPath>/assets/..." 与
//     "<webPath>/<单段文件名>.<ext>"。根路径下的 /assets/*、/favicon.ico 等
//     一律不映射（调用方 404）——否则任何人都能靠抓一份 JS 包/图标确认这里
//     跑的是 CoreFusion，隐藏入口形同虚设。
//
// 含 ".." 的路径直接拒绝（防穿越；embed.FS 本身也会拒绝）。
func adminStaticAssetPath(path, webPath string) (string, bool) {
	if path == "" || path[0] != '/' || strings.Contains(path, "..") {
		return "", false
	}
	rel := strings.TrimPrefix(path, "/")

	if webPath == "" {
		if strings.HasPrefix(rel, "assets/") || strings.Contains(rel, ".") {
			return rel, true
		}
		return "", false
	}

	prefix := strings.TrimPrefix(webPath, "/") + "/"
	if !strings.HasPrefix(rel, prefix) {
		return "", false
	}
	rel = strings.TrimPrefix(rel, prefix)
	if strings.HasPrefix(rel, "assets/") {
		return rel, true
	}
	// 根级单个文件（favicon.ico / icon-192.png / apple-touch-icon.png）
	if rel != "" && !strings.Contains(rel, "/") && strings.Contains(rel, ".") {
		return rel, true
	}
	return "", false
}

// adminBaseScript 返回注入给 SPA 的运行时前缀（webPath 为空时不注入）：
//   - __CF_BASE_PATH__：vue-router 的 base（带尾斜杠，与历史行为一致）；
//   - __CF_ASSET_BASE__：懒加载 chunk / 预加载 CSS 的资源前缀（不带尾斜杠）。
//
// 后端构建产物里 chunk 地址是**运行时**拼的（见 web/admin/vite.config.js 的
// renderBuiltUrl），所以这两个变量必须在入口脚本之前就绪，两个部署形态都要正确：
// 根部署不注入 → 前端回退到 ""，仍按 "/assets/..." 解析。
func adminBaseScript(webPath string) string {
	if webPath == "" {
		return ""
	}
	return fmt.Sprintf(`window.__CF_BASE_PATH__="%s/";window.__CF_ASSET_BASE__="%s";`,
		webPath, webPath)
}

// rootAssetRefRe 匹配 index.html 里指向站点根的静态资源引用：
// "<attr>=\"/assets/xxx.js\"" 或 "<attr>=\"/favicon.ico\""。
// 外链（https://…）、协议相对地址（//…）与多级路径都不会被匹配。
var rootAssetRefRe = regexp.MustCompile(`(src|href)="/((?:assets/)?[A-Za-z0-9._-]+)"`)

// rewriteIndexAssetRefs 把 index.html 中的根绝对资源引用改到隐藏路径之下。
// 子路径部署时这些文件只在 "<webPath>/" 下可访问（见 adminStaticAssetPath）。
func rewriteIndexAssetRefs(html, webPath string) string {
	if webPath == "" {
		return html
	}
	return rootAssetRefRe.ReplaceAllString(html, `$1="`+webPath+`/$2"`)
}

// isSPARoute checks if a path matches a known SPA route.
// Supports both exact matches and dynamic sub-routes (e.g. /node-servers/1/detail).
func isSPARoute(path string) bool {
	// Known SPA route prefixes that may have dynamic sub-routes
	// e.g. /node-servers/1/detail, /node-servers/1
	spaPrefixes := []string{
		"/node-servers",
	}

	for _, prefix := range spaPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}

	// Known SPA routes (exact match only)
	knownRoutes := []string{
		"/",
		"/login",
		"/dashboard",
		"/chain-proxy",
		"/online-users",
		"/services",
		"/subscriptions",
		"/subscription-endpoints",
		"/plans",
		"/clients",
		"/certificates",
		"/users",
		"/log-manage",
		"/settings",
		"/portal",
		"/legal-documents",
		"/charge",
		"/tickets",
		"/client-ext",
		"/runtime",
		"/audit",
		"/traffic-quota",
		"/db-stats",
	}

	for _, route := range knownRoutes {
		if path == route {
			return true
		}
	}

	return false
}

// coreLogBrokerAdapter adapts process.Manager to logmanage.CoreLogBrokerProvider interface.
type coreLogBrokerAdapter struct {
	processMgr *process.Manager
}

func (a *coreLogBrokerAdapter) GetCoreLogBroker(coreType string) logManageSvc.LogBrokerReader {
	if a == nil || a.processMgr == nil {
		return nil
	}
	broker := a.processMgr.GetLogBroker(coreType)
	if broker == nil {
		return nil
	}
	return broker // *process.LogBroker implements LogBrokerReader (Snapshot + Subscribe)
}

// panelForwardDomainExists reports whether the WAF domain belongs to a
// panel_forward site on the given server. WAF domains may carry a port or be a
// comma-separated group, so compare the normalized first host.
func panelForwardDomainExists(ctx context.Context, caddyRepo *repository.CaddySiteRepository, nginxRepo *repository.NginxSiteRepository, serverID int64, domain string) bool {
	target := normalizeWafMatchDomain(domain)
	if target == "" {
		return false
	}
	match := func(template, siteDomain string) bool {
		return template == "panel_forward" && normalizeWafMatchDomain(siteDomain) == target
	}
	if caddyRepo != nil {
		if sites, err := caddyRepo.List(ctx, serverID); err == nil {
			for _, s := range sites {
				if match(s.Template, s.Domain) {
					return true
				}
			}
		}
	}
	if nginxRepo != nil {
		if sites, err := nginxRepo.List(ctx, serverID); err == nil {
			for _, s := range sites {
				if match(s.Template, s.Domain) {
					return true
				}
			}
		}
	}
	return false
}

// normalizeWafMatchDomain lowercases a WAF domain, keeps the first host of a
// comma-separated group and strips its port so comparisons are stable.
func normalizeWafMatchDomain(domain string) string {
	d := strings.TrimSpace(domain)
	if i := strings.Index(d, ","); i >= 0 {
		d = strings.TrimSpace(d[:i])
	}
	d = proxySvc.StripPort(d)
	return strings.ToLower(strings.TrimSuffix(d, "."))
}

// logProcessAvailability adapts process.Manager + proxy.Manager to
// logmanage.ProcessAvailability so log discovery only reports live producers.
type logProcessAvailability struct {
	procMgr  *process.Manager
	proxyMgr *proxySvc.Manager
}

func (a *logProcessAvailability) Available(sourceType string) bool {
	if a == nil {
		return true
	}
	switch sourceType {
	case "xray", "singbox":
		if a.procMgr == nil {
			return true
		}
		for _, p := range a.procMgr.ListAll() {
			if p.CoreType == sourceType && p.State == "running" {
				return true
			}
		}
		return false
	case "nginx", "caddy":
		if a.proxyMgr == nil {
			return true
		}
		info := a.proxyMgr.DetectProxy(proxySvc.ProxyType(sourceType))
		return info != nil && info.Installed && info.Status == "running"
	case "waf":
		// WAF 没有独立进程，跟随当前代理。实际是否产生日志由文件发现决定。
		return a.Available("nginx") || a.Available("caddy")
	}
	return true
}

// restoreFirewallRules scans all enabled hysteria inbound configs for the local server
// and re-creates nftables/iptables rules for port hopping. Called on panel startup
// after process reconcile to restore rules lost on machine reboot.
func restoreFirewallRules(ctx context.Context, repo *repository.InboundConfigRepository) {
	// Local server ID is 1
	var infos []firewall.InboundConfigInfo
	// 端口跳跃规则与核心无关（nft DNAT 端口段 → 入站端口），因此 xray 的 hysteria
	// 与 sing-box 的 hysteria2/hysteria 都要恢复；否则机器重启后 sing-box 的
	// 端口跳跃会静默失效（配置里 _portHop 还在，但规则没了）。
	// 同时这里也覆盖「自动创建防火墙放行规则」（_fwAllow）：ufw / nft / iptables
	// 的放行规则重启后可能丢失，需要按入站配置补回来。
	for _, coreType := range []string{"xray", "singbox"} {
		configs, err := repo.List(ctx, 1, coreType)
		if err != nil {
			log.Printf("[Firewall] failed to list %s inbound configs for rule restore: %v", coreType, err)
			continue
		}
		for _, c := range configs {
			if !c.Enabled {
				continue
			}
			infos = append(infos, firewall.InboundConfigInfo{
				Tag:        c.Tag,
				Protocol:   c.Protocol,
				Listen:     c.Listen,
				Port:       c.Port,
				ConfigJSON: c.ConfigJSON,
				Enabled:    c.Enabled,
			})
		}
	}

	firewall.RestoreRules(ctx, firewall.LocalApplier{}, func() ([]firewall.InboundConfigInfo, error) {
		return infos, nil
	})
}

// NewSubscriptionEngine creates a separate Gin engine for subscription-only serving on a dedicated port.
// This allows subscription access via domain:port/Token without the /sub prefix.
func NewSubscriptionEngine(database *gorm.DB) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(middleware.MaintenanceGuard())
	// 客户端面 IP 黑名单（运维在面板安全设置维护 panel.ip_blacklist，30s 缓存生效）
	r.Use(middleware.IPBlacklistGuard(database))

	subRepo := repository.NewSubscriptionRepository(database)
	inboundRepo := repository.NewInboundConfigRepository(database)
	shareDomainRepo := repository.NewShareDomainConfigRepository(database)
	cfIPEntryRepo := repository.NewCFIPEntryRepository(database)
	clientRepo := repository.NewClientRepository(database)
	accessLogRepo := repository.NewAccessLogRepository(database)
	mihomoConfigRepo2 := repository.NewMihomoConfigRepository(database)
	mihomoRuleRepo2 := repository.NewMihomoRuleRepository(database)
	extNodeRepo2 := repository.NewExternalNodeRepository(database)
	systemSettingRepo := repository.NewSystemSettingRepository(database)

	// Plan v2 service for node resolution
	planTmplRepo2 := repository.NewPlanTemplateRepository(database)
	planVariantRepo2 := repository.NewPlanVariantRepository(database)
	nodeGroupRepo2 := repository.NewNodeGroupRepository(database)
	nodeGroupMemberRepo2 := repository.NewNodeGroupMemberRepository(database)
	promoRepo2 := repository.NewPromotionRepository(database)
	planOrderRepo2 := repository.NewPlanOrderRepository(database)
	planSvcInst2 := planSvc.NewService(database, planTmplRepo2, planVariantRepo2, nodeGroupRepo2, nodeGroupMemberRepo2, promoRepo2, planOrderRepo2, clientRepo, inboundRepo, extNodeRepo2)

	publicSubH := subsHandler.NewPublicHandler(subRepo, inboundRepo, shareDomainRepo, cfIPEntryRepo, clientRepo, planSvcInst2, extNodeRepo2, mihomoConfigRepo2, mihomoRuleRepo2, systemSettingRepo, accessLogRepo)
	// 订阅被限流（429）也落一条访问日志：429 在 handler 之前返回，
	// 不带这个钩子的话管理端「订阅访问日志」看不到限流记录。
	middleware.SetSubscribeDeniedRecorder(publicSubH.RecordDeniedAccess)
	subEndpointRepo2 := repository.NewSubscriptionEndpointRepository(database)
	publicSubH.SetSubEndpointRepo(subEndpointRepo2)
	// 独立订阅端口（8081）也要接撤销表：否则轮换/删除写进撤销表的短码
	// 在这个引擎上仍会走「查得到就放行」的旧逻辑。
	subShortLinkSvc := shortlinkSvc.NewService(
		repository.NewSubscriptionShortLinkRepository(database),
		subRepo,
		mihomoConfigRepo2,
		repository.NewSubscriptionFormatRepository(database),
		clientRepo,
		subEndpointRepo2,
		systemSettingRepo,
	)
	subShortLinkSvc.SetRevocationRepository(repository.NewSubscriptionShortLinkRevocationRepository(database))
	publicSubH.SetShortLinkService(subShortLinkSvc)
	publicSubH.SetServerMetricRepo(repository.NewServerMetricRepository(database))

	// 订阅拉取触发的 IP 关联推送：8081 引擎的 PublicHandler 也必须接 RateLimitPusher。
	// ⚠ 此前漏接 → 用户订阅实际走 8081，h.rateLimitPusher == nil，
	// pushRateLimitAssociation 静默 return，本地/远程节点的 IP 关联从未被触发。
	nodeServerRepoForSub := repository.NewNodeServerRepository(database)
	if sharedNodeMgr != nil {
		subRateLimitSvc := rateLimitSvc.NewService(repository.NewRateLimitConfigRepository(database))
		subRateLimitSvc.SetNodeOperator(sharedNodeMgr)
		publicSubH.SetRateLimitPusher(subRateLimitSvc, nodeServerRepoForSub)
	} else {
		log.Printf("[SubscriptionEngine] warning: sharedNodeMgr is nil, rate limit IP association disabled")
	}

	// Subscription at root path - no /sub prefix needed
	r.GET("/:token", middleware.SubscribeRateLimit(), publicSubH.ServeSubscription)

	return r
}

// proxySettingsProvider implements agent.ProxySettingsProvider interface
type proxySettingsProvider struct {
	settingStore *repository.SystemSettingRepository
}

// GetNginxSettingsForServer returns nginx settings for a specific server as JSON string.
func (p *proxySettingsProvider) GetNginxSettingsForServer(ctx context.Context, serverID int64) (string, error) {
	key := fmt.Sprintf("proxy.nginx_settings.%d", serverID)
	v, err := p.settingStore.GetByKey(ctx, key)
	if err != nil || v == "" {
		// Fallback to global settings
		v, err = p.settingStore.GetByKey(ctx, "proxy.nginx_settings")
		if err != nil {
			return "", err
		}
	}
	return v, nil
}

// GetCaddySNISettingsForServer returns caddy SNI settings for a specific server as JSON string.
func (p *proxySettingsProvider) GetCaddySNISettingsForServer(ctx context.Context, serverID int64) (string, error) {
	// Build per-node keys
	enabledKey := fmt.Sprintf("proxy.sni_enabled.%d", serverID)
	listenPortKey := fmt.Sprintf("proxy.sni_listen_port.%d", serverID)
	localPortKey := fmt.Sprintf("proxy.sni_local_port.%d", serverID)
	rulesKey := fmt.Sprintf("proxy.proxy_protocol_rules.%d", serverID)

	// Try per-node keys first, fallback to global
	enabled, _ := p.settingStore.GetByKey(ctx, enabledKey)
	if enabled == "" {
		enabled, _ = p.settingStore.GetByKey(ctx, "proxy.sni_enabled")
	}

	listenPort, _ := p.settingStore.GetByKey(ctx, listenPortKey)
	if listenPort == "" {
		listenPort, _ = p.settingStore.GetByKey(ctx, "proxy.sni_listen_port")
	}
	if listenPort == "" {
		listenPort = "443"
	}

	localPort, _ := p.settingStore.GetByKey(ctx, localPortKey)
	if localPort == "" {
		localPort, _ = p.settingStore.GetByKey(ctx, "proxy.sni_local_port")
	}
	if localPort == "" {
		localPort = "8443"
	}

	rules, _ := p.settingStore.GetByKey(ctx, rulesKey)
	if rules == "" {
		rules, _ = p.settingStore.GetByKey(ctx, "proxy.proxy_protocol_rules")
	}
	if rules == "" {
		rules = `["127.0.0.0/8", "::1/128"]`
	}

	// Build JSON response
	result := fmt.Sprintf(`{"enabled":%s,"listen_port":"%s","local_port":"%s","proxy_protocol_rules":%s}`,
		enabled, listenPort, localPort, rules)
	return result, nil
}

// portalEnabledSettingKey 是客户门户总开关（panel.portal_enabled）。
// 缺省视为开启，保证老库升级后行为不变。
const portalEnabledSettingKey = "panel.portal_enabled"

// portalEnabled 读取门户总开关；读不到时按开启处理。
func portalEnabled(ctx context.Context, svc *systemSvc.SettingService) bool {
	if svc == nil {
		return true
	}
	v, err := svc.GetByKey(ctx, portalEnabledSettingKey)
	if err != nil || v == "" {
		return true
	}
	return v != "false"
}

// portalGate 在门户关闭时把请求当作不存在（404），避免暴露半开的登录/模板接口。
func portalGate(svc *systemSvc.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !portalEnabled(c.Request.Context(), svc) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{
				"code":    "PORTAL_DISABLED",
				"message": "portal is disabled",
			})
			return
		}
		c.Next()
	}
}

// NewPortalEngine creates a separate Gin engine for portal-only serving on a dedicated port.
// This allows the portal to be accessed at http://domain:port/ (root path, no /p prefix).
// On the main panel the portal is served at /p to avoid collision with the admin SPA route /portal.
func NewPortalEngine(database *gorm.DB) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(middleware.MaintenanceGuard())

	// Repositories
	systemSettingRepo := repository.NewSystemSettingRepository(database)
	portalTmplRepo := repository.NewPortalTemplateRepository(database)
	portalTmplSvc := portalSvc.NewService(portalTmplRepo)
	// setting store 必须在 EnsureSecurityPatches 之前注入：其中「导航默认关闭」是一次性
	// 迁移（用 system_settings 标记），没有 settingSvc 就无法记录已迁移 → 每次启动都会
	// 覆盖管理员打开的 nav.store / nav.billing（bug）。
	systemSettingSvc := systemSvc.NewSettingService(systemSettingRepo, nil)
	portalTmplSvc.WithSettingStore(systemSettingSvc)
	portalTmplSvc.SeedBuiltInTemplate(context.Background())
	// 给库里已有的门户模板打 M7 安全补丁（用户内容不再执行 HTML）——全自动、幂等
	if perr := portalTmplSvc.EnsureSecurityPatches(context.Background()); perr != nil {
		log.Printf("[router] portal security patch skipped: %v", perr)
	}

	// 门户总开关关闭时，独立端口上的一切路径（页面/合规页/登录接口）都按不存在处理。
	r.Use(portalGate(systemSettingSvc))
	// 存量明文敏感配置统一加密落库（幂等，主面板引擎已执行过则这里直接跳过）
	if serr := systemSettingSvc.EncryptExistingSecrets(context.Background()); serr != nil {
		log.Printf("[router] portal: encrypt existing secrets skipped: %v", serr)
	}

	// Client auth handler
	clientRepo := repository.NewClientRepository(database)
	planTmplRepo := repository.NewPlanTemplateRepository(database)
	subRepo := repository.NewSubscriptionRepository(database)
	clientauthSvcInst := clientauthSvc.NewService(clientRepo, planTmplRepo, subRepo, systemSettingRepo, os.Getenv("JWT_SECRET"))
	clientauthH := clientauthHandler.NewHandler(clientauthSvcInst)

	// Commerce service (plans, orders, charging, balance)
	commerceSvcInst := clientauthSvc.NewCommerceService(
		database,
		planTmplRepo,
		repository.NewPlanVariantRepository(database),
		repository.NewPlanOrderRepository(database),
		repository.NewPromotionRepository(database),
		clientRepo,
		subRepo,
		repository.NewChargeSiteRepository(database),
		repository.NewChargeOrderRepository(database),
		repository.NewChargeCardRepository(database),
		repository.NewClientBalanceRepository(database),
		repository.NewBalanceTransactionRepository(database),
		systemSettingSvc,
		os.Getenv("JWT_SECRET"),
	)
	commerceH := clientauthHandler.NewCommerceHandler(commerceSvcInst)

	// P1-P3 extended services
	referralSvcInst := clientauthSvc.NewReferralService(
		database, repository.NewReferralCodeRepository(database),
		repository.NewReferralRecordRepository(database),
		repository.NewReferralWithdrawalRepository(database),
		repository.NewClientBalanceRepository(database),
		repository.NewBalanceTransactionRepository(database),
		clientRepo, systemSettingSvc,
	)
	ticketSvcInst := clientauthSvc.NewTicketService(
		repository.NewTicketRepository(database),
		repository.NewTicketMessageRepository(database),
		clientRepo,
	)
	giftSvcInst := clientauthSvc.NewGiftService(
		repository.NewClientGiftRepository(database),
		clientRepo, subRepo, database,
	)
	articleSvcInst := clientauthSvc.NewArticleService(
		repository.NewArticleRepository(database),
	)
	sharedAcctSvcInst := clientauthSvc.NewSharedAccountService(
		repository.NewSharedAccountRepository(database),
		repository.NewSharedAccountRepairLogRepository(database),
		clientRepo,
	)
	ipWhitelistSvcInst := clientauthSvc.NewIPWhitelistService(
		repository.NewIPWhitelistEntryRepository(database),
		clientRepo,
	)
	selfUnbanSvcInst := clientauthSvc.NewSelfUnbanService(
		repository.NewClientSelfUnbanLogRepository(database),
		clientRepo, systemSettingSvc,
	)
	// 门户引擎同上：自解封依赖注入（见主引擎同段注释）
	selfUnbanSvcInst.SetSubRepo(subRepo)
	if sharedUserSyncer != nil {
		selfUnbanSvcInst.SetUserSyncer(sharedUserSyncer)
	}
	clientauthSvcInst.SetSelfUnbanChecker(selfUnbanSvcInst.CanSelfUnban)
	subResetSvcInst := clientauthSvc.NewSubscriptionResetService(subRepo, clientRepo)
	subEndpointRepo2 := repository.NewSubscriptionEndpointRepository(database)
	portalShortLinkSvc := shortlinkSvc.NewService(
		repository.NewSubscriptionShortLinkRepository(database),
		subRepo,
		repository.NewMihomoConfigRepository(database),
		repository.NewSubscriptionFormatRepository(database),
		clientRepo,
		subEndpointRepo2,
		systemSettingRepo,
	)
	portalShortLinkSvc.SetRevocationRepository(repository.NewSubscriptionShortLinkRevocationRepository(database))
	clientauthSvcInst.SetShortLinkService(portalShortLinkSvc)

	// Set balance repo on clientauth service for /me extension
	clientauthSvcInst.SetBalanceRepo(repository.NewClientBalanceRepository(database))

	// P1: 注入 ReferralService — 注册时自动绑定邀请关系 + 套餐激活时触发返利
	clientauthSvcInst.SetReferralService(referralSvcInst)

	// Wire node traffic quota service for GET /client-auth/traffic-history
	// (only the DB-backed history query is used; nodeMgr is not required here)
	nodeServerRepoForTH := repository.NewNodeServerRepository(database)
	portalTrafficQuotaSvc := nodeServerSvc.NewNodeTrafficQuotaService(database, nodeServerRepoForTH, nil)
	clientauthSvcInst.SetTrafficQuotaSvc(portalTrafficQuotaSvc)

	commerceSvcInst.SetReferralService(referralSvcInst)

	// 注入 UserSyncer — Portal 引擎退款过期后也需从节点移除用户
	if sharedUserSyncer != nil {
		commerceSvcInst.SetUserSyncer(sharedUserSyncer)
	}

	// 注入 AccountSyncer — Portal 引擎套餐激活后也需创建入站账号
	if sharedAccountSyncer != nil {
		commerceSvcInst.SetAccountSyncer(sharedAccountSyncer)
	}

	// Public maintenance status (no auth, for portal frontend polling)
	r.GET("/api/v1/system/maintenance", func(c *gin.Context) {
		active, message, source := middleware.GetMaintenanceInfo()
		response.OK(c, gin.H{
			"enabled": active,
			"message": message,
			"source":  source,
		})
	})

	// ⚠ 门户运行时会 fetch 的两个 public 端点，独立门户引擎**也必须提供** ✗：
	// 此前只有主引擎注册 → 纯门户域名（独立端口/独立域名）部署时 live fetch 404，
	// builder 改动（导航/模块/语言包）永远热更不到门户，只能靠页面初始快照（存量坑，已修 ✓）。
	// Public: effective portal runtime config — lean payload served from the
	// in-memory cache in production (fresh DB read only on cache miss).
	r.GET("/api/v1/public/portal-config", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), func(c *gin.Context) {
		body, err := portalTmplSvc.GetPublicConfigJSON(c.Request.Context())
		if err != nil {
			response.InternalError(c, "PORTAL_CONFIG_FAILED", err.Error())
			return
		}
		c.Data(http.StatusOK, "application/json; charset=utf-8", body)
	})

	// Public subscription endpoints (portal "更多订阅" 弹窗) — plain array,
	// 前端直接消费 d.data（无分页包装 ✓，与主引擎同语义 ✓）。
	subendRepoPortalEngine := repository.NewSubscriptionEndpointRepository(database)
	r.GET("/api/v1/public/subscription-endpoints", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), func(c *gin.Context) {
		endpoints, err := subendRepoPortalEngine.ListEnabled(c.Request.Context())
		if err != nil {
			response.InternalError(c, "LIST_FAILED", err.Error())
			return
		}
		response.OK(c, publicSubscriptionEndpointItems(endpoints))
	})

	// Root path serves the portal page (cached)
	r.GET("/", func(c *gin.Context) {
		html := portalTmplSvc.RenderPage(c.Request.Context())
		// 门户页面的安全响应头（script-src 与本次渲染产物配套，见 portal.ScriptSrcCSP）
		for k, v := range portalTmplSvc.SecurityHeaders() {
			c.Header(k, v)
		}
		c.Data(200, "text/html; charset=utf-8", []byte(html))
	})

	// 合规文档独立页面（门户域名根路径部署）：隐私政策 / 服务条款
	r.GET("/legal/privacy", legalPageHandler(portalTmplSvc, "privacy", "/"))
	r.GET("/legal/terms", legalPageHandler(portalTmplSvc, "terms", "/"))

	// Static files (qrcode.min.js etc.)
	r.GET("/static/:file", func(c *gin.Context) {
		file := c.Param("file")
		data, err := embed.AdminFSBytes().ReadFile("dist/portal/" + file)
		if err != nil {
			c.Status(404)
			return
		}
		ext := strings.ToLower(filepath.Ext(file))
		ct := "application/octet-stream"
		switch ext {
		case ".js":
			ct = "application/javascript; charset=utf-8"
		case ".css":
			ct = "text/css; charset=utf-8"
		}
		c.Data(200, ct, data)
	})

	// Client auth (public)
	clientAuthGroup := r.Group("/api/v1/client-auth")
	// 客户端面 IP 黑名单（与主引擎同口径 ✓）
	clientAuthGroup.Use(middleware.IPBlacklistGuard(database))
	{
		clientAuthGroup.POST("/register", middleware.RegisterRateLimit(), clientauthH.Register)
		clientAuthGroup.POST("/login", middleware.ClientLoginRateLimit(), clientauthH.Login)
		clientAuthGroup.POST("/refresh", middleware.RegisterRateLimit(), clientauthH.Refresh)

		// OAuth2 登录路由（独立门户端口引擎也要有 ✓）：
		// 独立域名访问门户时 redirect_uri 按请求 Host 动态拼 ✓ → 在 GitHub/Google 后台
		// 注册"该域名"的回调即可 ✓（不必是面板域名 ✓）。
		// ⚠ 登录成功跳回的是**根路径 /** ✓（本引擎门户不挂在 /p ✓）→ SetPortalBasePath("/") ✓。
		oauthSvcPortal := oauthService.NewService(systemSettingSvc, repository.NewClientOAuthBindingRepository(database), clientRepo)
		// ⚠ 门户引擎的 OAuth 同样要接自解封判定 ✗：不接的话 suspended 账号经门户引擎
		// 回调会直接走"联系客服"拒绝分支，解封卡永远不出现（真机踩过 ✓）。
		oauthSvcPortal.SetSelfUnbanChecker(selfUnbanSvcInst.CanSelfUnban)
		oauthHPortal := oauthHandler.NewHandler(oauthSvcPortal, os.Getenv("JWT_SECRET"))
		oauthHPortal.SetPortalBasePath("/")
		clientAuthGroup.GET("/oauth/providers", oauthHPortal.ProvidersStatus)
		clientAuthGroup.GET("/oauth/:provider", oauthHPortal.Authorize)
		clientAuthGroup.GET("/oauth/:provider/callback", oauthHPortal.Callback)
	}

	// Charge callback (public, called by charge sites)
	// ⚠ 充值回调属于**门户**侧：notify_url 指向门户域名 → 本引擎也必须注册 ✓，
	//   否则门户域名下 /api/v1/charge/callback/:site_id 404 ✗（支付站点上送失败 → 充值不到账 ✗）。
	r.POST("/api/v1/charge/callback/:site_id", middleware.PublicAPIRateLimit(), commerceH.HandleChargeCallback)

	// Log manage deps (for client log packaging)
	logPolicyRepo := repository.NewLogRotationPolicyRepository(database)
	logJobRepo := repository.NewLogRotationJobRepository(database)
	caddySiteRepo := repository.NewCaddySiteRepository(database)
	logManageSvcInst := logManageSvc.NewService(logPolicyRepo, logJobRepo, systemSettingRepo, caddySiteRepo, "", nil)
	clientLogPkgRepo := repository.NewClientLogPackageRepository(database)
	planSvcInst := planSvc.NewService(
		database, planTmplRepo,
		repository.NewPlanVariantRepository(database),
		repository.NewNodeGroupRepository(database),
		repository.NewNodeGroupMemberRepository(database),
		repository.NewPromotionRepository(database),
		repository.NewPlanOrderRepository(database),
		clientRepo,
		repository.NewInboundConfigRepository(database),
		repository.NewExternalNodeRepository(database),
	)
	inboundConfigRepo := repository.NewInboundConfigRepository(database)
	logManageSvcInst.InitClientLogDeps(clientLogPkgRepo, clientRepo, planSvcInst, inboundConfigRepo, nil)
	clientLogH := clientauthHandler.NewLogHandler(logManageSvcInst)

	portalPublicSubH := subsHandler.NewPublicHandler(
		subRepo, inboundConfigRepo, repository.NewShareDomainConfigRepository(database),
		repository.NewCFIPEntryRepository(database), clientRepo, planSvcInst,
		repository.NewExternalNodeRepository(database),
		repository.NewMihomoConfigRepository(database), repository.NewMihomoRuleRepository(database),
		systemSettingRepo, repository.NewAccessLogRepository(database),
	)
	portalPublicSubH.SetSubEndpointRepo(subEndpointRepo2)
	// 订阅被限流（429）也落一条访问日志：429 在 handler 之前返回，
	// 不带这个钩子的话管理端「订阅访问日志」看不到限流记录。
	middleware.SetSubscribeDeniedRecorder(portalPublicSubH.RecordDeniedAccess)
	if tracker := initNetworkTrafficAccounting(subRepo, clientRepo, inboundConfigRepo); tracker != nil {
		portalPublicSubH.SetNetworkTracker(tracker)
	}
	clientExtH := clientextHandler.NewHandler(
		referralSvcInst, ticketSvcInst, giftSvcInst, articleSvcInst,
		sharedAcctSvcInst, ipWhitelistSvcInst, selfUnbanSvcInst, subResetSvcInst,
		clientRepo, portalPublicSubH, database,
	)

	// ⚠ 门户前端直接 fetch 的 public 端点，独立门户引擎**也必须提供** ✗（此前只有主引擎注册 →
	// 纯门户域名部署时 404 → 「更多订阅」弹窗/教程文章为空 ✗）。与主引擎同语义 ✓。
	mihomoCfgRepoPortal := repository.NewMihomoConfigRepository(database)
	subFmtRepoPortal := repository.NewSubscriptionFormatRepository(database)
	r.GET("/api/v1/public/client-configs", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), func(c *gin.Context) {
		planIDStr := c.Query("plan_id")
		var planID int64
		if planIDStr != "" {
			planID, _ = strconv.ParseInt(planIDStr, 10, 64)
		}

		items, err := buildPublicClientConfigItems(c.Request.Context(), mihomoCfgRepoPortal, subFmtRepoPortal, planID)
		if err != nil {
			response.InternalError(c, "LIST_FAILED", err.Error())
			return
		}
		response.OK(c, items)
	})

	// Public articles（门户教程 / 文章；门户域名下缺此路由 → 列表为空 ✗）
	r.GET("/api/v1/public/articles", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), clientExtH.PublicListArticles)
	r.GET("/api/v1/public/articles/:slug", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), clientExtH.PublicGetArticle)

	// Public settings（门户运行时用：注册开关 / 客服配置 / 最新门户配置）
	r.GET("/api/v1/public/settings", middleware.MaintenanceGuard(), middleware.PublicAPIRateLimit(), func(c *gin.Context) {
		registrationEnabled, _ := systemSettingSvc.GetByKey(c.Request.Context(), "panel.registration_enabled")
		chatProvider, _ := systemSettingSvc.GetByKey(c.Request.Context(), "chat.provider")
		chatSiteID, _ := systemSettingSvc.GetByKey(c.Request.Context(), "chat.site_id")
		result := gin.H{
			"registration_enabled": registrationEnabled == "true",
			"chat_provider":        chatProvider,
			"chat_site_id":         chatSiteID,
		}
		if cfg, err := portalTmplSvc.GetActiveConfig(c.Request.Context()); err == nil && cfg != nil {
			result["portal_config"] = cfg
		}
		response.OK(c, result)
	})

	// Client auth (protected) — guarded by maintenance mode
	clientAuthProtected := r.Group("/api/v1/client-auth")
	clientAuthProtected.Use(middleware.MaintenanceGuard())
	clientAuthProtected.Use(clientauthHandler.ClientAuthMiddleware(clientauthSvcInst))
	{
		clientAuthProtected.GET("/me", clientauthH.GetMe)
		// 客户端一次性短时票据（M10）：门户"下载日志包"用（window.open 无法带 Header）
		clientAuthProtected.POST("/ticket", clientauthH.IssueTicket)
		// 客户端登出：令牌版本 +1 → 此前签发的所有 token（含 refresh）立即失效
		clientAuthProtected.POST("/logout", clientauthH.Logout)
		clientAuthProtected.POST("/rotate-token", clientauthH.RotateToken)
		clientAuthProtected.PUT("/settings", clientauthH.UpdateSettings)
		clientAuthProtected.POST("/change-password", clientauthH.ChangePassword)
		clientAuthProtected.GET("/traffic-history", clientauthH.GetTrafficHistory)
		// Client log package endpoints (subscription user log access)
		clientAuthProtected.GET("/logs/types", clientLogH.LogPackageHealthCheck)
		clientAuthProtected.POST("/logs/package", clientLogH.CreateLogPackage)
		clientAuthProtected.GET("/logs/packages", clientLogH.ListLogPackages)
		clientAuthProtected.GET("/logs/packages/:id", clientLogH.GetLogPackage)
		clientAuthProtected.GET("/logs/packages/:id/download", clientLogH.DownloadLogPackage)
		clientAuthProtected.DELETE("/logs/packages/:id", clientLogH.DeleteLogPackage)

		// P0-1: Plan display
		clientAuthProtected.GET("/plans", commerceH.ListPlans)
		clientAuthProtected.GET("/plans/:id", commerceH.GetPlan)

		// Traffic packs (流量叠加包)
		clientAuthProtected.GET("/traffic-packs", commerceH.ListTrafficPacks)
		clientAuthProtected.POST("/traffic-packs/buy", commerceH.BuyTrafficPack)
		// 礼品卡预览：输入卡号后自动带出对应套餐（限流防爆破卡号）
		clientAuthProtected.POST("/gift-cards/preview", middleware.PublicAPIRateLimit(), commerceH.PreviewGiftCard)

		// P0-2: Order management
		clientAuthProtected.POST("/orders", commerceH.CreateOrder)
		clientAuthProtected.GET("/orders", commerceH.ListOrders)
		clientAuthProtected.GET("/orders/:id", commerceH.GetOrder)

		// P0-3: Charging system
		clientAuthProtected.GET("/charge/sites", commerceH.ListChargeSites)
		clientAuthProtected.POST("/charge/create", commerceH.CreateChargeOrder)
		clientAuthProtected.GET("/charge/status/:trade_no", commerceH.GetChargeStatus)
		clientAuthProtected.POST("/charge/redeem-card", commerceH.RedeemCard)
		clientAuthProtected.GET("/charge/orders", commerceH.ListChargeOrders)
		clientAuthProtected.GET("/charge/orders/:id", commerceH.GetChargeOrderDetail)

		// P0-4: Balance system
		clientAuthProtected.GET("/balance", commerceH.GetBalance)
		clientAuthProtected.GET("/balance/transactions", commerceH.ListBalanceTransactions)

		// P1-1: Node list (client visible)
		clientAuthProtected.GET("/nodes", clientExtH.ListClientNodes)
		clientAuthProtected.GET("/nodes/:id/config", clientExtH.GetNodeConfig)
		clientAuthProtected.GET("/nodes/:id/link", clientExtH.GetNodeLink)
		clientAuthProtected.GET("/nodes/:id/qrcode", clientExtH.GetNodeQRCode)

		// P1-2: Referral system
		clientAuthProtected.GET("/referral/code", clientExtH.GetReferralCode)
		clientAuthProtected.GET("/referral/stats", clientExtH.GetReferralStats)
		clientAuthProtected.GET("/referral/records", clientExtH.ListReferralRecords)
		clientAuthProtected.GET("/referral/withdrawals", clientExtH.ListReferralWithdrawals)
		clientAuthProtected.POST("/referral/withdraw", clientExtH.RequestWithdrawal)

		// P1-3: Ticket system
		clientAuthProtected.POST("/tickets", clientExtH.CreateTicket)
		clientAuthProtected.GET("/tickets", clientExtH.ListTickets)
		clientAuthProtected.GET("/tickets/:id", clientExtH.GetTicket)
		clientAuthProtected.POST("/tickets/:id/reply", clientExtH.ReplyTicket)
		clientAuthProtected.POST("/tickets/:id/close", clientExtH.CloseTicket)

		// P1-4: Invoices (reuse plan orders) — 与文档设计统一为 /invoices
		clientAuthProtected.GET("/invoices", commerceH.ListOrders)
		clientAuthProtected.GET("/invoices/:id", commerceH.GetOrder)

		// P2-1: Gift system
		clientAuthProtected.GET("/gifts", clientExtH.ListGifts)
		clientAuthProtected.POST("/gifts/:id/claim", clientExtH.ClaimGift)

		// P2-2: Articles
		clientAuthProtected.GET("/articles", clientExtH.ListArticles)
		clientAuthProtected.GET("/articles/:slug", clientExtH.GetArticle)

		// P2-3: Subscription reset — 与文档设计统一为 /reset-subscription
		clientAuthProtected.POST("/reset-subscription", clientExtH.ResetSubscription)

		// P3-1: Shared accounts
		clientAuthProtected.GET("/shared-accounts", clientExtH.ListSharedAccounts)
		clientAuthProtected.GET("/shared-accounts/:id", clientExtH.GetSharedAccount)
		clientAuthProtected.POST("/shared-accounts/:id/repair", clientExtH.RequestRepair)

		// P3-2: IP whitelist — 与文档设计统一为 /settings/whitelist
		clientAuthProtected.GET("/settings/whitelist", clientExtH.ListIPWhitelist)
		clientAuthProtected.POST("/settings/auto-add-ip", clientExtH.AutoAddIP)
		clientAuthProtected.DELETE("/settings/whitelist/:id", clientExtH.RemoveIPWhitelist)

		// P3-3: Self-unban
		clientAuthProtected.POST("/self-unban", clientExtH.SelfUnban)
		clientAuthProtected.GET("/checktime", clientExtH.CheckTime)
		clientAuthProtected.GET("/connection-info", clientExtH.GetConnectionInfo)

		// P3-22: Shared account apply
		clientAuthProtected.POST("/shared-accounts/:id/apply", clientExtH.ApplySharedAccount)
	}

	return r
}

// containsInt64 checks if a slice contains a specific int64 value.
// buildPublicClientConfigItems 组装门户「更多订阅」弹窗用的格式列表。
//
// 可见性规则（2026-11-09 修正）：
//   - plan_ids 为空 = 通用配置，对所有套餐可见（管理端列表里显示为 "All"）；
//   - plan_ids 非空 = 只对这些套餐的客户端显示。
//
// 之前的实现把「空 plan_ids」当成了「未关联 → 不显示」，与后台列表的 "All"
// 语义相反：库里已有的 Sing-Box / V2Ray JSON / 旧的 Clash 配置全部从门户消失，
// 用户只看到 Base64 / Raw 两种格式（"订阅格式少了很多"）。
func buildPublicClientConfigItems(
	ctx context.Context,
	mihomoRepo *repository.MihomoConfigRepository,
	subFmtRepo *repository.SubscriptionFormatRepository,
	planID int64,
) ([]gin.H, error) {
	configs, err := mihomoRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	cfgItems := make([]gin.H, 0, len(configs))
	for _, cfg := range configs {
		if !cfg.Enabled {
			continue
		}
		planIDs := []int64(cfg.PlanIDs)
		// 未关联套餐 = 通用配置（All），对所有套餐可见；关联了则只对命中的套餐可见。
		if len(planIDs) > 0 && !containsInt64(planIDs, planID) {
			continue
		}
		cfgItems = append(cfgItems, gin.H{
			"id":          cfg.ID,
			"name":        cfg.Name,
			"description": cfg.Description,
			"format":      cfg.Format,
			"client_type": cfg.ClientType,
			"platform":    cfg.Platform,
			"sort_order":  cfg.SortOrder,
			"plan_ids":    planIDs,
			"type":        "config",
		})
	}

	formats, err := subFmtRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	fmtItems := make([]gin.H, 0, len(formats))
	for _, format := range formats {
		if !format.Enabled {
			continue
		}
		// 空 plan_ids = 通用格式（管理端显示 "All"），对所有套餐可见；
		// 关联了套餐的则只对该套餐的客户端显示。
		if len(format.PlanIDs) > 0 && !containsInt64([]int64(format.PlanIDs), planID) {
			continue
		}
		fmtItems = append(fmtItems, gin.H{
			"id":          format.ID,
			"name":        format.Name,
			"description": format.Description,
			"format":      format.Format,
			"client_type": format.ClientType,
			"platform":    "",
			"sort_order":  format.SortOrder,
			"plan_ids":    format.PlanIDs,
			"type":        "format",
		})
	}

	return append(cfgItems, fmtItems...), nil
}

func containsInt64(slice []int64, val int64) bool {
	for _, v := range slice {
		if v == val {
			return true
		}
	}
	return false
}

// wafNodeSyncerAdapter adapts *agent.NodeServerManager to waf.NodeSyncer.
// It converts waf.WAFFile (service layer) to agentpb.WAFFile (proto layer)
// before forwarding to NodeServerManager.SyncWAFFiles.
type wafNodeSyncerAdapter struct {
	mgr *agent.NodeServerManager
}

func (a *wafNodeSyncerAdapter) SyncWAFFiles(ctx context.Context, serverID int64, files []*wafSvc.WAFFile) error {
	pbFiles := make([]*agentpb.WAFFile, 0, len(files))
	for _, f := range files {
		pbFiles = append(pbFiles, &agentpb.WAFFile{
			Path:    f.Path,
			Content: f.Content,
			Hash:    f.Hash,
		})
	}
	return a.mgr.SyncWAFFiles(ctx, serverID, pbFiles)
}

// wafNodeOperatorAdapter adapts nodeserver.Service + agent.NodeServerManager
// to wafHandler.NodeOperator. It delegates IsLocalServer to nodeserver.Service
// and converts waf.WAFFile to agentpb.WAFFile for SyncWAFFiles.
type wafNodeOperatorAdapter struct {
	svc *nodeServerSvc.Service
	mgr *agent.NodeServerManager
}

func (a *wafNodeOperatorAdapter) IsLocalServer(ctx context.Context, serverID int64) bool {
	if a.svc != nil {
		return a.svc.IsLocalServer(ctx, serverID)
	}
	if a.mgr != nil {
		return a.mgr.IsLocalServer(serverID)
	}
	return true
}

func (a *wafNodeOperatorAdapter) ReadConfigFileOnServer(ctx context.Context, serverID int64, coreType string) ([]byte, string, error) {
	if a.svc != nil {
		return a.svc.ReadConfigFileOnServer(ctx, serverID, coreType)
	}
	return nil, "", fmt.Errorf("node operator not configured")
}

func (a *wafNodeOperatorAdapter) SyncWAFFiles(ctx context.Context, serverID int64, files []*wafSvc.WAFFile) error {
	pbFiles := make([]*agentpb.WAFFile, 0, len(files))
	for _, f := range files {
		pbFiles = append(pbFiles, &agentpb.WAFFile{
			Path:    f.Path,
			Content: f.Content,
			Hash:    f.Hash,
		})
	}
	return a.mgr.SyncWAFFiles(ctx, serverID, pbFiles)
}

func (a *wafNodeOperatorAdapter) ControlProxy(ctx context.Context, serverID int64, proxyType, action string) error {
	if a.svc != nil {
		return a.svc.ControlProxy(ctx, serverID, proxyType, action)
	}
	if a.mgr != nil {
		return a.mgr.ControlProxy(ctx, serverID, proxyType, action)
	}
	return fmt.Errorf("node operator not configured for ControlProxy")
}

func (a *wafNodeOperatorAdapter) GetInstalledProxyTypes(ctx context.Context, serverID int64) ([]string, error) {
	if a.svc == nil {
		return nil, fmt.Errorf("node service not configured")
	}
	result, err := a.svc.GetProxyStatusRemote(ctx, serverID)
	if err != nil {
		return nil, err
	}
	resp, ok := result.(*agentpb.GetProxyStatusResponse)
	if !ok {
		return nil, fmt.Errorf("unexpected proxy status response type")
	}
	var types []string
	for _, p := range resp.Proxies {
		if p.Installed {
			types = append(types, p.Type)
		}
	}
	return types, nil
}

// wafProxyReloaderAdapter adapts *proxy.Manager to wafHandler.ProxyReloader.
// proxy.Manager.ReloadProxy takes proxy.ProxyType (a string typedef),
// so we convert the string argument.
type wafProxyReloaderAdapter struct {
	mgr *proxySvc.Manager
}

func (a *wafProxyReloaderAdapter) DetectProxy(proxyType string) wafHandler.ProxyInfo {
	info := a.mgr.DetectProxy(proxySvc.ProxyType(proxyType))
	return wafHandler.ProxyInfo{
		Installed: info.Installed,
		Status:    info.Status,
	}
}

func (a *wafProxyReloaderAdapter) ReloadProxy(ctx context.Context, proxyType string) error {
	return a.mgr.ReloadProxy(ctx, proxySvc.ProxyType(proxyType))
}

func (a *wafProxyReloaderAdapter) SaveAndApply(ctx context.Context, proxyType string) error {
	return a.mgr.SaveAndApplyProxy(ctx, 1, true, proxySvc.ProxyType(proxyType))
}

// autoDistributeCertFn 在"节点签好的证书落库"之后，把最新证书**同步给使用它的节点** ✓。
//
// ⚠ 用包级函数变量而不是结构体字段 ✗：适配器是以**值**传给 manager 的 ✓，
// 之后再改副本无效 ✗；函数变量在调用时读取 ✓，因此可以后置注入 ✓。
var autoDistributeCertFn func(ctx context.Context, certID int64)

// publicCertSinkAdapter 把 Agent 回传的公网证书接到证书服务的落盘落库逻辑上 ✓。
// 放在 router 包是为了避免 runtime/agent ↔ service/certificate 之间的循环依赖 ✗。
type publicCertSinkAdapter struct {
	svc *certService.Service
}

func (a publicCertSinkAdapter) StoreAgentIssuedCert(ctx context.Context, res *agent.PublicCertResult) (int64, error) {
	if a.svc == nil || res == nil {
		return 0, nil
	}
	c, err := a.svc.StoreAgentIssuedCert(ctx, certService.AgentIssuedCertInput{
		CertID:       res.CertID,
		Identifiers:  res.Identifiers,
		CertPEM:      res.CertPEM,
		KeyPEM:       res.KeyPEM,
		FullchainPEM: res.FullchainPEM,
		ExpiresAt:    res.ExpiresAt,
		CA:           res.CA,
		ServerID:     res.ServerID,
		// 挑战方式 + 面板 DNS 通道 id：节点回传的实际值 ✓ → 落库 = "创建时的选择" ✓
		//（续期时原样复用 ✓，见 certificates.challenge_type/dns_channel_id 的注释 ✓）
		ChallengeType: res.Challenge,
		DNSChannelID:  res.DNSChannelID,
	})
	if err != nil || c == nil {
		return 0, err
	}
	// 落库成功后**自动分发**给使用该证书的其它节点 ✓（异步 ✓，不拖慢节点回传 ✓）
	// 只有**面板持有 PEM** 的证书才自动分发 ✓ —— 节点上报的证书按新口径只留元数据 ✗，
	// 分发守卫会拒绝 ✓，没必要白跑一趟 ✓（也就不会在日志里刷无意义的失败 ✗）。
	if autoDistributeCertFn != nil && strings.TrimSpace(c.CertContent) != "" {
		go autoDistributeCertFn(context.Background(), c.ID)
	}
	// 续期/重报后还要刷新**面板本机**的副本 ✓（本机没有 sync ✗，不刷新的话本机内核会一直吐旧证书 ✗），
	// 并在刷新成功后**重启本机代理** ✓（caddy 缓存证书 ✗，只 reload 不生效 ✓）。
	if a.svc != nil {
		go func(id int64) {
			if lerr := a.svc.SyncLocalCopyIfLanded(context.Background(), id); lerr != nil {
				log.Printf("[cert] 刷新本机证书副本失败（cert %d）：%v", id, lerr)
				return
			}
			reloadLocalProxiesAfterCertRefresh(id)
		}(c.ID)
	}
	return c.ID, nil
}

// acmeEmailAdapter 把面板的 ACME 邮箱服务接成"解析邮箱"能力 ✓。
// 放在 router 包以避免 runtime/agent、api/handlers 与 service 之间的循环依赖 ✗。
type acmeEmailAdapter struct {
	svc *certService.ACMEEmailService
}

// ResolveACMEAccount 返回账号的邮箱 + CA + EAB ✓（签发时自动带上 ✓，不用手填 ✗）。
func (a acmeEmailAdapter) ResolveACMEAccount(ctx context.Context, id int64) (certsHandler.ACMEAccountInfo, error) {
	if a.svc == nil {
		return certsHandler.ACMEAccountInfo{}, fmt.Errorf("acme account service not available")
	}
	var (
		cfg *entity.ACMEAccountConfig
		err error
	)
	if id > 0 {
		cfg, err = a.svc.GetByID(ctx, id)
	} else {
		cfg, err = a.svc.GetDefault(ctx)
	}
	if err != nil || cfg == nil {
		return certsHandler.ACMEAccountInfo{}, err
	}
	return certsHandler.ACMEAccountInfo{
		Email:      cfg.Email,
		CAProvider: cfg.CAProvider,
		EABKeyID:   cfg.EABKeyID,
		EABMACKey:  cfg.EABMACKey,
	}, nil
}

func (a acmeEmailAdapter) ResolveACMEEmail(ctx context.Context, id int64) (string, error) {
	if a.svc == nil {
		return "", fmt.Errorf("acme email service not available")
	}
	if id > 0 {
		cfg, err := a.svc.GetByID(ctx, id)
		if err != nil {
			return "", err
		}
		return cfg.Email, nil
	}
	cfg, err := a.svc.GetDefault(ctx)
	if err != nil {
		return "", err
	}
	return cfg.Email, nil
}

// publicCertEnvAdapter 给"节点续期"准备注册上下文 ✓：
// 邮箱取面板的默认 ACME 账号 ✓，EAB 按 CA 自动关联 ✓（与签发路径同一套规则 ✓）。
type publicCertEnvAdapter struct {
	acmeSvc *certService.ACMEEmailService
	eabSvc  *certService.EABConfigService
}

func (a publicCertEnvAdapter) IssuanceContextFor(ctx context.Context, caProvider string) (string, string, string) {
	email := ""
	if a.acmeSvc != nil {
		if def, err := a.acmeSvc.GetDefault(ctx); err == nil && def != nil {
			email = strings.TrimSpace(def.Email)
		}
	}
	ca := strings.ToLower(strings.TrimSpace(caProvider))
	if a.eabSvc == nil || ca == "" {
		return email, "", ""
	}

	// ⚠ 节点侧必须带"**没用过的**"EAB ✗ ——
	// 目标节点可能是**从没注册过账号**的机器（例如 1.8 ✗），它第一次签发要真的去注册 ✓，
	// 而库里那把很可能**已经用来注册过别的账号、按 Google 的规则已作废** ✗。
	// 所以这里按 CA **现场申请一把新的** ✓（Google 用已存服务账号 ✓、ZeroSSL 用邮箱换 ✓）；
	// 拿不到新的（没授权/没邮箱）再退回库里那把 ✓（对已有账号的节点，反正也不会用 EAB ✓）。
	switch ca {
	case "google":
		if cfg, err := a.eabSvc.MintGoogleEAB(ctx); err == nil && cfg != nil && cfg.KeyID != "" {
			log.Printf("[router] node issuance: minted fresh Google EAB kid=%s", cfg.KeyID)
			return email, cfg.KeyID, cfg.MACKey
		} else if err != nil {
			log.Printf("[router] node issuance: mint Google EAB failed (%v), falling back to stored one", err)
		}
	case "zerossl":
		if strings.Contains(email, "@") {
			if cfg, err := a.eabSvc.FetchZeroSSLEAB(ctx, email); err == nil && cfg != nil && cfg.KeyID != "" {
				log.Printf("[router] node issuance: fetched fresh ZeroSSL EAB kid=%s", cfg.KeyID)
				return email, cfg.KeyID, cfg.MACKey
			} else if err != nil {
				log.Printf("[router] node issuance: fetch ZeroSSL EAB failed (%v), falling back to stored one", err)
			}
		}
	}

	cfg, err := a.eabSvc.GetByCA(ctx, ca)
	if err != nil || cfg == nil {
		return email, "", ""
	}
	return email, strings.TrimSpace(cfg.KeyID), strings.TrimSpace(cfg.MACKey)
}

// eabConfigAdapter 把面板的 EAB 独立配置服务接成"按 ID 解析 CA + EAB"能力 ✓。
type eabConfigAdapter struct {
	svc *certService.EABConfigService
}

// ResolveEABConfigForCA 按 CA 自动关联一份 EAB ✓（找不到返回 nil,nil ✓）。
func (a eabConfigAdapter) ResolveEABConfigForCA(ctx context.Context, caProvider string) (*certsHandler.EABConfigInfo, error) {
	if a.svc == nil {
		return nil, nil
	}
	cfg, err := a.svc.GetByCA(ctx, caProvider)
	if err != nil || cfg == nil {
		return nil, err
	}
	return &certsHandler.EABConfigInfo{
		Name:       cfg.Name,
		CAProvider: cfg.CAProvider,
		KeyID:      cfg.KeyID,
		MACKey:     cfg.MACKey,
	}, nil
}

// FetchGoogleEAB 用 GCP 授权创建一对 Google EAB ✓（必须授权 ✓，邮箱换不到 ✗）。
func (a eabConfigAdapter) FetchGoogleEAB(ctx context.Context, projectID, serviceAccountJSON, accessToken string) (*certsHandler.EABConfigInfo, error) {
	if a.svc == nil {
		return nil, fmt.Errorf("eab config service not available")
	}
	cfg, err := a.svc.FetchGoogleEAB(ctx, projectID, serviceAccountJSON, accessToken)
	if err != nil || cfg == nil {
		return nil, err
	}
	return &certsHandler.EABConfigInfo{
		Name: cfg.Name, CAProvider: cfg.CAProvider, KeyID: cfg.KeyID, MACKey: cfg.MACKey,
	}, nil
}

// MintGoogleEAB 强制用已存服务账号申请一把全新的 Google EAB ✓（给节点首次注册用 ✓）。
func (a eabConfigAdapter) MintGoogleEAB(ctx context.Context) (*certsHandler.EABConfigInfo, error) {
	if a.svc == nil {
		return nil, fmt.Errorf("eab config service not available")
	}
	cfg, err := a.svc.MintGoogleEAB(ctx)
	if err != nil || cfg == nil {
		return nil, err
	}
	return &certsHandler.EABConfigInfo{
		Name: cfg.Name, CAProvider: cfg.CAProvider, KeyID: cfg.KeyID, MACKey: cfg.MACKey,
	}, nil
}

// EnsureGoogleEAB 保证 Google 有一份可用 EAB ✓（缺了就用存过的服务账号现场再申请 ✓）。
func (a eabConfigAdapter) EnsureGoogleEAB(ctx context.Context) (*certsHandler.EABConfigInfo, bool, error) {
	if a.svc == nil {
		return nil, false, nil
	}
	cfg, fresh, err := a.svc.EnsureGoogleEAB(ctx)
	if err != nil || cfg == nil {
		return nil, false, err
	}
	return &certsHandler.EABConfigInfo{
		Name: cfg.Name, CAProvider: cfg.CAProvider, KeyID: cfg.KeyID, MACKey: cfg.MACKey,
	}, fresh, nil
}

// FetchZeroSSLEAB 用邮箱向 ZeroSSL 自动领 EAB ✓（首次申请即自动注册 ✓）。
func (a eabConfigAdapter) FetchZeroSSLEAB(ctx context.Context, email string) (*certsHandler.EABConfigInfo, error) {
	if a.svc == nil {
		return nil, fmt.Errorf("eab config service not available")
	}
	cfg, err := a.svc.FetchZeroSSLEAB(ctx, email)
	if err != nil || cfg == nil {
		return nil, err
	}
	return &certsHandler.EABConfigInfo{
		Name:       cfg.Name,
		CAProvider: cfg.CAProvider,
		KeyID:      cfg.KeyID,
		MACKey:     cfg.MACKey,
	}, nil
}

func (a eabConfigAdapter) ResolveEABConfig(ctx context.Context, id int64) (*certsHandler.EABConfigInfo, error) {
	if a.svc == nil {
		return nil, fmt.Errorf("eab config service not available")
	}
	cfg, err := a.svc.GetByID(ctx, id)
	if err != nil || cfg == nil {
		return nil, err
	}
	return &certsHandler.EABConfigInfo{
		Name:       cfg.Name,
		CAProvider: cfg.CAProvider,
		KeyID:      cfg.KeyID,
		MACKey:     cfg.MACKey,
	}, nil
}

// xrayConfigApplier 把「服务端自己改的出站/路由」热下发到运行中的 xray：
// 本地节点直连 xray gRPC，远程节点经 Agent 转发，与前端调用的 /xray/control/*
// 共用同一个 ControlProvider 实现。改完只写盘、不重启核心。
//
// control 在 xrayControlH 创建后才注入（outboundconfig / nodeserver / warp 这些
// handler 的创建顺序在前），所以这里用可变字段而不是构造参数。
type xrayConfigApplier struct {
	control *coredata.ControlProvider
}

func (a *xrayConfigApplier) provider() (*coredata.ControlProvider, error) {
	if a == nil || a.control == nil {
		return nil, fmt.Errorf("xray control provider not configured")
	}
	return a.control, nil
}

// AddOutbound 热添加/覆盖一条出站（同 tag 会先移除，可重复下发）。
func (a *xrayConfigApplier) AddOutbound(ctx context.Context, serverID int64, configJSON []byte) error {
	p, err := a.provider()
	if err != nil {
		return err
	}
	return p.AddOutbound(ctx, serverID, configJSON)
}

// RemoveOutbound 从运行中的 xray 移除一条出站（不存在视为成功）。
func (a *xrayConfigApplier) RemoveOutbound(ctx context.Context, serverID int64, tag string) error {
	p, err := a.provider()
	if err != nil {
		return err
	}
	return p.RemoveOutbound(ctx, serverID, tag)
}

// ApplyRouting 全量替换运行中 xray 的路由规则。
func (a *xrayConfigApplier) ApplyRouting(ctx context.Context, serverID int64, routingJSON []byte) error {
	p, err := a.provider()
	if err != nil {
		return err
	}
	return p.ApplyRouting(ctx, serverID, routingJSON)
}

// singboxV2RayAPIListen 从运行中的 sing-box 配置解析 v2ray_api.listen。
//
// 面板在渲染配置时会注入 experimental.v2ray_api（见 coreconfig.EnsureSingboxV2RayAPI），
// 但用户可能改过端口，所以优先读真正生效的 runtime/singbox.jsonc；读不到时由调用方
// 回退到默认地址（127.0.0.1:10086）。
func singboxV2RayAPIListen(dataDir string) string {
	return singboxExperimentalAddr(dataDir, "v2ray_api", "listen")
}

// singboxClashAPIListen 从运行中的配置解析 clash_api.external_controller。
// 面板「实时连接」按这个地址读取，用户改过端口也能跟上。
func singboxClashAPIListen(dataDir string) string {
	return singboxExperimentalAddr(dataDir, "clash_api", "external_controller")
}

// singboxClashAPISecret 从运行中的配置解析 clash_api.secret（用于面板读取鉴权）。
func singboxClashAPISecret(dataDir string) string {
	return singboxExperimentalAddr(dataDir, "clash_api", "secret")
}

// singboxClashAPIEnabled 判断运行中的 sing-box 是否显式开启了 clash_api。
//
// 「实时连接」必须按这个开关决定是否去读：关闭时直接展示「已关闭」。
// 以前地址解析为空会回退默认 127.0.0.1:9090 去连，用户关掉 clash_api 后
// 页面永远显示 connection refused，看起来像功能坏了。
// 环境变量 CF_SINGBOX_CLASH_API 显式指定地址时视为开启（面板可能读不到
// 节点运行盘上的配置）。
func singboxClashAPIEnabled(dataDir string) bool {
	if strings.TrimSpace(os.Getenv("CF_SINGBOX_CLASH_API")) != "" {
		return true
	}
	return singboxClashAPIListen(dataDir) != ""
}

// singboxExperimentalAddr 读取 runtime/singbox.jsonc 里 experimental.<section>.<field>。
func singboxExperimentalAddr(dataDir, section, field string) string {
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "runtime", "singbox.jsonc"))
	if err != nil {
		return ""
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(coreconfigSvc.StripJSONC(raw), &cfg); err != nil {
		return ""
	}
	exp, _ := cfg["experimental"].(map[string]interface{})
	if exp == nil {
		return ""
	}
	sec, _ := exp[section].(map[string]interface{})
	if sec == nil {
		return ""
	}
	v, _ := sec[field].(string)
	return strings.TrimSpace(v)
}

// seedBaselineRoutingOnce 给存量节点补一次默认路由基线（内网/Google 直连 + 广告拦截）。
//
// 设计约束（2026-11-18 与用户确认）：
//   - 规则写进 core_configs 的路由段（数据库），用户之后能在路由页自由修改/删除；
//   - 不写死在最终生成的配置文件里，同步时也不再注入；
//   - 用 system_settings 标记只跑一次，删掉的规则不会在下次启动时复活。
func seedBaselineRoutingOnce(ctx context.Context, svc *coreconfigSvc.Service, database *gorm.DB, settings *repository.SystemSettingRepository) {
	const markerKey = "migration.baseline_routing.v1"
	if v, err := settings.GetByKey(ctx, markerKey); err == nil && strings.TrimSpace(v) != "" {
		return
	}
	ids, err := repository.NewNodeServerRepository(database).ListAllServerIDs(ctx)
	if err != nil {
		log.Printf("WARNING: baseline routing: list servers failed: %v", err)
		return
	}
	total := 0
	for _, id := range ids {
		for _, coreType := range []string{"xray", "singbox"} {
			n, err := svc.EnsureBaselineRouting(ctx, id, coreType)
			if err != nil {
				log.Printf("WARNING: baseline routing: server %d %s: %v", id, coreType, err)
				continue
			}
			total += n
		}
	}
	if err := settings.Set(ctx, markerKey, "done"); err != nil {
		log.Printf("WARNING: baseline routing: mark done failed: %v", err)
		return
	}
	log.Printf("baseline routing: seeded %d rules across %d servers", total, len(ids))
}

// backfillXrayRuleTagsOnce 给存量 xray 路由规则补 ruleTag（规则名称）。
//
// 「地区一键导入」早期版本写入的规则没有 ruleTag，路由页的「规则名称」列是空的。
// 这里一次性补齐（system_settings 标记，只跑一次），之后新写入的规则由
// coreconfig.NewRuleTag() 直接带名字，用户改名也不会被覆盖。
func backfillXrayRuleTagsOnce(ctx context.Context, svc *coreconfigSvc.Service, database *gorm.DB, settings *repository.SystemSettingRepository) {
	const markerKey = "migration.xray_rule_tags.v1"
	if v, err := settings.GetByKey(ctx, markerKey); err == nil && strings.TrimSpace(v) != "" {
		return
	}
	ids, err := repository.NewNodeServerRepository(database).ListAllServerIDs(ctx)
	if err != nil {
		log.Printf("WARNING: rule tag backfill: list servers failed: %v", err)
		return
	}
	total := 0
	for _, id := range ids {
		n, err := svc.BackfillXrayRuleTags(ctx, id)
		if err != nil {
			log.Printf("WARNING: rule tag backfill: server %d: %v", id, err)
			continue
		}
		total += n
	}
	if err := settings.Set(ctx, markerKey, "done"); err != nil {
		log.Printf("WARNING: rule tag backfill: mark done failed: %v", err)
		return
	}
	log.Printf("rule tag backfill: added %d tags across %d servers", total, len(ids))
}

// reorderBaselineGoogleFirstOnce 给存量节点把 Google 直连基线移到最前面。
// 只调整已存在规则的位置，不新增/恢复用户删除的规则（system_settings 标记，只跑一次）。
func reorderBaselineGoogleFirstOnce(ctx context.Context, svc *coreconfigSvc.Service, database *gorm.DB, settings *repository.SystemSettingRepository) {
	const markerKey = "migration.baseline_google_first.v1"
	if v, err := settings.GetByKey(ctx, markerKey); err == nil && strings.TrimSpace(v) != "" {
		return
	}
	ids, err := repository.NewNodeServerRepository(database).ListAllServerIDs(ctx)
	if err != nil {
		log.Printf("WARNING: baseline google first: list servers failed: %v", err)
		return
	}
	total := 0
	for _, id := range ids {
		for _, coreType := range []string{"xray", "singbox"} {
			moved, err := svc.BaselineGoogleFirst(ctx, id, coreType)
			if err != nil {
				log.Printf("WARNING: baseline google first: server %d %s: %v", id, coreType, err)
				continue
			}
			if moved {
				total++
			}
		}
	}
	if err := settings.Set(ctx, markerKey, "done"); err != nil {
		log.Printf("WARNING: baseline google first: mark done failed: %v", err)
		return
	}
	log.Printf("baseline google first: moved %d routing section(s) across %d servers", total, len(ids))
}

// publicSubscriptionEndpointItem 是公开订阅端点列表的脱敏字段集。
// 安全审计 v7 L-2：匿名访问者只需要域名/路径来拼接订阅地址；内部备注（description）
// 与时间戳不下发，避免泄露内部命名/用途。
type publicSubscriptionEndpointItem struct {
	ID      int64  `json:"id"`
	Domain  string `json:"domain"`
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
}

func publicSubscriptionEndpointItems(endpoints []entity.SubscriptionEndpoint) []publicSubscriptionEndpointItem {
	out := make([]publicSubscriptionEndpointItem, 0, len(endpoints))
	for _, e := range endpoints {
		out = append(out, publicSubscriptionEndpointItem{
			ID:      e.ID,
			Domain:  e.Domain,
			Path:    e.Path,
			Enabled: e.Enabled,
		})
	}
	return out
}
