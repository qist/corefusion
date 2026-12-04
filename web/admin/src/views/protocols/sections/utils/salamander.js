// Xray finalmask.udp 里 salamander 的 gecko 参数，权威字段是 settings.packetSize
// （"最小-最大"，也接受单个整数；见 xray infra/conf/transport_finalmask.go 的 Salamander）。
// 旧版前端误写成 settings.gecko = { min, max } —— xray 不认识该键，静默忽略，
// 等于没开 gecko。这里读取时兼容两种形状，保存时统一写 packetSize。
const PACKET_RANGE_RE = /^(\d+)\s*-\s*(\d+)$/
const DEFAULT_MIN = 512
const DEFAULT_MAX = 1200
// 1200 是 Hysteria2 gecko 的默认上限，也是常见 MTU 下的安全值；
// 超过约 1400 的 UDP 包会被路径 MTU/DF 丢弃，握手直接超时。
const MAX_PACKET = 1200

// normalizeSalamanderPacketSize 保证包长区间始终合法：1 <= min <= max <= 1200。
// allowEmpty=true 时允许 0/0（sing-box 侧表示使用核心默认值）。
export function normalizeSalamanderPacketSize(min, max, allowEmpty = false) {
  const a = Math.trunc(Number(min)) || 0
  const b = Math.trunc(Number(max)) || 0
  if (allowEmpty && a <= 0 && b <= 0) return { min: 0, max: 0 }
  let from = a > 0 ? a : DEFAULT_MIN
  let to = b > 0 ? b : DEFAULT_MAX
  if (from > to) [from, to] = [to, from]
  from = Math.min(Math.max(from, 1), MAX_PACKET)
  to = Math.min(Math.max(to, 1), MAX_PACKET)
  if (from > to) from = to
  return { min: from, max: to }
}

// randomSalamanderPacketSize 生成一个新的合法区间，每次点击结果不同。
// max 不超过 1200，避免大包被 MTU 丢弃导致拨号超时。
export function randomSalamanderPacketSize() {
  const min = 256 + Math.floor(Math.random() * 513)
  const max = min + 128 + Math.floor(Math.random() * (MAX_PACKET - min - 128 + 1))
  return { min, max }
}

export function readSalamanderGecko(settings) {
  const s = settings || {}
  let min = 0
  let max = 0
  const raw = s.packetSize
  if (raw !== undefined && raw !== null && raw !== '') {
    const text = String(raw).trim()
    const match = PACKET_RANGE_RE.exec(text)
    if (match) {
      min = Number(match[1])
      max = Number(match[2])
    } else if (/^\d+$/.test(text)) {
      min = Number(text)
      max = min
    }
  }
  if (min <= 0 && max <= 0 && s.gecko && typeof s.gecko === 'object') {
    min = Number(s.gecko.min) || 0
    max = Number(s.gecko.max) || 0
  }
  const normalized = normalizeSalamanderPacketSize(min, max)
  return { enabled: min > 0 && max > 0, min: normalized.min, max: normalized.max }
}

export function formatSalamanderPacketSize(min, max) {
  const normalized = normalizeSalamanderPacketSize(min, max)
  return normalized.min + '-' + normalized.max
}
