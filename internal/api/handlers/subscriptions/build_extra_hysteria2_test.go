package subscriptions

import (
	"encoding/json"
	"testing"
)

// buildExtra 是 singbox_json 订阅的节点来源：hy2 的混淆 / BBR / 动态端口必须
// 落到 Extra 上，否则订阅里的 hy2 就是"能连但参数不全"的裸节点（分享链接却正常）。
func TestBuildExtraHysteria2(t *testing.T) {
	raw := `{
	  "tag": "inbound-hysteria-51071",
	  "protocol": "hysteria",
	  "settings": {"clients": [{"auth": "AUTH", "email": "u@x.com"}], "version": 2},
	  "streamSettings": {
	    "network": "hysteria",
	    "security": "tls",
	    "tlsSettings": {"serverName": "www.example.com", "alpn": ["h3"]},
	    "hysteriaSettings": {"version": 2, "obfs": "salamander", "obfsPassword": "OBFS", "hopPorts": "10000-19999"},
	    "finalmask": {"quicParams": {"congestion": "bbr", "bbrProfile": "conservative", "maxIdleTimeout": 30}}
	  }
	}`
	var config map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatal(err)
	}
	extra := buildExtra(config, getMap(config, "streamSettings"), "hysteria")

	for key, want := range map[string]interface{}{
		"obfs":             "salamander",
		"obfs-password":    "OBFS",
		"ports":            "10000-19999",
		"bbr-profile":      "conservative",
		"max-idle-timeout": 30,
	} {
		if extra[key] != want {
			t.Errorf("Extra[%s] = %v, want %v", key, extra[key], want)
		}
	}
	if _, has := extra["finalmask"]; !has {
		t.Error("Extra 缺 finalmask（xray 订阅需要它）")
	}
	// bbr 拥塞下不应把 brutalUp/Down 转成 up/down —— 会让客户端反过来请求 brutal，
	// 与服务端设定的 bbr_profile 冲突。
	if v, has := extra["up"]; has {
		t.Errorf("bbr 拥塞不应下发 up: %v", v)
	}
}

// 旧版编辑器把 gecko 写成 settings.gecko{min,max}，xray 只认 packetSize。
// 订阅侧必须归一，并给 sing-box / mihomo 下发显式 gecko + 包长。
func TestBuildExtraHysteria2GeckoLegacy(t *testing.T) {
	raw := `{
	  "tag": "inbound-hysteria-4443",
	  "protocol": "hysteria",
	  "settings": {"clients": [{"auth": "AUTH", "email": "u@x.com"}], "version": 2},
	  "streamSettings": {
	    "network": "hysteria",
	    "security": "tls",
	    "tlsSettings": {"serverName": "www.example.com", "alpn": ["h3"]},
	    "hysteriaSettings": {"version": 2},
	    "finalmask": {"udp": [{"type": "salamander", "settings": {"password": "PW", "gecko": {"min": 600, "max": 1000}}}]}
	  }
	}`
	var config map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatal(err)
	}
	extra := buildExtra(config, getMap(config, "streamSettings"), "hysteria")

	for key, want := range map[string]interface{}{
		"obfs":                 "gecko",
		"obfs-password":        "PW",
		"obfs-min-packet-size": 600,
		"obfs-max-packet-size": 1000,
	} {
		if extra[key] != want {
			t.Errorf("Extra[%s] = %v, want %v", key, extra[key], want)
		}
	}
	fm, _ := extra["finalmask"].(map[string]interface{})
	udp, _ := fm["udp"].([]interface{})
	if len(udp) != 1 {
		t.Fatalf("finalmask.udp = %v", fm["udp"])
	}
	st, _ := udp[0].(map[string]interface{})["settings"].(map[string]interface{})
	if st["packetSize"] != "600-1000" {
		t.Errorf("finalmask packetSize = %v, want 600-1000", st["packetSize"])
	}
	if _, has := st["gecko"]; has {
		t.Errorf("旧 gecko 键应被删除: %v", st)
	}
}

// sing-box 入站的 gecko 包长在 obfs.min/max_packet_size，归一后必须保留，
// 否则分享链接只能带 obfs=gecko、丢了独立包长。
func TestHysteriaViewSettingsCarriesGeckoPacketSize(t *testing.T) {
	cfg := map[string]interface{}{
		"type": "hysteria2",
		"obfs": map[string]interface{}{
			"type": "gecko", "password": "PW",
			"min_packet_size": float64(600), "max_packet_size": float64(1000),
		},
	}
	hy := hysteriaViewSettings(cfg)
	if hy["obfs"] != "gecko" || hy["obfs_password"] != "PW" {
		t.Fatalf("obfs 归一不对: %v", hy)
	}
	if hy["obfs_min_packet_size"] != 600 || hy["obfs_max_packet_size"] != 1000 {
		t.Fatalf("包长丢失: %v", hy)
	}
}

// sing-box 侧存的 salamander + 超限包长：归一必须升级成 gecko 并夹到 1200。
func TestHysteriaViewSettingsClampsSingboxGecko(t *testing.T) {
	cfg := map[string]interface{}{
		"type": "hysteria2",
		"obfs": map[string]interface{}{
			"type": "salamander", "password": "PW",
			"min_packet_size": float64(662), "max_packet_size": float64(2039),
		},
	}
	hy := hysteriaViewSettings(cfg)
	if hy["obfs"] != "gecko" || hy["obfs_min_packet_size"] != 662 || hy["obfs_max_packet_size"] != 1200 {
		t.Fatalf("sing-box gecko 未升级/夹紧: %v", hy)
	}
}
