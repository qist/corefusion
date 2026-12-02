<template>
  <el-select
    :model-value="modelValue"
    style="width:100%"
    clearable
    filterable
    :loading="loading"
    :placeholder="placeholder"
    @update:model-value="onChange"
  >
    <el-option v-for="c in certs" :key="c.id" :label="c.name + ' (' + c.domain + ')'" :value="c.id">
      <span>{{ c.name }}</span>
      <span style="color:#909399;margin-left:8px;font-size:12px">{{ c.domain }}</span>
    </el-option>
  </el-select>
</template>

<script setup>
// 证书中心选择：列出面板证书（/certificates），选中后由父组件把
// fullchain_path / key_path 回填到目标字段（与入站 TLS 的证书下拉同口径）。
// 编辑已有条目时，按现有 cert/key 路径反查（utils/certbind.findCertByRef）自动回显。
import { onMounted, ref, watch } from 'vue'
import client from '../../../../../api/client'
import { findCertByRef } from '../../utils/certbind'

const props = defineProps({
  modelValue: { type: [String, Number], default: '' },
  certPath: { type: String, default: '' },
  keyPath: { type: String, default: '' },
  placeholder: { type: String, default: '' },
})
const emit = defineEmits(['update:modelValue', 'select'])

const certs = ref([])
const loading = ref(false)

async function load() {
  loading.value = true
  try {
    const res = await client.get('/certificates', { params: { limit: 100 } })
    certs.value = res?.items || []
    matchFromPaths()
  } catch {}
  loading.value = false
}

function matchFromPaths() {
  if (props.modelValue || !certs.value.length) return
  if (!props.certPath && !props.keyPath) return
  const found = findCertByRef(certs.value, [props.certPath, props.keyPath])
  if (found) emit('update:modelValue', found.id)
}

function onChange(id) {
  emit('update:modelValue', id)
  const cert = certs.value.find(c => c.id == id)
  emit('select', cert || null)
}

// 弹窗复用时按路径变化重新匹配：编辑打开（路径已填）自动回显选中证书；
// 新建打开（路径为空）清除上一次的选择。
watch(() => [props.certPath, props.keyPath], ([cp, kp]) => {
  if (props.modelValue) {
    if (!cp && !kp) emit('update:modelValue', '')
    return
  }
  matchFromPaths()
})

onMounted(load)
</script>
