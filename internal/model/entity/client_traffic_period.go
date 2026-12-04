package entity

import "time"

// 客户流量周期的状态与来源。
//
// 一个「周期」对应客户的一次购买/续费/套餐切换：周期内流量按增量累加，
// 与订阅的累计用量（used_bytes_cache）解耦 —— 后者会被月度配额重置/管理员
// 手动重置清零，而购买周期内的用量统计不应被这些重置打断。
const (
	ClientTrafficPeriodStatusActive = "active"
	ClientTrafficPeriodStatusClosed = "closed"

	ClientTrafficPeriodSourceNew          = "new"
	ClientTrafficPeriodSourceRenew        = "renew"
	ClientTrafficPeriodSourceUpgrade      = "upgrade"
	ClientTrafficPeriodSourceDowngrade    = "downgrade"
	ClientTrafficPeriodSourceTrialConvert = "trial_convert"
	ClientTrafficPeriodSourceAdminChange  = "admin_change"
	ClientTrafficPeriodSourceAuto         = "auto"
)

// ClientTrafficPeriod records how much traffic a client used within one purchase
// cycle. Used bytes are accumulated from traffic deltas, so quota resets
// (monthly cycle reset / admin reset) do not affect an open period's total.
type ClientTrafficPeriod struct {
	ID             int64      `json:"id" gorm:"primaryKey;autoIncrement"`
	ClientID       int64      `json:"client_id" gorm:"not null;index:idx_ctp_client_started,priority:1"`
	SubscriptionID int64      `json:"subscription_id" gorm:"not null;default:0;index"`
	OrderID        *int64     `json:"order_id"`
	Source         string     `json:"source" gorm:"size:32;not null;default:auto"`
	PlanName       string     `json:"plan_name" gorm:"size:255"`
	StartedAt      time.Time  `json:"started_at" gorm:"not null;index:idx_ctp_client_started,priority:2"`
	EndedAt        *time.Time `json:"ended_at"`
	UsedUp         int64      `json:"used_up" gorm:"not null;default:0"`
	UsedDown       int64      `json:"used_down" gorm:"not null;default:0"`
	UsedTotal      int64      `json:"used_total" gorm:"not null;default:0"`
	Status         string     `json:"status" gorm:"size:16;not null;default:active;index"`
	CreatedAt      time.Time  `json:"created_at" gorm:"not null"`
	UpdatedAt      time.Time  `json:"updated_at" gorm:"not null"`
}

func (ClientTrafficPeriod) TableName() string { return "client_traffic_periods" }
