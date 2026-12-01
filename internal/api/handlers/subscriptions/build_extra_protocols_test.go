package subscriptions

import "testing"

// 部分 sing-box 协议把参数放在**入站顶层**（不走 transport/tls），buildExtra 必须按
// 协议透传：少了它会丢可选参数，或让客户端出站缺必填字段（snell 的 version）。
func TestBuildExtraProtocolSpecificFields(t *testing.T) {
	ss := map[string]interface{}{}

	t.Run("snell version", func(t *testing.T) {
		extra := buildExtra(map[string]interface{}{"version": float64(4)}, ss, "snell")
		if extra["version"] != 4 {
			t.Fatalf("snell version 未透传: %v", extra["version"])
		}
	})

	t.Run("tuic", func(t *testing.T) {
		extra := buildExtra(map[string]interface{}{
			"congestion_control": "bbr",
			"udp_relay_mode":     "native",
			"zero_rtt_handshake": true,
		}, ss, "tuic")
		for k, want := range map[string]interface{}{
			"congestion-controller": "bbr",
			"udp-relay-mode":        "native",
			"zero-rtt-handshake":    true,
		} {
			if extra[k] != want {
				t.Errorf("tuic extra[%s] = %v, want %v", k, extra[k], want)
			}
		}
	})

	t.Run("anytls", func(t *testing.T) {
		extra := buildExtra(map[string]interface{}{
			"idle_session_check_interval": "30s",
			"idle_session_timeout":        "30s",
			"min_idle_session":            float64(5),
		}, ss, "anytls")
		for k, want := range map[string]interface{}{
			"idle-session-check-interval": "30s",
			"idle-session-timeout":        "30s",
			"min-idle-session":            5,
		} {
			if extra[k] != want {
				t.Errorf("anytls extra[%s] = %v, want %v", k, extra[k], want)
			}
		}
	})
}

// ECH：sing-box 入站启用 ECH 且保存了密钥时，订阅必须拿到公开的 ECHConfigList。
// 覆盖两条路径：编辑器保存的 _tlsEchConfigPublic（PEM ECH CONFIGS），以及只有
// ech.key（PEM ECH KEYS）时从密钥里推导 Config 字段的历史数据。
func TestECHSubscriptionPropagation(t *testing.T) {
	const configPEM = "-----BEGIN ECH CONFIGS-----\nAEb+DQBCAAAgACBNAUAMb9tfGiJwzCa0A7mmwNz1Fr5Ex6CRVNKdUEVkMgAMAAEA\nAQABAAIAAQADAAtleGFtcGxlLmNvbQAA\n-----END ECH CONFIGS-----\n"
	const keysPEM = "-----BEGIN ECH KEYS-----\nACDoVS0jeWyoaZz6GuOhAgmvfdeFLVw4QaJ1ts7iekoyLABG/g0AQgAAIAAgTQFA\nDG/bXxoicMwmtAO5psDc9Ra+RMegkVTSnVBFZDIADAABAAEAAQACAAEAAwALZXhh\nbXBsZS5jb20AAA==\n-----END ECH KEYS-----\n"

	wantB64 := echConfigListBase64(configPEM)
	if wantB64 == "" {
		t.Fatal("ECH CONFIGS PEM 无法提取")
	}
	if got := echConfigListBase64(keysPEM); got != wantB64 {
		t.Fatalf("从 ECH KEYS 推导的 ECHConfigList 与 ECH CONFIGS 不一致:\n got %s\nwant %s", got, wantB64)
	}

	inbound := map[string]interface{}{
		"type": "vless",
		"tls": map[string]interface{}{
			"enabled":     true,
			"server_name": "example.com",
			"ech":         map[string]interface{}{"enabled": true, "key": []interface{}{keysPEM}},
		},
	}
	ss := singboxToXrayStreamSettings(inbound)
	if got := getString(getMap(ss, "tlsSettings"), "echConfigList", ""); got != wantB64 {
		t.Fatalf("归一后 tlsSettings.echConfigList = %q, want %q", got, wantB64)
	}
	extra := buildExtra(map[string]interface{}{}, ss, "vless")
	echOpts, ok := extra["ech-opts"].(map[string]interface{})
	if !ok || echOpts["enable"] != true || echOpts["config"] != wantB64 {
		t.Fatalf("buildExtra ech-opts = %v", extra["ech-opts"])
	}
}

// xray 入站由 `xray tls ech` 生成的一对值（实测输出）：echServerKeys 是裸 base64，
// 没有 echConfigList 时订阅也要能从 server keys 里推导出公开配置。
func TestECHSubscriptionFromXrayServerKeys(t *testing.T) {
	const configList = "AF7+DQBaAAAgACDLQoirijkPUgowccHAqTDYW74wn51jwekpGW95Oo1jLwAkAAEAAQABAAIAAQADAAIAAQACAAIAAgADAAMAAQADAAIAAwADAAtleGFtcGxlLmNvbQAA"
	const serverKeys = "ACAmi7QFv0WNK8fPKIHsWS6tNskdv7GBjogKlLBqkpDFhQBe/g0AWgAAIAAgy0KIq4o5D1IKMHHBwKkw2Fu+MJ+dY8HpKRlveTqNYy8AJAABAAEAAQACAAEAAwACAAEAAgACAAIAAwADAAEAAwACAAMAAwALZXhhbXBsZS5jb20AAA=="
	if got := echConfigListBase64(serverKeys); got != configList {
		t.Fatalf("从 xray echServerKeys 推导 ECHConfigList 不一致:\n got %s\nwant %s", got, configList)
	}
	ss := map[string]interface{}{
		"security": "tls",
		"tlsSettings": map[string]interface{}{
			"serverName":    "example.com",
			"echServerKeys": serverKeys,
		},
	}
	extra := buildExtra(map[string]interface{}{}, ss, "vless")
	ech, _ := extra["ech-opts"].(map[string]interface{})
	if ech == nil || ech["config"] != configList {
		t.Fatalf("xray echServerKeys 未进订阅 ech-opts: %v", extra["ech-opts"])
	}
}
