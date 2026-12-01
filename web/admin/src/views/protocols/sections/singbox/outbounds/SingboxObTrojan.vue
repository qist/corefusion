<template>
  <el-form label-width="150px" label-position="left">
    <el-form-item :label="t('singbox.obProtocol.password')">
        <el-input v-model="model.password" @change="emit" />
    </el-form-item>
  </el-form>
</template>

<script setup>
// Trojan 出站：专属设置(Password)；Base/TLS/Transport/Multiplex 由容器层提供
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
defineProps({ model: { type: Object, required: true } })
const emitFn = defineEmits(['update'])
function emit() { emitFn('update') }
</script>