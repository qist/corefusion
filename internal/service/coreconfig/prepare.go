package coreconfig

import (
	"context"
	"encoding/json"
	"log"
	"strconv"
	"strings"

	"corefusion/internal/domain"
)

// InboundConfigProvider loads enabled inbound configs for a server.
// Implemented by inboundconfig.Service.
type InboundConfigProvider interface {
	GetEnabledInbounds(ctx context.Context, serverID int64, coreType string) ([]json.RawMessage, error)
}

// OutboundConfigProvider loads enabled outbound configs for a server.
// Implemented by outboundconfig.Service.
type OutboundConfigProvider interface {
	GetEnabledOutbounds(ctx context.Context, serverID int64, coreType string) ([]map[string]interface{}, error)
}

// EndpointConfigProvider loads enabled endpoint configs for a server.
// Implemented by endpointconfig.Service.
//
// sing-box 的 endpoints 是与 inbounds/outbounds 并列的顶层段
// （WireGuard / Tailscale / OpenConnect / OpenVPN），xray 没有对应概念，
// 因此只在 CoreType == "singbox" 时合并。
type EndpointConfigProvider interface {
	GetEnabledEndpoints(ctx context.Context, serverID int64, coreType string) ([]json.RawMessage, error)
}

// ChainLinkProvider provides chain proxy outbounds, routing rules, and relay
// inbound for a server. Implemented by the ChainLinkGenerator in the agent
// package. When set, PrepareFullConfig merges chain link outbounds and
// routing rules into the config, and adds a relay-in inbound if the server
// is configured as a chain exit.
type ChainLinkProvider interface {
	// GenerateEntryOutbounds returns chain proxy outbounds and routing rules
	// for the entry side of this server.
	// coreType 用于过滤：只输出"入口入站属于该核心"的链（一台机器可同时跑 xray 与 sing-box，
	// 而 hysteria2 之类只有 sing-box 有出站 —— 混在一起会让 xray 拒绝启动）。
	GenerateEntryOutbounds(ctx context.Context, serverID int64, coreType string) (outbounds []interface{}, routingRules []interface{}, err error)
	// GenerateEntryBalancers returns routing.balancers[] entries and the root
	// observatory config for load-balanced (multi-exit) entries. Returns nil
	// slices when no entry uses load balancing. See design doc §6.5 / §6.6.
	GenerateEntryBalancers(ctx context.Context, serverID int64, coreType string) (balancers []interface{}, observatory map[string]interface{})
}

// PrepareFullConfigOptions holds the parameters for PrepareFullConfig.
type PrepareFullConfigOptions struct {
	// Ctx is the context for database queries.
	Ctx context.Context
	// ServerID is the target server ID for loading inbounds/outbounds.
	// For mirror nodes, this should be the primary (partner) server ID
	// so that inbounds and core_configs (routing, dns, etc.) come from
	// the primary's data.
	ServerID int64
	// OutboundServerID overrides the server ID used for loading outbounds.
	// For mirror nodes, this should be the mirror's own server ID so that
	// outbounds (e.g. chain relay, custom routing) come from the mirror's
	// own outbound_configs table, not the primary's.
	// If 0, defaults to ServerID.
	OutboundServerID int64
	// CoreType is the proxy core type (xray, singbox, etc.).
	CoreType string
	// FullConfig is the raw merged config from core_configs table.
	// This map is modified in place.
	FullConfig map[string]interface{}
	// InboundProvider optionally provides enabled inbound configs.
	InboundProvider InboundConfigProvider
	// OutboundProvider optionally provides enabled outbound configs.
	OutboundProvider OutboundConfigProvider
	// EndpointProvider optionally provides enabled endpoint configs.
	// Only used when CoreType == "singbox" (top-level endpoints[]).
	EndpointProvider EndpointConfigProvider
	// LogMode controls the log section in the generated config.
	// Values: "file" (default), "off".
	// If empty, defaults to "file".
	LogMode string
	// RateLimitEnabled indicates whether rate limiting is enabled for this node.
	// When true, EnsureOnlineStatsPolicy will add statsUserOnline to the policy section.
	RateLimitEnabled bool
	// ChainLinkProvider optionally provides chain proxy outbounds, routing
	// rules, and relay-in inbound. When set, chain link outbounds and routing
	// rules are merged into the config, and a relay-in inbound is added if
	// the server is configured as a chain exit.
	ChainLinkProvider ChainLinkProvider
	// CoreVersion 是目标节点上核心的实际版本（如 "Xray 26.7.11 ..."）。
	// 用于决定生成 `network` 还是 `method` 传输字段。为空时由
	// CoreVersionProvider 按 ServerID 查询；仍查不到则按旧版本处理。
	CoreVersion string
	// RulesDir 是面板本地规则文件目录（<dataDir>/rules）。仅 sing-box 用：
	// local rule_set 指向的文件不存在时会被摘掉，避免核心启动 FATAL。
	RulesDir string
}

// PrepareFullConfig applies all standard config preparation steps to produce
// a final, runtime-ready configuration. This is the single source of truth
// for config generation logic, used by both local and remote nodes.
//
// Steps applied (in order):
//  1. Clean empty/nil fields recursively
//  2. Strip _disabled sections (for all core types)
//  3. Filter disabled routing rules (xray routing / sing-box route) and strip "enabled" fields
//  4. For xray: remove outbounds from core_configs (replaced by outbound_configs table)
//  5. Ensure stats section exists
//  6. For xray: apply API inbound/routing auto-add logic
//  7. Merge enabled inbounds from inbound_configs table
//  8. Merge enabled outbounds from outbound_configs table
//  9. Marshal to JSON bytes
func PrepareFullConfig(opts PrepareFullConfigOptions) ([]byte, error) {
	fullConfig := opts.FullConfig

	// 1. Clean empty/nil fields recursively
	CleanEmpty(fullConfig)

	// 2. Strip _disabled sections (applies to all core types)
	StripDisabledSections(fullConfig)

	// 3. Filter disabled routing rules (xray routing / sing-box route)
	//    and strip the panel-only "enabled" field.
	FilterDisabledRoutingRules(fullConfig)

	// 4. For xray: remove outbounds from core_configs (replaced by outbound_configs table)
	if opts.CoreType == "xray" {
		delete(fullConfig, "outbounds")
	}

	// 5. Ensure stats section exists (xray only — sing-box uses experimental.v2ray_api.stats)
	if opts.CoreType == "xray" {
		if _, exists := fullConfig["stats"]; !exists {
			fullConfig["stats"] = map[string]interface{}{}
		}
	}

	// 6. For xray: apply API inbound/routing auto-add logic
	if opts.CoreType == "xray" {
		ApplyAPIInboundRouting(fullConfig)
	}

	// 7. Merge enabled inbounds from inbound_configs table
	if opts.InboundProvider != nil {
		enabledInbounds, err := opts.InboundProvider.GetEnabledInbounds(opts.Ctx, opts.ServerID, opts.CoreType)
		if err != nil {
			log.Printf("[PrepareFullConfig] failed to load inbounds for server %d: %v", opts.ServerID, err)
		} else if len(enabledInbounds) > 0 {
			existingInbounds, _ := fullConfig["inbounds"].([]interface{})
			for _, ib := range enabledInbounds {
				var inbound map[string]interface{}
				if json.Unmarshal(ib, &inbound) == nil {
					existingInbounds = append(existingInbounds, inbound)
				}
			}
			fullConfig["inbounds"] = existingInbounds
		}
	}

	// 8. Merge enabled outbounds from outbound_configs table
	// For mirror nodes, OutboundServerID is the mirror's own server ID,
	// so outbounds come from the mirror's own DB, not the primary's.
	outboundServerID := opts.OutboundServerID
	if outboundServerID == 0 {
		outboundServerID = opts.ServerID
	}
	if opts.OutboundProvider != nil {
		enabledOutbounds, err := opts.OutboundProvider.GetEnabledOutbounds(opts.Ctx, outboundServerID, opts.CoreType)
		if err != nil {
			log.Printf("[PrepareFullConfig] failed to load outbounds for server %d: %v", opts.ServerID, err)
		}
		if len(enabledOutbounds) > 0 {
			for _, ob := range enabledOutbounds {
				if opts.CoreType == "xray" {
					normalizeSalamanderPacketSize(ob)
				} else if opts.CoreType == "singbox" {
					normalizeSingboxGecko(ob)
				}
			}
			if opts.CoreType == "xray" {
				// For xray: replace outbounds entirely (database is source of truth)
				fullConfig["outbounds"] = enabledOutbounds
			} else {
				// For other cores: merge into existing
				existingOutbounds, _ := fullConfig["outbounds"].([]interface{})
				for _, ob := range enabledOutbounds {
					existingOutbounds = append(existingOutbounds, ob)
				}
				fullConfig["outbounds"] = existingOutbounds
			}
		}
	}

	// 8a. Merge enabled endpoints from endpoint_configs table (sing-box only).
	// sing-box 的 endpoints 是与 inbounds/outbounds 并列的顶层段。此前这些配置
	// 只写进 endpoint_configs 表，从未合并进运行时配置 —— 保存后重启核心依然看不到
	// 端点，引用 endpoint tag 的路由 / DNS detour / 出站会报 "outbound not found"。
	if opts.CoreType == "singbox" && opts.EndpointProvider != nil {
		endpoints, err := opts.EndpointProvider.GetEnabledEndpoints(opts.Ctx, opts.ServerID, opts.CoreType)
		if err != nil {
			log.Printf("[PrepareFullConfig] failed to load endpoints for server %d: %v", opts.ServerID, err)
		} else if len(endpoints) > 0 {
			existingEndpoints, _ := fullConfig["endpoints"].([]interface{})
			// 按 tag 去重：sing-box 要求 endpoints 与 outbounds 之间的 tag 也不能重复
			seen := make(map[string]bool, len(existingEndpoints))
			for _, raw := range existingEndpoints {
				if m, ok := raw.(map[string]interface{}); ok {
					if tag, _ := m["tag"].(string); tag != "" {
						seen[tag] = true
					}
				}
			}
			for _, raw := range endpoints {
				var ep map[string]interface{}
				if json.Unmarshal(raw, &ep) != nil {
					continue
				}
				tag, _ := ep["tag"].(string)
				if tag != "" && seen[tag] {
					continue
				}
				existingEndpoints = append(existingEndpoints, ep)
				if tag != "" {
					seen[tag] = true
				}
			}
			fullConfig["endpoints"] = existingEndpoints
		}
	}

	// 渲染前清洗 endpoints，约束与 CleanInboundFields 对 inbounds 的一致：
	//  1. 「_」前缀内部字段只落库（endpoint_configs），不进运行配置 ——
	//     wireguard 顶层公钥就是用 _public_key 存库的（sing-box 没有该字段，
	//     直接输出会让核心 strict decode FATAL：unknown field）；
	//  2. 兜底存量数据里历史上直接写成顶层 public_key 的记录。
	if opts.CoreType == "singbox" {
		cleanSingboxEndpoints(fullConfig)
	}

	// 8b. If ChainLinkProvider is set, merge chain link outbounds and routing rules.
	if opts.ChainLinkProvider != nil {
		// mirror 节点：inbounds 来自 primary（ServerID），但链式代理属于该镜像节点自己
		// （OutboundServerID）—— 用 primary 会拿到 primary 的 chain_links，镜像自己的链路永远不生效。
		chainServerID := opts.ServerID
		if opts.OutboundServerID > 0 {
			chainServerID = opts.OutboundServerID
		}
		chainOutbounds, chainRules, err := opts.ChainLinkProvider.GenerateEntryOutbounds(opts.Ctx, chainServerID, opts.CoreType)
		if err != nil {
			log.Printf("[PrepareFullConfig] chain link outbounds failed for server %d: %v", opts.ServerID, err)
		} else {
			// For sing-box: convert xray-format chain outbounds/rules to sing-box format
			var sbBalancerOutbounds []interface{}
			if opts.CoreType == "singbox" {
				chainOutbounds = convertChainOutboundsToSingbox(chainOutbounds)

				// 多出口负载均衡（设计文档 §6.6 / §11.1）：xray 用 routing.balancers[]，
				// sing-box 没有 balancer，改用 urltest outbound 承担同样的职责。
				// 必须在这里处理：balancer 规则原来被直接丢弃，而 balancers 又不生成任何
				// outbound，结果是入口入站没有任何规则命中 → 流量落到 route.final(direct)
				// 直连，多出口链路静默失效（等于流量泄漏）。
				balancerTagMap := map[string]string{}
				if chainBalancers, _ := opts.ChainLinkProvider.GenerateEntryBalancers(opts.Ctx, chainServerID, opts.CoreType); len(chainBalancers) > 0 {
					sbBalancerOutbounds, balancerTagMap = convertChainBalancersToSingbox(chainBalancers, chainOutbounds)
				}
				chainRules = convertChainRulesToSingbox(chainRules, balancerTagMap)
			}
			if len(chainOutbounds) > 0 || len(sbBalancerOutbounds) > 0 {
				existingObs, _ := fullConfig["outbounds"].([]interface{})
				merged := mergeChainOutbounds(existingObs, chainOutbounds)
				merged = mergeChainOutbounds(merged, sbBalancerOutbounds)
				fullConfig["outbounds"] = merged
			}
			if len(chainRules) > 0 {
				// 路由段名随核心不同：xray 是 routing，sing-box 是 route。
				// 此前无条件写 "routing"，会让 sing-box 顶层多出未知键，
				// 而 sing-box 的 JSON 解码是 DisallowUnknownFields —— 配置直接 FATAL。
				routeKey := "routing"
				if opts.CoreType == "singbox" {
					routeKey = "route"
				}
				routing, _ := fullConfig[routeKey].(map[string]interface{})
				if routing == nil {
					routing = map[string]interface{}{}
				}
				existingRules, _ := routing["rules"].([]interface{})
				routing["rules"] = mergeChainRoutingRules(existingRules, chainRules)

				// 多出口负载均衡（设计文档 §6.6）：合并 balancers 与根 observatory
				// sing-box 不使用 balancers/observatory（用 selector/urltest outbound 代替）
				if opts.CoreType != "singbox" {
					chainBalancers, chainObservatory := opts.ChainLinkProvider.GenerateEntryBalancers(opts.Ctx, chainServerID, opts.CoreType)
					if len(chainBalancers) > 0 {
						existingBal, _ := routing["balancers"].([]interface{})
						routing["balancers"] = append(existingBal, chainBalancers...)
					}
					if chainObservatory != nil {
						// §6.6.5: 当存在 pingConfig 时使用 burstObservatory（特征弱，适合入口节点）
						// 否则使用标准 observatory。
						//
						// ⚠ 用户可能已经配置了 observatory / burstObservatory：此时不能因为
						// “已存在”就整段跳过 —— 链式出口的 tag 没进 subjectSelector 的话，
						// leastPing 拿不到它们的健康度，balancer 可能回落到 fallback，多出口失效。
						// 必须把链式 selectors 合并进**现有**的探测段。
						selAny, _ := chainObservatory["subjectSelector"].([]interface{})
						for _, key := range []string{"observatory", "burstObservatory"} {
							if existing, ok := fullConfig[key].(map[string]interface{}); ok {
								existing["subjectSelector"] = mergeSubjectSelectorList(existing["subjectSelector"], selAny)
							}
						}
						targetKey := "observatory"
						if _, hasPingConfig := chainObservatory["pingConfig"]; hasPingConfig {
							targetKey = "burstObservatory"
						}
						if _, ok := fullConfig[targetKey]; !ok {
							fullConfig[targetKey] = chainObservatory
						}
					}
				}
				fullConfig[routeKey] = routing
			}
		}

	}

	// 8e. xray：leastPing/leastLoad 的 balancer 没有 observatory 时核心拒绝启动，
	// 这里兜底补一个（面板的 observatory 段落是可选的，用户很容易漏配）。
	if opts.CoreType != "singbox" && EnsureBalancerObservatory(fullConfig) {
		log.Printf("[PrepareFullConfig] server %d: injected observatory for leastPing/leastLoad balancer(s)", opts.ServerID)
	}

	// 8f. sing-box：出站支持「禁用」开关。禁用的出站以 `_disabled: true` 存在
	// 配置里（和 xray 的 enabled=false 等价），渲染运行配置时必须剔除，
	// 并清理对它的引用，否则 sing-box 启动直接 FATAL：
	//   - selection/urltest 的成员缺失 → "dependency[nodeA] not found for outbound[proxy]"
	//   - route.final 指向缺失出站 → "default outbound not found: xxx"
	// 必须放在 EnsureDefaultOutbounds 之前：direct/block 是保底出站，即使被
	// 标记禁用也要被重新补回来（前端也不给这两个开关）。
	if opts.CoreType == "singbox" {
		if n := StripDisabledSingboxOutbounds(fullConfig); n > 0 {
			log.Printf("[PrepareFullConfig] server %d: stripped %d disabled sing-box outbound(s)", opts.ServerID, n)
		}
	}

	// 9. Ensure default outbounds exist — safety net so every
	// node always has direct/block even if missing from DB.
	EnsureDefaultOutbounds(fullConfig, opts.CoreType)

	// 9b. For singbox: migrate legacy inbound fields to route rule actions
	// (sniff, sniff_override_destination, domain_strategy were removed in 1.13.0)
	if opts.CoreType == "singbox" {
		MigrateSingboxLegacyFields(fullConfig)
	}

	// 9c. For singbox: ensure V2Ray API stats is enabled and populate targets
	if opts.CoreType == "singbox" {
		EnsureSingboxV2RayAPI(fullConfig)
		PopulateSingboxStatsTargets(fullConfig)
		// clash_api 是**可选**的：只有用户在「实验性配置」里显式开启才会写入。
		// 面板「实时连接」依赖它，但默认关闭时不生成，避免用户关掉后配置里
		// 仍被强行补回 127.0.0.1:9090（此处不再自动注入）。
	}

	// 9d. sing-box：local rule_set 指向的规则文件必须真实存在，否则核心启动
	// 直接 FATAL（`open rules/xxx.srs: no such file`）。规则库文件由面板推送，
	// 首次连接/下载失败时可能还没到 → 这里先摘掉引用它的规则，文件就绪后的
	// 下一次同步会自动恢复。
	if opts.CoreType == "singbox" && opts.RulesDir != "" {
		if n := DropMissingSingboxLocalRuleSets(fullConfig, opts.RulesDir); n > 0 {
			log.Printf("[PrepareFullConfig] server %d: dropped %d sing-box rule_set(s) with missing local files", opts.ServerID, n)
		}
	}

	// 10. Apply log mode to the config's log section
	ApplyLogMode(fullConfig, opts.CoreType, opts.LogMode)

	// 11. Always ensure online-stats policy for xray so the Panel can show
	// real-time online subscribers (decoupled from rate limiting).
	EnsureOnlineStatsPolicy(fullConfig, opts.CoreType)

	// 12. Marshal to JSON
	// 兜底：leastLoad / leastPing 策略依赖根 observatory，缺了它 xray **启动就失败**
	// （实测 `failed to create server > core: not all dependencies are resolved`）。
	// 这两个策略在面板路由编辑器里可选，而 observatory 是 xray 配置的**顶层**键（不在 routing 内），
	// 编辑器产出不到 → 这里按 balancer 的 selector 统一补。
	if opts.CoreType != "singbox" {
		ensureObservatoryForLeastLoad(fullConfig)
		// xray 26.7.11+ 用 method（network 被静默忽略），旧核心只认 network。
		ApplyTransportMethodAlias(fullConfig, resolveCoreVersion(opts))
	}

	data, err := json.MarshalIndent(fullConfig, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// mergeSubjectSelectorList 把 add 合并进现有的 subjectSelector（去重）。
// 现有值可能是 []interface{} / []string / 单个 string（历史配置形状不统一）。
func mergeSubjectSelectorList(existing interface{}, add []interface{}) []interface{} {
	out := make([]interface{}, 0, len(add)+4)
	seen := make(map[string]bool, len(add)+4)
	var appendOne func(v interface{})
	appendOne = func(v interface{}) {
		switch x := v.(type) {
		case string:
			if x != "" && !seen[x] {
				seen[x] = true
				out = append(out, x)
			}
		case []interface{}:
			for _, item := range x {
				appendOne(item)
			}
		case []string:
			for _, item := range x {
				appendOne(item)
			}
		}
	}
	appendOne(existing)
	for _, v := range add {
		appendOne(v)
	}
	return out
}

// EnsureBalancerObservatory 兜底：xray 里凡是用 leastPing / leastLoad 策略的 balancer，
// **必须**存在 observatory（标准或 burst），否则核心启动直接失败：
//
//	failed to build routing configuration > balancer strategy leastLoad requires observatory
//
// 面板的 balancer 编辑器（XrayRouting.vue）可以只写策略不写 observatory，而 observatory 是**独立的
// 顶层段落**（XrayBurstObs.vue，可选）→ 用户很容易只配一半，配置"看着没问题、节点起不来" ✗。
// 这里在生成末尾兜底补一个，subjectSelector 直接取这些 balancer 的 selector（xray 的 selector 是
// 前缀匹配，语义一致）。已有 observatory/burstObservatory 时**不覆盖**（尊重用户配置 ✓）。
//
// 返回是否补了（供调用方打日志）。
func EnsureBalancerObservatory(fullConfig map[string]interface{}) bool {
	routing, _ := fullConfig["routing"].(map[string]interface{})
	if routing == nil {
		return false
	}
	balancers, _ := routing["balancers"].([]interface{})
	if len(balancers) == 0 {
		return false
	}
	needObservatory := false
	var selectors []interface{}
	seen := map[string]bool{}
	for _, bal := range balancers {
		bm, ok := bal.(map[string]interface{})
		if !ok {
			continue
		}
		strategyType := ""
		switch st := bm["strategy"].(type) {
		case string:
			strategyType = st
		case map[string]interface{}:
			if v, ok := st["type"].(string); ok {
				strategyType = v
			}
		}
		if strategyType != "leastPing" && strategyType != "leastLoad" {
			continue
		}
		needObservatory = true
		if sel, ok := bm["selector"].([]interface{}); ok {
			for _, tag := range sel {
				if s, ok := tag.(string); ok && s != "" && !seen[s] {
					seen[s] = true
					selectors = append(selectors, s)
				}
			}
		}
	}
	if !needObservatory {
		return false
	}
	// 已存在 observatory / burstObservatory：把 balancer 的 selectors 合并进去，
	// 不能直接 return —— 否则用户自己的探测段里没有链式出口 tag，leastPing 无数据。
	if existing, ok := fullConfig["observatory"].(map[string]interface{}); ok {
		existing["subjectSelector"] = mergeSubjectSelectorList(existing["subjectSelector"], selectors)
		return false
	}
	if existing, ok := fullConfig["burstObservatory"].(map[string]interface{}); ok {
		existing["subjectSelector"] = mergeSubjectSelectorList(existing["subjectSelector"], selectors)
		return false
	}
	observatory := map[string]interface{}{
		"subjectSelector":   selectors,
		"probeUrl":          "https://www.google.com/generate_204",
		"probeInterval":     "10s",
		"enableConcurrency": true,
	}
	fullConfig["observatory"] = observatory
	return true
}

// StripDisabledSingboxOutbounds 剔除被「禁用」的 sing-box 出站，并清理对它们的引用。
//
// 界面上的禁用开关只写一个内部标记 `_disabled: true`（不出现在运行配置里），
// 这样恢复启用时原配置还在。但 sing-box 对引用是严格的：
//   - selector/urltest 的成员缺失 → 启动 FATAL `dependency[x] not found for outbound[y]`
//   - route.final 指向缺失出站 → 启动 FATAL `default outbound not found: x`
//
// 所以这里做一次级联清理：
//  1. 剔除 `_disabled: true` 的出站；
//  2. 从其它分组（带 `outbounds` 数组的 selector/urltest）里移除这些 tag，
//     分组因此变空则连分组一起剔除（并继续向上清理引用）；
//  3. 出站的 `detour`、dns.servers[].detour 指向被剔除 tag 时删掉该字段；
//  4. route.rules[] 里 outbound 指向被剔除 tag 的规则整条移除；
//  5. route.final 指向被剔除 tag 时回退到 direct（没有 direct 则删掉 final）。
//
// 返回被剔除的出站数量（含级联剔除的空分组），便于日志观察。
func StripDisabledSingboxOutbounds(fullConfig map[string]interface{}) int {
	raw, ok := fullConfig["outbounds"].([]interface{})
	if !ok || len(raw) == 0 {
		return 0
	}

	removed := map[string]bool{}
	total := 0
	for _, item := range raw {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if disabled, _ := m["_disabled"].(bool); disabled {
			if tag, _ := m["tag"].(string); tag != "" {
				removed[tag] = true
				total++
			}
		}
	}
	if len(removed) == 0 {
		// 没有禁用的也要把内部标记清掉（避免 strict decode FATAL）。
		for _, item := range raw {
			if m, ok := item.(map[string]interface{}); ok {
				delete(m, "_disabled")
			}
		}
		return 0
	}

	outbounds := raw
	// 级联清理：分组被清空会新增 removed 项，最坏情况每轮剔除一个，循环上限按数量。
	for pass := 0; pass <= len(raw); pass++ {
		changed := false
		kept := make([]interface{}, 0, len(outbounds))
		for _, item := range outbounds {
			m, ok := item.(map[string]interface{})
			if !ok {
				kept = append(kept, item)
				continue
			}
			delete(m, "_disabled")
			tag, _ := m["tag"].(string)
			if removed[tag] {
				changed = true
				continue
			}
			// 分组（selector/urltest）成员：移除被禁用的 tag
			if members, ok := m["outbounds"].([]interface{}); ok {
				next := make([]interface{}, 0, len(members))
				for _, mem := range members {
					if s, ok := mem.(string); ok && removed[s] {
						changed = true
						continue
					}
					next = append(next, mem)
				}
				if len(next) == 0 && tag != "" {
					// 空分组无法启动，整组剔除，交给下一轮清理引用它的地方。
					removed[tag] = true
					total++
					changed = true
					continue
				}
				m["outbounds"] = next
			}
			// 拨号链 detour 指向被禁用出站：删掉 detour（退回默认路由），
			// 否则 sing-box 报 dependency not found。
			if d, _ := m["detour"].(string); d != "" && removed[d] {
				delete(m, "detour")
			}
			kept = append(kept, m)
		}
		outbounds = kept
		if !changed {
			break
		}
	}
	fullConfig["outbounds"] = outbounds

	// dns.servers[].detour
	if dns, ok := fullConfig["dns"].(map[string]interface{}); ok {
		if servers, ok := dns["servers"].([]interface{}); ok {
			for _, item := range servers {
				m, ok := item.(map[string]interface{})
				if !ok {
					continue
				}
				if d, _ := m["detour"].(string); d != "" && removed[d] {
					delete(m, "detour")
				}
			}
		}
	}

	// route.rules[] / route.final
	route, _ := fullConfig["route"].(map[string]interface{})
	if route == nil {
		return total
	}
	if rules, ok := route["rules"].([]interface{}); ok {
		kept := make([]interface{}, 0, len(rules))
		for _, item := range rules {
			if m, ok := item.(map[string]interface{}); ok {
				if o, _ := m["outbound"].(string); o != "" && removed[o] {
					continue
				}
			}
			kept = append(kept, item)
		}
		route["rules"] = kept
	}
	if final, _ := route["final"].(string); final != "" && removed[final] {
		if hasSingboxOutboundTag(outbounds, "direct") {
			route["final"] = "direct"
		} else {
			delete(route, "final")
		}
	}
	return total
}

func hasSingboxOutboundTag(outbounds []interface{}, tag string) bool {
	for _, item := range outbounds {
		if m, ok := item.(map[string]interface{}); ok {
			if t, _ := m["tag"].(string); t == tag {
				return true
			}
		}
	}
	return false
}

// EnsureDefaultOutbounds checks that the standard default outbounds exist in
// the final config. For xray, these are "direct" (freedom) and "blocked"
// (blackhole). For singbox, these are "direct", "block", and "dns-out".
// ensureObservatoryForLeastLoad 为使用 leastLoad / leastPing 策略的 balancer 补一个根 observatory。
//
// 为什么必须有：xray 的 leastLoad/leastPing 策略要读 observatory 的健康度数据，缺了它核心
// **启动即失败**（实测报错 `failed to create server > core: not all dependencies are resolved`）。
// 面板路由编辑器允许选这两种策略，但 observatory 是 xray 配置的顶层键、不在 routing 里，
// 编辑器产出不到 → 就在这里兜底：把这些 balancer 的 selector 并进 observatory.subjectSelector。
// 若已存在 observatory / burstObservatory（例如链式负载均衡注入的那份）**只合并不覆盖**，
// 避免把已有的探测配置冲掉。
func ensureObservatoryForLeastLoad(fullConfig map[string]interface{}) {
	routing, _ := fullConfig["routing"].(map[string]interface{})
	if routing == nil {
		return
	}
	balancers, _ := routing["balancers"].([]interface{})
	var selectors []string
	seen := map[string]bool{}
	for _, b := range balancers {
		bm, ok := b.(map[string]interface{})
		if !ok {
			continue
		}
		strategy, _ := bm["strategy"].(map[string]interface{})
		typ, _ := strategy["type"].(string)
		if !strings.EqualFold(typ, "leastLoad") && !strings.EqualFold(typ, "leastPing") {
			continue
		}
		sels, _ := bm["selector"].([]interface{})
		for _, s := range sels {
			str, ok := s.(string)
			if ok && str != "" && !seen[str] {
				seen[str] = true
				selectors = append(selectors, str)
			}
		}
	}
	if len(selectors) == 0 {
		return
	}
	// 已有 observatory / burstObservatory → 只合并 subjectSelector
	for _, key := range []string{"observatory", "burstObservatory"} {
		if obs, ok := fullConfig[key].(map[string]interface{}); ok {
			existing, _ := obs["subjectSelector"].([]interface{})
			for _, s := range selectors {
				has := false
				for _, e := range existing {
					if es, _ := e.(string); es == s {
						has = true
						break
					}
				}
				if !has {
					existing = append(existing, s)
				}
			}
			obs["subjectSelector"] = existing
			return
		}
	}
	selAny := make([]interface{}, 0, len(selectors))
	for _, v := range selectors {
		selAny = append(selAny, v)
	}
	fullConfig["observatory"] = map[string]interface{}{
		"subjectSelector":   selAny,
		"probeURL":          "https://connectivitycheck.gstatic.com/generate_204",
		"probeInterval":     "30s",
		"enableConcurrency": true,
	}
}

// If they are missing, they are appended. This guarantees that
// every node — local or remote — always has these essential outbounds,
// even if the outbound_configs table doesn't have them for that server.

func EnsureDefaultOutbounds(fullConfig map[string]interface{}, coreType string) {
	switch coreType {
	case "xray":
		ensureXrayDefaultOutbounds(fullConfig)
	case "singbox":
		ensureSingboxDefaultOutbounds(fullConfig)
	}
}

// ensureXrayDefaultOutbounds adds missing direct/blocked outbounds for xray.
func ensureXrayDefaultOutbounds(fullConfig map[string]interface{}) {
	// Normalize outbounds to []interface{} regardless of underlying type.
	// GetEnabledOutbounds returns []map[string]interface{}, which does NOT
	// match []interface{} type assertion — so we must convert explicitly.
	var outbounds []interface{}
	switch raw := fullConfig["outbounds"].(type) {
	case []interface{}:
		outbounds = raw
	case []map[string]interface{}:
		for _, m := range raw {
			outbounds = append(outbounds, m)
		}
	default:
		outbounds = []interface{}{}
	}
	hasDirect := false
	hasBlocked := false
	for _, ob := range outbounds {
		if m, ok := ob.(map[string]interface{}); ok {
			tag, _ := m["tag"].(string)
			if tag == "direct" {
				hasDirect = true
			}
			if tag == "blocked" {
				hasBlocked = true
			}
		}
	}
	if !hasDirect {
		outbounds = append(outbounds, map[string]interface{}{
			"protocol": "freedom",
			"tag":      "direct",
		})
		log.Printf("[PrepareFullConfig] added missing 'direct' (freedom) outbound")
	}
	if !hasBlocked {
		outbounds = append(outbounds, map[string]interface{}{
			"protocol": "blackhole",
			"tag":      "blocked",
		})
		log.Printf("[PrepareFullConfig] added missing 'blocked' (blackhole) outbound")
	}
	fullConfig["outbounds"] = outbounds
}

// CleanEmpty removes nil values, empty strings, empty arrays, and empty maps
// recursively. This matches the cleanup logic previously in router.go.
func CleanEmpty(m map[string]interface{}) {
	for k, v := range m {
		if v == nil {
			delete(m, k)
			continue
		}
		// Preserve the "log" section as-is — empty string values have
		// semantic meaning in xray (access/error: "" = stdout,
		// "none" = disabled). Cleaning them would alter behavior.
		if k == "log" {
			continue
		}
		switch val := v.(type) {
		case string:
			if val == "" {
				delete(m, k)
			}
		case []interface{}:
			if len(val) == 0 {
				delete(m, k)
			}
		case map[string]interface{}:
			CleanEmpty(val)
			if len(val) == 0 {
				delete(m, k)
			}
		}
	}
}

// isUnixSocketListen 判断 listen 是否指向 Unix Domain Socket。
//
// 支持的形式："/dev/shm/x.sock"、"/dev/shm/x.sock,0666"、"unix:/dev/shm/x.sock"、
// 抽象 socket "@abstract"。判据与 xray 一致（绝对路径或以 @ 开头的 domain）。
// 这类入站不需要 port：xray 自己也会把 PortList 置 nil。
func isUnixSocketListen(listen string) bool {
	l := strings.TrimSpace(listen)
	if i := strings.IndexByte(l, ','); i > 0 {
		l = l[:i] // 去掉 ",0666" 权限位
	}
	l = strings.TrimPrefix(l, "unix:")
	return strings.HasPrefix(l, "/") || strings.HasPrefix(l, "@")
}

// wireguardEndpointKeys 是 sing-box wireguard endpoint 合法字段（含
// DialerOptions）。存量 endpoint_configs 里出现过把 masque/表单字段
// （headers/path/tls_*/server_port/version…）整体混进 wireguard 端点的情况，
// sing-box strict decode 会逐个 unknown field FATAL——按白名单兜底清洗。
var wireguardEndpointKeys = map[string]bool{
	"type": true, "tag": true, "system": true, "name": true, "mtu": true,
	"address": true, "private_key": true, "listen_port": true, "peers": true,
	"udp_timeout": true, "udp_mapping": true, "udp_filtering": true,
	"udp_nat_max": true, "workers": true, "on_demand": true,
	// DialerOptions / AbstractDialerOptions
	"detour": true, "bind_interface": true, "inet4_bind_address": true,
	"inet6_bind_address": true, "bind_address_no_port": true, "protect_path": true,
	"routing_mark": true, "reuse_addr": true, "netns": true, "connect_timeout": true,
	"tcp_fast_open": true, "tcp_multi_path": true, "disable_tcp_keep_alive": true,
	"tcp_keep_alive": true, "tcp_keep_alive_interval": true, "udp_fragment": true,
	"domain_resolver": true, "network_strategy": true, "network_type": true,
	"fallback_network_type": true, "fallback_delay": true, "domain_strategy": true,
}

// cleanSingboxEndpoints 渲染前清洗 sing-box endpoints：
//  1. 剔除 `_` 前缀内部字段（wireguard 顶层公钥就是 `_public_key` 存库的，
//     sing-box strict decode 遇到会 FATAL）；
//  2. 兜底存量数据里历史上直接写成顶层 public_key 的记录；
//  3. wireguard 端点按白名单清洗：早期面板版本把 masque 字段整体写进过
//     wireguard 端点，核心报 unknown field 直接 FATAL；
//  4. `disable_path_mtu_discovery` 只属于 QUIC/HTTP3 端点（masque），
//     其余类型一律剔除；
//  5. 网卡名合法化（`system` / `system_interface` 开启时必须 ≤15 字节且只含
//     字母数字 ._-，历史默认值 `WireGuard-<6位>` 正好 16 字符会启动失败）。
func cleanSingboxEndpoints(fullConfig map[string]interface{}) {
	eps, ok := fullConfig["endpoints"].([]interface{})
	if !ok {
		return
	}
	for _, raw := range eps {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		for k := range m {
			if strings.HasPrefix(k, "_") {
				delete(m, k)
			}
		}
		typeName, _ := m["type"].(string)
		if strings.EqualFold(strings.TrimSpace(typeName), "wireguard") {
			delete(m, "public_key")
			for k := range m {
				if !wireguardEndpointKeys[k] {
					delete(m, k)
				}
			}
		}
		if !strings.EqualFold(strings.TrimSpace(typeName), "masque") &&
			!strings.EqualFold(strings.TrimSpace(typeName), "masque-client") &&
			!strings.EqualFold(strings.TrimSpace(typeName), "masque-server") {
			delete(m, "disable_path_mtu_discovery")
		}
		tag, _ := m["tag"].(string)
		if name, ok := m["name"].(string); ok && strings.TrimSpace(name) != "" {
			m["name"] = NormalizeIfaceName(name, tag)
		}
		if name, ok := m["system_interface_name"].(string); ok && strings.TrimSpace(name) != "" {
			m["system_interface_name"] = NormalizeIfaceName(name, tag)
		}
	}
}

// NormalizeVisionTestseed 修正 XTLS Vision 的 4 段 testseed（settings.testseed）。
//
// Xray 的 XtlsPadding 用 [0] 判长填充、[1] 取随机、[2] 作基准：
//
//	padding = rand(0..[1]) + [2] - contentLen   （contentLen < [0] 时）
//
// 面板的"Rand"按钮历史上会把 4 个值各自随机成 1..1000，可能出现 [2] < [0]，
// 此时 contentLen 落在 ([2], [0]) 区间就会算出**负 padding**；Xray 只对正溢出
// 做收敛，负数直接进 Buffer.Extend → slice bounds out of range，整个核心 panic，
// 该节点全部用户瞬间断网（线上已多次发生）。
//
// 这里统一收敛为：每段 1..1<<20，且 [2] >= [0]（保证长填充结果 >= 0）。
// 返回是否修改了 settings。
func NormalizeVisionTestseed(settings map[string]interface{}) bool {
	if settings == nil {
		return false
	}
	raw, ok := settings["testseed"]
	if !ok {
		return false
	}
	arr, ok := raw.([]interface{})
	if !ok || len(arr) < 4 {
		return false
	}
	vals := [4]int{}
	for i := 0; i < 4; i++ {
		v, ok := seedInt(arr[i])
		if !ok {
			return false
		}
		if v < 1 {
			v = 1
		}
		if v > 1<<20 {
			v = 1 << 20
		}
		vals[i] = v
	}
	if vals[2] < vals[0] {
		vals[2] = vals[0]
	}
	same := true
	for i := 0; i < 4; i++ {
		if orig, ok := seedInt(arr[i]); !ok || orig != vals[i] {
			same = false
			break
		}
	}
	if same {
		return false
	}
	settings["testseed"] = []int{vals[0], vals[1], vals[2], vals[3]}
	return true
}

func seedInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case float64:
		if n != float64(int(n)) {
			return 0, false
		}
		return int(n), true
	case float32:
		if n != float32(int(n)) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case int32:
		return int(n), true
	case uint32:
		return int(n), true
	case uint64:
		return int(n), true
	default:
		return 0, false
	}
}

// CleanInboundFields removes all internal (underscore-prefixed) fields from an
// inbound config map, ensures required fields are set from the DB record, and
// filters paused users from settings. This is the shared cleaning logic used by
// both the Panel's inboundconfig.Service and the Agent's localInboundProvider
// to ensure consistent, clean output — no _accessDomain, _portHop, etc. in the
// final runtime config.
//
// coreType determines which fields are injected from the DB record:
//   - xray:    "port" and "protocol" (xray uses these in inbound config)
//   - singbox: "listen_port" and "type" (sing-box uses these; config_json
//     already contains them from buildInbound, but we ensure consistency)
func CleanInboundFields(inbound map[string]interface{}, tag, listen, protocol string, port int, coreType string) {
	// Ensure required fields are set from the record
	if tag != "" {
		inbound["tag"] = tag
	}
	if listen != "" {
		inbound["listen"] = listen
	}
	if coreType == "singbox" {
		// sing-box uses "listen_port" (not "port") and "type" (not "protocol")
		if port > 0 {
			inbound["listen_port"] = port
		}
		// "type" should already be in config_json from buildInbound; ensure it
		if protocol != "" {
			if _, exists := inbound["type"]; !exists {
				inbound["type"] = protocol
			}
		}
		// Remove xray-specific fields that may have been stored in config_json
		delete(inbound, "port")
		delete(inbound, "protocol")
		// sing-box 1.11 弃用、1.13 起移除的**入站级 legacy 字段**：留着会让核心
		// strict decode 直接 FATAL（实测本地 1.15-alpha 拒载，核心起不来）。
		// 这几个能力 1.11+ 由 route rules 承接（sniff action 等），配置渲染时剥离；
		// 用户在表单里勾选的 sniff/domain_strategy 不会进运行配置。
		delete(inbound, "sniff")
		delete(inbound, "sniff_override_destination")
		delete(inbound, "domain_strategy")
		normalizeSingboxGecko(inbound)
	} else {
		// xray: inject "port" and "protocol" from DB record
		if isUnixSocketListen(listen) {
			// Unix socket（"/path,perm" / "@abstract"）监听时端口没有意义：
			// xray 自己也会把 PortList 置 nil（见 infra/conf/xray.go），写进去只会
			// 让运行配置看起来像在监听 TCP 端口（实测不写 port 也能正常创建 socket）。
			delete(inbound, "port")
		} else if port > 0 {
			inbound["port"] = port
		}
		if protocol != "" {
			inbound["protocol"] = protocol
		}
		normalizeSalamanderPacketSize(inbound)
	}
	// Remove ALL internal (underscore-prefixed) fields recursively from top level
	for k := range inbound {
		if strings.HasPrefix(k, "_") {
			delete(inbound, k)
		}
	}
	// Clean nested _ fields from users/clients/accounts and filter paused users
	// For sing-box: naive/mixed/http/socks use auth.User which only has
	// username+password — remove the "name" field that frontend may have stored.
	// sing-box uses DisallowUnknownFields so "name" causes FATAL on these protocols.
	authUserProtocols := map[string]bool{"naive": true, "mixed": true, "http": true, "socks": true}
	_, isAuthUserProto := authUserProtocols[protocol]
	containers := []map[string]interface{}{inbound}
	if settings, ok := inbound["settings"].(map[string]interface{}); ok {
		containers = append(containers, settings)
	}
	for _, c := range containers {
		for _, key := range []string{"users", "clients", "accounts"} {
			if items, ok := c[key].([]interface{}); ok {
				var filtered []interface{}
				for _, item := range items {
					if m, ok := item.(map[string]interface{}); ok {
						// Skip paused users
						if paused, _ := m["_paused"].(bool); paused {
							continue
						}
						delete(m, "_quota")
						delete(m, "_expiry")
						delete(m, "_usedUp")
						delete(m, "_usedDown")
						delete(m, "_paused")
						// sing-box auth.User protocols: remove "name" field
						if coreType == "singbox" && isAuthUserProto {
							delete(m, "name")
						}
						// sing-box 的 hysteria(v1) 入站 User 只认 name / auth / auth_str，
						// 写成 password 会被 strict decode 直接 FATAL 拒载：
						//   inbounds[N].users[M].password: json: unknown field "password"
						// 面板内部统一用 password 承载用户凭据（分享/表单都依赖它），
						// 下发前在此改名为核心要求的 auth_str。
						if coreType == "singbox" && strings.EqualFold(protocol, "hysteria") {
							if _, has := m["auth_str"]; !has {
								if pw, _ := m["password"].(string); pw != "" {
									m["auth_str"] = pw
								}
							}
							delete(m, "password")
						}
						filtered = append(filtered, m)
					}
				}
				c[key] = filtered
			}
		}
	}
	// VLESS 的 xtls-rprx-vision 只适用于裸 TCP/raw：vision 直接接管 TCP 字节流，
	// ws / grpc / xhttp / httpupgrade / kcp 上不成立。存量入站里确实存在
	// 「REALITY + gRPC + vision」（历史默认值所致），下发后会变成：
	//   - sing-box 客户端硬失败：`initialize vision: not a valid supported TLS connection`
	//   - 服务端与客户端 flow 不一致：`flow mismatch: expected xtls-rprx-vision, but got none`
	// 即整条入站不可用。这里统一按传输层收敛（与分享链接的 formatter.FlowForTransport
	// 口径一致），保证运行配置里不会出现非法组合。
	if strings.EqualFold(protocol, "vless") {
		// Vision Seed 归一化：历史"Rand"生成的 [2] < [0] 会让 Xray 算出负 padding
		// 并 panic（整核心崩溃）。运行配置与落库前都要过这一层。
		for _, c := range containers {
			NormalizeVisionTestseed(c)
		}
		if transport := inboundTransportOf(inbound, coreType); !isRawTransport(transport) {
			cleared := 0
			for _, c := range containers {
				for _, key := range []string{"clients", "users"} {
					items, ok := c[key].([]interface{})
					if !ok {
						continue
					}
					for _, item := range items {
						m, ok := item.(map[string]interface{})
						if !ok {
							continue
						}
						if flow, _ := m["flow"].(string); strings.TrimSpace(flow) != "" {
							delete(m, "flow")
							cleared++
						}
					}
				}
				// 部分模板把 flow 存在入站级 settings.flow（新增用户默认继承它）。
				if flow, _ := c["flow"].(string); strings.TrimSpace(flow) != "" {
					delete(c, "flow")
				}
			}
			if cleared > 0 {
				log.Printf("[CleanInboundFields] %s 入站 %s 的传输是 %q（非 raw/tcp），已清除 %d 个用户的 xtls-rprx-vision flow",
					coreType, tag, transport, cleared)
			}
		}
	}
}

// normalizeSalamanderPacketSize 把 finalmask.salamander 的包长统一成 xray 认的
// packetSize（"min-max"），并夹到安全上限 1200：
//   - 旧版前端写成 settings.gecko{min,max}（xray 不认识，等于没开 gecko）；
//   - 新版本可能保存了超过 MTU 的 max（>1200 的 UDP 包会被路径 MTU/DF 丢弃，
//     握手直接超时，mihomo 实测拨号失败）。
func normalizeSalamanderPacketSize(inbound map[string]interface{}) {
	ss, _ := inbound["streamSettings"].(map[string]interface{})
	if ss == nil {
		return
	}
	fm, _ := ss["finalmask"].(map[string]interface{})
	if fm == nil {
		return
	}
	udp, _ := fm["udp"].([]interface{})
	for _, item := range udp {
		entry, _ := item.(map[string]interface{})
		if entry == nil || entry["type"] != "salamander" {
			continue
		}
		settings, _ := entry["settings"].(map[string]interface{})
		if settings == nil {
			continue
		}
		// 已存在的 packetSize 也要夹紧（可能是早期无上限版本保存的 2039 等）
		if raw, ok := settings["packetSize"].(string); ok {
			if min, max, valid := parsePacketSizeRange(raw); valid {
				settings["packetSize"] = strconv.Itoa(min) + "-" + strconv.Itoa(max)
			} else {
				delete(settings, "packetSize")
			}
		}
		legacy, ok := settings["gecko"].(map[string]interface{})
		if !ok {
			continue
		}
		delete(settings, "gecko")
		if _, has := settings["packetSize"]; has {
			continue
		}
		min := jsonIntValue(legacy["min"])
		max := jsonIntValue(legacy["max"])
		if min <= 0 && max <= 0 {
			continue // 两个都没值：保持 gecko 关闭，不写非法 packetSize
		}
		if min <= 0 {
			min = 512
		}
		if max <= 0 {
			max = 1200
		}
		if min > max {
			min, max = max, min
		}
		if min < 1 {
			min = 1
		}
		if max > maxGeckoPacketSize {
			max = maxGeckoPacketSize
		}
		if min > max {
			min = max
		}
		settings["packetSize"] = strconv.Itoa(min) + "-" + strconv.Itoa(max)
	}
}

// normalizeSingboxGecko 修正 sing-box 顶层 obfs 的 gecko 包长：
//   - type=salamander 但带 min/max → 升级成 gecko（否则 sing-box 按普通 salamander 处理）；
//   - 顺序写反 / 超过 MTU 安全上限（1200）→ 修正。
func normalizeSingboxGecko(m map[string]interface{}) {
	obfs, _ := m["obfs"].(map[string]interface{})
	if obfs == nil {
		return
	}
	obfsType, _ := obfs["type"].(string)
	min := jsonIntValue(obfs["min_packet_size"])
	max := jsonIntValue(obfs["max_packet_size"])
	if min <= 0 && max <= 0 {
		return
	}
	if obfsType == "" || strings.EqualFold(obfsType, "salamander") {
		obfs["type"] = "gecko"
		obfsType = "gecko"
	}
	if !strings.EqualFold(obfsType, "gecko") {
		return
	}
	if min <= 0 {
		min = 512
	}
	if max <= 0 {
		max = 1200
	}
	if min > max {
		min, max = max, min
	}
	if min < 1 {
		min = 1
	}
	if max > maxGeckoPacketSize {
		max = maxGeckoPacketSize
	}
	if min > max {
		min = max
	}
	obfs["min_packet_size"] = min
	obfs["max_packet_size"] = max
}

// maxGeckoPacketSize 是与前端保持一致的安全上限（Hysteria2 gecko 默认 max 1200）。
const maxGeckoPacketSize = 1200

// parsePacketSizeRange 解析 xray salamander 的 packetSize（"min-max" 或单个整数），
// 并把顺序/上下限修正确。
func parsePacketSizeRange(raw string) (int, int, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, 0, false
	}
	if i, err := strconv.Atoi(text); err == nil {
		if i < 1 {
			return 0, 0, false
		}
		if i > maxGeckoPacketSize {
			i = maxGeckoPacketSize
		}
		return i, i, true
	}
	parts := strings.SplitN(text, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	min, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	max, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	if min > max {
		min, max = max, min
	}
	if min < 1 {
		min = 1
	}
	if max > maxGeckoPacketSize {
		max = maxGeckoPacketSize
	}
	if min > max {
		min = max
	}
	return min, max, true
}

func jsonIntValue(v interface{}) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	case string:
		i, _ := strconv.Atoi(strings.TrimSpace(n))
		return i
	}
	return 0
}

// inboundTransportOf 取入站的传输层名称（统一小写）：xray 在 streamSettings.network
// （老字段 method 同义），sing-box 在 transport.type；都没有 = 裸 TCP（返回空串）。
func inboundTransportOf(inbound map[string]interface{}, coreType string) string {
	if coreType == "singbox" {
		if tr, ok := inbound["transport"].(map[string]interface{}); ok {
			if t, _ := tr["type"].(string); strings.TrimSpace(t) != "" {
				return strings.ToLower(strings.TrimSpace(t))
			}
		}
		return ""
	}
	if ss, ok := inbound["streamSettings"].(map[string]interface{}); ok {
		for _, k := range []string{"network", "method"} {
			if v, _ := ss[k].(string); strings.TrimSpace(v) != "" {
				return strings.ToLower(strings.TrimSpace(v))
			}
		}
	}
	return ""
}

// isRawTransport 判断传输层是否属于 vision 可用的裸 TCP（空 / tcp / raw）。
func isRawTransport(transport string) bool {
	switch strings.ToLower(strings.TrimSpace(transport)) {
	case "", "tcp", "raw":
		return true
	}
	return false
}

// StripDisabledSections removes top-level sections that have "_disabled": true.
func StripDisabledSections(fullConfig map[string]interface{}) {
	for k, v := range fullConfig {
		if v == nil {
			delete(fullConfig, k)
			continue
		}
		if m, ok := v.(map[string]interface{}); ok {
			if d, e := m["_disabled"]; e && d == true {
				delete(fullConfig, k)
			}
		}
	}
}

// FilterDisabledRoutingRules removes disabled routing rules and strips
// the panel-only "enabled" field from all rules. Handles both xray's
// top-level "routing" section and sing-box's "route" section, so the
// 启用/停用 switch works the same for both cores.
func FilterDisabledRoutingRules(fullConfig map[string]interface{}) {
	for _, key := range []string{"routing", "route"} {
		section, ok := fullConfig[key].(map[string]interface{})
		if !ok {
			continue
		}
		FilterDisabledRuleList(section)
	}
}

// FilterDisabledRuleList removes disabled rules and the panel-only "enabled"
// field from a single routing/route section (in place).
func FilterDisabledRuleList(section map[string]interface{}) {
	rules, ok := section["rules"].([]interface{})
	if !ok {
		return
	}
	filtered := make([]interface{}, 0, len(rules))
	for _, r := range rules {
		rm, ok := r.(map[string]interface{})
		if !ok {
			filtered = append(filtered, r)
			continue
		}
		// Skip disabled rules
		if en, exists := rm["enabled"]; exists && en == false {
			continue
		}
		// Strip "enabled" field from output
		delete(rm, "enabled")
		filtered = append(filtered, rm)
	}
	section["rules"] = filtered
}

// SanitizeRoutingSection turns a routing/route section into runtime-ready
// JSON: disabled rules are dropped and the panel-only "enabled" marker is
// stripped. Used by the xray hot-apply path, which bypasses PrepareFullConfig.
func SanitizeRoutingSection(raw []byte) ([]byte, error) {
	var section map[string]interface{}
	if err := json.Unmarshal(raw, &section); err != nil {
		return nil, err
	}
	FilterDisabledRuleList(section)
	return json.Marshal(section)
}

// ApplyAPIInboundRouting adds API inbound (dokodemo-door) and routing rule
// if api.listen is not set. This is the standard xray API setup logic.
func ApplyAPIInboundRouting(fullConfig map[string]interface{}) {
	apiRaw, ok := fullConfig["api"]
	if !ok {
		return
	}
	apiMap, ok := apiRaw.(map[string]interface{})
	if !ok {
		return
	}

	// Ensure necessary services
	apiMap["services"] = []string{"HandlerService", "LoggerService", "StatsService", "RoutingService"}

	listen, _ := apiMap["listen"].(string)
	tag, _ := apiMap["tag"].(string)
	if tag == "" {
		tag = "api"
	}

	if listen != "" {
		return // listen is set, use it directly
	}

	// Remove listen field (let xray use default)
	delete(apiMap, "listen")

	// Add API inbound (dokodemo-door) if not exists
	inbounds, _ := fullConfig["inbounds"].([]interface{})
	hasAPIInbound := false
	for _, ib := range inbounds {
		if ibMap, ok := ib.(map[string]interface{}); ok {
			if ibMap["tag"] == tag {
				hasAPIInbound = true
				break
			}
		}
	}
	if !hasAPIInbound {
		// 10085 若已被业务入站占用，xray 会因 bind: address already in use 直接起不来。
		// 内部 API 端口对用户不可见，自动避让到下一个空闲端口最安全。
		apiInbound := map[string]interface{}{
			"tag":      tag,
			"listen":   "127.0.0.1",
			"port":     pickInternalPort(fullConfig, 10085),
			"protocol": "dokodemo-door",
			"settings": map[string]interface{}{"address": "127.0.0.1"},
		}
		fullConfig["inbounds"] = append(inbounds, apiInbound)
	}

	// Add routing rule for API if not exists
	routing, _ := fullConfig["routing"].(map[string]interface{})
	if routing == nil {
		routing = map[string]interface{}{"domainStrategy": "IPIfNonMatch"}
	}
	rules, _ := routing["rules"].([]interface{})
	hasAPIRule := false
	for _, r := range rules {
		if rm, ok := r.(map[string]interface{}); ok {
			if tags, ok := rm["inboundTag"].([]interface{}); ok {
				for _, t := range tags {
					if t == tag {
						hasAPIRule = true
						break
					}
				}
			}
		}
	}
	if !hasAPIRule {
		apiRule := map[string]interface{}{
			"type":        "field",
			"inboundTag":  []string{tag},
			"outboundTag": tag,
		}
		routing["rules"] = append([]interface{}{apiRule}, rules...)
		fullConfig["routing"] = routing
	}
}

// ApplyLogMode sets the log section in the config based on the specified log mode.
// mode values: "file" (default), "off". 标准输出模式已下线，历史配置里的 stdout
// 由上层（logmanage.normalizeLogMode）归一为 file，这里不再生成 stdout 配置。
//
// For xray:
//   - file: preserves the user's log config from core_configs as-is (access path,
//     error path, loglevel, dnsLog, etc. are all kept). This is the default and
//     means "let the process write to the files specified in the config".
//   - off: sets everything to "none" to disable logging entirely.
//
// For singbox:
//   - file: preserves the user's log config as-is.
//   - off: sets level to "silent".
func ApplyLogMode(fullConfig map[string]interface{}, coreType string, mode string) {
	if mode == "" {
		mode = "file"
	}

	switch coreType {
	case "xray":
		switch mode {
		case "off":
			fullConfig["log"] = map[string]interface{}{
				"access":   "none",
				"error":    "none",
				"loglevel": "none",
			}
		default: // "file" — preserve user's log config from core_configs as-is
			// Do nothing. The log section from core_configs already has the
			// user's desired access/error/loglevel settings.
		}

	case "singbox":
		switch mode {
		case "off":
			fullConfig["log"] = map[string]interface{}{
				"level": "silent",
			}
		default: // "file" — preserve user's log config from core_configs as-is
			// Do nothing.
		}
	}
}

// EnsureOnlineStatsPolicy adds statsUserOnline to the xray policy section
// when rate limiting is enabled. This allows the Agent to query per-user
// online IPs via the xray Stats API, which is needed for the P1 trigger
// source (online-stats polling).
//
// This only affects xray configs. For other core types, it's a no-op.
// statsUserOnline is a relatively new xray-core feature; if the running
// core doesn't support it, the Agent will get an Unimplemented error and
// fall back to P0 (Panel push) as the sole IP source.
func EnsureOnlineStatsPolicy(fullConfig map[string]interface{}, coreType string) {
	if coreType != "xray" {
		return
	}

	policy, ok := fullConfig["policy"].(map[string]interface{})
	if !ok {
		// 缺 policy 段时补一个：statsUserOnline 是「按用户取连接 IP」的唯一开关，
		// 缺失会让 GetUsersStats 拿不到 IPs，IP 维度限速/设备数直接失效。
		policy = map[string]interface{}{}
		fullConfig["policy"] = policy
	}
	levels, ok := policy["levels"].(map[string]interface{})
	if !ok {
		levels = map[string]interface{}{}
		policy["levels"] = levels
	}
	level0, ok := levels["0"].(map[string]interface{})
	if !ok {
		level0 = map[string]interface{}{}
		levels["0"] = level0
	}
	level0["statsUserOnline"] = true
}

// mergeChainOutbounds merges chain link outbounds into existing outbounds.
// Removes any existing outbounds with the same tags first (idempotent).
func mergeChainOutbounds(existing []interface{}, chainOutbounds []interface{}) []interface{} {
	existingTags := make(map[string]bool)
	filtered := make([]interface{}, 0, len(existing)+len(chainOutbounds))
	for _, ob := range existing {
		if obMap, ok := ob.(map[string]interface{}); ok {
			if tag, ok := obMap["tag"].(string); ok {
				existingTags[tag] = true
			}
		}
		filtered = append(filtered, ob)
	}
	for _, cob := range chainOutbounds {
		if obMap, ok := cob.(map[string]interface{}); ok {
			// 链式出站可能来自外部节点/出口入站，同样要修正 gecko 包长
			normalizeSalamanderPacketSize(obMap)
			normalizeSingboxGecko(obMap)
			if tag, ok := obMap["tag"].(string); ok && existingTags[tag] {
				continue
			}
		}
		filtered = append(filtered, cob)
	}
	return filtered
}

// mergeChainRoutingRules merges chain link routing rules into existing rules.
// Chain rules go first (higher priority).
func mergeChainRoutingRules(existing []interface{}, chainRules []interface{}) []interface{} {
	result := make([]interface{}, 0, len(existing)+len(chainRules))
	result = append(result, chainRules...)
	result = append(result, existing...)
	return result
}

// ensureSingboxDefaultOutbounds adds missing direct/block outbounds for sing-box.
// Note: sing-box 1.13.0 removed "dns" outbound type — DNS hijacking is now
// done via route rule action "hijack-dns" (handled by MigrateSingboxLegacyFields).
func ensureSingboxDefaultOutbounds(fullConfig map[string]interface{}) {
	// Normalize outbounds to []interface{}
	var outbounds []interface{}
	switch raw := fullConfig["outbounds"].(type) {
	case []interface{}:
		outbounds = raw
	case []map[string]interface{}:
		for _, m := range raw {
			outbounds = append(outbounds, m)
		}
	default:
		outbounds = []interface{}{}
	}

	hasDirect := false
	hasBlock := false
	for _, ob := range outbounds {
		if m, ok := ob.(map[string]interface{}); ok {
			tag, _ := m["tag"].(string)
			switch tag {
			case "direct":
				hasDirect = true
			case "block":
				hasBlock = true
			}
		}
	}
	if !hasDirect {
		outbounds = append(outbounds, map[string]interface{}{
			"type": "direct",
			"tag":  "direct",
		})
	}
	if !hasBlock {
		outbounds = append(outbounds, map[string]interface{}{
			"type": "block",
			"tag":  "block",
		})
	}
	fullConfig["outbounds"] = outbounds
}

// parseMbpsStr parses a bandwidth string like "100 Mbps" or "50" into an int (Mbps).
func parseMbpsStr(s string) int {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimSuffix(s, "mbps")
	s = strings.TrimSuffix(s, "mb")
	s = strings.TrimSpace(s)
	n := 0
	for _, c := range s {
		if c >= '0' && c <= '9' {
			n = n*10 + int(c-'0')
		} else {
			break
		}
	}
	return n
}

// normalizeSingboxRouteRuleFields 把前端/xray 习惯的字段名改写为 sing-box 的字段名：
//
//	inbound_tag → inbound
//	process     → process_name
//
// 这两组字段名在 xray 里是 inboundTag/process，前端曾直接落库为下划线形式；
// sing-box 解码时是 DisallowUnknownFields，带未知字段的规则会让核心起不来。
// 只在目标字段不存在时搬运，避免覆盖用户已正确配置的值。
func normalizeSingboxRouteRuleFields(rules []interface{}) {
	for _, raw := range rules {
		rule, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if v, exists := rule["inbound_tag"]; exists {
			if _, has := rule["inbound"]; !has {
				rule["inbound"] = v
			}
			delete(rule, "inbound_tag")
		}
		if v, exists := rule["process"]; exists {
			if _, has := rule["process_name"]; !has {
				rule["process_name"] = v
			}
			delete(rule, "process")
		}
		// 规则上的 domain_resolver 不是合法字段（拨号字段才有），
		// 但 action=resolve 时对应的字段是 server —— 有该动作时做等价改写。
		if v, exists := rule["domain_resolver"]; exists {
			action, _ := rule["action"].(string)
			if action == "resolve" {
				if _, has := rule["server"]; !has {
					rule["server"] = v
				}
			} else {
				log.Printf("[coreconfig] route rule: 删除非法字段 domain_resolver（仅拨号字段支持，resolve 动作用 server）")
			}
			delete(rule, "domain_resolver")
		}
		// 规则上的 strategy 只对 action=resolve 合法，其它情况是未知字段（FATAL）。
		if _, exists := rule["strategy"]; exists {
			action, _ := rule["action"].(string)
			if action != "resolve" {
				log.Printf("[coreconfig] route rule: 删除非法字段 strategy（仅 action=resolve 支持）")
				delete(rule, "strategy")
			}
		}
	}
}

// MigrateSingboxLegacyFields removes deprecated inbound fields (sniff,
// sniff_override_destination, sniff_timeout, domain_strategy) that were
// removed in sing-box 1.13.0, and adds equivalent route rule actions.
// https://sing-box.sagernet.org/migration/#migrate-legacy-inbound-fields-to-rule-actions
func MigrateSingboxLegacyFields(fullConfig map[string]interface{}) {
	route, ok := fullConfig["route"].(map[string]interface{})
	if !ok {
		route = map[string]interface{}{}
		fullConfig["route"] = route
	}
	rules, _ := route["rules"].([]interface{})

	// 归一化 route 规则的字段名：前端历史数据写的是 inbound_tag / process，
	// 而 sing-box 的字段是 inbound / process_name —— 未知字段会导致 FATAL。
	normalizeSingboxRouteRuleFields(rules)

	// 归一化 DNS 段：sing-box 1.12～1.14 先后移除了 server.address、server 级
	// strategy/disable_cache、顶层 fakeip/hosts、domain_matcher 等，历史数据必须
	// 转换，否则核心启动即 FATAL。
	migrateSingboxLegacyDNS(fullConfig)

	// Check if any inbound has legacy sniff fields
	needsSniffRule := false

	inbounds, _ := fullConfig["inbounds"].([]interface{})
	for _, raw := range inbounds {
		ib, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if sniff, ok := ib["sniff"].(bool); ok && sniff {
			needsSniffRule = true
			delete(ib, "sniff")
		}
		delete(ib, "sniff_override_destination")
		delete(ib, "sniff_timeout")
		delete(ib, "domain_strategy")

		// Migrate Hysteria2 up/down → up_mbps/down_mbps (sing-box 1.14+)
		if ibType, _ := ib["type"].(string); ibType == "hysteria2" {
			if up, ok := ib["up"].(string); ok {
				ib["up_mbps"] = parseMbpsStr(up)
				delete(ib, "up")
			}
			if down, ok := ib["down"].(string); ok {
				ib["down_mbps"] = parseMbpsStr(down)
				delete(ib, "down")
			}
		}

		// NetworkList: sing-box requires ["tcp","udp"] JSON array or single "tcp"/"udp" string.
		// Frontend stores as comma-separated string (e.g. "tcp,udp") — convert to array.
		// sing-box UnmarshalJSON rejects "tcp,udp" as a single unknown network name.
		if net, ok := ib["network"].(string); ok && net != "" {
			parts := strings.Split(net, ",")
			valid := true
			var nets []string
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p != "tcp" && p != "udp" {
					valid = false
					break
				}
				nets = append(nets, p)
			}
			if valid && len(nets) == 1 {
				ib["network"] = nets[0]
			} else if valid && len(nets) > 1 {
				ib["network"] = nets
			}
		}

		// Clean transport fields: remove fields not valid for the transport type.
		// sing-box is strict — unknown fields cause FATAL errors.
		//   http: host, path, method, headers
		//   ws: path, headers, max_early_data, early_data_header_name
		//   quic: (no extra fields)
		//   grpc: service_name, idle_timeout, permit_without_stream, ping_timeout
		//   httpupgrade: host, path, headers
		if transport, ok := ib["transport"].(map[string]interface{}); ok {
			tpType, _ := transport["type"].(string)
			validFields := map[string]map[string]bool{
				"http":        {"type": true, "host": true, "path": true, "method": true, "headers": true},
				"ws":          {"type": true, "path": true, "headers": true, "max_early_data": true, "early_data_header_name": true},
				"quic":        {"type": true},
				"grpc":        {"type": true, "service_name": true, "idle_timeout": true, "permit_without_stream": true, "ping_timeout": true},
				"httpupgrade": {"type": true, "host": true, "path": true, "headers": true},
			}
			if allowed, ok := validFields[tpType]; ok {
				for k := range transport {
					if !allowed[k] {
						delete(transport, k)
					}
				}
			}
		}

		// Clean inbound TLS: remove "utls" field (outbound-only in sing-box).
		// InboundTLSOptions does not have a UTLS field — including it causes FATAL.
		if tls, ok := ib["tls"].(map[string]interface{}); ok {
			delete(tls, "utls")
		}
	}

	// Migrate outbounds: Hysteria2 up/down → up_mbps/down_mbps
	// Also remove deprecated "dns" outbound (removed in 1.13.0, use hijack-dns rule action)
	outbounds, _ := fullConfig["outbounds"].([]interface{})
	var filteredOutbounds []interface{}
	for _, raw := range outbounds {
		ob, ok := raw.(map[string]interface{})
		if !ok {
			filteredOutbounds = append(filteredOutbounds, raw)
			continue
		}
		if obType, _ := ob["type"].(string); obType == "dns" {
			// Skip dns outbound — it's replaced by hijack-dns route action
			continue
		} else if obType == "hysteria2" {
			if up, ok := ob["up"].(string); ok {
				ob["up_mbps"] = parseMbpsStr(up)
				delete(ob, "up")
			}
			if down, ok := ob["down"].(string); ok {
				ob["down_mbps"] = parseMbpsStr(down)
				delete(ob, "down")
			}
		}
		filteredOutbounds = append(filteredOutbounds, ob)
	}
	fullConfig["outbounds"] = filteredOutbounds

	// Also remove from listen fields at top level (if present)
	delete(fullConfig, "sniff")
	delete(fullConfig, "sniff_override_destination")
	delete(fullConfig, "sniff_timeout")
	delete(fullConfig, "domain_strategy")

	if !needsSniffRule {
		return
	}

	// Check existing rules for sniff/hijack-dns actions
	hasSniffAction := false
	hasDNSHijack := false
	for _, r := range rules {
		if rm, ok := r.(map[string]interface{}); ok {
			if a, _ := rm["action"].(string); a == "sniff" {
				hasSniffAction = true
			}
			if a, _ := rm["action"].(string); a == "hijack-dns" {
				hasDNSHijack = true
			}
		}
	}

	// Prepend sniff rule and DNS hijack rule at the beginning of route rules
	var newRules []interface{}
	if !hasSniffAction {
		newRules = append(newRules, map[string]interface{}{
			"action": "sniff",
		})
	}
	if !hasDNSHijack {
		newRules = append(newRules, map[string]interface{}{
			"protocol": []interface{}{"dns"},
			"action":   "hijack-dns",
		})
	}

	// Prepend new rules to existing rules
	newRules = append(newRules, rules...)
	route["rules"] = newRules
}

// defaultSingboxV2RayAPIListen 是 sing-box v2ray_api 的默认监听地址。
const defaultSingboxV2RayAPIListen = "127.0.0.1:10086"

// defaultSingboxClashAPIListen 是面板读取「实时连接」的 clash_api 地址。
// 9090 已在 nodeserver.reservedPorts 里保留，不会被业务入站占用。
const defaultSingboxClashAPIListen = "127.0.0.1:9090"

// migrateSingboxLegacyDNS 把历史 DNS 配置归一为 sing-box 1.14+ 的格式。
//
// 背景（均以真实二进制 `sing-box check` 验证过）：
//   - dns.servers[].address        —— 1.12 起移除，未知字段直接 FATAL
//   - dns.servers[].strategy       —— server 级已移除（FATAL），提升到顶层 dns.strategy
//   - dns.servers[].disable_cache  —— server 级已移除（FATAL），丢弃
//   - dns.servers[].type ""/"legacy" —— 旧格式已移除（FATAL），按 udp 处理
//   - dns.servers[].type "predefined" —— 已改名 hosts
//   - dns.fakeip（顶层）           —— 1.14 移除（FATAL），转成 type=fakeip 的 server
//   - dns.hosts（顶层）            —— 1.14 移除（FATAL），转成 type=hosts 的 server
//   - dns.domain_matcher           —— 未知字段（FATAL），删除
//   - dns.independent_cache        —— 1.14 起弃用（会打印 ERROR），删除
func migrateSingboxLegacyDNS(fullConfig map[string]interface{}) {
	dns, ok := fullConfig["dns"].(map[string]interface{})
	if !ok || dns == nil {
		// DNS 关闭（面板默认）：必须同时清掉对 DNS server tag 的引用。
		// 否则 sing-box 启动直接 FATAL：
		//   initialize outbound[0]: default domain resolver not found: dns-remote
		stripSingboxDNSReferences(fullConfig)
		return
	}

	servers, _ := dns["servers"].([]interface{})
	legacyStrategy := ""
	hasFakeIP := false

	for _, raw := range servers {
		s, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		// address → server；URL 形式（https://1.1.1.1/dns-query、tls://1.1.1.1:853）拆解
		if _, hasServer := s["server"]; !hasServer {
			if addr, _ := s["address"].(string); addr != "" {
				if scheme, host, port, path, isURL := parseLegacyDNSAddress(addr); isURL {
					switch scheme {
					case "https", "h3", "tls", "tcp", "udp", "quic":
						s["type"] = scheme
					}
					if host != "" {
						s["server"] = host
					}
					if port > 0 {
						s["server_port"] = port
					}
					if path != "" {
						s["path"] = path
					}
				} else {
					s["server"] = addr
				}
			}
		}
		delete(s, "address")

		if st, _ := s["strategy"].(string); st != "" && legacyStrategy == "" {
			legacyStrategy = st
		}
		delete(s, "strategy")
		delete(s, "disable_cache")

		typ, _ := s["type"].(string)
		switch typ {
		case "predefined":
			s["type"] = "hosts"
			typ = "hosts"
		case "", "legacy":
			// 旧格式（无 type / legacy）已移除：能拿到 server 就按 udp，否则丢弃
			if _, hasServer := s["server"]; hasServer {
				s["type"] = "udp"
				typ = "udp"
			}
		}
		switch typ {
		case "fakeip":
			hasFakeIP = true
		}

		// 按类型裁剪不支持的字段（如 hosts 带 server、fakeip 带 detour 都会 FATAL）
		sanitizeSingboxDNSServer(s)
	}

	// 顶层 fakeip → type=fakeip 的 server（追加在末尾，避免成为默认 server；
	// sing-box 明确禁止 fakeip 作为默认 server）
	if fp, ok := dns["fakeip"].(map[string]interface{}); ok && fp != nil {
		if enabled, hasFlag := fp["enabled"].(bool); (!hasFlag || enabled) && !hasFakeIP {
			srv := map[string]interface{}{"type": "fakeip", "tag": "fakeip"}
			if v, _ := fp["inet4_range"].(string); v != "" {
				srv["inet4_range"] = v
			} else {
				srv["inet4_range"] = "198.18.0.0/15"
			}
			if v, _ := fp["inet6_range"].(string); v != "" {
				srv["inet6_range"] = v
			}
			servers = append(servers, srv)
		}
		delete(dns, "fakeip")
	}

	// 顶层 hosts → 合并进已有 type=hosts 的 server（避免丢弃用户记录），否则新建一个
	if hs, ok := dns["hosts"].(map[string]interface{}); ok && hs != nil && len(hs) > 0 {
		merged := false
		for _, raw := range servers {
			s, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			if typ, _ := s["type"].(string); typ != "hosts" {
				continue
			}
			pre, _ := s["predefined"].(map[string]interface{})
			if pre == nil {
				pre = map[string]interface{}{}
			}
			for domain, ip := range hs {
				if _, exists := pre[domain]; !exists {
					pre[domain] = ip
				}
			}
			s["predefined"] = pre
			merged = true
			break
		}
		if !merged {
			servers = append(servers, map[string]interface{}{
				"type":       "hosts",
				"tag":        "hosts",
				"predefined": hs,
			})
		}
		delete(dns, "hosts")
	}

	if len(servers) > 0 {
		// fakeip 不能作为默认 server（sing-box: "default server cannot be fakeip"）：
		// 若它排在首位且 dns.final 未指定，移到末尾。
		if first, _ := servers[0].(map[string]interface{}); first != nil {
			if typ, _ := first["type"].(string); typ == "fakeip" {
				if fin, _ := dns["final"].(string); fin == "" {
					servers = append(servers[1:], servers[0])
				}
			}
		}
		dns["servers"] = servers
	}
	if legacyStrategy != "" {
		if cur, _ := dns["strategy"].(string); cur == "" {
			dns["strategy"] = legacyStrategy
		}
	}
	delete(dns, "domain_matcher")
	delete(dns, "independent_cache")

	// sing-box 1.12+ 要求显式声明“用哪个 DNS server 解析拨号字段”
	// （route.default_domain_resolver / domain_resolver）。缺失时，只要配置同时存在
	// fakeip/hosts 与常规 server，就会命中
	// "missing route.default_domain_resolver or domain_resolver in dial fields"
	// 并在 1.14+ 直接 FATAL（1.15 构建实测）。这里在缺失时自动补一个可用 tag。
	if len(servers) == 0 {
		// DNS 关闭：反过来要清掉所有 DNS server 引用（见 stripSingboxDNSReferences）。
		stripSingboxDNSReferences(fullConfig)
		return
	}
	route, _ := fullConfig["route"].(map[string]interface{})
	if route == nil {
		route = map[string]interface{}{}
		fullConfig["route"] = route
	}
	if cur, _ := route["default_domain_resolver"].(string); cur != "" {
		return
	}
	if tag := pickDefaultDomainResolver(dns, servers); tag != "" {
		route["default_domain_resolver"] = tag
	}
}

// stripSingboxDNSReferences 在 DNS 关闭（无 dns 段 / servers 为空）时清掉所有
// 「引用某个 DNS server tag」的字段。sing-box 对这些引用做严格校验（1.15 实测）：
//   - route.default_domain_resolver → "initialize outbound[0]: default domain resolver not found: <tag>"
//   - outbound/endpoint 的 domain_resolver → "domain resolver not found: <tag>"
//
// 两者都会让核心启动 FATAL。面板默认关闭 DNS，所以必须在渲染前兜底删除，
// 否则用户只要在路由编辑器里留过默认解析器（默认值就是 dns-remote），核心就起不来。
func stripSingboxDNSReferences(fullConfig map[string]interface{}) {
	if fullConfig == nil {
		return
	}
	if route, ok := fullConfig["route"].(map[string]interface{}); ok {
		delete(route, "default_domain_resolver")
		if rules, ok := route["rules"].([]interface{}); ok {
			for _, raw := range rules {
				rule, ok := raw.(map[string]interface{})
				if !ok {
					continue
				}
				delete(rule, "domain_resolver")
				if action, _ := rule["action"].(string); action == "resolve" {
					// 没有 server tag 的 resolve 合法（使用默认解析器）；
					// 但默认解析器此时也不存在，保留 server 会 FATAL。
					delete(rule, "server")
				}
			}
		}
	}
	for _, key := range []string{"outbounds", "endpoints", "inbounds"} {
		items, ok := fullConfig[key].([]interface{})
		if !ok {
			continue
		}
		for _, raw := range items {
			m, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			delete(m, "domain_resolver")
		}
	}
}

// pickDefaultDomainResolver 选一个适合做 route.default_domain_resolver 的 DNS server tag：
// 优先 dns.final 指向的 server，其次第一个可解析的 server（跳过 fakeip）。
func pickDefaultDomainResolver(dns map[string]interface{}, servers []interface{}) string {
	tagOf := func(raw interface{}) (string, string) {
		s, ok := raw.(map[string]interface{})
		if !ok {
			return "", ""
		}
		tag, _ := s["tag"].(string)
		typ, _ := s["type"].(string)
		return tag, typ
	}
	if final, _ := dns["final"].(string); final != "" {
		for _, raw := range servers {
			if tag, typ := tagOf(raw); tag == final && typ != "fakeip" {
				return tag
			}
		}
	}
	for _, raw := range servers {
		if tag, typ := tagOf(raw); tag != "" && typ != "fakeip" {
			return tag
		}
	}
	return ""
}

// singboxDNSServerDialFields 是 DialerOptions 允许的字段（远程/本地类 server 可用）
var singboxDNSServerDialFields = []string{
	"detour", "bind_interface", "inet4_bind_address", "inet6_bind_address",
	"bind_address_no_port", "protect_path", "routing_mark", "reuse_addr", "netns",
	"connect_timeout", "tcp_fast_open", "tcp_multi_path", "disable_tcp_keep_alive",
	"tcp_keep_alive", "tcp_keep_alive_interval", "udp_fragment", "domain_resolver",
	"network_strategy",
}

func withDialFields(base ...string) map[string]bool {
	out := map[string]bool{"type": true, "tag": true}
	for _, f := range base {
		out[f] = true
	}
	for _, f := range singboxDNSServerDialFields {
		out[f] = true
	}
	return out
}

// singboxDNSServerAllowedFields 按 server 类型给出允许字段白名单。
// sing-box 对每个类型都用严格解码，多写一个字段（如给 hosts 写 server、给 fakeip
// 写 detour）都会 FATAL，因此必须按类型裁剪。
func singboxDNSServerAllowedFields(typ string) map[string]bool {
	switch typ {
	case "udp", "tcp":
		return withDialFields("server", "server_port")
	case "tls":
		return withDialFields("server", "server_port", "tls")
	case "https", "h3":
		return withDialFields("server", "server_port", "path", "method", "headers", "tls")
	case "quic":
		return withDialFields("server", "server_port", "tls")
	case "local":
		return withDialFields("prefer_go", "neighbor_domain")
	case "dhcp", "mdns":
		return withDialFields("interface", "prefer_go", "neighbor_domain")
	case "hosts":
		// HostsDNSServerOptions: 只有 path / predefined（无拨号字段）
		return map[string]bool{"type": true, "tag": true, "path": true, "predefined": true}
	case "fakeip":
		// FakeIPDNSServerOptions: 只有 inet4_range / inet6_range
		return map[string]bool{"type": true, "tag": true, "inet4_range": true, "inet6_range": true}
	case "tailscale", "openconnect", "openvpn":
		return map[string]bool{
			"type": true, "tag": true, "endpoint": true,
			"accept_default_resolvers": true, "accept_search_domain": true,
		}
	case "resolved":
		return map[string]bool{
			"type": true, "tag": true, "service": true, "accept_default_resolvers": true,
		}
	default:
		return nil // 未知类型：交给 sing-box 报错，不做裁剪
	}
}

// sanitizeSingboxDNSServer 删除该 server 类型不支持的字段（避免 FATAL）。
func sanitizeSingboxDNSServer(s map[string]interface{}) {
	typ, _ := s["type"].(string)
	allowed := singboxDNSServerAllowedFields(typ)
	if allowed == nil {
		return
	}
	for k := range s {
		if !allowed[k] {
			log.Printf("[coreconfig] DNS server %q (type=%s): 删除该类型不支持的字段 %q", s["tag"], typ, k)
			delete(s, k)
		}
	}
}

// parseLegacyDNSAddress 解析旧版 DNS address 字段：
// "8.8.8.8" 返回 isURL=false；"https://1.1.1.1/dns-query" 返回拆解结果。
func parseLegacyDNSAddress(addr string) (scheme, host string, port int, path string, isURL bool) {
	idx := strings.Index(addr, "://")
	if idx <= 0 {
		return "", "", 0, "", false
	}
	scheme = strings.ToLower(addr[:idx])
	rest := addr[idx+3:]
	if i := strings.Index(rest, "/"); i >= 0 {
		path = rest[i:]
		rest = rest[:i]
	}
	host = rest
	if i := strings.LastIndex(rest, ":"); i > 0 {
		if p, err := strconv.Atoi(rest[i+1:]); err == nil {
			host = rest[:i]
			port = p
		}
	}
	return scheme, host, port, path, true
}

// EnsureSingboxV2RayAPI 确保 experimental.v2ray_api 存在并启用流量统计。
//
// 面板统一使用 v2ray_api 作为 sing-box 的统计通道，理由：
//   - 它与 xray 的 StatsService 协议同名，可直接复用现有 gRPC 客户端与解析逻辑
//     （trafficsync → coredata.XrayClient.RawStats → ParseStatsResponse）；
//   - 提供 user>>>name>>>traffic>>>uplink/downlink 计数，且支持 reset_ 原子取增量；
//   - clash_api 的 /connections 不暴露 user 字段，无法按订阅用户出账。
//
// 两个前置条件（否则统计拿不到数据）：
//  1. 节点二进制必须带 with_v2ray_api —— 官方 release 不含该 tag，缺失时核心启动即
//     FATAL（create v2ray-server: v2ray api is not included in this build），
//     因此节点要用 qist/singbox-binaries 的自建产物；
//  2. stats.users / stats.inbounds 是白名单（见 PopulateSingboxStatsTargets），
//     没列进去的标签/用户不会产生计数器。
//
// 本函数不再自动创建 clash_api（默认不配置）。若用户显式配置了 clash_api 且与
// v2ray_api 抢同一端口，则自动为其换到备用端口，避免两个监听互相冲突。
//
// https://sing-box.sagernet.org/configuration/experimental/v2ray-api/
func EnsureSingboxV2RayAPI(fullConfig map[string]interface{}) {
	exp, ok := fullConfig["experimental"].(map[string]interface{})
	if !ok || exp == nil {
		exp = map[string]interface{}{}
		fullConfig["experimental"] = exp
	}

	v2api, ok := exp["v2ray_api"].(map[string]interface{})
	if !ok || v2api == nil {
		v2api = map[string]interface{}{}
		exp["v2ray_api"] = v2api
	}
	listen, _ := v2api["listen"].(string)
	if listen == "" {
		listen = defaultSingboxV2RayAPIListen
	}
	// 端口被业务入站占用时自动避让：核心会以
	// `start service: post-start v2ray server: listen tcp 127.0.0.1:10086: bind:
	// address already in use` 直接 FATAL（192.168.2.175 真实事故：xray 的
	// inbound-vless-10086 监听 0.0.0.0:10086）。
	listen = avoidInboundPortCollision(fullConfig, listen)
	v2api["listen"] = listen
	stats, ok := v2api["stats"].(map[string]interface{})
	if !ok || stats == nil {
		stats = map[string]interface{}{}
		v2api["stats"] = stats
	}
	stats["enabled"] = true

	// clash_api 是可选的（默认不配置）。仅在用户显式配置且端口与 v2ray_api 冲突时避让。
	if clashAPI, ok := exp["clash_api"].(map[string]interface{}); ok && clashAPI != nil {
		if ctrl, _ := clashAPI["external_controller"].(string); ctrl != "" && ctrl == listen {
			clashAPI["external_controller"] = defaultSingboxClashAPIListen
			log.Printf("[PrepareFullConfig] clash_api 与 v2ray_api 端口冲突(%s)，已改为 %s", listen, defaultSingboxClashAPIListen)
		}
	}
}

// internalPortUsedByInbound 报告端口是否已被某个业务入站占用。
// xray 入站用 "port"、sing-box 入站用 "listen_port"，两者都看。
func internalPortUsedByInbound(fullConfig map[string]interface{}, port int) bool {
	if port <= 0 {
		return false
	}
	inbounds, _ := fullConfig["inbounds"].([]interface{})
	for _, raw := range inbounds {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		for _, key := range []string{"port", "listen_port"} {
			if jsonPortValue(m[key]) == port {
				return true
			}
		}
	}
	return false
}

// jsonPortValue 兼容配置里的数字形态（float64 / int / json.Number / 字符串）。
func jsonPortValue(v interface{}) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	case string:
		if p, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return p
		}
	}
	return 0
}

// pickInternalPort 选一个不与业务入站冲突的内部端口（stats API 用）。
// 起点 preferred，被占用则依次 +1，最多尝试 50 个。
func pickInternalPort(fullConfig map[string]interface{}, preferred int) int {
	if !internalPortUsedByInbound(fullConfig, preferred) {
		return preferred
	}
	for p := preferred + 1; p < preferred+50; p++ {
		if !internalPortUsedByInbound(fullConfig, p) {
			return p
		}
	}
	return preferred
}

// avoidInboundPortCollision 对 "host:port" 形式的内部监听地址做端口避让，
// 主机部分保持不变（127.0.0.1 / ::1 等）。端口没冲突或地址解析失败时原样返回。
func avoidInboundPortCollision(fullConfig map[string]interface{}, listen string) string {
	host, port := splitListenPort(listen)
	if port <= 0 || !internalPortUsedByInbound(fullConfig, port) {
		return listen
	}
	free := pickInternalPort(fullConfig, port)
	if free == port {
		return listen
	}
	newListen := host + ":" + strconv.Itoa(free)
	log.Printf("[PrepareFullConfig] stats API 端口 %d 已被入站占用，已改为 %s", port, newListen)
	return newListen
}

// splitListenPort 从 "host:port" 取出主机和端口；"[::1]:10086" 也支持。
func splitListenPort(addr string) (string, int) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", 0
	}
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return "", 0
	}
	p, err := strconv.Atoi(strings.TrimSpace(addr[i+1:]))
	if err != nil || p <= 0 || p > 65535 {
		return "", 0
	}
	return addr[:i], p
}

// EnsureSingboxClashAPI 已移除：clash_api 属于可选实验性配置，只在用户显式
// 开启时保留，不再由面板自动注入（否则用户关闭后配置里仍会出现 127.0.0.1:9090）。
//
// 与 v2ray_api 抢同一端口时的避让逻辑仍保留在 EnsureSingboxV2RayAPI 中。

// PopulateSingboxStatsTargets 自动填充 v2ray_api.stats 的白名单。
//
// 这是 sing-box 与 xray 最大的差异点：xray 用 policy.levels.0.statsUserUplink/
// statsUserDownlink 统一开启 per-user 统计，而 sing-box 的 stats 是**显式白名单** ——
// 只有当 inbound tag / outbound tag / 用户名出现在 stats.inbounds / stats.outbounds /
// stats.users 中，才会创建对应计数器（见 sing-box experimental/v2rayapi/stats.go 的
// RoutedConnection：未命中白名单直接 return，不计数）。
//
// 因此这里必须把配置中所有用户补进 stats.users，否则面板拿不到 user>>> 计数，
// sing-box 节点的按用户计费会恒为 0（v2ray_api 白装了）。
// 同时补齐 inbounds/outbounds 维度：入站全部纳入（含 tun/tproxy 等网关场景），
// 出站排除 direct/block/dns/selector/urltest 这类非代理出站。
//
// 合并策略：保留用户已有配置并追加缺失项，不覆盖已有值。
func PopulateSingboxStatsTargets(fullConfig map[string]interface{}) {
	var inboundTags []string
	var userNames []string
	if inbounds, ok := fullConfig["inbounds"].([]interface{}); ok {
		for _, ib := range inbounds {
			m, ok := ib.(map[string]interface{})
			if !ok {
				continue
			}
			if tag, _ := m["tag"].(string); tag != "" {
				inboundTags = append(inboundTags, tag)
			}
			// 用户名字段：vless/vmess/trojan/ss/hysteria2/tuic/anytls/snell 等用 users[].name，
			// socks/http/mixed 用 users[].username。
			users, _ := m["users"].([]interface{})
			for _, u := range users {
				um, ok := u.(map[string]interface{})
				if !ok {
					continue
				}
				if n, _ := um["name"].(string); n != "" {
					userNames = append(userNames, n)
				}
				if n, _ := um["username"].(string); n != "" {
					userNames = append(userNames, n)
				}
			}
		}
	}

	// Collect all outbound tags (only proxy outbounds, not direct/block/dns)
	var outboundTags []string
	if outbounds, ok := fullConfig["outbounds"].([]interface{}); ok {
		for _, ob := range outbounds {
			if m, ok := ob.(map[string]interface{}); ok {
				tag, _ := m["tag"].(string)
				if tag == "" {
					continue
				}
				switch m["type"] {
				case "direct", "block", "dns", "selector", "urltest":
					continue
				}
				outboundTags = append(outboundTags, tag)
			}
		}
	}

	// Merge into stats section
	exp, ok := fullConfig["experimental"].(map[string]interface{})
	if !ok {
		return
	}
	v2api, ok := exp["v2ray_api"].(map[string]interface{})
	if !ok {
		return
	}
	stats, ok := v2api["stats"].(map[string]interface{})
	if !ok {
		return
	}

	mergeStatsList(stats, "inbounds", inboundTags)
	mergeStatsList(stats, "outbounds", outboundTags)
	mergeStatsList(stats, "users", userNames)
}

// mergeStatsList 把 targets 合并进 stats[key]（保留已有值并追加缺失项）。
func mergeStatsList(stats map[string]interface{}, key string, targets []string) {
	if len(targets) == 0 {
		return
	}
	merged := mergeUnique(toStringSlice(stats[key]), targets)
	if len(merged) > 0 {
		stats[key] = merged
	}
}

// toStringSlice converts an interface{} to []string.
func toStringSlice(v interface{}) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []interface{}:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

// mergeUnique merges two string slices, skipping duplicates.
func mergeUnique(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	result := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if !seen[s] {
			seen[s] = true
			result = append(result, s)
		}
	}
	for _, s := range b {
		if !seen[s] {
			seen[s] = true
			result = append(result, s)
		}
	}
	return result
}

// ---------------------------------------------------------------------------
// ChainLink sing-box format converters
// ---------------------------------------------------------------------------

// convertChainOutboundsToSingbox converts xray-format chain outbounds
// (generated by ChainLinkGenerator) to sing-box format.
//
// xray format:
//
//	{"tag":"chain-1-2", "protocol":"vless",
//	 "settings":{"vnext":[{"address":"1.2.3.4","port":443,
//	 "users":[{"id":"uuid","email":"chain-relay","encryption":"none"}]}]},
//	 "streamSettings":{"network":"tcp","security":"none"}}
//
// sing-box format:
//
//	{"tag":"chain-1-2", "type":"vless",
//	 "server":"1.2.3.4", "server_port":443,
//	 "uuid":"uuid"}
//
// isZeroPort 判断端口值是否为 0/缺失（这类值不能写进 sing-box 的 server_port：
// 写 0 能过 `check`，但运行期连不上 ✗）。
func isZeroPort(v interface{}) bool {
	switch n := v.(type) {
	case int:
		return n == 0
	case int64:
		return n == 0
	case float64:
		return n == 0
	case nil:
		return true
	}
	return false
}

func convertChainOutboundsToSingbox(outbounds []interface{}) []interface{} {
	result := make([]interface{}, 0, len(outbounds))
	for _, ob := range outbounds {
		m, ok := ob.(map[string]interface{})
		if !ok {
			result = append(result, ob) // pass through if not a map
			continue
		}
		protocol, _ := m["protocol"].(string)
		tag, _ := m["tag"].(string)
		settings, _ := m["settings"].(map[string]interface{})

		sb := map[string]interface{}{
			"tag":  tag,
			"type": protocol,
		}

		// Extract server/port/uuid/password from xray settings
		switch protocol {
		case "vless", "vmess":
			if vnext, ok := settings["vnext"].([]interface{}); ok && len(vnext) > 0 {
				if first, ok := vnext[0].(map[string]interface{}); ok {
					sb["server"] = first["address"]
					sb["server_port"] = first["port"]
					if users, ok := first["users"].([]interface{}); ok && len(users) > 0 {
						if user, ok := users[0].(map[string]interface{}); ok {
							sb["uuid"] = user["id"]
							// vless 的 flow（xtls-rprx-vision）必须带进 sing-box 出站 ✗ ——
							// 面板默认给 vless 用户写 vision，出口按 vision 握手；出站缺 flow
							// 时 `sing-box check` 不报错、运行期却永远连不上（静默失效）。
							if v, ok := user["flow"].(string); ok && v != "" {
								sb["flow"] = v
							}
							if protocol == "vmess" {
								// ⚠ VMess 的 `security: auto` 在 sing-box 上会选到服务端不接受的
								// 加密方式：握手能完成，但请求一发出对端就断开（实测 curl 35）。
								// Xray 在 amd64 上 auto = aes-128-gcm，服务端按这个工作 →
								// 转换时显式落成 aes-128-gcm；用户显式配置的值原样保留。
								sec, _ := user["security"].(string)
								if sec == "" || strings.EqualFold(sec, "auto") {
									sec = "aes-128-gcm"
								}
								sb["security"] = sec
								switch v := user["alterId"].(type) {
								case float64:
									sb["alter_id"] = int(v)
								case int:
									sb["alter_id"] = v
								}
							}
						}
					}
				}
			}
		case "trojan":
			if servers, ok := settings["servers"].([]interface{}); ok && len(servers) > 0 {
				if first, ok := servers[0].(map[string]interface{}); ok {
					sb["server"] = first["address"]
					sb["server_port"] = first["port"]
					sb["password"] = first["password"]
				}
			}
		case "shadowsocks":
			if servers, ok := settings["servers"].([]interface{}); ok && len(servers) > 0 {
				if first, ok := servers[0].(map[string]interface{}); ok {
					sb["server"] = first["address"]
					sb["server_port"] = first["port"]
					sb["password"] = first["password"]
					sb["method"] = first["method"]
				}
			}
		case "hysteria2":
			// 链式中间形状：settings.servers[0] = {address, port, password, obfs?, serverPorts?}
			// （由 agent.buildOutboundFromExitInbound 针对"出口已有 hy2 入站"生成；
			//   外部 hy2 节点则由 agent.buildExternalOutbound 生成）
			if servers, ok := settings["servers"].([]interface{}); ok && len(servers) > 0 {
				if first, ok := servers[0].(map[string]interface{}); ok {
					sb["server"] = first["address"]
					// 端口：`serverPorts`（端口跳跃）优先 —— 此时**不要**再写 server_port ✗：
					// mihomo 的 port 常为 0，写 `server_port: 0` 不会被 `sing-box check` 拦下
					// （core 不校验端口范围 ✗），但运行期连不上 —— 正是"静默失效"✗。
					if ports, ok := first["serverPorts"].([]interface{}); ok && len(ports) > 0 {
						sb["server_ports"] = ports
					} else if v, ok := first["port"]; ok && !isZeroPort(v) {
						sb["server_port"] = v
					}
					sb["password"] = first["password"]
					if obfs, ok := first["obfs"].(map[string]interface{}); ok && len(obfs) > 0 {
						sb["obfs"] = obfs
					}
				}
			}
		default:
			// Fall back: try vnext format
			if vnext, ok := settings["vnext"].([]interface{}); ok && len(vnext) > 0 {
				if first, ok := vnext[0].(map[string]interface{}); ok {
					sb["server"] = first["address"]
					sb["server_port"] = first["port"]
					if users, ok := first["users"].([]interface{}); ok && len(users) > 0 {
						if user, ok := users[0].(map[string]interface{}); ok {
							sb["uuid"] = user["id"]
						}
					}
				}
			}
		}

		// Convert streamSettings to transport + tls
		if ss, ok := m["streamSettings"].(map[string]interface{}); ok {
			network := domain.StreamTransport(ss)
			security, _ := ss["security"].(string)
			// ⚠ 传输名**不能直接透传** ✗：`raw` 是 xray 对 TCP 的新叫法，sing-box 里没有这个类型，
			// 透传会导致核心拒绝启动：
			//   FATAL decode config at runtime/singbox.jsonc: outbounds[N].transport: unknown transport type: raw
			// （真机 E2E 撞到：面板给 xray 入站默认写 network=raw，而 sing-box 入口链到这种出口就会炸 ✗）
			// → TCP 在 sing-box 里就是"没有 transport"，不写这个字段；其余按 sing-box 的类型名映射。
			switch network {
			case "", "tcp", "raw":
				// 不写 transport（即 TCP）
			case "splithttp", "xhttp":
				// xray 的 xhttp 在 sing-box 里没有对应传输 ✗ —— 不生成非法字段，交由上层核心能力矩阵拦截
			default:
				transport := map[string]interface{}{"type": network}
				// ⚠ 传输细节在 xray 里是**嵌套**的 ✗，顶层通常没有：
				//   ws          → wsSettings.path / wsSettings.headers.Host
				//   grpc        → grpcSettings.serviceName
				//   httpupgrade → httpupgradeSettings.path
				// 旧实现只读顶层 `ss["path"]` / `ss["serviceName"]` ✗ → ws 的 path、gRPC 的
				// serviceName 会被**静默丢掉** ✗：gRPC 对不上服务名、ws 落到默认路径 → 连不上，
				// 而 `sing-box check` 照样通过（这两个字段都可选）✗。真机撞到 ✓。
				// → 先读嵌套、再回落到顶层（顶层是少数派生路径写的，保持兼容）。
				path := ""
				if ws, ok := ss["wsSettings"].(map[string]interface{}); ok {
					if v, ok := ws["path"].(string); ok {
						path = v
					}
				}
				if path == "" {
					if hu, ok := ss["httpupgradeSettings"].(map[string]interface{}); ok {
						if v, ok := hu["path"].(string); ok {
							path = v
						}
					}
				}
				if path == "" {
					if hs, ok := ss["httpSettings"].(map[string]interface{}); ok {
						if v, ok := hs["path"].(string); ok {
							path = v
						}
					}
				}
				if path == "" {
					if v, ok := ss["path"].(string); ok {
						path = v
					}
				}
				// sing-box 的 ws 不支持 Xray 的 `?ed=NNNN` 路径写法：它会把整段
				// `/apps?ed=2560` 当成真实路径 → 服务端返回 404（实测）。
				// 必须拆成 `path=/apps` + `max_early_data` / `early_data_header_name`。
				if network == "ws" {
					if idx := strings.Index(path, "?ed="); idx >= 0 {
						ed := path[idx+4:]
						if amp := strings.Index(ed, "&"); amp >= 0 {
							ed = ed[:amp]
						}
						if n, err := strconv.Atoi(strings.TrimSpace(ed)); err == nil && n > 0 {
							transport["max_early_data"] = n
							transport["early_data_header_name"] = "Sec-WebSocket-Protocol"
						}
						path = path[:idx]
					}
					if ws, ok := ss["wsSettings"].(map[string]interface{}); ok {
						switch v := ws["maxEarlyData"].(type) {
						case int:
							if v > 0 {
								transport["max_early_data"] = v
							}
						case float64:
							if v > 0 {
								transport["max_early_data"] = int(v)
							}
						}
						if v, ok := ws["earlyDataHeaderName"].(string); ok && v != "" {
							transport["early_data_header_name"] = v
						}
					}
				}
				if path != "" {
					transport["path"] = path
				}
				sn := ""
				if grpc, ok := ss["grpcSettings"].(map[string]interface{}); ok {
					if v, ok := grpc["serviceName"].(string); ok {
						sn = v
					}
				}
				if sn == "" {
					if v, ok := ss["serviceName"].(string); ok {
						sn = v
					}
				}
				if sn != "" {
					transport["service_name"] = sn
				}
				// ws 的 Host：xray 放在 wsSettings.headers.Host。
				// ⚠ sing-box 的 ws transport **没有 `host` 字段** ✗（实测：写顶层 host →
				//   `FATAL decode config: outbounds[N].transport.host: json: unknown field "host"`，
				//   节点直接起不来）→ 必须写进 `headers.Host` ✓（已用真实核心验证）。
				if ws, ok := ss["wsSettings"].(map[string]interface{}); ok {
					if hdrs, ok := ws["headers"].(map[string]interface{}); ok {
						if h, ok := hdrs["Host"].(string); ok && h != "" {
							transport["headers"] = map[string]interface{}{"Host": h}
						}
					}
				}
				// httpupgrade：sing-box 的 httpupgrade transport **有** `host` 字段（与 ws 不同）。
				if network == "httpupgrade" {
					if hu, ok := ss["httpupgradeSettings"].(map[string]interface{}); ok {
						if h, ok := hu["host"].(string); ok && h != "" {
							transport["host"] = h
						}
						if hdrs, ok := hu["headers"].(map[string]interface{}); ok && len(hdrs) > 0 {
							transport["headers"] = hdrs
						}
					}
				}
				// http：host 是**数组**、另有 method（sing-box http transport）。
				if network == "http" {
					if hs, ok := ss["httpSettings"].(map[string]interface{}); ok {
						if host := hs["host"]; host != nil {
							transport["host"] = host
						}
						if m, ok := hs["method"].(string); ok && m != "" {
							transport["method"] = m
						}
					}
				}
				sb["transport"] = transport
			}
			if security == "tls" || security == "reality" {
				tls := map[string]interface{}{"enabled": true}
				// SNI：reality 场景 xray 把它放在 realitySettings.serverName（顶层 serverName 常为空），
				// 所以先取 realitySettings 再回落到顶层，否则收不到正确 SNI（核心不会报错，
				// 只会拿服务器地址当 SNI → 连不上真实站点）。
				// SNI 可能出现在三处：streamSettings.serverName（老路径）/ tlsSettings.serverName
				// （agent 从真实入站派生时写的）/ realitySettings.serverName（reality 入站）。
				var sni string
				ts, _ := ss["tlsSettings"].(map[string]interface{})
				if v, ok := ss["serverName"].(string); ok && v != "" {
					sni = v
				}
				if sni == "" && ts != nil {
					if v, ok := ts["serverName"].(string); ok && v != "" {
						sni = v
					}
				}
				if r, ok := ss["realitySettings"].(map[string]interface{}); ok {
					if v, ok := r["serverName"].(string); ok && v != "" {
						sni = v
					}
				}
				if sni != "" {
					tls["server_name"] = sni
				}
				// 证书校验：外部节点可能开了 skip-cert-verify（自签证书），
				// 中间形状写在顶层或 tlsSettings（agent 派生时两边都可能）。
				if v, ok := ss["allowInsecure"].(bool); ok && v {
					tls["insecure"] = true
				} else if ts != nil {
					if v, ok := ts["allowInsecure"].(bool); ok && v {
						tls["insecure"] = true
					}
				}
				fp := ""
				if v, ok := ss["fingerprint"].(string); ok {
					fp = v
				}
				if fp == "" && ts != nil {
					if v, ok := ts["fingerprint"].(string); ok {
						fp = v
					}
				}
				if fp != "" {
					tls["utls"] = map[string]interface{}{"enabled": true, "fingerprint": fp}
				}
				// alpn：顶层优先，其次 tlsSettings（agent 派生时写在顶层，这里都兼容）
				if alpn, ok := ss["alpn"].([]interface{}); ok && len(alpn) > 0 {
					tls["alpn"] = alpn
				} else if ts != nil {
					if alpn, ok := ts["alpn"].([]interface{}); ok && len(alpn) > 0 {
						tls["alpn"] = alpn
					}
				}
				if security == "reality" {
					reality := map[string]interface{}{"enabled": true}
					if r, ok := ss["realitySettings"].(map[string]interface{}); ok {
						if v, ok := r["publicKey"].(string); ok && v != "" {
							reality["public_key"] = v
						}
						if v, ok := r["shortId"].(string); ok && v != "" {
							reality["short_id"] = v
						}
						if v, ok := r["fingerprint"].(string); ok && v != "" {
							tls["utls"] = map[string]interface{}{"enabled": true, "fingerprint": v}
						}
					}
					tls["reality"] = reality
					// reality 客户端**必须**有 uTLS（实测：uTLS is required by reality client）
					if _, ok := tls["utls"]; !ok {
						tls["utls"] = map[string]interface{}{"enabled": true, "fingerprint": "chrome"}
					}
				}
				sb["tls"] = tls
			}
		}

		normalizeSingboxGecko(sb)
		result = append(result, sb)
	}
	return result
}

// convertChainRulesToSingbox converts xray-format routing rules to sing-box format.
//
// xray:  {"type":"field", "inboundTag":["in-1"], "outboundTag":"chain-1-2"}
// sing-box: {"inbound":["in-1"], "outbound":"chain-1-2"}
//
// balancerTag 规则（多出口）在 sing-box 里改指向 urltest outbound：
// balancerTagMap 由 convertChainBalancersToSingbox 生成（balancerTag → urltest 标签）。
// 若某个 balancer 没有解析出任何成员（map 里没有它），该规则会被丢弃并打日志 ——
// 丢弃会导致入口流量落到 route.final，因此这种情况需要在日志里可见。
func convertChainRulesToSingbox(rules []interface{}, balancerTagMap map[string]string) []interface{} {
	result := make([]interface{}, 0, len(rules))
	for _, r := range rules {
		m, ok := r.(map[string]interface{})
		if !ok {
			continue
		}
		sb := map[string]interface{}{}
		if inTag, ok := m["inboundTag"].([]interface{}); ok {
			tags := make([]string, 0, len(inTag))
			for _, t := range inTag {
				if s, ok := t.(string); ok {
					tags = append(tags, s)
				}
			}
			if len(tags) > 0 {
				sb["inbound"] = tags
			}
		}
		// 出口：优先 outboundTag；多出口时用 balancerTag 映射出的 urltest 标签
		outTag, _ := m["outboundTag"].(string)
		if outTag == "" {
			if balTag, _ := m["balancerTag"].(string); balTag != "" {
				mapped, exists := balancerTagMap[balTag]
				if !exists {
					log.Printf("[PrepareFullConfig] sing-box: balancer %q 没有可用出口成员，规则被跳过（入口流量将落到 route.final）", balTag)
					continue
				}
				outTag = mapped
			}
		}
		if outTag != "" {
			sb["outbound"] = outTag
		}
		if len(sb) > 0 {
			result = append(result, sb)
		}
	}
	return result
}

// convertChainBalancersToSingbox 把 xray 的 routing.balancers[] 转成 sing-box 的
// urltest outbound（设计文档 §11.1：Balancer → outbounds[].type:"selector"/"urltest"）。
//
// xray 的 balancer 用 selector（子串/正则匹配出站 tag）选定成员，而 sing-box 的
// urltest 需要显式 outbounds 列表，因此这里用 selector 去匹配本次生成的链路出站 tag 集合。
//
// 返回：urltest outbounds + balancerTag → urltest tag 的映射（供路由规则改写）。
func convertChainBalancersToSingbox(balancers []interface{}, chainOutbounds []interface{}) ([]interface{}, map[string]string) {
	outbounds := make([]interface{}, 0, len(balancers))
	tagMap := make(map[string]string, len(balancers))

	// 本次入口生成的链路出站 tag 集合（成员只能从这里面选）
	chainTags := make([]string, 0, len(chainOutbounds))
	for _, raw := range chainOutbounds {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if tag, _ := m["tag"].(string); tag != "" {
			chainTags = append(chainTags, tag)
		}
	}

	for _, raw := range balancers {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		tag, _ := m["tag"].(string)
		if tag == "" {
			continue
		}
		var patterns []string
		if sel, ok := m["selector"].([]interface{}); ok {
			for _, s := range sel {
				if str, ok := s.(string); ok && str != "" {
					patterns = append(patterns, str)
				}
			}
		}
		members := make([]string, 0, len(chainTags))
		seen := map[string]bool{}
		for _, ct := range chainTags {
			if seen[ct] {
				continue
			}
			for _, p := range patterns {
				if strings.Contains(ct, p) {
					members = append(members, ct)
					seen[ct] = true
					break
				}
			}
		}
		if len(members) == 0 {
			log.Printf("[PrepareFullConfig] sing-box: balancer %q 的 selector %v 未匹配到任何链路出站", tag, patterns)
			continue
		}
		outbounds = append(outbounds, map[string]interface{}{
			"type":         "urltest",
			"tag":          tag,
			"outbounds":    members,
			"url":          "https://www.gstatic.com/generate_204",
			"interval":     "3m",
			"tolerance":    50,
			"idle_timeout": "30m",
		})
		tagMap[tag] = tag
	}
	return outbounds, tagMap
}
