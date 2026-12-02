package proxy

import (
	"encoding/json"
	"fmt"
	"strings"

	"corefusion/internal/model/entity"
)

// derivedSNIRule 是一条从入站派生出来的 SNI 转发规则（**不落库**，只在生成
// nginx/caddy 配置时合并进站点列表）。
type derivedSNIRule struct {
	Domain        string
	Target        string
	ProxyProtocol bool
	// ProxyProtocolVersion：显式选择的 PROXY Protocol 版本（v1/v2，空 = 沿用
	// 旧行为）。生成端对 nginx 写 on/v2、Caddy 写 v1/v2；sing-box 后端一律 off
	//（核心不支持 PP），与该字段无关（NoProxyProtocol/FromSingbox 控制）。
	ProxyProtocolVersion string
	// FromSingbox 标记该规则来自 sing-box 入站（核心不支持 PROXY 协议）。
	// nginx 的 443 分流若全局开了 proxy_protocol，就只能跳过这类规则：
	// 导到一个必然握手失败的后端，比落到 fallback 更糟。
	FromSingbox bool
}

// SNIRulesFromInbound 从「被前置 SNI 代理承载的 REALITY 入站」派生 SNI 规则。
//
// 为什么必须派生：REALITY 的 TLS 握手在 xray 里完成，nginx/caddy 无法解密，
// 只能在 443 按 ClientHello 的 SNI 做 **TCP 分流**。所以入站
// `realitySettings.serverNames` 里的**每一个**域名都必须在 SNI map 里有对应条目，
// 否则客户端随机挑到未映射的域名就会落到 `default`（通常是 fallback 入站），
// 表现为「同一个节点时通时不通」——线上 `aiml.apple.com` 缺映射就是这么炸的。
//
// 只对**需要前置代理**的入站派生：
//   - listen 是 unix socket（`/…`）或抽象 socket（`@…`）：客户端根本连不到；
//   - 或 `sockopt.acceptProxyProtocol=true`：必须由 nginx/caddy 补 PROXY 头；
//   - 或入站显式开启了「自动添加到 SNI」（顶层内部字段 `_autoSni=true`）。
//
// 直连监听 `0.0.0.0:port`（且不要求 PROXY 头、也没开自动 SNI）的入站客户端能直接连，
// 不该被 nginx 抢走。`_autoSni=false` 是显式关闭：即使监听 unix socket 也不派生，
// 由用户自己维护 SNI 站点。
func SNIRulesFromInbound(cfg entity.InboundConfig) []derivedSNIRule {
	if !cfg.Enabled {
		return nil
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(cfg.ConfigJSON), &doc); err != nil {
		return nil
	}
	// 「自动添加到 SNI」开关（前端 Reality 入口，随 config_json 落库，
	// 运行配置渲染前由 coreconfig.CleanInboundFields 剥离）。
	// 老数据没有这个字段时保持原行为（按 listen/sockopt 推断）。
	autoSni, hasAutoSni := true, false
	if raw, ok := doc["_autoSni"]; ok {
		hasAutoSni = true
		autoSni, _ = raw.(bool)
	}
	if hasAutoSni && !autoSni {
		return nil
	}
	ss, _ := doc["streamSettings"].(map[string]interface{})
	if ss == nil {
		// sing-box 入站没有 streamSettings，REALITY 在顶层 type + tls.reality，
		// ECH 公共域名在顶层 tls.ech。
		if _, isSingbox := doc["type"]; isSingbox {
			return singboxSNIRules(cfg, doc)
		}
		return nil
	}
	if sec, _ := ss["security"].(string); !strings.EqualFold(sec, "reality") {
		// 普通 TLS 入站：REALITY 派生不适用。开关（_echSniInject）管两条目：
		// 开启 → 真实 SNI 与 ECH 公共域名一起注入；关闭 → 都不注入（直连
		// 入站不该被凭空加 443 条目）。
		return tlsEchSNIRules(cfg, doc, ss)
	}
	reality, _ := ss["realitySettings"].(map[string]interface{})
	if reality == nil {
		return nil
	}
	names := jsonStringList(reality["serverNames"])
	if len(names) == 0 {
		return nil
	}
	// 显式开启自动 SNI 时，即使没勾 acceptProxyProtocol 也把入站当作前置承载
	// （Caddy/Nginx 只做 TCP 分流、不补 PROXY 头）。
	target, needsFront := inboundSNITarget(cfg, ss, hasAutoSni && autoSni)
	if !needsFront || target == "" {
		return nil
	}
	proxyProtocol := inboundNeedsProxyProtocol(ss)
	// REALITY 也支持显式选择发往后端的 PROXY Protocol 版本（v1/v2）；
	// 未选择时沿用旧行为（勾了 PP → v1=on，未勾 → 不发）。
	ppVersion := sniPPVersionOf(doc)

	seen := make(map[string]bool, len(names))
	out := make([]derivedSNIRule, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		// "" 是「允许无 SNI」的服务端标记，不是可映射的域名。
		if name == "" || strings.EqualFold(name, "fallback") {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, derivedSNIRule{Domain: name, Target: target, ProxyProtocol: proxyProtocol, ProxyProtocolVersion: ppVersion})
	}
	return out
}

// singboxSNIRules 从 sing-box 入站派生 SNI 规则（REALITY + ECH 公共域名）。
//
// sing-box 的 REALITY 同样在核心内完成 TLS 握手，前置代理只能按 SNI 做 TCP
// 分流；它的服务名是单个 `tls.server_name`（不是 xray 的 serverNames 列表）。
//
// 与 xray 的差别：xray 只在「必须走前置」（unix socket / acceptProxyProtocol）
// 时派生，而 sing-box 完全没有 proxy_protocol 能力，只要它在直连端口监听，
// 443 上的同名 SNI 就该转到这个端口，客户端才能「统一用 443」访问。
// 生成的规则一律 ProxyProtocol=false；节点 nginx 若全局开了 proxy_protocol，
// 调用方会跳过这些规则（见 NginxManager.withDerivedSNISites）。
func singboxSNIRules(cfg entity.InboundConfig, doc map[string]interface{}) []derivedSNIRule {
	tlsCfg, _ := doc["tls"].(map[string]interface{})
	if tlsCfg == nil {
		return nil
	}
	if enabled, _ := tlsCfg["enabled"].(bool); !enabled {
		return nil
	}
	reality, _ := tlsCfg["reality"].(map[string]interface{})
	realityOn := false
	if reality != nil {
		realityOn, _ = reality["enabled"].(bool)
	}
	if realityOn {
		// 协议不支持 REALITY 时（前端会拦住）配置里可能只是残留字段，跳过。
		if proto, _ := doc["type"].(string); singboxRealityProtocol(proto) {
			if name, _ := tlsCfg["server_name"].(string); strings.TrimSpace(name) != "" {
				if target := singboxListenTarget(cfg); target != "" {
					return []derivedSNIRule{{
						Domain:        strings.TrimSpace(name),
						Target:        target,
						ProxyProtocol: false,
						FromSingbox:   true,
					}}
				}
			}
		}
	}
	// 无 REALITY 时回落到 TLS/ECH 条目：由「自动加入 SNI 分流」开关控制。
	return singboxECHRule(cfg, doc, tlsCfg)
}

// singboxECHRule 从 sing-box TLS 入站派生 443 分流条目（真实 SNI + ECH 公共
// 域名），由「自动加入 SNI 分流」开关（_echSniInject）统一控制：开启两条都
// 注入、关闭都不注入（与 xray TLS 同口径）。
//
// 支持 ECH 的客户端外层 SNI 是 ECHConfigList 里的 public_name（即入站内部
// 字段 _echPublicDomain），不是真实 SNI——443 的 SNI 分流必须给这个域名
// 也留条目，否则 ECH 客户端会落到 default。与 server_name 相同（未做内外
// 分离）时不派生 ECH 条目，避免无意义的重复条目。
func singboxECHRule(cfg entity.InboundConfig, doc, tlsCfg map[string]interface{}) []derivedSNIRule {
	// UDP 承载的协议（hysteria/hysteria2/tuic/wireguard）不走 TCP SNI 分流。
	if udpBasedProtocol(doc["type"].(string)) {
		return nil
	}
	// 直连（不经 443 SNI 前置）的入站默认不注入；显式开启「自动加入 SNI 分流」
	// （_echSniInject）才派生，避免给直连入站凭空加 443 条目。
	if doc["_echSniInject"] != true {
		return nil
	}
	name, _ := tlsCfg["server_name"].(string)
	name = strings.TrimSpace(name)
	pub := echPublicDomain(doc, name)
	if pub == "" && name == "" {
		return nil
	}
	target := singboxListenTarget(cfg)
	if target == "" {
		return nil
	}
	// sing-box 后端不支持 PROXY 协议：两条规则永远 off（NoProxyProtocol 控制）。
	var out []derivedSNIRule
	if name != "" {
		out = append(out, derivedSNIRule{Domain: name, Target: target, ProxyProtocol: false, FromSingbox: true})
	}
	ech, _ := tlsCfg["ech"].(map[string]interface{})
	echOn := false
	if ech != nil {
		echOn, _ = ech["enabled"].(bool)
	}
	if echOn && pub != "" {
		keySet := false
		switch v := ech["key"].(type) {
		case string:
			keySet = strings.TrimSpace(v) != ""
		case []interface{}:
			keySet = len(v) > 0
		}
		if kp, _ := ech["key_path"].(string); strings.TrimSpace(kp) != "" {
			keySet = true
		}
		if keySet {
			out = append(out, derivedSNIRule{Domain: pub, Target: target, ProxyProtocol: false, FromSingbox: true})
		}
	}
	return out
}

// echPublicDomain 取入站内部字段 _echPublicDomain（ECH 公共域名/public_name）。
// 为空、或与真实 SNI 相同（未做内外分离）时返回空串——此时 SNI 分流沿用
// 真实域名的条目即可，无需为 ECH 单独派生。
func echPublicDomain(doc map[string]interface{}, realName string) string {
	pub, _ := doc["_echPublicDomain"].(string)
	pub = strings.TrimSpace(pub)
	if pub == "" || strings.EqualFold(pub, strings.TrimSpace(realName)) {
		return ""
	}
	return pub
}

// udpBasedProtocol 返回该协议是否以 UDP 为承载：hysteria / hysteria2 / tuic 走
// QUIC-over-UDP，wireguard 是 UDP 隧道。TCP 443 的 ssl_preread SNI 分流对它们
// 无意义——两个核心的协议命名一致，按名字排除即可。
func udpBasedProtocol(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "hysteria", "hysteria2", "tuic", "wireguard":
		return true
	}
	return false
}

// tlsEchSNIRules 从 xray 普通 TLS 入站派生 443 分流条目（真实 SNI + ECH 公共
// 域名），由「自动加入 SNI 分流」开关（_echSniInject）统一控制：开启两条都
// 注入、关闭都不注入（直连入站不凭空加 443 条目）。PROXY Protocol 版本由
// _sniPPVersion 显式选择（v1/v2）；UDP 承载协议（hysteria 等）永不派生。
func tlsEchSNIRules(cfg entity.InboundConfig, doc, ss map[string]interface{}) []derivedSNIRule {
	// UDP 承载的协议（xray 的 hysteria 等）不走 TCP SNI 分流。
	if udpBasedProtocol(cfg.Protocol) {
		return nil
	}
	tls, _ := ss["tlsSettings"].(map[string]interface{})
	if tls == nil {
		return nil
	}
	if doc["_echSniInject"] != true {
		return nil
	}
	target, _ := inboundSNITarget(cfg, ss, true)
	if target == "" {
		return nil
	}
	ppVersion := sniPPVersionOf(doc)
	proxyProtocol := inboundNeedsProxyProtocol(ss) || ppVersion != ""

	name, _ := tls["serverName"].(string)
	name = strings.TrimSpace(name)
	var out []derivedSNIRule
	if name != "" && !strings.EqualFold(name, "fallback") {
		out = append(out, derivedSNIRule{Domain: name, Target: target, ProxyProtocol: proxyProtocol, ProxyProtocolVersion: ppVersion})
	}
	keys, _ := tls["echServerKeys"].(string)
	list, _ := tls["echConfigList"].(string)
	if strings.TrimSpace(keys) != "" || strings.TrimSpace(list) != "" {
		if pub := echPublicDomain(doc, name); pub != "" {
			out = append(out, derivedSNIRule{Domain: pub, Target: target, ProxyProtocol: proxyProtocol, ProxyProtocolVersion: ppVersion})
		}
	}
	return out
}

// sniPPVersionOf 取入站内部字段 _sniPPVersion（显式选择的 PROXY Protocol 版本），
// 归一化为 v1 / v2；未选择返回空串（沿用旧行为）。
func sniPPVersionOf(doc map[string]interface{}) string {
	v, _ := doc["_sniPPVersion"].(string)
	return NormalizeProxyProtocolVersion(v)
}

// singboxRealityProtocol 返回该 sing-box 入站协议是否支持 REALITY 服务端。
// 与前端 supportsReality 一致：仅 vless / vmess / trojan（传输另有限制，
// 这里不参与 SNI 派生判断）。
func singboxRealityProtocol(proto string) bool {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "vless", "vmess", "trojan":
		return true
	}
	return false
}

// singboxListenTarget 返回 sing-box 入站对前置代理暴露的后端地址：
// unix / 抽象 socket 用 `unix:` 写法（nginx 可直接用），TCP 监听用 127.0.0.1:port。
func singboxListenTarget(cfg entity.InboundConfig) string {
	listen := strings.TrimSpace(cfg.Listen)
	if strings.HasPrefix(listen, "/") {
		path := strings.SplitN(listen, ",", 2)[0]
		if path == "" {
			return ""
		}
		return "unix:" + path
	}
	if strings.HasPrefix(listen, "@") {
		return "unix:" + listen
	}
	if cfg.Port <= 0 {
		return ""
	}
	host := listen
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	return fmt.Sprintf("%s:%d", host, cfg.Port)
}

// inboundSNITarget 返回该入站对 SNI 前置代理暴露的后端地址，以及是否真的需要前置代理。
// forceFront=true 表示用户显式选择「自动添加到 SNI」：直连 TCP 入站也要派生。
func inboundSNITarget(cfg entity.InboundConfig, ss map[string]interface{}, forceFront bool) (string, bool) {
	listen := strings.TrimSpace(cfg.Listen)
	// unix socket：DB 里存 "/dev/shm/x.sock,0666"，nginx 写 "unix:/dev/shm/x.sock"。
	if strings.HasPrefix(listen, "/") {
		path := strings.SplitN(listen, ",", 2)[0]
		if path == "" {
			return "", false
		}
		return "unix:" + path, true
	}
	// 抽象 socket：nginx 需要 "unix:@name"。
	if strings.HasPrefix(listen, "@") {
		return "unix:" + listen, true
	}
	if !forceFront && !inboundNeedsProxyProtocol(ss) {
		return "", false
	}
	if cfg.Port <= 0 {
		return "", false
	}
	host := listen
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	return fmt.Sprintf("%s:%d", host, cfg.Port), true
}

// inboundNeedsProxyProtocol 报告该入站是否要求前端补 PROXY 协议头。
func inboundNeedsProxyProtocol(ss map[string]interface{}) bool {
	if ss == nil {
		return false
	}
	sockopt, _ := ss["sockopt"].(map[string]interface{})
	if sockopt == nil {
		return false
	}
	v, _ := sockopt["acceptProxyProtocol"].(bool)
	return v
}

// jsonStringList 读取 ["a","b"] / []interface{} 两种形态的字符串列表。
func jsonStringList(v interface{}) []string {
	switch list := v.(type) {
	case []string:
		return list
	case []interface{}:
		out := make([]string, 0, len(list))
		for _, raw := range list {
			if s, ok := raw.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// mergeDerivedNginxSNISites 把派生规则追加成 SNI 站点；**已存在的同域名显式站点优先**
// （用户可能在「Nginx 代理」里手工指定了别的 sni_target / local_port，不能覆盖）。
func mergeDerivedNginxSNISites(serverID int64, existing []entity.NginxSite, rules []derivedSNIRule) []entity.NginxSite {
	if len(rules) == 0 {
		return existing
	}
	seen := make(map[string]bool, len(existing)+len(rules))
	for _, s := range existing {
		seen[strings.ToLower(strings.TrimSpace(s.Domain))] = true
	}
	out := existing
	for _, r := range rules {
		key := strings.ToLower(r.Domain)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, entity.NginxSite{
			ServerID:             serverID,
			Domain:               r.Domain,
			Template:             "sni",
			SNITarget:            r.Target,
			ProxyProtocol:        r.ProxyProtocol,
			ProxyProtocolVersion: r.ProxyProtocolVersion,
			NoProxyProtocol:      r.FromSingbox,
			L4Protocol:           "tcp",
			Priority:             100,
			Enabled:              true,
		})
	}
	return out
}

// mergeDerivedCaddySNISites 同 nginx 版本（Caddy 的 SNI 规则字段一致）。
func mergeDerivedCaddySNISites(serverID int64, existing []entity.CaddySite, rules []derivedSNIRule) []entity.CaddySite {
	if len(rules) == 0 {
		return existing
	}
	seen := make(map[string]bool, len(existing)+len(rules))
	for _, s := range existing {
		seen[strings.ToLower(strings.TrimSpace(s.Domain))] = true
	}
	out := existing
	for _, r := range rules {
		key := strings.ToLower(r.Domain)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, entity.CaddySite{
			ServerID:             serverID,
			Domain:               r.Domain,
			Template:             "sni",
			SNITarget:            r.Target,
			ProxyProtocol:        r.ProxyProtocol,
			ProxyProtocolVersion: r.ProxyProtocolVersion,
			L4Protocol:           "tcp",
			Priority:             100,
			Enabled:              true,
		})
	}
	return out
}

// caddyProxyTarget 把内部统一的 "unix:/path" 写法转成 Caddy layer4 的写法。
//
// nginx 的 unix socket 是 `unix:/dev/shm/x.sock`（冒号），Caddy 是
// `unix//dev/shm/x.sock`（`unix/` 前缀 + 绝对路径，所以是双斜杠）。
// 直接把 nginx 写法喂给 Caddy 会被当成主机名解析，运行时连接失败
// （配置能加载、但流量永远到不了后端）。
func caddyProxyTarget(target string) string {
	if strings.HasPrefix(target, "unix:") {
		return "unix/" + strings.TrimPrefix(target, "unix:")
	}
	return target
}
