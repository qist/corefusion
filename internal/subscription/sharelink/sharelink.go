package sharelink

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/rand"
	"net/url"
	"strconv"
	"strings"

	"corefusion/internal/domain"
	realityutil "corefusion/internal/reality"
)

// Node holds parsed inbound info for share link generation.
type Node struct {
	Tag            string
	Protocol       string
	Host           string
	Port           int
	Settings       map[string]interface{}
	StreamSettings map[string]interface{}
	FinalMask      map[string]interface{}
}

// Generate generates a share link for the given node (mirrors frontend generateShareLink).
func Generate(node Node) string {
	switch node.Protocol {
	case "vless":
		return generateVlessLink(node)
	case "vmess":
		return generateVmessLink(node)
	case "trojan":
		return generateTrojanLink(node)
	case "hysteria", "hysteria2":
		return generateHysteriaLink(node)
	case "shadowsocks", "shadowsocks2022", "ss":
		return generateShadowsocksLink(node)
	case "tuic":
		return generateTuicLink(node)
	case "http":
		return generateAuthLink("http://", node)
	case "socks", "socks5", "mixed":
		// sing-box 的 mixed = socks + http 同端口，分享用 socks:// 客户端可识别
		return generateAuthLink("socks://", node)
	case "anytls":
		return generateAnyTLSLink(node)
	}
	return ""
}

// --- AnyTLS ---
// anytls 有**官方 URI 规范**（https://github.com/anytls/anytls-go/blob/main/docs/uri_scheme.md）：
//
//	anytls://[auth@]hostname[:port]/?[key=value]...
//
// 官方只定义 sni / insecure 两个参数，并声明"第三方实现可加扩展参数，但不保证被理解"。
// 这里在官方参数之外补 alpn / fp（面板扩展）：mihomo 的 anytls 出站认这两个字段，
// 不认的实现会忽略，不影响连接。Shadowrocket 可直接导入该链接。
func generateAnyTLSLink(n Node) string {
	ss := n.StreamSettings
	clients := getClients(n.Settings)
	password := getClientField(clients, "password")
	if password == "" {
		password = getString(n.Settings, "password", "")
	}

	params := url.Values{}
	tls := getMap(ss, "tlsSettings")
	if sni := getString(tls, "serverName", ""); sni != "" {
		params.Set("sni", sni)
	}
	if insecure, ok := tls["allowInsecure"].(bool); ok && insecure {
		params.Set("insecure", "1")
	}
	if fp := getFingerprint(tls); fp != "" {
		params.Set("fp", fp)
	}
	if alpn := getStringSlice(tls, "alpn"); len(alpn) > 0 {
		params.Set("alpn", strings.Join(alpn, ","))
	}
	// ECH：anytls 走 TLS，ech= 与 vless/trojan 同口径（公开配置，只填了
	// echServerKeys 的入站从密钥推导）。
	echList := getString(tls, "echConfigList", "")
	if echList == "" {
		echList = ECHConfigListB64(getString(tls, "echServerKeys", ""))
	}
	if echList != "" {
		params.Set("ech", echList)
	}

	// 规范里 host 与查询串之间带一个 '/'：anytls://letmein@example.com/?sni=...
	return fmt.Sprintf("anytls://%s@%s:%d/?%s#%s",
		encodeValue(password), formatHost(n.Host), n.Port, encodeParams(params), url.PathEscape(n.Tag))
}

// --- VLESS ---
func generateVlessLink(n Node) string {
	ss := n.StreamSettings
	clients := getClients(n.Settings)
	uuid := getClientField(clients, "id")
	flow := getClientField(clients, "flow")
	// xray 会把入站级 settings.flow 填给 flow 为空的用户（vision 的"默认流控"）。
	// 只读 clients[0].flow 会生成不带 flow 的链接 → 服务端以 client flow is empty
	// 拒绝，表现为"节点连不上"。用户显式 flow 优先，空则继承入站级。
	if flow == "" {
		flow = getString(n.Settings, "flow", "")
	}
	encryption := getString(n.Settings, "encryption", "none")
	network := streamNetwork(ss, "raw")
	security := getString(ss, "security", "none")

	params := url.Values{}
	params.Set("type", linkTransport(network))
	params.Set("encryption", encryption)

	setNetworkParams(params, ss, network, linkHostFallback(ss, n.Host))
	setSecurityParams(params, ss, security)
	// vision 只在裸 TCP/raw 下合法（ws/grpc/xhttp/kcp 上带 flow，客户端会硬失败或数据不通）。
	// 这里不引 formatter（会循环依赖），就地做同样的收敛。
	if network != "" && !strings.EqualFold(network, "tcp") && !strings.EqualFold(network, "raw") {
		flow = ""
	}
	if flow != "" {
		params.Set("flow", flow)
	}
	setFinalMaskParams(params, n.FinalMask)

	return fmt.Sprintf("vless://%s@%s:%d?%s#%s",
		uuid, formatHost(n.Host), n.Port, encodeParams(params), url.PathEscape(n.Tag))
}

// --- VMess ---
func generateVmessLink(n Node) string {
	ss := n.StreamSettings
	clients := getClients(n.Settings)
	network := streamNetwork(ss, "raw")
	security := getString(ss, "security", "none")

	// aid / scy 必须跟随用户条目：xray 的 vmess 用户本来就带 alterId 与 security
	//（alterId>0 的旧节点、security=aes-128-gcm 的节点），写死 0/auto 会让客户端
	// 用错加密方式/ID 长度，表现为「能连上但立刻断开」。
	alterID := getClientIntField(clients, "alterId", 0)
	scy := getClientField(clients, "security")
	if scy == "" {
		scy = "auto"
	}

	obj := map[string]interface{}{
		"v":    "2",
		"ps":   n.Tag,
		"add":  n.Host,
		"port": n.Port,
		"id":   getClientField(clients, "id"),
		"aid":  alterID,
		"scy":  scy,
		"net":  linkTransport(network),
		"type": "none",
		"host": "",
		"path": "",
		"tls":  "",
		"sni":  "",
		"alpn": "",
		"fp":   "",
	}

	// Network-specific
	switch network {
	case "tcp", "raw":
		tcp := getMap(ss, "rawSettings")
		if tcp == nil {
			tcp = getMap(ss, "tcpSettings")
		}
		if tcp == nil {
			tcp = getMap(ss, "raw")
		}
		// ⚠ 两种形态都要认：前端表单是 `headerType`，xray 配置是 `header.type`
		// （只认前者会让"HTTP 伪装的 vmess 入站"生成成普通 TCP 链接 → mihomo 连不上）
		httpish := getString(tcp, "headerType", "") == "http" ||
			strings.EqualFold(getString(getMap(tcp, "header"), "type", ""), "http")
		if httpish {
			obj["type"] = "http"
			obj["host"] = getHeaderHost(tcp)
			obj["path"] = getTCPPath(tcp)
		}
	case "kcp", "mkcp":
		kcp := getMap(ss, "kcp")
		obj["mtu"] = getInt(kcp, "mtu", 1350)
		obj["tti"] = getInt(kcp, "tti", 50)
		header, seed := getMkcpLegacyHeader(n.FinalMask)
		if header != "" {
			obj["headerType"] = header
		}
		if seed != "" {
			obj["seed"] = seed
		}
	case "ws", "websocket":
		ws := getMap(ss, "wsSettings") // xray 入站形态
		if ws == nil {
			ws = getMap(ss, "ws") // 前端表单形态
		}
		path := getString(ws, "path", "/")
		// Detect early data in path (?ed=2560), keep path as-is.
		// 必须沿用链接里的实际值：以前写死 4096，会把客户端的 ed=2560 改成 4096。
		if idx := strings.Index(path, "?ed="); idx >= 0 {
			edStr := path[idx+4:]
			if ampIdx := strings.Index(edStr, "&"); ampIdx >= 0 {
				edStr = edStr[:ampIdx]
			}
			if n, err := strconv.Atoi(edStr); err == nil && n > 0 {
				obj["max-early-data"] = n
				obj["early-data-header-name"] = "Sec-WebSocket-Protocol"
			}
		}
		if path == "" {
			path = "/"
		}
		obj["path"] = path
		obj["host"] = getWSHost(ws)
	case "grpc":
		grpc := getMap(ss, "grpcSettings")
		if grpc == nil {
			grpc = getMap(ss, "grpc")
		}
		obj["path"] = getString(grpc, "serviceName", "")
		obj["authority"] = getString(grpc, "authority", "")
		if grpcMultiMode(grpc) {
			obj["type"] = "multi"
		}
	case "httpupgrade":
		hu := getMap(ss, "httpupgradeSettings")
		if hu == nil {
			hu = getMap(ss, "httpupgrade")
		}
		obj["path"] = getString(hu, "path", "/")
		obj["host"] = getString(hu, "host", "")
	case "xhttp", "splithttp":
		xhttp := getMap(ss, "xhttpSettings")
		if xhttp == nil {
			xhttp = getMap(ss, "xhttp")
		}
		obj["path"] = getString(xhttp, "path", "/")
		obj["host"] = getString(xhttp, "host", "")
		obj["type"] = getString(xhttp, "mode", "auto")
	}

	// Host / gRPC authority 兜底：入站没写 host 时，客户端会用连接地址当 Host，
	// 走 CDN/反代会被边缘 403。按「TLS SNI → 连接地址」补齐（直连节点即面板域名/IP）。
	if fb := linkHostFallback(ss, n.Host); fb != "" {
		if network == "grpc" {
			if cur, _ := obj["authority"].(string); cur == "" {
				obj["authority"] = fb
			}
		}
		switch network {
		case "ws", "websocket", "httpupgrade", "xhttp", "splithttp", "grpc", "h2", "http":
			if cur, _ := obj["host"].(string); cur == "" {
				obj["host"] = fb
			}
		}
	}

	// TLS
	if security == "tls" {
		tls := getMap(ss, "tlsSettings")
		obj["tls"] = "tls"
		obj["sni"] = getString(tls, "serverName", "")
		obj["alpn"] = strings.Join(getStringSlice(tls, "alpn"), ",")
		obj["fp"] = getFingerprint(tls)
	}

	// FinalMask
	fmData := serializeFinalMask(n.FinalMask)
	if fmData != "" {
		obj["fm"] = fmData
	}

	data, _ := json.Marshal(obj)
	return "vmess://" + base64.StdEncoding.EncodeToString(data)
}

// --- Trojan ---
func generateTrojanLink(n Node) string {
	ss := n.StreamSettings
	clients := getClients(n.Settings)
	password := getClientField(clients, "password")
	network := streamNetwork(ss, "raw")
	security := getString(ss, "security", "tls")

	params := url.Values{}
	params.Set("type", linkTransport(network))

	setNetworkParams(params, ss, network, linkHostFallback(ss, n.Host))
	setSecurityParams(params, ss, security)

	fmData := serializeFinalMask(n.FinalMask)
	if fmData != "" {
		params.Set("fm", fmData)
	}

	return fmt.Sprintf("trojan://%s@%s:%d?%s#%s",
		encodeValue(password), formatHost(n.Host), n.Port, encodeParams(params), url.PathEscape(n.Tag))
}

// --- Hysteria ---
func generateHysteriaLink(n Node) string {
	ss := n.StreamSettings
	clients := getClients(n.Settings)
	auth := getClientField(clients, "auth")
	security := getString(ss, "security", "tls")

	params := url.Values{}

	// TLS params
	if security == "tls" {
		params.Set("security", "tls")
		tls := getMap(ss, "tlsSettings")
		if fp := getFingerprint(tls); fp != "" {
			params.Set("fp", fp)
		}
		if alpn := getStringSlice(tls, "alpn"); len(alpn) > 0 {
			params.Set("alpn", strings.Join(alpn, ","))
		}
		if sni := getString(tls, "serverName", ""); sni != "" {
			params.Set("sni", sni)
		}
		// ECH：mihomo/sing-box 的 hysteria2（QUIC + TLS1.3）支持 tls.ech / ech-opts；
		// 公开配置优先 echConfigList，只填 echServerKeys 的入站从密钥推导。
		echList := getString(tls, "echConfigList", "")
		if echList == "" {
			echList = ECHConfigListB64(getString(tls, "echServerKeys", ""))
		}
		if echList != "" {
			params.Set("ech", echList)
		}
	}

	// Obfs / bbr-profile / insecure：sing-box 侧由 singbox_share 归一化进 hysteriaSettings
	//（sing-box 把混淆放在顶层 obfs 结构体、拥塞控制叫 bbr_profile），xray 侧仍写在 finalmask。
	// 少了它们，服务端开了混淆/指定 BBR 时客户端拿到的链接就是"参数不全"。
	hy := getMap(ss, "hysteriaSettings")
	obfsType := getString(hy, "obfs", "")
	obfsPwd := getString(hy, "obfs_password", "")
	if obfsPwd == "" {
		obfsPwd = getString(hy, "obfsPassword", "")
	}
	// gecko 的包长是独立参数：只写 obfs=gecko 时客户端会用默认 512-1200。
	obfsMin := getInt(hy, "obfs_min_packet_size", 0)
	obfsMax := getInt(hy, "obfs_max_packet_size", 0)
	if obfsMin <= 0 {
		obfsMin = getInt(hy, "obfsMinPacketSize", 0)
	}
	if obfsMax <= 0 {
		obfsMax = getInt(hy, "obfsMaxPacketSize", 0)
	}
	if obfsMin > 0 || obfsMax > 0 {
		if obfsMin <= 0 {
			obfsMin = 512
		}
		if obfsMax <= 0 {
			obfsMax = 1200
		}
		if obfsMin > obfsMax {
			obfsMin, obfsMax = obfsMax, obfsMin
		}
		if obfsMin < 1 {
			obfsMin = 1
		}
		if obfsMax > 1200 {
			obfsMax = 1200
		}
		if obfsMin > obfsMax {
			obfsMin = obfsMax
		}
		if obfsType == "" || strings.EqualFold(obfsType, "salamander") {
			obfsType = "gecko"
		}
	}
	if bbr := getString(hy, "bbr_profile", ""); bbr != "" {
		params.Set("bbr-profile", bbr)
	}
	if insecure, ok := hy["insecure"].(bool); ok && insecure {
		params.Set("insecure", "1")
	}
	// tls.allowInsecure 也是"跳过证书校验"的声明：hy2 的 TLS 在协议内，
	// 面板上勾了它但链接里不带 insecure，客户端会因自签证书直接握手失败。
	if tls := getMap(ss, "tlsSettings"); tls != nil {
		if ins, _ := tls["allowInsecure"].(bool); ins {
			params.Set("insecure", "1")
		}
	}

	if fm := n.FinalMask; fm != nil {
		// xray 口径：salamander 写在 finalmask.udp[] 里。obfs 只在上面没拿到时补，
		// 但 packetSize（gecko 包长）必须始终解析并作为独立链接参数下发。
		if udp, ok := fm["udp"].([]interface{}); ok {
			for _, item := range udp {
				m, ok := item.(map[string]interface{})
				if !ok || m["type"] != "salamander" {
					continue
				}
				st, ok := m["settings"].(map[string]interface{})
				if !ok {
					continue
				}
				if obfsType == "" {
					if pwd, ok := st["password"].(string); ok && pwd != "" {
						obfsType = "salamander"
						obfsPwd = pwd
					}
				} else if obfsPwd == "" {
					if pwd, ok := st["password"].(string); ok && pwd != "" {
						obfsPwd = pwd
					}
				}
				if ps, ok := st["packetSize"].(string); ok && ps != "" {
					if min, max, ok := parsePacketSizeRange(ps); ok {
						obfsMin, obfsMax = min, max
						st["packetSize"] = fmt.Sprintf("%d-%d", min, max)
						// 有包长就是 gecko；mihomo/sing-box 只认 obfs=gecko，
						// 写成 salamander 会忽略包长并按普通 salamander 握手，直接连不上。
						obfsType = "gecko"
					}
				}
			}
		}
		// mport from quicParams.udpHop（sing-box 的 _portHop 由 finalMaskWithPortHop 合成到此）
		if qp, ok := fm["quicParams"].(map[string]interface{}); ok {
			if hop, ok := qp["udpHop"].(map[string]interface{}); ok {
				if ports, ok := hop["ports"].(string); ok && ports != "" {
					params.Set("mport", ports)
				}
			}
		}
		// Full finalmask JSON
		fmData := serializeFinalMask(fm)
		if fmData != "" {
			params.Set("fm", fmData)
		}
	}
	if obfsType != "" && obfsPwd != "" {
		params.Set("obfs", obfsType)
		params.Set("obfs-password", obfsPwd)
	}
	if obfsMin > 0 && obfsMax >= obfsMin {
		params.Set("obfs-min-packet-size", strconv.Itoa(obfsMin))
		params.Set("obfs-max-packet-size", strconv.Itoa(obfsMax))
	}

	// Hysteria specific settings（hy 已在上面取过 hysteriaSettings）
	//
	// ⚠ 参数名必须写 `up` / `down`：mihomo（common/convert/converter.go 的 hysteria2
	// 分支）与 sing-box 客户端只认这两个键，`upmbps`/`downmbps` 会被忽略 →
	// 服务端限了带宽、客户端仍按默认值狂发，看起来"参数不全"。
	// 同时保留旧键，兼容只认 upmbps/downmbps 的第三方客户端（多余参数会被忽略）。
	if upMbps, ok := hy["up_mbps"]; ok {
		if s := fmt.Sprintf("%v", upMbps); s != "" && s != "0" {
			params.Set("up", s)
			params.Set("upmbps", s)
		}
	}
	if downMbps, ok := hy["down_mbps"]; ok {
		if s := fmt.Sprintf("%v", downMbps); s != "" && s != "0" {
			params.Set("down", s)
			params.Set("downmbps", s)
		}
	}

	return fmt.Sprintf("hysteria2://%s@%s:%d?%s#%s",
		encodeValue(auth), formatHost(n.Host), n.Port, encodeParams(params), url.PathEscape(n.Tag))
}

// --- Shadowsocks ---
func generateShadowsocksLink(n Node) string {
	clients := getClients(n.Settings)
	password := getClientField(clients, "password")
	method := getString(n.Settings, "method", "aes-256-gcm")

	if method == "" {
		method = "aes-256-gcm"
	}

	// ss://base64(method:password)@host:port#tag
	// 用标准 scheme "ss"（SIP002）：mihomo 的转换器只认 ss://，发 shadowsocks://
	// 会让 ss 节点在 mihomo / xray 订阅里被静默丢弃。
	auth := base64.StdEncoding.EncodeToString([]byte(method + ":" + password))
	return fmt.Sprintf("ss://%s@%s:%d#%s",
		auth, formatHost(n.Host), n.Port, url.PathEscape(n.Tag))
}

// --- TUIC ---
func generateTuicLink(n Node) string {
	ss := n.StreamSettings
	clients := getClients(n.Settings)

	params := url.Values{}
	uuid := getClientField(clients, "uuid")
	password := getClientField(clients, "password")
	// Also allow settings-level id/password (sing-box tuic uses uuid+password)
	if uuid == "" {
		uuid = getString(n.Settings, "id", "")
	}
	if password == "" {
		password = getString(n.Settings, "password", "")
	}

	userinfo := uuid
	if password != "" {
		userinfo += ":" + password
	}

	// TLS params
	tls := getMap(ss, "tlsSettings")
	if fp := getFingerprint(tls); fp != "" {
		params.Set("fp", fp)
	}
	if alpn := getStringSlice(tls, "alpn"); len(alpn) > 0 {
		params.Set("alpn", strings.Join(alpn, ","))
	} else {
		// TUIC 必须 ALPN=h3（规范要求）；链接里补上，客户端才不会协商失败
		params.Set("alpn", "h3")
	}
	if sni := getString(tls, "serverName", ""); sni != "" {
		params.Set("sni", sni)
	}
	// ECH：tuic（QUIC + TLS1.3）与 hysteria2 同口径。
	echList := getString(tls, "echConfigList", "")
	if echList == "" {
		echList = ECHConfigListB64(getString(tls, "echServerKeys", ""))
	}
	if echList != "" {
		params.Set("ech", echList)
	}

	// sing-box 把 tuic 的拥塞控制 / UDP 中继模式放在**顶层**，由
	// singboxToXrayStreamSettings 归一进 streamSettings.tuicSettings；xray 形态没有这两个字段。
	tuicSettings := getMap(ss, "tuicSettings")
	if cc := getString(tuicSettings, "congestion_control", ""); cc != "" {
		params.Set("congestion_control", cc)
	} else if cc, ok := n.Settings["congestionControl"].(string); ok && cc != "" {
		params.Set("congestion_control", cc)
	} else if cc, ok := n.Settings["congestion_control"].(string); ok && cc != "" {
		params.Set("congestion_control", cc)
	}
	if m := getString(tuicSettings, "udp_relay_mode", ""); m != "" {
		params.Set("udp_relay_mode", m)
	}
	if z, ok := tuicSettings["zero_rtt_handshake"].(bool); ok && z {
		params.Set("zero_rtt_handshake", "1")
	}

	return fmt.Sprintf("tuic://%s@%s:%d?%s#%s",
		encodeValue(userinfo), formatHost(n.Host), n.Port, encodeParams(params), url.PathEscape(n.Tag))
}

// generateAuthLink generates http:// or socks:// userinfo-based share links.
func generateAuthLink(scheme string, n Node) string {
	ss := n.StreamSettings
	clients := getClients(n.Settings)
	username := getClientField(clients, "username")
	password := getClientField(clients, "password")
	if username == "" {
		username = getString(n.Settings, "username", "")
	}
	if password == "" {
		password = getString(n.Settings, "password", "")
	}

	params := url.Values{}
	network := streamNetwork(ss, "")
	if network != "" && network != "tcp" && network != "raw" {
		params.Set("network", network)
	}
	security := getString(ss, "security", "none")
	params.Set("security", security)
	tls := getMap(ss, "tlsSettings")
	if sni := getString(tls, "serverName", ""); sni != "" {
		params.Set("sni", sni)
	}
	setFinalMaskParams(params, n.FinalMask)

	// 用户名 / 密码**分别**转义：此前把 "user:pass" 整体 QueryEscape 会把分隔用的
	// ':' 编成 %3A，很多客户端按第一个 ':' 切分 userinfo → 认证直接失败。
	userinfo := encodeValue(username)
	if password != "" {
		userinfo += ":" + encodeValue(password)
	}

	return fmt.Sprintf("%s%s@%s:%d?%s#%s",
		scheme, userinfo, formatHost(n.Host), n.Port, encodeParams(params), url.PathEscape(n.Tag))
}

// --- helpers ---

// streamNetwork 读取传输方式并兼容 xray 新字段 method（旧字段 network 仍可用）。
func streamNetwork(ss map[string]interface{}, def string) string {
	if v := domain.StreamTransport(ss); v != "" {
		return v
	}
	return def
}

// linkTransport 把内部（xray）传输名转换成**分享链接里的标准写法**：
//   - xray 25 起把 TCP 传输改名为 "raw"（"tcp" 是旧名），但链接里的标准值是 **"tcp"**：
//     并非所有客户端都认识 "raw"（mihomo 的 network 只认 tcp/ws/http/h2/grpc/httpupgrade/xhttp，
//     写成 raw 会被当成未知值）；两种写法在服务端等价，所以统一发 "tcp"。
//   - mKCP 在链接里写作 "kcp"。
//
// 注意：这里只影响**链接里的取值**，读取配置仍需同时支持 raw/tcp（见各 generate*Link 内部）。
func linkTransport(network string) string {
	switch strings.ToLower(strings.TrimSpace(network)) {
	case "", "raw", "tcp":
		return "tcp"
	case "mkcp":
		return "kcp"
	default:
		return strings.ToLower(strings.TrimSpace(network))
	}
}

// encodeParams encodes URL params with %20 for spaces instead of +.
func encodeParams(params url.Values) string {
	s := params.Encode()
	return strings.ReplaceAll(s, "+", "%20")
}

// encodeValue encodes a single value with %20 for spaces instead of +.
func encodeValue(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

func formatHost(host string) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		return "[" + host + "]"
	}
	return host
}

func getClients(settings map[string]interface{}) []interface{} {
	if settings == nil {
		return nil
	}
	if clients, ok := settings["clients"].([]interface{}); ok {
		return clients
	}
	return nil
}

func getClientField(clients []interface{}, field string) string {
	if len(clients) == 0 {
		return ""
	}
	c, ok := clients[0].(map[string]interface{})
	if !ok {
		return ""
	}
	// 各核心/编辑器的字段名不统一：xray 的 socks/http 客户端用 user/pass，
	// mihomo 用 username/password，sing-box 归一后是 username/password。
	for _, key := range clientFieldAliases(field) {
		if v, ok := c[key].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// getClientIntField 读取用户条目里的整数字段（vmess 的 alterId 等）。
// 兼容 JSON 反序列化后的 float64 与直接构造的 int。
func getClientIntField(clients []interface{}, field string, def int) int {
	if len(clients) == 0 {
		return def
	}
	c, ok := clients[0].(map[string]interface{})
	if !ok {
		return def
	}
	switch v := c[field].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

// clientFieldAliases 返回字段的等价写法（按优先级）。
func clientFieldAliases(field string) []string {
	switch field {
	case "username":
		return []string{"username", "user"}
	case "password":
		return []string{"password", "pass"}
	case "uuid":
		return []string{"uuid", "id"}
	case "id":
		return []string{"id", "uuid"}
	}
	return []string{field}
}

func getString(m map[string]interface{}, key, def string) string {
	if m == nil {
		return def
	}
	v, ok := m[key].(string)
	if !ok || v == "" {
		return def
	}
	return v
}

func getInt(m map[string]interface{}, key string, def int) int {
	if m == nil {
		return def
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return def
}

// parsePacketSizeRange 解析 xray salamander 的 packetSize（"min-max" 或单个整数），
// 并把顺序/上下限修正确（max 不超过 1200，避免大包被 MTU 丢弃）。
func parsePacketSizeRange(raw string) (int, int, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, 0, false
	}
	if i, err := strconv.Atoi(text); err == nil {
		if i < 1 {
			return 0, 0, false
		}
		if i > 1200 {
			i = 1200
		}
		return i, i, true
	}
	parts := strings.SplitN(text, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	min, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	max, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	if min > max {
		min, max = max, min
	}
	if min < 1 {
		min = 1
	}
	if max > 1200 {
		max = 1200
	}
	if min > max {
		min = max
	}
	return min, max, true
}

func getBool(m map[string]interface{}, key string) bool {
	if m == nil {
		return false
	}
	v, _ := m[key].(bool)
	return v
}

func getMap(m map[string]interface{}, key string) map[string]interface{} {
	if m == nil {
		return nil
	}
	v, ok := m[key].(map[string]interface{})
	if !ok {
		return nil
	}
	return v
}

func getStringSlice(m map[string]interface{}, key string) []string {
	if m == nil {
		return nil
	}
	// 同时支持 []string（面板内部构造的视图，如 singboxToXrayStreamSettings 的
	// realmSettings.serverNames/shortIds）与 []interface{}（从 JSON 反序列化的 xray 配置）。
	// 只认 []interface{} 会让前者静默丢空 —— 表现就是 REALITY 分享链接缺 sni / sid。
	switch v := m[key].(type) {
	case []string:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if item != "" {
				out = append(out, item)
			}
		}
		return out
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, item := range v {
			// 空串必须丢掉：xray 的 serverNames/shortIds 里 "" 是"接受无 SNI / 空 shortId"的
			// 标记（很常见，面板新建入站默认就有），但它**不是**可用的客户端参数。
			// 以前原样保留，`list[0]` 取到 "" 后链接里就没有 sni/sid、
			// mihomo 片段也没有 servername/short-id（实测 59026 系列就是这样）。
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// getStringSliceKeepEmpty 与 getStringSlice 相同，但**保留空串**。
// 用于 REALITY 的 serverNames / shortIds：列表里的 "" 是服务端"允许无 SNI / 空 shortId"
// 的合法选项，随机挑到它时客户端就应该发空（而不是永远跳过）。
func getStringSliceKeepEmpty(m map[string]interface{}, key string) []string {
	if m == nil {
		return nil
	}
	switch v := m[key].(type) {
	case []string:
		out := make([]string, 0, len(v))
		for _, item := range v {
			out = append(out, item)
		}
		return out
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// 一次请求内"已挑好的客户端参数"缓存键：链接与各格式片段必须用同一个 sni/sid，
// 否则用户对照时以为配置错了；写回 realitySettings（只在本次请求的 map 副本上）。
const (
	pickedShortIDKey    = "_cfPickedShortID"
	pickedServerNameKey = "_cfPickedServerName"
)

// RealityParams 是 REALITY 客户端需要的参数（服务端那份 privateKey/target 不在这里）。
//
// 字段口径按官方实现 XTLS/REALITY 的客户端配置（README）：
//
//	serverName(必填) / password(必填，服务端私钥对应的公钥) / shortId(必填)
//	fingerprint(选填，默认 chrome) / spiderX(选填) / mldsa65Verify(选填，抗量子校验)
type RealityParams struct {
	PublicKey     string // 客户端配置里的 password / publicKey
	ShortID       string
	Fingerprint   string
	ServerName    string
	SpiderX       string
	MLDSA65Verify string // 抗量子的额外校验（服务端 mldsa65Seed 对应）
}

// RealityClientParams 统一从 `streamSettings.realitySettings` 里取客户端参数。
//
// 面板里 REALITY 有**三种**存法，缺一种就会"整段 REALITY 参数丢掉"——
// 生成出去的客户端配置退化成普通 TLS（sing-box 只写 tls.enabled、xray 写 security:tls），
// 客户端拿去做的是明文 TLS 握手，**永远连不上**（用户报的 "json 完全生成错误"）：
//
//	① 扁平（老配置 / 手写）：      publicKey / shortId / fingerprint
//	② xray 25+ / 面板编辑器：      settings: [{fingerprint, password(=公钥), shortId, serverName, spiderX}]
//	③ 顶层下划线：                _password（=公钥）、_realityPublicKey（sing-box 编辑器存的）
//
// sni/sid **每次随机挑一个**（服务端接受 serverNames/shortIds 里任意一个），
// 列表里的 "" 也算合法选项（随机挑到就发空 = 无 SNI / 空 shortId）。
// 同一次请求内链接与四种片段必须一致 → 挑完写回 realitySettings 的 _cfPicked* 键，
// 后续调用直接复用；换一次请求（重新拉订阅/重新打开分享）就重新随机。
func RealityClientParams(ss map[string]interface{}) RealityParams {
	var out RealityParams
	reality := getMap(ss, "realitySettings")
	if reality == nil {
		return out
	}
	var first map[string]interface{}
	if settings, ok := reality["settings"].([]interface{}); ok && len(settings) > 0 {
		if s, ok := settings[0].(map[string]interface{}); ok {
			first = s
		}
	}
	pick := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := reality[k].(string); ok && v != "" {
				return v
			}
			if first != nil {
				if v, ok := first[k].(string); ok && v != "" {
					return v
				}
			}
		}
		return ""
	}
	// 公钥：多种命名（password 是 xray 25+ 客户端 settings 里的写法）
	out.PublicKey = pick("publicKey", "_realityPublicKey", "_password", "password")
	if out.PublicKey == "" {
		// ④ 只存了**服务端私钥**（sing-box 的 private_key / xray 的 privateKey）：
		// x25519 私钥能推导公钥，客户端没有 pbk 就完全连不上（订阅链接里也会缺 pbk）。
		if priv := pick("privateKey", "private_key"); priv != "" {
			out.PublicKey = realityutil.PublicKeyFromPrivate(priv)
		}
	}
	out.Fingerprint = getFingerprint(reality)
	out.SpiderX = pick("spiderX")
	// 抗量子校验（面板把客户端那份存成 _mldsa65Verify）
	out.MLDSA65Verify = pick("mldsa65Verify", "_mldsa65Verify")
	// 短 id：显式标量优先；否则在 shortIds 里**随机**挑（含空串）。
	if sid := pick("shortId"); sid != "" {
		out.ShortID = sid
	} else if v, ok := reality[pickedShortIDKey].(string); ok {
		out.ShortID = v // 本次请求已挑过（链接/片段保持一致）
	} else if list := getStringSliceKeepEmpty(reality, "shortIds"); len(list) > 0 {
		out.ShortID = list[rand.Intn(len(list))]
		reality[pickedShortIDKey] = out.ShortID
	}
	// serverName（客户端 SNI）：显式标量优先；否则在 serverNames 里**随机**挑（含空串）。
	if v, ok := reality[pickedServerNameKey].(string); ok {
		out.ServerName = v
	} else if list := getStringSliceKeepEmpty(reality, "serverNames"); len(list) > 0 {
		out.ServerName = list[rand.Intn(len(list))]
		reality[pickedServerNameKey] = out.ServerName
	} else if v, ok := reality["serverName"].(string); ok && v != "" {
		out.ServerName = v
	} else if first != nil {
		if v, ok := first["serverName"].(string); ok && v != "" {
			out.ServerName = v
		}
	}
	return out
}

// grpcMultiMode 判断服务端 gRPC 是否开了 multiMode。
// xray 的字段在 `grpcSettings.multiMode`（顶层），sing-box 反推出的是
// `transport.settings.multiMode`；以前只读后者，xray 服务端开了 multiMode
// 时链接里不会带 `mode=multi`，客户端会拿服务名当完整路径 → 连不上。
func grpcMultiMode(grpc map[string]interface{}) bool {
	if getBool(grpc, "multiMode") {
		return true
	}
	return getBool(getMap(grpc, "settings"), "multiMode")
}

func getFingerprint(tls map[string]interface{}) string {
	if tls == nil {
		return ""
	}
	// settings[0].fingerprint（xray 形态）
	if settings, ok := tls["settings"].([]interface{}); ok && len(settings) > 0 {
		if s, ok := settings[0].(map[string]interface{}); ok {
			if fp, ok := s["fingerprint"].(string); ok && fp != "" {
				return fp
			}
		}
	}
	// 顶层 fingerprint（面板内部构造的视图，如 sing-box 反推的 realitySettings）
	if fp, ok := tls["fingerprint"].(string); ok && fp != "" {
		return fp
	}
	return ""
}

func getHeaderHost(tcp map[string]interface{}) string {
	if tcp == nil {
		return ""
	}
	// Try tcp.request (frontend format) first
	req, ok := tcp["request"].(map[string]interface{})
	if !ok {
		// xray config: tcp.header.request
		if header := getMap(tcp, "header"); header != nil {
			req, _ = header["request"].(map[string]interface{})
		}
	}
	if req == nil {
		return ""
	}
	// xray config format: {"Host": ["www.baidu.com"]}（入站里也可能是字符串）
	if headers, ok := req["headers"].(map[string]interface{}); ok {
		if h, ok := headers["Host"].(string); ok && h != "" {
			return h
		}
		if hostArr, ok := headers["Host"].([]interface{}); ok && len(hostArr) > 0 {
			if h, ok := hostArr[0].(string); ok {
				return h
			}
		}
		if hostArr, ok := headers["host"].([]interface{}); ok && len(hostArr) > 0 {
			if h, ok := hostArr[0].(string); ok {
				return h
			}
		}
	}
	// Frontend format: [{"key":"Host","value":"www.baidu.com"}]
	if headers, ok := req["headers"].([]interface{}); ok {
		for _, h := range headers {
			if m, ok := h.(map[string]interface{}); ok {
				if strings.EqualFold(getString(m, "key", ""), "host") {
					return getString(m, "value", "")
				}
			}
		}
	}
	return ""
}

func getTCPPath(tcp map[string]interface{}) string {
	if tcp == nil {
		return "/"
	}
	// Try tcp.request (frontend format) first
	req, ok := tcp["request"].(map[string]interface{})
	if !ok {
		// xray config: tcp.header.request
		if header := getMap(tcp, "header"); header != nil {
			req, _ = header["request"].(map[string]interface{})
		}
	}
	if req == nil {
		return "/"
	}
	if p, ok := req["_pathsStr"].(string); ok && p != "" {
		return p
	}
	if paths, ok := req["path"].([]interface{}); ok && len(paths) > 0 {
		if p, ok := paths[0].(string); ok {
			return p
		}
	}
	return "/"
}

func getWSHost(ws map[string]interface{}) string {
	if ws == nil {
		return ""
	}
	if h, ok := ws["host"].(string); ok && h != "" {
		return h
	}
	// xray config format: ws.headers.Host
	// ⚠ **入站**配置里 headers.Host 是**字符串**（出站/客户端形态才是数组），
	// 只认数组会让"服务端限制了 Host 的 ws 入站"生成的链接丢掉 host= → mihomo 等
	// 按链接还原的客户端连不上（服务端返回 404）。
	if headers, ok := ws["headers"].(map[string]interface{}); ok {
		if h, ok := headers["Host"].(string); ok && h != "" {
			return h
		}
		if hostArr, ok := headers["Host"].([]interface{}); ok && len(hostArr) > 0 {
			if h, ok := hostArr[0].(string); ok {
				return h
			}
		}
		if h, ok := headers["host"].(string); ok && h != "" {
			return h
		}
	}
	// Frontend format: ws.settings._headers
	if s, ok := ws["settings"].(map[string]interface{}); ok {
		if headers, ok := s["_headers"].([]interface{}); ok {
			for _, h := range headers {
				if m, ok := h.(map[string]interface{}); ok {
					if strings.EqualFold(getString(m, "key", ""), "host") {
						return getString(m, "value", "")
					}
				}
			}
		}
	}
	return ""
}

func getMkcpLegacyHeader(fm map[string]interface{}) (header, seed string) {
	if fm == nil {
		return
	}
	udp, ok := fm["udp"].([]interface{})
	if !ok {
		return
	}
	for _, item := range udp {
		m, ok := item.(map[string]interface{})
		if !ok || m["type"] != "mkcp-legacy" {
			continue
		}
		s, ok := m["settings"].(map[string]interface{})
		if !ok {
			continue
		}
		if h, ok := s["header"].(string); ok && h != "" {
			header = h
		}
		if v, ok := s["value"].(string); ok && v != "" {
			seed = v
		}
	}
	return
}

// setNetworkParams sets transport-specific query params (mirrors frontend).
// linkHostFallback 返回链接里 Host / gRPC authority 的兜底值。
//
// 入站没有显式配置 host/authority 时，客户端默认用**连接地址**当 Host：直连节点
// （面板域名 / IP）这样能通，但走 CDN/反代时 Host 必须是回源域名，否则边缘直接
// 403。优先级：TLS 的 SNI（CDN/worker 场景就是回源域名）→ 连接地址。
// REALITY 的 SNI 是伪装域名，不能当 Host，因此只在 security=tls 时取。
func linkHostFallback(ss map[string]interface{}, host string) string {
	if strings.EqualFold(getString(ss, "security", ""), "tls") {
		if tls := getMap(ss, "tlsSettings"); tls != nil {
			if sni := getString(tls, "serverName", ""); sni != "" {
				return sni
			}
		}
	}
	return host
}

func setNetworkParams(params url.Values, ss map[string]interface{}, network string, fallbackHost string) {
	switch network {
	case "tcp", "raw":
		// Try rawSettings first (xray config format), then raw (frontend format)
		tcp := getMap(ss, "rawSettings")
		if tcp == nil {
			tcp = getMap(ss, "raw")
		}
		// xray config: rawSettings.header.type = "http"
		headerType := getString(tcp, "headerType", "")
		if headerType == "" {
			if header := getMap(tcp, "header"); header != nil {
				headerType = getString(header, "type", "")
			}
		}
		if headerType == "http" {
			params.Set("headerType", "http")
			params.Set("path", getTCPPath(tcp))
			if h := getHeaderHost(tcp); h != "" {
				params.Set("host", h)
			}
		}
	case "kcp", "mkcp":
		kcp := getMap(ss, "kcp")
		params.Set("mtu", fmt.Sprintf("%d", getInt(kcp, "mtu", 1350)))
		params.Set("tti", fmt.Sprintf("%d", getInt(kcp, "tti", 50)))
		header, seed := getMkcpLegacyHeader(getMap(ss, "finalmask"))
		if header != "" {
			params.Set("headerType", header)
		}
		if seed != "" {
			params.Set("seed", seed)
		}
	case "h2", "http":
		// h2（sing-box 的 transport.type=http / xray 的 network=h2）
		http := getMap(ss, "httpSettings")
		if http == nil {
			http = getMap(ss, "http")
		}
		params.Set("path", getString(http, "path", "/"))
		h := getString(http, "host", "")
		if h == "" {
			h = fallbackHost
		}
		if h != "" {
			params.Set("host", h)
		}
	case "ws", "websocket":
		ws := getMap(ss, "wsSettings")
		if ws == nil {
			ws = getMap(ss, "ws")
		}
		params.Set("path", getString(ws, "path", "/"))
		h := getWSHost(ws)
		if h == "" {
			h = fallbackHost
		}
		if h != "" {
			params.Set("host", h)
		}
	case "grpc":
		grpc := getMap(ss, "grpcSettings")
		if grpc == nil {
			grpc = getMap(ss, "grpc")
		}
		params.Set("serviceName", getString(grpc, "serviceName", ""))
		auth := getString(grpc, "authority", "")
		if auth == "" {
			auth = fallbackHost
		}
		if auth != "" {
			params.Set("authority", auth)
			// 部分客户端（v2rayN）按 host 取 gRPC 的 Host/authority，一并写上。
			params.Set("host", auth)
		}
		if grpcMultiMode(grpc) {
			params.Set("mode", "multi")
		}
	case "httpupgrade":
		hu := getMap(ss, "httpupgradeSettings")
		if hu == nil {
			hu = getMap(ss, "httpupgrade")
		}
		params.Set("path", getString(hu, "path", "/"))
		h := getString(hu, "host", "")
		if h == "" {
			h = fallbackHost
		}
		if h != "" {
			params.Set("host", h)
		}
	case "xhttp", "splithttp":
		xhttp := getMap(ss, "xhttpSettings")
		if xhttp == nil {
			xhttp = getMap(ss, "xhttp")
		}
		params.Set("path", getString(xhttp, "path", "/"))
		h := getString(xhttp, "host", "")
		if h == "" {
			h = fallbackHost
		}
		if h != "" {
			params.Set("host", h)
		}
		params.Set("mode", getString(xhttp, "mode", "auto"))
		if xpb := getString(xhttp, "xPaddingBytes", ""); xpb != "" {
			params.Set("x_padding_bytes", xpb)
		}
		// Serialize xhttp extra fields
		extra := buildXhttpExtra(xhttp)
		if extra != "" {
			params.Set("extra", extra)
		}
	}
}

// setSecurityParams sets security-specific query params (mirrors frontend).
func setSecurityParams(params url.Values, ss map[string]interface{}, security string) {
	switch security {
	case "tls":
		params.Set("security", "tls")
		tls := getMap(ss, "tlsSettings")
		if fp := getFingerprint(tls); fp != "" {
			params.Set("fp", fp)
		}
		if alpn := getStringSlice(tls, "alpn"); len(alpn) > 0 {
			params.Set("alpn", strings.Join(alpn, ","))
		}
		if sni := getString(tls, "serverName", ""); sni != "" {
			params.Set("sni", sni)
		}
		// ECH：服务端入站启用了 ECH 时把公开 ECHConfigList（base64）随链接下发，
		// xray 系客户端读 ech= 参数，缺它客户端只会做普通 TLS 握手 → 连不上。
		// 只填了 echServerKeys（xray tls ech 生成）的入站从密钥里推导公开配置。
		echList := getString(tls, "echConfigList", "")
		if echList == "" {
			echList = ECHConfigListB64(getString(tls, "echServerKeys", ""))
		}
		if echList != "" {
			params.Set("ech", echList)
		}
	case "reality":
		params.Set("security", "reality")
		// REALITY 的 ALPN 也要下发（v2ray 系客户端会按它做 TLS 握手，
		// 缺了可能与服务端协商到不同协议；前端生成器一直有，后端此前漏了）。
		if tls := getMap(ss, "tlsSettings"); tls != nil {
			if alpn := getStringSlice(tls, "alpn"); len(alpn) > 0 {
				params.Set("alpn", strings.Join(alpn, ","))
			}
		}
		// 统一取参（兼容扁平 / settings[] / 下划线 / 只存私钥四种存法），四种产物口径一致
		rp := RealityClientParams(ss)
		if rp.PublicKey != "" {
			params.Set("pbk", rp.PublicKey)
		}
		if rp.Fingerprint != "" {
			params.Set("fp", rp.Fingerprint)
		}
		if rp.ServerName != "" {
			params.Set("sni", rp.ServerName)
		}
		if rp.ShortID != "" {
			params.Set("sid", rp.ShortID)
		}
		if rp.SpiderX != "" {
			params.Set("spx", rp.SpiderX)
		}
		// 注意：X25519MLKEM768 只对 Mihomo 有意义（它默认会删掉 ClientHello 里的
		// MLKEM key share，需要 reality-opts.support-x25519mlkem768 才保留）。
		// 这个参数**不写进分享链接/URI**：其它客户端（xray / sing-box / v2rayN 等）
		// 用不到，链接里多出未定义参数只会造成困扰。Mihomo 的 YAML 由
		// buildExtraWith 在 reality-opts 里单独输出。
		// pqv = post-quantum verification（服务端 mldsa65Seed 对应，选填）
		if rp.MLDSA65Verify != "" {
			params.Set("pqv", rp.MLDSA65Verify)
		}
	default:
		params.Set("security", "none")
	}
}

// setFinalMaskParams sets the fm query param from finalmask config.
func setFinalMaskParams(params url.Values, fm map[string]interface{}) {
	fmData := serializeFinalMask(fm)
	if fmData != "" {
		params.Set("fm", fmData)
	}
}

// buildXhttpExtra serializes xhttp extra fields to JSON string.
func buildXhttpExtra(xhttp map[string]interface{}) string {
	if xhttp == nil {
		return ""
	}
	// Merge xhttp.extra sub-object into the main xhttp map for unified access
	xhttpExtra := getMap(xhttp, "extra")
	merged := xhttp
	if xhttpExtra != nil {
		merged = make(map[string]interface{})
		for k, v := range xhttp {
			merged[k] = v
		}
		for k, v := range xhttpExtra {
			if _, exists := merged[k]; !exists {
				merged[k] = v
			}
		}
	}
	extra := make(map[string]interface{})
	// Direct extra fields on xhttp object (merged with xhttp.extra)
	setStr := func(src, dst string) {
		if v, ok := merged[src].(string); ok && v != "" {
			extra[dst] = v
		}
	}
	setBool := func(src, dst string) {
		if v, ok := merged[src].(bool); ok && v {
			extra[dst] = true
		}
	}
	setInt := func(src, dst string) {
		if v, ok := merged[src].(float64); ok && v > 0 {
			extra[dst] = int(v)
		}
	}
	setBool("noGRPCHeader", "noGRPCHeader")
	setBool("noSSEHeader", "noSSEHeader")
	setInt("serverMaxHeaderBytes", "serverMaxHeaderBytes")
	if headers := getMap(merged, "headers"); headers != nil && len(headers) > 0 {
		extra["headers"] = headers
	}
	setStr("xPaddingBytes", "xPaddingBytes")
	setBool("xPaddingObfsMode", "xPaddingObfsMode")
	setStr("xPaddingKey", "xPaddingKey")
	setStr("xPaddingHeader", "xPaddingHeader")
	setStr("xPaddingPlacement", "xPaddingPlacement")
	setStr("xPaddingMethod", "xPaddingMethod")
	setStr("uplinkHttpMethod", "uplinkHTTPMethod")
	setStr("sessionIDPlacement", "sessionIDPlacement")
	setStr("sessionPlacement", "sessionPlacement")
	setStr("sessionIDKey", "sessionIDKey")
	setStr("sessionKey", "sessionKey")
	setStr("seqPlacement", "seqPlacement")
	setStr("seqKey", "seqKey")
	setStr("uplinkDataPlacement", "uplinkDataPlacement")
	setStr("uplinkDataKey", "uplinkDataKey")
	setInt("uplinkChunkSize", "uplinkChunkSize")
	setInt("scMaxEachPostBytes", "scMaxEachPostBytes")
	setInt("scMinPostsIntervalMs", "scMinPostsIntervalMs")
	setInt("scMaxBufferedPosts", "scMaxBufferedPosts")
	setStr("scStreamUpServerSecs", "scStreamUpServerSecs")
	// xmux
	if xmux := getMap(merged, "xmux"); xmux != nil && len(xmux) > 0 {
		extra["xmux"] = xmux
	}
	// downloadSettings（上下行分离）：客户端专用，随 extra 下发给支持 XHTTP 分离的客户端。
	// 必须整体透传，tlsSettings / realitySettings / xhttpSettings / sockopt 是嵌套对象，
	// 不能像普通字段那样做字符串转换。
	if dl := normalizeDownloadSettings(getMap(merged, "downloadSettings")); dl != nil {
		extra["downloadSettings"] = dl
	}
	if len(extra) == 0 {
		return ""
	}
	b, _ := json.Marshal(extra)
	return string(b)
}

// normalizeDownloadSettings 规整 XHTTP 的 downloadSettings（上下行分离）。
//
// 语义（Xray discussions#4113）：
//   - 仅客户端配置，通过分享链接的 extra 下发；
//   - network 必须是 xhttp，security 只允许 tls / reality；
//   - tlsSettings / realitySettings / xhttpSettings / sockopt 是独立完整的一套配置，
//     必须原样保留，不能与上行配置合并。
//
// 返回 nil 表示“没有有效内容”，调用方应忽略。
func normalizeDownloadSettings(dl map[string]interface{}) map[string]interface{} {
	if dl == nil {
		return nil
	}
	out := map[string]interface{}{
		"network": "xhttp",
	}
	if v, ok := dl["address"].(string); ok && v != "" {
		out["address"] = v
	}
	switch v := dl["port"].(type) {
	case float64:
		if v > 0 {
			out["port"] = int(v)
		}
	case int:
		if v > 0 {
			out["port"] = v
		}
	}
	if v, ok := dl["security"].(string); ok {
		switch v {
		case "tls", "reality":
			out["security"] = v
		}
	}
	for _, key := range []string{"tlsSettings", "realitySettings", "xhttpSettings", "sockopt"} {
		if m := getMap(dl, key); m != nil && len(m) > 0 {
			out[key] = stripInternalKeys(m)
		}
	}
	// 只有 network（无 address/port/xhttpSettings）视为空配置。
	if len(out) <= 1 {
		return nil
	}
	return out
}

// stripInternalKeys 递归移除面板内部的下划线字段（如 _downloadInboundId）。
func stripInternalKeys(m map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		if len(k) > 0 && k[0] == '_' {
			continue
		}
		if child, ok := v.(map[string]interface{}); ok {
			out[k] = stripInternalKeys(child)
			continue
		}
		out[k] = v
	}
	return out
}

// serializeFinalMask converts finalmask config to JSON string (mirrors frontend serializeFinalMask).
func serializeFinalMask(fm map[string]interface{}) string {
	if fm == nil {
		return ""
	}
	data := make(map[string]interface{})

	// TCP masks
	if tcp, ok := fm["tcp"].([]interface{}); ok && len(tcp) > 0 {
		data["tcp"] = tcp
	}

	// UDP masks
	if udp, ok := fm["udp"].([]interface{}); ok && len(udp) > 0 {
		data["udp"] = udp
	}

	// QUIC params
	if qp, ok := fm["quicParams"].(map[string]interface{}); ok {
		data["quicParams"] = qp
	}

	if len(data) == 0 {
		return ""
	}
	b, _ := json.Marshal(data)
	return string(b)
}

// ECHConfigListB64 从 ECH 相关配置提取 ECHConfigList 的 base64(std)。
// 接受 PEM（ECH CONFIGS / ECH KEYS，sing-box generate ech-keypair 的输出）与
// 裸 base64 / hex（xray `tls ech` 的 ECH server keys）。ECH KEYS 的二进制结构
// 与 sing-box UnmarshalECHKeys 一致：重复 { u16 私钥长度, 私钥, u16 配置长度, 配置 }；
// Config 字段自带 u16 列表长度前缀（即 ECHConfigList 的长度），必须一起拼接。
func ECHConfigListB64(pemText string) string {
	rawInput := strings.TrimSpace(pemText)
	if rawInput == "" {
		return ""
	}
	input := []byte(rawInput)
	if !strings.Contains(rawInput, "-----BEGIN") {
		if decoded, err := base64.StdEncoding.DecodeString(rawInput); err == nil {
			input = pem.EncodeToMemory(&pem.Block{Type: "ECH KEYS", Bytes: decoded})
		} else if decoded, err := hex.DecodeString(rawInput); err == nil {
			input = pem.EncodeToMemory(&pem.Block{Type: "ECH KEYS", Bytes: decoded})
		} else {
			return ""
		}
	}
	var configList []byte
	rest := input
	for len(rest) > 0 {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		switch block.Type {
		case "ECH CONFIGS":
			configList = append(configList, block.Bytes...)
		case "ECH KEYS":
			raw := block.Bytes
			for len(raw) >= 2 {
				privLen := int(binary.BigEndian.Uint16(raw[:2]))
				if len(raw) < 2+privLen {
					break
				}
				raw = raw[2+privLen:]
				if len(raw) < 2 {
					break
				}
				cfgLen := int(binary.BigEndian.Uint16(raw[:2]))
				if len(raw) < 2+cfgLen {
					break
				}
				configList = append(configList, raw[:2+cfgLen]...)
				raw = raw[2+cfgLen:]
			}
		}
	}
	if len(configList) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(configList)
}
