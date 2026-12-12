<template>
  <el-form label-width="140px" label-position="left">
    <!-- 带宽 -->
    <el-divider content-position="left">{{ t('singbox.protocol.hysteria2.bandwidth') }}</el-divider>
    <el-form-item :label="t('singbox.protocol.hysteria2.upMbps')">
      <el-input v-model="model.up_mbps" placeholder="100" @change="emit" />
    </el-form-item>
    <el-form-item :label="t('singbox.protocol.hysteria2.downMbps')">
      <el-input v-model="model.down_mbps" placeholder="100" @change="emit" />
    </el-form-item>
    <el-form-item :label="t('singbox.protocol.hysteria2.ignoreClientBw')">
      <el-switch v-model="model.ignore_client_bandwidth" @change="emit" />
      <div class="hint">{{ t('singbox.protocol.hysteria2.ignoreClientBwHint') }}</div>
    </el-form-item>

    <!-- 混淆 -->
    <el-divider content-position="left">{{ t('singbox.protocol.hysteria2.obfsSection') }}</el-divider>
    <el-form-item :label="t('singbox.protocol.hysteria2.obfsType')">
      <el-select v-model="model._hy2ObfsType" clearable style="width:100%" @change="onObfsTypeChange">
        <el-option label="Salamander" value="salamander" />
        <el-option label="Gecko" value="gecko" />
      </el-select>
    </el-form-item>
    <el-form-item v-if="model._hy2ObfsType" :label="t('singbox.protocol.hysteria2.obfsPassword')">
      <div style="display:flex;gap:8px;flex:1">
        <el-input v-model="model._hy2ObfsPassword" @change="emit" />
        <el-button size="small" @click="genObfsPassword">{{ t('singbox.tls.generate') }}</el-button>
      </div>
    </el-form-item>
    <template v-if="model._hy2ObfsType === 'gecko'">
      <el-form-item :label="t('singbox.protocol.hysteria2.obfsMinPacketSize')">
        <el-input-number v-model="model._hy2ObfsMinPacketSize" :min="0" :max="1200" style="width:100%" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.protocol.hysteria2.obfsMaxPacketSize')">
        <div style="display:flex;gap:8px;width:100%">
          <el-input-number v-model="model._hy2ObfsMaxPacketSize" :min="0" :max="1200" style="flex:1" @change="emit" />
          <el-button size="small" text @click="randomGeckoSize">↻</el-button>
        </div>
      </el-form-item>
    </template>

    <!-- 伪装 -->
    <el-divider content-position="left">{{ t('singbox.protocol.hysteria2.masquerade') }}</el-divider>
    <el-form-item :label="t('singbox.protocol.hysteria2.masqueradeType')">
      <el-select v-model="model._hy2MasqType" style="width:100%" @change="emit">
        <el-option :label="t('singbox.protocol.hysteria2.masqNone')" value="none" />
        <el-option :label="t('singbox.protocol.hysteria2.masqProxy')" value="proxy" />
        <el-option :label="t('singbox.protocol.hysteria2.masqFile')" value="file" />
        <el-option :label="t('singbox.protocol.hysteria2.masqString')" value="string" />
      </el-select>
    </el-form-item>
    <template v-if="model._hy2MasqType === 'proxy'">
      <el-form-item :label="t('singbox.protocol.hysteria2.masqUrl')">
        <el-input v-model="model._hy2MasqUrl" placeholder="https://example.com" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.protocol.hysteria2.masqRewriteHost')">
        <el-switch v-model="model._hy2MasqRewriteHost" @change="emit" />
      </el-form-item>
    </template>
    <el-form-item v-if="model._hy2MasqType === 'file'" :label="t('singbox.protocol.hysteria2.masqDirectory')">
      <el-input v-model="model._hy2MasqDirectory" placeholder="/var/www/html" @change="emit" />
    </el-form-item>
    <template v-if="model._hy2MasqType === 'string'">
      <el-form-item :label="t('singbox.protocol.hysteria2.masqStatusCode')">
        <el-input-number v-model="model._hy2MasqStatusCode" :min="0" :max="599" style="width:100%" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.protocol.hysteria2.masqContent')">
        <el-input v-model="model._hy2MasqContent" type="textarea" :rows="3" @change="emit" />
      </el-form-item>
    </template>

    <!-- BBR & Debug -->
    <el-divider content-position="left">{{ t('singbox.protocol.hysteria2.advanced') }}</el-divider>
    <el-form-item :label="t('singbox.protocol.hysteria2.bbrProfile')">
      <el-select v-model="model._hy2BbrProfile" clearable style="width:100%" @change="emit">
        <el-option label="" value="" />
        <el-option label="Standard" value="standard" />
        <el-option label="Conservative" value="conservative" />
        <el-option label="Aggressive" value="aggressive" />
      </el-select>
    </el-form-item>
    <el-form-item :label="t('singbox.protocol.hysteria2.brutalDebug')">
      <el-switch v-model="model._hy2BrutalDebug" @change="emit" />
    </el-form-item>

    <!-- QUIC 参数 -->
    <el-divider content-position="left">{{ t('singbox.protocol.hysteria2.quicSection') }}</el-divider>
    <el-form-item :label="t('singbox.protocol.hysteria2.initialPacketSize')">
      <el-input-number v-model="model._hy2InitialPacketSize" :min="0" style="width:100%" @change="emit" />
    </el-form-item>
    <el-form-item :label="t('singbox.protocol.hysteria2.disablePathMtu')">
      <el-switch v-model="model._hy2DisablePathMtu" @change="emit" />
    </el-form-item>
    <el-form-item :label="t('singbox.protocol.hysteria2.idleTimeout')">
      <el-input v-model="model._hy2IdleTimeout" placeholder="30s" @change="emit" />
    </el-form-item>
    <el-form-item :label="t('singbox.protocol.hysteria2.keepAlivePeriod')">
      <el-input v-model="model._hy2KeepAlivePeriod" placeholder="10s" @change="emit" />
    </el-form-item>
    <el-form-item :label="t('singbox.protocol.hysteria2.streamRecvWindow')">
      <el-input v-model="model._hy2StreamRecvWindow" placeholder="8MB" @change="emit" />
    </el-form-item>
    <el-form-item :label="t('singbox.protocol.hysteria2.connRecvWindow')">
      <el-input v-model="model._hy2ConnRecvWindow" placeholder="20MB" @change="emit" />
    </el-form-item>
    <el-form-item :label="t('singbox.protocol.hysteria2.maxConcurrentStreams')">
      <el-input-number v-model="model._hy2MaxConcurrentStreams" :min="0" style="width:100%" @change="emit" />
    </el-form-item>

    <!-- Realm (P2P 代理) -->
    <el-divider content-position="left">
      <div style="display:flex;align-items:center;gap:8px">
        <span>{{ t('singbox.protocol.hysteria2.realmSection') }}</span>
        <el-switch v-model="model._hy2RealmEnabled" size="small" @change="emit" />
      </div>
    </el-divider>
    <template v-if="model._hy2RealmEnabled">
      <el-form-item :label="t('singbox.protocol.hysteria2.realmServerUrl')">
        <el-input v-model="model._hy2RealmServerUrl" placeholder="https://realm.example.com" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.protocol.hysteria2.realmToken')">
        <div style="display:flex;gap:8px;flex:1">
          <el-input v-model="model._hy2RealmToken" @change="emit" />
          <el-button size="small" @click="model._hy2RealmToken = generatePsk(); emit()">{{ t('singbox.tls.generate') }}</el-button>
        </div>
      </el-form-item>
      <el-form-item :label="t('singbox.protocol.hysteria2.realmId')">
        <div style="display:flex;gap:8px;flex:1">
          <el-input v-model="model._hy2RealmId" @change="emit" />
          <el-button size="small" @click="model._hy2RealmId = genRandomId(12); emit()">{{ t('singbox.tls.generate') }}</el-button>
        </div>
      </el-form-item>
      <el-form-item :label="t('singbox.protocol.hysteria2.realmStunServers')">
        <el-input v-model="model._hy2RealmStunServers" placeholder="stun:stun.l.google.com:19302,stun:stun1.l.google.com:19302" @change="emit" />
        <div class="hint">{{ t('singbox.protocol.hysteria2.realmStunServersHint') }}</div>
      </el-form-item>
      <el-form-item :label="t('singbox.protocol.hysteria2.realmStunDnsServer')">
        <el-input v-model="model._hy2RealmStunDnsServer" placeholder="udp://dns.google:53" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.protocol.hysteria2.realmIpVersion')">
        <el-select v-model="model._hy2RealmIpVersion" style="width:100%" @change="emit">
          <el-option label="Auto" :value="0" />
          <el-option label="IPv4" :value="4" />
          <el-option label="IPv6" :value="6" />
        </el-select>
      </el-form-item>
      <el-form-item :label="t('singbox.protocol.hysteria2.realmHttpClientTag')">
        <el-input v-model="model._hy2RealmHttpClientTag" placeholder="outbound tag, e.g. http-out" @change="emit" />
      </el-form-item>

      <!-- Port Mapping -->
      <el-form-item :label="t('singbox.protocol.hysteria2.realmPortMapping')">
        <el-switch v-model="model._hy2RealmPortMappingEnabled" @change="emit" />
      </el-form-item>
      <template v-if="model._hy2RealmPortMappingEnabled">
        <el-form-item :label="t('singbox.protocol.hysteria2.realmPmTimeout')">
          <el-input v-model="model._hy2RealmPortMappingTimeout" placeholder="10s" @change="emit" />
        </el-form-item>
        <el-form-item :label="t('singbox.protocol.hysteria2.realmPmLifetime')">
          <el-input v-model="model._hy2RealmPortMappingLifetime" placeholder="10m" @change="emit" />
        </el-form-item>
      </template>
    </template>
  </el-form>
</template>

<script setup>
// Hysteria2 协议专属设置（通用 Listen/Users/TLS 由容器层提供）
import { useI18n } from 'vue-i18n'
import { generatePassword, genRandomId } from '../utils/singboxDefaults'
import { generatePsk } from '../../utils/credentials'
import { randomSalamanderPacketSize } from '../../utils/salamander'
const { t } = useI18n()
const props = defineProps({ model: { type: Object, required: true } })
const emitFn = defineEmits(['update'])
function emit() { emitFn('update') }

function genObfsPassword() {
  props.model._hy2ObfsPassword = generatePassword(32)
  emit()
}

// Auto-generate obfs password when type is selected
function onObfsTypeChange(val) {
  if (val && !props.model._hy2ObfsPassword) {
    props.model._hy2ObfsPassword = generatePassword(32)
  }
  emit()
}

// 随机生成一组新的合法包长（每次不同）
function randomGeckoSize() {
  const random = randomSalamanderPacketSize()
  props.model._hy2ObfsMinPacketSize = random.min
  props.model._hy2ObfsMaxPacketSize = random.max
  emit()
}
</script>

<style scoped>
.hint { color: #909399; font-size: 12px; margin-top: 4px; }
</style>
