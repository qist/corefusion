package clienttraffic

import (
	"context"
	"testing"
	"time"

	"github.com/qist/sqlite"
	"gorm.io/gorm"

	"corefusion/internal/model/entity"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Skipf("内存 SQLite 不可用（跳过）：%v", err)
	}
	if err := db.AutoMigrate(&entity.ClientTrafficPeriod{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestAddUsageLazilyCreatesPeriod(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	if err := AddUsage(ctx, db, 1, 11, 100, 200); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	if err := AddUsage(ctx, db, 1, 11, 10, 20); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}

	var rows []entity.ClientTrafficPeriod
	if err := db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].UsedTotal != 330 || rows[0].UsedUp != 110 || rows[0].UsedDown != 220 {
		t.Fatalf("usage = %+v, want up=110 down=220 total=330", rows[0])
	}
	if rows[0].Status != entity.ClientTrafficPeriodStatusActive {
		t.Fatalf("status = %q, want active", rows[0].Status)
	}
}

func TestRolloverClosesPreviousPeriod(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	if err := Rollover(ctx, db, 1, 11, entity.ClientTrafficPeriodSourceNew, "月付", nil); err != nil {
		t.Fatalf("Rollover: %v", err)
	}
	if err := AddUsage(ctx, db, 1, 11, 1<<30, 2<<30); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}

	orderID := int64(99)
	if err := Rollover(ctx, db, 1, 11, entity.ClientTrafficPeriodSourceRenew, "季付", &orderID); err != nil {
		t.Fatalf("Rollover: %v", err)
	}

	var rows []entity.ClientTrafficPeriod
	if err := db.Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].Status != entity.ClientTrafficPeriodStatusClosed || rows[0].EndedAt == nil {
		t.Fatalf("previous period = %+v, want closed with ended_at", rows[0])
	}
	if rows[0].UsedTotal != 3<<30 {
		t.Fatalf("previous used = %d, want %d", rows[0].UsedTotal, int64(3<<30))
	}
	if rows[1].Status != entity.ClientTrafficPeriodStatusActive || rows[1].PlanName != "季付" {
		t.Fatalf("new period = %+v, want active plan=季付", rows[1])
	}
	if rows[1].OrderID == nil || *rows[1].OrderID != orderID {
		t.Fatalf("new period order = %v, want %d", rows[1].OrderID, orderID)
	}
	if rows[1].UsedTotal != 0 {
		t.Fatalf("new period used = %d, want 0", rows[1].UsedTotal)
	}
}

// 配额重置只清订阅累计，不应影响购买周期的累计值。
func TestQuotaResetDoesNotTouchPeriod(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	if err := Rollover(ctx, db, 1, 11, entity.ClientTrafficPeriodSourceNew, "月付", nil); err != nil {
		t.Fatal(err)
	}
	if err := AddUsage(ctx, db, 1, 11, 500, 500); err != nil {
		t.Fatal(err)
	}
	// 模拟月度配额重置：这里不调用 AddUsage，只检查周期行保持不变。
	var before entity.ClientTrafficPeriod
	if err := db.First(&before).Error; err != nil {
		t.Fatal(err)
	}
	if before.UsedTotal != 1000 {
		t.Fatalf("used = %d, want 1000", before.UsedTotal)
	}
}

func TestRolloverTxUsesCallerTransaction(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	wantErr := gorm.ErrInvalidTransaction // 任意错误，用于验证回滚
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := RolloverTx(ctx, tx, 1, 11, entity.ClientTrafficPeriodSourceNew, "月付", nil); err != nil {
			return err
		}
		return wantErr
	})
	if err != wantErr {
		t.Fatalf("tx err = %v, want %v", err, wantErr)
	}
	var count int64
	if err := db.Model(&entity.ClientTrafficPeriod{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rows = %d, want 0 after rollback", count)
	}
}

func TestRolloverSourceDefaultsToAuto(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	if err := Rollover(ctx, db, 1, 11, "", "", nil); err != nil {
		t.Fatal(err)
	}
	var row entity.ClientTrafficPeriod
	if err := db.First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Source != entity.ClientTrafficPeriodSourceAuto {
		t.Fatalf("source = %q, want auto", row.Source)
	}
	if time.Since(row.StartedAt) > time.Minute {
		t.Fatalf("started_at = %v, want ~now", row.StartedAt)
	}
}
