<template>
  <el-select
    :model-value="modelValue"
    style="width:100%"
    filterable
    allow-create
    default-first-option
    clearable
    :loading="loading"
    :placeholder="placeholder"
    @update:model-value="$emit('update:modelValue', $event)"
    @change="$emit('change', $event)"
  >
    <el-option v-for="tg in visibleTags" :key="tg" :label="tg" :value="tg" />
  </el-select>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import client from '../../../../../api/client'

// Detour 下拉：可选出口 = sing-box 出站 tag + 端点 tag（+ direct/block）。
// filterable + allow-create：既可下拉选择，也可手动输入任意 tag。
// 同节点多个编辑器共享一次加载结果（模块级缓存）。
const props = defineProps({
  modelValue: { type: String, default: '' },
  serverId: { type: Number, required: true },
  // 排除自身 tag（出站 detour 到自己会死循环）
  excludeTag: { type: String, default: '' },
  placeholder: { type: String, default: '' },
})
defineEmits(['update:modelValue', 'change'])

const tags = ref(['direct', 'block'])
const loading = ref(false)
const visibleTags = computed(() =>
  props.excludeTag ? tags.value.filter(tg => tg !== props.excludeTag) : tags.value
)

// 模块级缓存：serverId → tag 列表
const tagCache = new Map()

async function load() {
  if (!props.serverId || tagCache.has(props.serverId)) {
    if (tagCache.has(props.serverId)) tags.value = tagCache.get(props.serverId)
    return
  }
  loading.value = true
  let list = ['direct', 'block']
  try {
    const res = await client.get(`/node-servers/${props.serverId}/outbound-configs`, { params: { core_type: 'singbox' } })
    list = list.concat((res || []).filter(o => o?.enabled !== false && o?.tag).map(o => o.tag))
  } catch {}
  try {
    const eps = await client.get(`/node-servers/${props.serverId}/endpoint-configs`, { params: { core_type: 'singbox' } })
    const l = Array.isArray(eps) ? eps : (eps?.items || [])
    list = list.concat(l.filter(e => e?.enabled !== false && e?.tag).map(e => e.tag))
  } catch {}
  list = [...new Set(list)]
  tagCache.set(props.serverId, list)
  tags.value = list
  loading.value = false
}

onMounted(load)
</script>
