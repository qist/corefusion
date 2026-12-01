import client from '../../../../../api/client'

// sing-box 可选出口 tag = 出站 + 端点 + direct/block（与路由页、DetourSelect 同口径）。
// 按节点缓存，多个编辑器实例只拉一次；缺失 API 不阻塞编辑（仍可 allow-create 手填）。
const tagCache = new Map()

export function cachedOutboundTags(serverId) {
  return tagCache.get(serverId) || ['direct', 'block']
}

export async function loadOutboundTags(serverId) {
  if (!serverId || tagCache.has(serverId)) return cachedOutboundTags(serverId)
  let tags = ['direct', 'block']
  try {
    const res = await client.get(`/node-servers/${serverId}/outbound-configs`, { params: { core_type: 'singbox' } })
    tags = tags.concat((res || []).filter(o => o?.enabled !== false && o?.tag).map(o => o.tag))
  } catch {}
  try {
    const eps = await client.get(`/node-servers/${serverId}/endpoint-configs`, { params: { core_type: 'singbox' } })
    const list = Array.isArray(eps) ? eps : (eps?.items || [])
    tags = tags.concat(list.filter(e => e?.enabled !== false && e?.tag).map(e => e.tag))
  } catch {}
  tags = [...new Set(tags)]
  tagCache.set(serverId, tags)
  return tags
}
