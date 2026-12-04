package coreconfig

import "testing"

// 旧版前端把 gecko 参数写成 settings.gecko{min,max}，xray 只认 packetSize，
// 下发前必须归一，否则面板显示"已开启"而核心实际没生效。
func TestCleanInboundFieldsNormalizesLegacySalamanderGecko(t *testing.T) {
	settings := func() map[string]interface{} {
		return map[string]interface{}{
			"password": "pw",
			"gecko":    map[string]interface{}{"min": float64(600), "max": float64(1000)},
		}
	}
	inbound := map[string]interface{}{
		"streamSettings": map[string]interface{}{
			"finalmask": map[string]interface{}{
				"udp": []interface{}{
					map[string]interface{}{"type": "salamander", "settings": settings()},
				},
			},
		},
	}
	CleanInboundFields(inbound, "t", "0.0.0.0", "hysteria", 4443, "xray")
	st := inbound["streamSettings"].(map[string]interface{})["finalmask"].(map[string]interface{})["udp"].([]interface{})[0].(map[string]interface{})["settings"].(map[string]interface{})
	if got := st["packetSize"]; got != "600-1000" {
		t.Fatalf("packetSize = %v, want 600-1000 (settings=%v)", got, st)
	}
	if _, ok := st["gecko"]; ok {
		t.Fatalf("旧 gecko 键应被删除: %v", st)
	}
	if st["password"] != "pw" {
		t.Fatalf("password 应保留: %v", st)
	}
}

func TestCleanInboundFieldsKeepsExistingSalamanderPacketSize(t *testing.T) {
	inbound := map[string]interface{}{
		"streamSettings": map[string]interface{}{
			"finalmask": map[string]interface{}{
				"udp": []interface{}{
					map[string]interface{}{"type": "salamander", "settings": map[string]interface{}{
						"password":   "pw",
						"packetSize": "512-1200",
						"gecko":      map[string]interface{}{"min": float64(1), "max": float64(2)},
					}},
				},
			},
		},
	}
	CleanInboundFields(inbound, "t", "0.0.0.0", "hysteria", 4443, "xray")
	st := inbound["streamSettings"].(map[string]interface{})["finalmask"].(map[string]interface{})["udp"].([]interface{})[0].(map[string]interface{})["settings"].(map[string]interface{})
	if st["packetSize"] != "512-1200" {
		t.Fatalf("已存在的 packetSize 不应被覆盖: %v", st)
	}
	if _, ok := st["gecko"]; ok {
		t.Fatalf("遗留 gecko 键应被删除: %v", st)
	}
}

// 旧数据里 min/max 写反时也要修正成合法区间，而不是静默关掉 gecko。
func TestCleanInboundFieldsSwapsReversedGeckoRange(t *testing.T) {
	inbound := map[string]interface{}{
		"streamSettings": map[string]interface{}{
			"finalmask": map[string]interface{}{
				"udp": []interface{}{
					map[string]interface{}{"type": "salamander", "settings": map[string]interface{}{
						"password": "pw",
						"gecko":    map[string]interface{}{"min": float64(1000), "max": float64(600)},
					}},
				},
			},
		},
	}
	CleanInboundFields(inbound, "t", "0.0.0.0", "hysteria", 443, "xray")
	st := inbound["streamSettings"].(map[string]interface{})["finalmask"].(map[string]interface{})["udp"].([]interface{})[0].(map[string]interface{})["settings"].(map[string]interface{})
	if st["packetSize"] != "600-1000" {
		t.Fatalf("packetSize = %v, want 600-1000", st["packetSize"])
	}
}
