package nodeserver

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"corefusion/internal/model/entity"
	"corefusion/internal/runtime/agent"
	agentpb "corefusion/internal/runtime/agent/proto"
	systemSvc "corefusion/internal/service/system"
	"corefusion/internal/store/repository"
)

// 流量配额告警：监控类通知（有问题才发，每账期每节点最多一条）
const (
	// monitor.traffic_quota_threshold_percent：月流量达到配额该百分比时告警（默认 80，0 = 关闭）
	QuotaThresholdSetting = "monitor.traffic_quota_threshold_percent"
	// 预设模板名（与门户预设库对应；未启用时 NotifyTemplate 静默跳过）
	tmplNameQuotaThreshold = "节点流量配额告警"
)

// notifyQuotaEvent 发送流量配额告警（每账期去重：以账期起始日作为去重日的键）。
func (s *NodeTrafficQuotaService) notifyQuotaEvent(ctx context.Context, server *entity.NodeServer, eventKey string, periodStart time.Time, percent int) {
	day := periodStart.Format("2006-01-02")
	var count int64
	s.db.Model(&entity.NotificationSendLog{}).
		Where("event_key = ? AND client_key = ? AND day = ?", eventKey, server.Name, day).
		Count(&count)
	if count > 0 {
		return // 本账期已告警过 —— 静默跳过
	}
	vars := map[string]string{
		"node":    server.Name,
		"used":    fmt.Sprintf("%.2f", float64(server.TrafficUsedBytes)/1e9),
		"quota":   fmt.Sprintf("%.2f", float64(server.TrafficQuotaBytes)/1e9),
		"percent": fmt.Sprintf("%d", percent),
		"time":    time.Now().Format("2006-01-02 15:04:05"),
	}
	if err := systemSvc.NotifyTemplate(ctx, tmplNameQuotaThreshold, vars); err != nil {
		log.Printf("[TrafficQuota] quota alert for %s failed: %v", server.Name, err)
		return
	}
	s.db.Create(&entity.NotificationSendLog{
		EventKey: eventKey, ClientKey: server.Name, Day: day, CreatedAt: time.Now(),
	})
	log.Printf("[TrafficQuota] quota alert sent for %s (%s, %d%%)", server.Name, eventKey, percent)
}

// TrafficIfaceXrayUser is the interface name used for xray core user traffic
// records in node_traffic_usage. This separates xray user traffic from old
// NIC-based traffic records (which use "local", "eth0", etc.).
const TrafficIfaceXrayUser = "xray-user"

// NodeTrafficQuotaService manages monthly traffic quotas for node servers.
//
// Core logic:
//  1. Each heartbeat carries egress interface cumulative counters (rx/tx bytes).
//  2. We compute the delta since the last recorded counter → monthly accumulated traffic.
//  3. If accumulated traffic exceeds the quota, suspend the node (stop all cores).
//  4. On the billing reset day, reset the counter and re-enable the node.
type NodeTrafficQuotaService struct {
	db         *gorm.DB
	serverRepo *repository.NodeServerRepository
	nodeMgr    *agent.NodeServerManager

	mu sync.Mutex
}

// NewNodeTrafficQuotaService creates a new traffic quota service.
func NewNodeTrafficQuotaService(
	db *gorm.DB,
	serverRepo *repository.NodeServerRepository,
	nodeMgr *agent.NodeServerManager,
) *NodeTrafficQuotaService {
	return &NodeTrafficQuotaService{
		db:         db,
		serverRepo: serverRepo,
		nodeMgr:    nodeMgr,
	}
}

// Start begins the periodic quota check loop.
func (s *NodeTrafficQuotaService) Start(ctx context.Context) {
	// Initial check after 30 seconds (let heartbeats come in first)
	time.Sleep(30 * time.Second)
	s.checkAllQuotas(ctx)

	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.checkAllQuotas(ctx)
		}
	}
}

// StartLocalCollector accounts NIC traffic for the local (panel) node directly
// from the host's /proc/net/dev. The LocalAgent does not send heartbeats with
// egress counters, so without this the local node's traffic_used_bytes stays at
// 0 even though /api/v1/system/stats already reports the host NIC counters.
// It feeds the same ProcessHeartbeat accumulation used by remote Agents, so the
// local node shows up in the traffic dashboard alongside remote nodes.
func (s *NodeTrafficQuotaService) StartLocalCollector(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	// Prime the baseline so the first cycle does not register a huge delta.
	s.collectLocal()
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.collectLocal()
			}
		}
	}()
}

// collectLocal builds an AgentReport from the host NIC counters and feeds it
// through ProcessHeartbeat for every local server.
func (s *NodeTrafficQuotaService) collectLocal() {
	ctx := context.Background()
	locals, err := s.serverRepo.ListLocal(ctx)
	if err != nil || len(locals) == 0 {
		return
	}
	rx, tx := readHostNetCounters()
	if rx == 0 && tx == 0 {
		return
	}
	report := &agentpb.AgentReport{
		EgressInterface: "local",
		EgressRxBytes:   rx,
		EgressTxBytes:   tx,
		Timestamp:       time.Now().Unix(),
	}
	for i := range locals {
		s.ProcessHeartbeat(locals[i].ID, report)
	}
}

// readHostNetCounters sums cumulative rx/tx bytes across all non-loopback
// interfaces from /proc/net/dev, matching the accounting in system stats
// readNetwork. Returns total recv and sent bytes since boot.
func readHostNetCounters() (rx, tx int64) {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:idx])
		if iface == "lo" {
			continue
		}
		fields := strings.Fields(line[idx+1:])
		if len(fields) < 9 {
			continue
		}
		if v, err := strconv.ParseInt(fields[0], 10, 64); err == nil {
			rx += v
		}
		if v, err := strconv.ParseInt(fields[8], 10, 64); err == nil {
			tx += v
		}
	}
	return rx, tx
}

// ProcessHeartbeat processes egress interface traffic data from a heartbeat report.
//
// Deprecated: NIC-based traffic accounting has been replaced by xray user traffic
// accounting via AddUserTrafficDelta, called from:
//   - trafficsync.Service (local node, reset_=true xray stats)
//   - TrafficEventConsumer (remote nodes, via Agent heartbeat TrafficStats)
//
// This method is kept to satisfy the TrafficQuotaProcessor interface but no longer
// accumulates traffic, avoiding double counting with the xray user traffic path.
func (s *NodeTrafficQuotaService) ProcessHeartbeat(serverID int64, report *agentpb.AgentReport) {
	// No-op: traffic accounting is now handled by AddUserTrafficDelta.
}

// addTrafficDelta adds a traffic delta to the current billing period.
func (s *NodeTrafficQuotaService) addTrafficDelta(serverID int64, iface string, dRx, dTx int64) {
	now := time.Now()

	// Get the server to determine the billing period
	server, err := s.serverRepo.GetByID(context.Background(), serverID)
	if err != nil {
		return
	}

	// Traffic accounting is decoupled from quota enforcement: any node with a
	// configured egress interface is accounted (NIC rx/tx deltas), while only
	// nodes that also carry a quota can be suspended for exceeding it.
	//
	// if !server.HasTrafficQuota() {
	// 	return
	// }

	periodStart := s.computePeriodStart(now, server.TrafficQuotaResetDay)
	periodEnd := s.computePeriodEnd(now, server.TrafficQuotaResetDay)

	// Update or create the usage record for this period
	usage := &entity.NodeTrafficUsage{}
	// 同一账期只有一行（表上的唯一索引是 server_id + period_start，不含 interface）。
	// 旧版本可能写过 interface=local/eth0 的 NIC 行；现在 xray-user 是唯一权威来源，
	// 遇到旧行时直接把它迁移成 xray-user 并用本次增量覆盖，避免：
	//   1) 找不到 xray-user 行 → INSERT 撞唯一索引，新流量丢失；
	//   2) 把 xray 流量累加到旧 NIC 总量上，两套统计合并。
	result := s.db.Where("server_id = ? AND period_start = ?", serverID, periodStart).First(usage)

	if result.Error == gorm.ErrRecordNotFound {
		// Create new period record
		usage = &entity.NodeTrafficUsage{
			ServerID:    serverID,
			Interface:   iface,
			PeriodStart: periodStart,
			PeriodEnd:   periodEnd,
			RxBytes:     dRx,
			TxBytes:     dTx,
			TotalBytes:  dRx + dTx,
			QuotaBytes:  server.TrafficQuotaBytes,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.db.Create(usage).Error; err != nil {
			log.Printf("[TrafficQuota] failed to create usage record for server %d: %v", serverID, err)
		}
	} else if result.Error == nil {
		if usage.Interface != iface {
			// 迁移旧 NIC 行：丢弃旧的网卡口径，改为权威的 xray-user 本轮增量。
			s.db.Model(usage).Updates(map[string]interface{}{
				"interface":   iface,
				"rx_bytes":    dRx,
				"tx_bytes":    dTx,
				"total_bytes": dRx + dTx,
				"updated_at":  now,
			})
		} else {
			s.db.Model(usage).Updates(map[string]interface{}{
				"rx_bytes":    gorm.Expr("rx_bytes + ?", dRx),
				"tx_bytes":    gorm.Expr("tx_bytes + ?", dTx),
				"total_bytes": gorm.Expr("total_bytes + ?", dRx+dTx),
				"updated_at":  now,
			})
		}
	}

	// Update the cached used_bytes on the server entity from the authoritative
	// current-period row, instead of incrementing the cache. Incrementing used to
	// carry the previous period's total into the new one (and could double count
	// when a row for the new period already existed).
	var periodTotal int64
	if err := s.db.Model(&entity.NodeTrafficUsage{}).
		Where("server_id = ? AND period_start = ?", serverID, periodStart).
		Select("COALESCE(total_bytes, 0)").Scan(&periodTotal).Error; err != nil {
		log.Printf("[TrafficQuota] failed to read period total for server %d: %v", serverID, err)
		return
	}
	s.db.Model(&entity.NodeServer{}).Where("id = ?", serverID).Updates(map[string]interface{}{
		"traffic_used_bytes":   periodTotal,
		"traffic_period_start": periodStart,
	})
}

// AddUserTrafficDelta accumulates xray user traffic deltas into the current
// billing period's node_traffic_usage record. This replaces the NIC egress
// counter approach (addTrafficDelta) for traffic accounting: only xray user
// traffic (user>>>email>>>traffic>>>) is counted, automatically excluding
// API inbound and system traffic.
//
// Called by:
//   - trafficsync.Service (local node, via callback)
//   - TrafficEventConsumer (remote nodes, via callback)
func (s *NodeTrafficQuotaService) AddUserTrafficDelta(serverID int64, upDelta, downDelta int64) {
	if upDelta <= 0 && downDelta <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addTrafficDelta(serverID, TrafficIfaceXrayUser, downDelta, upDelta)
}

// checkAllQuotas checks all servers with traffic quotas and takes action.
func (s *NodeTrafficQuotaService) checkAllQuotas(ctx context.Context) {
	servers, err := s.serverRepo.ListAll(ctx)
	if err != nil {
		log.Printf("[TrafficQuota] failed to list servers: %v", err)
		return
	}

	now := time.Now()

	for _, server := range servers {
		// ── 账期重置对所有节点生效 ──
		// 以前这里先 `if !HasTrafficQuota() { continue }`，没有配额的节点
		// （包括本地面板节点）traffic_used_bytes 永远不会清零，月流量列会把
		// 历史累计当成“本月”，越滚越大。配额只影响“超限停机”，不应影响统计周期。
		periodStart := s.computePeriodStart(now, server.TrafficQuotaResetDay)
		needsReset := server.TrafficPeriodStart == nil || server.TrafficPeriodStart.Before(periodStart)

		if needsReset {
			s.resetPeriod(ctx, &server, periodStart)
			continue // After reset, skip quota check for this cycle
		}

		// ── 缓存值与本期账期行对账 ──
		// 旧版本在每次增量时都刷新 traffic_period_start，导致“无配额节点永远不
		// 进入 needsReset 分支”，traffic_used_bytes 从上个账期一直累加到现在。
		// 这里以本期 xray-user 行作为权威口径做一次校正，存量虚高值在启动后
		// 第一轮就会自动恢复；之后增量路径也始终写行总量，不会再漂移。
		var periodTotal int64
		if err := s.db.Model(&entity.NodeTrafficUsage{}).
			Where("server_id = ? AND period_start = ?", server.ID, periodStart).
			Select("COALESCE(total_bytes, 0)").Scan(&periodTotal).Error; err == nil && periodTotal != server.TrafficUsedBytes {
			s.db.Model(&entity.NodeServer{}).Where("id = ?", server.ID).
				Update("traffic_used_bytes", periodTotal)
			server.TrafficUsedBytes = periodTotal
		}

		if !server.HasTrafficQuota() {
			continue
		}

		// ── Check quota ──
		if server.TrafficUsedBytes >= server.TrafficQuotaBytes && !server.TrafficSuspended {
			// Quota exceeded — suspend the node
			s.suspendNode(ctx, &server)
		} else if server.TrafficUsedBytes < server.TrafficQuotaBytes && server.TrafficSuspended {
			// Under quota but still suspended — this can happen after manual reset
			// Do NOT auto-resume; admin must explicitly resume
			// Exception: if a new billing period started, the reset handler above will re-enable
		}

		// ── 阈值告警（监控类通知：达到阈值发一条，每账期每节点最多一次，其余轮次静默）──
		if !server.TrafficSuspended && server.TrafficQuotaBytes > 0 {
			thresholdPct := s.quotaThresholdPercent()
			if thresholdPct > 0 && server.TrafficUsedBytes >= server.TrafficQuotaBytes*int64(thresholdPct)/100 {
				s.notifyQuotaEvent(ctx, &server, "traffic_quota_threshold", periodStart, thresholdPct)
			}
		}
	}
}

// quotaThresholdPercent 读取告警阈值百分比（默认 80；设为 0 关闭阈值告警）。
// 直接读 system_settings，避免为单一设置引入 service 依赖。
func (s *NodeTrafficQuotaService) quotaThresholdPercent() int {
	pct := 80
	var val string
	// clause.Column 兼容三库（反引号在 PostgreSQL 会语法错误）
	if err := s.db.Table("system_settings").Select("value").Where(clause.Eq{Column: clause.Column{Name: "key"}, Value: QuotaThresholdSetting}).Scan(&val).Error; err == nil && val != "" {
		if n, perr := strconv.Atoi(val); perr == nil && n >= 0 && n <= 100 {
			pct = n
		}
	}
	return pct
}

// resetPeriod resets the billing period for a server.
// This happens on the billing reset day.
func (s *NodeTrafficQuotaService) resetPeriod(ctx context.Context, server *entity.NodeServer, periodStart time.Time) {
	log.Printf("[TrafficQuota] resetting billing period for server %d (%s)", server.ID, server.Name)

	now := time.Now()
	periodEnd := s.computePeriodEnd(now, server.TrafficQuotaResetDay)

	// Get the old period's total for the reset log (xray-user only)
	var oldUsage entity.NodeTrafficUsage
	s.db.Where("server_id = ? AND period_start = ? AND interface = ?", server.ID, server.TrafficPeriodStart, TrafficIfaceXrayUser).First(&oldUsage)

	// Create reset log
	if server.TrafficPeriodStart != nil {
		s.db.Create(&entity.TrafficQuotaResetLog{
			SubjectType:            "node_server",
			SubjectID:              server.ID,
			ResetCycle:             "monthly",
			PeriodStart:            *server.TrafficPeriodStart,
			PeriodEnd:              periodEnd,
			BilledBytesBeforeReset: server.TrafficUsedBytes,
			TriggerSource:          "auto_periodic",
			CreatedAt:              now,
		})
	}

	// Reset the server's traffic counters. If the new period already has usage
	// rows (traffic recorded right after the period boundary but before this
	// reset ran), keep that total instead of zeroing it — otherwise those bytes
	// are lost from the cached value until the next delta.
	var periodTotal int64
	s.db.Model(&entity.NodeTrafficUsage{}).
		Where("server_id = ? AND period_start = ? AND interface = ?", server.ID, periodStart, TrafficIfaceXrayUser).
		Select("COALESCE(total_bytes, 0)").Scan(&periodTotal)

	s.db.Model(&entity.NodeServer{}).Where("id = ?", server.ID).Updates(map[string]interface{}{
		"traffic_used_bytes":   periodTotal,
		"traffic_period_start": periodStart,
		"traffic_suspended":    false,
		"traffic_suspended_at": nil,
	})

	if server.TrafficSuspended {
		log.Printf("[TrafficQuota] re-enabling server %d after billing period reset", server.ID)
		s.resumeNode(ctx, server)
	}
}

// suspendNode stops all cores on a node and marks it as traffic-suspended.
func (s *NodeTrafficQuotaService) suspendNode(ctx context.Context, server *entity.NodeServer) {
	log.Printf("[TrafficQuota] SUSPENDING server %d (%s) — traffic quota exceeded: used=%d quota=%d",
		server.ID, server.Name, server.TrafficUsedBytes, server.TrafficQuotaBytes)

	// 超限告警（每账期一次；100% 超过任何阈值，单独事件键）
	periodStart := s.computePeriodStart(time.Now(), server.TrafficQuotaResetDay)
	s.notifyQuotaEvent(ctx, server, "traffic_quota_exceeded", periodStart, 100)

	now := time.Now()

	// Mark as suspended in DB
	s.db.Model(&entity.NodeServer{}).Where("id = ?", server.ID).Updates(map[string]interface{}{
		"traffic_suspended":    true,
		"traffic_suspended_at": now,
	})

	// Stop all cores on the server
	if s.nodeMgr != nil {
		// Get the server's supported cores
		supportedCores := parseSupportedCores(server.SupportedCores)
		for _, coreType := range supportedCores {
			if err := s.nodeMgr.ControlCore(ctx, server.ID, coreType, "stop"); err != nil {
				log.Printf("[TrafficQuota] failed to stop %s on server %d: %v", coreType, server.ID, err)
			}
		}
	}

	// Also mark the usage record as suspended
	s.db.Model(&entity.NodeTrafficUsage{}).
		Where("server_id = ? AND suspended = false", server.ID).
		Updates(map[string]interface{}{
			"suspended":    true,
			"suspended_at": now,
		})
}

// resumeNode re-enables a suspended node by restarting its cores.
func (s *NodeTrafficQuotaService) resumeNode(ctx context.Context, server *entity.NodeServer) {
	log.Printf("[TrafficQuota] RESUMING server %d (%s)", server.ID, server.Name)

	// Sync data and start cores
	if s.nodeMgr != nil {
		// Trigger a full data sync + start
		_, err := s.nodeMgr.SyncDataToServer(ctx, server.ID, true)
		if err != nil {
			log.Printf("[TrafficQuota] failed to sync+start server %d: %v", server.ID, err)
		}
	}
}

// ResumeServer manually resumes a traffic-suspended server.
// This is called from the API handler when an admin clicks "resume".
func (s *NodeTrafficQuotaService) ResumeServer(ctx context.Context, serverID int64) error {
	server, err := s.serverRepo.GetByID(ctx, serverID)
	if err != nil {
		return fmt.Errorf("server not found: %w", err)
	}

	if !server.TrafficSuspended {
		return fmt.Errorf("server is not traffic-suspended")
	}

	// Re-enable the server
	s.db.Model(&entity.NodeServer{}).Where("id = ?", serverID).Updates(map[string]interface{}{
		"traffic_suspended":    false,
		"traffic_suspended_at": nil,
	})

	// Resume the node (start cores)
	s.resumeNode(ctx, server)

	return nil
}

// GetTrafficUsage returns the current period's traffic usage for a server.
func (s *NodeTrafficQuotaService) GetTrafficUsage(ctx context.Context, serverID int64) (*entity.NodeTrafficUsage, error) {
	server, err := s.serverRepo.GetByID(ctx, serverID)
	if err != nil {
		return nil, fmt.Errorf("server not found: %w", err)
	}

	now := time.Now()
	periodStart := s.computePeriodStart(now, server.TrafficQuotaResetDay)

	var usage entity.NodeTrafficUsage
	result := s.db.Where("server_id = ? AND period_start = ? AND interface = ?", serverID, periodStart, TrafficIfaceXrayUser).First(&usage)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return nil, nil // No usage record yet
		}
		return nil, result.Error
	}
	return &usage, nil
}

// GetTrafficHistory returns traffic usage history for a server (last N months).
func (s *NodeTrafficQuotaService) GetTrafficHistory(ctx context.Context, serverID int64, months int) ([]entity.NodeTrafficUsage, error) {
	if months <= 0 {
		months = 6
	}
	cutoff := time.Now().AddDate(0, -months, 0)
	var usage []entity.NodeTrafficUsage
	// 仅返回 xray 核心用户流量记录，排除旧 NIC 网卡流量（interface="local" 等）
	result := s.db.Where("server_id = ? AND period_start >= ? AND interface = ?", serverID, cutoff, TrafficIfaceXrayUser).
		Order("period_start DESC").
		Find(&usage)
	if result.Error != nil {
		return nil, result.Error
	}
	return usage, nil
}

// GetTrafficHistoryByServers returns monthly traffic usage rows for a set of servers
// (used to aggregate a client's traffic history across the billing nodes of their subscription).
func (s *NodeTrafficQuotaService) GetTrafficHistoryByServers(ctx context.Context, serverIDs []int64, months int) ([]entity.NodeTrafficUsage, error) {
	if months <= 0 {
		months = 6
	}
	if len(serverIDs) == 0 {
		return []entity.NodeTrafficUsage{}, nil
	}
	cutoff := time.Now().AddDate(0, -months, 0)
	var usage []entity.NodeTrafficUsage
	// 仅返回 xray 核心用户流量记录
	result := s.db.WithContext(ctx).
		Where("server_id IN ? AND period_start >= ? AND interface = ?", serverIDs, cutoff, TrafficIfaceXrayUser).
		Order("period_start DESC").
		Find(&usage)
	if result.Error != nil {
		return nil, result.Error
	}
	return usage, nil
}

// ──────────────────────────────────────────────────────
// Period calculation helpers
// ──────────────────────────────────────────────────────

// computePeriodStart returns the start of the current billing period.
// The period starts on the configured reset day of each month.
func (s *NodeTrafficQuotaService) computePeriodStart(now time.Time, resetDay int) time.Time {
	if resetDay < 1 {
		resetDay = 1
	}
	if resetDay > 28 {
		resetDay = 28
	}

	// If today >= resetDay, period starts on resetDay of this month
	// If today < resetDay, period starts on resetDay of last month
	day := now.Day()
	year := now.Year()
	month := now.Month()

	if day >= resetDay {
		// Current period starts on resetDay of this month
		return time.Date(year, month, resetDay, 0, 0, 0, 0, now.Location())
	}

	// Current period starts on resetDay of previous month
	if month == 1 {
		return time.Date(year-1, 12, resetDay, 0, 0, 0, 0, now.Location())
	}
	return time.Date(year, month-1, resetDay, 0, 0, 0, 0, now.Location())
}

// computePeriodEnd returns the end of the current billing period.
func (s *NodeTrafficQuotaService) computePeriodEnd(now time.Time, resetDay int) time.Time {
	start := s.computePeriodStart(now, resetDay)
	return start.AddDate(0, 1, 0)
}

// parseSupportedCores parses the supported_cores JSON string into a slice.
func parseSupportedCores(jsonStr string) []string {
	if jsonStr == "" || jsonStr == "[]" {
		return nil
	}
	// Simple parsing: remove brackets and quotes
	s := jsonStr
	if len(s) > 2 && s[0] == '[' && s[len(s)-1] == ']' {
		s = s[1 : len(s)-1]
	}
	var cores []string
	for _, part := range splitByComma(s) {
		core := trimQuotes(part)
		if core != "" {
			cores = append(cores, core)
		}
	}
	return cores
}

func splitByComma(s string) []string {
	var parts []string
	current := ""
	for _, c := range s {
		if c == ',' {
			parts = append(parts, current)
			current = ""
		} else {
			current += string(c)
		}
	}
	if current != "" {
		parts = append(parts, current)
	}
	return parts
}

func trimQuotes(s string) string {
	s = trimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	return s
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}
