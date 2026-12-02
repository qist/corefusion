package certificate

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"

	"corefusion/internal/model/entity"
	"corefusion/internal/runtime/cert"
	"corefusion/internal/store/repository"
	"corefusion/internal/util/safepath"
	"corefusion/pkg/netutil"
)

// Service handles certificate business logic.
type Service struct {
	repo           *repository.CertificateRepository
	dataDir        string
	acmeEmail      string
	caProvider     cert.CAProvider
	http01Provider *cert.HTTP01Provider // Custom HTTP-01 provider for Gin integration
	// dnsResolver 让服务**自己**能把"库里记的 dns_channel_id"解析成凭据 ✓。
	//
	// ⚠ 以前凭据的获取完全推给调用方 ✗（签发接口自己解析 ✓、续期接口却什么都不传 ✗）→
	// 前端点"续期"（不带任何参数 ✓）时，创建时选的 DNS 通道**凭空消失** ✗。
	// 续期的口径是"创建时选什么就用什么" ✓ → 服务必须能自己找到它 ✓（可选注入 ✓）。
	dnsResolver DNSChannelResolver

	// opMu / opsInFlight 让"同一张证书的签发/续期"串行化 ✓（见 beginCertOp ✓）。
	opMu        sync.Mutex
	opsInFlight map[string]bool

	// renewedHook 证书重签成功后的联动钩子（可选注入）：把**内嵌**了该证书 PEM
	// 的入站/端点配置（证书内容模式）同步为新内容，返回更新的条数。文件路径模式
	// 由重签分发（CertDistributor）负责更新节点上的文件，不需要这里处理。
	renewedHook func(ctx context.Context, certID int64, certPEM, keyPEM string) (int, error)
}

// SetRenewedHook 注入重签联动钩子（router 装配时调用一次）。
func (s *Service) SetRenewedHook(hook func(ctx context.Context, certID int64, certPEM, keyPEM string) (int, error)) {
	s.renewedHook = hook
}

// fireRenewedHook 读取重签后的证书/私钥文件并触发钩子；读不到文件只告警不阻断
//（续期本身已成功，联动失败不应让续期报错）。
func (s *Service) fireRenewedHook(ctx context.Context, certID int64, certRecord *entity.Certificate) {
	if s.renewedHook == nil {
		return
	}
	certPEM, err := os.ReadFile(filepath.Join(s.dataDir, certRecord.FullchainPath))
	if err != nil {
		log.Printf("[cert] renew %d: read fullchain for content-sync failed: %v", certID, err)
		return
	}
	keyPEM, err := os.ReadFile(filepath.Join(s.dataDir, certRecord.KeyPath))
	if err != nil {
		log.Printf("[cert] renew %d: read key for content-sync failed: %v", certID, err)
		return
	}
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		n, err := s.renewedHook(bgCtx, certID, string(certPEM), string(keyPEM))
		if err != nil {			log.Printf("[cert] renew %d: embedded-content sync failed: %v", certID, err)
			return
		}
		if n > 0 {
			log.Printf("[cert] renew %d: synced embedded cert content in %d inbound/endpoint config(s)", certID, n)
		}
	}()
}

// ErrCertOpInProgress 表示"同一张证书已经有一次签发/续期在跑" ✓（调用方映射成 409 ✓）。
var ErrCertOpInProgress = errors.New("该证书正在签发/续期中，请等它跑完（上一次操作仍在后台进行）")

// beginCertOp 给一次签发/续期"上锁" ✓，返回释放函数 ✓；已有同名操作在跑时返回 ok=false ✓。
//
// Why: 签发/续期被**故意脱离了请求上下文**（见 detachedCertOpContext ✓）→
// 客户端断开后任务仍在跑 ✓（这正是要的 ✓），于是"用户看界面没反应又点一次" ✗ /
// "自动续期与手动续期撞上" ✗ 都会变成**同一张证书两个续期并发** ✗ →
// 两边各自写证书文件 + 各自 Update 同一行 ✗ → 落库的 cert_content 与磁盘/最终证书可能对不上 ✗，
// 还白白消耗 CA 配额 ✗。
//
// 口径 ✓：把第二次**直接拒掉** ✓（不做排队 ✓）—— 续期是幂等动作 ✓，
// "正在跑，稍后看结果"比"排队再签一张"更好解释 ✓，也不会把 CA 配额翻倍 ✗。
func (s *Service) beginCertOp(key string) (func(), bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.opsInFlight == nil {
		s.opsInFlight = make(map[string]bool, 4)
	}
	if s.opsInFlight[key] {
		return nil, false
	}
	s.opsInFlight[key] = true
	return func() {
		s.opMu.Lock()
		delete(s.opsInFlight, key)
		s.opMu.Unlock()
	}, true
}

// identifierLocks 按"标识符集合"串行化签发/续期 ✓（**与密钥类型无关** ✓）。
//
// Why（真机 2026-11-05 复现两次 ✓）：Let's Encrypt 对**同一账号 + 同一组标识符**的
// newOrder 会**去重返回同一个 pending/ready 订单** ✓ —— 同时签 ECC + RSA 时两个
// goroutine 各自 newOrder 却拿到同一个订单 ✗，第一个 finalize 成功把订单变成 valid ✓，
// 第二个再 finalize 必然 403：
//
//	urn:ietf:params:acme:error:orderNotReady :: Order's status ("valid") is not acceptable for finalization
//
// 日志证据：并发（17:20:16 / 17:42:39）必坏一张 ✗；顺序签发（17:23:11→17:23:48、
// 17:44:24）两张全成功 ✓。所以不是密钥类型的问题，而是"同一组标识符并发下单" ✗。
//
// 口径：同一组标识符**排队**执行 ✓（不拒掉 —— 用户要的是 ECC + RSA 都签出来 ✓）。
// 不同标识符之间是否并行由上层的"节点队列"决定：本地签发统一走 localNodeQueueMu ✓。
var identifierLocks sync.Map // map[string]*sync.Mutex

// localNodeQueueMu 让**面板本机**的签发/续期严格变成队列：一张签完/续完再下一张 ✓。
//
// Why：ACME 挑战（80 端口/临时 web 配置）、账号文件、EAB 都是一台机器上的共享资源 ✗；
// 不同域名并发签发虽然 CA 层不冲突，但本机资源会互相踩 ✗（用户口径：同一节点必须串行 ✓）。
// 远程节点同理，由 Agent 侧的 acmeIssueQueueMu 保证 ✓。
var localNodeQueueMu sync.Mutex

// identifierLockKey 生成"顺序无关"的集合 key ✓（同一组名字换个顺序也要落同一个 key ✗）。
func identifierLockKey(domains []string) string {
	names := make([]string, 0, len(domains))
	for _, d := range domains {
		if v := strings.ToLower(strings.TrimSpace(d)); v != "" {
			names = append(names, v)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// lockIdentifiers 阻塞直到拿到该标识符集合的锁，返回释放函数 ✓。
func lockIdentifiers(domains []string) func() {
	v, _ := identifierLocks.LoadOrStore(identifierLockKey(domains), &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// detachedCertOpContext 把请求上下文换成"**保留值、去掉取消**"的上下文 ✓（自带超时兜底 ✓）。
//
// Why: dns-01 要等 DNS 传播 ✓（真机实测一次 60s 上下 ✓，慢的时候到 2 分钟 ✓），
// 前端/反代常常在这之前就断开 ✗ → `c.Request.Context()` 被取消 ✗ →
// **证书其实已经签出来了** ✓（日志里已有 `Server responded with a certificate` ✓、磁盘也有产物 ✓），
// 唯独紧接着的**落库**那一步被取消打断 ✗ → 接口 500、库里**没有这张证书** ✗ ——
// 真机 2026-09-23 就踩到过（遗留 `data/certs/*.e2e923.example.com/` 这种"有文件、库里没有"的无主目录 ✓）。
//
// 口径 ✓：**一旦开始签发/续期，就保证把它跑完并落库** ✓ —— 客户端断不断开都一样 ✓
// （DB 是唯一权威 ✓；磁盘产物绝不能变成"没人认领"的孤儿 ✗）。
// 不变的东西 ✗：调用方仍然拿不到结果 ✓（断开的连接不会复活 ✓），只是**结果一定进库** ✓。
func detachedCertOpContext(ctx context.Context) (context.Context, context.CancelFunc) {
	// 15 分钟只是"别无限跑"的兜底 ✓：dns-01 + CA 侧队列的极端情况也够用 ✓。
	return context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
}

// DNSChannelResolver 把"面板里的 DNS 通道 ID"解析成 dns-01 凭据 ✓。
//
// 放在这里（而不是直接依赖 `*DNSChannelService` ✓）有两个原因 ✓：
// 一是服务层只需要这一个能力 ✓；二是便于测试注入假实现 ✓（不碰数据库 ✓）。
type DNSChannelResolver interface {
	ResolveDNSChannel(ctx context.Context, id int64) (*cert.DNSProviderConfig, error)
}

// NewService creates a new certificate service.
func NewService(repo *repository.CertificateRepository, dataDir, acmeEmail string, caProvider cert.CAProvider) *Service {
	return &Service{
		repo:       repo,
		dataDir:    dataDir,
		acmeEmail:  acmeEmail,
		caProvider: caProvider,
	}
}

// SetDNSChannelResolver 注入 DNS 通道解析器 ✓（续期按库里的 dns_channel_id 还原凭据 ✓，可选 ✓）。
func (s *Service) SetDNSChannelResolver(r DNSChannelResolver) { s.dnsResolver = r }

// SetHTTP01Provider sets the custom HTTP-01 provider for ACME challenges.
// This should be called before issuing certificates to enable Gin router integration.
func (s *Service) SetHTTP01Provider(provider *cert.HTTP01Provider) {
	s.http01Provider = provider
}

// GetHTTP01Provider returns the HTTP-01 provider, creating one if needed.
func (s *Service) GetHTTP01Provider() *cert.HTTP01Provider {
	if s.http01Provider == nil {
		s.http01Provider = cert.NewHTTP01Provider()
	}
	return s.http01Provider
}

// SetDefaultACMEEmail 设置面板本机的默认 ACME 账号邮箱 ✓ ——
// ⚠ 不设的话注册时"没有联系邮箱" ✗：Let's Encrypt 能忍 ✓，**Google 直接拒** ✗
// （`Accounts must have at least one contact.` ✓，真机踩到 ✓）。续期路径也吃这一份 ✓。
func (s *Service) SetDefaultACMEEmail(email string) {
	if strings.TrimSpace(email) != "" {
		s.acmeEmail = strings.TrimSpace(email)
	}
}

// getACMEClient returns an ACME client for the given CA provider.
//
// email 非空时优先用它 ✓（面板的 ACME 账号配置 ✓）；为空则退回服务级默认 ✓。
func (s *Service) getACMEClient(caProvider cert.CAProvider, email ...string) *cert.ACMEClient {
	if caProvider == "" {
		caProvider = s.caProvider
	}
	useEmail := s.acmeEmail
	if len(email) > 0 && strings.TrimSpace(email[0]) != "" {
		useEmail = strings.TrimSpace(email[0])
	}
	// Use custom HTTP-01 provider if available for Gin router integration
	if s.http01Provider != nil {
		return cert.NewACMEClientWithHTTP01(s.dataDir, useEmail, caProvider, s.http01Provider)
	}
	return cert.NewACMEClient(s.dataDir, useEmail, caProvider)
}

// CreateCertificateInput is the input for creating a certificate.
type CreateCertificateInput struct {
	Domain        string    `json:"domain" binding:"required"`
	Issuer        string    `json:"issuer" binding:"required"`
	ProviderType  string    `json:"provider_type" binding:"required"`
	CertPath      string    `json:"cert_path" binding:"required"`
	KeyPath       string    `json:"key_path" binding:"required"`
	FullchainPath string    `json:"fullchain_path"`
	AutoRenew     bool      `json:"auto_renew"`
	ExpiresAt     time.Time `json:"expires_at" binding:"required"`
}

// validateCertFilePath 拒绝证书路径中的 `..`/NUL（安全审计 v6 H-5）。
// 仍然允许管理员配置绝对路径（例如 nginx 自己的证书目录），但禁止穿越。
func validateCertFilePath(what, p string) error {
	if strings.TrimSpace(p) == "" {
		return nil
	}
	return safepath.RejectTraversal(what, p)
}

// Create creates a new certificate record.
func (s *Service) Create(ctx context.Context, input CreateCertificateInput) (*entity.Certificate, error) {
	// Check if domain already exists
	existing, _ := s.repo.GetByDomain(ctx, input.Domain)
	if existing != nil {
		return nil, errors.New("certificate already exists for this domain")
	}
	for what, p := range map[string]string{
		"cert_path":      input.CertPath,
		"key_path":       input.KeyPath,
		"fullchain_path": input.FullchainPath,
	} {
		if err := validateCertFilePath(what, p); err != nil {
			return nil, err
		}
	}

	autoRenew := 0
	if input.AutoRenew {
		autoRenew = 1
	}

	cert := &entity.Certificate{
		Domain:        input.Domain,
		Issuer:        input.Issuer,
		ProviderType:  input.ProviderType,
		CertPath:      input.CertPath,
		KeyPath:       input.KeyPath,
		FullchainPath: input.FullchainPath,
		Status:        "active",
		AutoRenew:     autoRenew,
		ExpiresAt:     input.ExpiresAt,
	}

	if err := s.repo.Create(ctx, cert); err != nil {
		return nil, err
	}

	return cert, nil
}

// UploadCertificateInput is the input for uploading a certificate.
type UploadCertificateInput struct {
	Name        string `json:"name"`   // User-friendly name
	Domain      string `json:"domain"` // Primary domain (auto-detected from cert if empty)
	CertContent string `json:"cert_content"`
	KeyContent  string `json:"key_content"`
}

// Upload creates a certificate from pasted content or file paths.
func (s *Service) Upload(ctx context.Context, input UploadCertificateInput) (*entity.Certificate, error) {
	if input.CertContent == "" || input.KeyContent == "" {
		return nil, errors.New("cert and key content are required")
	}

	// Save cert content to temp file first to parse it
	// S-7 fix: use random temp file names to prevent concurrent uploads from overwriting each other
	tmpDir := filepath.Join(s.dataDir, "certs_tmp")
	os.MkdirAll(tmpDir, 0750)
	randSuffix := fmt.Sprintf("%x", time.Now().UnixNano())
	tmpCert := filepath.Join(tmpDir, "tmp_cert_"+randSuffix+".pem")
	tmpKey := filepath.Join(tmpDir, "tmp_key_"+randSuffix+".pem")
	os.WriteFile(tmpCert, []byte(input.CertContent), 0600)
	os.WriteFile(tmpKey, []byte(input.KeyContent), 0600)

	// Parse certificate to get CN, SANs, issuer, expiry
	expiresAt, err := parseCertExpiry(tmpCert)
	if err != nil {
		os.Remove(tmpCert)
		os.Remove(tmpKey)
		return nil, fmt.Errorf("parse certificate: %w", err)
	}
	issuer := parseCertIssuer(tmpCert)
	sans := parseCertDomains(tmpCert)
	keyType, keyBits, _ := detectKeyType(tmpKey)

	// Determine primary domain: user input > first SAN > CN
	domain := input.Domain
	if domain == "" {
		// Parse first SAN from JSON array
		parsed := parseCertDomainList(tmpCert)
		if len(parsed) > 0 {
			domain = parsed[0]
		}
	}
	if domain == "" {
		domain = "unknown"
	}

	// Generate name: user input > domain
	name := input.Name
	if name == "" {
		name = domain
	}

	// Save to final directory keyed by (domain, key_type) — same layout as ACME.
	// ✅ 按**密钥类型**分目录：否则同名上传 RSA + ECC 会互相覆盖 ✗
	// ✅ 目录统一按**域名**（与 ACME / 证书分发 / 落地 一致 ✓）：以前按 name ✗ →
	//    与 cert_distributor 按 domain 落盘的口径对不上 ✗（远程分发后站点引用失效 ✗）。
	//    filepath.Base 去掉任何路径成分防目录穿越 ✓（保留 S-8 的意图 ✓），
	//    正常域名（含通配符 `*`）原样保留 ✓ → 与 ACME 的 certs/<domain>/ 完全一致 ✓。
	certDir := filepath.Base(strings.TrimSpace(domain))
	if certDir == "" || certDir == "." || certDir == ".." {
		certDir = "unknown"
	}
	certPath, keyPath, fullchainPath := cert.CertRelPaths(certDir, keyType)
	os.MkdirAll(filepath.Join(s.dataDir, filepath.Dir(certPath)), 0750)
	// ⚠ 与 ACME 签发**保持一致** ✗→✓（ACME 见 runtime/cert/acme.go 的 saveCertificate ✓）：
	//   ① 同样**落 fullchain.pem** ✓ —— 以前只写 cert.pem/key.pem ✗ → 依赖 fullchain 的
	//      `ssl_trusted_certificate`（nginx）会指向**不存在的文件** ✗ → nginx 加载失败 ✗；
	//   ② 权限一致 ✓：证书/fullchain 0640、私钥 0600 ✓（以前证书也是 0600 ✗）。
	// 上传的证书通常本身就是「叶 + 中间链」✓ → fullchain 与 cert **同内容**（与 ACME 口径一致 ✓）。
	os.WriteFile(filepath.Join(s.dataDir, certPath), []byte(input.CertContent), 0640)
	os.WriteFile(filepath.Join(s.dataDir, keyPath), []byte(input.KeyContent), 0600)
	os.WriteFile(filepath.Join(s.dataDir, fullchainPath), []byte(input.CertContent), 0640)
	os.Remove(tmpCert)
	os.Remove(tmpKey)

	cert := &entity.Certificate{
		Name:          name,
		Domain:        domain,
		Domains:       sans,
		Issuer:        issuer,
		ProviderType:  "upload",
		KeyType:       keyType,
		KeyBits:       keyBits,
		CertPath:      certPath,
		KeyPath:       keyPath,
		FullchainPath: fullchainPath,
		CertContent:   input.CertContent,
		KeyContent:    input.KeyContent,
		Status:        "active",
		AutoRenew:     0,
		ExpiresAt:     expiresAt,
	}

	// If a certificate with the same domain already exists, update it in place
	// so that existing config references pick up the new content automatically.
	if existing, err := s.repo.GetByDomainAndKeyType(ctx, domain, keyType); err == nil {
		existing.Name = name
		existing.Domains = sans
		existing.Issuer = issuer
		existing.ProviderType = "upload"
		existing.KeyType = keyType
		existing.KeyBits = keyBits
		existing.CertPath = certPath
		existing.KeyPath = keyPath
		existing.FullchainPath = fullchainPath
		existing.CertContent = input.CertContent
		existing.KeyContent = input.KeyContent
		existing.Status = "active"
		existing.ExpiresAt = expiresAt
		if err := s.repo.Update(ctx, existing); err != nil {
			return nil, err
		}
		return existing, nil
	}

	if err := s.repo.Create(ctx, cert); err != nil {
		return nil, err
	}

	return cert, nil
}

// parseCertDomainList returns the DNS SANs as a string slice.
func parseCertDomainList(certPath string) []string {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return nil
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil
	}
	x509Cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil
	}
	// DNS SAN + **IP SAN**：IP 证书（RFC 8738）没有 DNSNames，身份全在 IPAddresses 里 ✗
	// —— 只读 DNSNames 会让 IP 证书的 SAN 列表变成 [""] ✗
	domains := certSANIdentifiers(x509Cert)
	if len(domains) > 0 {
		return domains
	}
	if cn := strings.TrimSpace(x509Cert.Subject.CommonName); cn != "" {
		return []string{cn}
	}
	return nil
}

// certSANIdentifiers 返回证书的**全部**标识符：DNS SAN 在前、IP SAN 在后 ✓。
func certSANIdentifiers(c *x509.Certificate) []string {
	out := make([]string, 0, len(c.DNSNames)+len(c.IPAddresses))
	out = append(out, c.DNSNames...)
	for _, ip := range c.IPAddresses {
		out = append(out, ip.String())
	}
	return out
}

// parseCertExpiry parses a PEM certificate file and returns the expiry time.
func parseCertExpiry(certPath string) (time.Time, error) {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return time.Time{}, fmt.Errorf("read cert file: %w", err)
	}

	block, _ := pem.Decode(data)
	if block == nil {
		return time.Time{}, errors.New("no PEM block found in certificate")
	}

	x509Cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse x509: %w", err)
	}

	return x509Cert.NotAfter, nil
}

// parseCertDomains parses a PEM certificate file and returns all DNS SANs.
func parseCertDomains(certPath string) string {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return ""
	}

	block, _ := pem.Decode(data)
	if block == nil {
		return ""
	}

	x509Cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return ""
	}

	// 同 parseCertDomainList：必须包含 IP SAN ✓，否则 IP 证书会存成 [""] ✗
	domains := certSANIdentifiers(x509Cert)
	if len(domains) == 0 {
		if cn := strings.TrimSpace(x509Cert.Subject.CommonName); cn != "" {
			domains = []string{cn}
		}
	}
	if len(domains) == 0 {
		return "[]"
	}

	// 用标准 JSON 编码（域名/文本里出现引号等字符也不会破坏结构 ✓）
	buf, err := json.Marshal(domains)
	if err != nil {
		return "[]"
	}
	return string(buf)
}

// parseCertIssuer parses a PEM certificate file and returns the issuer organization or CN.
func parseCertIssuer(certPath string) string {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return "unknown"
	}

	block, _ := pem.Decode(data)
	if block == nil {
		return "unknown"
	}

	x509Cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "unknown"
	}

	// Try Organization first, then CommonName
	if len(x509Cert.Issuer.Organization) > 0 {
		return x509Cert.Issuer.Organization[0]
	}
	if x509Cert.Issuer.CommonName != "" {
		return x509Cert.Issuer.CommonName
	}
	return "unknown"
}

// detectKeyType detects the key type from a PEM private key file.
func detectKeyType(keyPath string) (string, int, error) {
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return "", 0, fmt.Errorf("read key file: %w", err)
	}

	block, _ := pem.Decode(data)
	if block == nil {
		return "", 0, errors.New("no PEM block found in key")
	}

	// Try PKCS#8 (RSA or EC)
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err == nil {
		switch k := key.(type) {
		case *rsa.PrivateKey:
			return "rsa", k.N.BitLen(), nil
		case *ecdsa.PrivateKey:
			return "ecc", k.Curve.Params().BitSize, nil
		}
	}

	// Try PKCS#1 RSA
	rsaKey, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err == nil {
		return "rsa", rsaKey.N.BitLen(), nil
	}

	// Try EC
	ecKey, err := x509.ParseECPrivateKey(block.Bytes)
	if err == nil {
		return "ecc", ecKey.Curve.Params().BitSize, nil
	}

	return "unknown", 0, nil
}

// GetByID retrieves a certificate by ID.
func (s *Service) GetByID(ctx context.Context, id int64) (*entity.Certificate, error) {
	return s.repo.GetByID(ctx, id)
}

// List retrieves all certificates with pagination.
func (s *Service) List(ctx context.Context, limit, offset int) ([]entity.Certificate, int64, error) {
	return s.repo.List(ctx, limit, offset)
}

// LandCertificateFiles 把库里那份证书**落地**到面板本机磁盘 ✓
// （`cert.pem` / `key.pem` / `fullchain.pem` ✓）。
//
// 用户口径 ✓：**"面板本身也可以理解成一个节点"** ✓ ——
// **"面板关联哪个证书，就落地哪个证书"** ✓（跟节点一样 ✓）。
// 所以只有被**关联到本机节点（Local (Panel)）**的证书才写文件 ✓；
// 只被远端节点使用的证书**不落地** ✗ —— 库里那份完整副本就够了 ✓，
// 磁盘副本只会多一处需要同步的状态 ✗（真机上出现过"文件在、库为空"的不一致 ✗）。
//
// 内容一律取自**库里的权威副本** ✓（"有人把证书文件删了，库里还完整有一份" ✓
// → 于是任何时候都能按需**重新落地** ✓）。
func (s *Service) LandCertificateFiles(ctx context.Context, certID int64) (*entity.Certificate, error) {
	c, err := s.repo.GetByID(ctx, certID)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("certificate %d not found", certID)
	}
	if strings.TrimSpace(c.CertContent) == "" || strings.TrimSpace(c.KeyContent) == "" {
		return nil, fmt.Errorf("证书 %d 在库里没有内容，无法落地（先让它签发或上报一次即可 ✓）", certID)
	}
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = c.Domain
	}
	// ⚠ 目录名必须与 **`cert_distributor` 的分发路径一致** ✗ —— 它写的是 `certs/<Domain>/` ✓
	// （真机核对过：节点上是 `certs/node-owner.example.com/` ✓）。这里原来用"消毒后的 name" ✗
	// → 面板落地到 `certs/acme-node-owner_example_com/` ✗，而配置里引用的是 `certs/<域名>/` ✗
	// → **文件在、路径不对 → 内核拿不到证书** ✗（真机搭建测试时踩到 ✓）。
	// ⚠ 与分发/同步一致：写**全部路径别名** ✓ ——
	// 站点历史配置可能引用 certs/<name>/（如 name=gg），只写 certs/<domain>/ 时
	// 本机内核会一直读旧文件 ✗（"签出来了但没生效"的另一个来源 ✓）。
	variants := cert.CertPathVariants(name, string(c.Domain), c.KeyType, c.CertPath)
	if len(variants) == 0 {
		return nil, fmt.Errorf("证书 %d 没有可用的落地目录", certID)
	}
	for _, p := range variants {
		if merr := os.MkdirAll(filepath.Join(s.dataDir, p.Dir), 0750); merr != nil {
			return nil, merr
		}
		// 权限与签发路径保持一致 ✓：证书 0640（可能被非 root 的服务读 ✓）、私钥 0600 ✓
		if werr := os.WriteFile(filepath.Join(s.dataDir, p.Cert), []byte(withTrailingNewline(c.CertContent)), 0640); werr != nil {
			return nil, werr
		}
		if werr := os.WriteFile(filepath.Join(s.dataDir, p.Key), []byte(withTrailingNewline(c.KeyContent)), 0600); werr != nil {
			return nil, werr
		}
		// fullchain：库里存的本来就是"叶 + 中间链" ✓（见 runtime/cert/pemutil.go 的说明 ✓）
		if werr := os.WriteFile(filepath.Join(s.dataDir, p.Fullchain), []byte(withTrailingNewline(c.CertContent)), 0640); werr != nil {
			return nil, werr
		}
	}
	primary := variants[0]
	c.CertPath = primary.Cert
	c.KeyPath = primary.Key
	c.FullchainPath = primary.Fullchain
	if uerr := s.repo.Update(ctx, c); uerr != nil {
		return nil, uerr
	}
	log.Printf("[cert] 证书 %d（%s）已落地到面板本机 %v ✓（面板自身也是一个节点 ✓，只有关联到它的证书才落地 ✓）",
		c.ID, name, variantDirs(variants))
	return c, nil
}

// variantDirs 取路径列表里的目录（打日志用 ✓）。
func variantDirs(vs []cert.CertPaths) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.Dir)
	}
	return out
}

// SyncLocalCopyIfLanded 在证书内容变化后（**续期/重报** ✓）刷新**面板本机**那份副本 ✓。
//
// 为什么必须有它 ✗（真机验证"续期后内核是否用上新证书"时抓到的缺口 ✓）：
// 远端节点在续期后会收到 `auto-SyncData`（里面带证书内容 ✓）→ 文件被刷新 ✓；
// 而**面板本机**没有 sync ✗ → `data/certs/<域名>/` 那份**停在旧证书** ✗
// → 本机内核（caddy / nginx / xray）继续吐**旧证书** ✗ —— 从外面看就是"续期了但没生效" ✗。
//
// 设计上刻意保守 ✓：**只有本机已经落地过**（说明本机节点确实在用这张 ✓）才刷新 ✓，
// 从不主动为本机新建副本 ✗（否则等于把所有证书又都落一份到面板 ✗，违背既定口径 ✓）。
func (s *Service) SyncLocalCopyIfLanded(ctx context.Context, certID int64) error {
	c, err := s.repo.GetByID(ctx, certID)
	if err != nil || c == nil {
		return err
	}
	if strings.TrimSpace(string(c.Domain)) == "" {
		return nil
	}
	// 本机是否落地过：任一别名目录存在即算（历史配置可能只落过 certs/<name>/ ✓）
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = string(c.Domain)
	}
	landed := false
	for _, p := range cert.CertPathVariants(name, string(c.Domain), c.KeyType, c.CertPath) {
		if _, serr := os.Stat(filepath.Join(s.dataDir, p.Cert)); serr == nil {
			landed = true
			break
		}
	}
	if !landed {
		return nil // 本机没这份 → 不动 ✓
	}
	if _, lerr := s.LandCertificateFiles(ctx, certID); lerr != nil {
		return lerr
	}
	log.Printf("[cert] 已把证书 %d 的本机副本刷新为最新（本机节点在用这张证书 ✓）", certID)
	return nil
}

// withTrailingNewline 保证文件以换行结尾 ✓（PEM 常规 ✓，也避免有些解析器抱怨 ✓）。
func withTrailingNewline(s string) string {
	if strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// UpdateCertificateInput is the input for updating a certificate.
type UpdateCertificateInput struct {
	Domain        *string    `json:"domain"`
	Issuer        *string    `json:"issuer"`
	ProviderType  *string    `json:"provider_type"`
	CertPath      *string    `json:"cert_path"`
	KeyPath       *string    `json:"key_path"`
	FullchainPath *string    `json:"fullchain_path"`
	AutoRenew     *bool      `json:"auto_renew"`
	ExpiresAt     *time.Time `json:"expires_at"`
	Status        *string    `json:"status"`
}

// Update updates a certificate.
func (s *Service) Update(ctx context.Context, id int64, input UpdateCertificateInput) (*entity.Certificate, error) {
	cert, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if input.Domain != nil {
		cert.Domain = *input.Domain
	}
	if input.Issuer != nil {
		cert.Issuer = *input.Issuer
	}
	if input.ProviderType != nil {
		cert.ProviderType = *input.ProviderType
	}
	if input.CertPath != nil {
		if err := validateCertFilePath("cert_path", *input.CertPath); err != nil {
			return nil, err
		}
		cert.CertPath = *input.CertPath
	}
	if input.KeyPath != nil {
		if err := validateCertFilePath("key_path", *input.KeyPath); err != nil {
			return nil, err
		}
		cert.KeyPath = *input.KeyPath
	}
	if input.FullchainPath != nil {
		if err := validateCertFilePath("fullchain_path", *input.FullchainPath); err != nil {
			return nil, err
		}
		cert.FullchainPath = *input.FullchainPath
	}
	if input.AutoRenew != nil {
		if *input.AutoRenew {
			cert.AutoRenew = 1
		} else {
			cert.AutoRenew = 0
		}
	}
	if input.ExpiresAt != nil {
		cert.ExpiresAt = *input.ExpiresAt
	}
	if input.Status != nil {
		cert.Status = *input.Status
	}

	if err := s.repo.Update(ctx, cert); err != nil {
		return nil, err
	}

	return cert, nil
}

// Delete deletes a certificate by ID.
func (s *Service) Delete(ctx context.Context, id int64) error {
	// Get cert info first to delete files
	cert, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	// Delete certificate files from disk
	if cert.CertPath != "" {
		os.Remove(cert.CertPath)
	}
	if cert.KeyPath != "" {
		os.Remove(cert.KeyPath)
	}
	if cert.FullchainPath != "" {
		os.Remove(cert.FullchainPath)
	}

	// Try to remove the certificate directory if empty
	if cert.CertPath != "" {
		dir := filepath.Dir(cert.CertPath)
		os.Remove(dir) // Only removes if empty
	}

	return s.repo.Delete(ctx, id)
}

// Renew updates the certificate after a successful renewal.
func (s *Service) Renew(ctx context.Context, id int64, newCertPath, newKeyPath, newFullchainPath string, newExpiresAt time.Time) (*entity.Certificate, error) {
	cert, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	cert.CertPath = newCertPath
	cert.KeyPath = newKeyPath
	cert.FullchainPath = newFullchainPath
	cert.ExpiresAt = newExpiresAt
	cert.LastRenewedAt = &now

	if err := s.repo.Update(ctx, cert); err != nil {
		return nil, err
	}
	s.fireRenewedHook(ctx, id, cert)

	return cert, nil
}

// FindExpiringSoon retrieves certificates expiring within the given duration.
func (s *Service) FindExpiringSoon(ctx context.Context, within time.Duration) ([]entity.Certificate, error) {
	return s.repo.FindExpiringSoon(ctx, within)
}

// checkPort80ForHTTP01 checks port 80 status for HTTP-01 challenges.
// Returns error if port 80 is occupied by an external service.
func (s *Service) checkPort80ForHTTP01() error {
	if s.http01Provider == nil {
		return nil
	}

	status, err := s.http01Provider.CheckPort80Status()
	if err != nil {
		return fmt.Errorf("check port 80: %w", err)
	}

	switch status.Strategy {
	case cert.Port80StrategyDirect:
		// Port 80 is free, will start temporary server
		s.http01Provider.SetStrategy(cert.Port80StrategyDirect)
		log.Printf("[ACME] Port 80 is free, will start temporary HTTP server for ACME challenge")
		return nil

	case cert.Port80StrategyProxy:
		// Panel's proxy is on port 80, use Gin router
		s.http01Provider.SetStrategy(cert.Port80StrategyProxy)
		log.Printf("[ACME] Panel proxy manages port 80, using integrated HTTP-01 provider")
		return nil

	case cert.Port80StrategyConflict:
		// Port 80 is occupied by external service
		return fmt.Errorf("port 80 is occupied by %s, please stop it before issuing HTTP-01 certificate, or use DNS-01 challenge instead", status.Process)

	default:
		return fmt.Errorf("unknown port 80 strategy")
	}
}

// IssueACMEInput is the input for ACME certificate issuance.
type IssueACMEInput struct {
	Domains []string `json:"domains" binding:"required"`
	// KeyType / KeyBits：用户选的密钥类型 ✓（ecc/rsa + 位数 ✓）。
	// ⚠ 以前**入参里根本没有** ✗ → 前端传了也被丢掉 ✗ → 签出来永远是 ECC256 ✗。
	KeyType       string `json:"key_type"`
	KeyBits       int    `json:"key_bits"`
	ChallengeType string `json:"challenge_type"` // "http-01" or "dns-01"
	// DNSChannelID 是本次签发选用的**面板 DNS 通道** ID ✓（凭据仍在 handler 里解析成 DNSProvider ✓）。
	//
	// ⚠ 它的**唯一作用是把选择记下来** ✗：续期要按"创建时选的那条通道"走 ✓，
	// 而服务层拿到的是解析后的凭据（DNSProvider ✓）、**认不出是哪条通道** ✗ →
	// 必须由调用方把 ID 一起带进来 ✓，随证书落库 ✓（真机 bug：续期时选择丢失 ✓）。
	DNSChannelID int64                   `json:"dns_channel_id"`
	CAProvider   cert.CAProvider         `json:"ca_provider"`       // "lets_encrypt" / "lets_encrypt_staging" / "zerossl" / "google"
	Profile      string                  `json:"profile,omitempty"` // IP 证书需 "shortlived"（会自动补）
	DNSProvider  *cert.DNSProviderConfig `json:"dns_provider,omitempty"`
	EAB          *cert.EABConfig         `json:"eab,omitempty"` // Required for ZeroSSL and Google CA
	// Email 是本次签发使用的 ACME 账号邮箱 ✓ ——
	// ⚠ Google Public CA **必须有联系邮箱** ✗（真机报 `Accounts must have at least one contact.` ✓），
	// 而面板构造服务时邮箱是空的 ✗ → 必须由调用方（面板账号配置）传进来 ✓。
	Email string `json:"email,omitempty"`
}

// DNSProviderConfig is a type alias for the cert package type.
type DNSProviderConfig = cert.DNSProviderConfig

// DNSProvider is a type alias for the cert package type.
type DNSProvider = cert.DNSProvider

// IsPubliclyReachableIP 判断该 IP 是否可能被公信 CA 验证（导出给 Agent 侧签发复用 ✓）。
func IsPubliclyReachableIP(ip net.IP) bool { return ipUsableForPublicCA(ip) }

// DefaultProfileFor 返回该组 SAN 需要的 ACME profile：
// 只要含 **IP**（公网）就必须 `shortlived` ✓ —— LE 策略要求 IP 证书是短时证书（约 6 天），
// 不带该 profile 会被 CA 拒绝 ✗。域名返回空串（按 CA 默认 profile）。
func DefaultProfileFor(domains []string) string {
	for _, d := range domains {
		if net.ParseIP(strings.TrimSpace(d)) != nil {
			return "shortlived"
		}
	}
	return ""
}

// ipUsableForPublicCA 判断一个 IP 是否可能被公信 CA 验证。
//
// ⚠ **公信 CA 可以给公网 IP 签证书** ✓ —— Let's Encrypt 2025-07 签出首张 IP 证书、
// 2026-01-15 **IP 证书 GA** ✓（策略上必须是短时证书、约 6 天 → 见 Profile=shortlived）。
// 但**私网/保留地址永远不行** ✗：CA 必须能从公网连到这个 IP 做验证（HTTP-01/TLS-ALPN-01），
// 10.x / 172.16-31.x / 192.168.x / 127.x / 169.254.x / 100.64/10（CGNAT）/
// 192.0.2、198.51.100、203.0.113（文档保留）等都到不了 → 提前拒绝并说明原因，
// 免得一路走到 CA 那里才失败（还消耗速率配额 ✗）。
func ipUsableForPublicCA(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() ||
		ip.IsInterfaceLocalMulticast() {
		return false
	}
	// CGNAT 100.64.0.0/10
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return false
		}
		// 文档保留段（RFC 5737）——测试时会用到，但它们不可能被 CA 验证
		if (ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 2) ||
			(ip4[0] == 198 && ip4[1] == 51 && ip4[2] == 100) ||
			(ip4[0] == 203 && ip4[1] == 0 && ip4[2] == 113) {
			return false
		}
	}
	// 文档保留段（IPv6 2001:db8::/32）
	if len(ip) == net.IPv6len && ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 {
		return false
	}
	return true
}

// ValidateACMEDomains 校验 ACME 申请里的名字，并**提前**拒绝那些注定失败的输入。
//
// 结论（用户指正 + 核实）：
//   - **公网 IP 可以签** ✓（LE IP 证书 2026-01-15 GA，必须短时/`shortlived`）；
//   - **私网 IP 不行** ✗（没有任何公信 CA 能验证私网地址）→ 那种场景请用面板内置 CA 或改用域名；
//   - 单标签名字（`localhost`、`node1`）公信 CA 不签 ✗；
//   - 通配符必须走 DNS-01 ✗（HTTP-01 不做通配符校验）。
//
// 以前这里只检查"有没有域名" ✗ → IP 会一路走到 CA 才报一个难懂的错误（还消耗失败配额）。
func ValidateACMEDomains(domains []string, challengeType string) error {
	if len(domains) == 0 {
		return errors.New("at least one domain required")
	}
	for _, d := range domains {
		name := strings.TrimSpace(d)
		if name == "" {
			return errors.New("empty domain in request")
		}
		if ip := net.ParseIP(name); ip != nil {
			if !ipUsableForPublicCA(ip) {
				return fmt.Errorf("IP %s 无法由公信 CA 签发：它是私网/保留地址，CA 不可能从公网连到它做验证 ✗。"+
					"可行方案：① 用**面板内置 CA** 签（适合内部互信）；② 改用**公网 IP**（LE 自 2026-01-15 起支持 IP 证书，"+
					"但必须是短时证书）；③ 改用域名 + DNS-01", name)
			}
			continue // 公网 IP → 放行 ✓
		}
		host := strings.TrimPrefix(name, "*.")
		if !strings.Contains(host, ".") {
			return fmt.Errorf("ACME 不能为单标签名字（%s）签发证书：公信 CA 要求可验证的公开域名；"+
				"内部互信请改用**面板内置 CA**", name)
		}
		if strings.HasPrefix(name, "*.") && challengeType != "" && challengeType != "dns-01" {
			return fmt.Errorf("通配符证书（%s）必须使用 dns-01 挑战（HTTP-01 不支持通配符）", name)
		}
	}
	return nil
}

// normalizeIdentifiers 归一证书 SAN 列表：去空白、去空项、按小写去重；
// 顺序保持不变（主域名仍在第一位，落盘目录以它为准 ✓）。
// DNS 名称大小写不敏感，IPv6 字面量小写同样可解析 ✓ ——
// 归一后"重新签发"才能稳定命中同一条记录、写回同一个目录 ✓。
func normalizeIdentifiers(names []string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, raw := range names {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// IssueACME issues a new certificate via ACME.
func (s *Service) IssueACME(ctx context.Context, input IssueACMEInput) (*entity.Certificate, error) {
	// 标识符先归一（去空白/去重/域名小写）✓：
	// 证书身份 = (域名, 密钥类型) ✓，域名大小写不敏感 ✓ ——
	// 不归一的话 `Example.com` 与 `example.com` 会变成两条记录 ✗，
	// 而且落盘目录也会分叉 ✗（certs/Example.com 与 certs/example.com ✓）。
	input.Domains = normalizeIdentifiers(input.Domains)

	// 同一张证书（域名 + 密钥类型 ✓，与库里的身份口径一致 ✓）不允许两个签发并发 ✓
	//（并发签发会各自写同一份文件 + 各自落库 ✗）。
	firstDomain := ""
	if len(input.Domains) > 0 {
		firstDomain = strings.ToLower(strings.TrimSpace(input.Domains[0]))
	}
	if done, ok := s.beginCertOp("issue:" + firstDomain + ":" + cert.NormalizeKeyType(input.KeyType)); ok {
		defer done()
	} else {
		return nil, ErrCertOpInProgress
	}

	// 同一节点（面板本机）的签发/续期统一排队：一张跑完再下一张 ✓，
	// 避免并发抢 80 端口/临时 web 配置/ACME 账号与 EAB ✓。
	// 排队在 detached 上下文之前，等待不吃 15 分钟超时预算 ✓。
	localNodeQueueMu.Lock()
	defer localNodeQueueMu.Unlock()

	// ⚠ 同一组标识符（**不分密钥类型** ✓）必须串行 ✗：
	// 并发的 newOrder 会被 CA 去重成同一个订单 → 后 finalize 的那张必然
	// `orderNotReady :: Order's status ("valid")` ✗（见 identifierLocks 注释 ✓）。
	// 排队而不是拒绝 ✓：用户要的是 ECC + RSA 两张都签出来 ✓。
	releaseIDLock := lockIdentifiers(input.Domains)
	defer releaseIDLock()

	// ⚠ 顺序很重要 ✓：**拿到排队锁之后**才换成"不受断开影响"的上下文 ✓ ——
	// 否则排队等待的时间会吃掉 15 分钟的超时预算 ✗（见 detachedCertOpContext ✓）。
	// 证书一旦签出来就必须落库 ✓，否则又是一份"有文件、库里没有"的孤儿 ✗。
	ctx, cancel := detachedCertOpContext(ctx)
	defer cancel()

	// 挑战方式**先归一化** ✓：空 = http-01（历史默认 ✓）→ 校验/下发/落库都用同一个值 ✓，
	// 免得出现"库里记空、实际走 http-01"这种对不上的状态 ✓（续期要靠它还原 ✓）。
	challengeType := NormalizeChallengeType(input.ChallengeType)

	// 提前拦掉注定失败的输入（IP / 单标签名 / 通配符+HTTP-01），并给出可行路线
	if err := ValidateACMEDomains(input.Domains, challengeType); err != nil {
		return nil, err
	}

	// For HTTP-01 challenges, check port 80 status
	if challengeType == string(cert.ChallengeHTTP01) {
		if err := s.checkPort80ForHTTP01(); err != nil {
			return nil, err
		}
	}

	caProvider := input.CAProvider
	if caProvider == "" {
		caProvider = s.caProvider
	}

	// 密钥规格**提前**校验 ✓：上限按 CA 区分 ✗ —— ZeroSSL 支持 RSA 8192 ✓，
	// LE / Google 只到 4096 ✓。放在 CA 解析之后才判得准 ✓，且仍在下发/开跑之前 ✓。
	if err := cert.ValidateKeySpecForCA(caProvider, input.KeyType, input.KeyBits); err != nil {
		return nil, err
	}

	acme := s.getACMEClient(caProvider, input.Email)

	// **IP 证书必须用 shortlived profile** ✓（LE 策略：IP 证书只能是短时证书、约 6 天）。
	// 用户没显式传就自动补上；同时提示有效期很短、必须能自动续 ✓。
	profile := strings.TrimSpace(input.Profile)
	if profile == "" {
		profile = DefaultProfileFor(input.Domains)
	}
	if profile != "" {
		log.Printf("[cert] IP 证书申请 %s → 使用 profile=shortlived（LE 的 IP 证书有效期约 6 天，务必自动续期）",
			input.Domains[0])
	}

	result, err := acme.Issue(ctx, cert.IssueOptions{
		Domains:       input.Domains,
		ChallengeType: cert.ChallengeType(challengeType),
		DNSProvider:   input.DNSProvider,
		EAB:           input.EAB,
		Profile:       profile,
		// ✅ 根因修复 ✓：用户选的密钥类型（ecc/rsa + 位数）真正传下去 ✗→✓
		KeyType: cert.NormalizeKeyType(input.KeyType),
		KeyBits: input.KeyBits,
	})
	if err != nil {
		return nil, err
	}

	issuerName := string(caProvider)
	if issuerName == "" {
		issuerName = "lets_encrypt"
	}

	// ⚠ 这里原本只填了 Domain/Issuer/路径 ✗ → Name/Domains/KeyType/KeyBits 全是空 ✗
	// → 证书列表里"名字空白、域名空白、密钥类型空白" ✗（真机签发后一眼就能看到 ✗）。
	// 这些都能从**刚签出来的证书本身**解析出来 ✓（和上传路径同一套解析 ✓）。
	certRefPath := filepath.Join(s.dataDir, result.CertPath)
	keyRefPath := filepath.Join(s.dataDir, result.KeyPath)
	sansJSON := parseCertDomains(certRefPath)
	keyType, keyBits, _ := detectKeyType(keyRefPath)

	certRecord := &entity.Certificate{
		Name:         input.Domains[0],
		Domain:       input.Domains[0],
		Domains:      sansJSON,
		Issuer:       issuerName,
		ProviderType: "acme",
		KeyType:      keyType,
		KeyBits:      keyBits,
		// ✅ 把"创建时的选择"记下来 ✓：续期就按它走 ✓（前端续期不带任何参数 ✓，
		// 全靠这两个字段还原 ✓，真机 bug 的根因 ✓）。
		ChallengeType: challengeType,
		DNSChannelID:  input.DNSChannelID,
		CertPath:      result.CertPath,
		KeyPath:       result.KeyPath,
		FullchainPath: result.FullchainPath,
		CertContent:   result.CertContent,
		KeyContent:    result.KeyContent,
		Status:        "active",
		AutoRenew:     1,
		ExpiresAt:     result.ExpiresAt,
	}

	// If a certificate for the same domain already exists, update it in place
	// rather than creating a duplicate record. The file paths are the same
	// (certs/<domain>/cert.pem), so all existing config references remain valid.
	now := time.Now()
	// ✅ 身份是 (域名, 密钥类型) ✓：同域再签 RSA 时**新建**一条 ✓ 而不是改写 ECC 那条 ✗
	//
	// ⚠ "重新签发覆盖旧证书"必须真的覆盖 ✗：
	//   - 域名大小写不同（`Example.com` vs `example.com`）以前查不到 → 多出一条重复记录 ✗；
	//   - 老版本落库的记录 `key_type` 为空 ✗ → 也查不到 → 又多一条 ✗。
	// 现在：查不到精确匹配时，退一步找**同域名且 key_type 为空**的历史记录**就地升级** ✓。
	existing, findErr := s.repo.GetByDomainAndKeyType(ctx, input.Domains[0], keyType)
	if findErr != nil {
		if rows, rerr := s.repo.ListByDomain(ctx, input.Domains[0]); rerr == nil {
			for i := range rows {
				if strings.TrimSpace(rows[i].KeyType) == "" {
					existing, findErr = &rows[i], nil
					break
				}
			}
		}
	}
	if findErr == nil {
		// 续期/重签也把元数据补齐 ✓（名字为空时补上 ✓，已有的名字不覆盖 ✓）
		if strings.TrimSpace(existing.Name) == "" {
			existing.Name = input.Domains[0]
		}
		// 域名统一成归一后的小写形式 ✓（否则大小写一变就又是"另一张证书" ✗）
		existing.Domain = input.Domains[0]
		existing.Domains = sansJSON
		existing.KeyType = keyType
		existing.KeyBits = keyBits
		// 重签/补签也要把"本次的选择"更新掉 ✓（与库里的旧值不一致时以本次为准 ✓）
		existing.ChallengeType = challengeType
		existing.DNSChannelID = input.DNSChannelID
		existing.Issuer = issuerName
		existing.ProviderType = "acme"
		existing.CertPath = result.CertPath
		existing.KeyPath = result.KeyPath
		existing.FullchainPath = result.FullchainPath
		existing.CertContent = result.CertContent
		existing.KeyContent = result.KeyContent
		existing.Status = "active"
		existing.AutoRenew = 1
		existing.ExpiresAt = result.ExpiresAt
		existing.LastRenewedAt = &now
		if err := s.repo.Update(ctx, existing); err != nil {
			return nil, err
		}
		return existing, nil
	}

	certRecord.LastRenewedAt = &now
	if err := s.repo.Create(ctx, certRecord); err != nil {
		return nil, err
	}

	return certRecord, nil
}

// RenewPanelCertificate 供"面板本机证书"的自动续期调用 ✓：
// 等价于管理员点一次续期 —— 挑战方式 / CA / 密钥规格全部沿用库里记录（见 RenewACME 的决议口径 ✓）。
//
// 为什么要单独一个方法 ✗：自动续期器（runtime/agent）只认识 node 侧下发能力 ✗；
// 面板本机签的证书（issuer_node_id<=0、未绑远程节点 ✓）只能在这里原地续 ✓。
func (s *Service) RenewPanelCertificate(ctx context.Context, certID int64) error {
	if certID <= 0 {
		return fmt.Errorf("invalid certificate id %d", certID)
	}
	_, err := s.RenewACME(ctx, certID, RenewACMEInput{})
	return err
}

// RenewACMEInput 描述一次续期请求 ✓。
//
// 决议口径（用户口径 ✓）：**创建时选了什么，续期就用什么** ✓。
// 所以这里每个字段都**可以留空** ✓ —— 留空 = "沿用签发时落库的选择" ✓，
// 只有显式传值才算覆盖 ✓（前端续期按钮不带任何参数 ✓ → 完全按库里的选择续 ✓）。
type RenewACMEInput struct {
	ChallengeType string
	DNSChannelID  int64
	DNSProvider   *cert.DNSProviderConfig
	// Email 是本次续期使用的 ACME 账号邮箱 ✓（留空 = 服务级默认 ✓）；
	// 走到"需要首次注册"时它是必需的 ✗（Google 会拒无联系邮箱的账号 ✓）。
	Email string
	// EAB 只在**首次注册**时用得上 ✓（Google / ZeroSSL 注册强制要求 ✓）。
	EAB *cert.EABConfig
}

// RenewACME renews a certificate via ACME.
//
// 关键口径（本次修复 ✓）：**创建时选什么，续期就用什么** ✓
//   - 挑战方式：请求显式给 ✓ > 签发时落库的 challenge_type ✓ > 兜底（含通配符 → dns-01 ✓，其余 → http-01 ✓）；
//   - DNS 凭据：请求显式给 ✓ > 落库的 dns_channel_id（**服务自己现场解析** ✓）；
//   - CA / profile / 密钥类型：按库里记录与现有私钥还原 ✓；
//   - ✗ **绝不静默降级**：dns-01 拿不到凭据就明确报错 ✓，不再偷偷换成 http-01 ✗。
func (s *Service) RenewACME(ctx context.Context, id int64, in RenewACMEInput) (*entity.Certificate, error) {
	// 同一张证书不允许两个续期并发 ✓（否则两边都写文件、都 Update 同一行 ✗）。
	if done, ok := s.beginCertOp(fmt.Sprintf("renew:%d", id)); ok {
		defer done()
	} else {
		return nil, ErrCertOpInProgress
	}

	// 与 IssueACME 共用同一把本机队列锁：面板本机同一时间只允许一个 ACME 操作 ✓。
	localNodeQueueMu.Lock()
	defer localNodeQueueMu.Unlock()

	certRecord, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	// 历史脏数据不能继续送 CA；上限按**签发时的 CA** 判定 ✓
	//（ZeroSSL 的 rsa/8192 合法 ✓，LE 的才拦 ✗）。
	if kerr := cert.ValidateKeySpecForCA(cert.NormalizeCAProvider(certRecord.Issuer), certRecord.KeyType, certRecord.KeyBits); kerr != nil {
		return nil, fmt.Errorf("证书 %d 的密钥规格不受支持：%w；请改用支持的规格重新签发", id, kerr)
	}

	// 标识符（含 SAN ✓）：必须按**同一组名字**续 ✓，主域名排第一位 ✓
	//（落盘目录以 domains[0] 为准 ✓，顺序变了就会写到别的目录去 ✗）。
	identifiers := primaryFirst(certRecord.Domain, certIdentifiersFromJSON(certRecord.Domains))

	// ⚠ 与签发共用同一把"标识符集合"锁 ✓：同域的 ECC / RSA 两张证书如果同时续期，
	// 一样会撞上 CA 的"同组标识符订单去重"→ 后 finalize 的报
	// `orderNotReady :: Order's status ("valid")` ✗（见 identifierLocks ✓）。
	releaseIDLock := lockIdentifiers(identifiers)
	defer releaseIDLock()

	// ⚠ 与 IssueACME 同一口径 ✓：**拿到排队锁之后**才换成"不受断开影响"的上下文 ✓
	// （排队时间不吃 15 分钟超时预算 ✗），一旦开跑就保证跑完并落库 ✓。
	ctx, cancel := detachedCertOpContext(ctx)
	defer cancel()

	// ① 挑战方式：显式 > 落库 > 兜底
	challengeType := ""
	switch {
	case strings.TrimSpace(in.ChallengeType) != "":
		challengeType = NormalizeChallengeType(in.ChallengeType)
	case strings.TrimSpace(certRecord.ChallengeType) != "":
		challengeType = NormalizeChallengeType(certRecord.ChallengeType)
	default:
		// 历史数据（这两个字段上线前签的证书 ✓）没有记录 ✗ → 只能按证书内容兜底 ✓：
		// 含通配符 → 只能是 dns-01 ✓；其余按历史行为 http-01 ✓。
		challengeType = string(cert.ChallengeHTTP01)
		if hasWildcardIdentifier(identifiers) {
			challengeType = string(cert.ChallengeDNS01)
		}
		log.Printf("[cert] renew %d: 库里没有挑战方式记录（历史数据）→ 按证书内容兜底为 %s", id, challengeType)
	}

	// ② DNS 凭据：显式 > 落库的通道 ID（现场解析 ✓，全程不打印凭据 ✓）
	dnsProvider := in.DNSProvider
	channelID := in.DNSChannelID
	if channelID <= 0 {
		channelID = certRecord.DNSChannelID
	}
	if dnsProvider == nil && channelID > 0 {
		if s.dnsResolver == nil {
			return nil, fmt.Errorf("DNS 通道解析器未注入，无法还原 dns-01 凭据（dns_channel_id=%d）", channelID)
		}
		cfg, derr := s.dnsResolver.ResolveDNSChannel(ctx, channelID)
		if derr != nil {
			return nil, fmt.Errorf("解析 DNS 通道 %d 失败: %w", channelID, derr)
		}
		dnsProvider = cfg
	}

	// ③ ✗ 绝不静默降级：创建时选了 dns-01，续期就必须走 dns-01 ✓
	if challengeType == string(cert.ChallengeDNS01) && dnsProvider == nil {
		return nil, fmt.Errorf("这张证书是按 dns-01 签发/记录的，但拿不到 DNS 通道凭据（dns_channel_id=%d）—— "+
			"请在续期时指定 dns_channel_id，或先补上对应 DNS 通道；为避免偷偷换成 http-01，本次续期已终止", channelID)
	}

	// CA 与创建时一致 ✓（issuer 里存的就是当时的 CA ✓）
	caProvider := cert.CAProvider(certRecord.Issuer)
	acme := s.getACMEClient(caProvider, in.Email)

	result, err := acme.Renew(ctx, cert.RenewOptions{
		Domains: identifiers,
		// ⚠ 库里存的是**相对路径** ✗ → 必须拼上 dataDir ✓ ——
		// 否则能不能读到文件取决于进程 CWD ✓（面板恰好总在 /opt/corefusion 跑 ✓，属于侥幸 ✓）。
		CertPath:      filepath.Join(s.dataDir, certRecord.CertPath),
		KeyPath:       filepath.Join(s.dataDir, certRecord.KeyPath),
		ChallengeType: cert.ChallengeType(challengeType),
		// profile 按标识符重算 ✓（IP 证书 = shortlived ✓，与创建时同一套规则 ✓）
		Profile:     DefaultProfileFor(identifiers),
		EAB:         in.EAB,
		DNSProvider: dnsProvider,
	})
	if err != nil {
		return nil, err
	}

	now := time.Now()
	certRecord.CertPath = result.CertPath
	certRecord.KeyPath = result.KeyPath
	certRecord.FullchainPath = result.FullchainPath
	certRecord.CertContent = result.CertContent
	certRecord.KeyContent = result.KeyContent
	certRecord.ExpiresAt = result.ExpiresAt
	certRecord.LastRenewedAt = &now
	// 把**本次实际使用的选择**写回去 ✓：下次续期继续沿用 ✓，顺带把历史数据补全 ✓。
	certRecord.ChallengeType = challengeType
	if channelID > 0 {
		certRecord.DNSChannelID = channelID
	}

	if err := s.repo.Update(ctx, certRecord); err != nil {
		return nil, err
	}
	// 重签联动：把内嵌了该证书 PEM 的入站/端点配置同步为新内容（内容模式）。
	s.fireRenewedHook(ctx, certRecord.ID, certRecord)

	log.Printf("[cert] renewed cert %d (%s): ca=%s challenge=%s dns_channel=%d identifiers=%v",
		certRecord.ID, certRecord.Domain, caProvider, challengeType, certRecord.DNSChannelID, identifiers)

	return certRecord, nil
}

// NormalizeChallengeType 归一化挑战方式 ✓：`dns-01` 认几种写法 ✓，
// 其余（含空 ✓）一律按 `http-01` ✓ —— 与"挑战方式为空时默认 http-01"的历史行为一致 ✓。
func NormalizeChallengeType(ch string) string {
	switch strings.ToLower(strings.TrimSpace(ch)) {
	case "dns-01", "dns01", "dns":
		return string(cert.ChallengeDNS01)
	default:
		return string(cert.ChallengeHTTP01)
	}
}

// certIdentifiersFromJSON 把库里 `certificates.domains`（标准 JSON 数组 ✓）解析成标识符列表 ✓。
// 解析不出来（空串 / `[]` / 脏数据 ✓）→ 返回空列表 ✓，由调用方退回主域名 ✓。
// ⚠ 与 `certSANIdentifiers(cert *x509.Certificate)`（从证书里解析 ✓）是两回事，别混用 ✗。
func certIdentifiersFromJSON(domains string) []string {
	if strings.TrimSpace(domains) == "" {
		return nil
	}
	var arr []string
	if err := json.Unmarshal([]byte(domains), &arr); err != nil {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, d := range arr {
		if d = strings.TrimSpace(d); d != "" {
			out = append(out, d)
		}
	}
	return out
}

// primaryFirst 把主域名放到第一位 ✓（去重、忽略空值 ✓）。
//
// ⚠ 顺序为什么重要 ✗：续期落盘路径以 `domains[0]` 为准 ✓（`certs/<domains[0]>/…` ✓），
// 顺序变了就会写到另一个目录 ✗ → 原路径上的证书不会被更新 ✗（等于"续了但没生效" ✓）。
func primaryFirst(primary string, identifiers []string) []string {
	primary = strings.TrimSpace(primary)
	out := make([]string, 0, len(identifiers)+1)
	seen := make(map[string]bool, len(identifiers)+1)
	if primary != "" {
		out = append(out, primary)
		seen[primary] = true
	}
	for _, id := range identifiers {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		out = append(out, id)
		seen[id] = true
	}
	return out
}

// hasWildcardIdentifier 判断标识符里是否含通配符 ✓（含 → 只可能走 dns-01 ✓）。
func hasWildcardIdentifier(identifiers []string) bool {
	for _, id := range identifiers {
		if strings.HasPrefix(strings.TrimSpace(id), "*.") {
			return true
		}
	}
	return false
}

// DetectPublicIP detects the public IPv4 and IPv6 addresses of the server.
//
// ⚠ 必须是**本机直连**探测 ✓（见 netutil.DetectPublicIPDirect ✓）：
// 本机公网 IP 证书的 SAN 只能写本机真实出口地址 ✗→✓；
// 一旦经管理员配置的出网代理，回显到的是**代理的出口 IP** ✗（真机踩到过）。
func (s *Service) DetectPublicIP() (ipv4, ipv6 string, err error) {
	return netutil.DetectPublicIPDirect(context.Background(), 8*time.Second)
}

// CheckPortInUse checks if a port is in use and returns the process info.
func (s *Service) CheckPortInUse(port string) (bool, string) {
	// Try to listen on the port
	addr := ":" + port
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Port is in use, try to find the process
		return true, findProcessByPort(port)
	}
	ln.Close()
	return false, ""
}

// findProcessByPort finds the process using a specific port.
func findProcessByPort(port string) string {
	// Use lsof to find the process
	cmd := exec.Command("lsof", "-i", ":"+port, "-t")
	out, err := cmd.Output()
	if err != nil {
		return "unknown process"
	}
	pid := strings.TrimSpace(string(out))
	if pid == "" {
		return "unknown process"
	}
	// Get process name
	cmd2 := exec.Command("ps", "-p", pid, "-o", "comm=")
	out2, err := cmd2.Output()
	if err != nil {
		return "PID " + pid
	}
	return strings.TrimSpace(string(out2)) + " (PID " + pid + ")"
}

// SyncCertsToDisk writes all cert content from DB to disk files.
// Called on startup to ensure disk files match DB state.
func (s *Service) SyncCertsToDisk(ctx context.Context) error {
	certs, _, err := s.repo.List(ctx, 1000, 0)
	if err != nil {
		return err
	}
	count, backfilled := 0, 0
	for _, c := range certs {
		if c.CertContent == "" || c.KeyContent == "" {
			continue
		}
		// 安全审计 v6 H-5：启动时会把库里所有证书重新落盘，路径必须拒绝 `..`。
		if err := validateCertFilePath("cert_path", c.CertPath); err != nil {
			log.Printf("Sync cert %s: %v", c.Domain, err)
			continue
		}
		if err := validateCertFilePath("key_path", c.KeyPath); err != nil {
			log.Printf("Sync key %s: %v", c.Domain, err)
			continue
		}
		if err := validateCertFilePath("fullchain_path", c.FullchainPath); err != nil {
			log.Printf("Sync fullchain %s: %v", c.Domain, err)
			continue
		}
		certPath := c.CertPath
		keyPath := c.KeyPath
		// Resolve relative paths
		if !filepath.IsAbs(certPath) {
			certPath = filepath.Join(s.dataDir, certPath)
		}
		if !filepath.IsAbs(keyPath) {
			keyPath = filepath.Join(s.dataDir, keyPath)
		}
		// Create directory
		os.MkdirAll(filepath.Dir(certPath), 0750)
		// Write files —— 权限与其它落盘路径（ACME 签发 / 手动上传）保持一致 ✓：
		// 证书 0640（可被非 root 的服务读 ✓）、私钥 0600 ✓（以前证书也写成 0600 ✗）。
		if err := os.WriteFile(certPath, []byte(c.CertContent), 0640); err != nil {
			log.Printf("Sync cert %s: %v", c.Domain, err)
			continue
		}
		if err := os.WriteFile(keyPath, []byte(c.KeyContent), 0600); err != nil {
			log.Printf("Sync key %s: %v", c.Domain, err)
			continue
		}
		// ── 回填 fullchain.pem ✓ ──────────────────────────────────────────────
		// 历史上传路径只写 cert.pem/key.pem ✗ → 依赖 fullchain 的
		// `ssl_trusted_certificate`（nginx）会指向**不存在的文件** ✗ → 配置加载失败 ✗。
		// 这里按"与 cert.pem 同目录的 fullchain.pem"补齐 ✓（与 nginx 的 trustChainRel
		// 推导一致 ✓），内容用库里的权威副本 ✓（面板签发的 cert 本身就是"叶 + 中间链" ✓）。
		// 幂等 ✓：内容一致时覆盖写不影响 TLS ✓；库里 fullchain_path 为空的历史行顺带补上 ✓。
		chainRel := strings.TrimSpace(c.FullchainPath)
		if chainRel == "" {
			chainRel = filepath.Join(filepath.Dir(c.CertPath), "fullchain.pem")
			if !filepath.IsAbs(c.CertPath) {
				chainRel = filepath.ToSlash(chainRel)
			}
		}
		chainPath := chainRel
		if !filepath.IsAbs(chainPath) {
			chainPath = filepath.Join(s.dataDir, chainPath)
		}
		if err := os.WriteFile(chainPath, []byte(c.CertContent), 0640); err != nil {
			log.Printf("Sync fullchain %s: %v", c.Domain, err)
		} else {
			backfilled++
			if strings.TrimSpace(c.FullchainPath) == "" {
				c.FullchainPath = chainRel
				if uerr := s.repo.Update(ctx, &c); uerr != nil {
					log.Printf("Sync fullchain path %s: %v", c.Domain, uerr)
				}
			}
		}
		count++
	}
	if count > 0 {
		log.Printf("Synced %d certificates from database to disk (%d with fullchain)", count, backfilled)
	}
	return nil
}
