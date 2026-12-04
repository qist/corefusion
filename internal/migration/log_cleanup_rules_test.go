package migration

import (
	"testing"

	"github.com/qist/sqlite"
	"gorm.io/gorm"

	"corefusion/internal/model/entity"
)

// 老库里针对已停建/不存在表的清理规则必须被清掉，真实表的规则不能动。
func TestRemoveObsoleteLogCleanupRules(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Skipf("内存 SQLite 不可用（跳过）：%v", err)
	}
	if err := db.AutoMigrate(&entity.LogCleanupRule{}); err != nil {
		t.Fatal(err)
	}

	obsolete := []string{
		"traffic_usage_ledger", "traffic_sessions", "security_alerts", "update_jobs",
		"certificate_jobs", "backup_cleanup_jobs", "speed_test_records", "config_snapshots",
	}
	kept := []string{"core_crash_logs", "server_metrics", "subscription_access_logs"}
	for _, name := range append(append([]string{}, obsolete...), kept...) {
		if err := db.Create(&entity.LogCleanupRule{
			Category: "test", Table: name, DisplayName: name, RetainDays: 30, Enabled: true,
			CleanupCron: "0 */6 * * *",
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	removeObsoleteLogCleanupRules(db)

	for _, name := range obsolete {
		var n int64
		db.Model(&entity.LogCleanupRule{}).Where("table_name = ?", name).Count(&n)
		if n != 0 {
			t.Errorf("obsolete rule %q still present", name)
		}
	}
	for _, name := range kept {
		var n int64
		db.Model(&entity.LogCleanupRule{}).Where("table_name = ?", name).Count(&n)
		if n != 1 {
			t.Errorf("kept rule %q count = %d, want 1", name, n)
		}
	}
}

// 新装库的默认规则里不得包含已停建/不存在的表。
func TestSeedDefaultLogCleanupRulesSkipsObsoleteTables(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Skipf("内存 SQLite 不可用（跳过）：%v", err)
	}
	if err := db.AutoMigrate(&entity.LogCleanupRule{}); err != nil {
		t.Fatal(err)
	}

	seedDefaultLogCleanupRules(db)

	var obsolete int64
	db.Model(&entity.LogCleanupRule{}).Where("table_name IN ?", obsoleteLogCleanupTables).Count(&obsolete)
	if obsolete != 0 {
		t.Errorf("seeded %d obsolete cleanup rule(s)", obsolete)
	}

	for _, name := range []string{"core_crash_logs", "server_metrics", "subscription_access_logs", "traffic_quota_reset_logs"} {
		var n int64
		db.Model(&entity.LogCleanupRule{}).Where("table_name = ?", name).Count(&n)
		if n != 1 {
			t.Errorf("expected default rule for %q, count=%d", name, n)
		}
	}
}
