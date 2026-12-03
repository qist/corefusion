<template>
  <div>
    <h2 style="margin-bottom:20px">Caddy {{ t('proxy.management') }}</h2>

    <!-- Port conflict warning -->
    <el-alert v-if="nginxRunning" type="warning" :closable="false" show-icon style="margin-bottom:16px">
      Nginx {{ t('proxy.isRunning') }}，{{ t('proxy.portConflictHint') }}
    </el-alert>

    <!-- Status Card -->
    <el-card shadow="hover" style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <div style="display:flex;align-items:center;gap:12px">
            <span style="font-size:18px;font-weight:600">Caddy</span>
            <el-tag v-if="proxyInfo.installed" :type="proxyInfo.status==='running'?'success':'info'" size="small">
              {{ proxyInfo.status }}
            </el-tag>
            <el-tag v-else type="danger" size="small">{{ t('proxy.notInstalled') }}</el-tag>
          </div>
          <div style="display:flex;gap:8px">
            <el-button size="small" type="danger" plain @click="$emit('back')">{{ t('proxy.switch') }}</el-button>
          </div>
        </div>
      </template>
      <el-row :gutter="24">
        <el-col :span="12">
          <div style="display:flex;flex-direction:column;gap:10px;font-size:13px">
            <div style="display:flex;justify-content:space-between">
              <span style="color:#909399">{{ t('proxy.version') }}</span>
              <span style="font-weight:600">{{ proxyInfo.version }}</span>
            </div>
            <div style="display:flex;justify-content:space-between">
              <span style="color:#909399">{{ t('proxy.path') }}</span>
              <span style="font-weight:600;font-size:12px">{{ proxyInfo.path }}</span>
            </div>
            <template v-if="guardian.state && guardian.state !== 'no_guardian'">
              <el-divider style="margin:4px 0" />
              <div style="display:flex;align-items:center;gap:12px;margin-bottom:8px">
                <span style="color:#909399;font-size:13px">{{ t('proxy.autoRestart') }}</span>
                <el-switch v-model="guardianConfig.autoRestart" @change="saveGuardianConfig" />
                <el-input-number v-model="guardianConfig.maxRestarts" :min="1" :max="100" size="small" style="width:100px" @change="saveGuardianConfig" />
                <span style="font-size:12px;color:#909399">{{ t('proxy.maxRestarts') }}</span>
              </div>
              <div style="display:flex;gap:16px;font-size:13px">
                <div style="display:flex;gap:6px;align-items:center">
                  <span style="color:#909399">{{ t('proxy.restartStatus') }}</span>
                  <el-tag :type="guardian.current_restarts > 0 ? 'warning' : 'success'" size="small">
                    {{ guardian.current_restarts > 0 ? (t('proxy.restarted')) : (t('proxy.normal')) }}
                  </el-tag>
                </div>
                <div style="display:flex;gap:6px;align-items:center">
                  <span style="color:#909399">{{ t('proxy.restartCount') }}</span>
                  <span>{{ guardian.current_restarts }}/{{ guardian.max_restarts }}</span>
                </div>
                <div v-if="guardian.last_crash_at && guardian.last_crash_at !== '0001-01-01T00:00:00Z'" style="display:flex;gap:6px;align-items:center">
                  <span style="color:#909399">{{ t('proxy.lastCrash') }}</span>
                  <span style="color:#F56C6C">{{ formatTime(guardian.last_crash_at) }}</span>
                </div>
              </div>
            </template>
          </div>
        </el-col>
        <el-col :span="12">
          <div style="display:flex;gap:8px;flex-wrap:wrap">
            <template v-if="!proxyInfo.installed">
              <el-button type="primary" :loading="releasesLoading" @click="showReleases">{{ t('proxy.download') }}</el-button>
            </template>
            <template v-else>
<el-button v-if="proxyInfo.status!=='running'" type="success" :disabled="nginxRunning" @click="proxyAction('start')">{{ t('proxy.start') }}</el-button>
<el-button v-else type="danger" @click="proxyAction('stop')">{{ t('proxy.stop') }}</el-button>
              <el-button @click="proxyAction('restart')">{{ t('proxy.restart') }}</el-button>
              <el-button type="warning" plain @click="showReleases">{{ t('proxy.switchVersion') }}</el-button>
              <el-button plain @click="viewConfig">{{ t('proxy.viewConfig') }}</el-button>
            </template>
          </div>
        </el-col>
      </el-row>
    </el-card>

    <!-- WAF Master Switch -->
    <el-card shadow="hover" style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <span style="font-weight:600">{{ t('proxy.wafEnabled') }}</span>
          <el-switch v-model="wafMasterEnabled" :loading="wafStatusSaving" @change="saveWafMasterSwitch" />
        </div>
      </template>
      <div v-if="wafMasterEnabled" style="font-size:13px;color:#67C23A">
        {{ t('proxy.wafEnabledHintCaddy') }}
      </div>
      <div v-else style="font-size:13px;color:#909399">
        {{ t('proxy.wafDisabledHintCaddy') }}
      </div>
    </el-card>

    <!-- Log Output Mode -->
    <el-card style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <span style="font-weight:600">{{ t('proxy.logOutputMode') }}</span>
          <el-button type="primary" size="small" :loading="logModeSaving" @click="saveCaddyLogMode">{{ t('common.save') }}</el-button>
        </div>
      </template>
      <el-radio-group v-model="caddyLogMode" @change="onCaddyLogModeChange">
        <el-radio-button value="file">{{ t('proxy.logToFile') }}</el-radio-button>
        <el-radio-button value="off">{{ t('proxy.logOff') }}</el-radio-button>
      </el-radio-group>
      <div style="margin-top:8px;font-size:12px;color:#909399">
        {{ caddyLogModeHint }}
      </div>
    </el-card>

    <!-- SNI Routing -->
    <el-card style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <div style="display:flex;align-items:center;gap:12px">
            <span>SNI {{ t('proxy.routing') }}</span>
            <el-switch v-model="sniSettings.enabled" @change="onSNIToggle" />
          </div>
          <div v-if="sniSettings.enabled" style="display:flex;gap:8px;align-items:center">
            <el-button size="small" type="primary" @click="showAddSNI">+ SNI {{ t('proxy.rule') }}</el-button>
          </div>
        </div>
      </template>
      <template v-if="sniSettings.enabled">
        <el-alert
          type="info"
          :closable="false"
          show-icon
          style="margin-bottom:16px"
          :title="t('proxy.sniAutoDerivedHint')"
        />
        <div style="display:flex;gap:16px;align-items:flex-end;flex-wrap:wrap;margin-bottom:16px">
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">SNI {{ t('proxy.listenPort') }}</div>
            <el-input v-model="sniSettings.listen_port" size="small" style="width:100px" placeholder="443" />
          </div>
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.localHttpsPort') }}</div>
            <el-input v-model="sniSettings.local_port" size="small" style="width:100px" placeholder="8443" />
          </div>
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.sniDefaultBackend') }}</div>
            <el-autocomplete
              v-model="sniSettings.default_target"
              :fetch-suggestions="querySniDefault"
              size="small"
              style="width:200px"
              clearable
              :placeholder="sniDefaultPlaceholder"
            >
              <template #default="{ item }">
                <span>{{ item.label }}</span>
              </template>
            </el-autocomplete>
            <div style="font-size:11px;color:#909399;margin-top:2px">{{ t('proxy.sniDefaultBackendHint') }}</div>
          </div>
          <el-button size="small" type="success" @click="saveSNISettings">{{ t('common.save') }}</el-button>
          <el-button v-if="sniSettings.enabled" size="small" type="warning" @click="batchMigrate">{{ t('proxy.batchMigrate') }}</el-button>
        </div>
        <!-- Proxy Protocol Rules -->
        <div style="margin-bottom:16px;padding:12px;background:#f5f7fa;border-radius:4px">
          <div style="font-size:12px;color:#909399;margin-bottom:8px">Proxy Protocol {{ t('proxy.allowRules') }}</div>
          <div v-for="(rule, idx) in sniSettings.proxy_protocol_rules" :key="idx" style="display:flex;gap:8px;margin-bottom:6px;align-items:center">
            <el-input v-model="sniSettings.proxy_protocol_rules[idx]" size="small" style="width:250px" placeholder="127.0.0.0/8" />
            <el-button size="small" type="danger" plain @click="sniSettings.proxy_protocol_rules.splice(idx, 1)">-</el-button>
          </div>
          <el-button size="small" @click="sniSettings.proxy_protocol_rules.push('')">+ {{ t('common.add') }}</el-button>
          <el-button size="small" type="success" @click="saveSNISettings" style="margin-left:8px">{{ t('common.save') }}</el-button>
        </div>
        <el-table v-if="!isMobile" :data="sniPagedList" stripe size="small">
          <el-table-column prop="domain" :label="t('proxy.sniDomain')" min-width="160" />
          <el-table-column :label="t('proxy.target')" min-width="160">
            <template #default="{row}">{{ row.sni_target || row.upstream }}</template>
          </el-table-column>
          <el-table-column label="PP" width="60">
            <template #default="{row}"><el-tag v-if="ppVersionLabel(row) !== '-'" size="small">{{ ppVersionLabel(row) }}</el-tag><span v-else>-</span></template>
          </el-table-column>
          <el-table-column :label="t('common.actions')" width="160">
            <template #default="{row}">
              <div style="display:inline-flex;gap:6px">
                <el-button size="small" @click="editSite(row)">{{ t('common.edit') }}</el-button>
                <el-button size="small" type="danger" plain @click="deleteSite(row)">{{ t('common.delete') }}</el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
        <MobileCards v-else :rows="sniPagedList" title-field="domain" :fields="sniCardFields">
          <template #actions="{ row }">
            <el-button size="small" @click="editSite(row)">{{ t('common.edit') }}</el-button>
            <el-button size="small" type="danger" plain @click="deleteSite(row)">{{ t('common.delete') }}</el-button>
          </template>
        </MobileCards>
        <PaginationBar v-model:page="sniPage" v-model:page-size="sniSize" :total="sniTotal" />
        <div style="margin-top:12px;font-size:12px;color:#909399">
          {{ t('proxy.sniFallback') }}: {{ sniDefaultEffective }}
        </div>
      </template>
    </el-card>

    <!-- L4 Routing -->
    <el-card style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <span>L4 {{ t('proxy.routing') }}</span>
          <el-button size="small" @click="showAddSite('l4')">+ L4</el-button>
        </div>
      </template>
      <el-table v-if="!isMobile" :data="l4PagedList" stripe size="small">
        <el-table-column :label="t('common.status')" width="70">
          <template #default="{row}">
            <el-switch v-model="row.enabled" size="small" @change="toggleSite(row)" />
          </template>
        </el-table-column>
        <el-table-column prop="domain" :label="t('common.name')" width="120" />
        <el-table-column :label="t('site.upstream')" min-width="140">
          <template #default="{row}">{{ row.upstream }}</template>
        </el-table-column>
        <el-table-column :label="t('protoCenter.port')" width="80">
          <template #default="{row}">:{{ row.path }}</template>
        </el-table-column>
        <el-table-column :label="t('protoCenter.protocol')" width="80">
          <template #default="{row}">{{ (row.l4_protocol).toUpperCase() }}</template>
        </el-table-column>
        <el-table-column :label="t('common.actions')" width="160">
          <template #default="{row}">
            <div style="display:inline-flex;gap:6px">
              <el-button size="small" @click="editSite(row)">{{ t('common.edit') }}</el-button>
              <el-button size="small" type="danger" plain @click="deleteSite(row)">{{ t('common.delete') }}</el-button>
            </div>
          </template>
        </el-table-column>
      </el-table>
      <MobileCards v-else :rows="l4PagedList" title-field="domain" :fields="l4CardFields">
        <template #actions="{ row }">
          <span style="font-size:12px;color:#909399">{{ t('common.enabled') }}</span>
          <el-switch v-model="row.enabled" size="small" @change="toggleSite(row)" />
          <el-button size="small" @click="editSite(row)">{{ t('common.edit') }}</el-button>
          <el-button size="small" type="danger" plain @click="deleteSite(row)">{{ t('common.delete') }}</el-button>
        </template>
      </MobileCards>
      <PaginationBar v-model:page="l4Page" v-model:page-size="l4Size" :total="l4Total" />
    </el-card>

    <!-- HTTP Site List -->
    <el-card style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <span>{{ t('proxy.sites') }}</span>
          <div style="display:flex;gap:8px">
            <el-button size="small" @click="showAddSite('http')">+ HTTP</el-button>
            <el-button size="small" @click="showAddSite('websocket')">+ WS</el-button>
            <el-button size="small" @click="showAddSite('grpc')">+ gRPC</el-button>
            <el-button size="small" @click="showAddSite('static')">+ Static</el-button>
            <el-button v-if="isLocal" size="small" type="primary" @click="showPanelProxy">{{ t('proxy.proxyPanel') }}</el-button>
            <el-button v-if="isLocal" size="small" type="primary" plain @click="showForwardProxy('subscription_forward')">{{ t('proxy.templateSubscriptionForward') }}</el-button>
            <el-button v-if="isLocal" size="small" type="primary" plain @click="showForwardProxy('portal_forward')">{{ t('proxy.templatePortalForward') }}</el-button>
            <el-button size="small" type="primary" plain @click="showAddSite('reality')">{{ t('proxy.templateReality') }}</el-button>
            <el-button size="small" type="warning" plain @click="showImportDialog">{{ t('proxy.importConfig') }}</el-button>
          </div>
        </div>
      </template>
      <el-table v-if="!isMobile" :data="httpPagedList" stripe>
        <el-table-column :label="t('common.status')" width="70">
          <template #default="{row}">
            <el-switch v-model="row.enabled" size="small" @change="toggleSite(row)" />
          </template>
        </el-table-column>
        <el-table-column prop="domain" :label="t('proxy.domain')" min-width="120" />
        <el-table-column prop="upstream" :label="t('site.upstream')" min-width="120" />
        <el-table-column prop="path" :label="t('protoCenter.masque.path')" min-width="100">
          <template #default="{row}">
            <span>{{ row.path }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="template" :label="t('proxy.template')" width="90">
          <template #default="{row}"><el-tag size="small">{{ row.template }}</el-tag></template>
        </el-table-column>
        <el-table-column label="TLS" width="60">
          <template #default="{row}">
            <el-tag v-if="row.cert_path" type="success" size="small">✓</el-tag>
            <el-tag v-else type="info" size="small">-</el-tag>
          </template>
        </el-table-column>
<el-table-column :label="t('site.waf')" width="150" v-if="wafMasterEnabled">
<template #default="{row}">
<div style="display:flex;align-items:center;gap:4px">
<!-- 本站点 WAF（location 级）：关闭 → 该路径注入 caddyguard waf_enable off -->
<el-tooltip :content="t('proxy.wafSwitchTooltip')" placement="top">
<el-switch v-model="row._waf_enabled" size="small" @change="(val) => toggleSiteWAF(row, val)" />
</el-tooltip>
<!-- 站点模式（域名级 domain.json）：点选切换 站点规则 / 全局 / 关闭 -->
<el-dropdown trigger="click" @command="(cmd) => setWafDomainMode(row, cmd)">
<el-tag :type="wafDomainModeType(row)" size="small" :title="wafDomainModeHint(row)" style="cursor:pointer" :style="row._waf_enabled ? '' : 'opacity:.5'">{{ wafDomainModeLabel(row) }}</el-tag>
<template #dropdown>
<el-dropdown-menu>
<el-dropdown-item command="site" :disabled="row._waf_status === 'site'">{{ t('proxy.wafStatusSite') }}</el-dropdown-item>
<el-dropdown-item command="global" v-if="showGlobalMode(row)" :disabled="row._waf_status === 'global'">{{ t('proxy.wafStatusGlobal') }}</el-dropdown-item>
<el-dropdown-item command="off" divided :disabled="row._waf_status === 'off'">{{ t('proxy.wafStatusOff') }}</el-dropdown-item>
</el-dropdown-menu>
</template>
</el-dropdown>
<el-button size="small" text @click="openSiteWAF(row)">⚙</el-button>
</div>
</template>
</el-table-column>
        <el-table-column :label="t('common.actions')" width="160" fixed="right">
          <template #default="{row}">
            <div style="display:inline-flex;gap:6px">
              <el-button size="small" @click="editSite(row)">{{ t('common.edit') }}</el-button>
              <el-button size="small" type="danger" plain @click="deleteSite(row)">{{ t('common.delete') }}</el-button>
            </div>
          </template>
        </el-table-column>
      </el-table>
      <MobileCards v-else :rows="httpPagedList" title-field="domain" :fields="httpSiteCardFields">
        <template #actions="{ row }">
          <span style="font-size:12px;color:#909399">{{ t('common.enabled') }}</span>
          <el-switch v-model="row.enabled" size="small" @change="toggleSite(row)" />
          <template v-if="wafMasterEnabled">
            <span style="font-size:12px;color:#909399">WAF</span>
            <el-switch v-model="row._waf_enabled" size="small" @change="(val) => toggleSiteWAF(row, val)" />
            <el-dropdown trigger="click" @command="(cmd) => setWafDomainMode(row, cmd)">
              <el-tag :type="wafDomainModeType(row)" size="small" :title="wafDomainModeHint(row)" style="cursor:pointer" :style="row._waf_enabled ? '' : 'opacity:.5'">{{ wafDomainModeLabel(row) }}</el-tag>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="site" :disabled="row._waf_status === 'site'">{{ t('proxy.wafStatusSite') }}</el-dropdown-item>
                  <el-dropdown-item command="global" v-if="showGlobalMode(row)" :disabled="row._waf_status === 'global'">{{ t('proxy.wafStatusGlobal') }}</el-dropdown-item>
                  <el-dropdown-item command="off" divided :disabled="row._waf_status === 'off'">{{ t('proxy.wafStatusOff') }}</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
            <el-button size="small" text @click="openSiteWAF(row)">⚙</el-button>
          </template>
          <el-button size="small" @click="editSite(row)">{{ t('common.edit') }}</el-button>
          <el-button size="small" type="danger" plain @click="deleteSite(row)">{{ t('common.delete') }}</el-button>
        </template>
      </MobileCards>
      <PaginationBar v-model:page="httpPage" v-model:page-size="httpSize" :total="httpTotal" />
    </el-card>

    <!-- WAF Management (CaddyGuard) -->
    <el-card style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <span>WAF {{ t('proxy.management') }}</span>
          <el-tag :type="wafConfigForm.waf_enable === 'on' ? 'success' : 'info'" size="small">
            {{ wafConfigForm.waf_enable === 'on' ? 'ON' : 'OFF' }}
          </el-tag>
        </div>
      </template>
      <el-tabs v-model="wafTab">
        <el-tab-pane :label="t('site.config')" name="config-form">
          <el-form :model="wafConfigForm" label-width="170px" size="small" class="waf-config-form">
            <el-divider content-position="left">{{ t('proxy.wafSwitches') }}</el-divider>
            <el-form-item :label="t('proxy.wafEnable')"><el-switch v-model="wafConfigForm.waf_enable" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafTrustProxy')"><el-switch v-model="wafConfigForm.trust_proxy_headers" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafWhiteUrl')"><el-switch v-model="wafConfigForm.white_url_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafWhiteIp')"><el-switch v-model="wafConfigForm.white_ip_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafWhiteUa')">
              <el-switch v-model="wafConfigForm.white_ua_check" active-value="on" inactive-value="off" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafWhiteUaHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafBlackIp')"><el-switch v-model="wafConfigForm.black_ip_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafUrlCheck')"><el-switch v-model="wafConfigForm.url_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafUrlArgs')"><el-switch v-model="wafConfigForm.url_args_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafUserAgent')"><el-switch v-model="wafConfigForm.user_agent_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafHeader')"><el-switch v-model="wafConfigForm.header_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafCookie')"><el-switch v-model="wafConfigForm.cookie_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafPost')"><el-switch v-model="wafConfigForm.post_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafReferer')"><el-switch v-model="wafConfigForm.referer_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafFileUpload')"><el-switch v-model="wafConfigForm.file_upload_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-divider content-position="left">{{ t('proxy.wafAdvanced') }}</el-divider>
            <el-form-item :label="t('proxy.wafBodyless')">
              <el-switch v-model="wafConfigForm.bodyless" active-value="on" inactive-value="off" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafBodylessHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafMultipartStreaming')">
              <el-switch v-model="wafConfigForm.multipart_streaming_check" active-value="on" inactive-value="off" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafMultipartStreamingHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafMatchCache')">
              <el-switch v-model="wafConfigForm.match_cache" active-value="on" inactive-value="off" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafMatchCacheHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafScoreThreshold')">
              <el-input v-model="wafConfigForm.score_block_threshold" placeholder="0" style="width:120px" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafScoreThresholdHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafUploadFilenameScan')">
              <el-input v-model="wafConfigForm.upload_filename_scan_limit" placeholder="0" style="width:120px" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafUploadFilenameScanHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafPostBodyScan')">
              <el-input v-model="wafConfigForm.post_body_scan_limit" placeholder="2097152" style="width:120px" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafPostBodyScanHint') }}</span>
            </el-form-item>
            <el-divider content-position="left">{{ t('proxy.wafCcProtection') }}</el-divider>
            <el-form-item :label="t('proxy.wafCcCheck')"><el-switch v-model="wafConfigForm.cc_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafCcRate')"><el-input v-model="wafConfigForm.cc_rate" placeholder="60/60" style="width:120px" /></el-form-item>
            <el-form-item :label="t('proxy.wafCcMode')">
              <el-select v-model="wafConfigForm.cc_mode" style="width:120px">
                <el-option label="ip" value="ip" /><el-option label="ip_uri" value="ip_uri" /><el-option label="ip_host" value="ip_host" />
              </el-select>
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafCcModeHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafCcBlockTtl')"><el-input v-model="wafConfigForm.cc_block_ttl" placeholder="600" style="width:120px" /></el-form-item>
            <el-divider content-position="left">{{ t('proxy.wafOutputGroup') }}</el-divider>
            <el-form-item :label="t('proxy.wafOutput')">
              <el-select v-model="wafConfigForm.waf_output" style="width:120px">
                <el-option label="html" value="html" /><el-option label="redirect" value="redirect" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('proxy.wafRedirectUrl')" v-if="wafConfigForm.waf_output==='redirect'"><el-input v-model="wafConfigForm.waf_redirect_url" placeholder="https://example.com" style="width:300px" /></el-form-item>
            <el-divider content-position="left">{{ t('proxy.wafPaths') }}</el-divider>
            <el-form-item :label="t('proxy.wafLogDir')"><el-input v-model="wafConfigForm.log_dir" style="width:300px" /></el-form-item>
            <el-form-item :label="t('proxy.wafRuleDir')"><el-input v-model="wafConfigForm.rule_dir" style="width:300px" /></el-form-item>
          </el-form>
          <div style="margin-top:8px;text-align:right">
            <el-button type="success" @click="saveWAFConfigForm">{{ t('common.save') }}</el-button>
            <el-button @click="parseWAFConfigForm">{{ t('common.reset') }}</el-button>
          </div>
        </el-tab-pane>
        <el-tab-pane :label="t('service.rules.source')" name="config-source">
          <div style="margin-bottom:8px;font-size:12px;color:#909399">{{ t('proxy.wafConfigHint') }}</div>
          <el-input v-model="wafConfigContent" type="textarea" :rows="20" style="font-family:monospace;font-size:13px" />
          <div style="margin-top:8px;text-align:right">
            <el-button type="success" @click="saveWAFConfig">{{ t('common.save') }}</el-button>
            <el-button @click="fetchWAFConfig">{{ t('common.reset') }}</el-button>
          </div>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.wafRules')" name="rules">
          <el-table v-if="!isMobile" :data="wafRules" stripe @row-click="openWAFRule" style="cursor:pointer">
            <el-table-column prop="name" :label="t('proxy.wafRule')" width="180" />
            <el-table-column :label="t('proxy.wafRuleDesc')" min-width="200">
              <template #default="{ row }">{{ wafRuleDesc(row.name) }}</template>
            </el-table-column>
            <el-table-column prop="size" :label="t('proxy.wafSize')" width="120" />
            <el-table-column :label="t('common.action')" width="100">
              <template #default="{ row }">
                <el-button size="small" @click.stop="openWAFRule(row)">{{ t('common.edit') }}</el-button>
              </template>
            </el-table-column>
          </el-table>
          <MobileCards v-else :rows="wafRules" title-field="name" :fields="wafRuleCardFields">
            <template #actions="{ row }">
              <el-button size="small" @click.stop="openWAFRule(row)">{{ t('common.edit') }}</el-button>
            </template>
          </MobileCards>
        </el-tab-pane>
      </el-tabs>
    </el-card>

    <!-- WAF Rule Editor Dialog -->
    <el-dialog v-model="wafRuleVisible" :title="`WAF Rule: ${wafRuleName}`" width="70%">
      <el-alert
        v-if="wafRuleSource === 'global'"
        :title="t('proxy.wafGlobalOnlyTip')"
        type="info"
        :closable="false"
        style="margin-bottom:10px"
      />
      <template v-if="wafRuleGlobalPreview">
        <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.wafGlobalPreview') }}</div>
        <el-input :model-value="wafRuleGlobalPreview" type="textarea" :rows="6" readonly style="font-family:monospace;font-size:13px;margin-bottom:10px" />
      </template>
      <div style="font-size:12px;color:#909399;margin-bottom:4px">
        {{ wafRuleSource === 'global' ? t('proxy.wafNodeAddTip') : t('proxy.wafNodeContent') }}
      </div>
      <el-input v-model="wafRuleContent" type="textarea" :rows="14" style="font-family:monospace;font-size:13px" />
      <div style="margin-top:10px;display:flex;align-items:center;gap:8px">
        <span style="font-size:13px">{{ t('proxy.wafMergeMode') }}:</span>
        <el-radio-group v-model="wafRuleMergeMode">
          <el-radio value="append">{{ t('proxy.wafMergeAppend') }}</el-radio>
          <el-radio value="replace">{{ t('proxy.wafMergeReplace') }}</el-radio>
        </el-radio-group>
      </div>
      <template #footer>
        <el-button @click="wafRuleVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="success" @click="saveWAFRule">{{ t('common.save') }}</el-button>
      </template>
    </el-dialog>

    <!-- Site WAF Config Dialog -->
    <el-dialog v-model="siteWAFVisible" :title="`WAF: ${siteWAFDomain}`" width="800px">
      <el-tabs v-model="siteWAFTab">
        <el-tab-pane :label="t('site.config')" name="config">
          <el-form :model="siteWAFConfig" label-width="160px" size="small" class="waf-config-form">
            <el-divider content-position="left">{{ t('proxy.wafSwitches') }}</el-divider>
            <el-form-item :label="t('proxy.wafEnable')"><el-switch v-model="siteWAFConfig.waf_enable" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafTrustProxy')"><el-switch v-model="siteWAFConfig.trust_proxy_headers" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafUrlCheck')"><el-switch v-model="siteWAFConfig.url_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafUrlArgs')"><el-switch v-model="siteWAFConfig.url_args_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafUserAgent')"><el-switch v-model="siteWAFConfig.user_agent_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafHeader')"><el-switch v-model="siteWAFConfig.header_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafCookie')"><el-switch v-model="siteWAFConfig.cookie_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafPost')"><el-switch v-model="siteWAFConfig.post_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafReferer')"><el-switch v-model="siteWAFConfig.referer_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafFileUpload')"><el-switch v-model="siteWAFConfig.file_upload_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-divider content-position="left">{{ t('proxy.wafAdvanced') }}</el-divider>
            <el-form-item :label="t('proxy.wafBodyless')">
              <el-switch v-model="siteWAFConfig.bodyless" active-value="on" inactive-value="off" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafBodylessHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafMultipartStreaming')">
              <el-switch v-model="siteWAFConfig.multipart_streaming_check" active-value="on" inactive-value="off" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafMultipartStreamingHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafUploadFilenameScan')">
              <el-input v-model="siteWAFConfig.upload_filename_scan_limit" placeholder="0" style="width:120px" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafUploadFilenameScanHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafPostBodyScan')">
              <el-input v-model="siteWAFConfig.post_body_scan_limit" placeholder="2097152" style="width:120px" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafPostBodyScanHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafWhiteUrl')"><el-switch v-model="siteWAFConfig.white_url_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafWhiteIp')"><el-switch v-model="siteWAFConfig.white_ip_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafWhiteUa')">
              <el-switch v-model="siteWAFConfig.white_ua_check" active-value="on" inactive-value="off" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafWhiteUaHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafBlackIp')"><el-switch v-model="siteWAFConfig.black_ip_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-divider content-position="left">{{ t('proxy.wafCcProtection') }}</el-divider>
            <el-form-item :label="t('proxy.wafCcCheck')"><el-switch v-model="siteWAFConfig.cc_check" active-value="on" inactive-value="off" /></el-form-item>
            <el-form-item :label="t('proxy.wafCcRate')"><el-input v-model="siteWAFConfig.cc_rate" placeholder="60/60" style="width:120px" /></el-form-item>
            <el-form-item :label="t('proxy.wafCcMode')">
              <el-select v-model="siteWAFConfig.cc_mode" style="width:120px">
                <el-option label="ip" value="ip" /><el-option label="ip_uri" value="ip_uri" /><el-option label="ip_host" value="ip_host" />
              </el-select>
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafCcModeHint') }}</span>
            </el-form-item>
            <el-form-item :label="t('proxy.wafCcBlockTtl')"><el-input v-model="siteWAFConfig.cc_block_ttl" placeholder="600" style="width:120px" /></el-form-item>
            <el-form-item :label="t('proxy.wafScoreThreshold')">
              <el-input v-model="siteWAFConfig.score_block_threshold" placeholder="0" style="width:120px" />
              <span style="font-size:11px;color:#909399;margin-left:8px">{{ t('proxy.wafScoreThresholdHint') }}</span>
            </el-form-item>
            <el-divider content-position="left">{{ t('proxy.wafOutputGroup') }}</el-divider>
            <el-form-item :label="t('proxy.wafOutput')">
              <el-select v-model="siteWAFConfig.waf_output" style="width:120px">
                <el-option label="html" value="html" /><el-option label="redirect" value="redirect" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('proxy.wafRedirectUrl')" v-if="siteWAFConfig.waf_output==='redirect'"><el-input v-model="siteWAFConfig.waf_redirect_url" placeholder="https://example.com" /></el-form-item>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('site.rules')" name="rules">
          <el-form-item :label="t('proxy.wafRuleSource')" label-width="120px">
            <el-select v-model="siteWAFRuleMode" @change="onSiteWAFRuleModeChange" style="width:180px">
              <el-option :label="t('proxy.wafRuleGlobal')" value="global" />
              <el-option :label="t('proxy.wafRuleCustom')" value="custom" />
            </el-select>
          </el-form-item>
          <el-table v-if="siteWAFRuleMode==='custom' && !isMobile" :data="siteWAFDomainRules" stripe size="small">
            <el-table-column prop="name" :label="t('proxy.wafRule')" width="140" />
            <el-table-column :label="t('proxy.wafRuleDesc')" min-width="180">
              <template #default="{ row }">{{ wafRuleDesc(row.name) }}</template>
            </el-table-column>
            <el-table-column prop="size" :label="t('proxy.wafSize')" width="80" />
            <el-table-column :label="t('common.action')" width="100">
              <template #default="{ row }">
                <el-button size="small" @click="openSiteWAFDomainRule(row)">{{ t('common.edit') }}</el-button>
              </template>
            </el-table-column>
          </el-table>
          <MobileCards v-else-if="siteWAFRuleMode==='custom'" :rows="siteWAFDomainRules" title-field="name" :fields="wafRuleCardFields">
            <template #actions="{ row }">
              <el-button size="small" @click="openSiteWAFDomainRule(row)">{{ t('common.edit') }}</el-button>
            </template>
          </MobileCards>
        </el-tab-pane>
      </el-tabs>
      <template #footer>
        <el-button @click="siteWAFVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="success" @click="saveSiteWAFConfig">{{ t('common.save') }}</el-button>
      </template>
    </el-dialog>

<!-- Site WAF Rule Editor -->
<el-dialog v-model="siteWAFRuleEditorVisible" :title="`${siteWAFDomain} / ${siteWAFRuleEditing}`" width="70%">
<template v-if="siteWAFRuleGlobalPreview">
<div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.wafGlobalRuleRef') || 'Global Rule (synced from repo — read-only reference)' }}</div>
<el-input :model-value="siteWAFRuleGlobalPreview" type="textarea" :rows="6" readonly style="font-family:monospace;font-size:13px;margin-bottom:10px" />
</template>
<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:4px">
<span style="font-size:12px;color:#909399">{{ t('proxy.wafDomainRuleEdit') || 'Domain Rule (editable)' }}</span>
<el-select v-model="siteWAFDomainMergeMode" size="small" style="width:140px">
<el-option :label="t('site.siteAppend')" value="append" />
<el-option :label="t('site.siteReplace')" value="replace" />
</el-select>
</div>
<el-input v-model="siteWAFRuleEditingContent" type="textarea" :rows="14" style="font-family:monospace;font-size:13px" />
<template #footer>
<el-button @click="siteWAFRuleEditorVisible = false">{{ t('common.cancel') }}</el-button>
<el-button type="success" @click="saveSiteWAFDomainRule">{{ t('common.save') }}</el-button>
</template>
</el-dialog>

    <!-- Config View Dialog -->
    <el-dialog v-model="configViewVisible" title="Caddyfile" width="700">
      <el-input v-model="configViewContent" type="textarea" :rows="20" readonly style="font-family:monospace;font-size:13px" />
      <template #footer>
        <el-button @click="copyConfig">{{ t('proxy.copyConfig') }}</el-button>
        <el-button @click="configViewVisible=false">{{ t('common.close') }}</el-button>
      </template>
    </el-dialog>

<!-- SNI Dialog -->
<el-dialog v-model="sniDialogVisible" :title="t('proxy.addSNIRule')" width="560">
<el-alert type="warning" :closable="false" show-icon style="margin-bottom:12px" :title="t('proxy.sniAutoDerivedHint')" />
<el-form :model="sniForm" label-width="120px">
<el-form-item :label="t('proxy.inboundMode')">
<el-radio-group v-model="sniForm.inbound_mode">
<el-radio-button value="link">{{ t('proxy.modeAssociate') }}</el-radio-button>
<el-radio-button value="manual">{{ t('proxy.modeManual') }}</el-radio-button>
</el-radio-group>
</el-form-item>
<el-form-item v-if="sniForm.inbound_mode==='link'" :label="t('proxy.associateInbound')">
<el-select v-model="sniForm.inbound_id" filterable clearable :placeholder="t('proxy.selectInbound')" style="width:100%" @change="onSNIInboundSelect">
<el-option v-for="ib in sniInbounds" :key="ib.id" :label="inboundLabel(ib)" :value="ib.id" :disabled="isInboundAssociated(ib)" />
</el-select>
</el-form-item>
<el-form-item :label="t('protoCenter.routing.domain')">
<el-input v-model="sniForm.domain" type="textarea" :rows="2" placeholder="www.example.com, api.example.com" />
<div style="font-size:12px;color:#909399;margin-top:4px">{{ t('proxy.sniDomainHint') }}</div>
</el-form-item>
<el-form-item :label="t('proxy.sniTarget')">
<el-input v-model="sniForm.sni_target" :placeholder="t('proxy.sniTargetPlaceholder')" />
</el-form-item>
<el-form-item :label="t('proxy.sniListenPort')">
<el-input v-model="sniForm.listen_port" placeholder="443" />
</el-form-item>
<el-form-item :label="t('proxy.proxyProtocol')">
<el-select v-model="sniForm.proxy_protocol_version" style="width:220px">
  <el-option :label="t('common.close')" value="off" />
  <el-option label="v1" value="v1" />
  <el-option label="v2" value="v2" />
</el-select>
<div style="font-size:12px;color:#909399;margin-top:4px">{{ t('proxy.proxyProtocolVersionHint') }}</div>
</el-form-item>
</el-form>
      <template #footer>
        <el-button @click="sniDialogVisible=false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" @click="saveSNIRule">{{ t('common.save') }}</el-button>
      </template>
    </el-dialog>

    <!-- Import Dialog -->
    <el-dialog v-model="importDialogVisible" :title="t('proxy.importConfig')" width="900px" top="5vh">
      <el-alert type="info" :closable="false" style="margin-bottom:10px" :title="t('proxy.importConfigHintCaddy')" />
      <el-input v-model="importForm.content" type="textarea" :rows="12" placeholder="example.com { ... }" />
      <div v-if="importWarnings.length" style="margin-top:10px">
        <div style="font-weight:600;margin-bottom:4px">{{ t('proxy.importWarnings') }}</div>
        <ul style="margin:0;padding-left:18px;color:#E6A23C;font-size:12px">
          <li v-for="(w, i) in importWarnings" :key="i">{{ w }}</li>
        </ul>
      </div>
      <el-table v-if="importPreview.length" :data="importPreview" size="small" style="margin-top:10px" max-height="320">
        <el-table-column prop="domain" :label="t('proxy.domain')" min-width="200" />
        <el-table-column prop="path" :label="t('proxy.path')" width="140" />
        <el-table-column prop="template" :label="t('proxy.template')" width="110" />
        <el-table-column prop="upstream" :label="t('site.upstream')" min-width="160" />
        <el-table-column prop="backend_path" :label="t('site.backend')" width="150" />
      </el-table>
      <template #footer>
        <el-button @click="importDialogVisible=false">{{ t('common.cancel') }}</el-button>
        <el-button :loading="importForm.loading" @click="runImport(true)">{{ t('proxy.importParse') }}</el-button>
        <el-button type="primary" :loading="importForm.loading" :disabled="!importPreview.length" @click="runImport(false)">{{ t('proxy.importApply') }}</el-button>
      </template>
    </el-dialog>

    <!-- Site Dialog -->
    <el-dialog v-model="siteDialogVisible" :title="siteDialogTitle" width="750px" top="5vh">
      <div style="margin-bottom:12px">
        <el-radio-group v-model="siteForm.editMode" size="small">
          <el-radio-button value="form">{{ t('proxy.formEdit') }}</el-radio-button>
          <el-radio-button value="text">{{ t('proxy.textEdit') }}</el-radio-button>
        </el-radio-group>
      </div>
      <el-form v-if="siteForm.editMode==='form'" :model="siteForm" label-width="120px">
        <el-form-item :label="t('protoCenter.routing.domain')">
          <el-input v-model="siteForm.domain" type="textarea" :rows="2" placeholder="example.com&#10;www.example.com" />
          <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.domainMultiHint') }}</div>
        </el-form-item>
        <el-form-item v-if="showInboundSelect" :label="t('proxy.inboundMode')">
          <el-radio-group v-model="siteForm.inbound_mode">
            <el-radio-button value="link">{{ t('proxy.modeAssociate') }}</el-radio-button>
            <el-radio-button value="manual">{{ t('proxy.modeManual') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="t('site.upstream')" v-if="siteForm.template!=='static' && siteForm.template!=='portal_forward' && siteForm.template!=='subscription_forward' && siteForm.template!=='panel_forward' && siteForm.template!=='reality' && siteForm.template!=='sni'">
          <div v-for="(up, idx) in siteForm.upstreams" :key="idx" style="display:flex;gap:8px;margin-bottom:6px;align-items:center">
            <el-input v-model="siteForm.upstreams[idx]" placeholder="127.0.0.1:8080" style="flex:1" />
            <el-button v-if="siteForm.upstreams.length > 1" size="small" type="danger" plain @click="siteForm.upstreams.splice(idx, 1)">-</el-button>
          </div>
          <el-button size="small" @click="siteForm.upstreams.push('')">+ {{ t('common.add') }}</el-button>
        </el-form-item>
          <el-form-item v-if="siteForm.template!=='sni' && siteForm.template!=='l4'" :label="t('proxy.upstreamTls')">
            <el-switch v-model="siteForm.upstream_tls" />
            <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.upstreamTlsHint') }}</div>
          </el-form-item>
          <el-form-item v-if="siteForm.upstream_tls && siteForm.template!=='sni' && siteForm.template!=='l4'" :label="t('proxy.upstreamSni')">
            <el-input v-model="siteForm.upstream_sni" placeholder="internal.example.com" />
            <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.upstreamSniHint') }}</div>
          </el-form-item>
        <el-form-item v-if="siteForm.template==='portal_forward'" :label="t('proxy.portalForwardHint')">
          <span style="font-size:12px;color:#909399">{{ t('proxy.portalForwardDesc') }}</span>
        </el-form-item>
        <el-form-item v-if="siteForm.template==='subscription_forward'" :label="t('proxy.subscriptionForwardHint')">
          <span style="font-size:12px;color:#909399">{{ t('proxy.subscriptionForwardDesc') }}</span>
        </el-form-item>
        <el-form-item v-if="siteForm.template==='reality'" :label="t('proxy.templateReality')">
          <span style="font-size:12px;color:#909399">{{ t('proxy.realityDesc') }}</span>
        </el-form-item>
        <!-- sing-box 的 REALITY handshake 只支持 host:port，且不发 PROXY Protocol；
             这里给它单独一个本地端口（不挂 proxy_protocol wrapper）。留空 = 不提供。 -->
        <el-form-item v-if="siteForm.template==='reality'" :label="t('proxy.realityExtraPort')">
          <el-input v-model="siteForm.singbox_listen_port" placeholder="9444" style="width:160px" />
          <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.realityExtraPortHint') }}</div>
        </el-form-item>
        <el-form-item :label="t('site.rootDirectory')" v-if="siteForm.template==='static'">
          <div v-for="(up, idx) in siteForm.upstreams" :key="idx" style="display:flex;gap:8px;margin-bottom:6px;align-items:center">
            <el-input v-model="siteForm.upstreams[idx]" placeholder="/var/www/mysite" style="flex:1" />
            <el-button v-if="siteForm.upstreams.length > 1" size="small" type="danger" plain @click="siteForm.upstreams.splice(idx, 1)">-</el-button>
          </div>
          <el-button size="small" @click="siteForm.upstreams.push('')">+ {{ t('common.add') }}</el-button>
        </el-form-item>
        <el-form-item v-if="showInboundSelect && siteForm.inbound_mode==='link'" :label="t('proxy.associateInbound')">
          <el-select :model-value="currentInboundId" filterable :placeholder="t('proxy.selectInbound')" style="width:100%" @change="onInboundSelect">
            <el-option v-for="ib in filteredInbounds" :key="ib.id" :label="inboundLabel(ib)" :value="ib.id" :disabled="isInboundAssociated(ib)" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="siteForm.template==='l4'" :label="t('protoCenter.port')">
          <el-input v-model="siteForm.path" placeholder="443" />
        </el-form-item>
        <el-form-item v-else-if="siteForm.template==='sni'" :label="t('proxy.sniListenPort')">
          <el-input v-model="siteForm.path" placeholder="443" />
        </el-form-item>
        <el-form-item v-else :label="t('protoCenter.masque.path')">
          <el-input v-model="siteForm.path" :placeholder="t('proxy.pathHint')" />
        </el-form-item>
        <el-form-item v-if="siteForm.template==='redirect'" :label="t('proxy.redirectTarget')">
          <el-input v-model="siteForm.backend_path" placeholder="https://example.com" />
          <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.redirectTargetHint') }}</div>
        </el-form-item>
        <el-form-item v-if="siteForm.template==='return_code'" :label="t('proxy.returnCode')">
          <el-input v-model="siteForm.backend_path" placeholder="204" style="width:120px" />
          <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.returnCodeHint') }}</div>
        </el-form-item>
        <el-form-item v-if="siteForm.template==='sni'" :label="t('proxy.sniTarget')">
          <el-input v-model="siteForm.sni_target" :placeholder="t('proxy.siteSniTargetPlaceholder')" />
        </el-form-item>
        <el-form-item v-if="siteForm.template==='l4'" :label="t('protoCenter.protocol')">
          <el-select v-model="siteForm.l4_protocol" style="width:100%">
            <el-option label="TCP" value="tcp" />
            <el-option label="UDP" value="udp" />
          </el-select>
        </el-form-item>
<el-form-item v-if="siteForm.template!=='sni' && siteForm.template!=='l4' && siteForm.template!=='static' && siteForm.template!=='portal_forward' && siteForm.template!=='subscription_forward' && siteForm.template!=='panel_forward' && siteForm.template!=='reality'" :label="t('proxy.template')">
            <el-select v-model="siteForm.template" style="width:100%" @change="onTemplateChange">
            <el-option label="HTTP" value="http" />
            <el-option :label="t('proxy.templateEchoIp')" value="echo_ip" />
            <el-option :label="t('proxy.templateRedirect')" value="redirect" />
            <el-option :label="t('proxy.templateReturnCode')" value="return_code" />
            <el-option label="WebSocket" value="websocket" />
            <el-option label="gRPC" value="grpc" />
            <el-option label="XHTTP" value="xhttp" />
            <el-option label="HTTPUpgrade" value="httpupgrade" />
            </el-select>
        </el-form-item>
        <el-form-item v-if="siteForm.template==='static' || siteForm.template==='portal_forward' || siteForm.template==='subscription_forward' || siteForm.template==='panel_forward' || siteForm.template==='reality'" :label="t('proxy.template')">
            <el-select v-model="siteForm.template" style="width:100%" @change="onTemplateChange">
            <el-option label="HTTP" value="http" />
            <el-option :label="t('proxy.templateEchoIp')" value="echo_ip" />
            <el-option :label="t('proxy.templateRedirect')" value="redirect" />
            <el-option :label="t('proxy.templateReturnCode')" value="return_code" />
            <el-option label="WebSocket" value="websocket" />
            <el-option label="gRPC" value="grpc" />
            <el-option label="XHTTP" value="xhttp" />
            <el-option label="HTTPUpgrade" value="httpupgrade" />
            <el-option :label="t('site.static')" value="static" />
            <el-option v-if="isSpecialTemplate" :label="specialTemplateLabel" :value="siteForm.template" />
            </el-select>
        </el-form-item>
        <el-form-item v-if="siteForm.template!=='sni' && siteForm.template!=='l4' && siteForm.template!=='static' && siteForm.template!=='reality'" label="lb_policy">
          <el-select v-model="siteForm.lb_policy" style="width:100%" clearable :placeholder="t('proxy.lbPolicyHint')">
            <el-option :label="t('proxy.lbRoundRobin')" value="round_robin" />
            <el-option :label="t('proxy.lbLeastConn')" value="least_conn" />
            <el-option :label="t('proxy.lbIpHash')" value="ip_hash" />
            <el-option :label="t('proxy.lbFirst')" value="first" />
            <el-option :label="t('proxy.lbRandom')" value="random" />
            <el-option :label="t('proxy.lbUri')" value="uri" />
            <el-option label="cookie (Cookie)" value="cookie" />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('proxy.proxyProtocol')">
          <!-- SNI / L4：Caddy 的 PP 属于单条 layer4 路由，可按站点选 v1 / v2 / 关闭。 -->
          <el-select v-if="isTcpForward" v-model="siteForm.proxy_protocol_version" style="width:220px">
            <el-option :label="t('common.close')" value="off" />
            <el-option label="v1" value="v1" />
            <el-option label="v2" value="v2" />
          </el-select>
          <el-switch v-else v-model="siteForm.proxy_protocol" :disabled="siteForm.template==='reality'" />
          <span v-if="siteForm.template==='reality'" style="font-size:12px;color:#909399;margin-left:8px">{{ t('common.required') }}</span>
          <div v-if="isTcpForward" style="font-size:12px;color:#909399;margin-top:4px">{{ t('proxy.proxyProtocolVersionHint') }}</div>
        </el-form-item>
        <!-- SNI / L4 为 TCP 层（layer4）转发，不终止 TLS、不做 HTTP 路由：证书/日志/跳转/WAF 对其无效，隐藏之 -->
        <template v-if="!isTcpForward">
        <el-form-item :label="t('proxy.useCertificate')">
          <el-switch v-model="siteForm.use_cert" :disabled="siteForm.template==='reality'" @change="onToggleCert" />
          <span v-if="siteForm.template==='reality'" style="font-size:12px;color:#909399;margin-left:8px">{{ t('common.required') }}</span>
        </el-form-item>
        <template v-if="siteForm.use_cert">
          <el-divider content-position="left">{{ t('proxy.certSettings') }}</el-divider>
          <!-- 双证书：同域名签了 ECC + RSA 时，是否把两张都挂到本站点 ✓ -->
          <el-form-item :label="t('proxy.dualCert')">
            <el-switch v-model="siteForm.dual_cert" />
            <span style="font-size:12px;color:#909399;margin-left:8px">{{ t('proxy.dualCertHint') }}</span>
          </el-form-item>
          <el-form-item :label="t('proxy.selectCert')">
            <el-select v-model="siteForm.cert_id" style="width:100%" clearable @change="onSiteCertSelect" :placeholder="t('proxy.selectCert')">
              <el-option v-for="c in certificates" :key="c.id" :label="`${c.domain} (${(c.key_type||'').toUpperCase()}${c.key_bits?' '+c.key_bits:''} · ${c.issuer})`" :value="c.id" />
            </el-select>
          </el-form-item>
          <el-form-item :label="t('proxy.certPath')">
            <el-input v-model="siteForm.cert_path" placeholder="/path/to/cert.pem"  />
          </el-form-item>
          <el-form-item :label="t('proxy.keyPath')">
            <el-input v-model="siteForm.key_path" placeholder="/path/to/key.pem"  />
          </el-form-item>
        </template>
        <el-divider content-position="left">{{ t('proxy.logSettings') }}</el-divider>
        <el-form-item :label="t('proxy.enableLog')">
          <el-switch v-model="siteForm.log_enabled" />
        </el-form-item>
        <el-form-item v-if="siteForm.log_enabled" :label="t('proxy.logPath')">
          <el-input v-model="siteForm.log_path" :placeholder="t('proxy.logPathPlaceholder')" />
          <div style="font-size:11px;color:#909399;margin-top:4px">{{ t('proxy.logPathHint') }}</div>
        </el-form-item>
        <el-form-item v-if="siteForm.log_enabled" :label="t('proxy.logFormat')">
          <el-select v-model="siteForm.log_format" style="width:100%">
            <el-option label="json" value="json" />
            <el-option label="console" value="console" />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('proxy.redirectHttps')">
          <el-switch v-model="siteForm.redirect_https" />
          <div style="font-size:11px;color:#909399;margin-top:4px">{{ t('proxy.redirectHttpsHint') }}</div>
        </el-form-item>
        <el-form-item v-if="siteForm.redirect_https" :label="t('proxy.redirectKeepPort')">
          <el-switch v-model="siteForm.redirect_keep_port" />
          <div style="font-size:11px;color:#909399;margin-top:4px">{{ t('proxy.redirectKeepPortHint') }}</div>
        </el-form-item>
        <el-divider content-position="left">WAF</el-divider>
        <el-form-item :label="t('proxy.wafLocationEnabled')">
          <el-switch v-model="siteForm.waf_enabled" />
          <div style="font-size:11px;color:#909399;margin-top:4px">{{ t('proxy.wafLocationEnabledHintCaddy') }}</div>
        </el-form-item>
        </template>
      </el-form>
      <div v-else>
        <div style="font-size:12px;color:#909399;margin-bottom:8px">{{ t('proxy.configPreview') }}</div>
        <el-input :model-value="configPreview" type="textarea" :rows="10" readonly style="font-family:monospace;font-size:13px;background:#f5f7fa" />
        <div style="margin-top:12px">
          <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.proxyConfig') }}</div>
          <el-input v-model="siteForm.proxy_config" type="textarea" :rows="3" style="font-family:monospace;font-size:13px" placeholder="lb_policy least_conn&#10;health_uri /health&#10;health_interval 10s" />
        </div>
        <div style="margin-top:12px">
          <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.customConfig') }}</div>
          <el-input v-model="siteForm.custom_config" type="textarea" :rows="3" style="font-family:monospace;font-size:13px" placeholder="encode gzip" />
        </div>
      </div>
      <template #footer>
        <el-button @click="siteDialogVisible=false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="siteSaving" @click="saveSite">{{ t('common.save') }}</el-button>
      </template>
    </el-dialog>

    <!-- Version Dialog -->
    <el-dialog v-model="releasesVisible" :title="t('proxy.selectVersion')" width="600" :close-on-click-modal="!downloading">
      <div v-if="downloading" style="text-align:center;padding:40px 20px">
        <el-icon class="is-loading" :size="32" color="#409eff"><Loading /></el-icon>
        <div style="margin-top:16px;font-size:14px;color:#606266">{{ downloadProgress }}</div>
      </div>
      <div v-else v-loading="releasesLoading" style="min-height:100px">
        <div v-if="releases.length === 0 && !releasesLoading" style="text-align:center;color:#999;padding:20px">{{ t('common.noData') }}</div>
        <div v-for="r in releases" :key="r.tag_name" style="margin-bottom:16px">
          <div style="display:flex;align-items:center;gap:8px;margin-bottom:8px">
            <el-tag :type="r.prerelease?'warning':'success'" size="small">{{ r.prerelease ? 'Pre' : 'Rel' }}</el-tag>
            <span style="font-weight:600">{{ r.tag_name }}</span>
          </div>
          <div style="display:flex;flex-wrap:wrap;gap:8px">
            <el-button v-for="a in r.assets" :key="a.name" size="small" :loading="downloadingAsset===a.name" @click="downloadVersion(a.browser_download_url, r.tag_name)">
              {{ a.name }} <span style="color:#999;font-size:11px;margin-left:4px">({{ formatSize(a.size) }})</span>
            </el-button>
          </div>
        </div>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Loading } from '@element-plus/icons-vue'
import { useI18n } from 'vue-i18n'
import client from '../api/client'
import { useClientPagination } from '../composables/useClientPagination'
import { useIsMobile } from '../composables/useIsMobile'
import PaginationBar from '../components/PaginationBar.vue'
import MobileCards from '../components/MobileCards.vue'

const { t } = useI18n()
const emit = defineEmits(['back'])

const props = defineProps({
  serverId: { type: Number, required: true },
  isLocal: { type: Boolean, default: false }
})

// API base paths (node-server-scoped)
const apiBase = computed(() => `/node-servers/${props.serverId}`)
const caddyApi = computed(() => `${apiBase.value}/caddy`)
const proxyApi = computed(() => `${apiBase.value}/proxy`)

const proxyInfo = ref({})
const guardian = ref({})
const nginxRunning = ref(false)
const inbounds = ref([])
const guardianConfig = ref({ autoRestart: true, maxRestarts: 5 })
const allSites = ref([])
const certificates = ref([])
const caddyLogMode = ref('file')
const logModeSaving = ref(false)
const wafMasterEnabled = ref(false)
const wafStatusSaving = ref(false)
const caddyLogModeHint = computed(() => {
  const m = caddyLogMode.value
  if (m === 'off') return t('proxy.caddyHintLogOff')
  return t('proxy.caddyHintFile')
})

const httpSites = computed(() => allSites.value.filter(s => s.template !== 'sni' && s.template !== 'l4'))
const l4Sites = computed(() => allSites.value.filter(s => s.template === 'l4'))
const sniRules = computed(() => allSites.value.filter(s => s.template === 'sni'))

// SNI / L4 为 TCP 层（layer4）转发：不终止 TLS、不做 HTTP 路由，
// 证书 / 日志 / HTTP→HTTPS 跳转 / WAF 等 HTTP 层配置对其无意义，编辑时不展示。
const isTcpForward = computed(() => ['sni', 'l4'].includes(siteForm.value.template))

const { paged: sniPagedList, page: sniPage, pageSize: sniSize, total: sniTotal } = useClientPagination(sniRules, { pageKey: 'sniPage', pageSizeKey: 'sniSize' })
const { paged: l4PagedList, page: l4Page, pageSize: l4Size, total: l4Total } = useClientPagination(l4Sites, { pageKey: 'l4Page', pageSizeKey: 'l4Size' })
const { paged: httpPagedList, page: httpPage, pageSize: httpSize, total: httpTotal } = useClientPagination(httpSites, { pageKey: 'httpPage', pageSizeKey: 'httpSize' })

const { isMobile } = useIsMobile()
// SNI/L4 站点的 PROXY Protocol 版本展示：显式版本优先；旧数据 true = v2。
function ppVersionLabel(row) {
  const v = row && row.proxy_protocol_version
  if (v === 'v2') return 'v2'
  if (v === 'v1') return 'v1'
  if (v === 'off') return '-'
  return row && row.proxy_protocol ? 'v2' : '-'
}
// 手机端卡片字段（与桌面表格列对应）
const sniCardFields = computed(() => [
  { label: 'Target', text: (row) => row.sni_target || row.upstream || '-' },
  { label: 'PP', text: (row) => ppVersionLabel(row) },
])
const l4CardFields = computed(() => [
  { label: 'Upstream', text: (row) => row.upstream || '-' },
  { label: 'Port', text: (row) => row.path ? ':' + row.path : '-' },
  { label: 'Protocol', text: (row) => (row.l4_protocol || '').toUpperCase() || '-' },
])
const httpSiteCardFields = computed(() => [
  { label: 'Upstream', text: (row) => row.upstream || '-' },
  { label: 'Path', text: (row) => row.path || '-' },
  { label: t('proxy.template'), text: (row) => row.template || '-' },
  { label: 'TLS', text: (row) => row.cert_path ? '✓' : '-' },
])
const wafRuleCardFields = computed(() => [
  { label: t('proxy.wafRuleDesc'), text: (row) => wafRuleDesc(row.name) },
  { label: t('proxy.wafSize'), text: (row) => row.size ?? '-' },
])

// Inbound association: filter by template type
const showInboundSelect = computed(() => {
  const tpl = siteForm.value.template
  return ['websocket', 'grpc', 'xhttp', 'httpupgrade', 'sni', 'http'].includes(tpl)
})
// 入站地址：与站点 upstream / sni_target 的比较口径
function inboundAddr(ib) {
  return ib._isSocket ? `unix/${ib._socketPath}` : `127.0.0.1:${ib.port}`
}
// 站点与入站是**隐式关联**（站点 upstream/sni_target == 入站地址），据此反查已关联入站 id
function matchInboundId(target) {
  const t = String(target || '').split(',')[0].trim()
  if (!t) return null
  const hit = inbounds.value.find(ib => inboundAddr(ib) === t)
  return hit ? hit.id : null
}
// 当前表单已关联的入站（编辑已有站点时据 sni_target / upstream 反查）
const currentInboundId = computed(() => {
  const f = siteForm.value
  const target = f.template === 'sni' ? f.sni_target : (f.upstreams || [])[0]
  return matchInboundId(target)
})
// 已被其它站点关联的入站地址集合 → 新增站点时这些入站不可再选
const associatedInboundTargets = computed(() => {
  const set = new Set()
  for (const s of allSites.value) {
    if (s.id === siteForm.value.id) continue
    const t = s.template === 'sni' ? s.sni_target : s.upstream
    const first = String(t || '').split(',')[0].trim()
    if (first) set.add(first)
  }
  return set
})
function isInboundAssociated(ib) {
  return associatedInboundTargets.value.has(inboundAddr(ib))
}
const filteredInbounds = computed(() => {
  const tpl = siteForm.value.template
  const list = inbounds.value.filter(ib => {
    const network = ib._network
    const security = ib._security
    // Exclude UDP-based protocols for all templates
    if (network === 'hysteria' || network === 'mkcp' || network === 'kcp') return false
    // SNI: only TLS and Reality (TCP-based TLS routing)
    if (tpl === 'sni') return security === 'tls' || security === 'reality'
    // All HTTP-type templates: exclude Reality (does its own TLS, not HTTP-forwardable)
    if (security === 'reality') return false
    if (tpl === 'websocket') return network === 'ws'
    if (tpl === 'grpc') return network === 'grpc'
    if (tpl === 'xhttp') return network === 'xhttp'
    if (tpl === 'httpupgrade') return network === 'httpupgrade'
    if (tpl === 'http') {
      // Exclude raw (no HTTP path to proxy)
      if (network === 'raw') return false
      return true
    }
    return false
  })
  // 已关联的入站必须始终可见（否则编辑时看不到当前关联项）
  const cur = inbounds.value.find(ib => ib.id === currentInboundId.value)
  if (cur && !list.includes(cur)) list.push(cur)
  return list
})
function inboundLabel(ib) {
  const parts = [ib._core === 'singbox' ? 'sing-box' : 'xray', ib._remark || ib.tag || ib.protocol]
  if (ib._isSocket) parts.push(`socket:${ib._socketPath}`)
  else parts.push(`${ib.listen}:${ib.port}`)
  if (ib._network && ib._network !== 'raw' && ib._network !== 'tcp') parts.push(ib._network)
  if (ib._security && ib._security !== 'none') parts.push(ib._security)
  return parts.join(' | ')
}
function parseInboundConfig(item) {
  let cfg = {}
  try { cfg = typeof item.config_json === 'string' ? JSON.parse(item.config_json) : (item.config_json || {}) } catch {}
  // ⚠ sing-box 入站的结构与 xray **完全不同** ✗（真机库里核对过 ✓）：
  //   sing-box: {type, tag, listen, listen_port, tls:{enabled,server_name,…}, transport:{type,path}}
  //   xray    : {streamSettings:{network,security,wsSettings,…}}
  // 以前这里只认 xray ✗ → 而且列表接口写死 core_type=xray ✗ → "xray 能一键导入、sing-box 不行" ✓。
  // 这里统一归一化成同一套内部字段（_network/_security/_wsPath/… ✓），后续逻辑无需分支 ✓。
  if (!cfg.streamSettings && (cfg.type || cfg.listen_port !== undefined)) {
    const tr = cfg.transport || {}
    const tls = cfg.tls || {}
    const tType = (tr.type || '').toLowerCase()
    let net = tType === 'ws' ? 'ws' : tType === 'grpc' ? 'grpc' : tType === 'http' ? 'http' : (tType || 'tcp')
    // ⚠ UDP 协议（hysteria2 / tuic / wireguard ✓）**不能**做 HTTP 层转发 ✗ ——
    // 复用既有过滤规则的口径 ✓（它按 `_network` 排除 hysteria/kcp ✓）→ 这里标成 `hysteria` ✓
    // 就会被 `filteredInbounds` 正确排除 ✓，不会在"一键导入"下拉里出现无意义的选项 ✓。
    if (['hysteria', 'hysteria2', 'tuic', 'wireguard', 'shadowtls'].includes(String(cfg.type || '').toLowerCase())) {
      net = 'hysteria'
    }
    const sNames = []
    if (tls.enabled && tls.server_name) sNames.push(tls.server_name)
    const sListen = cfg.listen || item.listen || ''
    return {
      id: item.id,
      tag: item.tag,
      protocol: item.protocol,
      remark: item.remark,
      _core: 'singbox',
      listen: sListen,
      port: cfg.listen_port || item.port || 0,
      _network: net,
      _security: tls.enabled ? 'tls' : 'none',
      _isSocket: String(sListen).startsWith('/'),
      _socketPath: String(sListen).startsWith('/') ? String(sListen).split(',')[0] : '',
      _wsPath: tr.path || '',
      _grpcService: tr.service_name || tr.serviceName || '',
      _xhttpPath: '',
      _httpupgradePath: '',
      _serverNames: sNames,
      _remark: item.remark || item.tag,
      _certFile: tls.certificate_path || '',
      _keyFile: tls.key_path || '',
    }
  }
  const ss = cfg.streamSettings || {}
  const listen = cfg.listen || item.listen
  const isSocket = listen.startsWith('/')
  const socketPath = isSocket ? listen.split(',')[0] : ''
  let wsPath = '', grpcService = '', xhttpPath = '', httpupgradePath = ''
  if (ss.wsSettings) wsPath = ss.wsSettings.path
  if (ss.grpcSettings) grpcService = ss.grpcSettings.serviceName
  if (ss.xhttpSettings || ss.splithttpSettings) xhttpPath = (ss.xhttpSettings || ss.splithttpSettings).path
  if (ss.httpupgradeSettings) httpupgradePath = ss.httpupgradeSettings.path
  // Extract server names from TLS / Reality settings
  let serverNames = []
  if (ss.security === 'tls' && ss.tlsSettings) {
    const sn = ss.tlsSettings.serverName
    if (sn) serverNames.push(sn)
  }
  if (ss.security === 'reality' && ss.realitySettings) {
    const names = ss.realitySettings.serverNames || []
    serverNames = serverNames.concat(names)
  }
  return {
    id: item.id,
    tag: item.tag,
    protocol: item.protocol,
    remark: item.remark,
    listen: listen,
    port: cfg.port || item.port || 0,
    _network: ss.network,
    _security: ss.security,
    _isSocket: isSocket,
    _socketPath: socketPath,
    _wsPath: wsPath,
    _grpcService: grpcService,
    _xhttpPath: xhttpPath,
    _httpupgradePath: httpupgradePath,
    _serverNames: serverNames,
    _remark: item.remark || item.tag,
  }
}
async function fetchInbounds() {
  // ⚠ 以前只取 xray ✗ → sing-box 的入站根本不在下拉里 ✓（"xray 能一键导入、sing-box 不行" ✓）。
  // 现在两种内核都取 ✓ 并合并 ✓（各自的 config 结构由 parseInboundConfig 归一化 ✓）。
  const sid = props.serverId
  try {
    const [xr, sb] = await Promise.all([
      client.get(`${apiBase.value}/inbound-configs`, { params: { core_type: 'xray' } }).catch(() => []),
      client.get(`${apiBase.value}/inbound-configs`, { params: { core_type: 'singbox' } }).catch(() => []),
    ])
    if (sid !== props.serverId) return
    const mark = (arr, core) => (arr || []).map(it => ({ ...parseInboundConfig(it), _core: it.core_type || core }))
    inbounds.value = [...mark(xr, 'xray'), ...mark(sb, 'singbox')]
  } catch { if (sid === props.serverId) inbounds.value = [] }
}
function onInboundSelect(id) {
  if (!id) return
  const ib = inbounds.value.find(i => i.id === id)
  if (!ib) return
  // Auto-fill upstream
  const upstream = ib._isSocket ? `unix/${ib._socketPath
}` : `127.0.0.1:${ib.port}`
  siteForm.value.upstreams = [upstream]
  // Auto-fill path (location) and backend_path (what the backend expects)
  const tpl = siteForm.value.template
  const stripQuery = (p) => (p).split('?')[0]
  let backendPath = '/'
  if (tpl === 'websocket' && ib._wsPath) {
    backendPath = stripQuery(ib._wsPath)
    siteForm.value.path = backendPath
  } else if (tpl === 'grpc' && ib._grpcService) {
    backendPath = ib._grpcService
    siteForm.value.path = backendPath
  } else if (tpl === 'xhttp' && ib._xhttpPath) {
    backendPath = stripQuery(ib._xhttpPath)
    siteForm.value.path = backendPath
  } else if (tpl === 'httpupgrade' && ib._httpupgradePath) {
    backendPath = stripQuery(ib._httpupgradePath)
    siteForm.value.path = backendPath
  } else {
    siteForm.value.path = siteForm.value.path
  }
  siteForm.value.backend_path = backendPath
  // For SNI: fill sni_target
  if (tpl === 'sni') {
    siteForm.value.sni_target = upstream
  }
  // 入站自带 TLS（xray security=tls / sing-box tls.enabled=true）时，**回源必须走 TLS** ✓
  // （否则 grpc_pass grpc:// 与核心握手失败 ✗）—— 「一键导入」自动帮你勾上 ✓
  if (ib && ib._security === 'tls') {
    siteForm.value.upstream_tls = true
    // 回源 SNI 默认用入站证书的 serverName：上游证书域名不一定是站点域名。
    if (!siteForm.value.upstream_sni && ib._serverNames?.length) {
      siteForm.value.upstream_sni = ib._serverNames[0]
    }
  }

}

// Releases
const releasesVisible = ref(false)
const releasesLoading = ref(false)
const releases = ref([])
const downloadingAsset = ref('')
const downloading = ref(false)
const downloadProgress = ref('')

// Site dialog
const siteDialogVisible = ref(false)
const siteDialogTitle = ref('')

// 从现网 Caddyfile 导入站点
const importDialogVisible = ref(false)
const importForm = ref({ content: '', loading: false })
const importPreview = ref([])
const importWarnings = ref([])
function showImportDialog() {
  importForm.value = { content: '', loading: false }
  importPreview.value = []
  importWarnings.value = []
  importDialogVisible.value = true
}
async function runImport(dryRun) {
  if (!importForm.value.content.trim()) return
  importForm.value.loading = true
  try {
    const res = await client.post(`${caddyApi.value}/import`, {
      content: importForm.value.content,
      dry_run: dryRun,
    })
    if (dryRun) {
      importPreview.value = res?.sites || []
      importWarnings.value = res?.warnings || []
      if (!importPreview.value.length) ElMessage.warning(t('proxy.importEmpty'))
    } else {
      ElMessage.success(t('proxy.importResult', { created: res?.created || 0, skipped: (res?.skipped || []).length }))
      importDialogVisible.value = false
      fetchSites()
    }
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || e?.message || 'import failed')
  } finally {
    importForm.value.loading = false
  }
}

const siteSaving = ref(false)
const siteForm = ref({ domain: '', upstream: '', path: '', backend_path: '', template: 'http', use_cert: false, cert_id: null, cert_path: '', key_path: '', dual_cert: true, custom_config: '', waf_enabled: true, redirect_https: true, redirect_keep_port: false, l4_protocol: 'tcp', sni_target: '', proxy_protocol: false, proxy_protocol_version: '', is_panel: false, editMode: 'form',
  upstream_tls: false, // 回源（→ 本地内核）是否走 TLS：grpcs:// / https:// ✓
  upstream_sni: '', // 回源 TLS 的 SNI / Server Name（tls_server_name）
})

// Panel port
const panelPort = ref('8080')
// 订阅/门户转发的 upstream+path 由面板设置派生（与后端 fillForwardDerivedFields 一致）
const panelConfig = ref({ listen_port: '8080', subscription_port: '0', portal_port: '0' })
async function fetchPanelConfig() {
  try {
    const d = await client.get('/system/panel-config')
    if (d) panelConfig.value = { ...panelConfig.value, ...d }
  } catch {}
}
// 镜像后端：订阅独立端口（非空、非 0、且 ≠ 主端口）→ 直通根路径；否则回退主端口 + /sub。
// 门户独立端口（非空、非 0、且 ≠ 主端口）→ 直通根路径；否则回退主端口 + /p。
function forwardDerived(template) {
  const cfg = panelConfig.value
  const listenPort = cfg.listen_port || panelPort.value || '8080'
  if (template === 'subscription_forward') {
    const p = String(cfg.subscription_port || '').trim()
    const independent = p && p !== '0' && p !== listenPort
    return independent ? { upstream: `127.0.0.1:${p}`, path: '' }
                       : { upstream: `127.0.0.1:${listenPort}`, path: '/sub' }
  }
  const pp = String(cfg.portal_port || '').trim()
  const independent = pp && pp !== '0' && pp !== listenPort
  return independent ? { upstream: `127.0.0.1:${pp}`, path: '' }
                     : { upstream: `127.0.0.1:${listenPort}`, path: '/p' }
}

// WAF 规则目录归一（与后端 waf.DomainRuleDirFor 同口径）：
// 站点域名可能是逗号分隔的多域名组，而 rule_dir 是文件路径 —— 只能取首个域名，
// 并过滤掉逗号/空格/通配符等非法字符，否则 WAF 引擎按路径读不到规则目录。
function wafRuleDirFor(domain) {
  const first = String(domain || '').split(',').map(s => s.trim()).filter(Boolean)[0] || ''
  let name = first.toLowerCase().replace(/:\d+$/, '')
  if (name.startsWith('*.')) name = '_wildcard.' + name.slice(2)
  name = name.replace(/[^a-z0-9._-]/g, '_').replace(/^[.-]+|[.-]+$/g, '').slice(0, 128)
  return 'domains/' + (name || 'default')
}

// 订阅/门户/Reality 已从「模板」下拉移到工具栏按钮（代理面板同一排）。
// 编辑既有站点时，模板下拉只需展示当前模板，故仅动态补一个当前项。
const specialTemplates = ['portal_forward', 'subscription_forward', 'panel_forward', 'reality']
const isSpecialTemplate = computed(() => specialTemplates.includes(siteForm.value.template))
const specialTemplateLabel = computed(() => ({
  portal_forward: t('proxy.templatePortalForward'),
  subscription_forward: t('proxy.templateSubscriptionForward'),
  panel_forward: t('proxy.templatePanelForward'),
  reality: t('proxy.templateReality'),
}[siteForm.value.template] || siteForm.value.template))

// Config view
const configViewVisible = ref(false)
const configViewContent = ref('')

// SNI
const sniSettings = ref({ enabled: false, listen_port: '443', local_port: '8443', default_target: '', proxy_protocol_rules: ['127.0.0.0/8', '::1'] })
// 最近一次从服务端读到的本地 HTTPS 端口，作为一键迁移的源端口（8443 → 7443 时需要）。
const savedLocalPort = ref('')

// SNI 默认后端（未知 SNI 的 TLS 流量）：候选为已有规则目标 + TLS/Reality 入站 + 本地端口。
const sniDefaultPlaceholder = computed(() => `127.0.0.1:${sniSettings.value.local_port || '8443'}`)
const sniDefaultOptions = computed(() => {
  const map = new Map()
  const add = (value, label) => {
    const v = String(value || '').trim()
    if (!v || map.has(v)) return
    map.set(v, label || v)
  }
  for (const r of sniRules.value) {
    if (r.domain === 'fallback' || !r.domain) continue
    const tgt = String(r.sni_target || r.upstream || '').trim()
    if (tgt) add(tgt, r.domain ? `${tgt}  (${r.domain})` : tgt)
  }
  for (const ib of sniInbounds.value) {
    const addr = ib._isSocket ? `unix:${ib._socketPath}` : `127.0.0.1:${ib.port}`
    add(addr, `${addr}  (${inboundLabel(ib)})`)
  }
  add(sniDefaultPlaceholder.value)
  return Array.from(map, ([value, label]) => ({ value, label }))
})
const sniDefaultEffective = computed(() => {
  // 与实际生成器一致：fallback 规则显式目标优先，规则为空才用「默认后端」，再为空才用本地 HTTPS 端口。
  const fb = sniRules.value.find(s => s.domain === 'fallback' || !s.domain)
  const t = fb ? String(fb.sni_target || fb.upstream || '').trim() : ''
  if (t) return t
  const v = String(sniSettings.value.default_target || '').trim()
  return v || sniDefaultPlaceholder.value
})
function querySniDefault(query, cb) {
  const q = String(query || '').trim().toLowerCase()
  cb(sniDefaultOptions.value
    .filter(o => !q || o.value.toLowerCase().includes(q) || o.label.toLowerCase().includes(q))
    .map(o => ({ value: o.value, label: o.label })))
}
// 保证 fallback 规则与默认后端一致：有显式默认后端时同步该规则，避免表里显示与实际 default 不一致。
async function ensureSniFallback(existing, port) {
  const defTarget = String(sniSettings.value.default_target || '').trim()
  const fb = (existing || []).find(s => s.template === 'sni' && (s.domain === 'fallback' || s.domain === ''))
  if (fb) {
    // 已有 fallback 规则时保留规则自己的目标（生成器以规则为准），不覆盖用户配置。
    return
  }
  await client.post(`${caddyApi.value}/sites`, {
    domain: 'fallback', upstream: '', template: 'sni',
    // 不写死默认目标：留空时由生成器按本节点默认后端 / 本地 HTTPS 端口解析。
    sni_target: defTarget,
    local_port: port,
    proxy_protocol: true, proxy_protocol_version: 'v2', is_panel: false, priority: 999,
    path: sniSettings.value.listen_port
  })
}

const sniDialogVisible = ref(false)
const sniForm = ref({ domain: '', sni_target: '', listen_port: '', proxy_protocol: false, proxy_protocol_version: 'off', inbound_id: null, inbound_mode: 'link' })

// SNI inbounds: only TLS and Reality, exclude UDP-based protocols (hysteria, mkcp)
const sniInbounds = computed(() => {
  return inbounds.value.filter(ib => {
    const sec = ib._security
    const net = ib._network
    if (net === 'hysteria' || net === 'mkcp' || net === 'kcp') return false
    return sec === 'tls' || sec === 'reality'
  })
})

function onSNIInboundSelect(id) {
  if (!id) return
  const ib = inbounds.value.find(i => i.id === id)
  if (!ib) return
  // Auto-fill sni_target from inbound listen:port or socket
  const upstream = ib._isSocket ? `unix/${ib._socketPath}` : `127.0.0.1:${ib.port}`
  sniForm.value.sni_target = upstream
  // Auto-fill domain from server names (TLS serverName / Reality serverNames)
  if (ib._serverNames && ib._serverNames.length > 0) {
    sniForm.value.domain = ib._serverNames.join(', ')
  }
}

function formatSize(bytes) {
  if (!bytes) return ''
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1048576) return (bytes / 1024).toFixed(0) + ' KB'
  return (bytes / 1048576).toFixed(1) + ' MB'
}

async function fetchProxyInfo() {
  // 没有有效节点 ID 时不发请求（后端曾把 serverId=0 当作本地节点）。
  if (!props.serverId) return
  const sid = props.serverId
  try {
    const status = await client.get(`${proxyApi.value}/status`)
    // 丢弃切节点后返回的旧响应 / 不属于当前节点的状态
    if (sid !== props.serverId) return
    if (status.server_id && Number(status.server_id) !== sid) return
    proxyInfo.value = status.caddy || {}
    guardian.value = status.caddy_guardian || {}
    guardianConfig.value.autoRestart = guardian.value.auto_restart !== false
    guardianConfig.value.maxRestarts = guardian.value.max_restarts || 5
    if (status.panel_port) panelPort.value = status.panel_port
    nginxRunning.value = (status.nginx && status.nginx.status === 'running')
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function saveGuardianConfig() {
  try {
    await client.post(`${proxyApi.value}/guardian?type=caddy`, {
      auto_restart: guardianConfig.value.autoRestart,
      max_restarts: guardianConfig.value.maxRestarts
    })
    fetchProxyInfo()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

function formatTime(ts) {
  if (!ts || ts === '0001-01-01T00:00:00Z') return '-'
  return new Date(ts).toLocaleString()
}

async function fetchSites() {
const sid = props.serverId
try {
const sites = await client.get(`${caddyApi.value}/sites`) || []
// 切节点后旧响应直接丢弃，避免把上一个节点的站点列表渲染到当前节点
if (sid !== props.serverId) return
allSites.value = sites
// WAF 两套独立机制：
//   ① location 级（本站点）—— 直接读站点自身的 waf_enabled（关 → 注入 caddyguard waf_enable off）
//   ② 站点模式（域名级 domain.json）—— 读 waf/domain-status（global/site/off）
for (const site of allSites.value) {
site._waf_enabled = site.waf_enabled !== false
if (site.domain && site.template !== 'sni' && site.template !== 'l4') {
try {
const res = await client.get(`${apiBase.value}/waf/domain-status`, { params: { domain: site.domain } })
site._waf_status = res.status || 'global'
} catch { site._waf_status = 'global' }
} else {
site._waf_status = 'global'
}
}
} catch (e) { if (sid === props.serverId) allSites.value = [] }
// Load log output mode (per-node)
try {
const cfg = await client.get('/log-manage/log-output', { params: { server_id: sid } })
if (sid !== props.serverId) return
if (cfg?.caddy?.mode) caddyLogMode.value = cfg.caddy.mode === 'off' ? 'off' : 'file'
} catch (e) { ElMessage.error(t('common.failed')) }
}

// 门户/面板/订阅为系统托管的转发站点：站点模式下拉里不下发「全局」选项
//（它们始终带独立站点级配置，回退全局会移除该配置）；其它站点正常显示。
const forwardTemplates = ['panel_forward', 'portal_forward', 'subscription_forward']
function showGlobalMode(row) { return !forwardTemplates.includes(row.template) }

// 站点模式（域名级 domain.json）标识：独立于 location 级开关
function wafDomainModeLabel(row) {
if (row._waf_status === 'site') return t('proxy.wafStatusSite')
if (row._waf_status === 'off') return t('proxy.wafStatusOff')
return t('proxy.wafStatusGlobal')
}
function wafDomainModeType(row) {
if (row._waf_status === 'site') return 'success'
if (row._waf_status === 'off') return 'danger'
return 'info'
}
function wafDomainModeHint(row) {
if (row._waf_status === 'site') return t('proxy.wafStatusSiteHint')
if (row._waf_status === 'off') return t('proxy.wafStatusOffHint')
return t('proxy.wafStatusGlobalHint')
}

// 站点模式（域名级 domain.json）切换：独立规则 / 回退全局 / 关闭该域名。
// 与「本站点 WAF（location 级）」开关互不影响。
async function setWafDomainMode(row, mode) {
const d = row.domain.replace(/:\d+$/, '')
if (mode === row._waf_status) return
try {
if (mode === 'site') {
await client.post(`${apiBase.value}/waf/enable-domain`, { domain: d })
ElMessage.success(t('proxy.wafSiteEnabled', { domain: d }))
} else if (mode === 'off') {
await client.post(`${apiBase.value}/waf/disable-domain`, { domain: d })
ElMessage.success(t('proxy.wafSiteDisabled', { domain: d }))
} else {
await client.delete(`${apiBase.value}/waf/domain-config/${d}`)
ElMessage.success(t('proxy.wafUseGlobalRules', { domain: d }))
}
row._waf_status = mode
} catch (e) {
ElMessage.error(t('common.failed'))
}
}

// 行内开关 = 本站点 WAF（location 级）：关闭后该路径注入 `caddyguard waf_enable off`。
// 站点模式（域名级 domain.json 的 on/off/全局）在 WAF 列的 ⚙ 中单独配置。
async function toggleSiteWAF(row, val) {
try {
await client.put(`${caddyApi.value}/sites/${row.id}`, { waf_enabled: val })
await applyConfig()
ElMessage.success(val
? t('proxy.wafLocationEnabledToast', { domain: row.domain })
: t('proxy.wafLocationDisabledToast', { domain: row.domain }))
} catch (e) {
row._waf_enabled = !val
ElMessage.error(t('common.failed'))
}
}

async function saveCaddyLogMode() {
  logModeSaving.value = true
  try {
    // Per-node: read and save with server_id
    const current = await client.get('/log-manage/log-output', { params: { server_id: props.serverId } })
    await client.put('/log-manage/log-output', {
      nginx: current?.nginx || { mode: 'file' },
      caddy: { mode: caddyLogMode.value },
    }, { params: { server_id: props.serverId } })

    // Regenerate config — the config generator respects the log output mode:
    // "off" → no log blocks regardless of site.log_enabled
    // "file"/"stdout" → log blocks only for sites with log_enabled=true
    await applyConfig()
    
    ElMessage.success(t('common.success'))
  } finally {
    logModeSaving.value = false
  }
}

function onCaddyLogModeChange(mode) {
  caddyLogMode.value = mode
}

async function fetchCertificates() {
  try { certificates.value = (await client.get('/certificates', { params: { limit: 100 } })).items || [] } catch (e) { ElMessage.error(t('common.failed')) }
}

async function fetchSNISettings() {
  const sid = props.serverId
  try {
    const data = await client.get(`${caddyApi.value}/sni-settings`)
    // 丢弃切节点后返回的旧响应，避免把上一个节点的 SNI 配置写进当前页面
    if (sid !== props.serverId) return
    if (data) {
      savedLocalPort.value = String(data.local_port || '').trim()
      sniSettings.value = data
    }
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function saveSNISettings() {
  try {
    await client.post(`${caddyApi.value}/sni-settings`, sniSettings.value)
    // 设置变更必须重建 Caddyfile，否则默认后端/端口只改了 DB（与 nginx 侧一致）。
    await applyConfig()
    ElMessage.success(t('common.success'))
    await fetchSNISettings()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function onSNIToggle(enabled) {
  try {
    const fromPort = savedLocalPort.value
    sniSettings.value.enabled = enabled
    await client.post(`${caddyApi.value}/sni-settings`, sniSettings.value)
    if (enabled) {
      // Re-enable preserved SNI rules
      await client.post(`${caddyApi.value}/sni-rules/toggle`, { enabled: true })
      // 创建/同步 fallback 规则（与 nginx 一致：有显式默认后端时同步目标）
      const localPort = sniSettings.value.local_port
      const existing = await client.get(`${caddyApi.value}/sites`)
      await ensureSniFallback(existing, localPort)
      // Batch migrate HTTPS sites（带上旧端口，支持 8443 → 7443）
      const port = localPort
      const res = await client.post(`${caddyApi.value}/batch-update-ports`, {
        port,
        from_port: fromPort && fromPort !== port ? fromPort : '',
        enable: true
      })
      ElMessage.success(t('proxy.sniEnabled', { count: res.updated || 0 }))
    } else {
      // Disable SNI rules (keep in DB)
      await client.post(`${caddyApi.value}/sni-rules/toggle`, { enabled: false })
      // Restore sites to port 443
      await client.post(`${caddyApi.value}/batch-update-ports`, { port: '443', enable: false })
      ElMessage.success(t('proxy.sniDisabled'))
    }
    await applyConfig()
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function batchMigrate() {
  // SNI 未开启时不允许迁移：否则会顺手创建 fallback 规则并改动站点端口。
  if (!sniSettings.value.enabled) {
    ElMessage.warning(t('proxy.sniDisabled'))
    return
  }
  const port = sniSettings.value.local_port
  // 迁移前记住旧端口（8443 → 7443 时站点还带 :8443）。
  const fromPort = savedLocalPort.value
  try {
    await client.post(`${caddyApi.value}/sni-settings`, sniSettings.value)
    const existing = await client.get(`${caddyApi.value}/sites`)
    await ensureSniFallback(existing, port)
    const res = await client.post(`${caddyApi.value}/batch-update-ports`, {
      port,
      from_port: fromPort && fromPort !== port ? fromPort : '',
      enable: true
    })
    await applyConfig()
    ElMessage.success(t('proxy.migrateDone', { count: res.updated || 0 }))
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function showReleases() {
  releasesVisible.value = true
  releasesLoading.value = true
  try {
    releases.value = await client.get(`${proxyApi.value}/releases`, { params: { type: 'caddy' } }) || []
  } catch (e) { releases.value = [] } finally { releasesLoading.value = false }
}

// 远程节点的下载是异步任务，POST 返回时二进制还没落地；必须等 /status 里的
// 版本变成目标版本再启动，否则会把旧二进制拉起来并让页面显示旧版本。
function versionMatches(info, tagName) {
  if (!info || !info.installed) return false
  const want = String(tagName || '').replace(/^v/i, '')
  const got = String(info.version || '').replace(/^v/i, '')
  return !want || got === want
}

async function waitProxyVersion(tagName, timeoutMs = 300000) {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    try {
      const st = await client.get(`${proxyApi.value}/status`)
      if (versionMatches(st?.caddy, tagName)) return true
    } catch (e) { /* 节点暂时繁忙，继续轮询 */ }
    await new Promise(resolve => setTimeout(resolve, 2000))
  }
  return false
}

async function downloadVersion(url, tagName) {
  downloading.value = true
  downloadProgress.value = t('proxy.downloading', { name: tagName })
  try {
    await client.post(`${proxyApi.value}/download`, { type: 'caddy', download_url: url, tag_name: tagName })
    const installed = await waitProxyVersion(tagName)
    try { await client.post(`${proxyApi.value}/start?type=caddy`) } catch {}
    if (installed) {
      ElMessage.success(t('proxy.downloadSuccess'))
    } else {
      ElMessage.error(t('common.failed'))
    }
    releasesVisible.value = false
    fetchProxyInfo()
  } catch (e) {
    ElMessage.error(t('error.networkError'))
  } finally {
    downloading.value = false
    downloadingAsset.value = ''
  }
}

async function proxyAction(action) {
  try {
    await client.post(`${proxyApi.value}/${action}?type=caddy`)
    ElMessage.success(t('common.success'))
    fetchProxyInfo()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

// Templates where WAF is disabled by default (non-HTTP traffic, WAF would interfere)
const wafDisabledTemplates = ['reality', 'websocket', 'grpc', 'xhttp', 'httpupgrade']

function showAddSite(template) {
  siteDialogTitle.value = t('proxy.addSite')
  const isReality = template === 'reality'
siteForm.value = {
domain: isReality ? ':9443' : '', singbox_listen_port: '', upstreams: isReality ? [''] : [''], path: '', backend_path: '', template,
    use_cert: isReality, cert_id: null, cert_path: '', key_path: '', dual_cert: true,
proxy_config: '', custom_config: '', waf_enabled: !wafDisabledTemplates.includes(template), lb_policy: '',
log_enabled: false, log_path: '', log_format: 'json',
l4_protocol: 'tcp', sni_target: '',
proxy_protocol: isReality, proxy_protocol_version: ['sni', 'l4'].includes(template) ? 'off' : '', is_panel: false, editMode: 'form',
inbound_id: null, inbound_mode: 'link'
}
  siteDialogVisible.value = true
}

// Handle template change: sync dependent fields when switching templates
function onTemplateChange(newTemplate) {
  const isReality = newTemplate === 'reality'
  if (isReality) {
    // Reality requires cert and proxy_protocol
    siteForm.value.use_cert = true
    siteForm.value.proxy_protocol = true
    siteForm.value.waf_enabled = false
    if (!siteForm.value.domain || !siteForm.value.domain.startsWith(':')) {
      siteForm.value.domain = ':9443'
    }
  } else {
    if (!siteForm.value.cert_path) {
      siteForm.value.use_cert = false
    }
    siteForm.value.proxy_protocol = false
    // 切入 SNI/L4 时给下拉一个有效默认值（旧行为 = 关闭），避免空白。
    if (['sni', 'l4'].includes(newTemplate) && !siteForm.value.proxy_protocol_version) {
      siteForm.value.proxy_protocol_version = 'off'
    }
    // WAF defaults off for non-HTTP templates (WS, gRPC, XHTTP, etc.)
    siteForm.value.waf_enabled = !wafDisabledTemplates.includes(newTemplate)
    if (siteForm.value.domain === ':9443') {
      siteForm.value.domain = ''
    }
  }
}

function showPanelProxy() {
  siteDialogTitle.value = t('proxy.proxyPanel')
  siteForm.value = {
    domain: ':80', upstreams: [`127.0.0.1:${panelPort.value}`], path: '', template: 'panel_forward',
    use_cert: false, cert_id: null, cert_path: '', key_path: '', dual_cert: true,
proxy_config: '', custom_config: '', waf_enabled: true, lb_policy: '',
log_enabled: false, log_path: '', log_format: 'json',
l4_protocol: 'tcp', sni_target: '',
proxy_protocol: false, proxy_protocol_version: '', is_panel: true, editMode: 'form',
inbound_id: null, inbound_mode: 'manual'
}
  siteDialogVisible.value = true
}

// 订阅转发 / 门户转发：与「代理面板」同一排按钮；upstream 与 path 由后端按系统设置派生。
function showForwardProxy(template) {
  const isSub = template === 'subscription_forward'
  siteDialogTitle.value = isSub ? t('proxy.templateSubscriptionForward') : t('proxy.templatePortalForward')
  const d = forwardDerived(template)
  siteForm.value = {
    domain: '', upstreams: [d.upstream], path: d.path, backend_path: d.path, template,
    use_cert: false, cert_id: null, cert_path: '', key_path: '', dual_cert: true,
    proxy_config: '', custom_config: '', waf_enabled: true, lb_policy: '',
    log_enabled: false, log_path: '', log_format: 'json',
    l4_protocol: 'tcp', sni_target: '',
    proxy_protocol: false, proxy_protocol_version: '', is_panel: false, editMode: 'form',
    inbound_id: null, inbound_mode: 'manual'
  }
  siteDialogVisible.value = true
}

function onSiteCertSelect(id) {
  const cert = certificates.value.find(c => c.id === id)
  if (cert) {
    siteForm.value.cert_path = cert.cert_path
    siteForm.value.key_path = cert.key_path
  }
}

function onToggleCert(enabled) {
  const d = siteForm.value.domain
  const sniPort = sniSettings.value.enabled ? (sniSettings.value.local_port) : '443'
  const httpPort = ':80'
  if (enabled) {
    if (d.startsWith(':')) {
      siteForm.value.domain = ':' + sniPort
    } else if (!d.includes(':') && d !== '') {
      siteForm.value.domain = d + ':' + sniPort
    }
  } else {
    if (d === ':' + sniPort || d === ':443') {
      siteForm.value.domain = httpPort
    } else if (d.endsWith(':' + sniPort)) {
      siteForm.value.domain = d.replace(':' + sniPort, '')
    } else if (d.endsWith(':443')) {
      siteForm.value.domain = d.replace(':443', '')
    }
  }
}

function editSite(row) {
  siteDialogTitle.value = t('common.edit')
  let certId = null
  if (row.cert_path) {
    const match = certificates.value.find(c => c.cert_path === row.cert_path)
    if (match) certId = match.id
  }
  // Parse upstream into array
  let upstreams = ['']
  if (row.upstream) {
    upstreams = row.upstream.split(/[,\n]/).map(s => s.trim()).filter(s => s)
    if (upstreams.length === 0) upstreams = ['']
  }
siteForm.value = {
id: row.id, domain: row.domain, upstreams: upstreams,
path: row.path, backend_path: row.backend_path,
template: row.template,
    use_cert: row.template === 'reality' ? true : !!row.cert_path, cert_id: certId,
    cert_path: row.cert_path, key_path: row.key_path,
    proxy_config: row.proxy_config,
    custom_config: row.custom_config,
waf_enabled: row.waf_enabled !== false,
      redirect_https: row.redirect_https !== false,
    redirect_keep_port: row.redirect_keep_port === true,
      dual_cert: row.dual_cert !== false,
    lb_policy: row.lb_policy,
    log_enabled: row.log_enabled || false,
    log_path: row.log_path,
    log_format: row.log_format,
    l4_protocol: row.l4_protocol,
    sni_target: row.sni_target,
    singbox_listen_port: row.singbox_listen_port || '',
    upstream_tls: row.upstream_tls === true,
    upstream_sni: row.upstream_sni || '',
    proxy_protocol: row.template === 'reality' ? true : (row.proxy_protocol || false),
    // 旧数据没有版本字段：显式 v1/v2/off 优先，否则按旧布尔值显示实际生效值（v2/关闭）。
    proxy_protocol_version: ['sni', 'l4'].includes(row.template)
      ? (row.proxy_protocol_version || (row.proxy_protocol ? 'v2' : 'off'))
      : '',
    is_panel: row.is_panel, editMode: 'form',
    inbound_id: null,
    inbound_mode: matchInboundId(row.template === 'sni' ? row.sni_target : upstreams[0]) ? 'link' : 'manual'
  }
  siteDialogVisible.value = true
}

// ── 配置预览 ──────────────────────────────────────────────────────────────
// 与 Nginx 同口径：预览走后端生成器，避免前端自拼一份和实际不一致的 Caddyfile。
const configPreview = ref('')
const configPreviewLoading = ref(false)
let configPreviewTimer = null

function buildSitePayload() {
  let domain = siteForm.value.domain
  // 与保存逻辑一致：新建 HTTPS 站点且 SNI 开启时，域名自动带本地上游端口
  if (!siteForm.value.id && sniSettings.value.enabled && siteForm.value.use_cert && siteForm.value.template !== 'l4' && siteForm.value.template !== 'sni') {
    const localPort = sniSettings.value.local_port
    if (domain && !domain.includes(':')) {
      domain = domain + ':' + localPort
    }
  }
  const upstream = (siteForm.value.upstreams || []).filter(u => u.trim()).join(',')
  return {
    id: siteForm.value.id || 0,
    domain,
    upstream,
    path: siteForm.value.path,
    backend_path: siteForm.value.backend_path,
    template: siteForm.value.template,
    cert_path: siteForm.value.use_cert ? siteForm.value.cert_path : '',
    dual_cert: siteForm.value.dual_cert !== false,
    key_path: siteForm.value.use_cert ? siteForm.value.key_path : '',
    proxy_config: siteForm.value.proxy_config,
    custom_config: siteForm.value.custom_config,
    waf_enabled: siteForm.value.waf_enabled,
    redirect_https: siteForm.value.redirect_https !== false,
    redirect_keep_port: siteForm.value.redirect_keep_port === true,
    lb_policy: siteForm.value.lb_policy,
    log_enabled: siteForm.value.log_enabled || false,
    log_path: siteForm.value.log_path,
    log_format: siteForm.value.log_format,
    l4_protocol: siteForm.value.l4_protocol,
    sni_target: siteForm.value.sni_target,
    singbox_listen_port: siteForm.value.template === 'reality' ? String(siteForm.value.singbox_listen_port || '').trim() : '',
    upstream_tls: siteForm.value.upstream_tls === true,
    upstream_sni: String(siteForm.value.upstream_sni || '').trim(),
    local_port: siteForm.value.local_port,
    proxy_protocol: ['sni', 'l4'].includes(siteForm.value.template)
      ? (!!siteForm.value.proxy_protocol_version && siteForm.value.proxy_protocol_version !== 'off')
      : (siteForm.value.proxy_protocol || false),
    proxy_protocol_version: ['sni', 'l4'].includes(siteForm.value.template)
      ? (siteForm.value.proxy_protocol_version || 'off')
      : '',
    is_panel: siteForm.value.is_panel,
    priority: siteForm.value.is_panel ? 0 : 100
  }
}

// Caddyfile 的站点块形如 `example.com { ... }`：按域名匹配后截取该块。
function extractPreviewBlock(config, site) {
  const names = String(site.domain || '').split(/[,\s]+/).map(s => s.trim()).filter(Boolean)
  const lines = String(config || '').split('\n')
  for (let i = 0; i < lines.length; i++) {
    const head = lines[i].trim()
    if (!head || head.startsWith('#') || !head.endsWith('{')) continue
    if (!names.some(n => head.startsWith(n) || head.includes(n))) continue
    let depth = 0
    const buf = []
    for (let j = i; j < lines.length; j++) {
      const l = lines[j]
      buf.push(l)
      if (l.includes('{')) depth++
      if (/^\s*\}/.test(l)) { depth--; if (depth === 0) break }
    }
    return buf.join('\n')
  }
  return config
}

async function refreshConfigPreview() {
  if (!siteDialogVisible.value) return
  configPreviewLoading.value = true
  try {
    const res = await client.post(`${caddyApi.value}/preview-site`, buildSitePayload())
    configPreview.value = extractPreviewBlock(res?.config || '', siteForm.value)
  } catch (e) {
    configPreview.value = ''
  } finally {
    configPreviewLoading.value = false
  }
}

function scheduleConfigPreview() {
  clearTimeout(configPreviewTimer)
  configPreviewTimer = setTimeout(refreshConfigPreview, 400)
}

watch(siteForm, () => scheduleConfigPreview(), { deep: true })

async function applyConfig() {
  try {
    await client.post(`${caddyApi.value}/generate-config`)
    if (proxyInfo.value.status === 'running') {
      await client.post(`${proxyApi.value}/reload?type=caddy`)
    }
    fetchProxyInfo()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function saveSite() {
  siteSaving.value = true
  try {
    let domain = siteForm.value.domain
    // Auto-append local port for new HTTPS sites when SNI is active
    if (!siteForm.value.id && sniSettings.value.enabled && siteForm.value.use_cert && siteForm.value.template !== 'l4' && siteForm.value.template !== 'sni') {
      const localPort = sniSettings.value.local_port
      if (domain && !domain.includes(':')) {
        domain = domain + ':' + localPort
      }
    }
    // Check for duplicate path on the same domain (skip SNI and L4 templates)
    if (siteForm.value.template !== 'sni' && siteForm.value.template !== 'l4') {
      const checkDomain = siteForm.value.domain
      const checkPath = siteForm.value.path
      const dup = allSites.value.find(s =>
        s.id !== siteForm.value.id &&
        (s.domain) === checkDomain &&
        (s.path) === checkPath
      )
      if (dup) {
        ElMessage.error(t('proxy.duplicatePath'))
        siteSaving.value = false
        return
      }
    }
    const upstream = (siteForm.value.upstreams || []).filter(u => u.trim()).join(',')
const payload = buildSitePayload()
    if (siteForm.value.id) {
      await client.put(`${caddyApi.value}/sites/${siteForm.value.id}`, payload)
    } else {
      await client.post(`${caddyApi.value}/sites`, payload)
    }
    await applyConfig()
    ElMessage.success(t('proxy.siteSaved'))
    siteDialogVisible.value = false
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) } finally { siteSaving.value = false }
}

async function toggleSite(row) {
  try {
    await client.put(`${caddyApi.value}/sites/${row.id}`, { enabled: row.enabled })
    await applyConfig()
    fetchSites()
  } catch (e) { row.enabled = !row.enabled }
}

async function deleteSite(row) {
  await ElMessageBox.confirm(t('common.confirm'))
  try {
    await client.delete(`${caddyApi.value}/sites/${row.id}`)
    await applyConfig()
    ElMessage.success(t('common.success'))
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function viewConfig() {
  try {
    const data = await client.get(`${proxyApi.value}/config?type=caddy`)
    configViewContent.value = data.config
    configViewVisible.value = true
  } catch (e) { ElMessage.error(t('common.failed')) }
}

function copyConfig() {
  navigator.clipboard.writeText(configViewContent.value)
  ElMessage.success(t('proxy.configCopied'))
}

function showAddSNI() {
sniForm.value = { domain: '', sni_target: '', listen_port: sniSettings.value.listen_port || '443', proxy_protocol: false, proxy_protocol_version: 'off', inbound_id: null, inbound_mode: 'link' }
sniDialogVisible.value = true
}

async function saveSNIRule() {
  try {
    const domains = (sniForm.value.domain).split(',').map(d => d.trim()).filter(Boolean)
    if (domains.length === 0) {
      ElMessage.warning(t('proxy.sniDomainRequired'))
      return
    }
    for (const domain of domains) {
      await client.post(`${caddyApi.value}/sites`, {
        domain: domain,
        upstream: '',
        template: 'sni',
        sni_target: sniForm.value.sni_target,
        local_port: sniSettings.value.local_port,
        proxy_protocol: !!sniForm.value.proxy_protocol_version && sniForm.value.proxy_protocol_version !== 'off',
        proxy_protocol_version: sniForm.value.proxy_protocol_version || 'off',
        is_panel: false,
        priority: 50,
        path: sniForm.value.listen_port || sniSettings.value.listen_port || '443'
      })
    }
    await applyConfig()
    ElMessage.success(t('common.success'))
    sniDialogVisible.value = false
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

// --- WAF Management (CaddyGuard) ---
const wafTab = ref('config-form')
const wafConfigContent = ref('')
const wafRules = ref([])
const wafRuleVisible = ref(false)
const wafRuleName = ref('')
const wafRuleContent = ref('')      // node-specific editable content
const wafRuleGlobalPreview = ref('') // read-only global content preview
const wafRuleSource = ref('')
const wafRuleMergeMode = ref('append') // append (default) | replace

const wafRuleDescMap = {
  'args.rule': 'wafRuleArgs', 'blackip.rule': 'wafRuleBlackip', 'cookie.rule': 'wafRuleCookie',
  'post.rule': 'wafRulePost', 'url.rule': 'wafRuleUrl', 'useragent.rule': 'wafRuleUseragent',
  'whiteip.rule': 'wafRuleWhiteip', 'whiteurl.rule': 'wafRuleWhiteurl', 'whiteua.rule': 'wafRuleWhiteua',
  'referer.rule': 'wafRuleReferer', 'fileext.rule': 'wafRuleFileext',
'header.rule': 'wafRuleHeader', 'cdnip.rule': 'wafRuleCdnip'
}
function wafRuleDesc(name) {
  const key = wafRuleDescMap[name]
  return key ? t(`proxy.${key}`) : name
}

const wafConfigForm = ref({
  waf_enable: 'on', trust_proxy_headers: 'on',
  white_url_check: 'on', white_ip_check: 'on', white_ua_check: 'on',
  black_ip_check: 'on',
  url_check: 'on', url_args_check: 'on', user_agent_check: 'on', header_check: 'on',
  cookie_check: 'on', post_check: 'on', referer_check: 'off', file_upload_check: 'on',
  cc_check: 'on', cc_rate: '', cc_mode: 'ip', cc_block_ttl: '',
  bodyless: 'on', multipart_streaming_check: 'off', match_cache: 'on', score_block_threshold: '0',
  upload_filename_scan_limit: '0', post_body_scan_limit: '2097152',
  waf_output: 'html', waf_redirect_url: '', log_dir: '', rule_dir: ''
})

async function fetchWAFStatus() {
  const sid = props.serverId
  try {
    const data = await client.get(`${apiBase.value}/waf/status`)
    if (sid !== props.serverId) return
    wafMasterEnabled.value = data.enabled || false
  } catch { if (sid === props.serverId) wafMasterEnabled.value = false }
}
async function saveWafMasterSwitch(val) {
  wafStatusSaving.value = true
  try {
    await client.put(`${apiBase.value}/waf/status`, { enabled: val })
    await applyConfig()
    if (val) {
      await fetchWAFConfig()
      await fetchWAFRules()
    }
  } catch {
    wafMasterEnabled.value = !val
  } finally {
    wafStatusSaving.value = false
  }
}
async function fetchWAFConfig() {
  const sid = props.serverId
  try {
    const data = await client.get(`${apiBase.value}/waf/config`, { params: { proxy_type: 'caddy' } })
    if (sid !== props.serverId) return
    wafConfigContent.value = data.content || ''
  } catch { if (sid === props.serverId) wafConfigContent.value = '' }
  if (sid !== props.serverId) return
  parseWAFConfigForm()
}
async function saveWAFConfig() {
  try {
    await client.put(`${apiBase.value}/waf/config`, { proxy_type: 'caddy', content: wafConfigContent.value })
    ElMessage.success(t('common.success'))
    await applyConfig()
    await fetchWAFConfig()
  } catch { ElMessage.error(t('common.failed')) }
}

// CaddyGuard config.json is JSON, so parse with JSON.parse
function parseWAFConfigForm() {
  try {
    const obj = JSON.parse(wafConfigContent.value || '{}')
    wafConfigForm.value = {
      waf_enable: obj.waf_enable || 'on',
      trust_proxy_headers: obj.trust_proxy_headers || 'on',
      white_url_check: obj.white_url_check || 'on',
      white_ip_check: obj.white_ip_check || 'on',
      white_ua_check: obj.white_ua_check || 'on',
      black_ip_check: obj.black_ip_check || 'on',
      url_check: obj.url_check || 'on',
      url_args_check: obj.url_args_check || 'on',
      user_agent_check: obj.user_agent_check || 'on',
      header_check: obj.header_check || 'on',
      cookie_check: obj.cookie_check || 'on',
      post_check: obj.post_check || 'on',
      referer_check: obj.referer_check || 'off',
      file_upload_check: obj.file_upload_check || 'on',
      bodyless: obj.bodyless || 'on',
      multipart_streaming_check: obj.multipart_streaming_check || 'off',
      match_cache: obj.match_cache || 'on',
      score_block_threshold: String(obj.score_block_threshold ?? '0'),
      upload_filename_scan_limit: String(obj.upload_filename_scan_limit ?? '0'),
      post_body_scan_limit: String(obj.post_body_scan_limit ?? '2097152'),
      cc_check: obj.cc_check || 'on',
      cc_rate: obj.cc_rate || '',
      cc_mode: obj.cc_mode || 'ip',
      cc_block_ttl: String(obj.cc_block_ttl || '600'),
      waf_output: obj.waf_output || 'html',
      waf_redirect_url: obj.waf_redirect_url || '',
      log_dir: obj.log_dir || '',
      rule_dir: obj.rule_dir || ''
    }
  } catch { /* keep defaults */ }
}

async function saveWAFConfigForm() {
  const obj = JSON.parse(wafConfigContent.value || '{}')
  obj.waf_enable = wafConfigForm.value.waf_enable
  obj.trust_proxy_headers = wafConfigForm.value.trust_proxy_headers
  obj.white_url_check = wafConfigForm.value.white_url_check
  obj.white_ip_check = wafConfigForm.value.white_ip_check
  obj.white_ua_check = wafConfigForm.value.white_ua_check
  obj.black_ip_check = wafConfigForm.value.black_ip_check
  obj.url_check = wafConfigForm.value.url_check
  obj.url_args_check = wafConfigForm.value.url_args_check
  obj.user_agent_check = wafConfigForm.value.user_agent_check
  obj.header_check = wafConfigForm.value.header_check
  obj.cookie_check = wafConfigForm.value.cookie_check
  obj.post_check = wafConfigForm.value.post_check
  obj.referer_check = wafConfigForm.value.referer_check
  obj.file_upload_check = wafConfigForm.value.file_upload_check
  obj.bodyless = wafConfigForm.value.bodyless
  obj.multipart_streaming_check = wafConfigForm.value.multipart_streaming_check
  obj.match_cache = wafConfigForm.value.match_cache
  obj.score_block_threshold = parseInt(wafConfigForm.value.score_block_threshold) || 0
  obj.upload_filename_scan_limit = parseInt(wafConfigForm.value.upload_filename_scan_limit) || 0
  obj.post_body_scan_limit = parseInt(wafConfigForm.value.post_body_scan_limit) || 2097152
  obj.cc_check = wafConfigForm.value.cc_check
  obj.cc_rate = wafConfigForm.value.cc_rate
  obj.cc_mode = wafConfigForm.value.cc_mode
  obj.cc_block_ttl = parseInt(wafConfigForm.value.cc_block_ttl) || 600
  obj.waf_output = wafConfigForm.value.waf_output
  obj.waf_redirect_url = wafConfigForm.value.waf_redirect_url
  obj.log_dir = wafConfigForm.value.log_dir
  obj.rule_dir = wafConfigForm.value.rule_dir
  wafConfigContent.value = JSON.stringify(obj, null, 4)
  await saveWAFConfig()
}

async function fetchWAFRules() {
const sid = props.serverId
try {
const data = await client.get(`${apiBase.value}/waf/rules`)
if (sid !== props.serverId) return
wafRules.value = Array.isArray(data) ? data : (data.items || [])
} catch { if (sid === props.serverId) wafRules.value = [] }
}
async function openWAFRule(row) {
wafRuleName.value = row.name
try {
const data = await client.get(`${apiBase.value}/waf/rules/${row.name}`)
wafRuleSource.value = data.source || 'global'
wafRuleMergeMode.value = data.merge_mode || 'append'
// When the effective rule is merged (global + node), the editor shows ONLY the
// node-specific part so saving won't duplicate/overwrite the global content.
if (data.source === 'merged') {
  wafRuleGlobalPreview.value = data.global_content || ''
  wafRuleContent.value = data.node_content || ''
} else {
  wafRuleGlobalPreview.value = data.source === 'global' ? (data.content || '') : ''
  wafRuleContent.value = data.source === 'global' ? '' : (data.content || '')
}
wafRuleVisible.value = true
} catch { ElMessage.error(t('common.failed')) }
}
async function saveWAFRule() {
try {
await client.put(`${apiBase.value}/waf/rules/${wafRuleName.value}`, {
  content: wafRuleContent.value,
  merge_mode: wafRuleMergeMode.value
})
ElMessage.success(t('common.success'))
wafRuleVisible.value = false
fetchWAFRules()
} catch { ElMessage.error(t('common.failed')) }
}

// Site WAF Config Dialog
const siteWAFVisible = ref(false)
const siteWAFDomain = ref('')
const siteWAFTab = ref('config')
const siteWAFConfig = ref({})
const siteWAFRuleMode = ref('global')
const siteWAFDomainRules = ref([])
const siteWAFRuleEditorVisible = ref(false)
const siteWAFRuleEditing = ref('')
const siteWAFRuleEditingContent = ref('')
const siteWAFRuleGlobalPreview = ref('')
const siteWAFDomainMergeMode = ref('append')

async function openSiteWAF(row) {
const d = row.domain.replace(/:\d+$/, '')
siteWAFDomain.value = d
siteWAFTab.value = 'config'
try {
// Load global WAF config as baseline
const globalRes = await client.get(`${apiBase.value}/waf/config`, { params: { proxy_type: 'caddy' } })
const globalCfg = JSON.parse(globalRes.content || '{}')
// Load domain config
const data = await client.get(`${apiBase.value}/waf/domain-config`)
const obj = JSON.parse(data.content || '{}')
const cfg = obj[d] || {}
// Merge: domain config overrides global config
const merged = { ...globalCfg, ...cfg }
    siteWAFConfig.value = {
      waf_enable: merged.waf_enable || 'on',
      trust_proxy_headers: merged.trust_proxy_headers || 'on',
      url_check: merged.url_check || 'on',
      url_args_check: merged.url_args_check || 'on',
      user_agent_check: merged.user_agent_check || 'on',
      header_check: merged.header_check || 'on',
      cookie_check: merged.cookie_check || 'on',
      post_check: merged.post_check || 'on',
      referer_check: merged.referer_check || 'off',
file_upload_check: merged.file_upload_check || 'on',
bodyless: merged.bodyless || 'on',
multipart_streaming_check: merged.multipart_streaming_check || 'off',
upload_filename_scan_limit: String(merged.upload_filename_scan_limit ?? '0'),
post_body_scan_limit: String(merged.post_body_scan_limit ?? '2097152'),
white_url_check: merged.white_url_check || 'on',
      white_ip_check: merged.white_ip_check || 'on',
      white_ua_check: merged.white_ua_check || 'on',
      black_ip_check: merged.black_ip_check || 'on',
      cc_check: merged.cc_check || 'off',
      cc_rate: merged.cc_rate || '150/60',
      cc_mode: merged.cc_mode || 'ip',
      cc_block_ttl: String(merged.cc_block_ttl || '600'),
      score_block_threshold: String(merged.score_block_threshold ?? '0'),
      waf_output: merged.waf_output || 'html',
      waf_redirect_url: merged.waf_redirect_url || ''
    }
    siteWAFRuleMode.value = cfg.rule_dir ? 'custom' : 'global'
    if (siteWAFRuleMode.value === 'custom') {
      await loadSiteWAFDomainRules(d)
    }
  } catch { ElMessage.error(t('common.failed')) }
  siteWAFVisible.value = true
}

const domainRuleNames = ['args.rule', 'blackip.rule', 'combo.jsonl', 'cookie.rule', 'post.rule', 'url.rule', 'useragent.rule', 'whiteip.rule', 'whiteurl.rule', 'whiteua.rule', 'referer.rule', 'fileext.rule', 'header.rule', 'cdnip.rule']

async function loadSiteWAFDomainRules(domain) {
  // Always show all rule files, even if empty — user can click Edit to create content
  const rules = []
  for (const name of domainRuleNames) {
    try {
      const data = await client.get(`${apiBase.value}/waf/domain-rules/${domain}/${name}`)
      rules.push({ name, size: (data.content || '').length })
    } catch {
      rules.push({ name, size: 0 })
    }
  }
  siteWAFDomainRules.value = rules
}

async function onSiteWAFRuleModeChange(val) {
  if (val === 'custom') {
    try {
      await client.post(`${apiBase.value}/waf/enable-domain`, { domain: siteWAFDomain.value })
      await loadSiteWAFDomainRules(siteWAFDomain.value)
    } catch { ElMessage.error(t('common.failed')) }
  }
}

async function openSiteWAFDomainRule(row) {
siteWAFRuleEditing.value = row.name
try {
const data = await client.get(`${apiBase.value}/waf/domain-rules/${siteWAFDomain.value}/${row.name}`)
siteWAFRuleGlobalPreview.value = data.global_content || ''
siteWAFRuleEditingContent.value = data.content || ''
siteWAFDomainMergeMode.value = data.merge_mode || 'append'
siteWAFRuleEditorVisible.value = true
} catch { ElMessage.error(t('common.failed')) }
}

async function saveSiteWAFDomainRule() {
try {
await client.put(`${apiBase.value}/waf/domain-rules/${siteWAFDomain.value}/${siteWAFRuleEditing.value}`, {
content: siteWAFRuleEditingContent.value,
merge_mode: siteWAFDomainMergeMode.value,
})
ElMessage.success(t('common.success'))
siteWAFRuleEditorVisible.value = false
await loadSiteWAFDomainRules(siteWAFDomain.value)
  } catch { ElMessage.error(t('common.failed')) }
}

async function saveSiteWAFConfig() {
  try {
    const data = await client.get(`${apiBase.value}/waf/domain-config`)
    const obj = JSON.parse(data.content || '{}')
    const cfg = {}
    // 数值键统一写成数字（domain.json 与 NginxGuard config.lua 口径一致；
    // CaddyGuard 同样接受数字与数字字符串）。
    const numericKeys = ['cc_block_ttl', 'upload_filename_scan_limit', 'post_body_scan_limit', 'score_block_threshold']
    for (const [k, v] of Object.entries(siteWAFConfig.value)) {
      if (v === '' || v === undefined || v === null) continue
      if (numericKeys.includes(k)) {
        const n = Number(v)
        cfg[k] = Number.isFinite(n) ? n : v
        continue
      }
      cfg[k] = v
    }
    if (siteWAFRuleMode.value === 'custom') {
      cfg.rule_dir = wafRuleDirFor(siteWAFDomain.value)
    } else {
      // Global mode: remove rule_dir entirely so WAF engine reads global rules
      delete cfg.rule_dir
    }
    obj[siteWAFDomain.value] = cfg
    delete obj['_comment']
    const content = JSON.stringify(obj, null, 4)
    await client.put(`${apiBase.value}/waf/domain-config`, { content })
    ElMessage.success(t('common.success'))
    siteWAFVisible.value = false
    await fetchSites()
  } catch { ElMessage.error(t('common.failed')) }
}

// 同一组件实例可能被复用到另一个节点：先清掉旧节点状态，再整体重拉。
watch(() => props.serverId, () => {
  proxyInfo.value = {}
  guardian.value = {}
  allSites.value = []
  certificates.value = []
  inbounds.value = []
  wafConfigContent.value = ''
  wafRules.value = []
  // SNI 设置/日志模式必须同步清空：以前只清 proxyInfo，切换节点后若新节点
  // 请求失败或返回较慢，页面会继续显示上一个节点（常是面板本机）的 SNI 开关/端口。
  sniSettings.value = { enabled: false, listen_port: '443', local_port: '8443', default_target: '', proxy_protocol_rules: ['127.0.0.0/8', '::1'] }
  caddyLogMode.value = 'file'
  fetchProxyInfo()
  fetchPanelConfig()
  fetchSites()
  fetchCertificates()
  fetchSNISettings()
  fetchInbounds()
  fetchWAFConfig()
  fetchWAFRules()
  fetchWAFStatus()
})

onMounted(() => {
  fetchProxyInfo()
  fetchPanelConfig()
  fetchSites()
  fetchCertificates()
  fetchSNISettings()
  fetchInbounds()
  fetchWAFConfig()
  fetchWAFRules()
  fetchWAFStatus()
})
</script>
<style scoped>
:deep(.el-dialog__body) { max-height: calc(100vh - 200px); overflow-y: auto; }
</style>
