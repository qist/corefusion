// Package clienttraffic records client traffic usage per purchase cycle.
//
// Design: usage is accumulated from traffic deltas into the open period row, so
// it survives quota counter resets (monthly reset / admin reset). A new period
// is opened whenever a plan takes effect (new purchase, renewal, plan change),
// which keeps the "used traffic" display aligned with the billing cycle.
package clienttraffic

import (
	"context"
	"sync"
	"time"

	"gorm.io/gorm"

	"corefusion/internal/model/entity"
)

// mu serializes period open/accumulate operations inside the process. There is
// only one panel process writing here, so this is enough to avoid creating two
// open periods for the same client.
var mu sync.Mutex

// AddUsage adds a traffic delta to the client's open period. If the client has
// no open period yet (e.g. clients created before this feature), one is created
// lazily so usage is still recorded from this point on.
func AddUsage(ctx context.Context, db *gorm.DB, clientID, subscriptionID, upDelta, downDelta int64) error {
	if db == nil || clientID <= 0 || (upDelta <= 0 && downDelta <= 0) {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()

	now := time.Now()
	total := upDelta + downDelta
	res := db.WithContext(ctx).Model(&entity.ClientTrafficPeriod{}).
		Where("client_id = ? AND status = ?", clientID, entity.ClientTrafficPeriodStatusActive).
		Updates(map[string]interface{}{
			"used_up":    gorm.Expr("used_up + ?", upDelta),
			"used_down":  gorm.Expr("used_down + ?", downDelta),
			"used_total": gorm.Expr("used_total + ?", total),
			"updated_at": now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return nil
	}

	// No open period — start one at "now" with this delta.
	return db.WithContext(ctx).Create(&entity.ClientTrafficPeriod{
		ClientID:       clientID,
		SubscriptionID: subscriptionID,
		Source:         entity.ClientTrafficPeriodSourceAuto,
		StartedAt:      now,
		UsedUp:         upDelta,
		UsedDown:       downDelta,
		UsedTotal:      total,
		Status:         entity.ClientTrafficPeriodStatusActive,
		CreatedAt:      now,
		UpdatedAt:      now,
	}).Error
}

// Rollover closes the client's open period and opens a new one starting now.
// It should be called whenever a plan takes effect (new/renew/upgrade/trial
// conversion) so each purchase cycle gets its own usage row.
func Rollover(ctx context.Context, db *gorm.DB, clientID, subscriptionID int64, source, planName string, orderID *int64) error {
	if db == nil || clientID <= 0 {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return rolloverTx(ctx, tx, clientID, subscriptionID, source, planName, orderID, time.Now())
	})
}

// RolloverTx is Rollover for callers already inside a transaction.
func RolloverTx(ctx context.Context, tx *gorm.DB, clientID, subscriptionID int64, source, planName string, orderID *int64) error {
	if tx == nil || clientID <= 0 {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	return rolloverTx(ctx, tx, clientID, subscriptionID, source, planName, orderID, time.Now())
}

func rolloverTx(ctx context.Context, tx *gorm.DB, clientID, subscriptionID int64, source, planName string, orderID *int64, now time.Time) error {
	if source == "" {
		source = entity.ClientTrafficPeriodSourceAuto
	}
	if err := tx.WithContext(ctx).Model(&entity.ClientTrafficPeriod{}).
		Where("client_id = ? AND status = ?", clientID, entity.ClientTrafficPeriodStatusActive).
		Updates(map[string]interface{}{
			"status":     entity.ClientTrafficPeriodStatusClosed,
			"ended_at":   now,
			"updated_at": now,
		}).Error; err != nil {
		return err
	}
	return tx.WithContext(ctx).Create(&entity.ClientTrafficPeriod{
		ClientID:       clientID,
		SubscriptionID: subscriptionID,
		OrderID:        orderID,
		Source:         source,
		PlanName:       planName,
		StartedAt:      now,
		Status:         entity.ClientTrafficPeriodStatusActive,
		CreatedAt:      now,
		UpdatedAt:      now,
	}).Error
}
