<template>
  <div>
    <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:16px">
      <div>
        <span style="font-size:15px;font-weight:600">{{ t('singbox.protocol.endpoint.title') }}</span>
        <span style="font-size:12px;color:#909399;margin-left:8px">{{ t('singbox.protocol.endpoint.subtitle') }}</span>
      </div>
      <el-button size="small" type="primary" @click="showAdd">{{ t('singbox.protocol.endpoint.add') }}</el-button>
    </div>

    <!-- Hint -->
    <div style="background:#f0f9eb;border-radius:6px;padding:8px 12px;margin-bottom:16px;font-size:12px;color:#67c23a">
      <el-icon style="vertical-align:middle"><InfoFilled /></el-icon>
      {{ t('singbox.protocol.endpoint.hint') }}
    </div>

    <!-- Table -->
    <el-table v-if="!isMobile" :data="epPaged" stripe style="width:100%" size="small">
      <el-table-column label="#" width="50" align="right">
        <template #default="{ $index }"><span style="font-size:11px;opacity:0.6">{{ (epPage - 1) * epSize + $index + 1 }}</span></template>
      </el-table-column>
      <el-table-column :label="t('common.actions')" width="70" align="center">
        <template #default="{ row }">
          <el-dropdown trigger="click" @command="(cmd) => handleAction(cmd, row)">
            <el-icon style="font-size:18px;cursor:pointer"><MoreFilled /></el-icon>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="edit"><el-icon><Edit /></el-icon> {{ t('common.edit') }}</el-dropdown-item>
                <el-dropdown-item command="delete" divided><span style="color:#f56c6c"><el-icon><Delete /></el-icon> {{ t('common.delete') }}</span></el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </template>
      </el-table-column>
      <el-table-column :label="t('common.enabled')" width="60" align="center">
        <template #default="{ row }">
          <el-switch v-model="row._enabled" size="small" @change="toggleEnabled(row)" />
        </template>
      </el-table-column>
      <el-table-column :label="t('singbox.protocol.endpoint.tag')" min-width="120" show-overflow-tooltip>
        <template #default="{row}"><span style="font-weight:600">{{ row.tag || '-' }}</span></template>
      </el-table-column>
      <el-table-column :label="t('singbox.protocol.endpoint.type')" width="100" align="center">
        <template #default="{row}"><el-tag size="small">{{ row.type || 'wireguard' }}</el-tag></template>
      </el-table-column>
      <el-table-column :label="t('singbox.protocol.endpoint.listenPort')" width="90" align="center">
        <template #default="{row}"><span>{{ row.listen_port || '-' }}</span></template>
      </el-table-column>
      <el-table-column :label="t('singbox.protocol.endpoint.address')" min-width="160" show-overflow-tooltip>
        <template #default="{row}"><span style="font-size:12px">{{ (row.address || []).join?.(', ') || row.address || '-' }}</span></template>
      </el-table-column>
      <el-table-column :label="t('singbox.protocol.endpoint.publicKey')" min-width="200" show-overflow-tooltip>
        <template #default="{row}">
          <span style="font-size:11px;font-family:monospace">{{ row.public_key ? row.public_key.substring(0, 20) + '...' : '-' }}</span>
        </template>
      </el-table-column>
      <el-table-column :label="t('singbox.protocol.endpoint.peers')" width="70" align="center">
        <template #default="{row}">{{ row.peers?.length || 0 }}</template>
      </el-table-column>
    </el-table>
    <MobileCards v-else :rows="epPaged" title-field="tag" :fields="sbEndpointCardFields">
      <template #actions="{ row }">
        <el-switch v-model="row._enabled" size="small" @change="toggleEnabled(row)" />
        <el-dropdown trigger="click" @command="(cmd) => handleAction(cmd, row)">
          <el-icon style="font-size:18px;cursor:pointer"><MoreFilled /></el-icon>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="edit"><el-icon><Edit /></el-icon> {{ t('common.edit') }}</el-dropdown-item>
              <el-dropdown-item command="delete" divided><span style="color:#f56c6c"><el-icon><Delete /></el-icon> {{ t('common.delete') }}</span></el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </template>
    </MobileCards>
    <PaginationBar v-model:page="epPage" v-model:page-size="epSize" :total="epTotal" />
    <div v-if="!form.length" style="text-align:center;color:#909399;padding:24px">{{ t('singbox.protocol.endpoint.noEndpoints') }}</div>

    <!-- Edit Dialog -->
    <el-dialog v-model="dlg" :title="editIdx >= 0 ? t('singbox.protocol.endpoint.edit') : t('singbox.protocol.endpoint.add')" width="900" :close-on-click-modal="false" top="3vh">
      <el-tabs v-model="activeTab" type="border-card" style="min-height:520px">
        <!-- ========== Basic Tab ========== -->
        <el-tab-pane :label="t('singbox.protocol.endpoint.tabs.basic')" name="basic">
          <el-form label-width="150px" label-position="left">
            <el-form-item :label="t('singbox.protocol.endpoint.type')">
              <el-select v-model="rf.type" style="width:100%" @change="onTypeChange">
                <el-option v-for="tp in ENDPOINT_TYPES" :key="tp" :label="ENDPOINT_TYPE_LABELS[tp] || tp" :value="tp" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('protoCenter.inbounds.remark')">
              <el-input v-model="rf._remark" @change="onRemarkChange" />
            </el-form-item>
            <el-form-item :label="t('singbox.listen.tag')">
              <el-input v-model="rf.tag" />
            </el-form-item>

            <!-- ===== WireGuard ===== -->
            <template v-if="rf.type === 'wireguard'">
              <el-divider content-position="left">{{ t('singbox.protocol.endpoint.networkSection') }}</el-divider>
              <el-form-item :label="t('singbox.protocol.endpoint.listenPort')">
                <el-input-number v-model="rf.listen_port" :min="0" :max="65535" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.address')">
                <el-input v-model="rf._addressStr" :placeholder="t('singbox.protocol.wireguard.addressPlaceholder')" @change="onAddressChange" />
                <div class="hint">{{ t('singbox.protocol.endpoint.addressHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.mtu')">
                <el-input-number v-model="rf.mtu" :min="0" />
                <span class="hint">{{ t('singbox.protocol.wireguard.mtuHint') }}</span>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.workers')">
                <el-input-number v-model="rf.workers" :min="0" />
                <span class="hint">{{ t('singbox.protocol.endpoint.workersHint') }}</span>
              </el-form-item>
              <el-divider content-position="left">{{ t('singbox.protocol.endpoint.udpSection') }}</el-divider>
              <el-form-item :label="t('singbox.protocol.endpoint.udpTimeout')">
                <el-input v-model="rf.udp_timeout" placeholder="5m" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.udpMapping')">
                <el-select v-model="rf.udp_mapping" style="width:100%" clearable>
                  <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                  <el-option label="endpoint_independent" value="endpoint_independent" />
                  <el-option label="address_dependent" value="address_dependent" />
                  <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.udpFiltering')">
                <el-select v-model="rf.udp_filtering" style="width:100%" clearable>
                  <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                  <el-option label="endpoint_independent" value="endpoint_independent" />
                  <el-option label="address_dependent" value="address_dependent" />
                  <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.udpNatMax')">
                <el-input-number v-model="rf.udp_nat_max" :min="0" />
                <span class="hint">{{ t('singbox.protocol.endpoint.udpNatMaxHint') }}</span>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.system')">
                <el-switch v-model="rf.system" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.name')">
                <div style="width:100%">
                  <el-input v-model="rf.name" :maxlength="IFACE_NAME_MAX_LEN" />
                  <div class="hint">{{ t('singbox.protocol.endpoint.nameHint') }}</div>
                </div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.onDemand')">
                <el-switch v-model="rf.on_demand" />
              </el-form-item>
            </template>

            <!-- ===== Tailscale ===== -->
            <template v-if="rf.type === 'tailscale'">
              <el-form-item :label="t('singbox.protocol.endpoint.ts.authKey')">
                <el-input v-model="rf.auth_key" :placeholder="t('singbox.protocol.endpoint.ts.authKeyPlaceholder')" show-password />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.controlUrl')">
                <el-input v-model="rf.control_url" :placeholder="t('singbox.protocol.endpoint.ts.controlUrlPlaceholder')" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.hostname')">
                <el-input v-model="rf.hostname" :placeholder="t('singbox.protocol.endpoint.ts.hostnamePlaceholder')" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.ephemeral')">
                <el-switch v-model="rf.ephemeral" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.acceptRoutes')">
                <el-switch v-model="rf.accept_routes" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.exitNode')">
                <el-input v-model="rf.exit_node" :placeholder="t('singbox.protocol.endpoint.ts.exitNodePlaceholder')" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.exitNodeAllowLan')">
                <el-switch v-model="rf.exit_node_allow_lan_access" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.advertiseRoutes')">
                <el-input v-model="rf._advertiseRoutesStr" placeholder="10.0.0.0/8, 192.168.0.0/24" @change="onAdvertiseRoutesChange" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.advertiseTags')">
                <el-input v-model="rf._advertiseTagsStr" placeholder="tag:server,tag:prod" @change="onAdvertiseTagsChange" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.advertiseExitNode')">
                <el-switch v-model="rf.advertise_exit_node" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.listenPort')">
                <el-input-number v-model="rf.listen_port" :min="0" :max="65535" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.relayServerPort')">
                <el-input-number v-model="rf.relay_server_port" :min="0" :max="65535" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.relayServerStaticEndpoints')">
                <el-input v-model="rf._relayServerStaticEndpointsStr" placeholder="v6:[...]:port, relay.example.com:443" @change="relayStaticEndpointsChange" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.systemInterface')">
                <el-switch v-model="rf.system_interface" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.systemInterfaceName')">
                <div style="width:100%">
                  <el-input v-model="rf.system_interface_name" :maxlength="IFACE_NAME_MAX_LEN" />
                  <div class="hint">{{ t('singbox.protocol.endpoint.nameHint') }}</div>
                </div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.systemInterfaceMtu')">
                <el-input-number v-model="rf.system_interface_mtu" :min="0" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.udpTimeout')">
                <el-input v-model="rf.udp_timeout" placeholder="5m" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.sshServer')">
                <el-switch v-model="rf.ssh_server" />
              </el-form-item>
              <template v-if="rf.ssh_server">
                <el-form-item :label="t('singbox.protocol.endpoint.ts.sshDisablePty')">
                  <el-switch v-model="rf.ssh_disable_pty" />
                </el-form-item>
                <el-form-item :label="t('singbox.protocol.endpoint.ts.sshDisableSftp')">
                  <el-switch v-model="rf.ssh_disable_sftp" />
                </el-form-item>
                <el-form-item :label="t('singbox.protocol.endpoint.ts.sshDisableForwarding')">
                  <el-switch v-model="rf.ssh_disable_forwarding" />
                </el-form-item>
              </template>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.taildropDirectory')">
                <el-input v-model="rf.taildrop_directory" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.stateDirectory')">
                <el-input v-model="rf.state_directory" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.onDemand')">
                <el-switch v-model="rf.on_demand" />
              </el-form-item>
              <el-collapse>
                <el-collapse-item :title="t('singbox.protocol.endpoint.masque.dialSection')">
                  <EndpointDialFields :model="rf" :server-id="serverId" />
                </el-collapse-item>
              </el-collapse>
              <el-form-item :label="t('singbox.protocol.endpoint.name')">
                <el-input v-model="rf.name" />
              </el-form-item>
            </template>

            <!-- ===== OpenConnect ===== -->
            <template v-if="rf.type === 'openconnect'">
              <el-divider content-position="left">{{ t('singbox.protocol.endpoint.oc.serverConfig') }}</el-divider>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.server')">
                <el-input v-model="rf.server" :placeholder="t('singbox.protocol.endpoint.oc.serverPlaceholder')" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.username')">
                <el-input v-model="rf.username" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.password')">
                <el-input v-model="rf.password" show-password />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.authGroup')">
                <el-input v-model="rf.auth_group" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.flavor')">
                <el-select v-model="rf.flavor" style="width:100%">
                  <el-option label="anyconnect" value="anyconnect" />
                  <el-option label="nc" value="nc" />
                  <el-option label="gp" value="gp" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.userAgent')">
                <el-input v-model="rf.user_agent" :placeholder="t('singbox.protocol.endpoint.oc.userAgentPlaceholder')" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.reported_os')">
                <el-select v-model="rf.reported_os" style="width:100%" allow-create>
                  <el-option label="Windows" value="win" />
                  <el-option label="Mac OS X" value="mac" />
                  <el-option label="Linux" value="linux" />
                  <el-option label="Android" value="android" />
                  <el-option label="iOS" value="ios" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.cookie')">
                <el-input v-model="rf.cookie" show-password />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.version')">
                <el-input v-model="rf.version" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.localHostname')">
                <el-input v-model="rf.local_hostname" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.system')">
                <el-switch v-model="rf.system" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.name')">
                <el-input v-model="rf.name" />
              </el-form-item>

              <!-- OpenConnect Token settings -->
              <el-collapse>
                <el-collapse-item :title="t('singbox.protocol.endpoint.oc.token') || 'Token Settings'">
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tokenMode')">
                    <el-input v-model="rf.token.mode" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tokenSecret')">
                    <el-input v-model="rf.token.secret" show-password />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tokenSecretPath')">
                    <el-input v-model="rf.token.secret_path" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tokenPin')">
                    <el-input v-model="rf.token.pin" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tokenPassword')">
                    <el-input v-model="rf.token.password" show-password />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tokenDeviceId')">
                    <el-input v-model="rf.token.device_id" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tokenCounter')">
                    <el-input-number v-model="rf.token.counter" :min="0" />
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.oc.mobile') || 'Mobile Device'">
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.mobilePlatformVersion')">
                    <el-input v-model="rf.mobile_platform_version" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.mobileDeviceType')">
                    <el-input v-model="rf.mobile_device_type" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.mobileDeviceUniqueId')">
                    <el-input v-model="rf.mobile_device_unique_id" />
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.oc.advancedOptions') || 'Advanced Options'">
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.noUDP')">
                    <el-switch v-model="rf.no_udp" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.dtlsLocalPort')">
                    <el-input-number v-model="rf.dtls_local_port" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.compressionDisabled')">
                    <el-switch v-model="rf.compression_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.compressionMode')">
                    <el-input v-model="rf.compression_mode" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.ipv6Disabled')">
                    <el-switch v-model="rf.ipv6_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.httpKeepaliveDisabled')">
                    <el-switch v-model="rf.http_keepalive_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.xmlPostDisabled')">
                    <el-switch v-model="rf.xml_post_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.externalAuthDisabled')">
                    <el-switch v-model="rf.external_auth_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.passwordAuthDisabled')">
                    <el-switch v-model="rf.password_authentication_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tcpKeepAliveEnabled')">
                    <el-switch v-model="rf.tcp_keep_alive_enabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.pfs')">
                    <el-switch v-model="rf.pfs" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.mtu')">
                    <el-input-number v-model="rf.mtu" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.baseMtu')">
                    <el-input-number v-model="rf.base_mtu" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.dpdInterval')">
                    <el-input v-model="rf.dpd_interval" placeholder="300s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.reconnectTimeout')">
                    <el-input v-model="rf.reconnect_timeout" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.trojanInterval')">
                    <el-input v-model="rf.trojan_interval" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.queueLength')">
                    <el-input-number v-model="rf.queue_length" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.allowInsecureCrypto')">
                    <el-switch v-model="rf.allow_insecure_crypto" />
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.oc.tls') || 'TLS Settings'">
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsInsecure')">
                    <el-switch v-model="rf.tls_insecure" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsServerName')">
                    <el-input v-model="rf.tls_server_name" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsPeerFingerprint')">
                    <el-input v-model="rf.tls_peer_fingerprint" placeholder="xx:xx:xx:..." />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsSystemTrustDisabled')">
                    <el-switch v-model="rf.tls_system_trust_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsCert')">
                    <el-input v-model="rf.tls_certificate_authority" type="textarea" :rows="3" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsCertPath')">
                    <el-input v-model="rf.tls_certificate_authority_path" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsClientCert')">
                    <el-input v-model="rf.tls_client_certificate" type="textarea" :rows="3" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsClientCertPath')">
                    <el-input v-model="rf.tls_client_certificate_path" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsClientKey')">
                    <el-input v-model="rf.tls_client_key" type="textarea" :rows="3" show-password />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsClientKeyPath')">
                    <el-input v-model="rf.tls_client_key_path" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsClientKeyPassword')">
                    <el-input v-model="rf.tls_client_key_password" show-password />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsMcaCert')">
                    <el-input v-model="rf.tls_mca_certificate" type="textarea" :rows="3" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsMcaCertPath')">
                    <el-input v-model="rf.tls_mca_certificate_path" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsMcaKey')">
                    <el-input v-model="rf.tls_mca_key" type="textarea" :rows="3" show-password />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsMcaKeyPath')">
                    <el-input v-model="rf.tls_mca_key_path" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsMcaKeyPassword')">
                    <el-input v-model="rf.tls_mca_key_password" show-password />
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.oc.tnccCerts')">
                  <div v-for="(c, ci) in (rf.tncc_certificates || [])" :key="ci" class="peer-item">
                    <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px">
                      <span style="font-weight:600">#{{ ci + 1 }}</span>
                      <el-button size="small" type="danger" text @click="rf.tncc_certificates.splice(ci,1)">{{ t('common.delete') }}</el-button>
                    </div>
                    <el-form label-width="140px" label-position="left" size="small">
                      <el-form-item :label="t('singbox.protocol.endpoint.oc.tnccCertPath')">
                        <el-input v-model="c.certificate_path" />
                      </el-form-item>
                      <el-form-item :label="t('singbox.protocol.endpoint.oc.tnccCert')">
                        <el-input v-model="c.certificate" type="textarea" :rows="2" />
                      </el-form-item>
                    </el-form>
                  </div>
                  <el-button size="small" @click="rf.tncc_certificates.push({ certificate: '', certificate_path: '' })">+ {{ t('singbox.protocol.endpoint.oc.tnccCerts') }}</el-button>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.oc.formEntries')">
                  <div v-for="(f, fi) in (rf.form_entries || [])" :key="fi" class="peer-item">
                    <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px">
                      <span style="font-weight:600">#{{ fi + 1 }}</span>
                      <el-button size="small" type="danger" text @click="rf.form_entries.splice(fi,1)">{{ t('common.delete') }}</el-button>
                    </div>
                    <el-form label-width="140px" label-position="left" size="small">
                      <el-form-item :label="t('singbox.protocol.endpoint.oc.formId')">
                        <el-input v-model="f.form_id" />
                      </el-form-item>
                      <el-form-item :label="t('singbox.protocol.endpoint.oc.submissionKey')">
                        <el-input v-model="f.submission_key" />
                      </el-form-item>
                      <el-form-item :label="t('singbox.protocol.endpoint.oc.formName')">
                        <el-input v-model="f.name" />
                      </el-form-item>
                      <el-form-item :label="t('singbox.protocol.endpoint.oc.formValue')">
                        <el-input v-model="f.value" />
                      </el-form-item>
                      <el-form-item :label="t('singbox.protocol.endpoint.oc.formPromote')">
                        <el-switch v-model="f.promote" />
                      </el-form-item>
                    </el-form>
                  </div>
                  <el-button size="small" @click="rf.form_entries.push({ form_id: '', submission_key: '', name: '', value: '', promote: false })">+ {{ t('singbox.protocol.endpoint.oc.formEntries') }}</el-button>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.udpSection')">
                  <el-form-item :label="t('singbox.protocol.endpoint.udpTimeout')">
                    <el-input v-model="rf.udp_timeout" placeholder="5m" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpMapping')">
                    <el-select v-model="rf.udp_mapping" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpFiltering')">
                    <el-select v-model="rf.udp_filtering" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpNatMax')">
                    <el-input-number v-model="rf.udp_nat_max" :min="0" />
                    <span class="hint">{{ t('singbox.protocol.endpoint.udpNatMaxHint') }}</span>
                  </el-form-item>
                </el-collapse-item>
              </el-collapse>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.onDemand')">
                <el-switch v-model="rf.on_demand" />
              </el-form-item>
              <el-collapse>
                <el-collapse-item :title="t('singbox.protocol.endpoint.masque.dialSection')">
                  <EndpointDialFields :model="rf" :server-id="serverId" />
                </el-collapse-item>
              </el-collapse>
            </template>

            <!-- ===== OpenVPN Client ===== -->
            <template v-if="rf.type === 'openvpn-client'">
              <el-divider content-position="left">{{ t('singbox.protocol.endpoint.oc.serverConfig') }}</el-divider>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.server')">
                <el-input v-model="rf.server" :placeholder="t('singbox.protocol.endpoint.ovpn.serverPlaceholder')" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.serverPort')">
                <el-input-number v-model="rf.server_port" :min="1" :max="65535" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.username')">
                <el-input v-model="rf.username" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.password')">
                <el-input v-model="rf.password" show-password />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.mode')">
                <el-select v-model="rf.mode" style="width:100%">
                  <el-option label="TLS" value="tls" />
                  <el-option label="Static Key" value="static_key" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.network')">
                <el-select v-model="rf.network" style="width:100%">
                  <el-option label="UDP" value="udp" />
                  <el-option label="TCP" value="tcp" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.topology')">
                <el-select v-model="rf.topology" style="width:100%" allow-create>
                  <el-option label="net30" value="net30" />
                  <el-option label="p2p" value="p2p" />
                  <el-option label="subnet" value="subnet" />
                </el-select>
              </el-form-item>

              <el-collapse>
                <el-collapse-item :title="t('singbox.protocol.endpoint.ovpn.advancedOptions') || 'Advanced'">
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.address')">
                    <el-input v-model="rf._addressStr" placeholder="10.0.0.1/24" @change="onAddressChange" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.peerAddress')">
                    <el-input v-model="rf.peer_address" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.peerAddressIPv6')">
                    <el-input v-model="rf.peer_address_ipv6" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.cipher')">
                    <el-input v-model="rf.cipher" placeholder="AES-256-GCM" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.dataCiphers')">
                    <el-input v-model="rf._dataCiphersStr" placeholder="AES-256-GCM:AES-128-GCM" @change="onDataCiphersChange" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.dataCiphersFallback')">
                    <el-input v-model="rf.data_ciphers_fallback" placeholder="AES-256-CBC" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.auth')">
                    <el-input v-model="rf.auth" placeholder="SHA256" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.authRetry')">
                    <el-select v-model="rf.auth_retry" style="width:100%">
                      <el-option :label="t('singbox.protocol.endpoint.ovpn.authRetryNone')" value="none" />
                      <el-option :label="t('singbox.protocol.endpoint.ovpn.authRetryInteracted')" value="interacted" />
                      <el-option :label="t('singbox.protocol.endpoint.ovpn.authRetryUninteracted')" value="uninteracted" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.staticChallenge')">
                    <el-input v-model="rf.static_challenge" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.staticChallengeEcho')">
                    <el-switch v-model="rf.static_challenge_echo" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.staticKeyPath')">
                    <el-input v-model="rf.static_key_path" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.keyDirection')">
                    <el-select v-model="rf.key_direction" style="width:100%" clearable>
                      <el-option label="server" value="server" />
                      <el-option label="client" value="client" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.mssFix')">
                    <el-input-number v-model="rf.mss_fix" :min="0" style="width:100%" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.mssFixDisabled')">
                    <el-switch v-model="rf.mss_fix_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.mssFixMode')">
                    <el-input v-model="rf.mss_fix_mode" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.fragment')">
                    <el-input-number v-model="rf.fragment" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.replayWindow')">
                    <el-input-number v-model="rf.replay_window" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.replayWindowTime')">
                    <el-input v-model="rf.replay_window_time" placeholder="15s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.compression')">
                    <el-input v-model="rf.compression" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.compressionLzo')">
                    <el-input v-model="rf.compression_lzo" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.allowCompression')">
                    <el-select v-model="rf.allow_compression" style="width:100%">
                      <el-option label="no" value="no" />
                      <el-option label="yes" value="yes" />
                      <el-option label="asym" value="asym" />
                    </el-select>
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.ovpn.routeSettings') || 'Routes'">
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.routeNoPull')">
                    <el-switch v-model="rf.route_no_pull" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.routes')">
                    <el-input v-model="rf._routesStr" placeholder="10.0.0.0/24, 192.168.0.0/16" @change="onOvpnRoutesChange" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.routeGateway')">
                    <el-input v-model="rf.route_gateway" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.routeMetric')">
                    <el-input-number v-model="rf.route_metric" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.redirectGateway')">
                    <el-switch v-model="rf.redirect_gateway" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.redirectGatewayFlags')">
                    <el-input v-model="rf._redirectGatewayFlagsStr" placeholder="def1, bypass-dhcp" @change="onRedirectGatewayFlagsChange" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.redirectPrivate')">
                    <el-switch v-model="rf.redirect_private" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.blockIPv6')">
                    <el-switch v-model="rf.block_ipv6" />
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.ovpn.pullFilters')">
                  <div v-for="(f, fi) in (rf.pull_filters || [])" :key="fi" style="display:flex;gap:8px;margin-bottom:6px">
                    <el-select v-model="f.action" style="width:120px">
                      <el-option label="accept" value="accept" />
                      <el-option label="ignore" value="ignore" />
                      <el-option label="reject" value="reject" />
                    </el-select>
                    <el-input v-model="f.text" :placeholder="t('singbox.protocol.endpoint.ovpn.pullFilterText')" style="flex:1" />
                    <el-button size="small" type="danger" text @click="rf.pull_filters.splice(fi,1)">{{ t('common.delete') }}</el-button>
                  </div>
                  <el-button size="small" @click="rf.pull_filters.push({ action: 'accept', text: '' })">+ {{ t('singbox.protocol.endpoint.ovpn.pullFilters') }}</el-button>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.ovpn.timingSection')">
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pingInterval')">
                    <el-input v-model="rf.ping_interval" placeholder="10s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pingRestart')">
                    <el-input v-model="rf.ping_restart" placeholder="60s" :disabled="rf.ping_restart_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pingRestartDisabled')">
                    <el-switch v-model="rf.ping_restart_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiateInterval')">
                    <el-input v-model="rf.renegotiate_interval" placeholder="3600s" :disabled="rf.renegotiate_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiateDisabled')">
                    <el-switch v-model="rf.renegotiate_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiateBytes')">
                    <el-input-number v-model="rf.renegotiate_bytes" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiatePackets')">
                    <el-input-number v-model="rf.renegotiate_packets" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsTimeout')">
                    <el-input v-model="rf.tls_timeout" placeholder="60s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.handshakeWindow')">
                    <el-input v-model="rf.handshake_window" placeholder="1m" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.explicitExitNotify')">
                    <el-input-number v-model="rf.explicit_exit_notify" :min="0" />
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.udpSection')">
                  <el-form-item :label="t('singbox.protocol.endpoint.udpTimeout')">
                    <el-input v-model="rf.udp_timeout" placeholder="5m" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpMapping')">
                    <el-select v-model="rf.udp_mapping" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpFiltering')">
                    <el-select v-model="rf.udp_filtering" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpNatMax')">
                    <el-input-number v-model="rf.udp_nat_max" :min="0" />
                    <span class="hint">{{ t('singbox.protocol.endpoint.udpNatMaxHint') }}</span>
                  </el-form-item>
                </el-collapse-item>
              </el-collapse>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.onDemand')">
                <el-switch v-model="rf.on_demand" />
              </el-form-item>
              <el-collapse>
                <el-collapse-item :title="t('singbox.protocol.endpoint.masque.dialSection')">
                  <EndpointDialFields :model="rf" :server-id="serverId" />
                </el-collapse-item>
              </el-collapse>
              <el-form-item :label="t('singbox.protocol.endpoint.name')">
                <el-input v-model="rf.name" />
              </el-form-item>
            </template>

            <!-- ===== OpenVPN Server ===== -->
            <template v-if="rf.type === 'openvpn-server'">
              <el-divider content-position="left">{{ t('singbox.protocol.endpoint.ovpn.listenConfig') }}</el-divider>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.listen')">
                <el-input v-model="rf.listen" :placeholder="t('singbox.protocol.endpoint.ovpn.listenPlaceholder')" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.listenPort')">
                <el-input-number v-model="rf.listen_port" :min="1" :max="65535" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.mode')">
                <el-select v-model="rf.mode" style="width:100%">
                  <el-option label="TLS" value="tls" />
                  <el-option label="Static Key" value="static_key" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.network')">
                <el-select v-model="rf.network" style="width:100%">
                  <el-option label="UDP" value="udp" />
                  <el-option label="TCP" value="tcp" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.topology')">
                <el-select v-model="rf.topology" style="width:100%">
                  <el-option label="subnet" value="subnet" />
                  <el-option label="net30" value="net30" />
                  <el-option label="p2p" value="p2p" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.mtu')">
                <el-input-number v-model="rf.mtu" :min="0" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.address')">
                <el-input v-model="rf._addressStr" placeholder="10.0.0.1/24" @change="onAddressChange" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.peerAddress')">
                <el-input v-model="rf.peer_address" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.peerAddressIPv6')">
                <el-input v-model="rf.peer_address_ipv6" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.maxClients')">
                <el-input-number v-model="rf.max_clients" :min="1" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.duplicateCN')">
                <el-switch v-model="rf.duplicate_cn" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.cipher')">
                <el-input v-model="rf.cipher" placeholder="AES-256-GCM" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.dataCiphers')">
                <el-input v-model="rf._dataCiphersStr" @change="onDataCiphersChange" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.dataCiphersFallback')">
                <el-input v-model="rf.data_ciphers_fallback" placeholder="AES-256-CBC" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.auth')">
                <el-input v-model="rf.auth" placeholder="SHA256" />
              </el-form-item>

              <el-collapse>
                <el-collapse-item :title="t('singbox.protocol.endpoint.ovpn.advancedOptions') || 'Advanced'">
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.remote')">
                    <el-input v-model="rf.remote" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.remotePort')">
                    <el-input-number v-model="rf.remote_port" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.staticKeyPath')">
                    <el-input v-model="rf.static_key_path" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.keyDirection')">
                    <el-select v-model="rf.key_direction" style="width:100%" clearable>
                      <el-option label="server" value="server" />
                      <el-option label="client" value="client" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.mssFix')">
                    <el-input-number v-model="rf.mss_fix" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.mssFixDisabled')">
                    <el-switch v-model="rf.mss_fix_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.mssFixMode')">
                    <el-input v-model="rf.mss_fix_mode" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.replayWindow')">
                    <el-input-number v-model="rf.replay_window" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.replayWindowTime')">
                    <el-input v-model="rf.replay_window_time" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pingInterval')">
                    <el-input v-model="rf.ping_interval" placeholder="10s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pingRestart')">
                    <el-input v-model="rf.ping_restart" placeholder="60s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiateInterval')">
                    <el-input v-model="rf.renegotiate_interval" placeholder="3600s" :disabled="rf.renegotiate_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiateDisabled')">
                    <el-switch v-model="rf.renegotiate_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiateBytes')">
                    <el-input-number v-model="rf.renegotiate_bytes" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiatePackets')">
                    <el-input-number v-model="rf.renegotiate_packets" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.handshakeWindow')">
                    <el-input v-model="rf.handshake_window" placeholder="1m" />
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.udpSection')">
                  <el-form-item :label="t('singbox.protocol.endpoint.udpMapping')">
                    <el-select v-model="rf.udp_mapping" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpFiltering')">
                    <el-select v-model="rf.udp_filtering" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpNatMax')">
                    <el-input-number v-model="rf.udp_nat_max" :min="0" />
                    <span class="hint">{{ t('singbox.protocol.endpoint.udpNatMaxHint') }}</span>
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.masque.listenSection')">
                  <EndpointListenFields :model="rf" :server-id="serverId" />
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.ovpn.push') || 'Push Settings'">
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushRoutes')">
                    <el-input v-model="rf._pushRoutesStr" @change="onPushRoutesChange" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushDns')">
                    <el-input v-model="rf._pushDnsStr" @change="onPushDnsChange" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushDnsServers')">
                    <div style="width:100%">
                      <div v-for="(d, di) in (rf.push_dns_servers || [])" :key="di" class="peer-item">
                        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px">
                          <span style="font-weight:600">#{{ di + 1 }}</span>
                          <el-button size="small" type="danger" text @click="rf.push_dns_servers.splice(di,1)">{{ t('common.delete') }}</el-button>
                        </div>
                        <el-form label-width="150px" label-position="left" size="small">
                          <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushDnsServerPriority')">
                            <el-input-number v-model="d.priority" :min="0" />
                          </el-form-item>
                          <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushDnsServerAddresses')">
                            <el-input :model-value="(d.addresses || []).join(', ')" placeholder="1.1.1.1, 8.8.8.8" @update:model-value="val => d.addresses = splitCsv(val)" />
                          </el-form-item>
                          <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushDnsServerResolveDomains')">
                            <el-input :model-value="(d.resolve_domains || []).join(', ')" @update:model-value="val => d.resolve_domains = splitCsv(val)" />
                          </el-form-item>
                          <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushDnsServerDnssec')">
                            <el-select v-model="d.dnssec" style="width:100%" clearable>
                              <el-option label="yes" value="yes" />
                              <el-option label="optional" value="optional" />
                              <el-option label="no" value="no" />
                            </el-select>
                          </el-form-item>
                          <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushDnsServerTransport')">
                            <el-select v-model="d.transport" style="width:100%" clearable>
                              <el-option label="plain" value="plain" />
                              <el-option label="dot" value="dot" />
                              <el-option label="doh" value="doh" />
                            </el-select>
                          </el-form-item>
                          <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushDnsServerSni')">
                            <el-input v-model="d.sni" />
                          </el-form-item>
                        </el-form>
                      </div>
                      <el-button size="small" @click="addPushDnsServer">+ {{ t('singbox.protocol.endpoint.ovpn.pushDnsServers') }}</el-button>
                    </div>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushSearchDomains')">
                    <el-input v-model="rf._pushSearchDomainsStr" @change="onPushSearchDomainsChange" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushRedirectGateway')">
                    <el-switch v-model="rf.push_redirect_gateway" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushDhcpOptions')">
                    <el-input v-model="rf._pushDhcpOptionsStr" placeholder="DOMAIN corp.example" @change="onPushDhcpOptionsChange" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushRedirectGatewayFlags')">
                    <el-input v-model="rf._pushRedirectGatewayFlagsStr" placeholder="def1, bypass-dhcp" @change="onPushRedirectGatewayFlagsChange" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushBlockOutsideDns')">
                    <el-switch v-model="rf.push_block_outside_dns" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushPingInterval')">
                    <el-input v-model="rf.push_ping_interval" placeholder="60s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pushPingRestart')">
                    <el-input v-model="rf.push_ping_restart" placeholder="300s" />
                  </el-form-item>
                </el-collapse-item>

                <el-collapse-item :title="t('singbox.protocol.endpoint.ovpn.timing') || 'Timing'">
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pingInterval')">
                    <el-input v-model="rf.ping_interval" placeholder="60s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.pingRestart')">
                    <el-input v-model="rf.ping_restart" placeholder="300s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiateInterval')">
                    <el-input v-model="rf.renegotiate_interval" placeholder="3600s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiateDisabled')">
                    <el-switch v-model="rf.renegotiate_disabled" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiateBytes')">
                    <el-input-number v-model="rf.renegotiate_bytes" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.renegotiatePackets')">
                    <el-input-number v-model="rf.renegotiate_packets" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.ovpn.handshakeWindow')">
                    <el-input v-model="rf.handshake_window" placeholder="1m" />
                  </el-form-item>
                </el-collapse-item>
              </el-collapse>
              <el-form-item :label="t('singbox.protocol.endpoint.name')">
                <el-input v-model="rf.name" />
              </el-form-item>
            </template>

            <!-- ===== MASQUE Client ===== -->
            <template v-if="rf.type === 'masque-client'">
              <el-divider content-position="left">MASQUE Client</el-divider>
              <!-- 不提供 WARP 一键导入：sing-box 的 masque-client 只能等服务端用 ADDRESS_ASSIGN
                   下发隧道地址，WARP 边缘不下发 → 会话永远不 ready，出站包被静默丢弃。
                   WARP 请走 WireGuard 端点，WARP MASQUE 请走 xray 出站。 -->
              <el-form-item :label="t('singbox.protocol.endpoint.oc.server')">
                <el-input v-model="rf.server" placeholder="masque.example.com" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.serverPortLabel')">
                <el-input-number v-model="rf.server_port" :min="1" :max="65535" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.username')">
                <el-input v-model="rf.username" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.oc.password')">
                <el-input v-model="rf.password" show-password />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.masque.path')">
                <el-input v-model="rf.path" placeholder="/" />
                <div class="hint">{{ t('singbox.protocol.endpoint.masque.pathHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.masque.version')">
                <el-select v-model="rf.version" style="width:100%">
                  <el-option :label="t('singbox.protocol.endpoint.masque.versionAuto')" :value="0" />
                  <el-option label="HTTP/1.1" :value="1" />
                  <el-option label="HTTP/2" :value="2" />
                  <el-option label="HTTP/3 (QUIC)" :value="3" />
                </el-select>
                <div class="hint">{{ t('singbox.protocol.endpoint.masque.versionHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.masque.disableVersionFallback')">
                <el-switch v-model="rf.disable_version_fallback" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.mtu')">
                <el-input-number v-model="rf.mtu" :min="0" />
                <span class="hint">{{ t('singbox.protocol.endpoint.masque.mtuHint') }}</span>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.system')">
                <el-switch v-model="rf.system" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.masque.headers')">
                <div v-for="(h, hi) in (rf.headers || [])" :key="hi" style="display:flex;gap:8px;margin-bottom:6px;width:100%">
                  <el-input v-model="h.key" placeholder="Authorization" style="width:40%" />
                  <el-input v-model="h.value" placeholder="Bearer ..." style="flex:1" />
                  <el-button size="small" text type="danger" @click="rf.headers.splice(hi,1)">X</el-button>
                </div>
                <el-button size="small" @click="rf.headers.push({ key: '', value: '' })">+ {{ t('singbox.protocol.endpoint.masque.addHeader') }}</el-button>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.advertiseRoutes')">
                <el-input v-model="rf._advertiseRoutesStr" placeholder="0.0.0.0/0, ::/0" />
                <div class="hint">{{ t('singbox.protocol.endpoint.ts.advertiseRoutesHint') }}</div>
              </el-form-item>
              <el-divider content-position="left">{{ t('singbox.protocol.endpoint.udpSection') }}</el-divider>
              <div>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpTimeout')">
                    <el-input v-model="rf.udp_timeout" placeholder="5m" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpMapping')">
                    <el-select v-model="rf.udp_mapping" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpFiltering')">
                    <el-select v-model="rf.udp_filtering" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpNatMax')">
                    <el-input-number v-model="rf.udp_nat_max" :min="0" />
                    <span class="hint">{{ t('singbox.protocol.endpoint.udpNatMaxHint') }}</span>
                  </el-form-item>
              </div>
              <el-collapse>
                <el-collapse-item :title="t('singbox.protocol.endpoint.masque.httpSection')">
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.idleTimeout')">
                    <el-input v-model="rf.idle_timeout" placeholder="30s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.keepAlivePeriod')">
                    <el-input v-model="rf.keep_alive_period" placeholder="10s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.streamReceiveWindow')">
                    <el-input v-model="rf.stream_receive_window" placeholder="8MB" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.connectionReceiveWindow')">
                    <el-input v-model="rf.connection_receive_window" placeholder="20MB" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.maxConcurrentStreams')">
                    <el-input-number v-model="rf.max_concurrent_streams" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.initialPacketSize')">
                    <el-input-number v-model="rf.initial_packet_size" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.disablePathMtu')">
                    <el-switch v-model="rf.disable_path_mtu_discovery" />
                  </el-form-item>
                </el-collapse-item>
                <el-collapse-item :title="t('singbox.protocol.endpoint.masque.dialSection')">
                  <el-form-item :label="t('singbox.outboundBase.detour')">
                    <DetourSelect v-model="rf.detour" :server-id="serverId" :exclude-tag="rf.tag" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.bindInterface')">
                    <InterfaceSelect v-model="rf.bind_interface" :server-id="serverId" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.outboundBase.inet4BindAddress')">
                    <el-input v-model="rf.inet4_bind_address" placeholder="0.0.0.0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.outboundBase.inet6BindAddress')">
                    <el-input v-model="rf.inet6_bind_address" placeholder="::" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.outboundBase.connectTimeout')">
                    <el-input v-model="rf.connect_timeout" placeholder="5s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.routingMark')">
                    <el-input-number v-model="rf.routing_mark" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.netns')">
                    <el-input v-model="rf.netns" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.tcpKeepAlive')">
                    <el-input v-model="rf.tcp_keep_alive" placeholder="5m" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.tcpKeepAliveInterval')">
                    <el-input v-model="rf.tcp_keep_alive_interval" placeholder="45s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.outboundBase.domainResolver')">
                    <el-input v-model="rf.domain_resolver" />
                  </el-form-item>
                </el-collapse-item>
              </el-collapse>
              <el-form-item :label="t('singbox.protocol.endpoint.name')">
                <el-input v-model="rf.name" />
              </el-form-item>
            </template>

            <!-- ===== MASQUE Server ===== -->
            <template v-if="rf.type === 'masque-server'">
              <el-divider content-position="left">MASQUE Server</el-divider>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.listen')">
                <el-input v-model="rf.listen" placeholder="::" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.listenPortLabel')">
                <el-input-number v-model="rf.listen_port" :min="0" :max="65535" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.address')">
                <el-input v-model="rf._addressStr" :placeholder="t('singbox.protocol.wireguard.addressPlaceholder')" @change="onAddressChange" />
                <div class="hint">{{ t('singbox.protocol.endpoint.masque.serverAddressHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.masque.path')">
                <el-input v-model="rf.path" placeholder="/.well-known/masque/ip/{target}/{ipproto}/" />
                <div class="hint">{{ t('singbox.protocol.endpoint.masque.pathHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.masque.versions')">
                <el-select v-model="rf.version" multiple style="width:100%">
                  <el-option label="HTTP/1.1" :value="1" />
                  <el-option label="HTTP/2" :value="2" />
                  <el-option label="HTTP/3 (QUIC)" :value="3" />
                </el-select>
                <div class="hint">{{ t('singbox.protocol.endpoint.masque.versionsHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.mtu')">
                <el-input-number v-model="rf.mtu" :min="0" />
                <span class="hint">{{ t('singbox.protocol.endpoint.masque.mtuHint') }}</span>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.system')">
                <el-switch v-model="rf.system" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ts.advertiseRoutes')">
                <el-input v-model="rf._advertiseRoutesStr" placeholder="0.0.0.0/0, ::/0" />
                <div class="hint">{{ t('singbox.protocol.endpoint.ts.advertiseRoutesHint') }}</div>
              </el-form-item>
              <el-divider content-position="left">{{ t('singbox.protocol.endpoint.udpSection') }}</el-divider>
              <div>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpTimeout')">
                    <el-input v-model="rf.udp_timeout" placeholder="5m" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpMapping')">
                    <el-select v-model="rf.udp_mapping" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpFiltering')">
                    <el-select v-model="rf.udp_filtering" style="width:100%" clearable>
                      <el-option :label="t('singbox.protocol.endpoint.udpBehaviorDefault')" value="" />
                      <el-option label="endpoint_independent" value="endpoint_independent" />
                      <el-option label="address_dependent" value="address_dependent" />
                      <el-option label="address_and_port_dependent" value="address_and_port_dependent" />
                    </el-select>
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.udpNatMax')">
                    <el-input-number v-model="rf.udp_nat_max" :min="0" />
                    <span class="hint">{{ t('singbox.protocol.endpoint.udpNatMaxHint') }}</span>
                  </el-form-item>
              </div>
              <el-collapse>
                <el-collapse-item :title="t('singbox.protocol.endpoint.masque.httpSection')">
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.idleTimeout')">
                    <el-input v-model="rf.idle_timeout" placeholder="30s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.keepAlivePeriod')">
                    <el-input v-model="rf.keep_alive_period" placeholder="10s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.streamReceiveWindow')">
                    <el-input v-model="rf.stream_receive_window" placeholder="8MB" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.connectionReceiveWindow')">
                    <el-input v-model="rf.connection_receive_window" placeholder="20MB" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.maxConcurrentStreams')">
                    <el-input-number v-model="rf.max_concurrent_streams" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.initialPacketSize')">
                    <el-input-number v-model="rf.initial_packet_size" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.protocol.endpoint.masque.disablePathMtu')">
                    <el-switch v-model="rf.disable_path_mtu_discovery" />
                  </el-form-item>
                </el-collapse-item>
                <el-collapse-item :title="t('singbox.protocol.endpoint.masque.listenSection')">
                  <el-form-item :label="t('singbox.listen.bindInterface')">
                    <el-input v-model="rf.bind_interface" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.routingMark')">
                    <el-input-number v-model="rf.routing_mark" :min="0" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.reuseAddr')">
                    <el-switch v-model="rf.reuse_addr" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.netns')">
                    <el-input v-model="rf.netns" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.tcpKeepAlive')">
                    <el-input v-model="rf.tcp_keep_alive" placeholder="5m" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.tcpKeepAliveInterval')">
                    <el-input v-model="rf.tcp_keep_alive_interval" placeholder="45s" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.listen.disableTcpKeepAlive')">
                    <el-switch v-model="rf.disable_tcp_keep_alive" />
                  </el-form-item>
                  <el-form-item :label="t('singbox.outboundBase.detour')">
                    <DetourSelect v-model="rf.detour" :server-id="serverId" :exclude-tag="rf.tag" />
                  </el-form-item>
                </el-collapse-item>
              </el-collapse>
              <el-form-item :label="t('singbox.protocol.endpoint.name')">
                <el-input v-model="rf.name" />
              </el-form-item>
            </template>
          </el-form>
        </el-tab-pane>

        <!-- ========== Key Tab - WireGuard only ========== -->
        <el-tab-pane v-if="rf.type === 'wireguard'" :label="t('singbox.protocol.endpoint.tabs.key')" name="key">
        <!-- ⚠ 2026-09-23：WARP 一键导入（与 xray 出站页同一套 /warp API ✓）。
             原先只有 xray 出站页能注册 WARP ✗ → sing-box 用户配 WARP 得手抄五个字段 ✗。 -->
        <div style="display:flex;justify-content:flex-end;margin-bottom:8px">
          <el-button size="small" type="primary" @click="importWarp">
            ⚡ {{ t('protoCenter.outbounds.warpImport') || 'WARP' }}
          </el-button>
        </div>
          <el-form label-width="150px" label-position="left">
            <el-form-item :label="t('singbox.protocol.wireguard.privateKey')">
              <div style="display:flex;gap:8px;flex:1">
                <el-input v-model="rf.private_key" @change="onPrivateKeyChange" />
                <el-button size="small" @click="genWgKeyPair">{{ t('singbox.users.generate') }}</el-button>
              </div>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.wireguard.publicKey')">
              <el-input v-model="rf.public_key" readonly />
              <div class="hint">{{ t('singbox.protocol.wireguard.publicKeyHint') }}</div>
            </el-form-item>
          </el-form>
        </el-tab-pane>

        <!-- ========== Peers Tab - WireGuard only ========== -->
        <el-tab-pane v-if="rf.type === 'wireguard'" :label="t('singbox.protocol.endpoint.tabs.peers')" name="peers">
          <div v-for="(p, pi) in rf.peers" :key="pi" class="peer-item">
            <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px">
              <span style="font-weight:600">Peer #{{ pi + 1 }}</span>
              <el-button size="small" type="danger" text @click="rf.peers.splice(pi,1)">{{ t('common.delete') }}</el-button>
            </div>
            <el-form label-width="130px" label-position="left" size="small">
              <el-form-item :label="t('singbox.protocol.wireguard.peerPublicKey')">
                <el-input v-model="p.public_key" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.wireguard.peerAddress') || 'Address'">
                <el-input v-model="p.address" placeholder="127.0.0.1" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.listenPort')">
                <el-input-number v-model="p.port" :min="0" :max="65535" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.wireguard.allowedIPs')">
                <el-input v-model="p._allowedIPsStr" :placeholder="'0.0.0.0/0, ::/0'" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.wireguard.preSharedKey') || 'Pre-shared Key'">
                <div style="display:flex;gap:8px;flex:1">
                  <el-input v-model="p.pre_shared_key" show-password />
                  <el-button size="small" @click="p.pre_shared_key = generatePsk()">{{ t('singbox.tls.generate') }}</el-button>
                </div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.wireguard.keepAlive')">
                <el-input-number v-model="p.persistent_keepalive_interval" :min="0" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.wireguard.reserved') || 'Reserved'">
                <el-input v-model="p.reserved" placeholder="0, 0, 0" />
              </el-form-item>
            </el-form>
          </div>
          <el-button size="small" @click="addPeer">+ {{ t('singbox.protocol.wireguard.addPeer') }}</el-button>
        </el-tab-pane>

        <!-- ========== TLS Tab - OpenVPN Client ========== -->
        <el-tab-pane v-if="rf.type === 'openvpn-client'" :label="t('singbox.protocol.endpoint.oc.tls')" name="ovpn-tls">
          <el-form label-width="160px" label-position="left" size="small">
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsServerName')">
              <el-input v-model="rf.tls_server_name" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsServerNameType')">
              <el-select v-model="rf.tls_server_name_type" style="width:100%">
                <el-option label="subject" value="subject" />
                <el-option label="name" value="name" />
                <el-option label="name-prefix" value="name-prefix" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsCert')">
              <el-input v-model="rf.tls_certificate" type="textarea" :rows="3" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsCertPath')">
              <el-input v-model="rf.tls_certificate_path" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientCert')">
              <el-input v-model="rf.tls_client_certificate" type="textarea" :rows="3" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientCertPath')">
              <el-input v-model="rf.tls_client_certificate_path" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientKey')">
              <el-input v-model="rf.tls_client_key" show-password />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientKeyPath')">
              <el-input v-model="rf.tls_client_key_path" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsPeerFingerprint')">
              <el-input v-model="rf.tls_peer_fingerprint" placeholder="xx:xx:xx:..." />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsCrlPath')">
              <el-input v-model="rf.tls_crl_path" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsVersionMin')">
              <el-select v-model="rf.tls_version_min" style="width:100%">
                <el-option label="1.2" value="1.2" />
                <el-option label="1.3" value="1.3" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsVersionMax')">
              <el-select v-model="rf.tls_version_max" style="width:100%" clearable>
                <el-option label="1.2" value="1.2" />
                <el-option label="1.3" value="1.3" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsCipher')">
              <el-input v-model="rf.tls_cipher" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsGroups')">
              <el-input v-model="rf.tls_groups" />
            </el-form-item>
            <el-divider content-position="left">{{ t('singbox.protocol.endpoint.ovpn.remoteCertSection') }}</el-divider>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsRemoteCertKu')">
              <el-input v-model="rf.tls_remote_certificate_ku" placeholder="0, 1" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsRemoteCertEku')">
              <el-input v-model="rf.tls_remote_certificate_eku" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsRemoteCertTls')">
              <el-select v-model="rf.tls_remote_certificate_tls" style="width:100%" clearable>
                <el-option label="server" value="server" />
                <el-option label="client" value="client" />
                <el-option label="none" value="none" />
              </el-select>
            </el-form-item>
            <el-divider content-position="left">{{ t('singbox.protocol.endpoint.ovpn.controlWrap') }}</el-divider>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.controlWrapType')">
              <el-select v-model="rf.control_wrap_type" style="width:100%" clearable>
                <el-option label="tls_auth" value="tls_auth" />
                <el-option label="tls_crypt" value="tls_crypt" />
                <el-option label="tls_crypt_v2" value="tls_crypt_v2" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.controlWrapKey')">
              <el-input v-model="rf.control_wrap_key" type="textarea" :rows="2" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.controlWrapKeyPath')">
              <el-input v-model="rf.control_wrap_key_path" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.controlWrapDirection')">
              <el-select v-model="rf.control_wrap_direction" style="width:100%" clearable :disabled="rf.control_wrap_type !== 'tls_auth'">
                <el-option label="server" value="server" />
                <el-option label="client" value="client" />
              </el-select>
            </el-form-item>
          </el-form>
        </el-tab-pane>

        <!-- ========== TLS Tab - OpenVPN Server ========== -->
        <el-tab-pane v-if="rf.type === 'openvpn-server'" :label="t('singbox.protocol.endpoint.oc.tls')" name="ovpn-srv-tls">
          <el-form label-width="170px" label-position="left" size="small">
            <el-form-item :label="t('protoCenter.tls.certSource')">
              <el-radio-group v-model="endpointCertMode" @change="emit">
                <el-radio value="file">{{ t('protoCenter.tls.certSourceFile') }}</el-radio>
                <el-radio value="content">{{ t('protoCenter.tls.certSourceContent') }}</el-radio>
              </el-radio-group>
            </el-form-item>
            <el-form-item :label="t('singbox.tls.selectCert')">
              <CertPathSelect v-model="ovpnCertId" :cert-path="rf.tls_certificate_path" :key-path="rf.tls_key_path" @select="onOvpnCertSelect" />
            </el-form-item>
            <template v-if="endpointCertMode === 'file'">
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsCertPath')">
                <el-input v-model="rf.tls_certificate_path" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsKeyPath') || 'Server Key Path'">
                <el-input v-model="rf.tls_key_path" />
              </el-form-item>
            </template>
            <template v-else>
              <el-form-item :label="t('protoCenter.tls.certificate')">
                <el-input v-model="rf.tls_certificate" type="textarea" :rows="4" placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.key')">
                <el-input v-model="rf.tls_key" type="textarea" :rows="4" show-password placeholder="-----BEGIN EC PRIVATE KEY-----&#10;...&#10;-----END EC PRIVATE KEY-----" />
              </el-form-item>
            </template>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientCert')">
              <el-input v-model="rf.tls_client_certificate" type="textarea" :rows="3" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientCertPath')">
              <el-input v-model="rf.tls_client_certificate_path" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.verifyClientCert')">
              <el-select v-model="rf.tls_verify_client_certificate" style="width:100%">
                <el-option label="none" value="none" />
                <el-option label="optional" value="optional" />
                <el-option label="require" value="require" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.clientName')">
              <el-input v-model="rf.tls_client_name" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsPeerFingerprint')">
              <el-input v-model="rf.tls_peer_fingerprint" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsVersionMin')">
              <el-select v-model="rf.tls_version_min" style="width:100%">
                <el-option label="1.2" value="1.2" />
                <el-option label="1.3" value="1.3" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsVersionMax')">
              <el-select v-model="rf.tls_version_max" style="width:100%" clearable>
                <el-option label="1.2" value="1.2" />
                <el-option label="1.3" value="1.3" />
              </el-select>
            </el-form-item>
            <el-divider content-position="left">{{ t('singbox.protocol.endpoint.ovpn.remoteCertSection') }}</el-divider>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsRemoteCertKu')">
              <el-input v-model="rf.tls_remote_certificate_ku" placeholder="0, 1" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsRemoteCertEku')">
              <el-input v-model="rf.tls_remote_certificate_eku" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsRemoteCertTls')">
              <el-select v-model="rf.tls_remote_certificate_tls" style="width:100%" clearable>
                <el-option label="server" value="server" />
                <el-option label="client" value="client" />
                <el-option label="none" value="none" />
              </el-select>
            </el-form-item>
            <el-divider content-position="left">{{ t('singbox.protocol.endpoint.ovpn.controlWrap') }}</el-divider>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.controlWrapType')">
              <el-select v-model="rf.control_wrap_type" style="width:100%" clearable>
                <el-option label="tls_auth" value="tls_auth" />
                <el-option label="tls_crypt" value="tls_crypt" />
                <el-option label="tls_crypt_v2" value="tls_crypt_v2" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.controlWrapKey')">
              <el-input v-model="rf.control_wrap_key" type="textarea" :rows="2" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.controlWrapKeyPath')">
              <el-input v-model="rf.control_wrap_key_path" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.controlWrapDirection')">
              <el-select v-model="rf.control_wrap_direction" style="width:100%" clearable :disabled="rf.control_wrap_type !== 'tls_auth'">
                <el-option label="server" value="server" />
                <el-option label="client" value="client" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.controlWrapForceCookie')">
              <el-switch v-model="rf.control_wrap_force_cookie" :disabled="rf.control_wrap_type !== 'tls_crypt_v2'" />
            </el-form-item>
          </el-form>
        </el-tab-pane>

        <!-- ========== Users Tab - OpenVPN Server ========== -->
        <el-tab-pane v-if="rf.type === 'openvpn-server'" :label="t('singbox.protocol.endpoint.ovpn.users')" name="users">
          <div v-for="(u, ui) in rf.users" :key="ui" class="peer-item">
            <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px">
              <span style="font-weight:600">{{ t('singbox.protocol.endpoint.ovpn.user') }} #{{ ui + 1 }}</span>
              <el-button size="small" type="danger" text @click="rf.users.splice(ui,1)">{{ t('common.delete') }}</el-button>
            </div>
            <el-form label-width="100px" label-position="left" size="small">
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.username')">
                <div style="display:flex;gap:8px;flex:1">
                  <el-input v-model="u.username" />
                  <el-button size="small" @click="u.username = generateUsername()">{{ t('protoCenter.transport.grpcChange') }}</el-button>
                </div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.password')">
                <div style="display:flex;gap:8px;flex:1">
                  <el-input v-model="u.password" show-password />
                  <el-button size="small" @click="u.password = generatePassword()">{{ t('protoCenter.transport.grpcChange') }}</el-button>
                </div>
              </el-form-item>
            </el-form>
          </div>
          <el-button size="small" @click="addOvpnUser">+ {{ t('singbox.protocol.endpoint.ovpn.addUser') }}</el-button>
        </el-tab-pane>

        <!-- ========== TLS Tab - MASQUE ========== -->
        <el-tab-pane v-if="rf.type === 'masque-client' || rf.type === 'masque-server'" :label="t('singbox.protocol.endpoint.oc.tls')" name="mq-tls">
          <el-form label-width="170px" label-position="left" size="small">
            <el-form-item :label="t('singbox.protocol.endpoint.masque.tlsEnabled')">
              <el-switch v-model="rf.tls_enabled" />
              <div class="hint">{{ t('singbox.protocol.endpoint.masque.tlsRequiredHint') }}</div>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsServerName')">
              <el-input v-model="rf.tls_server_name" placeholder="masque.example.com" />
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.masque.tlsAlpn')">
              <el-input v-model="rf._tlsAlpnStr" :placeholder="rf.version === 2 ? 'h2' : 'h3'" />
              <div class="hint">{{ t('singbox.protocol.endpoint.masque.tlsAlpnHint') }}</div>
            </el-form-item>

            <!-- 客户端 -->
            <template v-if="rf.type === 'masque-client'">
              <el-form-item :label="t('singbox.protocol.endpoint.oc.tlsInsecure')">
                <el-switch v-model="rf.tls_insecure" />
              </el-form-item>
              <el-form-item :label="t('singbox.outboundTls.disableSni')">
                <el-switch v-model="rf.tls_disable_sni" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsCert')">
                <el-input v-model="rf.tls_certificate" type="textarea" :rows="3" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsCertPath')">
                <el-input v-model="rf.tls_certificate_path" />
              </el-form-item>
              <el-form-item :label="t('protoCenter.tls.pinnedPeerCertSha256') || 'Pinned Peer Cert SHA256'">
                <el-input v-model="rf.tls_certificate_public_key_sha256" type="textarea" :rows="2" :placeholder="t('protoCenter.tls.pinnedPeerCertSha256Placeholder')" />
                <el-button size="small" style="margin-top:4px" @click="openPinnedProbe(rf)">{{ t('protoCenter.tls.pinnedProbeBtn') }}</el-button>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientCert')">
                <el-input v-model="rf.tls_client_certificate" type="textarea" :rows="3" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientCertPath')">
                <el-input v-model="rf.tls_client_certificate_path" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientKey')">
                <el-input v-model="rf.tls_client_key" type="textarea" :rows="3" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientKeyPath')">
                <el-input v-model="rf.tls_client_key_path" />
              </el-form-item>
            </template>

            <!-- 服务端 -->
            <template v-else>
              <el-form-item :label="t('protoCenter.tls.certSource')">
                <el-radio-group v-model="endpointCertMode" @change="emit">
                  <el-radio value="file">{{ t('protoCenter.tls.certSourceFile') }}</el-radio>
                  <el-radio value="content">{{ t('protoCenter.tls.certSourceContent') }}</el-radio>
                </el-radio-group>
              </el-form-item>
              <el-form-item :label="t('singbox.tls.selectCert')">
                <CertPathSelect v-model="masqueCertId" :cert-path="rf.tls_certificate_path" :key-path="rf.tls_key_path" @select="onMasqueCertSelect" />
              </el-form-item>
              <template v-if="endpointCertMode === 'file'">
                <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsCertPath')">
                  <el-input v-model="rf.tls_certificate_path" />
                </el-form-item>
                <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsKeyPath')">
                  <el-input v-model="rf.tls_key_path" />
                </el-form-item>
              </template>
              <template v-else>
                <el-form-item :label="t('protoCenter.tls.certificate')">
                  <el-input v-model="rf.tls_certificate" type="textarea" :rows="4" placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----" />
                </el-form-item>
                <el-form-item :label="t('protoCenter.tls.key')">
                  <el-input v-model="rf.tls_key" type="textarea" :rows="4" show-password placeholder="-----BEGIN EC PRIVATE KEY-----&#10;...&#10;-----END EC PRIVATE KEY-----" />
                </el-form-item>
              </template>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.verifyClientCert')">
                <el-select v-model="rf.tls_client_authentication" style="width:100%" clearable>
                  <el-option :label="t('singbox.protocol.endpoint.masque.clientAuthDefault')" value="" />
                  <el-option label="no" value="no" />
                  <el-option label="request" value="request" />
                  <el-option label="require-any" value="require-any" />
                  <el-option label="verify-if-given" value="verify-if-given" />
                  <el-option label="require-and-verify" value="require-and-verify" />
                </el-select>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientCert')">
                <el-input v-model="rf.tls_client_certificate" type="textarea" :rows="3" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsClientCertPath')">
                <el-input v-model="rf.tls_client_certificate_path" type="textarea" :rows="2" />
              </el-form-item>
            </template>

            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsVersionMin')">
              <el-select v-model="rf.tls_version_min" style="width:100%" clearable>
                <el-option label="1.2" value="1.2" />
                <el-option label="1.3" value="1.3" />
              </el-select>
            </el-form-item>
            <el-form-item :label="t('singbox.protocol.endpoint.ovpn.tlsVersionMax')">
              <el-select v-model="rf.tls_version_max" style="width:100%" clearable>
                <el-option label="1.2" value="1.2" />
                <el-option label="1.3" value="1.3" />
              </el-select>
            </el-form-item>
          </el-form>
        </el-tab-pane>

        <!-- ========== Users Tab - MASQUE Server ========== -->
        <el-tab-pane v-if="rf.type === 'masque-server'" :label="t('singbox.protocol.endpoint.ovpn.users')" name="users">
          <div v-for="(u, ui) in rf.users" :key="ui" class="peer-item">
            <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px">
              <span style="font-weight:600">{{ t('singbox.protocol.endpoint.ovpn.user') }} #{{ ui + 1 }}</span>
              <el-button size="small" type="danger" text @click="rf.users.splice(ui,1)">{{ t('common.delete') }}</el-button>
            </div>
            <el-form label-width="100px" label-position="left" size="small">
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.username')">
                <div style="display:flex;gap:8px;flex:1">
                  <el-input v-model="u.username" />
                  <el-button size="small" @click="u.username = generateUsername()">{{ t('protoCenter.transport.grpcChange') }}</el-button>
                </div>
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.password')">
                <div style="display:flex;gap:8px;flex:1">
                  <el-input v-model="u.password" show-password />
                  <el-button size="small" @click="u.password = generatePassword()">{{ t('protoCenter.transport.grpcChange') }}</el-button>
                </div>
              </el-form-item>
            </el-form>
          </div>
          <el-button size="small" @click="addOvpnUser">+ {{ t('singbox.protocol.endpoint.ovpn.addUser') }}</el-button>
        </el-tab-pane>

        <!-- ========== Servers Tab - OpenVPN Client ========== -->
        <el-tab-pane v-if="rf.type === 'openvpn-client'" :label="t('singbox.protocol.endpoint.ovpn.servers')" name="ovpn-servers">
          <div class="hint" style="margin-bottom:12px">{{ t('singbox.protocol.endpoint.ovpn.serversHint') }}</div>
          <el-form-item :label="t('singbox.protocol.endpoint.ovpn.remoteRandom')">
            <el-switch v-model="rf.remote_random" />
          </el-form-item>
          <div v-for="(s, si) in rf.servers" :key="si" class="peer-item">
            <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px">
              <span style="font-weight:600">Server #{{ si + 1 }}</span>
              <el-button size="small" type="danger" text @click="rf.servers.splice(si,1)">{{ t('common.delete') }}</el-button>
            </div>
            <el-form label-width="110px" label-position="left" size="small">
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.serverAddress')">
                <el-input v-model="s.server" placeholder="vpn.example.com" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.serverPortLabel')">
                <el-input-number v-model="s.server_port" :min="1" :max="65535" style="width:100%" />
              </el-form-item>
              <el-form-item :label="t('singbox.protocol.endpoint.ovpn.serverNetwork')">
                <el-select v-model="s.network" style="width:100%">
                  <el-option label="UDP" value="udp" />
                  <el-option label="TCP" value="tcp" />
                </el-select>
              </el-form-item>
            </el-form>
          </div>
          <el-button size="small" @click="addOvpnServer">+ {{ t('singbox.protocol.endpoint.ovpn.addServer') }}</el-button>
        </el-tab-pane>
      </el-tabs>
      <template #footer>
        <div style="display:flex;justify-content:space-between;align-items:center;width:100%">
          <el-form-item :label="t('common.enabled')" label-width="auto" style="margin-bottom:0">
            <el-switch v-model="rf._enabled" />
          </el-form-item>
          <div>
            <el-button @click="dlg = false">{{ t('singbox.inbound.cancel') }}</el-button>
            <el-button type="primary" @click="save">{{ t('singbox.inbound.save') }}</el-button>
          </div>
        </div>
      </template>
    </el-dialog>
    <TlsCertProbe ref="tlsProbeRef" />
  </div>
</template>

<script setup>
import { computed, ref, reactive, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { MoreFilled, Edit, Delete, InfoFilled } from '@element-plus/icons-vue'
import client from '../../../api/client'
import { useClientPagination } from '../../../composables/useClientPagination'
import { useQueryState } from '../../../composables/useQueryState'
import PaginationBar from '../../../components/PaginationBar.vue'
import MobileCards from '../../../components/MobileCards.vue'
import { useIsMobile } from '../../../composables/useIsMobile'
import { buildEndpoint, parseEndpoint, endpointDefaultsForType, defaultTagForType, TAG_PREFIX_BY_TYPE, ENDPOINT_TYPES, ENDPOINT_TYPE_LABELS, IFACE_NAME_MAX_LEN, sanitizeEndpointConfig } from './singbox/utils/singboxEndpointBuild'
import EndpointDialFields from './singbox/endpoints/EndpointDialFields.vue'
import DetourSelect from './singbox/common/DetourSelect.vue'
import InterfaceSelect from './singbox/common/InterfaceSelect.vue'
import EndpointListenFields from './singbox/endpoints/EndpointListenFields.vue'
import { prefetchFreePort, takeFreePort } from './utils/freePort'
import { generatePassword, generatePsk } from './utils/credentials'
import { generateUsername } from './singbox/utils/singboxDefaults'
import { genRemark } from './utils/nodeNaming'
import TlsCertProbe from './common/TlsCertProbe.vue'
import CertPathSelect from './singbox/common/CertPathSelect.vue'

const props = defineProps({ data: Array, serverId: Number })
const emitFn = defineEmits(['update', 'saved'])
const { t } = useI18n()

const nodeBase = computed(() => `/node-servers/${props.serverId}`)
const form = reactive([])

// TLS 对端证书探测：masque-client 的 tls_certificate_public_key_sha256 只匹配叶子公钥
const tlsProbeRef = ref(null)
function openPinnedProbe(rf) {
  tlsProbeRef.value.open({ address: rf.server, port: rf.server_port, sni: rf.tls_server_name }, (result) => {
    rf.tls_certificate_public_key_sha256 = result.leafPubkeySha256Base64 || ''
  })
}
const { paged: epPaged, page: epPage, pageSize: epSize, total: epTotal } = useClientPagination(computed(() => form), { pageKey: 'sbEpPage', pageSizeKey: 'sbEpSize' })
const { isMobile } = useIsMobile()

// 手机端卡片字段（与桌面表格列一一对应；启用开关与编辑/删除在 actions 插槽里）
const sbEndpointCardFields = computed(() => [
  { label: t('singbox.protocol.endpoint.type'), text: (row) => row.type || 'wireguard' },
  { label: t('singbox.protocol.endpoint.listenPort'), text: (row) => row.listen_port || '-' },
  { label: t('singbox.protocol.endpoint.address'), text: (row) => (row.address || []).join?.(', ') || row.address || '-' },
  { label: t('singbox.protocol.endpoint.publicKey'), text: (row) => row.public_key ? row.public_key.substring(0, 20) + '...' : '-' },
  { label: t('singbox.protocol.endpoint.peers'), text: (row) => String(row.peers?.length || 0) },
])

const dlg = ref(false)
const editIdx = ref(-1)
const rf = reactive(endpointDefaultsForType('wireguard'))
const activeTab = useQueryState('sbetab', 'basic')

// Reset tab to valid one when type changes
watch(() => rf.type, (newType) => {
  const validTabs = {
    wireguard: ['basic', 'key', 'peers'],
    tailscale: ['basic'],
    openconnect: ['basic'],
    'openvpn-client': ['basic', 'ovpn-tls', 'ovpn-servers'],
    'openvpn-server': ['basic', 'users', 'ovpn-srv-tls'],
    'masque-client': ['basic', 'mq-tls'],
    'masque-server': ['basic', 'mq-tls', 'users'],
  }
  if (!validTabs[newType]?.includes(activeTab.value)) {
    activeTab.value = 'basic'
  }
})

async function showAdd() {
  editIdx.value = -1
  activeTab.value = 'basic'
  // 端口与入站编辑器对齐：取该节点未被占用的端口（含其它入站/端点占用）
  await prefetchFreePort(props.serverId)
  // 先清空：rf 是复用对象，上次【编辑】写入而 defaults 里没有的键会残留进
  // 新建对话框（表现为“新建还显示已创建端点的参数”）
  for (const k of Object.keys(rf)) delete rf[k]
  Object.assign(rf, endpointDefaultsForType('wireguard', takeFreePort(props.serverId)))
  prevEndpointType.value = rf.type
  dlg.value = true
  // 自动生成 WireGuard 密钥对
  if (rf.type === 'wireguard') {
    try {
      const data = await client.post(`${nodeBase.value}/binaries/wg-key?core_type=singbox`)
      if (data.privateKey) rf.private_key = data.privateKey
      if (data.publicKey) rf.public_key = data.publicKey
    } catch (e) {
      console.error('Generate WG keypair failed:', e)
    }
  }
}

// importWarp：从已注册的 WARP 凭据一键填充 WireGuard 端点 ✓
//
// 与 xray 出站页的 importWarp **同源**（同一套 /warp API：先查 status，未注册则 register ✓），
// 差别只在字段名 —— sing-box 的 wireguard 在 `endpoints` 里，peer 用 address/port ✓，
// 且 WARP 必需的 `reserved` 要写成 "148, 154, 190"（构建器会 split 后再 parseInt ✓）。
async function importWarp() {
  try {
    const warpBase = `/node-servers/${props.serverId}/warp`
    let status
    try { status = await client.get(`${warpBase}/status`, { params: { core_type: 'singbox' } }) } catch { status = null }
    if (!status || !status.registered) {
      ElMessage.info(t('protoCenter.outbounds.warpRegistering'))
      status = await client.post(`${warpBase}/register`, { core_type: 'singbox' })
      if (!status || !status.registered) {
        ElMessage.error(t('protoCenter.outbounds.warpRegisterFailed'))
        return
      }
    }
    // 同 xray 出站页：兜底拒绝 MASQUE/非 Curve25519 私钥。
    if (String(status.tunnel_type || '').toLowerCase() === 'masque' || !isWireGuardKey(status.private_key)) {
      ElMessage.error(t('protoCenter.outbounds.warpImportNotWireGuard'))
      return
    }
    rf.tag = 'warp-' + Math.random().toString(36).substring(2, 6)
    rf.mtu = 1280
    rf.private_key = status.private_key || ''
    const addrs = []
    if (status.address_ipv4) addrs.push(status.address_ipv4 + '/32')
    if (status.address_ipv6) addrs.push(status.address_ipv6 + '/128')
    rf.address = addrs
    rf._addressStr = addrs.join(', ')
    // reserved："[148,154,190]" → "148, 154, 190"
    let reserved = status.reserved || ''
    if (reserved.startsWith('[')) {
      try { reserved = JSON.parse(reserved).join(', ') } catch {}
    }
    const endpoint = status.endpoint || 'engage.cloudflareclient.com:2408'
    const ci = endpoint.lastIndexOf(':')
    rf.peers = [{
      public_key: status.public_key || '',
      address: ci > 0 ? endpoint.slice(0, ci) : endpoint,
      port: ci > 0 ? (parseInt(endpoint.slice(ci + 1), 10) || 0) : 0,
      pre_shared_key: '',
      persistent_keepalive_interval: 30,
      _allowedIPsStr: '0.0.0.0/0, ::/0',
      reserved,
    }]
    ElMessage.success(t('protoCenter.outbounds.warpImportSuccess'))
  } catch (e) {
    ElMessage.error(t('protoCenter.outbounds.warpImportFailed') + ': ' + (e.message || e))
  }
}

// WireGuard 私钥是 32 字节 base64（固定 44 字符）；MASQUE 的 EC 私钥更长。
function isWireGuardKey(key) {
  return typeof key === 'string' && key.length === 44 && /^[A-Za-z0-9+/]{43}=$/.test(key)
}

function showEdit(row) {
  editIdx.value = form.indexOf(row)
  activeTab.value = 'basic'
  const parsed = parseEndpoint(JSON.parse(JSON.stringify(row)))
  Object.assign(rf, parsed)
  rf._addressStr = Array.isArray(rf.address) ? rf.address.join(', ') : ''
  prevEndpointType.value = rf.type
  dlg.value = true
}

// 当前编辑的端点类型（切换类型时用于判断 tag/备注是否还是上一类型的默认值）
const prevEndpointType = ref('')
// tag/备注仍是机器生成的默认值（未被用户手改）时才随类型重新生成
function isDefaultTagFor(type, tag) {
  const prefix = TAG_PREFIX_BY_TYPE[type]
  return !!prefix && !!tag && tag.startsWith(prefix)
}
function isDefaultRemark(remark) {
  return /^Node-[a-z0-9]{6}$/.test(String(remark || ''))
}

async function onTypeChange() {
  const prevType = prevEndpointType.value
  const oldTag = rf.tag
  const oldRemark = rf._remark
  // 切类型 = 整套默认重置：先清空再赋值，避免上一类型的字段残留
  //（如 WireGuard 的 private_key 带进 Tailscale）
  const type = rf.type
  for (const k of Object.keys(rf)) delete rf[k]
  rf.type = type
  Object.assign(rf, endpointDefaultsForType(type, takeFreePort(props.serverId)))
  // 节点名称/标签：还是上一类型的**默认值**（未手改）→ 按新类型重新生成；
  // 用户改过的保留。否则会出现 "OpenVPN Server + wg-ep-xxx" 这种错位。
  rf.tag = isDefaultTagFor(prevType, oldTag) ? defaultTagForType(type) : (oldTag || rf.tag)
  rf._remark = isDefaultRemark(oldRemark) ? genRemark() : (oldRemark || rf._remark)
  prevEndpointType.value = type
  // 切换到 WireGuard 时自动生成密钥对
  if (rf.type === 'wireguard' && !rf.private_key) {
    try {
      const data = await client.post(`${nodeBase.value}/binaries/wg-key?core_type=singbox`)
      if (data.privateKey) rf.private_key = data.privateKey
      if (data.publicKey) rf.public_key = data.publicKey
    } catch (e) {
      console.error('Generate WG keypair failed:', e)
    }
  }
}

function onAddressChange(val) {
  rf.address = (val || '').split(',').map(s => s.trim()).filter(Boolean)
}

function onAdvertiseRoutesChange(val) {
  rf.advertise_routes = (val || '').split(',').map(s => s.trim()).filter(Boolean)
}

function onAdvertiseTagsChange(val) {
  rf.advertise_tags = (val || '').split(',').map(s => s.trim()).filter(Boolean)
}

function relayStaticEndpointsChange(val) {
  rf.relay_server_static_endpoints = (val || '').split(',').map(s => s.trim()).filter(Boolean)
}

function onDataCiphersChange(val) {
  rf.data_ciphers = (val || '').split(',').map(s => s.trim()).filter(Boolean)
}

function onOvpnRoutesChange(val) {
  rf.routes = (val || '').split(',').map(s => s.trim()).filter(Boolean)
}

function onPushRoutesChange(val) {
  rf.push_routes = (val || '').split(',').map(s => s.trim()).filter(Boolean)
}

function onPushDnsChange(val) {
  rf.push_dns = (val || '').split(',').map(s => s.trim()).filter(Boolean)
}

// 逗号分隔字符串 → 数组（结构化 DNS 服务器等内联编辑用）
function splitCsv(val) {
  return String(val || '').split(',').map(s => s.trim()).filter(Boolean)
}

function addPushDnsServer() {
  if (!Array.isArray(rf.push_dns_servers)) rf.push_dns_servers = []
  rf.push_dns_servers.push({ priority: 0, addresses: [], resolve_domains: [], dnssec: '', transport: '', sni: '' })
}

function onPushDhcpOptionsChange(val) {
  rf.push_dhcp_options = splitCsv(val)
}

function onPushRedirectGatewayFlagsChange(val) {
  rf.push_redirect_gateway_flags = splitCsv(val)
}

function onRedirectGatewayFlagsChange(val) {
  rf.redirect_gateway_flags = splitCsv(val)
}

function onPushSearchDomainsChange(val) {
  rf.push_search_domains = (val || '').split(',').map(s => s.trim()).filter(Boolean)
}

function onRemarkChange(val) {
  const prefix = rf.type === 'tailscale' ? 'ts-' :
                 rf.type === 'openconnect' ? 'oc-' :
                 rf.type === 'openvpn-client' ? 'ovpn-c-' :
                 rf.type === 'openvpn-server' ? 'ovpn-s-' :
                 rf.type === 'masque-client' ? 'mq-c-' :
                 rf.type === 'masque-server' ? 'mq-s-' : 'wg-'
  const suffix = val ? val.toLowerCase().replace(/\s+/g, '-').substring(0, 20) : Math.random().toString(36).substring(2, 6)
  if (!rf.tag || rf.tag.match(/^(wg|ts|oc|ovpn|mq)-/)) {
    rf.tag = prefix + suffix
  }
}

async function genWgKeyPair() {
  try {
    const data = await client.post(`${nodeBase.value}/binaries/wg-key?core_type=singbox`)
    rf.private_key = data.privateKey || ''
    rf.public_key = data.publicKey || ''
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || 'Generate failed')
  }
}

async function onPrivateKeyChange(val) {
  if (!val) { rf.public_key = ''; return }
  try {
    const data = await client.post(`${nodeBase.value}/binaries/wg-key?core_type=singbox`, { private_key: val })
    if (data.publicKey) rf.public_key = data.publicKey
  } catch {
    rf.public_key = ''
  }
}

function addPeer() {
  if (!rf.peers) rf.peers = []
  rf.peers.push({
    public_key: '',
    address: '127.0.0.1',
    port: 0,
    _allowedIPsStr: '0.0.0.0/0, ::/0',
    allowed_ips: ['0.0.0.0/0', '::/0'],
    pre_shared_key: '',
    persistent_keepalive_interval: 0,
    reserved: '',
  })
}

function addOvpnUser() {
  if (!rf.users) rf.users = []
  rf.users.push({ username: generateUsername(), password: generatePassword() })
}

// 端点服务端 TLS：从证书中心选择 → 按来源模式回填路径或 PEM 内容（与入站 TLS 同口径）
const ovpnCertId = ref('')
const masqueCertId = ref('')
// 证书来源模式：默认文件路径（老数据/切换类型后没写 _tlsCertMode 时也选中）
const endpointCertMode = computed({
  get: () => rf._tlsCertMode || 'file',
  set: (v) => { rf._tlsCertMode = v || 'file' },
})
async function applyCertToEndpoint(cert, serverName) {
  if (!cert) {
    rf.tls_certificate = ''
    rf.tls_certificate_path = ''
    rf.tls_key = ''
    rf.tls_key_path = ''
    return
  }
  if ((rf._tlsCertMode || 'file') === 'content') {
    // 内容模式：按需取 PEM；取不到退回文件路径模式
    try {
      const [certPem, keyPem] = await Promise.all([fetchCertPem(cert.id, 'cert'), fetchCertPem(cert.id, 'key')])
      rf.tls_certificate = certPem
      rf.tls_key = keyPem
      return
    } catch {
      rf._tlsCertMode = 'file'
    }
  }
  rf.tls_certificate_path = cert.fullchain_path || cert.cert_path || ''
  rf.tls_key_path = cert.key_path || ''
  if (serverName && cert.domain && !rf.tls_server_name) rf.tls_server_name = cert.domain
}
function onOvpnCertSelect(cert) {
  applyCertToEndpoint(cert, false)
}
function onMasqueCertSelect(cert) {
  applyCertToEndpoint(cert, true)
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

function addOvpnServer() {
  if (!rf.servers) rf.servers = []
  rf.servers.push({ server: '127.0.0.1', server_port: 1194, network: 'udp' })
}

async function save() {
  if (!rf.tag) { ElMessage.warning(t('singbox.inbound.tagRequired')); return }
  const cfg = buildEndpoint(rf)
  const payload = {
    core_type: 'singbox',
    endpoint_type: rf.type,
    remark: rf._remark || rf.tag || '',
    tag: rf.tag,
    enabled: rf._enabled !== false,
    config_json: cfg,
  }
  try {
    if (editIdx.value >= 0 && form[editIdx.value]?._id) {
      await client.put(`${nodeBase.value}/endpoint-configs/${form[editIdx.value]._id}`, payload)
    } else {
      await client.post(`${nodeBase.value}/endpoint-configs`, payload)
    }
    await restartCore()
    ElMessage.success(t('common.success'))
    dlg.value = false
    await loadEndpoints()
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || t('common.failed'))
  }
}

function handleAction(cmd, row) {
  if (cmd === 'edit') showEdit(row)
  else if (cmd === 'delete') {
    const i = form.indexOf(row)
    const ep = form[i]
    if (!ep) return
    ElMessageBox.confirm(t('common.deleteConfirm'), t('common.confirm'), { type: 'warning' })
      .then(async () => {
        try {
          if (ep._id) {
            await client.delete(`${nodeBase.value}/endpoint-configs/${ep._id}`)
            await restartCore()
          }
          form.splice(i, 1)
          ElMessage.success(t('common.deleteSuccess'))
        } catch (e) {
          ElMessage.error(e?.response?.data?.message || t('common.failed'))
        }
      })
      .catch(() => {})
  }
}

async function toggleEnabled(row) {
  const i = form.indexOf(row)
  if (i < 0) return
  const ep = form[i]
  if (!ep._id) return
  try {
    const cfg = buildEndpoint(ep)
    await client.put(`${nodeBase.value}/endpoint-configs/${ep._id}`, {
      core_type: 'singbox',
      endpoint_type: ep.type,
      remark: ep._remark || ep.tag || '',
      tag: ep.tag,
      enabled: ep._enabled !== false,
      config_json: cfg,
    })
    await restartCore()
  } catch (e) {
    ElMessage.error(e?.response?.data?.message || t('common.failed'))
    ep._enabled = !ep._enabled
  }
}

async function restartCore() {
  try {
    await client.post(`${nodeBase.value}/control`, { core_type: 'singbox', action: 'restart' })
  } catch (e) {
    console.error('restart failed:', e)
  }
}

async function fetchEndpointConfigs() {
  try {
    const res = await client.get(`${nodeBase.value}/endpoint-configs`, { params: { core_type: 'singbox' } })
    return res?.items || (Array.isArray(res) ? res : [])
  } catch {
    return []
  }
}

// 已和端点表对齐过的文档段内容（serverId + JSON），避免每次 load 都重复 PUT
const reconciledDocSections = new Set()

// 把 core_configs.endpoints 段里的历史端点迁到 endpoint_configs（与后端启动迁移
// 同一逻辑，幂等）。旧版编辑器把端点直接存在配置文档里，而端点编辑器只读写
// endpoint_configs；两份并存时列表只显示表里的记录，生成的配置却会合并两份 ——
// 表现为「新建一条把旧的顶掉，生成的 JSON 里却有多个」。
async function adoptLegacyDocEndpoints(apiItems) {
  const docEps = (Array.isArray(props.data) ? props.data : []).filter(ep => ep && typeof ep === 'object' && ep.tag)
  if (!docEps.length) return false
  const docKey = `${props.serverId}:${JSON.stringify(docEps)}`
  if (reconciledDocSections.has(docKey)) return false
  const known = new Set(apiItems.map(ep => ep.tag).filter(Boolean))
  let adopted = 0
  for (const ep of docEps) {
    if (known.has(ep.tag)) continue
    try {
      await client.post(`${nodeBase.value}/endpoint-configs`, {
        core_type: 'singbox',
        endpoint_type: ep.type || 'wireguard',
        remark: ep.tag,
        tag: ep.tag,
        enabled: true,
        config_json: sanitizeEndpointConfig(ep),
      })
      known.add(ep.tag)
      adopted++
    } catch (e) {
      console.error('adopt legacy endpoint failed:', ep.tag, e)
    }
  }
  // 文档段里的端点全部能在端点表找到后才清空文档段，让端点表成为唯一来源；
  // 有迁移失败的端点就保留文档段（运行时仍靠它，不能丢端点）。
  if (docEps.every(ep => known.has(ep.tag))) {
    try {
      await client.put(`${nodeBase.value}/protocols/singbox/section/endpoints`, [])
      reconciledDocSections.add(docKey)
    } catch (e) {
      console.error('clear endpoints section failed:', e)
    }
  }
  return adopted > 0
}

async function loadEndpoints() {
  let apiItems = await fetchEndpointConfigs()
  if (await adoptLegacyDocEndpoints(apiItems)) {
    apiItems = await fetchEndpointConfigs()
  }
  const loaded = new Set()

  form.splice(0, form.length)

  for (const ep of apiItems) {
    let cfg
    try { cfg = JSON.parse(ep.config_json) } catch { cfg = ep.config_json || {} }
    const parsed = parseEndpoint(cfg)
    parsed._id = ep.id
    parsed._remark = ep.remark || parsed._remark || ''
    parsed._enabled = ep.enabled !== false
    if (parsed.tag) loaded.add(parsed.tag)
    form.push(parsed)
  }

  // 文档段里尚未迁移成功的端点仍要显示（否则运行时在用、列表却看不到）
  if (Array.isArray(props.data)) {
    for (const ep of props.data) {
      if (!ep || !ENDPOINT_TYPES.includes(ep.type)) continue
      if (!ep.tag || loaded.has(ep.tag)) continue
      const parsed = parseEndpoint(JSON.parse(JSON.stringify(ep)))
      parsed._id = null
      parsed._enabled = parsed._enabled !== false
      form.push(parsed)
      loaded.add(parsed.tag)
    }
  }
  emitFn('saved', form.map(r => buildEndpoint(r)))
}

onMounted(() => {
  loadEndpoints()
  prefetchFreePort(props.serverId) // 预热空闲端口，新建端点时不再撞端口
})

defineExpose({ loadEndpoints })
</script>

<style scoped>
.peer-item {
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
  padding: 8px;
  margin-bottom: 8px;
}
.hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-top: 4px;
}
</style>
