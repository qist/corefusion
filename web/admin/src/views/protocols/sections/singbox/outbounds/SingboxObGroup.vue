<template>
  <el-form label-width="150px" label-position="left">
    <el-form-item :label="t('singbox.outboundGroup.tag')">
      <el-input v-model="model.tag" :placeholder="t('singbox.outboundGroup.tagPlaceholder')" @change="emit" />
    </el-form-item>
    <el-form-item :label="t('singbox.obProtocol.outbounds')">
      <el-select :model-value="memberTags" multiple filterable allow-create default-first-option style="width:100%" :placeholder="t('singbox.outboundGroup.outboundsPlaceholder')" @update:model-value="model._outboundsStr = ($event || []).join(',') ; emit()">
        <el-option v-for="tag in outbounds" :key="tag" :label="tag" :value="tag" />
      </el-select>
    </el-form-item>
    <el-form-item v-if="model.type === 'selector'" :label="t('singbox.obProtocol.default')">
      <el-select :model-value="model.default || ''" filterable allow-create clearable style="width:100%" :placeholder="t('singbox.outboundGroup.default')" @update:model-value="model.default = $event ; emit()">
        <el-option v-for="tag in outbounds" :key="tag" :label="tag" :value="tag" />
      </el-select>
    </el-form-item>
    <template v-if="model.type === 'urltest'">
      <el-form-item :label="t('singbox.obProtocol.url')">
        <el-input v-model="model.url" placeholder="https://www.gstatic.com/generate_204" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.obProtocol.interval')">
        <el-input v-model="model.interval" placeholder="3m" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.obProtocol.tolerance')">
        <el-input-number v-model="model.tolerance" :min="0" style="width:100%" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.obProtocol.idleTimeout')">
        <el-input v-model="model.idle_timeout" placeholder="30m" @change="emit" />
        <div class="hint">{{ t('singbox.obProtocol.idleTimeoutHint') }}</div>
      </el-form-item>
    </template>
    <el-form-item :label="t('singbox.obProtocol.interruptConns')">
      <el-switch v-model="model.interrupt_exist_connections" @change="emit" />
    </el-form-item>
  </el-form>
</template>

<script setup>
// selector / urltest 出站（组类型专属设置）
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { cachedOutboundTags, loadOutboundTags } from '../utils/useOutboundTags'
const { t } = useI18n()
const props = defineProps({ model: { type: Object, required: true }, serverId: { type: Number, default: 0 } })
const emitFn = defineEmits(['update'])
function emit() { emitFn('update') }

// 成员与默认出口从本节点出站/端点 tag 里选，allow-create 保留手填能力。
const outbounds = ref(cachedOutboundTags(props.serverId))
const memberTags = computed(() =>
  String(props.model._outboundsStr || '').split(/[,\s]+/).map(s => s.trim()).filter(Boolean)
)
onMounted(() => loadOutboundTags(props.serverId).then(tags => { outbounds.value = tags }))
</script>

<style scoped>
.hint { color: #909399; font-size: 12px; margin-top: 4px; }
</style>