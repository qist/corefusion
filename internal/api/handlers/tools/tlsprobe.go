package tools

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"net"
	"time"

	"github.com/gin-gonic/gin"

	"corefusion/internal/api/response"
)

// tlsProbeTimeout 是对目标发起 TLS 握手的总超时。
const tlsProbeTimeout = 10 * time.Second

// Handler 提供 TLS 对端证书探测等工具型端点（无状态，不依赖仓储）。
type Handler struct{}

func New() *Handler { return &Handler{} }

type tlsProbeCertInfo struct {
	// SHA256Hex 为 hex 编码的 SHA256(DER)，即 xray ≥ 26.1 pinnedPeerCertSha256 所需格式。
	SHA256Hex string `json:"sha256Hex"`
	// SHA256Base64 为 base64(std) 编码的 SHA256(DER)，即旧版 xray 数组与
	// sing-box certificate_sha256 所需格式。
	SHA256Base64 string `json:"sha256Base64"`
	Subject      string `json:"subject"`
	IsCA         bool   `json:"isCA"`
}

// ProbeCertHash handles POST /api/v1/tools/tls-cert-hash.
// 由面板侧直连目标完成一次 TLS 握手，返回对端呈现证书链的指纹（叶子在前），
// 供 pinnedPeerCertSha256（xray）与 certificate_sha256 / certificate_public_key_sha256
// （sing-box）一键生成，免去登机执行 xray tls hash / xray tls ping。
func (h *Handler) ProbeCertHash(c *gin.Context) {
	var req struct {
		Address string `json:"address"`
		Port    string `json:"port"`
		SNI     string `json:"sni"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Address == "" {
		response.BadRequest(c, "INVALID_PARAMS", "address is required")
		return
	}
	port := req.Port
	if port == "" {
		port = "443"
	}

	sni := req.SNI
	if sni == "" {
		sni = req.Address
	}
	// 仅做指纹采集，不校验证书链（校验由 pinned 值本身承担），因此跳过系统根验证；
	// 采集到的 DER 指纹正是后续连接时固定校验的依据。
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: tlsProbeTimeout}, "tcp", net.JoinHostPort(req.Address, port), &tls.Config{
		InsecureSkipVerify: true,
		ServerName:         sni,
		MinVersion:         tls.VersionTLS12,
	})
	if err != nil {
		response.BadRequest(c, "PROBE_FAILED", err.Error())
		return
	}
	defer conn.Close()

	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		response.BadRequest(c, "NO_CERT", "server presented no certificate")
		return
	}

	chain := make([]tlsProbeCertInfo, 0, len(certs))
	for _, cert := range certs {
		sum := sha256.Sum256(cert.Raw)
		chain = append(chain, tlsProbeCertInfo{
			SHA256Hex:    hex.EncodeToString(sum[:]),
			SHA256Base64: base64.StdEncoding.EncodeToString(sum[:]),
			Subject:      cert.Subject.String(),
			IsCA:         cert.IsCA,
		})
	}

	leaf := certs[0]
	pkDER, err := x509.MarshalPKIXPublicKey(leaf.PublicKey)
	if err != nil {
		response.InternalError(c, "PUBKEY_FAILED", err.Error())
		return
	}
	pkSum := sha256.Sum256(pkDER)
	resp := map[string]any{
		"chain": chain,
		"leafPubkeySha256Base64": base64.StdEncoding.EncodeToString(pkSum[:]),
		"leafPubkeySha256Hex":    hex.EncodeToString(pkSum[:]),
		"sni":                    sni,
	}
	response.OK(c, resp)
}
