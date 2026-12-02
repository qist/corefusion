package mihomoconv

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestConvertsV2Ray(t *testing.T) {
	uri := "vless://ec5d2637-19af-45db-94e0-8f97b0ac88e6@192.168.100.128:20296?encryption=none&headerType=http&host=www.baidu.com&path=%2F&security=none&type=raw#inbound-vless-20296"
	proxies, err := ConvertsV2Ray([]byte(uri))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range proxies {
		fmt.Printf("name: %v\n", p["name"])
		fmt.Printf("network: %v\n", p["network"])
		fmt.Printf("http-opts: %v\n", p["http-opts"])
	}
}

// 裸 TCP（链接里的 type 是 ""/tcp/raw 三者之一）在 mihomo 侧**不写 network**：
// mihomo 的 network 取值只有 ws/http/h2/grpc/httpupgrade/xhttp（裸 TCP 就是省略），
// 写 `network: tcp`/`raw` 属于客户端不认识的值 —— 但也不能因此改成别的传输（降级）。
func TestBareTCPOmitsMihomoNetwork(t *testing.T) {
	assertNoNetwork := func(t *testing.T, raw []byte, label string) {
		t.Helper()
		proxies, err := ConvertsV2Ray(raw)
		if err != nil || len(proxies) != 1 {
			t.Fatalf("%s 转换失败: %v (%d)", label, err, len(proxies))
		}
		if v, ok := proxies[0]["network"]; ok {
			t.Errorf("%s network = %v, want 不写该字段", label, v)
		}
	}

	assertNoNetwork(t, []byte("vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?encryption=none&security=none&type=raw#n1"), "vless type=raw")
	assertNoNetwork(t, []byte("vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?encryption=none&security=none#n1b"), "vless 无 type")
	assertNoNetwork(t, []byte("trojan://pw@1.2.3.4:443?security=tls&type=raw#n2"), "trojan type=raw")

	body, _ := json.Marshal(map[string]interface{}{
		"v": "2", "ps": "n3", "add": "1.2.3.4", "port": 443,
		"id": "11111111-1111-1111-1111-111111111111", "aid": 0, "net": "raw",
	})
	assertNoNetwork(t, []byte("vmess://"+base64.StdEncoding.EncodeToString(body)), "vmess net=raw")

	// 真正的传输照旧保留（不许被"当成 TCP"抹掉）
	proxies, err := ConvertsV2Ray([]byte("vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?encryption=none&security=none&type=ws&path=%2Fws#n4"))
	if err != nil || len(proxies) != 1 {
		t.Fatalf("ws 转换失败: %v", err)
	}
	if got := proxies[0]["network"]; got != "ws" {
		t.Errorf("ws network = %v, want ws", got)
	}
	// raw + headerType=http 是 mihomo 的 http 传输（要保留）
	proxies, err = ConvertsV2Ray([]byte("vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443?encryption=none&security=none&type=raw&headerType=http&host=www.a.com#n5"))
	if err != nil || len(proxies) != 1 {
		t.Fatalf("raw+http 伪装转换失败: %v", err)
	}
	if got := proxies[0]["network"]; got != "http" {
		t.Errorf("raw+headerType=http 的 network = %v, want http", got)
	}
	if _, ok := proxies[0]["http-opts"]; !ok {
		t.Errorf("raw+headerType=http 应带 http-opts: %v", proxies[0])
	}
}

// tuic：只有 uuid（没有密码）的 v5 链接必须落成 `uuid`，不能落成 `token`。
// mihomo 的 `token` 是 legacy tuic v4 的字段 —— 写了它 mihomo 会走 v4 协议，
// 与 v5 服务端认证不上（e2e 实测：mihomo 连不上、sing-box 正常）。
func TestTUICUUIDWithoutPasswordStaysV5(t *testing.T) {
	link := "tuic://6ab4e475-888d-4005-af5f-7f2b50d0dd47@1.2.3.4:443?sni=x.com&congestion_control=bbr#n"
	proxies, err := ConvertsV2Ray([]byte(link))
	if err != nil || len(proxies) != 1 {
		t.Fatalf("转换失败: %v (%d)", err, len(proxies))
	}
	if _, has := proxies[0]["token"]; has {
		t.Errorf("uuid-only 的 tuic 不该写 token: %v", proxies[0])
	}
	if got := proxies[0]["uuid"]; got != "6ab4e475-888d-4005-af5f-7f2b50d0dd47" {
		t.Errorf("uuid = %v", got)
	}
	// 带密码的照旧 uuid+password
	proxies, err = ConvertsV2Ray([]byte("tuic://6ab4e475-888d-4005-af5f-7f2b50d0dd47:pw@1.2.3.4:443#n2"))
	if err != nil || len(proxies) != 1 {
		t.Fatalf("转换失败: %v", err)
	}
	if proxies[0]["uuid"] == nil || proxies[0]["password"] != "pw" {
		t.Errorf("应写 uuid+password: %v", proxies[0])
	}
	// 非 UUID（legacy v4 token）仍走 token
	proxies, err = ConvertsV2Ray([]byte("tuic://legacy-token-value@1.2.3.4:443#n3"))
	if err != nil || len(proxies) != 1 {
		t.Fatalf("转换失败: %v", err)
	}
	if proxies[0]["token"] != "legacy-token-value" {
		t.Errorf("legacy token 应保留 token 形式: %v", proxies[0])
	}
}

// TestParseXHTTPExtraDownloadSettings 校验 xray downloadSettings → mihomo
// xhttp-opts.download-settings 的字段映射（address→server、公钥→reality-opts 等）。
func TestParseXHTTPExtraDownloadSettings(t *testing.T) {
	extra := map[string]any{
		"downloadSettings": map[string]any{
			"address":  "dl.example.com",
			"port":     float64(8443),
			"security": "reality",
			"realitySettings": map[string]any{
				"serverName":  "www.example.com",
				"password":    "PUBKEY",
				"shortId":     "abcd",
				"fingerprint": "chrome",
			},
			"xhttpSettings": map[string]any{
				"path": "/down",
				"extra": map[string]any{
					"xmux": map[string]any{"maxConcurrency": "8-16"},
				},
			},
		},
	}
	opts := map[string]any{}
	parseXHTTPExtra(extra, opts)

	ds, ok := opts["download-settings"].(map[string]any)
	if !ok {
		t.Fatalf("未生成 download-settings: %#v", opts)
	}
	if ds["server"] != "dl.example.com" || ds["port"] != 8443 || ds["tls"] != true {
		t.Errorf("基础字段映射错误: %#v", ds)
	}
	if ds["servername"] != "www.example.com" || ds["client-fingerprint"] != "chrome" {
		t.Errorf("TLS 字段映射错误: %#v", ds)
	}
	ro, _ := ds["reality-opts"].(map[string]any)
	if ro["public-key"] != "PUBKEY" || ro["short-id"] != "abcd" {
		t.Errorf("reality-opts 映射错误: %#v", ds)
	}
	if ro["support-x25519mlkem768"] != true {
		t.Errorf("xhttp download-settings 的 REALITY 必须带 support-x25519mlkem768: %#v", ds)
	}
	if ds["path"] != "/down" {
		t.Errorf("path 映射错误: %#v", ds)
	}
	if reuse, _ := ds["reuse-settings"].(map[string]any); reuse["max-concurrency"] != "8-16" {
		t.Errorf("reuse-settings 映射错误: %#v", ds)
	}
}

// 分享链接的 ech= 参数要转成 mihomo 的 ech-opts（mihomo 订阅由链接转换而来，
// 缺这步 mihomo 订阅永远不带 ECH）。
func TestVlessLinkECHToMihomo(t *testing.T) {
	link := "vless://00000000-0000-0000-0000-000000000001@1.2.3.4:443?security=tls&sni=example.com&ech=AEb%2BDQBCAAAgACBNAUAMb9tfGiJwzCa0A7mmwNz1Fr5Ex6CRVNKdUEVkMgAMAAEAAQABAAIAAQADAAtleGFtcGxlLmNvbQAA#ech-test"
	proxies, err := ConvertsV2Ray([]byte(link))
	if err != nil || len(proxies) == 0 {
		t.Fatalf("转换失败: %v", err)
	}
	opts, ok := proxies[0]["ech-opts"].(map[string]any)
	if !ok || opts["enable"] != true {
		t.Fatalf("ech-opts 缺失: %v", proxies[0])
	}
	if cfg, _ := opts["config"].(string); !strings.HasPrefix(cfg, "AEb+DQBC") {
		t.Fatalf("ech-opts.config = %q", cfg)
	}
}

// hysteria2 / tuic 链接的 ech= 同样要转成 ech-opts（mihomo 两种 QUIC 协议都支持）。
func TestQuicLinksECHToMihomo(t *testing.T) {
	ech := url.QueryEscape("AEb+DQBCAAAgACBNAUAMb9tfGiJwzCa0A7mmwNz1Fr5Ex6CRVNKdUEVkMgAMAAEAAQABAAIAAQADAAtleGFtcGxlLmNvbQAA")
	links := []string{
		"hysteria2://pass@1.2.3.4:443?sni=example.com&ech=" + ech + "#hy2",
		"tuic://00000000-0000-0000-0000-000000000001:pass@1.2.3.4:443?sni=example.com&ech=" + ech + "&alpn=h3#tuic",
	}
	proxies, err := ConvertsV2Ray([]byte(strings.Join(links, "\n")))
	if err != nil || len(proxies) != 2 {
		t.Fatalf("转换失败: %v / %d", err, len(proxies))
	}
	for _, p := range proxies {
		opts, ok := p["ech-opts"].(map[string]any)
		if !ok || opts["enable"] != true {
			t.Fatalf("%s 缺 ech-opts: %v", p["type"], p)
		}
	}
}
