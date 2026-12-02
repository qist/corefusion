package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// SyncEmbeddedCertContent 在证书重签后，把**内嵌**了该证书 PEM 的入站/端点配置
// 同步为新内容，返回更新的条数。
//
// 背景：TLS 证书有「文件路径 / 证书内容」两种来源。文件路径模式重签后无需处理 ——
// 重签分发（CertDistributor.OnCertificateRenewed）会把新文件推到节点同一路径；
// 但**内容模式**把 PEM 烤进了 config_json，重签不会自动更新 → 节点继续用旧证书，
// 直到过期失效。这里按 `_certBind.id` 绑定关系找出这些配置并刷新内嵌 PEM。
//
// 匹配不到 `_certBind` 的历史数据无法可靠对应到证书（内容可能与别的证书相同），
// 保持不动；前端选证书时会写入绑定。
func SyncEmbeddedCertContent(ctx context.Context, db *gorm.DB, certID int64, certPEM, keyPEM string) (int, error) {
	certLines := splitPEMLines(certPEM)
	keyLines := splitPEMLines(keyPEM)
	if len(certLines) == 0 || len(keyLines) == 0 {
		return 0, fmt.Errorf("renewed cert/key PEM is empty, skip embedded-content sync")
	}

	updated := 0
	type row struct {
		ID         int64
		ConfigJSON string
	}

	// 入站：xray（settings + streamSettings.tls.certificates）与 sing-box（type + tls）两种形态
	var inbounds []row
	if err := db.WithContext(ctx).Table("inbound_configs").Select("id, config_json").Find(&inbounds).Error; err != nil {
		return updated, err
	}
	for _, r := range inbounds {
		plain := DecryptConfigJSON(r.ConfigJSON)
		var cfg map[string]interface{}
		if err := json.Unmarshal([]byte(plain), &cfg); err != nil {
			continue
		}
		if !boundToCert(cfg, certID) {
			continue
		}
		changed := false
		// sing-box 形态：tls.certificate / tls.key
		if tls, ok := cfg["tls"].(map[string]interface{}); ok {
			if _, has := tls["certificate"]; has {
				tls["certificate"] = certLines
				changed = true
			}
			if _, has := tls["key"]; has {
				tls["key"] = keyLines
				changed = true
			}
			if changed {
				cfg["_tlsCertMode"] = "content"
				cfg["_tlsCertContent"] = certPEM
				cfg["_tlsKeyContent"] = keyPEM
			}
		}
		// xray 形态：streamSettings.tls.certificates[0].certificate / key
		if ss, ok := cfg["streamSettings"].(map[string]interface{}); ok {
			if tls, ok := ss["tls"].(map[string]interface{}); ok {
				if certs, ok := tls["certificates"].([]interface{}); ok && len(certs) > 0 {
					if c0, ok := certs[0].(map[string]interface{}); ok {
						if _, has := c0["certificate"]; has {
							c0["certificate"] = certLines
							changed = true
						}
						if _, has := c0["key"]; has {
							c0["key"] = keyLines
							changed = true
						}
						if changed {
							cfg["_certMode"] = "content"
							cfg["_certificateContent"] = certPEM
							cfg["_keyContent"] = keyPEM
						}
					}
				}
			}
		}
		if !changed {
			continue
		}
		if err := saveConfigJSON(ctx, db, "inbound_configs", r.ID, cfg); err != nil {
			return updated, err
		}
		updated++
	}

	// 端点（sing-box 形态：openvpn-server / masque-server 的 tls.certificate / tls.key）
	var endpoints []row
	if err := db.WithContext(ctx).Table("endpoint_configs").Select("id, config_json").Find(&endpoints).Error; err != nil {
		return updated, err
	}
	for _, r := range endpoints {
		plain := DecryptConfigJSON(r.ConfigJSON)
		var cfg map[string]interface{}
		if err := json.Unmarshal([]byte(plain), &cfg); err != nil {
			continue
		}
		if !boundToCert(cfg, certID) {
			continue
		}
		tls, ok := cfg["tls"].(map[string]interface{})
		if !ok {
			continue
		}
		changed := false
		if _, has := tls["certificate"]; has {
			tls["certificate"] = certLines
			changed = true
		}
		if _, has := tls["key"]; has {
			tls["key"] = keyLines
			changed = true
		}
		if !changed {
			continue
		}
		cfg["_tlsCertMode"] = "content"
		cfg["_tlsCertContent"] = certPEM
		cfg["_tlsKeyContent"] = keyPEM
		if err := saveConfigJSON(ctx, db, "endpoint_configs", r.ID, cfg); err != nil {
			return updated, err
		}
		updated++
	}

	return updated, nil
}

// boundToCert 判断配置是否绑定了指定证书（_certBind.id，JSON 里可能是 float64 / 字符串）。
func boundToCert(cfg map[string]interface{}, certID int64) bool {
	bind, ok := cfg["_certBind"].(map[string]interface{})
	if !ok {
		return false
	}
	switch v := bind["id"].(type) {
	case float64:
		return int64(v) == certID
	case string:
		return v == fmt.Sprint(certID)
	case json.Number:
		return v.String() == fmt.Sprint(certID)
	}
	return false
}

func saveConfigJSON(ctx context.Context, db *gorm.DB, table string, id int64, cfg map[string]interface{}) error {
	plain, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Table(table).Where("id = ?", id).
		Update("config_json", EncryptConfigJSON(string(plain))).Error
}

// splitPEMLines 把 PEM 文本拆成逐行数组（certificate/key 都是 Listable[string]）。
// 保留 PEM 结构行，去掉空行与行尾空白。
func splitPEMLines(pem string) []string {
	lines := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(pem, "\r\n", "\n"), "\n") {
		l = strings.TrimRight(l, " \t")
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	return lines
}
