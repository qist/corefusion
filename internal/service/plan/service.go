package plan

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"corefusion/internal/domain"
	"corefusion/internal/model/entity"
	"corefusion/internal/service/clienttraffic"
	"corefusion/internal/store/repository"
	"corefusion/internal/subscription/providercfg"
)

// AccountSyncer is implemented by client.Service to synchronize accounts
// when new nodes are added to a plan. This interface avoids circular imports.
type AccountSyncer interface {
	SyncAccountsForNewInbound(ctx context.Context, templateID int64, inboundConfigID int64) error
}

// UserSyncer defines the interface for syncing user credentials to nodes.
// Implemented by usersync.UserSyncService. Used to push updated client
// configuration (expiry, quota, speed limit, etc.) to all core servers
// after admin-initiated renew/upgrade operations.
// This avoids circular dependency between plan and usersync packages.
type UserSyncer interface {
	SyncUserToServers(ctx context.Context, clientID int64, action string) error
}

// SettingStore provides access to system settings (implemented by repository).
// Used to read currency.default and other DB-stored configuration.
type SettingStore interface {
	GetByKey(ctx context.Context, key string) (string, error)
}

// Service handles plan template, variant, node group, promotion, and order business logic.
type Service struct {
	db            *gorm.DB
	tmplRepo      *repository.PlanTemplateRepository
	variantRepo   *repository.PlanVariantRepository
	groupRepo     *repository.NodeGroupRepository
	memberRepo    *repository.NodeGroupMemberRepository
	promoRepo     *repository.PromotionRepository
	orderRepo     *repository.PlanOrderRepository
	clientRepo    *repository.ClientRepository
	inboundRepo   *repository.InboundConfigRepository
	extNodeRepo   *repository.ExternalNodeRepository
	accountSyncer AccountSyncer
	subRepo       *repository.SubscriptionRepository
	userSyncer    UserSyncer
	settingStore  SettingStore
}

// SetAccountSyncer injects the account syncer (client.Service).
func (s *Service) SetAccountSyncer(syncer AccountSyncer) {
	s.accountSyncer = syncer
}

// SetUserSyncer injects the user syncer (usersync.UserSyncService).
// Used to push updated client config to all core servers after renew/upgrade.
func (s *Service) SetUserSyncer(syncer UserSyncer) {
	s.userSyncer = syncer
}

// SetSettingStore injects the setting store for reading DB-stored defaults
// (e.g. currency.default).
func (s *Service) SetSettingStore(store SettingStore) {
	s.settingStore = store
}

// defaultCurrency reads currency.default from DB; returns "CNY" if not set.
func (s *Service) defaultCurrency(ctx context.Context) string {
	if s.settingStore != nil {
		if v, err := s.settingStore.GetByKey(ctx, "currency.default"); err == nil && v != "" {
			return v
		}
	}
	return "CNY"
}

// SetSubscriptionRepo injects the subscription repository.
// Used to update subscription table after renew/upgrade operations.
func (s *Service) SetSubscriptionRepo(subRepo *repository.SubscriptionRepository) {
	s.subRepo = subRepo
}

// NewService creates a new plan service.
func NewService(
	db *gorm.DB,
	tmplRepo *repository.PlanTemplateRepository,
	variantRepo *repository.PlanVariantRepository,
	groupRepo *repository.NodeGroupRepository,
	memberRepo *repository.NodeGroupMemberRepository,
	promoRepo *repository.PromotionRepository,
	orderRepo *repository.PlanOrderRepository,
	clientRepo *repository.ClientRepository,
	inboundRepo *repository.InboundConfigRepository,
	extNodeRepo *repository.ExternalNodeRepository,
) *Service {
	return &Service{
		db:          db,
		tmplRepo:    tmplRepo,
		variantRepo: variantRepo,
		groupRepo:   groupRepo,
		memberRepo:  memberRepo,
		promoRepo:   promoRepo,
		orderRepo:   orderRepo,
		clientRepo:  clientRepo,
		inboundRepo: inboundRepo,
		extNodeRepo: extNodeRepo,
	}
}

// ──────────────────── Plan Template ────────────────────

// ListTemplates returns all plan templates.
func (s *Service) ListTemplates(ctx context.Context) ([]entity.PlanTemplate, error) {
	return s.tmplRepo.List(ctx)
}

// ListTemplatesPaged returns plan templates with pagination and total count.
func (s *Service) ListTemplatesPaged(ctx context.Context, limit, offset int) ([]entity.PlanTemplate, int64, error) {
	items, err := s.tmplRepo.ListPaged(ctx, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.tmplRepo.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GetTemplate returns a template by ID with its variants.
func (s *Service) GetTemplate(ctx context.Context, id int64) (*entity.PlanTemplate, []entity.PlanVariant, error) {
	tmpl, err := s.tmplRepo.GetByID(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("template not found: %w", err)
	}
	variants, err := s.variantRepo.ListByTemplateID(ctx, id)
	if err != nil {
		return tmpl, nil, err
	}
	return tmpl, variants, nil
}

// CreateTemplateInput is the input for creating a plan template.
type CreateTemplateInput struct {
	Name                       string  `json:"name" binding:"required"`
	Description                string  `json:"description"`
	Category                   string  `json:"category"`
	NodeGroupIDs               []int64 `json:"node_group_ids"`
	SubNodeLimit               int     `json:"sub_node_limit"`   // 每订阅返回节点数，0=不限
	SubRotateHours             int     `json:"sub_rotate_hours"` // 轮换周期（小时），0=不轮换
	DeviceLimit                int     `json:"device_limit"`
	SpeedLimitMbps             int     `json:"speed_limit_mbps"`
	SpeedLimitUpMbps           int     `json:"speed_limit_up_mbps"`
	ConcurrentLimit            int     `json:"concurrent_limit"`
	DefaultQuotaBytes          int64   `json:"default_quota_bytes"`
	DefaultQuotaResetCycle     string  `json:"default_quota_reset_cycle"`
	DefaultQuotaResetDay       *int    `json:"default_quota_reset_day"`
	DefaultQuotaPolicy         string  `json:"default_quota_policy"`
	SuspendOnQuotaExhausted    *int    `json:"suspend_on_quota_exhausted"`
	IsTrial                    bool    `json:"is_trial"`
	TrialDurationHours         int     `json:"trial_duration_hours"`
	BillingUsedTemplate        string  `json:"billing_used_template"`
	BillingRemainingTemplate   string  `json:"billing_remaining_template"`
	BillingResetTemplate       string  `json:"billing_reset_template"`
	BillingExpiryTemplate      string  `json:"billing_expiry_template"`
	BillingNodeIDs             []int64 `json:"billing_node_ids"`
	SubscriptionProviderConfig string  `json:"subscription_provider_config"`
	SortOrder                  int     `json:"sort_order"`
	Enabled                    *bool   `json:"enabled"`
	HiddenFromPortal           *bool   `json:"hidden_from_portal"`
	Metadata                   string  `json:"metadata"`
}

// CreateTemplate creates a new plan template.
func (s *Service) CreateTemplate(ctx context.Context, input CreateTemplateInput) (*entity.PlanTemplate, error) {
	if err := providercfg.Validate(input.SubscriptionProviderConfig); err != nil {
		return nil, err
	}
	category := input.Category
	if category == "" {
		category = entity.PlanCategoryStandard
	}
	if input.IsTrial {
		category = entity.PlanCategoryTrial
	}

	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	// 默认在门户展示；自用套餐显式传 hidden_from_portal=true 才隐藏。
	hiddenFromPortal := false
	if input.HiddenFromPortal != nil {
		hiddenFromPortal = *input.HiddenFromPortal
	}

	suspendVal := 1
	if input.SuspendOnQuotaExhausted != nil {
		suspendVal = *input.SuspendOnQuotaExhausted
	}

	now := time.Now()
	tmpl := &entity.PlanTemplate{
		Name:                       input.Name,
		Description:                input.Description,
		Category:                   category,
		NodeGroupIDs:               entity.Int64List(input.NodeGroupIDs),
		SubNodeLimit:               input.SubNodeLimit,
		SubRotateHours:             input.SubRotateHours,
		DeviceLimit:                input.DeviceLimit,
		SpeedLimitMbps:             input.SpeedLimitMbps,
		SpeedLimitUpMbps:           input.SpeedLimitUpMbps,
		ConcurrentLimit:            input.ConcurrentLimit,
		DefaultQuotaBytes:          input.DefaultQuotaBytes,
		DefaultQuotaResetCycle:     input.DefaultQuotaResetCycle,
		DefaultQuotaResetDay:       input.DefaultQuotaResetDay,
		DefaultQuotaPolicy:         normalizeQuotaPolicyOrDefault(input.DefaultQuotaPolicy),
		SuspendOnQuotaExhausted:    suspendVal,
		IsTrial:                    input.IsTrial,
		TrialDurationHours:         input.TrialDurationHours,
		BillingUsedTemplate:        input.BillingUsedTemplate,
		BillingRemainingTemplate:   input.BillingRemainingTemplate,
		BillingResetTemplate:       input.BillingResetTemplate,
		BillingExpiryTemplate:      input.BillingExpiryTemplate,
		BillingNodeIDs:             entity.Int64List(input.BillingNodeIDs),
		SubscriptionProviderConfig: input.SubscriptionProviderConfig,
		SortOrder:                  input.SortOrder,
		Enabled:                    enabled,
		HiddenFromPortal:           hiddenFromPortal,
		Metadata:                   input.Metadata,
		CreatedAt:                  now,
		UpdatedAt:                  now,
	}
	if err := s.tmplRepo.Create(ctx, tmpl); err != nil {
		return nil, fmt.Errorf("create template: %w", err)
	}
	return tmpl, nil
}

// UpdateTemplateInput is the input for updating a plan template.
type UpdateTemplateInput struct {
	Name                       *string  `json:"name"`
	Description                *string  `json:"description"`
	Category                   *string  `json:"category"`
	NodeGroupIDs               *[]int64 `json:"node_group_ids"`
	SubNodeLimit               *int     `json:"sub_node_limit"`
	SubRotateHours             *int     `json:"sub_rotate_hours"`
	DeviceLimit                *int     `json:"device_limit"`
	SpeedLimitMbps             *int     `json:"speed_limit_mbps"`
	SpeedLimitUpMbps           *int     `json:"speed_limit_up_mbps"`
	ConcurrentLimit            *int     `json:"concurrent_limit"`
	DefaultQuotaBytes          *int64   `json:"default_quota_bytes"`
	DefaultQuotaResetCycle     *string  `json:"default_quota_reset_cycle"`
	DefaultQuotaResetDay       *int     `json:"default_quota_reset_day"`
	DefaultQuotaPolicy         *string  `json:"default_quota_policy"`
	SuspendOnQuotaExhausted    *int     `json:"suspend_on_quota_exhausted"`
	IsTrial                    *bool    `json:"is_trial"`
	TrialDurationHours         *int     `json:"trial_duration_hours"`
	BillingUsedTemplate        *string  `json:"billing_used_template"`
	BillingRemainingTemplate   *string  `json:"billing_remaining_template"`
	BillingResetTemplate       *string  `json:"billing_reset_template"`
	BillingExpiryTemplate      *string  `json:"billing_expiry_template"`
	BillingNodeIDs             *[]int64 `json:"billing_node_ids"`
	SubscriptionProviderConfig *string  `json:"subscription_provider_config"`
	SortOrder                  *int     `json:"sort_order"`
	Enabled                    *bool    `json:"enabled"`
	HiddenFromPortal           *bool    `json:"hidden_from_portal"`
	Metadata                   *string  `json:"metadata"`
}

// UpdateTemplate updates a plan template.
func (s *Service) UpdateTemplate(ctx context.Context, id int64, input UpdateTemplateInput) (*entity.PlanTemplate, error) {
	if input.SubscriptionProviderConfig != nil {
		if err := providercfg.Validate(*input.SubscriptionProviderConfig); err != nil {
			return nil, err
		}
	}
	tmpl, err := s.tmplRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("template not found: %w", err)
	}
	if input.Name != nil {
		tmpl.Name = *input.Name
	}
	if input.Description != nil {
		tmpl.Description = *input.Description
	}
	if input.Category != nil {
		tmpl.Category = *input.Category
	}
	if input.NodeGroupIDs != nil {
		tmpl.NodeGroupIDs = entity.Int64List(*input.NodeGroupIDs)
	}
	if input.SubNodeLimit != nil {
		tmpl.SubNodeLimit = *input.SubNodeLimit
	}
	if input.SubRotateHours != nil {
		tmpl.SubRotateHours = *input.SubRotateHours
	}
	if input.DeviceLimit != nil {
		tmpl.DeviceLimit = *input.DeviceLimit
	}
	if input.SpeedLimitMbps != nil {
		tmpl.SpeedLimitMbps = *input.SpeedLimitMbps
	}
	if input.SpeedLimitUpMbps != nil {
		tmpl.SpeedLimitUpMbps = *input.SpeedLimitUpMbps
	}
	if input.ConcurrentLimit != nil {
		tmpl.ConcurrentLimit = *input.ConcurrentLimit
	}
	if input.DefaultQuotaBytes != nil {
		tmpl.DefaultQuotaBytes = *input.DefaultQuotaBytes
	}
	if input.DefaultQuotaResetCycle != nil {
		tmpl.DefaultQuotaResetCycle = *input.DefaultQuotaResetCycle
	}
	if input.DefaultQuotaResetDay != nil {
		tmpl.DefaultQuotaResetDay = input.DefaultQuotaResetDay
	}
	if input.DefaultQuotaPolicy != nil {
		tmpl.DefaultQuotaPolicy = normalizeQuotaPolicyOrDefault(*input.DefaultQuotaPolicy)
	}
	if input.SuspendOnQuotaExhausted != nil {
		tmpl.SuspendOnQuotaExhausted = *input.SuspendOnQuotaExhausted
	}
	if input.IsTrial != nil {
		tmpl.IsTrial = *input.IsTrial
	}
	if input.TrialDurationHours != nil {
		tmpl.TrialDurationHours = *input.TrialDurationHours
	}
	if input.BillingUsedTemplate != nil {
		tmpl.BillingUsedTemplate = *input.BillingUsedTemplate
	}
	if input.BillingRemainingTemplate != nil {
		tmpl.BillingRemainingTemplate = *input.BillingRemainingTemplate
	}
	if input.BillingResetTemplate != nil {
		tmpl.BillingResetTemplate = *input.BillingResetTemplate
	}
	if input.BillingExpiryTemplate != nil {
		tmpl.BillingExpiryTemplate = *input.BillingExpiryTemplate
	}
	if input.BillingNodeIDs != nil {
		tmpl.BillingNodeIDs = entity.Int64List(*input.BillingNodeIDs)
	}
	if input.SubscriptionProviderConfig != nil {
		tmpl.SubscriptionProviderConfig = *input.SubscriptionProviderConfig
	}
	if input.SortOrder != nil {
		tmpl.SortOrder = *input.SortOrder
	}
	if input.Enabled != nil {
		tmpl.Enabled = *input.Enabled
	}
	if input.HiddenFromPortal != nil {
		tmpl.HiddenFromPortal = *input.HiddenFromPortal
	}
	if input.Metadata != nil {
		tmpl.Metadata = *input.Metadata
	}
	tmpl.UpdatedAt = time.Now()
	if err := s.tmplRepo.Update(ctx, tmpl); err != nil {
		return nil, fmt.Errorf("update template: %w", err)
	}
	return tmpl, nil
}

// DeleteTemplate deletes a plan template if no clients are associated.
func (s *Service) DeleteTemplate(ctx context.Context, id int64) error {
	count, err := s.tmplRepo.CountClients(ctx, id)
	if err != nil {
		return fmt.Errorf("count clients: %w", err)
	}
	if count > 0 {
		return fmt.Errorf("cannot delete template: %d clients are still associated", count)
	}
	return s.tmplRepo.Delete(ctx, id)
}

// SetTemplateNodeGroups sets the node group IDs for a template.
// When new groups are added, it triggers account synchronization for all
// inbound configs in those groups, ensuring existing clients get accounts
// on the newly associated nodes.
func (s *Service) SetTemplateNodeGroups(ctx context.Context, templateID int64, groupIDs []int64) error {
	tmpl, err := s.tmplRepo.GetByID(ctx, templateID)
	if err != nil {
		return fmt.Errorf("template not found: %w", err)
	}

	// Find newly added group IDs
	oldGroups := make(map[int64]bool)
	for _, id := range tmpl.NodeGroupIDs {
		oldGroups[id] = true
	}
	var newGroupIDs []int64
	for _, id := range groupIDs {
		if !oldGroups[id] {
			newGroupIDs = append(newGroupIDs, id)
		}
	}

	tmpl.NodeGroupIDs = entity.Int64List(groupIDs)
	tmpl.UpdatedAt = time.Now()
	if err := s.tmplRepo.Update(ctx, tmpl); err != nil {
		return err
	}

	// Trigger account sync for newly added groups
	if len(newGroupIDs) > 0 && s.accountSyncer != nil {
		go s.syncAccountsForNewGroups(context.Background(), templateID, newGroupIDs)
	}

	return nil
}

// syncAccountsForNewGroups finds all inbound configs in the given groups
// and triggers account synchronization for each.
func (s *Service) syncAccountsForNewGroups(ctx context.Context, templateID int64, groupIDs []int64) {
	members, err := s.memberRepo.ListByGroupIDs(ctx, groupIDs)
	if err != nil {
		log.Printf("plan: failed to list members for groups %v: %v", groupIDs, err)
		return
	}

	for _, member := range members {
		if !member.Enabled || member.InboundConfigID <= 0 {
			continue
		}
		if err := s.accountSyncer.SyncAccountsForNewInbound(ctx, templateID, member.InboundConfigID); err != nil {
			log.Printf("plan: account sync failed for template %d, inbound %d: %v", templateID, member.InboundConfigID, err)
		}
	}
}

// ──────────────────── Plan Variant ────────────────────

// ListVariants returns all variants for a template.
func (s *Service) ListVariants(ctx context.Context, templateID int64) ([]entity.PlanVariant, error) {
	return s.variantRepo.ListByTemplateID(ctx, templateID)
}

// ListVariantsPaged returns plan variants for a template with pagination and total count.
func (s *Service) ListVariantsPaged(ctx context.Context, templateID int64, limit, offset int) ([]entity.PlanVariant, int64, error) {
	items, err := s.variantRepo.ListByTemplateIDPaged(ctx, templateID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.variantRepo.CountByTemplateID(ctx, templateID)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// normalizeVariantDuration 归一化有效天数：负数统一为"永久有效"哨兵值，
// 0 保持历史默认 30 天，正数原样保留。
func normalizeVariantDuration(days int) int {
	if days < 0 {
		return entity.DurationPermanent
	}
	if days == 0 {
		return 30
	}
	return days
}

// normalizeVariantType 归一规格类型：只接受 traffic_pack，其余按常规套餐处理。
func normalizeVariantType(v string) string {
	if strings.TrimSpace(v) == entity.VariantTypeTrafficPack {
		return entity.VariantTypeTrafficPack
	}
	return entity.VariantTypePlan
}

// normalizeQuotaPolicyOrDefault 校验配额策略；空/非法一律回落 accumulate，
// 保证存量套餐行为不变（到期保留、续费累加）。
func normalizeQuotaPolicyOrDefault(policy string) string {
	if p := entity.NormalizeQuotaPolicy(policy); p != "" {
		return p
	}
	return entity.QuotaPolicyAccumulate
}

// normalizeExpiryMode 归一流量包的过期模式：只接受 extend_plan，其余按
// align_with_plan（与套餐同期过期）处理。
func normalizeExpiryMode(v string) string {
	if strings.TrimSpace(v) == entity.ExpiryModeExtendPlan {
		return entity.ExpiryModeExtendPlan
	}
	return entity.ExpiryModeAlignWithPlan
}

// CreateVariantInput is the input for creating a plan variant.
type CreateVariantInput struct {
	Name            string `json:"name" binding:"required"`
	VariantType     string `json:"variant_type"`
	BillingCycle    string `json:"billing_cycle"`
	DurationDays    int    `json:"duration_days"`
	Price           int64  `json:"price"`
	OriginalPrice   int64  `json:"original_price"`
	Currency        string `json:"currency"`
	QuotaBytes      int64  `json:"quota_bytes"`
	QuotaResetCycle string `json:"quota_reset_cycle"`
	QuotaResetDay   *int   `json:"quota_reset_day"`
	QuotaPolicy     string `json:"quota_policy"`
	ExpiryMode      string `json:"expiry_mode"`
	IsRecommended   bool   `json:"is_recommended"`
	IsDefault       bool   `json:"is_default"`
	Enabled         *bool  `json:"enabled"`
	SortOrder       int    `json:"sort_order"`
}

// CreateVariant creates a new plan variant.
func (s *Service) CreateVariant(ctx context.Context, templateID int64, input CreateVariantInput) (*entity.PlanVariant, error) {
	billingCycle := input.BillingCycle
	if billingCycle == "" {
		billingCycle = entity.BillingCycleMonthly
	}
	duration := normalizeVariantDuration(input.DurationDays)
	// 规格类型/过期模式必须落库：以前 CreateVariantInput 没有这两个字段，
	// 前端选了"流量包"也只会建成常规套餐，永久流量包的 extend_plan 也永远不生效。
	variantType := normalizeVariantType(input.VariantType)
	expiryMode := normalizeExpiryMode(input.ExpiryMode)
	if variantType != entity.VariantTypeTrafficPack {
		expiryMode = entity.ExpiryModeAlignWithPlan
	}
	currency := input.Currency
	if currency == "" {
		currency = s.defaultCurrency(ctx)
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	now := time.Now()
	variant := &entity.PlanVariant{
		TemplateID:      templateID,
		Name:            input.Name,
		VariantType:     variantType,
		BillingCycle:    billingCycle,
		DurationDays:    duration,
		Price:           input.Price,
		OriginalPrice:   input.OriginalPrice,
		Currency:        currency,
		QuotaBytes:      input.QuotaBytes,
		QuotaResetCycle: input.QuotaResetCycle,
		QuotaResetDay:   input.QuotaResetDay,
		QuotaPolicy:     entity.NormalizeQuotaPolicy(input.QuotaPolicy),
		ExpiryMode:      expiryMode,
		IsRecommended:   input.IsRecommended,
		IsDefault:       input.IsDefault,
		Enabled:         enabled,
		SortOrder:       input.SortOrder,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.variantRepo.Create(ctx, variant); err != nil {
		return nil, fmt.Errorf("create variant: %w", err)
	}
	return variant, nil
}

// UpdateVariantInput is the input for updating a plan variant.
type UpdateVariantInput struct {
	Name            *string `json:"name"`
	Description     *string `json:"description"`
	VariantType     *string `json:"variant_type"`
	BillingCycle    *string `json:"billing_cycle"`
	DurationDays    *int    `json:"duration_days"`
	Price           *int64  `json:"price"`
	OriginalPrice   *int64  `json:"original_price"`
	Currency        *string `json:"currency"`
	QuotaBytes      *int64  `json:"quota_bytes"`
	QuotaResetCycle *string `json:"quota_reset_cycle"`
	QuotaResetDay   *int    `json:"quota_reset_day"`
	QuotaPolicy     *string `json:"quota_policy"`
	ExpiryMode      *string `json:"expiry_mode"`
	IsRecommended   *bool   `json:"is_recommended"`
	IsDefault       *bool   `json:"is_default"`
	Enabled         *bool   `json:"enabled"`
	SortOrder       *int    `json:"sort_order"`
}

// UpdateVariant updates a plan variant.
func (s *Service) UpdateVariant(ctx context.Context, id int64, input UpdateVariantInput) (*entity.PlanVariant, error) {
	variant, err := s.variantRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("variant not found: %w", err)
	}
	if input.Name != nil {
		variant.Name = *input.Name
	}
	if input.Description != nil {
		variant.Description = *input.Description
	}
	if input.VariantType != nil {
		variant.VariantType = normalizeVariantType(*input.VariantType)
	}
	if input.BillingCycle != nil {
		variant.BillingCycle = *input.BillingCycle
	}
	if input.DurationDays != nil {
		if *input.DurationDays < 0 {
			variant.DurationDays = entity.DurationPermanent
		} else {
			variant.DurationDays = *input.DurationDays
		}
	}
	if input.Price != nil {
		variant.Price = *input.Price
	}
	if input.OriginalPrice != nil {
		variant.OriginalPrice = *input.OriginalPrice
	}
	if input.Currency != nil {
		variant.Currency = *input.Currency
	}
	if input.QuotaBytes != nil {
		variant.QuotaBytes = *input.QuotaBytes
	}
	if input.QuotaResetCycle != nil {
		variant.QuotaResetCycle = *input.QuotaResetCycle
	}
	if input.QuotaResetDay != nil {
		variant.QuotaResetDay = input.QuotaResetDay
	}
	if input.QuotaPolicy != nil {
		variant.QuotaPolicy = entity.NormalizeQuotaPolicy(*input.QuotaPolicy)
	}
	if input.ExpiryMode != nil {
		variant.ExpiryMode = normalizeExpiryMode(*input.ExpiryMode)
	}
	// 常规套餐不使用流量包过期模式，统一归零避免脏数据。
	if variant.VariantType != entity.VariantTypeTrafficPack {
		variant.ExpiryMode = entity.ExpiryModeAlignWithPlan
	}
	if input.IsRecommended != nil {
		variant.IsRecommended = *input.IsRecommended
	}
	if input.IsDefault != nil {
		variant.IsDefault = *input.IsDefault
	}
	if input.Enabled != nil {
		variant.Enabled = *input.Enabled
	}
	if input.SortOrder != nil {
		variant.SortOrder = *input.SortOrder
	}
	variant.UpdatedAt = time.Now()
	if err := s.variantRepo.Update(ctx, variant); err != nil {
		return nil, fmt.Errorf("update variant: %w", err)
	}
	// 规格改成「永久有效」后，已经存在的客户/订阅仍带着旧的 expires_at：
	// 订阅头会继续显示到期时间，过期任务还会把它们停掉。这里异步对账清空。
	if variant.IsPermanent() {
		go func(variantID int64) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if n, err := s.ReconcilePermanentExpiry(ctx); err != nil {
				log.Printf("[plan] reconcile permanent expiry after variant %d update failed: %v", variantID, err)
			} else if n > 0 {
				log.Printf("[plan] variant %d is permanent, cleared expiry for %d clients", variantID, n)
			}
		}(variant.ID)
	}
	return variant, nil
}

// ReconcilePermanentExpiry 把「永久有效」规格（duration_days < 0）下客户与其订阅的
// 到期时间清空，并把此前因到期被判过期的记录恢复为有效。
//
// 为什么需要它：把规格改成永久只影响**之后**的购买/续费；改之前已经存在的客户与
// 订阅仍带旧的 expires_at —— 订阅响应头会显示 expire=<时间>（客户端提示「还有 N 天
// 到期」），EnforceQuotaAndExpiry 到期后还会把账号停掉。这里做一次幂等对账。
//
// 返回被处理的客户数；没有需要处理的行时不做任何写入。
func (s *Service) ReconcilePermanentExpiry(ctx context.Context) (int, error) {
	if s.db == nil {
		return 0, nil
	}
	var variants []entity.PlanVariant
	if err := s.db.WithContext(ctx).Where("duration_days < 0").Find(&variants).Error; err != nil {
		return 0, fmt.Errorf("list permanent variants: %w", err)
	}
	if len(variants) == 0 {
		return 0, nil
	}
	ids := make([]int64, 0, len(variants))
	for _, v := range variants {
		ids = append(ids, v.ID)
	}

	var clients []entity.Client
	if err := s.db.WithContext(ctx).
		Where("plan_variant_id IN ? AND (expires_at IS NOT NULL OR status = ?)", ids, "expired").
		Find(&clients).Error; err != nil {
		return 0, fmt.Errorf("list clients on permanent variants: %w", err)
	}

	cleared := 0
	for i := range clients {
		cl := &clients[i]
		wasExpired := cl.Status == "expired"
		cl.ExpiresAt = nil
		if wasExpired {
			cl.Status = "active"
			cl.SuspendedAt = nil
			cl.SuspendReason = ""
		}
		if err := s.clientRepo.Update(ctx, cl); err != nil {
			log.Printf("[plan] reconcile permanent expiry for client %d failed: %v", cl.ID, err)
			continue
		}
		cleared++

		// 订阅：清空到期时间；因到期过期的订阅一并恢复（配额耗尽导致的 suspended 不动）。
		if err := s.db.WithContext(ctx).Model(&entity.Subscription{}).
			Where("client_id = ? AND expires_at IS NOT NULL", cl.ID).
			Update("expires_at", nil).Error; err != nil {
			log.Printf("[plan] clear subscription expiry for client %d failed: %v", cl.ID, err)
		}
		if err := s.db.WithContext(ctx).Model(&entity.Subscription{}).
			Where("client_id = ? AND status = ?", cl.ID, "expired").
			Updates(map[string]interface{}{"status": "active", "quota_state": "normal"}).Error; err != nil {
			log.Printf("[plan] reactivate subscription for client %d failed: %v", cl.ID, err)
		}

		// 之前被停用的账号要重新下发到各节点，否则订阅通了但节点上没这个用户。
		if wasExpired && s.userSyncer != nil {
			clientID := cl.ID
			go func() {
				sctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				if err := s.userSyncer.SyncUserToServers(sctx, clientID, "add"); err != nil {
					log.Printf("[plan] re-add client %d after permanent reconcile failed: %v", clientID, err)
				}
			}()
		}
	}
	return cleared, nil
}

// DeleteVariant deletes a plan variant.
func (s *Service) DeleteVariant(ctx context.Context, id int64) error {
	return s.variantRepo.Delete(ctx, id)
}

// ──────────────────── Traffic Pack (独立流量叠加包) ────────────────────

// ListTrafficPacks returns all traffic pack variants (including disabled).
func (s *Service) ListTrafficPacks(ctx context.Context) ([]entity.PlanVariant, error) {
	return s.variantRepo.ListAllByVariantType(ctx, entity.VariantTypeTrafficPack)
}

// ListTrafficPacksPaged returns all traffic packs with pagination and total count.
func (s *Service) ListTrafficPacksPaged(ctx context.Context, limit, offset int) ([]entity.PlanVariant, int64, error) {
	// 只列 traffic_pack：旧实现直接 ListPaged 全部变体，导致套餐规格（plan）也出现在
	// 「流量叠加包」列表里，点「推荐」会走 UpdateTrafficPack 并被类型校验拒绝。
	items, err := s.variantRepo.ListPagedByVariantType(ctx, entity.VariantTypeTrafficPack, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.variantRepo.CountByVariantType(ctx, entity.VariantTypeTrafficPack)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ListAllVariantsPaged returns all plan variants with pagination and total count.
func (s *Service) ListAllVariantsPaged(ctx context.Context, limit, offset int) ([]entity.PlanVariant, int64, error) {
	items, err := s.variantRepo.ListPaged(ctx, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.variantRepo.CountAll(ctx)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// CreateTrafficPackInput is the input for creating a standalone traffic pack.
type CreateTrafficPackInput struct {
	Name            string `json:"name" binding:"required"`
	Description     string `json:"description"`
	BillingCycle    string `json:"billing_cycle"`
	DurationDays    int    `json:"duration_days"`
	Price           int64  `json:"price"`
	OriginalPrice   int64  `json:"original_price"`
	Currency        string `json:"currency"`
	QuotaBytes      int64  `json:"quota_bytes"`
	QuotaResetCycle string `json:"quota_reset_cycle"`
	QuotaResetDay   *int   `json:"quota_reset_day"`
	ExpiryMode      string `json:"expiry_mode"`
	IsRecommended   bool   `json:"is_recommended"`
	IsDefault       bool   `json:"is_default"`
	Enabled         *bool  `json:"enabled"`
	SortOrder       int    `json:"sort_order"`
}

// CreateTrafficPack creates a standalone traffic pack (not bound to any template).
func (s *Service) CreateTrafficPack(ctx context.Context, input CreateTrafficPackInput) (*entity.PlanVariant, error) {
	billingCycle := input.BillingCycle
	if billingCycle == "" {
		billingCycle = entity.BillingCycleOneTime
	}
	duration := input.DurationDays
	if duration <= 0 {
		duration = 0 // traffic packs don't extend duration
	}
	currency := input.Currency
	if currency == "" {
		currency = s.defaultCurrency(ctx)
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	now := time.Now()
	expiryMode := input.ExpiryMode
	if expiryMode == "" {
		expiryMode = entity.ExpiryModeAlignWithPlan
	}
	variant := &entity.PlanVariant{
		TemplateID:      0, // 0 = not bound to any template, applicable to all plans
		VariantType:     entity.VariantTypeTrafficPack,
		Name:            input.Name,
		Description:     input.Description,
		BillingCycle:    billingCycle,
		DurationDays:    duration,
		Price:           input.Price,
		OriginalPrice:   input.OriginalPrice,
		Currency:        currency,
		QuotaBytes:      input.QuotaBytes,
		QuotaResetCycle: input.QuotaResetCycle,
		QuotaResetDay:   input.QuotaResetDay,
		ExpiryMode:      expiryMode,
		IsRecommended:   input.IsRecommended,
		IsDefault:       input.IsDefault,
		Enabled:         enabled,
		SortOrder:       input.SortOrder,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.variantRepo.Create(ctx, variant); err != nil {
		return nil, fmt.Errorf("create traffic pack: %w", err)
	}
	return variant, nil
}

// UpdateTrafficPack updates a standalone traffic pack.
func (s *Service) UpdateTrafficPack(ctx context.Context, id int64, input UpdateVariantInput) (*entity.PlanVariant, error) {
	variant, err := s.variantRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("traffic pack not found: %w", err)
	}
	if variant.VariantType != entity.VariantTypeTrafficPack {
		return nil, fmt.Errorf("variant is not a traffic pack")
	}
	return s.UpdateVariant(ctx, id, input)
}

// DeleteTrafficPack deletes a standalone traffic pack.
func (s *Service) DeleteTrafficPack(ctx context.Context, id int64) error {
	variant, err := s.variantRepo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("traffic pack not found: %w", err)
	}
	if variant.VariantType != entity.VariantTypeTrafficPack {
		return fmt.Errorf("variant is not a traffic pack")
	}
	return s.variantRepo.Delete(ctx, id)
}

// ──────────────────── Node Group ────────────────────

// ListNodeGroups returns all node groups.
func (s *Service) ListNodeGroups(ctx context.Context) ([]entity.NodeGroup, error) {
	return s.groupRepo.List(ctx)
}

// CreateNodeGroupInput is the input for creating a node group.
type CreateNodeGroupInput struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
	Region      string `json:"region"`
	Tier        string `json:"tier"`
	SortOrder   int    `json:"sort_order"`
	Enabled     *bool  `json:"enabled"`
}

// CreateNodeGroup creates a new node group.
func (s *Service) CreateNodeGroup(ctx context.Context, input CreateNodeGroupInput) (*entity.NodeGroup, error) {
	tier := input.Tier
	if tier == "" {
		tier = entity.NodeTierStandard
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	now := time.Now()
	group := &entity.NodeGroup{
		Name:        input.Name,
		Description: input.Description,
		Region:      input.Region,
		Tier:        tier,
		SortOrder:   input.SortOrder,
		Enabled:     enabled,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.groupRepo.Create(ctx, group); err != nil {
		return nil, fmt.Errorf("create node group: %w", err)
	}
	return group, nil
}

// UpdateNodeGroupInput is the input for updating a node group.
type UpdateNodeGroupInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Region      *string `json:"region"`
	Tier        *string `json:"tier"`
	SortOrder   *int    `json:"sort_order"`
	Enabled     *bool   `json:"enabled"`
}

// UpdateNodeGroup updates a node group.
func (s *Service) UpdateNodeGroup(ctx context.Context, id int64, input UpdateNodeGroupInput) (*entity.NodeGroup, error) {
	group, err := s.groupRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("node group not found: %w", err)
	}
	if input.Name != nil {
		group.Name = *input.Name
	}
	if input.Description != nil {
		group.Description = *input.Description
	}
	if input.Region != nil {
		group.Region = *input.Region
	}
	if input.Tier != nil {
		group.Tier = *input.Tier
	}
	if input.SortOrder != nil {
		group.SortOrder = *input.SortOrder
	}
	if input.Enabled != nil {
		group.Enabled = *input.Enabled
	}
	group.UpdatedAt = time.Now()
	if err := s.groupRepo.Update(ctx, group); err != nil {
		return nil, fmt.Errorf("update node group: %w", err)
	}
	return group, nil
}

// DeleteNodeGroup deletes a node group and its members.
func (s *Service) DeleteNodeGroup(ctx context.Context, id int64) error {
	return s.groupRepo.Delete(ctx, id)
}

// ListGroupMembers returns all members of a node group.
func (s *Service) ListGroupMembers(ctx context.Context, groupID int64) ([]entity.NodeGroupMember, error) {
	return s.memberRepo.ListByGroupID(ctx, groupID)
}

// AddGroupMemberInput is the input for adding a member to a node group.
type AddGroupMemberInput struct {
	InboundConfigID int64 `json:"inbound_config_id"`
	ExternalNodeID  int64 `json:"external_node_id"`
}

// AddGroupMember adds a member to a node group.
func (s *Service) AddGroupMember(ctx context.Context, groupID int64, input AddGroupMemberInput) (*entity.NodeGroupMember, error) {
	if input.InboundConfigID == 0 && input.ExternalNodeID == 0 {
		return nil, fmt.Errorf("inbound_config_id or external_node_id required")
	}
	member := &entity.NodeGroupMember{
		GroupID:         groupID,
		InboundConfigID: input.InboundConfigID,
		ExternalNodeID:  input.ExternalNodeID,
		Enabled:         true,
		CreatedAt:       time.Now(),
	}
	if err := s.memberRepo.Create(ctx, member); err != nil {
		return nil, fmt.Errorf("add group member: %w", err)
	}

	// Trigger account sync: find all templates that include this group
	// and sync accounts for the new inbound config.
	if member.InboundConfigID > 0 && s.accountSyncer != nil {
		go s.triggerAccountSyncForGroup(context.Background(), groupID, member.InboundConfigID)
	}

	return member, nil
}

// triggerAccountSyncForGroup finds all plan templates that include the given group
// and triggers account synchronization for the specified inbound config.
func (s *Service) triggerAccountSyncForGroup(ctx context.Context, groupID int64, inboundConfigID int64) {
	templates, err := s.tmplRepo.List(ctx)
	if err != nil {
		log.Printf("plan: failed to list templates for account sync: %v", err)
		return
	}

	for _, tmpl := range templates {
		if !tmpl.Enabled {
			continue
		}
		// Check if this template's node_group_ids contains groupID
		for _, gid := range tmpl.NodeGroupIDs {
			if gid == groupID {
				if err := s.accountSyncer.SyncAccountsForNewInbound(ctx, tmpl.ID, inboundConfigID); err != nil {
					log.Printf("plan: account sync failed for template %d, inbound %d: %v", tmpl.ID, inboundConfigID, err)
				}
				break
			}
		}
	}
}

// SyncAccountsForTemplate triggers account synchronization for ALL inbound configs
// accessible by the given plan template. This is used to retroactively create
// accounts for existing clients on nodes that were added before the auto-sync
// feature was implemented.
func (s *Service) SyncAccountsForTemplate(ctx context.Context, templateID int64) (int, error) {
	if s.accountSyncer == nil {
		return 0, fmt.Errorf("account syncer not configured")
	}

	result, err := s.GetAccessibleNodes(ctx, templateID)
	if err != nil {
		return 0, fmt.Errorf("get accessible nodes: %w", err)
	}

	count := 0
	for _, inbound := range result.InboundConfigs {
		if !inbound.Enabled {
			continue
		}
		if err := s.accountSyncer.SyncAccountsForNewInbound(ctx, templateID, inbound.ID); err != nil {
			log.Printf("plan: sync accounts failed for template %d, inbound %d: %v", templateID, inbound.ID, err)
		} else {
			count++
		}
	}

	log.Printf("plan: account sync completed for template %d, %d inbounds processed", templateID, count)
	return count, nil
}

// SyncAllAccounts triggers account synchronization for ALL enabled plan templates.
// This is a bulk repair operation for existing data.
func (s *Service) SyncAllAccounts(ctx context.Context) (map[int64]int, error) {
	if s.accountSyncer == nil {
		return nil, fmt.Errorf("account syncer not configured")
	}

	templates, err := s.tmplRepo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}

	results := make(map[int64]int)
	for _, tmpl := range templates {
		if !tmpl.Enabled {
			continue
		}
		count, err := s.SyncAccountsForTemplate(ctx, tmpl.ID)
		if err != nil {
			log.Printf("plan: sync accounts failed for template %d: %v", tmpl.ID, err)
			continue
		}
		results[tmpl.ID] = count
	}

	log.Printf("plan: bulk account sync completed, %d templates processed", len(results))
	return results, nil
}

// RemoveGroupMember removes a member from a node group.
func (s *Service) RemoveGroupMember(ctx context.Context, memberID int64) error {
	return s.memberRepo.Delete(ctx, memberID)
}

// ──────────────────── Promotion ────────────────────

// ListPromotions returns all promotions.
func (s *Service) ListPromotions(ctx context.Context, limit, offset int) ([]entity.Promotion, int64, error) {
	return s.promoRepo.List(ctx, limit, offset)
}

// CreatePromotionInput is the input for creating a promotion.
type CreatePromotionInput struct {
	Code              string     `json:"code" binding:"required"`
	Name              string     `json:"name" binding:"required"`
	Description       string     `json:"description"`
	DiscountType      string     `json:"discount_type"`
	DiscountValue     int64      `json:"discount_value"`
	MaxDiscountAmount int64      `json:"max_discount_amount"`
	ApplicableScope   string     `json:"applicable_scope"`
	ApplicableIDs     []int64    `json:"applicable_ids"`
	MaxUses           int        `json:"max_uses"`
	MaxUsesPerUser    int        `json:"max_uses_per_user"`
	StartsAt          *time.Time `json:"starts_at"`
	EndsAt            *time.Time `json:"ends_at"`
	Enabled           *bool      `json:"enabled"`
}

// CreatePromotion creates a new promotion.
func (s *Service) CreatePromotion(ctx context.Context, input CreatePromotionInput) (*entity.Promotion, error) {
	discountType := input.DiscountType
	if discountType == "" {
		discountType = entity.DiscountTypePercentage
	}
	scope := input.ApplicableScope
	if scope == "" {
		scope = entity.PromoScopeAll
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	now := time.Now()
	promo := &entity.Promotion{
		Code:              input.Code,
		Name:              input.Name,
		Description:       input.Description,
		DiscountType:      discountType,
		DiscountValue:     input.DiscountValue,
		MaxDiscountAmount: input.MaxDiscountAmount,
		ApplicableScope:   scope,
		ApplicableIDs:     entity.Int64List(input.ApplicableIDs),
		MaxUses:           input.MaxUses,
		MaxUsesPerUser:    input.MaxUsesPerUser,
		StartsAt:          input.StartsAt,
		EndsAt:            input.EndsAt,
		Enabled:           enabled,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := s.promoRepo.Create(ctx, promo); err != nil {
		return nil, fmt.Errorf("create promotion: %w", err)
	}
	return promo, nil
}

// UpdatePromotionInput is the input for updating a promotion.
type UpdatePromotionInput struct {
	Name              *string    `json:"name"`
	Description       *string    `json:"description"`
	DiscountType      *string    `json:"discount_type"`
	DiscountValue     *int64     `json:"discount_value"`
	MaxDiscountAmount *int64     `json:"max_discount_amount"`
	ApplicableScope   *string    `json:"applicable_scope"`
	ApplicableIDs     *[]int64   `json:"applicable_ids"`
	MaxUses           *int       `json:"max_uses"`
	MaxUsesPerUser    *int       `json:"max_uses_per_user"`
	StartsAt          *time.Time `json:"starts_at"`
	EndsAt            *time.Time `json:"ends_at"`
	Enabled           *bool      `json:"enabled"`
}

// UpdatePromotion updates a promotion.
func (s *Service) UpdatePromotion(ctx context.Context, id int64, input UpdatePromotionInput) (*entity.Promotion, error) {
	promo, err := s.promoRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("promotion not found: %w", err)
	}
	if input.Name != nil {
		promo.Name = *input.Name
	}
	if input.Description != nil {
		promo.Description = *input.Description
	}
	if input.DiscountType != nil {
		promo.DiscountType = *input.DiscountType
	}
	if input.DiscountValue != nil {
		promo.DiscountValue = *input.DiscountValue
	}
	if input.MaxDiscountAmount != nil {
		promo.MaxDiscountAmount = *input.MaxDiscountAmount
	}
	if input.ApplicableScope != nil {
		promo.ApplicableScope = *input.ApplicableScope
	}
	if input.ApplicableIDs != nil {
		promo.ApplicableIDs = entity.Int64List(*input.ApplicableIDs)
	}
	if input.MaxUses != nil {
		promo.MaxUses = *input.MaxUses
	}
	if input.MaxUsesPerUser != nil {
		promo.MaxUsesPerUser = *input.MaxUsesPerUser
	}
	if input.StartsAt != nil {
		promo.StartsAt = input.StartsAt
	}
	if input.EndsAt != nil {
		promo.EndsAt = input.EndsAt
	}
	if input.Enabled != nil {
		promo.Enabled = *input.Enabled
	}
	promo.UpdatedAt = time.Now()
	if err := s.promoRepo.Update(ctx, promo); err != nil {
		return nil, fmt.Errorf("update promotion: %w", err)
	}
	return promo, nil
}

// DeletePromotion deletes a promotion.
func (s *Service) DeletePromotion(ctx context.Context, id int64) error {
	return s.promoRepo.Delete(ctx, id)
}

// ValidatePromotionResult is the result of validating a promotion code.
type ValidatePromotionResult struct {
	Valid          bool   `json:"valid"`
	DiscountType   string `json:"discount_type"`
	DiscountValue  int64  `json:"discount_value"`
	OriginalAmount int64  `json:"original_amount"`
	DiscountAmount int64  `json:"discount_amount"`
	PaidAmount     int64  `json:"paid_amount"`
	RemainingUses  int    `json:"remaining_uses"`
	ErrorMessage   string `json:"error_message,omitempty"`
}

// ValidatePromotion validates a promotion code against a variant and returns the discount.
// clientID > 0 enables per-user usage limit (max_uses_per_user) checking;
// pass 0 for admin preview calls where no client context exists.
func (s *Service) ValidatePromotion(ctx context.Context, code string, variantID int64, clientID int64) (*ValidatePromotionResult, error) {
	promo, err := s.promoRepo.GetByCode(ctx, code)
	if err != nil {
		return &ValidatePromotionResult{Valid: false, ErrorMessage: "invalid promotion code"}, nil
	}
	if !promo.Enabled {
		return &ValidatePromotionResult{Valid: false, ErrorMessage: "promotion is disabled"}, nil
	}
	now := time.Now()
	if promo.StartsAt != nil && now.Before(*promo.StartsAt) {
		return &ValidatePromotionResult{Valid: false, ErrorMessage: "promotion not started yet"}, nil
	}
	if promo.EndsAt != nil && now.After(*promo.EndsAt) {
		return &ValidatePromotionResult{Valid: false, ErrorMessage: "promotion expired"}, nil
	}
	if promo.MaxUses > 0 && promo.UsedCount >= promo.MaxUses {
		return &ValidatePromotionResult{Valid: false, ErrorMessage: "promotion usage limit reached"}, nil
	}
	// Check per-user usage limit when clientID is provided
	if clientID > 0 && promo.MaxUsesPerUser > 0 {
		usedByUser, err := s.orderRepo.CountByClientAndPromotion(ctx, clientID, promo.ID)
		if err != nil {
			return nil, fmt.Errorf("check per-user promotion usage: %w", err)
		}
		if int(usedByUser) >= promo.MaxUsesPerUser {
			return &ValidatePromotionResult{Valid: false, ErrorMessage: "promotion per-user usage limit reached"}, nil
		}
	}

	variant, err := s.variantRepo.GetByID(ctx, variantID)
	if err != nil {
		return nil, fmt.Errorf("variant not found: %w", err)
	}

	// Check applicability using shared entity method
	if !promo.IsPromotionApplicable(variant) {
		return &ValidatePromotionResult{Valid: false, ErrorMessage: "promotion not applicable to this variant"}, nil
	}

	originalAmount := variant.Price
	discount := calculateDiscount(promo, originalAmount)

	remainingUses := 0
	if promo.MaxUses > 0 {
		remainingUses = promo.MaxUses - promo.UsedCount
	}

	return &ValidatePromotionResult{
		Valid:          true,
		DiscountType:   promo.DiscountType,
		DiscountValue:  promo.DiscountValue,
		OriginalAmount: originalAmount,
		DiscountAmount: discount,
		PaidAmount:     originalAmount - discount,
		RemainingUses:  remainingUses,
	}, nil
}

// calculateDiscount computes the discount amount for a given promotion and original price.
func calculateDiscount(promo *entity.Promotion, originalAmount int64) int64 {
	switch promo.DiscountType {
	case entity.DiscountTypePercentage:
		discount := originalAmount * promo.DiscountValue / 100
		if promo.MaxDiscountAmount > 0 && discount > promo.MaxDiscountAmount {
			discount = promo.MaxDiscountAmount
		}
		return discount
	case entity.DiscountTypeFixedAmount:
		if promo.DiscountValue > originalAmount {
			return originalAmount
		}
		return promo.DiscountValue
	}
	return 0
}

// ──────────────────── Plan Order & Client Operations ────────────────────

// ListClientOrders returns order history for a client.
func (s *Service) ListClientOrders(ctx context.Context, clientID int64, limit, offset int) ([]entity.PlanOrder, int64, error) {
	return s.orderRepo.ListByClientID(ctx, clientID, limit, offset)
}

// RenewInput is the input for renewing a client's subscription.
type RenewInput struct {
	VariantID     int64  `json:"variant_id" binding:"required"`
	PromotionCode string `json:"promotion_code"`
}

// RenewResult is the result of a renewal operation.
type RenewResult struct {
	OrderID         int64      `json:"order_id"`
	OrderType       string     `json:"order_type"`
	VariantID       int64      `json:"variant_id"`
	VariantName     string     `json:"variant_name"`
	OriginalAmount  int64      `json:"original_amount"`
	DiscountAmount  int64      `json:"discount_amount"`
	PaidAmount      int64      `json:"paid_amount"`
	PromotionCode   string     `json:"promotion_code"`
	EffectiveFrom   time.Time  `json:"effective_from"`
	EffectiveTo     *time.Time `json:"effective_to"`
	ClientExpiresAt *time.Time `json:"client_expires_at"`
}

// Renew renews a client's subscription with the given variant.
func (s *Service) Renew(ctx context.Context, clientID int64, input RenewInput) (*RenewResult, error) {
	client, err := s.clientRepo.GetByID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("client not found: %w", err)
	}

	variant, err := s.variantRepo.GetByID(ctx, input.VariantID)
	if err != nil {
		return nil, fmt.Errorf("variant not found: %w", err)
	}

	// Calculate new expiry（永久有效的规格不设到期时间）
	now := time.Now()
	base := now
	if client.ExpiresAt != nil && client.ExpiresAt.After(now) {
		base = *client.ExpiresAt
	}
	newExpiry := variant.ExpiresFrom(base)

	// Apply promotion if provided
	var discountAmount int64
	var promoID *int64
	var promoCode string
	if input.PromotionCode != "" {
		result, err := s.ValidatePromotion(ctx, input.PromotionCode, input.VariantID, clientID)
		if err != nil {
			return nil, fmt.Errorf("validate promotion: %w", err)
		}
		if result.Valid {
			discountAmount = result.DiscountAmount
			promo, _ := s.promoRepo.GetByCode(ctx, input.PromotionCode)
			if promo != nil {
				promoID = &promo.ID
				promoCode = promo.Code
			}
		}
	}

	originalAmount := variant.Price
	paidAmount := originalAmount - discountAmount

	// Create order
	order := &entity.PlanOrder{
		ClientID:       clientID,
		OrderType:      entity.OrderTypeRenew,
		FromVariantID:  nil,
		ToVariantID:    input.VariantID,
		OriginalAmount: originalAmount,
		DiscountAmount: discountAmount,
		PaidAmount:     paidAmount,
		PromotionID:    promoID,
		PromotionCode:  promoCode,
		EffectiveFrom:  now,
		EffectiveTo:    newExpiry,
		Status:         entity.OrderStatusCompleted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.orderRepo.Create(ctx, order); err != nil {
		return nil, fmt.Errorf("create order: %w", err)
	}

	// Update client
	client.PlanVariantID = input.VariantID
	client.PlanID = variant.TemplateID
	client.ExpiresAt = newExpiry
	client.Status = "active"
	// 续费 = 累加：配额在原配额上继续加（买 N 次就是 N 份流量），已用流量不清零。
	if variant.QuotaBytes > 0 {
		client.QuotaBytes += variant.QuotaBytes
	}
	client.UpdatedAt = now
	if err := s.clientRepo.Update(ctx, client); err != nil {
		return nil, fmt.Errorf("update client: %w", err)
	}

	// Update subscription table to keep quota/expiry consistent
	s.syncSubscriptionAfterOrder(ctx, client, variant)

	// 购买周期：续费即开启新的流量周期（配额累加不清已用，但周期统计要分段）。
	if client.SubscriptionID != nil {
		if err := clienttraffic.Rollover(ctx, s.db, client.ID, *client.SubscriptionID, entity.ClientTrafficPeriodSourceRenew, variant.Name, &order.ID); err != nil {
			log.Printf("[plan] open traffic period for client %d failed: %v", client.ID, err)
		}
	}

	// Sync updated client config to all core servers (local + remote)
	if s.userSyncer != nil {
		go s.userSyncer.SyncUserToServers(context.Background(), clientID, "update")
	}

	// 促销码使用次数 +1（并发兜底）。这里必须**留下日志** ✗ 原来写的是 `_, _ = ...`：
	// 把"是否达到上限"和 error 一起丢掉 → 促销码被超用（折扣照给、计数没涨）或计数
	// 更新失败时，日志里没有任何痕迹，事后既发现不了、也无法对账。
	if promoID != nil {
		if promo, perr := s.promoRepo.GetByID(ctx, *promoID); perr != nil {
			log.Printf("[promo] load promotion %d for usage increment failed: %v", *promoID, perr)
		} else if promo != nil {
			ok, ierr := s.promoRepo.TryIncrementUsedCount(ctx, *promoID, promo.MaxUses)
			switch {
			case ierr != nil:
				log.Printf("[promo] increment used_count of promotion %d failed: %v", *promoID, ierr)
			case !ok:
				// 订单已成交、折扣已算进金额 ✗ 无法回退 → 记录以便发现"实际使用数超过上限"。
				log.Printf("[promo] promotion %d already reached max_uses=%d; order %d still received the discount",
					*promoID, promo.MaxUses, order.ID)
			}
		}
	}

	return &RenewResult{
		OrderID:         order.ID,
		OrderType:       order.OrderType,
		VariantID:       input.VariantID,
		VariantName:     variant.Name,
		OriginalAmount:  originalAmount,
		DiscountAmount:  discountAmount,
		PaidAmount:      paidAmount,
		PromotionCode:   promoCode,
		EffectiveFrom:   now,
		EffectiveTo:     newExpiry,
		ClientExpiresAt: newExpiry,
	}, nil
}

// UpgradeInput is the input for upgrading a client's plan.
type UpgradeInput struct {
	VariantID     int64  `json:"variant_id" binding:"required"`
	PromotionCode string `json:"promotion_code"`
}

// Upgrade schedules a plan upgrade that takes effect when the current
// subscription expires (same timing as Downgrade).
//
// 升级 = 预约切换：旧订阅先用到到期，下个计费周期才按新套餐生效。
// 付款/下单只登记一条 scheduled 订单，客户端套餐字段一律不动；
// 到点由 ProcessPendingDowngrades（调度器）统一切换。
// 计费口径：按新套餐一个完整周期收费（不折算旧套餐剩余价值），
// 因为旧周期并不会被吞掉，用户会完整用完。
func (s *Service) Upgrade(ctx context.Context, clientID int64, input UpgradeInput) (*RenewResult, error) {
	client, err := s.clientRepo.GetByID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("client not found: %w", err)
	}

	oldVariantID := client.PlanVariantID
	variant, err := s.variantRepo.GetByID(ctx, input.VariantID)
	if err != nil {
		return nil, fmt.Errorf("variant not found: %w", err)
	}

	// Validate that the target variant is actually an upgrade (higher price).
	if oldVariantID > 0 {
		oldVariant, err := s.variantRepo.GetByID(ctx, oldVariantID)
		if err == nil && oldVariant != nil && variant.Price <= oldVariant.Price {
			return nil, fmt.Errorf("target variant price (%d) is not higher than current (%d); use renew or downgrade instead", variant.Price, oldVariant.Price)
		}
	}

	// 同一时间只允许一条待生效的套餐变更，避免重复预约/重复扣费。
	if pending, err := s.hasPendingPlanChange(ctx, clientID); err != nil {
		return nil, err
	} else if pending {
		return nil, fmt.Errorf("there is already a pending plan change for this client")
	}

	now := time.Now()
	// Upgrade takes effect at current expiry
	var effectiveFrom time.Time
	if client.ExpiresAt != nil && client.ExpiresAt.After(now) {
		effectiveFrom = *client.ExpiresAt
	} else {
		effectiveFrom = now
	}
	newExpiry := variant.ExpiresFrom(effectiveFrom)

	// Apply promotion
	var discountAmount int64
	var promoID *int64
	var promoCode string
	if input.PromotionCode != "" {
		result, _ := s.ValidatePromotion(ctx, input.PromotionCode, input.VariantID, clientID)
		if result != nil && result.Valid {
			discountAmount = result.DiscountAmount
			promo, _ := s.promoRepo.GetByCode(ctx, input.PromotionCode)
			if promo != nil {
				promoID = &promo.ID
				promoCode = promo.Code
			}
		}
	}

	originalAmount := variant.Price
	paidAmount := originalAmount - discountAmount
	if paidAmount < 0 {
		paidAmount = 0
	}

	var fromVariantID *int64
	if oldVariantID > 0 {
		fromVariantID = &oldVariantID
	}

	order := &entity.PlanOrder{
		ClientID:       clientID,
		OrderType:      entity.OrderTypeUpgrade,
		FromVariantID:  fromVariantID,
		ToVariantID:    input.VariantID,
		OriginalAmount: originalAmount,
		DiscountAmount: discountAmount,
		PaidAmount:     paidAmount,
		PromotionID:    promoID,
		PromotionCode:  promoCode,
		EffectiveFrom:  effectiveFrom,
		EffectiveTo:    newExpiry,
		Status:         entity.OrderStatusScheduled,
		CreatedAt:      now,
		UpdatedAt:      now,
		Remark:         "scheduled upgrade, takes effect at current expiry",
	}
	if err := s.orderRepo.Create(ctx, order); err != nil {
		return nil, fmt.Errorf("create order: %w", err)
	}

	// 促销码使用次数 +1（并发兜底）。这里必须**留下日志** ✗ 原来写的是 `_, _ = ...`：
	// 把"是否达到上限"和 error 一起丢掉 → 促销码被超用（折扣照给、计数没涨）或计数
	// 更新失败时，日志里没有任何痕迹，事后既发现不了、也无法对账。
	if promoID != nil {
		if promo, perr := s.promoRepo.GetByID(ctx, *promoID); perr != nil {
			log.Printf("[promo] load promotion %d for usage increment failed: %v", *promoID, perr)
		} else if promo != nil {
			ok, ierr := s.promoRepo.TryIncrementUsedCount(ctx, *promoID, promo.MaxUses)
			switch {
			case ierr != nil:
				log.Printf("[promo] increment used_count of promotion %d failed: %v", *promoID, ierr)
			case !ok:
				// 订单已成交、折扣已算进金额 ✗ 无法回退 → 记录以便发现"实际使用数超过上限"。
				log.Printf("[promo] promotion %d already reached max_uses=%d; order %d still received the discount",
					*promoID, promo.MaxUses, order.ID)
			}
		}
	}

	return &RenewResult{
		OrderID:         order.ID,
		OrderType:       order.OrderType,
		VariantID:       input.VariantID,
		VariantName:     variant.Name,
		OriginalAmount:  originalAmount,
		DiscountAmount:  discountAmount,
		PaidAmount:      paidAmount,
		PromotionCode:   promoCode,
		EffectiveFrom:   effectiveFrom,
		EffectiveTo:     newExpiry,
		ClientExpiresAt: client.ExpiresAt,
	}, nil
}

// hasPendingPlanChange reports whether the client already has a scheduled
// (or recently unpaid) upgrade/downgrade that has not taken effect yet.
func (s *Service) hasPendingPlanChange(ctx context.Context, clientID int64) (bool, error) {
	var count int64
	// 未支付的预约单只在 30 分钟内阻塞新预约：用户放弃支付后不应被永久锁死。
	err := s.db.WithContext(ctx).Model(&entity.PlanOrder{}).
		Where("client_id = ?", clientID).
		Where("order_type IN ?", []string{entity.OrderTypeUpgrade, entity.OrderTypeDowngrade}).
		Where("status = ? OR (status = ? AND created_at >= ?)",
			entity.OrderStatusScheduled, entity.OrderStatusPending, time.Now().Add(-30*time.Minute)).
		Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("check pending plan change: %w", err)
	}
	return count > 0, nil
}

// syncSubscriptionAfterOrder updates the subscription table after a renew/upgrade
// to keep quota_bytes, quota_reset_cycle, expires_at, and status consistent with
// the updated client record. If the client has no subscription or subRepo is not
// injected, it is a no-op.
func (s *Service) syncSubscriptionAfterOrder(ctx context.Context, client *entity.Client, variant *entity.PlanVariant) {
	if s.subRepo == nil || client.SubscriptionID == nil {
		return
	}
	sub, err := s.subRepo.GetByID(ctx, *client.SubscriptionID)
	if err != nil || sub == nil {
		return
	}
	sub.QuotaBytes = client.QuotaBytes
	if variant.QuotaResetCycle != "" {
		sub.QuotaResetCycle = variant.QuotaResetCycle
	}
	if variant.QuotaResetDay != nil {
		sub.QuotaResetDay = variant.QuotaResetDay
	}
	sub.ExpiresAt = client.ExpiresAt
	sub.Status = "active"
	s.subRepo.Update(ctx, sub)
}

// DowngradeInput is the input for downgrading a client's plan (takes effect at expiry).
type DowngradeInput struct {
	VariantID int64 `json:"variant_id" binding:"required"`
}

// Downgrade schedules a downgrade for when the current subscription expires.
func (s *Service) Downgrade(ctx context.Context, clientID int64, input DowngradeInput) (*RenewResult, error) {
	client, err := s.clientRepo.GetByID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("client not found: %w", err)
	}

	oldVariantID := client.PlanVariantID
	variant, err := s.variantRepo.GetByID(ctx, input.VariantID)
	if err != nil {
		return nil, fmt.Errorf("variant not found: %w", err)
	}

	// Validate that the target variant is actually a downgrade (lower or equal price)
	if oldVariantID > 0 {
		oldVariant, err := s.variantRepo.GetByID(ctx, oldVariantID)
		if err == nil && oldVariant != nil {
			if variant.Price > oldVariant.Price {
				return nil, fmt.Errorf("target variant price (%d) is higher than current (%d); use upgrade instead", variant.Price, oldVariant.Price)
			}
			if variant.TemplateID != oldVariant.TemplateID && variant.Price == oldVariant.Price {
				return nil, fmt.Errorf("cannot downgrade to a different template at the same price")
			}
		}
	}

	// 同一时间只允许一条待生效的套餐变更（升级/降级共用同一把锁）。
	if pending, err := s.hasPendingPlanChange(ctx, clientID); err != nil {
		return nil, err
	} else if pending {
		return nil, fmt.Errorf("there is already a pending plan change for this client")
	}

	now := time.Now()
	// Downgrade takes effect at current expiry
	var effectiveFrom time.Time
	if client.ExpiresAt != nil && client.ExpiresAt.After(now) {
		effectiveFrom = *client.ExpiresAt
	} else {
		effectiveFrom = now
	}
	newExpiry := variant.ExpiresFrom(effectiveFrom)

	var fromVariantID *int64
	if oldVariantID > 0 {
		fromVariantID = &oldVariantID
	}

	order := &entity.PlanOrder{
		ClientID:       clientID,
		OrderType:      entity.OrderTypeDowngrade,
		FromVariantID:  fromVariantID,
		ToVariantID:    input.VariantID,
		OriginalAmount: variant.Price,
		DiscountAmount: 0,
		PaidAmount:     variant.Price,
		EffectiveFrom:  effectiveFrom,
		EffectiveTo:    newExpiry,
		Status:         entity.OrderStatusPending, // pending until expiry
		CreatedAt:      now,
		UpdatedAt:      now,
		Remark:         "scheduled downgrade, takes effect at current expiry",
	}
	if err := s.orderRepo.Create(ctx, order); err != nil {
		return nil, fmt.Errorf("create order: %w", err)
	}

	return &RenewResult{
		OrderID:        order.ID,
		OrderType:      order.OrderType,
		VariantID:      input.VariantID,
		VariantName:    variant.Name,
		OriginalAmount: variant.Price,
		DiscountAmount: 0,
		PaidAmount:     variant.Price,
		EffectiveFrom:  effectiveFrom,
		EffectiveTo:    newExpiry,
	}, nil
}

// ──────────────────── Node Permission Resolution ────────────────────

// AccessibleNodesResult contains the inbound configs and external nodes accessible by a template.
type AccessibleNodesResult struct {
	InboundConfigs []entity.InboundConfig `json:"inbound_configs"`
	ExternalNodes  []entity.ExternalNode  `json:"external_nodes"`
}

// GetTemplateByID returns a plan template by ID (without variants).
// This is a lightweight getter used by other services that only need template info.
func (s *Service) GetTemplateByID(ctx context.Context, id int64) (*entity.PlanTemplate, error) {
	return s.tmplRepo.GetByID(ctx, id)
}

// GetVariantByID returns a plan variant by ID.
// Used by other services to check variant properties (e.g. permanent duration).
func (s *Service) GetVariantByID(ctx context.Context, id int64) (*entity.PlanVariant, error) {
	return s.variantRepo.GetByID(ctx, id)
}

// ResolveClientNodes resolves all nodes accessible by a client via their plan template's node groups.
func (s *Service) ResolveClientNodes(ctx context.Context, clientID int64) (*AccessibleNodesResult, error) {
	client, err := s.clientRepo.GetByID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("client not found: %w", err)
	}
	if client.PlanID == 0 {
		return &AccessibleNodesResult{
			InboundConfigs: []entity.InboundConfig{},
			ExternalNodes:  []entity.ExternalNode{},
		}, nil
	}
	return s.GetAccessibleNodes(ctx, client.PlanID)
}

// ResolveClientNodeMembers returns the raw NodeGroupMember list for a client's plan template.
// Used for billing node ID filtering (replaces planNodeRepo.ListByPlanID).
func (s *Service) ResolveClientNodeMembers(ctx context.Context, clientID int64) ([]entity.NodeGroupMember, error) {
	client, err := s.clientRepo.GetByID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("client not found: %w", err)
	}
	if client.PlanID == 0 {
		return nil, nil
	}
	tmpl, err := s.tmplRepo.GetByID(ctx, client.PlanID)
	if err != nil {
		return nil, err
	}
	if len(tmpl.NodeGroupIDs) == 0 {
		return nil, nil
	}
	return s.memberRepo.ListByGroupIDs(ctx, []int64(tmpl.NodeGroupIDs))
}

// GetTemplateNodeMembers returns the raw NodeGroupMember list for a plan template.
// This is used by handlers that need member IDs for rendering and billing node selection.
func (s *Service) GetTemplateNodeMembers(ctx context.Context, templateID int64) ([]entity.NodeGroupMember, error) {
	tmpl, err := s.tmplRepo.GetByID(ctx, templateID)
	if err != nil {
		return nil, err
	}
	if len(tmpl.NodeGroupIDs) == 0 {
		return nil, nil
	}
	return s.memberRepo.ListByGroupIDs(ctx, []int64(tmpl.NodeGroupIDs))
}

// GetAccessibleNodes returns all nodes accessible by a plan template via its node groups.
func (s *Service) GetAccessibleNodes(ctx context.Context, templateID int64) (*AccessibleNodesResult, error) {
	tmpl, err := s.tmplRepo.GetByID(ctx, templateID)
	if err != nil {
		return nil, fmt.Errorf("template not found: %w", err)
	}

	members, err := s.memberRepo.ListByGroupIDs(ctx, []int64(tmpl.NodeGroupIDs))
	if err != nil {
		return nil, fmt.Errorf("list group members: %w", err)
	}

	result := &AccessibleNodesResult{
		InboundConfigs: []entity.InboundConfig{},
		ExternalNodes:  []entity.ExternalNode{},
	}
	seenInbound := make(map[int64]bool)
	seenExt := make(map[int64]bool)

	for _, m := range members {
		if !m.Enabled {
			continue
		}
		if m.InboundConfigID > 0 && !seenInbound[m.InboundConfigID] {
			ib, err := s.inboundRepo.GetByID(ctx, m.InboundConfigID)
			if err == nil && ib != nil && ib.Enabled {
				result.InboundConfigs = append(result.InboundConfigs, *ib)
				seenInbound[m.InboundConfigID] = true
			}
		}
		if m.ExternalNodeID > 0 && !seenExt[m.ExternalNodeID] {
			if s.extNodeRepo != nil {
				en, err := s.extNodeRepo.GetByID(ctx, m.ExternalNodeID)
				if err == nil && en != nil && en.Enabled {
					result.ExternalNodes = append(result.ExternalNodes, *en)
					seenExt[m.ExternalNodeID] = true
				}
			}
		}
	}

	return result, nil
}

// ──────────────────── Billing Node Options ────────────────────

// InboundWithServer is an InboundConfig enriched with its NodeServer name.
type InboundWithServer struct {
	entity.InboundConfig
	ServerName     string `json:"server_name" gorm:"column:server_name"`
	ServerNodeType string `json:"server_node_type" gorm:"column:server_node_type"`

	// Transport / Security 是从 config_json 解析出来的展示字段：
	// 仅凭 protocol 无法区分 vless 的 gRPC/TLS/Reality 等形态，UI 需要一个
	// 直观的「协议 · 传输 · 安全」三元组，否则列表里条目看起来全混在一起。
	Transport string `json:"transport" gorm:"-"`
	Security  string `json:"security" gorm:"-"`
}

// fillInboundTransportSecurity 从 config_json 解析传输层与安全层，填充展示字段。
//
//	xray    : streamSettings.network（raw/ws/grpc/httpupgrade/xhttp/kcp/quic/http）
//	          streamSettings.security（none/tls/reality）
//	sing-box: transport.type（http/ws/grpc/httpupgrade/quic）
//	          tls.enabled + tls.reality.enabled；hysteria2/tuic/naive 天然走 TLS
func fillInboundTransportSecurity(rows []InboundWithServer) {
	for i := range rows {
		var cfg map[string]interface{}
		if json.Unmarshal([]byte(rows[i].ConfigJSON), &cfg) != nil {
			continue
		}
		if isSingboxInboundConfig(cfg) {
			rows[i].Transport, rows[i].Security = singboxTransportSecurity(cfg)
			continue
		}
		if ss, ok := cfg["streamSettings"].(map[string]interface{}); ok {
			if n := domain.StreamTransport(ss); n != "" && n != "raw" && n != "tcp" {
				rows[i].Transport = n
			}
			if sec, ok := ss["security"].(string); ok && sec != "" && sec != "none" {
				rows[i].Security = sec
			}
		}
	}
}

// isSingboxInboundConfig 判断配置是否为 sing-box 形态（有 type 字段、无 settings）。
func isSingboxInboundConfig(cfg map[string]interface{}) bool {
	if cfg == nil {
		return false
	}
	if _, hasSettings := cfg["settings"]; hasSettings {
		return false
	}
	_, hasType := cfg["type"]
	return hasType
}

// singboxTransportSecurity 解析 sing-box 入站的传输层与安全层。
func singboxTransportSecurity(cfg map[string]interface{}) (transport, security string) {
	if t, ok := cfg["transport"].(map[string]interface{}); ok {
		if tt, ok := t["type"].(string); ok {
			switch tt {
			case "http":
				transport = "h2"
			case "":
			default:
				transport = tt
			}
		}
	}
	proto, _ := cfg["type"].(string)
	switch proto {
	case "hysteria2", "tuic", "naive":
		security = "tls" // 这些协议天然走 TLS/QUIC
	}
	if tls, ok := cfg["tls"].(map[string]interface{}); ok {
		if enabled, _ := tls["enabled"].(bool); enabled || tls["reality"] != nil {
			security = "tls"
			if reality, ok := tls["reality"].(map[string]interface{}); ok && reality != nil {
				if on, has := reality["enabled"].(bool); !has || on {
					security = "reality"
				}
			}
		}
	}
	return transport, security
}

// ListAllInboundsWithServer returns all inbound configs across all servers,
// enriched with the associated NodeServer name.
// Mirror node inbounds are excluded to avoid duplicates (they share the primary's config).
func (s *Service) ListAllInboundsWithServer(ctx context.Context) ([]InboundWithServer, error) {
	var results []InboundWithServer
	err := s.db.WithContext(ctx).
		Table("inbound_configs AS ic").
		Select("ic.*, ns.name AS server_name, ns.node_type AS server_node_type").
		Joins("LEFT JOIN node_servers AS ns ON ns.id = ic.server_id").
		Order("ns.sort_order, ns.id, ic.id").
		Find(&results).Error
	if err != nil {
		return nil, fmt.Errorf("list inbounds with server: %w", err)
	}

	// Filter out mirror node inbounds to avoid duplicates in the UI
	filtered := make([]InboundWithServer, 0, len(results))
	for _, r := range results {
		if r.ServerNodeType == string(entity.NodeTypeMirror) {
			continue // Skip mirror nodes
		}
		// join 直查库：config_json 是密文，展示前解密
		r.ConfigJSON = repository.DecryptConfigJSON(r.ConfigJSON)
		filtered = append(filtered, r)
	}

	// 补上展示用的传输层/安全层信息（协议 · 传输 · 安全）
	fillInboundTransportSecurity(filtered)

	return filtered, nil
}

// BillingNodeOption represents a node group member enriched with display info
// for billing node selection in the UI.
type BillingNodeOption struct {
	MemberID     int64  `json:"member_id"`
	Type         string `json:"type"` // "inbound" or "external"
	ServerID     int64  `json:"server_id"`
	ServerName   string `json:"server_name"` // host node name
	NodeName     string `json:"node_name"`   // inbound remark/tag or external node name
	Protocol     string `json:"protocol"`
	Port         int    `json:"port"`
	DisplayLabel string `json:"display_label"` // "主机节点 - 入口/节点名称 (protocol:port)"
	HasMirror    bool   `json:"has_mirror"`    // true if this server has mirror nodes
}

// GetBillingNodeOptions returns enriched node group members for a plan template,
// suitable for billing node selection in the UI. Each option shows the host
// node name, inbound/node name, and protocol:port.
func (s *Service) GetBillingNodeOptions(ctx context.Context, templateID int64) ([]BillingNodeOption, error) {
	members, err := s.GetTemplateNodeMembers(ctx, templateID)
	if err != nil {
		return nil, fmt.Errorf("get template node members: %w", err)
	}
	if len(members) == 0 {
		return []BillingNodeOption{}, nil
	}

	// Collect IDs for batch queries
	var inboundIDs, extNodeIDs []int64
	for _, m := range members {
		if m.InboundConfigID > 0 {
			inboundIDs = append(inboundIDs, m.InboundConfigID)
		}
		if m.ExternalNodeID > 0 {
			extNodeIDs = append(extNodeIDs, m.ExternalNodeID)
		}
	}

	// Batch fetch inbounds with server names
	inboundMap := make(map[int64]InboundWithServer)
	if len(inboundIDs) > 0 {
		var inbounds []InboundWithServer
		s.db.WithContext(ctx).
			Table("inbound_configs AS ic").
			Select("ic.*, ns.name AS server_name").
			Joins("LEFT JOIN node_servers AS ns ON ns.id = ic.server_id").
			Where("ic.id IN ?", inboundIDs).
			Find(&inbounds)
		for _, ib := range inbounds {
			ib.ConfigJSON = repository.DecryptConfigJSON(ib.ConfigJSON)
			inboundMap[ib.ID] = ib
		}
	}

	// Batch fetch external nodes
	extNodeMap := make(map[int64]entity.ExternalNode)
	if s.extNodeRepo != nil && len(extNodeIDs) > 0 {
		allExt, _ := s.extNodeRepo.ListAll(ctx)
		for _, en := range allExt {
			extNodeMap[en.ID] = en
		}
	}

	// Query which servers have mirror nodes (node_type='mirror' AND partner_server_id = serverID)
	mirroredServerIDs := make(map[int64]bool)
	var mirrorServers []entity.NodeServer
	s.db.WithContext(ctx).
		Where("node_type = ?", entity.NodeTypeMirror).
		Find(&mirrorServers)
	for _, ms := range mirrorServers {
		mirroredServerIDs[ms.PartnerServerID] = true
	}

	options := make([]BillingNodeOption, 0, len(members))
	for _, m := range members {
		if !m.Enabled {
			continue
		}
		opt := BillingNodeOption{MemberID: m.ID}

		if m.InboundConfigID > 0 {
			ib, ok := inboundMap[m.InboundConfigID]
			if !ok || !ib.Enabled {
				continue
			}
			opt.Type = "inbound"
			opt.ServerID = ib.ServerID
			opt.ServerName = ib.ServerName
			if opt.ServerName == "" {
				opt.ServerName = "本地节点"
			}
			opt.NodeName = ib.Remark
			if opt.NodeName == "" {
				opt.NodeName = ib.Tag
			}
			opt.Protocol = ib.Protocol
			opt.Port = ib.Port
			opt.HasMirror = mirroredServerIDs[ib.ServerID]
			opt.DisplayLabel = fmt.Sprintf("%s - %s (%s:%d)", opt.ServerName, opt.NodeName, opt.Protocol, opt.Port)
		} else if m.ExternalNodeID > 0 {
			en, ok := extNodeMap[m.ExternalNodeID]
			if !ok || !en.Enabled {
				continue
			}
			opt.Type = "external"
			opt.ServerName = "外部节点"
			opt.NodeName = en.Name
			opt.Protocol = en.Protocol
			opt.Port = en.Port
			opt.DisplayLabel = fmt.Sprintf("%s - %s (%s:%d)", opt.ServerName, opt.NodeName, opt.Protocol, opt.Port)
		} else {
			continue
		}

		options = append(options, opt)
	}

	return options, nil
}
