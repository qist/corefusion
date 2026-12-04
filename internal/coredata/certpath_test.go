package coredata

import (
	"encoding/json"
	"testing"
)

// 本地 xray 热下发会在面板进程内解析证书路径；../../../certs 必须重写到 dataDir，
// 否则 AddInbound 报 open /certs/...，前端静默失败、运行核心仍是旧配置。
func TestRewriteCertPathsForLocalHotApply(t *testing.T) {
	raw := []byte(`{"streamSettings":{"tlsSettings":{"certificates":[{"certificateFile":"../../../certs/gg/cert.pem","keyFile":"certs/gg/key.pem"}]}}}`)
	out := RewriteCertPaths(raw, "/opt/corefusion/data")
	var cfg map[string]interface{}
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	certs := cfg["streamSettings"].(map[string]interface{})["tlsSettings"].(map[string]interface{})["certificates"].([]interface{})
	c := certs[0].(map[string]interface{})
	if c["certificateFile"] != "/opt/corefusion/data/certs/gg/cert.pem" {
		t.Errorf("certificateFile = %v", c["certificateFile"])
	}
	if c["keyFile"] != "/opt/corefusion/data/certs/gg/key.pem" {
		t.Errorf("keyFile = %v", c["keyFile"])
	}
}

func TestRewriteCertPathsKeepsLocalAbsolute(t *testing.T) {
	raw := []byte(`{"streamSettings":{"tlsSettings":{"certificates":[{"certificateFile":"/opt/corefusion/data/certs/a/cert.pem"}]}}}`)
	out := RewriteCertPaths(raw, "/opt/corefusion/data")
	if !json.Valid(out) {
		t.Fatal("输出不是合法 JSON")
	}
	var cfg map[string]interface{}
	_ = json.Unmarshal(out, &cfg)
	c := cfg["streamSettings"].(map[string]interface{})["tlsSettings"].(map[string]interface{})["certificates"].([]interface{})[0].(map[string]interface{})
	if c["certificateFile"] != "/opt/corefusion/data/certs/a/cert.pem" {
		t.Errorf("绝对路径被改动: %v", c["certificateFile"])
	}
}
