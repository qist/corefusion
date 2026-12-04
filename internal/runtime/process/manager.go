package process

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"corefusion/internal/model/entity"
	"corefusion/internal/runtime/healthcheck"
	"corefusion/internal/store/repository"
)

// LogModeProvider provides the log output mode for a core type.
// Returns "file" or "off"（标准输出模式已下线：日志一律由进程写真实文件，
// 面板/Agent 负责采集与轮转）。
type LogModeProvider interface {
	GetLogMode(ctx context.Context, coreType string) string
}

// Manager manages core process lifecycle with persistence and daemon support.
type Manager struct {
	processes     map[int64]*managedProcess
	guardians     map[int64]*healthcheck.Guardian
	mu            sync.RWMutex
	dataDir       string
	svcRepo       *repository.ServiceRepository
	guardRepo     *repository.ProcessGuardianRepository
	crashRepo     *repository.CrashLogRepository
	resolver      BinaryResolver
	configGen     ConfigGenerator
	skipConfigGen atomic.Bool // set by WriteRuntimeConfig to skip configGen in next Start()
	// configMu protects concurrent writes to runtime config files.
	// Both configsync.Service and LocalAgent.SyncConfig may write to the same
	// runtime/<coreType>.jsonc file; this mutex ensures atomic writes.
	configMu sync.Mutex

	// runtimeAppliedHook 在核心进程**成功启动**（即真正加载了某份运行时配置）后回调，
	// 传入进程实际加载的配置内容。Agent 用它记录「运行态基准」（SyncData 的变更判定依据）；
	// 面板不设置（nil = 不回调）。⚠ 不能用「磁盘上的 runtime 文件」当基准 ✗：面板的
	// SyncConfig 会**抢先写盘且不动进程**，磁盘文件会先于运行态变化（见 cmd/agent/hotreload.go）。
	runtimeAppliedHook func(coreType string, configData []byte)

	// logModeProvider determines the log output mode (file/stdout/off) for each core.
	logModeProvider LogModeProvider
	// logBrokers holds LogBroker instances for core processes.
	// In file mode: broker tails the log file for real-time viewing.
	// In stdout mode: the process writes stdout/stderr to a real file and the
	// broker tails it（不再用父进程管道，面板/Agent 重启后仍可读）。
	// In off mode: no broker is created.
	logBrokers map[string]*LogBroker
}

// ConfigGenerator generates a config file for a core type before starting.
// It should write the config to configPath and return nil on success.
type ConfigGenerator func(ctx context.Context, coreType string, configPath string) error

// SetConfigGenerator sets the config generator callback.
func (m *Manager) SetConfigGenerator(gen ConfigGenerator) {
	m.configGen = gen
}

// SetRuntimeConfigAppliedHook 注册「核心已加载运行时配置」回调（Agent 用于记录运行态基准）。
// 每次进程成功启动后回调一次，传入该进程实际加载的配置内容。
func (m *Manager) SetRuntimeConfigAppliedHook(h func(coreType string, configData []byte)) {
	m.runtimeAppliedHook = h
}

// SetLogModeProvider sets the provider that determines log output mode per core type.
func (m *Manager) SetLogModeProvider(provider LogModeProvider) {
	m.logModeProvider = provider
}

// GetLogBroker returns the LogBroker for a core type, or nil if none exists.
func (m *Manager) GetLogBroker(coreType string) *LogBroker {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.logBrokers[coreType]
}

// getLogMode returns the log mode for a core type, defaulting to "file".
func (m *Manager) getLogMode(coreType string) string {
	if m.logModeProvider == nil {
		return "file"
	}
	mode := m.logModeProvider.GetLogMode(context.Background(), coreType)
	if mode == "" {
		mode = "file"
	}
	return mode
}

// LogPathForCore 返回核心的日志文件路径（file 模式写入、实时日志 tail 都用它）。
func (m *Manager) LogPathForCore(coreType string) string {
	return filepath.Join(m.dataDir, "logs", coreType+".log")
}

// BinaryResolver resolves binary paths for core types.
type BinaryResolver interface {
	Resolve(coreType string) (binaryPath, version string, err error)
}

type managedProcess struct {
	ServiceID  int64
	CoreType   string
	BinaryPath string
	ConfigPath string
	LogPath    string
	cmd        *exec.Cmd
	exitDone   chan struct{}
	pid        int
	state      string
	startedAt  time.Time
	lastError  error
	// CPU 差值采样状态：两次 ListAll 之间算实时占用率（而非开机以来平均）
	lastCPUTicks    int64     // 上次采样的 utime+stime（clock ticks）
	lastCPUSampleAt time.Time // 上次采样的时间点
}

type processStateChange struct {
	serviceID int64
	state     string
	pid       int
}

// ProcessInfo contains public information about a managed process.
type ProcessInfo struct {
	ServiceID   int64     `json:"service_id"`
	CoreType    string    `json:"core_type"`
	State       string    `json:"state"`
	PID         int       `json:"pid"`
	StartedAt   time.Time `json:"started_at"`
	Uptime      int64     `json:"uptime"`
	LastError   string    `json:"last_error,omitempty"`
	AutoStart   bool      `json:"auto_start"`
	AutoRestart bool      `json:"auto_restart"`
	MaxRestarts int       `json:"max_restart_count"`
	CPU         float64   `json:"cpu"`
	Mem         int64     `json:"mem"`
}

// NewManager creates a new process manager.
func NewManager(dataDir string, svcRepo *repository.ServiceRepository, guardRepo *repository.ProcessGuardianRepository, crashRepo *repository.CrashLogRepository, resolver BinaryResolver) *Manager {
	// Convert to absolute path so it works from any directory
	absDir := dataDir
	if !filepath.IsAbs(dataDir) {
		if abs, err := filepath.Abs(dataDir); err == nil {
			absDir = abs
		}
	}
	return &Manager{
		processes:  make(map[int64]*managedProcess),
		guardians:  make(map[int64]*healthcheck.Guardian),
		logBrokers: make(map[string]*LogBroker),
		dataDir:    absDir,
		svcRepo:    svcRepo,
		guardRepo:  guardRepo,
		crashRepo:  crashRepo,
		resolver:   resolver,
	}
}

// WriteRuntimeConfig writes a core configuration file to the runtime directory
// under data/runtime/<coreType>.jsonc. It uses a mutex to prevent concurrent
// writes from configsync.Service and LocalAgent.SyncConfig, which both write
// to the same path.
// RuntimeConfigPath 返回某核心运行时配置的落盘路径。
func (m *Manager) RuntimeConfigPath(coreType string) string {
	return filepath.Join(m.dataDir, "runtime", coreType+".jsonc")
}

// RuntimeConfigChanged 判断把 data 写下去是否会**真的改变**磁盘上的配置。
//
// 用途：SyncData 的 reload_strategy=none 原本是"只写文件、不碰运行中的进程" ✗ ——
// 真机上这会让**配置变更静默不生效**（远程节点核心两天没重载、链式配置写了从未加载 ✗）。
// 用这个判断把语义修正为"**内容变了就重启**"，既保证变更生效 ✓，又避免每次同步都白重启 ✗。
func (m *Manager) RuntimeConfigChanged(coreType string, data []byte) bool {
	old, err := os.ReadFile(m.RuntimeConfigPath(coreType))
	if err != nil {
		return true // 还没有旧配置 → 视为变更
	}
	return !bytes.Equal(bytes.TrimSpace(old), bytes.TrimSpace(data))
}

// precheckTempPath 返回自检用的临时配置路径：在 .tmp 之后保留原扩展名，
// 让 xray `-test -config` 能按扩展名识别格式（如 runtime/xray.jsonc.tmp.jsonc）。
func precheckTempPath(configPath string) string {
	return configPath + ".tmp" + filepath.Ext(configPath)
}

func (m *Manager) WriteRuntimeConfig(coreType string, data []byte) error {
	m.configMu.Lock()
	defer m.configMu.Unlock()

	runtimeDir := filepath.Join(m.dataDir, "runtime")
	if err := os.MkdirAll(runtimeDir, 0750); err != nil {
		return fmt.Errorf("create runtime dir: %w", err)
	}
	configPath := filepath.Join(runtimeDir, coreType+".jsonc")
	// 先写临时文件并做核心自检，通过后才原子替换：
	// 坏配置（unknown field/语义错误）直接拒绝落盘，旧配置与运行中的核心保持不动，
	// 避免「写坏配置 → 崩溃重启」循环。检查器自身异常时 fail-open 放行。
	//
	// 临时文件必须保留核心认识的扩展名：xray 26 的 `-test -config` 是按扩展名
	// 判定格式的，`xray.jsonc.tmp` 会直接报 `Failed to get format of ...`，
	// 导致所有写盘/同步都被自检拦下（生产实测）。
	tmpPath := precheckTempPath(configPath)
	if err := os.WriteFile(tmpPath, data, 0640); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := m.precheckConfigFile(context.Background(), coreType, tmpPath, true); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, configPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write config: %w", err)
	}
	// Signal to Start() that config is already written — skip configGen
	m.skipConfigGen.Store(true)
	return nil
}

// SeedCores creates default service entries for all supported core types if they don't exist.
func (m *Manager) SeedCores(ctx context.Context) {
	cores := []struct {
		Name     string
		CoreType string
	}{
		{"Xray", "xray"},
		{"sing-box", "singbox"},
		// hysteria2 / tuic 独立核心已下线（协议由 sing-box 承载，见 coreconfig.SupportedCoreTypes）
	}

	for _, c := range cores {
		// Check if service already exists for this core type
		services, _, err := m.svcRepo.List(ctx, 1, c.CoreType, 1, 0) // server_id=1 (local)
		if err != nil {
			log.Printf("seed: failed to check %s: %v", c.CoreType, err)
			continue
		}
		if len(services) > 0 {
			continue
		}

		svc := &entity.InboundService{
			ServerID:   1, // local node
			Name:       c.Name,
			CoreType:   c.CoreType,
			Protocol:   "-",
			ListenHost: "0.0.0.0",
			ListenPort: 0,
		}
		if err := m.svcRepo.Create(ctx, svc); err != nil {
			log.Printf("seed: failed to create %s: %v", c.CoreType, err)
		} else {
			log.Printf("seed: created service for %s (id=%d)", c.CoreType, svc.ID)
		}
	}
}

// Reconcile 在面板/Agent 启动时恢复核心进程管理权。
//
// 语义（与代理一致）：**能接管就接管，不重启**。
//   - guardian 里记录的 PID 仍存活、且二进制 inode 与命令行都对得上 → 直接接管
//     （重建 managedProcess + Guardian + 日志 tail），流量零中断；
//   - PID 不存在 / 已被复用 / 二进制已被替换（核心更新过）→ 清掉残留状态，
//     需要时再按 auto_start 拉起。
//
// 为什么不能像以前那样"全部 kill 再拉起"：面板重启或 Agent 自更新会顺带把
// 所有 xray/sing-box 入站打断数秒，长连接和正在传输的流量全部断；手动启动但
// 未开 auto_start 的核心还会被杀了不恢复。
func (m *Manager) Reconcile(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	// Load all guardians
	guardians, err := m.guardRepo.List(ctx)
	if err != nil {
		log.Printf("reconcile: failed to load guardians: %v", err)
		return
	}

	adopted := make(map[int64]bool, len(guardians))
	for i := range guardians {
		g := &guardians[i]
		// Only manage local node (server_id=1) processes.
		// Remote nodes' processes are managed by their own Agents.
		svc, err := m.svcRepo.GetByID(ctx, g.ServiceID)
		if err != nil || svc.ServerID != 1 {
			continue
		}
		if m.adoptRunning(ctx, g, svc) {
			adopted[g.ServiceID] = true
			continue
		}
		if g.PID > 0 {
			log.Printf("reconcile: service %d recorded pid %d is gone or not adoptable", g.ServiceID, g.PID)
		}
		g.ProcessStatus = "stopped"
		g.PID = 0
		m.guardRepo.Update(ctx, g)
	}

	// Start auto-start services that were not adopted
	autoStartList, err := m.guardRepo.ListAutoStart(ctx)
	if err != nil {
		log.Printf("reconcile: failed to load auto-start list: %v", err)
		return
	}

	for _, g := range autoStartList {
		if adopted[g.ServiceID] {
			continue
		}
		svc, err := m.svcRepo.GetByID(ctx, g.ServiceID)
		if err != nil {
			continue
		}
		// Only start services for the local node (server_id=1).
		// Remote nodes' processes are managed by their own Agents.
		if svc.ServerID != 1 {
			continue
		}
		// 二进制未安装时不尝试拉起：guardian 里的 auto_start 保持原值（装好后仍生效），
		// 但开机不应刷一串「启动失败」日志。
		if _, _, err := m.ResolveBinary(svc.CoreType); err != nil {
			continue
		}
		if err := m.Start(ctx, g.ServiceID, svc.CoreType); err != nil {
			log.Printf("reconcile: failed to start service %d: %v", g.ServiceID, err)
		} else {
			log.Printf("reconcile: auto-started service %d", g.ServiceID)
		}
	}

	log.Printf("reconcile: done, %d adopted, %d processes managed", len(adopted), len(m.processes))
}

// adoptRunning 尝试接管一个仍在运行的核心进程（面板/Agent 重启或升级后）。
// 返回 true = 已接管（进程未重启）。
//
// 校验必须足够严格，否则 PID 复用会把无辜进程当成核心：
//   - /proc/<pid>/exe 与当前核心二进制的 inode 相同（二进制被替换过 → 不接管，重启加载新版）；
//   - 命令行包含该核心的运行时配置路径（区分同机多核心）。
func (m *Manager) adoptRunning(ctx context.Context, g *entity.ProcessGuardian, svc *entity.InboundService) bool {
	coreType := svc.CoreType
	pid := g.PID
	if pid <= 0 || !isProcessAlive(pid) {
		return false
	}
	if m.resolver == nil {
		return false
	}
	binaryPath, _, err := m.resolver.Resolve(coreType)
	if err != nil {
		return false
	}
	if !processRunsBinary(pid, binaryPath) {
		return false
	}
	configPath := m.RuntimeConfigPath(coreType)
	relConfigPath, _ := filepath.Rel(m.dataDir, configPath)
	if !processHasArg(pid, relConfigPath) {
		return false
	}

	logMode := m.getLogMode(coreType)
	logPath := m.LogPathForCore(coreType)
	if logMode == "off" {
		logPath = ""
	}
	startedAt := g.StartedAt
	if startedAt.IsZero() {
		startedAt = GetProcessStartTime(pid)
	}
	if startedAt.IsZero() {
		startedAt = time.Now()
	}

	p := &managedProcess{
		ServiceID:  g.ServiceID,
		CoreType:   coreType,
		BinaryPath: binaryPath,
		ConfigPath: configPath,
		LogPath:    logPath,
		pid:        pid,
		state:      "running",
		startedAt:  startedAt,
	}

	m.mu.Lock()
	if _, ok := m.processes[g.ServiceID]; ok {
		// 已有并发 Start 抢先登记（极端竞态）：视为已接管，不重复建 guardian。
		m.mu.Unlock()
		return true
	}
	m.processes[g.ServiceID] = p
	broker, ok := m.logBrokers[coreType]
	if !ok || broker == nil {
		broker = NewLogBroker()
		m.logBrokers[coreType] = broker
	}
	m.mu.Unlock()

	if logPath != "" {
		broker.TailFile(logPath)
	} else {
		broker.stopTailer()
	}

	// 保留原始启动时间：不要用“现在”覆盖，否则核心进程页的 uptime 会从 0 重新算。
	g.ProcessStatus = "running"
	g.PID = pid
	g.ManuallyStopped = false
	if g.StartedAt.IsZero() {
		g.StartedAt = startedAt
	}
	if err := m.guardRepo.Update(ctx, g); err == nil {
		if svcNow, err := m.svcRepo.GetByID(ctx, g.ServiceID); err == nil && svcNow != nil {
			svcNow.ProcessStatus = "running"
			m.svcRepo.Update(ctx, svcNow)
		}
	}

	// 运行态基准：只有当运行时配置文件的 mtime 不晚于进程启动时间时，才能确认
	// 进程加载的就是这份配置（否则面板可能在进程启动后又写过盘但没重启核心，
	// 把磁盘配置当作已应用会让本次变更永远不生效）。
	if m.runtimeAppliedHook != nil {
		if fi, statErr := os.Stat(configPath); statErr == nil && !fi.ModTime().After(startedAt) {
			if data, rerr := os.ReadFile(configPath); rerr == nil && len(data) > 0 {
				m.runtimeAppliedHook(coreType, data)
			}
		}
	}

	guardian := m.createGuardian(g.ServiceID, coreType)
	m.mu.Lock()
	m.guardians[g.ServiceID] = guardian
	m.mu.Unlock()
	guardian.Start(pid)

	log.Printf("reconcile: adopted running %s (service %d, pid %d) — not restarted", coreType, g.ServiceID, pid)
	return true
}

// Start starts a core process.
func (m *Manager) Start(ctx context.Context, serviceID int64, coreType string) error {
	// 早退：进程已在运行 / 正在重启或停止时**直接返回，且在生成配置之前**判定 ✗。
	//
	// ⚠ 为什么必须前置 ✗：configGen（Agent 从本地库重建）会**覆盖**面板刚下发的运行时配置。
	// 一次重启会并发触发多次 Start（SyncData 的 auto-start + 重启本身），而 skipConfigGen
	// 是**一次性**标志：先到的 Start 消耗掉它，后到的 Start 就会从（可能尚未同步链式数据的）
	// 本地库重建 → 把带链式的配置覆盖成**不含链式**的版本（真机复现：sing-box 入口链式被
	// 抹掉、流量静默退回直连）。在生成之前判"已在跑"即可避免这次多余的破坏性生成。
	m.mu.RLock()
	if p, ok := m.processes[serviceID]; ok &&
		(p.state == "running" || p.state == "restarting" || p.state == "stopping") {
		state := p.state
		m.mu.RUnlock()
		log.Printf("service %d already %s, start skipped", serviceID, state)
		return nil
	}
	m.mu.RUnlock()

	// Generate config OUTSIDE the lock — configGen may query the database
	// which can be slow and would block all other mu.Lock() callers.
	configDir := filepath.Join(m.dataDir, "runtime")
	os.MkdirAll(configDir, 0750)
	configPath := filepath.Join(configDir, coreType+".jsonc")
	// If WriteRuntimeConfig was just called (e.g. by SyncData), the config
	// file is already up-to-date — skip configGen to avoid overwriting.
	if m.skipConfigGen.CompareAndSwap(true, false) {
		// Config was already written by WriteRuntimeConfig, skip generation.
		// But if the file is missing, fall through to configGen.
		if _, err := os.Stat(configPath); os.IsNotExist(err) {
			if m.configGen != nil {
				if err := m.configGen(ctx, coreType, configPath); err != nil {
					return fmt.Errorf("generate config: %w", err)
				}
			} else {
				return fmt.Errorf("config not found: %s", configPath)
			}
		}
	} else if m.configGen != nil {
		if err := m.configGen(ctx, coreType, configPath); err != nil {
			return fmt.Errorf("generate config: %w", err)
		}
	} else {
		if _, err := os.Stat(configPath); os.IsNotExist(err) {
			return fmt.Errorf("config not found: %s", configPath)
		}
	}

	// Resolve binary OUTSIDE the lock (filesystem access)
	binaryPath, _, err := m.resolver.Resolve(coreType)
	if err != nil {
		return fmt.Errorf("binary not found for %s: %w", coreType, err)
	}

	// 启动前用核心二进制自检运行配置（sing-box `check -c`、xray `-test -config`）。
	// 目的：把「unknown field / 配置非法」挡在启动之前，避免坏配置把核心打进
	// 崩溃-重启循环（历史事故：端点混入 masque 字段导致 endpoints[0] 未知字段
	// FATAL，节点反复重启且无从下手）。
	//
	// 语义：
	//   - 校验不通过 → 拒绝启动，旧进程/旧配置保持不动，错误写进核心日志 + 面板日志；
	//   - 校验器自身问题（无法执行/超时）→ fail-open 放行，绝不因检查器挡住核心。
	if err := m.precheckCoreConfig(ctx, coreType, binaryPath, configPath); err != nil {
		return err
	}

	// Now acquire lock for the fast in-memory operations
	m.mu.Lock()

	// If the process is already running, return immediately — don't kill it.
	// Calling Start on an already-running core should be a no-op, not a restart.
	// This prevents accidental core restarts when the panel's status cache is
	// stale (e.g. after panel restart) and the UI sends a spurious "start" command.
	if p, ok := m.processes[serviceID]; ok {
		if p.state == "running" {
			m.mu.Unlock()
			log.Printf("service %d already running (pid=%d), start skipped", serviceID, p.pid)
			return nil
		}
		// If a restart or stop is in progress, skip to avoid starting a
		// duplicate process while the async goroutine is between kill and start.
		if p.state == "restarting" || p.state == "stopping" {
			m.mu.Unlock()
			log.Printf("service %d is %s, start skipped", serviceID, p.state)
			return nil
		}
	}

	// Kill existing process if any (e.g. crashed but not yet cleaned up)
	if p, ok := m.processes[serviceID]; ok {
		if p.cmd != nil && p.cmd.Process != nil {
			killProcess(p.cmd.Process.Pid)
		}
		delete(m.processes, serviceID)
	}

	// Collect guardian to stop after releasing mu (avoid AB-BA deadlock:
	// g.Stop() acquires Guardian.mu; if a Guardian restartFn holds Guardian.mu
	// and waits for mu, calling g.Stop() under mu creates AB-BA deadlock).
	// We stop the old guardian AFTER the lock is released.
	var guardianToStop *healthcheck.Guardian
	if g, ok := m.guardians[serviceID]; ok {
		guardianToStop = g
		delete(m.guardians, serviceID)
	}

	// Release mu first, then stop the old guardian.
	defer func() {
		m.mu.Unlock()
		if guardianToStop != nil {
			guardianToStop.Stop()
		}
	}()

	// Log directory
	logDir := filepath.Join(m.dataDir, "logs")
	os.MkdirAll(logDir, 0750)
	logPath := m.LogPathForCore(coreType)

	// Determine log mode（标准输出模式已下线：只剩 file / off）
	logMode := m.getLogMode(coreType)

	// Use relative paths from dataDir (same as proxy)
	relBinPath, _ := filepath.Rel(m.dataDir, binaryPath)
	relConfigPath, _ := filepath.Rel(m.dataDir, configPath)

	// Kill orphan processes left over from a previous panel run BEFORE starting.
	// When the panel itself is killed (e.g. kill -9 during deploy), its core
	// children survive as orphans (own process group). A fresh panel's
	// m.processes map is empty, so the normal PID-based kill path never sees
	// them — the new process would then die on "bind: address already in use"
	// while the orphan keeps serving the OLD config ("new process crashed,
	// old process never closed"). Match orphans by command line: same binary
	// basename + same runtime config path.
	//
	// ⚠ We are holding m.mu (write) here until Start returns — the orphan scan
	// itself must NOT touch m.mu (a RLock under a held Lock deadlocks forever;
	// that deadlock is exactly what froze Reconcile and kept cores down).
	// Collect the managed-PID set inside the lock and pass it by value.
	managedPids := make(map[int]bool, len(m.processes))
	for _, p := range m.processes {
		if p.pid > 0 {
			managedPids[p.pid] = true
		}
	}
	m.killOrphanProcesses(managedPids, relBinPath, relConfigPath)

	// 清理崩溃后残留的 unix socket：进程被 SIGKILL/OOM 时 *net.UnixListener 来不及
	// unlink，下次 bind 同一路径会 EADDRINUSE，核心永远起不来（表现为节点一直离线、
	// 配置却完全正确）。只删配置里声明且确认没有存活实例的 socket。
	if n := cleanupStaleUnixSockets(configPath); n > 0 {
		log.Printf("process: cleaned %d stale unix socket(s) before starting %s", n, coreType)
	}

	// sing-box needs "run" subcommand: "sing-box run -c config.json"
	// xray uses: "xray -c config.json"
	var cmd *exec.Cmd
	if coreType == "singbox" {
		cmd = exec.CommandContext(context.Background(), relBinPath, "run", "-c", relConfigPath)
	} else {
		cmd = exec.CommandContext(context.Background(), relBinPath, "-c", relConfigPath)
	}
	cmd.Dir = m.dataDir

	// Configure process output based on log mode
	//
	// 复用 LogBroker：订阅者（实时日志 SSE）在启动时对 broker 实例建立订阅——
	// 旧实现每次 Start 停旧建新，核心一重启所有订阅全部失效（实时日志断流）。
	broker, ok := m.logBrokers[coreType]
	if !ok || broker == nil {
		broker = NewLogBroker()
		m.logBrokers[coreType] = broker
	}

	var logFile *os.File
	managedLogPath := logPath
	switch logMode {
	case "off":
		// off mode: discard all output
		devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0640)
		if err == nil {
			cmd.Stdout = devNull
			cmd.Stderr = devNull
			// Store to close later (not tracked in managedProcess, will be GC'd)
		}
		broker.stopTailer()
		log.Printf("process: started %s in off mode (output discarded)", coreType)

	default:
		// file mode (default): write to log file, also tail for real-time viewing
		var err error
		logFile, err = os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0640)
		if err != nil {
			return fmt.Errorf("open log file: %w", err)
		}
		cmd.Stdout = logFile
		cmd.Stderr = logFile

		// Tail the log file for real-time viewing（TailFile 可重入：内部先停
		// 旧 tailer，复用同一 broker 不产生重复 tail，订阅者不丢）
		broker.TailFile(logPath)
		log.Printf("process: started %s in file mode (log: %s)", coreType, logPath)
	}
	// Set resource path for geoip/geosite files.
	// 正常启动时 EnsureXrayAssetEnv 已设好；这里的兜底同样给绝对路径，
	// 避免核心 cwd（m.dataDir）与相对路径叠加解析错。
	xrayAssetPath := os.Getenv("XRAY_LOCATION_ASSET")
	if xrayAssetPath == "" {
		xrayAssetPath = filepath.Join(m.dataDir, "rules")
		if abs, err := filepath.Abs(xrayAssetPath); err == nil {
			xrayAssetPath = abs
		}
	}
	cmd.Env = append(os.Environ(), "XRAY_LOCATION_ASSET="+xrayAssetPath)
	setProcessGroup(cmd)

	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return fmt.Errorf("start process: %w", err)
	}
	// 子进程已持有 dup，父进程这份句柄可以关掉，避免每次重启泄漏一个 fd。
	if logFile != nil {
		_ = logFile.Close()
	}

	// 放开 unix socket 权限：xray 默认按 umask 建成 0755，非 root 的 nginx worker
	// 连不上（EACCES），客户端表现为连接被重置。核心异步创建 socket，放到后台轮询处理。
	go ensureUnixSocketPerms(configPath)

	p := &managedProcess{
		ServiceID:  serviceID,
		CoreType:   coreType,
		BinaryPath: binaryPath,
		ConfigPath: configPath,
		LogPath:    managedLogPath,
		cmd:        cmd,
		exitDone:   make(chan struct{}),
		pid:        cmd.Process.Pid,
		state:      "running",
		startedAt:  time.Now(),
	}
	m.processes[serviceID] = p

	// 通知「运行态基准」：进程已成功启动并加载 configPath 的配置。
	// 这是 SyncData 变更判定的可信依据（读取的正是进程实际加载的这份文件）。
	if m.runtimeAppliedHook != nil {
		if data, rerr := os.ReadFile(configPath); rerr == nil && len(data) > 0 {
			m.runtimeAppliedHook(coreType, data)
		}
	}

	go func() {
		_ = cmd.Wait()
		close(p.exitDone)
	}()

	// Persist to database
	m.persistState(serviceID, "running", cmd.Process.Pid, false)

	// Create and start guardian for health check
	guardian := m.createGuardian(serviceID, coreType)
	m.guardians[serviceID] = guardian
	guardian.Start(cmd.Process.Pid)

	log.Printf("started service %d (core=%s, pid=%d)", serviceID, coreType, p.pid)
	return nil
}

// createGuardian creates a health check guardian for a service.
// It reads auto_restart/auto_start from the DB so the Guardian respects
// the persisted configuration rather than the package default (false).
func (m *Manager) createGuardian(serviceID int64, coreType string) *healthcheck.Guardian {
	cfg := healthcheck.DefaultConfig(coreType, serviceID)

	// Load guardian config from DB
	var autoRestart bool
	var maxRestarts int
	if g, err := m.guardRepo.GetByServiceID(nil, serviceID); err == nil {
		autoRestart = g.AutoRestart
		maxRestarts = g.MaxRestartCount
		if maxRestarts > 0 {
			cfg.MaxRestarts = maxRestarts
		}
	}

	var guardian *healthcheck.Guardian
	guardian = healthcheck.New(cfg,
		func() bool {
			// Read PID from process.Manager (no lock needed — pid is atomically
			// updated). Avoid calling guardian.PID() which acquires Guardian.mu,
			// because check() also acquires Guardian.mu, creating a re-entrant
			// lock attempt if the scheduler preempts between Unlock and the
			// isRunning callback.
			m.mu.RLock()
			p, ok := m.processes[serviceID]
			pid := 0
			if ok {
				pid = p.pid
			}
			m.mu.RUnlock()
			if pid <= 0 {
				return false
			}
			return isProcessAlive(pid)
		},
		func(ctx context.Context) error {
			// m.Start will:
			//   1. Kill the old process
			//   2. Stop the old Guardian (this guardian's monitorLoop)
			//   3. Create a new Guardian with its own monitorLoop
			//   4. Start the new process
			// After m.Start returns, this Guardian is no longer in m.guardians
			// and its monitorLoop has been stopped via g.Stop().
			// Reap zombie before restart
			m.reapZombies(serviceID)
			return m.Start(ctx, serviceID, coreType)
		},
	)

	// Apply DB-backed settings
	guardian.SetAutoRestart(autoRestart)

	return guardian
}

// Stop stops a core process.
func (m *Manager) Stop(ctx context.Context, serviceID int64) error {
	m.mu.Lock()
	p, ok := m.processes[serviceID]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("service %d not found", serviceID)
	}
	if p.state != "running" && p.state != "restarting" {
		m.mu.Unlock()
		return fmt.Errorf("service %d is not running (state=%s)", serviceID, p.state)
	}

	// Collect guardian reference before releasing mu to avoid AB-BA deadlock:
	// we must NOT call g.Stop() while holding mu, because g.Stop() acquires
	// Guardian.mu, and Guardian's restartFn may acquire Guardian.mu then mu.
	var guardianToStop *healthcheck.Guardian
	if g, gok := m.guardians[serviceID]; gok {
		guardianToStop = g
		delete(m.guardians, serviceID)
	}

	// Mark as stopping so status queries return correct state
	p.state = "stopping"
	oldPID := p.pid
	m.mu.Unlock()

	// Now safely stop the guardian outside of mu
	if guardianToStop != nil {
		guardianToStop.Stop()
	}

	log.Printf("stop service %d (pid=%d): initiating async stop", serviceID, oldPID)

	// Non-blocking: send kill signal and spawn goroutine to wait + cleanup.
	// The caller (HTTP handler or gRPC) returns immediately.
	go func() {
		// Send SIGTERM to process group
		if oldPID > 0 {
			killProcess(oldPID)
		}

		// Wait for exit (up to 10s graceful, then force kill)
		waitForExit := func(timeout time.Duration) bool {
			deadline := time.Now().Add(timeout)
			for isProcessAlive(oldPID) && time.Now().Before(deadline) {
				time.Sleep(100 * time.Millisecond)
			}
			return !isProcessAlive(oldPID)
		}

		exited := waitForExit(10 * time.Second)
		if !exited {
			log.Printf("stop service %d: process %d did not exit gracefully, force killing", serviceID, oldPID)
			forceKillProcess(oldPID)
			waitForExit(3 * time.Second)
		}

		m.mu.Lock()
		p.state = "stopped"
		p.pid = 0
		p.lastError = nil
		m.mu.Unlock()

		// Mark manually stopped
		m.persistState(serviceID, "stopped", 0, true)
		log.Printf("stopped service %d (pid=%d)", serviceID, oldPID)
	}()

	return nil
}

// reapZombies cleans up zombie processes for a service.
func (m *Manager) reapZombies(serviceID int64) {
	m.mu.RLock()
	p, ok := m.processes[serviceID]
	m.mu.RUnlock()
	if !ok || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	// Try to reap the process (non-blocking)
	done := make(chan error, 1)
	go func() {
		done <- p.cmd.Wait()
	}()
	select {
	case <-done:
		// Process reaped
	case <-time.After(100 * time.Millisecond):
		// Timeout, process might not be a zombie
	}
}

// Restart restarts a core process.
// This method is non-blocking: it immediately stops the Guardian (to prevent
// auto-restart interference), marks the process as "restarting", then spawns
// a goroutine to perform the actual stop → sleep → start sequence.
// This prevents the HTTP handler from being blocked for 10+ seconds while
// waiting for the process to exit and the new one to start.
// RestartIfRunning 重启「正在运行」的本地核心（server_id=1）。
//
// 用途：xray / sing-box 都不支持热加载配置文件，面板把新配置写盘后必须重启核心
// 才会生效（远端节点由 Agent 在 SyncConfig 时重启，本地节点此前只写盘不重启，
// 表现为「保存了配置但没生效」）。未运行的核心不会被启动，避免保存配置意外拉起进程。
func (m *Manager) RestartIfRunning(ctx context.Context, coreType string) error {
	if m.svcRepo == nil {
		return fmt.Errorf("service repository not configured")
	}
	services, _, err := m.svcRepo.List(ctx, 1, coreType, 1, 0)
	if err != nil {
		return fmt.Errorf("query local service for %s: %w", coreType, err)
	}
	if len(services) == 0 {
		return fmt.Errorf("no local service found for core type %s", coreType)
	}
	serviceID := services[0].ID
	if !m.IsRunning(serviceID) {
		return nil
	}
	return m.Restart(ctx, serviceID, coreType)
}

// IsCoreRunning 报告指定核心当前是否有正在运行的进程。
//
// 用途：stats/gRPC API 探测前的门禁。核心未运行（或未安装）时不应反复去连它的
// API —— 例如 xray 没装的节点每 30s 去连 127.0.0.1:10085，只会在日志里刷
// “connection failed” 并白等超时。
func (m *Manager) IsCoreRunning(coreType string) bool {
	for _, p := range m.ListAll() {
		if p.CoreType == coreType && p.State == "running" {
			return true
		}
	}
	return false
}

// IsCoreInstalled 报告指定核心的二进制是否已安装。
func (m *Manager) IsCoreInstalled(coreType string) bool {
	if m.resolver == nil {
		return false
	}
	_, _, err := m.resolver.Resolve(coreType)
	return err == nil
}

func (m *Manager) Restart(ctx context.Context, serviceID int64, coreType string) error {
	m.mu.Lock()
	p, ok := m.processes[serviceID]
	if !ok {
		// Process not tracked — just start it
		m.mu.Unlock()
		return m.Start(ctx, serviceID, coreType)
	}

	// Collect guardian reference before releasing mu to avoid AB-BA deadlock
	// (same pattern as Stop — see comment there).
	var guardianToStop *healthcheck.Guardian
	if g, gok := m.guardians[serviceID]; gok {
		guardianToStop = g
		delete(m.guardians, serviceID)
	}

	// Mark as restarting so status queries return correct state
	p.state = "restarting"
	oldPID := p.pid
	m.mu.Unlock()

	// Now safely stop the guardian outside of mu
	if guardianToStop != nil {
		guardianToStop.Stop()
	}

	log.Printf("restart service %d (pid=%d, core=%s): initiating async restart", serviceID, oldPID, coreType)

	// Perform the actual restart in a goroutine
	go func() {
		// Stop the old process (may take up to 13s with graceful shutdown)
		if oldPID > 0 {
			killProcess(oldPID)
			// Wait for process to exit (max 10s graceful + 3s forced)
			deadline := time.Now().Add(13 * time.Second)
			for isProcessAlive(oldPID) && time.Now().Before(deadline) {
				time.Sleep(100 * time.Millisecond)
			}
			if isProcessAlive(oldPID) {
				forceKillProcess(oldPID)
			}
		}

		// Brief pause before starting new process
		time.Sleep(1 * time.Second)

		// Clean up old process entry and start new one
		m.mu.Lock()
		delete(m.processes, serviceID)
		m.mu.Unlock()

		if err := m.Start(context.Background(), serviceID, coreType); err != nil {
			log.Printf("restart service %d: start failed: %v", serviceID, err)
			m.persistState(serviceID, "stopped", 0, false)
		} else {
			log.Printf("restart service %d: completed successfully", serviceID)
		}
	}()

	return nil
}

// GetStatus returns the status of a core process.
func (m *Manager) GetStatus(serviceID int64) (string, int, time.Time, error) {
	m.mu.Lock()
	p, ok, changed := m.refreshProcessStateLocked(serviceID)
	var state string
	var pid int
	var startedAt time.Time
	var lastErr error
	if ok {
		state = p.state
		pid = p.pid
		startedAt = p.startedAt
		lastErr = p.lastError
	}
	m.mu.Unlock()
	if changed {
		m.persistState(serviceID, state, pid, false)
	}
	if !ok {
		return "stopped", 0, time.Time{}, nil
	}
	return state, pid, startedAt, lastErr
}

// IsRunning checks if a core process is running.
func (m *Manager) IsRunning(serviceID int64) bool {
	m.mu.Lock()
	p, ok, changed := m.refreshProcessStateLocked(serviceID)
	running := ok && p.state == "running"
	pid := 0
	if ok {
		pid = p.pid
	}
	m.mu.Unlock()
	if changed {
		status := "stopped"
		if ok {
			status = p.state
		}
		m.persistState(serviceID, status, pid, false)
	}
	return running
}

// ListAll returns the status of all managed processes.
func (m *Manager) ListAll() []ProcessInfo {
	m.mu.Lock()

	result := make([]ProcessInfo, 0, len(m.processes))
	var changes []processStateChange
	for _, p := range m.processes {
		if p.state == "running" || p.state == "stopping" {
			if _, _, changed := m.refreshProcessStateLocked(p.ServiceID); changed {
				changes = append(changes, processStateChange{
					serviceID: p.ServiceID,
					state:     p.state,
					pid:       p.pid,
				})
			}
		}
		info := ProcessInfo{
			ServiceID: p.ServiceID,
			CoreType:  p.CoreType,
			State:     p.state,
			PID:       p.pid,
			StartedAt: p.startedAt,
		}
		if p.state == "running" {
			info.Uptime = int64(time.Since(p.startedAt).Seconds())
			// 实时 CPU（两次采样差值）+ 内存；非 Linux 退回旧的开机平均算法
			info.CPU = m.cpuUsageLocked(p)
			_, info.Mem = getProcessStats(p.pid)
		}
		if p.lastError != nil {
			info.LastError = p.lastError.Error()
		}
		// Load guardian config
		if g, err := m.guardRepo.GetByServiceID(nil, p.ServiceID); err == nil {
			info.AutoStart = g.AutoStart
			info.AutoRestart = g.AutoRestart
			info.MaxRestarts = g.MaxRestartCount
		}
		result = append(result, info)
	}
	m.mu.Unlock()
	for _, change := range changes {
		m.persistState(change.serviceID, change.state, change.pid, false)
	}
	return result
}

// GetUptime returns the uptime of a running process in seconds.
func (m *Manager) GetUptime(serviceID int64) int64 {
	m.mu.Lock()
	p, ok, changed := m.refreshProcessStateLocked(serviceID)
	var uptime int64
	var state string
	var pid int
	if !ok || p.state != "running" {
		if ok {
			state = p.state
			pid = p.pid
		}
		m.mu.Unlock()
		if changed {
			m.persistState(serviceID, state, pid, false)
		}
		return 0
	}
	uptime = int64(time.Since(p.startedAt).Seconds())
	state = p.state
	pid = p.pid
	m.mu.Unlock()
	if changed {
		m.persistState(serviceID, state, pid, false)
	}
	return uptime
}

// DetachAll 释放面板/Agent 对核心进程的管理权，但**不杀进程**。
//
// 面板重启/升级时调用：核心继续运行（unit 配置 KillMode=process，systemd 只
// 回收主进程），新进程启动后由 Reconcile 按 PID + 二进制 inode + 配置文件参数
// 校验接管（adopt），流量不中断。DB 里的 PID/状态保留，作为接管依据。
//
// 与代理（caddy/nginx）行为一致：管理面重启不影响数据面。
func (m *Manager) DetachAll(ctx context.Context) {
	m.mu.Lock()

	// Stop all log brokers（只是停 tail goroutine，日志文件本身不动）
	for coreType, broker := range m.logBrokers {
		broker.Stop()
		delete(m.logBrokers, coreType)
	}

	// Collect guardians to stop after releasing mu (avoid AB-BA deadlock)
	var guardiansToStop []*healthcheck.Guardian
	for id, g := range m.guardians {
		guardiansToStop = append(guardiansToStop, g)
		delete(m.guardians, id)
	}

	// 关键：不清 DB 状态、不改 stopped —— 新进程要靠 PID 接管。
	detached := len(m.processes)
	m.processes = make(map[int64]*managedProcess)
	m.mu.Unlock()

	// Stop guardians outside of mu（Guardian.Stop 只停监控循环，不发信号给进程）
	for _, g := range guardiansToStop {
		g.Stop()
	}

	log.Printf("detach: released %d managed processes (left running for adoption)", detached)
}

// persistState updates the guardian and service process status in the database.
func (m *Manager) persistState(serviceID int64, status string, pid int, manuallyStopped bool) {
	g, err := m.guardRepo.GetByServiceID(nil, serviceID)
	if err != nil {
		// Create guardian record
		g = &entity.ProcessGuardian{
			ServiceID:          serviceID,
			AutoStart:          false,
			AutoRestart:        false,
			MaxRestartCount:    5,
			RestartWindowSec:   600,
			StableThresholdSec: 300,
		}
		m.guardRepo.Create(nil, g)
	}

	g.ProcessStatus = status
	g.PID = pid
	g.ManuallyStopped = manuallyStopped
	if status == "running" {
		g.StartedAt = time.Now()
	}
	m.guardRepo.Update(nil, g)

	// Update service ProcessStatus
	if svc, err := m.svcRepo.GetByID(nil, serviceID); err == nil {
		svc.ProcessStatus = status
		m.svcRepo.Update(nil, svc)
	}
}

func (m *Manager) refreshProcessStateLocked(serviceID int64) (*managedProcess, bool, bool) {
	p, ok := m.processes[serviceID]
	if !ok {
		return nil, false, false
	}

	if p.state == "running" && !isProcessAlive(p.pid) {
		p.state = "crashed"
		p.pid = 0
		if p.lastError == nil {
			p.lastError = fmt.Errorf("process exited")
		}
		return p, true, true
	}

	if p.state == "stopping" && !isProcessAlive(p.pid) {
		p.state = "stopped"
		p.pid = 0
		return p, true, true
	}

	return p, true, false
}

// GetProcessStats reads CPU and memory from /proc/<pid>/stat (Linux only).
// Exported so that the proxy manager can reuse it for proxy processes.
func GetProcessStats(pid int) (cpu float64, mem int64) {
	return getProcessStats(pid)
}

// GetProcessStartTime returns the wall-clock start time of a process by reading
// /proc/<pid>/stat (field 22 = starttime in clock ticks since boot) and
// /proc/stat (btime = boot time in seconds since epoch).
// On non-Linux or error, returns the zero time.
func GetProcessStartTime(pid int) time.Time {
	if runtime.GOOS != "linux" {
		return time.Time{}
	}

	// Read process stat to get starttime (field 22, 0-indexed = fields[21])
	statData, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return time.Time{}
	}
	fields := strings.Fields(string(statData))
	if len(fields) < 22 {
		return time.Time{}
	}
	starttimeTicks, err := strconv.ParseInt(fields[21], 10, 64)
	if err != nil {
		return time.Time{}
	}

	// Read boot time from /proc/stat (btime line)
	procStat, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}
	var bootSec int64
	for _, line := range strings.Split(string(procStat), "\n") {
		if strings.HasPrefix(line, "btime ") {
			bootSec, _ = strconv.ParseInt(strings.TrimPrefix(line, "btime "), 10, 64)
			break
		}
	}
	if bootSec == 0 {
		return time.Time{}
	}

	clkTck := int64(100) // standard CLK_TCK on Linux
	startSec := bootSec + starttimeTicks/clkTck
	return time.Unix(startSec, 0)
}

// readCPUTicks 读取 /proc/<pid>/stat 的 utime+stime 总和（clock ticks）。
// 进程不存在/读取失败返回 0,false。
func readCPUTicks(pid int) (int64, bool) {
	if runtime.GOOS != "linux" || pid <= 0 {
		return 0, false
	}
	statData, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(statData))
	if len(fields) < 15 {
		return 0, false
	}
	utime, _ := strconv.ParseInt(fields[13], 10, 64)
	stime, _ := strconv.ParseInt(fields[14], 10, 64)
	return utime + stime, true
}

// cpuUsageLocked 用「两次采样差值」算进程实时 CPU 占用率（%）：
//
//	cpu% = Δ(utime+stime)/CLK_TCK / Δt × 100
//
// 旧算法用总 CPU 时间 ÷ 系统 uptime，那是开机以来的平均值 —— 空闲核心
// （哪怕刚启动、几乎没干活）也会显示 0.0%，看着像坏了。差值算法只反映
// 上次采样到现在这段时间的真实占用。首次采样（无上一次基线）返回 0。
// 非 Linux 读不到 /proc 时退回旧算法。
//
// 调用方必须持有 m.mu（在 ListAll 的锁内调用）。
func (m *Manager) cpuUsageLocked(p *managedProcess) float64 {
	ticks, ok := readCPUTicks(p.pid)
	now := time.Now()
	if !ok {
		return 0
	}
	cpu := 0.0
	// 有上一次基线、进程未重启（PID 未变、ticks 未倒退）才算差值
	if !p.lastCPUSampleAt.IsZero() && ticks >= p.lastCPUTicks {
		dt := now.Sub(p.lastCPUSampleAt).Seconds()
		if dt >= 0.5 { // 采样间隔太短时噪声大，沿用上次值
			dTicks := ticks - p.lastCPUTicks
			cpu = float64(dTicks) / 100.0 / dt * 100.0 // CLK_TCK=100
			if cpu > 100*float64(runtime.NumCPU()) {
				cpu = 100 * float64(runtime.NumCPU())
			}
			p.lastCPUTicks, p.lastCPUSampleAt = ticks, now
		}
	} else {
		// 首次采样或进程重启过：重置基线，本帧给 0（下一帧起有值）
		p.lastCPUTicks, p.lastCPUSampleAt = ticks, now
	}
	return cpu
}

// getProcessStats reads CPU and memory from /proc/<pid>/stat (Linux only).
func getProcessStats(pid int) (cpu float64, mem int64) {
	if runtime.GOOS != "linux" {
		return 0, 0
	}

	// Read /proc/<pid>/stat for CPU time
	statPath := fmt.Sprintf("/proc/%d/stat", pid)
	statData, err := os.ReadFile(statPath)
	if err != nil {
		return 0, 0
	}
	fields := strings.Fields(string(statData))
	if len(fields) < 23 {
		return 0, 0
	}
	// fields[13] = utime, fields[14] = stime (in clock ticks)
	utime, _ := strconv.ParseInt(fields[13], 10, 64)
	stime, _ := strconv.ParseInt(fields[14], 10, 64)
	totalTime := utime + stime
	// Get system uptime
	uptimeData, err := os.ReadFile("/proc/uptime")
	if err == nil {
		uptimeFields := strings.Fields(string(uptimeData))
		if len(uptimeFields) > 0 {
			sysUptime, _ := strconv.ParseFloat(uptimeFields[0], 64)
			clkTck := int64(100) // Default CLK_TCK
			if sysUptime > 0 && totalTime > 0 {
				cpu = float64(totalTime) / float64(clkTck) / sysUptime * 100
			}
		}
	}

	// Read /proc/<pid>/status for memory
	statusPath := fmt.Sprintf("/proc/%d/status", pid)
	statusData, err := os.ReadFile(statusPath)
	if err != nil {
		return cpu, 0
	}
	for _, line := range strings.Split(string(statusData), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				kb, _ := strconv.ParseInt(parts[1], 10, 64)
				mem = kb * 1024 // Convert KB to bytes
			}
			break
		}
	}

	return cpu, mem
}

// UpdateGuardian updates the guardian configuration for a service.
func (m *Manager) UpdateGuardian(ctx context.Context, serviceID int64, autoStart, autoRestart bool, maxRestarts int) error {
	g, err := m.guardRepo.GetByServiceID(ctx, serviceID)
	if err != nil {
		g = &entity.ProcessGuardian{
			ServiceID:          serviceID,
			MaxRestartCount:    5,
			RestartWindowSec:   600,
			StableThresholdSec: 300,
		}
		m.guardRepo.Create(ctx, g)
	}
	g.AutoStart = autoStart
	g.AutoRestart = autoRestart
	if maxRestarts > 0 {
		g.MaxRestartCount = maxRestarts
	}
	return m.guardRepo.Update(ctx, g)
}

// GetGuardian returns the guardian config for a service.
func (m *Manager) GetGuardian(ctx context.Context, serviceID int64) (*entity.ProcessGuardian, error) {
	return m.guardRepo.GetByServiceID(ctx, serviceID)
}

// ListGuardians returns all guardian configs.
func (m *Manager) ListGuardians(ctx context.Context) ([]entity.ProcessGuardian, error) {
	return m.guardRepo.List(ctx)
}

// ResolveBinary resolves the binary path and version for a core type.
func (m *Manager) ResolveBinary(coreType string) (binaryPath, version string, err error) {
	return m.resolver.Resolve(coreType)
}

// EnsureXrayAssetEnv 让进程内构建 xray 路由时也能解析 ext:xxx.dat。
//
// xray 的 GetAssetLocation 只查 XRAY_LOCATION_ASSET 指定的资产目录（其次是
// 可执行目录与 /usr/share/xray 等固定位置），不会去 <dataDir>/rules 找；
// 而面板/Agent 自己会调用 routerConf.Build()（路由热下发），必须让它看到
// 规则库目录。统一用环境变量解决，不再往可执行目录/cwd 里建一堆软链。
//
// 只设**绝对路径**：子进程（xray 核心）的 cwd 可能不同，相对路径会解析错。
// 环境里已显式配置时不覆盖（尊重运维手工指定的资产目录）。
func EnsureXrayAssetEnv(rulesDir string) {
	if strings.TrimSpace(rulesDir) == "" {
		return
	}
	abs, err := filepath.Abs(rulesDir)
	if err == nil {
		rulesDir = abs
	}
	if err := os.MkdirAll(rulesDir, 0o750); err != nil {
		log.Printf("EnsureXrayAssetEnv: mkdir %s failed: %v", rulesDir, err)
		return
	}
	if os.Getenv("XRAY_LOCATION_ASSET") != "" {
		return
	}
	if err := os.Setenv("XRAY_LOCATION_ASSET", rulesDir); err != nil {
		log.Printf("EnsureXrayAssetEnv: set XRAY_LOCATION_ASSET failed: %v", err)
		return
	}
	log.Printf("xray asset dir = %s (XRAY_LOCATION_ASSET)", rulesDir)
}

// RemoveRuleAssetLinks 清理旧版本为「让 xray 找到规则文件」而在可执行目录 /
// cwd 里建的软链（现在统一由 XRAY_LOCATION_ASSET 解决，不再需要软链）。
//
// 只删指向 rulesDir 的软链：真实文件与其它软链保持不动。幂等，启动时调用一次，
// 升级后就把历史残留（geoip.dat、geosite_IR.dat 等）全部清掉。
func RemoveRuleAssetLinks(rulesDir string) {
	if strings.TrimSpace(rulesDir) == "" {
		return
	}
	abs, err := filepath.Abs(rulesDir)
	if err == nil {
		rulesDir = abs
	}
	cleanRulesDir := filepath.Clean(rulesDir)
	prefix := cleanRulesDir + string(filepath.Separator)
	for _, dir := range geoLookupDirs() {
		if filepath.Clean(dir) == cleanRulesDir {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Type()&os.ModeSymlink == 0 {
				continue
			}
			dst := filepath.Join(dir, e.Name())
			target, err := os.Readlink(dst)
			if err != nil {
				continue
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, target)
			}
			target = filepath.Clean(target)
			if target != cleanRulesDir && !strings.HasPrefix(target, prefix) {
				continue
			}
			if err := os.Remove(dst); err != nil {
				log.Printf("RemoveRuleAssetLinks: remove %s failed: %v", dst, err)
				continue
			}
			log.Printf("RemoveRuleAssetLinks: removed legacy symlink %s", dst)
		}
	}
}

// killOrphanProcesses kills leftover core processes (same binary + same runtime
// config on the command line) that are NOT tracked in m.processes — typically
// children of a previous panel run that was killed. Orphans hold the ports the
// new process needs, so they must die before cmd.Start(); SIGTERM first, then
// SIGKILL after a short grace period. The caller passes the managed-PID set
// (collected under m.mu) and this function must NOT touch m.mu — it runs while
// Start holds the write lock, and an RLock here would deadlock forever.
// Best effort: scan errors are logged and ignored.
func (m *Manager) killOrphanProcesses(managed map[int]bool, relBinPath, relConfigPath string) {
	wantBin := filepath.Base(relBinPath)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 || pid == os.Getpid() || managed[pid] {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		fields := strings.Fields(strings.ReplaceAll(string(raw), "\x00", " "))
		if len(fields) == 0 || filepath.Base(fields[0]) != wantBin {
			continue
		}
		// The command line stores the config as a dataDir-relative path
		// (e.g. runtime/singbox.jsonc) — match that exact argument.
		hasCfg := false
		for _, f := range fields {
			if f == relConfigPath {
				hasCfg = true
				break
			}
		}
		if !hasCfg {
			continue
		}
		log.Printf("kill orphan %s process: pid=%d (leftover from previous panel run)", wantBin, pid)
		killProcess(pid)
		deadline := time.Now().Add(3 * time.Second)
		for isProcessAlive(pid) && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
		}
		if isProcessAlive(pid) {
			forceKillProcess(pid)
		}
	}
}

func geoLookupDirs() []string {
	dirs := make([]string, 0, 2)
	if exePath, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exePath))
	}
	if cwd, err := os.Getwd(); err == nil {
		dirs = append(dirs, cwd)
	}

	seen := make(map[string]struct{}, len(dirs))
	result := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		cleanDir := filepath.Clean(dir)
		if _, ok := seen[cleanDir]; ok {
			continue
		}
		seen[cleanDir] = struct{}{}
		result = append(result, cleanDir)
	}
	return result
}
