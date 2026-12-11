<template>
  <div>
    <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:16px">
      <span style="font-size:15px;font-weight:600">{{ t('protoCenter.inbounds.title') }}</span>
      <div style="display:flex;gap:8px">
        <el-button size="small" type="primary" @click="showAdd">{{ t('protoCenter.inbounds.add') }}</el-button>
      </div>
    </div>

    <!-- Stats Summary -->
    <div style="display:flex;gap:24px;margin-bottom:16px;padding:12px 16px;background:var(--el-fill-color-light);border-radius:8px;font-size:13px">
      <div>
        <span style="color:#909399">{{ t('protoCenter.inbounds.totalUploadDownload') }}: </span>
        <span style="font-weight:500">↑ {{ formatTraffic(totalUpload) }} / ↓ {{ formatTraffic(totalDownload) }}</span>
      </div>
      <div>
        <span style="color:#909399">{{ t('protoCenter.inbounds.totalUsage') }}: </span>
        <span style="font-weight:500">{{ formatTraffic(totalUpload + totalDownload) }}</span>
      </div>
      <div>
        <span style="color:#909399">{{ t('protoCenter.inbounds.inboundCount') }}: </span>
        <span style="font-weight:500">{{ form.length }}</span>
      </div>
      <el-button size="small" type="warning" @click="resetAllTraffic">{{ t('protoCenter.inbounds.resetAllTraffic') }}</el-button>
      <el-button size="small" @click="loadInbounds" :loading="statsLoading">
        <el-icon><Refresh /></el-icon> {{ t('common.refresh') }}
      </el-button>
    </div>

    <!-- Table List -->
    <el-table v-if="!isMobile" :data="inbPaged" stripe style="width:100%" size="small">
      <el-table-column :label="t('common.id')" width="50" align="right">
        <template #default="{row, $index}">
          <span style="font-size:11px;opacity:0.6">{{ row._id || ($index + 1) }}</span>
        </template>
      </el-table-column>
      <el-table-column :label="t('common.actions')" width="70" align="center">
        <template #default="{row, $index}">
          <el-dropdown trigger="click" @command="(cmd) => handleAction(cmd, row, $index)">
            <el-icon style="font-size:18px;cursor:pointer"><MoreFilled /></el-icon>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="edit">
                  <el-icon><Edit /></el-icon> {{ t('common.edit') }}
                </el-dropdown-item>
                <el-dropdown-item v-if="hasShareableUsers(row)" command="qrcode" divided>
                  <el-icon><View /></el-icon> {{ t('protoCenter.inbounds.qrCode') }}
                </el-dropdown-item>
                <el-dropdown-item v-if="hasUsers(row)" command="reset-traffic">
                  <el-icon><RefreshRight /></el-icon> {{ t('protoCenter.inbounds.resetTraffic') }}
                </el-dropdown-item>
                <el-dropdown-item v-if="canAddUsers(row)" command="add-user" divided>
                  <el-icon><Plus /></el-icon> {{ t('protoCenter.inbounds.addUser') }}
                </el-dropdown-item>
                <el-dropdown-item v-if="hasUserList(row)" command="manage-users">
                  <el-icon><User /></el-icon> {{ t('protoCenter.inbounds.manageUsers') }}
                </el-dropdown-item>
                <el-dropdown-item command="delete" divided>
                  <span style="color:#f56c6c"><el-icon><Delete /></el-icon> {{ t('common.delete') }}</span>
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </template>
      </el-table-column>
      <el-table-column :label="t('common.enabled')" width="60" align="center">
        <template #default="{row, $index}">
          <el-switch v-model="row._enabled" size="small" @change="toggleEnabled(row)" />
        </template>
      </el-table-column>
      <el-table-column :label="t('protoCenter.inbounds.remark')" min-width="120" show-overflow-tooltip>
        <template #default="{row}">
          <span>{{ row._remark || '-' }}</span>
        </template>
      </el-table-column>
      <el-table-column :label="t('protoCenter.inbounds.port')" width="70" align="center">
        <template #default="{row}">
          <span style="font-weight:500">{{ row.port }}</span>
        </template>
      </el-table-column>
      <el-table-column :label="t('protoCenter.inbounds.protocol')" min-width="180" align="left">
        <template #default="{row}">
          <div style="display:inline-flex;flex-wrap:wrap;gap:4px">
            <el-tag size="small" color="purple" style="color:#fff">{{ (row.protocol || '').toUpperCase() || '-' }}</el-tag>
            <el-tag v-if="xrayTransportLabel(row)" size="small" color="success">{{ xrayTransportLabel(row) }}</el-tag>
            <el-tag v-if="row.streamSettings?.security === 'tls'" size="small" color="primary">TLS</el-tag>
            <el-tag v-if="row.streamSettings?.security === 'reality'" size="small" color="primary">Reality</el-tag>
          </div>
        </template>
      </el-table-column>
      <el-table-column :label="t('protoCenter.inbounds.users')" width="120" align="left">
        <template #default="{row}">
          <div style="display:flex;gap:6px;align-items:center">
            <el-tag size="small" style="margin:0">
              <el-icon><User /></el-icon> {{ getUserCount(row) }}
            </el-tag>
            <el-tag v-if="getActiveUserCount(row) > 0" size="small" color="success" style="margin:0">{{ getActiveUserCount(row) }}</el-tag>
            <el-tag v-if="getExpiredUserCount(row) > 0" size="small" color="danger" style="margin:0">{{ getExpiredUserCount(row) }}</el-tag>
          </div>
        </template>
      </el-table-column>
      <el-table-column :label="t('protoCenter.inbounds.traffic')" width="120" align="center">
        <template #default="{row}">
          <el-popover trigger="hover" width="180">
            <template #reference>
              <el-tag :color="getTrafficColor(row)" style="cursor:pointer;min-width:80px">
                {{ formatTraffic(getTotalTraffic(row, 'up') + getTotalTraffic(row, 'down')) }}
              </el-tag>
            </template>
            <div style="font-size:12px">
              <div>↑ {{ formatTraffic(getTotalTraffic(row, 'up')) }}</div>
              <div>↓ {{ formatTraffic(getTotalTraffic(row, 'down')) }}</div>
            </div>
          </el-popover>
        </template>
      </el-table-column>
      <el-table-column :label="t('protoCenter.inbounds.expiry')" width="80" align="center">
        <template #default="{row}">
          <el-tag :color="getExpiryColor(row)" size="small" style="min-width:50px">
            {{ getExpiryDisplay(row) }}
          </el-tag>
        </template>
      </el-table-column>
    </el-table>
    <MobileCards v-else :rows="inbPaged" :title-fn="inboundCardTitle" :fields="xrayInboundCardFields">
      <template #actions="{ row }">
        <el-switch v-model="row._enabled" size="small" @change="toggleEnabled(row)" />
        <el-dropdown trigger="click" @command="(cmd) => handleAction(cmd, row)">
          <el-icon style="font-size:18px;cursor:pointer"><MoreFilled /></el-icon>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="edit">
                <el-icon><Edit /></el-icon> {{ t('common.edit') }}
              </el-dropdown-item>
              <el-dropdown-item v-if="hasShareableUsers(row)" command="qrcode" divided>
                <el-icon><View /></el-icon> {{ t('protoCenter.inbounds.qrCode') }}
              </el-dropdown-item>
              <el-dropdown-item v-if="hasUsers(row)" command="reset-traffic">
                <el-icon><RefreshRight /></el-icon> {{ t('protoCenter.inbounds.resetTraffic') }}
              </el-dropdown-item>
              <el-dropdown-item v-if="canAddUsers(row)" command="add-user" divided>
                <el-icon><Plus /></el-icon> {{ t('protoCenter.inbounds.addUser') }}
              </el-dropdown-item>
              <el-dropdown-item v-if="hasUserList(row)" command="manage-users">
                <el-icon><User /></el-icon> {{ t('protoCenter.inbounds.manageUsers') }}
              </el-dropdown-item>
              <el-dropdown-item command="delete" divided>
                <span style="color:#f56c6c"><el-icon><Delete /></el-icon> {{ t('common.delete') }}</span>
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </template>
    </MobileCards>
    <PaginationBar v-model:page="inbPage" v-model:page-size="inbSize" :total="inbTotal" />

    <!-- Details Dialog -->
    <el-dialog v-model="detailsDlg" :title="t('protoCenter.inbounds.details')" width="700" top="5vh">
      <div v-if="detailsInbound">
        <!-- Config Info -->
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item :label="t('protoCenter.inbounds.tag')">{{ detailsInbound.tag }}</el-descriptions-item>
          <el-descriptions-item :label="t('protoCenter.inbounds.protocol')">{{ detailsInbound.protocol?.toUpperCase() }}</el-descriptions-item>
          <el-descriptions-item :label="t('protoCenter.inbounds.port')">{{ detailsInbound.port }}</el-descriptions-item>
          <el-descriptions-item :label="t('protoCenter.inbounds.transport')">{{ transportLabel(detailsInbound) }}</el-descriptions-item>
          <el-descriptions-item :label="t('protoCenter.inbounds.remark')">{{ detailsInbound._remark || '-' }}</el-descriptions-item>
          <el-descriptions-item :label="t('common.status')">
            <el-tag :type="detailsInbound._enabled ? 'success' : 'danger'" size="small">{{ detailsInbound._enabled ? t('common.enabled') : t('common.disabled') }}</el-tag>
          </el-descriptions-item>
        </el-descriptions>

        <!-- Users -->
        <div v-if="getUsers(detailsInbound).length" style="margin-top:16px">
          <h4 style="margin-bottom:12px">{{ t('protoCenter.inbounds.users') }}</h4>
          <div v-for="(u, ui) in getUsers(detailsInbound)" :key="ui" style="border:1px solid #eee;border-radius:6px;padding:12px;margin-bottom:8px">
            <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px">
              <div>
                <span style="font-weight:500">{{ u.email || u.user || u.id?.substring(0, 8) || 'User ' + (ui + 1) }}</span>
                <el-tag v-if="u.flow" size="small" style="margin-left:8px">{{ u.flow }}</el-tag>
              </div>
              <el-button size="small" type="primary" @click="copyShareLink(detailsInbound, u)">
                {{ t('protoCenter.inbounds.copyLink') }}
              </el-button>
            </div>
            <div style="font-size:12px;color:#909399">
              <span v-if="u.id">UUID: {{ u.id }}</span>
              <span v-if="u._usedUp || u._usedDown" style="margin-left:12px">↑ {{ formatTraffic(u._usedUp || 0) }} ↓ {{ formatTraffic(u._usedDown || 0) }}</span>
            </div>
          </div>
        </div>

        <!-- Raw Config -->
        <el-collapse style="margin-top:16px">
          <el-collapse-item :title="t('protoCenter.inbounds.rawConfig')">
            <pre style="font-size:12px;max-height:300px;overflow:auto;background:#f5f5f5;padding:12px;border-radius:4px">{{ formatJson(detailsInbound) }}</pre>
          </el-collapse-item>
        </el-collapse>
      </div>
    </el-dialog>

    <!-- QR Code Dialog -->
    <el-dialog v-model="qrDlg" :title="t('protoCenter.inbounds.qrCode')" width="400" top="10vh">
      <div v-if="qrUsers.length > 1" style="margin-bottom:16px">
        <el-select v-model="qrSelectedUser" style="width:100%" @change="onQrUserChange">
          <el-option v-for="u in qrUsers" :key="u.key" :label="u.label" :value="u.key" />
        </el-select>
      </div>
      <el-radio-group v-model="qrFormat" size="small" style="margin-bottom:12px" @change="onQrFormatChange">
        <el-radio-button value="uri">{{ t('protoCenter.inbounds.shareFormatUri') }}</el-radio-button>
        <el-radio-button value="mihomo">{{ t('protoCenter.inbounds.shareFormatMihomo') }}</el-radio-button>
        <el-radio-button value="singbox">{{ t('protoCenter.inbounds.shareFormatSingbox') }}</el-radio-button>
        <el-radio-button value="xray">{{ t('protoCenter.inbounds.shareFormatXray') }}</el-radio-button>
      </el-radio-group>
      <div style="text-align:center;padding:20px">
        <!-- 有内容 / 没内容、为什么没内容，全部由后端决定 -->
        <div v-if="qrUnsupported" style="margin-bottom:8px;font-size:12px;text-align:left;color:#E6A23C">
          {{ shareUnsupportedMessage({ reason: qrUnsupportedReason }, qrFormat) }}
        </div>
        <template v-if="qrFormat === 'uri'">
          <div v-if="qrCodeUrl" style="margin-bottom:16px">
            <img :src="qrCodeUrl" style="max-width:250px" />
          </div>
          <div v-else-if="qrGenerating" style="margin-bottom:16px;height:250px;display:flex;align-items:center;justify-content:center;color:#909399">
            {{ t('protoCenter.inbounds.qrGenerating') }}
          </div>
          <el-input v-model="qrLink" type="textarea" :rows="3" readonly style="margin-top:12px" />
        </template>
        <template v-else>
          <div v-if="!qrUnsupported" style="margin-bottom:8px;font-size:12px;text-align:left;color:#909399">
            {{ t('protoCenter.inbounds.snippetHint', { client: qrFormatName }) }}
          </div>
          <el-input v-model="qrSnippet" type="textarea" :rows="10" readonly />
        </template>
        <el-button size="small" style="margin-top:8px" @click="copyQrLink">{{ t('protoCenter.inbounds.copyLink') }}</el-button>
      </div>
    </el-dialog>

    <!-- Reset Traffic Dialog -->
    <el-dialog v-model="resetDlg" :title="t('protoCenter.inbounds.resetTraffic')" width="400">
      <div v-if="resetUsers.length">
        <p style="margin-bottom:12px">{{ t('protoCenter.inbounds.selectUserToReset') }}:</p>
        <el-radio-group v-model="resetSelectedUser" style="display:flex;flex-direction:column;gap:8px">
          <el-radio v-for="u in resetUsers" :key="u.email" :value="u.email" style="margin:0">
            <span>{{ u.email || u.id }}</span>
            <span style="color:#909399;font-size:12px;margin-left:8px">↑ {{ formatTraffic(u._usedUp || 0) }} ↓ {{ formatTraffic(u._usedDown || 0) }}</span>
          </el-radio>
        </el-radio-group>
      </div>
      <template #footer>
        <el-button @click="resetDlg=false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" @click="confirmResetTraffic">{{ t('common.confirm') }}</el-button>
      </template>
    </el-dialog>

    <!-- Add User Dialog -->
    <el-dialog v-model="addUserDlg" :title="t('protoCenter.inbounds.addUser')" width="500">
      <el-form label-width="100px" label-position="left">
        <el-form-item :label="t('certificate.email')">
          <el-input v-model="newUser.email" placeholder="user@example.com" />
        </el-form-item>
        <el-form-item v-if="['vless','vmess'].includes(addUserProtocol)" :label="t('singbox.users.uuid')">
          <div style="display:flex;gap:8px;width:100%">
            <el-input v-model="newUser.id" style="flex:1" />
            <el-button size="small" @click="newUser.id = genUUID()">Generate</el-button>
          </div>
        </el-form-item>
        <el-form-item v-if="addUserProtocol === 'vless' && canEnableFlowForInbound(addUserTag)" :label="t('singbox.users.flow')">
          <el-select v-model="newUser.flow" style="width:100%" clearable>
            <el-option label="none" value="" />
            <el-option label="xtls-rprx-vision" value="xtls-rprx-vision" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="['trojan','hysteria'].includes(addUserProtocol)" :label="t('protoCenter.masque.password')">
          <div style="display:flex;gap:8px;width:100%">
            <el-input v-model="newUser.password" style="flex:1" />
            <el-button size="small" @click="newUser.password = genBase64Password()">Generate</el-button>
          </div>
        </el-form-item>
        <el-form-item v-if="addUserProtocol === 'shadowsocks' && isSSMultiUser(addUserSSMethod)" :label="t('protoCenter.masque.password')">
          <div style="display:flex;gap:8px;width:100%">
            <el-input v-model="newUser.password" style="flex:1" />
            <el-button size="small" @click="newUser.password = genSSPassword(addUserSSMethod)">Generate</el-button>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="addUserDlg=false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" @click="confirmAddUser">{{ t('common.confirm') }}</el-button>
      </template>
    </el-dialog>

    <!-- Manage Users Dialog -->
    <el-dialog v-model="manageUsersDlg" :title="t('protoCenter.inbounds.manageUsers')" width="600">
      <div v-if="manageUsersList.length">
        <div v-for="(u, ui) in manageUsersList" :key="ui" style="display:flex;justify-content:space-between;align-items:center;padding:12px;border-bottom:1px solid #eee">
          <div>
            <div style="display:flex;align-items:center;gap:8px">
              <span style="font-weight:500">{{ u.email || u.id }}</span>
              <el-tag v-if="u._paused" size="small" type="warning">Paused</el-tag>
              <el-tag v-else size="small" type="success">Active</el-tag>
            </div>
            <div style="font-size:12px;color:#909399">
              <span v-if="u.id">UUID: {{ u.id.substring(0, 8) }}...</span>
              <span v-if="u.flow"> | Flow: {{ u.flow }}</span>
            </div>
          </div>
          <div style="display:flex;gap:8px">
            <el-button v-if="u._paused" size="small" type="success" @click="resumeUser(u)">{{ t('protoCenter.inbounds.resume') }}</el-button>
            <el-button v-else size="small" type="warning" @click="pauseUser(u)">{{ t('protoCenter.inbounds.pause') }}</el-button>
            <el-button size="small" type="danger" plain @click="removeUserFromXray(u)">{{ t('protoCenter.inbounds.removeFromXray') }}</el-button>
          </div>
        </div>
      </div>
      <div v-else style="text-align:center;color:#909399;padding:20px">
        No users found
      </div>
    </el-dialog>

    <!-- Dialog -->
    <el-dialog v-model="dlg" :title="editIdx >= 0 ? t('protoCenter.inbounds.edit') : t('protoCenter.inbounds.add')" width="750" :close-on-click-modal="false" top="5vh">
      <el-tabs v-model="activeTab">
        <!-- Basic Tab -->
        <el-tab-pane :label="t('protoCenter.inbounds.basic')" name="basic">
          <el-form label-width="120px" label-position="left">
            <el-form-item :label="t('protoCenter.inbounds.remark')">
              <el-input v-model="rf._remark" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.inbounds.tag')">
              <el-input v-model="rf.tag" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.inbounds.protocol')">
              <el-select v-model="rf.protocol" style="width:100%" @change="onProtocolChange">
                <el-option label="VLESS" value="vless" />
                <el-option label="VMess" value="vmess" />
                <el-option label="Trojan" value="trojan" />
                <el-option label="Shadowsocks" value="shadowsocks" />
                <el-option label="SOCKS" value="socks" />
                <el-option label="HTTP" value="http" />
                <el-option label="WireGuard" value="wireguard" />
                <el-option label="Hysteria" value="hysteria" />
                <el-option label="TUN" value="tun" />
                <el-option label="Tunnel" value="tunnel" />
                <el-option label="Dokodemo-door" value="dokodemo-door" />
                <el-option label="MASQUE" value="masque" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('protoCenter.inbounds.listenType')">
              <el-radio-group v-model="rf._listenType" @change="onListenTypeChange">
                <el-radio value="tcp">TCP</el-radio>
                <el-radio value="sock">Unix Socket</el-radio>
              </el-radio-group>
            </el-form-item>
            <el-form-item v-if="rf._listenType === 'tcp'" :label="t('protoCenter.inbounds.listen')">
              <el-input v-model="rf.listen" placeholder="0.0.0.0" />
            </el-form-item>
            <!-- 端口对 Unix Socket / @抽象 socket 同样必需：它是分享/订阅/规则用的标识端口
                 （xray 绑定 socket 时忽略它，但订阅会跳过 port==0 的节点）。 -->
            <el-form-item :label="t('protoCenter.inbounds.port')">
              <el-input-number v-model="rf.port" :min="1" :max="65535" />
            </el-form-item>
            <el-form-item v-if="rf._listenType === 'sock'" :label="t('protoCenter.inbounds.socketPath')">
              <el-input v-model="rf._socketPath" :placeholder="'/dev/shm/' + rf.protocol + '.sock ' + t('protoHint.xrayIn.socketPathSuffix')" />
            </el-form-item>
            <!-- 抽象 socket（@name）没有文件权限位：带 ,0666 会绑定到字面量路径 -->
            <el-form-item v-if="rf._listenType === 'sock' && !isAbstractSocketPath(rf._socketPath)" :label="t('protoCenter.inbounds.socketPerm')">
              <el-input v-model="rf._socketPerm" placeholder="0666" />
            </el-form-item>

            <!-- Access Domain Switch -->
            <el-divider content-position="left">{{ t('protoCenter.inbounds.accessDomain') }}</el-divider>
            <el-form-item :label="t('protoCenter.inbounds.enableAccessDomain')">
              <el-switch v-model="rf._accessDomainEnabled" />
              <span style="font-size:12px;color:#909399;margin-left:8px">{{ t('protoCenter.inbounds.accessDomainHint') }}</span>
            </el-form-item>
            <template v-if="rf._accessDomainEnabled">
              <el-form-item :label="t('protoCenter.inbounds.accessDomainType')">
                <el-select v-model="rf._accessDomainType" style="width:100%" @change="onAccessDomainTypeChange">
                  <el-option :label="t('protoCenter.inbounds.accessTypeDirect')" value="direct" />
                  <el-option :label="t('protoCenter.inbounds.accessTypeCFDomain')" value="cf_domain" />
                  <el-option :label="t('protoCenter.inbounds.accessTypeCFIP')" value="cf_ip" />
                  <el-option :label="t('protoCenter.inbounds.accessTypeCustom')" value="custom" />
                </el-select>
              </el-form-item>
              <div v-if="!accessDomainSelected" class="hint warn-hint" style="margin-bottom:12px">
                {{ t('protoCenter.inbounds.accessDomainNotSelected') }}
              </div>
              <!-- Direct -->
              <template v-if="rf._accessDomainType === 'direct'">
                <el-form-item :label="t('protoCenter.inbounds.directDomain')">
                  <el-select v-model="rf._directDomain" style="width:100%" filterable clearable :placeholder="t('protoCenter.inbounds.directDomainPlaceholder')">
                    <el-option v-for="d in directDomains" :key="d.id" :label="d.value" :value="d.value" />
                  </el-select>
                  <div class="hint">{{ t('protoCenter.inbounds.directDomainHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.inbounds.directPortMode')">
                  <el-radio-group v-model="rf._directPortMode">
                    <el-radio value="config">{{ t('protoCenter.inbounds.directPortConfig') }}</el-radio>
                    <el-radio value="inbound">{{ t('protoCenter.inbounds.directPortInbound') }}</el-radio>
                  </el-radio-group>
                </el-form-item>
                <!-- 使用入站端口时，端口直接暴露给客户端：防火墙开启时需要放行。
                     Unix Socket 不监听 TCP 端口，无需放行。 -->
                <el-form-item v-if="rf._directPortMode === 'inbound' && rf._listenType !== 'sock'" :label="t('protoCenter.inbounds.fwAllow')">
                  <el-switch v-model="rf._fwAllow" />
                  <span class="hint" style="margin-left:8px">{{ fwAllowHint }}</span>
                </el-form-item>
              </template>
              <!-- CF Domain -->
              <el-form-item v-if="rf._accessDomainType === 'cf_domain'" :label="t('protoCenter.inbounds.cfDomainSelect')">
                <el-select v-model="rf._cfDomain" style="width:100%" filterable clearable :placeholder="t('protoCenter.inbounds.cfDomainPlaceholder')">
                  <el-option v-for="d in cfDomains" :key="d.id" :label="d.value" :value="d.value" />
                </el-select>
                <div class="hint">{{ t('protoCenter.inbounds.cfDomainHint') }}</div>
              </el-form-item>
              <!-- CF IP -->
              <el-form-item v-if="rf._accessDomainType === 'cf_ip'" :label="t('protoCenter.inbounds.cfIPSelect')">
                <el-select v-model="rf._cfIP" style="width:100%" filterable clearable :placeholder="t('protoCenter.inbounds.cfIPPlaceholder')">
                  <el-option v-for="e in cfIPEntries" :key="e.id" :label="e.ip + (e.country ? ' (' + e.country + ')' : '')" :value="e.ip" />
                </el-select>
                <div class="hint">{{ t('protoCenter.inbounds.cfIPHint') }}</div>
              </el-form-item>
              <!-- Custom -->
              <template v-if="rf._accessDomainType === 'custom'">
                <el-form-item :label="t('protoCenter.inbounds.customDomain')">
                  <el-input v-model="rf._customDomain" :placeholder="t('protoCenter.inbounds.customDomainPlaceholder')" />
                </el-form-item>
                <el-form-item :label="t('protoCenter.inbounds.directPortMode')">
                  <el-radio-group v-model="rf._customPortMode">
                    <el-radio value="custom">{{ t('protoCenter.inbounds.customPortCustom') }}</el-radio>
                    <el-radio value="inbound">{{ t('protoCenter.inbounds.directPortInbound') }}</el-radio>
                  </el-radio-group>
                </el-form-item>
                <el-form-item v-if="rf._customPortMode === 'inbound' && rf._listenType !== 'sock'" :label="t('protoCenter.inbounds.fwAllow')">
                  <el-switch v-model="rf._fwAllow" />
                  <span class="hint" style="margin-left:8px">{{ fwAllowHint }}</span>
                </el-form-item>
                <el-form-item v-if="rf._customPortMode === 'custom'" :label="t('protoCenter.inbounds.customPort')">
                  <el-input-number v-model="rf._accessCustomPort" :min="1" :max="65535" />
                </el-form-item>
              </template>
              <!-- 前置 TLS：核心明文、TLS 在 CDN（CF 或别家）/ nginx / caddy 上终结 -->
              <el-divider content-position="left">{{ t('protoCenter.inbounds.accessFrontTls') }}</el-divider>
              <el-form-item :label="t('protoCenter.inbounds.accessFrontTlsEnable')">
                <el-switch v-model="rf._accessTlsEnabled" />
                <div class="hint">{{ t('protoCenter.inbounds.accessFrontTlsHint') }}</div>
              </el-form-item>
              <!-- 反代挂载路径：入站路径是 /，外面 nginx/caddy 挂在 /apps 时，客户端必须用 /apps 才打得中 location -->
              <el-form-item :label="t('protoCenter.inbounds.accessFrontTlsPath')">
                <div style="width:100%">
                  <el-input v-model="rf._accessTlsPath" placeholder="/apps 或 /apps?ed=2560" clearable />
                  <div class="hint">{{ t('protoCenter.inbounds.accessFrontTlsPathHint') }}</div>
                </div>
              </el-form-item>
              <template v-if="rf._accessTlsEnabled">
                <el-form-item :label="t('protoCenter.inbounds.accessFrontTlsSni')">
                  <el-input v-model="rf._accessTlsSni" :placeholder="t('protoCenter.inbounds.accessFrontTlsSniHint')" />
                </el-form-item>
                <el-form-item :label="t('protoCenter.inbounds.accessFrontTlsAlpn')">
                  <el-select
                    :model-value="alpnToArray(rf._accessTlsAlpn)"
                    style="width:100%"
                    multiple
                    clearable
                    placeholder="h2,http/1.1"
                    @update:model-value="v => rf._accessTlsAlpn = alpnToString(v)"
                  >
                    <el-option v-for="a in ALPN_OPTIONS" :key="a" :label="a" :value="a" />
                  </el-select>
                </el-form-item>
                <el-form-item :label="t('protoCenter.inbounds.accessFrontTlsFp')">
                  <el-select v-model="rf._accessTlsFingerprint" style="width:100%" clearable>
                    <el-option label="chrome" value="chrome" /><el-option label="firefox" value="firefox" />
                    <el-option label="safari" value="safari" /><el-option label="ios" value="ios" />
                    <el-option label="android" value="android" /><el-option label="random" value="random" />
                  </el-select>
                </el-form-item>
              </template>
            </template>
          </el-form>
        </el-tab-pane>

        <!-- Protocol Tab -->
        <el-tab-pane :label="t('protoCenter.inbounds.protocolSettings')" name="protocol">
          <component
            v-if="getProtocolComp(rf.protocol)"
            :is="getProtocolComp(rf.protocol)"
            :key="rf.protocol"
            :rf="rf"
            :server-id="serverId"
            :core-type="coreType"
          />
        </el-tab-pane>

        <!-- Stream Tab (not for HTTP/SOCKS/Tunnel/WireGuard/TUN) -->
        <el-tab-pane v-if="!['http','socks','tunnel','dokodemo-door','wireguard','tun'].includes(rf.protocol)" :label="t('protoCenter.inbounds.stream')" name="stream">
          <el-form label-width="120px" label-position="left">
            <el-form-item :label="t('protoCenter.routing.network')">
              <el-select v-model="rf.streamSettings.network" style="width:100%" :disabled="rf.protocol === 'hysteria'" @change="onNetworkChange">
                <el-option label="raw" value="raw" /><el-option label="websocket" value="ws" />
                <el-option label="mKCP" value="mkcp" /><el-option label="grpc" value="grpc" />
                <el-option label="httpupgrade" value="httpupgrade" />
                <el-option v-if="rf.protocol === 'vless'" label="xhttp" value="xhttp" />
                <el-option v-if="rf.protocol === 'hysteria'" label="Hysteria" value="hysteria" />
                <el-option v-if="rf.protocol === 'masque'" label="MASQUE" value="masque" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('protoCenter.outbounds.security')">
              <el-select v-model="rf.streamSettings.security" style="width:100%" @change="onSecurityChange">
                <el-option v-if="rf.protocol !== 'hysteria' && rf.protocol !== 'masque'" label="none" value="none" />
                <el-option label="tls" value="tls" />
                <el-option v-if="['vless','trojan'].includes(rf.protocol) && ['raw','xhttp','grpc'].includes(rf.streamSettings.network)" label="reality" value="reality" />
              </el-select>
              <div v-if="rf.streamSettings.security === 'reality'" class="hint">{{ t('protoCenter.transport.realityOnly') }}</div>
              <div v-if="rf.protocol === 'hysteria'" class="hint">Hysteria requires TLS</div>
            </el-form-item>
            <template v-if="rf.streamSettings.security === 'tls'">
              <el-form-item :label="t('protoCenter.tls.serverName')"><el-input v-model="rf.streamSettings.tls.serverName" @change="emit" /></el-form-item>
              <el-form-item :label="t('protoCenter.tls.alpn')">
                <el-select v-model="rf.streamSettings.tls._alpn" style="width:100%" multiple clearable @change="emit">
                  <el-option label="h2" value="h2" /><el-option label="http/1.1" value="http/1.1" /><el-option label="h3" value="h3" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.minVersion')">
                <el-select v-model="rf.streamSettings.tls.minVersion" style="width:100%" clearable @change="emit">
                  <el-option label="TLS 1.0" value="1.0" /><el-option label="TLS 1.1" value="1.1" />
                  <el-option label="TLS 1.2" value="1.2" /><el-option label="TLS 1.3" value="1.3" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.maxVersion')">
                <el-select v-model="rf.streamSettings.tls.maxVersion" style="width:100%" clearable @change="emit">
                  <el-option label="TLS 1.2" value="1.2" /><el-option label="TLS 1.3" value="1.3" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.cipherSuites')">
                <el-select v-model="rf.streamSettings.tls._cipherSuites" style="width:100%" multiple clearable @change="emit" :placeholder="t('protoCenter.tls.cipherSuitesHint')">
                  <el-option label="TLS_AES_128_GCM_SHA256" value="TLS_AES_128_GCM_SHA256" />
                  <el-option label="TLS_AES_256_GCM_SHA384" value="TLS_AES_256_GCM_SHA384" />
                  <el-option label="TLS_CHACHA20_POLY1305_SHA256" value="TLS_CHACHA20_POLY1305_SHA256" />
                  <el-option label="TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA" value="TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA" />
                  <el-option label="TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA" value="TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA" />
                  <el-option label="TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256" value="TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256" />
                  <el-option label="TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384" value="TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384" />
                  <el-option label="TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256" value="TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256" />
                  <el-option label="TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384" value="TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384" />
                  <el-option label="TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256" value="TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256" />
                  <el-option label="TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256" value="TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.curvePreferences')">
                <el-select v-model="rf.streamSettings.tls._curves" style="width:100%" multiple clearable @change="onCurvesChange">
                  <el-option label="CurveP256" value="CurveP256" /><el-option label="CurveP384" value="CurveP384" />
                  <el-option label="CurveP521" value="CurveP521" /><el-option label="X25519" value="X25519" />
                  <el-option label="X25519MLKEM768" value="X25519MLKEM768" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.rejectUnknownSni')">
                <el-switch v-model="rf.streamSettings.tls.rejectUnknownSni" @change="emit" />
                <div class="hint">{{ t('protoCenter.tls.rejectUnknownSniHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.disableSystemRoot')">
                <el-switch v-model="rf.streamSettings.tls.disableSystemRoot" @change="emit" />
                <div class="hint">{{ t('protoCenter.tls.disableSystemRootHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.useSystemCA')">
                <el-switch v-model="rf.streamSettings.tls.useSystemCA" @change="emit" />
                <div class="hint">{{ t('protoCenter.tls.useSystemCAHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.enableSessionResumption')">
                <el-switch v-model="rf.streamSettings.tls.enableSessionResumption" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.masterKeyLog')">
                <el-input v-model="rf.streamSettings.tls.masterKeyLog" @change="emit" />
                <div class="hint">{{ t('protoCenter.tls.masterKeyLogHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.fingerprint')">
                  <el-select v-model="rf.streamSettings.tls.fingerprint" style="width:100%" clearable @change="emit">
                  <el-option label="chrome" value="chrome" /><el-option label="firefox" value="firefox" />
                  <el-option label="safari" value="safari" /><el-option label="edge" value="edge" />
                  <el-option label="random" value="random" /><el-option label="randomized" value="randomized" />
                  <el-option label="unsafe" value="unsafe" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.verifyPeerCertByName')">
                <el-input v-model="rf.streamSettings.tls._verifyPeerCertByName" :placeholder="t('protoCenter.tls.verifyPeerCertByNamePlaceholder')" @change="emit" />
                <div class="hint">{{ t('protoCenter.tls.verifyPeerCertByNameHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.pinnedPeerCertSha256')">
                <el-input v-model="rf.streamSettings.tls._pinnedPeerCertSha256" type="textarea" :rows="2" :placeholder="t('protoCenter.tls.pinnedPeerCertSha256Placeholder')" @change="emit" />
                <div class="hint">{{ t('protoCenter.tls.pinnedPeerCertSha256Hint') }}</div>
                <el-button size="small" style="margin-top:4px" @click="openPinnedProbe(rf)">{{ t('protoCenter.tls.pinnedProbeBtn') }}</el-button>
              </el-form-item>
            </template>

            <!-- TLS Certificates -->
            <template v-if="rf.streamSettings.security === 'tls'">
              <el-divider content-position="left">{{ t('protoCenter.tls.certsSection') }}</el-divider>
              <el-form label-width="160px" label-position="left">
                <el-form-item :label="t('protoCenter.tls.certSource')">
                  <el-radio-group v-model="rf.streamSettings.tls._certMode" @change="onCertModeChange(rf)">
                    <el-radio value="file">{{ t('protoCenter.tls.certSourceFile') }}</el-radio>
                    <el-radio value="content">{{ t('protoCenter.tls.certSourceContent') }}</el-radio>
                  </el-radio-group>
                </el-form-item>
                <el-form-item :label="t('protoCenter.tls.selectCert')">
                  <el-select v-model="rf.streamSettings.tls._certId" style="width:100%" clearable @change="onCertSelect(rf)" :placeholder="t('protoCenter.tls.selectCertPlaceholder')">
                    <el-option v-for="c in certList" :key="c.id" :label="c.name + ' (' + c.domain + ')'" :value="c.id" />
                  </el-select>
                </el-form-item>
                <template v-if="rf.streamSettings.tls._certMode === 'file'">
                  <el-form-item :label="t('protoCenter.tls.certificateFile')">
                    <el-input v-model="rf.streamSettings.tls._certificateFile" placeholder="certs/example.com/cert.pem" @change="emit" />
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.tls.keyFile')">
                    <el-input v-model="rf.streamSettings.tls._keyFile" placeholder="certs/example.com/key.pem" @change="emit" />
                  </el-form-item>
                </template>
                <template v-if="rf.streamSettings.tls._certMode === 'content'">
                  <el-form-item :label="t('protoCenter.tls.certificate')">
                    <el-input v-model="rf.streamSettings.tls._certificateContent" type="textarea" :rows="4" placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----" @change="emit" />
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.tls.key')">
                    <el-input v-model="rf.streamSettings.tls._keyContent" type="textarea" :rows="4" placeholder="-----BEGIN EC PRIVATE KEY-----&#10;...&#10;-----END EC PRIVATE KEY-----" @change="emit" />
                  </el-form-item>
                </template>
                <el-form-item :label="t('protoCenter.tls.usage')">
                  <el-select v-model="rf.streamSettings.tls._certUsage" style="width:100%" clearable @change="emit">
                    <el-option :label="t('protoCenter.tls.usageEncipherment')" value="encipherment" /><el-option :label="t('protoCenter.tls.usageVerify')" value="verify" /><el-option :label="t('protoCenter.tls.usageIssue')" value="issue" />
                  </el-select>
                </el-form-item>
                <el-form-item v-if="rf.streamSettings.tls._certUsage === 'issue'" :label="t('protoCenter.tls.buildChain')">
                  <el-switch v-model="rf.streamSettings.tls._buildChain" @change="emit" />
                  <div class="hint">{{ t('protoCenter.tls.buildChainHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.tls.ocspStapling')">
                  <el-input-number v-model="rf.streamSettings.tls._ocspStapling" :min="0" @change="emit" />
                  <div class="hint">{{ t('protoCenter.tls.ocspStaplingHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.tls.oneTimeLoading')">
                  <el-switch v-model="rf.streamSettings.tls._oneTimeLoading" @change="emit" />
                  <div class="hint">{{ t('protoCenter.tls.oneTimeLoadingHint') }}</div>
                </el-form-item>
              </el-form>
            </template>

            <!-- ECH -->
            <template v-if="rf.streamSettings.security === 'tls'">
              <el-divider content-position="left">
                {{ t('protoCenter.tls.echSection') }}
                <el-button v-if="rf.streamSettings.tls.echServerKeys || rf.streamSettings.tls.echConfigList" size="small" type="danger" text style="margin-left:12px" @click="rf.streamSettings.tls.echServerKeys='';rf.streamSettings.tls.echConfigList='';emit()">{{ t('protoCenter.tls.clearEch') }}</el-button>
              </el-divider>
              <el-form label-width="160px" label-position="left">
                <el-form-item :label="t('protoCenter.tls.echServerKeys')">
                  <div style="display:flex;gap:8px;flex:1">
                    <el-input v-model="rf.streamSettings.tls.echServerKeys" style="flex:1" @change="emit" />
                    <el-button size="small" @click="generateEchKeys(rf)">{{ t('protoCenter.tls.generate') }}</el-button>
                  </div>
                  <div class="hint">{{ t('protoCenter.tls.echServerKeysHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.tls.echConfigList')">
                  <el-input v-model="rf.streamSettings.tls.echConfigList" type="textarea" :rows="2" @change="emit" />
                  <div class="hint">{{ t('protoCenter.tls.echConfigListHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.tls.echPublicDomain')">
                  <el-input v-model="rf._echPublicDomain" :placeholder="rf.streamSettings.tls.serverName || t('protoCenter.tls.echPublicDomainPlaceholder')" @change="emit" />
                  <div class="hint">{{ t('protoCenter.tls.echPublicDomainHint') }}</div>
                </el-form-item>
                <el-form-item v-if="!udpBasedProtocols.includes(rf.protocol)" :label="t('protoCenter.tls.echSniInject')">
                  <el-switch v-model="rf._echSniInject" @change="onEchSniInjectChange" />
                  <div class="hint">{{ t('protoCenter.tls.echSniInjectHint') }}</div>
                  <div v-if="rf._echSniInject && !rf.sockopt?.acceptProxyProtocol" class="hint" style="color:#e6a23c">{{ t('protoCenter.tls.echSniNeedProxyProtocol') }}</div>
                </el-form-item>
                <el-form-item v-if="rf._echSniInject && !udpBasedProtocols.includes(rf.protocol)" :label="t('protoCenter.tls.sniPPVersion')">
                  <el-select v-model="rf._sniPPVersion" @change="emit" style="width:220px">
                    <el-option label="v2" value="v2" />
                    <el-option label="v1" value="v1" />
                  </el-select>
                  <div class="hint">{{ t('protoCenter.tls.sniPPVersionHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('xrayIn.echSockopt')">
                  <el-input v-model="rf.streamSettings.tls._echSockoptStr" type="textarea" :rows="3"
                    placeholder='{"interfaceName": "eth0", "mark": 255, "tcpFastOpen": true}' @change="emit" />
                  <div class="hint">{{ t('protoHint.xrayIn.echSockoptHint') }}</div>
                </el-form-item>
              </el-form>
            </template>

            <template v-if="rf.streamSettings.security === 'reality'">
              <el-form label-width="160px" label-position="left">
                <el-form-item :label="t('protoCenter.reality.target')">
                  <div style="display:flex;gap:8px;width:100%">
                    <el-select v-model="rf.streamSettings.reality.target" style="flex:1" filterable allow-create default-first-option @change="onTargetChange">
                      <!-- 本地代理 Reality 服务器分组
                           注意：这里的循环变量不能叫 t，否则会遮蔽 i18n 的 t()，
                           导致选项内 t('...') 调用失败、整组选项渲染不出来（无法选择）。 -->
                      <el-option-group v-if="localRealityServers.length > 0" :label="t('protoCenter.reality.localRealityGroup')">
                        <el-option v-for="tgt in allRealityTargets.filter(x => x.source === 'local')" :key="'local-' + tgt.target" :label="tgt.target" :value="tgt.target">
                          <span style="color:#67c23a">●</span>
                          <span style="margin-left:6px">{{ tgt.target }}</span>
                          <span style="color:#909399;margin-left:8px;font-size:12px">— {{ t('protoCenter.reality.serverNamesRandom') }}</span>
                        </el-option>
                      </el-option-group>
                      <!-- 预设公共服务器分组（本节点已用过的打「已使用」标记；跨节点不算） -->
                      <el-option-group :label="t('protoCenter.reality.presetGroup')">
                        <el-option v-for="tgt in allRealityTargets.filter(x => x.source === 'preset')" :key="'preset-' + tgt.target" :label="tgt.sni + ' (' + tgt.target + ')'" :value="tgt.target" :disabled="isTargetUsedByOthers(tgt.sni)">
                          <span>{{ tgt.sni }}</span>
                          <span style="color:#909399;margin-left:8px;font-size:12px">{{ tgt.target }}</span>
                          <el-tag v-if="isTargetUsedByOthers(tgt.sni)" size="small" type="warning" style="margin-left:8px">{{ t('protoCenter.reality.sniInUse') }}</el-tag>
                        </el-option>
                      </el-option-group>
                    </el-select>
                    <el-button size="small" @click="showTargetMgr=true">{{ t('protoCenter.reality.manage') }}</el-button>
                  </div>
                  <div v-if="usedSnis.size > 0" class="hint">{{ t('protoCenter.reality.defaultPreset') }}：{{ usedSnis.size }} {{ t('protoCenter.reality.defaultPresetHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.serverNames')">
                  <div style="display:flex;gap:8px;align-items:flex-start;width:100%">
                    <el-input v-model="rf.streamSettings.reality.serverNamesStr" type="textarea" :rows="3" :placeholder="t('protoCenter.reality.serverNamesPlaceholder')" style="flex:1" @change="emit" />
                    <el-button size="small" style="margin-top:0" :title="t('protoCenter.reality.serverNamesRandomTip')" @click="refreshRandomDomains">{{ t('protoCenter.reality.randomGenerate') }}</el-button>
                  </div>
                  <div class="hint">{{ t('protoCenter.reality.serverNamesHint') }}</div>
                  <div v-if="sniConflicts.length" class="hint" style="color:#e6a23c">
                    {{ t('protoHint.xrayIn.sniConflictList', { list: sniConflicts.map(c => t('protoHint.xrayIn.sniUsedBy', { sni: c.sni, by: c.by })).join(t('common.listSeparator')) }) }}
                  </div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.autoSni')">
                  <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
                    <el-switch v-model="rf.streamSettings.reality._autoSni" @change="onAutoSniChange" />
                    <span class="hint" style="margin:0">{{ t('protoCenter.reality.autoSniHint') }}</span>
                  </div>
                </el-form-item>
                <el-form-item v-if="rf.streamSettings.reality._autoSni" :label="t('protoCenter.tls.sniPPVersion')">
                  <el-select v-model="rf._sniPPVersion" @change="emit" style="width:220px">
                    <el-option label="v2" value="v2" />
                    <el-option label="v1" value="v1" />
                  </el-select>
                  <div class="hint">{{ t('protoCenter.tls.sniPPVersionHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.privateKey')">
                  <div style="display:flex;gap:8px;flex:1">
                    <el-input v-model="rf.streamSettings.reality.privateKey" style="flex:1" @change="emit" />
                    <el-button size="small" @click="genRealityKey(rf)">{{ t('protoCenter.reality.generate') }}</el-button>
                  </div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.password')">
                  <el-input v-model="rf.streamSettings.reality._password" readonly />
                  <div class="hint">{{ t('protoCenter.reality.passwordHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.shortIds')">
                  <el-input v-model="rf.streamSettings.reality.shortIdsStr" type="textarea" :rows="4" :placeholder="t('protoCenter.reality.shortIdsPlaceholder')" @change="emit" />
                  <el-button size="small" style="margin-top:4px" @click="genRandomShortId(rf)">{{ t('protoCenter.reality.randomGenerate') }}</el-button>
                  <div class="hint">{{ t('protoCenter.reality.shortIdsHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.tls.fingerprint')">
                  <el-select v-model="rf.streamSettings.reality._fingerprint" style="width:100%" clearable @change="emit">
                    <el-option label="chrome" value="chrome" /><el-option label="firefox" value="firefox" />
                    <el-option label="safari" value="safari" /><el-option label="ios" value="ios" />
                    <el-option label="android" value="android" /><el-option label="edge" value="edge" />
                    <el-option label="random" value="random" /><el-option label="randomized" value="randomized" />
                  </el-select>
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.spiderX')">
                  <el-input v-model="rf.streamSettings.reality.spiderX" :placeholder="t('protoCenter.reality.spiderXPlaceholder')" @change="emit" />
                  <div class="hint">{{ t('protoCenter.reality.spiderXHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.show')">
                  <el-switch v-model="rf.streamSettings.reality.show" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.xver')">
                  <el-select v-model="realityXver" style="width:100%" :disabled="!realityTargetIsLocal" @change="emit">
                    <el-option :label="`0 (${t('protoCenter.reality.xverDisabled')})`" :value="0" />
                    <el-option :label="`1 (${t('protoCenter.reality.xverLocalOnly')})`" :value="1" />
                    <el-option :label="`2 (${t('protoCenter.reality.xverLocalOnly')})`" :value="2" />
                  </el-select>
                  <div class="hint">{{ t('protoCenter.reality.xverHint') }}</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.minClientVer')">
                  <el-input v-model="rf.streamSettings.reality.minClientVer" placeholder="x.y.z" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.maxClientVer')">
                  <el-input v-model="rf.streamSettings.reality.maxClientVer" placeholder="x.y.z" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.maxTimeDiff')">
                  <el-input-number v-model="rf.streamSettings.reality.maxTimeDiff" :min="0" @change="emit" />
                </el-form-item>
              </el-form>

              <!-- ML-DSA-65 -->
              <el-divider content-position="left">{{ t('protoCenter.reality.mldsa65') }}</el-divider>
              <el-form label-width="160px" label-position="left">
                <el-form-item :label="t('protoCenter.reality.mldsa65Seed')">
                  <div style="display:flex;gap:8px;flex:1">
                    <el-input v-model="rf.streamSettings.reality.mldsa65Seed" style="flex:1" @change="emit" />
                    <el-button size="small" @click="genMldsa65(rf)">{{ t('protoCenter.reality.generate') }}</el-button>
                    <el-button v-if="rf.streamSettings.reality.mldsa65Seed" size="small" type="danger" text @click="rf.streamSettings.reality.mldsa65Seed='';rf.streamSettings.reality._mldsa65Verify='';emit()">{{ t('protoCenter.reality.clear') }}</el-button>
                  </div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.reality.mldsa65Verify')">
                  <el-input v-model="rf.streamSettings.reality._mldsa65Verify" type="textarea" :rows="2" readonly />
                  <div class="hint">{{ t('protoCenter.reality.mldsa65VerifyHint') }}</div>
                </el-form-item>
              </el-form>

              <!-- Limit Fallback -->
              <el-divider content-position="left">{{ t('protoCenter.reality.limitFallback') }}</el-divider>
              <el-form label-width="160px" label-position="left">
                <el-form-item :label="t('protoCenter.reality.limitUpload')">
                  <el-switch v-model="rf.streamSettings.reality._showLimitUpload" @change="emit" />
                </el-form-item>
              </el-form>
              <el-form v-if="rf.streamSettings.reality._showLimitUpload" label-width="180px" label-position="left" style="margin-bottom:12px;padding-left:20px">
                <el-form-item :label="t('protoCenter.reality.afterBytes')"><el-input-number v-model="rf.streamSettings.reality.limitFallbackUpload.afterBytes" :min="0" @change="emit" /></el-form-item>
                <el-form-item :label="t('protoCenter.reality.bytesPerSec')"><el-input-number v-model="rf.streamSettings.reality.limitFallbackUpload.bytesPerSec" :min="0" @change="emit" /></el-form-item>
                <el-form-item :label="t('protoCenter.reality.burstBytesPerSec')"><el-input-number v-model="rf.streamSettings.reality.limitFallbackUpload.burstBytesPerSec" :min="0" @change="emit" /></el-form-item>
              </el-form>
              <el-form label-width="160px" label-position="left">
                <el-form-item :label="t('protoCenter.reality.limitDownload')">
                  <el-switch v-model="rf.streamSettings.reality._showLimitDownload" @change="emit" />
                </el-form-item>
              </el-form>
              <el-form v-if="rf.streamSettings.reality._showLimitDownload" label-width="180px" label-position="left" style="padding-left:20px">
                <el-form-item :label="t('protoCenter.reality.afterBytes')"><el-input-number v-model="rf.streamSettings.reality.limitFallbackDownload.afterBytes" :min="0" @change="emit" /></el-form-item>
                <el-form-item :label="t('protoCenter.reality.bytesPerSec')"><el-input-number v-model="rf.streamSettings.reality.limitFallbackDownload.bytesPerSec" :min="0" @change="emit" /></el-form-item>
                <el-form-item :label="t('protoCenter.reality.burstBytesPerSec')"><el-input-number v-model="rf.streamSettings.reality.limitFallbackDownload.burstBytesPerSec" :min="0" @change="emit" /></el-form-item>
              </el-form>
            </template>
          </el-form>

          <!-- Port Hopping (Hysteria only) -->
          <template v-if="rf.protocol === 'hysteria'">
          <el-divider content-position="left">{{ t('xrayIn.portHopping') }}</el-divider>
          <el-form label-width="140px" label-position="left">
            <el-form-item :label="t('protoCenter.inbounds.enableAccessDomain')">
              <el-switch v-model="rf._portHopEnabled" @change="onPortHopChange" />
            </el-form-item>
            <template v-if="rf._portHopEnabled">
              <el-form-item :label="t('protoCenter.inbounds.targetPort')">
                <el-input-number v-model="rf.port" :min="1" :max="65535" disabled />
                <div class="hint">Current server port</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.inbounds.rangeMode')">
                <el-select v-model="rf._portHopMode" style="width:100%" @change="onPortHopModeChange">
                  <el-option :label="t('protoCenter.inbounds.preset')" value="preset" />
                  <el-option :label="t('protoCenter.inbounds.manual')" value="manual" />
                </el-select>
              </el-form-item>
              <el-form-item v-if="rf._portHopMode === 'preset'" :label="t('protoCenter.inbounds.portRange')">
                <el-select v-model="rf._portHopRange" style="width:100%" @change="onPortHopRangeChange">
                  <!-- 预设段互不重叠；已被本节点其它入站占用的段直接标出来（端口段是节点级资源） -->
                  <el-option v-for="r in portHopRangeOptions" :key="r.value" :label="r.label" :value="r.value">
                    <span>{{ r.label }}</span>
                    <el-tag v-if="r.conflict" size="small" type="warning" style="margin-left:8px">
                      {{ t('protoHint.inbounds.portRangeOccupied', { range: r.conflict.port_range, target: r.conflict.target_port }) }}
                    </el-tag>
                  </el-option>
                </el-select>
                <div v-if="portHopUsageHint.length" class="hint">
                  <div v-for="(h, i) in portHopUsageHint" :key="i">{{ h }}</div>
                </div>
              </el-form-item>
              <el-form-item v-if="rf._portHopMode === 'manual'" :label="t('protoCenter.inbounds.portRange')">
                <div style="display:flex;gap:8px;align-items:center">
                  <el-input-number v-model="rf._portHopStart" :min="1" :max="65535" style="width:120px" @change="onPortHopManualChange" />
                  <span>-</span>
                  <el-input-number v-model="rf._portHopEnd" :min="1" :max="65535" style="width:120px" @change="onPortHopManualChange" />
                </div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.inbounds.interface')">
                <div style="display:flex;gap:8px;width:100%">
                  <el-select v-model="rf._portHopInterface" style="flex:1" clearable filterable allow-create :placeholder="t('xrayIn.allInterfaces')">
                    <el-option v-for="iface in ifaceList" :key="iface" :label="iface" :value="iface" />
                  </el-select>
                  <el-button size="small" @click="loadInterfaces">Refresh</el-button>
                </div>
                <div class="hint">Leave empty for all interfaces. Firewall rules will be applied automatically on save.</div>
              </el-form-item>
              <!-- 动态端口（端口段 → 入站端口）同样需要放行，否则开了防火墙客户端连不上。
                   Unix Socket 不监听 TCP 端口，无需放行。 -->
              <el-form-item v-if="rf._listenType !== 'sock'" :label="t('protoCenter.inbounds.fwAllow')">
                <el-switch v-model="rf._fwAllow" />
                <span class="hint" style="margin-left:8px">{{ fwAllowHint }}</span>
              </el-form-item>
            </template>
          </el-form>
          </template>

          <!-- RAW Settings -->
          <template v-if="rf.streamSettings.network === 'raw'">
            <el-divider content-position="left">{{ t('xrayUi.rawSettings') }}</el-divider>
            <el-form label-width="140px" label-position="left">
              <el-form-item :label="t('protoCenter.sockopt.acceptProxyProtocol')">
                <el-switch v-model="rf.streamSettings.raw.acceptProxyProtocol" />
              </el-form-item>
              <el-form-item :label="t('xrayUi.headerType')">
                <el-select v-model="rf.streamSettings.raw.headerType" style="width:100%" @change="onRawHeaderChange">
                  <el-option label="none" value="none" />
                  <el-option label="http" value="http" />
                </el-select>
              </el-form-item>
              <template v-if="rf.streamSettings.raw.headerType === 'http'">
                <el-divider content-position="left">{{ t('xrayUi.httpRequest') }}</el-divider>
                <el-form-item :label="t('protoCenter.status.version')">
                  <el-input v-model="rf.streamSettings.raw.request.version" placeholder="1.1" />
                </el-form-item>
                <el-form-item :label="t('xrayUi.method')">
                  <el-input v-model="rf.streamSettings.raw.request.method" placeholder="GET" />
                </el-form-item>
                <el-form-item :label="t('proxy.wafPaths')">
                  <el-input v-model="rf.streamSettings.raw.request._pathsStr" placeholder="/" />
                  <div class="hint">Comma-separated, e.g. /,/path</div>
                </el-form-item>
                <el-form-item :label="t('protoCenter.routing.webhookHeaders')">
                  <div v-for="(h, i) in rf.streamSettings.raw.request._headers" :key="i" style="display:flex;gap:8px;margin-bottom:4px">
                    <el-input v-model="h.key" :placeholder="t('xrayIn.host')" style="width:30%" />
                    <el-input v-model="h.value" placeholder="www.example.com" style="width:50%" />
                    <el-button size="small" type="danger" text @click="rf.streamSettings.raw.request._headers.splice(i,1)">X</el-button>
                  </div>
                  <el-button size="small" @click="rf.streamSettings.raw.request._headers.push({key:'',value:''})">+ Add Header</el-button>
                </el-form-item>
                <el-divider content-position="left">{{ t('xrayUi.httpResponse') }}</el-divider>
                <el-form-item :label="t('protoCenter.status.version')">
                  <el-input v-model="rf.streamSettings.raw.response.version" placeholder="1.1" />
                </el-form-item>
                <el-form-item :label="t('common.status')">
                  <el-input v-model="rf.streamSettings.raw.response.status" placeholder="200" />
                </el-form-item>
                <el-form-item :label="t('xrayUi.reason')">
                  <el-input v-model="rf.streamSettings.raw.response.reason" :placeholder="t('xrayUi.ok')" />
                </el-form-item>
                <el-form-item :label="t('protoCenter.routing.webhookHeaders')">
                  <div v-for="(h, i) in rf.streamSettings.raw.response._headers" :key="i" style="display:flex;gap:8px;margin-bottom:4px">
                    <el-input v-model="h.key" :placeholder="t('subfmt.contentType')" style="width:30%" />
                    <el-input v-model="h.value" placeholder="application/octet-stream" style="width:50%" />
                    <el-button size="small" type="danger" text @click="rf.streamSettings.raw.response._headers.splice(i,1)">X</el-button>
                  </div>
                  <el-button size="small" @click="rf.streamSettings.raw.response._headers.push({key:'',value:''})">+ Add Header</el-button>
                </el-form-item>
              </template>
            </el-form>
          </template>

          <!-- WebSocket Settings -->
          <template v-if="rf.streamSettings.network === 'ws'">
            <el-divider content-position="left">{{ t('xrayIn.webSocketSettings') }}</el-divider>
            <el-form label-width="140px" label-position="left">
              <el-form-item :label="t('protoCenter.sockopt.acceptProxyProtocol')">
                <el-switch v-model="rf.streamSettings.ws.acceptProxyProtocol" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.masque.path')">
                <div style="display:flex;gap:8px">
                  <el-input v-model="rf.streamSettings.ws.path" placeholder="/" style="flex:1" />
                  <el-button size="small" @click="rf.streamSettings.ws.path = '/' + genId(12) + '?ed=2560'">Random</el-button>
                </div>
                <div class="hint">{{ t('protoCenter.transport.wsEarlyData') }}</div>
              </el-form-item>
              <el-form-item :label="t('xrayIn.host')">
                <el-input v-model="rf.streamSettings.ws.host" />
              </el-form-item>
            </el-form>
            <el-divider content-position="left">{{ t('xrayIn.clientSettings') }}</el-divider>
            <el-form label-width="140px" label-position="left">
              <el-form-item :label="t('protoCenter.routing.webhookHeaders')">
                <!-- 模型是**扁平**的 `ws._headers`（parseWsSettings 产出、序列化读它）：
                     写成 ws.settings._headers 会在打开已有 ws 入站时抛
                     "Cannot read properties of undefined (reading '_headers')"（整页渲染失败）。 -->
                <div v-for="(h, i) in rf.streamSettings.ws._headers" :key="i" style="display:flex;gap:8px;margin-bottom:4px">
                  <el-input v-model="h.key" :placeholder="t('protoCenter.routing.webhookHeaderName')" style="width:30%" />
                  <el-input v-model="h.value" :placeholder="t('protoCenter.routing.webhookHeaderValue')" style="width:50%" />
                  <el-button size="small" type="danger" text @click="rf.streamSettings.ws._headers.splice(i,1)">X</el-button>
                </div>
                <el-button size="small" @click="rf.streamSettings.ws._headers.push({key:'',value:''})">+ Add Header</el-button>
              </el-form-item>
              <el-form-item :label="t('xrayUi.heartbeatPeriod')">
                <el-input-number v-model="rf.streamSettings.ws.heartbeatPeriod" :min="0" />
                <div class="hint">Seconds, 0 = disabled</div>
              </el-form-item>
            </el-form>
          </template>

          <!-- mKCP Settings -->
          <template v-if="rf.streamSettings.network === 'mkcp'">
            <el-divider content-position="left">{{ t('xrayIn.mkcpSettings') }}</el-divider>
            <el-form label-width="160px" label-position="left">
              <el-form-item :label="t('protoCenter.masque.mtu')">
                <el-input-number v-model="rf.streamSettings.kcp.mtu" :min="576" :max="1460" @change="emit" />
                <div class="hint">576-1460, default 1350</div>
              </el-form-item>
              <el-form-item :label="t('xrayUi.ttiMs')">
                <el-input-number v-model="rf.streamSettings.kcp.tti" :min="10" :max="100" @change="emit" />
                <div class="hint">Transmission time interval, 10-100ms, default 50</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.outbounds.kcpUplinkCap')">
                <el-input-number v-model="rf.streamSettings.kcp.uplinkCapacity" :min="0" @change="emit" />
                <div class="hint">Upload bandwidth, 0 = very small</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.outbounds.kcpDownlinkCap')">
                <el-input-number v-model="rf.streamSettings.kcp.downlinkCapacity" :min="0" @change="emit" />
                <div class="hint">Download bandwidth, 0 = very small</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.congestion')">
                <el-switch v-model="rf.streamSettings.kcp.congestion" @change="emit" />
                <div class="hint">Auto reduce throughput on packet loss</div>
              </el-form-item>
              <el-form-item :label="t('xrayIn.readBufferSizeMb')">
                <el-input-number v-model="rf.streamSettings.kcp.readBufferSize" :min="1" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('xrayIn.writeBufferSizeMb')">
                <el-input-number v-model="rf.streamSettings.kcp.writeBufferSize" :min="1" @change="emit" />
              </el-form-item>
            </el-form>
          </template>

          <!-- HTTPUpgrade Settings -->
          <template v-if="rf.streamSettings.network === 'httpupgrade'">
            <el-divider content-position="left">{{ t('xrayIn.httpUpgradeSettings') }}</el-divider>
            <el-form label-width="140px" label-position="left">
              <el-form-item :label="t('protoCenter.sockopt.acceptProxyProtocol')">
                <el-switch v-model="rf.streamSettings.httpupgrade.acceptProxyProtocol" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.masque.path')">
                <div style="display:flex;gap:8px">
                  <el-input v-model="rf.streamSettings.httpupgrade.path" placeholder="/" style="flex:1" />
                  <el-button size="small" @click="rf.streamSettings.httpupgrade.path = '/' + genId(12) + '?ed=2560'">Random</el-button>
                </div>
                <div class="hint">{{ t('protoCenter.transport.httpupgradeEarlyData') }}</div>
              </el-form-item>
              <el-form-item :label="t('xrayIn.host')">
                <el-input v-model="rf.streamSettings.httpupgrade.host" />
              </el-form-item>
            </el-form>
            <el-divider content-position="left">{{ t('xrayIn.clientSettings') }}</el-divider>
            <el-form label-width="140px" label-position="left">
              <el-form-item :label="t('protoCenter.routing.webhookHeaders')">
                <!-- 同上：模型是扁平 `httpupgrade._headers` -->
                <div v-for="(h, i) in rf.streamSettings.httpupgrade._headers" :key="i" style="display:flex;gap:8px;margin-bottom:4px">
                  <el-input v-model="h.key" :placeholder="t('protoCenter.routing.webhookHeaderName')" style="width:30%" />
                  <el-input v-model="h.value" :placeholder="t('protoCenter.routing.webhookHeaderValue')" style="width:50%" />
                  <el-button size="small" type="danger" text @click="rf.streamSettings.httpupgrade._headers.splice(i,1)">X</el-button>
                </div>
                <el-button size="small" @click="rf.streamSettings.httpupgrade._headers.push({key:'',value:''})">+ Add Header</el-button>
              </el-form-item>
            </el-form>
          </template>

          <!-- Hysteria Settings -->
          <template v-if="rf.streamSettings.network === 'hysteria'">
            <el-divider content-position="left">{{ t('xrayUi.hysteriaSettings') }}</el-divider>
            <el-form label-width="140px" label-position="left">
              <el-form-item :label="t('protoCenter.status.version')">
                <el-input-number v-model="rf.settings.version" :min="2" :max="2" disabled />
              </el-form-item>
              <el-form-item :label="t('xrayIn.udpIdleTimeout')">
                <el-input-number v-model="rf.streamSettings.hysteria.udpIdleTimeout" :min="0" @change="emit" />
                <div class="hint">{{ t('protoCenter.transport.hysteriaIdleTimeout') }}</div>
              </el-form-item>
            </el-form>
            <el-divider content-position="left">{{ t('xrayIn.masquerade') }}</el-divider>
            <el-form label-width="140px" label-position="left">
              <el-form-item :label="t('protoCenter.inbounds.accessDomainType')">
                <el-select v-model="rf.streamSettings.hysteria.masquerade.type" style="width:100%" clearable @change="emit">
                  <el-option :label="t('xrayIn.default404')" value="" />
                  <el-option label="file" value="file" />
                  <el-option label="proxy" value="proxy" />
                  <el-option label="string" value="string" />
                </el-select>
              </el-form-item>
              <el-form-item v-if="rf.streamSettings.hysteria.masquerade.type === 'file'" :label="t('xrayIn.directory')">
                <el-input v-model="rf.streamSettings.hysteria.masquerade.dir" placeholder="/var/www/html" @change="emit" />
              </el-form-item>
              <template v-if="rf.streamSettings.hysteria.masquerade.type === 'proxy'">
                <el-form-item :label="t('protoCenter.routing.webhookUrl')">
                  <el-input v-model="rf.streamSettings.hysteria.masquerade.url" placeholder="https://example.com" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('xrayIn.rewriteHost')">
                  <el-switch v-model="rf.streamSettings.hysteria.masquerade.rewriteHost" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('singbox.tls.insecure')">
                  <el-switch v-model="rf.streamSettings.hysteria.masquerade.insecure" @change="emit" />
                </el-form-item>
              </template>
              <template v-if="rf.streamSettings.hysteria.masquerade.type === 'string'">
                <el-form-item :label="t('xrayIn.content')">
                  <el-input v-model="rf.streamSettings.hysteria.masquerade.content" type="textarea" :rows="3" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('xrayIn.statusCode')">
                  <el-input-number v-model="rf.streamSettings.hysteria.masquerade.statusCode" :min="0" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('protoCenter.routing.webhookHeaders')">
                  <div v-for="(h, i) in rf.streamSettings.hysteria.masquerade._headers" :key="i" style="display:flex;gap:8px;margin-bottom:4px">
                    <el-input v-model="h.key" :placeholder="t('protoCenter.routing.webhookHeaderName')" style="width:30%" />
                    <el-input v-model="h.value" :placeholder="t('protoCenter.routing.webhookHeaderValue')" style="width:50%" />
                    <el-button size="small" type="danger" text @click="rf.streamSettings.hysteria.masquerade._headers.splice(i,1)">X</el-button>
                  </div>
                  <el-button size="small" @click="rf.streamSettings.hysteria.masquerade._headers.push({key:'',value:''})">+ Add Header</el-button>
                </el-form-item>
              </template>
            </el-form>
          </template>

          <!-- XHTTP Settings -->
          <template v-if="rf.streamSettings.network === 'xhttp'">
            <el-divider content-position="left">{{ t('xrayIn.xhttpSettings') }}</el-divider>
            <el-form label-width="160px" label-position="left">
              <el-form-item :label="t('protoCenter.masque.path')">
                <div style="display:flex;gap:8px">
                  <el-input v-model="rf.streamSettings.xhttp.path" placeholder="/" style="flex:1" />
                  <el-button size="small" @click="rf.streamSettings.xhttp.path = '/' + genId(12)">Random</el-button>
                </div>
              </el-form-item>
              <el-form-item :label="t('xrayIn.host')">
                <el-input v-model="rf.streamSettings.xhttp.host" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('xrayUi.mode')">
                <el-select v-model="rf.streamSettings.xhttp.mode" style="width:100%" clearable @change="emit">
                  <el-option label="auto" value="" />
                  <el-option label="packet-up" value="packet-up" />
                  <el-option label="stream-up" value="stream-up" />
                  <el-option label="stream-one" value="stream-one" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('xrayIn.uplinkHttpMethod')">
                <el-checkbox v-model="rf.streamSettings.xhttp.extra._showMethod" @change="emit">{{ t('protoCenter.transport.xhttpEnable') }}</el-checkbox>
                <el-select v-if="rf.streamSettings.xhttp.extra._showMethod" v-model="rf.streamSettings.xhttp.extra.uplinkHTTPMethod" style="width:100%;margin-top:4px" @change="emit">
                  <el-option label="POST" value="POST" /><el-option label="GET" value="GET" />
                </el-select>
              </el-form-item>
              <el-form-item v-if="['stream-up','stream-one'].includes(rf.streamSettings.xhttp.mode)" :label="t('xrayUi.noGrpcHeader')">
                <el-switch v-model="rf.streamSettings.xhttp.extra.noGRPCHeader" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('xrayIn.noSseHeader')">
                <el-switch v-model="rf.streamSettings.xhttp.extra.noSSEHeader" @change="emit" />
                <div class="hint">Server only</div>
              </el-form-item>
              <el-form-item :label="t('xrayIn.serverMaxHeaderBytes')">
                <el-checkbox v-model="rf.streamSettings.xhttp.extra._showMaxHeader" @change="emit">{{ t('protoCenter.transport.xhttpEnable') }}</el-checkbox>
                <el-input-number v-if="rf.streamSettings.xhttp.extra._showMaxHeader" v-model="rf.streamSettings.xhttp.extra.serverMaxHeaderBytes" :min="0" style="margin-top:4px" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.routing.webhookHeaders')">
                <div v-for="(h, i) in rf.streamSettings.xhttp.extra._headers" :key="i" style="display:flex;gap:8px;margin-bottom:4px">
                  <el-input v-model="h.key" :placeholder="t('protoCenter.routing.webhookHeaderName')" style="width:30%" />
                  <el-input v-model="h.value" :placeholder="t('protoCenter.routing.webhookHeaderValue')" style="width:50%" />
                  <el-button size="small" type="danger" text @click="rf.streamSettings.xhttp.extra._headers.splice(i,1)">X</el-button>
                </div>
                <el-button size="small" @click="rf.streamSettings.xhttp.extra._headers.push({key:'',value:''})">+ Add Header</el-button>
              </el-form-item>
              <el-form-item :label="t('xrayUi.xPaddingBytes')">
                <el-input v-model="rf.streamSettings.xhttp.extra.xPaddingBytes" placeholder="100-1000" style="width:200px" @change="emit" />
                <div class="hint">{{ t('protoCenter.transport.xhttpPaddingHint') }}</div>
              </el-form-item>
            </el-form>
            <template v-if="!rf.streamSettings.xhttp.mode || rf.streamSettings.xhttp.mode === 'packet-up'">
              <el-divider content-position="left">{{ t('xrayIn.scamper') }}</el-divider>
              <el-form label-width="180px" label-position="left">
                <el-form-item :label="t('xrayUi.maxEachPostBytes')">
                  <el-input-number v-model="rf.streamSettings.xhttp.extra.scMaxEachPostBytes" :min="0" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('xrayUi.minPostsIntervalMs')">
                  <el-input-number v-model="rf.streamSettings.xhttp.extra.scMinPostsIntervalMs" :min="0" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('xrayIn.maxBufferedPosts')">
                  <el-input v-model="rf.streamSettings.xhttp.extra.scMaxBufferedPosts" placeholder="30" style="width:200px" @change="emit" />
                </el-form-item>
              </el-form>
            </template>
            <template v-if="rf.streamSettings.xhttp.mode === 'stream-up'">
              <el-divider content-position="left">{{ t('xrayIn.streamUpSettings') }}</el-divider>
              <el-form label-width="180px" label-position="left">
                <el-form-item :label="t('xrayIn.streamUpServerSecs')">
                  <el-input v-model="rf.streamSettings.xhttp.extra.scStreamUpServerSecs" placeholder="20-80" style="width:200px" @change="emit" />
                </el-form-item>
              </el-form>
            </template>
            <el-divider content-position="left">{{ t('xrayIn.xmux') }}</el-divider>
            <el-form label-width="180px" label-position="left">
              <el-form-item :label="t('xrayUi.maxConcurrency')">
                <el-input v-model="rf.streamSettings.xhttp.extra.xmux.maxConcurrency" placeholder="16-32" style="width:200px" :disabled="xmuxConnActive" @change="onXmuxConcurrency" />
                <div class="hint">{{ t('protoCenter.transport.xmuxConcurrencyHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('xrayUi.maxConnections')">
                <el-input v-model="rf.streamSettings.xhttp.extra.xmux.maxConnections" placeholder="0" style="width:200px" :disabled="xmuxConcurrencyActive" @change="onXmuxConnections" />
                <div class="hint">{{ t('protoCenter.transport.xmuxConnectionsHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('xrayUi.cMaxReuseTimes')">
                <el-input v-model="rf.streamSettings.xhttp.extra.xmux.cMaxReuseTimes" placeholder="0" style="width:200px" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('xrayUi.hMaxRequestTimes')">
                <el-input v-model="rf.streamSettings.xhttp.extra.xmux.hMaxRequestTimes" placeholder="600-900" style="width:200px" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('xrayUi.hMaxReusableSecs')">
                <el-input v-model="rf.streamSettings.xhttp.extra.xmux.hMaxReusableSecs" placeholder="1800-3000" style="width:200px" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('xrayUi.hKeepAlivePeriod')">
                <el-input-number v-model="rf.streamSettings.xhttp.extra.xmux.hKeepAlivePeriod" :min="-1" @change="emit" />
                <div class="hint">{{ t('protoCenter.transport.xmuxKeepAliveHint') }}</div>
              </el-form-item>
            </el-form>
            <el-divider content-position="left">{{ t('protoCenter.transport.downloadSettings') }}</el-divider>
            <el-form label-width="180px" label-position="left">
              <el-form-item :label="t('protoCenter.transport.downloadTarget')">
                <el-select v-if="rf.streamSettings.xhttp.mode !== 'stream-one'" v-model="rf.streamSettings.xhttp.extra._downloadInboundId" clearable :placeholder="t('protoCenter.transport.downloadTargetNone')" style="width:320px" @change="emit">
                  <el-option v-for="cand in downloadCandidates(rf)" :key="cand._id" :label="downloadCandidateLabel(cand)" :value="cand._id" />
                </el-select>
                <div v-else class="hint" style="color:#e6a23c">{{ t('protoCenter.transport.downloadStreamOneUnsupported') }}</div>
                <div class="hint">{{ t('protoCenter.transport.downloadSettingsHint') }}</div>
                <div v-if="downloadTargetMissing(rf)" class="hint" style="color:#e6a23c">{{ t('protoCenter.transport.downloadTargetMissing') }}</div>
                <div v-else-if="downloadTargetSummary(rf)" class="hint">{{ downloadTargetSummary(rf) }}</div>
              </el-form-item>
            </el-form>
          </template>

          <!-- gRPC Settings -->
          <template v-if="rf.streamSettings.network === 'masque'">
            <el-divider content-position="left">MASQUE</el-divider>
            <el-form-item :label="t('protoCenter.masque.path')">
              <el-input v-model="rf.streamSettings.masque.path" @change="emit" />
              <div class="hint">{{ t('protoCenter.masque.pathHint') }}</div>
            </el-form-item>
                      </template>
          <template v-if="rf.streamSettings.network === 'grpc'">
            <el-divider content-position="left">{{ t('xrayIn.grpcSettings') }}</el-divider>
            <el-form label-width="140px" label-position="left">
              <el-form-item :label="t('xrayUi.serviceName')">
                <div style="display:flex;gap:8px">
                  <el-input v-model="rf.streamSettings.grpc.serviceName" style="flex:1" />
                  <el-button size="small" @click="rf.streamSettings.grpc.serviceName = genId(12)">{{ t('protoCenter.transport.grpcChange') }}</el-button>
                </div>
              </el-form-item>
              <el-form-item :label="t('xrayUi.authority')">
                <el-input v-model="rf.streamSettings.grpc.authority" placeholder="grpc.example.com" />
                <div class="hint">{{ t('protoCenter.transport.grpcAuthority') }}</div>
              </el-form-item>
            </el-form>
            <el-divider content-position="left">{{ t('xrayIn.clientSettings') }}</el-divider>
            <el-form label-width="140px" label-position="left">
              <el-form-item :label="t('xrayUi.multiMode')">
                <el-switch v-model="rf.streamSettings.grpc.settings.multiMode" />
                <div class="hint">{{ t('protoCenter.transport.grpcMultiMode') }}</div>
              </el-form-item>
              <el-form-item :label="t('xrayUi.userAgent')">
                <el-select v-model="rf.streamSettings.grpc.settings.user_agent" filterable allow-create style="width:100%" @change="emit">
                  <el-option :label="t('protoCenter.transport.grpcUaDefault')" value="" />
                  <el-option label="Chrome Windows" value="Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36" />
                  <el-option label="Chrome macOS" value="Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36" />
                  <el-option label="Chrome Linux" value="Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36" />
                  <el-option label="Safari iOS" value="Mozilla/5.0 (iPhone; CPU iPhone OS 17_5_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1" />
                  <el-option label="Chrome Android" value="Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36" />
                  <el-option label="grpc-go/1.62.0" value="grpc-go/1.62.0" />
                  <el-option label="grpc-node/1.6.0" value="grpc-node/1.6.0" />
                  <el-option label="grpc-python/1.60.0" value="grpc-python/1.60.0" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('xrayUi.idleTimeoutS')">
                <el-input-number v-model="rf.streamSettings.grpc.settings.idle_timeout" :min="0" />
                <div class="hint">{{ t('protoCenter.transport.grpcHealthCheck') }}</div>
              </el-form-item>
              <el-form-item :label="t('xrayUi.healthCheckTimeout')">
                <el-input-number v-model="rf.streamSettings.grpc.settings.health_check_timeout" :min="0" />
                <div class="hint">{{ t('protoCenter.transport.grpcHealthTimeout') }}</div>
              </el-form-item>
              <el-form-item :label="t('xrayUi.permitWithoutStream')">
                <el-switch v-model="rf.streamSettings.grpc.settings.permit_without_stream" />
              </el-form-item>
              <el-form-item :label="t('xrayUi.initialWindowSize')">
                <el-input-number v-model="rf.streamSettings.grpc.settings.initial_windows_size" :min="0" />
                <div class="hint">{{ t('protoCenter.transport.grpcInitialWindows') }}</div>
              </el-form-item>
            </el-form>
          </template>
        </el-tab-pane>

        <!-- Sniffing Tab (not for TUN) -->
<el-tab-pane v-if="!'tun'.includes(rf.protocol)" :label="t('protoCenter.inbounds.sniffing')" name="sniffing">
          <XrayInboundSniffing :rf="rf" />
        </el-tab-pane>

        <!-- Sockopt Tab (not for http, socks, tun) -->
        <el-tab-pane v-if="!['http','socks','tun'].includes(rf.protocol)" :label="t('protoCenter.sockopt.title')" name="sockopt">
          <div style="margin-bottom:16px;display:flex;align-items:center;gap:12px">
            <span style="font-weight:500">{{ t('protoCenter.sockopt.enable') }}</span>
            <el-switch v-model="rf.sockopt._enabled" />
            <span v-if="!rf.sockopt._enabled" style="font-size:12px;color:#909399">{{ t('protoCenter.sockopt.enableHint') }}</span>
          </div>
          <el-form v-if="rf.sockopt._enabled" label-width="180px" label-position="left">
            <el-form-item :label="t('protoCenter.sockopt.mark')">
              <el-input-number v-model="rf.sockopt.mark" :min="0" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.tcpFastOpen')">
              <el-switch v-model="rf.sockopt.tcpFastOpen" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.tproxy')">
              <el-select v-model="rf.sockopt.tproxy" style="width:100%" clearable @change="emit">
                <el-option label="off" value="off" /><el-option label="redirect" value="redirect" /><el-option label="tproxy" value="tproxy" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('protoCenter.routing.domainStrategy')">
              <el-select v-model="rf.sockopt.domainStrategy" style="width:100%" clearable @change="emit">
                <el-option label="AsIs" value="AsIs" /><el-option label="UseIP" value="UseIP" />
                <el-option label="UseIPv4" value="UseIPv4" /><el-option label="UseIPv6" value="UseIPv6" />
                <el-option label="ForceIP" value="ForceIP" /><el-option label="ForceIPv4" value="ForceIPv4" /><el-option label="ForceIPv6" value="ForceIPv6" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('protoCenter.inbounds.interface')">
              <div style="display:flex;gap:8px;width:100%">
                <el-select v-model="rf.sockopt.interface" style="flex:1" filterable allow-create clearable @change="emit" :placeholder="t('protoCenter.sockopt.interfaceHint')">
                  <el-option v-for="iface in ifaceList" :key="iface" :label="iface" :value="iface" />
                </el-select>
                <el-button size="small" @click="loadInterfaces">{{ t('protoCenter.transport.refresh') }}</el-button>
              </div>
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.v6only')">
              <el-switch v-model="rf.sockopt.v6only" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.tcpKeepAliveIdle')">
              <el-input-number v-model="rf.sockopt.tcpKeepAliveIdle" :min="0" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.tcpKeepAliveInterval')">
              <el-input-number v-model="rf.sockopt.tcpKeepAliveInterval" :min="0" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.tcpUserTimeout')">
              <el-input-number v-model="rf.sockopt.tcpUserTimeout" :min="0" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.tcpcongestion')">
              <el-select v-model="rf.sockopt.tcpcongestion" style="width:100%" clearable @change="emit">
                <el-option label="(default)" value="" /><el-option label="bbr" value="bbr" /><el-option label="cubic" value="cubic" /><el-option label="reno" value="reno" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.tcpMaxSeg')">
              <el-input-number v-model="rf.sockopt.tcpMaxSeg" :min="0" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.tcpWindowClamp')">
              <el-input-number v-model="rf.sockopt.tcpWindowClamp" :min="0" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.tcpMptcp')">
              <el-switch v-model="rf.sockopt.tcpMptcp" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.acceptProxyProtocol')">
              <el-switch v-model="rf.sockopt.acceptProxyProtocol" @change="onProxyProtocolManualChange" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.dialerProxy')">
              <el-input v-model="rf.sockopt.dialerProxy" @change="emit" />
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.addressPortStrategy')">
              <el-select v-model="rf.sockopt.addressPortStrategy" style="width:100%" clearable @change="emit">
                <el-option label="(none)" value="" /><el-option label="SrvPortOnly" value="SrvPortOnly" />
                <el-option label="SrvAddressOnly" value="SrvAddressOnly" /><el-option label="SrvPortAndAddress" value="SrvPortAndAddress" />
                <el-option label="TxtPortOnly" value="TxtPortOnly" /><el-option label="TxtAddressOnly" value="TxtAddressOnly" />
                <el-option label="TxtPortAndAddress" value="TxtPortAndAddress" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.trustedXff')">
              <el-input v-model="rf.sockopt._trustedXffStr" type="textarea" :rows="2" :placeholder="t('protoCenter.sockopt.trustedXffHint')" @change="emit" />
            </el-form-item>
          </el-form>

          <!-- Happy Eyeballs -->
          <template v-if="rf.sockopt._enabled">
          <el-divider content-position="left">
            {{ t('protoCenter.sockopt.happyEyeballs') }}
            <el-switch v-model="rf.sockopt._showHappyEyeballs" style="margin-left:12px" @change="onHappyEyeballsToggle" />
          </el-divider>
          <el-form v-if="rf.sockopt._showHappyEyeballs" label-width="180px" label-position="left">
            <el-form-item :label="t('protoCenter.sockopt.tryDelayMs')">
              <el-input-number v-model="rf.sockopt.happyEyeballs.tryDelayMs" :min="1" @change="emit" />
              <div class="hint">{{ t('protoCenter.sockopt.tryDelayMsHint') }}</div>
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.prioritizeIPv6')">
              <el-switch v-model="rf.sockopt.happyEyeballs.prioritizeIPv6" @change="emit" />
              <div class="hint">{{ t('protoCenter.sockopt.prioritizeIPv6Hint') }}</div>
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.interleave')">
              <el-input-number v-model="rf.sockopt.happyEyeballs.interleave" :min="1" @change="emit" />
              <div class="hint">{{ t('protoCenter.sockopt.interleaveHint') }}</div>
            </el-form-item>
            <el-form-item :label="t('protoCenter.sockopt.maxConcurrentTry')">
              <el-input-number v-model="rf.sockopt.happyEyeballs.maxConcurrentTry" :min="1" @change="emit" />
              <div class="hint">{{ t('protoCenter.sockopt.maxConcurrentTryHint') }}</div>
            </el-form-item>
          </el-form>

          <!-- Custom Sockopt -->
          <el-divider content-position="left">
            {{ t('protoCenter.sockopt.customSockopt') }}
            <el-switch v-model="rf.sockopt._showCustomSockopt" style="margin-left:12px" />
          </el-divider>
          <template v-if="rf.sockopt._showCustomSockopt">
            <div style="font-size:12px;color:#909399;margin-bottom:8px">
              {{ t('protoCenter.sockopt.customSockoptHint') }}
            </div>
            <el-form label-width="180px" label-position="left">
              <div v-for="(cs, i) in rf.sockopt._customSockopt" :key="i" style="border:1px solid #e4e7ed;border-radius:4px;padding:8px;margin-bottom:8px">
                <div style="display:flex;gap:8px;margin-bottom:6px">
                  <el-select v-model="cs.system" style="flex:1" clearable filterable allow-create :placeholder="t('protoCenter.sockopt.customSystem')">
                    <el-option label="linux" value="linux" /><el-option label="windows" value="windows" />
                    <el-option label="darwin" value="darwin" /><el-option label="android" value="android" />
                  </el-select>
                  <el-select v-model="cs.network" style="flex:1" clearable filterable allow-create :placeholder="t('protoCenter.sockopt.customNetwork')">
                    <el-option label="tcp" value="tcp" /><el-option label="tcp4" value="tcp4" /><el-option label="tcp6" value="tcp6" />
                    <el-option label="udp" value="udp" /><el-option label="udp4" value="udp4" /><el-option label="udp6" value="udp6" />
                  </el-select>
                  <el-select v-model="cs.type" style="width:80px">
                    <el-option label="str" value="str" /><el-option label="int" value="int" />
                  </el-select>
                  <el-button size="small" type="danger" text @click="rf.sockopt._customSockopt.splice(i,1);emit()">X</el-button>
                </div>
                <div style="display:flex;gap:8px">
                  <el-input v-model="cs.level" :placeholder="t('protoCenter.sockopt.customLevelHint')" style="flex:1" />
                  <el-input v-model="cs.opt" :placeholder="t('protoCenter.sockopt.customOptHint')" style="flex:1" />
                  <el-input v-model="cs.value" :placeholder="cs.type === 'int' ? '12345' : 'bbr'" style="flex:1" />
                </div>
              </div>
              <el-button size="small" @click="rf.sockopt._customSockopt.push({system:'',network:'',type:'str',level:'6',opt:'',value:''})">+ Add</el-button>
            </el-form>
          </template>
          </template>
        </el-tab-pane>

        <!-- FinalMask Tab (not for http, socks, tun, tunnel, dokodemo-door) -->
        <el-tab-pane v-if="!['http','socks','tun','tunnel','dokodemo-door'].includes(rf.protocol)" :label="t('protoCenter.finalmask.title')" name="finalmask">
          <div style="margin-bottom:16px;display:flex;align-items:center;gap:12px">
            <span style="font-weight:500">{{ t('protoCenter.finalmask.enable') }}</span>
            <el-switch v-model="rf.finalmask._enabled" />
            <span v-if="!rf.finalmask._enabled" style="font-size:12px;color:#909399">{{ t('protoCenter.finalmask.enableHint') }}</span>
          </div>
          <template v-if="rf.finalmask._enabled">

            <!-- TCP Mask -->
            <el-divider content-position="left">{{ t('protoCenter.finalmask.tcpMask') }}</el-divider>
            <div class="hint" style="margin-bottom:8px">{{ t('protoCenter.finalmask.tcpMaskHint') }}</div>
            <div v-for="(entry, i) in rf.finalmask.tcp" :key="'tcp-'+i" style="border:1px solid #e4e7ed;border-radius:6px;padding:12px;margin-bottom:12px">
              <div style="display:flex;gap:8px;align-items:center;margin-bottom:8px">
                <el-select v-model="entry.type" style="flex:1" @change="onMaskTypeChange(entry, 'tcp')">
                  <el-option label="(none)" value="" />
                  <el-option label="fragment" value="fragment" />
                  <el-option label="sudoku" value="sudoku" />
                  <el-option label="header-custom" value="header-custom" />
                </el-select>
                <el-button size="small" type="danger" text @click="rf.finalmask.tcp.splice(i,1)">X</el-button>
              </div>
              <!-- fragment -->
              <template v-if="entry.type === 'fragment'">
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.packets')">
                    <el-input v-model="entry.settings.packets" placeholder="tlshello or 1-3" @change="emit" />
                    <div class="hint">{{ t('protoCenter.finalmask.packetsHint') }}</div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.length')">
                    <el-input v-model="entry.settings._lengthsStr" type="textarea" :rows="2" placeholder="3-5&#10;6-8&#10;10-20" @change="emit" />
                    <div class="hint">{{ t('protoCenter.finalmask.lengthsHint') }}</div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.delay')">
                    <el-input v-model="entry.settings._delaysStr" type="textarea" :rows="2" placeholder="10-20" @change="emit" />
                    <div class="hint">{{ t('protoCenter.finalmask.delaysHint') }}</div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.maxSplit')">
                    <el-input v-model="entry.settings.maxSplit" placeholder="3-6" @change="emit" />
                    <div class="hint">{{ t('protoCenter.finalmask.maxSplitHint') }}</div>
                  </el-form-item>
                </el-form>
              </template>
              <!-- sudoku -->
              <template v-if="entry.type === 'sudoku'">
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.password')">
                    <div style="display:flex;gap:8px;width:100%">
                      <el-input v-model="entry.settings.password" style="flex:1" @change="emit" />
                      <el-button size="small" @click="entry.settings.password = genPassword(); emit()">{{ t('protoCenter.reality.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.ascii')">
                    <el-select v-model="entry.settings.ascii" style="width:100%" @change="emit">
                      <el-option :label="t('protoCenter.finalmask.preferAscii')" value="prefer_ascii" />
                      <el-option :label="t('protoCenter.finalmask.preferEntropy')" value="prefer_entropy" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.customTableMode')">
                    <el-select v-model="entry.settings._tableMode" style="width:100%" @change="onSudokuTableModeChange(entry)">
                      <el-option :label="t('protoCenter.finalmask.singleTable')" value="single" />
                      <el-option :label="t('protoCenter.finalmask.multipleTables')" value="multiple" />
                    </el-select>
                  </el-form-item>
                  <el-form-item v-if="entry.settings._tableMode !== 'multiple'" :label="t('protoCenter.finalmask.customTable')">
                    <div style="display:flex;gap:8px;width:100%">
                      <el-input v-model="entry.settings.customTable" @change="emit" />
                      <el-button size="small" @click="randomSudokuTable(entry)">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item v-else :label="t('protoCenter.finalmask.customTables')">
                    <div style="display:flex;gap:8px;width:100%">
                      <el-input v-model="entry.settings._customTablesStr" type="textarea" :rows="2" :placeholder="t('protoCenter.finalmask.customTablesHint')" @change="emit" />
                      <el-button size="small" @click="randomSudokuTables(entry)">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.paddingMin')">
                    <div style="display:flex;gap:8px;align-items:center">
                      <el-input-number v-model="entry.settings.paddingMin" :min="0" :max="entry.settings.paddingMax" @change="emit" />
                      <el-button size="small" @click="randomSudokuPadding(entry, 'min')">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.paddingMax')">
                    <div style="display:flex;gap:8px;align-items:center">
                      <el-input-number v-model="entry.settings.paddingMax" :min="entry.settings.paddingMin" :max="100" @change="emit" />
                      <el-button size="small" @click="randomSudokuPadding(entry, 'max')">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                </el-form>
              </template>
              <!-- header-custom (TCP) -->
              <template v-if="entry.type === 'header-custom'">
                <div v-for="(group, gKey) in {clients:t('protoCenter.finalmask.clients'), servers:t('protoCenter.finalmask.servers'), errors:t('protoCenter.finalmask.errors')}" :key="gKey">
                  <div style="display:flex;align-items:center;gap:8px;margin:8px 0 4px">
                    <span style="font-weight:500;font-size:13px">{{ group }}</span>
                    <el-button size="small" text @click="(entry.settings[gKey] = entry.settings[gKey] || []).push([newClientServerItem()]);emit()">{{ t('protoCenter.finalmask.addGroup') }}</el-button>
                  </div>
                  <div v-for="(grp, gi) in (entry.settings[gKey] || [])" :key="gi" style="border:1px dashed #dcdfe6;border-radius:4px;padding:8px;margin-bottom:6px;margin-left:12px">
                    <div style="display:flex;align-items:center;gap:8px;margin-bottom:4px">
                      <span style="font-size:12px;color:#909399">{{ t('protoCenter.finalmask.groupNum') }} {{ gi+1 }}</span>
                      <el-button size="small" text type="danger" @click="entry.settings[gKey].splice(gi,1);emit()">X</el-button>
                      <el-button size="small" text @click="grp.push(newClientServerItem());emit()">{{ t('protoCenter.finalmask.addItem') }}</el-button>
                    </div>
                    <div v-for="(item, ii) in grp" :key="ii" style="display:flex;gap:6px;margin-bottom:4px;align-items:center;flex-wrap:wrap">
                      <span style="font-size:12px">delay</span>
                      <el-input-number v-model="item.delay" :min="0" size="small" style="width:90px" @change="emit" />
                      <span style="font-size:12px">rand</span>
                      <el-input-number v-model="item.rand" :min="0" size="small" style="width:90px" @change="onRandChange(item)" />
                      <span style="font-size:12px">randRange</span>
                      <el-input v-model="item.randRange" size="small" placeholder="0-255" style="width:80px" @change="emit" />
                      <span style="font-size:12px">type</span>
                      <el-select v-model="item.type" size="small" style="width:90px" @change="onPacketTypeChange(item)">
                        <el-option label="array" value="array" /><el-option label="str" value="str" /><el-option label="hex" value="hex" /><el-option label="base64" value="base64" />
                      </el-select>
                      <span style="font-size:12px">packet</span>
                      <el-input v-model="item._packetStr" size="small" :placeholder="item.rand ? t('xray.randEnabled') : t('xray.commaSeparatedData')" :disabled="!!item.rand" style="flex:1;min-width:140px" @change="onPacketChange(item)" />
                      <el-button size="small" :disabled="!!item.rand" @click="generatePacket(item)">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                      <el-button size="small" type="danger" text @click="grp.splice(ii,1);emit()">X</el-button>
                    </div>
                  </div>
                </div>
              </template>
            </div>
            <el-button size="small" @click="rf.finalmask.tcp.push({type:'',settings:{},_json:''})">{{ t('protoCenter.finalmask.addTcpMask') }}</el-button>

            <!-- UDP Mask -->
            <el-divider content-position="left">{{ t('protoCenter.finalmask.udpMask') }}</el-divider>
            <div class="hint" style="margin-bottom:8px">{{ t('protoCenter.finalmask.udpMaskHint') }}</div>
            <div v-for="(entry, i) in rf.finalmask.udp" :key="'udp-'+i" style="border:1px solid #e4e7ed;border-radius:6px;padding:12px;margin-bottom:12px">
              <div style="display:flex;gap:8px;align-items:center;margin-bottom:8px">
                <el-select v-model="entry.type" style="flex:1" @change="onMaskTypeChange(entry, 'udp')">
                  <el-option label="(none)" value="" />
                  <el-option label="header-custom" value="header-custom" />
                  <el-option label="mkcp-legacy" value="mkcp-legacy" />
                  <el-option label="noise" value="noise" />
                  <el-option label="salamander" value="salamander" />
                  <el-option label="sudoku" value="sudoku" />
                  <el-option label="xdns" value="xdns" />
                  <el-option label="xicmp" value="xicmp" />
                  <el-option label="realm" value="realm" />
                </el-select>
                <el-button size="small" type="danger" text @click="rf.finalmask.udp.splice(i,1)">X</el-button>
              </div>
              <!-- header-custom (UDP) -->
              <template v-if="entry.type === 'header-custom'">
                <div v-for="(group, gKey) in {client:t('protoCenter.finalmask.client'), server:t('protoCenter.finalmask.server')}" :key="gKey">
                  <div style="display:flex;align-items:center;gap:8px;margin:8px 0 4px">
                    <span style="font-weight:500;font-size:13px">{{ group }}</span>
                    <el-button size="small" text @click="(entry.settings[gKey] = entry.settings[gKey] || []).push(newUdpClientServerItem());emit()">{{ t('protoCenter.finalmask.addItem') }}</el-button>
                  </div>
                  <div v-for="(item, ii) in (entry.settings[gKey] || [])" :key="ii" style="display:flex;gap:6px;margin-bottom:4px;margin-left:12px;align-items:center;flex-wrap:wrap">
                    <span style="font-size:12px">rand</span>
                    <el-input-number v-model="item.rand" :min="0" size="small" style="width:90px" @change="onRandChange(item)" />
                    <span style="font-size:12px">randRange</span>
                    <el-input v-model="item.randRange" size="small" placeholder="0-255" style="width:80px" @change="emit" />
                    <span style="font-size:12px">type</span>
                    <el-select v-model="item.type" size="small" style="width:90px" @change="onPacketTypeChange(item)">
                      <el-option label="array" value="array" /><el-option label="str" value="str" /><el-option label="hex" value="hex" /><el-option label="base64" value="base64" />
                    </el-select>
                    <span style="font-size:12px">packet</span>
                    <el-input v-model="item._packetStr" size="small" :placeholder="item.rand ? t('xray.randEnabled') : t('xray.commaSeparatedData')" :disabled="!!item.rand" style="flex:1;min-width:140px" @change="onPacketChange(item)" />
                    <el-button size="small" :disabled="!!item.rand" @click="generatePacket(item)">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                    <el-button size="small" type="danger" text @click="entry.settings[gKey].splice(ii,1);emit()">X</el-button>
                  </div>
                </div>
              </template>
              <!-- mkcp-legacy -->
              <template v-if="entry.type === 'mkcp-legacy'">
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.header')">
                    <el-select v-model="entry.settings.header" style="width:100%" clearable @change="onMkcpHeaderChange(entry)">
                      <el-option :label="t('protoCenter.finalmask.headerDefault')" value="" />
                      <el-option label="dns" value="dns" />
                      <el-option label="dtls" value="dtls" />
                      <el-option label="srtp" value="srtp" />
                      <el-option label="utp" value="utp" />
                      <el-option label="wechat" value="wechat" />
                      <el-option label="wireguard" value="wireguard" />
                    </el-select>
                  </el-form-item>
                  <!-- AES-128-GCM: show key input with generate button -->
                  <el-form-item v-if="!entry.settings.header" :label="t('protoCenter.finalmask.value')">
                    <div style="display:flex;gap:8px;width:100%">
                      <el-input v-model="entry.settings.value" :placeholder="t('xrayIn.aes128GcmKey')" @change="emit" />
                      <el-button size="small" @click="entry.settings.value = genAES128Key(); emit()">Generate</el-button>
                    </div>
                    <div class="hint">AES-128-GCM key, empty = default xor obfuscation</div>
                  </el-form-item>
                  <!-- dns: show domain input -->
                  <el-form-item v-if="entry.settings.header === 'dns'" :label="t('protoCenter.finalmask.value')">
                    <el-input v-model="entry.settings.value" placeholder="www.baidu.com" @change="emit" />
                    <div class="hint">{{ t('protoCenter.finalmask.valueHint') }}</div>
                  </el-form-item>
                </el-form>
              </template>
              <!-- noise -->
              <template v-if="entry.type === 'noise'">
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.reset')">
                    <el-input v-model="entry.settings.reset" placeholder="30-60" @change="emit" />
                    <div class="hint">{{ t('protoCenter.finalmask.resetHint') }}</div>
                  </el-form-item>
                </el-form>
                <div v-for="(n, ni) in entry.settings._noise" :key="ni" style="border:1px dashed #dcdfe6;border-radius:4px;padding:8px;margin-bottom:6px;margin-left:12px">
                  <div style="display:flex;gap:6px;margin-bottom:4px;align-items:center">
                    <span style="font-size:12px;color:#909399">{{ t('protoCenter.finalmask.noiseNum') }} {{ ni+1 }}</span>
                    <el-button size="small" type="danger" text @click="entry.settings._noise.splice(ni,1);emit()">X</el-button>
                  </div>
                  <div style="display:flex;gap:6px;align-items:center">
                    <el-select v-model="n.type" size="small" style="width:80px" @change="onPacketTypeChange(n)">
                      <el-option label="array" value="array" /><el-option label="str" value="str" /><el-option label="hex" value="hex" /><el-option label="base64" value="base64" />
                    </el-select>
                    <el-input v-model="n.rand" size="small" placeholder="rand (1-8192)" style="flex:1" @change="onRandChange(n)" />
                    <el-input v-model="n.randRange" size="small" placeholder="0-255" style="width:80px" @change="emit" />
                    <el-input v-model="n.delay" size="small" placeholder="delay (10-20)" style="width:100px" @change="emit" />
                  </div>
                  <div style="margin-top:4px">
                    <el-input v-model="n._packetStr" size="small" :placeholder="n.rand ? t('protoCenter.finalmask.randSet') : t('protoCenter.finalmask.packetHint')" :disabled="!!n.rand" @change="onPacketChange(n)" />
                    <el-button size="small" :disabled="!!n.rand" @click="generatePacket(n)">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                  </div>
                </div>
                <el-button size="small" style="margin-left:12px" @click="entry.settings._noise.push({type:'array',rand:'1-8192',randRange:'0-255',delay:'10-20',_packetStr:''})">{{ t('protoCenter.finalmask.addNoise') }}</el-button>
              </template>
              <!-- salamander -->
              <template v-if="entry.type === 'salamander'">
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.password')">
                    <div style="display:flex;gap:8px;width:100%">
                      <el-input v-model="entry.settings.password" style="flex:1" @change="emit" />
                      <el-button size="small" @click="entry.settings.password = genPassword(); emit()">{{ t('protoCenter.reality.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.geckoMode')">
                    <el-switch v-model="entry.settings._gecko" @change="onGeckoToggle(entry)" />
                    <div class="hint">{{ t('protoCenter.finalmask.geckoModeHint') }}</div>
                  </el-form-item>
                  <el-form-item v-if="entry.settings._gecko" :label="t('protoCenter.finalmask.packetSize')">
                    <div style="display:flex;gap:8px;align-items:center">
                      <el-input-number v-model="entry.settings._geckoMin" :min="1" :max="1200" size="small" style="width:100px" @change="onGeckoSizeChange(entry)" />
                      <span>-</span>
                      <el-input-number v-model="entry.settings._geckoMax" :min="1" :max="1200" size="small" style="width:100px" @change="onGeckoSizeChange(entry)" />
                      <el-button size="small" text @click="onGeckoSizeRandom(entry)">↻</el-button>
                    </div>
                    <div class="hint">{{ t('protoCenter.finalmask.packetSizeHint') }}</div>
                  </el-form-item>
                </el-form>
              </template>
              <!-- sudoku -->
              <template v-if="entry.type === 'sudoku'">
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.password')">
                    <div style="display:flex;gap:8px;width:100%">
                      <el-input v-model="entry.settings.password" style="flex:1" @change="emit" />
                      <el-button size="small" @click="entry.settings.password = genPassword(); emit()">{{ t('protoCenter.reality.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.ascii')">
                    <el-select v-model="entry.settings.ascii" style="width:100%" @change="emit">
                      <el-option :label="t('protoCenter.finalmask.preferAscii')" value="prefer_ascii" />
                      <el-option :label="t('protoCenter.finalmask.preferEntropy')" value="prefer_entropy" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.customTableMode')">
                    <el-select v-model="entry.settings._tableMode" style="width:100%" @change="onSudokuTableModeChange(entry)">
                      <el-option :label="t('protoCenter.finalmask.singleTable')" value="single" />
                      <el-option :label="t('protoCenter.finalmask.multipleTables')" value="multiple" />
                    </el-select>
                  </el-form-item>
                  <el-form-item v-if="entry.settings._tableMode !== 'multiple'" :label="t('protoCenter.finalmask.customTable')">
                    <div style="display:flex;gap:8px;width:100%">
                      <el-input v-model="entry.settings.customTable" @change="emit" />
                      <el-button size="small" @click="randomSudokuTable(entry)">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item v-else :label="t('protoCenter.finalmask.customTables')">
                    <div style="display:flex;gap:8px;width:100%">
                      <el-input v-model="entry.settings._customTablesStr" type="textarea" :rows="2" :placeholder="t('protoCenter.finalmask.customTablesHint')" @change="emit" />
                      <el-button size="small" @click="randomSudokuTables(entry)">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.paddingMin')">
                    <div style="display:flex;gap:8px;align-items:center">
                      <el-input-number v-model="entry.settings.paddingMin" :min="0" :max="entry.settings.paddingMax" @change="emit" />
                      <el-button size="small" @click="randomSudokuPadding(entry, 'min')">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.paddingMax')">
                    <div style="display:flex;gap:8px;align-items:center">
                      <el-input-number v-model="entry.settings.paddingMax" :min="entry.settings.paddingMin" :max="100" @change="emit" />
                      <el-button size="small" @click="randomSudokuPadding(entry, 'max')">{{ t('protoCenter.finalmask.randomGenerate') }}</el-button>
                    </div>
                  </el-form-item>
                </el-form>
              </template>
              <!-- xdns -->
              <template v-if="entry.type === 'xdns'">
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.domains')">
                    <el-input v-model="entry.settings._domainsStr" type="textarea" :rows="2" placeholder="t.example.com&#10;domain:method (txt/a/aaaa)" @change="emit" />
                    <div class="hint">{{ t('protoCenter.finalmask.domainsHint') }}</div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.resolvers')">
                    <el-input v-model="entry.settings._resolversStr" type="textarea" :rows="2" placeholder="t.example.com+udp://8.8.8.8:53" @change="emit" />
                    <div class="hint">{{ t('protoCenter.finalmask.resolversHint') }}</div>
                  </el-form-item>
                </el-form>
              </template>
              <!-- xicmp -->
              <template v-if="entry.type === 'xicmp'">
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.dgram')">
                    <el-switch v-model="entry.settings.dgram" @change="emit" />
                    <div class="hint">{{ t('protoCenter.finalmask.dgramHint') }}</div>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.ips')">
                    <el-input v-model="entry.settings._ipsStr" type="textarea" :rows="2" placeholder="IP/CIDR" @change="emit" />
                  </el-form-item>
                </el-form>
              </template>
              <!-- realm -->
              <template v-if="entry.type === 'realm'">
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.realmUrl')">
                    <el-input v-model="entry.settings.url" :placeholder="t('protoCenter.finalmask.realmUrlHint')" @change="emit" />
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.stunServers')">
                    <el-input v-model="entry.settings._stunServersStr" type="textarea" :rows="2" placeholder="stun.nextcloud.com:3478" @change="emit" />
                  </el-form-item>
                </el-form>
                <el-divider content-position="left" style="margin:8px 0">{{ t('protoCenter.finalmask.realmTls') }}</el-divider>
                <el-form label-width="140px" label-position="left" size="small">
                  <el-form-item :label="t('protoCenter.finalmask.serverName')">
                    <el-input v-model="entry.settings._tlsServerName" @change="emit" />
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.alpn')">
                    <el-select v-model="entry.settings._tlsAlpn" style="width:100%" multiple clearable @change="emit">
                      <el-option label="h3" value="h3" /><el-option label="h2" value="h2" /><el-option label="http/1.1" value="http/1.1" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.fingerprint')">
                    <el-select v-model="entry.settings._tlsFingerprint" style="width:100%" clearable @change="emit">
                      <el-option label="chrome" value="chrome" /><el-option label="firefox" value="firefox" />
                      <el-option label="safari" value="safari" /><el-option label="random" value="random" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('protoCenter.finalmask.allowInsecure')">
                    <el-switch v-model="entry.settings._tlsAllowInsecure" @change="emit" />
                  </el-form-item>
                </el-form>
              </template>
            </div>
            <el-button size="small" @click="rf.finalmask.udp.push({type:'',settings:{},_json:''})">{{ t('protoCenter.finalmask.addUdpMask') }}</el-button>

            <!-- QUIC Params -->
            <el-divider content-position="left">{{ t('protoCenter.finalmask.quicParams') }}</el-divider>
            <el-form label-width="180px" label-position="left">
              <el-form-item :label="t('protoCenter.finalmask.congestion')">
                <el-select v-model="rf.finalmask.quicParams.congestion" style="width:100%" clearable @change="onCongestionChange">
                  <el-option label="reno" value="reno" /><el-option label="bbr" value="bbr" />
                  <el-option label="brutal" value="brutal" /><el-option label="force-brutal" value="force-brutal" />
                </el-select>
              </el-form-item>
              <el-form-item v-if="rf.finalmask.quicParams.congestion === 'bbr'" :label="t('protoCenter.finalmask.bbrProfile')">
                <el-select v-model="rf.finalmask.quicParams.bbrProfile" style="width:100%" clearable @change="emit">
                  <el-option label="conservative" value="conservative" /><el-option label="standard" value="standard" /><el-option label="aggressive" value="aggressive" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.debug')">
                <el-switch v-model="rf.finalmask.quicParams.debug" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.brutalUp')">
                <el-input v-model="rf.finalmask.quicParams.brutalUp" placeholder="200 mbps" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.brutalDown')">
                <el-input v-model="rf.finalmask.quicParams.brutalDown" placeholder="200 mbps" @change="emit" />
              </el-form-item>
              <!-- UDP Hop -->
              <el-form-item :label="t('protoCenter.finalmask.udpHop')">
                <el-switch v-model="rf.finalmask.quicParams._showUdpHop" @change="onQuicUdpHopToggle" />
              </el-form-item>
              <template v-if="rf.finalmask.quicParams._showUdpHop">
                <el-form-item :label="t('protoCenter.finalmask.hopPorts')">
                  <el-input v-model="rf.finalmask.quicParams.udpHop.ports" :placeholder="t('protoCenter.finalmask.hopPortsHint')" @change="emit" />
                </el-form-item>
                <el-form-item :label="t('protoCenter.finalmask.hopInterval')">
                  <el-input v-model="rf.finalmask.quicParams.udpHop.interval" :placeholder="t('protoCenter.finalmask.hopIntervalHint')" @change="emit" />
                </el-form-item>
              </template>
              <el-form-item :label="t('protoCenter.finalmask.maxIdleTimeout')">
                <el-input-number v-model="rf.finalmask.quicParams.maxIdleTimeout" :min="4" :max="120" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.keepAlivePeriod')">
                <el-input-number v-model="rf.finalmask.quicParams.keepAlivePeriod" :min="2" :max="60" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.disablePathMTU')">
                <el-switch v-model="rf.finalmask.quicParams.disablePathMTUDiscovery" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.maxIncomingStreams')">
                <el-input-number v-model="rf.finalmask.quicParams.maxIncomingStreams" :min="8" @change="emit" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.initStreamWindow')">
                <el-input-number v-model="rf.finalmask.quicParams.initStreamReceiveWindow" :min="16384" @change="emit" />
                <div class="hint">{{ t('protoCenter.finalmask.initStreamWindowHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.maxStreamWindow')">
                <el-input-number v-model="rf.finalmask.quicParams.maxStreamReceiveWindow" :min="16384" @change="emit" />
                <div class="hint">{{ t('protoCenter.finalmask.maxStreamWindowHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.initConnWindow')">
                <el-input-number v-model="rf.finalmask.quicParams.initConnectionReceiveWindow" :min="16384" @change="emit" />
                <div class="hint">{{ t('protoCenter.finalmask.initConnWindowHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('protoCenter.finalmask.maxConnWindow')">
                <el-input-number v-model="rf.finalmask.quicParams.maxConnectionReceiveWindow" :min="16384" @change="emit" />
                <div class="hint">{{ t('protoCenter.finalmask.maxConnWindowHint') }}</div>
              </el-form-item>
            </el-form>
          </template>
        </el-tab-pane>

        <!-- Fallback Tab (only for vless, trojan) -->
<el-tab-pane v-if="['vless','trojan'].includes(rf.protocol)" :label="t('protoCenter.fallback.title')" name="fallback">
          <XrayInboundFallback :rf="rf" />
        </el-tab-pane>
      </el-tabs>

      <template #footer>
        <div style="display:flex;justify-content:space-between;align-items:center;width:100%">
          <el-form-item :label="t('common.enabled')" label-width="auto" style="margin-bottom:0">
            <el-switch v-model="rf._enabled" />
          </el-form-item>
          <div>
            <el-button @click="dlg=false">{{ t('common.cancel') }}</el-button>
            <el-button type="primary" @click="saveInbound">{{ t('common.save') }}</el-button>
          </div>
        </div>
      </template>
    </el-dialog>

    <!-- Target Management Dialog -->
    <el-dialog v-model="showTargetMgr" :title="t('protoCenter.reality.manageTitle')" width="600px" top="10vh">
      <div style="margin-bottom:8px;font-size:12px;color:#909399">
        {{ t('protoCenter.reality.manageDesc') }}
      </div>
      <div style="margin-bottom:12px;display:flex;gap:8px;flex-wrap:wrap">
        <el-input v-model="newTarget.target" placeholder="host:port" style="flex:2" />
        <el-input v-model="newTarget.sni" :placeholder="t('service.serverName')" style="flex:1" />
        <el-select v-model="newTarget.type" style="width:90px">
          <el-option label="TCP" value="tcp" /><el-option label="Sock" value="sock" />
        </el-select>
        <el-button size="small" type="primary" @click="addTarget">{{ t('protoCenter.reality.addTarget') }}</el-button>
        <el-button size="small" @click="resetTargets">{{ t('protoCenter.reality.resetTargets') }}</el-button>
      </div>
      <div style="max-height:400px;overflow-y:auto">
        <div v-for="(target, i) in realityTargets" :key="i" style="display:flex;gap:8px;align-items:center;margin-bottom:6px;padding:4px 8px;border-radius:4px" :style="isSniUsed(target.sni) ? 'background:#fdf6ec' : 'background:#f0f9eb'">
          <span style="font-size:16px;cursor:default" :title="isSniUsed(target.sni) ? t('protoCenter.reality.sniInUse') : t('protoCenter.reality.sniAvailable')">
            {{ isSniUsed(target.sni) ? '★' : '☆' }}
          </span>
          <span style="flex:1;font-size:13px">{{ target.target }}</span>
          <span style="flex:1;font-size:13px;color:#909399">{{ target.sni }}</span>
          <el-tag size="small" :type="target.type === 'sock' ? 'warning' : ''">{{ target.type || 'tcp' }}</el-tag>
          <el-button size="small" type="danger" text @click="removeTarget(i)">{{ t('common.delete') }}</el-button>
        </div>
      </div>
      <el-divider style="margin:16px 0 12px" />
      <div style="font-size:13px;font-weight:600;margin-bottom:8px">{{ t('protoCenter.reality.localSniTitle') }}</div>
      <div style="display:flex;gap:8px;align-items:center">
        <el-switch v-model="localSniCfg.enabled" />
        <span style="font-size:12px">{{ t('protoCenter.reality.localSniEnabled') }}</span>
      </div>
      <div v-if="localSniCfg.enabled" style="display:flex;gap:8px;margin-top:8px;flex-wrap:wrap">
        <el-input v-model="localSniCfg.prefix" style="width:140px" placeholder="speedtest" />
        <el-button type="primary" @click="saveLocalSni">{{ t('protoCenter.reality.localSniSave') }}</el-button>
      </div>
      <div style="font-size:12px;color:#909399;margin-top:6px">{{ t('protoCenter.reality.localSniDomainHint') }}</div>
    </el-dialog>
    <TlsCertProbe ref="tlsProbeRef" />
  </div>
</template>

<script setup>
import { reactive, ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { More, MoreFilled, Edit, View, RefreshRight, Delete, Refresh, Plus, User, ArrowDown } from '@element-plus/icons-vue'
import client from '../../../api/client'
import { prefetchFreePort, takeFreePort } from './utils/freePort'
import { splitNames, snisOfInbound, collectUsedSnis as collectUsedSnisFromInbounds, findNewConflicts, mergeUsedSnis } from './utils/sniUsage'
import { PORT_HOP_PRESETS, findConflict } from './utils/portHopPresets'
import { loadLocalSniConfig, genLocalSniDomains, defaultLocalSniConfig } from './utils/localSni'
import { genRemark, genInboundTag } from './utils/nodeNaming'
import { ALPN_OPTIONS, alpnToArray, alpnToString } from './utils/alpn'
import { findCertByRef } from './utils/certbind'
import { readSalamanderGecko, formatSalamanderPacketSize, randomSalamanderPacketSize } from './utils/salamander'
import { useQueryState } from '../../../composables/useQueryState'
import { notifyXrayRuntimeApplyFailure } from '../../../utils/xrayRuntime'
import { generateQrDataUrl, isQrDataTooLargeError } from '../../../utils/qrcode'
import { useClientPagination } from '../../../composables/useClientPagination'
import PaginationBar from '../../../components/PaginationBar.vue'
import MobileCards from '../../../components/MobileCards.vue'
import TlsCertProbe from './common/TlsCertProbe.vue'
import { normalizePinnedSha256 } from './common/tlsPin'
import { useIsMobile } from '../../../composables/useIsMobile'
import XrayInboundProtoVless from './xray/protocol/XrayInboundProtoVless.vue'
import XrayInboundProtoVmess from './xray/protocol/XrayInboundProtoVmess.vue'
import XrayInboundProtoTrojan from './xray/protocol/XrayInboundProtoTrojan.vue'
import XrayInboundProtoShadowsocks from './xray/protocol/XrayInboundProtoShadowsocks.vue'
import XrayInboundProtoSocks from './xray/protocol/XrayInboundProtoSocks.vue'
import XrayInboundProtoHttp from './xray/protocol/XrayInboundProtoHttp.vue'
import XrayInboundProtoWireguard from './xray/protocol/XrayInboundProtoWireguard.vue'
import XrayInboundProtoHysteria from './xray/protocol/XrayInboundProtoHysteria.vue'
import XrayInboundProtoTun from './xray/protocol/XrayInboundProtoTun.vue'
import XrayInboundProtoTunnel from './xray/protocol/XrayInboundProtoTunnel.vue'
import XrayInboundProtoMasque from './xray/protocol/XrayInboundProtoMasque.vue'
import XrayInboundSniffing from './xray/common/XrayInboundSniffing.vue'
import XrayInboundFallback from './xray/common/XrayInboundFallback.vue'
const PROTOCOL_COMPS = {
  vless: XrayInboundProtoVless, vmess: XrayInboundProtoVmess, trojan: XrayInboundProtoTrojan,
  shadowsocks: XrayInboundProtoShadowsocks, socks: XrayInboundProtoSocks, http: XrayInboundProtoHttp,
  wireguard: XrayInboundProtoWireguard, hysteria: XrayInboundProtoHysteria, tun: XrayInboundProtoTun,
  tunnel: XrayInboundProtoTunnel, 'dokodemo-door': XrayInboundProtoTunnel,
  masque: XrayInboundProtoMasque,
}
function getProtocolComp(protocol) { return PROTOCOL_COMPS[protocol] || null }
const { t } = useI18n()
const props = defineProps({ data: Array, coreType: String, serverId: Number })
const emitFn = defineEmits(['update', 'saved'])

// Helper to build node-server-scoped API paths
const nodeBase = computed(() => `/node-servers/${props.serverId}`)

// 防火墙状态（打开编辑框时查询）：用于提示「保存时会自动放行端口」。
// 未检测到启用的防火墙时开关仍可打开，但后端是 no-op（没有过滤就不需要放行）。
const fwStatus = ref({ enabled: false, kind: 'none' })
const fwAllowHint = computed(() => {
  if (!fwStatus.value?.enabled) return t('protoCenter.inbounds.fwAllowNoFirewall')
  return t('protoCenter.inbounds.fwAllowDetected', { kind: fwStatus.value.kind })
})
async function loadFirewallStatus() {
  try {
    fwStatus.value = (await client.get(`${nodeBase.value}/firewall/status`)) || { enabled: false, kind: 'none' }
  } catch {
    fwStatus.value = { enabled: false, kind: 'none' }
  }
}
const apiBase = computed(() => `${nodeBase.value}/binaries`)

const form = ref([])

const { paged: inbPaged, page: inbPage, pageSize: inbSize, total: inbTotal } = useClientPagination(form, { pageKey: 'xbInbPage', pageSizeKey: 'xbInbSize' })
const { isMobile } = useIsMobile()
const dlg = ref(false)
const editIdx = ref(-1)
const activeTab = useQueryState('itab', 'basic')
const certList = ref([])
const realityTargets = ref([])
// 本地 Reality 自动 SNI 配置（面板 system_settings: reality.local_sni）
// enabled 时本地 Reality 目标生成 <prefix>.<域名> 固定形式，关闭则回退完全随机域名
const localSniCfg = ref(defaultLocalSniConfig())
async function loadLocalSni() { localSniCfg.value = await loadLocalSniConfig() }
async function saveLocalSni() {
  try {
    const data = await client.put('/system/reality-local-sni', { ...localSniCfg.value })
    if (data && typeof data === 'object' && !Array.isArray(data)) {
      localSniCfg.value = { enabled: data.enabled !== false, prefix: data.prefix || 'speedtest' }
    }
    ElMessage.success(t('protoCenter.reality.localSniSave') + ' ✓')
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || e?.message || 'save failed')
  }
}
// 本地代理 Reality 握手服务器（来自 caddy/nginx 代理站点）
const localRealityServers = ref([])
// 所有可用的 Reality 目标（本地 + 预设）
const allRealityTargets = computed(() => {
  const locals = localRealityServers.value.map(s => ({
    target: s.target || `127.0.0.1:${s.port}`,
    port: s.port,
    source: 'local',
    id: s.id,
  }))
  const presets = realityTargets.value.map(t => ({ ...t, source: 'preset' }))
  return [...locals, ...presets]
})
const showTargetMgr = ref(false)
const newTarget = ref({ target: '', sni: '', type: 'tcp' })
// 该节点上（xray + sing-box）已占用的 Server Names，由后端登记 ——
// 编辑器自己只能看到本核心的入站，看不到同一节点另一核心占用的域名。
const serverNameUsage = ref([])
async function loadServerNameUsage() {
  try {
    const data = await client.get(`${nodeBase.value}/used-server-names`)
    serverNameUsage.value = data?.items || (Array.isArray(data) ? data : [])
  } catch { serverNameUsage.value = [] }
}
// 「其它入站」已占用的 SNI（Map: sni -> 占用方）：内存中的其它入站 + 后端登记的跨核心占用。
// 口径：同节点内互斥、跨节点允许重复；数据源与 sing-box 编辑器共用 utils/sniUsage。
function usedByOthersMap(self) {
  const map = collectUsedSnisFromInbounds(form.value, self)
  return mergeUsedSnis(map, serverNameUsage.value, self?._id ?? self?.id ?? null)
}
// 本节点已被占用的 SNI（用于列表标记，包含自身）
const usedSnis = computed(() => mergeUsedSnis(collectUsedSnisFromInbounds(form.value, null), serverNameUsage.value, null))
// 当前编辑的入站（编辑模式），用于「排除自身」比较
const selfInbound = computed(() => (editIdx.value >= 0 ? form.value[editIdx.value] : null))
// 预设 Target 是否已被本节点「其它入站」占用（排除自身，含后端登记的跨核心占用）：
// 占用则在下拉里置灰不可选；本地 127.0.0.1 目标没有 SNI，始终可选（允许复用）。
const usedSnisByOthers = computed(() => usedByOthersMap(selfInbound.value))
function isTargetUsedByOthers(sni) {
  const sn = String(sni || '').trim().toLowerCase()
  return !!sn && usedSnisByOthers.value.has(sn)
}
// 当前填写的 SNI 里「本次新增、已被本节点其它入站占用」的（即时提示，保存时同样拦截）
const sniConflicts = computed(() => {
  if (rf.streamSettings?.security !== 'reality') return []
  const my = splitNames(rf.streamSettings?.reality?.serverNamesStr)
  if (!my.length) return []
  const self = selfInbound.value
  const others = usedByOthersMap(self)
  const old = self ? snisOfInbound(self) : []
  return findNewConflicts(my, old, others).map(s => ({ sni: s, by: others.get(s) }))
})
function isSniUsed(sni) {
  if (!sni) return false
  return usedSnis.value.has(sni.trim().toLowerCase())
}
const vlessEncAuths = ref([])
// TLS 对端证书指纹探测（pinnedPeerCertSha256 一键生成）
const tlsProbeRef = ref(null)
function openPinnedProbe(rf) {
  const tls = rf.streamSettings?.tls || {}
  tlsProbeRef.value.open({ address: tls.serverName || '', sni: tls.serverName || '' }, (result) => {
    rf.streamSettings.tls._pinnedPeerCertSha256 = result.chain.map(c => c.sha256Hex).join(',')
    emit()
  })
}
// Details dialog
const detailsDlg = ref(false)
const detailsInbound = ref(null)

const qrDlg = ref(false)
const qrLink = ref('')
// 分享数据**全部来自后端** /share-links（与订阅同源）：uri=分享链接；
// mihomo/singbox/xray=可直接粘贴的配置片段。前端不再自己生成，也不做兜底。
// 缓存按格式分开：format → { id, supported, reason, users: [{ key, label }], items: [{ key, label, text }] }
const qrCache = ref({})
const qrSnippet = ref('')
const qrUnsupported = ref(false)
// 后端给出的不支持原因（如 transport=kcp / users / protocol=xxx）
const qrUnsupportedReason = ref('')
const qrFormat = ref('uri')      // uri | mihomo | singbox | xray
const qrFormatName = computed(() => shareFormatName(qrFormat.value))
const qrCodeUrl = ref('')
// 用户列表由后端给出（后端已过滤暂停用户）：[{ key: '后端 index', label: 'email/name' }]
const qrUsers = ref([])
const qrSelectedUser = ref('')
const qrCurrentIb = ref(null)
const qrGenerating = ref(false)
let qrGenerationToken = 0
const resetDlg = ref(false)
const resetUsers = ref([])
const resetSelectedUser = ref('')
const currentResetIndex = ref(-1)

// Add User dialog
const addUserDlg = ref(false)
const addUserTag = ref('')
const addUserProtocol = ref('')
const addUserSSMethod = ref('')
const newUser = reactive({
  email: '',
  id: '',
  password: '',
  flow: ''
})
const newUserTestseed = ref([900, 500, 900, 256])

// Manage Users dialog
const manageUsersDlg = ref(false)
const manageUsersList = ref([])
const manageUsersTag = ref('')
const xrayStats = ref({ users: [], inbounds: [] })
const statsLoading = ref(false)

// Access Domain
const cfDomains = ref([])
const cfIPEntries = ref([])
const directDomains = ref([])

// Computed stats (from database only, exclude API tag)
const totalUpload = computed(() => {
  let total = 0
  for (const ib of form.value) {
    if (ib.tag === 'api') continue
    total += getTotalTraffic(ib, 'up')
  }
  return total
})
const totalDownload = computed(() => {
  let total = 0
  for (const ib of form.value) {
    if (ib.tag === 'api') continue
    total += getTotalTraffic(ib, 'down')
  }
  return total
})

// VLESS Flow can only be enabled when network is raw and security is tls/reality
const canEnableFlow = computed(() => {
  const network = rf.streamSettings?.network || 'raw'
  const security = rf.streamSettings?.security || 'none'
  return network === 'raw' && (security === 'tls' || security === 'reality')
})

// Check if any user has flow enabled
// 接入域名是否已选到可用值：
// - direct / custom 必须明确选择（direct 池是节点级的，随机会取到下拉里没有的域名）；
// - cf_domain / cf_ip 池是全局的，未指定时按设计从对应池随机取，所以始终算已选择。
const accessDomainSelected = computed(() => {
  // ⚠ rf 是 reactive，不是 ref：这里误用 rf.value 会恒为 undefined →
  // 无论选什么类型都判定"未选择"，CF 类型下面也会错误显示回退警告。
  switch (rf._accessDomainType) {
    case 'direct': return !!rf._directDomain
    case 'cf_domain':
    case 'cf_ip': return true
    case 'custom': return !!rf._customDomain
    default: return false
  }
})

// 切换访问域名类型：CF 域名/IP 默认由 CDN 终结 TLS；直连/自定义默认跟随核心。
function onAccessDomainTypeChange(t) {
  rf._accessTlsEnabled = String(t || '').startsWith('cf_')
  if (!rf._accessTlsEnabled) {
    rf._accessTlsSni = ''
    rf._accessTlsAlpn = ''
    rf._accessTlsFingerprint = ''
  }
}

const hasFlowUser = computed(() => {
  return (rf.settings?.clients || []).some(u => u.flow)
})

// Check if a specific inbound supports flow
function canEnableFlowForInbound(tag) {
  const ib = form.value.find(i => i.tag === tag)
  if (!ib) return false
  const network = ib.streamSettings?.network || 'raw'
  const security = ib.streamSettings?.security || 'none'
  return network === 'raw' && (security === 'tls' || security === 'reality')
}

// xtls-rprx-vision 只能配裸 TCP/raw：vision 直接接管 TCP 字节流，gRPC/xhttp/ws 上
// 客户端会硬失败或与服务端 flow 校验不一致（`flow mismatch`）。保存前按传输层收敛，
// 避免把非法组合写进库（后端渲染时也会再兜一层，见 CleanInboundFields）。
function isRawTransportName(t) {
  const v = String(t || '').toLowerCase()
  return v === '' || v === 'tcp' || v === 'raw'
}
function stripIncompatibleVisionFlow(ib) {
  if (!ib || ib.protocol !== 'vless') return false
  const ss = ib.streamSettings || {}
  const net = ss.network || ss.method || ''
  if (isRawTransportName(net)) return false
  let changed = false
  const clients = xrayUsersOf(ib)
  for (const u of clients) {
    if (u.flow) { u.flow = ''; changed = true }
  }
  if (ib.settings && ib.settings.flow) { delete ib.settings.flow; changed = true }
  return changed
}

function getProtocolTagType(protocol) {
  const types = { vless: '', vmess: 'success', trojan: 'warning', shadowsocks: 'info', socks: 'danger', http: 'danger', wireguard: 'success', hysteria: 'warning' }
  return types[protocol] || ''
}

async function fetchXrayStats() {
  try {
    statsLoading.value = true
    const data = await client.get(`${nodeBase.value}/xray/stats`)
    if (data) {
      xrayStats.value = data
    }
  } catch (e) {
    console.error('Failed to fetch xray stats:', e)
  } finally {
    statsLoading.value = false
  }
}

async function resetAllTraffic() {
  try {
    await ElMessageBox.confirm('Are you sure you want to reset all traffic stats?', 'Confirm', { type: 'warning' })
    // 1. Reset database traffic (_usedUp/_usedDown) for all inbounds on this server
    try {
      await client.post(`${nodeBase.value}/inbound-configs/reset-all-traffic`)
    } catch (e) {
      console.error('Failed to reset database traffic:', e)
    }
    // 2. Reset xray runtime stats counters
    const users = xrayStats.value.users || []
    for (const u of users) {
      try {
        await client.post(`${nodeBase.value}/xray/stats/reset/${u.email}`)
      } catch {}
    }
    // 3. Reload inbounds from database to reflect reset
    await loadInbounds()
    // 4. Refresh xray live stats
    await fetchXrayStats()
    ElMessage.success('All traffic stats reset')
  } catch {}
}

// xray 的用户容器因协议而异：vless/vmess/trojan 用 settings.clients，
// 部分历史模板用 settings.users，http/socks 的单账号在 settings.accounts。
// 统一入口，避免列表把「有账号」的 http/socks 显示成 0 用户 / undefined。
function xrayUsersOf(ib) {
  const st = ib && ib.settings
  if (!st) return []
  if (Array.isArray(st.clients)) return st.clients
  if (Array.isArray(st.users)) return st.users
  if (Array.isArray(st.accounts)) return st.accounts
  return []
}

function getTotalTraffic(ib, direction) {
  // Only use database traffic (synced periodically from xray)
  const users = xrayUsersOf(ib)
  return users.reduce((sum, u) => sum + (direction === 'up' ? (u._usedUp || 0) : (u._usedDown || 0)), 0)
}

function getFirstUserExpiry(ib) {
  const users = xrayUsersOf(ib)
  if (!users.length) return '-'
  const expiry = users[0]._expiry
  if (!expiry) return t('common.unlimited')
  const date = new Date(expiry)
  if (isNaN(date.getTime())) return expiry
  return date.toLocaleDateString()
}

function isExpired(ib) {
  const users = xrayUsersOf(ib)
  if (!users.length) return false
  const expiry = users[0]._expiry
  if (!expiry) return false
  const date = new Date(expiry)
  return !isNaN(date.getTime()) && date < new Date()
}

function getUserCount(ib) {
  return (xrayUsersOf(ib)).length
}

function getActiveUserCount(ib) {
  const users = xrayUsersOf(ib)
  return users.filter(u => {
    if (!u._expiry) return true
    return new Date(u._expiry) > new Date()
  }).length
}

function getExpiredUserCount(ib) {
  const users = xrayUsersOf(ib)
  return users.filter(u => {
    if (!u._expiry) return false
    return new Date(u._expiry) <= new Date()
  }).length
}

function getTrafficColor(ib) {
  const total = getTotalTraffic(ib, 'up') + getTotalTraffic(ib, 'down')
  if (total === 0) return 'info'
  if (total > 1073741824) return 'warning' // > 1GB
  return 'success'
}

function getExpiryColor(ib) {
  const users = xrayUsersOf(ib)
  if (!users.length) return 'purple'
  const expiry = users[0]._expiry
  if (!expiry) return 'purple'
  const date = new Date(expiry)
  if (isNaN(date.getTime())) return 'purple'
  if (date < new Date()) return 'danger'
  const daysLeft = (date - new Date()) / (1000 * 60 * 60 * 24)
  if (daysLeft < 7) return 'warning'
  return 'success'
}

function getExpiryDisplay(ib) {
  const users = xrayUsersOf(ib)
  if (!users.length) return '∞'
  const expiry = users[0]._expiry
  if (!expiry) return '∞'
  const date = new Date(expiry)
  if (isNaN(date.getTime())) return expiry
  const now = new Date()
  if (date < now) return 'Expired'
  const diff = date - now
  const days = Math.floor(diff / (1000 * 60 * 60 * 24))
  if (days > 365) return Math.floor(days / 365) + 'y'
  if (days > 30) return Math.floor(days / 30) + 'mo'
  return days + 'd'
}

function hasUsers(ib) {
  if (xrayUsersOf(ib).length > 0) return true
  // Shadowsocks single-user methods have password in settings
  if (ib.protocol === 'shadowsocks' && ib.settings?.password) return true
  return false
}

// Can share (has at least one user with credentials)
function hasShareableUsers(ib) {
  return hasUsers(ib)
}

// Can add users (protocols that support gRPC add user)
// Supported: VLESS, VMess, Trojan, Shadowsocks (multi-user only), Hysteria
function canAddUsers(ib) {
  if (['vless', 'vmess', 'trojan', 'hysteria'].includes(ib.protocol)) return true
  // Shadowsocks: only multi-user methods (2022-blake3-aes-*) support adding users
  if (ib.protocol === 'shadowsocks' && isSSMultiUser(ib.settings?.method)) return true
  return false
}

// Has user list (clients/users array with items)
function hasUserList(ib) {
  return (ib.settings?.clients?.length > 0) || (ib.settings?.users?.length > 0)
}

function getUsers(ib) {
  const list = xrayUsersOf(ib)
  if (list.length > 0) {
    // http/socks 的 accounts 用 user/pass 命名，这里映射成统一的 email/password 便于展示。
    return list.map(u => (u.user && !u.email) ? { ...u, email: u.user, password: u.pass || u.password } : u)
  }
  // Shadowsocks single-user: create virtual user from settings
  if (ib.protocol === 'shadowsocks' && ib.settings?.password) {
    return [{ email: 'default', password: ib.settings.password }]
  }
  return []
}

// 手机端卡片标题用「节点名称」（备注），没有备注时退回入站标签
function inboundCardTitle(row) {
  return row._remark || row.tag || ''
}

// 列表/卡片里的传输标签。
// http / socks / shadowsocks 这类入站根本没有传输层（streamSettings 为空）→ 返回 ''，
// 不再强行补 'raw'（以前会显示成 raw / undefined，看起来像配错了）。
// 有 streamSettings 但 network 缺失、或是历史脏值（字面量 "undefined"/"null"）→ 按裸 TCP 展示 raw。
function xrayTransportLabel(row) {
  const ss = row && row.streamSettings
  if (!ss) return ''
  const v = String(ss.network || ss.method || '').trim().toLowerCase()
  if (!v || v === 'undefined' || v === 'null') return 'raw'
  return v
}

// 详情页「传输」：http / socks / shadowsocks 等没有传输层（streamSettings 为空），
// 以前会拼出 "raw undefined" —— security 不存在时 `undefined !== 'none'` 为真。
function transportLabel(ib) {
  const ss = ib && ib.streamSettings
  if (!ss || !ss.network) return '-'
  const sec = ss.security && ss.security !== 'none' ? ss.security : ''
  return sec ? `${ss.network} ${sec}` : ss.network
}

// 手机端卡片字段（与桌面表格列一一对应；启用开关在 actions 插槽里）
const xrayInboundCardFields = computed(() => [
  { label: t('protoCenter.inbounds.tag'), text: (row) => row.tag || '-', hide: (row) => !row.tag },
  { label: t('protoCenter.inbounds.port'), text: (row) => row.port ?? '-' },
  { label: t('protoCenter.inbounds.protocol'), text: (row) => [(row.protocol || '').toUpperCase(), xrayTransportLabel(row), row.streamSettings?.security === 'tls' ? 'TLS' : '', row.streamSettings?.security === 'reality' ? 'Reality' : ''].filter(Boolean).join(', ') },
  { label: t('protoCenter.inbounds.users'), text: (row) => {
    const parts = [String(getUserCount(row))]
    if (getActiveUserCount(row) > 0) parts.push(String(getActiveUserCount(row)))
    if (getExpiredUserCount(row) > 0) parts.push(String(getExpiredUserCount(row)))
    return parts.join(' / ')
  } },
  { label: t('protoCenter.inbounds.traffic'), text: (row) => '↑ ' + formatTraffic(getTotalTraffic(row, 'up')) + ' / ↓ ' + formatTraffic(getTotalTraffic(row, 'down')) },
  { label: t('protoCenter.inbounds.expiry'), text: (row) => getExpiryDisplay(row) },
])

function realIndex(row) {
  // row may come from a paginated slice; resolve its true index in the full form list
  const key = row._id !== undefined ? '_id' : (row.tag !== undefined ? 'tag' : null)
  if (key) {
    const i = form.value.findIndex((x) => x[key] === row[key])
    if (i !== -1) return i
  }
  return form.value.indexOf(row)
}

function handleAction(cmd, row, index) {
  // ignore el-table page-local index; resolve the real global index
  const ri = realIndex(row)
  if (cmd === 'edit') {
    showEdit(ri)
  } else if (cmd === 'qrcode') {
    showQrCode(row)
  } else if (cmd === 'reset-traffic') {
    showResetTraffic(row, ri)
  } else if (cmd === 'add-user') {
    showAddUser(row)
  } else if (cmd === 'manage-users') {
    showManageUsers(row)
  } else if (cmd === 'delete') {
    rmInbound(ri)
  }
}

// ==================== Details Dialog ====================
function showDetails(ib) {
  detailsInbound.value = ib
  detailsDlg.value = true
}

function formatJson(obj) {
  try {
    const clean = { ...obj }
    // Remove internal fields
    delete clean._id
    delete clean._enabled
    delete clean._listenType
    delete clean._socketPath
    delete clean._socketPerm
    delete clean._encryptionType
    delete clean._portHopEnabled
    delete clean._portHopMode
    delete clean._portHopRange
    delete clean._portHopStart
    delete clean._portHopEnd
    delete clean._portHopInterface
    return JSON.stringify(clean, null, 2)
  } catch {
    return '{}'
  }
}

function copyToClipboard(text) {
  // Try modern API first
  if (navigator.clipboard && window.isSecureContext) {
    navigator.clipboard.writeText(text).then(() => {
      ElMessage.success('Copied!')
    }).catch(() => {
      fallbackCopy(text)
    })
  } else {
    fallbackCopy(text)
  }
}

function fallbackCopy(text) {
  const textarea = document.createElement('textarea')
  textarea.value = text
  textarea.style.position = 'fixed'
  textarea.style.left = '-9999px'
  document.body.appendChild(textarea)
  textarea.select()
  try {
    document.execCommand('copy')
    ElMessage.success('Copied!')
  } catch (err) {
    ElMessage.error('Copy failed')
  }
  document.body.removeChild(textarea)
}

function copyShareLink(ib, user) {
  void copyShareLinkAsync(ib, user)
}

// 入站的唯一标识（缓存归属用它判定）
function inboundKey(ib) {
  return ib?._id ?? ib?.id ?? null
}

// shareEntry 取「该入站」在某格式下的缓存；id 不匹配视为未缓存。
// 曾经只按 format 缓存 → 打开另一个入站的分享弹窗时 mihomo/singbox/xray 标签
// 一直显示**上一个入站**的内容（uri 因为每次都重新拉所以看不出来）。
function shareEntry(format, ib) {
  const entry = qrCache.value[format]
  if (!entry || entry.id !== inboundKey(ib)) return null
  return entry
}

// ==================== Share / QR ====================
// 链接与片段**只有一处生成**：后端 /share-links（与订阅同源）。前端以前自己也拼一套，
// 两套实现必然漂移，还得靠 email/name 做兜底匹配 —— 维护成本高，且会生成"连不上"的配置。
// 现在前端只做两件事：渲染二维码 + 展示后端给的文本。

// 分享格式 → i18n 里的显示名
const SHARE_FORMAT_I18N = {
  uri: 'shareFormatUri',
  mihomo: 'shareFormatMihomo',
  singbox: 'shareFormatSingbox',
  xray: 'shareFormatXray',
}

function shareFormatName(format) {
  return t('protoCenter.inbounds.' + (SHARE_FORMAT_I18N[format] || 'shareFormatUri'))
}

// 后端逐用户生成（与订阅同源）：uri=分享链接，其余=可直接粘贴的配置片段。
// entry.users 与 format 无关（弹窗的用户选择框直接用它）；items 的 index 指回 users。
async function loadShareLinks(ib, format = 'uri') {
  const id = inboundKey(ib)
  if (!id) return null
  const entry = { id, supported: true, reason: '', items: [], users: [] }
  try {
    const data = await client.get(`${nodeBase.value}/inbound-configs/${id}/share-links`, { params: { format } })
    // 协议/传输是否受该客户端支持（后端按订阅同一份矩阵判定）
    entry.supported = data?.supported !== false
    entry.reason = data?.reason || ''
    // 用户列表由**后端**给出（后端已过滤暂停用户），前端不再自己枚举用户
    entry.users = (data?.users || []).map(u => ({ key: String(u.index), label: String(u.label || '') }))
    entry.items = (data?.items || []).map((it, i) => ({
      key: it.index === undefined || it.index === null ? `#${i}` : String(it.index),
      label: String(it.user || ''),
      text: it.text || it.link || '',
    }))
  } catch {
    // 后端拿不到就**不再本地兜底生成**（另一套实现必然漂移）：如实报错，别装作有内容
    entry.supported = false
    entry.reason = 'request-failed'
  }
  qrCache.value = { ...qrCache.value, [format]: entry }
  return entry
}

// 取某用户在某格式下的条目：userKey = 后端 users[].index（跨格式稳定）；
// 单用户入站再取唯一一条。
function pickShareEntry(format, ib, userKey) {
  const entry = shareEntry(format, ib)
  if (!entry || !entry.items.length) return null
  const hit = entry.items.find(it => it.key === userKey)
  if (hit) return hit
  return entry.items.length === 1 ? entry.items[0] : null
}

// 表格/详情弹窗按**本地用户对象**复制链接时的匹配：后端 label 就是 email（xray）/
// name|username（sing-box），与本地用户字段同源，按 label 对上即可。
function pickShareEntryByUser(format, ib, user) {
  const entry = shareEntry(format, ib)
  if (!entry || !entry.items.length) return null
  const label = String(user?.email || user?.name || user?.username || '').trim().toLowerCase()
  const hit = label ? entry.items.find(it => it.label.toLowerCase() === label) : null
  if (hit) return hit
  return entry.items.length === 1 ? entry.items[0] : null
}

// 该用户的分享链接：**只从后端取**（与订阅同源、参数完整）
function shareUriForUser(ib, user) {
  return pickShareEntryByUser('uri', ib, user)?.text || ''
}

// 后端给的"为什么没有内容" → 展示文案。
// reason: protocol=vless / transport=kcp / plain-vless|plain-trojan / vless-encryption /
//         users（没有可用用户，含全部已暂停）/ request-failed
function shareUnsupportedMessage(entry, format) {
  const reason = entry?.reason || ''
  if (reason === 'request-failed') return t('protoCenter.inbounds.shareLoadFailed')
  if (reason === 'users') return t('protoCenter.inbounds.shareNoUsers')
  const client = shareFormatName(format)
  if (reason === 'vless-encryption') return t('protoCenter.inbounds.snippetUnsupportedVlessEncryption', { client })
  if (reason.startsWith('plain-')) {
    return t('protoCenter.inbounds.snippetUnsupportedPlain', { client, protocol: reason.slice('plain-'.length) })
  }
  const transport = reason.startsWith('transport=') ? reason.slice('transport='.length) : ''
  return transport
    ? t('protoCenter.inbounds.snippetUnsupportedTransport', { client, transport })
    : t('protoCenter.inbounds.snippetUnsupported', { client })
}

async function copyShareLinkAsync(ib, user) {
  // 惰性加载后端链接（与订阅同源）
  if (!shareEntry('uri', ib)) await loadShareLinks(ib, 'uri')
  const link = shareUriForUser(ib, user)
  if (!link) {
    ElMessage.warning(t('protoCenter.inbounds.shareNotSupported'))
    return
  }
  copyToClipboard(link)
}

// 打开分享弹窗：用户列表**完全来自后端**（后端已过滤暂停用户），
// 前端不再看本地配置自己枚举用户，也不再做标识兜底匹配。
async function showQrCode(ib) {
  qrCurrentIb.value = ib
  qrUsers.value = []
  qrSelectedUser.value = ''
  qrFormat.value = 'uri'
  qrLink.value = ''
  qrSnippet.value = ''
  qrCodeUrl.value = ''
  qrUnsupported.value = false
  qrUnsupportedReason.value = ''
  const entry = await loadShareLinks(ib, 'uri')
  if (!entry || !entry.users.length) {
    // 一条可用数据都没有：把原因说清楚（没有用户 / 全部已暂停 / 请求失败），
    // 不要静默 return（点了按钮什么都不发生，看起来像"不支持"）。
    ElMessage.warning(shareUnsupportedMessage(entry, 'uri'))
    return
  }
  qrUsers.value = entry.users
  qrSelectedUser.value = qrUsers.value[0].key
  qrDlg.value = true
  await updateQrCode()
}

function onQrUserChange() {
  void updateQrCode()
}

function onQrFormatChange() {
  void updateQrCode()
}

async function updateQrCode() {
  const ib = qrCurrentIb.value
  if (!ib) return
  const format = qrFormat.value
  // 缓存按「入站 + 格式」判定：换入站后必须重新拉，否则显示的是上一个入站的片段
  let entry = shareEntry(format, ib)
  if (!entry) entry = await loadShareLinks(ib, format)
  qrUnsupported.value = entry?.supported === false
  qrUnsupportedReason.value = entry?.reason || ''
  const item = pickShareEntry(format, ib, qrSelectedUser.value)

  if (format !== 'uri') {
    qrCodeUrl.value = ''
    qrLink.value = ''
    qrSnippet.value = item?.text || ''
    return
  }
  qrSnippet.value = ''
  qrLink.value = item?.text || ''
  qrCodeUrl.value = ''
  if (!qrLink.value) return
  const token = ++qrGenerationToken
  qrGenerating.value = true
  try {
    const dataUrl = await generateQrDataUrl(qrLink.value, { width: 250 })
    if (token !== qrGenerationToken) return
    qrCodeUrl.value = dataUrl
  } catch (error) {
    if (token !== qrGenerationToken) return
    const message = isQrDataTooLargeError(error) ? t('protoCenter.inbounds.qrDataTooLarge') : t('protoCenter.inbounds.qrGenerateFailed')
    ElMessage.error(message)
  } finally {
    if (token === qrGenerationToken) {
      qrGenerating.value = false
    }
  }
}

function copyQrLink() {
  const text = qrFormat.value === 'uri' ? qrLink.value : qrSnippet.value
  if (!text) return
  copyToClipboard(text)
}

function showResetTraffic(ib, index) {
  resetUsers.value = getUsers(ib).map(u => ({ ...u }))
  resetSelectedUser.value = resetUsers.value[0]?.email || resetUsers.value[0]?.id || ''
  currentResetIndex.value = index
  resetDlg.value = true
}

async function confirmResetTraffic() {
  if (currentResetIndex.value < 0) return
  const ib = form.value[currentResetIndex.value]
  const users = xrayUsersOf(ib)
  const user = users.find(u => (u.email || u.id) === resetSelectedUser.value)
  if (user) {
    user._usedUp = 0
    user._usedDown = 0
    // Save to API
    try {
      const configJson = buildInbound(ib)
      delete configJson._remark
      delete configJson._enabled
      delete configJson._id
      await client.put(`${nodeBase.value}/inbound-configs/${ib._id}`, {
        core_type: props.coreType || 'xray',
        remark: ib._remark || '',
        protocol: ib.protocol,
        tag: ib.tag,
        listen: effectiveListen(ib),
        port: ib.port || 0,
        enabled: ib._enabled,
        config_json: configJson,
      })
      ElMessage.success('Traffic reset successfully')
    } catch (e) {
      ElMessage.error('Failed to reset traffic')
    }
  }
  resetDlg.value = false
}

// ==================== User Management ====================

function showAddUser(ib) {
  addUserTag.value = ib.tag
  addUserProtocol.value = ib.protocol
  addUserSSMethod.value = ib.settings?.method || ''
  newUser.email = genEmail()
  newUser.id = genUUID()
  // Generate password based on protocol
  if (ib.protocol === 'trojan' || ib.protocol === 'hysteria') {
    newUser.password = genBase64Password()
  } else if (ib.protocol === 'shadowsocks') {
    newUser.password = genSSPassword(ib.settings?.method || 'aes-256-gcm')
  } else {
    newUser.password = genPassword()
  }
  newUser.flow = ''
  newUserTestseed.value = [900, 500, 900, 256]
  addUserDlg.value = true
}

async function confirmAddUser() {
  if (!newUser.email) {
    ElMessage.error('Email is required')
    return
  }

  try {
    // Add user to xray runtime via gRPC
    const apiPayload = {
      email: newUser.email
    }
    // Build payload based on protocol
    if (addUserProtocol.value === 'vless') {
      apiPayload.id = newUser.id
      if (newUser.flow) apiPayload.flow = newUser.flow
    } else if (addUserProtocol.value === 'vmess') {
      apiPayload.id = newUser.id
    } else if (addUserProtocol.value === 'trojan') {
      apiPayload.password = newUser.password
    } else if (addUserProtocol.value === 'shadowsocks') {
      apiPayload.password = newUser.password
      // Send current method from inbound config
      const ib = form.value.find(i => i.tag === addUserTag.value)
      if (ib?.settings?.method) {
        apiPayload.method = ib.settings.method
      }
    }
    await client.post(`${nodeBase.value}/xray/control/inbound/${addUserTag.value}/user`, apiPayload)

    // Also add to DB config
    const ib = form.value.find(i => i.tag === addUserTag.value)
    if (ib) {
      const users = xrayUsersOf(ib)
      const userEntry = {
        email: newUser.email,
        level: 0,
        _quota: 'unlimited',
        _expiry: null,
        _usedUp: 0,
        _usedDown: 0
      }
      // Add protocol-specific fields
      if (addUserProtocol.value === 'vless') {
        userEntry.id = newUser.id
        userEntry.flow = newUser.flow || ''
      } else if (addUserProtocol.value === 'vmess') {
        // alterId / security 是入站级习惯参数（订阅里的 aid/scy 直接取自用户条目）：
        // 新用户跟第一条「主账号」同步，避免同一入站里出现两套值。
        const mainUser = users[0] || {}
        userEntry.id = newUser.id
        userEntry.alterId = Number(mainUser.alterId) || 0
        userEntry.security = mainUser.security || 'auto'
      } else if (addUserProtocol.value === 'trojan') {
        userEntry.password = newUser.password
      } else if (addUserProtocol.value === 'shadowsocks') {
        userEntry.password = newUser.password
      } else if (addUserProtocol.value === 'hysteria') {
        userEntry.auth = newUser.password
      }
      users.push(userEntry)
      // Add testseed at settings level for VLESS with flow
      if (addUserProtocol.value === 'vless' && newUser.flow) {
        ib.settings.testseed = [...newUserTestseed.value]
      }

      // Save to DB
      const configJson = buildInbound(ib)
      delete configJson._remark
      delete configJson._enabled
      delete configJson._id
      await client.put(`${nodeBase.value}/inbound-configs/${ib._id}`, {
        core_type: props.coreType || 'xray',
        remark: ib._remark || '',
        protocol: ib.protocol,
        tag: ib.tag,
        listen: effectiveListen(ib),
        port: ib.port || 0,
        enabled: ib._enabled,
        config_json: configJson,
      })
    }

    ElMessage.success('User added successfully')
    addUserDlg.value = false
  } catch (e) {
    ElMessage.error('Failed to add user: ' + (e.message || e))
  }
}

function showManageUsers(ib) {
  manageUsersTag.value = ib.tag
  manageUsersList.value = xrayUsersOf(ib)
  manageUsersDlg.value = true
}

async function pauseUser(user) {
  // Find inbound ID from manageUsersTag
  const inbound = form.value.find(ib => ib.tag === manageUsersTag.value)
  if (!inbound || !inbound._id) {
    ElMessage.error('Inbound not found')
    return
  }
  try {
    // Step 1: Remove from xray runtime first
    try {
      await client.delete(`${nodeBase.value}/xray/control/inbound/${manageUsersTag.value}/user/${encodeURIComponent(user.email)}`)
    } catch (xrayErr) {
      console.warn('Failed to remove from xray runtime:', xrayErr)
      // Continue even if xray removal fails (user might not be in xray)
    }
    // Step 2: Update DB to mark as paused
    await client.post(`${nodeBase.value}/inbound-configs/${inbound._id}/users/${user.email}/pause`)
    user._paused = true
    ElMessage.success(`User ${user.email} paused`)
  } catch (e) {
    ElMessage.error('Failed to pause user: ' + (e.message || e))
  }
}

async function resumeUser(user) {
  // Find inbound ID from manageUsersTag
  const inbound = form.value.find(ib => ib.tag === manageUsersTag.value)
  if (!inbound || !inbound._id) {
    ElMessage.error('Inbound not found')
    return
  }
  try {
    // Step 1: Update DB to mark as active
    await client.post(`${nodeBase.value}/inbound-configs/${inbound._id}/users/${user.email}/resume`)
    // Step 2: Add back to xray runtime
    const apiPayload = { email: user.email }
    if (inbound.protocol === 'vless') {
      apiPayload.id = user.id
      if (user.flow) apiPayload.flow = user.flow
    } else if (inbound.protocol === 'vmess') {
      apiPayload.id = user.id
    } else if (inbound.protocol === 'trojan') {
      apiPayload.password = user.password
    } else if (inbound.protocol === 'shadowsocks') {
      apiPayload.password = user.password
      apiPayload.method = inbound.settings?.method || ''
    } else if (inbound.protocol === 'hysteria') {
      apiPayload.password = user.auth || user.password
    }
    await client.post(`${nodeBase.value}/xray/control/inbound/${manageUsersTag.value}/user`, apiPayload)
    user._paused = false
    ElMessage.success(`User ${user.email} resumed`)
  } catch (e) {
    ElMessage.error('Failed to resume user: ' + (e.message || e))
  }
}

async function removeUserFromXray(user) {
  try {
    // Remove from xray runtime
    await client.delete(`${nodeBase.value}/xray/control/inbound/${manageUsersTag.value}/user/${user.email}`)

    // Remove from DB config
    const ib = form.value.find(i => i.tag === manageUsersTag.value)
    if (ib) {
      const users = xrayUsersOf(ib)
      const idx = users.findIndex(u => u.email === user.email)
      if (idx >= 0) {
        users.splice(idx, 1)
        // Save to DB
        const configJson = buildInbound(ib)
        delete configJson._remark
        delete configJson._enabled
        delete configJson._id
        await client.put(`${nodeBase.value}/inbound-configs/${ib._id}`, {
          core_type: 'xray',
          remark: ib._remark || '',
          protocol: ib.protocol,
          tag: ib.tag,
          listen: effectiveListen(ib),
          port: ib.port || 0,
          enabled: ib._enabled,
          config_json: configJson,
        })
      }
    }
    // Update manageUsersList
    manageUsersList.value = manageUsersList.value.filter(u => u.email !== user.email)
    ElMessage.success(`User ${user.email} removed`)
  } catch (e) {
    ElMessage.error('Failed to remove user: ' + (e.message || e))
  }
}

async function loadTargets() {
  try {
    const data = await client.get('/system/reality-targets')
    realityTargets.value = data?.items || (Array.isArray(data) ? data : [])
  } catch {}
}

// 加载本地代理 Reality 握手服务器（来自 caddy/nginx 代理站点）
async function loadLocalRealityServers() {
  const servers = []
  // 从 caddy 获取
  try {
    const caddySites = await client.get(`${nodeBase.value}/caddy/sites`)
    if (Array.isArray(caddySites)) {
      caddySites.filter(s => s.template === 'reality').forEach(s => {
        const port = (s.domain || ':9443').replace(/^:/, '') || '9443'
        const sni = s.reality_sni || s._reality_sni || s.domain?.replace(/^:/, '') || `reality-local-${port}`
        servers.push({ id: s.id, sni, port, target: `127.0.0.1:${port}`, source: 'caddy' })
      })
    }
  } catch {}
  // 从 nginx 获取
  try {
    const nginxSites = await client.get(`${nodeBase.value}/nginx/sites`)
    if (Array.isArray(nginxSites)) {
      nginxSites.filter(s => s.template === 'reality').forEach(s => {
        // Reality 模板有两种监听：127.0.0.1:<端口> 或 unix socket。
        // Xray REALITY 的 target 用**裸路径**（/dev/shm/nginx.sock）——现网既有入站
        // 全是这个写法且实测可用；带 unix: 前缀会与既有配置不一致。
        const sock = String(s.listen_socket || '').trim().replace(/^unix:\/\//, '').replace(/^unix:/, '')
        if (sock) {
          servers.push({ id: s.id, target: sock, sni: '', source: 'nginx' })
          return
        }
        const port = parseInt(s.listen_port || s.domain || '9443') || 9443
        servers.push({ id: s.id, port, target: `127.0.0.1:${port}`, source: 'nginx' })
      })
    }
  } catch {}
  localRealityServers.value = servers
}
async function loadCFDomains() {
  try {
    // CF domains are global
    const globalData = await client.get('/share-domains')
    const global = globalData?.items || (Array.isArray(globalData) ? globalData : [])
    cfDomains.value = global.filter(d => d.type === 'cf_domain')
    // Direct domains are per-node — only show domains bound to this server
    const nodeData = await client.get(`${nodeBase.value}/share-domains`)
    const direct = nodeData?.items || (Array.isArray(nodeData) ? nodeData : [])
    directDomains.value = direct.filter(d => d.type === 'direct')
  } catch {}
}
async function loadCFIPEntries() {
  try {
    const data = await client.get('/cfip/entries')
    cfIPEntries.value = data?.items || (Array.isArray(data) ? data : [])
  } catch {}
}
function toggleCfDomainPort(port, checked) {
  if (checked) {
    if (!rf._cfDomainPorts.includes(port)) rf._cfDomainPorts.push(port)
  } else {
    rf._cfDomainPorts = rf._cfDomainPorts.filter(p => p !== port)
  }
}
function toggleCfIPPort(port, checked) {
  if (checked) {
    if (!rf._cfIPPorts.includes(port)) rf._cfIPPorts.push(port)
  } else {
    rf._cfIPPorts = rf._cfIPPorts.filter(p => p !== port)
  }
}
async function saveTargets() {
  try { await client.put('/system/reality-targets', realityTargets.value) } catch {}
}
function addTarget() {
  if (!newTarget.value.target) return
  if (!realityTargets.value.find(t => t.target === newTarget.value.target)) {
    realityTargets.value.push({ ...newTarget.value })
    saveTargets()
  }
  newTarget.value = { target: '', sni: '', type: 'tcp' }
}
function removeTarget(i) { realityTargets.value.splice(i, 1); saveTargets() }
async function resetTargets() {
  try {
    const data = await client.post('/system/reality-targets/reset')
    if (Array.isArray(data)) realityTargets.value = data
  } catch {}
}
const rf = reactive(getDefaultInbound())

// Generate a random domain name (completely random — not from preset list)
function randomDomain() {
  const syllables = ['ab','ac','ad','af','ag','al','am','an','ap','ar','as','at','av','ba','be','bi','bo','bu','ca','ce','ci','co','da','de','di','do','du','ea','ed','el','em','en','ep','er','es','et','ev','ex','fa','fe','fi','fo','fu','ga','ge','gi','go','gu','ha','he','hi','ho','hu','id','if','in','ir','is','it','ka','ke','ki','ko','la','le','li','lo','lu','ma','me','mi','mo','mu','na','ne','ni','no','nu','ob','od','of','ok','ol','om','on','op','or','os','ot','pa','pe','pi','po','pu','ra','re','ri','ro','ru','sa','se','si','so','su','ta','te','ti','to','tu','ul','um','un','up','ur','us','ut','va','ve','vi','vo','wa','we','wi','wo','xu','ya','ye','yi','yu','za','ze','zi','zo']
  const tlds = ['com','net','org','io','info','dev','app','xyz','me','cc','top','site','online']
  let domain = ''
  const len = 2 + Math.floor(Math.random() * 3)
  for (let i = 0; i < len; i++) domain += syllables[Math.floor(Math.random() * syllables.length)]
  return domain + '.' + tlds[Math.floor(Math.random() * tlds.length)]
}
// Generate N unique random domains (avoiding already-used SNIs)
function randomDomains(count, excludeSet) {
  const set = new Set()
  const ex = excludeSet || new Set()
  let attempts = 0
  while (set.size < count && attempts < count * 50) {
    attempts++
    const d = randomDomain()
    if (!ex.has(d.toLowerCase())) set.add(d)
  }
  return [...set]
}
// 优先使用后端返回的「该节点未占用」端口，避免与已有入站/端点重复（含 TCP/UDP）
function genPort() { return takeFreePort(props.serverId) }
function genId(len) { const chars = 'abcdefghijklmnopqrstuvwxyz0123456789'; let r = ''; for (let i = 0; i < len; i++) r += chars.charAt(Math.floor(Math.random() * chars.length)); return r }
function genPath() { return '/' + genId(10) }
async function genWgKeyPair() {
  try {
    const data = await client.post(`${apiBase.value}/wg-key?core_type=` + (props.coreType || 'xray'))
    rf.settings.secretKey = data.privateKey || ''
    rf._wgPublicKey = data.publicKey || ''
  } catch {
    ElMessage.error(t('protoCenter.reality.generateFailed'))
  }
}
function genUUID() { return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, function(c) { var r = Math.random()*16|0, v = c === 'x' ? r : (r&0x3|0x8); return v.toString(16) }) }
function genPassword() { const chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'; let r = ''; for (let i = 0; i < 12; i++) r += chars.charAt(Math.floor(Math.random() * chars.length)); return r }
function genBase64Password() { const bytes = new Uint8Array(32); crypto.getRandomValues(bytes); return btoa(String.fromCharCode(...bytes)) }
function genAES128Key() { const bytes = new Uint8Array(16); crypto.getRandomValues(bytes); return btoa(String.fromCharCode(...bytes)) }
function isSS2022(method) { return method && method.startsWith('2022') }
function isSSMultiUser(method) {
  // Only 2022-blake3-aes-*-gcm support multi-user
  return method === '2022-blake3-aes-256-gcm' || method === '2022-blake3-aes-128-gcm'
}
function genSSPassword(method) {
  if (isSS2022(method)) {
    // 2022-blake3 methods use base64 encoded key
    const length = method === '2022-blake3-aes-128-gcm' ? 16 : 32
    const bytes = new Uint8Array(length)
    crypto.getRandomValues(bytes)
    return btoa(String.fromCharCode(...bytes))
  }
  // Legacy methods use plain text password
  const chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'
  let r = ''
  for (let i = 0; i < 16; i++) r += chars.charAt(Math.floor(Math.random() * chars.length))
  return r
}
function onSSMethodChange(method) {
  rf.settings.password = genSSPassword(method)
  if (isSSMultiUser(method)) {
    // Switching to multi-user: add a client if empty
    if (!rf.settings.clients || rf.settings.clients.length === 0) {
      rf.settings.clients = [{ password: genBase64Password(), email: genEmail(), _quota: 'unlimited', _expiry: null, _usedUp: 0, _usedDown: 0 }]
    }
  } else {
    // Switching to single-user: clear clients
    rf.settings.clients = []
  }
  normalizeSSClientKeys(method)
}

// ssKeyBytes 返回 base64 密钥的字节数（不是合法 base64 返回 -1）。
function ssKeyBytes(v) {
  try { return atob(String(v || '')).length } catch (e) { return -1 }
}

// normalizeSSClientKeys 把已有客户端密钥长度校正到当前加密方式要求的长度。
// 2022-blake3 的密钥长度是强制的（128→16 字节 / 256→32 字节），长度不匹配时
// sing-box / mihomo 客户端会以 `bad key length` 拒载整份配置（xray 反而接受，
// 所以从服务端看不出问题）。切换加密方式时旧值本来就用不了，直接重生成。
function normalizeSSClientKeys(method) {
  if (!isSS2022(method)) return
  const want = method === '2022-blake3-aes-128-gcm' ? 16 : 32
  for (const c of (rf.settings.clients || [])) {
    if (ssKeyBytes(c.password) !== want) c.password = genSSPassword(method)
  }
}
function genEmail() { return Math.random().toString(36).substring(2, 8) + '@xray.com' }
function formatTraffic(bytes) { if (!bytes) return '0 B'; const u = ['B', 'KB', 'MB', 'GB', 'TB']; let i = 0, b = bytes; while (b >= 1024 && i < u.length - 1) { b /= 1024; i++ } return b.toFixed(1) + ' ' + u[i] }
function resetTraffic(u) { u._usedUp = 0; u._usedDown = 0 }
function getTestseed(obj) {
  if (!obj.testseed) obj.testseed = [900, 500, 900, 256]
  return obj.testseed
}
function randomSeed(obj) {
  if (!obj.testseed) obj.testseed = [900, 500, 900, 256]
  // 与 utils/xrayInboundUtils.js 同口径：[2] >= [0]，避免 Xray 长填充算出负 padding 崩溃。
  const threshold = Math.floor(Math.random() * 900) + 1
  obj.testseed = [
    threshold,
    Math.floor(Math.random() * 1000) + 1,
    threshold + Math.floor(Math.random() * (1001 - threshold)),
    Math.floor(Math.random() * 1000) + 1,
  ]
}
function resetSeed(obj) {
  obj.testseed = [900, 500, 900, 256]
}

function addUser(proto) {
  // 迁移/手写入站可能只有 password（没有 clients 数组）→ push 会抛异常，先补齐。
  if (!Array.isArray(rf.settings.clients)) rf.settings.clients = []
  // 「主账号」= 第一条用户：入站级习惯参数（flow / alterId / security）跟它同步，
  // 否则同一入站里两套值，订阅客户端参数与服务端账号不一致会连不上。
  const mainUser = rf.settings.clients[0] || {}
  if (proto === 'vless') rf.settings.clients.push({ id: genUUID(), email: genEmail(), flow: mainUser.flow || rf.settings.flow || '', level: 0, _quota: 'unlimited', _expiry: null, _usedUp: 0, _usedDown: 0 })
  else if (proto === 'vmess') rf.settings.clients.push({ id: genUUID(), email: genEmail(), alterId: Number(mainUser.alterId) || 0, security: mainUser.security || 'auto', level: 0, _quota: 'unlimited', _expiry: null, _usedUp: 0, _usedDown: 0 })
  else if (proto === 'trojan') rf.settings.clients.push({ password: genBase64Password(), email: genEmail(), level: 0, _quota: 'unlimited', _expiry: null, _usedUp: 0, _usedDown: 0 })
  else if (proto === 'hysteria') rf.settings.clients.push({ auth: genBase64Password(), email: genEmail(), level: 0, _quota: 'unlimited', _expiry: null, _usedUp: 0, _usedDown: 0 })
  else if (proto === 'shadowsocks') rf.settings.clients.push({ password: genBase64Password(), email: genEmail(), _quota: 'unlimited', _expiry: null, _usedUp: 0, _usedDown: 0 })
}

function getDefaultInbound() {
  const port = genPort()
  return {
    _remark: genRemark(), tag: genInboundTag('vless', port), protocol: 'vless',
    listen: '0.0.0.0', port: port, _enabled: true,
    _listenType: 'tcp', _socketPath: '', _socketPerm: '0666', _echPublicDomain: '', _echSniInject: false, _sniPPVersion: 'v1', _echSniAutoPP: false,
    settings: { clients: [{ id: genUUID(), email: genEmail(), flow: '', level: 0, _quota: 'unlimited', _expiry: null }], _encryptionType: '', encryption: 'none', decryption: 'none' },
    streamSettings: { network: 'raw', security: 'reality', tls: { serverName: '', _alpn: ['h2', 'http/1.1', 'h3'], minVersion: '1.2', maxVersion: '1.3', _cipherSuites: [], _curves: [], rejectUnknownSni: false, disableSystemRoot: false, useSystemCA: false, enableSessionResumption: false, masterKeyLog: '', fingerprint: 'chrome', _certMode: 'file', _certId: '', _certName: '', _certificateFile: '', _keyFile: '', _certificateContent: '', _keyContent: '', _certUsage: 'encipherment', _buildChain: false, _ocspStapling: 3600, _oneTimeLoading: false, echServerKeys: '', echConfigList: '', _echSockoptStr: '' }, reality: { target: 'www.amazon.com:443', serverNamesStr: '', privateKey: '', _password: '', shortIdsStr: '', _fingerprint: 'chrome', show: false, xver: 0, minClientVer: '', maxClientVer: '', maxTimeDiff: 0, mldsa65Seed: '', _mldsa65Verify: '', _showLimitUpload: false, limitFallbackUpload: { afterBytes: 0, bytesPerSec: 0, burstBytesPerSec: 0 }, _showLimitDownload: false, limitFallbackDownload: { afterBytes: 0, bytesPerSec: 0, burstBytesPerSec: 0 }, _autoSni: false, _autoSniProxy: false }, raw: { acceptProxyProtocol: false, headerType: 'none', request: { version: '1.1', method: 'GET', _pathsStr: '/', _headers: [] }, response: { version: '1.1', status: '200', reason: 'OK', _headers: [] } }, ws: { acceptProxyProtocol: false, path: '/?ed=2560', host: '', _headers: [], heartbeatPeriod: 0 }, kcp: { mtu: 1350, tti: 50, uplinkCapacity: 5, downlinkCapacity: 20, congestion: false, readBufferSize: 2, writeBufferSize: 2 }, grpc: { serviceName: genId(12), authority: '', settings: { multiMode: false, user_agent: '', idle_timeout: 0, health_check_timeout: 20, permit_without_stream: false, initial_windows_size: 0 } }, httpupgrade: { acceptProxyProtocol: false, path: '/?ed=2560', host: '', _headers: [] }, xhttp: { path: '/', host: '', mode: 'auto', extra: { _showMethod: false, uplinkHTTPMethod: '', noGRPCHeader: false, noSSEHeader: false, _showMaxHeader: false, serverMaxHeaderBytes: 0, _headers: [], xPaddingBytes: '100-1000', xPaddingObfsMode: false, scMaxEachPostBytes: 1000000, scMinPostsIntervalMs: 30, scMaxBufferedPosts: 30, scStreamUpServerSecs: '20-80', xmux: { maxConcurrency: '16-32', maxConnections: 0, cMaxReuseTimes: 0, hMaxRequestTimes: '600-900', hMaxReusableSecs: '1800-3000', hKeepAlivePeriod: 0 } } }, masque: { path: '/.well-known/masque/ip/{target}/{ipproto}/' }, hysteria: { version: 2, udpIdleTimeout: 60, masquerade: { type: '', dir: '', url: '', rewriteHost: false, insecure: false, content: '', _headers: [], statusCode: 0 } }, http: { _hostStr: '', path: '/' } },
    sniffing: { enabled: true, destOverride: ['http', 'tls', 'quic'], metadataOnly: false, _domainsExcludedStr: '', _ipsExcludedStr: '', routeOnly: false },
    _fallbackEnabled: false, fallbacks: [],
    sockopt: { _enabled: false, mark: 0, tcpFastOpen: false, tproxy: 'off', domainStrategy: '', interface: '', v6only: false, tcpKeepAliveIdle: 0, tcpKeepAliveInterval: 0, tcpUserTimeout: 10000, tcpcongestion: '', tcpMaxSeg: 1440, tcpWindowClamp: 600, tcpMptcp: false, acceptProxyProtocol: false, dialerProxy: '', addressPortStrategy: '', _trustedXffStr: '', _showHappyEyeballs: false, happyEyeballs: { tryDelayMs: 0, prioritizeIPv6: false, interleave: 1, maxConcurrentTry: 4 }, _showCustomSockopt: false, _customSockopt: [] },
    finalmask: { _enabled: false, tcp: [], udp: [], quicParams: { congestion: '', bbrProfile: 'standard', debug: false, brutalUp: '200 mbps', brutalDown: '200 mbps', _showUdpHop: false, udpHop: { ports: '20000-50000', interval: '5-10' }, maxIdleTimeout: 30, keepAlivePeriod: 10, disablePathMTUDiscovery: false, maxIncomingStreams: 1024, initStreamReceiveWindow: 8388608, maxStreamReceiveWindow: 8388608, initConnectionReceiveWindow: 20971520, maxConnectionReceiveWindow: 20971520 } },
    _wgAddressesStr: '', _tunGatewayStr: '', _tunDnsStr: '', _tunAutoRoutingStr: '',
    // Access Domain
    _accessDomainEnabled: false, _accessDomainType: 'direct',
    _directDomain: '', _directPortMode: 'config',
    _cfDomain: '', _cfIP: '', _customDomain: '',
    _customPortMode: 'custom',
    _accessCustomPort: 443,
    _accessTlsEnabled: false, _accessTlsSni: '', _accessTlsAlpn: '', _accessTlsFingerprint: '',
    // 外层反代挂载路径（如 /apps?ed=2560）：留空沿用入站自身路径
    _accessTlsPath: '',
    // Port Hop
    _portHopEnabled: false, _portHopMode: 'preset', _portHopRange: '10000-19999',
    _portHopStart: 20000, _portHopEnd: 50000, _portHopInterface: '',
    // 使用入站端口 / 动态端口时自动创建防火墙放行规则
    _fwAllow: false,
  }
}

function onProtocolChange() {
  const p = rf.protocol
  const port = rf.port && rf.port > 0 ? rf.port : genPort()
  rf.port = port
  rf.tag = genInboundTag(p, port)
  rf._socketPath = '/dev/shm/' + p + '.sock'
  // Reset transport when switching from hysteria
  if (p !== 'hysteria' && rf.streamSettings.network === 'hysteria') {
    rf.streamSettings.network = 'raw'
  }
  // Reset security to none when switching protocols (except hysteria which needs tls)
  if (p === 'hysteria') {
    rf.streamSettings.security = 'tls'
  } else if (p === 'vless' || p === 'trojan') {
    // Keep current security for vless/trojan
  } else {
    rf.streamSettings.security = 'none'
  }
  // 离开 Reality 时撤销「自动加入 SNI」配套的 PROXY 头（手动开的保留），避免污染非 Reality 入站。
  if (rf.streamSettings.security !== 'reality') disableAutoSniProxy()
  // Reset FinalMask when switching from hysteria
  if (p !== 'hysteria' && rf.finalmask._enabled) {
    rf.finalmask._enabled = false
    rf.finalmask.tcp = []
    rf.finalmask.udp = []
    rf.finalmask.quicParams = { congestion: '', bbrProfile: 'standard', debug: false, brutalUp: '200 mbps', brutalDown: '200 mbps', _showUdpHop: false, udpHop: { ports: '20000-50000', interval: '5-10' }, maxIdleTimeout: 30, keepAlivePeriod: 10, disablePathMTUDiscovery: false, maxIncomingStreams: 1024, initStreamReceiveWindow: 8388608, maxStreamReceiveWindow: 8388608, initConnectionReceiveWindow: 20971520, maxConnectionReceiveWindow: 20971520 }
  }
  if (p === 'vless') rf.settings = { clients: [{ id: genUUID(), email: genEmail(), flow: '', level: 0, _quota: 'unlimited', _expiry: null }], _encryptionType: '', encryption: 'none', decryption: 'none' }
  else if (p === 'vmess') rf.settings = { clients: [{ id: genUUID(), email: genEmail(), alterId: 0, security: 'auto', level: 0, _quota: 'unlimited', _expiry: null }] }
  else if (p === 'trojan') rf.settings = { clients: [{ password: genBase64Password(), email: genEmail(), level: 0, _quota: 'unlimited', _expiry: null }] }
  else if (p === 'shadowsocks') rf.settings = { method: 'aes-256-gcm', password: genSSPassword('aes-256-gcm'), network: 'tcp', clients: [{ password: genBase64Password(), email: genEmail(), _quota: 'unlimited', _expiry: null, _usedUp: 0, _usedDown: 0 }] }
  else if (p === 'socks') rf.settings = { auth: 'noauth', accounts: [], udp: false }
  else if (p === 'http') rf.settings = { accounts: [], allowTransparent: false }
  else if (p === 'wireguard') { rf.settings = { secretKey: '', peers: [{ publicKey: '', _allowedIPsStr: '0.0.0.0/0, ::/0', keepAlive: 0, comment: '' }], address: [], mtu: 1420, noKernelTun: true, workers: 0, domainStrategy: '' }; rf._wgAddressesStr = ''; rf._wgPublicKey = '' }
  else if (p === 'hysteria') {
    rf.settings = { version: 2, clients: [{ auth: genBase64Password(), email: genEmail(), level: 0, _quota: 'unlimited', _expiry: null }] }
    rf.streamSettings.network = 'hysteria'
    rf.streamSettings.security = 'tls'
    rf.streamSettings.tls._alpn = ['h3']
    // FinalMask defaults for Hysteria
    rf.finalmask._enabled = true
    rf.finalmask.quicParams.congestion = 'bbr'
    rf.finalmask.quicParams.bbrProfile = 'conservative'
    // UDP Mask salamander
    rf.finalmask.udp.push({
      type: 'salamander',
      settings: { password: genPassword(), _gecko: false, _geckoMin: 512, _geckoMax: 1200 }
    })
    // Port hopping defaults
    rf._portHopEnabled = false
    rf._portHopMode = 'preset'
    rf._portHopRange = '20000-50000'
    rf._portHopStart = 20000
    rf._portHopEnd = 50000
    rf._portHopInterface = ''
  }
  else if (p === 'masque') {
    // MASQUE（RFC 9484 CONNECT-IP）：必须 masque 传输 + TLS，默认 H3
    rf.settings = { clients: [{ email: genEmail(), pass: genBase64Password(), level: 0, _quota: 'unlimited', _expiry: null }], address: ['10.0.0.1/24'], mtu: 1280, _addressStr: '10.0.0.1/24' }
    rf.streamSettings.network = 'masque'
    rf.streamSettings.security = 'tls'
    rf.streamSettings.tls._alpn = ['h3']
  }
  else if (p === 'tun') { rf.settings = { name: 'xray0', mtu: 1500, gateway: [], dns: [], userLevel: 0, autoSystemRoutingTable: [], autoOutboundsInterface: '' }; rf._tunGatewayStr = ''; rf._tunDnsStr = ''; rf._tunAutoRoutingStr = '' }
  else if (p === 'tunnel' || p === 'dokodemo-door') { rf.settings = { allowedNetwork: 'tcp', rewriteAddress: '', rewritePort: 0, followRedirect: false, userLevel: 0, portMap: {} }; rf._portMap = []; rf.listen = '127.0.0.1'; rf.port = genPort() }
  else rf.settings = {}
}

function onListenTypeChange(val) {
  if (val === 'sock') {
    // Port 对 socket 入站是"分享/订阅端口"（后端用它生成链接，0 会被订阅跳过），
    // 所以切到 Unix Socket 时**保留原端口**，不要清 0。
    rf._savedPort = rf.port
    rf.listen = ''
    // Unix Socket 不监听 TCP 端口：不创建防火墙放行规则（旧端口规则在保存时撤销）
    rf._fwAllow = false
    if (!rf._socketPath) rf._socketPath = '/dev/shm/' + rf.protocol + '.sock'
    if (!rf._socketPerm) rf._socketPerm = '0666'
  } else {
    rf.listen = '0.0.0.0'
    rf.port = rf.port || rf._savedPort || genPort()
    rf._socketPath = ''
  }
}

// xray 25+ 传输名有新旧两套写法：tcp/raw、kcp/mkcp、ws/websocket、xhttp/splithttp。
// 统一成编辑器下拉框使用的名字，避免旧配置回显成空白。
function normalizeNetwork(v) {
  switch (String(v || '').toLowerCase()) {
    case '', 'tcp': return 'raw'
    case 'kcp': return 'mkcp'
    case 'websocket': return 'ws'
    case 'splithttp': return 'xhttp'
    default: return String(v).toLowerCase()
  }
}

function onNetworkChange() {
  // Reset incompatible security when network changes
  if (rf.streamSettings.security === 'reality' && !['raw', 'xhttp', 'grpc'].includes(rf.streamSettings.network)) {
    rf.streamSettings.security = 'none'
    // 离开 Reality 时撤销「自动加入 SNI」配套的 PROXY 头（手动开的保留）。
    disableAutoSniProxy()
  }
  emit()
}

// ==================== Port Hopping ====================
const presetPortRanges = ['10000-20000', '20000-50000', '30000-60000', '40000-50000', '40000-65000']

function onPortHopChange(enabled) {
  if (enabled) {
    rf._portHopMode = 'preset'
    rf._portHopRange = '20000-50000'
    rf._portHopStart = 20000
    rf._portHopEnd = 50000
    rf._portHopInterface = ''
    // Enable FinalMask UDP Hop
    updateUdpHopFromPortHop()
  } else {
    // Disable FinalMask UDP Hop
    rf.finalmask.quicParams._showUdpHop = false
    rf.finalmask.quicParams.udpHop = { ports: '', interval: '5-10' }
  }
  emit()
}

function onPortHopModeChange(mode) {
  if (mode === 'preset') {
    rf._portHopRange = '20000-50000'
    rf._portHopStart = 20000
    rf._portHopEnd = 50000
  } else {
    rf._portHopStart = 20000
    rf._portHopEnd = 50000
  }
  updateUdpHopFromPortHop()
  emit()
}

function onPortHopRangeChange(range) {
  const [start, end] = range.split('-').map(Number)
  rf._portHopStart = start
  rf._portHopEnd = end
  updateUdpHopFromPortHop()
  emit()
}

function onPortHopManualChange() {
  if (rf._portHopStart && rf._portHopEnd) {
    rf._portHopRange = `${rf._portHopStart}-${rf._portHopEnd}`
    updateUdpHopFromPortHop()
  }
  emit()
}

function updateUdpHopFromPortHop() {
  const portRange = rf._portHopMode === 'preset' ? rf._portHopRange : `${rf._portHopStart}-${rf._portHopEnd}`
  rf.finalmask._enabled = true
  rf.finalmask.quicParams._showUdpHop = true
  rf.finalmask.quicParams.udpHop = {
    ports: portRange,
    interval: '5-10'
  }
}

function onSecurityChange() {
  // 只有 Reality 才需要「自动加入 SNI」配套的 PROXY 头。切到别的 security 时
  // 撤销自动加上的 acceptProxyProtocol（手动开的保留），避免非 Reality 入站被保存成必须带 PROXY 头。
  if (rf.streamSettings.security === 'reality') {
    if (rf.streamSettings.reality?._autoSni) enableSockoptProxyProtocol()
    else disableAutoSniProxy()
  } else {
    disableAutoSniProxy()
  }
  emit()
}

async function generateVlessEnc() {
  const encType = rf.settings._encryptionType
  if (!encType) {
    ElMessage.warning('Please select encryption type first')
    return
  }

  try {
    const data = await client.post(`${apiBase.value}/vlessenc`)
    if (data && data.auths && data.auths.length > 0) {
      vlessEncAuths.value = data.auths
      // Find matching auth by type
      const auth = data.auths.find(a => a.id === encType)
      if (auth) {
        rf.settings.encryption = auth.encryption || ''
        rf.settings.decryption = auth.decryption || ''
        emit()
        ElMessage.success(t('protoCenter.tls.generateSuccess'))
      } else {
        ElMessage.error('No matching encryption type found')
      }
    }
  } catch (e) {
    ElMessage.error(t('protoCenter.reality.generateFailed'))
  }
}

async function onVlessEncryptionTypeChange(val) {
  if (val) {
    // Auto-generate keys when type is selected
    await generateVlessEnc()
  } else {
    // Clear keys when type is cleared
    rf.settings.encryption = 'none'
    rf.settings.decryption = 'none'
  }
  emit()
}

function onSocksAuthChange(val) {
  if (val === 'password' && (!rf.settings.accounts || !rf.settings.accounts.length)) {
    rf.settings.accounts = [{ user: genEmail().split('@')[0], pass: genPassword(), _quota: 'unlimited', _expiry: null, _usedUp: 0, _usedDown: 0 }]
  }
}

function xmuxFieldActive(val) {
  if (val === null || val === undefined) return false
  const s = String(val).trim()
  return s !== '' && s !== '0'
}
const xmuxConcurrencyActive = computed(() => xmuxFieldActive(rf.streamSettings?.xhttp?.extra?.xmux?.maxConcurrency))
const xmuxConnActive = computed(() => xmuxFieldActive(rf.streamSettings?.xhttp?.extra?.xmux?.maxConnections))

function onXmuxConcurrency() {
  const v = rf.streamSettings.xhttp.extra.xmux.maxConcurrency
  if (xmuxFieldActive(v)) {
    rf.streamSettings.xhttp.extra.xmux.maxConnections = ''
  }
  emit()
}

function onXmuxConnections() {
  const v = rf.streamSettings.xhttp.extra.xmux.maxConnections
  if (xmuxFieldActive(v)) {
    rf.streamSettings.xhttp.extra.xmux.maxConcurrency = ''
  }
  emit()
}

// 下行入口只能从本节点已管理的 xhttp 入站里选（引用式）：
// 只存 _downloadInboundId，分享/订阅时再按目标入站当前配置解析地址、端口与密钥。
function downloadCandidates(row) {
  const selfId = row?._id
  return (form.value || []).filter((ib) =>
    ib && ib._id !== selfId &&
    ib._enabled !== false &&
    ib.streamSettings?.network === 'xhttp'
  )
}

function downloadCandidateLabel(ib) {
  const sec = ib.streamSettings?.security || 'none'
  return `${ib.remark || ib.tag || ('#' + ib._id)} · ${ib.port || '-'} · ${sec}`
}

function downloadTarget(row) {
  const id = row?.streamSettings?.xhttp?.extra?._downloadInboundId
  if (!id) return null
  return (form.value || []).find((ib) => String(ib._id) === String(id)) || null
}

function downloadTargetMissing(row) {
  const id = row?.streamSettings?.xhttp?.extra?._downloadInboundId
  return !!id && !downloadTarget(row)
}

function downloadTargetSummary(row) {
  const target = downloadTarget(row)
  if (!target) return ''
  const sec = target.streamSettings?.security || 'none'
  const path = target.streamSettings?.xhttp?.path || '/'
  return `${target.remark || target.tag || ('#' + target._id)} · ${target.port || '-'} · ${sec} · ${path}`
}

function onCurvesChange() { emit() }

async function genRealityKey(rf) {
  try {
    const data = await client.post(`${apiBase.value}/x25519-key`)
    if (data && data.privateKey) {
      rf.streamSettings.reality.privateKey = data.privateKey
      rf.streamSettings.reality._password = data.password || ''
      // Also generate short IDs
      genRandomShortId(rf)
      emit()
      ElMessage.success(t('protoCenter.tls.generateSuccess'))
    }
  } catch (e) { ElMessage.error(t('protoCenter.tls.generateFailed') + ': ' + (e.message || e)) }
}

function genRandomShortId(rf) {
  const ids = [''] // first line empty
  for (let i = 0; i < 12; i++) {
    const len = Math.random() > 0.5 ? 8 : 16
    ids.push(Array.from(crypto.getRandomValues(new Uint8Array(len / 2))).map(b => b.toString(16).padStart(2, '0')).join(''))
  }
  rf.streamSettings.reality.shortIdsStr = ids.join('\n')
  emit()
}

// 本地 Reality 目标：127.0.0.1:<端口> 或 unix socket 路径
// （裸路径 /dev/shm/nginx.sock；兼容历史 unix: 前缀写法）。
function isLocalTarget(target) {
  if (!target) return false
  return target.startsWith('127.0.0.1:') || target.startsWith('/') || target.startsWith('unix:')
}

// xver>0 会让 REALITY 先给 dest/target 发 PROXY 协议头，只有本机 unix socket /
// 回环地址上的反代能解析；dest 写公网站点时服务端会把所有连接判为 invalid
// （日志只说 "target sent incorrect server hello"），所以外部站点固定 0。
const realityTargetIsLocal = computed(() => isLocalTarget(rf.streamSettings.reality.target))
const realityXver = computed({
  get: () => (realityTargetIsLocal.value ? (rf.streamSettings.reality.xver ?? 0) : 0),
  set: v => {
    rf.streamSettings.reality.xver = realityTargetIsLocal.value ? v : 0
  },
})

function onTargetChange() {
  const target = rf.streamSettings.reality.target
  if (!target) { emit(); return }

  if (isLocalTarget(target)) {
    // Local Reality server: fixed-prefix domains (speed.<domain>) when enabled,
    // otherwise fall back to completely random domains; xver=1
    const count = 2 + Math.floor(Math.random() * 3) // 2-4 domains
    const used = collectUsedSnis()
    let domains = genLocalSniDomains(count, used, localSniCfg.value, randomDomain)
    if (!domains.length) domains = randomDomains(count, used)
    rf.streamSettings.reality.serverNamesStr = domains.join('\n')
    rf.streamSettings.reality.xver = 1
    // 本地 Reality 目标默认走 443 SNI 前置：自动加入 SNI 并开启 PROXY 头。
    setAutoSniEnabled(true)
  } else {
    // Preset: use the SNI from the preset target, xver=0
    const tgt = allRealityTargets.value.find(rt => rt.target === target)
    if (tgt && tgt.sni) {
      rf.streamSettings.reality.serverNamesStr = tgt.sni
      rf.streamSettings.reality.xver = 0
    }
    // 公共预设按直连处理，默认不抢 443 上同名 SNI。
    setAutoSniEnabled(false)
  }
  emit()
}

// 自动加入 SNI 必须让 xray 接受前置代理补的 PROXY 头（xray 26.x 只认 sockopt）。
//
// 所有权（_autoSniProxy）：
//   - 本来没开、由这里置上 → 标记 owned，关闭 auto SNI 时自动关回去；
//   - 用户手动开的（owned=false）→ 只保证它是 true，关闭 auto SNI 时**不动**它。
function enableSockoptProxyProtocol() {
  const r = rf.streamSettings?.reality
  if (!rf.sockopt) rf.sockopt = { _enabled: true, acceptProxyProtocol: false }
  const manual = rf.sockopt.acceptProxyProtocol === true && !r?._autoSniProxy
  rf.sockopt._enabled = true
  rf.sockopt.acceptProxyProtocol = true
  if (r && !manual) r._autoSniProxy = true
}

// 只撤销「自动置上」的 PROXY 头；手动开启的保留。
function disableAutoSniProxy() {
  const r = rf.streamSettings?.reality
  if (!r || !r._autoSniProxy) return
  r._autoSniProxy = false
  rf.sockopt.acceptProxyProtocol = false
}

function setAutoSniEnabled(val) {
  const r = rf.streamSettings?.reality
  if (!r) return
  r._autoSni = val
  if (val) enableSockoptProxyProtocol()
  else disableAutoSniProxy()
}

function onAutoSniChange(val) {
  setAutoSniEnabled(val)
  emit()
}

// 用户手动切 acceptProxyProtocol：所有权交还用户，之后关 auto SNI 不再连带关闭。
function onProxyProtocolManualChange() {
  if (rf.streamSettings?.reality) rf.streamSettings.reality._autoSniProxy = false
  // 用户手动接管 PROXY 头后，关闭 TLS SNI 注入不再连带撤销它
  rf._echSniAutoPP = false
  emit()
}


// Collect already-used SNIs from other inbounds on this node-server
// 本节点「其它入站」占用的 SNI（Set），供随机/固定前缀域名生成避开。
// 委托共用工具 utils/sniUsage（按 id 排除自身），口径：同节点互斥、跨节点允许重复。
// 含后端登记的跨核心占用（xray 生成时也要避开 sing-box 入站已占的 SNI，反之亦然）。
function collectUsedSnis() {
  return new Set(usedByOthersMap(selfInbound.value).keys())
}

// Regenerate random domains for Server Names (local Reality only)
function refreshRandomDomains() {
  const count = 2 + Math.floor(Math.random() * 3)
  const used = collectUsedSnis()
  const existing = (rf.streamSettings.reality.serverNamesStr || '').split(/[\n,]/).map(s => s.trim()).filter(Boolean)
  // Exclude already-used SNIs from other inbounds
  existing.forEach(s => { if (!collectHasOtherInboundSni(s)) used.add(s.toLowerCase()) })
  let domains = genLocalSniDomains(count, used, localSniCfg.value, randomDomain)
  if (!domains.length) domains = randomDomains(count, used)
  rf.streamSettings.reality.serverNamesStr = domains.join('\n')
  emit()
}

function collectHasOtherInboundSni(sni) {
  const low = sni.toLowerCase()
  return form.value.some(ib => {
    if (ib === rf) return false
    if (ib.streamSettings?.security !== 'reality') return false
    return (ib.streamSettings?.reality?.serverNamesStr || '').split(/[\n,]/).map(s => s.trim().toLowerCase()).filter(Boolean).includes(low)
  })
}

const ifaceList = ref([])
// 端口跳跃预设段来自 utils/portHopPresets（与 sing-box 编辑器同一份定义）。
// 历史值不在列表里时也一并显示，避免编辑旧入站时下拉框空白。
// 本节点已用的端口段（后端按入站配置推导，含 xray + sing-box）
const portHopRules = ref([])
const portHopSuggest = ref('')
async function loadPortHopRules() {
  try {
    const data = await client.get(`${nodeBase.value}/port-hop/rules`)
    portHopRules.value = data?.items || (Array.isArray(data) ? data : [])
    portHopSuggest.value = data?.suggest || ''
  } catch { portHopRules.value = []; portHopSuggest.value = '' }
}
const portHopRangeOptions = computed(() => {
  const cur = rf._portHopRange
  const base = [...PORT_HOP_PRESETS]
  if (cur && !base.includes(cur)) base.push(cur)
  const selfId = rf._id ?? null
  const selfTarget = Number(rf.port) || 0
  // 端口段是节点级全局资源：已被其它入站占用（区间重叠且目标不同）的段标出来，
  // 免得保存时才被后端 firewall.CheckConflict 拦下。
  return base.map(v => ({ value: v, label: v, conflict: findConflict(portHopRules.value, { portRange: v, targetPort: selfTarget }, selfId) }))
})
// 本节点已用的端口段 + 空闲建议（提示行）
const portHopUsageHint = computed(() => {
  const parts = []
  const used = portHopRules.value.map(r => `${r.port_range} → ${r.target_port}`)
  if (used.length) parts.push(t('protoHint.inbounds.portHopUsed', { list: used.join(t('common.listSeparator')) }))
  if (portHopSuggest.value) parts.push(t('protoHint.inbounds.portHopFree', { list: portHopSuggest.value }))
  return parts
})
const dataDir = ref('/opt/corefusion/data') // default fallback
async function loadInterfaces() {
  try {
    const data = await client.get(`${apiBase.value}/interfaces`)
    if (Array.isArray(data)) ifaceList.value = data
  } catch { ifaceList.value = ['eth0', 'wg0', 'lo'] }
}
async function loadDataDir() {
  try {
    const data = await client.get('/system/panel-config')
    if (data && data.data_dir) dataDir.value = data.data_dir
  } catch {}
}

function onHappyEyeballsToggle(val) {
  if (val && rf.sockopt.happyEyeballs.tryDelayMs === 0) {
    rf.sockopt.happyEyeballs.tryDelayMs = 250
  }
}

function onCustomSockoptToggle(val) {
  if (val && rf.sockopt._customSockopt && !rf.sockopt._customSockopt.length) {
    rf.sockopt._customSockopt.push({ system: 'linux', network: 'tcp', type: 'str', level: '6', opt: '13', value: 'bbr' })
  }
}

async function genMldsa65(rf) {
  try {
    const data = await client.post(`${apiBase.value}/mldsa65-key`)
    if (data && data.seed) {
      rf.streamSettings.reality.mldsa65Seed = data.seed
      rf.streamSettings.reality._mldsa65Verify = data.verify || ''
      emit()
      ElMessage.success(t('protoCenter.tls.generateSuccess'))
    }
  } catch (e) { ElMessage.error(t('protoCenter.tls.generateFailed') + ': ' + (e.message || e)) }
}

function onCertModeChange(rf) {
  rf.streamSettings.tls._certId = ''
  rf.streamSettings.tls._certName = ''
  rf.streamSettings.tls._certificateFile = ''
  rf.streamSettings.tls._keyFile = ''
  rf.streamSettings.tls._certificateContent = ''
  rf.streamSettings.tls._keyContent = ''
  rf._certBind = null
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

async function onCertSelect(rf) {
  const tls = rf.streamSettings.tls
  const certId = tls._certId
  if (!certId) {
    tls._certName = ''
    rf._certBind = null
    emit()
    return
  }
  const cert = certList.value.find(c => String(c.id) === String(certId))
  if (!cert) return
  tls._certName = cert.name + ' (' + cert.domain + ')'
  // 显式记下绑定关系：证书改名/换目录后，编辑时仍能认回这一张。
  rf._certBind = { id: cert.id, name: cert.name || '', domain: cert.domain || '' }
  if (tls._certMode === 'file') {
    tls._certificateFile = cert.cert_path || cert.fullchain_path || ''
    tls._keyFile = cert.key_path || ''
    tls._certificateContent = ''
    tls._keyContent = ''
  } else {
    tls._certificateFile = ''
    tls._keyFile = ''
    // 列表接口不下发 PEM/私钥 → 内容模式必须按需取；取不到就退回文件路径模式，
    // 绝不再写入一对空内容（那会让 TLS 入站因为「证书为空」起不来）。
    try {
      const [certPem, keyPem] = await Promise.all([
        fetchCertPem(cert.id, 'cert'),
        fetchCertPem(cert.id, 'key'),
      ])
      tls._certificateContent = certPem
      tls._keyContent = keyPem
    } catch {
      tls._certMode = 'file'
      tls._certificateFile = cert.cert_path || cert.fullchain_path || ''
      tls._keyFile = cert.key_path || ''
      tls._certificateContent = ''
      tls._keyContent = ''
    }
  }
  emit()
}

// 普通 TLS 开启 SNI 注入必须让 xray 接受前置代理补的 PROXY 头，与 REALITY 的
// setAutoSniEnabled 同口径：自动置上，并记所有权——关闭注入时只撤销自己置上的，
// 用户手动开的保留（_echSniAutoPP=false）。
function enableEchSniProxyProtocol() {
  if (!rf.sockopt) rf.sockopt = { _enabled: true, acceptProxyProtocol: false }
  const manual = rf.sockopt.acceptProxyProtocol === true && !rf._echSniAutoPP
  rf.sockopt._enabled = true
  rf.sockopt.acceptProxyProtocol = true
  if (!manual) rf._echSniAutoPP = true
}

function disableEchSniAutoPP() {
  if (!rf._echSniAutoPP) return
  rf._echSniAutoPP = false
  if (rf.sockopt) rf.sockopt.acceptProxyProtocol = false
}

function onEchSniInjectChange(val) {
  // 开启注入时默认 v1（与旧行为一致），用户可显式改 v2
  if (val && !rf._sniPPVersion) rf._sniPPVersion = 'v1'
  if (val) enableEchSniProxyProtocol()
  else disableEchSniAutoPP()
  emit()
}

// UDP 承载协议（hysteria/hysteria2/tuic/wireguard）走 QUIC/UDP，443 的 TCP SNI
// 分流对它无意义：后端永不派生，前端也不展示「加入 443 SNI 分流」开关（避免误导）。
const udpBasedProtocols = ['hysteria', 'hysteria2', 'tuic', 'wireguard']

async function generateEchKeys(rf) {
  try {
    // public_name 用「ECH 公共域名」（留空=真实 SNI，旧行为）——做了内外分离时
    // 客户端外层明文 SNI 是它，真实域名才被隐藏。
    const pub = String(rf._echPublicDomain || '').trim()
    const sni = pub || rf.streamSettings.tls.serverName || 'example.com'
    const data = await client.post(`${apiBase.value}/ech-generate`, { server_name: sni })
    if (data) {
      if (data.echServerKeys) rf.streamSettings.tls.echServerKeys = data.echServerKeys
      if (data.echConfigList) rf.streamSettings.tls.echConfigList = data.echConfigList
      emit()
      ElMessage.success(t('protoCenter.tls.generateSuccess'))
    }
  } catch (e) {
    ElMessage.error(t('protoCenter.tls.generateFailed') + ': ' + (e.message || e))
  }
}

async function loadCertList() {
  try {
    const res = await client.get('/certificates', { params: { limit: 100 } })
    const items = (res && res.items) || (res && res.data && res.data.items) || (Array.isArray(res) ? res : [])
    certList.value = items
    matchCertIds()
  } catch (e) { console.error('loadCertList failed:', e) }
}

// matchCertIds 把"已保存的证书文件路径"反查回**证书中心里的那张证书**，
// 让"选择证书"下拉在**编辑时**能回显出证书名。
//
// 关联来源分两级（都对加载顺序无要求，loadCertList / loadInbounds 完成后各调一次）：
//   ① 显式绑定 `_certBind`（保存入站时随 config_json 一起落库）——证书改名/换目录
//      或者路径被手工改过，也仍然认得出是哪一张；
//   ② 历史数据没有绑定 → 按**目录别名**反查（certs/<domain>、certs/<name>、
//      以及库里的 cert_path/fullchain_path 所在目录），见 utils/certbind.js。
//
// 旧实现用 `includes` 做子串匹配：既匹配不到名称目录（certs/gg 这种，真机上
// 就是它导致编辑时下拉老空着），又会把 certs/test.tycng.com 误配到
// certs/google-test.tycng.com。现在改为目录级精确比较。
function certLabel(cert) {
  return cert.name ? cert.name + ' (' + cert.domain + ')' : cert.domain
}

// tlsRefPaths 收集入站里可能引用证书的路径（表单字段 + 原始 certificates[]）。
function tlsRefPaths(tls) {
  if (!tls) return []
  const refs = [tls._certificateFile, tls._keyFile]
  const stored = tls.certificates && tls.certificates[0]
  if (stored) refs.push(stored.certificateFile, stored.keyFile)
  return refs.filter(Boolean)
}

function matchCertIds() {
  if (!Array.isArray(form.value)) return
  form.value.forEach(ib => {
    const tls = ib.streamSettings && ib.streamSettings.tls
    if (!tls || tls._certId) return

    const bind = ib._certBind
    if (bind && bind.id) {
      const byId = certList.value.find(c => String(c.id) === String(bind.id))
      if (byId) {
        tls._certId = byId.id
        tls._certName = certLabel(byId)
        return
      }
    }

    if (!certList.value.length) return
    const found = findCertByRef(certList.value, tlsRefPaths(tls))
    if (found) {
      tls._certId = found.id
      tls._certName = certLabel(found)
    }
  })
}

function onRawHeaderChange(val) {
  if (val === 'http') {
    rf.streamSettings.raw.request = { version: '1.1', method: 'GET', _pathsStr: '/', _headers: [{ key: 'Host', value: 'www.baidu.com' }, { key: 'User-Agent', value: 'Mozilla/5.0' }] }
    rf.streamSettings.raw.response = { version: '1.1', status: '200', reason: 'OK', _headers: [{ key: 'Content-Type', value: 'application/octet-stream' }] }
  } else {
    rf.streamSettings.raw.request = { version: '1.1', method: 'GET', _pathsStr: '/', _headers: [] }
    rf.streamSettings.raw.response = { version: '1.1', status: '200', reason: 'OK', _headers: [] }
  }
}

function parseTlsSettings(tls) {
  const certs = tls.certificates || []
  const cert = certs[0] || {}
  const settingsArr = tls.settings || []
  const clientSettings = settingsArr[0] || {}
  let certMode = 'content'
  if (cert.certificateFile) certMode = 'file'
  // Strip ../../../ prefix for display
  const stripPrefix = (p) => p ? p.replace(/^(\.\.\/)+/, '') : ''
  return {
    serverName: tls.serverName || '', _alpn: tls.alpn || [],
    minVersion: tls.minVersion || '', maxVersion: tls.maxVersion || '',
    _cipherSuites: tls.cipherSuites ? tls.cipherSuites.split(':') : [], _curves: tls.curvePreferences || [],
    _echSockoptStr: tls.echSockopt ? JSON.stringify(tls.echSockopt, null, 2) : '',
    rejectUnknownSni: tls.rejectUnknownSni || false, disableSystemRoot: tls.disableSystemRoot || false, useSystemCA: tls.useSystemCA || false,
    enableSessionResumption: tls.enableSessionResumption || false, masterKeyLog: tls.masterKeyLog || '',
    // fingerprint / echConfigList / verifyPeerCertByName / pinnedPeerCertSha256 现为
    // tlsSettings 顶层字段；旧库数据可能存在 settings[0] 里（xray 从不支持，读取兜底）
    fingerprint: tls.fingerprint || clientSettings.fingerprint || '',
    _certMode: certMode, _certId: '', _certName: '',
    _certificateFile: stripPrefix(cert.certificateFile || ''), _keyFile: stripPrefix(cert.keyFile || ''),
    _certificateContent: (cert.certificate || []).join('\n'), _keyContent: (cert.key || []).join('\n'),
    _certUsage: cert.usage || 'encipherment', _buildChain: cert.buildChain || false,
    _ocspStapling: cert.ocspStapling || 3600, _oneTimeLoading: cert.oneTimeLoading || false,
    echServerKeys: tls.echServerKeys || '', echConfigList: tls.echConfigList || clientSettings.echConfigList || '',
    _verifyPeerCertByName: tls.verifyPeerCertByName || clientSettings.verifyPeerCertByName || '',
    _pinnedPeerCertSha256: tls.pinnedPeerCertSha256 || clientSettings.pinnedPeerCertSha256 || '',
  }
}

// nameLines 解析 REALITY 的 serverNames / shortIds 文本域：空行代表 xray 的 "" 条目
// （允许无 SNI / 空 shortId），不能过滤掉；只裁掉尾部的空行。
function nameLines(v) {
  const raw = String(v == null ? '' : v)
  if (raw.trim() === '') return []
  const lines = raw.split('\n').map(s => s.trim())
  while (lines.length && lines[lines.length - 1] === '') lines.pop()
  return lines
}

function parseRealitySettings(reality, autoSni = false, autoSniProxy = false) {
  const settingsArr = reality.settings || []
  const cs = settingsArr[0] || {}
  const lfu = reality.limitFallbackUpload || {}
  const lfd = reality.limitFallbackDownload || {}
  return {
    target: reality.target || 'www.amazon.com:443',
    serverNamesStr: (reality.serverNames || []).join('\n'),
    privateKey: reality.privateKey || '',
    // publicKey 有三种存法（xray-ui 导入是顶层 publicKey，面板编辑器是 settings[0].password，
    // sing-box 反推是 _realityPublicKey）。只认 settings[0].password 时，打开再保存会把
    // publicKey 抹掉 → 之后所有分享链接都缺 pbk（客户端 REALITY 直接连不上）。
    _password: cs.password || reality.publicKey || reality._realityPublicKey || reality.password || '',
    _fingerprint: cs.fingerprint || reality.fingerprint || 'chrome',
    shortIdsStr: (reality.shortIds || []).join('\n'),
    show: reality.show || false,
    // 外部站点固定 0：xver>0 会向公网 dest 发 PROXY 头，REALITY 会判全部连接 invalid。
    xver: isLocalTarget(reality.target) ? (reality.xver || 0) : 0,
    minClientVer: reality.minClientVer || '',
    maxClientVer: reality.maxClientVer || '',
    maxTimeDiff: reality.maxTimeDiff || 0,
    mldsa65Seed: reality.mldsa65Seed || '',
    _mldsa65Verify: cs.mldsa65Verify || reality.mldsa65Verify || '',
    _showLimitUpload: !!reality.limitFallbackUpload,
    limitFallbackUpload: { afterBytes: lfu.afterBytes || 0, bytesPerSec: lfu.bytesPerSec || 0, burstBytesPerSec: lfu.burstBytesPerSec || 0 },
    _showLimitDownload: !!reality.limitFallbackDownload,
    limitFallbackDownload: { afterBytes: lfd.afterBytes || 0, bytesPerSec: lfd.bytesPerSec || 0, burstBytesPerSec: lfd.burstBytesPerSec || 0 },
    // 是否把 Server Names 自动写入 Caddy/Nginx 的 443 SNI 分流（后端 _autoSni）
    _autoSni: autoSni === true,
    // acceptProxyProtocol 是否由「自动加入 SNI」置上（关闭时只撤销自己置上的）
    _autoSniProxy: autoSniProxy === true,
  }
}

function parseFinalmask(fm) {
  const defQuic = { congestion: '', bbrProfile: 'standard', debug: false, brutalUp: '200 mbps', brutalDown: '200 mbps', _showUdpHop: false, udpHop: { ports: '20000-50000', interval: '5-10' }, maxIdleTimeout: 30, keepAlivePeriod: 10, disablePathMTUDiscovery: false, maxIncomingStreams: 1024, initStreamReceiveWindow: 8388608, maxStreamReceiveWindow: 8388608, initConnectionReceiveWindow: 20971520, maxConnectionReceiveWindow: 20971520 }
  if (!fm || Object.keys(fm).length === 0) return { _enabled: false, tcp: [], udp: [], quicParams: defQuic }
  const qp = fm.quicParams || {}
  // Parse TCP entry
  const parseTcpEntry = e => {
    const s = { ...(e.settings || {}) }
    if (e.type === 'header-custom') {
      return { type: 'header-custom', settings: {
        clients: (s.clients || []).map(g => (g || []).map(i => ({ delay: i.delay || 0, rand: i.rand || 0, randRange: i.randRange || '0-255', type: i.type || 'array', _packetStr: Array.isArray(i.packet) ? i.packet.join(',') : (i.packet || '') }))),
        servers: (s.servers || []).map(g => (g || []).map(i => ({ delay: i.delay || 0, rand: i.rand || 0, randRange: i.randRange || '0-255', type: i.type || 'array', _packetStr: Array.isArray(i.packet) ? i.packet.join(',') : (i.packet || '') }))),
        errors: (s.errors || []).map(g => (g || []).map(i => ({ delay: i.delay || 0, rand: i.rand || 0, randRange: i.randRange || '0-255', type: i.type || 'array', _packetStr: Array.isArray(i.packet) ? i.packet.join(',') : (i.packet || '') }))),
      }, _json: '' }
    }
    if (e.type === 'fragment') {
      const lengths = Array.isArray(s.lengths) ? s.lengths : (s.length ? [s.length] : [])
      const delays = Array.isArray(s.delays) ? s.delays : (s.delay ? [s.delay] : [])
      s._lengthsStr = lengths.join('\n')
      s._delaysStr = delays.join('\n')
      delete s.length
      delete s.delay
    }
    if (e.type === 'sudoku') {
      s.ascii = s.ascii || 'prefer_ascii'
      s._tableMode = Array.isArray(s.customTables) && s.customTables.length ? 'multiple' : 'single'
      s._customTablesStr = (s.customTables || []).join('\n')
    }
    return { type: e.type || '', settings: s, _json: '' }
  }
  // Parse UDP entry
  const parseUdpEntry = e => {
    const s = e.settings || {}
    if (e.type === 'header-custom') {
      return { type: 'header-custom', settings: {
        client: (s.client || []).map(i => ({ rand: i.rand || 0, randRange: i.randRange || '0-255', type: i.type || 'array', _packetStr: Array.isArray(i.packet) ? i.packet.join(',') : (i.packet || '') })),
        server: (s.server || []).map(i => ({ rand: i.rand || 0, randRange: i.randRange || '0-255', type: i.type || 'array', _packetStr: Array.isArray(i.packet) ? i.packet.join(',') : (i.packet || '') })),
      }, _json: '' }
    }
    const base = { type: e.type || '', settings: { ...s }, _json: '' }
    if (e.type === 'noise') base.settings._noise = (s.noise || []).map(n => ({ type: n.type || 'array', rand: n.rand || '', randRange: n.randRange || '0-255', delay: n.delay || '', _packetStr: Array.isArray(n.packet) ? n.packet.join(',') : (n.packet || '') }))
    if (e.type === 'xdns') { base.settings._domainsStr = (s.domains || []).join('\n'); base.settings._resolversStr = (s.resolvers || []).join('\n') }
    if (e.type === 'xicmp') base.settings._ipsStr = (s.ips || []).join('\n')
    if (e.type === 'realm') {
      const tls = s.tlsConfig || {}
      base.settings._stunServersStr = (s.stunServers || []).join('\n')
      base.settings._tlsServerName = tls.serverName || ''
      base.settings._tlsAlpn = tls.alpn || []
      base.settings._tlsFingerprint = tls.fingerprint || ''
      base.settings._tlsAllowInsecure = tls.allowInsecure || false
    }
    if (e.type === 'sudoku') {
      base.settings.ascii = base.settings.ascii || 'prefer_ascii'
      base.settings._tableMode = Array.isArray(s.customTables) && s.customTables.length ? 'multiple' : 'single'
      base.settings._customTablesStr = (s.customTables || []).join('\n')
    }
    if (e.type === 'salamander') {
      const gecko = readSalamanderGecko(s)
      base.settings._gecko = gecko.enabled
      base.settings._geckoMin = gecko.min
      base.settings._geckoMax = gecko.max
      delete base.settings.gecko
    }
    return base
  }
  return {
    _enabled: true,
    tcp: (fm.tcp || []).map(parseTcpEntry),
    udp: (fm.udp || []).map(parseUdpEntry),
    quicParams: {
      congestion: qp.congestion || '', bbrProfile: qp.bbrProfile || 'standard', debug: qp.debug || false,
      brutalUp: qp.brutalUp || '200 mbps', brutalDown: qp.brutalDown || '200 mbps',
      _showUdpHop: !!qp.udpHop,
      udpHop: qp.udpHop || { ports: '20000-50000', interval: '5-10' },
      maxIdleTimeout: qp.maxIdleTimeout || 30, keepAlivePeriod: qp.keepAlivePeriod || 10,
      disablePathMTUDiscovery: qp.disablePathMTUDiscovery || false, maxIncomingStreams: qp.maxIncomingStreams || 1024,
      initStreamReceiveWindow: qp.initStreamReceiveWindow || 8388608, maxStreamReceiveWindow: qp.maxStreamReceiveWindow || 8388608,
      initConnectionReceiveWindow: qp.initConnectionReceiveWindow || 20971520, maxConnectionReceiveWindow: qp.maxConnectionReceiveWindow || 20971520,
    },
  }
}

function newClientServerItem() { const item = { delay: 0, rand: 0, randRange: '0-255', type: 'array', _packetStr: '' }; generatePacket(item, false); return item }
function newUdpClientServerItem() { const item = { rand: 0, randRange: '0-255', type: 'array', _packetStr: '' }; generatePacket(item, false); return item }
function newNoiseItem() { return { type: 'array', rand: '1-8192', randRange: '0-255', delay: '10-20', _packetStr: '' } }
// rand 与 packet 互斥
function onRandChange(item) { if (item.rand) item._packetStr = ''; emit() }
function onPacketChange(item) { if (item._packetStr) item.rand = 0; emit() }
function onPacketTypeChange(item) { item.rand = 0; generatePacket(item) }

// Generate packet content in the format selected by type. Packet and rand are mutually exclusive.
function generatePacket(item, notify = true) {
  const bytes = Array.from({ length: 8 }, () => Math.floor(Math.random() * 256))
  if (item.type === 'str') {
    item._packetStr = Array.from({ length: 8 }, () => 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789'[Math.floor(Math.random() * 62)]).join('')
  } else if (item.type === 'hex') {
    item._packetStr = bytes.map(b => b.toString(16).padStart(2, '0')).join('')
  } else if (item.type === 'base64') {
    item._packetStr = btoa(String.fromCharCode(...bytes))
  } else {
    item.type = 'array'
    item._packetStr = bytes.join(',')
  }
  item.rand = 0
  if (notify) emit()
}

function onSudokuTableModeChange(entry) {
  if (entry.settings._tableMode === 'multiple') {
    entry.settings.customTable = ''
    if (!entry.settings._customTablesStr) entry.settings._customTablesStr = `${randomSudokuPattern()}\n${randomSudokuPattern()}`
  } else {
    entry.settings._customTablesStr = ''
    if (!entry.settings.customTable) entry.settings.customTable = randomSudokuPattern()
  }
  emit()
}

function randomSudokuAscii(entry) {
  entry.settings.ascii = Math.random() < 0.5 ? 'prefer_ascii' : 'prefer_entropy'
  emit()
}

function randomSudokuPattern() {
  const chars = ['x', 'x', 'p', 'p', 'v', 'v', 'v', 'v']
  for (let i = chars.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1))
    ;[chars[i], chars[j]] = [chars[j], chars[i]]
  }
  return chars.join('')
}

function randomSudokuTable(entry) {
  entry.settings._tableMode = 'single'
  entry.settings._customTablesStr = ''
  entry.settings.customTable = randomSudokuPattern()
  emit()
}

function randomSudokuTables(entry) {
  entry.settings._tableMode = 'multiple'
  entry.settings.customTable = ''
  entry.settings._customTablesStr = `${randomSudokuPattern()}\n${randomSudokuPattern()}`
  emit()
}

function newSudokuSettings() {
  const entry = {
    password: genPassword(),
    ascii: Math.random() < 0.5 ? 'prefer_ascii' : 'prefer_entropy',
    _tableMode: 'single',
    customTable: randomSudokuPattern(),
    _customTablesStr: '',
    paddingMin: 2,
    paddingMax: 7,
  }
  return entry
}

function randomSudokuPadding(entry, field) {
  if (field === 'min') entry.settings.paddingMin = Math.floor(Math.random() * (Number(entry.settings.paddingMax || 100) + 1))
  else entry.settings.paddingMax = Number(entry.settings.paddingMin) + Math.floor(Math.random() * (100 - Number(entry.settings.paddingMin) + 1))
  emit()
}

function onMaskTypeChange(entry, protocol) {
  entry.settings = {}
  entry._json = ''
  if (entry.type === 'header-custom') {
    if (protocol === 'tcp') entry.settings = { clients: [[newClientServerItem()]], servers: [[newClientServerItem()]], errors: [[newClientServerItem()]] }
    else entry.settings = { client: [newUdpClientServerItem()], server: [newUdpClientServerItem()] }
  }
  if (entry.type === 'fragment') entry.settings = { packets: 'tlshello', _lengthsStr: '3-5\n6-8\n10-20', _delaysStr: '10-20', maxSplit: '3-6' }
  if (entry.type === 'sudoku') entry.settings = newSudokuSettings()
  if (entry.type === 'salamander') entry.settings = { password: genPassword(), _gecko: false, _geckoMin: 512, _geckoMax: 1200 }
  if (entry.type === 'mkcp-legacy') entry.settings = { header: '', value: genAES128Key() }
  if (entry.type === 'noise') entry.settings = { reset: 0, _noise: [newNoiseItem()] }
  if (entry.type === 'xdns') entry.settings = { _domainsStr: '', _resolversStr: '' }
  if (entry.type === 'xicmp') entry.settings = { dgram: false, _ipsStr: '' }
  if (entry.type === 'realm') entry.settings = { url: '', _stunServersStr: '', _tlsServerName: '', _tlsAlpn: [], _tlsFingerprint: '', _tlsAllowInsecure: false }
}

function onMkcpHeaderChange(entry) {
  // Clear value when header changes
  if (entry.settings.header === 'dns') {
    entry.settings.value = 'www.baidu.com'
  } else if (!entry.settings.header) {
    // Default (AES-128-GCM): generate new key
    entry.settings.value = genAES128Key()
  } else {
    // dtls, srtp, utp, wechat, wireguard: clear value
    entry.settings.value = ''
  }
  emit()
}

function onQuicUdpHopToggle(val) {
  if (val && !rf.finalmask.quicParams.udpHop) {
    rf.finalmask.quicParams.udpHop = { ports: '20000-50000', interval: '5-10' }
  }
}

function onCongestionChange(val) {
  if (val === 'brutal' || val === 'force-brutal') {
    if (!rf.finalmask.quicParams.brutalUp) rf.finalmask.quicParams.brutalUp = '60 mbps'
    if (!rf.finalmask.quicParams.brutalDown && rf.finalmask.quicParams.brutalDown !== 0) rf.finalmask.quicParams.brutalDown = '100 mbps'
  }
  emit()
}

function onGeckoToggle(entry) {
  if (entry.settings._gecko) {
    entry.settings._geckoMin = 512
    entry.settings._geckoMax = 1200
    entry.settings.packetSize = '512-1200'
  } else {
    delete entry.settings.packetSize
    delete entry.settings._geckoMin
    delete entry.settings._geckoMax
  }
  emit()
}

function onGeckoSizeChange(entry) {
  const min = entry.settings._geckoMin || 1
  const max = entry.settings._geckoMax || 1200
  entry.settings.packetSize = min + '-' + max
  emit()
}

function onGeckoSizeRandom(entry) {
  const random = randomSalamanderPacketSize()
  entry.settings._geckoMin = random.min
  entry.settings._geckoMax = random.max
  entry.settings.packetSize = random.min + '-' + random.max
  emit()
}

function parseSockopt(s) {
  if (!s || Object.keys(s).length === 0) return { _enabled: false, mark: 0, tcpFastOpen: false, tproxy: 'off', domainStrategy: '', interface: '', v6only: false, tcpKeepAliveIdle: 0, tcpKeepAliveInterval: 0, tcpUserTimeout: 10000, tcpcongestion: '', tcpMaxSeg: 1440, tcpWindowClamp: 600, tcpMptcp: false, acceptProxyProtocol: false, dialerProxy: '', addressPortStrategy: '', _trustedXffStr: '', _showHappyEyeballs: false, happyEyeballs: { tryDelayMs: 250, prioritizeIPv6: false, interleave: 1, maxConcurrentTry: 4 }, _showCustomSockopt: false, _customSockopt: [] }
  const he = s.happyEyeballs || {}
  const cs = s.customSockopt || []
  const hasHe = he.tryDelayMs > 0
  const hasCs = Array.isArray(cs) && cs.length > 0
  return {
    _enabled: true,
    mark: s.mark !== undefined ? s.mark : 0,
    tcpFastOpen: s.tcpFastOpen === true,
    tproxy: s.tproxy || 'off',
    domainStrategy: s.domainStrategy !== undefined ? s.domainStrategy : '',
    interface: s.interface || '',
    v6only: s.V6Only === true || s.v6only === true,
    tcpKeepAliveIdle: s.tcpKeepAliveIdle !== undefined ? s.tcpKeepAliveIdle : 0,
    tcpKeepAliveInterval: s.tcpKeepAliveInterval !== undefined ? s.tcpKeepAliveInterval : 0,
    tcpUserTimeout: s.tcpUserTimeout !== undefined ? s.tcpUserTimeout : 10000,
    tcpcongestion: s.tcpcongestion || '',
    tcpMaxSeg: s.tcpMaxSeg !== undefined ? s.tcpMaxSeg : 1440,
    tcpWindowClamp: s.tcpWindowClamp !== undefined ? s.tcpWindowClamp : 600,
    tcpMptcp: s.tcpMptcp === true,
    acceptProxyProtocol: s.acceptProxyProtocol === true,
    dialerProxy: s.dialerProxy || '',
    addressPortStrategy: s.addressPortStrategy || '',
    _trustedXffStr: (s.trustedXForwardedFor || []).join('\n'),
    _showHappyEyeballs: hasHe,
    happyEyeballs: hasHe ? { tryDelayMs: he.tryDelayMs, prioritizeIPv6: he.prioritizeIPv6 || false, interleave: he.interleave || 1, maxConcurrentTry: he.maxConcurrentTry || 4 } : { tryDelayMs: 250, prioritizeIPv6: false, interleave: 1, maxConcurrentTry: 4 },
    _showCustomSockopt: hasCs,
    _customSockopt: Array.isArray(cs) ? cs.map(c => ({ system: c.system || '', network: c.network || '', type: c.type || 'str', level: c.level || '6', opt: c.opt || '', value: c.value || '' })) : [],
  }
}

function parseXhttpSettings(xh) {
  const extra = xh.extra || xh
  const xmux = extra.xmux || {}
  return {
    path: xh.path || '/',
    host: xh.host || '',
    mode: xh.mode || 'auto',
    extra: {
      // Client settings
      _showMethod: !!extra.uplinkHTTPMethod,
      uplinkHTTPMethod: extra.uplinkHTTPMethod || '',
      noGRPCHeader: extra.noGRPCHeader || false,
      noSSEHeader: extra.noSSEHeader || false,
      _showMaxHeader: !!extra.serverMaxHeaderBytes,
      serverMaxHeaderBytes: extra.serverMaxHeaderBytes || 0,
      _headers: Object.entries(extra.headers || {}).map(([k, v]) => ({ key: k, value: v })),
      // Padding
      xPaddingBytes: extra.xPaddingBytes || '100-1000',
      xPaddingObfsMode: extra.xPaddingObfsMode || false,
      // Scamper
      scMaxEachPostBytes: extra.scMaxEachPostBytes || '',
      scMinPostsIntervalMs: extra.scMinPostsIntervalMs || '',
      scMaxBufferedPosts: extra.scMaxBufferedPosts || 30,
      scStreamUpServerSecs: extra.scStreamUpServerSecs || '20-80',
      // Xmux
      xmux: {
        maxConcurrency: xmux.maxConcurrency || '16-32',
        maxConnections: xmux.maxConnections || 0,
        cMaxReuseTimes: xmux.cMaxReuseTimes || 0,
        hMaxRequestTimes: xmux.hMaxRequestTimes || '600-900',
        hMaxReusableSecs: xmux.hMaxReusableSecs || '1800-3000',
        hKeepAlivePeriod: xmux.hKeepAlivePeriod || 0,
      },
      // 下行入口引用（内部字段）：只存目标入站 ID，渲染时解析
      _downloadInboundId: extra._downloadInboundId || '',
    },
  }
}

function parseHysteriaSettings(hy) {
  const masq = hy.masquerade || {}
  return {
    version: hy.version || 2,
    auth: hy.auth || '',
    udpIdleTimeout: hy.udpIdleTimeout || 60,
    masquerade: {
      type: masq.type || '',
      dir: masq.dir || '',
      url: masq.url || '',
      rewriteHost: masq.rewriteHost || false,
      insecure: masq.insecure || false,
      content: masq.content || '',
      _headers: Object.entries(masq.headers || {}).map(([k, v]) => ({ key: k, value: v })),
      statusCode: masq.statusCode || 0,
    },
  }
}

function parseHttpupgradeSettings(hu) {
  // Support both nested {settings: {headers}} and flat {headers}
  const s = hu.settings || hu
  return {
    acceptProxyProtocol: hu.acceptProxyProtocol || false,
    path: hu.path || '/',
    host: hu.host || '',
    _headers: Object.entries(s.headers || {}).map(([k, v]) => ({ key: k, value: v })),
  }
}

function parseKcpSettings(kcp) {
  return {
    mtu: kcp.mtu || 1350,
    tti: kcp.tti || 50,
    uplinkCapacity: kcp.uplinkCapacity || 5,
    downlinkCapacity: kcp.downlinkCapacity || 20,
    congestion: kcp.congestion || false,
    readBufferSize: kcp.readBufferSize || 2,
    writeBufferSize: kcp.writeBufferSize || 2,
  }
}

function parseHttpSettings(http) {
  return {
    _hostStr: (http.host || []).join(', '),
    path: http.path || '/',
  }
}

function parseGrpcSettings(grpc) {
  const s = grpc.settings || {}
  return {
    serviceName: grpc.serviceName || genId(12),
    authority: grpc.authority || '',
    settings: {
      multiMode: s.multiMode || false,
      user_agent: s.user_agent || '',
      idle_timeout: s.idle_timeout || 0,
      health_check_timeout: s.health_check_timeout || 20,
      permit_without_stream: s.permit_without_stream || false,
      initial_windows_size: s.initial_windows_size || 0,
    },
  }
}

function parseWsSettings(ws) {
  // Support both nested {settings: {headers, heartbeatPeriod}} and flat {headers, heartbeatPeriod}
  const s = ws.settings || ws
  return {
    acceptProxyProtocol: ws.acceptProxyProtocol || false,
    path: ws.path || '/',
    host: ws.host || '',
    _headers: Object.entries(s.headers || {}).map(([k, v]) => ({ key: k, value: v })),
    heartbeatPeriod: s.heartbeatPeriod || 0,
  }
}

function parseRawSettings(raw) {
  const header = raw.header || {}
  const request = header.request || {}
  const response = header.response || {}
  return {
    acceptProxyProtocol: raw.acceptProxyProtocol || false,
    headerType: header.type || 'none',
    request: {
      version: request.version || '1.1',
      method: request.method || 'GET',
      _pathsStr: (request.path || ['/']).join(', '),
      _headers: Object.entries(request.headers || {}).map(([k, v]) => ({ key: k, value: Array.isArray(v) ? v[0] : v })),
    },
    response: {
      version: response.version || '1.1',
      status: response.status || '200',
      reason: response.reason || 'OK',
      _headers: Object.entries(response.headers || {}).map(([k, v]) => ({ key: k, value: Array.isArray(v) ? v[0] : v })),
    },
  }
}

function parseSettings(ib) {
  const settings = JSON.parse(JSON.stringify(ib.settings || {}))
  // Convert old 'users' to 'clients' for compatibility
  if (settings.users && !settings.clients) {
    settings.clients = settings.users
    delete settings.users
  }
  // Ensure clients array exists for protocols that use it
  if (['vless', 'vmess', 'trojan', 'hysteria'].includes(ib.protocol) && !settings.clients) {
    settings.clients = []
  }
  // Ensure accounts array exists for socks/http protocols
  if (['socks', 'http'].includes(ib.protocol) && !settings.accounts) {
    settings.accounts = []
  }
  // Convert WireGuard peers allowedIPs to _allowedIPsStr for editing
  if (ib.protocol === 'wireguard' && settings.peers) {
    settings.peers = settings.peers.map(function(p) {
      return {
        publicKey: p.publicKey || '',
        _allowedIPsStr: (p.allowedIPs || ['0.0.0.0/0', '::/0']).join(', '),
        keepAlive: p.keepAlive || 0,
        comment: p.comment || '',
      }
    })
  }
  // Detect VLESS encryption type from stored encryption value
  if (ib.protocol === 'vless') {
    const enc = settings.encryption || ''
    if (enc.includes('mlkem768')) {
      settings._encryptionType = 'mlkem768'
    } else if (enc.includes('x25519') && enc !== 'none') {
      settings._encryptionType = 'x25519'
    } else {
      settings._encryptionType = ''
    }
    if (!settings.encryption) settings.encryption = 'none'
    if (!settings.decryption) settings.decryption = 'none'
  }
  if (ib.protocol === 'masque') {
    if (!settings.address) settings.address = []
    settings._addressStr = (settings.address || []).join('\n')
    if (!settings.clients && settings.users) { settings.clients = settings.users; delete settings.users }
    if (!settings.clients) settings.clients = []
    if (!settings.mtu) settings.mtu = 1280
  }
  return settings
}

// 监听方式判定：**不要**靠 "/" 前缀猜 —— socket 路径可以是任意形式
// （绝对/相对路径、抽象 socket、带 unix: 前缀）。
// 优先用保存时写下的 _listenType；只有老数据没有该字段时才按"像不像主机地址"兜底。
function isHostLikeListen(v) {
  if (!v) return true // 空 = 监听所有网卡
  return /^[A-Za-z0-9._:\-\[\]]+$/.test(v)
}

function inferListenType(v) {
  if (!v) return 'tcp'
  if (v.startsWith('unix:') || v.includes('/') || v.includes('@') || v.includes(',')) return 'sock'
  // 形如 "x.sock" 这种没有分隔符的路径：不像主机名/IP 就当 socket
  return isHostLikeListen(v) ? 'tcp' : 'sock'
}

// splitSocketListen 拆分 "<path>[,<perm>]"：只把**末段是八进制权限**的当 perm，
// 路径本身允许任意字符（含逗号）。
function splitSocketListen(v) {
  const s = String(v || '').replace(/^unix:/, '')
  const i = s.lastIndexOf(',')
  if (i > 0 && /^[0-7]{3,4}$/.test(s.slice(i + 1))) {
    return [s.slice(0, i), s.slice(i + 1)]
  }
  return [s, '']
}

// 抽象 socket（Linux abstract namespace，xray 写 `@name`）没有文件权限位：
// 界面上不能显示 0666（保存时会拼成 "@name,0666"，绑定到错误的字面量路径）。
function isAbstractSocketPath(p) {
  return String(p || '').trim().startsWith('@')
}

// socketListenValue 生成写进 DB/运行配置的 listen 值。
// 抽象 socket（@name）没有文件权限位，带 ",0666" 会绑定到字面量路径。
function socketListenValue(path, perm) {
  const p = String(path || '').trim()
  if (!p || p.startsWith('@') || p.includes(',')) return p
  return perm ? p + ',' + perm : p
}

function parseInbound(ib) {
  const ss = ib.streamSettings || {}
  const tls = ss.tlsSettings || {}
  // ⚠ listen / port 是 inbound_configs 的**独立列**，不在 config_json 里：
  // 调用方必须把行数据合并进 ib，否则这里会退化成 0.0.0.0 / 0
  // （0 再被 el-input-number 的 :min="1" 夹成 1 → "导入后端口全是 1"）。
  const rawListen = String(ib.listen ?? '').trim()
  // ⚠ 必须以 **listen 列**为准（生成配置直接用它），不能信 config_json 里遗留的
  // _listenType：两者不一致时（例如把 Unix Socket 改成 TCP 后）编辑框会显示成
  // "Unix Socket + 0.0.0.0"，一保存就把 @abstract/路径写坏。
  const listenType = inferListenType(rawListen)
  const [sockPath, sockPerm] = listenType === 'sock' ? splitSocketListen(rawListen) : ['', '']
  // 「自动添加到 SNI」默认关闭：老数据没有 _autoSni 也按关闭显示。
  // 必须在该入站显式开启并保存，后端才会派生 SNI（避免"界面显示开启但库里没值"的误导）。
  const autoSni = ib._autoSni === true
  return {
    _id: ib._id || null,
    _echPublicDomain: ib._echPublicDomain || '',
    _echSniInject: ib._echSniInject === true,
    _sniPPVersion: ib._sniPPVersion === 'v1' || ib._sniPPVersion === 'v2' ? ib._sniPPVersion : 'v1',
    _echSniAutoPP: ib._echSniAutoPP === true,
    _remark: ib._remark || ib.tag || '', tag: ib.tag || '', protocol: ib.protocol || 'vless',
    listen: listenType === 'sock' ? '' : (rawListen.replace(/^unix:/, '') || '0.0.0.0'),
    // socket 入站的历史数据可能 port=0（旧版本保存时没带端口）：给一个可用端口，
    // 否则订阅会静默跳过它、二维码端口是 0。
    port: Number(ib.port) || (listenType === 'sock' ? genPort() : 0),
    _enabled: ib._enabled !== false,
    _listenType: listenType,
    _socketPath: sockPath,
    _socketPerm: sockPerm || (isAbstractSocketPath(sockPath) ? '' : '0666'),
    settings: parseSettings(ib),
    _portMap: ib.settings && ib.settings.portMap ? Object.entries(ib.settings.portMap).map(([local, remote]) => ({ local, remote })) : [],
    streamSettings: {
      network: normalizeNetwork(ss.network || ss.method), security: ss.security || 'none',
      tls: parseTlsSettings(tls),
      reality: parseRealitySettings(ss.realitySettings || {}, autoSni, ib._autoSniProxy === true),
      raw: parseRawSettings(ss.rawSettings || ss.tcpSettings || {}),
      ws: parseWsSettings(ss.wsSettings || {}),
      kcp: parseKcpSettings(ss.kcpSettings || {}),
      grpc: parseGrpcSettings(ss.grpcSettings || {}),
      httpupgrade: parseHttpupgradeSettings(ss.httpupgradeSettings || {}),
      xhttp: parseXhttpSettings(ss.xhttpSettings || ss.splithttpSettings || {}),
      masque: { path: (ss.masqueSettings && ss.masqueSettings.path) || '/.well-known/masque/ip/{target}/{ipproto}/' },
      hysteria: parseHysteriaSettings(ss.hysteriaSettings || {}),
      http: parseHttpSettings(ss.httpSettings || {}),
    },
    sniffing: ib.sniffing ? {
      enabled: ib.sniffing.enabled !== false,
      destOverride: ib.sniffing.destOverride || ['http', 'tls', 'quic'],
      metadataOnly: ib.sniffing.metadataOnly || false,
      _domainsExcludedStr: (ib.sniffing.domainsExcluded || []).join('\n'),
      _ipsExcludedStr: (ib.sniffing.ipsExcluded || []).join('\n'),
      routeOnly: ib.sniffing.routeOnly || false,
    } : { enabled: true, destOverride: ['http', 'tls', 'quic'], metadataOnly: false, _domainsExcludedStr: '', _ipsExcludedStr: '', routeOnly: false },
    sockopt: parseSockopt(ib.streamSettings?.sockopt),
    finalmask: parseFinalmask(ib.streamSettings?.finalmask),
    _fallbackEnabled: !!(ib.settings?.fallbacks && ib.settings.fallbacks.length),
    fallbacks: (ib.settings?.fallbacks || []).map(f => ({ name: f.name || '', _alpn: f.alpn || '', path: f.path || '', dest: f.dest || 80, xver: f.xver || 0 })),
    _wgAddressesStr: (ib.settings?.address || []).join(', '),
    _wgPublicKey: ib._wgPublicKey || '',
    _tunGatewayStr: (ib.settings?.gateway || []).join(', '),
    _tunDnsStr: (ib.settings?.dns || []).join(', '),
    _tunAutoRoutingStr: (ib.settings?.autoSystemRoutingTable || []).join(', '),
    // 证书中心的显式绑定（随 config_json 落库，运行时渲染前会被剥离）
    _certBind: ib._certBind && ib._certBind.id ? ib._certBind : null,
    // Port Hop config
    _portHopEnabled: ib._portHop?.enabled || ib._portHopEnabled || false,
    _portHopMode: ib._portHop?.mode || ib._portHopMode || 'preset',
    _portHopRange: ib._portHop?.range || ib._portHopRange || '20000-50000',
    _portHopStart: ib._portHop?.start || ib._portHopStart || 20000,
    _portHopEnd: ib._portHop?.end || ib._portHopEnd || 50000,
    _portHopInterface: ib._portHop?.interface || ib._portHopInterface || '',
    // Access Domain config
    _accessDomainEnabled: ib._accessDomain?.enabled || false,
    _accessDomainType: ib._accessDomain?.type || 'direct',
    _directDomain: ib._accessDomain?.directDomain || '',
    _directPortMode: ib._accessDomain?.directPortMode || 'config',
    _cfDomain: ib._accessDomain?.cfDomain || '',
    _cfIP: ib._accessDomain?.cfIP || '',
    _customDomain: ib._accessDomain?.customDomain || '',
    _customPortMode: ib._accessDomain?.customPortMode || 'custom',
    _accessCustomPort: ib._accessDomain?.customPort || 443,
    // 前置 TLS：历史数据没有 tls 时按类型给默认值（CF 域名/IP 默认终结 TLS）
    _accessTlsEnabled: ib._accessDomain?.tls?.enabled ?? String(ib._accessDomain?.type || 'direct').startsWith('cf_'),
    _accessTlsSni: ib._accessDomain?.tls?.sni || '',
    _accessTlsAlpn: ib._accessDomain?.tls?.alpn || '',
    _accessTlsFingerprint: ib._accessDomain?.tls?.fingerprint || '',
    _accessTlsPath: ib._accessDomain?.tls?.path || '',
    // 使用入站端口时是否自动创建防火墙放行规则（随 config_json 落库）
    _fwAllow: !!ib._fwAllow,
  }
}

// effectiveListen 返回要写进 DB `listen` 列的值。
//
// 这一列直接决定生成配置里的监听地址（coreconfig 会用它覆盖 config_json），
// 所以 Unix Socket 模式必须写 socket 路径，不能写表单里残留的 0.0.0.0 ——
// 否则保存后 xray 会去抢 0.0.0.0:443，与 nginx 冲突。
function effectiveListen(ib) {
  if (ib._listenType === 'sock') {
    return socketListenValue(ib._socketPath, ib._socketPerm)
  }
  return ib.listen || '0.0.0.0'
}

function buildInbound(ib, isApiCall = false) {
  const settings = JSON.parse(JSON.stringify(ib.settings))
  // Remove frontend-only internal fields from settings
  delete settings._encryptionType
  if (ib.protocol === 'masque') {
    const addrs = String(settings._addressStr || '').split(/[\n,]+/).map(s => s.trim()).filter(Boolean)
    if (addrs.length) settings.address = addrs
    delete settings._addressStr
  }
  // For Shadowsocks single-user methods, remove clients
  if (ib.protocol === 'shadowsocks' && !isSSMultiUser(settings.method)) {
    delete settings.clients
  }
  // Filter out paused users from xray config (keep in DB config)
  if (isApiCall && settings.clients) {
    settings.clients = settings.clients.filter(u => !u._paused)
  }
  if (isApiCall && settings.users) {
    settings.users = settings.users.filter(u => !u._paused)
  }
  const result = {
    _remark: ib._remark || undefined,
    tag: ib.tag || undefined, protocol: ib.protocol,
    settings: settings,
    sniffing: {
      enabled: ib.sniffing.enabled || false,
      destOverride: ib.sniffing.destOverride || ['http', 'tls', 'quic'],
      metadataOnly: ib.sniffing.metadataOnly || false,
      domainsExcluded: ib.sniffing._domainsExcludedStr ? ib.sniffing._domainsExcludedStr.split('\n').map(d => d.trim()).filter(Boolean) : undefined,
      ipsExcluded: ib.sniffing._ipsExcludedStr ? ib.sniffing._ipsExcludedStr.split('\n').map(d => d.trim()).filter(Boolean) : undefined,
      routeOnly: ib.sniffing.routeOnly || false,
    },
    // Access Domain config
    _accessDomain: {
      enabled: ib._accessDomainEnabled || false,
      type: ib._accessDomainType || 'direct',
      directDomain: ib._directDomain || '',
      directPortMode: ib._directPortMode || 'config',
      cfDomain: ib._cfDomain || '',
      cfIP: ib._cfIP || '',
      customDomain: ib._customDomain || '',
      customPortMode: ib._customPortMode || 'custom',
      customPort: ib._accessCustomPort || 443,
      // 前置 TLS：核心明文、TLS 在 CDN（CF 或别家）/ nginx / caddy 上终结时开启。
      // enabled=false 表示跟随核心配置（不改 security）。
      tls: {
        enabled: !!ib._accessTlsEnabled,
        sni: ib._accessTlsSni || '',
        alpn: ib._accessTlsAlpn || '',
        fingerprint: ib._accessTlsFingerprint || '',
        // 外层反代挂载路径（如 /apps?ed=2560）：订阅/分享链接会用它覆盖传输路径
        path: ib._accessTlsPath || '',
      },
    },
    // Port Hop config
    _portHop: {
      enabled: ib._portHopEnabled || false,
      mode: ib._portHopMode || 'preset',
      range: ib._portHopRange || '20000-50000',
      start: ib._portHopStart || 20000,
      end: ib._portHopEnd || 50000,
      interface: ib._portHopInterface || '',
    },
    // 使用入站端口 / 动态端口时自动创建防火墙放行规则（内部字段，核心忽略）
    _fwAllow: !!ib._fwAllow,
  }
  // Add sockopt only if enabled
  const sk = ib.sockopt || {}
  const sockopt = {}
  if (sk._enabled) {
  if (sk.mark) sockopt.mark = sk.mark
  if (sk.tcpFastOpen) sockopt.tcpFastOpen = true
  if (sk.tproxy && sk.tproxy !== 'off') sockopt.tproxy = sk.tproxy
  if (sk.domainStrategy) sockopt.domainStrategy = sk.domainStrategy
  if (sk.interface) sockopt.interface = sk.interface
  if (sk.v6only) sockopt.V6Only = true
  sockopt.tcpKeepAliveIdle = sk.tcpKeepAliveIdle || 0
  sockopt.tcpKeepAliveInterval = sk.tcpKeepAliveInterval || 0
  sockopt.tcpUserTimeout = sk.tcpUserTimeout || 10000
  if (sk.tcpcongestion) sockopt.tcpcongestion = sk.tcpcongestion
  sockopt.tcpMaxSeg = sk.tcpMaxSeg || 1440
  sockopt.tcpWindowClamp = sk.tcpWindowClamp || 600
  if (sk.tcpMptcp) sockopt.tcpMptcp = true
  if (sk.acceptProxyProtocol) sockopt.acceptProxyProtocol = true
  if (sk.dialerProxy) sockopt.dialerProxy = sk.dialerProxy
  if (sk.addressPortStrategy) sockopt.addressPortStrategy = sk.addressPortStrategy
  if (sk._trustedXffStr) sockopt.trustedXForwardedFor = sk._trustedXffStr.split('\n').map(s => s.trim()).filter(Boolean)
  // happyEyeballs: write full config when enabled
  if (sk._showHappyEyeballs && sk.happyEyeballs && sk.happyEyeballs.tryDelayMs > 0) {
    sockopt.happyEyeballs = {
      tryDelayMs: sk.happyEyeballs.tryDelayMs || 250,
      prioritizeIPv6: sk.happyEyeballs.prioritizeIPv6 || false,
      interleave: sk.happyEyeballs.interleave || 1,
      maxConcurrentTry: sk.happyEyeballs.maxConcurrentTry || 4,
    }
  }
  // customSockopt: only write when enabled and has entries
  if (sk._showCustomSockopt && sk._customSockopt && sk._customSockopt.filter(c => c.opt).length) {
    sockopt.customSockopt = sk._customSockopt.filter(c => c.opt).map(c => {
      const obj = { type: c.type || 'str', level: c.level || '6', opt: c.opt, value: c.value || '' }
      if (c.system) obj.system = c.system
      if (c.network) obj.network = c.network
      return obj
    })
  }
  } // end sockopt._enabled
  // Only add streamSettings for protocols that use transport layer
  const noStreamProtocols = ['wireguard', 'tun', 'socks', 'http', 'tunnel', 'dokodemo-door']
  if (!noStreamProtocols.includes(ib.protocol)) {
    result.streamSettings = {
      network: ib.streamSettings.network,
      security: ib.streamSettings.security,
    }
    if (sk._enabled && Object.keys(sockopt).length) result.streamSettings.sockopt = sockopt
  }
  // Add finalmask only if enabled
  const fm = ib.finalmask || {}
  if (fm._enabled) {
    const finalmask = {}
    // Helper: convert _packetStr to packet array
    const toPacket = (s) => { const p = s._packetStr; if (!p) return []; return p.split(',').map(v => { const n = Number(v); return isNaN(n) ? v : n }) }
    const cleanInternal = (s) => { const r = {}; Object.keys(s).forEach(k => { if (!k.startsWith('_') && s[k] !== '' && s[k] !== undefined) r[k] = s[k] }); return r }
    const serializeHeaderItem = (i) => {
      const item = cleanInternal(i)
      if (Number(i.rand) > 0) delete item.packet
      else if (i._packetStr) item.packet = toPacket(i)
      else delete item.packet
      return item
    }
    // TCP mask
    if (fm.tcp && fm.tcp.length) {
      finalmask.tcp = fm.tcp.filter(e => e.type).map(e => {
        const s = { ...e.settings }
        if (e.type === 'header-custom') {
          const convertGroup = grp => (grp || []).map(items => (items || []).map(serializeHeaderItem))
          return { type: 'header-custom', settings: { clients: convertGroup(s.clients), servers: convertGroup(s.servers), errors: convertGroup(s.errors) } }
        }
        if (e.type === 'fragment') {
          if (s._lengthsStr) s.lengths = s._lengthsStr.split(/[\n,]+/).map(v => v.trim()).filter(Boolean)
          if (s._delaysStr) s.delays = s._delaysStr.split(/[\n,]+/).map(v => v.trim()).filter(Boolean)
        }
        if (e.type === 'sudoku') {
          if (s._tableMode === 'multiple') { delete s.customTable; if (s._customTablesStr) s.customTables = s._customTablesStr.split('\n').map(d => d.trim()).filter(Boolean) }
          else delete s.customTables
        }
        delete s._customTablesStr
        delete s._tableMode
        return { type: e.type, settings: s }
      })
    }
    // UDP mask
    if (fm.udp && fm.udp.length) {
      finalmask.udp = fm.udp.filter(e => e.type).map(e => {
        const s = { ...e.settings }
        if (e.type === 'header-custom') {
          const convertArr = arr => (arr || []).map(serializeHeaderItem)
          return { type: 'header-custom', settings: { client: convertArr(s.client), server: convertArr(s.server) } }
        }
        if (e.type === 'noise') {
          s.noise = (s._noise || []).filter(n => n.rand).map(n => { const item = cleanInternal(n); if (n._packetStr) item.packet = toPacket(n); return item })
          delete s._noise
        }
        if (e.type === 'xdns') {
          if (s._domainsStr) s.domains = s._domainsStr.split('\n').map(d => d.trim()).filter(Boolean)
          if (s._resolversStr) s.resolvers = s._resolversStr.split('\n').map(d => d.trim()).filter(Boolean)
          delete s._domainsStr; delete s._resolversStr
        }
        if (e.type === 'xicmp') { if (s._ipsStr) s.ips = s._ipsStr.split('\n').map(d => d.trim()).filter(Boolean); delete s._ipsStr }
        if (e.type === 'realm') {
          if (s._stunServersStr) s.stunServers = s._stunServersStr.split('\n').map(d => d.trim()).filter(Boolean)
          const tlsCfg = {}
          if (s._tlsServerName) tlsCfg.serverName = s._tlsServerName
          if (s._tlsAlpn && s._tlsAlpn.length) tlsCfg.alpn = s._tlsAlpn
          if (s._tlsFingerprint) tlsCfg.fingerprint = s._tlsFingerprint
          if (s._tlsAllowInsecure) tlsCfg.allowInsecure = true
          if (Object.keys(tlsCfg).length) s.tlsConfig = tlsCfg
          delete s._stunServersStr; delete s._tlsServerName; delete s._tlsAlpn; delete s._tlsFingerprint; delete s._tlsAllowInsecure
        }
        if (e.type === 'sudoku') {
          if (s._tableMode === 'multiple' && s._customTablesStr) s.customTables = s._customTablesStr.split('\n').map(d => d.trim()).filter(Boolean)
          if (s._tableMode === 'multiple') delete s.customTable
          else delete s.customTables
          delete s._customTablesStr
          delete s._tableMode
        }
        // mkcp-legacy: preserve header field even when empty
        if (e.type === 'mkcp-legacy') {
          const header = s.header || ''
          const value = s.value || ''
          return { type: 'mkcp-legacy', settings: { header, value } }
        }
        // salamander: xray 的 gecko 参数是 settings.packetSize（"min-max"）
        if (e.type === 'salamander') {
          const settings = { password: s.password || '' }
          if (s._gecko) settings.packetSize = formatSalamanderPacketSize(s._geckoMin, s._geckoMax)
          return { type: 'salamander', settings }
        }
        return { type: e.type, settings: cleanInternal(s) }
      })
    }
    // QUIC params
    // quicParams: always write when finalmask is enabled
    const qp = fm.quicParams || {}
    const quicObj = {}
    if (qp.congestion) quicObj.congestion = qp.congestion
    if (qp.bbrProfile) quicObj.bbrProfile = qp.bbrProfile
    if (qp.debug) quicObj.debug = true
    quicObj.brutalUp = qp.brutalUp || '200 mbps'
    quicObj.brutalDown = qp.brutalDown || '200 mbps'
    if (qp._showUdpHop && qp.udpHop) quicObj.udpHop = qp.udpHop
    quicObj.maxIdleTimeout = qp.maxIdleTimeout || 30
    quicObj.keepAlivePeriod = qp.keepAlivePeriod || 10
    if (qp.disablePathMTUDiscovery) quicObj.disablePathMTUDiscovery = true
    quicObj.maxIncomingStreams = qp.maxIncomingStreams || 1024
    quicObj.initStreamReceiveWindow = qp.initStreamReceiveWindow || 8388608
    quicObj.maxStreamReceiveWindow = qp.maxStreamReceiveWindow || 8388608
    quicObj.initConnectionReceiveWindow = qp.initConnectionReceiveWindow || 20971520
    quicObj.maxConnectionReceiveWindow = qp.maxConnectionReceiveWindow || 20971520
    finalmask.quicParams = quicObj
    if (Object.keys(finalmask).length) result.streamSettings.finalmask = finalmask
  }
  // Handle listen/port based on type
  // 监听方式写进 config_json（_ 前缀，下发核心前由 coreconfig 剥掉）：
  // socket 路径可以是任意形式，回显时不能靠字符串前缀猜。
  result._listenType = ib._listenType === 'sock' ? 'sock' : 'tcp'
  // 必须把 socket 路径/权限一起带到结果里：saveInbound 会对 buildInbound 的**返回值**
  // 再调一次 effectiveListen(ib)，缺了 _socketPath 就返回空串 → 后端"保留原值"，
  // 于是 config_json 里是 @name、listen 列却还是旧地址（保存看起来没生效）。
  result._socketPath = ib._socketPath || ''
  result._socketPerm = ib._socketPerm || ''
  result.listen = ib._listenType === 'sock' ? effectiveListen(ib) : (ib.listen || undefined)
  // port 必须**永远**带上：xray 绑定 unix/抽象 socket 时会忽略它，但面板侧把它当
  // 标识端口（订阅按 port==0 直接跳过节点、分享链接会生成 ":0"、端口跳跃/防火墙也用它）。
  result.port = ib.port || 0
  // Only add transport-specific settings when streamSettings exists (protocols with transport layer)
  if (result.streamSettings) {
    // Add TLS settings if security is tls
    if (ib.streamSettings.security === 'tls') {
      const tls = ib.streamSettings.tls || {}
      const tlsSettings = {}
      if (tls.serverName) tlsSettings.serverName = tls.serverName
      if (tls._alpn && tls._alpn.length) tlsSettings.alpn = tls._alpn
      if (tls.minVersion) tlsSettings.minVersion = tls.minVersion
      if (tls.maxVersion) tlsSettings.maxVersion = tls.maxVersion
      if (tls._cipherSuites && tls._cipherSuites.length) tlsSettings.cipherSuites = tls._cipherSuites.join(':')
      if (tls._echSockoptStr) {
        try {
          const es = JSON.parse(tls._echSockoptStr)
          if (es && typeof es === 'object' && Object.keys(es).length) tlsSettings.echSockopt = es
        } catch (e) { console.warn('echSockopt JSON 解析失败，已忽略:', e) }
      }
      if (tls._curves && tls._curves.length) tlsSettings.curvePreferences = tls._curves
      if (tls.rejectUnknownSni) tlsSettings.rejectUnknownSni = true
      if (tls.useSystemCA) tlsSettings.useSystemCA = true
      if (tls.disableSystemRoot) tlsSettings.disableSystemRoot = true
      if (tls.enableSessionResumption) tlsSettings.enableSessionResumption = true
      if (tls.masterKeyLog) tlsSettings.masterKeyLog = tls.masterKeyLog
      if (tls.echServerKeys) tlsSettings.echServerKeys = tls.echServerKeys
      // xray 的 tlsSettings 没有 settings 子对象：fingerprint / echConfigList /
      // verifyPeerCertByName / pinnedPeerCertSha256 都是顶层字段。实测 26.11.9 对
      // settings 数组里的这些字段静默忽略，写进去等于没配。
      if (tls.fingerprint) tlsSettings.fingerprint = tls.fingerprint
      if (tls.echConfigList) tlsSettings.echConfigList = tls.echConfigList
      if (tls._verifyPeerCertByName) tlsSettings.verifyPeerCertByName = tls._verifyPeerCertByName
      const pinnedSha = normalizePinnedSha256(tls._pinnedPeerCertSha256)
      if (pinnedSha) tlsSettings.pinnedPeerCertSha256 = pinnedSha
      // Certificates with ../../../ prefix
      const hasCert = (tls._certMode === 'file' && (tls._certificateFile || tls._keyFile)) || (tls._certMode === 'content' && (tls._certificateContent || tls._keyContent))
      if (hasCert) {
        const certObj = {}
        certObj.usage = tls._certUsage || 'encipherment'
        if (tls._buildChain) certObj.buildChain = true
        certObj.ocspStapling = tls._ocspStapling || 3600
        if (tls._oneTimeLoading) certObj.oneTimeLoading = true
        if (tls._certMode === 'file') {
          // For API calls, use absolute paths; for config file, use ../../../ prefix
          if (isApiCall) {
            // Absolute path for API calls
            if (tls._certificateFile) {
              const certPath = tls._certificateFile.replace(/^(\.\.\/)+/, '').replace(/^\//, '')
              certObj.certificateFile = dataDir.value + '/' + certPath
            }
            if (tls._keyFile) {
              const keyPath = tls._keyFile.replace(/^(\.\.\/)+/, '').replace(/^\//, '')
              certObj.keyFile = dataDir.value + '/' + keyPath
            }
          } else {
            // Relative path for config file (../../../ prefix)
            if (tls._certificateFile) {
              const certPath = tls._certificateFile.replace(/^(\.\.\/)+/, '').replace(/^\//, '')
              certObj.certificateFile = '../../../' + certPath
            }
            if (tls._keyFile) {
              const keyPath = tls._keyFile.replace(/^(\.\.\/)+/, '').replace(/^\//, '')
              certObj.keyFile = '../../../' + keyPath
            }
          }
        } else {
          if (tls._certificateContent) certObj.certificate = tls._certificateContent.split('\n').filter(Boolean)
          if (tls._keyContent) certObj.key = tls._keyContent.split('\n').filter(Boolean)
        }
        tlsSettings.certificates = [certObj]
      }
      // 记录「这个入站用的是证书中心的哪一张证书」：证书改名 / 落地目录变化后，
      // 编辑时仍能回显，不必靠路径反查（历史数据仍走 matchCertIds 的别名匹配）。
      // 运行时渲染前由 coreconfig.CleanInboundFields 剥离所有顶层 _ 字段。
      if (tls._certId) {
        const bound = certList.value.find(c => String(c.id) === String(tls._certId))
        result._certBind = {
          id: tls._certId,
          name: bound?.name || ib._certBind?.name || '',
          domain: bound?.domain || ib._certBind?.domain || '',
        }
      }
      result.streamSettings.tlsSettings = tlsSettings
    }
    // Add Reality settings if security is reality
    if (ib.streamSettings.security === 'reality') {
      const r = ib.streamSettings.reality || {}
      const rs = {}
      if (r.target) rs.target = r.target
      // 空串在 xray REALITY 里是"允许无 SNI / 空 shortId"的语义，保存时必须原样保留：
      // 只去掉尾部空行（文本域多敲的回车），开头/中间的空行不能丢。
      const names = nameLines(r.serverNamesStr)
      if (names.length) rs.serverNames = names
      if (r.privateKey) rs.privateKey = r.privateKey
      const sids = nameLines(r.shortIdsStr)
      if (sids.length) rs.shortIds = sids
      if (r.show) rs.show = true
      if (r.xver) rs.xver = r.xver
      if (r.minClientVer) rs.minClientVer = r.minClientVer
      if (r.maxClientVer) rs.maxClientVer = r.maxClientVer
      if (r.maxTimeDiff) rs.maxTimeDiff = r.maxTimeDiff
      if (r.mldsa65Seed) rs.mldsa65Seed = r.mldsa65Seed
      if (r._showLimitUpload) rs.limitFallbackUpload = r.limitFallbackUpload
      if (r._showLimitDownload) rs.limitFallbackDownload = r.limitFallbackDownload
      // Client params in settings array
      const settingsObj = {}
      if (r._fingerprint) settingsObj.fingerprint = r._fingerprint
      if (r._password) settingsObj.password = r._password
      if (r._mldsa65Verify) settingsObj.mldsa65Verify = r._mldsa65Verify
      // 同时写回顶层扁平字段：xray-ui 导入的老数据/本面板的 REALITY 取参都可能读顶层
      // （少了它，保存一次 publicKey 就丢，分享链接缺 pbk → 客户端认证失败）。
      if (r._fingerprint) rs.fingerprint = r._fingerprint
      if (r._password) rs.publicKey = r._password
      if (r._mldsa65Verify) rs.mldsa65Verify = r._mldsa65Verify
      if (r.spiderX) settingsObj.spiderX = r.spiderX
      if (Object.keys(settingsObj).length) rs.settings = [settingsObj]
      result.streamSettings.realitySettings = rs
      // 面板侧开关（顶层内部字段，渲染运行配置前由 coreconfig 剥离）：
      // 控制后端是否把 serverNames 自动派生到 Caddy/Nginx 的 443 SNI 分流（默认关闭）。
      result._autoSni = r._autoSni === true
      // acceptProxyProtocol 的所有权：true 表示该值由「自动加入 SNI」置上，
      // 关闭自动 SNI 时可安全撤销，不会误关用户手动开启的值。
      result._autoSniProxy = r._autoSniProxy === true
    }
    // ECH 公共域名（顶层内部字段，渲染前剥离）：启用 ECH 且与真实 SNI 不同时，
    // 后端把它派生成 443 SNI 分流的额外条目（ECH 客户端外层 SNI 是它）。
    if (ib._echPublicDomain && String(ib._echPublicDomain).trim()) result._echPublicDomain = String(ib._echPublicDomain).trim()
    // 注入开关（默认关）：开启后公共域名才进入 443 SNI 分流。
    if (ib._echSniInject === true) result._echSniInject = true
    // PROXY Protocol 版本显式选择（v1/v2）：REALITY 与 TLS 的派生规则共用
    if (ib._sniPPVersion === 'v1' || ib._sniPPVersion === 'v2') result._sniPPVersion = ib._sniPPVersion
    if (ib._echSniAutoPP === true) result._echSniAutoPP = true
    // Add RAW settings if network is raw
    if (ib.streamSettings.network === 'raw' && ib.streamSettings.raw) {
      const raw = ib.streamSettings.raw
      const rawSettings = {}
      if (raw.acceptProxyProtocol) rawSettings.acceptProxyProtocol = true
      if (raw.headerType === 'http') {
        const headersToMap = (headers) => {
          const map = {}
          headers.forEach(h => { if (h.key) map[h.key] = [h.value] })
          return Object.keys(map).length ? map : undefined
        }
        rawSettings.header = {
          type: 'http',
          request: {
            version: raw.request.version || '1.1',
            method: raw.request.method || 'GET',
            path: raw.request._pathsStr ? raw.request._pathsStr.split(',').map(s => s.trim()).filter(Boolean) : ['/'],
            headers: headersToMap(raw.request._headers),
          },
          response: {
            version: raw.response.version || '1.1',
            status: raw.response.status || '200',
            reason: raw.response.reason || 'OK',
            headers: headersToMap(raw.response._headers),
          },
        }
      } else {
        rawSettings.header = { type: 'none' }
      }
      result.streamSettings.rawSettings = rawSettings
    }
    // Add WebSocket settings if network is ws
    if (ib.streamSettings.network === 'ws' && ib.streamSettings.ws) {
      const ws = ib.streamSettings.ws
      const wsSettings = {}
      if (ws.acceptProxyProtocol) wsSettings.acceptProxyProtocol = true
      if (ws.path && ws.path !== '/') wsSettings.path = ws.path
      if (ws.host && ws.host.trim()) wsSettings.host = ws.host.trim()
      if (ws._headers && ws._headers.length) {
        const headers = {}
        ws._headers.forEach(h => { if (h.key) headers[h.key] = h.value })
        if (Object.keys(headers).length) wsSettings.headers = headers
      }
      if (ws.heartbeatPeriod) wsSettings.heartbeatPeriod = ws.heartbeatPeriod
      result.streamSettings.wsSettings = wsSettings
    }
    // Add XHTTP settings if network is xhttp
    if (ib.streamSettings.network === 'xhttp' && ib.streamSettings.xhttp) {
      const xh = ib.streamSettings.xhttp
      const xhSettings = {}
      if (xh.path && xh.path !== '/') xhSettings.path = xh.path
      if (xh.host && xh.host.trim()) xhSettings.host = xh.host.trim()
      xhSettings.mode = xh.mode || 'auto'
      // Extra settings
      const s = xh.extra || {}
      const extra = {}
      // Client settings (only write if explicitly set)
      if (s._showMethod && s.uplinkHTTPMethod) extra.uplinkHTTPMethod = s.uplinkHTTPMethod
      if (s.noGRPCHeader) extra.noGRPCHeader = true
      if (s.noSSEHeader) extra.noSSEHeader = true
      if (s._showMaxHeader && s.serverMaxHeaderBytes) extra.serverMaxHeaderBytes = s.serverMaxHeaderBytes
      if (s._headers && s._headers.length) {
        const headers = {}
        s._headers.forEach(h => { if (h.key) headers[h.key] = h.value })
        if (Object.keys(headers).length) extra.headers = headers
      }
      // Padding
      if (s.xPaddingBytes && s.xPaddingBytes !== '100-1000') extra.xPaddingBytes = s.xPaddingBytes
      if (s.xPaddingObfsMode) extra.xPaddingObfsMode = true
      // Scamper (only write if non-default)
      if (s.scMaxEachPostBytes) extra.scMaxEachPostBytes = s.scMaxEachPostBytes
      if (s.scMinPostsIntervalMs) extra.scMinPostsIntervalMs = s.scMinPostsIntervalMs
      if (s.scMaxBufferedPosts && s.scMaxBufferedPosts !== 30) extra.scMaxBufferedPosts = s.scMaxBufferedPosts
      if (s.scStreamUpServerSecs && s.scStreamUpServerSecs !== '20-80') extra.scStreamUpServerSecs = s.scStreamUpServerSecs
      // Xmux
      const xmux = s.xmux || {}
      const xmuxObj = {}
      if (xmux.maxConcurrency && xmux.maxConcurrency !== '16-32') xmuxObj.maxConcurrency = xmux.maxConcurrency
      if (xmux.maxConnections) xmuxObj.maxConnections = xmux.maxConnections
      if (xmux.cMaxReuseTimes) xmuxObj.cMaxReuseTimes = xmux.cMaxReuseTimes
      if (xmux.hMaxRequestTimes && xmux.hMaxRequestTimes !== '600-900') xmuxObj.hMaxRequestTimes = xmux.hMaxRequestTimes
      if (xmux.hMaxReusableSecs && xmux.hMaxReusableSecs !== '1800-3000') xmuxObj.hMaxReusableSecs = xmux.hMaxReusableSecs
      if (xmux.hKeepAlivePeriod) xmuxObj.hKeepAlivePeriod = xmux.hKeepAlivePeriod
      if (Object.keys(xmuxObj).length) extra.xmux = xmuxObj
      // 下行入口引用：只写目标入站 ID（内部字段，核心忽略；渲染时再解析）
      if (s._downloadInboundId) extra._downloadInboundId = Number(s._downloadInboundId)
      if (Object.keys(extra).length) xhSettings.extra = extra
      result.streamSettings.xhttpSettings = xhSettings
    }
    if (ib.streamSettings.network === 'masque') {
      result.streamSettings.masqueSettings = {
        path: (ib.streamSettings.masque && ib.streamSettings.masque.path) || '/.well-known/masque/ip/{target}/{ipproto}/'
      }
    }
    // Add Hysteria settings if network is hysteria
    if (ib.streamSettings.network === 'hysteria' && ib.streamSettings.hysteria) {
      const hy = ib.streamSettings.hysteria
      const hySettings = { version: 2 }
      if (hy.auth) hySettings.auth = hy.auth
      if (hy.udpIdleTimeout && hy.udpIdleTimeout !== 60) hySettings.udpIdleTimeout = hy.udpIdleTimeout
      const masq = hy.masquerade || {}
      if (masq.type) {
        const masqObj = { type: masq.type }
        if (masq.type === 'file' && masq.dir) masqObj.dir = masq.dir
        if (masq.type === 'proxy') {
          if (masq.url) masqObj.url = masq.url
          if (masq.rewriteHost) masqObj.rewriteHost = true
          if (masq.insecure) masqObj.insecure = true
        }
        if (masq.type === 'string') {
          if (masq.content) masqObj.content = masq.content
          if (masq.statusCode) masqObj.statusCode = masq.statusCode
          if (masq._headers && masq._headers.length) {
            const headers = {}
            masq._headers.forEach(h => { if (h.key) headers[h.key] = h.value })
            if (Object.keys(headers).length) masqObj.headers = headers
          }
        }
        hySettings.masquerade = masqObj
      }
      result.streamSettings.hysteriaSettings = hySettings
    }
    // Add HTTPUpgrade settings if network is httpupgrade
    if (ib.streamSettings.network === 'httpupgrade' && ib.streamSettings.httpupgrade) {
      const hu = ib.streamSettings.httpupgrade
      const huSettings = {}
      if (hu.acceptProxyProtocol) huSettings.acceptProxyProtocol = true
      if (hu.path && hu.path !== '/') huSettings.path = hu.path
      if (hu.host && hu.host.trim()) huSettings.host = hu.host.trim()
      if (hu._headers && hu._headers.length) {
        const headers = {}
        hu._headers.forEach(h => { if (h.key) headers[h.key] = h.value })
        if (Object.keys(headers).length) huSettings.headers = headers
      }
      result.streamSettings.httpupgradeSettings = huSettings
    }
    // Add mKCP settings if network is mkcp
    if (ib.streamSettings.network === 'mkcp' && ib.streamSettings.kcp) {
      const kcp = ib.streamSettings.kcp
      result.streamSettings.kcpSettings = {
        mtu: kcp.mtu || 1350,
        tti: kcp.tti || 50,
        uplinkCapacity: kcp.uplinkCapacity || 5,
        downlinkCapacity: kcp.downlinkCapacity || 20,
        congestion: kcp.congestion || false,
        readBufferSize: kcp.readBufferSize || 2,
        writeBufferSize: kcp.writeBufferSize || 2,
      }
    }
    // Add HTTP/2 settings if network is http
    if (ib.streamSettings.network === 'http' && ib.streamSettings.http) {
      const http = ib.streamSettings.http
      const httpSettings = {}
      if (http._hostStr) httpSettings.host = http._hostStr.split(',').map(s => s.trim()).filter(Boolean)
      if (http.path && http.path !== '/') httpSettings.path = http.path
      if (Object.keys(httpSettings).length) result.streamSettings.httpSettings = httpSettings
    }
    // Add gRPC settings if network is grpc
    if (ib.streamSettings.network === 'grpc' && ib.streamSettings.grpc) {
      const grpc = ib.streamSettings.grpc
      const grpcSettings = {}
      if (grpc.serviceName) grpcSettings.serviceName = grpc.serviceName
      if (grpc.authority) grpcSettings.authority = grpc.authority
      // Client settings nested under "settings"
      const s = grpc.settings || {}
      const clientSettings = {}
      if (s.multiMode) clientSettings.multiMode = true
      if (s.user_agent) clientSettings.user_agent = s.user_agent
      if (s.idle_timeout) clientSettings.idle_timeout = s.idle_timeout
      if (s.health_check_timeout && s.health_check_timeout !== 20) clientSettings.health_check_timeout = s.health_check_timeout
      if (s.permit_without_stream) clientSettings.permit_without_stream = true
      if (s.initial_windows_size) clientSettings.initial_windows_size = s.initial_windows_size
      if (Object.keys(clientSettings).length) grpcSettings.settings = clientSettings
      result.streamSettings.grpcSettings = grpcSettings
    }
  }
  // Handle tunnel portMap
  if (ib.protocol === 'tunnel' && ib._portMap && ib._portMap.length) {
    const portMap = {}
    ib._portMap.forEach(m => { if (m.local && m.remote) portMap[m.local] = m.remote })
    if (Object.keys(portMap).length) result.settings.portMap = portMap
  }
  // Handle WireGuard peers
  if (ib.protocol === 'wireguard') {
    // Convert peer _allowedIPsStr to allowedIPs array, filter out peers with empty publicKey
    if (result.settings.peers) {
      result.settings.peers = result.settings.peers.filter(function(p) { return p.publicKey && p.publicKey.trim() }).map(function(p) {
        const peer = { publicKey: p.publicKey }
        if (p._allowedIPsStr) peer.allowedIPs = p._allowedIPsStr.split(',').map(function(s) { return s.trim() }).filter(Boolean)
        if (p.keepAlive) peer.keepAlive = p.keepAlive
        return peer
      })
    }
    // Remove empty fields, keep mtu and noKernelTun per official docs
    if (!result.settings.secretKey) delete result.settings.secretKey
    // noKernelTun: true is required to avoid kernel UAPI errors, keep it
    if (result.settings.noKernelTun !== true) delete result.settings.noKernelTun
    // workers: 0 means auto, don't write to config but UI still shows it
    if (!result.settings.workers) delete result.settings.workers
    delete result.settings.address
    delete result.settings.domainStrategy
  }
  // Handle TUN settings
  if (ib.protocol === 'tun') {
    if (ib._tunGatewayStr) result.settings.gateway = ib._tunGatewayStr.split(',').map(s => s.trim()).filter(Boolean)
    if (ib._tunDnsStr) result.settings.dns = ib._tunDnsStr.split(',').map(s => s.trim()).filter(Boolean)
    if (ib._tunAutoRoutingStr) result.settings.autoSystemRoutingTable = ib._tunAutoRoutingStr.split(',').map(s => s.trim()).filter(Boolean)
    // Remove empty fields
    if (!result.settings.name) delete result.settings.name
    if (!result.settings.mtu || result.settings.mtu === 1500) delete result.settings.mtu
    if (!result.settings.userLevel) delete result.settings.userLevel
    if (!result.settings.autoOutboundsInterface) delete result.settings.autoOutboundsInterface
  }
  // Remove internal fields from settings
  delete result.settings._wgAddressesStr
  delete result.settings._tunGatewayStr
  delete result.settings._tunDnsStr
  // Remove internal fields from users/clients/accounts (keep in db but don't write to config)
  for (const key of ['users', 'clients', 'accounts']) {
    if (result.settings[key]) {
      result.settings[key] = result.settings[key].map(u => {
        const clean = { ...u }
        delete clean._quota
        delete clean._expiry
        return clean
      })
      // Remove empty arrays
      if (!result.settings[key].length) delete result.settings[key]
    }
  }
  // Add fallbacks if enabled, otherwise remove
  if (ib._fallbackEnabled && ib.fallbacks && ib.fallbacks.length) {
    result.settings.fallbacks = ib.fallbacks.filter(f => f.dest).map(f => {
      const fb = { dest: f.dest }
      if (f.name) fb.name = f.name
      if (f._alpn) fb.alpn = f._alpn
      if (f.path) fb.path = f.path
      if (f.xver) fb.xver = f.xver
      return fb
    })
    if (!result.settings.fallbacks.length) delete result.settings.fallbacks
  } else {
    delete result.settings.fallbacks
  }
  return result
}

function showAdd() {
  editIdx.value = -1
  rf._id = null
  const d = getDefaultInbound()
  // A new inbound must never inherit reusable paths or identifiers.
  d.streamSettings.raw.request._pathsStr = genPath()
  d.streamSettings.ws.path = genPath()
  d.streamSettings.httpupgrade.path = genPath()
  d.streamSettings.xhttp.path = genPath()
  d.streamSettings.http.path = genPath()
  d.streamSettings.grpc.serviceName = genId(12)
  rf._remark = d._remark
  rf.tag = d.tag
  rf.protocol = d.protocol
  rf.listen = d.listen
  rf.port = d.port
  rf._listenType = d._listenType
  rf._socketPath = d._socketPath
  rf._socketPerm = d._socketPerm
  rf._enabled = d._enabled
  rf.settings = d.settings
  rf.streamSettings = d.streamSettings
  rf.sniffing = d.sniffing
  rf.sockopt = JSON.parse(JSON.stringify(d.sockopt))
  rf.finalmask = JSON.parse(JSON.stringify(d.finalmask))
  rf._accessDomainEnabled = d._accessDomainEnabled || false
  rf._accessDomainType = d._accessDomainType || 'direct'
  rf._directDomain = d._directDomain || ''
  rf._directPortMode = d._directPortMode || 'config'
  rf._cfDomain = d._cfDomain || ''
  rf._cfIP = d._cfIP || ''
  rf._customDomain = d._customDomain || ''
  rf._customPortMode = d._customPortMode || 'custom'
  rf._accessCustomPort = d._accessCustomPort || 443
  rf._fallbackEnabled = d._fallbackEnabled || false
  rf.fallbacks = JSON.parse(JSON.stringify(d.fallbacks || []))
  rf._wgAddressesStr = d._wgAddressesStr
  rf._wgPublicKey = ''
  rf._tunGatewayStr = d._tunGatewayStr
  rf._tunDnsStr = d._tunDnsStr
  rf._tunAutoRoutingStr = d._tunAutoRoutingStr
  // Port Hop
  rf._portHopEnabled = d._portHopEnabled
  rf._portHopMode = d._portHopMode
  rf._portHopRange = d._portHopRange
  rf._portHopStart = d._portHopStart
  rf._portHopEnd = d._portHopEnd
  rf._portHopInterface = d._portHopInterface
  rf._fwAllow = false
  rf._certBind = null
  // 新建不得继承上一个入站的 ECH / SNI 派生状态（rf 是共享 reactive 对象）。
  rf._echPublicDomain = d._echPublicDomain || ''
  rf._echSniInject = d._echSniInject === true
  rf._sniPPVersion = d._sniPPVersion === 'v1' || d._sniPPVersion === 'v2' ? d._sniPPVersion : 'v1'
  rf._echSniAutoPP = d._echSniAutoPP === true
  activeTab.value = 'basic'
  dlg.value = true
  loadFirewallStatus()
  // Auto-select: prefer local Reality server (speedtest-format domains), else random preset
  if (localRealityServers.value.length > 0) {
    // Pick first available local server
    const ls = localRealityServers.value[0]
    rf.streamSettings.reality.target = ls.target || `127.0.0.1:${ls.port}`
    // 新建默认也要走同一套生成口径：speedtest 格式优先，关闭/取不到域名才回退随机
    const count = 2 + Math.floor(Math.random() * 3)
    const used = collectUsedSnis()
    let domains = genLocalSniDomains(count, used, localSniCfg.value, randomDomain)
    if (!domains.length) domains = randomDomains(count, used)
    rf.streamSettings.reality.serverNamesStr = domains.join('\n')
    rf.streamSettings.reality.xver = 1
    // 本地 Reality 目标默认走 443 SNI 前置：自动加入 SNI 并开启 PROXY 头。
    setAutoSniEnabled(true)
  } else {
    const available = realityTargets.value.filter(t => !isSniUsed(t.sni))
    const pool = available.length > 0 ? available : realityTargets.value
    const rt = pool[Math.floor(Math.random() * pool.length)]
    rf.streamSettings.reality.target = rt.target
    rf.streamSettings.reality.serverNamesStr = rt.sni
    rf.streamSettings.reality.xver = 0
    // 公共预设按直连处理，默认不抢 443 上同名 SNI。
    setAutoSniEnabled(false)
  }
  genRealityKey(rf)
}

function showEdit(i) {
  editIdx.value = i
  // form.value[i] is already parsed, just assign directly
  const ib = form.value[i]
  rf._id = ib._id || null
  rf._remark = ib._remark || ''
  rf.tag = ib.tag || ''
  rf.protocol = ib.protocol || 'vless'
  rf.listen = ib.listen || '0.0.0.0'
  rf.port = ib.port || 0
  rf._enabled = ib._enabled !== false
  rf._listenType = ib._listenType || 'tcp'
  rf._socketPath = ib._socketPath || ''
  rf._socketPerm = ib._socketPerm || '0666'
  // ECH / SNI 派生内部字段必须逐项带回：rf 是共享 reactive 对象，漏拷会把
  // 上一个入站的开关/公共域名残留到当前编辑框（回显错，保存还会覆盖落库值）。
  rf._echPublicDomain = ib._echPublicDomain || ''
  rf._echSniInject = ib._echSniInject === true
  rf._sniPPVersion = ib._sniPPVersion === 'v1' || ib._sniPPVersion === 'v2' ? ib._sniPPVersion : 'v1'
  rf._echSniAutoPP = ib._echSniAutoPP === true
  rf.settings = JSON.parse(JSON.stringify(ib.settings || {}))
  rf.streamSettings = JSON.parse(JSON.stringify(ib.streamSettings || {}))
  rf.sniffing = JSON.parse(JSON.stringify(ib.sniffing || { enabled: false, destOverride: ['http', 'tls'], routeOnly: false }))
  rf.sockopt = JSON.parse(JSON.stringify(ib.sockopt || { _enabled: false, mark: 0, tcpFastOpen: false, tproxy: 'off', domainStrategy: '', interface: '', v6only: false, tcpKeepAliveIdle: 0, tcpKeepAliveInterval: 0, tcpUserTimeout: 10000, tcpcongestion: '', tcpMaxSeg: 1440, tcpWindowClamp: 600, tcpMptcp: false, acceptProxyProtocol: false, dialerProxy: '', addressPortStrategy: '', _trustedXffStr: '', _showHappyEyeballs: false, happyEyeballs: { tryDelayMs: 250, prioritizeIPv6: false, interleave: 1, maxConcurrentTry: 4 }, _showCustomSockopt: false, _customSockopt: [] }))
  rf.finalmask = JSON.parse(JSON.stringify(ib.finalmask || { _enabled: false, tcp: [], udp: [], quicParams: { congestion: '', bbrProfile: 'standard', debug: false, brutalUp: '200 mbps', brutalDown: '200 mbps', _showUdpHop: false, udpHop: { ports: '20000-50000', interval: '5-10' }, maxIdleTimeout: 30, keepAlivePeriod: 10, disablePathMTUDiscovery: false, maxIncomingStreams: 1024, initStreamReceiveWindow: 8388608, maxStreamReceiveWindow: 8388608, initConnectionReceiveWindow: 20971520, maxConnectionReceiveWindow: 20971520 } }))
  rf._fallbackEnabled = ib._fallbackEnabled || false
  rf.fallbacks = JSON.parse(JSON.stringify(ib.fallbacks || []))
  rf._wgAddressesStr = ib._wgAddressesStr || ''
  rf._wgPublicKey = ib._wgPublicKey || ''
  rf._tunGatewayStr = ib._tunGatewayStr || ''
  rf._tunDnsStr = ib._tunDnsStr || ''
  rf._tunAutoRoutingStr = ib._tunAutoRoutingStr || ''
  // Access Domain config
  rf._accessDomainEnabled = ib._accessDomainEnabled || false
  rf._accessDomainType = ib._accessDomainType || 'direct'
  rf._directDomain = ib._directDomain || ''
  rf._directPortMode = ib._directPortMode || 'config'
  rf._cfDomain = ib._cfDomain || ''
  rf._cfIP = ib._cfIP || ''
  rf._customDomain = ib._customDomain || ''
  rf._customPortMode = ib._customPortMode || 'custom'
  rf._accessCustomPort = ib._accessCustomPort || 443
  rf._accessTlsEnabled = ib._accessTlsEnabled ?? String(ib._accessDomainType || 'direct').startsWith('cf_')
  rf._accessTlsSni = ib._accessTlsSni || ''
  rf._accessTlsAlpn = ib._accessTlsAlpn || ''
  rf._accessTlsFingerprint = ib._accessTlsFingerprint || ''
  rf._accessTlsPath = ib._accessTlsPath || ''
  // Port Hop config
  rf._portHopEnabled = ib._portHopEnabled || false
  rf._portHopMode = ib._portHopMode || 'preset'
  rf._portHopRange = ib._portHopRange || '20000-50000'
  rf._portHopStart = ib._portHopStart || 20000
  rf._portHopEnd = ib._portHopEnd || 50000
  rf._portHopInterface = ib._portHopInterface || ''
  rf._fwAllow = !!ib._fwAllow
  // 证书中心绑定（编辑时回显「选择证书」用）
  rf._certBind = ib._certBind ? JSON.parse(JSON.stringify(ib._certBind)) : null
  activeTab.value = 'basic'
  dlg.value = true
  loadFirewallStatus()
}

// 入站实际监听的传输协议：TCP 入站不必放行 UDP，QUIC 系（hy2/tuic/kcp/quic）只放行 UDP。
function fwNetwork(ib) {
  if (!ib) return ''
  const proto = String(ib.protocol || '').toLowerCase()
  const ssNet = String(ib.streamSettings?.network || '').toLowerCase()
  if (['kcp', 'mkcp', 'quic', 'hysteria'].includes(ssNet) || ib.streamSettings?.hysteriaSettings) return 'udp'
  if (['hysteria', 'hysteria2', 'tuic', 'wireguard', 'masque', 'shadowquic'].includes(proto)) return 'udp'
  if (['socks', 'mixed', 'shadowsocks', 'ss'].includes(proto)) return 'tcp,udp'
  if (['vless', 'vmess', 'trojan', 'anytls', 'http', 'naive', 'snell', 'ssh',
    'shadowtls', 'tunnel', 'dokodemo-door', 'tun'].includes(proto)) return 'tcp'
  return ''
}

// hy/hy2 端口跳跃的端口段（客户端访问的端口），未开启返回空。
function fwPortHopRange(ib) {
  if (!ib || ib.protocol !== 'hysteria' || !ib._portHopEnabled) return ''
  return ib._portHopMode === 'preset'
    ? (ib._portHopRange || '20000-50000')
    : `${ib._portHopStart || 20000}-${ib._portHopEnd || 50000}`
}

async function saveInbound() {
  // Preserve _paused flags from existing form data when editing
  // This ensures paused users stay paused even if the edit dialog lost the flag
  if (editIdx.value >= 0 && form.value[editIdx.value]) {
    const oldIb = form.value[editIdx.value]
    const oldClients = oldIb.settings?.clients || oldIb.settings?.users || []
    const newClients = rf.settings?.clients || rf.settings?.users || []
    for (const oldUser of oldClients) {
      if (oldUser._paused) {
        const newUser = newClients.find(u => u.email === oldUser.email)
        if (newUser) {
          newUser._paused = true
        }
      }
    }
  }

  // Server Names（Reality SNI）互斥校验：同一节点内不能重复、跨节点允许重复
  // （SNI 路由只在单机内需要区分）。只拦截「本次新增的重复」，存量重复不阻塞编辑，
  // 与后端 inboundconfig.checkServerNamesConflict 口径一致。
  if (rf.streamSettings?.security === 'reality') {
    const mySnis = splitNames(rf.streamSettings?.reality?.serverNamesStr)
    if (mySnis.length) {
      const self = selfInbound.value
      const usedByOthers = usedByOthersMap(self)
      const dups = findNewConflicts(mySnis, self ? snisOfInbound(self) : [], usedByOthers)
      if (dups.length) {
        const details = dups.map(s => t('protoHint.xrayIn.sniUsedBy', { sni: s, by: usedByOthers.get(s) })).join(t('common.listSeparator'))
        ElMessage.error(t('protoCenter.reality.serverNamesConflict') + ': ' + details)
        return
      }
    }
  }

  // Build config for database (with relative paths)
  // Unix Socket 不监听 TCP 端口：强制关闭放行标记，避免重启恢复时误加规则
  if (rf._listenType === 'sock') rf._fwAllow = false
  const ib = buildInbound(rf, false)
  // Build config for API call (with absolute paths)
  const apiConfig = buildInbound(rf, true)
  // 传输不是 raw/tcp 时清掉 vision（非法组合会整条连不上）。
  if (stripIncompatibleVisionFlow(ib) || stripIncompatibleVisionFlow(apiConfig)) {
    ElMessage.warning(t('singbox.users.flowRawOnly'))
  }

  // Store the full inbound object as config_json
  const configJson = { ...ib }
  delete configJson._remark
  delete configJson._enabled
  delete configJson._id
  // Persist server public key (derived from secretKey) for display on reload
  if (ib.protocol === 'wireguard' && rf._wgPublicKey) {
    configJson._wgPublicKey = rf._wgPublicKey
  }

  const payload = {
    core_type: props.coreType || 'xray',
    remark: ib._remark || ib.tag || '',
    protocol: ib.protocol,
    tag: ib.tag,
    // ib 已是 buildInbound 的结果，listen 就是最终值（不要再 effectiveListen 一次）
    listen: ib.listen || effectiveListen(ib),
    port: ib.port || 0,
    enabled: ib._enabled !== false,
    config_json: configJson,
  }
  try {
    if (editIdx.value >= 0 && form.value[editIdx.value]._id) {
      await client.put(`${nodeBase.value}/inbound-configs/${form.value[editIdx.value]._id}`, payload)
    } else {
      await client.post(`${nodeBase.value}/inbound-configs`, payload)
    }

    // Apply to running xray via gRPC (no restart) - use absolute paths
    try {
      // 不做「先查进程状态」的门禁：远程节点的状态来自 Agent 缓存，刚重启时会
      // 误报 stopped。直接尝试热更，失败后再按真实进程状态给提示。
      const apiJson = { ...apiConfig }
      delete apiJson._remark
      delete apiJson._enabled
      delete apiJson._id
      // Remove internal fields before sending to xray
      delete apiJson._accessDomain
      delete apiJson._portHop
      delete apiJson._fwAllow
      delete apiJson._wgPublicKey
      delete apiJson._listenType
      delete apiJson._certBind
      // ECH / SNI 派生相关内部字段：只落库，不能下发到核心
      delete apiJson._echPublicDomain
      delete apiJson._echSniInject
      delete apiJson._echSniAutoPP
      delete apiJson._sniPPVersion
      delete apiJson._autoSni
      delete apiJson._autoSniProxy
      // Only remove existing inbound when editing (not creating new)
      if (editIdx.value >= 0 && form.value[editIdx.value]._id) {
        try {
          await client.delete(`${nodeBase.value}/xray/control/inbound/${apiJson.tag}`, { suppressErrorMessage: true })
        } catch {}
      }
      // Add new inbound only if enabled
      if (rf._enabled !== false) {
        await client.post(`${nodeBase.value}/xray/control/inbound`, { inbound: apiJson }, { suppressErrorMessage: true })
        // Safety net: remove any paused users from xray runtime that might have slipped through
        const allClients = rf.settings?.clients || rf.settings?.users || []
        for (const u of allClients) {
          if (u._paused && u.email) {
            try {
              await client.delete(`${nodeBase.value}/xray/control/inbound/${apiJson.tag}/user/${encodeURIComponent(u.email)}`, { suppressErrorMessage: true })
            } catch {}
          }
        }
      }
    } catch (xrayErr) {
      console.warn('Failed to apply to xray runtime:', xrayErr)
      // Don't fail the whole operation if xray apply fails
      await notifyXrayRuntimeApplyFailure(xrayErr, t('protoCenter.inbounds.savedToDb'), client, props.serverId)
    }

    // Auto-manage firewall rules for port hopping
    if (rf.protocol === 'hysteria') {
      const isEnabled = rf._portHopEnabled || false
      const newPortRange = rf._portHopMode === 'preset' ? rf._portHopRange : `${rf._portHopStart}-${rf._portHopEnd}`
      const newIface = rf._portHopInterface || ''

      if (editIdx.value >= 0) {
        // Editing existing inbound
        const oldIb = form.value[editIdx.value]
        const wasEnabled = oldIb?._portHopEnabled || false
        const oldPortRange = oldIb?._portHopMode === 'preset'
          ? (oldIb?._portHopRange || '20000-50000')
          : `${oldIb?._portHopStart || 20000}-${oldIb?._portHopEnd || 50000}`
        const oldIface = oldIb?._portHopInterface || ''
        const oldPort = oldIb?.port || 0

        if (wasEnabled && !isEnabled) {
          // Port hop disabled: remove old firewall rule
          try {
            await client.post(`${nodeBase.value}/xray/control/firewall/remove`, {
              port_range: oldPortRange,
              target_port: oldPort,
              interface: oldIface
            })
          } catch (fwErr) {
            console.warn('Failed to remove firewall rules:', fwErr)
          }
        } else if (isEnabled && !wasEnabled) {
          // Port hop enabled: apply new firewall rule
          try {
            await client.post(`${nodeBase.value}/xray/control/firewall/apply`, {
              port_range: newPortRange || '20000-50000',
              target_port: rf.port,
              interface: newIface
            })
          } catch (fwErr) {
            ElMessage.error(fwErr?.response?.data?.message || t('protoHint.inbounds.portHopFwFailed'))
          }
        } else if (isEnabled && wasEnabled) {
          // Port hop stayed enabled: check if port range, target port, or interface changed
          const configChanged = oldPortRange !== (newPortRange || '20000-50000') ||
            oldPort !== rf.port || oldIface !== newIface
          if (configChanged) {
            // Remove old rule then apply new rule
            try {
              await client.post(`${nodeBase.value}/xray/control/firewall/remove`, {
                port_range: oldPortRange,
                target_port: oldPort,
                interface: oldIface
              })
            } catch (fwErr) {
              console.warn('Failed to remove old firewall rules:', fwErr)
            }
            try {
              await client.post(`${nodeBase.value}/xray/control/firewall/apply`, {
                port_range: newPortRange || '20000-50000',
                target_port: rf.port,
                interface: newIface
              })
            } catch (fwErr) {
              console.warn('Failed to apply new firewall rules:', fwErr)
            }
          }
        }
      } else if (isEnabled) {
        // New inbound with port hopping enabled: apply firewall rule
        try {
          await client.post(`${nodeBase.value}/xray/control/firewall/apply`, {
            port_range: newPortRange || '20000-50000',
            target_port: rf.port,
            interface: newIface
          })
        } catch (fwErr) {
          console.warn('Failed to apply firewall rules:', fwErr)
        }
      }
    }

    // 使用入站端口 / 动态端口（端口跳跃）时，按需创建防火墙放行规则。
    // hy2 端口跳跃：监听端口和端口段都要放行（客户端访问的是端口段，DNAT 到监听端口）。
    // Unix Socket 不监听 TCP 端口：不创建，且从 TCP 改过来时要把旧端口的规则撤掉。
    {
      const oldIb = editIdx.value >= 0 ? form.value[editIdx.value] : null
      const oldSock = oldIb?._listenType === 'sock'
      const newSock = rf._listenType === 'sock'
      const oldAllow = !!oldIb?._fwAllow
      const oldPort = oldIb?.port || 0
      const newPort = rf.port || 0
      const oldRange = fwPortHopRange(oldIb)
      const newRange = fwPortHopRange(rf)
      const wantAllow = !newSock && !!rf._fwAllow && newPort > 0
      // 端口改了 / 端口段改了（或 TCP↔Socket 切换）都要先删旧规则再加新规则
      const portChanged = oldPort !== newPort
      const rangeChanged = oldRange !== newRange
      try {
        if (oldAllow && oldPort > 0 && (oldSock || !wantAllow || portChanged || rangeChanged)) {
          await client.post(`${nodeBase.value}/firewall/remove-port`, {
            port: oldPort,
            port_range: oldRange || undefined,
            network: oldRange ? 'udp' : (fwNetwork(oldIb) || undefined),
          })
        }
        if (wantAllow && (!oldAllow || oldSock || portChanged || rangeChanged)) {
          await client.post(`${nodeBase.value}/firewall/allow-port`, {
            port: newPort,
            port_range: newRange || undefined,
            network: newRange ? 'udp' : (fwNetwork(rf) || undefined),
          })
        }
      } catch (fwErr) {
        // 放行失败要让用户看到（否则以为保存成功、客户端却连不上）
        ElMessage.error(fwErr?.response?.data?.message || t('protoHint.inbounds.firewallFailed'))
      }
    }

    ElMessage.success(t('common.success'))
    dlg.value = false
    await loadInbounds()
  } catch (e) {
    console.error('Save inbound failed:', e)
    ElMessage.error(e?.response?.data?.message || t('common.failed'))
  }
}

async function toggleEnabled(row) {
  const i = realIndex(row)
  const ib = form.value[i]
  if (!ib || !ib._id) return
  const configJson = buildInbound(ib)
  delete configJson._remark
  delete configJson._enabled
  delete configJson._id
  try {
    await client.put(`${nodeBase.value}/inbound-configs/${ib._id}`, {
      core_type: props.coreType || 'xray',
      remark: ib._remark || '',
      protocol: ib.protocol,
      tag: ib.tag,
      listen: effectiveListen(ib),
      port: ib.port || 0,
      enabled: ib._enabled,
      config_json: configJson,
    })

    // Apply to running xray via gRPC. 是否在运行由热更结果决定，不再先查 process-status：
    // 远程节点的状态来自 Agent 心跳缓存，核心刚重启时会误报 stopped，导致热更被跳过。
    try {
      if (ib._enabled) {
        // Enable: add inbound to xray runtime
        const apiConfig = buildInbound(ib, true)
        delete apiConfig._remark
        delete apiConfig._enabled
        delete apiConfig._id
        delete apiConfig._accessDomain
        delete apiConfig._portHop
        delete apiConfig._wgPublicKey
        delete apiConfig._listenType
        // Remove existing first to avoid duplicate
        try {
          await client.delete(`${nodeBase.value}/xray/control/inbound/${ib.tag}`, { suppressErrorMessage: true })
        } catch {}
        await client.post(`${nodeBase.value}/xray/control/inbound`, { inbound: apiConfig }, { suppressErrorMessage: true })
        // Safety net: remove any paused users from xray runtime
        const allClients = xrayUsersOf(ib)
        for (const u of allClients) {
          if (u._paused && u.email) {
            try {
              await client.delete(`${nodeBase.value}/xray/control/inbound/${ib.tag}/user/${encodeURIComponent(u.email)}`, { suppressErrorMessage: true })
            } catch {}
          }
        }
        // Apply firewall rules if port hopping is enabled
        if (ib.protocol === 'hysteria' && ib._portHopEnabled) {
          const portRange = ib._portHopMode === 'preset'
            ? (ib._portHopRange || '20000-50000')
            : `${ib._portHopStart || 20000}-${ib._portHopEnd || 50000}`
          try {
            await client.post(`${nodeBase.value}/xray/control/firewall/apply`, {
              port_range: portRange,
              target_port: ib.port || 0,
              interface: ib._portHopInterface || ''
            })
          } catch (fwErr) {
            console.warn('Failed to apply firewall rules on enable:', fwErr)
          }
        }
        // Unix Socket 不监听 TCP 端口，不创建放行规则；hy 端口跳跃要连端口段一起放行
        if (ib._listenType !== 'sock' && ib._fwAllow && (ib.port || 0) > 0) {
          const range = fwPortHopRange(ib)
          try {
            await client.post(`${nodeBase.value}/firewall/allow-port`, {
              port: ib.port,
              port_range: range || undefined,
              network: range ? 'udp' : (fwNetwork(ib) || undefined),
            })
          } catch (fwErr) {
            console.warn('Failed to allow inbound port on enable:', fwErr)
          }
        }
      } else {
        // Disable: remove inbound from xray runtime
        await client.delete(`${nodeBase.value}/xray/control/inbound/${ib.tag}`, { suppressErrorMessage: true })
        // Remove firewall rules if port hopping was enabled
        if (ib.protocol === 'hysteria' && ib._portHopEnabled) {
          const portRange = ib._portHopMode === 'preset'
            ? (ib._portHopRange || '20000-50000')
            : `${ib._portHopStart || 20000}-${ib._portHopEnd || 50000}`
          try {
            await client.post(`${nodeBase.value}/xray/control/firewall/remove`, {
              port_range: portRange,
              target_port: ib.port || 0,
              interface: ib._portHopInterface || ''
            })
          } catch (fwErr) {
            console.warn('Failed to remove firewall rules on disable:', fwErr)
          }
        }
        if (ib._fwAllow && (ib.port || 0) > 0) {
          const range = fwPortHopRange(ib)
          try {
            await client.post(`${nodeBase.value}/firewall/remove-port`, {
              port: ib.port,
              port_range: range || undefined,
              network: range ? 'udp' : (fwNetwork(ib) || undefined),
            })
          } catch (fwErr) {
            console.warn('Failed to remove inbound port allow rule on disable:', fwErr)
          }
        }
      }
    } catch (xrayErr) {
      console.warn('Failed to apply toggle to xray runtime:', xrayErr)
      await notifyXrayRuntimeApplyFailure(xrayErr, t('protoCenter.inbounds.savedToDb'), client, props.serverId)
    }

    ElMessage.success(ib._enabled ? t('common.enabled') : t('common.disabled'))
  } catch (e) {
    ib._enabled = !ib._enabled
    ElMessage.error(t('common.failed'))
  }
}

async function rmInbound(i) {
  const ib = form.value[i]
  if (ib._id) {
    try { await client.delete(`${nodeBase.value}/inbound-configs/${ib._id}`) } catch {}
  }
  // Also remove from xray runtime
  if (ib.tag) {
    try {
      await client.delete(`${nodeBase.value}/xray/control/inbound/${ib.tag}`, { suppressErrorMessage: true })
    } catch (e) {
      await notifyXrayRuntimeApplyFailure(e, t('protoCenter.inbounds.deletedFromDb'), client, props.serverId)
    }
  }
  // Remove firewall rules if port hopping was enabled
  if (ib.protocol === 'hysteria' && ib._portHopEnabled) {
    const portRange = ib._portHopMode === 'preset'
      ? (ib._portHopRange || '20000-50000')
      : `${ib._portHopStart || 20000}-${ib._portHopEnd || 50000}`
    try {
      await client.post(`${nodeBase.value}/xray/control/firewall/remove`, {
        port_range: portRange,
        target_port: ib.port || 0,
        interface: ib._portHopInterface || ''
      })
    } catch (fwErr) {
      console.warn('Failed to remove firewall rules on delete:', fwErr)
    }
  }
  // 使用入站端口时创建的防火墙放行规则，删除入站时一并撤销
  if (ib._fwAllow && (ib.port || 0) > 0) {
    const range = fwPortHopRange(ib)
    try {
      await client.post(`${nodeBase.value}/firewall/remove-port`, {
        port: ib.port,
        port_range: range || undefined,
        network: range ? 'udp' : (fwNetwork(ib) || undefined),
      })
    } catch (fwErr) {
      console.warn('Failed to remove firewall allow rule on delete:', fwErr)
    }
  }
  form.value.splice(i, 1)
  ElMessage.success(t('common.success'))
}

async function loadInbounds() {
  try {
    const data = await client.get(`${nodeBase.value}/inbound-configs`, { params: { core_type: props.coreType || 'xray' } })
    form.value = (data || []).map(item => {
      const cfg = typeof item.config_json === 'string' ? JSON.parse(item.config_json) : (item.config_json || {})
      // listen / port 存在表列上，不在 config_json 里 —— 不合并的话编辑框会显示
      // 0.0.0.0 + 端口 1（被 input-number 的 min 夹住），且监听方式恒为 TCP。
      // protocol / tag 是表列（config_json 里的副本可能过期）：必须以表列为准，
      // 否则回显和保存会把旧协议（常见是 vless）写回去。
      const parsed = parseInbound({
        ...cfg,
        protocol: item.protocol || cfg.protocol,
        tag: item.tag || cfg.tag,
        listen: item.listen ?? cfg.listen,
        port: item.port ?? cfg.port,
      })
      // Use remark from API response (stored separately in DB)
      if (item.remark) {
        parsed._remark = item.remark
      }
      return { ...parsed, _id: item.id, _enabled: item.enabled }
    })
  } catch { form.value = [] }
  emit()
  // 列表刷新（保存后 / 重载）也要回显证书关联：证书列表可能已经在内存里，
  // 不重新匹配的话 parseInbound 的 _certId 一直是空 → 再打开编辑下拉又空着。
  matchCertIds()
}

function emit() { emitFn('saved', form.value) }

onMounted(() => {
  // ⚠ 这两件事都会让 `form.value` / `certList` 就绪 ✓，而它们是并发的 ✗ ——
  // 谁先回来都要能正确回显 ✓，所以两边完成后都调一次 matchCertIds() ✓（幂等 ✓）。
  loadInbounds().then(() => matchCertIds()); loadCertList(); loadTargets(); loadLocalSni(); loadLocalRealityServers(); loadInterfaces(); fetchXrayStats(); loadDataDir(); loadCFDomains(); loadCFIPEntries()
  prefetchFreePort(props.serverId) // 预热空闲端口，新建入站时不再撞已有端口
  loadServerNameUsage() // 该节点已占用的 Server Names（含另一核心），用于标记与互斥
  loadPortHopRules() // 该节点已用的端口跳跃段，用于标记冲突段
})
</script>

<style scoped>
.inbound-item { background: var(--el-fill-color-light); border-radius: 6px; padding: 12px; margin-bottom: 8px; }
.user-item { background: var(--el-fill-color); border-radius: 4px; padding: 8px; margin-bottom: 8px; border: 1px solid var(--el-border-color-lighter); }
:deep(.el-dialog__body) { max-height: calc(100vh - 200px); overflow-y: auto; }
</style>
