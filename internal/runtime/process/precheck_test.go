package process

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFakeCore 写一个假核心脚本，按参数决定检查结果。
func writeFakeCore(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fakecore")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// 配置非法：检查器退出非 0 → checked=true + error，调用方拒绝启动。
func TestRunCorePrecheckBlocked(t *testing.T) {
	bin := writeFakeCore(t, `echo 'FATAL[0000] decode config: endpoints[0].headers: json: unknown field "headers"'; exit 1`)
	checked, out, err := runCorePrecheck(context.Background(), "singbox", bin, "/tmp/x.jsonc", t.TempDir(), "")
	if !checked {
		t.Fatal("应执行检查")
	}
	if err == nil {
		t.Fatal("检查失败应返回 error")
	}
	if !strings.Contains(out, "unknown field") {
		t.Fatalf("输出应保留核心报错关键行：%q", out)
	}
}

// 配置合法：退出 0 → checked=true + nil。
func TestRunCorePrecheckPassed(t *testing.T) {
	bin := writeFakeCore(t, `exit 0`)
	checked, _, err := runCorePrecheck(context.Background(), "xray", bin, "/tmp/x.jsonc", t.TempDir(), "")
	if !checked || err != nil {
		t.Fatalf("checked=%v err=%v", checked, err)
	}
}

// 不支持检查的核心：不执行、fail-open。
func TestRunCorePrecheckUnsupportedCore(t *testing.T) {
	bin := writeFakeCore(t, `exit 1`)
	checked, _, err := runCorePrecheck(context.Background(), "mihomo", bin, "/tmp/x.json", t.TempDir(), "")
	if checked || err != nil {
		t.Fatalf("不支持的核心应跳过：checked=%v err=%v", checked, err)
	}
}

// 检查器自身无法执行（二进制不存在）：fail-open，绝不挡住核心。
func TestRunCorePrecheckMissingBinaryFailsOpen(t *testing.T) {
	checked, _, err := runCorePrecheck(context.Background(), "singbox", "/nonexistent/fake", "/tmp/x.jsonc", t.TempDir(), "")
	if checked || err != nil {
		t.Fatalf("检查器异常应 fail-open：checked=%v err=%v", checked, err)
	}
}

// 检查超时：fail-open（不阻断启动）。
func TestRunCorePrecheckTimeoutFailsOpen(t *testing.T) {
	bin := writeFakeCore(t, `sleep 5; exit 0`)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	checked, _, err := runCorePrecheck(ctx, "singbox", bin, "/tmp/x.jsonc", t.TempDir(), "")
	if checked || err != nil {
		t.Fatalf("超时应 fail-open：checked=%v err=%v", checked, err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("超时后不应继续等待子进程")
	}
}

// sanitize 输出：替换配置路径、压缩成单行、最多 6 行。
func TestSanitizePrecheckOutput(t *testing.T) {
	raw := "FATAL[0000] decode config at /a/b.jsonc: unknown field\n\n\nline2\nline3\nline4\nline5\nline6\nline7\n"
	out := sanitizePrecheckOutput(raw, "/a/b.jsonc")
	if strings.Contains(out, "/a/b.jsonc") {
		t.Fatalf("应替换临时路径：%q", out)
	}
	if strings.Contains(out, "\n") {
		t.Fatalf("应为单行：%q", out)
	}
	if strings.Count(out, "|") > 5 {
		t.Fatalf("最多 6 行：%q", out)
	}
}

// xray `-test -config` 按扩展名识别格式：临时文件必须保留 .jsonc，
// 否则写盘前的自检永远报 "Failed to get format"，配置无法落盘/同步。
func TestPrecheckTempPathKeepsFormatExtension(t *testing.T) {
	cases := map[string]string{
		"/data/runtime/xray.jsonc":    "/data/runtime/xray.jsonc.tmp.jsonc",
		"/data/runtime/singbox.jsonc": "/data/runtime/singbox.jsonc.tmp.jsonc",
	}
	for in, want := range cases {
		if got := precheckTempPath(in); got != want {
			t.Errorf("precheckTempPath(%q) = %q, want %q", in, got, want)
		}
	}
}
