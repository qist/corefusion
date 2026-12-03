<template>
  <div>
    <h2 style="margin-bottom:20px">Nginx {{ t('proxy.management') }}</h2>

    <!-- Port conflict warning -->
    <el-alert v-if="caddyRunning" type="warning" :closable="false" show-icon style="margin-bottom:16px">
      Caddy {{ t('proxy.isRunning') }}，{{ t('proxy.portConflictHint') }}
    </el-alert>

    <!-- Status Card -->
    <el-card shadow="hover" style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <div style="display:flex;align-items:center;gap:12px">
            <span style="font-size:18px;font-weight:600">Nginx</span>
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
<el-button v-if="proxyInfo.status!=='running'" type="success" @click="proxyAction('start')">{{ t('proxy.start') }}</el-button>
<el-button v-else type="danger" @click="proxyAction('stop')">{{ t('proxy.stop') }}</el-button>
              <el-button @click="proxyAction('restart')">{{ t('proxy.restart') }}</el-button>
              <el-button type="warning" plain @click="showReleases">{{ t('proxy.switchVersion') }}</el-button>
              <el-button plain @click="viewConfig">{{ t('proxy.viewConfig') }}</el-button>
            </template>
          </div>
        </el-col>
      </el-row>
    </el-card>

    <!-- Nginx Settings -->
    <el-card style="margin-bottom:20px">
      <template #header>
        <span>Nginx {{ t('proxy.settings') }}</span>
      </template>
      <el-tabs v-model="settingsTab">
        <el-tab-pane :label="t('proxy.nginxWorker')" name="worker">
          <el-form :model="settings" label-width="180px" size="small">
            <el-form-item label="worker_processes">
              <el-input v-model="settings.worker_processes" style="width:200px" />
            </el-form-item>
            <el-form-item label="worker_rlimit_nofile">
              <el-input v-model="settings.worker_rlimit_nofile" style="width:200px" />
            </el-form-item>
            <el-form-item label="worker_connections">
              <el-input v-model="settings.worker_connections" style="width:200px" />
            </el-form-item>
            <el-form-item label="worker_priority">
              <el-input v-model="settings.worker_priority" style="width:200px" />
            </el-form-item>
            <el-form-item label="worker_shutdown_timeout">
              <el-input v-model="settings.worker_shutdown_timeout" style="width:200px" placeholder="10s" />
            </el-form-item>
            <el-form-item label="daemon">
              <el-switch v-model="settings.daemon" />
            </el-form-item>
            <el-form-item label="multi_accept">
              <el-switch v-model="settings.multi_accept" />
            </el-form-item>
            <el-form-item label="use epoll">
              <el-switch v-model="settings.use_epoll" />
              <span style="font-size:12px;color:#909399;margin-left:8px">{{ t('proxy.useEpollHint') }}</span>
            </el-form-item>
            <el-divider content-position="left">{{ t('proxy.globalListen') }}</el-divider>
            <el-form-item :label="t('proxy.listenHttp')">
              <el-input v-model="settings.http_listen" style="width:240px" placeholder="80 / 0.0.0.0:80 / 127.0.0.1:80" />
            </el-form-item>
            <el-form-item :label="t('proxy.listenHttps')">
              <el-input v-model="settings.https_listen" style="width:240px" placeholder="443 / 0.0.0.0:443 / 127.0.0.1:443" />
            </el-form-item>
            <el-form-item v-if="settings.ipv6" :label="t('proxy.listenHttpV6')">
              <el-input v-model="settings.http_listen_v6" style="width:240px" placeholder="[::]:80 / [::1]:80" />
            </el-form-item>
            <el-form-item v-if="settings.ipv6" :label="t('proxy.listenHttpsV6')">
              <el-input v-model="settings.https_listen_v6" style="width:240px" placeholder="[::]:443 / [::1]:443" />
            </el-form-item>
            <el-form-item :label="t('proxy.listenQuic')">
              <el-input v-model="settings.quic_listen" style="width:240px" :placeholder="t('proxy.quicListenPlaceholder')" />
            </el-form-item>
            <el-form-item v-if="settings.ipv6" :label="t('proxy.listenQuicV6')">
              <el-input v-model="settings.quic_listen_v6" style="width:240px" :placeholder="t('proxy.quicListenV6Placeholder')" />
            </el-form-item>
            <div style="font-size:12px;color:#909399;margin:-4px 0 12px 150px">
              {{ t('proxy.globalListenHint') }}
            </div>
            <el-divider content-position="left">{{ t('proxy.network') }}</el-divider>
            <el-form-item label="IPv6">
              <el-switch v-model="settings.ipv6" />
              <span style="margin-left:8px;font-size:12px;color:#909399">{{ t('proxy.ipv6GlobalHint') }}</span>
            </el-form-item>
            <el-divider content-position="left">{{ t('proxy.tls') }}</el-divider>
            <el-form-item label="ssl_dhparam">
              <el-switch v-model="settings.ssl_dhparam" />
              <el-button size="small" style="margin-left:8px" @click="regenerateSslMaterial('dhparam')">{{ t('proxy.sslGenerate') }}</el-button>
              <span style="margin-left:8px;font-size:12px;color:#909399">{{ t('proxy.sslDhparamHint') }}</span>
            </el-form-item>
            <el-form-item label="ssl_session_ticket_key">
              <el-switch v-model="settings.ssl_session_ticket" />
              <el-button size="small" style="margin-left:8px" @click="regenerateSslMaterial('session_ticket')">{{ t('proxy.sslGenerate') }}</el-button>
              <span style="margin-left:8px;font-size:12px;color:#909399">{{ t('proxy.sslSessionTicketHint') }}</span>
            </el-form-item>
            <el-form-item label="resolver">
              <el-input v-model="settings.ssl_resolver" style="width:320px" clearable placeholder="8.8.8.8 1.1.1.1" />
              <div style="font-size:12px;color:#909399">{{ t('proxy.sslResolverHint') }}</div>
            </el-form-item>
            <el-divider content-position="left">{{ t('proxy.nginxHashTables') }}</el-divider>
            <el-form-item label="types_hash_max_size" label-width="260px">
              <el-input v-model="settings.types_hash_max_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="server_names_hash_max_size" label-width="260px">
              <el-input v-model="settings.server_names_hash_max_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="server_names_hash_bucket_size" label-width="260px">
              <el-input v-model="settings.server_names_hash_bucket_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="proxy_headers_hash_max_size" label-width="260px">
              <el-input v-model="settings.proxy_headers_hash_max_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="proxy_headers_hash_bucket_size" label-width="260px">
              <el-input v-model="settings.proxy_headers_hash_bucket_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="variables_hash_max_size" label-width="260px">
              <el-input v-model="settings.variables_hash_max_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="variables_hash_bucket_size" label-width="260px">
              <el-input v-model="settings.variables_hash_bucket_size" style="width:200px" />
            </el-form-item>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxLog')" name="log">
          <el-form :model="settings" label-width="150px" size="small">
            <el-form-item :label="t('proxy.logOutputMode')">
              <el-radio-group v-model="nginxLogMode" @change="onNginxLogModeChange">
                <el-radio-button value="file">{{ t('proxy.logToFile') }}</el-radio-button>
                <el-radio-button value="off">{{ t('proxy.logOff') }}</el-radio-button>
              </el-radio-group>
              <div style="margin-top:4px;font-size:12px;color:#909399">
                {{ nginxLogModeHint }}
              </div>
            </el-form-item>
            <el-divider />
            <template v-if="nginxLogMode === 'file'">
            <el-form-item :label="t('proxy.errorLog')">
              <el-switch v-model="settings.error_log" />
            </el-form-item>
            <el-form-item v-if="settings.error_log" :label="t('proxy.errorLogPath')">
              <el-input v-model="settings.error_log_path" style="width:300px" placeholder="logs/error.log" />
            </el-form-item>
            <el-form-item v-if="settings.error_log" :label="t('proxy.errorLogLevel')">
              <el-select v-model="settings.error_log_level" style="width:200px">
                <el-option label="debug" value="debug" />
                <el-option label="info" value="info" />
                <el-option label="notice" value="notice" />
                <el-option label="warn" value="warn" />
                <el-option label="error" value="error" />
                <el-option label="crit" value="crit" />
                <el-option label="alert" value="alert" />
                <el-option label="emerg" value="emerg" />
              </el-select>
            </el-form-item>
            <el-divider />
            <el-form-item :label="t('proxy.accessLog')">
              <el-switch v-model="settings.access_log" />
            </el-form-item>
            <el-form-item v-if="settings.access_log" :label="t('proxy.accessLogPath')">
              <el-input v-model="settings.access_log_path" style="width:300px" placeholder="logs/access.log" />
            </el-form-item>
            <el-divider content-position="left">{{ t('proxy.streamAccessLog') }}</el-divider>
            <el-form-item label="stream access_log">
              <el-switch v-model="settings.stream_log" />
            </el-form-item>
            <el-form-item v-if="settings.stream_log" :label="t('proxy.logPath')">
              <el-input v-model="settings.stream_log_path" style="width:300px" placeholder="logs/stream.log" />
            </el-form-item>
            <el-form-item v-if="settings.stream_log" :label="t('proxy.logFormat')">
              <el-select v-model="settings.stream_log_format" style="width:200px">
                <el-option label="basic" value="basic" />
                <el-option label="json" value="json" />
              </el-select>
            </el-form-item>
            </template>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxHttp')" name="http">
          <el-form :model="settings" label-width="240px" size="small">
            <el-form-item label="client_header_buffer_size">
              <el-input v-model="settings.client_header_buffer_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="large_client_header_buffers">
              <el-input v-model="settings.large_client_header_buffers" style="width:200px" placeholder="4 128k" />
            </el-form-item>
            <el-form-item label="client_header_timeout">
              <el-input v-model="settings.client_header_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="client_body_timeout">
              <el-input v-model="settings.client_body_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="client_max_body_size">
              <el-input v-model="settings.client_max_body_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="client_body_buffer_size">
              <el-input v-model="settings.client_body_buffer_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="send_timeout">
              <el-input v-model="settings.send_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="keepalive_timeout">
              <el-input v-model="settings.keepalive_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="keepalive_requests">
              <el-input v-model="settings.keepalive_requests" style="width:200px" />
            </el-form-item>
            <el-divider content-position="left">{{ t('proxy.nginxFileIo') }}</el-divider>
            <el-form-item label="sendfile">
              <el-switch v-model="settings.sendfile" />
            </el-form-item>
            <el-form-item v-if="settings.sendfile" label="sendfile_max_chunk">
              <el-input v-model="settings.sendfile_max_chunk" style="width:200px" />
            </el-form-item>
            <el-form-item label="tcp_nopush">
              <el-switch v-model="settings.tcp_nopush" />
            </el-form-item>
            <el-form-item label="tcp_nodelay">
              <el-switch v-model="settings.tcp_nodelay" />
            </el-form-item>
            <el-form-item label="aio">
              <el-switch v-model="settings.aio" />
            </el-form-item>
            <el-form-item v-if="settings.aio" label="aio_write">
              <el-switch v-model="settings.aio_write" />
            </el-form-item>
            <el-form-item label="disable_symlinks">
              <el-switch v-model="settings.disable_symlinks" />
            </el-form-item>
            <el-form-item label="proxy_store">
              <el-switch v-model="settings.proxy_store" />
            </el-form-item>
            <el-form-item label="log_not_found">
              <el-switch v-model="settings.log_not_found" />
            </el-form-item>
            <el-form-item label="vhost_traffic_status">
              <el-switch v-model="settings.vhost_traffic_status" />
            </el-form-item>
            <el-divider content-position="left">{{ t('proxy.nginxHeadersConn') }}</el-divider>
            <el-form-item label="server_tokens">
              <el-switch v-model="settings.server_tokens" />
            </el-form-item>
            <el-form-item label="underscores_in_headers">
              <el-switch v-model="settings.underscores_in_headers" />
            </el-form-item>
            <el-form-item label="ignore_invalid_headers">
              <el-switch v-model="settings.ignore_invalid_headers" />
            </el-form-item>
            <el-form-item label="reset_timedout_connection">
              <el-switch v-model="settings.reset_timedout_connection" />
            </el-form-item>
            <el-form-item label="charset">
              <el-input v-model="settings.charset" style="width:200px" />
            </el-form-item>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxProxy')" name="proxy">
          <el-form :model="settings" label-width="200px" size="small">
            <el-form-item label="proxy_connect_timeout">
              <el-input v-model="settings.proxy_connect_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="proxy_read_timeout">
              <el-input v-model="settings.proxy_read_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="proxy_send_timeout">
              <el-input v-model="settings.proxy_send_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="proxy_buffer_size">
              <el-input v-model="settings.proxy_buffer_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="proxy_buffers">
              <el-input v-model="settings.proxy_buffers" style="width:200px" />
            </el-form-item>
            <el-form-item label="proxy_busy_buffers_size">
              <el-input v-model="settings.proxy_busy_buffers_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="proxy_ignore_client_abort">
              <el-switch v-model="settings.proxy_ignore_client_abort" />
            </el-form-item>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxFastcgi')" name="fastcgi">
          <el-form :model="settings" label-width="260px" size="small">
            <el-form-item label="fastcgi_connect_timeout">
              <el-input v-model="settings.fastcgi_connect_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="fastcgi_send_timeout">
              <el-input v-model="settings.fastcgi_send_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="fastcgi_read_timeout">
              <el-input v-model="settings.fastcgi_read_timeout" style="width:200px" />
            </el-form-item>
            <el-form-item label="fastcgi_buffer_size">
              <el-input v-model="settings.fastcgi_buffer_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="fastcgi_buffers">
              <el-input v-model="settings.fastcgi_buffers" style="width:200px" placeholder="4 32k" />
            </el-form-item>
            <el-form-item label="fastcgi_busy_buffers_size">
              <el-input v-model="settings.fastcgi_busy_buffers_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="fastcgi_temp_file_write_size">
              <el-input v-model="settings.fastcgi_temp_file_write_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="fastcgi_intercept_errors">
              <el-switch v-model="settings.fastcgi_intercept_errors" />
            </el-form-item>
            <el-form-item label="fastcgi_ignore_client_abort">
              <el-switch v-model="settings.fastcgi_ignore_client_abort" />
            </el-form-item>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxGzip')" name="gzip">
          <el-form :model="settings" label-width="200px" size="small">
            <el-form-item label="gzip">
              <el-switch v-model="settings.gzip" />
            </el-form-item>
            <el-form-item label="gzip_comp_level">
              <el-input v-model="settings.gzip_comp_level" style="width:200px" />
            </el-form-item>
            <el-form-item label="gzip_min_length">
              <el-input v-model="settings.gzip_min_length" style="width:200px" />
            </el-form-item>
            <el-form-item label="gzip_http_version">
              <el-input v-model="settings.gzip_http_version" style="width:200px" placeholder="1.0" />
            </el-form-item>
            <el-form-item label="gzip_buffers">
              <el-input v-model="settings.gzip_buffers" style="width:200px" placeholder="4 16k" />
            </el-form-item>
            <el-form-item label="gzip_disable">
              <el-input v-model="settings.gzip_disable" style="width:200px" placeholder="msie6" />
            </el-form-item>
            <el-form-item label="gzip_proxied">
              <el-input v-model="settings.gzip_proxied" style="width:200px" placeholder="any" />
            </el-form-item>
            <el-form-item label="gzip_vary">
              <el-switch v-model="settings.gzip_vary" />
            </el-form-item>
            <el-form-item label="gzip_types">
              <el-input v-model="settings.gzip_types" type="textarea" :rows="3" style="width:100%" />
            </el-form-item>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxBrotli')" name="brotli">
          <el-form :model="settings" label-width="200px" size="small">
            <el-form-item label="brotli">
              <el-switch v-model="settings.brotli" />
            </el-form-item>
            <el-form-item label="brotli_comp_level">
              <el-input v-model="settings.brotli_comp_level" style="width:200px" />
            </el-form-item>
            <el-form-item label="brotli_min_length">
              <el-input v-model="settings.brotli_min_length" style="width:200px" />
            </el-form-item>
            <el-form-item label="brotli_buffers">
              <el-input v-model="settings.brotli_buffers" style="width:200px" placeholder="16 8k" />
            </el-form-item>
            <el-form-item label="brotli_window">
              <el-input v-model="settings.brotli_window" style="width:200px" />
            </el-form-item>
            <el-form-item label="brotli_static">
              <el-switch v-model="settings.brotli_static" />
            </el-form-item>
            <el-form-item label="brotli_types">
              <el-input v-model="settings.brotli_types" type="textarea" :rows="3" style="width:100%" />
            </el-form-item>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxHttp23')" name="http23">
          <el-form :model="settings" label-width="280px" size="small">
            <el-form-item label="http2_chunk_size">
              <el-input v-model="settings.http2_chunk_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="http2_body_preread_size">
              <el-input v-model="settings.http2_body_preread_size" style="width:200px" />
            </el-form-item>
            <el-form-item label="http2_max_concurrent_streams">
              <el-input v-model="settings.http2_max_concurrent_streams" style="width:200px" />
            </el-form-item>
            <el-form-item label="http2_recv_buffer_size">
              <el-input v-model="settings.http2_recv_buffer_size" style="width:200px" />
            </el-form-item>
            <el-divider content-position="left">{{ t('proxy.nginxHttp3Quic') }}</el-divider>
            <el-form-item label="http3">
              <el-switch v-model="settings.http3" />
            </el-form-item>
            <template v-if="settings.http3">
              <el-form-item label="http3_max_concurrent_streams">
                <el-input v-model="settings.http3_max_concurrent_streams" style="width:200px" />
              </el-form-item>
              <el-form-item label="http3_stream_buffer_size">
                <el-input v-model="settings.http3_stream_buffer_size" style="width:200px" />
              </el-form-item>
              <el-form-item label="http3_hq">
                <el-switch v-model="settings.http3_hq" />
                <span style="margin-left:8px;font-size:12px;color:#909399">{{ t('proxy.http3HqHint') }}</span>
              </el-form-item>
              <el-form-item label="quic_retry">
                <el-switch v-model="settings.quic_retry" />
              </el-form-item>
              <el-form-item label="quic_gso">
                <el-switch v-model="settings.quic_gso" />
              </el-form-item>
              <el-form-item label="quic_active_connection_id_limit">
                <el-input v-model="settings.quic_active_connection_id_limit" style="width:200px" />
              </el-form-item>
            </template>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxLimit')" name="limit">
          <el-form :model="settings" label-width="200px" size="small">
            <el-form-item label="limit_conn_zone">
              <el-input v-model="settings.limit_conn_zone" style="width:400px" />
            </el-form-item>
            <el-form-item label="limit_conn">
              <el-input v-model="settings.limit_conn" style="width:200px" />
            </el-form-item>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxCollisionWaf')" name="waf">
          <el-form :model="settings" label-width="200px" size="small">
<el-form-item :label="t('proxy.luaEnabled')">
<el-tag type="success" size="small">ON</el-tag>
<span style="margin-left:12px;font-size:12px;color:#909399">{{ t('proxy.luaEnabledHint') }}</span>
</el-form-item>
            <el-divider />
            <el-form-item :label="t('proxy.wafEnabled')">
              <el-switch v-model="wafMasterEnabled" :loading="wafStatusSaving" @change="saveWafMasterSwitch" />
              <span style="margin-left:12px;font-size:12px;color:#909399">{{ t('proxy.wafEnabledHint') }}</span>
            </el-form-item>
            <div v-if="wafMasterEnabled" style="margin-left:20px;padding:12px;background:#f5f7fa;border-radius:4px;font-size:13px;color:#606266">
              <div>{{ t('proxy.wafFeatures') }}</div>
              <ul style="margin-top:8px;line-height:1.8">
                <li>{{ t('proxy.wafFeatureUrl') }}</li>
                <li>{{ t('proxy.wafFeatureArgs') }}</li>
                <li>{{ t('proxy.wafFeatureUa') }}</li>
                <li>{{ t('proxy.wafFeatureCookie') }}</li>
                <li>{{ t('proxy.wafFeaturePost') }}</li>
                <li>{{ t('proxy.wafFeatureCc') }}</li>
                <li>{{ t('proxy.wafFeatureIp') }}</li>
              </ul>
            </div>
          </el-form>
        </el-tab-pane>
        <el-tab-pane :label="t('proxy.nginxCustom')" name="custom">
          <el-input v-model="settings.custom_config" type="textarea" :rows="10" style="font-family:monospace" :placeholder="t('proxy.nginxCustomHint')" />
        </el-tab-pane>
      </el-tabs>
      <div style="margin-top:12px;text-align:right">
        <el-button type="success" @click="saveSettings">{{ t('common.save') }}</el-button>
        <el-button @click="fetchSettings">{{ t('common.reset') }}</el-button>
      </div>
    </el-card>

    <!-- WAF Management -->
    <el-card style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <span>WAF {{ t('proxy.management') }}</span>
<el-tag :type="wafMasterEnabled ? 'success' : 'info'" size="small">
{{ wafMasterEnabled ? 'ON' : 'OFF' }}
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

    <!-- SNI Routing -->
    <el-card style="margin-bottom:20px">
      <template #header>
        <div style="display:flex;justify-content:space-between;align-items:center">
          <div style="display:flex;align-items:center;gap:12px">
            <span>SNI {{ t('proxy.routing') }}</span>
            <el-switch v-model="settings.stream_sni_enabled" @change="onSNIToggle" />
          </div>
          <div v-if="settings.stream_sni_enabled" style="display:flex;gap:8px;align-items:center">
            <el-button size="small" type="primary" @click="showAddSNI">+ SNI {{ t('proxy.rule') }}</el-button>
          </div>
        </div>
      </template>
      <template v-if="settings.stream_sni_enabled">
        <el-alert
          type="info"
          :closable="false"
          show-icon
          style="margin-bottom:16px"
          :title="t('proxy.sniAutoDerivedHint')"
        />
        <div style="display:flex;gap:16px;align-items:flex-end;flex-wrap:wrap;margin-bottom:16px">
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.sniListenAddr') }}</div>
            <el-input v-model="settings.sni_listen_addr" size="small" style="width:190px" placeholder="443 / 0.0.0.0:443 / [::]:443" />
            <div style="font-size:11px;color:#909399;margin-top:2px">{{ t('proxy.sniListenAddrHint') }}</div>
          </div>
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.sniIPv6') }}</div>
            <div style="display:flex;gap:6px;align-items:center">
              <el-switch v-model="settings.stream_ipv6" />
              <el-input
                v-if="settings.stream_ipv6"
                v-model="settings.stream_ipv6_listen_addr"
                size="small"
                style="width:190px"
                placeholder=":: / ::1 / [2001:db8::1]:8443"
              />
            </div>
            <div style="font-size:11px;color:#909399;margin-top:2px">{{ t('proxy.ipv6ListenAddrHint') }}</div>
          </div>
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.sniDefaultBackend') }}</div>
            <!-- 用 autocomplete 而不是 allow-create 的 select：手输地址后无需回车即写入 v-model，
                 否则点「保存」时输入文本会丢，表现为"改了不生效、刷新还原"。 -->
            <el-autocomplete
              v-model="settings.stream_default_target"
              :fetch-suggestions="querySniDefault"
              size="small"
              style="width:190px"
              clearable
              :placeholder="sniDefaultPlaceholder"
            >
              <template #default="{ item }">
                <span>{{ item.label }}</span>
              </template>
            </el-autocomplete>
            <div style="font-size:11px;color:#909399;margin-top:2px">{{ t('proxy.sniDefaultBackendHint') }}</div>
          </div>
          <div>
            <!-- 独立设置（默认 8443）：公网 443 归 stream，本地 HTTPS 与 fallback 都落这里。
                 之前改成跟随 https_listen → 默认 https_listen=443 时 fallback 变成
                 127.0.0.1:443，与公网分流端口冲突。 -->
            <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.localHttpsPort') }}</div>
            <el-input v-model="settings.sni_local_port" size="small" style="width:190px" placeholder="8443 / 127.0.0.1:8443" />
            <div style="font-size:11px;color:#909399;margin-top:2px">{{ t('proxy.localHttpsPortHint') }}</div>
          </div>
          <el-button size="small" type="success" @click="saveSettings">{{ t('common.save') }}</el-button>
          <el-button v-if="settings.stream_sni_enabled" size="small" type="warning" @click="batchMigrate">{{ t('proxy.batchMigrate') }}</el-button>
        </div>
        <!-- Stream settings inline -->
        <div style="display:flex;gap:16px;align-items:flex-end;flex-wrap:wrap;margin-bottom:16px;padding:12px;background:#f5f7fa;border-radius:4px">
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.proxyProtocol') }}</div>
            <el-switch v-model="settings.stream_proxy_protocol" />
          </div>
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.streamPrereadTimeout') }}</div>
            <el-input v-model="settings.stream_preread_timeout" size="small" style="width:100px" placeholder="3s" />
          </div>
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">proxy_connect_timeout</div>
            <el-input v-model="settings.stream_connect_timeout" size="small" style="width:100px" placeholder="1s" />
          </div>
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.streamProxyTimeout') }}</div>
            <el-input v-model="settings.stream_timeout" size="small" style="width:100px" placeholder="1h" />
          </div>
          <div>
            <div style="font-size:12px;color:#909399;margin-bottom:4px">stream_nontls_target</div>
            <el-input v-model="settings.stream_nontls_target" size="small" style="width:170px" placeholder="127.0.0.1:8444" />
            <div style="font-size:11px;color:#909399;margin-top:2px">{{ t('proxy.streamNontlsHint') }}</div>
          </div>
        </div>
        <el-table v-if="!isMobile" :data="sniPagedList" stripe size="small">
          <el-table-column :label="t('common.status')" width="70">
            <template #default="{row}">
              <el-switch v-model="row.enabled" size="small" @change="toggleSite(row)" />
            </template>
          </el-table-column>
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
            <span style="font-size:12px;color:#909399">{{ t('common.enabled') }}</span>
            <el-switch v-model="row.enabled" size="small" @change="toggleSite(row)" />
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
          <template #default="{row}">
            <span style="color:#409eff;font-weight:600">:{{ row.listen_port || row.path }}</span>
          </template>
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
        <el-table-column :label="t('protoCenter.masque.path')" min-width="100">
          <template #default="{row}">
            <span v-if="row.listen_port" style="color:#409eff;font-weight:600">:{{ row.listen_port }}</span>
            <span v-if="row.path"> {{ row.path }}</span>
            <span v-if="!row.path && !row.listen_port" style="color:#c0c4cc">/</span>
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
<!-- 本站点 WAF（location 级）：关闭 → 该 location 注入 set $waf_enable off -->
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
            <span style="font-size:12px;color:#909399">{{ t('site.waf') }}</span>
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

    <!-- Config View Dialog -->
    <el-dialog v-model="configViewVisible" title="nginx.conf" width="700">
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
<el-form-item :label="t('proxy.sniListenAddr')">
<el-input v-model="sniForm.listen_addr" placeholder="443 / 0.0.0.0:443 / [::]:443" />
<div style="font-size:12px;color:#909399;margin-top:4px">{{ t('proxy.sniListenAddrHint') }}</div>
</el-form-item>
<el-form-item :label="t('proxy.sniIPv6')">
  <el-switch v-model="sniForm.enable_ipv6" />
  <div v-if="sniForm.enable_ipv6" style="margin-top:6px">
    <el-input v-model="sniForm.ipv6_listen_addr" style="width:260px" :placeholder="settings.stream_ipv6_listen_addr || '[::]:443'" />
    <div style="font-size:12px;color:#909399;margin-top:4px">{{ t('proxy.siteIPv6ListenHint') }}</div>
  </div>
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

    <!-- Site Dialog -->
    <el-dialog v-model="importDialogVisible" :title="t('proxy.importConfig')" width="900px" top="5vh">
      <el-alert type="info" :closable="false" style="margin-bottom:10px" :title="t('proxy.importConfigHint')" />
      <el-input v-model="importForm.content" type="textarea" :rows="12" placeholder="server { ... }" />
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
        <el-table-column prop="listen_port" :label="t('proxy.listenPort')" width="100" />
        <el-table-column prop="backend_path" :label="t('site.backend')" width="150" />
      </el-table>
      <template #footer>
        <el-button @click="importDialogVisible=false">{{ t('common.cancel') }}</el-button>
        <el-button :loading="importForm.loading" @click="runImport(true)">{{ t('proxy.importParse') }}</el-button>
        <el-button type="primary" :loading="importForm.loading" :disabled="!importPreview.length" @click="runImport(false)">{{ t('proxy.importApply') }}</el-button>
      </template>
    </el-dialog>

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
<el-form-item :label="t('site.upstream')" v-if="siteForm.template!=='static' && siteForm.template!=='portal_forward' && siteForm.template!=='subscription_forward' && siteForm.template!=='panel_forward' && siteForm.template!=='reality' && siteForm.template!=='sni' && siteForm.template!=='echo_ip' && siteForm.template!=='return_code'">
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
        <el-form-item :label="t('site.rootDirectory')" v-if="siteForm.template==='static'">
          <div v-for="(up, idx) in siteForm.upstreams" :key="idx" style="display:flex;gap:8px;margin-bottom:6px;align-items:center">
            <el-input v-model="siteForm.upstreams[idx]" placeholder="/var/www/mysite" style="flex:1" />
            <el-button v-if="siteForm.upstreams.length > 1" size="small" type="danger" plain @click="siteForm.upstreams.splice(idx, 1)">-</el-button>
          </div>
          <el-button size="small" @click="siteForm.upstreams.push('')">+ {{ t('common.add') }}</el-button>
        </el-form-item>
        <el-form-item v-if="siteForm.template==='redirect'" :label="t('proxy.redirectTarget')">
          <el-input v-model="siteForm.backend_path" placeholder="https://example.com" />
          <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.redirectTargetHint') }}</div>
        </el-form-item>
        <el-form-item v-if="siteForm.template==='return_code'" :label="t('proxy.returnCode')">
          <el-input v-model="siteForm.backend_path" placeholder="204" style="width:120px" />
          <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.returnCodeHint') }}</div>
        </el-form-item>
        <el-form-item v-if="showInboundSelect && siteForm.inbound_mode==='link'" :label="t('proxy.associateInbound')">
          <el-select :model-value="currentInboundId" filterable :placeholder="t('proxy.selectInbound')" style="width:100%" @change="onInboundSelect">
            <el-option v-for="ib in filteredInbounds" :key="ib.id" :label="inboundLabel(ib)" :value="ib.id" :disabled="isInboundAssociated(ib)" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="siteForm.template==='l4'" :label="t('proxy.listenPort')">
          <el-input v-model="siteForm.listen_port" placeholder="443" style="width:120px" />
        </el-form-item>
        <!-- Reality 模板：
             - Xray 入口：127.0.0.1 端口 或 unix socket，带 PROXY Protocol（xver=1）
             - sing-box 入口：独立的本地 TCP 端口，不带 PROXY Protocol（sing-box 不发 PP） -->
        <template v-else-if="siteForm.template==='reality'">
          <el-form-item :label="t('proxy.realityListenMode')">
            <el-radio-group v-model="siteForm.listen_mode">
              <el-radio-button value="tcp">{{ t('proxy.realityListenTcp') }}</el-radio-button>
              <el-radio-button value="unix">{{ t('proxy.realityListenUnix') }}</el-radio-button>
            </el-radio-group>
            <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.realityListenHint') }}</div>
          </el-form-item>
          <el-form-item v-if="siteForm.listen_mode==='unix'" :label="t('proxy.realitySocket')">
            <el-input v-model="siteForm.listen_socket" placeholder="/dev/shm/nginx.sock" style="width:320px" />
            <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.realitySocketHint') }}</div>
          </el-form-item>
          <el-form-item v-else :label="t('proxy.realityPort')">
            <el-input v-model="siteForm.listen_port" placeholder="9443" style="width:160px" />
            <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.realityPortHint') }}</div>
          </el-form-item>
          <!-- sing-box 只能连 host:port 且不发 PROXY Protocol：单独给一个本地端口。
               与上面的 Xray 入口（端口/socket，带 PP）可以同时存在。留空 = 不给 sing-box。 -->
          <el-form-item :label="t('proxy.realityExtraPort')">
            <el-input v-model="siteForm.singbox_listen_port" placeholder="9444" style="width:160px" />
            <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.realityExtraPortHint') }}</div>
          </el-form-item>
        </template>
        <el-form-item v-else :label="siteForm.template==='sni' ? t('proxy.sniListenAddr') : t('proxy.listenPort')">
          <el-input v-model="siteForm.listen_port" :placeholder="siteForm.template==='sni' ? '443 / 0.0.0.0:443' : '80'" style="width:160px" />
        </el-form-item>
        <el-form-item v-if="siteForm.template==='sni'" :label="t('proxy.sniDomain')">
          <el-input v-model="siteForm.domain" placeholder="www.example.com" />
        </el-form-item>
        <el-form-item v-else :label="t('protoCenter.masque.path')">
          <el-input v-model="siteForm.path" :placeholder="t('proxy.pathHint')" />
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
<el-form-item v-if="siteForm.template!=='sni' && siteForm.template!=='static' && siteForm.template!=='portal_forward' && siteForm.template!=='subscription_forward' && siteForm.template!=='panel_forward' && siteForm.template!=='reality'" :label="t('proxy.template')">
            <el-select v-model="siteForm.template" style="width:100%" @change="onTemplateChange">
            <el-option label="HTTP" value="http" />
            <el-option :label="t('proxy.templateEchoIp')" value="echo_ip" />
            <el-option :label="t('proxy.templateRedirect')" value="redirect" />
            <el-option :label="t('proxy.templateReturnCode')" value="return_code" />
            <el-option label="WebSocket" value="websocket" />
            <el-option label="gRPC" value="grpc" />
            <el-option label="XHTTP" value="xhttp" />
            <el-option label="HTTPUpgrade" value="httpupgrade" />
            <el-option :label="t('proxy.templateL4')" value="l4" />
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
            <el-option :label="t('proxy.templateL4')" value="l4" />
            <el-option :label="t('site.static')" value="static" />
            <el-option v-if="isSpecialTemplate" :label="specialTemplateLabel" :value="siteForm.template" />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('proxy.proxyProtocol')">
          <!-- SNI 转发：按域名选择 PROXY Protocol 版本（v1 文本 / v2 二进制 / 关闭）。
               老 nginx 无 stream_pp_var 补丁时，面板会自动回退整组 v1。 -->
          <el-select v-if="siteForm.template==='sni'" v-model="siteForm.proxy_protocol_version" style="width:220px">
            <el-option :label="t('common.close')" value="off" />
            <el-option label="v1" value="v1" />
            <el-option label="v2" value="v2" />
          </el-select>
          <el-switch v-else v-model="siteForm.proxy_protocol" :disabled="siteForm.template==='reality'" />
          <div v-if="siteForm.template==='sni'" style="font-size:12px;color:#909399;margin-top:4px">{{ t('proxy.proxyProtocolVersionHint') }}</div>
          <span v-if="siteForm.template==='reality'" style="font-size:12px;color:#909399;margin-left:8px">{{ t('common.required') }}</span>
        </el-form-item>
        <el-form-item label="IPv6">
          <el-switch v-model="siteForm.enable_ipv6" />
          <div v-if="siteForm.enable_ipv6" style="margin-top:6px">
            <el-input v-model="siteForm.ipv6_listen_addr" style="width:260px" :placeholder="(isTcpForward ? settings.stream_ipv6_listen_addr : settings.https_listen_v6) || '[::1]:443'" />
            <div style="color:#909399;font-size:12px;margin-top:4px">{{ t('proxy.siteIPv6ListenHint') }}</div>
          </div>
        </el-form-item>
        <!-- SNI / L4 为 TCP 层（layer4）转发，不终止 TLS、不做 HTTP 路由：证书/日志/跳转/WAF 对其无效，隐藏之 -->
        <template v-if="!isTcpForward">
        <el-form-item :label="t('proxy.useCertificate')">
          <el-switch v-model="siteForm.use_cert" :disabled="siteForm.template==='reality'" @change="onToggleCert" />
          <span v-if="siteForm.template==='reality'" style="font-size:12px;color:#909399;margin-left:8px">{{ t('common.required') }}</span>
        </el-form-item>
        <!-- 双证书：同域名签了 ECC + RSA 时，是否把两张都挂到本站点 ✓ -->
        <el-form-item v-if="siteForm.use_cert" :label="t('proxy.dualCert')">
          <el-switch v-model="siteForm.dual_cert" />
          <span style="font-size:12px;color:#909399;margin-left:8px">{{ t('proxy.dualCertHint') }}</span>
        </el-form-item>
        <el-form-item v-if="siteForm.use_cert" :label="t('proxy.selectCert')">
          <el-select v-model="siteForm.cert_id" style="width:100%" clearable @change="onSiteCertSelect" :placeholder="t('proxy.selectCert')">
            <el-option v-for="c in certificates" :key="c.id" :label="`${c.domain} (${(c.key_type||'').toUpperCase()}${c.key_bits?' '+c.key_bits:''} · ${c.issuer})`" :value="c.id" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="siteForm.use_cert" :label="t('proxy.certPath')">
          <el-input v-model="siteForm.cert_path" placeholder="/path/to/cert.pem" />
        </el-form-item>
        <el-form-item v-if="siteForm.use_cert" :label="t('proxy.keyPath')">
          <el-input v-model="siteForm.key_path" placeholder="/path/to/key.pem" />
        </el-form-item>
        <template v-if="siteForm.use_cert">
          <el-divider content-position="left">{{ t('proxy.tlsSettings') }}</el-divider>
          <el-form-item label="HTTP/2">
            <el-switch v-model="siteForm.enable_http2" />
          </el-form-item>
          <el-form-item label="QUIC">
            <el-switch v-model="siteForm.enable_quic" />
          </el-form-item>
          <el-form-item label="ssl_early_data">
            <el-switch v-model="siteForm.enable_early_data" />
          </el-form-item>
          <el-form-item label="ssl_stapling">
            <el-switch v-model="siteForm.enable_stapling" />
          </el-form-item>
          <el-form-item label="ssl_protocols">
            <el-select v-model="siteForm.ssl_protocols" style="width:100%" allow-filter>
<el-option :label="t('proxy.tlsDefault')" value="TLSv1.2 TLSv1.3" />
<el-option :label="t('proxy.tlsCompatible')" value="TLSv1 TLSv1.1 TLSv1.2 TLSv1.3" />
<el-option :label="t('proxy.tlsSecure')" value="TLSv1.3" />
            </el-select>
          </el-form-item>
          <el-form-item label="ssl_ciphers">
<el-select v-model="siteForm.ssl_ciphers" style="width:100%" allow-filter clearable :placeholder="t('proxy.leaveEmptyDefault')">
<el-option :label="t('proxy.cipherModern')" value="ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305" />
<el-option :label="t('proxy.cipherCompatible')" value="ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305:DHE-RSA-AES128-GCM-SHA256:DHE-RSA-AES256-GCM-SHA384:DHE-RSA-CHACHA20-POLY1305" />
<el-option :label="t('proxy.cipherLegacy')" value="@SECLEVEL=0:ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305:DHE-RSA-AES128-GCM-SHA256:DHE-RSA-AES256-GCM-SHA384:DHE-RSA-CHACHA20-POLY1305:ECDHE-ECDSA-AES128-SHA256:ECDHE-RSA-AES128-SHA256:ECDHE-ECDSA-AES128-SHA:ECDHE-RSA-AES128-SHA:ECDHE-ECDSA-AES256-SHA384:ECDHE-RSA-AES256-SHA384:ECDHE-ECDSA-AES256-SHA:ECDHE-RSA-AES256-SHA:DHE-RSA-AES128-SHA256:DHE-RSA-AES256-SHA256:AES128-GCM-SHA256:AES256-GCM-SHA384:AES128-SHA256:AES256-SHA256:AES128-SHA:AES256-SHA:DES-CBC3-SHA" />
            </el-select>
          </el-form-item>
          <el-form-item label="ssl_ecdh_curve">
<el-select v-model="siteForm.ssl_ecdh_curve" style="width:100%" allow-filter clearable :placeholder="t('proxy.leaveEmptyDefault')">
<el-option :label="t('proxy.ecdhDefault')" value="X25519:prime256v1:secp384r1" />
              <el-option label="X25519:P-384:P-256" value="X25519:P-384:P-256" />
              <el-option label="prime256v1:secp384r1" value="prime256v1:secp384r1" />
              <el-option label="X25519MLKEM768:SecP384r1MLKEM1024:SecP256r1MLKEM768:X25519:P-384:P-256 (PQC)" value="X25519MLKEM768:SecP384r1MLKEM1024:SecP256r1MLKEM768:X25519:P-384:P-256" />
            </el-select>
          </el-form-item>
        </template>
        <el-form-item :label="t('proxy.redirectHttps')">
          <el-switch v-model="siteForm.redirect_https" />
          <div style="font-size:11px;color:#909399;margin-top:4px">{{ t('proxy.redirectHttpsHint') }}</div>
        </el-form-item>
        <el-form-item v-if="siteForm.redirect_https" :label="t('proxy.redirectKeepPort')">
          <el-switch v-model="siteForm.redirect_keep_port" />
          <div style="font-size:11px;color:#909399;margin-top:4px">{{ t('proxy.redirectKeepPortHint') }}</div>
        </el-form-item>
        <el-divider content-position="left">{{ t('site.waf') }}</el-divider>
        <el-form-item :label="t('proxy.wafLocationEnabled')">
          <el-switch v-model="siteForm.waf_enabled" :active-value="true" :inactive-value="false" />
          <span style="margin-left:8px;font-size:12px;color:#909399">{{ t('proxy.wafLocationEnabledHint') }}</span>
        </el-form-item>
        </template>
      </el-form>
      <div v-else>
        <div style="font-size:12px;color:#909399;margin-bottom:8px">{{ t('proxy.configPreview') }}</div>
        <el-input :model-value="configPreview" type="textarea" :rows="10" readonly style="font-family:monospace;font-size:13px;background:#f5f7fa" />
        <div style="margin-top:12px">
          <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.serverConfig') }}</div>
          <el-input v-model="siteForm.server_config" type="textarea" :rows="3" style="font-family:monospace;font-size:13px" placeholder="add_header X-Frame-Options SAMEORIGIN;" />
        </div>
        <div style="margin-top:12px">
          <div style="font-size:12px;color:#909399;margin-bottom:4px">{{ t('proxy.locationConfig') }}</div>
          <el-input v-model="siteForm.location_config" type="textarea" :rows="3" style="font-family:monospace;font-size:13px" placeholder="proxy_connect_timeout 60;" />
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
import { useQueryState } from '../composables/useQueryState'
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
const nginxApi = computed(() => `${apiBase.value}/nginx`)
const proxyApi = computed(() => `${apiBase.value}/proxy`)

const proxyInfo = ref({})
const guardian = ref({})
const caddyRunning = ref(false)
const inbounds = ref([])
const guardianConfig = ref({ autoRestart: true, maxRestarts: 5 })
const allSites = ref([])
const certificates = ref([])
const settings = ref({})
// 最近一次从服务端读到的本地 HTTPS 端口：一键迁移时作为源端口，
// 否则把 8443 改成 7443 后站点仍监听 8443，迁移一个都匹配不到。
const savedLocalPort = ref('')
const wafMasterEnabled = ref(false)
const wafStatusSaving = ref(false)
const settingsTab = useQueryState('tab', 'worker')
const nginxLogMode = ref('file')
const nginxLogModeHint = computed(() => {
  const m = nginxLogMode.value
  if (m === 'off') return t('proxy.hintLogOff')
  return t('proxy.hintFile')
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
// SNI 站点的 PROXY Protocol 版本展示：优先显式版本；未指定时按生成器语义回退
// （站点旧布尔值或全局 Stream 开关为 on 时实际发 v1）。
function ppVersionLabel(row) {
  const v = row && row.proxy_protocol_version
  if (v === 'v2') return 'v2'
  if (v === 'v1') return 'v1'
  if (v === 'off') return '-'
  if (row && row.proxy_protocol) return 'v1'
  return settings.value.stream_proxy_protocol ? 'v1' : '-'
}
// 新建 SNI 规则/站点时的默认版本：跟随全局开关，避免默认 off 把全局 on 覆盖掉。
function defaultPPVersion() {
  return settings.value.stream_proxy_protocol ? 'v1' : 'off'
}
// 手机端卡片字段（与桌面表格列对应）
const sniCardFields = computed(() => [
  { label: 'Target', text: (row) => row.sni_target || row.upstream || '-' },
  { label: 'PP', text: (row) => ppVersionLabel(row) },
])
const l4CardFields = computed(() => [
  { label: 'Upstream', text: (row) => row.upstream || '-' },
  { label: 'Port', text: (row) => ':' + (row.listen_port || row.path || '-') },
  { label: 'Protocol', text: (row) => (row.l4_protocol || '').toUpperCase() || '-' },
])
const httpSiteCardFields = computed(() => [
  { label: 'Upstream', text: (row) => row.upstream || '-' },
  { label: 'Path', text: (row) => {
      const parts = []
      if (row.listen_port) parts.push(':' + row.listen_port)
      if (row.path) parts.push(row.path)
      return parts.length ? parts.join(' ') : '/'
    } },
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
  const upstream = ib._isSocket ? `unix:${ib._socketPath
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

// 全局监听地址：http/https × v4/v6 独立配置；旧字段 default_* 仅作迁移回退。
function globalHttpListen() {
  return String(settings.value.http_listen || settings.value.default_http_port || '80').trim() || '80'
}
function globalHttpsListen() {
  return String(settings.value.https_listen || settings.value.default_https_port || '443').trim() || '443'
}

// 「本地 HTTPS 端口」是 SNI 本地 HTTPS 的独立设置（与 Caddy 的 proxy.sni_local_port 同义），
// 默认 8443；**不能跟随 https_listen**：公网 443 归 stream 的 ssl_preread，
// https_listen 通常是 443（或 127.0.0.1:443），拿它当本地目标会把 fallback 指到公网口。
// 可填 "8443" 或 "127.0.0.1:8443"。
function sniLocalPortValue() {
  return String(settings.value.sni_local_port || '').trim() || '8443'
}
function localHttpsTarget() {
  const v = sniLocalPortValue()
  return v.includes(':') ? v : `127.0.0.1:${v}`
}
function localHttpsPort() {
  const v = sniLocalPortValue()
  const m = v.match(/:(\d+)$/)
  if (m) return m[1]
  return /^\d+$/.test(v) ? v : '8443'
}
// SNI 默认监听地址（纯端口 / IP:端口 / [::]:端口），在设置里持久化。
function sniListenAddr() {
  return String(settings.value.sni_listen_addr || '443').trim() || '443'
}
// SNI map default（未知 SNI 的 TLS 流量）后端：可选已有规则目标，也可手动输入。
const sniDefaultPlaceholder = computed(() => localHttpsTarget())
const sniDefaultOptions = computed(() => {
  // 数据源必须全量：sniRules / sniInbounds 都是完整集合，不能取分页后的表格数据，
  // 否则下拉只会显示当前页的目标。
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
  // 所有 TLS/Reality 入站也作为候选，避免"还没生成 SNI 规则就选不到"。
  for (const ib of sniInbounds.value) {
    const addr = ib._isSocket ? `unix:${ib._socketPath}` : `127.0.0.1:${ib.port}`
    add(addr, `${addr}  (${inboundLabel(ib)})`)
  }
  add(localHttpsTarget())
  return Array.from(map, ([value, label]) => ({ value, label }))
})
// el-autocomplete 的建议回调：手动输入时也保持输入即绑定。
function querySniDefault(query, cb) {
  const q = String(query || '').trim().toLowerCase()
  cb(sniDefaultOptions.value
    .filter(o => !q || o.value.toLowerCase().includes(q) || o.label.toLowerCase().includes(q))
    .map(o => ({ value: o.value, label: o.label })))
}
const sniDefaultEffective = computed(() => {
  // 与实际生成器一致：fallback 规则显式目标优先，规则为空才用「默认后端」，再为空才用本地 HTTPS 端口。
  const fb = sniRules.value.find(r => r.domain === 'fallback' || !r.domain)
  const t = fb ? String(fb.sni_target || fb.upstream || '').trim() : ''
  if (t) return t
  const v = String(settings.value.stream_default_target || '').trim()
  return v || localHttpsTarget()
})
// 保证存在 fallback 规则：有显式默认后端时同步到该规则，避免表里显示与实际 default 不一致。
async function ensureSniFallback(existing, port) {
  const defTarget = String(settings.value.stream_default_target || '').trim()
  const fb = (existing || []).find(s => s.template === 'sni' && (s.domain === 'fallback' || s.domain === ''))
  if (fb) {
    // 已有 fallback 规则时保留规则自己的目标（生成器以规则为准），不覆盖用户配置。
    return
  }
  await client.post(`${nginxApi.value}/sites`, {
    domain: 'fallback', upstream: '', template: 'sni',
    // 不写死默认目标：留空时由生成器按本节点默认后端 / 本地 HTTPS 端口解析。
    sni_target: defTarget,
    local_port: port,
    proxy_protocol: true, is_panel: false, priority: 999,
    // 监听地址留空 → 跟随该节点自己的全局 sni_listen_addr。
    // 以前把全局地址写死进站点，面板设置一变（或被别的节点数据污染过）就永久留在规则里。
    path: '', listen_port: '',
    enable_ipv6: !!settings.value.stream_ipv6
  })
}

// Releases
const releasesVisible = ref(false)
const releasesLoading = ref(false)
const releases = ref([])
const downloadingAsset = ref('')
const downloading = ref(false)
const downloadProgress = ref('')

// WAF Management
const wafTab = ref('config-form')
const wafConfigContent = ref('')
const wafRules = ref([])
const wafDomainContent = ref('')
const wafRuleVisible = ref(false)
const wafRuleName = ref('')
const wafRuleContent = ref('')
const wafRuleGlobalPreview = ref('')
const wafRuleSource = ref('')
const wafRuleMergeMode = ref('append')

// Rule file name → i18n key mapping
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

async function fetchWAFConfig() {
  const sid = props.serverId
  try {
    const data = await client.get(`${apiBase.value}/waf/config`, { params: { proxy_type: 'nginx' } })
    if (sid !== props.serverId) return
    wafConfigContent.value = data.content || ''
  } catch { if (sid === props.serverId) wafConfigContent.value = '' }
  if (sid !== props.serverId) return
  parseWAFConfigForm()
}
async function saveWAFConfig() {
  try {
    await client.put(`${apiBase.value}/waf/config`, { proxy_type: 'nginx', content: wafConfigContent.value })
    ElMessage.success(t('common.success'))
    await applyConfig()
    await fetchWAFConfig()
  } catch { ElMessage.error(t('common.failed')) }
}

// WAF Config Form (parse config.lua text ↔ form object)
const wafConfigForm = ref({
  waf_enable: 'on', trust_proxy_headers: 'on',
  white_url_check: 'on', white_ip_check: 'on', white_ua_check: 'on',
  black_ip_check: 'on',
  url_check: 'on', url_args_check: 'on', user_agent_check: 'on', header_check: 'on',
  cookie_check: 'on', post_check: 'on', referer_check: 'on', file_upload_check: 'on',
  cc_check: 'on', cc_rate: '', cc_mode: 'ip', cc_block_ttl: '',
  bodyless: 'on', multipart_streaming_check: 'off', match_cache: 'on',
  score_block_threshold: '0',
  upload_filename_scan_limit: '0', post_body_scan_limit: '2097152',
  waf_output: 'html', waf_redirect_url: '', log_dir: '', rule_dir: ''
})

// Parse config.lua text into a key-value object
function parseLuaConfig(text) {
  const obj = {}
  const get = (key) => {
    const m = text.match(new RegExp(`config_${key}\\s*=\\s*"([^"]*)"`))
    if (m) return m[1]
    const m2 = text.match(new RegExp(`config_${key}\\s*=\\s*([0-9]+)`))
    return m2 ? m2[1] : ''
  }
  const keys = ['waf_enable','trust_proxy_headers','white_url_check','white_ip_check','white_ua_check',
    'black_ip_check','url_check','url_args_check','user_agent_check','header_check','cookie_check','post_check',
    'referer_check','file_upload_check','bodyless','multipart_streaming_check','match_cache',
    'upload_filename_scan_limit','post_body_scan_limit','cc_check','cc_rate','cc_mode','cc_block_ttl',
    'waf_output','waf_redirect_url','log_dir','rule_dir']
  for (const k of keys) {
    const v = get(k)
    if (v !== '') obj[k] = v
  }
  return obj
}

function parseWAFConfigForm() {
  const text = wafConfigContent.value || ''
  const get = (key) => {
    const m = text.match(new RegExp(`config_${key}\\s*=\\s*"([^"]*)"`))
    if (m) return m[1]
    // try unquoted number (e.g. config_cc_block_ttl = 600)
    const m2 = text.match(new RegExp(`config_${key}\\s*=\\s*([0-9]+)`))
    return m2 ? m2[1] : ''
  }
  wafConfigForm.value = {
    waf_enable: get('waf_enable') || 'on',
    trust_proxy_headers: get('trust_proxy_headers') || 'on',
    white_url_check: get('white_url_check') || 'on',
    white_ip_check: get('white_ip_check') || 'on',
    white_ua_check: get('white_ua_check') || 'on',
    black_ip_check: get('black_ip_check') || 'on',
    url_check: get('url_check') || 'on',
    url_args_check: get('url_args_check') || 'on',
    user_agent_check: get('user_agent_check') || 'on',
    header_check: get('header_check') || 'on',
    cookie_check: get('cookie_check') || 'on',
    post_check: get('post_check') || 'on',
    referer_check: get('referer_check') || 'on',
    file_upload_check: get('file_upload_check') || 'on',
    bodyless: get('bodyless') || 'on',
    multipart_streaming_check: get('multipart_streaming_check') || 'off',
    match_cache: get('match_cache') || 'on',
    score_block_threshold: get('score_block_threshold') || '0',
    upload_filename_scan_limit: get('upload_filename_scan_limit') || '0',
    post_body_scan_limit: get('post_body_scan_limit') || '2097152',
    cc_check: get('cc_check') || 'on',
    cc_rate: get('cc_rate') || '',
    cc_mode: get('cc_mode') || 'ip',
    cc_block_ttl: get('cc_block_ttl') || '600',
    waf_output: get('waf_output') || 'html',
    waf_redirect_url: get('waf_redirect_url') || '',
    log_dir: get('log_dir') || '',
    rule_dir: get('rule_dir') || ''
  }
}

async function saveWAFConfigForm() {
  let text = wafConfigContent.value || ''
  const set = (key, val) => {
    if (val !== '' && val != null) {
      text = text.replace(new RegExp(`config_${key}\\s*=\\s*"[^"]*"`), `config_${key} = "${val}"`)
    }
  }
  set('waf_enable', wafConfigForm.value.waf_enable)
  set('trust_proxy_headers', wafConfigForm.value.trust_proxy_headers)
  set('white_url_check', wafConfigForm.value.white_url_check)
  set('white_ip_check', wafConfigForm.value.white_ip_check)
  set('white_ua_check', wafConfigForm.value.white_ua_check)
  set('black_ip_check', wafConfigForm.value.black_ip_check)
  set('url_check', wafConfigForm.value.url_check)
  set('url_args_check', wafConfigForm.value.url_args_check)
  set('user_agent_check', wafConfigForm.value.user_agent_check)
  set('header_check', wafConfigForm.value.header_check)
  set('cookie_check', wafConfigForm.value.cookie_check)
  set('post_check', wafConfigForm.value.post_check)
  set('referer_check', wafConfigForm.value.referer_check)
  set('file_upload_check', wafConfigForm.value.file_upload_check)
  set('bodyless', wafConfigForm.value.bodyless)
  set('multipart_streaming_check', wafConfigForm.value.multipart_streaming_check)
  set('match_cache', wafConfigForm.value.match_cache)
  // 旧版 config.lua 没有 config_match_cache：set() 只替换已存在的行，需补插一次
  if (!text.includes('config_match_cache')) {
    const matchCacheLine = `config_match_cache = "${wafConfigForm.value.match_cache || 'on'}"`
    if (/config_bodyless\s*=\s*"[^"]*"/.test(text)) {
      text = text.replace(/(config_bodyless\s*=\s*"[^"]*")/, `$1\n${matchCacheLine}`)
    } else {
      text = `${text.replace(/\s*$/, '')}\n${matchCacheLine}\n`
    }
  }
  // score_block_threshold 是 Lua 数字（无引号）：旧 config.lua 没有这行时要补插
  const scoreThreshold = String(wafConfigForm.value.score_block_threshold ?? '').trim()
  if (scoreThreshold !== '') {
    if (/config_score_block_threshold\s*=\s*[^\n]+/.test(text)) {
      text = text.replace(/(config_score_block_threshold\s*=\s*)[^\n]+/, `$1${scoreThreshold}`)
    } else {
      const scoreLine = `config_score_block_threshold = ${scoreThreshold}`
      if (/config_post_body_scan_limit\s*=\s*[^\n]+/.test(text)) {
        text = text.replace(/(config_post_body_scan_limit\s*=\s*[^\n]+)/, `$1\n${scoreLine}`)
      } else {
        text = `${text.replace(/\s*$/, '')}\n${scoreLine}\n`
      }
    }
  }
  // upload_filename_scan_limit and post_body_scan_limit are Lua numbers (no quotes)
  const ulScanLimit = wafConfigForm.value.upload_filename_scan_limit
  if (ulScanLimit !== '' && ulScanLimit != null) {
    text = text.replace(new RegExp(`config_upload_filename_scan_limit\s*=\s*[^\n]+`), `config_upload_filename_scan_limit = ${ulScanLimit}`)
  }
  const postBodyLimit = wafConfigForm.value.post_body_scan_limit
  if (postBodyLimit !== '' && postBodyLimit != null) {
    text = text.replace(new RegExp(`config_post_body_scan_limit\s*=\s*[^\n]+`), `config_post_body_scan_limit = ${postBodyLimit}`)
  }
  set('cc_check', wafConfigForm.value.cc_check)
  set('cc_rate', wafConfigForm.value.cc_rate)
  set('cc_mode', wafConfigForm.value.cc_mode)
  // 旧版 config.lua 没有 config_cc_mode：set() 只替换已存在的行，需补插一次
  if (!text.includes('config_cc_mode')) {
    const ccModeLine = `config_cc_mode = "${wafConfigForm.value.cc_mode || 'ip'}"`
    if (/config_cc_rate\s*=\s*"[^"]*"/.test(text)) {
      text = text.replace(/(config_cc_rate\s*=\s*"[^"]*")/, `$1\n${ccModeLine}`)
    } else {
      text = `${text.replace(/\s*$/, '')}\n${ccModeLine}\n`
    }
  }
  // cc_block_ttl is a Lua number (no quotes), use special handling
  const ttl = wafConfigForm.value.cc_block_ttl
  if (ttl !== '' && ttl != null) {
    text = text.replace(new RegExp(`config_cc_block_ttl\\s*=\\s*[^\n]+`), `config_cc_block_ttl = ${ttl}`)
  }
  set('waf_output', wafConfigForm.value.waf_output)
  set('waf_redirect_url', wafConfigForm.value.waf_redirect_url)
  set('log_dir', wafConfigForm.value.log_dir)
  set('rule_dir', wafConfigForm.value.rule_dir)
  wafConfigContent.value = text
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
async function fetchWAFDomainConfig() {
  try {
    const data = await client.get(`${apiBase.value}/waf/domain-config`)
    wafDomainContent.value = data.content || ''
  } catch { wafDomainContent.value = '' }
}
async function saveWAFDomainConfig() {
  try {
    await client.put(`${apiBase.value}/waf/domain-config`, { content: wafDomainContent.value })
    ElMessage.success(t('common.success'))
  } catch { ElMessage.error(t('common.failed')) }
}

// WAF Domain Rules Management (site-level, not standalone)
// parseWAFDomainList and serializeWAFDomainList are no longer needed —
// domain.json is managed via site WAF toggle + config dialog.

// Site WAF Config Dialog state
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
    const globalRes = await client.get(`${apiBase.value}/waf/config`, { params: { proxy_type: 'nginx' } })
    const globalCfg = parseLuaConfig(globalRes.content || '')
    // Load domain config from domain.json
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
      cc_block_ttl: merged.cc_block_ttl || '600',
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
      // File doesn't exist yet — still show it so user can create it
      rules.push({ name, size: 0 })
    }
  }
  siteWAFDomainRules.value = rules
}

async function onSiteWAFRuleModeChange(val) {
  if (val === 'custom') {
    // Enable custom rules: ensure rule_dir is set, copy global rules if needed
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
  // Serialize config back to domain.json
  try {
    const data = await client.get(`${apiBase.value}/waf/domain-config`)
    const obj = JSON.parse(data.content || '{}')
    const cfg = {}
    // 数值键统一按 nginx 口径写成数字（domain.json 与 config.lua 一致；
    // 两套引擎都接受数字与数字字符串，写出数字可避免来回编辑时类型漂移）。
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
    // Remove _comment if accidentally at wrong level
    delete obj['_comment']
    const content = JSON.stringify(obj, null, 4)
    await client.put(`${apiBase.value}/waf/domain-config`, { content })
    ElMessage.success(t('common.success'))
    siteWAFVisible.value = false
    await fetchSites()
  } catch { ElMessage.error(t('common.failed')) }
}

// Site dialog
const siteDialogVisible = ref(false)
const siteDialogTitle = ref('')

// 从现网 nginx 配置导入站点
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
    const res = await client.post(`${nginxApi.value}/import`, {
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
const siteForm = ref({
  domain: '', upstreams: [''], path: '', backend_path: '', template: 'http',
  listen_port: '80', listen_socket: '', singbox_listen_port: '', listen_mode: 'tcp',
  use_cert: false, cert_id: null, cert_path: '', key_path: '', dual_cert: true,
  custom_config: '', server_config: '', location_config: '',
  l4_protocol: 'tcp', sni_target: '', local_port: '8443',
  proxy_protocol: false, proxy_protocol_version: '', is_panel: false,
  enable_http2: true, enable_ipv6: false, ipv6_listen_addr: '', enable_quic: false,
  enable_early_data: false, enable_stapling: false,
  ssl_protocols: '', ssl_ciphers: '', ssl_ecdh_curve: '',
  waf_enabled: true, redirect_https: true, redirect_keep_port: false,
  editMode: 'form',
  upstream_tls: false, // 回源（→ 本地内核）是否走 TLS：grpcs:// / https:// ✓
  upstream_sni: '', // 回源 TLS 的 SNI / Server Name（proxy_ssl_name / grpc_ssl_name）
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
const sniDialogVisible = ref(false)
const sniForm = ref({ domain: '', sni_target: '', proxy_protocol: false, proxy_protocol_version: 'off', inbound_id: null, inbound_mode: 'link', ipv6_listen_addr: '' })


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
const upstream = ib._isSocket ? `unix:${ib._socketPath}` : `127.0.0.1:${ib.port}`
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
  // 没有有效节点 ID 时不发请求：后端曾把 serverId=0 当作本地节点，
  // 会让远程节点页面显示面板本机 Caddy 的"正在运行"提示。
  if (!props.serverId) return
  const sid = props.serverId
  try {
    const status = await client.get(`${proxyApi.value}/status`)
    // 丢弃切节点后返回的旧响应 / 不属于当前节点的状态
    if (sid !== props.serverId) return
    if (status.server_id && Number(status.server_id) !== sid) return
    proxyInfo.value = status.nginx || {}
    guardian.value = status.nginx_guardian || {}
    guardianConfig.value.autoRestart = guardian.value.auto_restart !== false
    guardianConfig.value.maxRestarts = guardian.value.max_restarts || 5
    if (status.panel_port) panelPort.value = status.panel_port
    caddyRunning.value = (status.caddy && status.caddy.status === 'running')
  } catch (e) { ElMessage.error(t('common.failed')) }
}

// 同一组件实例被复用到另一个节点时，先清掉上一个节点的状态，
// 避免旧 Caddy 运行态在新节点页面上残留。
watch(() => props.serverId, () => {
  proxyInfo.value = {}
  guardian.value = {}
  caddyRunning.value = false
  inbounds.value = []
  certificates.value = []
  settings.value = {}
  nginxLogMode.value = 'file'
  wafConfigContent.value = ''
  wafRules.value = []
  fetchProxyInfo()
  fetchSettings()
  fetchSites()
  fetchCertificates()
  fetchInbounds()
  fetchWAFConfig()
  fetchWAFRules()
  fetchWAFStatus()
})

async function saveGuardianConfig() {
  try {
    await client.post(`${proxyApi.value}/guardian?type=nginx`, {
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
const sites = await client.get(`${nginxApi.value}/sites`) || []
// 切节点后旧响应直接丢弃，避免把上一个节点的站点列表渲染到当前节点
if (sid !== props.serverId) return
allSites.value = sites
// WAF 两套独立机制：
//   ① location 级（本站点）—— 直接读站点自身的 waf_enabled（关 → 生成 set $waf_enable off）
//   ② 站点模式（域名级 domain.json）—— 读 waf/domain-status（global/site/off）
if (wafMasterEnabled.value) {
  for (const site of allSites.value) {
    site._waf_enabled = site.waf_enabled !== false
    if (site.domain && site.template !== 'sni' && site.template !== 'stream') {
      try {
        const res = await client.get(`${apiBase.value}/waf/domain-status`, { params: { domain: site.domain } })
        site._waf_status = res.status || 'global'
      } catch { site._waf_status = 'global' }
    } else {
      site._waf_status = 'global'
    }
  }
}
} catch (e) { if (sid === props.serverId) allSites.value = [] }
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

// 行内开关 = 本站点 WAF（location 级）：关闭后该 location 注入 `set $waf_enable off`。
// 站点模式（域名级 domain.json 的 on/off/全局）在 WAF 列的 ⚙ 中单独配置。
async function toggleSiteWAF(row, val) {
  try {
    await client.put(`${nginxApi.value}/sites/${row.id}`, { waf_enabled: val })
    await applyConfig()
    ElMessage.success(val
      ? t('proxy.wafLocationEnabledToast', { domain: row.domain })
      : t('proxy.wafLocationDisabledToast', { domain: row.domain }))
  } catch (e) {
    row._waf_enabled = !val
    ElMessage.error(t('common.failed'))
  }
}

async function fetchCertificates() {
  try { certificates.value = (await client.get('/certificates', { params: { limit: 100 } })).items || [] } catch (e) { ElMessage.error(t('common.failed')) }
}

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
async function fetchSettings() {
  const sid = props.serverId
  try {
    const data = await client.get(`${nginxApi.value}/settings`)
    // 丢弃切节点后返回的旧响应，避免把上一个节点的监听/SNI 等设置渲染到当前节点
    if (sid !== props.serverId) return
    if (data) {
      savedLocalPort.value = String(data.sni_local_port || '').trim()
      settings.value = data
    }
  } catch (e) { ElMessage.error(t('common.failed')) }
  // Load log output mode (per-node)
  try {
    const cfg = await client.get('/log-manage/log-output', { params: { server_id: sid } })
    if (sid !== props.serverId) return
    if (cfg?.nginx?.mode) nginxLogMode.value = cfg.nginx.mode === 'off' ? 'off' : 'file'
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function regenerateSslMaterial(target) {
  try {
    const data = await client.post(`${nginxApi.value}/ssl/generate`, { target })
    if (data) settings.value = { ...settings.value, ...data }
    ElMessage.success(t('common.success'))
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function saveSettings() {
  try {
    await client.post(`${nginxApi.value}/settings`, settings.value)
    // Save log output mode (preserve caddy mode) — per-node
    const current = await client.get('/log-manage/log-output', { params: { server_id: props.serverId } })
    await client.put('/log-manage/log-output', {
      nginx: { mode: nginxLogMode.value },
      caddy: current?.caddy || { mode: 'file' },
    }, { params: { server_id: props.serverId } })
    await applyConfig()
    ElMessage.success(t('common.success'))
    await fetchSettings()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function onNginxLogModeChange(mode) {
  nginxLogMode.value = mode
}

async function onSNIToggle(enabled) {
  try {
    const fromPort = savedLocalPort.value
    settings.value.stream_sni_enabled = enabled
    await saveSettings()
    if (enabled) {
      await client.post(`${nginxApi.value}/sni-rules/toggle`, { enabled: true })
      const localPort = localHttpsPort()
      const existing = await client.get(`${nginxApi.value}/sites`)
      await ensureSniFallback(existing, localPort)
      const res = await client.post(`${nginxApi.value}/batch-update-ports`, {
        port: localPort,
        from_port: fromPort && fromPort !== localPort ? fromPort : '',
        enable: true
      })
      ElMessage.success(t('proxy.sniEnabled', { count: res.updated || 0 }))
    } else {
      settings.value.https_listen = '443'
      await saveSettings()
      await client.post(`${nginxApi.value}/sni-rules/toggle`, { enabled: false })
      await client.post(`${nginxApi.value}/batch-update-ports`, { port: '443', enable: false })
      ElMessage.success(t('proxy.sniDisabled'))
    }
    await applyConfig()
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function batchMigrate() {
  // SNI 未开启时不允许迁移：否则会顺手创建 fallback 规则并改动站点端口。
  if (!settings.value.stream_sni_enabled) {
    ElMessage.warning(t('proxy.sniDisabled'))
    return
  }
  const port = localHttpsPort()
  // 迁移前记住服务端当前的本地 HTTPS 端口：改 8443→7443 时站点还监听 8443，
  // 后端需要它作为源端口；若不传则只会迁移 443 上的站点。
  const fromPort = savedLocalPort.value
  try {
    await saveSettings()
    const existing = await client.get(`${nginxApi.value}/sites`)
    await ensureSniFallback(existing, port)
    const res = await client.post(`${nginxApi.value}/batch-update-ports`, {
      port,
      from_port: fromPort && fromPort !== port ? fromPort : '',
      enable: true
    })
    await applyConfig()
    ElMessage.success(t('proxy.migrationComplete', { count: res.updated || 0 }))
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function showReleases() {
  releasesVisible.value = true
  releasesLoading.value = true
  try {
    releases.value = await client.get(`${proxyApi.value}/releases`, { params: { type: 'nginx' } }) || []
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
      if (versionMatches(st?.nginx, tagName)) return true
    } catch (e) { /* 节点暂时繁忙，继续轮询 */ }
    await new Promise(resolve => setTimeout(resolve, 2000))
  }
  return false
}

async function downloadVersion(url, tagName) {
  downloading.value = true
  downloadProgress.value = t('proxy.downloading', { tag: tagName })
  try {
    await client.post(`${proxyApi.value}/download`, { type: 'nginx', download_url: url, tag_name: tagName })
    const installed = await waitProxyVersion(tagName)
    try { await client.post(`${proxyApi.value}/start?type=nginx`) } catch {}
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
await client.post(`${proxyApi.value}/${action}?type=nginx`)
ElMessage.success(t('common.success'))
fetchProxyInfo()
} catch (e) { 
  const msg = e?.response?.data?.message || t('common.failed')
  ElMessage.error(msg)
}
}

// Templates where WAF is disabled by default (non-HTTP traffic, WAF would interfere)
const wafDisabledTemplates = ['reality', 'websocket', 'grpc', 'xhttp', 'httpupgrade']

function showAddSite(template) {
  siteDialogTitle.value = t('proxy.addSite')
  const defaultPort = globalHttpListen()
  const isReality = template === 'reality'
siteForm.value = {
// Reality 是 TLS 透传（由内核的 Reality 处理证书 ✓）✗ 不需要域名 ✗ →
  // 留空会让人以为要填 ✓，默认给 127.0.0.1 当占位 ✓（只作标识 ✓，不参与分流 ✓）
  domain: isReality ? '127.0.0.1' : '', upstreams: [''], path: '', backend_path: '', template,
    listen_port: isReality ? '9443' : (template === 'l4' ? '443' : defaultPort), listen_socket: '', singbox_listen_port: '', listen_mode: 'tcp',
    use_cert: isReality, cert_id: null, cert_path: '', key_path: '',
    custom_config: '', server_config: '', location_config: '',
    l4_protocol: 'tcp', sni_target: '', local_port: '8443',
    proxy_protocol: isReality, proxy_protocol_version: template === 'sni' ? defaultPPVersion() : '', is_panel: false,
    enable_http2: true, enable_ipv6: false, ipv6_listen_addr: '', enable_quic: false,
    enable_early_data: false, enable_stapling: false,
  ssl_protocols: isReality ? 'TLSv1.2 TLSv1.3' : '', ssl_ciphers: '', ssl_ecdh_curve: '',
  waf_enabled: !wafDisabledTemplates.includes(template),
  editMode: 'form',
    inbound_id: null, inbound_mode: 'link'
  }
  siteDialogVisible.value = true
}

// Handle template change: sync dependent fields when switching templates
function onTemplateChange(newTemplate) {
  const isReality = newTemplate === 'reality'
  if (isReality) {
    siteForm.value.use_cert = true
    siteForm.value.proxy_protocol = true
    siteForm.value.waf_enabled = false
    siteForm.value.listen_port = '9443'
    // Reality 不需要域名 ✓ → 空着就给个占位 ✓（与新建时一致 ✓）
    if (!siteForm.value.domain) siteForm.value.domain = '127.0.0.1'
    siteForm.value.ssl_protocols = 'TLSv1.2 TLSv1.3'
  } else {
    if (!siteForm.value.cert_path) {
      siteForm.value.use_cert = false
    }
    siteForm.value.proxy_protocol = false
    // 切入 SNI 时给一个有效默认值，避免下拉空白；非 SNI 模板忽略该字段。
    if (newTemplate === 'sni' && !siteForm.value.proxy_protocol_version) {
      siteForm.value.proxy_protocol_version = defaultPPVersion()
    }
    siteForm.value.waf_enabled = !wafDisabledTemplates.includes(newTemplate)
    // 从 Reality 切走时，把占位域名一起还原 ✓（避免留下莫名的 127.0.0.1 ✓）
    if (siteForm.value.domain === '127.0.0.1') siteForm.value.domain = ''
    // Reality 的 unix socket 只属于该模板：切走后必须清空，
    // 否则会以 listen unix:... 的形式残留在普通 HTTP 站点上。
    siteForm.value.listen_socket = ''
    siteForm.value.singbox_listen_port = ''
    siteForm.value.listen_mode = 'tcp'
    // Reset listen_port for non-reality if it was 9443
    if (siteForm.value.listen_port === '9443') {
      siteForm.value.listen_port = newTemplate === 'l4' ? '443' : (globalHttpListen() || '80')
    }
    siteForm.value.ssl_protocols = ''
  }
}

function showPanelProxy() {
  siteDialogTitle.value = t('proxy.proxyPanel')
  const defaultPort = globalHttpListen()
  siteForm.value = {
    domain: '_', upstreams: [`127.0.0.1:${panelPort.value}`], path: '', template: 'panel_forward',
    listen_port: defaultPort, listen_socket: '', singbox_listen_port: '', listen_mode: 'tcp',
    use_cert: false, cert_id: null, cert_path: '', key_path: '', dual_cert: true,
    custom_config: '', server_config: '', location_config: '',
    l4_protocol: 'tcp', sni_target: '', local_port: '8443',
    proxy_protocol: false, proxy_protocol_version: '', is_panel: true,
    enable_http2: true, enable_ipv6: false, ipv6_listen_addr: '', enable_quic: false,
    enable_early_data: false, enable_stapling: false,
  ssl_protocols: '', ssl_ciphers: '', ssl_ecdh_curve: '',
  waf_enabled: true,
  editMode: 'form',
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
    listen_port: globalHttpListen(), listen_socket: '', singbox_listen_port: '', listen_mode: 'tcp',
    use_cert: false, cert_id: null, cert_path: '', key_path: '', dual_cert: true,
    custom_config: '', server_config: '', location_config: '',
    l4_protocol: 'tcp', sni_target: '', local_port: '8443',
    proxy_protocol: false, proxy_protocol_version: '', is_panel: false,
    enable_http2: true, enable_ipv6: false, ipv6_listen_addr: '', enable_quic: false,
    enable_early_data: false, enable_stapling: false,
    ssl_protocols: '', ssl_ciphers: '', ssl_ecdh_curve: '',
    waf_enabled: true,
    editMode: 'form',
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
  const defaultHttp = globalHttpListen()
  const defaultHttps = globalHttpsListen()
  if (enabled && (siteForm.value.listen_port === defaultHttp || siteForm.value.listen_port === '')) {
    siteForm.value.listen_port = defaultHttps
  } else if (!enabled && siteForm.value.listen_port === defaultHttps) {
    siteForm.value.listen_port = defaultHttp
  }
}

function editSite(row) {
  siteDialogTitle.value = t('common.edit')
  let certId = null
  if (row.cert_path) {
    const match = certificates.value.find(c => c.cert_path === row.cert_path)
    if (match) certId = match.id
  }
  let upstreams = ['']
  if (row.upstream) {
    upstreams = row.upstream.split(/[,\n]/).map(s => s.trim()).filter(s => s)
    if (upstreams.length === 0) upstreams = ['']
  }
  // SNI / L4 的监听地址存在 path（可含 IP），编辑时必须回填，否则保存会把监听改回默认值。
  const listenPort = ['l4', 'sni'].includes(row.template) ? (row.path || row.listen_port) : (row.listen_port)
  siteForm.value = {
    id: row.id, domain: row.domain, upstreams, path: row.path,
    backend_path: row.backend_path,
    template: row.template, listen_port: listenPort,
    listen_socket: row.listen_socket, singbox_listen_port: row.singbox_listen_port || '', listen_mode: row.listen_socket ? 'unix' : 'tcp',
    use_cert: row.template === 'reality' ? true : !!row.cert_path, cert_id: certId,
    cert_path: row.cert_path, key_path: row.key_path,
    custom_config: row.custom_config,
    server_config: row.server_config,
    location_config: row.location_config,
    l4_protocol: row.l4_protocol,
    sni_target: row.sni_target, local_port: row.local_port,
    proxy_protocol: row.template === 'reality' ? true : (row.proxy_protocol || false),
    // 旧数据没有版本字段：按生成器语义显示实际生效值（站点旧布尔值/全局开关 → v1）。
    proxy_protocol_version: row.template === 'sni'
      ? (row.proxy_protocol_version || ((row.proxy_protocol || settings.value.stream_proxy_protocol) ? 'v1' : 'off'))
      : '',
    is_panel: row.is_panel,
    upstream_tls: row.upstream_tls === true,
    upstream_sni: row.upstream_sni || '',
    enable_http2: row.enable_http2 !== false,
    enable_ipv6: row.enable_ipv6 || false,
    ipv6_listen_addr: row.ipv6_listen_addr || '',
    enable_quic: row.enable_quic || false,
    enable_early_data: row.enable_early_data || false,
    enable_stapling: row.enable_stapling || false,
    ssl_protocols: row.ssl_protocols,
    ssl_ciphers: row.ssl_ciphers,
    ssl_ecdh_curve: row.ssl_ecdh_curve,
    waf_enabled: row.waf_enabled !== false,
      redirect_https: row.redirect_https !== false,
    redirect_keep_port: row.redirect_keep_port === true,
      dual_cert: row.dual_cert !== false,
    editMode: 'form',
    inbound_id: null,
    inbound_mode: matchInboundId(row.template === 'sni' ? row.sni_target : upstreams[0]) ? 'link' : 'manual'
  }
  siteDialogVisible.value = true
}

// ── 配置预览 ──────────────────────────────────────────────────────────────
// 直接调用后端生成器（与保存后真正落盘的配置同源）。以前这里自己拼一段 nginx
// 语法，和生成器各写一套 → 预览里出现 try_files、server_name 用逗号分隔等
// 与实际配置不一致的内容，用户看到的和生效的不是一回事。
const configPreview = ref('')
const configPreviewLoading = ref(false)
let configPreviewTimer = null

function buildSitePayload() {
  const upstream = (siteForm.value.upstreams || []).filter(u => u.trim()).join(',')
  const pathValue = ['l4', 'sni'].includes(siteForm.value.template) ? siteForm.value.listen_port : siteForm.value.path
  return {
    id: siteForm.value.id || 0,
    domain: siteForm.value.domain,
    upstream,
    path: pathValue,
    backend_path: siteForm.value.backend_path,
    template: siteForm.value.template,
    listen_port: siteForm.value.template === 'reality'
      ? String(siteForm.value.listen_port || '').trim()   // unix 模式下可留空（只监听 socket）
      : siteForm.value.listen_port,
    listen_socket: siteForm.value.template === 'reality' && siteForm.value.listen_mode === 'unix'
      ? String(siteForm.value.listen_socket || '').trim()
      : (siteForm.value.template === 'reality' ? '' : siteForm.value.listen_socket),
    singbox_listen_port: siteForm.value.template === 'reality'
      ? String(siteForm.value.singbox_listen_port || '').trim()
      : '',
    cert_path: siteForm.value.use_cert ? siteForm.value.cert_path : '',
    dual_cert: siteForm.value.dual_cert !== false,
    key_path: siteForm.value.use_cert ? siteForm.value.key_path : '',
    server_config: siteForm.value.server_config,
    location_config: siteForm.value.location_config,
    l4_protocol: siteForm.value.l4_protocol,
    sni_target: siteForm.value.sni_target,
    local_port: siteForm.value.local_port,
    proxy_protocol: siteForm.value.template === 'sni'
      ? (!!siteForm.value.proxy_protocol_version && siteForm.value.proxy_protocol_version !== 'off')
      : (siteForm.value.proxy_protocol || false),
    proxy_protocol_version: siteForm.value.template === 'sni'
      ? (siteForm.value.proxy_protocol_version || '')
      : '',
    upstream_tls: siteForm.value.upstream_tls === true,
    upstream_sni: String(siteForm.value.upstream_sni || '').trim(),
    is_panel: siteForm.value.is_panel,
    priority: siteForm.value.is_panel ? 0 : 100,
    enable_http2: siteForm.value.enable_http2 !== false,
    enable_ipv6: siteForm.value.enable_ipv6 || false,
    ipv6_listen_addr: siteForm.value.enable_ipv6 ? (siteForm.value.ipv6_listen_addr || '') : '',
    enable_quic: siteForm.value.enable_quic || false,
    enable_early_data: siteForm.value.enable_early_data || false,
    enable_stapling: siteForm.value.enable_stapling || false,
    ssl_protocols: siteForm.value.ssl_protocols,
    ssl_ciphers: siteForm.value.ssl_ciphers,
    ssl_ecdh_curve: siteForm.value.ssl_ecdh_curve,
    waf_enabled: siteForm.value.waf_enabled !== false,
    redirect_https: siteForm.value.redirect_https !== false,
    redirect_keep_port: siteForm.value.redirect_keep_port === true
  }
}

// 从完整配置里取出与当前站点相关的 server 块（预览只展示这一段）。
// SNI/L4 没有 server_name，退化为按域名过滤相关行；再匹配不到就展示整份配置，
// 至少保证内容真实、不误导。
function extractPreviewBlock(config, site) {
  const names = String(site.domain || '').split(/[,\s]+/).map(s => s.trim()).filter(Boolean)
  const lines = String(config || '').split('\n')
  const blocks = []
  for (let i = 0; i < lines.length; i++) {
    if (!/^\s*server\s*\{/.test(lines[i])) continue
    let depth = 0
    const buf = []
    for (let j = i; j < lines.length; j++) {
      const l = lines[j]
      buf.push(l)
      if (/\{\s*$/.test(l)) depth++
      if (/^\s*\}\s*$/.test(l)) { depth--; if (depth === 0) { i = j; break } }
    }
    const text = buf.join('\n')
    if (!/server_name/.test(text)) continue
    if (names.some(n => new RegExp('(^|\\s)' + n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '(\\s|;|$)').test(text))) blocks.push(text)
  }
  if (blocks.length) return blocks.join('\n\n')
  if (site.template === 'sni' || site.template === 'l4') {
    const hits = lines.filter(l => names.some(n => l.includes(n)) || /^\s*upstream\s+/.test(l) || /ssl_preread/.test(l))
    if (hits.length) return hits.join('\n')
  }
  return config
}

async function refreshConfigPreview() {
  if (!siteDialogVisible.value) return
  configPreviewLoading.value = true
  try {
    const res = await client.post(`${nginxApi.value}/preview-site`, buildSitePayload())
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
    await client.post(`${nginxApi.value}/generate-config`)
    if (proxyInfo.value.status === 'running') {
      await client.post(`${proxyApi.value}/reload?type=nginx`)
    }
    fetchProxyInfo()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function saveSite() {
  siteSaving.value = true
  try {
    const upstream = (siteForm.value.upstreams || []).filter(u => u.trim()).join(',')
    const pathValue = siteForm.value.template === 'l4' ? (siteForm.value.listen_port) : (siteForm.value.path)
    // Check for duplicate path on the same domain (skip SNI / L4 / Reality)
    if (!['sni', 'l4', 'reality'].includes(siteForm.value.template)) {
      const domain = siteForm.value.domain
      const dup = allSites.value.find(s =>
        s.id !== siteForm.value.id &&
        (s.domain) === domain &&
        (s.path) === (pathValue)
      )
      if (dup) {
        ElMessage.error(t('proxy.duplicatePath'))
        siteSaving.value = false
        return
      }
    }
    if (siteForm.value.template === 'reality') {
      // Reality 模板必须挂证书（listen ... ssl 没有证书 nginx -t 直接失败）。
      if (!siteForm.value.cert_path || !siteForm.value.key_path) {
        ElMessage.warning(t('proxy.realityCertRequired'))
        siteSaving.value = false
        return
      }
      if (siteForm.value.listen_mode === 'unix') {
        const sock = String(siteForm.value.listen_socket || '').trim()
        if (!sock || !sock.includes('/')) {
          ElMessage.warning(t('proxy.realitySocketRequired'))
          siteSaving.value = false
          return
        }
      }
    }
    const payload = buildSitePayload()
    if (siteForm.value.id) {
      await client.put(`${nginxApi.value}/sites/${siteForm.value.id}`, payload)
    } else {
      await client.post(`${nginxApi.value}/sites`, payload)
    }
    await applyConfig()
    ElMessage.success(t('proxy.siteSaved'))
    siteDialogVisible.value = false
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) } finally { siteSaving.value = false }
}

async function toggleSite(row) {
  try {
    await client.put(`${nginxApi.value}/sites/${row.id}`, { enabled: row.enabled })
    await applyConfig()
    fetchSites()
  } catch (e) { row.enabled = !row.enabled }
}

async function deleteSite(row) {
  await ElMessageBox.confirm(t('common.confirm'))
  try {
    await client.delete(`${nginxApi.value}/sites/${row.id}`)
    await applyConfig()
    ElMessage.success(t('common.success'))
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

async function viewConfig() {
  try {
    const data = await client.get(`${proxyApi.value}/config?type=nginx`)
    configViewContent.value = data.config
    configViewVisible.value = true
  } catch (e) { ElMessage.error(t('common.failed')) }
}

function copyConfig() {
  navigator.clipboard.writeText(configViewContent.value)
  ElMessage.success(t('proxy.configCopied'))
}

function showAddSNI() {
sniForm.value = {
  domain: '', sni_target: '', proxy_protocol: false, proxy_protocol_version: defaultPPVersion(), inbound_id: null, inbound_mode: 'link',
  listen_addr: sniListenAddr(), enable_ipv6: !!settings.value.stream_ipv6, ipv6_listen_addr: '',
}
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
      await client.post(`${nginxApi.value}/sites`, {
        domain: domain,
        upstream: '',
        template: 'sni',
        sni_target: sniForm.value.sni_target,
        local_port: localHttpsPort(),
        proxy_protocol: !!sniForm.value.proxy_protocol_version && sniForm.value.proxy_protocol_version !== 'off',
        proxy_protocol_version: sniForm.value.proxy_protocol_version || 'off',
        is_panel: false,
        priority: 50,
        path: sniForm.value.listen_addr || sniListenAddr(),
        listen_port: sniForm.value.listen_addr || sniListenAddr(),
        enable_ipv6: !!sniForm.value.enable_ipv6,
        ipv6_listen_addr: sniForm.value.enable_ipv6 ? (sniForm.value.ipv6_listen_addr || '') : ''
      })
    }
    await applyConfig()
    ElMessage.success(t('common.success'))
    sniDialogVisible.value = false
    fetchSites()
  } catch (e) { ElMessage.error(t('common.failed')) }
}

onMounted(async () => {
  fetchProxyInfo()
  fetchPanelConfig()
  fetchCertificates()
  fetchInbounds()
  fetchWAFConfig()
  fetchWAFRules()
  fetchWAFDomainConfig()
  // Load WAF status and settings first, then fetch sites (fetchSites depends on wafMasterEnabled)
  await fetchWAFStatus()
  await fetchSettings()
  fetchSites()
})
</script>
<style scoped>
:deep(.el-dialog__body) { max-height: calc(100vh - 200px); overflow-y: auto; }
</style>
