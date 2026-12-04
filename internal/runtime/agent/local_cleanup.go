package agent

import (
	"context"
	"log"
	"time"

	"corefusion/internal/model/entity"
)

const (
	// configSnapshotKeepPerCore 每个核心保留的配置快照份数。恢复只用最新一份，
	// 多留几份用于回看/排障；配置体积较大，不宜无限增长。
	configSnapshotKeepPerCore = 10
	// agentLogRetainDays 是 Agent 本地崩溃日志与轮转任务历史的保留天数。
	agentLogRetainDays = 90
)

// StartDataCleanup 启动 Agent 本地库的数据清理：启动时先跑一次，之后按 interval 周期执行。
// 与面板的 log_cleanup_rules 不同，Agent 不依赖面板规则（Agent 可能长期离线），
// 使用固定保留策略，保证节点本地库不会无限增长。
func (a *LocalAgent) StartDataCleanup(ctx context.Context, interval time.Duration) {
	if a == nil || a.db == nil {
		return
	}
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	// 首次清理可能涉及几万行删除（历史快照），放到后台避免阻塞核心/代理守护启动。
	go a.RunDataCleanup(ctx)
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.RunDataCleanup(ctx)
			}
		}
	}()
}

// RunDataCleanup 执行一次本地数据清理（表不存在时跳过，兼容面板本地的 LocalAgent）。
func (a *LocalAgent) RunDataCleanup(ctx context.Context) {
	if a == nil || a.db == nil {
		return
	}
	db := a.db.WithContext(ctx)
	var deleted int64

	// 1) 配置快照：每个 (server_id, core_type) 只保留最近 N 份。
	// 按库里的实际组合清理，覆盖节点重新配对后 server_id 变化留下的旧数据。
	if db.Migrator().HasTable(&entity.ConfigSnapshot{}) {
		type snapshotKey struct {
			ServerID int64
			CoreType string
		}
		var keys []snapshotKey
		if err := db.Model(&entity.ConfigSnapshot{}).Distinct("server_id", "core_type").Find(&keys).Error; err != nil {
			log.Printf("[Agent] list config snapshot keys failed: %v", err)
		}
		for _, k := range keys {
			deleted += a.pruneConfigSnapshotsFor(ctx, k.ServerID, k.CoreType, configSnapshotKeepPerCore)
		}
	}

	// 2) 崩溃日志：保留 90 天。
	if db.Migrator().HasTable(&entity.CoreCrashLog{}) {
		cutoff := time.Now().AddDate(0, 0, -agentLogRetainDays)
		if res := db.Where("crash_at < ?", cutoff).Delete(&entity.CoreCrashLog{}); res.Error != nil {
			log.Printf("[Agent] cleanup core_crash_logs failed: %v", res.Error)
		} else if res.RowsAffected > 0 {
			deleted += res.RowsAffected
			log.Printf("[Agent] cleaned %d core crash log(s) older than %d days", res.RowsAffected, agentLogRetainDays)
		}
	}

	// 3) 日志轮转任务历史：保留 90 天。
	if db.Migrator().HasTable(&entity.LogRotationJob{}) {
		cutoff := time.Now().AddDate(0, 0, -agentLogRetainDays)
		if res := db.Where("finished_at < ?", cutoff).Delete(&entity.LogRotationJob{}); res.Error != nil {
			log.Printf("[Agent] cleanup log_rotation_jobs failed: %v", res.Error)
		} else if res.RowsAffected > 0 {
			deleted += res.RowsAffected
			log.Printf("[Agent] cleaned %d log rotation job(s) older than %d days", res.RowsAffected, agentLogRetainDays)
		}
	}

	// SQLite 删除行不会自动缩小文件：首次清理（可能出现几万条旧快照）后回收空间。
	// 只有删除量较大时才 VACUUM，避免每轮例行 1~2 行也做全库重写。
	if deleted >= 100 && db.Dialector.Name() == "sqlite" {
		start := time.Now()
		if err := db.Exec("VACUUM").Error; err != nil {
			log.Printf("[Agent] VACUUM after cleanup failed: %v", err)
		} else {
			// VACUUM 只重写主库；WAL 仍是旧大小，必须 checkpoint(TRUNCATE) 才真正释放磁盘。
			if err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)").Error; err != nil {
				log.Printf("[Agent] wal_checkpoint after VACUUM failed: %v", err)
			}
			log.Printf("[Agent] VACUUM done after cleanup (%d rows, %s)", deleted, time.Since(start).Truncate(time.Millisecond))
		}
	}
}

// pruneConfigSnapshots 删除某核心第 keep 份之后的旧快照。
// 用「取第 keep 新的 id 作为 cutoff，再删更小 id」的写法，兼容 SQLite/MySQL/PostgreSQL
// （MySQL 不允许在 DELETE 的子查询里引用同一张表）。
func (a *LocalAgent) pruneConfigSnapshots(ctx context.Context, coreType string, keep int) {
	if a == nil {
		return
	}
	a.pruneConfigSnapshotsFor(ctx, a.serverID, coreType, keep)
}

func (a *LocalAgent) pruneConfigSnapshotsFor(ctx context.Context, serverID int64, coreType string, keep int) int64 {
	if a == nil || a.db == nil || keep <= 0 || serverID <= 0 || coreType == "" {
		return 0
	}
	db := a.db.WithContext(ctx)

	var cutoffID int64
	if err := db.Model(&entity.ConfigSnapshot{}).
		Where("server_id = ? AND core_type = ?", serverID, coreType).
		Order("id DESC").
		Limit(1).
		Offset(keep-1).
		Pluck("id", &cutoffID).Error; err != nil || cutoffID == 0 {
		return 0
	}
	res := db.Where("server_id = ? AND core_type = ? AND id < ?", serverID, coreType, cutoffID).
		Delete(&entity.ConfigSnapshot{})
	if res.Error != nil {
		log.Printf("[Agent] prune config snapshots (%s) failed: %v", coreType, res.Error)
		return 0
	}
	if res.RowsAffected > 0 {
		log.Printf("[Agent] pruned %d old config snapshot(s) for %s", res.RowsAffected, coreType)
	}
	return res.RowsAffected
}
