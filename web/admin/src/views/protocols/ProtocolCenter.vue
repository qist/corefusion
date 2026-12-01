<template>
  <div>
    <!-- Core Detail View -->
    <div v-if="selectedCore">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:16px">
        <div style="display:flex;align-items:center;gap:12px">
          <span style="font-size:20px">{{ getCoreIcon(selectedCore) }}</span>
          <span style="font-size:18px;font-weight:600">{{ getCoreLabel(selectedCore) }}</span>
          <el-tag v-if="svc.binary_installed" :type="svc.state==='running'?'success':(svc.state==='crashed'?'danger':'info')" size="small">
            {{ svc.state==='running'?t('protoCenter.status.running'):svc.state==='crashed'?t('protoCenter.status.crashed'):svc.state==='stopped'?t('protoCenter.status.stopped'):t('protoCenter.status.unknown') }}
          </el-tag>
          <el-tag v-else type="danger" size="small">{{ t('protoCenter.status.notInstalled') }}</el-tag>
        </div>
        <el-button plain @click="goBack">{{ t('protoCenter.status.backToCenter') }}</el-button>
      </div>

      <!-- Status Bar -->
      <el-card shadow="hover" style="margin-bottom:16px" body-style="padding:12px 20px">
        <div style="display:flex;align-items:center;gap:24px;font-size:13px;flex-wrap:wrap">
          <div style="display:flex;gap:6px;align-items:center">
            <span style="color:#909399">{{ t('protoCenter.status.version') }}</span>
            <span v-if="!svc.binary_installed" style="color:#f56c6c;cursor:pointer" @click="showVersions">{{ t('protoCenter.status.notInstalled') }}</span>
            <el-tooltip v-else :content="svc.version" placement="bottom">
              <el-link type="primary" @click="showVersions" style="max-width:none;white-space:normal">{{ svc.version || '...' }}</el-link>
            </el-tooltip>
          </div>
          <div style="display:flex;gap:6px;align-items:center" v-if="svc.state==='running'">
            <span style="color:#909399">PID</span><span>{{ svc.pid }}</span>
            <span style="color:#909399;margin-left:8px">{{ t('protoCenter.status.cpu') }}</span><span>{{ svc.cpu?.toFixed(1) }}%</span>
            <span style="color:#909399;margin-left:8px">{{ t('protoCenter.status.memory') }}</span><span>{{ fmtSize(svc.mem) }}</span>
            <span style="color:#909399;margin-left:8px">{{ t('protoCenter.status.uptime') }}</span><span>{{ fmtUptime(svc.uptime) }}</span>
            <span style="color:#909399;margin-left:8px">{{ t('protoCenter.status.startTime') }}</span><span>{{ fmtTime(svc.started_at) }}</span>
          </div>
          <div style="margin-left:auto;display:flex;gap:8px">
            <template v-if="!svc.binary_installed">
              <el-button type="primary" size="small" :loading="acting" @click="showVersions">{{ t('protoCenter.status.install') }}</el-button>
            </template>
            <template v-else>
              <el-button v-if="svc.state==='stopped' || svc.state==='crashed'" type="success" size="small" :loading="acting" @click="doStart">{{ t('protoCenter.status.start') }}</el-button>
              <el-button v-else-if="svc.state==='running'" type="danger" size="small" :loading="acting" @click="doStop">{{ t('protoCenter.status.stop') }}</el-button>
              <el-button v-else type="info" size="small" disabled>{{ t('common.loading') }}</el-button>
              <el-button size="small" :loading="acting" @click="doRestart" :disabled="svc.state==='unknown'">{{ t('protoCenter.status.restart') }}</el-button>
              <el-button type="warning" size="small" plain @click="showVersions">{{ t('protoCenter.status.switchVersion') }}</el-button>
            </template>
          </div>
        </div>
      </el-card>

      <!-- Section Nav + Content -->
      <el-card shadow="never">
        <!-- Section Tabs -->
        <div style="display:flex;gap:4px;margin-bottom:16px;flex-wrap:wrap;border-bottom:1px solid var(--el-border-color-lighter);padding-bottom:12px">
          <div
            v-for="s in sections"
            :key="s.key"
            class="sec-tab"
            :class="{ active: activeSection === s.key }"
            @click="switchSection(s.key)"
          >{{ s.label }}</div>
        </div>

        <!-- Section Content -->
        <div v-if="activeSection">
          <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:16px">
            <span style="font-size:15px;font-weight:600">{{ getLabel(activeSection) }}</span>
            <div style="display:flex;align-items:center;gap:10px">
              <!-- 用真实核心二进制校验「当前会下发的完整配置」（sing-box check / xray -test） -->
              <span v-if="validateResult" :style="{fontSize:'12px', color: validateResult.ok ? '#67c23a' : '#f56c6c'}">
                {{ validateResult.text }}
              </span>
              <el-button size="small" :loading="validating" @click="validateConfig">
                {{ t('protoCenter.validate.btn') }}
              </el-button>
              <!-- endpoints 与 inbounds/outbounds 一样由各自的编辑器直接落库（endpoint_configs / inbound_configs），
                   这里再保存会把列表整份写回 core_configs 的文档段 → 与端点表重复并在运行时复活已停用端点 -->
              <div v-if="activeSection !== '_preview' && !isSelfSavingSection(activeSection)">
                <el-button size="small" @click="resetSection">{{ t('common.reset') }}</el-button>
                <el-button size="small" type="primary" :loading="saving" @click="saveSection">{{ t('common.save') }}</el-button>
              </div>
            </div>
          </div>
          <!-- Component -->
          <component
            v-if="getComp(activeSection)"
            :is="getComp(activeSection)"
            :key="serverId + '/' + selectedCore + '/' + activeSection"
            :data="secData"
            :core-type="selectedCore"
            :server-id="serverId"
            :section-key="activeSection"
            :full-config="fullConfig"
            @update="onUpdate"
            @saved="onSectionSaved"
          />
          <!-- Fallback JSON -->
          <el-input v-else v-model="secJson" type="textarea" :rows="14" @change="onJsonChange" />
        </div>
      </el-card>

      <!-- Version Dialog -->
      <el-dialog v-model="verVisible" :title="t('protoCenter.switchVersion.dialogTitle')" width="600" :close-on-click-modal="!downloading">
        <div v-if="downloading" style="text-align:center;padding:40px 20px">
          <el-icon class="is-loading" :size="32" color="#409eff"><Loading /></el-icon>
          <div style="margin-top:16px;font-size:14px;color:#606266">{{ downloadProgress }}</div>
        </div>
        <div v-else v-loading="verLoading" style="min-height:80px">
          <div v-if="!releases.length && !verLoading" style="text-align:center;color:#999;padding:16px">{{ t('protoCenter.switchVersion.noVersions') }}</div>
          <div style="display:flex;flex-wrap:wrap;gap:8px">
            <div v-for="r in releases" :key="r.version" class="ver-card" :class="{ 'ver-card-current': r.version === svc.version }" @click="doDownload(r)">
              <div style="display:flex;justify-content:space-between;width:100%">
                <span style="font-size:11px" :style="{color:r.prerelease?'#67c23a':'#409eff'}">{{ r.prerelease?'Pre-Release':'Stable' }}</span>
                <el-tag v-if="r.version === svc.version && svc.binary_installed" size="small" type="success">{{ t('protoCenter.switchVersion.current') }}</el-tag>
              </div>
              <div style="font-size:13px;font-weight:600;margin-top:2px">{{ r.version }}</div>
            </div>
          </div>
        </div>
      </el-dialog>
    </div>

    <!-- Core Selection -->
    <div v-else>
      <h2 style="margin-bottom:20px">{{ t('protoCenter.title') }}</h2>
      <div style="display:flex;gap:24px;justify-content:center;margin-top:60px;flex-wrap:wrap">
        <div v-for="c in cores" :key="c.type" class="core-card" @click="selectCore(c.type)">
          <div style="text-align:center;padding:20px 40px">
            <div style="font-size:36px;margin-bottom:12px">{{ c.icon }}</div>
            <div style="font-size:18px;font-weight:600;margin-bottom:8px">{{ c.label }}</div>
            <div style="font-size:13px;color:#909399">{{ c.desc }}</div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, onUnmounted, computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Loading } from '@element-plus/icons-vue'
import client from '../../api/client'

import XrayLog from './sections/XrayLog.vue'
import XrayDns from './sections/XrayDns.vue'
import XrayRouting from './sections/XrayRouting.vue'
import XrayInbounds from './sections/XrayInbounds.vue'
import XrayOutbounds from './sections/XrayOutbounds.vue'
import XrayPolicy from './sections/XrayPolicy.vue'
import XrayStats from './sections/XrayStats.vue'
import XrayMetrics from './sections/XrayMetrics.vue'
import XrayFakeDns from './sections/XrayFakeDns.vue'
import XrayObservatory from './sections/XrayObservatory.vue'
import XrayApi from './sections/XrayApi.vue'
import XrayBurstObs from './sections/XrayBurstObs.vue'
import XrayVersion from './sections/XrayVersion.vue'
import XrayGeodata from './sections/XrayGeodata.vue'
import SingboxLog from './sections/SingboxLog.vue'
import SingboxDns from './sections/SingboxDns.vue'
import SingboxRoute from './sections/SingboxRoute.vue'
import SingboxInbounds from './sections/SingboxInbounds.vue'
import SingboxOutbounds from './sections/SingboxOutbounds.vue'
import SingboxExperimental from './sections/SingboxExperimental.vue'
import SingboxEndpoints from './sections/SingboxEndpoints.vue'
import SingboxServices from './sections/SingboxServices.vue'
import SingboxNtp from './sections/SingboxNtp.vue'
import SingboxJsonSection from './sections/SingboxJsonSection.vue'
import JsonPreview from './sections/JsonPreview.vue'
import { useRoute } from 'vue-router'
import { useQueryState } from '../../composables/useQueryState'

const { t } = useI18n()
const route = useRoute()

const props = defineProps({
  serverId: { type: Number, required: true }
})

// API base path: always node-server-scoped
const apiBase = computed(() => `/node-servers/${props.serverId}/protocols`)

const cores = [
  { type:'xray', label:'Xray', icon:'⚡', desc:t('protoCenter.cores.xrayDesc') },
  { type:'singbox', label:'sing-box', icon:'📦', desc:t('protoCenter.cores.singboxDesc') },
  // hysteria2 / tuic 独立核心已下线：协议由 sing-box 承载（入站/订阅/流量闭环完整）
]

function getSections() {
  return {
    xray: [
      {key:'log',label:t('protoCenter.sections.log')},{key:'api',label:t('protoCenter.sections.api')},{key:'dns',label:t('protoCenter.sections.dns')},{key:'routing',label:t('protoCenter.sections.routing')},{key:'policy',label:t('protoCenter.sections.policy')},
      {key:'inbounds',label:t('protoCenter.sections.inbounds')},{key:'outbounds',label:t('protoCenter.sections.outbounds')},
      {key:'stats',label:t('protoCenter.sections.stats')},{key:'metrics',label:t('protoCenter.sections.metrics')},
      {key:'fakedns',label:t('protoCenter.sections.fakedns')},{key:'observatory',label:t('protoCenter.sections.observatory')},{key:'burstObservatory',label:t('protoCenter.sections.burstObservatory')},
      {key:'version',label:t('protoCenter.sections.version')},{key:'geodata',label:t('protoCenter.sections.geodata')},{key:'_preview',label:t('protoCenter.sections.preview')},
    ],
    singbox: [
      {key:'log',label:t('protoCenter.sections.log')},{key:'dns',label:t('protoCenter.sections.dns')},{key:'ntp',label:t('protoCenter.sections.ntp')},{key:'route',label:t('protoCenter.sections.route')},
      {key:'inbounds',label:t('protoCenter.sections.inbounds')},{key:'outbounds',label:t('protoCenter.sections.outbounds')},
      {key:'endpoints',label:t('protoCenter.sections.endpoints')},{key:'services',label:t('protoCenter.sections.services')},
      {key:'certificate',label:t('protoCenter.sections.certificate')},{key:'certificate_providers',label:t('protoCenter.sections.certificateProviders')},
      {key:'http_clients',label:t('protoCenter.sections.httpClients')},{key:'network_namespaces',label:t('protoCenter.sections.networkNamespaces')},
      {key:'experimental',label:t('protoCenter.sections.experimental')},
      {key:'_preview',label:t('protoCenter.sections.preview')},
    ],
  }
}

const COMPS = {
  xray: {log:XrayLog,api:XrayApi,dns:XrayDns,routing:XrayRouting,policy:XrayPolicy,inbounds:XrayInbounds,outbounds:XrayOutbounds,stats:XrayStats,metrics:XrayMetrics,fakedns:XrayFakeDns,observatory:XrayObservatory,burstObservatory:XrayBurstObs,version:XrayVersion,geodata:XrayGeodata,_preview:JsonPreview},
  singbox: {log:SingboxLog,dns:SingboxDns,ntp:SingboxNtp,route:SingboxRoute,inbounds:SingboxInbounds,outbounds:SingboxOutbounds,endpoints:SingboxEndpoints,services:SingboxServices,certificate:SingboxJsonSection,certificate_providers:SingboxJsonSection,http_clients:SingboxJsonSection,network_namespaces:SingboxJsonSection,experimental:SingboxExperimental,_preview:JsonPreview},
}

// 这些段由组件自己 PUT 落库，协议中心不显示 Save/Reset 按钮。
// 它们 emit('update') 后必须同步回写 fullConfig，否则切走再切回时
// switchSection() 会从初次加载的旧对象重建表单（只有整页刷新才看到新值）。
const SELF_SAVING_SECTIONS = ['inbounds', 'outbounds', 'routing', 'endpoints']
function isSelfSavingSection(k) { return SELF_SAVING_SECTIONS.includes(k) }

const selectedCore = ref('')
// 顶层 section 选择与 URL query 双向同步（刷新后恢复到原 section）。
// 子标签（inbounds/outbounds 等）本就用 useQueryState 记忆，这里补齐父级 section，
// 否则刷新会丢掉 section、回到刚进入协议中心（未选 section）的状态。
const activeSection = useQueryState('section', '')
const fullConfig = ref({})
const secData = ref(null)
// Latest normalized output emitted by the section component. Never written back
// into secData: section components deep-watch props.data and re-emit on every
// change, so echoing the emitted object into secData creates an infinite
// render loop that freezes the page.
const secOutput = ref(undefined)
const secJson = ref('')
const saving = ref(false)
const validating = ref(false)
const validateResult = ref(null)

// 用真实核心二进制校验「当前会下发的完整配置」：面板会先按相同链路生成配置
// （含分段合并、历史字段迁移、endpoints/stats 补全），再跑 sing-box check /
// xray -test。能发现语法检查看不到的字段问题（未知字段会让核心直接 FATAL）。
async function validateConfig() {
  validating.value = true
  validateResult.value = null
  try {
    const res = await client.post(`${apiBase.value}/${selectedCore.value}/validate`, {})
    const ver = res?.version ? `（${res.version}）` : ''
    const text = res?.checked === false
      ? t('protoCenter.validate.skipped')
      : t('protoCenter.validate.pass') + ver
    validateResult.value = { ok: true, text }
    ElMessage.success(text)
  } catch (e) {
    const msg = e?.response?.data?.message || e?.message || t('common.failed')
    validateResult.value = { ok: false, text: t('protoCenter.validate.failed') }
    ElMessageBox.alert(msg, t('protoCenter.validate.failed'), { dangerouslyUseHTMLString: false, customStyle: { maxWidth: '640px' } }).catch(() => {})
  } finally {
    validating.value = false
  }
}

const svc = reactive({service_id:0,state:'unknown',binary_installed:false,version:'',pid:0,cpu:0,mem:0})
const acting = ref(false)
const verVisible = ref(false)
const verLoading = ref(false)
const releases = ref([])
const downloading = ref(false)
const downloadProgress = ref('')
let timer = null

const sections = ref([])

function getCoreIcon(t){return cores.find(c=>c.type===t)?.icon||''}
function getCoreLabel(t){return cores.find(c=>c.type===t)?.label||t}
function getLabel(k){return sections.value.find(s=>s.key===k)?.label||k}
function getComp(k){return COMPS[selectedCore.value]?.[k]||null}
function fmtSize(b){if(!b)return'-';return b<1024?b+'B':b<1048576?(b/1024).toFixed(0)+'KB':(b/1048576).toFixed(1)+'MB'}
function fmtTime(ts){if(!ts||ts==='0001-01-01T00:00:00Z')return'-';return new Date(ts).toLocaleString()}
function fmtUptime(s){if(!s)return'-';const d=Math.floor(s/86400),h=Math.floor(s%86400/3600),m=Math.floor(s%3600/60);let r='';if(d>0)r+=d+t('protoCenter.status.days')+' ';if(h>0)r+=h+t('protoCenter.status.hours')+' ';r+=m+t('protoCenter.status.minutes');return r.trim()}

// 核心选择按节点独立记忆（与 nginx/caddy 的 active_proxy 一样是节点级状态）。
// 以前用全局 key `active_core`，在面板节点选了 sing-box 后打开别的节点也变成
// sing-box —— 每个节点的核心是各自独立的，不能互相污染。
function coreKey(id){return `active_core.${id || 'local'}`}
function rememberCore(id,t){localStorage.setItem(coreKey(id),t)}
function forgetCore(id){localStorage.removeItem(coreKey(id))}
function rememberedCore(id){
  // 旧版本全局 key 迁移一次到当前节点，迁移后删除全局 key
  const legacy=localStorage.getItem('active_core')
  if(legacy){
    if(!localStorage.getItem(coreKey(id))&&cores.some(c=>c.type===legacy))rememberCore(id,legacy)
    localStorage.removeItem('active_core')
  }
  const v=localStorage.getItem(coreKey(id))
  return v&&cores.some(c=>c.type===v)?v:''
}

async function selectCore(t){
  selectedCore.value=t
  activeSection.value=''
  // 切换核心 = 换了一套配置，上一次的「校验配置」结果随之失效，必须清空，
  // 否则切到 xray 还会残留 sing-box 的「校验通过（sing-box version …）」。
  validateResult.value=null
  sections.value=getSections()[t]||[]
  rememberCore(props.serverId,t)
  await loadConfig(t)
  await fetchStatus()
}
function goBack(){selectedCore.value='';activeSection.value='';forgetCore(props.serverId)}

function switchSection(k){
  activeSection.value=k
  secOutput.value=undefined
  const d=fullConfig.value[k]
  if(k==='_preview'){secData.value=fullConfig.value;secJson.value=JSON.stringify(fullConfig.value,null,2);return}
  if(d===undefined){const arraySections=['inbounds','outbounds','rules','servers','balancers','services','certificate_providers','http_clients','network_namespaces'];secData.value=arraySections.includes(k)?[]:{}}
  else{secData.value=d}
  secJson.value=JSON.stringify(secData.value,null,2)
}

function onUpdate(d){
  secOutput.value=d
  secData.value=d
  // 自保存段不经过 saveSection()，那里没有 fullConfig 回写；这里补上，
  // 避免 fullConfig 长期停留在 loadConfig() 首次读取的旧副本。
  if (isSelfSavingSection(activeSection.value)) {
    if (d === null) delete fullConfig.value[activeSection.value]
    else fullConfig.value[activeSection.value] = d
  }
  secJson.value=d===null?'null (disabled)':JSON.stringify(d,null,2)
}
// 子组件直接写库并自行回读后发出的事件（如地区导入）。这类数据没经过
// saveSection()，必须在这里刷新权威副本；同时清掉 secOutput，避免之后点
// 保存时把导入前的旧 normalized 输出重新写回去。
function onSectionSaved(d){
  secOutput.value=undefined
  secData.value=d
  if (activeSection.value && activeSection.value !== '_preview') {
    if (d === null) delete fullConfig.value[activeSection.value]
    else fullConfig.value[activeSection.value] = d
  }
  secJson.value=d===null?'null (disabled)':JSON.stringify(d,null,2)
}
function onJsonChange(v){try{secData.value=JSON.parse(v);secOutput.value=undefined}catch{}}
function resetSection(){switchSection(activeSection.value);ElMessage.success(t('common.reset'))}

async function saveSection(){
  if(activeSection.value==='_preview')return
  saving.value=true
  try{
    const payload=secOutput.value!==undefined?secOutput.value:secData.value
    if(payload===null){
      delete fullConfig.value[activeSection.value]
      await client.put(`${apiBase.value}/${selectedCore.value}`,fullConfig.value)
    } else {
      await client.put(`${apiBase.value}/${selectedCore.value}/section/${activeSection.value}`,payload)
      fullConfig.value[activeSection.value]=payload
    }
    // inbounds/outbounds/routing are hot-updated via Xray gRPC API by their
    // own component logic — do NOT restart the core for these sections.
    const hotSections = ['routing','inbounds','outbounds']
    if(hotSections.includes(activeSection.value)){
      ElMessage.success(t('protoCenter.messages.saved'))
    } else if(svc.state==='running'){
      try{
        await client.post(`/node-servers/${props.serverId}/control`,{core_type:selectedCore.value,action:'restart'})
      }catch{}
      ElMessage.success(t('protoCenter.messages.savedAndRestarted'))
    } else {
      ElMessage.success(t('protoCenter.messages.saved'))
    }
  }catch{ElMessage.error(t('protoCenter.messages.saveFailed'))}finally{saving.value=false}
}

async function loadConfig(ct){try{fullConfig.value=await client.get(`${apiBase.value}/${ct}`)||{}}catch{fullConfig.value={}}}

async function fetchStatus(){
  if(!selectedCore.value)return
  try{
    // Use node-server-scoped status API
    const data=await client.get(`/node-servers/${props.serverId}/status`)
    const cores=data?.cores||[]
    const s=cores.find(x=>x.core_type===selectedCore.value)
    // Also fetch installed binaries to get version info even when not running
    let binaryInstalled=false,version=''
    try{
      const binData=await client.get(`/node-servers/${props.serverId}/binaries`)
      const bins=binData?.binaries||[]
      const bin=bins.find(b=>b.core_type===selectedCore.value)
      if(bin){binaryInstalled=true;version=bin.version||''}
    }catch{}
    // 后端 /node-servers/:id/status 返回的字段名是 cpu_usage/mem_usage_bytes/uptime_seconds/started_at
    //（proto CoreStatus 的 json tag），不是 cpu/mem/uptime —— 此前读错名导致状态栏
    // CPU 恒 0、内存/运行时间/启动时间全为空。
    // 该接口只上报「在管进程」：核心已停止时列表里没有该条目。装了二进制就按 stopped
    // 处理（否则会一直显示「加载中…」，也不会有「启动」按钮，只能去核心进程页启动）。
    let state = (s && s.state) ? s.state : (binaryInstalled ? 'stopped' : 'unknown')
    if(s)Object.assign(svc,{service_id:0,state,binary_installed:binaryInstalled,version:version||s.version||'',pid:s.pid||0,cpu:s.cpu_usage||0,mem:s.mem_usage_bytes||0,uptime:s.uptime_seconds||0,started_at:s.started_at?new Date(s.started_at*1000).toISOString():0});else Object.assign(svc,{service_id:0,state,binary_installed:binaryInstalled,version:version,pid:0,cpu:0,mem:0,uptime:0,started_at:0})
  }catch{}
}

async function doStart(){
  acting.value=true
  try{
    await client.post(`/node-servers/${props.serverId}/control`,{core_type:selectedCore.value,action:'start'})
    ElMessage.success(t('protoCenter.messages.started'));fetchStatus()
  }catch{ElMessage.error(t('protoCenter.messages.startFailed'))}finally{acting.value=false}
}
async function doStop(){
  await ElMessageBox.confirm(t('protoCenter.messages.stopConfirm'),t('common.confirm'))
  acting.value=true
  try{
    await client.post(`/node-servers/${props.serverId}/control`,{core_type:selectedCore.value,action:'stop'})
    ElMessage.success(t('protoCenter.messages.stopped'));fetchStatus()
  }catch{ElMessage.error(t('protoCenter.messages.stopFailed'))}finally{acting.value=false}
}
async function doRestart(){
  acting.value=true
  try{
    await client.post(`/node-servers/${props.serverId}/control`,{core_type:selectedCore.value,action:'restart'})
    ElMessage.success(t('protoCenter.messages.restarted'));fetchStatus()
  }catch{ElMessage.error(t('protoCenter.messages.restartFailed'))}finally{acting.value=false}
}

async function showVersions(){verVisible.value=true;verLoading.value=true;try{const d=await client.get(`/node-servers/${props.serverId}/binaries/releases`,{params:{core_type:selectedCore.value,limit:20,offset:0}});const items=Array.isArray(d)?d:(d.items||[]);releases.value=items.map(r=>({...r,prerelease:r.prerelease??isOdd(r.version)}))}catch{releases.value=[]}finally{verLoading.value=false}}

// Check if a version is already installed on this server
async function checkInstalledVersion(version){try{const data=await client.get(`/node-servers/${props.serverId}/binaries`);const bins=data?.binaries||[];return!!bins.find(b=>b.core_type===selectedCore.value&&b.version===version)}catch{return false}}
function isOdd(v){const p=(v||'').replace(/^v/,'').split('.');const n=parseInt(p[p.length-1]);return!isNaN(n)&&n%2!==0}
async function doDownload(r){
  await ElMessageBox.confirm(t('protoCenter.switchVersion.downloadConfirm', { version: r.version }),t('common.confirm'))
  downloading.value=true
  downloadProgress.value=t('protoCenter.switchVersion.downloading', { version: r.version })
  try{
    // Install binary — the backend (Installer.Install) automatically stops & restarts
    // the core process after replacing the binary, so no manual start needed here.
    await client.post(`/node-servers/${props.serverId}/binaries/install`,{core_type:selectedCore.value,version:r.version})
    downloadProgress.value=t('protoCenter.switchVersion.downloadedStarting')
    // Poll for status update — wait for the async install to complete and restart the core
    await new Promise(resolve=>setTimeout(resolve,2000))
    for(let i=0;i<15;i++){
      try{
        const data=await client.get(`/node-servers/${props.serverId}/status`)
        const s=(data?.cores||[]).find(x=>x.core_type===selectedCore.value)
        if(s&&s.state==='running'){
          ElMessage.success(t('protoCenter.switchVersion.updateDone'))
          verVisible.value=false
          fetchStatus()
          return
        }
      }catch(e){console.warn('Poll status warning:',e)}
      await new Promise(resolve=>setTimeout(resolve,1000))
    }
    ElMessage.warning(t('protoCenter.switchVersion.downloadDoneButNotRunning'))
    verVisible.value=false
    fetchStatus()
  }catch(e){
    console.error('Download failed:',e)
    ElMessage.error(t('protoCenter.switchVersion.downloadFailed'))
    verVisible.value=false
  }finally{
    downloading.value=false
  }
}

// 切换/新建节点后 props.serverId 变化，必须重新拉取配置 —— 否则 fullConfig/secData
// 还留着上一个（已创建）节点的参数：打开新节点的 section 显示的是别人的值（“记忆”），
// 或显示空对象让人误以为“没自动生成默认值”（2026-10-09）。
watch(() => props.serverId, async (id, old) => {
  if (!id || id === old) return
  // 切换节点：核心选择是**节点级**状态（与代理 active_proxy 一致），
  // 不能沿用上一个节点的选择 —— 恢复该节点自己记住的核心，没有就回到核心选择页。
  const sec = activeSection.value
  fullConfig.value = {}
  secData.value = null
  secOutput.value = undefined
  secJson.value = ''
  selectedCore.value = ''
  activeSection.value = ''
  const s = rememberedCore(id)
  if (s) {
    await selectCore(s)             // 按新 serverId 重新 loadConfig + fetchStatus
    if (sec && sections.value.some(x => x.key === sec)) switchSection(sec)
  }
})
onMounted(async ()=>{
  const s=rememberedCore(props.serverId)
  // 记住进入时 URL 里的 section（可能在 selectCore 重置前失效，先捕获）
  const sec=String(route.query.section??'')
  if(s&&cores.some(c=>c.type===s)){
    await selectCore(s)
    if(sec&&sections.value.some(x=>x.key===sec))switchSection(sec)
    // URL 里的 section 与当前核心不匹配（如核心从 xray 换成 singbox）→ 清掉，避免渲染空 section
    else if(activeSection.value)activeSection.value=''
  }
  timer=setInterval(fetchStatus,10000)
})
onUnmounted(()=>{if(timer)clearInterval(timer)})
</script>

<style scoped>
.core-card{cursor:pointer;transition:all .2s;width:260px;background:var(--el-bg-color);border:1px solid var(--el-border-color-lighter);border-radius:8px;box-shadow:0 2px 12px rgba(0,0,0,.06)}
.core-card:hover{border-color:#409eff;transform:translateY(-4px);box-shadow:0 8px 24px rgba(64,158,255,.15)}
.sec-tab{padding:8px 14px;cursor:pointer;border-radius:4px;font-size:13px;color:var(--el-text-color-regular);transition:all .15s}
.sec-tab:hover{background:var(--el-fill-color-light);color:var(--el-color-primary)}
.sec-tab.active{background:var(--el-color-primary-light-9);color:var(--el-color-primary);font-weight:600}
.ver-card{width:calc(16.66% - 8px);min-width:100px;padding:10px;border:1px solid #dcdfe6;border-radius:6px;cursor:pointer;text-align:center;transition:all .2s}
.ver-card:hover{border-color:#409eff;background:#ecf5ff}
.ver-card-current{border-color:#67c23a;background:#f0f9eb}
</style>
