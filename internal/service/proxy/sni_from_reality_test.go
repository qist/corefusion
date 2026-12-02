package proxy

import (
	"encoding/json"
	"testing"

	"corefusion/internal/model/entity"
)

func realityInbound(t *testing.T, listen string, port int, serverNames []string, proxyProtocol bool) entity.InboundConfig {
	t.Helper()
	sockopt := map[string]interface{}{}
	if proxyProtocol {
		sockopt["acceptProxyProtocol"] = true
	}
	cfg := map[string]interface{}{
		"protocol": "vless",
		"streamSettings": map[string]interface{}{
			"network":  "grpc",
			"security": "reality",
			"sockopt":  sockopt,
			"realitySettings": map[string]interface{}{
				"serverNames": serverNames,
				"shortIds":    []interface{}{"", "abcd"},
			},
		},
	}
	raw, _ := json.Marshal(cfg)
	return entity.InboundConfig{Listen: listen, Port: port, Enabled: true, ConfigJSON: string(raw)}
}

// REALITY 入站的 serverNames 必须全部派生为 SNI 规则：客户端随机挑一个，
// 少一条就会落到 fallback（表现为节点时通时不通）。
func TestSNIRulesFromInboundDerivesAllServerNames(t *testing.T) {
	cfg := realityInboundWithAutoSni(t, "/dev/shm/VLESS_GRPC_WAI.sock,0666", 38877,
		[]string{"www.a.com", "", "b.com", "www.a.com"}, true, true)

	rules := SNIRulesFromInbound(cfg)
	if len(rules) != 2 {
		t.Fatalf("rules = %d, want 2（空串和重复要去掉）: %#v", len(rules), rules)
	}
	if rules[0].Domain != "www.a.com" || rules[1].Domain != "b.com" {
		t.Fatalf("domains = %v", []string{rules[0].Domain, rules[1].Domain})
	}
	for _, r := range rules {
		if r.Target != "unix:/dev/shm/VLESS_GRPC_WAI.sock" {
			t.Errorf("%s target = %q", r.Domain, r.Target)
		}
		if !r.ProxyProtocol {
			t.Errorf("%s 应带 PROXY 协议头", r.Domain)
		}
	}
}

// 公网监听 + acceptProxyProtocol：后端是 127.0.0.1:port（nginx 在本机回源）。
func TestSNIRulesFromInboundProxyProtocolOnTCP(t *testing.T) {
	cfg := realityInboundWithAutoSni(t, "0.0.0.0", 51878, []string{"aiml.apple.com"}, true, true)
	rules := SNIRulesFromInbound(cfg)
	if len(rules) != 1 {
		t.Fatalf("rules = %#v", rules)
	}
	if rules[0].Target != "127.0.0.1:51878" {
		t.Errorf("target = %q, want 127.0.0.1:51878", rules[0].Target)
	}
	if !rules[0].ProxyProtocol {
		t.Error("应带 PROXY 协议头")
	}
}

// REALITY 只认「自动添加到 SNI」显式开关：未开启时即使 unix socket / 勾了
// PROXY 头也不派生（不能一股脑派生到前置代理）。
func TestSNIRulesFromInboundRealityRequiresAutoSniSwitch(t *testing.T) {
	// unix socket + PP，但开关未开启 → 不派生。
	cfg := realityInbound(t, "/dev/shm/x.sock,0666", 50017, []string{"www.a.com"}, true)
	if rules := SNIRulesFromInbound(cfg); len(rules) != 0 {
		t.Fatalf("REALITY 未显式开启开关不应派生: %#v", rules)
	}
	// 显式关闭 → 不派生。
	cfg = realityInboundWithAutoSni(t, "0.0.0.0", 50017, []string{"www.a.com"}, true, false)
	if rules := SNIRulesFromInbound(cfg); len(rules) != 0 {
		t.Fatalf("REALITY 显式关闭开关不应派生: %#v", rules)
	}
}

// 直连入站（不要求 PROXY 头）且未显式开启开关，不派生。
func TestSNIRulesFromInboundSkipsDirectInbound(t *testing.T) {
	cfg := realityInbound(t, "0.0.0.0", 50017, []string{"www.a.com"}, false)
	if rules := SNIRulesFromInbound(cfg); len(rules) != 0 {
		t.Fatalf("直连入站不应派生 SNI 规则: %#v", rules)
	}
}

// 非 REALITY（普通 TLS）：只认「自动加入 443 SNI 分流」显式开关——未开启时
// 即使 unix socket 也不派生；开启后真实 SNI 照常派生（unix socket 写 unix: 目标）。
func TestSNIRulesFromInboundSkipsNonReality(t *testing.T) {
	cfg := realityInbound(t, "/dev/shm/x.sock", 11995, []string{"www.a.com"}, true)
	cfg.ConfigJSON = `{"streamSettings":{"network":"raw","security":"tls","tlsSettings":{"serverName":"www.a.com"}}}`
	if rules := SNIRulesFromInbound(cfg); len(rules) != 0 {
		t.Fatalf("普通 TLS 未显式开启开关不应派生: %#v", rules)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(cfg.ConfigJSON), &doc); err != nil {
		t.Fatal(err)
	}
	doc["_echSniInject"] = true
	raw, _ := json.Marshal(doc)
	cfg.ConfigJSON = string(raw)
	rules := SNIRulesFromInbound(cfg)
	if len(rules) != 1 {
		t.Fatalf("开关开启后应派生真实 SNI 一条: %#v", rules)
	}
	if rules[0].Domain != "www.a.com" || rules[0].Target != "unix:/dev/shm/x.sock" {
		t.Fatalf("rules[0] = %#v", rules[0])
	}
}

// 用户在「Nginx 代理」里显式配过的同域名规则优先，不能被派生覆盖。
func TestMergeDerivedSNISitesExplicitWins(t *testing.T) {
	existing := []entity.NginxSite{
		{ID: 9, Domain: "www.a.com", Template: "sni", SNITarget: "127.0.0.1:9999", LocalPort: "8443"},
	}
	rules := []derivedSNIRule{
		{Domain: "www.a.com", Target: "unix:/dev/shm/x.sock"},
		{Domain: "new.com", Target: "unix:/dev/shm/x.sock", ProxyProtocol: true},
	}
	got := mergeDerivedNginxSNISites(1, existing, rules)
	if len(got) != 2 {
		t.Fatalf("sites = %d, want 2", len(got))
	}
	if got[0].SNITarget != "127.0.0.1:9999" || got[0].LocalPort != "8443" {
		t.Errorf("显式站点被覆盖: %#v", got[0])
	}
	if got[1].Domain != "new.com" || got[1].Template != "sni" || got[1].SNITarget != "unix:/dev/shm/x.sock" {
		t.Errorf("派生站点不正确: %#v", got[1])
	}
	if !got[1].ProxyProtocol || got[1].L4Protocol != "tcp" {
		t.Errorf("派生站点缺 PROXY/L4: %#v", got[1])
	}
}

// nginx 的 unix socket 写法是 unix:/path，Caddy 必须是 unix//path（unix/ 前缀）。
// 用错会让 Caddy 把 "unix" 当主机名，配置能加载但流量到不了后端。
func TestCaddyProxyTargetUnixSyntax(t *testing.T) {
	cases := map[string]string{
		"unix:/dev/shm/x.sock": "unix//dev/shm/x.sock",
		"unix:@abstract":       "unix/@abstract",
		"127.0.0.1:8443":       "127.0.0.1:8443",
		"example.com:443":      "example.com:443",
	}
	for in, want := range cases {
		if got := caddyProxyTarget(in); got != want {
			t.Errorf("caddyProxyTarget(%q) = %q, want %q", in, got, want)
		}
	}
}

// realityInboundWithAutoSni 同上，但带上面板侧「自动添加到 SNI」开关。
func realityInboundWithAutoSni(t *testing.T, listen string, port int, serverNames []string, proxyProtocol, autoSni bool) entity.InboundConfig {
	t.Helper()
	cfg := realityInbound(t, listen, port, serverNames, proxyProtocol)
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(cfg.ConfigJSON), &doc); err != nil {
		t.Fatal(err)
	}
	doc["_autoSni"] = autoSni
	raw, _ := json.Marshal(doc)
	cfg.ConfigJSON = string(raw)
	return cfg
}

// 显式开启自动 SNI：直连 TCP 入站也派生，但不带 PROXY 头（未勾 acceptProxyProtocol）。
func TestSNIRulesFromInboundAutoSniOnDirectTCP(t *testing.T) {
	cfg := realityInboundWithAutoSni(t, "0.0.0.0", 50017, []string{"speedtest.example.com"}, false, true)
	rules := SNIRulesFromInbound(cfg)
	if len(rules) != 1 {
		t.Fatalf("rules = %#v", rules)
	}
	if rules[0].Target != "127.0.0.1:50017" {
		t.Errorf("target = %q, want 127.0.0.1:50017", rules[0].Target)
	}
	if rules[0].ProxyProtocol {
		t.Error("未勾 acceptProxyProtocol 时不应带 PROXY 头")
	}
}

// 显式关闭自动 SNI：即使监听 unix socket、即使勾了 acceptProxyProtocol，也不派生。
func TestSNIRulesFromInboundAutoSniOffSkips(t *testing.T) {
	cfg := realityInboundWithAutoSni(t, "/dev/shm/x.sock,0666", 38877, []string{"a.com"}, true, false)
	if rules := SNIRulesFromInbound(cfg); len(rules) != 0 {
		t.Fatalf("显式关闭后不应派生: %#v", rules)
	}
}

// 显式开启 + acceptProxyProtocol：前端 TCP 入站派生并带 PROXY 头。
func TestSNIRulesFromInboundAutoSniOnWithProxyProtocol(t *testing.T) {
	cfg := realityInboundWithAutoSni(t, "0.0.0.0", 51878, []string{"a.com"}, true, true)
	rules := SNIRulesFromInbound(cfg)
	if len(rules) != 1 || !rules[0].ProxyProtocol {
		t.Fatalf("rules = %#v", rules)
	}
}

// xray TLS 入站启用 ECH 且设置了公共域名（与真实 SNI 不同）：显式开启
// 「自动加入 SNI 分流」（_echSniInject）才派生公共域名规则。
func TestSNIRulesFromInboundEchPublicDomainXray(t *testing.T) {
	cfg := map[string]interface{}{
		"protocol": "vless",
		"streamSettings": map[string]interface{}{
			"network":  "raw",
			"security": "tls",
			"sockopt":  map[string]interface{}{"acceptProxyProtocol": true},
			"tlsSettings": map[string]interface{}{
				"serverName":     "speedtest.example.com",
				"echServerKeys":  "AAAA",
				"echConfigList":  "BBBB",
			},
		},
		"_echPublicDomain": "mask-front.example.net",
		"_echSniInject":    true,
	}
	raw, _ := json.Marshal(cfg)
	inbound := entity.InboundConfig{Listen: "0.0.0.0", Port: 11995, Enabled: true, ConfigJSON: string(raw)}

	// 显式选择 PROXY Protocol 版本：真实 SNI 与 ECH 公共域名两条规则共用
	cfg["_sniPPVersion"] = "v2"
	raw, _ = json.Marshal(cfg)
	inbound.ConfigJSON = string(raw)

	rules := SNIRulesFromInbound(inbound)
	if len(rules) != 2 {
		t.Fatalf("rules = %#v, want 2 条（真实 SNI + ECH 公共域名）", rules)
	}
	if rules[0].Domain != "speedtest.example.com" || rules[1].Domain != "mask-front.example.net" {
		t.Fatalf("domains = %v", []string{rules[0].Domain, rules[1].Domain})
	}
	if rules[0].Target != "127.0.0.1:11995" || rules[1].Target != "127.0.0.1:11995" {
		t.Errorf("targets = %q / %q", rules[0].Target, rules[1].Target)
	}
	for i, r := range rules {
		if r.ProxyProtocolVersion != "v2" {
			t.Errorf("rules[%d].ProxyProtocolVersion = %q, want v2", i, r.ProxyProtocolVersion)
		}
	}
}

// REALITY 派生同样支持显式版本选择：_sniPPVersion=v2 → 规则带 v2。
func TestSNIRulesFromInboundRealityPPVersion(t *testing.T) {
	cfg := realityInboundWithAutoSni(t, "0.0.0.0", 50017, []string{"speedtest.example.com"}, false, true)
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(cfg.ConfigJSON), &doc); err != nil {
		t.Fatal(err)
	}
	doc["_sniPPVersion"] = "v2"
	raw, _ := json.Marshal(doc)
	cfg.ConfigJSON = string(raw)

	rules := SNIRulesFromInbound(cfg)
	if len(rules) != 1 {
		t.Fatalf("rules = %#v", rules)
	}
	if rules[0].ProxyProtocolVersion != "v2" {
		t.Errorf("ProxyProtocolVersion = %q, want v2", rules[0].ProxyProtocolVersion)
	}
	if rules[0].Target != "127.0.0.1:50017" {
		t.Errorf("target = %q", rules[0].Target)
	}
}

// 公共域名与真实 SNI 相同（未做内外分离）：开关开启后只派生真实 SNI 一条，
// 不派生重复的 ECH 条目。
func TestSNIRulesFromInboundEchPublicDomainSameAsSniSkips(t *testing.T) {
	cfg := map[string]interface{}{
		"protocol": "vless",
		"streamSettings": map[string]interface{}{
			"network":  "raw",
			"security": "tls",
			"sockopt":  map[string]interface{}{"acceptProxyProtocol": true},
			"tlsSettings": map[string]interface{}{
				"serverName":    "speedtest.example.com",
				"echServerKeys": "AAAA",
			},
		},
		"_echPublicDomain": "speedtest.example.com",
		"_echSniInject":    true,
	}
	raw, _ := json.Marshal(cfg)
	inbound := entity.InboundConfig{Listen: "0.0.0.0", Port: 11995, Enabled: true, ConfigJSON: string(raw)}
	rules := SNIRulesFromInbound(inbound)
	if len(rules) != 1 {
		t.Fatalf("public_name == SNI 时只应派生真实 SNI 一条: %#v", rules)
	}
	if rules[0].Domain != "speedtest.example.com" {
		t.Fatalf("rules[0].Domain = %q, want 真实 SNI", rules[0].Domain)
	}
}

// 直连 TCP 且未前置（无 acceptProxyProtocol、无 _autoSni）：与 REALITY 同口径不派生。
func TestSNIRulesFromInboundEchPublicDomainDirectSkips(t *testing.T) {
	cfg := map[string]interface{}{
		"protocol": "vless",
		"streamSettings": map[string]interface{}{
			"network":  "raw",
			"security": "tls",
			"tlsSettings": map[string]interface{}{
				"serverName":    "speedtest.example.com",
				"echServerKeys": "AAAA",
			},
		},
		"_echPublicDomain": "mask-front.example.net",
	}
	raw, _ := json.Marshal(cfg)
	inbound := entity.InboundConfig{Listen: "0.0.0.0", Port: 11995, Enabled: true, ConfigJSON: string(raw)}
	if rules := SNIRulesFromInbound(inbound); len(rules) != 0 {
		t.Fatalf("直连入站不应派生: %#v", rules)
	}
}

// sing-box 入站：开关开启 + tls.ech 启用 + key 非空 + 公共域名 != server_name
// → 派生真实 SNI + ECH 公共域名两条（sing-box 没有 PROXY 能力，规则不带 PP）。
func TestSNIRulesFromInboundEchPublicDomainSingbox(t *testing.T) {
	cfg := map[string]interface{}{
		"type":        "anytls",
		"listen_port": 49146,
		"tls": map[string]interface{}{
			"enabled":     true,
			"server_name": "speedtest.example.com",
			"kernel_tx":   false,
			"ech": map[string]interface{}{
				"enabled": true,
				"key":     "AAAA",
			},
		},
		"_echPublicDomain": "mask-front.example.net",
		"_echSniInject":    true,
	}
	raw, _ := json.Marshal(cfg)
	inbound := entity.InboundConfig{Listen: "0.0.0.0", Port: 49146, Enabled: true, ConfigJSON: string(raw)}

	rules := SNIRulesFromInbound(inbound)
	if len(rules) != 2 {
		t.Fatalf("rules = %#v, want 2 条（真实 SNI + ECH 公共域名）", rules)
	}
	if rules[0].Domain != "speedtest.example.com" || rules[1].Domain != "mask-front.example.net" {
		t.Fatalf("domains = %v", []string{rules[0].Domain, rules[1].Domain})
	}
	if rules[0].Target != "127.0.0.1:49146" || rules[1].Target != "127.0.0.1:49146" {
		t.Fatalf("targets = %q / %q", rules[0].Target, rules[1].Target)
	}
	for i, r := range rules {
		if !r.FromSingbox {
			t.Errorf("rules[%d] 应标记 FromSingbox（全局 proxy_protocol 时跳过；sing-box 后端 PP 恒为 off）", i)
		}
	}
}

// sing-box：ech.key 为空（会导致核心起不来的半成品配置）不派生。
func TestSNIRulesFromInboundEchPublicDomainSingboxNoKeySkips(t *testing.T) {
	cfg := map[string]interface{}{
		"type":        "anytls",
		"listen_port": 49146,
		"tls": map[string]interface{}{
			"enabled":     true,
			"server_name": "speedtest.example.com",
			"ech": map[string]interface{}{
				"enabled": true,
			},
		},
		"_echPublicDomain": "mask-front.example.net",
	}
	raw, _ := json.Marshal(cfg)
	inbound := entity.InboundConfig{Listen: "0.0.0.0", Port: 49146, Enabled: true, ConfigJSON: string(raw)}
	if rules := SNIRulesFromInbound(inbound); len(rules) != 0 {
		t.Fatalf("key 为空不应派生: %#v", rules)
	}
}

// UDP 承载的协议（hysteria2 / tuic 等）：TCP 443 的 SNI 分流不适用，即使
// 启用 ECH 且设置了公共域名也不派生（sing-box 与 xray 一致）。
func TestSNIRulesFromInboundEchPublicDomainUdpProtocolSkips(t *testing.T) {
	for _, proto := range []string{"hysteria2", "tuic", "hysteria"} {
		var cfgRaw map[string]interface{}
		var inbound entity.InboundConfig
		if proto == "hysteria" {
			cfgRaw = map[string]interface{}{
				"protocol": "hysteria",
				"streamSettings": map[string]interface{}{
					"security": "tls",
					"sockopt":  map[string]interface{}{"acceptProxyProtocol": true},
					"tlsSettings": map[string]interface{}{
						"serverName":    "speedtest.example.com",
						"echServerKeys": "AAAA",
					},
				},
				"_echPublicDomain": "mask-front.example.net",
			}
		} else {
			cfgRaw = map[string]interface{}{
				"type":        proto,
				"listen_port": 49147,
				"tls": map[string]interface{}{
					"enabled":     true,
					"server_name": "speedtest.example.com",
					"ech": map[string]interface{}{
						"enabled": true,
						"key":     "AAAA",
					},
				},
				"_echPublicDomain": "mask-front.example.net",
				"_echSniInject":    true,
			}
		}
		raw, _ := json.Marshal(cfgRaw)
		inbound = entity.InboundConfig{Listen: "0.0.0.0", Port: 49147, Enabled: true, ConfigJSON: string(raw), Protocol: proto}
		if rules := SNIRulesFromInbound(inbound); len(rules) != 0 {
			t.Fatalf("%s 是 UDP 承载，不应派生: %#v", proto, rules)
		}
	}
}

// 开关默认关闭：真实 SNI 与 ECH 公共域名都不派生——被 443 前置
// （acceptProxyProtocol）或 unix socket 也不再自动推断，必须显式开启开关。
func TestSNIRulesFromInboundEchPublicDomainSwitchOffSkips(t *testing.T) {
	xrayCfg := map[string]interface{}{
		"protocol": "vless",
		"streamSettings": map[string]interface{}{
			"network":  "raw",
			"security": "tls",
			"sockopt":  map[string]interface{}{"acceptProxyProtocol": true},
			"tlsSettings": map[string]interface{}{
				"serverName":    "speedtest.example.com",
				"echServerKeys": "AAAA",
			},
		},
		"_echPublicDomain": "mask-front.example.net",
	}
	raw, _ := json.Marshal(xrayCfg)
	xrayInbound := entity.InboundConfig{Listen: "0.0.0.0", Port: 11995, Enabled: true, ConfigJSON: string(raw), Protocol: "vless"}
	if rules := SNIRulesFromInbound(xrayInbound); len(rules) != 0 {
		t.Fatalf("开关未开启不应派生: %#v", rules)
	}

	sbCfg := map[string]interface{}{
		"type":        "anytls",
		"listen_port": 49146,
		"tls": map[string]interface{}{
			"enabled":     true,
			"server_name": "speedtest.example.com",
			"ech": map[string]interface{}{
				"enabled": true,
				"key":     "AAAA",
			},
		},
		"_echPublicDomain": "mask-front.example.net",
	}
	raw2, _ := json.Marshal(sbCfg)
	sbInbound := entity.InboundConfig{Listen: "0.0.0.0", Port: 49146, Enabled: true, ConfigJSON: string(raw2)}
	if rules := SNIRulesFromInbound(sbInbound); len(rules) != 0 {
		t.Fatalf("开关未开启不应派生: %#v", rules)
	}
}
