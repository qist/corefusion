package coreconfig

import "testing"

// Vision Seed 的 [2] < [0] 会让 XtlsPadding 算出负 padding，Xray 直接 panic。
// 线上事故样例：[983,743,802,973] 在 contentLen 960 时得到 -16。
func TestNormalizeVisionTestseedFixesNegativePaddingWindow(t *testing.T) {
	settings := map[string]interface{}{
		"testseed": []interface{}{float64(983), float64(743), float64(802), float64(973)},
	}
	if !NormalizeVisionTestseed(settings) {
		t.Fatal("非法 seed 应被修正")
	}
	got, ok := settings["testseed"].([]int)
	if !ok {
		t.Fatalf("testseed 类型错误: %T", settings["testseed"])
	}
	if got[2] < got[0] {
		t.Fatalf("归一化后 [2] 仍小于 [0]: %v", got)
	}
	if got[0] != 983 || got[1] != 743 || got[3] != 973 {
		t.Fatalf("除 [2] 外的值不应被改动: %v", got)
	}
}

func TestNormalizeVisionTestseedClampsInvalidValues(t *testing.T) {
	settings := map[string]interface{}{
		"testseed": []interface{}{float64(0), float64(-5), float64(0), float64(1 << 30)},
	}
	if !NormalizeVisionTestseed(settings) {
		t.Fatal("非法值应被修正")
	}
	got := settings["testseed"].([]int)
	for i, v := range got {
		if v < 1 || v > 1<<20 {
			t.Fatalf("seed[%d]=%d 越界: %v", i, v, got)
		}
	}
	if got[2] < got[0] {
		t.Fatalf("[2] 应 >= [0]: %v", got)
	}
}

func TestNormalizeVisionTestseedKeepsDefault(t *testing.T) {
	settings := map[string]interface{}{
		"testseed": []interface{}{float64(900), float64(500), float64(900), float64(256)},
	}
	if NormalizeVisionTestseed(settings) {
		t.Fatal("默认 seed 不应被改动")
	}
	if got := settings["testseed"].([]interface{})[0]; got != float64(900) {
		t.Fatalf("默认 seed 被改写: %v", got)
	}
}

func TestNormalizeVisionTestseedIgnoresMissingOrShort(t *testing.T) {
	if NormalizeVisionTestseed(map[string]interface{}{}) {
		t.Fatal("没有 testseed 不应改动")
	}
	settings := map[string]interface{}{"testseed": []interface{}{float64(1), float64(2)}}
	if NormalizeVisionTestseed(settings) {
		t.Fatal("长度不足 4 应交给 Xray 默认值，不应改动")
	}
}

// 运行时配置也要兜底：存量入站（DB 里是旧 Rand 产生的非法 seed）在生成
// runtime/xray.jsonc 时必须被修正，否则节点仍会 panic。
func TestCleanInboundFieldsNormalizesVisionSeed(t *testing.T) {
	inbound := map[string]interface{}{
		"settings": map[string]interface{}{
			"testseed": []interface{}{float64(983), float64(743), float64(802), float64(973)},
			"clients":  []interface{}{map[string]interface{}{"id": "11111111-1111-1111-1111-111111111111", "flow": "xtls-rprx-vision"}},
		},
		"streamSettings": map[string]interface{}{"network": "raw", "security": "none"},
	}
	CleanInboundFields(inbound, "ib", "0.0.0.0", "vless", 443, "xray")
	settings := inbound["settings"].(map[string]interface{})
	got := settings["testseed"].([]int)
	if got[2] < got[0] {
		t.Fatalf("运行配置里的 seed 未归一化: %v", got)
	}
}
