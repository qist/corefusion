package proxy

import (
	"strings"
	"testing"

	"corefusion/internal/model/entity"
)

// SNI 总开关关闭时，Caddy 不能再生成任何 SNI 规则（含显式/派生 fallback）。
func TestCaddySNIRulesSkippedWhenMasterSwitchOff(t *testing.T) {
	sites := []entity.CaddySite{
		{ServerID: 2, Domain: "fallback", Template: "sni", Path: "443", SNITarget: "127.0.0.1:8443", LocalPort: "8443", Enabled: true},
		{ServerID: 2, Domain: "a.example.com", Template: "sni", Path: "443", SNITarget: "127.0.0.1:9001", Enabled: true},
	}
	cfg := generateCaddyFor(t, newCaddyTestManager(t, sites, map[string]string{
		"proxy.sni_enabled.2": "false",
	}))
	if strings.Contains(cfg, "layer4") || strings.Contains(cfg, "fallback ->") {
		t.Fatalf("SNI 关闭时不应生成 SNI/layer4 规则：\n%s", cfg)
	}

	cfg = generateCaddyFor(t, newCaddyTestManager(t, sites, map[string]string{
		"proxy.sni_enabled.2": "true",
	}))
	if !strings.Contains(cfg, "layer4") {
		t.Fatalf("SNI 开启时应生成 layer4 规则：\n%s", cfg)
	}
}

// SNI 总开关关闭时，Nginx 不能生成 stream SNI 分流。
func TestNginxSNIRulesSkippedWhenMasterSwitchOff(t *testing.T) {
	sites := []entity.NginxSite{
		{ServerID: 2, Domain: "fallback", Template: "sni", Path: "443", SNITarget: "127.0.0.1:8443", LocalPort: "8443", Enabled: true},
	}
	cfg := generateFor(t, newNginxTestManager(t, sites, `{"stream_sni_enabled":false}`))
	if strings.Contains(cfg, "stream {") || strings.Contains(cfg, "ssl_preread") {
		t.Fatalf("SNI 关闭时不应生成 stream SNI 规则：\n%s", cfg)
	}
}
