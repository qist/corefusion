package proxy

import (
	"context"
	"testing"

	"corefusion/internal/model/entity"
)

// 一键迁移必须支持“旧本地 HTTPS 端口 → 新本地 HTTPS 端口”（8443 → 7443），
// 不能只看公网 443，否则改端口后一个站点都迁不动。
func TestNginxBatchUpdatePortsFromLocalPort(t *testing.T) {
	sites := []entity.NginxSite{
		{ServerID: 2, Domain: "a.example.com", Template: "http", ListenPort: "443", CertPath: "certs/a.pem", Enabled: true},
		{ServerID: 2, Domain: "b.example.com", Template: "http", ListenPort: "8443", CertPath: "certs/b.pem", Enabled: true},
		{ServerID: 2, Domain: "c.example.com", Template: "http", ListenPort: "2053", CertPath: "certs/c.pem", Enabled: true},
		{ServerID: 2, Domain: "reality", Template: "reality", ListenPort: "9443", CertPath: "certs/r.pem", Enabled: true},
	}
	m := newNginxTestManager(t, sites, `{}`)
	ctx := context.Background()

	n, err := m.BatchUpdatePortsFrom(ctx, 2, "7443", "8443", true)
	if err != nil {
		t.Fatalf("迁移失败：%v", err)
	}
	if n != 2 {
		t.Fatalf("应迁移 443 与 8443 两个站点，实际 %d", n)
	}

	got, err := m.siteRepo.List(ctx, 2)
	if err != nil {
		t.Fatalf("读取站点失败：%v", err)
	}
	ports := map[string]string{}
	for _, s := range got {
		ports[s.Domain] = s.ListenPort
	}
	if ports["a.example.com"] != "7443" || ports["b.example.com"] != "7443" {
		t.Errorf("443/8443 站点应迁到 7443：%v", ports)
	}
	if ports["c.example.com"] != "2053" {
		t.Errorf("自定义端口不应被迁移：%v", ports)
	}
	if ports["reality"] != "9443" {
		t.Errorf("Reality 端口不应被迁移：%v", ports)
	}

	// 重复点击迁移必须幂等：已在 7443 的站点不再计入/写库。
	n, err = m.BatchUpdatePortsFrom(ctx, 2, "7443", "8443", true)
	if err != nil {
		t.Fatalf("重复迁移失败：%v", err)
	}
	if n != 0 {
		t.Errorf("已在目标端口的站点不应再次迁移，实际更新 %d", n)
	}
}

// fromPort 为空时（页面刷新后旧端口已不可知）仍应把有证书的 HTTPS 站点迁到新端口。
func TestNginxBatchUpdatePortsFromUnknownSource(t *testing.T) {
	sites := []entity.NginxSite{
		{ServerID: 2, Domain: "a.example.com", Template: "http", ListenPort: "8443", CertPath: "certs/a.pem", Enabled: true},
		{ServerID: 2, Domain: "plain", Template: "http", ListenPort: "80", Enabled: true},
	}
	m := newNginxTestManager(t, sites, `{}`)

	n, err := m.BatchUpdatePortsFrom(context.Background(), 2, "7443", "", true)
	if err != nil {
		t.Fatalf("迁移失败：%v", err)
	}
	if n != 1 {
		t.Fatalf("应只迁移有证书的站点，实际 %d", n)
	}
}
