package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qist/sqlite"
	"gorm.io/gorm"
)

// 用真实库的副本验证重签内容同步：sing-box / xray / endpoint 三种形态的
// 内嵌 PEM 都要被替换，未绑定 _certBind 的行不动。
func TestSyncEmbeddedCertContent(t *testing.T) {
	src := "/opt/corefusion/data/sqlite/app.db"
	if _, err := os.Stat(src); err != nil {
		t.Skipf("本地库不存在，跳过: %v", err)
	}
	tmp, err := os.CreateTemp("", "certsync-*.db")
	if err != nil {
		t.Fatal(err)
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	copyDB(tmp.Name(), src)

	db, err := sql.Open("sqlite", tmp.Name())
	if err != nil {
		t.Fatal(err)
	}
	gdb, err := gorm.Open(sqlite.Open(tmp.Name()), &gorm.Config{})
	if err != nil {
		t.Skipf("gorm sqlite 打开失败: %v", err)
	}

	ctx := context.Background()
	const certID = 987654321
	const certPEM = "-----BEGIN CERTIFICATE-----\nNEWCERTLINE1\nNEWCERTLINE2\n-----END CERTIFICATE-----\n"
	const keyPEM = "-----BEGIN PRIVATE KEY-----\nNEWKEYLINE1\n-----END PRIVATE KEY-----\n"

	insert := func(table string, id int64, cfg map[string]interface{}) {
		b, _ := json.Marshal(cfg)
		// 按表补 NOT NULL 的必填列（core_type / server_id / protocol 等）
		cols := map[string]string{
			"inbound_configs":  "(id, core_type, server_id, protocol, tag, listen, port, enabled, created_at, updated_at, config_json)",
			"endpoint_configs": "(id, core_type, server_id, endpoint_type, tag, enabled, created_at, updated_at, config_json)",
		}
		vals := map[string][]interface{}{}
		if table == "inbound_configs" {
			proto := "vless"
			if cfg["type"] == "anytls" {
				proto = "anytls"
			}
			core := "singbox"
			if _, ok := cfg["settings"]; ok {
				core = "xray"
			}
			vals[table] = []interface{}{id, core, int64(1), proto, cfg["tag"], "0.0.0.0", int64(443), 1, time.Now(), time.Now(), string(b)}
		} else {
			vals[table] = []interface{}{id, "singbox", int64(1), cfg["type"], cfg["tag"], 1, time.Now(), time.Now(), string(b)}
		}
		if _, err := db.Exec("INSERT INTO "+table+" "+cols[table]+" VALUES ("+strings.Repeat("?,", len(vals[table])-1)+"?)", vals[table]...); err != nil {
			t.Fatalf("insert %s: %v", table, err)
		}
	}
	mustHaveTable := func(table string) bool {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&name)
		return err == nil
	}
	if !mustHaveTable("inbound_configs") || !mustHaveTable("endpoint_configs") {
		t.Skip("库缺少 inbound_configs/endpoint_configs 表，跳过")
	}

	// sing-box 形态：tls.certificate/key 内嵌 + 绑定
	insert("inbound_configs", 990001, map[string]interface{}{
		"type": "anytls", "tag": "sb-bound",
		"_certBind": map[string]interface{}{"id": float64(certID), "name": "t"},
		"tls": map[string]interface{}{
			"enabled": true, "server_name": "old.example.com",
			"certificate": []interface{}{"-----BEGIN CERTIFICATE-----", "OLDCERT", "-----END CERTIFICATE-----"},
			"key":         []interface{}{"-----BEGIN PRIVATE KEY-----", "OLDKEY", "-----END PRIVATE KEY-----"},
		},
	})
	// xray 形态：streamSettings.tls.certificates[0] 内嵌 + 绑定
	insert("inbound_configs", 990002, map[string]interface{}{
		"protocol": "vless", "tag": "xray-bound",
		"_certBind": map[string]interface{}{"id": float64(certID)},
		"settings":  map[string]interface{}{"clients": []interface{}{}},
		"streamSettings": map[string]interface{}{
			"network": "raw", "security": "tls",
			"tls": map[string]interface{}{
				"serverName": "old.example.com",
				"certificates": []interface{}{map[string]interface{}{
					"certificate": []interface{}{"-----BEGIN CERTIFICATE-----", "OLDCERT"},
					"key":         []interface{}{"-----BEGIN PRIVATE KEY-----", "OLDKEY"},
				}},
			},
		},
	})
	// 未绑定的 sing-box 行：必须保持原样
	insert("inbound_configs", 990003, map[string]interface{}{
		"type": "anytls", "tag": "sb-unbound",
		"tls": map[string]interface{}{
			"enabled":     true,
			"certificate": []interface{}{"-----BEGIN CERTIFICATE-----", "OLDCERT"},
			"key":         []interface{}{"-----BEGIN PRIVATE KEY-----", "OLDKEY"},
		},
	})
	// 端点（sing-box 形态）：masque-server TLS 内嵌 + 绑定
	insert("endpoint_configs", 990004, map[string]interface{}{
		"type": "masque-server", "tag": "ep-bound",
		"_certBind": map[string]interface{}{"id": float64(certID)},
		"tls": map[string]interface{}{
			"enabled":     true,
			"certificate": []interface{}{"-----BEGIN CERTIFICATE-----", "OLDCERT"},
			"key":         []interface{}{"-----BEGIN PRIVATE KEY-----", "OLDKEY"},
		},
	})

	n, err := SyncEmbeddedCertContent(ctx, gdb, certID, certPEM, keyPEM)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if n != 3 {
		t.Fatalf("updated = %d, want 3", n)
	}

	readCfg := func(table string, id int64) map[string]interface{} {
		var raw string
		if err := db.QueryRow("SELECT config_json FROM "+table+" WHERE id=?", id).Scan(&raw); err != nil {
			t.Fatalf("read %s/%d: %v", table, id, err)
		}
		plain := DecryptConfigJSON(raw)
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(plain), &m); err != nil {
			t.Fatalf("unmarshal %s/%d: %v", table, id, err)
		}
		return m
	}
	assertLines := func(v interface{}, label string) {
		arr, ok := v.([]interface{})
		if !ok || len(arr) == 0 {
			t.Fatalf("%s: 不是行数组: %v", label, v)
		}
		first, _ := arr[0].(string)
		if first != "-----BEGIN CERTIFICATE-----" || arr[1] != "NEWCERTLINE1" {
			t.Fatalf("%s: 内容未更新: %v", label, arr)
		}
	}

	// sing-box 入站
	sb := readCfg("inbound_configs", 990001)
	tlsM := sb["tls"].(map[string]interface{})
	assertLines(tlsM["certificate"], "singbox tls.certificate")
	if k, _ := tlsM["key"].([]interface{}); k[1] != "NEWKEYLINE1" {
		t.Fatalf("singbox tls.key 未更新: %v", k)
	}
	if sb["_tlsCertMode"] != "content" || sb["_tlsCertContent"] == "" {
		t.Fatalf("singbox 内部字段未写: %v %v", sb["_tlsCertMode"], sb["_tlsCertContent"])
	}

	// xray 入站
	xr := readCfg("inbound_configs", 990002)
	ss := xr["streamSettings"].(map[string]interface{})
	certs := ss["tls"].(map[string]interface{})["certificates"].([]interface{})
	assertLines(certs[0].(map[string]interface{})["certificate"], "xray certificates[0].certificate")
	if xr["_certificateContent"] == "" {
		t.Fatal("xray _certificateContent 未写")
	}

	// 未绑定的行不动
	un := readCfg("inbound_configs", 990003)
	old := un["tls"].(map[string]interface{})["certificate"].([]interface{})
	if old[1] != "OLDCERT" {
		t.Fatal("未绑定的行被误改")
	}

	// 端点
	ep := readCfg("endpoint_configs", 990004)
	assertLines(ep["tls"].(map[string]interface{})["certificate"], "endpoint tls.certificate")
	if ep["_tlsCertMode"] != "content" {
		t.Fatal("endpoint _tlsCertMode 未写")
	}
}

func copyDB(dst, src string) {
	in, err := os.Open(src)
	if err != nil {
		return
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return
	}
	defer out.Close()
	buf := make([]byte, 1<<20)
	for {
		n, err := in.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
		}
		if err != nil {
			break
		}
	}
}
