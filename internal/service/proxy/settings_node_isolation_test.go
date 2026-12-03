package proxy

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// missingErrStore 模拟真实仓储：键不存在时返回 error（而非空值 + nil）。
// 只有这样才能覆盖历史上「缺失 → 回落全局」的分支。
type missingErrStore struct{ m map[string]string }

func (s missingErrStore) GetByKey(_ context.Context, key string) (string, error) {
	v, ok := s.m[key]
	if !ok {
		return "", errors.New("record not found")
	}
	return v, nil
}

func (s missingErrStore) Set(_ context.Context, key, value string) error {
	s.m[key] = value
	return nil
}

// TestNginxSettingsPerNodeIsolation 锁定：远程节点绝不能读到面板本机的
// nginx 设置（监听地址、stream SNI 开关、IPv6 监听等）。
func TestNginxSettingsPerNodeIsolation(t *testing.T) {
	panel := `{"https_listen":"23.254.233.185:443","stream_sni_enabled":true,` +
		`"sni_listen_addr":"23.254.233.185:443","stream_ipv6_listen_addr":"[2607:9d00::21dd:ec81]:443"}`
	store := missingErrStore{m: map[string]string{
		"proxy.nginx_settings":   panel,
		"proxy.nginx_settings.4": `{"https_listen":"0.0.0.0:443"}`,
	}}
	m := &NginxManager{settingStore: store}
	ctx := context.Background()

	// 节点 4 有自己的键：只用自己的值，不继承面板的 stream SNI / IPv6 监听。
	s4, err := m.GetNginxSettingsForServer(ctx, 4)
	if err != nil {
		t.Fatalf("读取节点 4 设置失败：%v", err)
	}
	if s4.HTTPSListen != "0.0.0.0:443" {
		t.Errorf("节点 4 https_listen = %q, 期望自己的 0.0.0.0:443", s4.HTTPSListen)
	}
	if s4.StreamSNIEnabled {
		t.Error("节点 4 未配置 stream SNI，却继承了面板的开启状态")
	}
	if s4.SNIListenAddr == "23.254.233.185:443" || s4.StreamIPv6ListenAddr == "[2607:9d00::21dd:ec81]:443" {
		t.Errorf("节点 4 继承了面板监听地址：%q / %q", s4.SNIListenAddr, s4.StreamIPv6ListenAddr)
	}

	// 节点 5 完全没有自己的键：返回默认值，同样不能回落到面板。
	s5, err := m.GetNginxSettingsForServer(ctx, 5)
	if err != nil {
		t.Fatalf("读取节点 5 设置失败：%v", err)
	}
	if s5.HTTPSListen == "23.254.233.185:443" || s5.StreamSNIEnabled || s5.SNIListenAddr == "23.254.233.185:443" {
		t.Errorf("节点 5 无配置时回落到面板设置：%+v", s5)
	}
}

// TestCaddySNISettingsPerNodeIsolation 锁定：远程节点的 SNI 开关/端口/默认后端
// 只能来自自己的键，缺失时用默认值，绝不继承面板。
func TestCaddySNISettingsPerNodeIsolation(t *testing.T) {
	store := missingErrStore{m: map[string]string{
		"proxy.sni_enabled":          "true",
		"proxy.sni_listen_port":      "8443",
		"proxy.sni_local_port":       "9443",
		"proxy.sni_default_target":   "127.0.0.1:7777",
		"proxy.proxy_protocol_rules": `["10.0.0.0/8"]`,

		"proxy.sni_enabled.4":     "false",
		"proxy.sni_listen_port.4": "443",
	}}
	m := &CaddyManager{settingStore: store}
	ctx := context.Background()

	s4, err := m.GetSNISettingsForServer(ctx, 4)
	if err != nil {
		t.Fatalf("读取节点 4 SNI 设置失败：%v", err)
	}
	if s4.Enabled {
		t.Error("节点 4 显式关闭 SNI，却继承了面板的开启状态")
	}
	if s4.ListenPort != "443" {
		t.Errorf("节点 4 listen_port = %q, 期望自己的 443", s4.ListenPort)
	}
	if s4.LocalPort != "8443" {
		t.Errorf("节点 4 local_port = %q, 缺失时应为默认 8443（不能是面板的 9443）", s4.LocalPort)
	}
	if s4.DefaultTarget != "" {
		t.Errorf("节点 4 default_target = %q, 缺失时应为空（不能是面板的 127.0.0.1:7777）", s4.DefaultTarget)
	}
	if got, want := len(s4.ProxyProtocolRules), 2; got != want {
		t.Errorf("节点 4 proxy_protocol_rules = %v, 缺失时应为默认规则", s4.ProxyProtocolRules)
	}

	s5, err := m.GetSNISettingsForServer(ctx, 5)
	if err != nil {
		t.Fatalf("读取节点 5 SNI 设置失败：%v", err)
	}
	if s5.Enabled || s5.ListenPort != "443" || s5.LocalPort != "8443" || s5.DefaultTarget != "" {
		t.Errorf("节点 5 无配置时回落到面板设置：%+v", s5)
	}
}

// TestNginxLogModePerNodeIsolation 锁定：远程节点没有自己的日志模式时，
// 生成配置不能沿用面板的 off（否则该节点错误日志被丢进 /dev/null）。
func TestNginxLogModePerNodeIsolation(t *testing.T) {
	m := newNginxTestManager(t, nil, `{}`)
	m.settingStore = missingErrStore{m: map[string]string{
		"proxy.log_output_config": `{"nginx":{"mode":"off"}}`,
		"panel.listen_port":       "8080",
	}}
	cfg := generateFor(t, m)
	if strings.Contains(cfg, "error_log /dev/null;") {
		t.Errorf("节点 2 无日志配置，却沿用了面板的 off：\n%s", cfg)
	}
}

// TestCaddyLogModePerNodeIsolation 锁定：caddy 日志模式同样不得跨节点回落。
func TestCaddyLogModePerNodeIsolation(t *testing.T) {
	m := &CaddyManager{settingStore: missingErrStore{m: map[string]string{
		"proxy.log_output_config": `{"caddy":{"mode":"off"}}`,
	}}}
	if got := m.getCaddyLogModeForServer(context.Background(), 2); got != "file" {
		t.Errorf("节点 2 无日志配置时 caddy 模式 = %q, 期望默认 file（不能是面板的 off）", got)
	}
}
