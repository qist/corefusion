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
import { cachedOutboundTags, loadOutboundTags } from '../utils/useOutboundTags'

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

const tags = ref(cachedOutboundTags(props.serverId))
const loading = ref(false)
const visibleTags = computed(() =>
  props.excludeTag ? tags.value.filter(tg => tg !== props.excludeTag) : tags.value
)

async function load() {
  tags.value = await loadOutboundTags(props.serverId)
}

onMounted(load)
</script>
