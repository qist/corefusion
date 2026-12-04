package repository

import (
	"context"

	"gorm.io/gorm"

	"corefusion/internal/model/entity"
)

// ClientTrafficPeriodRepository 读写客户购买周期的流量统计。
type ClientTrafficPeriodRepository struct {
	db *gorm.DB
}

func NewClientTrafficPeriodRepository(db *gorm.DB) *ClientTrafficPeriodRepository {
	return &ClientTrafficPeriodRepository{db: db}
}

// ListByClient returns the client's periods, newest first.
func (r *ClientTrafficPeriodRepository) ListByClient(ctx context.Context, clientID int64, limit int) ([]entity.ClientTrafficPeriod, error) {
	if limit <= 0 || limit > 100 {
		limit = 24
	}
	var items []entity.ClientTrafficPeriod
	err := r.db.WithContext(ctx).
		Where("client_id = ?", clientID).
		Order("started_at DESC, id DESC").
		Limit(limit).
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, nil
}

// GetActive returns the client's open period, or nil when none exists.
func (r *ClientTrafficPeriodRepository) GetActive(ctx context.Context, clientID int64) (*entity.ClientTrafficPeriod, error) {
	var item entity.ClientTrafficPeriod
	err := r.db.WithContext(ctx).
		Where("client_id = ? AND status = ?", clientID, entity.ClientTrafficPeriodStatusActive).
		Order("started_at DESC, id DESC").
		First(&item).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}
