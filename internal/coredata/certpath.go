package coredata

import (
	"encoding/json"
	"strings"
)

// RewriteCertPaths 把入站配置里的证书/私钥路径重写到本机 dataDir 下。
//
// 面板保存的入站可能是相对路径（../../../certs/gg/cert.pem）或另一台机器的
// 绝对路径。xray 的 AddInbound 会在**当前进程**里解析并读取证书，路径不对会
// 直接报 "failed to parse certificate: open /certs/...: no such file or directory"，
// 热下发失败后配置只写盘不重启 → UI 显示已保存、运行中的 xray 仍是旧配置。
//
// 处理字段：streamSettings.tlsSettings.certificates[].certificateFile / keyFile。
func RewriteCertPaths(configJSON []byte, dataDir string) []byte {
	if len(configJSON) == 0 || dataDir == "" {
		return configJSON
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(configJSON, &cfg); err != nil {
		return configJSON
	}
	ss, _ := cfg["streamSettings"].(map[string]interface{})
	tls, _ := ss["tlsSettings"].(map[string]interface{})
	certs, _ := tls["certificates"].([]interface{})
	for _, c := range certs {
		cm, _ := c.(map[string]interface{})
		if cm == nil {
			continue
		}
		if v, ok := cm["certificateFile"].(string); ok && v != "" {
			cm["certificateFile"] = rewriteCertPathToLocal(v, dataDir)
		}
		if v, ok := cm["keyFile"].(string); ok && v != "" {
			cm["keyFile"] = rewriteCertPathToLocal(v, dataDir)
		}
	}
	result, err := json.Marshal(cfg)
	if err != nil {
		return configJSON
	}
	return result
}

// rewriteCertPathToLocal 把证书路径统一到 dataDir：
//
//	/opt/corefusion/data/certs/gg/cert.pem → 原样
//	../../../certs/gg/cert.pem             → <dataDir>/certs/gg/cert.pem
//	certs/gg/cert.pem                      → <dataDir>/certs/gg/cert.pem
func rewriteCertPathToLocal(path, dataDir string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return path
	}
	base := strings.TrimRight(strings.TrimSpace(dataDir), "/")
	if base != "" {
		doubled := base + base
		if strings.HasPrefix(path, doubled+"/") {
			return base + strings.TrimPrefix(path, doubled)
		}
		if path == base || strings.HasPrefix(path, base+"/") {
			return path
		}
	}
	if idx := strings.Index(path, "certs/"); idx >= 0 {
		rel := path[idx:]
		if base == "" {
			return rel
		}
		return base + "/" + rel
	}
	return path
}
