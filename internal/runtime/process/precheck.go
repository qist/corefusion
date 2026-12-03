package process

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// corePrecheckTimeout 是启动前自检的超时。核心 `check`/`-test` 正常几十毫秒，
// 30s 足够覆盖慢盘/大规则集，避免检查器卡死拖住启动。
const corePrecheckTimeout = 30 * time.Second

// corePrecheckArgs 返回各核心「只检查不启动」的参数；nil 表示该核心不支持自检。
//
//	sing-box: sing-box check -c runtime/singbox.jsonc
//	xray:     xray -test -config runtime/xray.jsonc
func corePrecheckArgs(coreType, configPath string) []string {
	switch coreType {
	case "singbox":
		return []string{"check", "-c", configPath}
	case "xray":
		return []string{"-test", "-config", configPath}
	default:
		return nil
	}
}

// corePrecheckDisabled 允许运维通过环境变量临时关闭启动前自检（应急开关）。
func corePrecheckDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CF_CORE_PRECHECK"))) {
	case "off", "0", "false", "disabled":
		return true
	}
	return false
}

// runCorePrecheck 用真实核心二进制校验运行配置。
//
// 返回语义：
//   - checked=false：未执行检查（不支持的核心 / 检查器无法执行 / 超时），
//     调用方应 fail-open 放行；
//   - checked=true 且 err==nil：配置合法；
//   - checked=true 且 err!=nil：配置非法，output 为核心输出的关键行。
func runCorePrecheck(ctx context.Context, coreType, binaryPath, configPath, workDir, assetDir string) (bool, string, error) {
	args := corePrecheckArgs(coreType, configPath)
	if args == nil {
		return false, "", nil
	}
	runCtx, cancel := context.WithTimeout(ctx, corePrecheckTimeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, binaryPath, args...)
	// 超时/取消时强制关闭管道：核心可能 fork 子进程（如 shell 包装）持有
	// stdout，不设 WaitDelay 会让 CombinedOutput 一直等到孙进程退出。
	cmd.WaitDelay = time.Second
	cmd.Dir = workDir
	cmd.Env = os.Environ()
	if assetDir != "" {
		cmd.Env = append(cmd.Env, "XRAY_LOCATION_ASSET="+assetDir)
	}
	raw, err := cmd.CombinedOutput()
	out := sanitizePrecheckOutput(string(raw), configPath)
	if runCtx.Err() == context.DeadlineExceeded {
		log.Printf("core precheck: %s timed out, allow start (fail-open)", coreType)
		return false, out, nil
	}
	if err == nil {
		return true, out, nil
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		// 二进制无法执行等检查器自身问题：fail-open，绝不挡住核心。
		log.Printf("core precheck: cannot execute %s (%v), allow start (fail-open)", coreType, err)
		return false, out, nil
	}
	return true, out, fmt.Errorf("%s 配置自检未通过：%s", coreType, out)
}

// sanitizePrecheckOutput 把核心输出整理成单行可读信息：去临时路径、去空行、
// 只保留前 6 行（unknown field 一行就够，后面多是用法提示噪音）。
func sanitizePrecheckOutput(out, configPath string) string {
	out = strings.ReplaceAll(out, configPath, "<config>")
	lines := make([]string, 0, 6)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lines = append(lines, line)
		if len(lines) >= 6 {
			break
		}
	}
	if len(lines) == 0 {
		return "核心自检失败（无输出）"
	}
	return strings.Join(lines, " | ")
}

// precheckCoreConfig 是 Start 的自检入口：解析二进制与 xray 资源目录后校验配置。
//
// 失败时除返回 error（调用方拒绝启动）外，还把错误追加到核心日志文件，
// 让用户直接在「核心日志」里看到具体字段，而不是只看到进程反复重启。
func (m *Manager) precheckCoreConfig(ctx context.Context, coreType, binaryPath, configPath string) error {
	if corePrecheckDisabled() {
		return nil
	}
	return m.precheckWithBinary(ctx, coreType, binaryPath, configPath)
}

// precheckConfigFile 是写盘阶段的自检入口：自行解析二进制；解析失败（核心未
// 安装等）按 fail-open 放行（与 Start 阶段一致，绝不因检查器问题挡住写盘）。
func (m *Manager) precheckConfigFile(ctx context.Context, coreType, configPath string, logToCoreFile bool) error {
	if corePrecheckDisabled() || m.resolver == nil {
		return nil
	}
	binaryPath, _, err := m.resolver.Resolve(coreType)
	if err != nil {
		log.Printf("core precheck: resolve %s failed (%v), skip (fail-open)", coreType, err)
		return nil
	}
	return m.precheckWithBinaryAndLog(ctx, coreType, binaryPath, configPath, logToCoreFile)
}

func (m *Manager) precheckWithBinary(ctx context.Context, coreType, binaryPath, configPath string) error {
	return m.precheckWithBinaryAndLog(ctx, coreType, binaryPath, configPath, true)
}

func (m *Manager) precheckWithBinaryAndLog(ctx context.Context, coreType, binaryPath, configPath string, logToCoreFile bool) error {
	assetDir := ""
	if coreType == "xray" {
		assetDir = os.Getenv("XRAY_LOCATION_ASSET")
		if assetDir == "" {
			if abs, err := filepath.Abs(filepath.Join(m.dataDir, "rules")); err == nil {
				assetDir = abs
			}
		}
	}
	checked, out, err := runCorePrecheck(ctx, coreType, binaryPath, configPath, m.dataDir, assetDir)
	if !checked || err == nil {
		return nil
	}
	// 让错误出现在核心日志（UI 的日志页直接可见），也写面板日志。
	msg := fmt.Sprintf("配置自检未通过：%s", out)
	log.Printf("core precheck: %s %s", coreType, msg)
	if logToCoreFile {
		if logPath := m.LogPathForCore(coreType); logPath != "" {
			if f, ferr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0640); ferr == nil {
				fmt.Fprintf(f, "%s PRECHECK FAILED: %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
				f.Close()
			}
		}
	}
	return fmt.Errorf("%s %s", coreType, msg)
}
