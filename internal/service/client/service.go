package client

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"corefusion/internal/auth/password"
	"corefusion/internal/model/entity"
	"corefusion/internal/service/clienttraffic"
	"corefusion/internal/service/inbounduser"
	"corefusion/internal/service/plan"
	"corefusion/internal/store/repository"
)

// InboundUserManager manages users in inbound configs (pause/resume/add/remove).
type InboundUserManager interface {
	AddUserToInbound(ctx context.Context, inboundTag, email, uuid, password, flow, method string) error
	// AddUserToInboundWithProtocol 显式指定协议，避免 tag 不含协议名时被推断错：
	// 上下行分离要把上行用户的凭据复制到下行入站，字段名（id/uuid/auth/password）
	// 必须按目标入站的真实协议写。
	AddUserToInboundWithProtocol(ctx context.Context, inboundTag, protocol, email, uuid, password, flow, method string) error
	// UpsertUserInbound 保证账号存在且凭据与传入值一致（存在但凭据不同则修正）。
	// 上下行分离用它把下行账号与上行凭据对齐，避免残留旧凭据。
	UpsertUserInbound(ctx context.Context, inboundTag, protocol, email, uuid, password, flow, method string) error
	RemoveUserFromInbound(ctx context.Context, inboundTag, email string) error
	PauseUser(ctx context.Context, inboundID int64, email string) error
	ResumeUser(ctx context.Context, inboundID int64, email string) error
}

// TrafficResetHook resets inbound config traffic and triggers remote sync.
type TrafficResetHook interface {
	ResetUserTrafficByEmail(ctx context.Context, email string) ([]int64, error)
	SyncServerConfig(ctx context.Context, serverID int64, coreType string)
}

// Service handles client business logic.
type Service struct {
	clientRepo  *repository.ClientRepository
	planSvc     *plan.Service
	subRepo     *repository.SubscriptionRepository
	inboundRepo *repository.InboundConfigRepository
	userManager InboundUserManager
	trafficHook TrafficResetHook
	// balanceCleaner 是"删除客户时级联清理余额/流水"的能力 ✓（可选注入 ✓）。
	balanceCleaner BalanceCleaner
	// rateLimitUpdater 是"客户限速变更 → 节点立即生效"的推送能力 ✓（可选注入 ✓）。
	rateLimitUpdater RateLimitUpdater
	// db 用于客户购买周期流量（client_traffic_periods）的读写。
	db *gorm.DB
}

// BalanceCleaner 是"按客户 ID 清理余额与余额流水"的能力 ✓（由余额/流水仓储实现 ✓）。
type BalanceCleaner interface {
	DeleteBalanceByClientID(ctx context.Context, clientID int64) error
	DeleteTxnsByClientID(ctx context.Context, clientID int64) error
}

// RateLimitUpdater 是"订阅限速参数变更 → 推送所有启用限流的节点立即生效"的能力
// （由 ratelimit.Service 实现；Agent 按 action=update 更新 tc class 并重建 connlimit）。
type RateLimitUpdater interface {
	PushSubscriptionRateUpdate(ctx context.Context, subID int64, maxDownMbps, maxUpMbps, connLimit, deviceLimit int32) error
}

// SetBalanceCleaner 注入余额级联清理能力 ✓。
func (s *Service) SetBalanceCleaner(c BalanceCleaner) { s.balanceCleaner = c }

// SetRateLimitUpdater 注入限速变更推送能力 ✓（router 装配时调用）。
func (s *Service) SetRateLimitUpdater(u RateLimitUpdater) { s.rateLimitUpdater = u }

// SetTrafficPeriodDB 注入数据库句柄，用于客户购买周期流量的读写。
func (s *Service) SetTrafficPeriodDB(db *gorm.DB) { s.db = db }

// ListTrafficPeriods returns the client's purchase-cycle traffic rows (newest first).
func (s *Service) ListTrafficPeriods(ctx context.Context, clientID int64, limit int) ([]entity.ClientTrafficPeriod, error) {
	if s.db == nil {
		return []entity.ClientTrafficPeriod{}, nil
	}
	return repository.NewClientTrafficPeriodRepository(s.db).ListByClient(ctx, clientID, limit)
}

// NewService creates a new client service.
func NewService(
	clientRepo *repository.ClientRepository,
	planSvc *plan.Service,
	subRepo *repository.SubscriptionRepository,
	inboundRepo *repository.InboundConfigRepository,
	userManager InboundUserManager,
) *Service {
	return &Service{
		clientRepo:  clientRepo,
		planSvc:     planSvc,
		subRepo:     subRepo,
		inboundRepo: inboundRepo,
		userManager: userManager,
	}
}

// SetTrafficResetHook sets the hook for resetting inbound traffic and syncing.
func (s *Service) SetTrafficResetHook(hook TrafficResetHook) {
	s.trafficHook = hook
}

// --- Client operations ---

func (s *Service) ListClients(ctx context.Context, planID int64, status string, limit, offset int) ([]entity.Client, int64, error) {
	return s.clientRepo.List(ctx, planID, status, limit, offset)
}

func (s *Service) GetClient(ctx context.Context, id int64) (*entity.Client, error) {
	return s.clientRepo.GetByID(ctx, id)
}

type CreateClientInput struct {
	Email            string  `json:"email" binding:"required"`
	Password         string  `json:"password" binding:"omitempty,max=72"`
	PlanID           int64   `json:"plan_id" binding:"required"`
	PlanVariantID    int64   `json:"plan_variant_id"`
	QuotaBytes       int64   `json:"quota_bytes"`
	SpeedLimitMbps   int     `json:"speed_limit_mbps"`
	SpeedLimitUpMbps int     `json:"speed_limit_up_mbps"`
	ConcurrentLimit  int     `json:"concurrent_limit"`
	ExpiresAt        *string `json:"expires_at"`
	Remark           string  `json:"remark"`
}

// CreateClient creates a client, generates accounts for all accessible inbounds, and creates a subscription.
func (s *Service) CreateClient(ctx context.Context, input CreateClientInput) (*entity.Client, error) {
	// Get plan template
	tmpl, err := s.planSvc.GetTemplateByID(ctx, input.PlanID)
	if err != nil {
		return nil, fmt.Errorf("plan template not found: %w", err)
	}

	// Check email uniqueness
	if _, err := s.clientRepo.GetByEmail(ctx, input.Email); err == nil {
		return nil, fmt.Errorf("email already exists: %s", input.Email)
	}

	// Determine quota
	quota := input.QuotaBytes
	if quota <= 0 {
		quota = tmpl.DefaultQuotaBytes
	}

	// Parse expiry
	var expiresAt *time.Time
	if input.ExpiresAt != nil && *input.ExpiresAt != "" {
		t, err := time.Parse("2006-01-02", *input.ExpiresAt)
		if err == nil {
			expiresAt = &t
		}
	}
	if expiresAt == nil {
		// 永久有效的规格不设到期时间，不能被默认值补成 30 天。
		permanent := false
		if input.PlanVariantID > 0 {
			if v, verr := s.planSvc.GetVariantByID(ctx, input.PlanVariantID); verr == nil && v.IsPermanent() {
				permanent = true
			}
		}
		if !permanent && tmpl.DefaultQuotaResetCycle != "" {
			t := time.Now().AddDate(0, 0, 30)
			expiresAt = &t
		}
	}

	// Create client
	// ⚠ 密码必须**哈希后**落库 ✗：客户端登录走 password.Check(input.Password, client.Password) ✓，
	// 而这里原本直接落**明文** ✗ → 通过管理接口建出来的客户端**永远登录不上** ✗（端到端测试踩到 ✓）。
	// 同文件的 UpdateClient 也已改为同样处理 ✓。
	// 哈希失败（例如超过 bcrypt 的 72 字节上限）必须**报错拒绝** ✗，绝不退化成明文/可逆存储。
	pwdHash := ""
	if input.Password != "" {
		h, err := hashClientPassword(input.Password)
		if err != nil {
			return nil, fmt.Errorf("hash client password: %w", err)
		}
		pwdHash = h
	}
	client := &entity.Client{
		Email:            input.Email,
		Password:         pwdHash,
		PlanID:           input.PlanID,
		PlanVariantID:    input.PlanVariantID,
		Status:           "active",
		QuotaBytes:       quota,
		SpeedLimitMbps:   input.SpeedLimitMbps,
		SpeedLimitUpMbps: input.SpeedLimitUpMbps,
		ConcurrentLimit:  input.ConcurrentLimit,
		ExpiresAt:        expiresAt,
		Remark:           input.Remark,
	}
	if err := s.clientRepo.Create(ctx, client); err != nil {
		return nil, err
	}

	// Get accessible nodes for the plan template
	accessResult, err := s.planSvc.GetAccessibleNodes(ctx, input.PlanID)
	if err != nil || len(accessResult.InboundConfigs) == 0 {
		log.Printf("client: no accessible nodes for plan %d, skipping account generation", input.PlanID)
		return client, nil
	}

	// Generate accounts for each accessible inbound
	token := generateToken(32)
	var subID int64

	for _, inbound := range accessResult.InboundConfigs {
		if !inbound.Enabled {
			continue
		}

		// Generate unique email for this inbound: {email}_{tag_prefix}
		inboundEmail := generateInboundEmail(input.Email, inbound.Tag)

		// Generate protocol credentials（统一口径见 credentials.go）
		uuid, password, flow, method := credentialsForInbound(&inbound)

		// Add user to inbound via xray gRPC（显式传协议，避免 tag 不含协议名时推断错）
		if s.userManager != nil {
			if err := s.userManager.AddUserToInboundWithProtocol(ctx, inbound.Tag, inbound.Protocol, inboundEmail, uuid, password, flow, method); err != nil {
				log.Printf("client: failed to add user %s to inbound %s: %v", inboundEmail, inbound.Tag, err)
			}
			// 上下行分离：被该入站引用的下行入站也要有同凭据账号，
			// 否则客户端从下行入口认证失败（下行不在套餐节点组时不会自动建号）。
			s.followDownloadTarget(ctx, inbound, input.Email)
		}
	}

	// Create subscription
	sub := &entity.Subscription{
		ClientID:                client.ID,
		Format:                  "base64_uri",
		Token:                   token,
		TokenVersion:            1,
		Status:                  "active",
		SecurityMode:            "token_only",
		BindMode:                "none",
		QuotaResetCycle:         "none",
		QuotaBytes:              quota,
		SuspendOnQuotaExhausted: 1,
		QuotaState:              "normal",
	}
	if expiresAt != nil {
		sub.ExpiresAt = expiresAt
	}
	if err := s.subRepo.Create(ctx, sub); err != nil {
		log.Printf("client: failed to create subscription: %v", err)
	} else {
		subID = sub.ID
		client.SubscriptionID = &subID
		s.clientRepo.UpdateSubscriptionID(ctx, client.ID, subID)
	}

	return client, nil
}

// SuspendClient suspends a client and pauses all inbound users.
func (s *Service) SuspendClient(ctx context.Context, id int64) error {
	client, err := s.clientRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if client.Status == "suspended" {
		return fmt.Errorf("already suspended")
	}

	now := time.Now()
	client.Status = "suspended"
	client.SuspendedAt = &now
	// 管理员手动封禁不可自助解封（客户端封禁原因字段，见 entity.Client.SuspendReason）
	client.SuspendReason = "admin"
	if err := s.clientRepo.Update(ctx, client); err != nil {
		return err
	}
	// 安全审计 v7 M-2：只改状态不会让已签发的 access token 失效（最长 24h）。
	// 封禁必须同时把令牌版本 +1，和登出/踢下线同口径。
	if err := s.clientRepo.BumpTokenVersion(ctx, id); err != nil {
		return err
	}

	// Pause users in all accessible inbounds
	s.pauseResumeAll(ctx, client.Email, client.PlanID, true)
	return nil
}

// RestoreClient restores a suspended client.
func (s *Service) RestoreClient(ctx context.Context, id int64) error {
	client, err := s.clientRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if client.Status == "active" {
		return nil
	}

	client.Status = "active"
	client.SuspendedAt = nil
	client.SuspendReason = ""
	if err := s.clientRepo.Update(ctx, client); err != nil {
		return err
	}

	// Resume users in all accessible inbounds
	s.pauseResumeAll(ctx, client.Email, client.PlanID, false)
	return nil
}

// ResetUsage resets a client's traffic usage.
// Also resets _usedUp/_usedDown in inbound configs and syncs to remote nodes.
func (s *Service) ResetUsage(ctx context.Context, id int64) error {
	client, err := s.clientRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	client.UsedBytes = 0
	if client.Status == "suspended" {
		client.Status = "active"
		client.SuspendedAt = nil
		client.SuspendReason = ""
		// Resume users
		s.pauseResumeAll(ctx, client.Email, client.PlanID, false)
	}
	if err := s.clientRepo.Update(ctx, client); err != nil {
		return err
	}

	// Reset subscription cache columns
	if client.SubscriptionID != nil && *client.SubscriptionID > 0 {
		if s.subRepo != nil {
			sub, err := s.subRepo.GetByID(ctx, *client.SubscriptionID)
			if err == nil && sub != nil {
				sub.UsedBytesCache = 0
				sub.UploadBytesCache = 0
				sub.DownloadBytesCache = 0
				sub.QuotaState = "normal"
				now := time.Now()
				sub.LastResetAt = &now
				_ = s.subRepo.Update(ctx, sub)
			}
		}
	}

	// Reset _usedUp/_usedDown in inbound configs + sync to remote
	if s.trafficHook != nil {
		serverIDs, err := s.trafficHook.ResetUserTrafficByEmail(ctx, client.Email)
		if err != nil {
			log.Printf("resetUsage: failed to reset inbound traffic for %s: %v", client.Email, err)
		} else {
			for _, sid := range serverIDs {
				if sid > 1 {
					s.trafficHook.SyncServerConfig(ctx, sid, "xray")
				}
			}
		}
	}

	return nil
}

// DeleteClient removes a client and all inbound users.
func (s *Service) DeleteClient(ctx context.Context, id int64) error {
	client, err := s.clientRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	// Remove users from all accessible inbounds
	accessResult, err := s.planSvc.GetAccessibleNodes(ctx, client.PlanID)
	if err == nil {
		for _, inbound := range accessResult.InboundConfigs {
			if s.userManager == nil {
				continue
			}
			// 按入站里**真实存在的账号**删除：tag 改过时按当前 tag 拼出的 email
			// 匹配不到存量账号，删客户会留下仍可认证的「僵尸账号」（安全问题）。
			if inboundEmail := inbounduser.ResolveEmail(inbound.ConfigJSON, client.Email, inbound.Tag); inboundEmail != "" {
				s.userManager.RemoveUserFromInbound(ctx, inbound.Tag, inboundEmail)
			}
			// 上下行分离：下行入站里的同客户账号一并删除，避免残留可认证账号。
			if target := s.downloadTargetOf(ctx, inbound); target != nil {
				if targetEmail := inbounduser.ResolveEmail(target.ConfigJSON, client.Email, target.Tag); targetEmail != "" {
					s.userManager.RemoveUserFromInbound(ctx, target.Tag, targetEmail)
				}
			}
		}
	}

	// 订阅是该客户端的**凭据** ✗ 原来删除客户端完全不管订阅：`subscriptions` 行会变成孤儿，
	// 而下发路径 `GET /sub/:token` 只按 token 查、**不校验客户端是否存在** →
	// "已删除客户端"的订阅链接**依然能拉到配置** ✗（等于删除没生效）。
	// 因此先吊销它的全部订阅（status=revoked → 下发直接 403），再删客户端。
	// 用"吊销"而不是"删除"：订阅行保留下来，访问日志 / 轮换记录仍能对上，便于审计。
	if s.subRepo != nil {
		if n, err := s.subRepo.RevokeByClientID(ctx, id, time.Now()); err != nil {
			log.Printf("[client] revoke subscriptions of client %d failed: %v", id, err)
		} else if n > 0 {
			log.Printf("[client] revoked %d subscription(s) of deleted client %d", n, id)
		}
	}

	// 删除客户 = 带走全部从属数据（订阅 / 订单 / 流水 / 工单 / 推荐 / 白名单…）：
	// 只吊销不删除会让这些行变成孤儿，SQLite 复用 ID 后会串到新客户身上
	// （真机出现过新账号看到别人 83 条订单）。清理失败就不删客户，避免留下半状态。
	if err := s.clientRepo.PurgeClientScopedData(ctx, id); err != nil {
		return fmt.Errorf("purge client scoped data: %w", err)
	}

	// ⚠ 余额与流水必须**级联删除** ✗：否则删号后余额行变孤儿 ✗，
	// 新注册客户撞上同一个 ID 时会把旧余额"继承"过去 ✗
	// （真机现象：新 OAuth 账号自带 74.50 测试余额 ✓ —— 真金白银的串号风险 ✓）。
	if s.balanceCleaner != nil {
		if err := s.balanceCleaner.DeleteTxnsByClientID(ctx, id); err != nil {
			log.Printf("[client] delete balance txns of client %d failed: %v", id, err)
		}
		if err := s.balanceCleaner.DeleteBalanceByClientID(ctx, id); err != nil {
			log.Printf("[client] delete balance of client %d failed: %v", id, err)
		}
	}

	return s.clientRepo.Delete(ctx, id)
}

// UpdateClient updates client fields.
func (s *Service) UpdateClient(ctx context.Context, id int64, input struct {
	Password         *string `json:"password" binding:"omitempty,max=72"`
	PlanID           *int64  `json:"plan_id"`
	PlanVariantID    *int64  `json:"plan_variant_id"`
	QuotaBytes       *int64  `json:"quota_bytes"`
	SpeedLimitMbps   *int    `json:"speed_limit_mbps"`
	SpeedLimitUpMbps *int    `json:"speed_limit_up_mbps"`
	ConcurrentLimit  *int    `json:"concurrent_limit"`
	ExpiresAt        *string `json:"expires_at"`
	Remark           *string `json:"remark"`
}) (*entity.Client, error) {
	client, err := s.clientRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	// 记录限速旧值：更新后若有变化则推送到节点立即生效（不必等用户重拉订阅）
	oldDown, oldUp, oldConn := client.SpeedLimitMbps, client.SpeedLimitUpMbps, client.ConcurrentLimit
	oldVariantID := client.PlanVariantID
	if input.Password != nil {
		h, err := hashClientPassword(*input.Password)
		if err != nil {
			return nil, fmt.Errorf("hash client password: %w", err)
		}
		client.Password = h
	}
	if input.QuotaBytes != nil {
		client.QuotaBytes = *input.QuotaBytes
	}
	if input.SpeedLimitMbps != nil {
		client.SpeedLimitMbps = *input.SpeedLimitMbps
	}
	if input.SpeedLimitUpMbps != nil {
		client.SpeedLimitUpMbps = *input.SpeedLimitUpMbps
	}
	if input.ConcurrentLimit != nil {
		client.ConcurrentLimit = *input.ConcurrentLimit
	}
	if input.ExpiresAt != nil {
		if *input.ExpiresAt == "" {
			client.ExpiresAt = nil
		} else {
			t, err := time.Parse("2006-01-02", *input.ExpiresAt)
			if err == nil {
				client.ExpiresAt = &t
			}
		}
	}
	if input.Remark != nil {
		client.Remark = *input.Remark
	}

	// Check if plan is being assigned
	planChanged := input.PlanID != nil && *input.PlanID > 0 && *input.PlanID != client.PlanID
	if planChanged {
		client.PlanID = *input.PlanID
		// Set quota from template if not explicitly set
		if input.QuotaBytes == nil || client.QuotaBytes <= 0 {
			if tmpl, err := s.planSvc.GetTemplateByID(ctx, client.PlanID); err == nil {
				client.QuotaBytes = tmpl.DefaultQuotaBytes
				// 限速三字段（下载/上传/并发）不在此物化模板值：0=订阅拉取时实时继承模板，
				// 非 0=个人覆盖（与 public.go/clientauth 的 push 回退逻辑同一语义），
				// 否则套餐后续调整限速不会跟随。
				if client.ExpiresAt == nil {
					t := time.Now().AddDate(0, 0, 30)
					client.ExpiresAt = &t
				}
			}
		}
	}
	if input.PlanVariantID != nil {
		client.PlanVariantID = *input.PlanVariantID
	}
	// 换到永久有效的规格时清掉到期时间（planChanged 分支里的默认 30 天兜底不适用）。
	if planChanged && input.ExpiresAt == nil {
		if v, verr := s.planSvc.GetVariantByID(ctx, client.PlanVariantID); verr == nil && v.IsPermanent() {
			client.ExpiresAt = nil
		}
	}

	if err := s.clientRepo.Update(ctx, client); err != nil {
		return nil, err
	}

	// If plan changed and no subscription exists, generate accounts and create subscription
	if planChanged && client.SubscriptionID == nil {
		s.generateAccountsForClient(ctx, client)
	}

	// 管理员改套餐/规格也是一次购买周期切换。
	variantChanged := input.PlanVariantID != nil && *input.PlanVariantID != oldVariantID
	if (planChanged || variantChanged) && s.db != nil && client.SubscriptionID != nil {
		var planName string
		if v, err := s.planSvc.GetVariantByID(ctx, client.PlanVariantID); err == nil && v != nil {
			planName = v.Name
		}
		if err := clienttraffic.Rollover(ctx, s.db, client.ID, *client.SubscriptionID, entity.ClientTrafficPeriodSourceAdminChange, planName, nil); err != nil {
			log.Printf("[client] open traffic period for client %d failed: %v", client.ID, err)
		}
	}

	// 限速三字段有变化 → 把生效值推送到所有启用限流的节点（立即生效，异步）。
	// 生效值口径与订阅拉取回退一致：客户字段 0=继承套餐模板值。
	if s.rateLimitUpdater != nil && client.SubscriptionID != nil &&
		(oldDown != client.SpeedLimitMbps || oldUp != client.SpeedLimitUpMbps || oldConn != client.ConcurrentLimit) {
		maxDown, maxUp, conn := client.SpeedLimitMbps, client.SpeedLimitUpMbps, client.ConcurrentLimit
		if tmpl, err := s.planSvc.GetTemplateByID(ctx, client.PlanID); err == nil && tmpl != nil {
			if maxDown == 0 {
				maxDown = tmpl.SpeedLimitMbps
			}
			if maxUp == 0 {
				maxUp = tmpl.SpeedLimitUpMbps
			}
			if conn == 0 {
				conn = tmpl.ConcurrentLimit
			}
		}
		subID := *client.SubscriptionID
		updater := s.rateLimitUpdater
		go func() {
			if err := updater.PushSubscriptionRateUpdate(context.Background(), subID,
				int32(maxDown), int32(maxUp), int32(conn), int32(client.DeviceLimit)); err != nil {
				log.Printf("[client] push rate update for subscription %d failed: %v", subID, err)
			}
		}()
	}

	return client, nil
}

// generateAccountsForClient creates subscription and generates accounts for all accessible inbounds.
func (s *Service) generateAccountsForClient(ctx context.Context, client *entity.Client) {
	accessResult, err := s.planSvc.GetAccessibleNodes(ctx, client.PlanID)
	if err != nil || len(accessResult.InboundConfigs) == 0 {
		log.Printf("client: no accessible nodes for plan %d, skipping account generation", client.PlanID)
		return
	}

	token := generateToken(32)

	for _, inbound := range accessResult.InboundConfigs {
		if !inbound.Enabled {
			continue
		}

		// 已有账号（含改过 tag 的旧后缀账号）就不要再建一条：重复账号会让
		// 订阅/流量统计口径分裂，客户端也可能拿到两条同节点。
		if inboundEmailTakenForClient(inbound.ConfigJSON, client.Email, inbound.Tag) {
			continue
		}

		inboundEmail := generateInboundEmail(client.Email, inbound.Tag)
		uuid, password, flow, method := credentialsForInbound(&inbound)

		if s.userManager != nil {
			if err := s.userManager.AddUserToInboundWithProtocol(ctx, inbound.Tag, inbound.Protocol, inboundEmail, uuid, password, flow, method); err != nil {
				log.Printf("client: failed to add user %s to inbound %s: %v", inboundEmail, inbound.Tag, err)
			}
			// 上下行分离：下行入站补同凭据账号。
			s.followDownloadTarget(ctx, inbound, client.Email)
		}
	}

	// Create subscription
	sub := &entity.Subscription{
		ClientID:                client.ID,
		Format:                  "base64_uri",
		Token:                   token,
		TokenVersion:            1,
		Status:                  "active",
		SecurityMode:            "token_only",
		BindMode:                "none",
		QuotaResetCycle:         "none",
		QuotaBytes:              client.QuotaBytes,
		SuspendOnQuotaExhausted: 1,
		QuotaState:              "normal",
	}
	if client.ExpiresAt != nil {
		sub.ExpiresAt = client.ExpiresAt
	}
	if err := s.subRepo.Create(ctx, sub); err != nil {
		log.Printf("client: failed to create subscription: %v", err)
	} else {
		s.clientRepo.UpdateSubscriptionID(ctx, client.ID, sub.ID)
	}
}

// SyncAccountsForNewInbound creates accounts for all active clients bound to the
// given plan template on the specified inbound config. This is called when a new
// node (InboundConfig) is added to a plan's node group, ensuring that existing
// clients automatically get accounts on the new node.
func (s *Service) SyncAccountsForNewInbound(ctx context.Context, templateID int64, inboundConfigID int64) error {
	// Get the inbound config
	inbound, err := s.inboundRepo.GetByID(ctx, inboundConfigID)
	if err != nil {
		return fmt.Errorf("inbound config not found: %w", err)
	}
	if !inbound.Enabled {
		log.Printf("client: inbound config %d is disabled, skipping account sync", inboundConfigID)
		return nil
	}

	// Find all active clients bound to this plan template
	clients, err := s.clientRepo.ListByPlanID(ctx, templateID)
	if err != nil {
		return fmt.Errorf("failed to list clients for plan %d: %w", templateID, err)
	}

	if len(clients) == 0 {
		log.Printf("client: no active clients for plan %d, skipping account sync", templateID)
		return nil
	}

	// For each client, create an account on the new inbound if not already present
	for _, client := range clients {
		inboundEmail := generateInboundEmail(client.Email, inbound.Tag)

		// 判重必须按「客户」而不是「按当前 tag 拼出的那个 email」：入站 tag 改过
		// （inbound-vmess-36833 → inbound-vmess-36832）时，存量账号后缀仍是旧 tag，
		// 精确比对会判「没有」→ 全量同步再给同一客户加一条新 email，同一入站出现
		// 两个账号（订阅/流量统计口径分裂，用户看到重复节点）。
		if inboundEmailTakenForClient(inbound.ConfigJSON, client.Email, inbound.Tag) {
			continue
		}

		// Generate credentials（统一口径见 credentials.go）
		uuid, password, flow, method := credentialsForInbound(inbound)

		// Add user to inbound (this updates DB and calls xray API for all nodes)
		if s.userManager != nil {
			if err := s.userManager.AddUserToInboundWithProtocol(ctx, inbound.Tag, inbound.Protocol, inboundEmail, uuid, password, flow, method); err != nil {
				log.Printf("client: failed to sync account for %s on inbound %s: %v", inboundEmail, inbound.Tag, err)
			}
			// 新入站若引用了下行入口，同样要为已有客户补建下行账号。
			s.followDownloadTarget(ctx, *inbound, client.Email)
		}

		// Refresh inbound config_json after adding user
		updated, err := s.inboundRepo.GetByID(ctx, inboundConfigID)
		if err == nil {
			inbound = updated
		}
	}

	log.Printf("client: account sync complete for plan %d, inbound %d (%d clients)", templateID, inboundConfigID, len(clients))
	return nil
}

// pauseResumeAll pauses or resumes users in all accessible inbounds of a plan template.
//
// 操作对象必须是**入站里真实存在的账号 email**：入站 tag 改过时，按当前 tag 拼出的
// email 与存量账号后缀不一致，Pause/Resume 会打到一个不存在的账号上 —— 表现为
// 「暂停了但仍能连」「恢复后仍连不上」。这里用 ResolveEmail 定位实际账号，
// 该入站本来就没有这个客户时直接跳过（不凭空创建账号）。
func (s *Service) pauseResumeAll(ctx context.Context, email string, planID int64, pause bool) {
	if s.userManager == nil {
		return
	}
	accessResult, err := s.planSvc.GetAccessibleNodes(ctx, planID)
	if err != nil {
		return
	}
	for _, inbound := range accessResult.InboundConfigs {
		if inboundEmail := inbounduser.ResolveEmail(inbound.ConfigJSON, email, inbound.Tag); inboundEmail != "" {
			if pause {
				s.userManager.PauseUser(ctx, inbound.ID, inboundEmail)
			} else {
				s.userManager.ResumeUser(ctx, inbound.ID, inboundEmail)
			}
		}
		// 上下行分离：下行入站里同客户的账号也要一起暂停/恢复，
		// 否则只封上行、下行仍可用（或反之恢复不完整）。
		if target := s.downloadTargetOf(ctx, inbound); target != nil {
			if targetEmail := inbounduser.ResolveEmail(target.ConfigJSON, email, target.Tag); targetEmail != "" {
				if pause {
					s.userManager.PauseUser(ctx, target.ID, targetEmail)
				} else {
					s.userManager.ResumeUser(ctx, target.ID, targetEmail)
				}
			}
		}
	}
}

// generateInboundEmail creates a unique email per inbound to avoid xray stats conflicts.
func generateInboundEmail(baseEmail, tag string) string {
	// Extract short tag suffix (e.g., "inbound-vless-20296" -> "vless20296")
	parts := strings.Split(tag, "-")
	if len(parts) >= 3 {
		return fmt.Sprintf("%s_%s%s", baseEmail, parts[1], parts[len(parts)-1])
	}
	return fmt.Sprintf("%s_%s", baseEmail, tag)
}

func generateToken(n int) string {
	return randomHex(n)
}

// hashClientPassword hashes a password using bcrypt.
//
// 绝不"降级"：早期版本在 bcrypt 失败时退化成 `salt + ":" + 明文密码` 落库 ✗，
// 后果是①密码可逆（拿到库文件即得客户门户密码）②门户登录只认 bcrypt → 账号永远登不上 ✗。
// 现在一律把错误交给调用方去拒绝请求。
func hashClientPassword(pwd string) (string, error) {
	return password.Hash(pwd)
}

// userExistsInConfig checks if a user with the given email already exists
// in the inbound config JSON's settings.clients or settings.users array.
// inboundEmailTakenForClient 判断某客户在入站里是否已有账号。
//
// 先按当前 tag 拼出的 email 精确比对（正常路径）；失败再按「同一客户」兜底
// （email == clientEmail 或 email 以 clientEmail+"_" 开头）。兜底只用于判重，
// 绝不会复用别人的账号：能匹配到的 email 一定以该客户邮箱开头。
//
// 为什么需要兜底：入站 tag 被改过时（端口一起变），存量账号 email 后缀仍是旧 tag，
// 全量同步账号/新建入站补账号若只做精确比对，就会给同一客户再加一条 → 重复账号。
func inboundEmailTakenForClient(configJSON, clientEmail, tag string) bool {
	return inbounduser.FindEntry(configJSON, clientEmail, tag) != nil
}

func userExistsInConfig(configJSON, email string) bool {
	var config map[string]interface{}
	if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
		return false
	}
	// 兼容 xray（settings.clients/users）与 sing-box（顶层 users[]，标识字段是 name）
	if findUserEntry(config, email) != nil {
		return true
	}
	settings, ok := config["settings"].(map[string]interface{})
	if !ok {
		return false
	}
	for _, key := range []string{"clients", "users"} {
		arr, ok := settings[key].([]interface{})
		if !ok {
			continue
		}
		for _, u := range arr {
			user, ok := u.(map[string]interface{})
			if !ok {
				continue
			}
			if userEmail, ok := user["email"].(string); ok && userEmail == email {
				return true
			}
		}
	}
	return false
}

// detectProtocol extracts the protocol type from an inbound tag.
// Tags follow the convention "inbound-{protocol}-{port}" (e.g. "inbound-vless-443").
// Returns the protocol string ("vless", "vmess", "trojan", "hysteria", "shadowsocks").
func detectProtocol(tag string) string {
	parts := strings.Split(tag, "-")
	if len(parts) >= 2 {
		protocol := parts[1]
		switch protocol {
		case "vless", "vmess", "trojan", "hysteria", "shadowsocks":
			return protocol
		}
	}
	// Fallback: check if tag contains a protocol keyword
	lower := strings.ToLower(tag)
	for _, p := range []string{"vless", "vmess", "trojan", "hysteria", "shadowsocks"} {
		if strings.Contains(lower, p) {
			return p
		}
	}
	return "vless" // default
}
