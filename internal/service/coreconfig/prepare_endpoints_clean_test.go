package coreconfig

import "testing"

// 存量 wireguard 端点带了 disable_path_mtu_discovery（旧面板版本写入），
// 该字段只属于 masque/QUIC 端点，直接下发会让 sing-box strict decode FATAL。
func TestCleanSingboxEndpointsStripsUnsupportedPathMTU(t *testing.T) {
	full := mustJSON(t, `{
		"endpoints": [
			{"type":"wireguard","tag":"wg0","system":true,"name":"WireGuard-123456",
			 "disable_path_mtu_discovery":true,"_public_key":"abc","public_key":"abc"},
			{"type":"masque","tag":"m0","version":3,"disable_path_mtu_discovery":true}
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

	masque := eps[1].(map[string]interface{})
	if _, has := masque["disable_path_mtu_discovery"]; !has {
		t.Error("masque（HTTP3）端点的 disable_path_mtu_discovery 是合法字段，不应剔除")
	}
}
