package sharelink

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	realityutil "corefusion/internal/reality"
)

// xray 25 起 TCP 传输的新名字是 "raw"，但链接里必须写标准值 **"tcp"**：
// 并非所有客户端都认识 raw（mihomo 的 network 也不认），而两者在服务端等价。
func TestGenerateLinkNormalizesRawTransportToTCP(t *testing.T) {
	ss := map[string]interface{}{"network": "raw", "security": "none"}

	vless := Generate(Node{
		Tag: "v", Protocol: "vless", Host: "1.2.3.4", Port: 443,
		StreamSettings: ss,
		Settings:       map[string]interface{}{"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111"}}},
	})
	if !strings.Contains(vless, "type=tcp") || strings.Contains(vless, "type=raw") {
		t.Errorf("vless 链接应发 type=tcp: %s", vless)
	}

	trojan := Generate(Node{
		Tag: "t", Protocol: "trojan", Host: "1.2.3.4", Port: 443,
		StreamSettings: map[string]interface{}{"network": "raw", "security": "tls"},
		Settings:       map[string]interface{}{"clients": []interface{}{map[string]interface{}{"password": "pw"}}},
	})
	if !strings.Contains(trojan, "type=tcp") || strings.Contains(trojan, "type=raw") {
		t.Errorf("trojan 链接应发 type=tcp: %s", trojan)
	}

	// vmess 的传输在 base64(JSON).net 里
	vmess := Generate(Node{
		Tag: "m", Protocol: "vmess", Host: "1.2.3.4", Port: 443,
		StreamSettings: ss,
		Settings:       map[string]interface{}{"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111"}}},
	})
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(vmess, "vmess://"))
	if err != nil {
		t.Fatalf("vmess 链接不是合法 base64: %v", err)
	}
	var obj map[string]interface{}
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("vmess 链接 JSON 非法: %v", err)
	}
	if obj["net"] != "tcp" {
		t.Errorf("vmess net = %v, want tcp", obj["net"])
	}

	// mkcp 仍然写作 kcp
	kcp := Generate(Node{
		Tag: "k", Protocol: "vless", Host: "1.2.3.4", Port: 443,
		StreamSettings: map[string]interface{}{"network": "mkcp", "security": "none"},
		Settings:       map[string]interface{}{"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111"}}},
	})
	if !strings.Contains(kcp, "type=kcp") {
		t.Errorf("mkcp 应写作 kcp: %s", kcp)
	}
}

// 认证类链接（socks/http）：用户名、密码要**分别**转义，中间的分隔 ':' 不能被编码成 %3A
// —— 不少客户端按第一个 ':' 切分 userinfo，整体转义后会认证失败。
func TestGenerateAuthLinkKeepsUserinfoSeparator(t *testing.T) {
	link := Generate(Node{
		Tag:      "t",
		Protocol: "socks",
		Host:     "1.2.3.4",
		Port:     1080,
		Settings: map[string]interface{}{
			"clients": []interface{}{map[string]interface{}{
				"username": "user@x.com",
				"password": "p#ss word",
			}},
		},
	})
	if link == "" {
		t.Fatal("socks 链接不应为空")
	}
	if !strings.HasPrefix(link, "socks://user%40x.com:p%23ss%20word@1.2.3.4:1080?") {
		t.Fatalf("userinfo 编码不对: %s", link)
	}
	if strings.Contains(strings.Split(link, "@")[0], "%3A") {
		t.Fatalf("userinfo 的分隔 ':' 不能被编码: %s", link)
	}
}

// xray 的 socks/http 客户端凭据字段是 user/pass（不是 username/password），
// 别名取不到的话生成的链接就没有凭据。
func TestGenerateAuthLinkSupportsUserPassAlias(t *testing.T) {
	link := Generate(Node{
		Tag:      "t",
		Protocol: "http",
		Host:     "1.2.3.4",
		Port:     8080,
		Settings: map[string]interface{}{
			"clients": []interface{}{map[string]interface{}{"user": "u@x.com", "pass": "p#ss"}},
		},
		StreamSettings: map[string]interface{}{"security": "none"},
	})
	if !strings.HasPrefix(link, "http://u%40x.com:p%23ss@1.2.3.4:8080?") {
		t.Fatalf("http 链接未取到 user/pass: %s", link)
	}
}

// anytls 有官方 URI 规范：anytls://[auth@]host[:port]/?sni=&insecure=
// （Shadowrocket 可直接导入，所以不能用"无标准 scheme"当理由跳过）。
func TestGenerateAnyTLSLink(t *testing.T) {
	link := Generate(Node{
		Tag:      "any",
		Protocol: "anytls",
		Host:     "1.2.3.4",
		Port:     8443,
		Settings: map[string]interface{}{
			"clients": []interface{}{map[string]interface{}{"password": "P@ss word"}},
		},
		StreamSettings: map[string]interface{}{
			"security": "tls",
			"tlsSettings": map[string]interface{}{
				"serverName":    "real.example.com",
				"allowInsecure": true,
				"fingerprint":   "chrome",
				"alpn":          []interface{}{"h2", "http/1.1"},
			},
		},
	})
	for _, want := range []string{
		"anytls://P%40ss%20word@1.2.3.4:8443/?",
		"sni=real.example.com",
		"insecure=1",
		"fp=chrome",
	} {
		if !strings.Contains(link, want) {
			t.Errorf("anytls 链接缺 %q: %s", want, link)
		}
	}
}

// tuic 的拥塞控制 / UDP 中继模式在 sing-box 里是顶层字段，归一进 streamSettings.tuicSettings
// 后必须出现在链接里（此前只读 settings，永远取不到）。
func TestGenerateTuicLinkCarriesCongestionAndRelayMode(t *testing.T) {
	link := Generate(Node{
		Tag:      "t",
		Protocol: "tuic",
		Host:     "1.2.3.4",
		Port:     443,
		Settings: map[string]interface{}{
			"clients": []interface{}{map[string]interface{}{"uuid": "11111111-1111-1111-1111-111111111111", "password": "p"}},
		},
		StreamSettings: map[string]interface{}{
			"security":    "tls",
			"tlsSettings": map[string]interface{}{"serverName": "sni.example.com"},
			"tuicSettings": map[string]interface{}{
				"congestion_control": "bbr",
				"udp_relay_mode":     "native",
			},
		},
	})
	for _, want := range []string{"congestion_control=bbr", "udp_relay_mode=native", "sni=sni.example.com"} {
		if !strings.Contains(link, want) {
			t.Errorf("tuic 链接缺 %s: %s", want, link)
		}
	}
}

// REALITY 的 ALPN 也要下发（客户端按它做 TLS 握手），此前后端漏发、前端有。
func TestGenerateVlessLinkRealityIncludesAlpn(t *testing.T) {
	link := Generate(Node{
		Tag:      "r",
		Protocol: "vless",
		Host:     "1.2.3.4",
		Port:     443,
		Settings: map[string]interface{}{
			"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111"}},
		},
		StreamSettings: map[string]interface{}{
			"security": "reality",
			"network":  "tcp",
			"tlsSettings": map[string]interface{}{
				"serverName": "www.apple.com",
				"alpn":       []interface{}{"h2", "http/1.1"},
			},
			"realitySettings": map[string]interface{}{
				"_password":   "PBK",
				"shortIds":    []interface{}{"1234"},
				"serverNames": []interface{}{"www.apple.com"},
			},
		},
	})
	for _, want := range []string{"security=reality", "pbk=PBK", "alpn=h2%2Chttp%2F1.1"} {
		if !strings.Contains(link, want) {
			t.Errorf("reality 链接缺 %s: %s", want, link)
		}
	}
}

// REALITY 在面板里有三种存法，取参必须都能认（认不出就是"整段参数丢失"，
// 客户端配置退化成普通 TLS → 连不上）。sni/sid 取**第一个**，保证链接/三种片段一致。
func TestRealityClientParamsShapes(t *testing.T) {
	shapes := map[string]map[string]interface{}{
		"扁平(老配置)": {
			"publicKey":   "PBK",
			"shortId":     "SID",
			"fingerprint": "chrome",
			"serverNames": []interface{}{"sni.example.com"},
		},
		"settings[](面板编辑器)": {
			"privateKey":  "PRIV",
			"shortIds":    []interface{}{"S1", "S2"},
			"serverNames": []interface{}{"sni.example.com", "other.example.com"},
			"settings": []interface{}{map[string]interface{}{
				"fingerprint": "chrome", "password": "PBK",
			}},
		},
		"下划线(sing-box 反推)": {
			"_password":   "PBK",
			"shortIds":    []interface{}{"S1"},
			"serverNames": []interface{}{"sni.example.com"},
		},
	}
	for label, reality := range shapes {
		ss := map[string]interface{}{"security": "reality", "realitySettings": reality}
		got := RealityClientParams(ss)
		if got.PublicKey != "PBK" {
			t.Errorf("%s: PublicKey = %q, want PBK", label, got.PublicKey)
		}
		// shortId 在列表里随机挑，只要来自列表即可
		if got.ShortID != "SID" && got.ShortID != "S1" && got.ShortID != "S2" {
			t.Errorf("%s: ShortID = %q, want SID/S1/S2", label, got.ShortID)
		}
		// sni 在列表里随机挑（服务端接受任意一个），只要来自列表即可
		if got.ServerName != "sni.example.com" && got.ServerName != "other.example.com" {
			t.Errorf("%s: ServerName = %q", label, got.ServerName)
		}
	}
	// 指纹：settings[0].fingerprint 与顶层都要认
	if got := RealityClientParams(map[string]interface{}{"realitySettings": map[string]interface{}{
		"settings": []interface{}{map[string]interface{}{"fingerprint": "safari"}},
	}}); got.Fingerprint != "safari" {
		t.Errorf("settings[0].fingerprint 未识别: %+v", got)
	}
	if got := RealityClientParams(map[string]interface{}{"realitySettings": map[string]interface{}{
		"fingerprint": "firefox",
	}}); got.Fingerprint != "firefox" {
		t.Errorf("顶层 fingerprint 未识别: %+v", got)
	}
	// 没有 realitySettings → 全空（不能 panic）
	if got := RealityClientParams(map[string]interface{}{"security": "tls"}); got != (RealityParams{}) {
		t.Errorf("非 REALITY 应返回空值: %+v", got)
	}
}

// 只存了服务端私钥（面板里很常见：编辑器/老数据没保存 pbk）时必须**推导出公钥**：// 客户端没有 pbk 就完全连不上（链接里缺 pbk、xray 片段 publicKey 缺失会被 xray 拒载）。
func TestRealityClientParamsDerivesPublicKey(t *testing.T) {
	// xray 的 privateKey 推导（用 reality 包同一实现的已知测试向量校验一致性）
	const priv = "CAP0iqPwrizd4edy_hLIKtlpA7V9WE2gAU0LxpfeCUY"
	pbk := realityutil.PublicKeyFromPrivate(priv)
	if pbk == "" {
		t.Fatal("私钥推导失败（测试向量不对？）")
	}
	got := RealityClientParams(map[string]interface{}{"realitySettings": map[string]interface{}{
		"privateKey":  priv,
		"serverNames": []interface{}{"www.oracle.com"},
		"shortIds":    []interface{}{"30b3ee1d"},
		"settings":    []interface{}{map[string]interface{}{"fingerprint": "chrome"}},
	}})
	if got.PublicKey != pbk {
		t.Errorf("PublicKey = %q, want %q（应由 privateKey 推导）", got.PublicKey, pbk)
	}
	// 链接里必须带上 pbk
	link := Generate(Node{
		Tag: "n", Protocol: "vless", Host: "www.test.ss", Port: 443,
		Settings: map[string]interface{}{"clients": []interface{}{map[string]interface{}{"id": "eba0408a-f302-4f10-8e10-c85c0340fbd4"}}},
		StreamSettings: map[string]interface{}{
			"security": "reality",
			"realitySettings": map[string]interface{}{
				"privateKey":  priv,
				"serverNames": []interface{}{"www.oracle.com"},
				"shortIds":    []interface{}{"30b3ee1d"},
			},
		},
	})
	if !strings.Contains(link, "pbk="+pbk) {
		t.Errorf("链接缺推导出的 pbk: %s", link)
	}
	// MLKEM 只对 Mihomo 的 YAML（reality-opts.support-x25519mlkem768）有意义，
	// 分享链接里不再输出该参数。
	if strings.Contains(link, "support-x25519mlkem768") {
		t.Errorf("REALITY 链接不应带 support-x25519mlkem768: %s", link)
	}
}

// REALITY 的 serverNames / shortIds 每次**随机**挑一个，列表里的 "" 也是合法选项
// （服务端列表含 "" 表示允许无 SNI / 空 shortId）。同一次请求内链接与各片段必须一致，
// 所以挑完会写回 realitySettings 缓存，重复调用返回同一个值。
func TestRealityClientParamsRandomPicksAndCaches(t *testing.T) {
	newReality := func() map[string]interface{} {
		return map[string]interface{}{
			"publicKey":   "PBK",
			"serverNames": []interface{}{"", "ziftra.com", "qomvix.com"},
			"shortIds":    []interface{}{"", "d6b95c57af3682aa", "03e822599b26"},
		}
	}

	// 同一份 map 重复调用 → 值必须一致（链接/片段共用一次挑选结果）
	r := newReality()
	ss := map[string]interface{}{"security": "reality", "realitySettings": r}
	first := RealityClientParams(ss)
	for i := 0; i < 5; i++ {
		if got := RealityClientParams(ss); got != first {
			t.Fatalf("同一请求内应复用挑选结果: %+v vs %+v", got, first)
		}
	}

	// 每次新请求（新 map）都要重新随机：多次调用应覆盖到列表里的多个值，且能出现空串
	seenSni, seenSid := map[string]bool{}, map[string]bool{}
	for i := 0; i < 400; i++ {
		p := RealityClientParams(map[string]interface{}{"realitySettings": newReality()})
		seenSni[p.ServerName] = true
		seenSid[p.ShortID] = true
	}
	if len(seenSni) < 2 || len(seenSid) < 2 {
		t.Errorf("sni/sid 没有随机: sni=%v sid=%v", seenSni, seenSid)
	}
	if !seenSni[""] || !seenSid[""] {
		t.Errorf("列表里的空串应参与随机: sni=%v sid=%v", seenSni, seenSid)
	}
	// 非空值必须来自列表（不能凭空生成）
	for v := range seenSni {
		if v != "" && v != "ziftra.com" && v != "qomvix.com" {
			t.Errorf("出现了列表外的 SNI: %q", v)
		}
	}
	for v := range seenSid {
		if v != "" && v != "d6b95c57af3682aa" && v != "03e822599b26" {
			t.Errorf("出现了列表外的 shortId: %q", v)
		}
	}

	// 只有空串时保持空（无 SNI / 空 shortId 的入站语义不变）
	got := RealityClientParams(map[string]interface{}{"realitySettings": map[string]interface{}{
		"serverNames": []interface{}{""}, "shortIds": []interface{}{""},
	}})
	if got.ServerName != "" || got.ShortID != "" {
		t.Errorf("全空列表应保持空: %+v", got)
	}
}

// xray 的 multiMode 在 grpcSettings 顶层（不是 settings.multiMode）：
// 漏读会让链接缺 mode=multi，multiMode 服务端直接连不上。
func TestVlessLinkKeepsGRPCMultiMode(t *testing.T) {
	link := Generate(Node{
		Tag: "g", Protocol: "vless", Host: "1.2.3.4", Port: 443,
		Settings: map[string]interface{}{
			"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111"}},
		},
		StreamSettings: map[string]interface{}{
			"network": "grpc",
			"grpcSettings": map[string]interface{}{
				"serviceName": "svc",
				"authority":   "cdn.example.com",
				"multiMode":   true,
			},
		},
	})
	for _, want := range []string{"serviceName=svc", "mode=multi", "authority=cdn.example.com"} {
		if !strings.Contains(link, want) {
			t.Errorf("链接缺 %s: %s", want, link)
		}
	}
}

// 入站没写 ws host / grpc authority 时，链接必须补 Host：
//   - 直连节点（REALITY/TCP 等）：Host = 连接地址（面板域名或 IP），否则部分反代/客户端
//     会拿空 Host 去请求；
//   - TLS 节点：Host = SNI（CDN/worker 场景 Host 必须是回源域名，否则边缘 403）。
func TestGenerateLinkFillsHostFallback(t *testing.T) {
	clients := map[string]interface{}{"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111"}}}

	// 直连 REALITY + gRPC：Host/authority = 连接地址
	realityLink := Generate(Node{
		Tag: "r", Protocol: "vless", Host: "rem5ogoe5m.swsixtwo.top", Port: 38877,
		Settings: clients,
		StreamSettings: map[string]interface{}{
			"network": "grpc", "security": "reality",
			"grpcSettings":    map[string]interface{}{"serviceName": "svc"},
			"realitySettings": map[string]interface{}{"serverName": "camouflage.example.com"},
		},
	})
	if !strings.Contains(realityLink, "host=rem5ogoe5m.swsixtwo.top") {
		t.Errorf("直连 gRPC 链接缺 host 兜底: %s", realityLink)
	}
	if !strings.Contains(realityLink, "authority=rem5ogoe5m.swsixtwo.top") {
		t.Errorf("直连 gRPC 链接缺 authority 兜底: %s", realityLink)
	}

	// TLS + ws（CDN）：Host 必须是 SNI（回源域名），不是优选域名/IP
	wsLink := Generate(Node{
		Tag: "w", Protocol: "vless", Host: "1.2.3.4", Port: 443,
		Settings: clients,
		StreamSettings: map[string]interface{}{
			"network": "ws", "security": "tls",
			"wsSettings":  map[string]interface{}{"path": "/ws"},
			"tlsSettings": map[string]interface{}{"serverName": "worker.example.com"},
		},
	})
	if !strings.Contains(wsLink, "host=worker.example.com") {
		t.Errorf("TLS ws 链接 Host 应取 SNI: %s", wsLink)
	}

	// 显式配置的 host 优先，不能被兜底覆盖
	explicit := Generate(Node{
		Tag: "e", Protocol: "vless", Host: "1.2.3.4", Port: 443,
		Settings: clients,
		StreamSettings: map[string]interface{}{
			"network": "ws", "security": "tls",
			"wsSettings":  map[string]interface{}{"path": "/ws", "host": "origin.example.com"},
			"tlsSettings": map[string]interface{}{"serverName": "worker.example.com"},
		},
	})
	if !strings.Contains(explicit, "host=origin.example.com") {
		t.Errorf("显式 host 被覆盖: %s", explicit)
	}
}

// allowInsecure 已被 xray 移除（配了会整份拒载），链接里不再输出该参数。
func TestGenerateLinkOmitsAllowInsecure(t *testing.T) {
	link := Generate(Node{
		Tag: "v", Protocol: "vless", Host: "a.example.com", Port: 443,
		Settings: map[string]interface{}{"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111"}}},
		StreamSettings: map[string]interface{}{
			"network": "tcp", "security": "tls",
			"tlsSettings": map[string]interface{}{"serverName": "a.example.com", "allowInsecure": true},
		},
	})
	if strings.Contains(link, "allowInsecure") {
		t.Errorf("链接不应再输出 allowInsecure: %s", link)
	}
}

// 只填了 echServerKeys（xray tls ech 生成、没有 echConfigList）的入站，
// 分享链接也要带上 ech= 公开配置（从 ECH KEYS 里推导）。
func TestGenerateECHFromServerKeys(t *testing.T) {
	const serverKeys = "ACAmi7QFv0WNK8fPKIHsWS6tNskdv7GBjogKlLBqkpDFhQBe/g0AWgAAIAAgy0KIq4o5D1IKMHHBwKkw2Fu+MJ+dY8HpKRlveTqNYy8AJAABAAEAAQACAAEAAwACAAEAAgACAAIAAwADAAEAAwACAAMAAwALZXhhbXBsZS5jb20AAA=="
	const wantConfig = "AF7+DQBaAAAgACDLQoirijkPUgowccHAqTDYW74wn51jwekpGW95Oo1jLwAkAAEAAQABAAIAAQADAAIAAQACAAIAAgADAAMAAQADAAIAAwADAAtleGFtcGxlLmNvbQAA"
	link := Generate(Node{
		Tag:      "ech-test",
		Protocol: "vless",
		Host:     "1.2.3.4",
		Port:     443,
		Settings: map[string]interface{}{
			"clients":    []interface{}{map[string]interface{}{"id": "00000000-0000-0000-0000-000000000001", "email": "a@b.c"}},
			"encryption": "none",
		},
		StreamSettings: map[string]interface{}{
			"network":  "raw",
			"security": "tls",
			"tlsSettings": map[string]interface{}{
				"serverName":    "example.com",
				"echServerKeys": serverKeys,
			},
		},
	})
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("ech"); got != wantConfig {
		t.Fatalf("分享链接 ech= = %q, want %q\n%s", got, wantConfig, link)
	}
}

// 入站级默认流控（settings.flow）必须写进 VLESS 链接：xray 会把它填给
// flow 为空的用户，链接不带 flow 会被服务端以 "client flow is empty" 拒绝。
func TestGenerateVlessLinkInheritsInboundFlow(t *testing.T) {
	link := Generate(Node{
		Tag:      "v",
		Protocol: "vless",
		Host:     "1.2.3.4",
		Port:     443,
		Settings: map[string]interface{}{
			"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111"}},
			"flow":    "xtls-rprx-vision",
		},
		StreamSettings: map[string]interface{}{"network": "raw", "security": "none"},
	})
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("flow"); got != "xtls-rprx-vision" {
		t.Fatalf("默认流控未继承到链接: flow=%q\n%s", got, link)
	}

	// 用户显式 flow 优先于入站级默认值。
	link = Generate(Node{
		Tag:      "v2",
		Protocol: "vless",
		Host:     "1.2.3.4",
		Port:     443,
		Settings: map[string]interface{}{
			"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111", "flow": "xtls-rprx-vision"}},
			"flow":    "xtls-rprx-vision",
		},
		StreamSettings: map[string]interface{}{"network": "raw", "security": "none"},
	})
	u, _ = url.Parse(link)
	if got := u.Query().Get("flow"); got != "xtls-rprx-vision" {
		t.Fatalf("用户级 flow 丢失: %q", got)
	}

	// 非 raw 传输上 vision 不合法，默认流控也不能带出去。
	link = Generate(Node{
		Tag:      "v3",
		Protocol: "vless",
		Host:     "1.2.3.4",
		Port:     443,
		Settings: map[string]interface{}{
			"clients": []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111"}},
			"flow":    "xtls-rprx-vision",
		},
		StreamSettings: map[string]interface{}{"network": "grpc", "security": "tls"},
	})
	u, _ = url.Parse(link)
	if got := u.Query().Get("flow"); got != "" {
		t.Fatalf("grpc 不应带 flow: %q", got)
	}
}
