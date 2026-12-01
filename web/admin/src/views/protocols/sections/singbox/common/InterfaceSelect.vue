<template>
  <el-select
    :model-value="modelValue"
    style="width:100%"
    filterable
    allow-create
    default-first-option
    clearable
    :loading="loading"
    :placeholder="placeholder || 'eth0'"
    @update:model-value="$emit('update:modelValue', $event)"
    @change="$emit('change', $event)"
  >
    <el-option v-for="iface in ifaces" :key="iface" :label="iface" :value="iface" />
  </el-select>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import client from '../../../../../api/client'

// 网卡（bind_interface）下拉：数据来自现成的探测接口 /node-servers/:id/binaries/interfaces。
// filterable + allow-create：既可下拉选择，也可手动输入。
// 同节点多个编辑器共享一次加载结果（模块级缓存）。
const props = defineProps({
  modelValue: { type: String, default: '' },
  serverId: { type: Number, required: true },
  placeholder: { type: String, default: '' },
})
defineEmits(['update:modelValue', 'change'])

const ifaces = ref([])
const loading = ref(false)

// 模块级缓存：serverId → 网卡列表
const ifaceCache = new Map()

async function load() {
  if (!props.serverId || ifaceCache.has(props.serverId)) {
    if (ifaceCache.has(props.serverId)) ifaces.value = ifaceCache.get(props.serverId)
    return
  }
  loading.value = true
  try {
    const data = await client.get(`/node-servers/${props.serverId}/binaries/interfaces`)
    ifaces.value = Array.isArray(data) && data.length ? data : ['eth0', 'wg0', 'lo']
  } catch {
    ifaces.value = ['eth0', 'wg0', 'lo']
  }
  ifaceCache.set(props.serverId, ifaces.value)
  loading.value = false
}

onMounted(load)
</script>
