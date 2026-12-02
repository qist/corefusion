<template>
  <el-form label-width="140px" label-position="left">
    <!-- Security：none / Standard TLS / Reality，互斥（对齐 xray 下拉模型） -->
    <el-form-item :label="t('singbox.tls.security')">
      <el-select v-model="securityMode" style="width:100%" @change="onSecurityChange">
        <el-option :label="t('singbox.tls.none')" value="none" />
        <el-option :label="t('singbox.tls.standardTls')" value="tls" />
        <el-option v-if="realitySupported" :label="t('singbox.tls.reality')" value="reality" />
      </el-select>
      <div v-if="!realitySupported" class="hint warn-hint">{{ t('singbox.tls.realityProtocolOnly') }}</div>
      <div v-else-if="securityMode === 'reality' && !realityTransportOk" class="hint warn-hint">
        {{ t('singbox.tls.realityTransportOnly', { transport: model._transportType || 'TCP' }) }}
      </div>
      <div v-else class="hint">{{ t('singbox.tls.mutualExclusive') }}</div>
    </el-form-item>

    <!-- Standard TLS（证书模式） -->
    <template v-if="securityMode === 'tls'">
      <el-form-item :label="t('singbox.tls.serverName')">
        <el-input v-model="model._tlsServerName" :placeholder="t('singbox.tls.serverNamePlaceholder')" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.alpn')">
        <el-select v-model="model._tlsAlpn" style="width:100%" multiple clearable @change="emit">
          <el-option label="h2" value="h2" />
          <el-option label="http/1.1" value="http/1.1" />
          <el-option label="h3" value="h3" />
        </el-select>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.minVersion')">
        <el-select v-model="model._tlsMinVersion" style="width:100%" clearable @change="emit">
          <el-option label="" value="" />
          <el-option label="1.0" value="1.0" />
          <el-option label="1.1" value="1.1" />
          <el-option label="1.2" value="1.2" />
          <el-option label="1.3" value="1.3" />
        </el-select>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.maxVersion')">
        <el-select v-model="model._tlsMaxVersion" style="width:100%" clearable @change="emit">
          <el-option label="" value="" />
          <el-option label="1.0" value="1.0" />
          <el-option label="1.1" value="1.1" />
          <el-option label="1.2" value="1.2" />
          <el-option label="1.3" value="1.3" />
        </el-select>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.cipherSuites')">
        <el-select v-model="tlsCipherSuitesModel" style="width:100%" multiple clearable allow-create filterable :placeholder="t('singbox.tls.cipherSuitesPlaceholder')" @change="emit">
          <el-option v-for="cs in TLS_CIPHER_SUITES" :key="cs" :label="cs" :value="cs" />
        </el-select>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.curvePreferences')">
        <el-select v-model="model._tlsCurvePreferences" style="width:100%" multiple clearable @change="emit">
          <el-option v-for="c in curves" :key="c" :label="c" :value="c" />
        </el-select>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.handshakeTimeout')">
        <el-input v-model="model._tlsHandshakeTimeout" placeholder="5s" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.kernelTx')">
        <el-switch v-model="model._tlsKernelTx" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.kernelRx')">
        <el-switch v-model="model._tlsKernelRx" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.clientAuthentication')">
        <el-select v-model="model._tlsClientAuth" style="width:100%" clearable @change="emit">
          <el-option label="" value="" />
          <el-option label="no" value="no" />
          <el-option label="request" value="request" />
          <el-option label="require-any" value="require-any" />
          <el-option label="verify-if-given" value="verify-if-given" />
          <el-option label="require-and-verify" value="require-and-verify" />
        </el-select>
      </el-form-item>
      <el-form-item v-if="model._tlsClientAuth && model._tlsClientAuth !== 'no'" :label="t('singbox.tls.clientCertPathList')">
        <el-input v-model="model._tlsClientCertPath" type="textarea" :rows="2" :placeholder="t('singbox.tls.clientCertPathListHint')" @change="emit" />
      </el-form-item>
      <el-form-item v-if="model._tlsClientAuth && model._tlsClientAuth !== 'no'" :label="t('singbox.tls.clientCertSha256')">
        <el-input v-model="model._tlsClientCertSha256" type="textarea" :rows="2" :placeholder="t('singbox.tls.sha256Hint')" @change="emit" />
      </el-form-item>
      <el-form-item v-if="model._tlsClientAuth && model._tlsClientAuth !== 'no'" :label="t('singbox.tls.clientCertPubKeySha256')">
        <el-input v-model="model._tlsClientCertPubKeySha256" type="textarea" :rows="2" :placeholder="t('singbox.tls.sha256Hint')" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.ech')">
        <el-switch v-model="model._tlsEchEnabled" @change="emit" />
      </el-form-item>
      <!-- 443 SNI 分流显式开关：普通 TLS 没生成 ECH 也可以开启——开启后真实 SNI
           写入 443 分流，配置了 ECH 公共域名时一并写入；关闭/未开启都不添加。
           UDP 承载协议（QUIC）不走 443 TCP 分流，不展示开关。 -->
      <el-form-item v-if="!udpBasedTls" :label="t('singbox.tls.echSniInject')">
        <el-switch v-model="model._echSniInject" @change="emit" />
        <div class="hint">{{ t('singbox.tls.echSniInjectHint') }}</div>
      </el-form-item>
      <template v-if="model._tlsEchEnabled">
        <el-form-item :label="t('singbox.tls.echPublicDomain')">
          <el-input v-model="model._echPublicDomain" :placeholder="model._tlsServerName || t('singbox.tls.echPublicDomainPlaceholder')" @change="emit" />
          <div class="hint">{{ t('singbox.tls.echPublicDomainHint') }}</div>
        </el-form-item>
        <el-form-item :label="t('singbox.tls.echKey')">
          <el-input v-model="model._tlsEchKey" type="textarea" :rows="3" :placeholder="t('singbox.tls.echKeyHint')" @change="emit" />
          <div style="margin-top:4px">
            <el-button size="small" type="primary" @click="generateEchKeypair">{{ t('singbox.tls.generate') }}</el-button>
          </div>
        </el-form-item>
        <el-form-item :label="t('singbox.tls.echKeyPath')">
          <el-input v-model="model._tlsEchKeyPath" placeholder="/path/to/ech.key" @change="emit" />
        </el-form-item>
        <el-form-item :label="t('singbox.tls.echConfigPublic')">
          <el-input v-model="model._tlsEchConfigPublic" type="textarea" :rows="3" readonly />
          <div style="display:flex;gap:8px;margin-top:4px">
            <el-button size="small" @click="copyEchConfig">{{ t('singbox.tls.copy') }}</el-button>
            <div class="hint" style="margin:0">{{ t('singbox.tls.echConfigPublicHint') }}</div>
          </div>
        </el-form-item>
      </template>
      <!-- 客户端 uTLS 指纹（fp）：sing-box 入站没有 utls 字段，值存内部字段 _utlsFingerprint，
           写入分享链接的 fp 参数（不影响服务端行为）。与 xray 编辑器一样可自由选择。 -->
      <el-form-item :label="t('singbox.tls.utlsFingerprint')">
        <el-select v-model="model._utlsFingerprint" style="width:100%" clearable @change="emit">
          <el-option v-for="fp in utlsFingerprints" :key="fp" :label="fp" :value="fp" />
        </el-select>
        <div class="hint">{{ t('singbox.tls.utlsFingerprintHint') }}</div>
      </el-form-item>
      <!-- 证书来源：文件路径 / 证书内容（与 xray 编辑器同口径）；默认文件路径 -->
      <el-form-item :label="t('protoCenter.tls.certSource')">
        <el-radio-group v-model="tlsCertMode" @change="emit">
          <el-radio value="file">{{ t('protoCenter.tls.certSourceFile') }}</el-radio>
          <el-radio value="content">{{ t('protoCenter.tls.certSourceContent') }}</el-radio>
        </el-radio-group>
      </el-form-item>
      <!-- 证书选择：从证书中心选择 -->
      <el-form-item :label="t('singbox.tls.selectCert')">
        <el-select v-model="model._certId" style="width:100%" clearable @change="onCertSelect" :placeholder="t('singbox.tls.selectCertPlaceholder')">
          <el-option v-for="c in certificates" :key="c.id" :label="c.name + ' (' + c.domain + ')'" :value="c.id">
            <span>{{ c.name }}</span>
            <span style="color:#909399;margin-left:8px;font-size:12px">{{ c.domain }}</span>
          </el-option>
        </el-select>
      </el-form-item>
      <template v-if="tlsCertMode === 'file'">
        <el-form-item :label="t('singbox.tls.certPath')">
          <el-input v-model="model._tlsCertPath" :placeholder="t('singbox.tls.certPathPlaceholder')" @change="emit" />
        </el-form-item>
        <el-form-item :label="t('singbox.tls.keyPath')">
          <el-input v-model="model._tlsKeyPath" :placeholder="t('singbox.tls.keyPathPlaceholder')" @change="emit" />
        </el-form-item>
      </template>
      <template v-else>
        <el-form-item :label="t('protoCenter.tls.certificate')">
          <el-input v-model="model._tlsCertContent" type="textarea" :rows="4" placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----" @change="emit" />
        </el-form-item>
        <el-form-item :label="t('protoCenter.tls.key')">
          <el-input v-model="model._tlsKeyContent" type="textarea" :rows="4" placeholder="-----BEGIN EC PRIVATE KEY-----&#10;...&#10;-----END EC PRIVATE KEY-----" @change="emit" />
        </el-form-item>
      </template>
    </template>

    <!-- Reality（服务端：仅 handshake + private_key + short_id[] + max_time_difference） -->
    <template v-else-if="securityMode === 'reality'">
      <el-form-item :label="t('singbox.tls.handshakeServer')">
        <div style="display:flex;gap:8px;flex:1">
          <el-select v-model="_realityTarget" style="flex:1" filterable allow-create default-first-option @change="onRealityTargetChange" :placeholder="t('singbox.tls.handshakeServerPlaceholder')">
            <!-- 本地代理 Reality 服务器分组 -->
            <el-option-group v-if="localRealityServers.length > 0" :label="t('singbox.tls.localRealityGroup')">
              <el-option v-for="tgt in ALL_REALITY_TARGETS.filter(t => t.source === 'local')" :key="tgt.target" :label="tgt.target" :value="tgt.target">
                <span style="color:#67c23a">●</span>
                <span style="margin-left:6px">{{ tgt.target }}</span>
                <span style="color:#909399;margin-left:8px;font-size:12px">— {{ t('singbox.tls.serverNamesRandom') }}</span>
              </el-option>
            </el-option-group>
            <!-- 预设公共服务器分组 -->
            <el-option-group :label="t('singbox.tls.presetGroup')">
              <el-option v-for="tgt in ALL_REALITY_TARGETS.filter(t => t.source === 'preset')" :key="tgt.target" :label="tgt.sni + ' (' + tgt.target + ')'" :value="tgt.target" :disabled="isPresetSniUsed(tgt.sni)">
                <span>{{ tgt.sni }}</span>
                <span style="color:#909399;margin-left:8px;font-size:12px">{{ tgt.target }}</span>
                <el-tag v-if="isPresetSniUsed(tgt.sni)" size="small" type="warning" style="margin-left:8px">{{ t('singbox.tls.sniInUse') }}</el-tag>
              </el-option>
            </el-option-group>
          </el-select>
          <el-button size="small" @click="refreshRealityTarget">{{ t('singbox.tls.refresh') }}</el-button>
        </div>
        <div class="hint">{{ t('singbox.tls.handshakeServerHint') }}</div>
        <div v-if="unixOnlySites.length" class="hint warn-hint">
          {{ t('singbox.tls.unixOnlySitesHint', { sites: unixOnlySites.join('、') }) }}
        </div>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.serverName')">
        <div style="display:flex;gap:8px;flex:1">
          <el-input v-model="model._tlsServerName" :placeholder="t('singbox.tls.serverNamePlaceholder')" @change="onServerNameChange" style="flex:1" />
          <el-button size="small" :title="t('singbox.tls.serverNamesRandomTip')" @click="refreshRandomServerName">{{ t('singbox.tls.refresh') }}</el-button>
        </div>
        <div class="hint">{{ t('singbox.tls.serverNameSourceHint') }}</div>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.autoSni')">
        <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
          <el-switch v-model="model._autoSni" @change="emit" />
          <span class="hint" style="margin:0">{{ t('singbox.tls.autoSniHint') }}</span>
        </div>
        <el-alert
          v-if="model._autoSni !== false && nginxPPBlocked"
          type="warning" :closable="false" show-icon
          style="margin-top:8px" :title="t('singbox.tls.autoSniNginxBlocked')" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.handshakePort')">
        <el-input-number v-model="model._realityHandshakePort" :min="1" :max="65535" style="width:100%" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.handshakeDetour')">
        <DetourSelect v-model="model._realityHandshakeDetour" :server-id="serverId" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.handshakeBindInterface')">
        <InterfaceSelect v-model="model._realityHandshakeBindInterface" :server-id="serverId" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.handshakeConnectTimeout')">
        <el-input v-model="model._realityHandshakeConnectTimeout" placeholder="5s" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.handshakeTcpFastOpen')">
        <el-switch v-model="model._realityHandshakeTcpFastOpen" @change="emit" />
      </el-form-item>
      <el-form-item :label="t('singbox.tls.privateKey')">
        <div style="display:flex;gap:8px;flex:1">
          <el-input v-model="model._realityPrivateKey" @change="emit" />
          <el-button size="small" @click="genRealityKey">{{ t('singbox.tls.generate') }}</el-button>
        </div>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.publicKeyClient')">
        <div style="display:flex;gap:8px;flex:1">
          <el-input v-model="model._realityPublicKey" readonly />
          <el-button size="small" @click="copyPublicKey">{{ t('singbox.tls.copy') }}</el-button>
        </div>
        <div class="hint">{{ t('singbox.tls.publicKeyClientHint') }}</div>
      </el-form-item>
      <!-- 客户端 uTLS 指纹（fp）：sing-box 入站没有 utls 字段，值存内部字段 _utlsFingerprint，
           写入分享链接的 fp 参数（不影响服务端行为）。与 xray 编辑器一样可自由选择。 -->
      <el-form-item :label="t('singbox.tls.utlsFingerprint')">
        <el-select v-model="model._utlsFingerprint" style="width:100%" clearable @change="emit">
          <el-option v-for="fp in utlsFingerprints" :key="fp" :label="fp" :value="fp" />
        </el-select>
        <div class="hint">{{ t('singbox.tls.utlsFingerprintHint') }}</div>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.shortIds')">
        <el-input v-model="model._realityShortIds" type="textarea" :rows="2" :placeholder="t('singbox.tls.shortIdsPlaceholder')" @change="emit" />
        <el-button size="small" style="margin-top:4px" @click="genRandomShortId">{{ t('singbox.tls.generateRandomShortIds') }}</el-button>
      </el-form-item>
      <el-form-item :label="t('singbox.tls.maxTimeDiff')">
        <el-input v-model="model._realityMaxTimeDiff" :placeholder="t('singbox.tls.maxTimeDiffPlaceholder')" @change="emit" />
      </el-form-item>
    </template>
  </el-form>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import client from '../../../../../api/client'
import { REALITY_PROTOCOLS, REALITY_TRANSPORTS, TLS_CIPHER_SUITES } from '../utils/singboxDefaults'
import DetourSelect from './DetourSelect.vue'
import InterfaceSelect from './InterfaceSelect.vue'
import { collectUsedSnis as collectUsedSnisShared, mergeUsedSnis } from '../../utils/sniUsage'
import { loadLocalSniConfig, genLocalSniDomains, defaultLocalSniConfig } from '../../utils/localSni'
import { findCertByRef } from '../../utils/certbind'

const { t } = useI18n()
const props = defineProps({
  model: { type: Object, required: true },
  serverId: { type: Number, required: true },
  inbounds: { type: Array, default: () => [] },
  // 该节点上所有入站（xray + sing-box）已占用的 Server Names，由后端登记：
  // 编辑器自己只能看到本核心的入站，跨核心占用需要它（后端 /used-server-names）。
  usedServerNames: { type: Array, default: () => [] },
})
const emitFn = defineEmits(['update'])
function emit() { emitFn('update') }

// cipher_suites 下拉：el-select multiple 要数组，模型存换行串（与 build/parse 对齐）
const tlsCipherSuitesModel = computed({
  get: () => String(props.model._tlsCipherSuites || '').split('\n').map(s => s.trim()).filter(Boolean),
  set: (v) => { props.model._tlsCipherSuites = (v || []).join('\n'); emit() },
})

// 证书来源模式：默认文件路径（老数据/新建模型没写 _tlsCertMode 时也选中）
const tlsCertMode = computed({
  get: () => props.model._tlsCertMode || 'file',
  set: (v) => { props.model._tlsCertMode = v || 'file'; emit() },
})

// Generate a completely random domain name (for local Reality serverName)
function randomDomain() {
  const syllables = ['ab','ac','ad','af','ag','al','am','an','ap','ar','as','at','av','ba','be','bi','bo','bu','ca','ce','ci','co','da','de','di','do','du','ea','ed','el','em','en','ep','er','es','et','ev','ex','fa','fe','fi','fo','fu','ga','ge','gi','go','gu','ha','he','hi','ho','hu','id','if','in','ir','is','it','ka','ke','ki','ko','la','le','li','lo','lu','ma','me','mi','mo','mu','na','ne','ni','no','nu','ob','od','of','ok','ol','om','on','op','or','os','ot','pa','pe','pi','po','pu','ra','re','ri','ro','ru','sa','se','si','so','su','ta','te','ti','to','tu','ul','um','un','up','ur','us','ut','va','ve','vi','vo','wa','we','wi','wo','xu','ya','ye','yi','yu','za','ze','zi','zo']
  const tlds = ['com','net','org','io','info','dev','app','xyz','me','cc','top','site','online']
  let domain = ''
  const len = 2 + Math.floor(Math.random() * 3)
  for (let i = 0; i < len; i++) domain += syllables[Math.floor(Math.random() * syllables.length)]
  return domain + '.' + tlds[Math.floor(Math.random() * tlds.length)]
}

// Collect already-used SNI from other inbounds
// 本节点「其它入站」已占用的 SNI（共用 utils/sniUsage：按 id 排除自身，
// 口径为同节点互斥、跨节点允许重复）。
// 含后端登记的跨核心占用（sing-box 生成时也要避开 xray 入站已占的 SNI）。
function collectUsedSnis() {
  const map = collectUsedSnisShared(props.inbounds || [], props.model)
  return mergeUsedSnis(map, props.usedServerNames, props.model._id ?? null)
}

// 预设列表里的「已使用」标记数据源（本核心内存中的其它入站 + 后端登记的跨核心占用）
function isPresetSniUsed(sni) {
  const sn = String(sni || '').trim().toLowerCase()
  if (!sn) return false
  const map = collectUsedSnisShared(props.inbounds || [], props.model)
  mergeUsedSnis(map, props.usedServerNames, props.model._id ?? null)
  return map.has(sn)
}

// 证书中心证书列表
const certificates = ref([])

// uTLS 指纹候选项（与 sing-box 出站组件 SingboxOutboundTls.vue 保持一致）
const utlsFingerprints = ['chrome', 'firefox', 'edge', 'safari', '360', 'qq', 'ios', 'android', 'random', 'randomized']
// TLS 曲线候选项（option/tls.go CurvePreference）
const curves = ['P256', 'P384', 'P521', 'X25519', 'X25519MLKEM768']

// Reality 目标选择
const _realityTarget = ref('')

// 本地代理 Reality 握手服务器（来自 caddy/nginx 代理站点）
const localRealityServers = ref([])
// 只监听 unix socket 的 Reality 站点：sing-box 无法使用，用于给出提示
const unixOnlySites = ref([])

// 所有可用的 Reality 目标（预设 + 本地服务器）
// 预设公共服务器：与 xray 编辑器同源（面板 /system/reality-targets），
// 此前这里硬编码了 6 个，和 xray 侧的 12 个不一致（用户反馈"两个显示的预设不一样"）。
const realityPresets = ref([])
async function loadRealityTargets() {
  try {
    const data = await client.get('/system/reality-targets')
    const items = data?.items || (Array.isArray(data) ? data : [])
    realityPresets.value = items
      .filter(t => t && t.target)
      .map(t => ({ target: t.target, sni: t.sni || String(t.target).split(':')[0], source: 'preset' }))
  } catch { realityPresets.value = [] }
}

const ALL_REALITY_TARGETS = computed(() => {
  const presets = realityPresets.value
  const locals = localRealityServers.value.map(s => ({
    target: `127.0.0.1:${s.port}`,
    port: s.port,
    source: 'local',
    id: s.id,
  }))
  return [...locals, ...presets]
})

// 协议是否支持 Reality（仅 vless / vmess / trojan）
const realitySupported = computed(() => REALITY_PROTOCOLS.includes(props.model.type))
// 当前传输是否被 Reality 支持
const realityTransportOk = computed(() => REALITY_TRANSPORTS.includes(props.model._transportType || ''))

// Security 下拉模型：none / tls / reality（三者互斥）
const securityMode = computed(() => {
  if (props.model._realityEnabled && realitySupported.value) return 'reality'
  if (props.model._tlsEnabled) return 'tls'
  return 'none'
})

// UDP 承载协议（hysteria/hysteria2/tuic/wireguard）走 QUIC/UDP，443 的 TCP SNI
// 分流对它无意义：后端永不派生，前端也不展示「加入 443 SNI 分流」开关（避免误导）。
const udpBasedTls = computed(() =>
  ['hysteria', 'hysteria2', 'tuic', 'wireguard'].includes(String(props.model?.type || '').toLowerCase())
)

// 加载证书列表
async function loadCertificates() {
  try {
    const res = await client.get('/certificates', { params: { limit: 100 } })
    certificates.value = res?.items || []
    // 如果已有证书路径，尝试匹配证书ID（目录别名精确匹配，见 utils/certbind）
    if (props.model._tlsCertPath) {
      const found = findCertByRef(certificates.value, [props.model._tlsCertPath, props.model._tlsKeyPath])
      if (found) props.model._certId = found.id
    }
  } catch {}
}

// 加载本地代理 Reality 握手服务器
async function loadLocalRealityServers() {
  const servers = []
  unixOnlySites.value = []
  // 从 caddy 获取
  try {
    const caddySites = await client.get(`/node-servers/${props.serverId}/caddy/sites`)
    if (Array.isArray(caddySites)) {
      caddySites.filter(s => s.template === 'reality').forEach(s => {
        const port = parseInt((s.domain || ':9443').replace(/^:/, '')) || 9443
        // sing-box 只能连「不挂 proxy_protocol 的本地端口」：优先用站点配置的 sing-box 端口。
        const sbPort = parseInt(s.singbox_listen_port || '') || 0
        if (sbPort) {
          servers.push({ id: s.id, port: sbPort, source: 'caddy' })
          return
        }
        unixOnlySites.value.push(`:${port}`)
      })
    }
  } catch {}
  // 从 nginx 获取
  try {
    const nginxSites = await client.get(`/node-servers/${props.serverId}/nginx/sites`)
    if (Array.isArray(nginxSites)) {
      nginxSites.filter(s => s.template === 'reality').forEach(s => {
        // sing-box 只能连「不挂 proxy_protocol 的本地端口」：
        // Reality 站点里带 PROXY Protocol 的入口（unix socket / listen_port）是给 Xray 的，
        // sing-box 必须用单独的 singbox_listen_port。
        const sbPort = parseInt(s.singbox_listen_port || '') || 0
        if (sbPort) {
          servers.push({ id: s.id, port: sbPort, source: 'nginx' })
          return
        }
        const sock = String(s.listen_socket || '').trim().replace(/^unix:\/\//, '').replace(/^unix:/, '')
        unixOnlySites.value.push(sock || `:${s.listen_port || '9443'}`)
      })
    }
  } catch {}
  localRealityServers.value = servers
}

// 证书选择事件
async function onCertSelect(certId) {
  if (!certId) {
    props.model._tlsCertPath = ''
    props.model._tlsKeyPath = ''
    props.model._tlsCertContent = ''
    props.model._tlsKeyContent = ''
    props.model._certId = ''
    emit()
    return
  }
  // certId may be number or string; find with loose comparison
  const cert = certificates.value.find(c => c.id == certId)
  if (!cert) return
  if ((props.model._tlsCertMode || 'file') === 'content') {
    // 内容模式：列表接口不下发 PEM/私钥 → 按需从下载接口取；取不到退回文件路径模式
    try {
      const [certPem, keyPem] = await Promise.all([fetchCertPem(cert.id, 'cert'), fetchCertPem(cert.id, 'key')])
      props.model._tlsCertContent = certPem
      props.model._tlsKeyContent = keyPem
      emit()
      return
    } catch {
      props.model._tlsCertMode = 'file'
    }
  }
  props.model._tlsCertPath = cert.fullchain_path || cert.cert_path || ''
  props.model._tlsKeyPath = cert.key_path || ''
  // Auto-fill server name from cert domain if empty
  if (cert.domain && !props.model._tlsServerName) {
    props.model._tlsServerName = cert.domain
  }
  emit()
}

// fetchCertPem 从下载接口按需取回 PEM（列表接口按安全要求不下发证书内容与私钥）。
async function fetchCertPem(certId, format) {
  const pem = await client.get(`/certificates/${certId}/download`, {
    params: { format },
    responseType: 'text',
    suppressErrorMessage: true,
  })
  const text = typeof pem === 'string' ? pem : ''
  if (!text.includes('-----BEGIN')) throw new Error('certificate content unavailable')
  return text
}

// Reality 目标选择事件
function onRealityTargetChange(target) {
  if (!target) return
  const tgt = ALL_REALITY_TARGETS.value.find(rt => rt.target === target)
  if (tgt) {
    if (tgt.source === 'local') {
      // 本地 Reality 服务器：连接地址为 127.0.0.1，SNI 优先固定前缀域名（speedtest.<域名>），
      // 功能关闭或取不到基础域名时回退随机域名。
      // sing-box 的 REALITY 不支持 PROXY Protocol，本地入口也特意不带 proxy_protocol。
      props.model._realityHandshakeServer = '127.0.0.1'
      props.model._realityHandshakePort = parseInt(tgt.target.split(':')[1]) || 443
      const used = collectUsedSnis()
      const generated = genLocalSniDomains(1, used, localSniCfg.value, randomDomain)
      let d = generated[0] || ''
      if (!d) {
        let attempts = 0
        d = randomDomain()
        while (used.has(d.toLowerCase()) && attempts < 50) { d = randomDomain(); attempts++ }
      }
      props.model._tlsServerName = d
    } else {
      // 公共预设服务器：地址和 SNI 相同
      props.model._realityHandshakeServer = tgt.sni
      props.model._realityHandshakePort = parseInt(tgt.target.split(':')[1]) || 443
      props.model._tlsServerName = tgt.sni
    }
  } else {
    // 自定义目标，尝试提取域名
    const parts = target.split(':')
    props.model._realityHandshakeServer = parts[0]
    props.model._realityHandshakePort = parseInt(parts[1]) || 443
    props.model._tlsServerName = parts[0]
  }
  // 验证 SNI 唯一性
  validateSniUnique()
  emit()
}

// Regenerate random domain for local Reality serverName
function refreshRandomServerName() {
  const used = collectUsedSnis()
  const generated = genLocalSniDomains(1, used, localSniCfg.value, randomDomain)
  let d = generated[0] || ''
  if (!d) {
    let attempts = 0
    d = randomDomain()
    while (used.has(d.toLowerCase()) && attempts < 50) { d = randomDomain(); attempts++ }
  }
  props.model._tlsServerName = d
  emit()
}

// 验证 SNI 唯一性（同一服务器上不能重复使用相同的 SNI，否则路由冲突）
function validateSniUnique() {
  const mySni = (props.model._tlsServerName || '').trim().toLowerCase()
  if (!mySni || !props.inbounds) return true
  
  // 收集其他入站已使用的 SNI
  const usedByOthers = new Map()
  props.inbounds.forEach((ib, idx) => {
    if (ib === props.model) return // 跳过自己
    if (!ib._realityEnabled) return
    const otherSni = (ib._tlsServerName || '').trim().toLowerCase()
    if (otherSni && otherSni === mySni) {
      usedByOthers.set(otherSni, ib.tag || ib._remark || `#${idx + 1}`)
    }
  })
  
  if (usedByOthers.size > 0) {
    ElMessage.warning(t('singbox.tls.sniConflict', { sni: mySni, tag: usedByOthers.values().next().value }))
    return false
  }
  return true
}

// Server Name 手动编辑时触发 SNI 验证
function onServerNameChange() {
  validateSniUnique()
  emit()
}

// 「换一个/自动选」时可用的预设：排除已被本节点其它入站占用的 SNI；全部占用时退回全量，
// 否则会随机挑到已用 SNI（用户反馈「换一个握手服务器会选中已使用的」）。
function freeRealityPresets() {
  const all = ALL_REALITY_TARGETS.value.filter(t => t.source === 'preset')
  const free = all.filter(t => !isPresetSniUsed(t.sni))
  return free.length ? free : all
}

// 刷新 Reality 目标（随机换一个未被占用的）
function refreshRealityTarget() {
  const presets = freeRealityPresets()
  if (!presets.length) return
  const tgt = presets[Math.floor(Math.random() * presets.length)]
  _realityTarget.value = tgt.target
  onRealityTargetChange(tgt.target)
}

function onSecurityChange(val) {
  if (val === 'reality') {
    props.model._tlsEnabled = true
    props.model._realityEnabled = true
    // 启用 Reality 后清空标准证书字段，避免同时存在
    props.model._tlsCertPath = ''
    props.model._tlsKeyPath = ''
    // 自动选择随机预设握手服务器
    autoSelectRealityTarget()
    // 自动生成 short_id（keypair 需要异步调用 API，单独触发）
    genRandomShortId()
    // 自动生成 keypair
    genRealityKey()
  } else if (val === 'tls') {
    props.model._tlsEnabled = true
    props.model._realityEnabled = false
    resetReality()
  } else {
    props.model._tlsEnabled = false
    props.model._realityEnabled = false
    resetReality()
  }
  emit()
}

// 自动选择随机预设握手服务器（不选本地，因为本地需要先配置代理站点）
function autoSelectRealityTarget() {
  const presets = freeRealityPresets()
  if (!presets.length) return
  const tgt = presets[Math.floor(Math.random() * presets.length)]
  _realityTarget.value = tgt.target
  // 公共预设服务器：地址和 SNI 相同
  props.model._realityHandshakeServer = tgt.sni
  props.model._realityHandshakePort = parseInt(tgt.target.split(':')[1]) || 443
  props.model._tlsServerName = tgt.sni
}

function resetReality() {
  props.model._realityHandshakeServer = ''
  props.model._realityHandshakePort = 443
  props.model._realityPrivateKey = ''
  props.model._realityPublicKey = ''
  props.model._realityShortIds = ''
  props.model._realityMaxTimeDiff = ''
  _realityTarget.value = ''
}

// 初始化 Reality 目标显示
function initRealityTarget() {
  const server = props.model._realityHandshakeServer
  const port = props.model._realityHandshakePort || 443
  // 本地 Reality 服务器
  if (server === '127.0.0.1') {
    _realityTarget.value = `127.0.0.1:${port}`
    return
  }
  const sni = props.model._tlsServerName
  if (!sni) return
  // 优先匹配 SNI
  const match = ALL_REALITY_TARGETS.value.find(t => t.sni === sni)
  if (match) {
    _realityTarget.value = match.target
  } else if (server) {
    _realityTarget.value = server + ':' + port
  }
}

// 由私钥推导公钥并回填：sing-box 入站（服务端）不接受 public_key 字段，
// 历史数据里没存公钥时，重新打开编辑器会看不到「公钥（客户端）」。
// x25519 私钥可推导公钥，交给后端算（internal/reality.PublicKeyFromPrivate）。
async function ensureRealityPublicKey() {
  if (!props.model._realityEnabled) return
  if (props.model._realityPublicKey) return
  const pk = String(props.model._realityPrivateKey || '').trim()
  if (!pk) return
  try {
    const data = await client.post(`/node-servers/${props.serverId}/binaries/reality-public-key`, { private_key: pk })
    const pub = data?.publicKey || data?.password || ''
    if (pub) props.model._realityPublicKey = pub
  } catch {}
}

watch(
  () => [props.model._realityEnabled, props.model._realityPrivateKey],
  () => { ensureRealityPublicKey() },
  { immediate: true }
)

// 本地 Reality 自动 SNI 配置（面板 system_settings: reality.local_sni）
const localSniCfg = ref(defaultLocalSniConfig())

// 节点 443 分流方式：sing-box 1.6 起已移除入站 PROXY 协议支持，不能收 PROXY 头。
// - 面板打包的 nginx（带 stream_pp_var 补丁）可按域名把 sing-box 的规则设为 off，
//   与 xray 共用 443；
// - 旧版/官方 nginx 的 proxy_protocol 是 listen 组级别的，全局开启时后端会跳过
//   sing-box 的 SNI 派生规则，这里提示用户升级或改用 Caddy。
const nginxPPBlocked = ref(false)
async function loadSniSplitState() {
  nginxPPBlocked.value = false
  try {
    const st = await client.get(`/node-servers/${props.serverId}/proxy/status`)
    const active = String((st && (st.active_proxy || st.type)) || '').toLowerCase()
    if (active !== 'nginx') return
    const caps = (st && st.nginx && st.nginx.capabilities) || []
    const s = await client.get(`/node-servers/${props.serverId}/nginx/settings`)
    nginxPPBlocked.value = !!(s && s.stream_proxy_protocol) && !caps.includes('stream_pp_var')
  } catch { nginxPPBlocked.value = false }
}

// 组件挂载时加载证书和本地 Reality 服务器
onMounted(() => {
  loadCertificates()
  loadLocalRealityServers()
  loadRealityTargets()
  loadLocalSniConfig().then(c => { localSniCfg.value = c })
  loadSniSplitState()
  initRealityTarget()
})

// 用 sing-box generate reality-keypair 生成（服务端只需 private_key，public_key 给客户端/分享用）
// ECH：sing-box generate ech-keypair <plain_server_name>（服务端密钥 + 公开 ECHConfigList）
async function generateEchKeypair() {
  // public_name 用「ECH 公共域名」（留空=真实 SNI，旧行为）：内外分离时客户端
  // 外层明文 SNI 是它，真实域名才被隐藏。
  const pub = String(props.model._echPublicDomain || '').trim()
  const sni = pub || String(props.model._tlsServerName || '').trim()
  if (!sni) {
    ElMessage.warning(t('singbox.tls.echNeedServerName'))
    return
  }
  try {
    const data = await client.post(`/node-servers/${props.serverId}/binaries/ech-keypair`, { server_name: sni })
    props.model._tlsEchKey = data?.echKeys || ''
    props.model._tlsEchConfigPublic = data?.echConfig || ''
    props.model._tlsEchEnabled = true
    emit()
    ElMessage.success(t('singbox.tls.echKeypairGenerated'))
  } catch { /* client 拦截器已提示错误 */ }
}

async function genRealityKey() {
  if (securityMode.value !== 'reality') onSecurityChange('reality')
  try {
    const data = await client.post(`/node-servers/${props.serverId}/binaries/reality-key`)
    if (data && data.privateKey) {
      props.model._realityPrivateKey = data.privateKey
      props.model._realityPublicKey = data.publicKey || ''
      genRandomShortId()
      emit()
      ElMessage.success(t('singbox.tls.keypairGenerated'))
    }
  } catch (e) {
    ElMessage.error(t('singbox.tls.generateFailed', { msg: e.message || e }))
  }
}

function copyPublicKey() {
  copyToClipboard(String(props.model._realityPublicKey || ''), t('singbox.tls.generateKeyFirst'))
}

function copyEchConfig() {
  copyToClipboard(String(props.model._tlsEchConfigPublic || ''), t('singbox.tls.generateKeyFirst'))
}

function copyToClipboard(text, emptyWarning) {
  if (!text) { ElMessage.warning(emptyWarning); return }
  const ta = document.createElement('textarea')
  ta.value = text
  document.body.appendChild(ta)
  ta.select()
  try { document.execCommand('copy'); ElMessage.success(t('singbox.tls.copied')) } catch { ElMessage.error(t('singbox.users.copyError')) }
  document.body.removeChild(ta)
}

function genRandomShortId() {
  const ids = ['']
  for (let i = 0; i < 12; i++) {
    const len = Math.random() > 0.5 ? 8 : 16
    ids.push(Array.from(crypto.getRandomValues(new Uint8Array(len / 2))).map(b => b.toString(16).padStart(2, '0')).join(''))
  }
  props.model._realityShortIds = ids.join('\n')
  emit()
}
</script>

<style scoped>
.hint { color: #909399; font-size: 12px; margin-top: 4px; }
.warn-hint { color: #e6a23c; }
</style>