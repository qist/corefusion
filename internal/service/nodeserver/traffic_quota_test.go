package nodeserver

import (
	"context"
	"testing"
	"time"

	"github.com/qist/sqlite"
	"gorm.io/gorm"

	"corefusion/internal/model/entity"
	"corefusion/internal/store/repository"
)

func newTrafficQuotaTestService(t *testing.T) (*NodeTrafficQuotaService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Skipf("内存 SQLite 不可用（跳过）：%v", err)
	}
	if err := db.AutoMigrate(&entity.NodeServer{}, &entity.NodeTrafficUsage{}, &entity.TrafficQuotaResetLog{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewNodeTrafficQuotaService(db, repository.NewNodeServerRepository(db), nil), db
}

// 没有配额的节点（例如本地面板节点）也必须按月清零；
// 否则月流量列会把上个月/历史累计一起显示。
func TestCheckAllQuotasResetsNodeWithoutQuota(t *testing.T) {
	svc, db := newTrafficQuotaTestService(t)
	oldPeriod := time.Now().AddDate(0, -2, 0)
	server := &entity.NodeServer{
		Name: "local-panel", Hostname: "127.0.0.1", Region: "SG",
		TrafficUsedBytes: 1234, TrafficPeriodStart: &oldPeriod, TrafficQuotaResetDay: 1,
	}
	if err := db.Create(server).Error; err != nil {
		t.Fatal(err)
	}

	svc.checkAllQuotas(context.Background())

	var got entity.NodeServer
	if err := db.First(&got, server.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.TrafficUsedBytes != 0 {
		t.Fatalf("traffic_used_bytes = %d, want 0", got.TrafficUsedBytes)
	}
	wantStart := svc.computePeriodStart(time.Now(), 1)
	if got.TrafficPeriodStart == nil || !got.TrafficPeriodStart.Equal(wantStart) {
		t.Fatalf("period_start = %v, want %v", got.TrafficPeriodStart, wantStart)
	}
}

// 新账期第一条流量必须覆盖旧累计，而不是加在上个月上。
func TestAddTrafficDeltaResetsOnNewPeriod(t *testing.T) {
	svc, db := newTrafficQuotaTestService(t)
	oldPeriod := time.Now().AddDate(0, -1, 0)
	server := &entity.NodeServer{
		Name: "n1", Hostname: "h1", TrafficUsedBytes: 1000,
		TrafficPeriodStart: &oldPeriod, TrafficQuotaResetDay: 1,
	}
	if err := db.Create(server).Error; err != nil {
		t.Fatal(err)
	}

	svc.addTrafficDelta(server.ID, TrafficIfaceXrayUser, 100, 200)

	var got entity.NodeServer
	if err := db.First(&got, server.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.TrafficUsedBytes != 300 {
		t.Fatalf("traffic_used_bytes = %d, want 300", got.TrafficUsedBytes)
	}
}

// 旧版本每次增量都会把 period_start 刷成“当前账期”，于是无配额节点永远
// 不触发重置，traffic_used_bytes 把历史累计都算进本月。checkAllQuotas 要
// 用本期账期行把缓存校正回来（存量虚高自动修复）。
func TestCheckAllQuotasReconcilesInflatedUsedBytes(t *testing.T) {
	svc, db := newTrafficQuotaTestService(t)
	periodStart := svc.computePeriodStart(time.Now(), 1)
	server := &entity.NodeServer{
		Name: "local-panel", Hostname: "127.0.0.1", TrafficUsedBytes: 9999,
		TrafficPeriodStart: &periodStart, TrafficQuotaResetDay: 1,
	}
	if err := db.Create(server).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.NodeTrafficUsage{
		ServerID: server.ID, Interface: TrafficIfaceXrayUser,
		PeriodStart: periodStart, PeriodEnd: svc.computePeriodEnd(time.Now(), 1),
		RxBytes: 200, TxBytes: 300, TotalBytes: 500,
	}).Error; err != nil {
		t.Fatal(err)
	}

	svc.checkAllQuotas(context.Background())

	var got entity.NodeServer
	if err := db.First(&got, server.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.TrafficUsedBytes != 500 {
		t.Fatalf("traffic_used_bytes = %d, want 500 (current-period row total)", got.TrafficUsedBytes)
	}
}

// 旧版本可能在同一账期写过 NIC 行；升级后 xray-user 成为权威来源，
// 同一行应迁移为 xray-user 并只保留本轮 xray 增量，不能撞唯一索引丢流量。
func TestAddTrafficDeltaMigratesLegacyNicRow(t *testing.T) {
	svc, db := newTrafficQuotaTestService(t)
	server := &entity.NodeServer{Name: "n2", Hostname: "h2", TrafficQuotaResetDay: 1}
	if err := db.Create(server).Error; err != nil {
		t.Fatal(err)
	}

	svc.addTrafficDelta(server.ID, "local", 10, 20)
	svc.addTrafficDelta(server.ID, TrafficIfaceXrayUser, 30, 40)

	var rows []entity.NodeTrafficUsage
	if err := db.Where("server_id = ?", server.ID).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("usage rows = %d, want 1", len(rows))
	}
	if rows[0].Interface != TrafficIfaceXrayUser || rows[0].TotalBytes != 70 {
		t.Fatalf("row = %+v, want xray-user total 70", rows[0])
	}
}
