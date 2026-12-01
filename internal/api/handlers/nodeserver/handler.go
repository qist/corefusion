package nodeserver

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/curve25519"

	"corefusion/internal/api/handlers/system"
	"corefusion/internal/api/response"
	"corefusion/internal/model/dto"
	"corefusion/internal/model/vo"
	realityutil "corefusion/internal/reality"
	coreconfigSvc "corefusion/internal/service/coreconfig"
	endpointconfigSvc "corefusion/internal/service/endpointconfig"
	geoRuleSvc "corefusion/internal/service/georule"
	inboundconfigSvc "corefusion/internal/service/inboundconfig"
	nodeserverSvc "corefusion/internal/service/nodeserver"
	outboundconfigSvc "corefusion/internal/service/outboundconfig"
	"corefusion/internal/store/repository"
	"corefusion/pkg/netutil"
)

// XrayRoutingApplier 把路由配置热下发到运行中的 xray（本地直连 gRPC / 远端经 Agent）。
// Implemented by xrayConfigApplier in router.go（内部复用 coredata.ControlProvider）。
//
// 通用协议编辑器保存 routing 段时，服务端过去只写盘、既不热下发也不重启核心，
// 会导致「磁盘是新路由、运行中的 xray 仍是旧路由」且周期同步救不回来。
type XrayRoutingApplier interface {
	ApplyRouting(ctx context.Context, serverID int64, routingJSON []byte) error
}

// Handler handles node server HTTP requests.
type Handler struct {
	svc               *nodeserverSvc.Service
	coreConfigSvc     *coreconfigSvc.Service
	inboundConfigSvc  *inboundconfigSvc.Service
	outboundConfigSvc *outboundconfigSvc.Service
	endpointConfigSvc *endpointconfigSvc.Service
	proxyH            *system.ProxyHandler
	geoRuleSvc        *geoRuleSvc.Service
	chainLinkRepo     *repository.ChainLinkRepository
	routingApplier    XrayRoutingApplier
	// chainLinkProvider 用于手动"同步配置"时把链式代理出站/路由/均衡器一并生成
	// （不注入时 PrepareFullConfig 会生成**不含链式**的配置 —— 点一次"同步"就会
	//  把节点上已有的链式出站覆盖掉，入口流量退回直连）。
	chainLinkProvider coreconfigSvc.ChainLinkProvider
}

// LandLocalCertFilesFn 由 router 注入 ✓：把"**关联到本机节点**的证书"落地到面板磁盘 ✓。
//
// 为什么用注入 ✗：nodeserver 这层拿不到证书服务 ✓（避免 import 环 ✓），
// 沿用本仓库既有的做法 ✓（同 `autoDistributeCertFn` ✓）。
// 语义 ✓：**面板自身也是一个节点** ✓ —— 关联到它的证书才写文件 ✓（跟 Agent 一样 ✓）。
var LandLocalCertFilesFn func(ctx context.Context, certID int64) error

// SyncLocalCertCopyFn 由 router 注入 ✓：证书内容变化后刷新**面板本机已有副本** ✓
// （只在"本机确实落地过这张证书"时生效 ✓），并在刷新后重启本机代理 ✓。
//
// 为什么手动"分发"也要调它 ✗：远端节点由 DistributeToAllServers 写盘 ✓，
// 但本机不是 Agent、不走那条路 ✗ → 不刷新时面板本机（尤其 caddy/nginx 站点）
// 会一直读旧证书 ✗（真机 2026-10-20：节点写到了 certs/example.com，站点读 certs/gg ✗）。
var SyncLocalCertCopyFn func(ctx context.Context, certID int64)

// NewHandler creates a new node server handler.
func NewHandler(svc *nodeserverSvc.Service) *Handler {
	return &Handler{svc: svc}
}

// SetChainLinkRepository injects the chain link repository so the list API can
// report each node's chain-proxy role (entry→exits / exit←entries).
func (h *Handler) SetChainLinkRepository(repo *repository.ChainLinkRepository) {
	h.chainLinkRepo = repo
}

// SetChainLinkProvider 注入链式代理生成器：手动"同步配置"时也要把链式出站/路由/均衡器
// 生成进去，否则"同步"会把节点上已有的链式配置覆盖成不含链式的版本（流量静默退回直连）。
func (h *Handler) SetChainLinkProvider(p coreconfigSvc.ChainLinkProvider) {
	h.chainLinkProvider = p
}

// SetCoreConfigService sets the core config service for protocol management.
func (h *Handler) SetCoreConfigService(svc *coreconfigSvc.Service) {
	h.coreConfigSvc = svc
}

// SetInboundConfigService sets the inbound config service.
func (h *Handler) SetInboundConfigService(svc *inboundconfigSvc.Service) {
	h.inboundConfigSvc = svc
}

// SetOutboundConfigService sets the outbound config service.
func (h *Handler) SetOutboundConfigService(svc *outboundconfigSvc.Service) {
	h.outboundConfigSvc = svc
}

// SetEndpointConfigService sets the endpoint config service (sing-box endpoints[]).
func (h *Handler) SetEndpointConfigService(svc *endpointconfigSvc.Service) {
	h.endpointConfigSvc = svc
}

// SetProxyHandler sets the proxy handler for local proxy management delegation.
func (h *Handler) SetProxyHandler(ph *system.ProxyHandler) {
	h.proxyH = ph
}

// SetGeoRuleService sets the geo rule service for triggering rule sync after core install.
func (h *Handler) SetGeoRuleService(svc *geoRuleSvc.Service) {
	h.geoRuleSvc = svc
}

// SetRoutingApplier 注入「路由段保存后进程内热下发」能力（目前仅 xray）。
func (h *Handler) SetRoutingApplier(applier XrayRoutingApplier) {
	h.routingApplier = applier
}

// auditLog records an administrative action to the audit log.
// It extracts admin identity and request metadata from the gin context.
func (h *Handler) auditLog(c *gin.Context, serverID int64, action, detail string, success bool, errMsg string) {
	adminID, _ := c.Get("user_id")
	var aid int64
	if v, ok := adminID.(int64); ok {
		aid = v
	}
	h.svc.CreateAuditLog(c.Request.Context(), serverID, aid, action, detail, c.ClientIP(), c.Request.UserAgent(), success, errMsg)
}

// List returns all node servers with optional filtering.
// Response includes resource_usage (CPU/Memory/Disk/Network) for each server.
func (h *Handler) List(c *gin.Context) {
	var q dto.NodeServerListQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		response.BadRequest(c, "INVALID_QUERY", err.Error())
		return
	}

	items, total, err := h.svc.ListWithResourceUsage(c.Request.Context(), &q)
	if err != nil {
		response.InternalError(c, "LIST_FAILED", err.Error())
		return
	}

	// 链式代理角色（chain_links 驱动）：入口=有 enabled chain_links 的节点，
	// 出口=作为 exit_server_id 出现的节点。链式入口/出口不再是节点类型，
	// 前端关系列需要这两个集合才能显示"入口→出口 / 出口←入口"。
	if h.chainLinkRepo != nil {
		if links, lerr := h.chainLinkRepo.ListAll(c.Request.Context()); lerr == nil {
			entryFor := make(map[int64][]int64)
			exitFor := make(map[int64][]int64)
			seen := make(map[string]bool)
			for _, l := range links {
				if !l.Enabled {
					continue
				}
				ek := fmt.Sprintf("%d->%d", l.EntryServerID, l.ExitServerID)
				xk := fmt.Sprintf("%d<-%d", l.ExitServerID, l.EntryServerID)
				if !seen[ek] {
					seen[ek] = true
					entryFor[l.EntryServerID] = append(entryFor[l.EntryServerID], l.ExitServerID)
				}
				if !seen[xk] {
					seen[xk] = true
					exitFor[l.ExitServerID] = append(exitFor[l.ExitServerID], l.EntryServerID)
				}
			}
			for i := range items {
				items[i].ChainEntryFor = entryFor[items[i].ID]
				items[i].ChainExitFor = exitFor[items[i].ID]
			}
		} else {
			log.Printf("[nodeserver] list chain links for relationship column failed: %v", lerr)
		}
	}

	hasRemoteAgent := false
	for i := range items {
		if !items[i].IsLocal {
			hasRemoteAgent = true
			break
		}
	}

	response.OK(c, gin.H{
		"items":            items,
		"total":            total,
		"has_remote_agent": hasRemoteAgent,
	})
}

// GetByID returns a single node server by ID.
func (h *Handler) GetByID(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	server, err := h.svc.GetByID(c.Request.Context(), id)
	if err != nil {
		response.NotFound(c, "NOT_FOUND", "server not found")
		return
	}

	// Fetch latest resource usage if metrics collector is available
	var usage *vo.ResourceUsage
	if h.svc.HasMetricsCollector() {
		usage = h.svc.GetResourceUsage(c.Request.Context(), id)
	}

	response.OK(c, h.svc.ToResponse(server, usage))
}

// Create creates a new node server.
func (h *Handler) Create(c *gin.Context) {
	var req dto.NodeServerCreate
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	result, err := h.svc.Create(c.Request.Context(), &req)
	if err != nil {
		response.InternalError(c, "CREATE_FAILED", err.Error())
		return
	}

	// Seed default core_config sections (log, dns, routing, outbounds, etc.)
	// for all supported core types on the new server. This ensures the UI
	// can immediately load protocol sections without "SECTION_NOT_FOUND" errors.
	if h.coreConfigSvc != nil {
		if err := h.coreConfigSvc.SeedDefaults(c.Request.Context(), result.ID); err != nil {
			log.Printf("[nodeserver] SeedDefaults for server %d failed: %v", result.ID, err)
		}
		// SeedDefaults 只补「整段缺失」，不会补段内缺失的基线规则；这里再兜一次，
		// 保证新节点的路由一定带内网/Google 直连 + 广告拦截（幂等，用户删掉后不会被复活
		// 仅限本次创建时执行一次）。
		for _, coreType := range coreconfigSvc.SupportedCoreTypes {
			if _, err := h.coreConfigSvc.EnsureBaselineRouting(c.Request.Context(), result.ID, coreType); err != nil {
				log.Printf("[nodeserver] baseline routing for server %d %s failed: %v", result.ID, coreType, err)
			}
		}
	}

	// bootstrap_token is returned so the frontend can build the curl command.
	// The frontend knows the real scheme/host/port from window.location —
	// the backend can't reliably detect TLS behind a reverse proxy (Caddy/Nginx).

	h.auditLog(c, result.ID, "create", fmt.Sprintf("created node server: %s", req.Name), true, "")
	response.Created(c, result)
}

// Update updates a node server.
func (h *Handler) Update(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	var req dto.NodeServerUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	server, err := h.svc.Update(c.Request.Context(), id, &req)
	if err != nil {
		response.InternalError(c, "UPDATE_FAILED", err.Error())
		return
	}

	h.auditLog(c, id, "update", fmt.Sprintf("updated server: %s", server.Name), true, "")
	response.OK(c, h.svc.ToResponse(server))
}

// Delete removes a node server.
func (h *Handler) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		response.InternalError(c, "DELETE_FAILED", err.Error())
		return
	}

	h.auditLog(c, id, "delete", "deleted node server", true, "")
	response.OK(c, gin.H{"deleted": true})
}

// GenerateBootstrapToken generates a bootstrap token for a server.
// The token is returned in plaintext — it is only shown once.
func (h *Handler) GenerateBootstrapToken(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	result, err := h.svc.GenerateBootstrapToken(c.Request.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, nodeserverSvc.ErrAgentCertStillValid):
			// 证书仍有效：不允许再签一张新身份（续签是自动的，不需要重新引导）
			response.Conflict(c, "AGENT_CERT_STILL_VALID", err.Error())
		case errors.Is(err, nodeserverSvc.ErrBootstrapLocalNode):
			response.Conflict(c, "LOCAL_NODE_NO_TOKEN", err.Error())
		default:
			response.InternalError(c, "TOKEN_GEN_FAILED", err.Error())
		}
		return
	}

	// 令牌只显示一次：禁止任何中间层/浏览器缓存这个响应
	c.Header("Cache-Control", "no-store")
	h.auditLog(c, id, "generate_token", "generated bootstrap token (agent cert invalid)", true, "")
	response.OK(c, result)
}

// GetCACert returns the panel's CA root certificate PEM.
// This is used by the Agent to verify the panel's TLS certificate.
func (h *Handler) GetCACert(c *gin.Context) {
	pem := h.svc.GetCACertPEM()
	if pem == nil {
		response.NotFound(c, "CA_NOT_INITIALIZED", "CA not initialized")
		return
	}

	c.Data(http.StatusOK, "application/x-pem-file", pem)
}

// RevokeAgentCertificate revokes a server's Agent certificate.
// The Agent will be disconnected and its cert added to the CRL.
func (h *Handler) RevokeAgentCertificate(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	var req struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		// Allow empty body with default reason
		req.Reason = "manual_revocation"
	}

	// adminID from JWT context (0 if not available)
	adminID, _ := c.Get("user_id")
	var aid int64
	if v, ok := adminID.(int64); ok {
		aid = v
	}

	if err := h.svc.RevokeAgentCertificate(c.Request.Context(), id, aid, req.Reason); err != nil {
		h.auditLog(c, id, "revoke_cert", fmt.Sprintf("revoke failed: %s", req.Reason), false, err.Error())
		response.InternalError(c, "REVOKE_FAILED", err.Error())
		return
	}

	h.auditLog(c, id, "revoke_cert", fmt.Sprintf("revoked agent certificate: %s", req.Reason), true, "")
	response.OK(c, gin.H{"revoked": true, "server_id": id, "reason": req.Reason})
}

// DistributeCertificate distributes a TLS certificate to a specific server.
func (h *Handler) DistributeCertificate(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	var req struct {
		CertificateID int64 `json:"certificate_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	if err := h.svc.DistributeCertificate(c.Request.Context(), id, req.CertificateID); err != nil {
		h.auditLog(c, id, "distribute_cert", fmt.Sprintf("cert %d", req.CertificateID), false, err.Error())
		response.InternalError(c, "DISTRIBUTE_FAILED", err.Error())
		return
	}
	// 目标是本机节点时，还要刷新面板自己的副本（本机不走 Agent 分发 ✓）
	if h.svc.IsLocalServer(c.Request.Context(), id) && SyncLocalCertCopyFn != nil {
		go SyncLocalCertCopyFn(context.Background(), req.CertificateID)
	}

	h.auditLog(c, id, "distribute_cert", fmt.Sprintf("distributed certificate %d", req.CertificateID), true, "")
	response.OK(c, gin.H{"distributed": true, "server_id": id, "certificate_id": req.CertificateID})
}

// DistributeCertificateToAll distributes a TLS certificate to all associated servers.
func (h *Handler) DistributeCertificateToAll(c *gin.Context) {
	var req struct {
		CertificateID int64 `json:"certificate_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	if err := h.svc.DistributeCertificateToAll(c.Request.Context(), req.CertificateID); err != nil {
		h.auditLog(c, 0, "distribute_cert_all", fmt.Sprintf("cert %d", req.CertificateID), false, err.Error())
		response.InternalError(c, "DISTRIBUTE_FAILED", err.Error())
		return
	}
	// 面板本机不是 Agent → 不走上面的分发；若本机已落地过这张证书，刷新副本并重启本机代理 ✓。
	// SyncLocalCopyIfLanded 只在"已落地"时生效 ✓，不会把只给远端用的证书也写一份到面板 ✗。
	if SyncLocalCertCopyFn != nil {
		go SyncLocalCertCopyFn(context.Background(), req.CertificateID)
	}

	h.auditLog(c, 0, "distribute_cert_all", fmt.Sprintf("distributed certificate %d to all servers", req.CertificateID), true, "")
	response.OK(c, gin.H{"distributed": true, "certificate_id": req.CertificateID})
}

// ──────────────────── Phase 3 Endpoints ────────────────────

// GetFailoverStatus returns the failover status for a primary_backup server.
func (h *Handler) GetFailoverStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	status, err := h.svc.GetFailoverStatus(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "FAILOVER_STATUS_FAILED", err.Error())
		return
	}

	response.OK(c, status)
}

// GetServerRecoverMode returns the recover mode for a specific server.
// GET /api/v1/node-servers/:id/recover-mode
func (h *Handler) GetServerRecoverMode(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	mode, err := h.svc.GetServerRecoverMode(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "RECOVER_MODE_GET_FAILED", err.Error())
		return
	}

	response.OK(c, gin.H{
		"server_id":    id,
		"recover_mode": mode,
		"description":  recoverModeDescription(mode),
	})
}

// SetServerRecoverMode updates the recover mode for a specific server.
// PUT /api/v1/node-servers/:id/recover-mode  { "recover_mode": "auto_switch_back" | "stay_on_promoted" }
func (h *Handler) SetServerRecoverMode(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	var req struct {
		RecoverMode string `json:"recover_mode" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	if err := h.svc.SetServerRecoverMode(c.Request.Context(), id, req.RecoverMode); err != nil {
		h.auditLog(c, id, "set_recover_mode", req.RecoverMode, false, err.Error())
		response.InternalError(c, "RECOVER_MODE_UPDATE_FAILED", err.Error())
		return
	}

	h.auditLog(c, id, "set_recover_mode", req.RecoverMode, true, "")
	response.OK(c, gin.H{
		"updated":      true,
		"server_id":    id,
		"recover_mode": req.RecoverMode,
	})
}

// recoverModeDescription returns a human-readable description of the recover mode.
func recoverModeDescription(mode string) string {
	switch mode {
	case "auto_switch_back":
		return "When the original primary recovers, traffic is automatically switched back to it."
	case "stay_on_promoted":
		return "The promoted backup stays as primary permanently. The original primary becomes a regular backup until the next failover."
	default:
		return "Unknown mode."
	}
}

// TriggerFailoverCheck triggers a manual failover check.
func (h *Handler) TriggerFailoverCheck(c *gin.Context) {
	if err := h.svc.TriggerFailoverCheck(c.Request.Context()); err != nil {
		response.InternalError(c, "FAILOVER_CHECK_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"triggered": true})
}

// SyncMirror triggers an immediate mirror sync for a specific mirror node.
func (h *Handler) SyncMirror(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	if err := h.svc.SyncMirrorNow(c.Request.Context(), id); err != nil {
		h.auditLog(c, id, "sync_mirror", "mirror sync", false, err.Error())
		response.InternalError(c, "MIRROR_SYNC_FAILED", err.Error())
		return
	}

	h.auditLog(c, id, "sync_mirror", "triggered mirror sync", true, "")
	response.OK(c, gin.H{"synced": true, "mirror_id": id})
}

// GetMirrorStatus returns the sync status of a mirror node.
func (h *Handler) GetMirrorStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	status, err := h.svc.GetMirrorStatus(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "MIRROR_STATUS_FAILED", err.Error())
		return
	}

	response.OK(c, status)
}

// GenerateChainConfig generates chain proxy outbound config for a chain_entry node.
func (h *Handler) GenerateChainConfig(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	outbounds, rules, err := h.svc.GenerateChainConfig(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "CHAIN_CONFIG_FAILED", err.Error())
		return
	}

	response.OK(c, gin.H{
		"outbounds":     outbounds,
		"routing_rules": rules,
	})
}

// GetChainHealthStatus returns health status of all chain_exit nodes for a chain_entry.
func (h *Handler) GetChainHealthStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	statuses, err := h.svc.GetChainHealthStatus(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "CHAIN_HEALTH_FAILED", err.Error())
		return
	}

	response.OK(c, gin.H{"exits": statuses})
}

// ListBillableServers returns server IDs that participate in billing.
func (h *Handler) ListBillableServers(c *gin.Context) {
	ids, err := h.svc.ListBillableServerIDs(c.Request.Context())
	if err != nil {
		response.InternalError(c, "BILLING_FILTER_FAILED", err.Error())
		return
	}

	response.OK(c, gin.H{"server_ids": ids, "count": len(ids)})
}

// ValidateChainConfig validates a chain_config JSON.
func (h *Handler) ValidateChainConfig(c *gin.Context) {
	var req struct {
		NodeType    string `json:"node_type" binding:"required"`
		ChainConfig string `json:"chain_config"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	if err := h.svc.ValidateChainConfig(req.NodeType, req.ChainConfig); err != nil {
		response.BadRequest(c, "VALIDATION_FAILED", err.Error())
		return
	}

	response.OK(c, gin.H{"valid": true})
}

// ──────────────────── Phase 4 Endpoints ────────────────────

// SyncUser triggers user credential sync to all servers.
// POST /node-servers/users/sync  {client_id, action}
func (h *Handler) SyncUser(c *gin.Context) {
	var req struct {
		ClientID int64  `json:"client_id" binding:"required"`
		Action   string `json:"action" binding:"required"` // add, update, remove
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	detail := fmt.Sprintf("client_id=%d action=%s", req.ClientID, req.Action)
	if err := h.svc.SyncUserToServers(c.Request.Context(), req.ClientID, req.Action); err != nil {
		h.auditLog(c, 0, "sync_user", detail, false, err.Error())
		response.InternalError(c, "SYNC_FAILED", err.Error())
		return
	}
	h.auditLog(c, 0, "sync_user", detail, true, "")

	response.OK(c, gin.H{"synced": true, "client_id": req.ClientID, "action": req.Action})
}

// SyncUserRemoval removes a user from all servers.
// DELETE /node-servers/users/:client_id
func (h *Handler) SyncUserRemoval(c *gin.Context) {
	clientID, err := strconv.ParseInt(c.Param("client_id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid client ID")
		return
	}

	if err := h.svc.SyncUserRemoval(c.Request.Context(), clientID); err != nil {
		h.auditLog(c, 0, "sync_user_removal", fmt.Sprintf("client_id=%d", clientID), false, err.Error())
		response.InternalError(c, "SYNC_REMOVAL_FAILED", err.Error())
		return
	}
	h.auditLog(c, 0, "sync_user_removal", fmt.Sprintf("client_id=%d", clientID), true, "")

	response.OK(c, gin.H{"removed": true, "client_id": clientID})
}

// GetRetryQueueStatus returns the current retry queue size.
func (h *Handler) GetRetryQueueStatus(c *gin.Context) {
	size := h.svc.GetRetryQueueSize()
	response.OK(c, gin.H{"pending_count": size})
}

// ProcessRetryQueue manually triggers retry queue processing.
func (h *Handler) ProcessRetryQueue(c *gin.Context) {
	h.svc.ProcessRetryQueue(c.Request.Context())
	response.OK(c, gin.H{"processed": true})
}

// GetTrafficStats returns multi-server traffic collector statistics.
func (h *Handler) GetTrafficStats(c *gin.Context) {
	stats := h.svc.GetTrafficStats()
	if stats == nil {
		response.OK(c, gin.H{"enabled": false})
		return
	}
	response.OK(c, gin.H{"enabled": true, "stats": stats})
}

// ──────────────────── Phase 5 Endpoints ────────────────────

// GetDashboardStatus returns the aggregated server health summary.
func (h *Handler) GetDashboardStatus(c *gin.Context) {
	summary, err := h.svc.GetDashboardStatus(c.Request.Context())
	if err != nil {
		response.InternalError(c, "DASHBOARD_FAILED", err.Error())
		return
	}
	response.OK(c, summary)
}

// RecommendRegion recommends a region for a client IP.
func (h *Handler) RecommendRegion(c *gin.Context) {
	var req struct {
		ClientIP       string   `json:"client_ip"`
		AllowedRegions []string `json:"allowed_regions" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	region := h.svc.RecommendRegion(req.ClientIP, req.AllowedRegions)
	response.OK(c, gin.H{"recommended_region": region})
}

// GetAgentInstallScript generates an install script for a server's Agent.
func (h *Handler) GetAgentInstallScript(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	// Panel host/port from query params or defaults
	panelHost := c.Query("host")
	if panelHost == "" {
		panelHost = c.Request.Host
		// Strip port if present
		if idx := len(panelHost) - 1; idx > 0 {
			for i := idx; i >= 0; i-- {
				if panelHost[i] == ':' {
					panelHost = panelHost[:i]
					break
				}
			}
		}
	}

	panelPort := 8080
	if p := c.Query("port"); p != "" {
		if port, err := strconv.Atoi(p); err == nil {
			panelPort = port
		}
	}

	script, err := h.svc.GenerateAgentInstallScript(c.Request.Context(), id, panelHost, panelPort)
	if err != nil {
		response.InternalError(c, "SCRIPT_GEN_FAILED", err.Error())
		return
	}

	c.Data(http.StatusOK, "text/x-shellscript", []byte(script))
}

// ──────────────────── Phase 6 Endpoints ────────────────────

// GetMetricsHistory returns historical metrics for a server.
func (h *Handler) GetMetricsHistory(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	duration := 1 * time.Hour
	if d := c.Query("duration"); d != "" {
		if parsed, err := time.ParseDuration(d); err == nil {
			duration = parsed
		}
	}
	interval := 5 * time.Minute
	if i := c.Query("interval"); i != "" {
		if parsed, err := time.ParseDuration(i); err == nil {
			interval = parsed
		}
	}

	result, err := h.svc.GetMetricsHistory(id, duration, interval)
	if err != nil {
		response.InternalError(c, "METRICS_HISTORY_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// GetAggregatedMetrics returns aggregated metrics across all servers.
func (h *Handler) GetAggregatedMetrics(c *gin.Context) {
	result, err := h.svc.GetAggregatedMetrics(c.Request.Context())
	if err != nil {
		response.InternalError(c, "AGGREGATED_METRICS_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// TestServerSpeed tests latency to a specific server.
func (h *Handler) TestServerSpeed(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	result, err := h.svc.TestServerSpeed(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "SPEED_TEST_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// TestAllServersSpeed tests latency to all servers.
func (h *Handler) TestAllServersSpeed(c *gin.Context) {
	result, err := h.svc.TestAllServersSpeed(c.Request.Context())
	if err != nil {
		response.InternalError(c, "SPEED_TEST_ALL_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// GetSpeedTestResults returns cached speed test results.
func (h *Handler) GetSpeedTestResults(c *gin.Context) {
	response.OK(c, h.svc.GetSpeedTestResults())
}

// SelectNodesForSubscription selects best nodes for a subscription request.
func (h *Handler) SelectNodesForSubscription(c *gin.Context) {
	var req struct {
		UserRegion string  `json:"user_region"`
		Count      int     `json:"count"`
		ExcludeIDs []int64 `json:"exclude_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}
	if req.Count <= 0 {
		req.Count = 3
	}
	result, err := h.svc.SelectNodesForSubscription(c.Request.Context(), req.UserRegion, req.Count, req.ExcludeIDs)
	if err != nil {
		response.InternalError(c, "NODE_SELECTION_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// UpdateAgent triggers an Agent update on a specific server.
// If source=github and download_url is empty, the panel resolves the release
// asset for the node's os/arch from GitHub automatically.
// If download_url is empty and source is not github, the panel auto-scans its
// local Agent binary.
// If checksum is empty and download_url is a GitHub URL, the checksum is
// auto-fetched from the GitHub Release's .sha256 file.
func (h *Handler) UpdateAgent(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	var req struct {
		Version     string `json:"version"`
		DownloadURL string `json:"download_url"`
		Checksum    string `json:"checksum"`
		Source      string `json:"source"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	// Auto-fetch checksum from GitHub if not provided
	if req.Checksum == "" && netutil.IsGitHubURL(req.DownloadURL) {
		req.Checksum = h.fetchAgentChecksum(req.DownloadURL)
	}

	if err := h.svc.UpdateAgent(c.Request.Context(), id, req.Version, req.DownloadURL, req.Checksum, req.Source); err != nil {
		h.auditLog(c, id, "update_agent", fmt.Sprintf("version: %s", req.Version), false, err.Error())
		response.InternalError(c, "AGENT_UPDATE_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "update_agent", fmt.Sprintf("triggered agent update, version: %s, source: %s", req.Version, req.Source), true, "")
	response.OK(c, gin.H{"updating": true, "server_id": id})
}

// UpdateAllAgents triggers Agent updates on all eligible remote servers.
// body（可选）：{"version": "vX", "source": "github|panel", "download_url": ""}。
// source=github 时按每个节点的 os/arch 从 GitHub Release 选产物；
// 其余情况使用面板本地 data/binaries/active/corefusion-agent 下的二进制。
func (h *Handler) UpdateAllAgents(c *gin.Context) {
	var req struct {
		Version     string `json:"version"`
		DownloadURL string `json:"download_url"`
		Checksum    string `json:"checksum"`
		Source      string `json:"source"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	// 只做参数校验与更新源设置（不触网），真正的推送放后台执行。
	// 以前这里是同步等待：每个节点都要查一次 GitHub API 选产物，网络抖动时
	// 请求要几十秒甚至几分钟，前端一直转圈，最后还回 “N/M updates failed”，
	// 但后台其实仍在重试并最终成功。
	if err := h.svc.PrepareAgentUpdateSource(req.Version, req.DownloadURL, req.Checksum, req.Source); err != nil {
		h.auditLog(c, 0, "update_all_agents", fmt.Sprintf("version: %s, source: %s", req.Version, req.Source), false, err.Error())
		response.InternalError(c, "AGENT_UPDATE_ALL_FAILED", err.Error())
		return
	}

	version, downloadURL, checksum, source := req.Version, req.DownloadURL, req.Checksum, req.Source
	go func() {
		// 必须用 Background：请求返回后 c.Request.Context() 会被取消，
		// 后台推送会立刻失败。
		if err := h.svc.UpdateAllAgents(context.Background(), version, downloadURL, checksum, source); err != nil {
			log.Printf("[AgentUpdater] update-all background run finished with errors: %v", err)
			return
		}
		log.Printf("[AgentUpdater] update-all background run finished: version=%s source=%s", version, source)
	}()

	h.auditLog(c, 0, "update_all_agents", fmt.Sprintf("triggered agent update on all servers (async), version: %s, source: %s", version, source), true, "")
	response.OK(c, gin.H{
		"triggered": true,
		"async":     true,
		"version":   version,
		"source":    source,
	})
}

// GetPendingAgentUpdates returns all pending Agent update tasks.
func (h *Handler) GetPendingAgentUpdates(c *gin.Context) {
	response.OK(c, h.svc.GetPendingAgentUpdates())
}

// fetchAgentChecksum attempts to download a .sha256 checksum file for the
// given GitHub download URL. Returns "" if not available.
func (h *Handler) fetchAgentChecksum(downloadURL string) string {
	checksumURL := downloadURL + ".sha256"
	client := netutil.NewHTTPClient(30 * time.Second)
	resp, err := client.Get(checksumURL)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	// .sha256 只有几十字节 → 加上限；超限按"拿不到校验和"处理（调用方已有兜底）
	data, err := netutil.ReadLimited(resp.Body, netutil.MaxChecksumBytes)
	if err != nil {
		return ""
	}
	parts := strings.Fields(string(data))
	if len(parts) > 0 {
		return parts[0]
	}
	return ""
}

// ──────────────────── Supplementary: Server Management ────────────────────

// GetServerStatus returns real-time status of a server.
func (h *Handler) GetServerStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	result, err := h.svc.GetServerStatus(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "STATUS_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// ControlCore sends a control command to a server's core.
func (h *Handler) ControlCore(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	var req struct {
		CoreType string `json:"core_type" binding:"required"`
		Action   string `json:"action" binding:"required"` // start, stop, restart
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	isRemote := h.svc != nil && !h.svc.IsLocalServer(c.Request.Context(), id)

	// For stop/restart on remote nodes: run async and return immediately.
	// Both stop and restart involve process shutdown which can take 10+ seconds.
	// The Agent's process.Manager.Stop/Restart are now non-blocking (return immediately),
	// but the gRPC round-trip still waits for the RPC to complete. By running
	// the gRPC call in a goroutine, the HTTP handler returns instantly.
	if isRemote && (req.Action == "stop" || req.Action == "restart") {
		h.auditLog(c, id, "control_core", fmt.Sprintf("%s %s (async)", req.Action, req.CoreType), true, "")
		go func(serverID int64, coreType, action string) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			if err := h.svc.ControlCore(ctx, serverID, coreType, action); err != nil {
				log.Printf("[nodeserver] async %s %s on server %d failed: %v", action, coreType, serverID, err)
			} else {
				log.Printf("[nodeserver] async %s %s on server %d completed", action, coreType, serverID)
			}
		}(id, req.CoreType, req.Action)
		response.OK(c, gin.H{"controlled": true, "server_id": id, "action": req.Action, "async": true})
		return
	}

	// For local operations and remote start: synchronous with timeout.
	// Local process.Manager.Stop/Restart are non-blocking (return in ms).
	// Remote start should be fast (< 5s).
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	if err := h.svc.ControlCore(ctx, id, req.CoreType, req.Action); err != nil {
		h.auditLog(c, id, "control_core", fmt.Sprintf("%s %s", req.Action, req.CoreType), false, err.Error())
		response.InternalError(c, "CONTROL_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "control_core", fmt.Sprintf("%s %s", req.Action, req.CoreType), true, "")
	response.OK(c, gin.H{"controlled": true, "server_id": id, "action": req.Action})
}

// SyncServerConfig triggers a manual config sync to a server.
// If config is not provided in the request body, it auto-generates the full config
// from core_configs + inbound_configs + outbound_configs tables using PrepareFullConfig,
// then syncs the generated config to the target node.
func (h *Handler) SyncServerConfig(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	var req struct {
		CoreType string `json:"core_type" binding:"required"`
		Config   string `json:"config"`
		Version  int64  `json:"version"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}

	configData := []byte(req.Config)

	// If no config provided, auto-generate from DB tables (same as syncConfigToServer)
	if len(configData) == 0 && h.coreConfigSvc != nil {
		ctx := c.Request.Context()
		fullConfig, err := h.coreConfigSvc.GetFull(ctx, id, req.CoreType)
		if err != nil {
			response.InternalError(c, "SYNC_FAILED", "failed to generate config: "+err.Error())
			return
		}
		data, err := coreconfigSvc.PrepareFullConfig(coreconfigSvc.PrepareFullConfigOptions{
			Ctx:              ctx,
			ServerID:         id,
			CoreType:         req.CoreType,
			FullConfig:       fullConfig,
			InboundProvider:  h.inboundConfigSvc,
			OutboundProvider: h.outboundConfigSvc,
			EndpointProvider: h.endpointConfigSvc,
			// 链式出站/路由/均衡器必须一并生成，否则"同步"会覆盖掉节点上的链式配置。
			ChainLinkProvider: h.chainLinkProvider,
		})
		if err != nil {
			response.InternalError(c, "SYNC_FAILED", "failed to prepare config: "+err.Error())
			return
		}
		configData = data
	}

	if err := h.svc.SyncServerConfig(c.Request.Context(), id, req.CoreType, configData, req.Version); err != nil {
		h.auditLog(c, id, "sync_config", fmt.Sprintf("%s", req.CoreType), false, err.Error())
		response.InternalError(c, "SYNC_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "sync_config", fmt.Sprintf("synced %s config", req.CoreType), true, "")
	response.OK(c, gin.H{"synced": true, "server_id": id})
}

// GetBootstrapCommand returns the bootstrap installation command.
func (h *Handler) GetBootstrapCommand(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	panelHost := c.Query("host")
	if panelHost == "" {
		panelHost = c.Request.Host
		if idx := len(panelHost) - 1; idx > 0 {
			for i := idx; i >= 0; i-- {
				if panelHost[i] == ':' {
					panelHost = panelHost[:i]
					break
				}
			}
		}
	}
	panelPort := 8080
	if p := c.Query("port"); p != "" {
		if port, err := strconv.Atoi(p); err == nil {
			panelPort = port
		}
	}
	script, err := h.svc.GetBootstrapCommand(c.Request.Context(), id, panelHost, panelPort)
	if err != nil {
		switch {
		case errors.Is(err, nodeserverSvc.ErrAgentCertStillValid):
			response.Conflict(c, "AGENT_CERT_STILL_VALID", err.Error())
		case errors.Is(err, nodeserverSvc.ErrBootstrapLocalNode):
			response.Conflict(c, "LOCAL_NODE_NO_TOKEN", err.Error())
		default:
			response.InternalError(c, "BOOTSTRAP_CMD_FAILED", err.Error())
		}
		return
	}
	// 脚本里含引导令牌，不缓存
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/x-shellscript", []byte(script))
}

// UpdateNodeType changes the node type of a server.
func (h *Handler) UpdateNodeType(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	var req struct {
		NodeType string `json:"node_type" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}
	if err := h.svc.UpdateNodeType(c.Request.Context(), id, req.NodeType); err != nil {
		h.auditLog(c, id, "update_node_type", req.NodeType, false, err.Error())
		response.InternalError(c, "NODE_TYPE_UPDATE_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "update_node_type", fmt.Sprintf("changed to %s", req.NodeType), true, "")
	response.OK(c, gin.H{"updated": true, "server_id": id, "node_type": req.NodeType})
}

// TriggerServerFailover triggers failover for a specific server.
func (h *Handler) TriggerServerFailover(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	if err := h.svc.TriggerServerFailover(c.Request.Context(), id); err != nil {
		h.auditLog(c, id, "trigger_failover", "", false, err.Error())
		response.InternalError(c, "FAILOVER_TRIGGER_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "trigger_failover", "triggered server failover", true, "")
	response.OK(c, gin.H{"triggered": true, "server_id": id})
}

// SyncStandby 立即对齐一次主备配置（把主节点配置同步到备节点）。
func (h *Handler) SyncStandby(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	if err := h.svc.SyncStandbyNow(c.Request.Context(), id); err != nil {
		h.auditLog(c, id, "standby_sync", "", false, err.Error())
		response.InternalError(c, "STANDBY_SYNC_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "standby_sync", "synced primary config to standby", true, "")
	response.OK(c, gin.H{"synced": true, "server_id": id})
}

// ListServerCertificates returns certificates associated with a server.
func (h *Handler) ListServerCertificates(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	result, err := h.svc.ListServerCertificates(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "LIST_CERTS_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"certificates": result})
}

// AssociateCertificate associates a TLS certificate with a server.
func (h *Handler) AssociateCertificate(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	cid, err := strconv.ParseInt(c.Param("cid"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_CERT_ID", "invalid certificate ID")
		return
	}
	if err := h.svc.AssociateCertificate(c.Request.Context(), id, cid); err != nil {
		h.auditLog(c, id, "associate_cert", fmt.Sprintf("cert %d", cid), false, err.Error())
		response.InternalError(c, "ASSOCIATE_FAILED", err.Error())
		return
	}

	// 面板本身也是一个节点 ✓ —— **关联到本机**的证书就把它**落地成文件** ✓（跟 Agent 一样 ✓）；
	// 只被远端节点使用的证书**不落地** ✗（库里那份完整副本就够了 ✓）。
	if h.svc.IsLocalServer(c.Request.Context(), id) && LandLocalCertFilesFn != nil {
		if lerr := LandLocalCertFilesFn(c.Request.Context(), cid); lerr != nil {
			log.Printf("[nodeserver] 证书 %d 落地到面板本机失败：%v", cid, lerr)
		} else {
			log.Printf("[nodeserver] 证书 %d 已落地到面板本机（本机节点 %d ✓）", cid, id)
		}
	}

	h.auditLog(c, id, "associate_cert", fmt.Sprintf("associated certificate %d", cid), true, "")

	// Trigger SyncData to push the certificate to the remote node asynchronously.
	// This ensures the certificate PEM content lands on the Agent's disk.
	go func(serverID int64) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := h.svc.SyncServerData(ctx, serverID, true); err != nil {
			log.Printf("[nodeserver] async SyncData after cert association for server %d: %v", serverID, err)
		} else {
			log.Printf("[nodeserver] async SyncData after cert association for server %d: success", serverID)
		}
	}(id)

	response.OK(c, gin.H{"associated": true, "server_id": id, "certificate_id": cid})
}

// DissociateCertificate removes the TLS certificate association.
func (h *Handler) DissociateCertificate(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	cid, err := strconv.ParseInt(c.Param("cid"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_CERT_ID", "invalid certificate ID")
		return
	}
	// 多对多 ✓：按 URL 里的证书 ID **精确**解除这一张 ✓（不再清空全部 ✗）
	if err := h.svc.DissociateCertificate(c.Request.Context(), id, cid); err != nil {
		h.auditLog(c, id, "dissociate_cert", "", false, err.Error())
		response.InternalError(c, "DISSOCIATE_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "dissociate_cert", "dissociated certificate", true, "")
	response.OK(c, gin.H{"dissociated": true, "server_id": id})
}

// MigrateCertificate migrates all references from an old certificate to a new one.
func (h *Handler) MigrateCertificate(c *gin.Context) {
	var req struct {
		OldCertID int64 `json:"old_cert_id" binding:"required"`
		NewCertID int64 `json:"new_cert_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	if req.OldCertID == req.NewCertID {
		response.BadRequest(c, "SAME_CERT", "old and new certificate IDs are the same")
		return
	}
	detail := fmt.Sprintf("old_cert_id=%d new_cert_id=%d", req.OldCertID, req.NewCertID)
	result, err := h.svc.MigrateCertificate(c.Request.Context(), req.OldCertID, req.NewCertID)
	if err != nil {
		h.auditLog(c, 0, "migrate_certificate", detail, false, err.Error())
		response.InternalError(c, "MIGRATE_FAILED", err.Error())
		return
	}
	h.auditLog(c, 0, "migrate_certificate", detail, true, "")
	response.OK(c, result)
}

// ──────────────────── Supplementary: CA Center ────────────────────

// GetCAStatus returns the CA root certificate status.
func (h *Handler) GetCAStatus(c *gin.Context) {
	response.OK(c, h.svc.GetCAStatus())
}

// ListAgentCerts returns all Agent mTLS certificates.
func (h *Handler) ListAgentCerts(c *gin.Context) {
	result, err := h.svc.ListAgentCerts(c.Request.Context())
	if err != nil {
		response.InternalError(c, "LIST_AGENT_CERTS_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"certs": result})
}

// RenewAgentCertificate renews an Agent's mTLS certificate.
func (h *Handler) RenewAgentCertificate(c *gin.Context) {
	serverID, err := strconv.ParseInt(c.Param("server_id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	if err := h.svc.RenewAgentCertificate(c.Request.Context(), serverID); err != nil {
		h.auditLog(c, serverID, "renew_cert", "", false, err.Error())
		response.InternalError(c, "RENEW_FAILED", err.Error())
		return
	}
	h.auditLog(c, serverID, "renew_cert", "renewed agent certificate", true, "")
	response.OK(c, gin.H{"renewed": true, "server_id": serverID})
}

// ListRevocations returns all certificate revocations.
func (h *Handler) ListRevocations(c *gin.Context) {
	result, err := h.svc.ListRevocations(c.Request.Context())
	if err != nil {
		response.InternalError(c, "LIST_REVOCATIONS_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"revocations": result})
}

// ExportCRL exports the CRL.
func (h *Handler) ExportCRL(c *gin.Context) {
	data, err := h.svc.ExportCRL(c.Request.Context())
	if err != nil {
		response.InternalError(c, "EXPORT_CRL_FAILED", err.Error())
		return
	}
	c.Data(http.StatusOK, "application/x-pem-file", data)
}

// GetDistributionQueue returns the cert distribution queue.
func (h *Handler) GetDistributionQueue(c *gin.Context) {
	status := c.Query("status")
	limit := 50
	offset := 0
	if l := c.Query("limit"); l != "" {
		if v, err := strconv.Atoi(l); err == nil {
			limit = v
		}
	}
	if o := c.Query("offset"); o != "" {
		if v, err := strconv.Atoi(o); err == nil {
			offset = v
		}
	}
	items, total, err := h.svc.GetDistributionQueue(c.Request.Context(), status, limit, offset)
	if err != nil {
		response.InternalError(c, "QUEUE_LIST_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"items": items, "total": total})
}

// RetryDistribution retries a failed distribution item.
func (h *Handler) RetryDistribution(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid queue item ID")
		return
	}
	if err := h.svc.RetryDistribution(c.Request.Context(), id); err != nil {
		h.auditLog(c, 0, "retry_distribution", fmt.Sprintf("queue_id=%d", id), false, err.Error())
		response.InternalError(c, "RETRY_FAILED", err.Error())
		return
	}
	h.auditLog(c, 0, "retry_distribution", fmt.Sprintf("queue_id=%d", id), true, "")
	response.OK(c, gin.H{"retried": true, "id": id})
}

// DeleteDistributionQueueItem deletes a distribution queue item.
func (h *Handler) DeleteDistributionQueueItem(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid queue item ID")
		return
	}
	if err := h.svc.DeleteDistributionQueueItem(c.Request.Context(), id); err != nil {
		response.InternalError(c, "DELETE_QUEUE_ITEM_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"deleted": true, "id": id})
}

// ──────────────────── Supplementary: Region Overview ────────────────────

// GetRegionsOverview returns aggregated stats per region.
func (h *Handler) GetRegionsOverview(c *gin.Context) {
	result, err := h.svc.GetRegionsOverview(c.Request.Context())
	if err != nil {
		response.InternalError(c, "REGIONS_OVERVIEW_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// ListServersByRegion returns all servers in a specific region.
func (h *Handler) ListServersByRegion(c *gin.Context) {
	region := c.Param("region")
	servers, err := h.svc.ListServersByRegion(c.Request.Context(), region)
	if err != nil {
		response.InternalError(c, "LIST_BY_REGION_FAILED", err.Error())
		return
	}
	items := make([]interface{}, len(servers))
	for i, s := range servers {
		items[i] = h.svc.ToResponse(&s)
	}
	response.OK(c, gin.H{"items": items, "total": len(items)})
}

// ──────────────────── Supplementary: Node Audit Logs ────────────────────

// ListNodeAuditLogs returns audit logs with optional filtering.
func (h *Handler) ListNodeAuditLogs(c *gin.Context) {
	var q struct {
		ServerID int64  `form:"server_id"`
		Action   string `form:"action"`
		Limit    int    `form:"limit"`
		Offset   int    `form:"offset"`
	}
	if err := c.ShouldBindQuery(&q); err != nil {
		response.BadRequest(c, "INVALID_QUERY", err.Error())
		return
	}
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	logs, total, err := h.svc.ListAuditLogs(c.Request.Context(), q.ServerID, q.Action, q.Limit, q.Offset)
	if err != nil {
		response.InternalError(c, "AUDIT_LOGS_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"items": logs, "total": total, "limit": q.Limit, "offset": q.Offset})
}

// ExportNodeAuditLogs exports audit logs as CSV.
func (h *Handler) ExportNodeAuditLogs(c *gin.Context) {
	from := time.Now().Add(-24 * time.Hour)
	to := time.Now()
	if f := c.Query("from"); f != "" {
		if parsed, err := time.Parse(time.RFC3339, f); err == nil {
			from = parsed
		}
	}
	if t := c.Query("to"); t != "" {
		if parsed, err := time.Parse(time.RFC3339, t); err == nil {
			to = parsed
		}
	}
	logs, err := h.svc.ListAuditLogsByTimeRange(c.Request.Context(), from, to)
	if err != nil {
		response.InternalError(c, "EXPORT_AUDIT_FAILED", err.Error())
		return
	}
	c.Header("Content-Disposition", "attachment; filename=node-audit-logs.csv")
	c.Header("Content-Type", "text/csv")
	c.String(http.StatusOK, "id,server_id,admin_id,action,detail,source_ip,success,error_message,created_at\n")
	for _, l := range logs {
		c.String(http.StatusOK, "%d,%d,%d,%s,%s,%s,%t,%s,%s\n",
			l.ID, l.ServerID, l.AdminID, l.Action, l.Detail, l.SourceIP, l.Success, l.ErrorMessage, l.CreatedAt.Format(time.RFC3339))
	}
}

// ──────────────────── Supplementary: Node Tags ────────────────────

// ListServerTags returns all tags for a server.
func (h *Handler) ListServerTags(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	result, err := h.svc.ListServerTags(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "LIST_TAGS_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"tags": result})
}

// AddServerTag adds or updates a tag on a server.
func (h *Handler) AddServerTag(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	var req struct {
		TagKey   string `json:"tag_key" binding:"required"`
		TagValue string `json:"tag_value"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}
	if err := h.svc.AddServerTag(c.Request.Context(), id, req.TagKey, req.TagValue); err != nil {
		h.auditLog(c, id, "add_server_tag", req.TagKey+"="+req.TagValue, false, err.Error())
		response.InternalError(c, "ADD_TAG_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "add_server_tag", req.TagKey+"="+req.TagValue, true, "")
	response.OK(c, gin.H{"added": true, "server_id": id, "tag_key": req.TagKey})
}

// RemoveServerTag removes a tag from a server.
func (h *Handler) RemoveServerTag(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	tagKey := c.Param("tagKey")
	if tagKey == "" {
		response.BadRequest(c, "INVALID_TAG_KEY", "tag key is required")
		return
	}
	if err := h.svc.RemoveServerTag(c.Request.Context(), id, tagKey); err != nil {
		h.auditLog(c, id, "remove_server_tag", tagKey, false, err.Error())
		response.InternalError(c, "REMOVE_TAG_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "remove_server_tag", tagKey, true, "")
	response.OK(c, gin.H{"removed": true, "server_id": id, "tag_key": tagKey})
}

// ──────────────────── Supplementary: Agent Degradation & Reconnect ────────────────────

// GetDegradationStatus returns the Agent degradation status.
func (h *Handler) GetDegradationStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	result, err := h.svc.GetDegradationStatus(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "DEGRADATION_STATUS_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// ForceReconnect forces an Agent to reconnect.
func (h *Handler) ForceReconnect(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	if err := h.svc.ForceReconnect(c.Request.Context(), id); err != nil {
		h.auditLog(c, id, "force_reconnect", "", false, err.Error())
		response.InternalError(c, "FORCE_RECONNECT_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "force_reconnect", "", true, "")
	response.OK(c, gin.H{"disconnected": true, "server_id": id})
}

// ──────────────────── Binary & Proxy Installation ────────────────────

// InstallBinary installs a core binary (xray/singbox) on a server.
// For local servers, delegates to binaries.Installer directly.
// For remote servers, sends install command via gRPC to the Agent.
func (h *Handler) InstallBinary(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	var req struct {
		CoreType    string `json:"core_type" binding:"required"`
		Version     string `json:"version"`
		DownloadURL string `json:"download_url"`
		AssetName   string `json:"asset_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}
	result, err := h.svc.InstallBinary(c.Request.Context(), id, req.CoreType, req.Version, req.DownloadURL, req.AssetName)
	if err != nil {
		h.auditLog(c, id, "install_binary", req.CoreType+" "+req.Version, false, err.Error())
		response.InternalError(c, "INSTALL_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "install_binary", req.CoreType+" "+req.Version, true, "")

	// After a core binary is installed, ensure default geo rule files
	// (geoip.dat, geosite.dat) are seeded and trigger an async sync to
	// download them. Without these files the core will error on startup
	// when it tries to load geodata for routing.
	if h.geoRuleSvc != nil {
		go h.geoRuleSvc.EnsureDefaultsAndSync(id)
	}

	response.OK(c, result)
}

// InstallProxy installs a proxy binary (caddy/nginx) on a server.
// For local servers, delegates to proxy.Manager.InstallProxy.
// For remote servers, sends install command via gRPC to the Agent.
func (h *Handler) InstallProxy(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	var req struct {
		Type string `json:"type" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", err.Error())
		return
	}
	result, err := h.svc.InstallProxy(c.Request.Context(), id, req.Type, "", "")
	if err != nil {
		h.auditLog(c, id, "install_proxy", req.Type, false, err.Error())
		response.InternalError(c, "INSTALL_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "install_proxy", req.Type, true, "")
	response.OK(c, result)
}

// ListBinaries lists installed core binaries on a server.
func (h *Handler) ListBinaries(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	result, err := h.svc.ListBinaries(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "LIST_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// GetRemoteProxyStatus queries proxy installation and running status on a server.
func (h *Handler) GetRemoteProxyStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	result, err := h.svc.GetProxyStatusRemote(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "PROXY_STATUS_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// ListReleases handles GET /api/v1/node-servers/:id/binaries/releases.
// Lists available binary releases from GitHub for a core type.
func (h *Handler) ListReleases(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	coreType := c.Query("core_type")
	if coreType == "" {
		response.BadRequest(c, "INVALID_REQUEST", "core_type is required")
		return
	}

	result, err := h.svc.ListReleasesForServer(c.Request.Context(), id, coreType)
	if err != nil {
		response.InternalError(c, "FETCH_FAILED", err.Error())
		return
	}
	// Ensure we return an empty array instead of null
	if result == nil {
		result = []interface{}{}
	}
	response.OK(c, result)
}

// GenerateX25519Key handles POST /api/v1/node-servers/:id/binaries/x25519-key.
// Generates an X25519 key pair using the xray binary on the target node.
func (h *Handler) GenerateX25519Key(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	raw, err := h.svc.ExecuteBinaryCommand(c.Request.Context(), id, "xray", "x25519")
	if err != nil {
		response.InternalError(c, "EXEC_FAILED", err.Error())
		return
	}
	// Map xray x25519 output fields to frontend-expected names
	result := map[string]string{
		"privateKey": raw["PrivateKey"],
		"password":   raw["Password (PublicKey)"],
	}
	response.OK(c, result)
}

// DeriveRealityPublicKey handles POST /api/v1/node-servers/:id/binaries/reality-public-key.
// 由已有私钥推导公钥（x25519 私钥可推导公钥，无需重新生成密钥对）。
// 用途：sing-box 入站只存 private_key，编辑器重新打开时无法显示「公钥（客户端）」。
func (h *Handler) DeriveRealityPublicKey(c *gin.Context) {
	var req struct {
		PrivateKey string `json:"private_key"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	pub := realityutil.PublicKeyFromPrivate(req.PrivateKey)
	if pub == "" {
		response.BadRequest(c, "INVALID_PRIVATE_KEY", "not a valid x25519 private key")
		return
	}
	response.OK(c, gin.H{"publicKey": pub, "password": pub})
}

// GenerateRealityKey handles POST /api/v1/node-servers/:id/binaries/reality-key.
// Generates a Reality (X25519) key pair. Prefers the sing-box binary
// (`sing-box generate reality-keypair`) so nodes that do not have xray
// installed still work; falls back to `xray x25519` when sing-box is absent.
func (h *Handler) GenerateRealityKey(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	// Prefer sing-box's native generate command.
	raw, err := h.svc.ExecuteBinaryCommand(c.Request.Context(), id, "singbox", "generate", "reality-keypair")
	if err != nil {
		// Fall back to xray x25519 for nodes that only have xray installed.
		raw, err = h.svc.ExecuteBinaryCommand(c.Request.Context(), id, "xray", "x25519")
		if err != nil {
			response.InternalError(c, "EXEC_FAILED", "neither singbox nor xray could generate a Reality key: "+err.Error())
			return
		}
		// xray x25519 exposes the public key as "Password (PublicKey)".
		response.OK(c, map[string]string{
			"privateKey": raw["PrivateKey"],
			"publicKey":  raw["Password (PublicKey)"],
			"engine":     "xray",
		})
		return
	}
	// sing-box reality-keypair prints "PrivateKey:" and "PublicKey:".
	response.OK(c, map[string]string{
		"privateKey": raw["PrivateKey"],
		"publicKey":  raw["PublicKey"],
		"engine":     "singbox",
	})
}

// GenerateMldsa65Key handles POST /api/v1/node-servers/:id/binaries/mldsa65-key.
// Generates an ML-DSA-65 key pair using the xray binary on the target node.
func (h *Handler) GenerateMldsa65Key(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	raw, err := h.svc.ExecuteBinaryCommand(c.Request.Context(), id, "xray", "mldsa65")
	if err != nil {
		response.InternalError(c, "EXEC_FAILED", err.Error())
		return
	}
	// Map xray mldsa65 output fields to frontend-expected names
	result := map[string]string{
		"seed":   raw["Seed"],
		"verify": raw["Verify"],
	}
	response.OK(c, result)
}

// GenerateWgKey handles POST /api/v1/node-servers/:id/binaries/wg-key.
// Generates a WireGuard key pair. For sing-box, generates locally; for xray, uses xray binary.
// If body contains "private_key", derives the public key locally instead of generating new pair.
func (h *Handler) GenerateWgKey(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	coreType := c.DefaultQuery("core_type", "xray")

	// Check if caller wants to derive public key from existing private key
	var req struct {
		PrivateKey string `json:"private_key"`
	}
	if c.Request.ContentLength > 0 {
		_ = c.ShouldBindJSON(&req)
	}

	// If a private key is provided, derive the public key locally (no need to call any binary)
	if req.PrivateKey != "" {
		pubKey, err := deriveWgPublicKey(req.PrivateKey)
		if err != nil {
			response.BadRequest(c, "DERIVE_FAILED", "invalid private key: "+err.Error())
			return
		}
		response.OK(c, map[string]string{
			"privateKey": req.PrivateKey,
			"publicKey":  pubKey,
		})
		return
	}

	// For sing-box, generate key pair locally using curve25519
	if coreType == "singbox" {
		privKey, pubKey, err := generateWgKeyPairLocal()
		if err != nil {
			response.InternalError(c, "GENERATE_FAILED", err.Error())
			return
		}
		response.OK(c, map[string]string{
			"privateKey": privKey,
			"publicKey":  pubKey,
		})
		return
	}

	// For xray, generate a new key pair via xray binary
	raw, err := h.svc.ExecuteBinaryCommand(c.Request.Context(), id, coreType, "wg")
	if err != nil {
		response.InternalError(c, "EXEC_FAILED", err.Error())
		return
	}
	// Map xray wg output fields to frontend-expected names
	result := map[string]string{
		"privateKey": raw["PrivateKey"],
		"publicKey":  raw["Password (PublicKey)"],
	}
	if v, ok := raw["Hash32"]; ok {
		result["hash32"] = v
	}
	response.OK(c, result)
}

// generateWgKeyPairLocal generates a WireGuard key pair locally using curve25519.
// Returns base64-encoded private and public keys.
func generateWgKeyPairLocal() (string, string, error) {
	// Generate 32 random bytes for private key
	privKeyBytes := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, privKeyBytes); err != nil {
		return "", "", fmt.Errorf("generate random key: %w", err)
	}
	// Clamp the private key per WireGuard spec
	privKeyBytes[0] &= 248
	privKeyBytes[31] &= 127
	privKeyBytes[31] |= 64

	// Derive public key from private key
	pubKeyBytes, err := curve25519.X25519(privKeyBytes, curve25519.Basepoint)
	if err != nil {
		return "", "", fmt.Errorf("derive public key: %w", err)
	}

	return base64.StdEncoding.EncodeToString(privKeyBytes),
		base64.StdEncoding.EncodeToString(pubKeyBytes), nil
}

// deriveWgPublicKey derives a WireGuard public key from a base64-encoded private key.
// Uses curve25519 scalar base-point multiplication.
func deriveWgPublicKey(privateKeyBase64 string) (string, error) {
	privateKey, err := base64.StdEncoding.DecodeString(privateKeyBase64)
	if err != nil {
		return "", fmt.Errorf("decode private key: %w", err)
	}
	if len(privateKey) != 32 {
		return "", fmt.Errorf("invalid private key length: %d (expected 32)", len(privateKey))
	}
	publicKey, err := curve25519.X25519(privateKey, curve25519.Basepoint)
	if err != nil {
		return "", fmt.Errorf("curve25519 derive: %w", err)
	}
	return base64.StdEncoding.EncodeToString(publicKey), nil
}

// GenerateEchKeys handles POST /api/v1/node-servers/:id/binaries/ech-generate.
// Generates ECH server keys using the xray binary on the target node.
func (h *Handler) GenerateEchKeys(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	var req struct {
		ServerName string `json:"server_name" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", "server_name is required")
		return
	}
	// ECH output has multi-line base64 that ExecuteBinaryCommand can't parse,
	// so we use a raw output method instead.
	output, err := h.svc.ExecuteBinaryRawOutput(c.Request.Context(), id, "xray", "tls", "ech", "--serverName", req.ServerName)
	if err != nil {
		response.InternalError(c, "EXEC_FAILED", err.Error())
		return
	}
	// Parse ECH output: lines[1]=echConfigList, lines[3]=echServerKeys
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) < 4 {
		response.InternalError(c, "ECH_GENERATE_FAILED", "invalid ech output")
		return
	}
	result := map[string]string{
		"echConfigList": strings.TrimSpace(lines[1]),
		"echServerKeys": strings.TrimSpace(lines[3]),
	}
	response.OK(c, result)
}

// GenerateEchKeypair handles POST /api/v1/node-servers/:id/binaries/ech-keypair.
// 用 sing-box generate ech-keypair <plain_server_name> 生成服务端 ECH 密钥对：
// 返回 ECH CONFIGS（公开配置，发布 DNS HTTPS 记录 / 随订阅下发）与
// ECH KEYS（入站 tls.ech.key 用，sing-box 要求 PEM 块格式）。
func (h *Handler) GenerateEchKeypair(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	var req struct {
		ServerName string `json:"server_name" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_BODY", "server_name is required")
		return
	}
	output, err := h.svc.ExecuteBinaryRawOutput(c.Request.Context(), id, "singbox", "generate", "ech-keypair", req.ServerName)
	if err != nil {
		response.InternalError(c, "EXEC_FAILED", err.Error())
		return
	}
	var configPEM, keysPEM []byte
	rest := []byte(output)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		normalized := pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: block.Bytes})
		switch block.Type {
		case "ECH CONFIGS":
			configPEM = normalized
		case "ECH KEYS":
			keysPEM = normalized
		}
	}
	if len(configPEM) == 0 || len(keysPEM) == 0 {
		response.InternalError(c, "ECH_GENERATE_FAILED", "invalid ech-keypair output")
		return
	}
	response.OK(c, gin.H{
		"echConfig": string(configPEM),
		"echKeys":   string(keysPEM),
	})
}

// GenerateVlessEnc handles POST /api/v1/node-servers/:id/binaries/vlessenc.
// Generates VLESS encryption keys using the xray binary on the target node.
func (h *Handler) GenerateVlessEnc(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	// VlessEnc output has structured blocks that ExecuteBinaryCommand can't parse,
	// so we use a raw output method instead.
	output, err := h.svc.ExecuteBinaryRawOutput(c.Request.Context(), id, "xray", "vlessenc")
	if err != nil {
		response.InternalError(c, "EXEC_FAILED", err.Error())
		return
	}
	auths := parseVlessEncAuths(output)
	response.OK(c, gin.H{"auths": auths})
}

// ListInterfaces handles GET /api/v1/node-servers/:id/binaries/interfaces.
// Returns a list of network interface names on the target node.
func (h *Handler) ListInterfaces(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}
	result, err := h.svc.ListInterfaces(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "LIST_FAILED", err.Error())
		return
	}
	response.OK(c, result)
}

// ──────────────────── 节点流量配额 API ────────────────────

// GetTrafficUsage handles GET /api/v1/node-servers/:id/traffic-usage.
// Returns the current billing period's traffic usage for a server.
func (h *Handler) GetTrafficUsage(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	quotaSvc := h.svc.GetTrafficQuotaService()
	if quotaSvc == nil {
		response.InternalError(c, "NOT_CONFIGURED", "traffic quota service not configured")
		return
	}

	usage, err := quotaSvc.GetTrafficUsage(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "QUERY_FAILED", err.Error())
		return
	}
	response.OK(c, usage)
}

// GetTrafficHistory handles GET /api/v1/node-servers/:id/traffic-history.
// Returns historical traffic usage for a server (last N months).
func (h *Handler) GetTrafficHistory(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	months := 6
	if m, err := strconv.Atoi(c.Query("months")); err == nil && m > 0 {
		months = m
	}

	quotaSvc := h.svc.GetTrafficQuotaService()
	if quotaSvc == nil {
		response.InternalError(c, "NOT_CONFIGURED", "traffic quota service not configured")
		return
	}

	history, err := quotaSvc.GetTrafficHistory(c.Request.Context(), id, months)
	if err != nil {
		response.InternalError(c, "QUERY_FAILED", err.Error())
		return
	}
	response.OK(c, history)
}

// ResumeTrafficSuspended handles POST /api/v1/node-servers/:id/traffic-resume.
// Manually resumes a traffic-suspended server.
func (h *Handler) ResumeTrafficSuspended(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "INVALID_ID", "invalid server ID")
		return
	}

	quotaSvc := h.svc.GetTrafficQuotaService()
	if quotaSvc == nil {
		response.InternalError(c, "NOT_CONFIGURED", "traffic quota service not configured")
		return
	}

	if err := quotaSvc.ResumeServer(c.Request.Context(), id); err != nil {
		h.auditLog(c, id, "resume_traffic", "", false, err.Error())
		response.InternalError(c, "RESUME_FAILED", err.Error())
		return
	}
	h.auditLog(c, id, "resume_traffic", "", true, "")
	response.OK(c, gin.H{"message": "server resumed successfully"})
}

// ──────────────────── 节点流量配额 API ────────────────────

// parseVlessEncAuths parses the output of `xray vlessenc` command.
func parseVlessEncAuths(output string) []map[string]string {
	lines := strings.Split(output, "\n")
	var auths []map[string]string
	var current map[string]string

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Authentication:") {
			if current != nil {
				auths = append(auths, current)
			}
			label := strings.TrimSpace(strings.TrimPrefix(line, "Authentication:"))
			current = map[string]string{
				"id":    vlessEncAuthID(label),
				"label": label,
			}
		} else if strings.HasPrefix(line, `"decryption"`) || strings.HasPrefix(line, `"encryption"`) {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 && current != nil {
				key := strings.Trim(parts[0], `" `)
				val := strings.TrimSpace(parts[1])
				val = strings.TrimSuffix(val, ",")
				val = strings.Trim(val, `" `)
				current[key] = val
			}
		}
	}

	if current != nil {
		auths = append(auths, current)
	}

	return auths
}

// vlessEncAuthID extracts a short ID from the auth label.
func vlessEncAuthID(label string) string {
	normalized := strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(label))
	switch {
	case strings.Contains(normalized, "mlkem768"):
		return "mlkem768"
	case strings.Contains(normalized, "x25519"):
		return "x25519"
	default:
		return normalized
	}
}
