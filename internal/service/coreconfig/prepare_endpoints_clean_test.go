package coreconfig

import "testing"

// 存量 wireguard 端点曾整体混入 masque/表单字段（headers/path/tls_*/server_port
// 等），sing-box strict decode 会逐个 unknown field FATAL；按白名单整体清洗。
func TestCleanSingboxEndpointsStripsUnsupportedPathMTU(t *testing.T) {
	full := mustJSON(t, `{
		"endpoints": [
			{"type":"wireguard","tag":"wg0","system":true,"name":"WireGuard-123456",
			 "private_key":"k","address":["10.0.0.2/32"],"peers":[{"public_key":"p"}],
			 "disable_path_mtu_discovery":true,"headers":[{"name":"a","value":"b"}],
			 "path":"/","password":"x","username":"u","version":3,"server_port":443,
			 "tls_enabled":true,"tls_alpn":["h3"],"keep_alive_period":"10s",
			 "_public_key":"abc","public_key":"abc"},
			{"type":"masque-client","tag":"m0","version":3,"disable_path_mtu_discovery":true}
		]
	}`)
	cleanSingboxEndpoints(full)

	eps := full["endpoints"].([]interface{})
	wg := eps[0].(map[string]interface{})
	if _, has := wg["disable_path_mtu_discovery"]; has {
		t.Error("wireguard 端点不应保留 disable_path_mtu_discovery")
	}
	if _, has := wg["_public_key"]; has {
		t.Error("内部字段 _public_key 应被剔除")
	}
	if _, has := wg["public_key"]; has {
		t.Error("wireguard 顶层 public_key 应被剔除")
	}
	if name, _ := wg["name"].(string); name == "WireGuard-123456" {
		t.Errorf("网卡名应被规范化为 ≤15 字符，got %q", name)
	}

	// wireguard 合法字段必须保留
	for _, k := range []string{"private_key", "address", "peers", "system", "tag"} {
		if _, has := wg[k]; !has {
			t.Errorf("wireguard 合法字段 %q 不应被剔除", k)
		}
	}

	masque := eps[1].(map[string]interface{})
	if _, has := masque["disable_path_mtu_discovery"]; !has {
		t.Error("masque（HTTP3）端点的 disable_path_mtu_discovery 是合法字段，不应剔除")
	}
}
