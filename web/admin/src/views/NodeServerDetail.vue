<template>
  <div>
    <!-- Header -->
    <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:16px">
      <div style="display:flex;align-items:center;gap:12px">
        <el-button text @click="goBack"><el-icon><ArrowLeft /></el-icon> {{ t('common.back') }}</el-button>
        <span style="font-size:18px;font-weight:600">{{ server?.name || '...' }}</span>
        <el-tag v-if="server" size="small" :type="server.is_local ? 'warning' : 'success'">
          {{ server.is_local ? t('nodeServer.localNode') : t('nodeServer.remoteNode') }}
        </el-tag>
        <el-tag v-if="server" size="small" :type="statusTag(server.agent_status)">
          <span :class="['status-dot', server.agent_status]"></span>
          {{ statusLabel(server.agent_status) }}
        </el-tag>
      </div>
      <el-button size="small" @click="loadServer"><el-icon><Refresh /></el-icon> {{ t('common.refresh') }}</el-button>
    </div>

    <!-- Server Info Bar -->
    <el-card v-if="server" shadow="hover" style="margin-bottom:16px" body-style="padding:12px 20px">
      <div style="display:flex;gap:32px;font-size:13px;flex-wrap:wrap">
        <div><span style="color:#909399">{{ t('nodeServer.hostname') }}: </span>{{ server.hostname }}</div>
        <div><span style="color:#909399">{{ t('nodeServer.region') }}: </span>{{ server.region || '-' }}</div>
        <div><span style="color:#909399">{{ t('nodeServer.nodeType') }}: </span>{{ nodeTypeLabel(server.node_type) }}</div>
        <div v-if="server.bandwidth_mbps"><span style="color:#909399">{{ t('nodeServer.bandwidthMbps') }}: </span>{{ server.bandwidth_mbps }} Mbps</div>
        <div v-if="server.agent_version"><span style="color:#909399">{{ t('nodeServer.agentVersion') }}: </span>{{ server.agent_version }}</div>
        <div v-if="server.last_heartbeat_at"><span style="color:#909399">{{ t('nodeServer.lastHeartbeat') }}: </span>{{ formatTime(server.last_heartbeat_at) }}</div>
      </div>
    </el-card>

    <!-- Tabs -->
    <el-tabs v-model="activeTab" type="border-card" @tab-change="onTabChange">
      <!-- Overview Tab -->
      <el-tab-pane :label="t('nodeServer.overview')" name="overview">
        <el-descriptions v-if="server" :column="isMobile ? 1 : 3" border>
          <el-descriptions-item :label="t('common.name')">{{ server.name }}</el-descriptions-item>
          <el-descriptions-item :label="t('nodeServer.hostname')">{{ server.hostname }}</el-descriptions-item>
          <el-descriptions-item :label="t('nodeServer.region')">{{ server.region || '-' }}</el-descriptions-item>
          <el-descriptions-item :label="t('nodeServer.nodeType')">{{ nodeTypeLabel(server.node_type) }}</el-descriptions-item>
          <el-descriptions-item :label="t('nodeServer.agentStatus')">
            <el-tag size="small" :type="statusTag(server.agent_status)">{{ statusLabel(server.agent_status) }}</el-tag>
          </el-descriptions-item>
          <el-descriptions-item :label="t('nodeServer.agentVersion')">{{ server.agent_version || '-' }}</el-descriptions-item>
          <el-descriptions-item :label="t('nodeServer.lastHeartbeat')">{{ server.last_heartbeat_at ? formatTime(server.last_heartbeat_at) : '-' }}</el-descriptions-item>
          <el-descriptions-item :label="t('nodeServer.certStatus')">
            <template v-if="server.is_local">-</template>
            <template v-else-if="server.agent_cert_expires_at">
              <span>{{ formatTime(server.agent_cert_expires_at) }}</span>
              <el-tag v-if="server.agent_cert_invalid" size="small" type="danger" style="margin-left:6px">
                {{ t('nodeServer.certExpired') }}
              </el-tag>
              <el-tag v-else-if="agentCertExpiringSoon(server.agent_cert_expires_at)" size="small" type="warning" style="margin-left:6px">
                {{ t('nodeServer.certExpiringSoon') }}
              </el-tag>
            </template>
            <el-tag v-else size="small" type="info">{{ t('nodeServer.certNotIssued') }}</el-tag>
          </el-descriptions-item>
          <el-descriptions-item :label="t('nodeServer.isLocal')">
            <el-tag size="small" :type="server.is_local ? 'warning' : 'info'">{{ server.is_local ? t('common.yes') : t('common.no') }}</el-tag>
          </el-descriptions-item>
        </el-descriptions>

        <!--
          资源与流量：数据来自最新一条 server_metric（GetByID 已内嵌 resource_usage），
          与列表页是同一份数据，只是此前概览页没有展示。
          流量统计与配额解耦：没配月流量配额时也照样显示已用流量。
        -->
        <el-card v-if="server" shadow="never" style="margin-top:16px" body-style="padding:16px 20px">
          <template #header>
            <div style="display:flex;justify-content:space-between;align-items:center;gap:12px">
              <span style="font-weight:600">{{ t('dashboard.systemInfo') }}</span>
              <span v-if="usage && usage.last_updated" style="font-size:12px;color:#909399">
                {{ t('dashboard.lastUpdated') }}: {{ formatTime(usage.last_updated) }}
              </span>
            </div>
          </template>

          <div v-if="!usage" style="color:#909399;font-size:13px">{{ t('common.noData') }}</div>
          <template v-else>
            <el-row :gutter="24">
              <el-col v-for="item in usageBars" :key="item.key" :xs="24" :sm="8" style="margin-bottom:10px">
                <div style="display:flex;justify-content:space-between;font-size:12px;color:#606266;margin-bottom:4px;gap:8px">
                  <span>{{ item.label }}</span>
                  <span style="color:#909399">{{ item.text }}</span>
                </div>
                <el-progress :percentage="item.percent" :color="item.color" :stroke-width="8" :show-text="false" />
              </el-col>
            </el-row>

            <el-divider style="margin:8px 0 12px" />

            <el-descriptions :column="isMobile ? 1 : 3" size="small" border>
              <el-descriptions-item :label="t('dashboard.netTraffic')">
                ↓{{ formatRate(usage.net_rx_bytes_sec) }} ↑{{ formatRate(usage.net_tx_bytes_sec) }}
              </el-descriptions-item>
              <el-descriptions-item :label="t('dashboard.userTraffic')">
                ↓{{ formatRate(usage.traffic_downlink) }} ↑{{ formatRate(usage.traffic_uplink) }}
              </el-descriptions-item>
              <el-descriptions-item :label="t('nodeServer.monthlyUsedTraffic')">
                <span>{{ formatBytes(server.traffic_used_bytes) }}</span>
                <span v-if="server.traffic_quota_bytes > 0" style="color:#909399"> / {{ formatBytes(server.traffic_quota_bytes) }}</span>
                <span v-else style="color:#909399"> / {{ t('nodeServer.trafficUnlimited') }}</span>
              </el-descriptions-item>
              <el-descriptions-item :label="t('dashboard.connections')">{{ usage.tcp_connections || 0 }}</el-descriptions-item>
              <el-descriptions-item :label="t('dashboard.systemLoad')">{{ (usage.load_1m || 0).toFixed(2) }}</el-descriptions-item>
              <el-descriptions-item v-if="usage.egress_interface" :label="t('nodeServer.egressInterface')">
                {{ usage.egress_interface }}
                ↓{{ formatBytes(usage.egress_rx_bytes) }} ↑{{ formatBytes(usage.egress_tx_bytes) }}
              </el-descriptions-item>
            </el-descriptions>
          </template>
        </el-card>

        <!--
          证书失效恢复入口：只在 Agent 证书过期/未签发时出现。
          证书正常时不显示——此时续签由面板自动推送，不需要（也不应该）重新引导。
        -->
        <el-alert
          v-if="server && !server.is_local && server.agent_cert_invalid"
          type="error"
          :closable="false"
          show-icon
          style="margin-top:16px"
        >
          <template #title>{{ t('nodeServer.certInvalidTitle') }}</template>
          <div style="line-height:1.9">
            {{ t('nodeServer.certInvalidHint') }}
            <div style="margin-top:8px">
              <el-button v-if="$can('admin')" size="small" type="danger" :loading="regenLoading" @click="regenerateBootstrapToken">
                {{ t('nodeServer.regenerateToken') }}
              </el-button>
            </div>
          </div>
        </el-alert>

        <!-- Agent Update Section -->
        <el-card v-if="server && !server.is_local" shadow="never" style="margin-top:16px">
          <template #header>
            <div style="display:flex;align-items:center;gap:8px">
              <el-icon><Upload /></el-icon>
              <span style="font-weight:600">{{ t('nodeServer.agentUpdate') }}</span>
            </div>
          </template>

          <!-- Current vs Panel Version -->
          <div style="display:flex;gap:24px;align-items:center;margin-bottom:16px;flex-wrap:wrap">
            <div>
              <span style="color:#909399;font-size:13px">{{ t('nodeServer.currentAgentVersion') }}: </span>
              <el-tag size="small" type="info">{{ server.agent_version || 'unknown' }}</el-tag>
            </div>
            <div v-if="hasLocalAgent">
              <span style="color:#909399;font-size:13px">{{ t('nodeServer.panelLocalVersion') }}: </span>
              <el-tag size="small" :type="server.agent_version === panelAgentVersion.version ? 'success' : 'warning'">
                {{ panelAgentVersion.version }}
              </el-tag>
              <el-button
                size="small" type="primary" style="margin-left:8px"
                :disabled="server.agent_version === panelAgentVersion.version || updating"
                :loading="updating"
                @click="pushUpdateFromPanel"
              >
                {{ t('nodeServer.updateFromPanel') }}
              </el-button>
            </div>
            <div v-else-if="panelVersionLoading">
              <el-text type="info" size="small">{{ t('nodeServer.loadingPanelVersion') }}</el-text>
            </div>
            <div v-else>
              <el-text type="info" size="small">{{ t('nodeServer.noAgentBinary') }}</el-text>
            </div>
          </div>

          <template v-if="githubReleases.length > 0 || releasesLoading">
          <el-divider content-position="center">
            {{ hasLocalAgent ? t('nodeServer.orFromGitHub') : t('nodeServer.updateFromGithub') }}
          </el-divider>

          <!-- GitHub Releases -->
          <div v-loading="releasesLoading">
            <div v-if="githubReleases.length === 0 && !releasesLoading" style="text-align:center;padding:20px;color:#909399">
              {{ t('nodeServer.noReleases') }}
            </div>
            <el-radio-group v-model="selectedRelease" style="display:flex;flex-wrap:wrap;gap:8px;margin-bottom:12px">
              <el-radio-button
                v-for="rel in githubReleases" :key="rel.version"
                :value="rel.version"
              >
                {{ rel.version }}
                <el-tag v-if="rel.prerelease" size="small" type="warning" style="margin-left:4px">pre</el-tag>
              </el-radio-button>
            </el-radio-group>

            <div v-if="selectedRelease" style="margin-bottom:12px">
              <div style="font-size:13px;color:#909399;margin-bottom:4px">{{ t('nodeServer.availableAssets') }}</div>
              <div style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:4px">
                <el-tag v-for="asset in selectedReleaseAssets" :key="asset.name" size="small" type="info">
                  {{ asset.os }}/{{ asset.arch }}
                </el-tag>
              </div>
              <div style="font-size:11px;color:#999">{{ t('nodeServer.githubAssetAutoHint') }}</div>
            </div>

            <el-button
              size="small" type="primary"
              :disabled="!selectedRelease || updating"
              :loading="updating"
              @click="pushUpdateFromGitHub"
            >
              {{ t('nodeServer.updateFromGitHub') }}
            </el-button>
          </div>
          </template>

          <!-- Update Status -->
          <div v-if="updateTask" style="margin-top:16px;padding:12px;background:#f5f7fa;border-radius:4px">
            <div style="display:flex;align-items:center;gap:8px">
              <span style="font-size:13px;font-weight:600">{{ t('nodeServer.updateStatus') }}:</span>
              <el-tag size="small" :type="updateStatusTag(updateTask.status)">{{ updateTask.status }}</el-tag>
              <span style="font-size:13px;color:#909399">{{ updateTask.from_version }} → {{ updateTask.to_version }}</span>
            </div>
            <div v-if="updateTask.error" style="margin-top:4px;font-size:12px;color:#f56c6c">{{ updateTask.error }}</div>
          </div>
        </el-card>
      </el-tab-pane>

      <!-- 节点安全体检（只读） -->
      <el-tab-pane :label="t('nodeCheckup.tab')" name="checkup">
        <NodeCheckupTab :server-id="serverId" :key="activeTab + '/checkup'" />
      </el-tab-pane>

      <!-- Protocol Config Tab -->
      <el-tab-pane :label="t('menu.protoCenter')" name="protocols">
        <ProtocolCenter :server-id="serverId" :key="activeTab + '/protocols'" />
      </el-tab-pane>

      <!-- Proxy Management Tab -->
      <el-tab-pane :label="t('menu.proxy')" name="proxy">
        <ProxyManagement :server-id="serverId" :is-local="server?.is_local || false" :key="activeTab + '/proxy'" />
      </el-tab-pane>

      <!-- Core Process Tab (merged: binary management + process control + guardian) -->
      <el-tab-pane :label="t('service.tabs.process')" name="process">
        <CoreProcessTab :server-id="serverId" :key="activeTab + '/process'" />
      </el-tab-pane>

      <!-- Core Traffic Tab (per node: monthly trend + realtime rate) -->
      <el-tab-pane :label="t('dashboard.coreTraffic')" name="traffic">
        <CoreTrafficTab :server-id="serverId" :key="activeTab + '/traffic'" />
      </el-tab-pane>

      <!-- WARP Tab (per node) -->
      <el-tab-pane :label="t('service.tabs.warp')" name="warp">
        <WarpTab :server-id="serverId" :key="activeTab + '/warp'" />
      </el-tab-pane>

      <!-- Direct Domains Tab (per node) -->
      <el-tab-pane :label="t('nodeServer.directDomains')" name="shareDomain">
        <ShareDomainTab :server-id="serverId" :key="activeTab + '/shareDomain'" />
      </el-tab-pane>

      <!-- Certificates Tab -->
      <el-tab-pane :label="t('rateLimit.tabLabel')" name="rateLimit">
        <RateLimitTab :server-id="serverId" :key="activeTab + '/rateLimit'" />
      </el-tab-pane>
      <el-tab-pane :label="t('menu.certificates')" name="certs">
        <div style="padding:20px">
          <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px">
            <span style="font-size:14px;font-weight:600">{{ t('nodeServer.certList') }}</span>
            <div style="display:flex;gap:8px">
              <el-button size="small" @click="showCertBindDialog = true">{{ t('nodeServer.bindCert') }}</el-button>
              <el-button size="small" type="primary" @click="loadCerts"><el-icon><Refresh /></el-icon> {{ t('common.refresh') }}</el-button>
            </div>
          </div>
          <el-alert type="info" :closable="false" style="margin-bottom:12px;font-size:12px">
            {{ t('nodeServer.certAutoDetectHint') }}
          </el-alert>
          <el-table v-if="!isMobile" :data="certPagedList" v-loading="certLoading" stripe size="small">
            <el-table-column prop="id" label="ID" width="60" />
            <el-table-column prop="domain" :label="t('nodeServer.certDomain')" min-width="140" />
            <el-table-column :label="t('nodeServer.certSource')" min-width="180">
              <template #default="{row}">
                <div style="display:flex;flex-wrap:wrap;gap:2px">
                  <el-tag v-for="src in (row.sources || [])" :key="src" size="small" :type="sourceTagType(src)">{{ sourceLabel(src) }}</el-tag>
                </div>
              </template>
            </el-table-column>
            <el-table-column prop="issuer" label="Issuer" width="140" show-overflow-tooltip />
            <el-table-column :label="t('nodeServer.certProvider')" width="90">
              <template #default="{row}">
                <el-tag size="small" type="info">{{ row.provider_type || '-' }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column :label="t('nodeServer.certAutoRenew')" width="80">
              <template #default="{row}">
                <el-tag size="small" :type="row.auto_renew ? 'success' : 'info'">{{ row.auto_renew ? t('common.yes') : t('common.no') }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column :label="t('nodeServer.certExpiry')" width="170">
              <template #default="{row}">
                <el-tag v-if="row.expires_at" size="small" :type="certExpiringSoon(row.expires_at) ? 'warning' : 'success'">
                  {{ formatTime(row.expires_at) }}
                </el-tag>
                <span v-else>-</span>
              </template>
            </el-table-column>
            <el-table-column :label="t('nodeServer.certPath')" width="200" show-overflow-tooltip>
              <template #default="{row}">
                <span style="font-size:12px;color:#909399">{{ row.cert_path || '-' }}</span>
              </template>
            </el-table-column>
            <el-table-column :label="t('common.actions')" width="120">
              <template #default="{row}">
                <el-button size="small" type="primary" plain :loading="syncingCertId === row.id" @click="syncCertToNode(row)">
                  {{ t('nodeServer.syncCert') }}
                </el-button>
              </template>
            </el-table-column>
          </el-table>
          <MobileCards
            v-else
            :rows="certPagedList"
            title-field="domain"
            :fields="certCardFields"
          >
            <template #actions="{ row }">
              <el-button size="small" type="primary" plain :loading="syncingCertId === row.id" @click="syncCertToNode(row)">
                {{ t('nodeServer.syncCert') }}
              </el-button>
            </template>
          </MobileCards>
          <PaginationBar v-model:page="certPage" v-model:page-size="certSize" :total="certTotal" />
          <div v-if="certificates.length === 0 && !certLoading" style="text-align:center;padding:40px;color:#909399">
            {{ t('nodeServer.noCerts') }}
          </div>
        </div>

        <!-- Bind Certificate Dialog -->
        <el-dialog v-model="showCertBindDialog" :title="t('nodeServer.bindCert')" width="600">
          <el-form label-width="120px">
            <el-form-item :label="t('nodeServer.selectCert')">
              <el-select v-model="certBindId" style="width:100%" :placeholder="t('nodeServer.selectCertPlaceholder')" filterable>
                <el-option v-for="c in allCerts" :key="c.id" :label="`${c.domain} (${(c.key_type||'').toUpperCase()}${c.key_bits?' '+c.key_bits:''} · ${c.issuer})`" :value="c.id" />
              </el-select>
            </el-form-item>
          </el-form>
          <template #footer>
            <el-button @click="showCertBindDialog = false">{{ t('common.cancel') }}</el-button>
            <el-button type="primary" :loading="certBinding" @click="handleBindCert">{{ t('common.confirm') }}</el-button>
          </template>
        </el-dialog>
      </el-tab-pane>

      <el-tab-pane :label="t('onlineUsers.tabLabel')" name="online">
        <div style="padding:12px">
          <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;flex-wrap:wrap;gap:8px">
            <div style="display:flex;gap:12px;flex-wrap:wrap">
              <el-tag type="success" effect="dark">{{ t('onlineUsers.totalSubscriptions') }} {{ onlineData?.online_subscriptions || 0 }}</el-tag>
              <el-tag type="info" effect="dark">{{ t('onlineUsers.totalDevices') }} {{ onlineData?.online_devices || 0 }}</el-tag>
              <el-tag effect="plain">{{ t('onlineUsers.totalUp') }} {{ formatBytes(onlineData?.total_uplink_bytes || 0) }}</el-tag>
              <el-tag effect="plain">{{ t('onlineUsers.totalDown') }} {{ formatBytes(onlineData?.total_downlink_bytes || 0) }}</el-tag>
            </div>
            <div style="display:flex;gap:8px;align-items:center">
              <el-input v-model="onlineKeyword" :placeholder="t('onlineUsers.search')" clearable size="small" style="width:200px" @input="onOnlineKeywordInput" @clear="onOnlineFilterChange">
                <template #prefix><el-icon><Search /></el-icon></template>
              </el-input>
              <span style="font-size:12px;color:#909399" v-if="onlineData?.updated_at">{{ t('onlineUsers.updatedAt') }} {{ formatAgo(onlineData.updated_at) }}</span>
              <el-button size="small" :loading="onlineLoading" @click="loadOnlineUsers">
                <el-icon><Refresh /></el-icon> {{ t('common.refresh') }}
              </el-button>
            </div>
          </div>

          <el-alert v-if="onlineError" type="error" :closable="false" style="margin-bottom:12px">{{ onlineError }}</el-alert>

          <el-table v-if="!isMobile" :data="onlineData?.users || []" v-loading="onlineLoading" :row-key="onlineRowKey" border stripe size="small">
            <el-table-column type="expand">
              <template #default="{row}">
                <el-table :data="row.sessions || []" size="mini" border>
                  <el-table-column prop="ip" label="IP" min-width="150" />
                  <el-table-column :label="t('onlineUsers.lastActive')" min-width="110">
                    <template #default="{row:s}">{{ formatAgo(s.last_seen) }}</template>
                  </el-table-column>
                  <el-table-column :label="t('onlineUsers.duration')" min-width="110">
                    <template #default="{row:s}">{{ formatSessionDuration(s) }}</template>
                  </el-table-column>
                </el-table>
                <div v-if="!(row.sessions || []).length" style="padding:6px 4px;font-size:12px;color:#909399">
                  {{ t('onlineUsers.noIp') }}
                </div>
              </template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.subscription')" min-width="240">
              <template #default="{row}">
                <div>{{ row.email }}</div>
                <div style="font-size:12px;color:#909399">ID: {{ row.subscription_id }}</div>
              </template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.inbound')" min-width="180" show-overflow-tooltip>
              <template #default="{row}">
                <span v-if="row.inbound_name || row.inbound_tag">
                  {{ row.inbound_name || row.inbound_tag }}<span v-if="row.inbound_port" style="color:#909399">:{{ row.inbound_port }}</span>
                </span>
                <span v-else style="color:#c0c4cc">-</span>
              </template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.core')" width="110" align="center">
              <template #default="{row}">
                <el-tag v-if="row.core_type === 'singbox'" size="small" type="warning">sing-box</el-tag>
                <el-tag v-else-if="row.core_type === 'xray'" size="small" type="success">xray</el-tag>
                <span v-else style="color:#c0c4cc">-</span>
              </template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.clientPlan')" min-width="170" show-overflow-tooltip>
              <template #default="{row}">
                <div>{{ row.client_name || row.email }}</div>
                <div v-if="row.plan_name" style="font-size:12px;color:#909399">{{ row.plan_name }}</div>
              </template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.devices')" width="90" align="center">
              <template #default="{row}">
                <el-tooltip v-if="!(row.sessions || []).length" :content="t('onlineUsers.noIp')" placement="top">
                  <span style="color:#c0c4cc">—</span>
                </el-tooltip>
                <span v-else>{{ (row.sessions || []).length }}</span>
              </template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.speedLimit')" width="140" align="center">
              <template #default="{row}">
                <span v-if="(row.speed_limit_down_mbps || 0) > 0 || (row.speed_limit_up_mbps || 0) > 0">
                  ↓{{ row.speed_limit_down_mbps || 0 }} / ↑{{ row.speed_limit_up_mbps || 0 }}
                  <div style="font-size:11px;color:#909399">Mbps</div>
                </span>
                <span v-else style="color:#c0c4cc;font-size:12px">{{ t('onlineUsers.unlimited') }}</span>
              </template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.upRate')" width="120">
              <template #default="{row}">{{ formatRate(row.uplink_rate) }}</template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.downRate')" width="120">
              <template #default="{row}">{{ formatRate(row.downlink_rate) }}</template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.totalUp')" width="100">
              <template #default="{row}">{{ formatBytes(row.uplink_bytes) }}</template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.totalDown')" width="100">
              <template #default="{row}">{{ formatBytes(row.downlink_bytes) }}</template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.lastActive')" width="100">
              <template #default="{row}">{{ formatAgo(row.last_seen) }}</template>
            </el-table-column>
            <el-table-column :label="t('onlineUsers.duration')" width="100">
              <template #default="{row}">{{ formatDuration(onlineNow() - (row.first_seen || 0)) }}</template>
            </el-table-column>
          </el-table>
          <MobileCards
            v-else
            :rows="onlineData?.users || []"
            title-field="email"
            :fields="onlineCardFields"
          />

          <el-empty v-if="!onlineLoading && (!onlineData?.users || onlineData.users.length === 0)" :description="t('onlineUsers.noOnline')" style="margin-top:20px" />

          <div v-if="(onlineData?.filtered_total || 0) > 0" style="display:flex;justify-content:flex-end;margin-top:14px">
            <el-pagination
              v-model:current-page="onlinePage"
              v-model:page-size="onlinePageSize"
              :total="onlineData?.filtered_total || 0"
              :page-sizes="[20, 50, 100]"
              layout="total, sizes, prev, pager, next"
              background
              size="small"
              @size-change="onOnlineSizeChange"
              @current-change="onOnlinePageChange"
            />
          </div>

          <!-- sing-box 实时连接：sing-box 的连接不含用户字段，只能给源 IP/入站/目标 -->
          <el-divider content-position="left">
            <span style="display:inline-flex;align-items:center;gap:8px">
              {{ t('onlineUsers.connections') }}
              <el-button size="small" text :loading="connLoading" @click="loadSingboxConnections">
                <el-icon><Refresh /></el-icon>
              </el-button>
            </span>
          </el-divider>
          <div style="font-size:12px;color:#909399;margin-bottom:8px">{{ t('onlineUsers.connectionsHint') }}</div>
          <el-alert
            v-if="connData?.unsupported"
            type="info"
            :closable="false"
            style="margin-bottom:8px"
          >{{ connReasonText }}</el-alert>
          <template v-else>
            <!-- 几千条活跃连接时：服务端分页（默认 50、上限 200）+ 入口/关键字筛选，
                 前端只渲染当前页，避免整表渲染把页面卡死。 -->
            <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:8px">
              <el-input
                v-model="connKeyword"
                :placeholder="t('onlineUsers.connSearch')"
                clearable
                size="small"
                style="width:200px"
                @input="onConnKeywordInput"
                @clear="onConnFilterChange"
              >
                <template #prefix><el-icon><Search /></el-icon></template>
              </el-input>
              <el-select
                v-model="connInbound"
                :placeholder="t('onlineUsers.connInbound')"
                clearable
                size="small"
                style="width:230px"
                @change="onConnFilterChange"
              >
                <el-option
                  v-for="it in connData?.by_inbound || []"
                  :key="it.inbound_tag"
                  :label="(it.inbound_name || it.inbound_tag) + ' (' + it.count + ')'"
                  :value="it.inbound_tag"
                />
              </el-select>
              <el-tag effect="plain" size="small">{{ t('onlineUsers.connTotal') }} {{ connData?.total || 0 }}</el-tag>
              <el-tag effect="plain" size="small">↑ {{ formatBytes(connData?.upload_total) }} / ↓ {{ formatBytes(connData?.download_total) }}</el-tag>
              <span v-if="connData?.total > (connData?.items || []).length" style="font-size:12px;color:#e6a23c">
                {{ t('onlineUsers.connPagedHint') }}
              </span>
            </div>
            <el-table
              :data="connData?.items || []"
              v-loading="connLoading"
              border
              stripe
              size="small"
            >
              <el-table-column prop="source_ip" :label="t('onlineUsers.connSource')" min-width="160">
                <template #default="{ row }">{{ row.source_ip }}<span v-if="row.source_port" style="color:#909399">:{{ row.source_port }}</span></template>
              </el-table-column>
              <el-table-column :label="t('onlineUsers.connInbound')" min-width="200" show-overflow-tooltip>
                <template #default="{ row }">
                  <span v-if="row.inbound_name || row.inbound_tag">{{ row.inbound_name || row.inbound_tag }}<span v-if="row.inbound_port" style="color:#909399">:{{ row.inbound_port }}</span></span>
                  <span v-else style="color:#909399">{{ row.inbound }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="destination" :label="t('onlineUsers.connDestination')" min-width="200" show-overflow-tooltip />
              <el-table-column :label="t('onlineUsers.connTraffic')" width="160">
                <template #default="{ row }">↑{{ formatBytes(row.upload) }} ↓{{ formatBytes(row.download) }}</template>
              </el-table-column>
              <el-table-column :label="t('onlineUsers.duration')" width="110">
                <template #default="{ row }">{{ formatDuration((connData?.updated_at || 0) - (row.start || 0)) }}</template>
              </el-table-column>
            </el-table>
            <el-empty
              v-if="!connLoading && (!connData?.items || connData.items.length === 0)"
              :description="t('onlineUsers.connEmpty')"
            />
            <div v-if="(connData?.total || 0) > 0" style="display:flex;justify-content:flex-end;margin-top:10px">
              <el-pagination
                v-model:current-page="connPage"
                v-model:page-size="connPageSize"
                :total="connData?.total || 0"
                :page-sizes="[50, 100, 200]"
                layout="total, sizes, prev, pager, next"
                background
                size="small"
                @current-change="loadSingboxConnections"
                @size-change="onConnFilterChange"
              />
            </div>
          </template>
        </div>
      </el-tab-pane>
    </el-tabs>

    <!-- 重新生成 Bootstrap Token（仅证书失效时可用）-->
    <el-dialog v-model="regenVisible" :title="t('nodeServer.regenerateToken')" width="680px">
      <el-alert type="warning" :closable="false" show-icon style="margin-bottom:12px">
        <template #title>{{ t('nodeServer.regenerateOnceWarn') }}</template>
      </el-alert>
      <el-alert v-if="isInsecureContext" type="error" :closable="false" show-icon style="margin-bottom:12px">
        <template #title>{{ t('nodeServer.insecureTokenWarning') }}</template>
      </el-alert>
      <el-form label-width="90px">
        <el-form-item :label="t('nodeServer.bootstrapToken')">
          <el-input v-model="regenToken" readonly>
            <template #append>
              <el-button @click="copyText(regenToken)">{{ t('nodeServer.copyCmd') }}</el-button>
            </template>
          </el-input>
        </el-form-item>
        <el-form-item :label="t('nodeServer.tokenExpiresAt')">
          <span>{{ regenExpiresAt ? formatTime(regenExpiresAt) : '-' }}</span>
        </el-form-item>
        <el-form-item :label="t('nodeServer.recoverySteps')">
          <el-input v-model="regenCmd" type="textarea" :rows="7" readonly />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button size="small" @click="copyText(regenCmd)">{{ t('nodeServer.copyCmd') }}</el-button>
        <el-button size="small" type="primary" @click="regenVisible = false">{{ t('common.confirm') }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh, Upload, Search } from '@element-plus/icons-vue'
import client from '../api/client'
import { useClientPagination } from '../composables/useClientPagination'
import { useIsMobile } from '../composables/useIsMobile'
import PaginationBar from '../components/PaginationBar.vue'
import MobileCards from '../components/MobileCards.vue'
import { getAgentVersion, getAgentReleases, updateAgent, getPendingAgentUpdates, distributeCertificate, associateCertificate, generateBootstrapToken } from '../api/nodeServer'
import ProtocolCenter from './protocols/ProtocolCenter.vue'
import ProxyManagement from './ProxyManagement.vue'
import CoreProcessTab from './node-server/CoreProcessTab.vue'
import WarpTab from './services/WarpTab.vue'
import ShareDomainTab from './services/ShareDomainTab.vue'
import RateLimitTab from './services/RateLimitTab.vue'
import CoreTrafficTab from './node-server/CoreTrafficTab.vue'
import NodeCheckupTab from './node-server/NodeCheckupTab.vue'
import { useQueryState } from '../composables/useQueryState'
import { notifyCfipRefresh } from '../composables/useAutoRefresh'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const serverId = parseInt(route.params.id) || 0
const activeTab = useQueryState('tab', 'overview')

// 标签页常驻挂载：切回「直连域名」时刷新探测结果/池健康，避免看到旧数据。
function onTabChange(name) {
  if (name === 'shareDomain') notifyCfipRefresh()
  // 常驻 tab 里也有内联数据：切回概览/证书时同步刷新，避免只靠子组件 key。
  if (name === 'overview') loadServer()
  if (name === 'certs') { loadCerts(); loadAllCerts() }
}
const server = ref(null)
const certificates = ref([])

const { paged: certPagedList, page: certPage, pageSize: certSize, total: certTotal } = useClientPagination(certificates, { pageKey: 'certPage', pageSizeKey: 'certSize' })
const certLoading = ref(false)

// Agent update state
const panelAgentVersion = ref(null)
const panelVersionLoading = ref(false)
const githubReleases = ref([])
const releasesLoading = ref(false)
const selectedRelease = ref('')
const updating = ref(false)

// 面板本地「有二进制且有版本号」才允许走本地推送；VERSION 缺失时后端返回 unknown。
const hasLocalAgent = computed(() => {
  const v = panelAgentVersion.value?.version
  return !!v && v !== 'unknown'
})
const updateTask = ref(null)
let pollTimer = null

// Cert sync
const syncingCertId = ref(null)

// Cert bind dialog
const showCertBindDialog = ref(false)
const certBindId = ref(null)
const certBinding = ref(false)
const allCerts = ref([])

const nodeTypeOptions = {
  standalone: t('nodeServer.nodeTypeStandalone'),
  primary: t('nodeServer.nodeTypePrimary'),
  mirror: t('nodeServer.nodeTypeMirror'),
  chain_entry: t('nodeServer.nodeTypeChainEntry'),
  chain_exit: t('nodeServer.nodeTypeChainExit'),
}

const statusLabels = {
  online: t('nodeServer.statusOnline'),
  offline: t('nodeServer.statusOffline'),
  degraded: t('nodeServer.statusDegraded'),
  pending: t('nodeServer.statusPending'),
}

const selectedReleaseAssets = computed(() => {
  if (!selectedRelease.value) return []
  const rel = githubReleases.value.find(r => r.version === selectedRelease.value)
  return rel?.assets || []
})

function nodeTypeLabel(nt) { return nodeTypeOptions[nt] || nt || '-' }
function statusLabel(s) { return statusLabels[s] || s || '-' }
function statusTag(s) {
  if (s === 'online') return 'success'
  if (s === 'degraded') return 'warning'
  if (s === 'pending') return 'info'
  return 'danger'
}
function updateStatusTag(s) {
  if (s === 'done') return 'success'
  if (s === 'failed') return 'danger'
  if (s === 'pending') return 'info'
  return 'warning'
}
function formatTime(ts) {
  if (!ts || ts === '0001-01-01T00:00:00Z') return '-'
  return new Date(ts).toLocaleString()
}

function goBack() { router.push('/node-servers') }

// ── 概览页资源/流量 ──
// server.resource_usage 是后端 GetByID 内嵌的最新一条 server_metric；
// traffic_used_bytes 是内核（xray/sing-box）用户流量累计，与是否配置配额无关。
const usage = computed(() => server.value?.resource_usage || null)

function clampPercent(v) {
  const n = Number(v) || 0
  return Math.max(0, Math.min(100, n))
}
function usageColor(v, normal) {
  const n = Number(v) || 0
  return n >= 90 ? '#f56c6c' : n >= 75 ? '#e6a23c' : normal
}
const usageBars = computed(() => {
  const u = usage.value
  if (!u) return []
  const pct = (v) => (Number(v) || 0).toFixed(1) + '%'
  const parts = (used, total) => {
    if (!total) return ''
    return `${formatBytes(used)} / ${formatBytes(total)}`
  }
  return [
    {
      key: 'cpu',
      label: t('dashboard.cpu'),
      text: pct(u.cpu_usage) + (u.cpu_cores ? ` · ${u.cpu_cores}C` : ''),
      percent: clampPercent(u.cpu_usage),
      color: usageColor(u.cpu_usage, '#409eff'),
    },
    {
      key: 'mem',
      label: t('dashboard.memory'),
      text: `${parts(u.mem_used_bytes, u.mem_total_bytes)} (${pct(u.mem_usage)})`,
      percent: clampPercent(u.mem_usage),
      color: usageColor(u.mem_usage, '#67c23a'),
    },
    {
      key: 'disk',
      label: t('dashboard.disk'),
      text: `${parts(u.disk_used_bytes, u.disk_total_bytes)} (${pct(u.disk_usage)})`,
      percent: clampPercent(u.disk_usage),
      color: usageColor(u.disk_usage, '#e6a23c'),
    },
  ]
})


function certExpiringSoon(ts) {
  if (!ts) return false
  const days = (new Date(ts).getTime() - Date.now()) / 86400000
  return days < 30
}

// Agent mTLS 证书：面板在到期前 3 天开始自动续签，所以用同一个窗口做"即将过期"提示
function agentCertExpiringSoon(ts) {
  if (!ts) return false
  const days = (new Date(ts).getTime() - Date.now()) / 86400000
  return days < 3
}

// ── 证书失效后的重新引导（仅当 agent_cert_invalid 为真时才提供入口）──
const regenVisible = ref(false)
const regenLoading = ref(false)
const regenToken = ref('')
const regenCmd = ref('')
const regenExpiresAt = ref(null)
// 非 HTTPS 时令牌会明文传输（引导令牌可换到 Agent 证书），必须提示
const isInsecureContext = computed(() => window.location.protocol !== 'https:' && !['localhost', '127.0.0.1'].includes(window.location.hostname))

async function regenerateBootstrapToken() {
  regenLoading.value = true
  try {
    const res = await generateBootstrapToken(serverId)
    const token = res?.token || ''
    if (!token) {
      ElMessage.error(t('nodeServer.cannotGenerateDeployToken'))
      return
    }
    regenToken.value = token
    regenExpiresAt.value = res?.expires_at || null
    regenCmd.value = buildRecoveryCmd(token)
    regenVisible.value = true
    // 令牌生成后 bootstrap_required 会变成 true，刷新一次让页面状态跟上
    loadServer()
  } catch (e) {
    // 后端会拒发（证书仍有效/本地面板节点），把具体原因显示出来，别吞成通用错误
    ElMessage.error(e?.response?.data?.message || t('nodeServer.generateDeployFailed'))
  } finally {
    regenLoading.value = false
  }
}

// 恢复步骤：只替换 bootstrap.token，不动其它配置（配置里的 host/port 仍然有效）
function buildRecoveryCmd(token) {
  return [
    t('nodeServer.recoveryStep1'),
    `sed -i 's|^[[:space:]]*token:.*|  token: "${token}"|' /opt/corefusion-agent/config.yaml`,
    '',
    t('nodeServer.recoveryStep2'),
    'systemctl restart corefusion-agent || (pkill -9 -x corefusion-agent; sleep 1; cd /opt/corefusion-agent && setsid nohup ./corefusion-agent -config config.yaml >> /tmp/agent.log 2>&1 &)',
    '',
    t('nodeServer.recoveryStep3'),
    'journalctl -u corefusion-agent -n 20 --no-pager | grep -iE "bootstrap|mTLS|connected to panel"',
  ].join('\n')
}

function copyText(text) {
  if (!text) return
  if (navigator.clipboard && window.isSecureContext) {
    navigator.clipboard.writeText(text)
      .then(() => ElMessage.success(t('nodeServer.copied')))
      .catch(() => fallbackCopyText(text))
    return
  }
  fallbackCopyText(text)
}

function fallbackCopyText(text) {
  const ta = document.createElement('textarea')
  ta.value = text
  ta.style.position = 'fixed'
  ta.style.left = '-9999px'
  document.body.appendChild(ta)
  ta.select()
  try {
    document.execCommand('copy')
    ElMessage.success(t('nodeServer.copied'))
  } catch (e) {
    ElMessage.error(t('common.failed'))
  }
  document.body.removeChild(ta)
}

async function syncCertToNode(cert) {
  syncingCertId.value = cert.id
  try {
    await distributeCertificate(serverId, cert.id)
    ElMessage.success(t('nodeServer.syncCertSuccess'))
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || t('nodeServer.syncCertFailed'))
  } finally {
    syncingCertId.value = null
  }
}

async function loadServer() {
  try {
    server.value = await client.get(`/node-servers/${serverId}`)
  } catch (e) {
    ElMessage.error(t('common.loadFailed'))
  }
}

// 概览里的 CPU/内存/网卡/流量速率是实时值：停在概览页时定期刷新，
// 切到别的标签或页面不可见时就不请求（避免无意义的后台轮询）。
let usageTimer = null
function startUsagePolling() {
  stopUsagePolling()
  usageTimer = setInterval(() => {
    if (document.hidden || activeTab.value !== 'overview') return
    loadServer()
  }, 10000)
}
function stopUsagePolling() {
  if (usageTimer) {
    clearInterval(usageTimer)
    usageTimer = null
  }
}

async function loadCerts() {
  certLoading.value = true
  try {
    const data = await client.get(`/node-servers/${serverId}/certificates`)
    certificates.value = data?.certificates || []
  } catch {
    certificates.value = []
  } finally {
    certLoading.value = false
  }
}

async function loadAllCerts() {
  try {
    const data = await client.get('/certificates', { params: { limit: 100, offset: 0 } })
    allCerts.value = data?.items || []
  } catch {
    allCerts.value = []
  }
}

function sourceLabel(src) {
  if (src === 'node-level') return t('nodeServer.certSrcNodeLevel')
  if (src.startsWith('xray:')) return 'Xray: ' + src.substring(5)
  if (src.startsWith('caddy:')) return 'Caddy: ' + src.substring(7)
  if (src.startsWith('nginx:')) return 'Nginx: ' + src.substring(6)
  if (src.startsWith('proxy:')) return 'Proxy: ' + src.substring(6)
  return src
}

function sourceTagType(src) {
  if (src === 'node-level') return 'primary'
  if (src.startsWith('xray:')) return 'success'
  if (src.startsWith('caddy:')) return 'warning'
  if (src.startsWith('nginx:')) return 'danger'
  return 'info'
}

async function handleBindCert() {
  if (!certBindId.value) {
    ElMessage.warning(t('nodeServer.selectCertPlaceholder'))
    return
  }
  certBinding.value = true
  try {
    await associateCertificate(serverId, certBindId.value)
    ElMessage.success(t('common.success'))
    showCertBindDialog.value = false
    certBindId.value = null
    loadCerts()
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || t('common.failed'))
  } finally {
    certBinding.value = false
  }
}

async function loadPanelAgentVersion() {
  panelVersionLoading.value = true
  try {
    panelAgentVersion.value = await getAgentVersion()
  } catch {
    panelAgentVersion.value = null
  } finally {
    panelVersionLoading.value = false
  }
}

async function loadGithubReleases() {
  releasesLoading.value = true
  try {
    const data = await getAgentReleases(20)
    githubReleases.value = data?.releases || []
  } catch {
    githubReleases.value = []
  } finally {
    releasesLoading.value = false
  }
}

async function pushUpdateFromPanel() {
  if (!hasLocalAgent.value) return
  updating.value = true
  try {
    await updateAgent(serverId, {
      version: panelAgentVersion.value.version,
      download_url: '',
      checksum: '',
      source: 'panel',
    })
    ElMessage.success('Update pushed')
    startPolling()
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || 'Update failed')
  } finally {
    updating.value = false
  }
}

async function pushUpdateFromGitHub() {
  if (!selectedRelease.value) return
  updating.value = true
  try {
    await updateAgent(serverId, {
      version: selectedRelease.value,
      download_url: '',
      checksum: '',
      source: 'github',
    })
    ElMessage.success('Update pushed')
    startPolling()
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || 'Update failed')
  } finally {
    updating.value = false
  }
}

function startPolling() {
  stopPolling()
  pollTimer = setInterval(async () => {
    try {
      const data = await getPendingAgentUpdates()
      const tasks = Array.isArray(data) ? data : (data?.updates || [])
      const task = tasks.find(t => t.server_id === serverId)
      if (task) {
        updateTask.value = task
        if (task.status === 'done' || task.status === 'failed') {
          stopPolling()
          loadServer()
        }
      } else {
        // No pending task — check if server version changed
        await loadServer()
        if (server.value?.agent_version) {
          stopPolling()
        }
      }
    } catch {
      // ignore polling errors
    }
  }, 3000)
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

const onlineData = ref(null)
const onlineLoading = ref(false)
const onlineError = ref('')
const onlineKeyword = ref('')
const onlinePage = ref(1)
const onlinePageSize = ref(20)
let onlineSearchDebounce = null

function onOnlineFilterChange() {
  onlinePage.value = 1
  loadOnlineUsers()
}
function onOnlineKeywordInput() {
  clearTimeout(onlineSearchDebounce)
  onlineSearchDebounce = setTimeout(onOnlineFilterChange, 400)
}
function onOnlinePageChange(p) { onlinePage.value = p; loadOnlineUsers() }
function onOnlineSizeChange(s) { onlinePageSize.value = s; onlinePage.value = 1; loadOnlineUsers() }

async function loadOnlineUsers() {
  onlineLoading.value = true
  onlineError.value = ''
  try {
    const params = {
      limit: onlinePageSize.value,
      offset: (onlinePage.value - 1) * onlinePageSize.value,
    }
    const kw = (onlineKeyword.value || '').trim()
    if (kw) params.keyword = kw
    const data = await client.get(`/node-servers/${serverId}/online-users`, { params })
    onlineData.value = data
  } catch (e) {
    onlineError.value = e?.response?.data?.message || t('onlineUsers.loadFailed')
  } finally {
    onlineLoading.value = false
  }
}

// ── sing-box 实时连接（clash_api /connections）──
// sing-box 的连接不含用户字段，只能展示「源 IP + 入站 + 目标 + 流量 + 时长」；
// 订阅级在线用户仍以 xray 的 GetUsersStats 为准。
const connData = ref(null)
const connLoading = ref(false)
const connError = ref('')
const connKeyword = ref('')
const connInbound = ref('')
const connPage = ref(1)
const connPageSize = ref(50)
let connSearchDebounce = null
const connReasonText = computed(() => {
  const r = String(connData.value?.reason || '')
  if (!r) return t('onlineUsers.connUnavailable')
  // 远端节点现在由 Agent 读取 clash_api；失败原因（未启用 / 超时 / 鉴权）
  // 由后端给出具体文本，这里去掉前缀直接展示，方便排障。
  for (const p of ['clash_api_unavailable: ', 'clash_api_decode: ']) {
    if (r.startsWith(p)) return r.slice(p.length)
  }
  if (r === 'remote_node') return t('onlineUsers.connRemote')
  if (r === 'remote_node_unavailable') return t('onlineUsers.connUnavailable')
  // 未开启 clash_api 属正常关闭态，不按故障文案展示。
  if (r === 'clash_api_disabled') return t('onlineUsers.connDisabled')
  return r
})

function onConnKeywordInput() {
  clearTimeout(connSearchDebounce)
  connSearchDebounce = setTimeout(onConnFilterChange, 400)
}
function onConnFilterChange() {
  connPage.value = 1
  loadSingboxConnections()
}

async function loadSingboxConnections() {
  // 上一轮还没回来就跳过：连接多时 15s 轮询容易叠加请求。
  if (connLoading.value) return
  connLoading.value = true
  connError.value = ''
  try {
    const params = {
      limit: connPageSize.value,
      offset: (connPage.value - 1) * connPageSize.value,
    }
    const kw = (connKeyword.value || '').trim()
    if (kw) params.keyword = kw
    if (connInbound.value) params.inbound = connInbound.value
    const data = await client.get(`/node-servers/${serverId}/singbox/connections`, { params })
    connData.value = data
    // 筛选后页数变少：自动回到第一页，避免停在空白页
    if (data?.total != null && params.offset >= data.total && connPage.value > 1) {
      connPage.value = 1
      loadSingboxConnections()
    }
  } catch (e) {
    connError.value = e?.response?.data?.message || t('onlineUsers.loadFailed')
  } finally {
    connLoading.value = false
  }
}

function formatRate(bps) {
  if (!bps || bps <= 0) return '0 B/s'
  if (bps < 1024) return bps + ' B/s'
  if (bps < 1024 * 1024) return (bps / 1024).toFixed(1) + ' KB/s'
  return (bps / 1024 / 1024).toFixed(2) + ' MB/s'
}
function formatBytes(bytes) {
  if (!bytes || bytes <= 0) return '0 B'
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + ' KB'
  if (bytes < 1024 * 1024 * 1024) return (bytes / 1024 / 1024).toFixed(1) + ' MB'
  return (bytes / 1024 / 1024 / 1024).toFixed(2) + ' GB'
}
function formatDuration(sec) {
  if (!sec || sec <= 0) return '0s'
  // 防御：异常数据（旧版上报的 first_seen=0）会算出 50 万小时，超过 365 天按未知。
  if (sec > 365 * 86400) return '-'
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = Math.floor(sec % 60)
  const pad = (n) => String(n).padStart(2, '0')
  return (h > 0 ? h + ':' : '') + pad(m) + ':' + pad(s)
}
// session 级时长：xray 的 last_seen 实际是「最后一次新建连接」的时间，
// 用 last_seen - connected_since 会恒为 0；改用快照时间（=现在）减去接入时间。
function formatSessionDuration(s) {
  if (!s || !s.connected_since) return '-'
  return formatDuration(Math.max(0, onlineNow() - s.connected_since))
}
// 在线条目时长：同理用快照刷新时间。
function onlineNow() {
  return onlineData.value?.updated_at || Math.floor(Date.now() / 1000)
}
// 同一订阅可能同时连 xray 与 sing-box（各一行），row-key 必须包含核心。
function onlineRowKey(row) {
  return [row.subscription_id, row.core_type || '', row.email || ''].join('|')
}
function formatAgo(ts) {
  if (!ts) return '-'
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - ts)
  if (diff < 60) return diff + t('onlineUsers.secondsAgo')
  if (diff < 3600) return Math.floor(diff / 60) + t('onlineUsers.minutesAgo')
  return Math.floor(diff / 3600) + t('onlineUsers.hoursAgo')
}

let onlineTimer = null
function startOnlinePolling() {
  loadOnlineUsers()
  loadSingboxConnections()
  // 连接列表变化快，10s 一轮；在线用户仍是 15s。
  onlineTimer = setInterval(() => {
    // 页面在后台时不刷新：几千条连接时后台重渲染会明显卡顿。
    if (typeof document !== 'undefined' && document.visibilityState !== 'visible') return
    loadOnlineUsers()
    loadSingboxConnections()
  }, 15000)
}
function stopOnlinePolling() {
  if (onlineTimer) { clearInterval(onlineTimer); onlineTimer = null }
}

const { isMobile } = useIsMobile()
// 手机端卡片字段（与桌面表格列对应；证书表）
const certCardFields = computed(() => [
  { label: 'ID', text: (row) => (row.id ?? '-') },
  { label: t('nodeServer.certSource'), text: (row) => (row.sources && row.sources.length) ? row.sources.map(sourceLabel).join(' / ') : '-' },
  { label: 'Issuer', text: (row) => row.issuer || '-' },
  { label: t('nodeServer.certProvider'), text: (row) => row.provider_type || '-' },
  { label: t('nodeServer.certAutoRenew'), text: (row) => (row.auto_renew ? t('common.yes') : t('common.no')) },
  { label: t('nodeServer.certExpiry'), text: (row) => (row.expires_at ? formatTime(row.expires_at) : '-') },
  { label: t('nodeServer.certPath'), text: (row) => row.cert_path || '-' },
])
// 在线用户卡片（桌面端展开列的会话明细在手机端不展示，设备数保留）
const onlineCardFields = computed(() => [
  { label: t('onlineUsers.subscription'), text: (row) => (row.subscription_id != null ? 'ID: ' + row.subscription_id : '-') },
  { label: t('onlineUsers.core'), text: (row) => row.core_type || '-' },
  { label: t('onlineUsers.inbound'), text: (row) => (row.inbound_name || row.inbound_tag || '-') + (row.inbound_port ? ':' + row.inbound_port : '') },
  { label: t('onlineUsers.clientPlan'), text: (row) => (row.client_name || row.email || '-') + (row.plan_name ? ' / ' + row.plan_name : '') },
  { label: t('onlineUsers.devices'), text: (row) => (row.sessions || []).length ? String((row.sessions || []).length) : t('onlineUsers.noIpShort') },
  { label: t('onlineUsers.speedLimit'), text: (row) => ((row.speed_limit_down_mbps || 0) > 0 || (row.speed_limit_up_mbps || 0) > 0) ? '↓' + (row.speed_limit_down_mbps || 0) + ' / ↑' + (row.speed_limit_up_mbps || 0) + ' Mbps' : t('onlineUsers.unlimited') },
  { label: t('onlineUsers.upRate'), text: (row) => formatRate(row.uplink_rate) },
  { label: t('onlineUsers.downRate'), text: (row) => formatRate(row.downlink_rate) },
  { label: t('onlineUsers.totalUp'), text: (row) => formatBytes(row.uplink_bytes) },
  { label: t('onlineUsers.totalDown'), text: (row) => formatBytes(row.downlink_bytes) },
  { label: t('onlineUsers.lastActive'), text: (row) => formatAgo(row.last_seen) },
  { label: t('onlineUsers.duration'), text: (row) => formatDuration(onlineNow() - (row.first_seen || 0)) },
])

onMounted(() => {
  loadServer()
  loadCerts()
  loadAllCerts()
  loadPanelAgentVersion()
  loadGithubReleases()
  startOnlinePolling()
  startUsagePolling()
})

onUnmounted(() => {
  stopPolling()
  stopUsagePolling()
  stopOnlinePolling()
  clearTimeout(onlineSearchDebounce)
})
</script>

<style scoped>
.status-dot {
  display: inline-block;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  margin-right: 4px;
}
.status-dot.online { background: #67c23a; }
.status-dot.offline { background: #f56c6c; }
.status-dot.degraded { background: #e6a23c; }
.status-dot.pending { background: #909399; }
</style>
