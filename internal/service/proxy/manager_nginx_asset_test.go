package proxy

import "testing"

// 上游 qist/nginx-binaries 从 v1.31.11 起额外发布 apps / bt / fhs 三种
// glibc 变体（5 段命名）。它们解压布局与标准包不同，被当成普通包下载后
// 安装必失败；GitHub API 又恰好把变体排在标准包前面，所以必须显式排除。
func TestStandardNginxAssetName(t *testing.T) {
	for _, tt := range []struct {
		name   string
		distro string
		arch   string
		ok     bool
	}{
		{"nginx_1.31.11_glibc_amd64.tar.gz", "glibc", "amd64", true},
		{"nginx_1.31.11_glibc_arm64.tar.gz", "glibc", "arm64", true},
		{"nginx_1.31.11_musl_amd64.tar.gz", "musl", "amd64", true},
		{"nginx_1.31.11_macos_arm64.tar.gz", "macos", "arm64", true},
		{"nginx_1.31.11_windows_amd64.zip", "windows", "amd64", true},
		{"nginx_1.31.11_apps_glibc_amd64.tar.gz", "", "", false},
		{"nginx_1.31.11_bt_glibc_amd64.tar.gz", "", "", false},
		{"nginx_1.31.11_fhs_glibc_amd64.tar.gz", "", "", false},
		{"nginx_1.31.11_glibc_amd64.tar.gz.sig", "", "", false},
		{"nginx_1.31.11_glibc_amd64.tar.gz.sha256", "", "", false},
		{"nginx_1.31.11_amd64.tar.gz", "", "", false},
	} {
		distro, arch, ok := standardNginxAssetName(tt.name)
		if ok != tt.ok || distro != tt.distro || arch != tt.arch {
			t.Errorf("standardNginxAssetName(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tt.name, distro, arch, ok, tt.distro, tt.arch, tt.ok)
		}
	}
}

func TestIsMatchingNginxBinaryExcludesVariants(t *testing.T) {
	m := &Manager{}
	const (
		linux   = "linux"
		macOS   = "darwin"
		windows = "windows"
	)
	base := []struct {
		name   string
		os     string
		arch   string
		distro string
		want   bool
	}{
		{"nginx_1.31.11_glibc_amd64.tar.gz", linux, "amd64", "ubuntu", true},
		{"nginx_1.31.11_apps_glibc_amd64.tar.gz", linux, "amd64", "ubuntu", false},
		{"nginx_1.31.11_bt_glibc_amd64.tar.gz", linux, "amd64", "ubuntu", false},
		{"nginx_1.31.11_fhs_glibc_amd64.tar.gz", linux, "amd64", "ubuntu", false},
		{"nginx_1.31.11_musl_amd64.tar.gz", linux, "amd64", "alpine", true},
		{"nginx_1.31.11_musl_amd64.tar.gz", linux, "amd64", "ubuntu", false},
		{"nginx_1.31.11_glibc_arm64.tar.gz", linux, "amd64", "ubuntu", false},
		{"nginx_1.31.11_macos_amd64.tar.gz", macOS, "amd64", "", true},
		{"nginx_1.31.11_windows_amd64.zip", windows, "amd64", "", true},
	}
	for _, tt := range base {
		got := m.isMatchingNginxBinary(tt.name, tt.os, tt.arch, tt.distro)
		if got != tt.want {
			t.Errorf("isMatchingNginxBinary(%q, %s/%s, distro=%q) = %v, want %v",
				tt.name, tt.os, tt.arch, tt.distro, got, tt.want)
		}
	}
}
