package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"

	"corefusion/internal/model/entity"
	"corefusion/internal/store/repository"
)

// ChainLinkGenerator generates core configuration snippets for chain proxy
// nodes based on chain_links records. It replaces the legacy ChainConfigGenerator
// which relied on node_type=chain_entry/chain_exit and the chain_config JSON column.
//
// The new model decouples chain proxy roles from node types:
// - Any server with chain_links records is an "entry" (its outbound goes to the exit).
// - 出口 = 该节点上被 chain_links.exit_inbound_id 引用的**已有入站**（v2.0 起；旧模式已移除）。
// - A server can be both entry and exit simultaneously.
type ChainLinkGenerator struct {
	linkRepo    *repository.ChainLinkRepository
	serverRepo  *repository.NodeServerRepository
	extNodeRepo *repository.ExternalNodeRepository
	// inboundRepo：用于"链式出口 = 出口节点已有的入站"这条路径（读取该入站的真实
	// 协议/端口/传输/安全层/凭据，构造入口侧出站）。由 router 注入，可为 nil（老路径不受影响）。
	inboundRepo *repository.InboundConfigRepository
	// extServerRepo：外部出口引用的是 **external_node_servers.id**（外部节点"注册"成的虚拟节点，
	// 见设计文档 §3.3），协议/地址/凭据在它关联的 `external_nodes` 记录里 → 需要由它跳一跳。
	// 由 router 注入；为 nil 时退化为"把 ExitExternalID 直接当 external_nodes.id"（兼容旧数据）。
	extServerRepo *repository.ExternalNodeServerRepository
}

// SetInboundRepo 注入入站配置仓库（链式出口支持"选现有入站"必需）。
func (g *ChainLinkGenerator) SetInboundRepo(repo *repository.InboundConfigRepository) {
	g.inboundRepo = repo
}

// SetExtServerRepo 注入"外部节点注册表"仓库（external_node_servers）。
func (g *ChainLinkGenerator) SetExtServerRepo(repo *repository.ExternalNodeServerRepository) {
	g.extServerRepo = repo
}

// —— 链式出口的**协议白名单（按入口核心分开）** ——
//
// 实测依据（`xray run -test` / `sing-box check`）：
//   - xray **没有** hysteria2 出站 → `unknown config id: hysteria2` ✗
//   - sing-box 支持 hysteria2 出站 ✓，但**必须带 tls**（缺了 `FATAL TLS required`），
//     配 reality 时还必须带 uTLS（缺了 `FATAL uTLS is required by reality client`）
//
// 所以"出口入站能用什么协议"由**入口核心**决定：入口是 xray 就不能选 hy2 出口。
// 其余协议（tuic / anytls / snell / naive / socks / http / wireguard …）两边都还没实现，一律不允许
// （选了会生成核心不认的出站 → 节点起不来）。
var chainCoreProtocols = map[string][]string{
	"xray":    {"vless", "vmess", "trojan", "shadowsocks"},
	"singbox": {"vless", "vmess", "trojan", "shadowsocks", "hysteria2"},
}

func normalizeChainCore(coreType string) string {
	c := strings.ToLower(strings.TrimSpace(coreType))
	if c == "sing-box" || c == "sing_box" {
		c = "singbox"
	}
	if c == "" {
		c = "xray"
	}
	return c
}

// ChainSupportedProtocols 返回**指定入口核心**能作为链式出口的协议列表。
func ChainSupportedProtocols(coreType string) []string {
	list, ok := chainCoreProtocols[normalizeChainCore(coreType)]
	if !ok {
		return []string{}
	}
	return append([]string(nil), list...)
}

// ChainSupportedProtocol 判断某协议能否作为**该入口核心**的链式出口。
func ChainSupportedProtocol(coreType, protocol string) bool {
	for _, p := range ChainSupportedProtocols(coreType) {
		if strings.EqualFold(p, protocol) {
			return true
		}
	}
	return false
}

// NewChainLinkGenerator creates a new ChainLinkGenerator.
func NewChainLinkGenerator(
	linkRepo *repository.ChainLinkRepository,
	serverRepo *repository.NodeServerRepository,
	extNodeRepo *repository.ExternalNodeRepository,
) *ChainLinkGenerator {
	return &ChainLinkGenerator{
		linkRepo:    linkRepo,
		serverRepo:  serverRepo,
		extNodeRepo: extNodeRepo,
	}
}

// generateEntryOutboundsTyped generates chain proxy outbounds and routing rules
// for an entry server based on its chain_links. Each active link becomes an xray outbound
// pointing to the exit target (cluster server or external node).
// Returns typed results; use GenerateEntryOutbounds / GenerateEntryBalancers for the interface methods.
//
// Multi-exit support (see design doc §6.5 / §6.6): links are grouped by
// EntryInboundID. Within a group:
//   - a single exit  → one field rule (inboundTag → chain-* outboundTag)
//   - multiple exits → one balancer + observatory (leastPing; 真正的自动故障转移)
//
// 不再按 priority 生成多条同 inboundTag 的规则：xray/sing-box 都是首条命中即终止，
// 那样只有第一条生效，主出口挂掉也永远不会切到备用。
func (g *ChainLinkGenerator) generateEntryOutboundsTyped(ctx context.Context, serverID int64, coreType string) ([]ChainEntryOutbound, []ChainRoutingRule, []ChainBalancer, *ChainObservatory, error) {
	links, err := g.linkRepo.ListByEntry(ctx, serverID, 0)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("list chain links: %w", err)
	}
	links = g.filterLinksByEntryCore(ctx, links, coreType)
	if len(links) == 0 {
		return nil, nil, nil, nil, nil
	}

	// 入口节点（用于决策点 ①：出口地址内网/公网智能选择，见设计文档 §6.1.1）
	entry, err := g.serverRepo.GetByID(ctx, serverID)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("entry server %d not found: %w", serverID, err)
	}

	var outbounds []ChainEntryOutbound
	var routingRules []ChainRoutingRule
	var balancers []ChainBalancer
	var observatory *ChainObservatory

	// 按 EntryInboundID 分组（同一入口可关联多个出口，见 §6.5）
	groups := make(map[int64][]entity.ChainLink)
	order := make([]int64, 0)
	for _, link := range links {
		if !link.Enabled {
			continue
		}
		if _, ok := groups[link.EntryInboundID]; !ok {
			order = append(order, link.EntryInboundID)
		}
		groups[link.EntryInboundID] = append(groups[link.EntryInboundID], link)
	}

	for _, inID := range order {
		groupLinks := groups[inID]
		// 路由规则的 inboundTag 必须**等于入口入站在运行时配置里的真实 tag**。
		// 此前写死 `in-<DB id>`，而面板下发的入站 tag 是入库时的 cfg.Tag
		// （如 `inbound-vless-51697`）→ 规则永远匹配不到任何入站 → 入口流量落到
		// route.final / 首个出站 → **链式代理对 xray 与 sing-box 都静默失效**
		// （`check` / `run -test` 都不报错，只有比对出口时才发现）。
		inboundTag := g.entryInboundTag(ctx, inID)
		if inboundTag == "" {
			inboundTag = fmt.Sprintf("in-%d", inID)
		}

		// 先为每个出口生成 outbound。只有**成功生成**的出口才允许进入路由/负载均衡：
		// 之前构建失败只 `continue`，但后面仍按 groupLinks 生成规则 → 规则指向不存在的
		// outbound tag，xray/sing-box 会在启动校验时报错（节点起不来）。
		type builtExit struct {
			link entity.ChainLink
			tag  string
		}
		built := make([]builtExit, 0, len(groupLinks))
		for _, link := range groupLinks {
			var outbound ChainEntryOutbound
			var berr error
			if link.IsExitExternal() {
				outbound, berr = g.buildExternalOutbound(ctx, link)
			} else if link.IsExitServer() {
				outbound, berr = g.buildServerOutbound(ctx, link, entry)
			} else {
				log.Printf("[ChainLink] link %d has no valid exit target (server_id=0, external_id=0)", link.ID)
				continue
			}
			if berr != nil {
				log.Printf("[ChainLink] link %d: %v", link.ID, berr)
				continue
			}
			tag := link.ExitTag
			if tag == "" {
				tag = g.exitTagFor(link)
			}
			// 以这里算出的 tag 为准，避免 build* 内部回退值与路由/balancer 不一致。
			outbound.Tag = tag
			outbounds = append(outbounds, outbound)
			built = append(built, builtExit{link: link, tag: tag})
		}
		if len(built) == 0 {
			// 这条入站配了链路却一个出口都生成不出来：必须**阻断**，不能没有规则。
			// 没有规则时入口流量会落到 route.final / 首个出站（通常是 direct）→
			// 用户以为在走链路，实际直连泄漏。
			blockTag := "blocked"
			if coreType == "singbox" {
				blockTag = "block"
			}
			log.Printf("[ChainLink] inbound %d: no usable exit outbound, route to %s", inID, blockTag)
			routingRules = append(routingRules, ChainRoutingRule{
				Type:        "field",
				InboundTag:  []string{inboundTag},
				OutboundTag: blockTag,
				RuleTag:     fmt.Sprintf("exit-%d-no-exit", inID),
			})
			continue
		}

		// 出口顺序只用于稳定选 fallback；真正的主备切换由 observatory + leastPing 完成。
		sort.SliceStable(built, func(i, j int) bool {
			if built[i].link.Priority != built[j].link.Priority {
				return built[i].link.Priority < built[j].link.Priority
			}
			return built[i].link.SortOrder < built[j].link.SortOrder
		})

		if len(built) == 1 {
			// 单出口：直接 field 规则 inboundTag → chain-* outboundTag（见 §6.4）
			routingRules = append(routingRules, ChainRoutingRule{
				Type:        "field",
				InboundTag:  []string{inboundTag},
				OutboundTag: built[0].tag,
				RuleTag:     fmt.Sprintf("exit-%d-single", inID),
			})
			continue
		}

		// 多出口：统一走 balancer + observatory 的 leastPing 自动选路。
		//
		// ⚠ 不能按 priority 生成多条同 inboundTag 的 field 规则：xray / sing-box 都是
		// “首条命中即终止”，后面几条永远不可达，主出口一挂流量直接断，根本不会切备。
		// xray 的 balancer / sing-box 的 urltest 本身会按健康度和延迟自动切换，
		// 这才是真正可用的“多出口故障转移”；priority 只用于 fallback 顺序与展示。
		balTag := fmt.Sprintf("bal-chain-%d", inID)
		selectors := make([]string, 0, len(built))
		for _, b := range built {
			selectors = append(selectors, b.tag)
		}
		balancers = append(balancers, ChainBalancer{
			Tag:      balTag,
			Selector: selectors,
			// 所有成员都不可用时至少回落到第一个链路出口，绝不能回落到 direct
			// （Direct 是直连出口，流量会绕过链路泄漏出去）。
			FallbackTag: built[0].tag,
			Strategy:    map[string]interface{}{"type": "leastPing"},
		})
		routingRules = append(routingRules, ChainRoutingRule{
			Type:        "field",
			InboundTag:  []string{inboundTag},
			BalancerTag: balTag,
			RuleTag:     fmt.Sprintf("exit-%d-lb", inID),
		})
		// 仅当该入口存在负载均衡时才注入 observatory，subjectSelector 用前缀隔离（§6.6.5）
		// 使用 burstObservatory 配置参数，适合入口节点隐蔽性（§6.6.5）
		// 依据 xray 官方文档：burstObservatory 使用嵌套 pingConfig 结构
		if observatory == nil {
			observatory = &ChainObservatory{
				SubjectSelector: append([]string(nil), selectors...),
				PingConfig: &ChainPingConfig{
					// burstObservatory 参数（§6.6.5）：interval=1m, sampling=10
					// 探测周期 10 分钟，特征弱，适合入口节点
					Destination: "https://connectivitycheck.gstatic.com/generate_204",
					Interval:    "1m",
					Sampling:    10,
					Timeout:     "5s",
					HttpMethod:  "HEAD",
				},
			}
		} else {
			// 多个负载均衡入口时，把所有出口 tag 合并进同一个 observatory 的 subjectSelector
			observatory.SubjectSelector = append(observatory.SubjectSelector, selectors...)
		}
	}

	return outbounds, routingRules, balancers, observatory, nil
}

// exitTagFor returns the canonical chain-* outbound tag for a link (§6.1).
func (g *ChainLinkGenerator) exitTagFor(link entity.ChainLink) string {
	if link.IsExitExternal() {
		return fmt.Sprintf("chain-%d-ext%d", link.EntryInboundID, link.ExitExternalID)
	}
	// 必须带 exit_inbound_id：同一入口 → 同一出口机的两个不同入站是两条合法链路，
	// 只用 `<入口>-<出口机>` 会生成重复 tag（Xray 拒绝启动 / 后一条被静默丢弃）。
	if link.ExitInboundID > 0 {
		return fmt.Sprintf("chain-%d-%d-%d", link.EntryInboundID, link.ExitServerID, link.ExitInboundID)
	}
	return fmt.Sprintf("chain-%d-%d", link.EntryInboundID, link.ExitServerID)
}

// chainGroupSelectors 返回一组出口在配置里**实际使用的出站 tag** ——
// balancer.selector 与 observatory.subjectSelector 都必须用它（不能再用自动前缀 ✗）。
//
// ⚠ 这里曾经用 `chain-<入口入站ID>-` 这种**自动前缀**：只要某个出口配了自定义 `exit_tag`
// （出站 tag 变成 `lb-exit-A` 之类），前缀就圈不到它 → balancer 候选为空 →
// 运行期静默落到 `fallbackTag`（direct）→ **流量绕过出口直连出去** ✗。
// 而 xray 对"selector 匹配不到任何出站"既不报错、`run -test` 也照样 `Configuration OK` ✗，
// 只有比对"出口节点的入站计数"才会发现（真机踩过 ✓，见 commit db192ef4）。
func chainGroupSelectors(links []entity.ChainLink, autoTag func(entity.ChainLink) string) []string {
	out := make([]string, 0, len(links))
	for _, link := range links {
		tag := link.ExitTag
		if tag == "" {
			tag = autoTag(link)
		}
		out = append(out, tag)
	}
	return out
}

// HasChainLinks returns true if the server has any active chain_links (is an entry).
func (g *ChainLinkGenerator) HasChainLinks(ctx context.Context, serverID int64) bool {
	links, err := g.linkRepo.ListByEntry(ctx, serverID, 0)
	return err == nil && len(links) > 0
}

// buildOutboundFromExitInbound 用**出口节点上已有的入站**构造入口侧的链式出站。
//
// 与 v1 的旧模式（读 chain_exit_configs 自动建的 relay-in，已移除）不同，
// 这条路径**不改动出口节点任何配置**：端口/协议/传输/安全层/凭据全部从该入站自身读取。
// 支持面板自建的两种入站形状：
//
//	xray    : {protocol, port, settings{clients[], method}, streamSettings{network, security, tlsSettings, realitySettings}}
//	sing-box: {type, listen_port, users[]/{method,password}, transport{type}, tls{enabled, server_name, reality{...}}}
//
// 返回 ok=false 表示该入站的协议不在链式支持名单里（调用方应报错提示，而不是生成坏出站）。
func (g *ChainLinkGenerator) buildOutboundFromExitInbound(ctx context.Context, link entity.ChainLink, entry, exitServer *entity.NodeServer) (ChainEntryOutbound, bool, error) {
	if g.inboundRepo == nil {
		return ChainEntryOutbound{}, false, fmt.Errorf("inbound repository not wired")
	}
	ib, err := g.inboundRepo.GetByID(ctx, link.ExitInboundID)
	if err != nil || ib == nil {
		return ChainEntryOutbound{}, false, fmt.Errorf("exit inbound %d not found: %v", link.ExitInboundID, err)
	}
	if ib.ServerID != exitServer.ID {
		return ChainEntryOutbound{}, false, fmt.Errorf("exit inbound %d does not belong to server %d", ib.ID, exitServer.ID)
	}

	var cfg map[string]interface{}
	if err := json.Unmarshal([]byte(ib.ConfigJSON), &cfg); err != nil {
		return ChainEntryOutbound{}, false, fmt.Errorf("parse exit inbound config: %w", err)
	}

	protocol := strings.ToLower(strings.TrimSpace(ib.Protocol))
	if protocol == "" {
		protocol = firstString(cfg, "protocol", "type")
	}
	entryCore := g.entryCoreType(ctx, link.EntryInboundID)
	// 按**入口核心**判断（hysteria2 只有 sing-box 入口能用 —— xray 没有 hy2 出站，实测
	// `xray run -test` 报 `unknown config id: hysteria2`）
	if !ChainSupportedProtocol(entryCore, protocol) {
		return ChainEntryOutbound{}, false, nil
	}

	// 端口：xray 用 port，sing-box 用 listen_port；再兜底 DB 列
	port := int(firstNumber(cfg, "port", "listen_port"))
	if port == 0 {
		port = ib.Port
	}
	if port == 0 {
		return ChainEntryOutbound{}, false, fmt.Errorf("exit inbound %d has no usable port", ib.ID)
	}

	// 传输 / 安全层（两种形状）
	transport := "tcp"
	security := "none"
	if ss, ok := cfg["streamSettings"].(map[string]interface{}); ok { // xray
		if v := firstString(ss, "network"); v != "" {
			transport = v
		}
		if v := firstString(ss, "security"); v != "" {
			security = v
		}
	} else if tr, ok := cfg["transport"].(map[string]interface{}); ok { // sing-box
		if v := firstString(tr, "type"); v != "" {
			transport = v
		}
	}
	// ⚠ sing-box 的 TLS/REALITY 判在**入站顶层 `tls`**，与有没有 `transport` 无关。
	// 这段原来被塞在上面那个 transport 分支里 → **hy2 这类没有 transport 的协议整段被跳过** ✗
	// → 生成的出站不带 tls → `FATAL TLS required`（起不来）。实测入站 120 复现。
	if tlsMap, ok := cfg["tls"].(map[string]interface{}); ok {
		if rm, ok := tlsMap["reality"].(map[string]interface{}); ok {
			if b, _ := rm["enabled"].(bool); b {
				security = "reality"
			}
		}
		if security == "none" {
			if b, _ := tlsMap["enabled"].(bool); b {
				security = "tls"
			}
		}
	}
	// hysteria2 是"永远 TLS"的协议：即使入站没写 tls（理论不该发生）出站也必须带 tls，
	// 否则核心直接 FATAL。这里是最后一道兜底。
	if security == "none" && strings.EqualFold(protocol, "hysteria2") {
		security = "tls"
	}

	// 凭据：从该入站自己的用户里取第一条（vless/vmess→id，trojan/ss→password）。
	// flow：vless 的 xtls-rprx-vision 必须**原样带过去** ✗ —— 面板（sing-box 的
	// SingboxUsers / xray 的 vless 入站）默认给 vless 用户写上 flow=xtls-rprx-vision，
	// 出口按 vision 握手；入口侧出站若丢了 flow，握手对不上 → 永远连不上，而
	// `sing-box check` / `xray run -test` **都不报错**（flow 是可选字段）—— 又一个静默失效。
	cred := ""
	method := ""
	flow := ""
	if settings, ok := cfg["settings"].(map[string]interface{}); ok { // xray
		if clients, ok := settings["clients"].([]interface{}); ok && len(clients) > 0 {
			if c0, ok := clients[0].(map[string]interface{}); ok {
				cred = firstString(c0, "id", "password")
				flow = firstString(c0, "flow")
			}
		}
		// 出口入站若只配了"默认流控"（settings.flow），xray 会把它填给 flow 为空的用户；
		// 入口侧出站也必须带同一个 flow，否则握手对不上（与分享/订阅同一口径）。
		if flow == "" {
			flow = firstString(settings, "flow")
		}
		method = firstString(settings, "method")
	}
	if cred == "" { // sing-box
		if users, ok := cfg["users"].([]interface{}); ok && len(users) > 0 {
			if u0, ok := users[0].(map[string]interface{}); ok {
				cred = firstString(u0, "uuid", "password")
				if flow == "" {
					flow = firstString(u0, "flow")
				}
			}
		}
		if method == "" {
			method = firstString(cfg, "method")
		}
	}
	if cred == "" {
		return ChainEntryOutbound{}, false, fmt.Errorf("exit inbound %d has no usable credential (add at least one user)", ib.ID)
	}

	// 出站的 streamSettings：传输 + 安全层 + TLS/REALITY 细节（老路径只写 network/security，
	// 用真实入站时必须把 TLS 参数带过去，否则 reality/tls 出口会连不上）
	streamSettings := map[string]interface{}{
		"network":  transport,
		"security": security,
	}
	// 传输细节（gRPC service_name / ws path+Host / httpupgrade / http）必须从出口入站
	// 带过来：只搬 network/security 会让入口侧出站对不上服务名/路径 —— xray 与 sing-box
	// **都不报错**，只是永远连不上（典型的"静默失效"）。真机撞到：sing-box 出口的 gRPC
	// service_name 丢失 → 入口 sing-box 出站 `transport:{type:grpc}` 无 service_name。
	copyExitInboundTransport(streamSettings, cfg, transport)
	if security == "tls" || security == "reality" {
		applyExitInboundTLS(streamSettings, cfg, security)
		// alpn 额外带一份到 streamSettings **顶层**（sing-box 转换器从那里读；
		// hy2 常见是 h3，漏了会导致握手协商不上）。
		if tlsMap, ok := cfg["tls"].(map[string]interface{}); ok {
			if alpn, ok := tlsMap["alpn"].([]interface{}); ok && len(alpn) > 0 {
				streamSettings["alpn"] = alpn
			}
		}
		if ts, ok := cfg["tlsSettings"].(map[string]interface{}); ok {
			if alpn, ok := ts["alpn"].([]interface{}); ok && len(alpn) > 0 {
				streamSettings["alpn"] = alpn
			}
		}
	}

	// hysteria2：中间形状直接带上 sing-box 需要的东西（obfs），tls 由 streamSettings 走通用逻辑，
	// 最终由 coreconfig.convertChainOutboundsToSingbox 转成 sing-box 的 hysteria2 出站。
	if strings.EqualFold(protocol, "hysteria2") {
		srv := map[string]interface{}{
			"address":  resolveExitAddress(entry, exitServer),
			"port":     port,
			"password": cred,
		}
		if obfs, ok := cfg["obfs"].(map[string]interface{}); ok && len(obfs) > 0 {
			srv["obfs"] = obfs
		}
		hy2Tag := link.ExitTag
		if hy2Tag == "" {
			hy2Tag = g.exitTagFor(link)
		}
		return ChainEntryOutbound{
			Tag:            hy2Tag,
			Protocol:       protocol,
			Settings:       map[string]interface{}{"servers": []map[string]interface{}{srv}},
			StreamSettings: streamSettings,
		}, true, nil
	}

	tag := link.ExitTag
	if tag == "" {
		tag = g.exitTagFor(link)
	}

	return ChainEntryOutbound{
		Tag:            tag,
		Protocol:       protocol,
		Settings:       buildLinkOutboundSettingsWithCred(protocol, resolveExitAddress(entry, exitServer), port, cred, method, flow),
		StreamSettings: streamSettings,
	}, true, nil
}

// applyExitInboundTLS 把出口入站的 TLS/REALITY 参数搬到入口侧出站（两种形状都支持）。
func applyExitInboundTLS(streamSettings map[string]interface{}, cfg map[string]interface{}, security string) {
	if ss, ok := cfg["streamSettings"].(map[string]interface{}); ok { // xray
		if security == "reality" {
			if r, ok := ss["realitySettings"].(map[string]interface{}); ok {
				rs := map[string]interface{}{}
				if v := firstString(r, "serverName", "serverNames"); v != "" {
					rs["serverName"] = v
				}
				if v := firstString(r, "publicKey", "password"); v != "" {
					rs["publicKey"] = v
				}
				// ⚠ 服务端（入站）里这个字段是**数组** `shortIds`，客户端是单值 `shortId` ✗ ——
				// 只查 shortId 会导致生成的出站**不带 shortId**，而服务端的 shortIds 又不含空串时，
				// REALITY 握手只能靠服务端"容忍空 shortId"侥幸通过（实测能通，但很脆 ✗）。
				if v := firstString(r, "shortId", "shortIds"); v != "" {
					rs["shortId"] = v
				}
				if v := firstString(r, "fingerprint"); v != "" {
					rs["fingerprint"] = v
				}
				if settings, ok := r["settings"].([]interface{}); ok && len(settings) > 0 {
					if s0, ok := settings[0].(map[string]interface{}); ok {
						if v := firstString(s0, "password"); v != "" {
							rs["publicKey"] = v
						}
						if v := firstString(s0, "fingerprint"); v != "" {
							rs["fingerprint"] = v
						}
					}
				}
				streamSettings["realitySettings"] = rs
				return
			}
		}
		if ts, ok := ss["tlsSettings"].(map[string]interface{}); ok {
			tl := map[string]interface{}{}
			if v := firstString(ts, "serverName"); v != "" {
				tl["serverName"] = v
			}
			if fp := firstString(ts, "fingerprint"); fp != "" {
				tl["fingerprint"] = fp
			}
			streamSettings["tlsSettings"] = tl
			return
		}
	}
	// sing-box 形状
	if tlsMap, ok := cfg["tls"].(map[string]interface{}); ok {
		tl := map[string]interface{}{}
		sni := firstString(tlsMap, "server_name")
		if sni == "" {
			if rm, ok := tlsMap["reality"].(map[string]interface{}); ok {
				if hs, ok := rm["handshake"].(map[string]interface{}); ok {
					sni = firstString(hs, "server")
				}
			}
		}
		if sni != "" {
			tl["serverName"] = sni
		}
		if security == "reality" {
			if rm, ok := tlsMap["reality"].(map[string]interface{}); ok {
				rs := map[string]interface{}{}
				if v := firstString(rm, "public_key"); v != "" {
					rs["publicKey"] = v
				}
				if v := firstString(rm, "short_id"); v != "" {
					rs["shortId"] = v
				}
				if v := firstString(tlsMap, "utls"); v == "" {
					// utls 是对象；这里只关心 fingerprint
				}
				streamSettings["realitySettings"] = rs
			}
		}
		streamSettings["tlsSettings"] = tl
	}
}

// copyExitInboundTransport 把出口入站的**传输细节**搬到入口侧出站的 streamSettings
// （统一写成 xray 形态的嵌套 *Settings，xray 入口直接用、sing-box 入口再经
// convertChainOutboundsToSingbox 转换）。两种入站形状都支持：
//
//	xray    : streamSettings.{wsSettings|grpcSettings|httpupgradeSettings|httpSettings|kcpSettings|quicSettings}
//	sing-box: 顶层 transport.{type, path, host, service_name, headers, method}
//
// 裸 TCP（tcp/raw/空）没有传输细节，直接返回。
func copyExitInboundTransport(streamSettings, cfg map[string]interface{}, transport string) {
	switch transport {
	case "", "tcp", "raw":
		return
	}
	// xray 形态：直接把嵌套传输设置原样搬过去。
	if ss, ok := cfg["streamSettings"].(map[string]interface{}); ok {
		for _, key := range []string{
			"wsSettings", "grpcSettings", "httpupgradeSettings", "httpSettings",
			"kcpSettings", "quicSettings", "tcpSettings", "rawSettings",
		} {
			if v, ok := ss[key].(map[string]interface{}); ok && len(v) > 0 {
				streamSettings[key] = v
			}
		}
		return
	}
	// sing-box 形态：transport.* → xray 的嵌套 *Settings。
	tr, ok := cfg["transport"].(map[string]interface{})
	if !ok {
		return
	}
	switch transport {
	case "grpc":
		g := map[string]interface{}{}
		if v := firstString(tr, "service_name"); v != "" {
			g["serviceName"] = v
		}
		if v := firstString(tr, "idle_timeout"); v != "" {
			g["idle_timeout"] = v
		}
		if v, ok := tr["permit_without_stream"].(bool); ok && v {
			g["multiMode"] = true
		}
		if len(g) > 0 {
			streamSettings["grpcSettings"] = g
		}
	case "ws", "websocket":
		w := map[string]interface{}{}
		if v := firstString(tr, "path"); v != "" {
			w["path"] = v
		}
		if hdrs, ok := tr["headers"].(map[string]interface{}); ok && len(hdrs) > 0 {
			w["headers"] = hdrs
		}
		if v := firstString(tr, "early_data_header_name"); v != "" {
			w["earlyDataHeaderName"] = v
		}
		if len(w) > 0 {
			streamSettings["wsSettings"] = w
		}
	case "httpupgrade":
		h := map[string]interface{}{}
		if v := firstString(tr, "path"); v != "" {
			h["path"] = v
		}
		if v := firstString(tr, "host"); v != "" {
			h["host"] = v
		}
		if hdrs, ok := tr["headers"].(map[string]interface{}); ok && len(hdrs) > 0 {
			h["headers"] = hdrs
		}
		if len(h) > 0 {
			streamSettings["httpupgradeSettings"] = h
		}
	case "http":
		h := map[string]interface{}{}
		if v := firstString(tr, "path"); v != "" {
			h["path"] = v
		}
		if host := tr["host"]; host != nil {
			h["host"] = host
		}
		if v := firstString(tr, "method"); v != "" {
			h["method"] = v
		}
		if len(h) > 0 {
			streamSettings["httpSettings"] = h
		}
	}
}

// firstString 从 map 里取第一个非空字符串字段。
func firstString(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case []interface{}:
			if len(v) > 0 {
				if s, ok := v[0].(string); ok && s != "" {
					return s
				}
			}
		}
	}
	return ""
}

// firstNumber 从 map 里取第一个非零数字字段（JSON 解出来是 float64）。
func firstNumber(m map[string]interface{}, keys ...string) float64 {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			if v != 0 {
				return v
			}
		case int:
			if v != 0 {
				return float64(v)
			}
		}
	}
	return 0
}

func (g *ChainLinkGenerator) buildServerOutbound(ctx context.Context, link entity.ChainLink, entry *entity.NodeServer) (ChainEntryOutbound, error) {
	if link.ExitInboundID == 0 {
		return ChainEntryOutbound{}, fmt.Errorf(
			"chain link %d: exit_inbound_id is required (legacy chain_exit_configs / relay-in mode has been removed); "+
				"pick an existing inbound on exit server %d", link.ID, link.ExitServerID)
	}
	exitServer, err := g.serverRepo.GetByID(ctx, link.ExitServerID)
	if err != nil || exitServer == nil {
		return ChainEntryOutbound{}, fmt.Errorf("exit server %d not found", link.ExitServerID)
	}
	outbound, ok, err := g.buildOutboundFromExitInbound(ctx, link, entry, exitServer)
	if err != nil {
		return ChainEntryOutbound{}, err
	}
	if !ok {
		return ChainEntryOutbound{}, fmt.Errorf(
			"chain link %d: exit inbound %d is not usable for this entry core", link.ID, link.ExitInboundID)
	}
	return outbound, nil
}

// resolveExitAddress selects the best address for an exit server:
//   - if both entry and exit are in the same private network (same region and
//     the exit exposes an InternalIP), use InternalIP to save public bandwidth;
//   - otherwise use PublicIP, falling back to Hostname.
//
// External nodes carry their own address (from ProxyJSON) and do not use this.
func resolveExitAddress(entry, exit *entity.NodeServer) string {
	if exit.InternalIP != "" && samePrivateNetwork(entry, exit) {
		return exit.InternalIP
	}
	if exit.PublicIP != "" {
		return exit.PublicIP
	}
	return exit.Hostname
}

// samePrivateNetwork reports whether two servers are co-located such that the
// entry can reach the exit via its internal IP. We approximate this by matching
// the region field; extend with subnet/VPC awareness if needed.
func samePrivateNetwork(entry, exit *entity.NodeServer) bool {
	return entry.Region != "" && entry.Region == exit.Region
}

// buildExternalOutbound builds an outbound pointing to an external node.
// entryCoreType 取"入口入站自己"的核心类型 —— 它决定入口侧出站必须是 xray 还是 sing-box 形状。
// （entity.NodeServer 上没有 core_type 字段；同一台机器可以同时跑两个核心的入站。）
// filterLinksByEntryCore 只保留"入口入站属于 coreType 这个核心"的链。
//
// ⚠ 链式出站是**按节点**生成的，而一台机器可以同时跑 xray 与 sing-box ✗ —— 不过滤的话，
// 某个入口是 hysteria2（**只有 sing-box 有 hy2 出站**）时，**xray 的配置里也会多出一条
// hysteria2 出站** → xray 拒绝启动（实测：
//
//	failed to build outbound config with tag chain-118-1 >
//	  failed to load outbound detour config for protocol hysteria2 > unknown config id: hysteria2
//
// 节点直接起不来 ✗）。入口入站自己的 core_type 决定这条链属于哪个核心的配置 ✓。
func (g *ChainLinkGenerator) filterLinksByEntryCore(ctx context.Context, links []entity.ChainLink, coreType string) []entity.ChainLink {
	return filterLinksByEntryCore(links, coreType, func(inboundID int64) string {
		return g.entryCoreType(ctx, inboundID)
	})
}

// filterLinksByEntryCore 是上面那个方法的**纯函数内核**（coreOf 给出入口入站所属的核心），
// 便于单测 —— 这段逻辑对应一个"节点起不来"的真实事故，必须有回归防线：
//
// 不过滤的话，一台同时跑 xray 与 sing-box 的机器上，入口是 hysteria2（只有 sing-box 有该出站）
// 的链会把 **hy2 出站塞进 xray 的配置** → xray 拒绝启动：
//
//	failed to build outbound config with tag chain-118-1 >
//	  failed to load outbound detour config for protocol hysteria2 > unknown config id: hysteria2
func filterLinksByEntryCore(links []entity.ChainLink, coreType string, coreOf func(int64) string) []entity.ChainLink {
	if coreType == "" || len(links) == 0 {
		return links
	}
	out := make([]entity.ChainLink, 0, len(links))
	want := normalizeChainCore(coreType)
	for _, l := range links {
		// core_type 历史数据里存在 "sing-box" / "sing_box" / "singbox" 多种写法，
		// 原样比较会把入口核心误判成另一个 → 该核心的链式出站整段丢失。
		if normalizeChainCore(coreOf(l.EntryInboundID)) == want {
			out = append(out, l)
		}
	}
	return out
}

func (g *ChainLinkGenerator) entryCoreType(ctx context.Context, entryInboundID int64) string {
	if g.inboundRepo == nil || entryInboundID == 0 {
		return "xray"
	}
	if ib, err := g.inboundRepo.GetByID(ctx, entryInboundID); err == nil && ib != nil && ib.CoreType != "" {
		return ib.CoreType
	}
	return "xray"
}

// entryInboundTag 取入口入站在运行时配置里的**真实 tag**（= 入库时的 cfg.Tag），
// 供链式路由规则 `inboundTag` / sing-box `inbound` 使用 —— 必须与核心实际看到的
// 入站 tag 完全一致，否则规则不命中、链式静默失效。
// 查不到（仓库未接线 / 无该入站 / tag 为空）时返回空串，由调用方回退到旧值。
func (g *ChainLinkGenerator) entryInboundTag(ctx context.Context, entryInboundID int64) string {
	if g.inboundRepo == nil || entryInboundID == 0 {
		return ""
	}
	if ib, err := g.inboundRepo.GetByID(ctx, entryInboundID); err == nil && ib != nil {
		return strings.TrimSpace(ib.Tag)
	}
	return ""
}

func (g *ChainLinkGenerator) buildExternalOutbound(ctx context.Context, link entity.ChainLink) (ChainEntryOutbound, error) {
	// `ExitExternalID` 指的是 **external_node_servers.id**（用户把某个外部节点注册成一个
	// "可被选为出口目标"的虚拟节点，见设计文档 §3.3），而协议/地址/凭据都在它关联的
	// `external_nodes` 记录里 → 必须**再跳一跳**。
	//
	// ⚠ 旧实现直接把 ExitExternalID 当 `external_nodes.id` 用 ✗：校验（handler 查
	//   external_node_servers）与生成（查 external_nodes）看的**不是同一张表** ✗ —— 选中的外部出口
	//   要么查不到，要么按**另一个节点**生成出站（流量发到错误的服务器 ✗）。真机踩到 ✓。
	extNodeID := link.ExitExternalID
	if g.extServerRepo != nil {
		srv, serr := g.extServerRepo.GetByID(ctx, link.ExitExternalID)
		if serr != nil || srv == nil {
			// ⚠ 不能退回“把 ExitExternalID 当 external_nodes.id”：
			// 两张表的 ID 空间独立，external_nodes 里可能恰好有同号记录，
			// 那样会把流量发到**另一个节点**（真机踩过）。宁可显式报错。
			return ChainEntryOutbound{}, fmt.Errorf("external server %d not found: %v", link.ExitExternalID, serr)
		}
		if !srv.Enabled {
			return ChainEntryOutbound{}, fmt.Errorf("external server %d is disabled", link.ExitExternalID)
		}
		if srv.ExternalNodeID <= 0 {
			return ChainEntryOutbound{}, fmt.Errorf("external server %d is not linked to an external node", link.ExitExternalID)
		}
		extNodeID = srv.ExternalNodeID
	}
	extNode, err := g.extNodeRepo.GetByID(ctx, extNodeID)
	if err != nil {
		return ChainEntryOutbound{}, fmt.Errorf(
			"external exit %d (external node %d) not found: %w", link.ExitExternalID, extNodeID, err)
	}
	if !extNode.Enabled {
		return ChainEntryOutbound{}, fmt.Errorf("external node %d is disabled", extNodeID)
	}

	var pm map[string]interface{}
	if json.Unmarshal([]byte(extNode.ProxyJSON), &pm) != nil {
		return ChainEntryOutbound{}, fmt.Errorf("failed to parse proxy_json for external node %d", link.ExitExternalID)
	}

	// 外部节点出口 tag 同样以 chain- 开头，保持全局一致：chain-<入口inboundID>-ext<外部ID>（§6.1.1）
	tag := link.ExitTag
	if tag == "" {
		tag = fmt.Sprintf("chain-%d-ext%d", link.EntryInboundID, link.ExitExternalID)
	}

	protocol := extNode.Protocol
	if protocol == "" {
		if v, ok := pm["type"].(string); ok {
			protocol = v
		}
	}

	host := extNode.Host
	if host == "" {
		if v, ok := pm["server"].(string); ok {
			host = v
		}
	}

	port := extNode.Port
	if port == 0 {
		if v, ok := pm["port"].(float64); ok {
			port = int(v)
		}
	}

	// 按**入口核心**校验协议（与集群出口同一套规则，`ChainSupportedProtocols`）。
	// ⚠ 这里此前**完全没有校验** ✗：外部节点若是 hysteria2 / tuic / anytls 之类，
	//    buildExternalOutboundSettings 会落到 default 分支生成一个**空 settings** 的出站，
	//    结果入口节点核心直接起不来（配置"看着没问题"）。改成显式报错，日志里能直接看到原因。
	if !ChainSupportedProtocol(g.entryCoreType(ctx, link.EntryInboundID), protocol) {
		entryCore := g.entryCoreType(ctx, link.EntryInboundID)
		return ChainEntryOutbound{}, fmt.Errorf(
			"external exit %d (external node %d, protocol %q) is not chain-capable for entry core %q (supported: %s)",
			link.ExitExternalID, extNodeID, protocol, entryCore,
			strings.Join(ChainSupportedProtocols(entryCore), "/"))
	}

	// For external nodes, the ProxyJSON already contains full credentials (uuid, password, etc.)
	// We extract the user info from the proxy map instead of using a relay UUID.
	users := extractUsersFromProxyMap(pm, protocol)

	settings := buildExternalOutboundSettings(protocol, host, port, users)
	if (protocol == "hysteria2" || protocol == "hysteria") && settings != nil {
		if servers, ok := settings["servers"].([]map[string]interface{}); ok && len(servers) > 0 {
			if obfs := mihomoHy2Obfs(pm); len(obfs) > 0 {
				servers[0]["obfs"] = obfs
			}
			// 端口跳跃：mihomo 用 `ports: "40000-50000"`，而 `port` 此时常为 0 ✗；
			// sing-box 的对应字段是 `server_ports`（区间用冒号）。
			// 旧实现只读 port → 生成 `server_port: 0` ✗（`sing-box check` **不报错** ✗，
			// 运行期连不上 —— 又一个静默失效 ✗）。
			if ranges := mihomoPortRanges(pm); len(ranges) > 0 {
				servers[0]["serverPorts"] = ranges
			}
		}
	}

	return ChainEntryOutbound{
		Tag:            tag,
		Protocol:       protocol,
		Settings:       settings,
		StreamSettings: buildStreamFromProxyMap(pm, protocol),
	}, nil
}

// mihomoHy2Obfs 从 mihomo 的 proxy map 里取 hysteria2 的 obfs 配置。
//
// mihomo 的写法是**扁平**的 `obfs: "salamander"` + `obfs-password: "..."` ✗（不是嵌套 map），
// 而 sing-box 要的是 `obfs: {type, password}`。两种形状都支持 ——
// 旧实现只找嵌套 map，遇到真实（扁平）形状会**静默丢掉 obfs** ✗：服务端开了 obfs 就连不上 ✗。
func mihomoHy2Obfs(pm map[string]interface{}) map[string]interface{} {
	if obfs, ok := pm["obfs"].(map[string]interface{}); ok && len(obfs) > 0 {
		return obfs
	}
	typ, _ := pm["obfs"].(string)
	if typ == "" {
		return nil
	}
	m := map[string]interface{}{"type": typ}
	if pw, ok := pm["obfs-password"].(string); ok && pw != "" {
		m["password"] = pw
	}
	return m
}

// mihomoPortRanges 把 mihomo 的 `ports`（形如 "40000-50000,51000"）转成 sing-box 的
// `server_ports`（区间用冒号，形如 ["40000:50000","51000"]）。
func mihomoPortRanges(pm map[string]interface{}) []interface{} {
	raw, _ := pm["ports"].(string)
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := make([]interface{}, 0, 2)
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		out = append(out, strings.ReplaceAll(p, "-", ":"))
	}
	return out
}

// buildLinkOutboundSettingsWithCred 与上面相同，但可指定 shadowsocks 的 method
// （用"出口已有入站"时必须用它自己的 method —— 旧实现写死 chacha20-ietf-poly1305，
// 遇到 2022-blake3-* 之类会构造出连不上的出站）。
// flow 仅在 vless 生效（xtls-rprx-vision），必须从出口入站原样带过来，否则握手对不上。
func buildLinkOutboundSettingsWithCred(protocol, address string, port int, cred, method, flow string) map[string]interface{} {
	switch protocol {
	case "vless", "vmess":
		user := map[string]interface{}{
			"id":         cred,
			"email":      "chain-relay",
			"encryption": "none",
		}
		// vless 的 flow（xtls-rprx-vision）必须带上 —— 出口入站按 vision 握手时，
		// 出站缺 flow 会静默连不上（核心不报错）。vmess 无 flow，跳过。
		if protocol == "vless" && flow != "" {
			user["flow"] = flow
		}
		return map[string]interface{}{
			"vnext": []map[string]interface{}{
				{
					"address": address,
					"port":    port,
					"users":   []map[string]interface{}{user},
				},
			},
		}
	case "trojan":
		return map[string]interface{}{
			"servers": []map[string]interface{}{
				{
					"address":  address,
					"port":     port,
					"password": cred,
				},
			},
		}
	case "shadowsocks":
		if method == "" {
			method = "chacha20-ietf-poly1305"
		}
		return map[string]interface{}{
			"servers": []map[string]interface{}{
				{
					"address":  address,
					"port":     port,
					"method":   method,
					"password": cred,
				},
			},
		}
	default:
		return map[string]interface{}{
			"vnext": []map[string]interface{}{
				{
					"address": address,
					"port":    port,
					"users": []map[string]interface{}{
						{"id": cred, "email": "chain-relay"},
					},
				},
			},
		}
	}
}

// buildExternalOutboundSettings builds xray outbound settings from external node data.
func buildExternalOutboundSettings(protocol, address string, port int, users []map[string]interface{}) map[string]interface{} {
	switch protocol {
	case "vless", "vmess":
		if len(users) == 0 {
			users = []map[string]interface{}{
				{"id": "", "email": "chain-relay", "encryption": "none"},
			}
		}
		return map[string]interface{}{
			"vnext": []map[string]interface{}{
				{
					"address": address,
					"port":    port,
					"users":   users,
				},
			},
		}
	case "trojan":
		password := ""
		if len(users) > 0 {
			if p, ok := users[0]["password"].(string); ok {
				password = p
			}
		}
		return map[string]interface{}{
			"servers": []map[string]interface{}{
				{
					"address":  address,
					"port":     port,
					"password": password,
				},
			},
		}
	case "hysteria2", "hysteria":
		// 中间形状：settings.servers[0] = {address, port, password}（obfs 由 buildExternalOutbound 注入），
		// 最终由 coreconfig.convertChainOutboundsToSingbox 转成 sing-box 的 hy2 出站。
		// 注意 xray 没有 hy2 出站 → 这条路只在入口核心是 sing-box 时可达（调用方已按核心校验）。
		password := ""
		if len(users) > 0 {
			if p, ok := users[0]["password"].(string); ok {
				password = p
			}
		}
		return map[string]interface{}{
			"servers": []map[string]interface{}{
				{
					"address":  address,
					"port":     port,
					"password": password,
				},
			},
		}
	case "shadowsocks":
		method := "chacha20-ietf-poly1305"
		password := ""
		if len(users) > 0 {
			if m, ok := users[0]["method"].(string); ok && m != "" {
				method = m
			}
			if p, ok := users[0]["password"].(string); ok {
				password = p
			}
		}
		return map[string]interface{}{
			"servers": []map[string]interface{}{
				{
					"address":  address,
					"port":     port,
					"method":   method,
					"password": password,
				},
			},
		}
	default:
		return map[string]interface{}{
			"vnext": []map[string]interface{}{
				{
					"address": address,
					"port":    port,
					"users":   users,
				},
			},
		}
	}
}

// extractUsersFromProxyMap extracts user credentials from a mihomo proxy map.
func extractUsersFromProxyMap(pm map[string]interface{}, protocol string) []map[string]interface{} {
	switch protocol {
	case "hysteria2", "hysteria":
		// 外部 hy2 节点：ProxyJSON 里就是 password（部分来源写作 auth / auth_str）
		password := firstString(pm, "password", "auth", "auth_str")
		return []map[string]interface{}{{"password": password}}
	case "vless":
		uuid, _ := pm["uuid"].(string)
		flow, _ := pm["flow"].(string)
		user := map[string]interface{}{
			"id":         uuid,
			"email":      "chain-relay",
			"encryption": "none",
		}
		if flow != "" {
			user["flow"] = flow
		}
		return []map[string]interface{}{user}
	case "vmess":
		uuid, _ := pm["uuid"].(string)
		alterId := 0
		if a, ok := pm["alterId"].(float64); ok {
			alterId = int(a)
		}
		return []map[string]interface{}{
			{
				"id":       uuid,
				"email":    "chain-relay",
				"alterId":  alterId,
				"security": "auto",
			},
		}
	case "trojan":
		password, _ := pm["password"].(string)
		return []map[string]interface{}{
			{
				"password": password,
			},
		}
	case "shadowsocks":
		password, _ := pm["password"].(string)
		method, _ := pm["cipher"].(string)
		if method == "" {
			method = "chacha20-ietf-poly1305"
		}
		return []map[string]interface{}{
			{
				"method":   method,
				"password": password,
			},
		}
	default:
		return nil
	}
}

// buildStreamFromProxyMap builds xray streamSettings from a mihomo proxy map.
func buildStreamFromProxyMap(pm map[string]interface{}, protocol string) map[string]interface{} {
	transport, _ := pm["network"].(string)
	if transport == "" {
		transport = "tcp"
	}
	ss := map[string]interface{}{
		"network": transport,
	}

	// TLS 判定：**不能只看 `pm["tls"]`** ✗ —— mihomo 的映射里 hysteria2（以及 hysteria/tuic）
	// **天生 TLS、根本不写 `tls: true`** ✗（真机看到的形状：sni / alpn / client-fingerprint 都在，
	// 就是没有 tls 键）→ 只看 pm["tls"] 会生成**不带 tls 的出站** → sing-box `FATAL TLS required` ✗。
	tls, _ := pm["tls"].(bool)
	forceTLS := protocol == "hysteria2" || protocol == "hysteria" || protocol == "tuic"
	if tls || forceTLS {
		ss["security"] = "tls"
		// ⚠ xray 的客户端 TLS 参数必须写在**嵌套的 `tlsSettings`** 里 ✗：
		// 顶层 `serverName/alpn/fingerprint` 是 sing-box 转换器才会兼容读取的形状，
		// xray 本体直接忽略它们 → 客户端用"服务器地址"当 SNI、按默认 ALPN 握手。
		// 对 server 与 SNI 相同的节点（多数外部节点）看不出问题；一旦 server 是
		// 优选域名/IP（链路探测的目标），SNI 就变成别人的站点或空值 → 握手被重置。
		tlsSettings := map[string]interface{}{}
		if sni, ok := pm["servername"].(string); ok && sni != "" {
			tlsSettings["serverName"] = sni
		} else if sni, ok := pm["sni"].(string); ok && sni != "" {
			tlsSettings["serverName"] = sni
		}
		if alpn, ok := pm["alpn"].([]interface{}); ok && len(alpn) > 0 {
			tlsSettings["alpn"] = alpn
		}
		if fp, ok := pm["client-fingerprint"].(string); ok && fp != "" {
			tlsSettings["fingerprint"] = fp
		}
		if skip, ok := pm["skip-cert-verify"].(bool); ok && skip {
			tlsSettings["allowInsecure"] = true
		}
		if len(tlsSettings) > 0 {
			ss["tlsSettings"] = tlsSettings
		}
	}

	// reality：mihomo 的映射里是 `reality-opts{public-key, short-id}` + `servername`。
	// ⚠ 旧实现**完全忽略 reality-opts** ✗ → 外部 reality 节点被当成**普通 TLS** 生成 →
	//   连接当然失败 ✗（`tls: true` 让 security=tls 成立，核心不报错 → 又一个静默失效 ✗）。
	if ro, ok := pm["reality-opts"].(map[string]interface{}); ok && len(ro) > 0 {
		ss["security"] = "reality"
		re := map[string]interface{}{}
		if v, ok := ro["public-key"].(string); ok && v != "" {
			re["publicKey"] = v
		}
		if v, ok := ro["short-id"].(string); ok && v != "" {
			re["shortId"] = v
		}
		if v := firstString(pm, "servername", "sni"); v != "" {
			re["serverName"] = v
		}
		if fp, ok := pm["client-fingerprint"].(string); ok && fp != "" {
			re["fingerprint"] = fp
		}
		ss["realitySettings"] = re
	}

	// WS settings
	if transport == "ws" {
		wsOpts := map[string]interface{}{}
		if path, ok := pm["ws-opts"].(map[string]interface{}); ok {
			if p, ok := path["path"].(string); ok {
				wsOpts["path"] = p
			}
			if h, ok := path["headers"].(map[string]interface{}); ok {
				wsOpts["headers"] = h
			}
			// WebSocket 0-RTT：mihomo 的 `max-early-data` / `early-data-header-name`
			// 必须带过去。漏了在 xray 上通常还能靠 path 里的 `?ed=` 侥幸工作，
			// 但 sing-box 会把 `?ed=` 当成真实路径 → 服务端返回 404（实测）。
			if n := int(firstNumber(path, "max-early-data")); n > 0 {
				wsOpts["maxEarlyData"] = n
			}
			if v := firstString(path, "early-data-header-name"); v != "" {
				wsOpts["earlyDataHeaderName"] = v
			}
		}
		ss["wsSettings"] = wsOpts
	}

	// gRPC settings
	if transport == "grpc" {
		grpcOpts := map[string]interface{}{}
		if serviceName, ok := pm["grpc-opts"].(map[string]interface{}); ok {
			if sn, ok := serviceName["grpc-service-name"].(string); ok {
				grpcOpts["serviceName"] = sn
			}
		}
		ss["grpcSettings"] = grpcOpts
	}

	return ss
}

// ── ChainLinkProvider interface adapter ──
// The following methods satisfy the coreconfig.ChainLinkProvider interface.
// They wrap the typed methods above, converting to []interface{}.

// GenerateEntryOutbounds implements coreconfig.ChainLinkProvider.
// It wraps generateEntryOutboundsTyped, converting the typed results to []interface{}.
// Balancers and observatory (multi-exit load balancing, see design doc §6.6) are
// returned separately via GenerateEntryBalancers.
func (g *ChainLinkGenerator) GenerateEntryOutbounds(ctx context.Context, serverID int64, coreType string) ([]interface{}, []interface{}, error) {
	outbounds, rules, _, _, err := g.generateEntryOutboundsTyped(ctx, serverID, coreType)
	if err != nil || (len(outbounds) == 0 && len(rules) == 0) {
		return nil, nil, err
	}
	obs := make([]interface{}, 0, len(outbounds))
	for _, ob := range outbounds {
		data, _ := json.Marshal(ob)
		var m map[string]interface{}
		json.Unmarshal(data, &m)
		obs = append(obs, m)
	}
	rls := make([]interface{}, 0, len(rules))
	for _, r := range rules {
		data, _ := json.Marshal(r)
		var m map[string]interface{}
		json.Unmarshal(data, &m)
		rls = append(rls, m)
	}
	return obs, rls, nil
}

// GenerateEntryBalancers implements coreconfig.ChainLinkProvider.
// It returns the routing.balancers[] entries and the root observatory config
// for load-balanced (multi-exit) entries. Returns nil slices when no entry uses
// load balancing. See design doc §6.5 / §6.6.
func (g *ChainLinkGenerator) GenerateEntryBalancers(ctx context.Context, serverID int64, coreType string) (balancers []interface{}, observatory map[string]interface{}) {
	_, _, bals, obs, err := g.generateEntryOutboundsTyped(ctx, serverID, coreType)
	if err != nil || len(bals) == 0 {
		return nil, nil
	}
	bal := make([]interface{}, 0, len(bals))
	for _, b := range bals {
		data, _ := json.Marshal(b)
		var m map[string]interface{}
		json.Unmarshal(data, &m)
		bal = append(bal, m)
	}
	if obs != nil {
		data, _ := json.Marshal(obs)
		var m map[string]interface{}
		json.Unmarshal(data, &m)
		observatory = m
	}
	return bal, observatory
}

// BuildXrayOutboundFromMihomoProxy 把 mihomo/clash 的 proxy map（external_nodes.proxy_json）
// 转成 xray 风格出站（protocol + settings + streamSettings）。
//
// 供「CF 优选 IP/域名探活」这类需要临时拨号的场景复用：与链式代理使用同一套
// 转换逻辑（reality / ws / grpc / hy2 obfs / 端口跳跃都在里面），避免探活走一套、
// 线上走另一套导致「探测结果与真实可用性不一致」。
func BuildXrayOutboundFromMihomoProxy(pm map[string]interface{}) (map[string]interface{}, error) {
	protocol, _ := pm["type"].(string)
	if protocol == "" {
		return nil, fmt.Errorf("proxy json missing type")
	}
	host, _ := pm["server"].(string)
	if host == "" {
		return nil, fmt.Errorf("proxy json missing server")
	}
	port := 0
	switch v := pm["port"].(type) {
	case float64:
		port = int(v)
	case int:
		port = v
	case json.Number:
		if n, err := v.Int64(); err == nil {
			port = int(n)
		}
	}
	if port == 0 {
		if ranges := mihomoPortRanges(pm); len(ranges) > 0 {
			// 端口跳跃节点：port 常为 0，交给转换层用 server_ports 处理。
			port = 0
		}
	}

	users := extractUsersFromProxyMap(pm, protocol)
	settings := buildExternalOutboundSettings(protocol, host, port, users)
	if (protocol == "hysteria2" || protocol == "hysteria") && settings != nil {
		if servers, ok := settings["servers"].([]map[string]interface{}); ok && len(servers) > 0 {
			if obfs := mihomoHy2Obfs(pm); len(obfs) > 0 {
				servers[0]["obfs"] = obfs
			}
			if ranges := mihomoPortRanges(pm); len(ranges) > 0 {
				servers[0]["serverPorts"] = ranges
			}
		}
	}

	return map[string]interface{}{
		"tag":            "probe-out",
		"protocol":       protocol,
		"settings":       settings,
		"streamSettings": buildStreamFromProxyMap(pm, protocol),
	}, nil
}
