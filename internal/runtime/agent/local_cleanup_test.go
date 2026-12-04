package agent

import (
	"context"
	"testing"
	"time"

	"github.com/qist/sqlite"
	"gorm.io/gorm"

	"corefusion/internal/model/entity"
)

func newCleanupTestAgent(t *testing.T) (*LocalAgent, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Skipf("内存 SQLite 不可用（跳过）：%v", err)
	}
	if err := db.AutoMigrate(&entity.ConfigSnapshot{}, &entity.CoreCrashLog{}, &entity.LogRotationJob{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return &LocalAgent{db: db, serverID: 7}, db
}

func TestRunDataCleanupPrunesSnapshotsAndOldLogs(t *testing.T) {
	ctx := context.Background()
	a, db := newCleanupTestAgent(t)

	for i := 0; i < 15; i++ {
		if err := db.Create(&entity.ConfigSnapshot{
			ServerID: 7, CoreType: "xray", Version: int64(i), Config: "x", CreatedAt: time.Now(),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 5; i++ {
		if err := db.Create(&entity.ConfigSnapshot{
			ServerID: 7, CoreType: "singbox", Version: int64(i), Config: "x", CreatedAt: time.Now(),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	old := time.Now().AddDate(0, 0, -120)
	recent := time.Now().AddDate(0, 0, -1)
	for _, ts := range []time.Time{old, recent} {
		if err := db.Create(&entity.CoreCrashLog{CoreType: "xray", CrashAt: ts, CreatedAt: ts}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&entity.LogRotationJob{PolicyID: 1, Status: "success", StartedAt: ts, FinishedAt: ts}).Error; err != nil {
			t.Fatal(err)
		}
	}

	a.RunDataCleanup(ctx)

	var xray, singbox int64
	db.Model(&entity.ConfigSnapshot{}).Where("server_id=? AND core_type=?", 7, "xray").Count(&xray)
	db.Model(&entity.ConfigSnapshot{}).Where("server_id=? AND core_type=?", 7, "singbox").Count(&singbox)
	if xray != configSnapshotKeepPerCore || singbox != 5 {
		t.Errorf("snapshots xray=%d singbox=%d, want %d/5", xray, singbox, configSnapshotKeepPerCore)
	}

	var crashes, jobs int64
	db.Model(&entity.CoreCrashLog{}).Count(&crashes)
	db.Model(&entity.LogRotationJob{}).Count(&jobs)
	if crashes != 1 || jobs != 1 {
		t.Errorf("crash logs=%d rotation jobs=%d, want 1/1 (old removed, recent kept)", crashes, jobs)
	}
}

func TestPruneConfigSnapshotsKeepsNewest(t *testing.T) {
	a, db := newCleanupTestAgent(t)
	for i := 1; i <= 4; i++ {
		if err := db.Create(&entity.ConfigSnapshot{
			ServerID: 7, CoreType: "xray", Version: int64(i), Config: "x", CreatedAt: time.Now(),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	a.pruneConfigSnapshots(context.Background(), "xray", 2)

	var rows []entity.ConfigSnapshot
	if err := db.Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows=%d, want 2", len(rows))
	}
	if rows[0].Version != 3 || rows[1].Version != 4 {
		t.Fatalf("kept versions = %d,%d, want 3,4", rows[0].Version, rows[1].Version)
	}
}
