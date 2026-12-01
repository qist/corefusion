package routingpreset

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"corefusion/internal/api/response"
	"corefusion/internal/model/entity"
	"corefusion/internal/service/warp"
)

// CoreConfigService 负责把地区规则写入核心路由段，并提供 sing-box 的段落出站。
type CoreConfigService interface {
	ImportRegionRoute(ctx context.Context, serverID int64, coreType, region, outboundTag string) (int, error)
	GetFull(ctx context.Context, serverID int64, coreType string) (map[string]interface{}, error)
}

// OutboundConfigService 提供节点上出站配置的 tag 列表。
type OutboundConfigService interface {
	List(ctx context.Context, serverID int64, coreType string) ([]entity.OutboundConfig, error)
}

// EndpointConfigService 提供 sing-box 端点配置的 tag 列表。
type EndpointConfigService interface {
	List(ctx context.Context, serverID int64, coreType string) ([]entity.EndpointConfig, error)
}

// GeoRuleService 负责确保地区规则文件已下载并推送到节点。
type GeoRuleService interface {
	EnsureRegionFiles(ctx context.Context, serverID int64, coreType, region string) error
}

// WarpService 负责按需创建 WARP/MASQUE 出站。
type WarpService interface {
	EnsureOutbound(ctx context.Context, serverID int64, coreType, mode string) (*warp.EnsureResult, error)
}

// ConfigSyncHook triggers config sync to a specific server after data changes.
type ConfigSyncHook interface {
	SyncServerConfig(ctx context.Context, serverID int64, coreType string)
}

// Handler 处理「路由地区预设导入」请求。
type Handler struct {
	coreCfg   CoreConfigService
	geoRule   GeoRuleService
	warp      WarpService
	outbounds OutboundConfigService
	endpoints EndpointConfigService
	sync      ConfigSyncHook
}

// NewHandler creates a new routing preset handler.
func NewHandler(coreCfg CoreConfigService, geoRule GeoRuleService, warpSvc WarpService, outbounds OutboundConfigService, endpoints EndpointConfigService) *Handler {
	return &Handler{coreCfg: coreCfg, geoRule: geoRule, warp: warpSvc, outbounds: outbounds, endpoints: endpoints}
}

// SetSyncHook 注入配置同步钩子：导入规则后让节点立即生成并下发新配置。
func (h *Handler) SetSyncHook(hook ConfigSyncHook) {
	h.sync = hook
}

// OutboundTags handles GET /api/v1/node-servers/:id/routing-presets/outbound-tags.
// 返回该节点/核心上可供路由引用的出站 tag（前端地区导入下拉与后端导入校验共用）。
func (h *Handler) OutboundTags(c *gin.Context) {
	serverID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || serverID <= 0 {
		response.BadRequest(c, "INVALID_ID", "invalid server id")
		return
	}
	coreType := strings.ToLower(strings.TrimSpace(c.Query("core_type")))
	if coreType != "xray" && coreType != "singbox" {
		response.BadRequest(c, "INVALID_CORE", "unsupported core type")
		return
	}
	tags, err := h.listOutboundTags(c.Request.Context(), serverID, coreType)
	if err != nil {
		response.InternalError(c, "OUTBOUND_LIST_FAILED", err.Error())
		return
	}
	response.OK(c, gin.H{"core_type": coreType, "tags": tags})
}

func (h *Handler) listOutboundTags(ctx context.Context, serverID int64, coreType string) ([]string, error) {
	tags := map[string]bool{}
	if coreType == "xray" {
		tags["direct"] = true
		tags["blocked"] = true
	} else {
		tags["direct"] = true
		tags["block"] = true
	}

	if h.outbounds != nil {
		rows, err := h.outbounds.List(ctx, serverID, coreType)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.Enabled && row.Tag != "" {
				tags[row.Tag] = true
			}
		}
	}

	if coreType == "singbox" {
		// sing-box 除了出站表，还允许引用协议中心 outbounds/endpoints 段和端点表里的 tag。
		if h.coreCfg != nil {
			full, err := h.coreCfg.GetFull(ctx, serverID, coreType)
			if err != nil {
				return nil, err
			}
			collectSectionTags(tags, full["outbounds"])
			collectSectionTags(tags, full["endpoints"])
		}
		if h.endpoints != nil {
			rows, err := h.endpoints.List(ctx, serverID, coreType)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				if row.Enabled && row.Tag != "" {
					tags[row.Tag] = true
				}
			}
		}
	}

	out := make([]string, 0, len(tags))
	for tag := range tags {
		out = append(out, tag)
	}
	sort.Strings(out)
	return out, nil
}

func collectSectionTags(tags map[string]bool, raw interface{}) {
	items, ok := raw.([]interface{})
	if !ok {
		return
	}
	for _, item := range items {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if disabled, _ := m["_disabled"].(bool); disabled {
			continue
		}
		if tag, _ := m["tag"].(string); tag != "" {
			tags[tag] = true
		}
	}
}

// Import handles POST /api/v1/node-servers/:id/routing-presets/import
// body: {"core_type":"xray|singbox","region":"cn|ru|ir","outbound":"<existing tag>|warp|masque"}
func (h *Handler) Import(c *gin.Context) {
	serverID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || serverID <= 0 {
		response.BadRequest(c, "INVALID_ID", "invalid server id")
		return
	}
	var req struct {
		CoreType string `json:"core_type"`
		Region   string `json:"region"`
		Outbound string `json:"outbound"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "INVALID_REQUEST", err.Error())
		return
	}
	coreType := strings.ToLower(strings.TrimSpace(req.CoreType))
	if coreType != "xray" && coreType != "singbox" {
		response.BadRequest(c, "INVALID_CORE", "unsupported core type")
		return
	}
	region := strings.ToLower(strings.TrimSpace(req.Region))
	if region != "cn" && region != "ru" && region != "ir" {
		response.BadRequest(c, "INVALID_REGION", "unsupported region")
		return
	}
	// 普通字符串视为节点上已存在的出站 tag（大小写敏感）；warp/masque 是显式创建模式。
	outbound := strings.TrimSpace(req.Outbound)
	if outbound == "" {
		outbound = "direct"
	}
	mode := strings.ToLower(outbound)
	createOutbound := mode == "warp" || mode == "masque"
	if createOutbound && mode == "masque" && coreType != "xray" {
		response.BadRequest(c, "INVALID_OUTBOUND", "sing-box only supports WARP")
		return
	}

	// 1. 规则文件必须真实可用，否则写入 ext:/local rule_set 后核心会起不来。
	if h.geoRule != nil {
		if err := h.geoRule.EnsureRegionFiles(c.Request.Context(), serverID, coreType, region); err != nil {
			response.InternalError(c, "RULE_FILE_UNAVAILABLE", err.Error())
			return
		}
	}

	// 2. 解析路由引用的出站 tag：只有显式选择 WARP/MASQUE 才创建；
	// 其它 tag 必须已存在于该节点/核心，避免把拼错的名字写进路由段。
	tag := outbound
	if createOutbound {
		if h.warp == nil {
			response.InternalError(c, "NOT_CONFIGURED", "warp service not configured")
			return
		}
		res, err := h.warp.EnsureOutbound(c.Request.Context(), serverID, coreType, mode)
		if err != nil {
			response.InternalError(c, "OUTBOUND_CREATE_FAILED", err.Error())
			return
		}
		tag = res.Tag
	} else {
		tags, err := h.listOutboundTags(c.Request.Context(), serverID, coreType)
		if err != nil {
			response.InternalError(c, "OUTBOUND_LIST_FAILED", err.Error())
			return
		}
		found := false
		for _, existing := range tags {
			if existing == tag {
				found = true
				break
			}
		}
		if !found {
			response.BadRequest(c, "INVALID_OUTBOUND", "outbound tag not found on this node/core")
			return
		}
	}

	// 3. 写入路由段（幂等）。
	added, err := h.coreCfg.ImportRegionRoute(c.Request.Context(), serverID, coreType, region, tag)
	if err != nil {
		response.InternalError(c, "IMPORT_FAILED", err.Error())
		return
	}

	// 4. 让节点生成并应用新配置。
	if h.sync != nil {
		go h.sync.SyncServerConfig(context.Background(), serverID, coreType)
	}

	response.OK(c, gin.H{
		"region":       region,
		"core_type":    coreType,
		"outbound_tag": tag,
		"rules_added":  added,
	})
}
