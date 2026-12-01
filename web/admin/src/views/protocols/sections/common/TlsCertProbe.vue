<template>
  <el-dialog v-model="visible" :title="t('protoCenter.tls.pinnedProbeTitle')" width="560px" append-to-body>
    <el-form label-width="110px" label-position="left">
      <el-form-item :label="t('protoCenter.tls.pinnedProbeAddress')">
        <el-input v-model="form.address" placeholder="example.com 或 1.2.3.4" />
      </el-form-item>
      <el-form-item :label="t('protoCenter.tls.pinnedProbePort')">
        <el-input-number v-model="form.port" :min="1" :max="65535" style="width:100%" />
      </el-form-item>
      <el-form-item :label="t('protoCenter.tls.serverName')">
        <el-input v-model="form.sni" placeholder="SNI" />
      </el-form-item>
    </el-form>

    <el-alert v-if="error" :title="error" type="error" :closable="false" style="margin-top:8px" />
    <div v-if="result" class="probe-result">
      <div v-for="(cert, i) in result.chain" :key="i" class="probe-line">
        <el-tag size="small" :type="i === 0 ? 'danger' : 'info'">{{ i === 0 ? 'leaf' : 'CA' }}</el-tag>
        <el-tag size="small" type="warning">hex</el-tag>
        <span class="probe-hash">{{ cert.sha256Hex }}</span>
      </div>
      <div class="probe-line">
        <el-tag size="small" type="success">leaf</el-tag>
        <el-tag size="small" type="warning">base64</el-tag>
        <span class="probe-hash">{{ result.leafPubkeySha256Base64 }}</span>
      </div>
    </div>

    <template #footer>
      <el-button @click="visible = false">{{ t('common.cancel') }}</el-button>
      <el-button type="primary" :loading="loading" @click="probe">{{ t('protoCenter.tls.pinnedProbeBtn') }}</el-button>
      <el-button v-if="result && onFill" type="success" @click="fill">{{ t('common.confirm') }}</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import client from '../../../../api/client'

const { t } = useI18n()

const visible = ref(false)
const loading = ref(false)
const error = ref('')
const result = ref(null)
const onFill = ref(null)
const form = reactive({ address: '', port: 443, sni: '' })

// open(prefill, cb)：prefill = {address, port, sni}；cb(result) 决定把哪些哈希填进哪些字段。
function open(prefill, cb) {
  form.address = prefill.address || ''
  form.port = Number(prefill.port) > 0 ? Number(prefill.port) : 443
  form.sni = prefill.sni || ''
  result.value = null
  error.value = ''
  onFill.value = cb || null
  visible.value = true
}

async function probe() {
  if (!form.address) {
    ElMessage.warning(t('protoCenter.tls.pinnedProbeNeedAddr'))
    return
  }
  loading.value = true
  error.value = ''
  result.value = null
  try {
    const data = await client.post('/tools/tls-cert-hash', {
      address: form.address,
      port: String(form.port),
      sni: form.sni,
    })
    result.value = data
  } catch (e) {
    error.value = e?.response?.data?.message || e?.message || String(e)
  } finally {
    loading.value = false
  }
}

function fill() {
  if (onFill.value && result.value) onFill.value(result.value)
  visible.value = false
}

defineExpose({ open })
</script>

<style scoped>
.probe-result { margin-top: 10px; display: flex; flex-direction: column; gap: 6px; }
.probe-line { display: flex; align-items: center; gap: 6px; }
.probe-hash { font-family: monospace; font-size: 12px; word-break: break-all; }
</style>
