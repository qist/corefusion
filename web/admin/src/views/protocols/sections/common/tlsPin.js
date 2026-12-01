// xray ≥ 26.1 的 pinnedPeerCertSha256 是逗号分隔的 hex（32 字节 SHA256(DER)）。
// 兼容老格式：每行 / 逗号分隔的 base64(std) 摘要自动转成 hex，非法 token 丢弃
// （否则整个配置在核心加载时报 hex 解析错，入站起不来）。
export function normalizePinnedSha256(text) {
  const out = []
  for (const token of String(text || '').split(/[\s,]+/)) {
    const v = token.trim()
    if (!v) continue
    if (/^[0-9a-fA-F]{64}$/.test(v)) {
      out.push(v.toLowerCase())
      continue
    }
    // 32 字节摘要的 base64(std) 固定 44 字符且以 '=' 结尾
    if (/^[A-Za-z0-9+/]{43}=$/.test(v)) {
      try {
        const bin = atob(v)
        if (bin.length === 32) {
          let hex = ''
          for (const ch of bin) hex += ch.charCodeAt(0).toString(16).padStart(2, '0')
          out.push(hex)
        }
      } catch { /* 非 base64，丢弃 */ }
    }
  }
  return out.join(',')
}
