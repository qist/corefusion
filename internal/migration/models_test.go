package migration

import (
	"fmt"
	"testing"

	"github.com/qist/sqlite"
	"gorm.io/gorm"
)

// TestModelsUnique 防止模型清单再次漂移：
// 1) 不能有重复模型（重复 AutoMigrate 会做无用功）；
// 2) 表名必须唯一；
// 3) 数量守住 —— 目前 113 个模型，少一个就说明又漏表了。
func TestModelsUnique(t *testing.T) {
	models := Models()
	if len(models) != 113 {
		t.Fatalf("Models() has %d models, want 113 (update this test when adding a model intentionally)", len(models))
	}

	seenType := make(map[string]struct{}, len(models))
	seenTable := make(map[string]struct{}, len(models))
	for _, m := range models {
		if m == nil {
			t.Fatal("Models() contains nil model")
		}
		typeName := fmt.Sprintf("%T", m)
		if _, ok := seenType[typeName]; ok {
			t.Fatalf("duplicate model type %q in Models()", typeName)
		}
		seenType[typeName] = struct{}{}

		if namer, ok := m.(interface{ TableName() string }); ok {
			tn := namer.TableName()
			if _, dup := seenTable[tn]; dup {
				t.Fatalf("duplicate table %q in Models()", tn)
			}
			seenTable[tn] = struct{}{}
		}
	}
}

// 已废弃的遗留表不得再出现在新装库的建表清单里。
// 旧库的表不会被 AutoMigrate 删除，历史迁移仍可用 raw SQL 读取。
func TestLegacyTablesNotCreated(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Skipf("内存 SQLite 不可用（跳过）：%v", err)
	}
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatalf("AutoMigrate(Models()): %v", err)
	}
	for _, table := range []string{
		"plans",
		"plan_nodes",
		"traffic_quotas",
		"traffic_usage_summary",
		"service_ip_bans",
		"traffic_usage_ledger",
		"traffic_sessions",
		"service_access_policies",
		"nodes",
	} {
		if db.Migrator().HasTable(table) {
			t.Errorf("legacy table %q should not be created by Models()", table)
		}
	}
}
