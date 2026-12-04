<template>
  <div>
    <!-- Client List -->
    <div style="display:flex;justify-content:space-between;margin-bottom:16px">
      <div style="display:flex;gap:8px">
        <h3>{{ t('client.clients') }}</h3>
        <el-select v-model="filterPlan" size="small" clearable :placeholder="t('client.filterPlan')" style="width:180px" @change="fetchClients">
          <el-option v-for="tpl in planTemplates" :key="tpl.id" :label="tpl.name" :value="tpl.id" />
        </el-select>
      </div>
      <el-button type="primary" size="small" @click="showCreateClient">{{ t('client.createClient') }}</el-button>
    </div>
    <el-table v-if="!isMobile" :data="clients" v-loading="clientLoading" stripe size="small">
      <el-table-column prop="id" label="ID" width="50" />
      <el-table-column prop="email" :label="t('client.email')" min-width="180" />
      <el-table-column :label="t('client.plan')" min-width="120" show-overflow-tooltip>
        <template #default="{row}">
          {{ templateName(row.plan_id) }}
          <span v-if="row.plan_variant_id" style="color:#909399;font-size:12px">
            / {{ variantName(row.plan_variant_id) }}
          </span>
        </template>
      </el-table-column>
      <el-table-column :label="t('client.downloadSpeedLimit')" width="80">
        <template #default="{row}">{{ row.speed_limit_mbps ? row.speed_limit_mbps + 'Mbps' : '-' }}</template>
      </el-table-column>
      <el-table-column :label="t('client.uploadSpeedLimit')" width="80">
        <template #default="{row}">{{ row.speed_limit_up_mbps ? row.speed_limit_up_mbps + 'Mbps' : '-' }}</template>
      </el-table-column>
      <el-table-column :label="t('client.subscribeUrl')" width="80">
        <template #default="{row}">
          <el-button v-if="getClientToken(row)" size="small" type="primary" @click="showSubDetail(row)">{{ t('client.viewDetail') }}</el-button>
          <span v-else>-</span>
        </template>
      </el-table-column>
      <el-table-column :label="t('client.usage')" width="200">
        <template #default="{row}">
          <div class="usage-cell">
            <el-progress :percentage="usagePercent(row)" :color="usageColor(row)" :stroke-width="10" :show-text="false" />
            <div class="usage-text" :title="t('client.quota') + ': ' + formatQuota(row.quota_bytes)">
              {{ formatBytes(row.used_bytes) }} / {{ formatQuota(row.quota_bytes) }}
            </div>
          </div>
        </template>
      </el-table-column>
      <el-table-column :label="t('client.expires')" width="100">
        <template #default="{row}">{{ row.expires_at ? row.expires_at.substring(0,10) : '-' }}</template>
      </el-table-column>
      <el-table-column :label="t('common.status')" width="80">
        <template #default="{row}"><el-tag :type="statusType(row.status)" size="small">{{ statusLabel(row.status) }}</el-tag></template>
      </el-table-column>
      <el-table-column :label="t('common.actions')" width="720">
        <template #default="{row}">
          <div style="display:flex;gap:2px;align-items:center;white-space:nowrap">
            <el-button size="small" type="primary" @click="showRenewDialog(row)">{{ t('client.renew') }}</el-button>
            <el-button size="small" type="success" @click="showUpgradeDialog(row)">{{ t('client.upgrade') }}</el-button>
            <el-button size="small" @click="showDowngradeDialog(row)">{{ t('client.downgrade') }}</el-button>
            <el-button size="small" @click="showOrdersDialog(row)">{{ t('client.orders') }}</el-button>
            <el-button size="small" @click="showTrafficPeriods(row)">{{ t('client.trafficPeriods') }}</el-button>
            <el-button v-if="row.status==='active'" size="small" type="warning" @click="suspendClient(row)">{{ t('client.suspend') }}</el-button>
            <el-button v-if="row.status==='suspended'" size="small" type="success" @click="restoreClient(row)">{{ t('client.restore') }}</el-button>
            <el-button size="small" @click="resetUsage(row)">{{ t('client.resetUsage') }}</el-button>
            <el-button size="small" @click="showResetPwd(row)">{{ t('client.resetPwd') }}</el-button>
            <el-button size="small" @click="showEditClient(row)">{{ t('common.edit') }}</el-button>
            <el-button size="small" type="danger" @click="deleteClient(row)">{{ t('common.delete') }}</el-button>
          </div>
        </template>
      </el-table-column>
    </el-table>
    <MobileCards
      v-else
      :rows="clients"
      title-field="email"
      :fields="clientCardFields"
    >
      <template #actions="{ row }">
        <el-button size="small" type="primary" @click="showRenewDialog(row)">{{ t('client.renew') }}</el-button>
        <el-button size="small" type="success" @click="showUpgradeDialog(row)">{{ t('client.upgrade') }}</el-button>
        <el-button size="small" @click="showDowngradeDialog(row)">{{ t('client.downgrade') }}</el-button>
        <el-button size="small" @click="showOrdersDialog(row)">{{ t('client.orders') }}</el-button>
        <el-button size="small" @click="showTrafficPeriods(row)">{{ t('client.trafficPeriods') }}</el-button>
        <el-button v-if="row.status==='active'" size="small" type="warning" @click="suspendClient(row)">{{ t('client.suspend') }}</el-button>
        <el-button v-if="row.status==='suspended'" size="small" type="success" @click="restoreClient(row)">{{ t('client.restore') }}</el-button>
        <el-button size="small" @click="resetUsage(row)">{{ t('client.resetUsage') }}</el-button>
        <el-button size="small" @click="showResetPwd(row)">{{ t('client.resetPwd') }}</el-button>
        <el-button size="small" @click="showEditClient(row)">{{ t('common.edit') }}</el-button>
        <el-button size="small" type="danger" @click="deleteClient(row)">{{ t('common.delete') }}</el-button>
      </template>
    </MobileCards>
    <PaginationBar v-model:page="clientPage" v-model:page-size="clientPageSize" :total="clientTotal" @change="fetchClients" />

    <!-- Client Dialog -->
    <el-dialog v-model="clientDialog" :title="editingClient?t('client.editClient'):t('client.createClient')" width="500">
      <el-form :model="clientForm" label-width="100px">
        <el-form-item :label="t('client.email')"><el-input v-model="clientForm.email" :disabled="!!editingClient" /></el-form-item>
        <el-form-item :label="t('client.planTemplate')">
          <el-select v-model="clientForm.plan_id" style="width:100%" @change="onTemplateChange">
            <el-option v-for="tpl in planTemplates" :key="tpl.id" :label="tpl.name + ' (' + tpl.category + ')'" :value="tpl.id" />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('client.planVariant')">
          <el-select v-model="clientForm.plan_variant_id" style="width:100%" :disabled="!clientForm.plan_id">
            <el-option v-for="v in availableVariants" :key="v.id" :label="v.name + ' - ¥' + (v.price/100).toFixed(2) + ' / ' + (v.duration_days < 0 ? t('plan.permanent') : v.duration_days + t('client.days'))" :value="v.id" />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('client.quota')"><el-input v-model.number="clientForm.quota_gb" type="number" :min="0" :step="0.1" /><div class="hint">{{ t('client.quotaHint') }}</div></el-form-item>
        <el-form-item :label="t('client.downloadSpeedLimitMbps')"><el-input-number v-model="clientForm.speed_limit_mbps" :min="0" size="small" /><div class="hint">{{ t('client.inheritTemplate') }}</div></el-form-item>
        <el-form-item :label="t('client.uploadSpeedLimitMbps')"><el-input-number v-model="clientForm.speed_limit_up_mbps" :min="0" size="small" /><div class="hint">{{ t('client.inheritTemplate') }}</div></el-form-item>
        <el-form-item :label="t('client.concurrentLimit')"><el-input-number v-model="clientForm.concurrent_limit" :min="0" size="small" /><div class="hint">{{ t('client.inheritTemplate') }}</div></el-form-item>
        <el-form-item :label="t('client.expires')"><el-date-picker v-model="clientForm.expires_at" type="date" value-format="YYYY-MM-DD" style="width:100%" /></el-form-item>
        <el-form-item :label="t('client.remark')"><el-input v-model="clientForm.remark" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="clientDialog=false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" @click="saveClient">{{ t('common.save') }}</el-button>
      </template>
    </el-dialog>

    <!-- Renew Dialog -->
    <el-dialog v-model="renewDialog" :title="t('client.renew')" width="450px">
      <el-form :model="renewForm" label-width="100px" size="small">
        <el-form-item :label="t('client.clientEmail')">{{ renewForm.email }}</el-form-item>
        <el-form-item :label="t('client.selectVariant')">
          <el-select v-model="renewForm.variant_id" style="width:100%" :placeholder="t('client.selectRenewVariant')">
            <el-option v-for="v in allVariants" :key="v.id" :label="v.name + ' - ¥' + (v.price/100).toFixed(2) + ' / ' + (v.duration_days < 0 ? t('plan.permanent') : v.duration_days + t('client.days'))" :value="v.id" />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('client.promotionCode')">
          <div style="display:flex;gap:8px">
            <el-input v-model="renewForm.promotion_code" :placeholder="t('client.enterPromoCode')" />
            <el-button @click="validateRenewPromo">{{ t('client.validate') }}</el-button>
          </div>
        </el-form-item>
        <el-form-item v-if="renewPromoResult" :label="t('client.promoResult')">
          <div style="font-size:12px">
            <el-tag :type="renewPromoResult.valid?'success':'danger'" size="small">{{ renewPromoResult.valid?t('client.valid'):t('client.invalid') }}</el-tag>
            <span v-if="renewPromoResult.valid" style="margin-left:8px">
              ¥{{ (renewPromoResult.original_amount/100).toFixed(2) }} → ¥{{ (renewPromoResult.paid_amount/100).toFixed(2) }}
              <span style="color:#f56c6c">(-¥{{ (renewPromoResult.discount_amount/100).toFixed(2) }})</span>
            </span>
            <span v-else style="margin-left:8px;color:#f56c6c">{{ renewPromoResult.error_message }}</span>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="renewDialog=false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="renewLoading" @click="doRenew">{{ t('client.confirmRenew') }}</el-button>
      </template>
    </el-dialog>

    <!-- Upgrade Dialog -->
    <el-dialog v-model="upgradeDialog" :title="t('client.upgradePlan')" width="450px">
      <el-form :model="upgradeForm" label-width="100px" size="small">
        <el-form-item :label="t('client.clientEmail')">{{ upgradeForm.email }}</el-form-item>
        <el-form-item :label="t('client.upgradeToVariant')">
          <el-select v-model="upgradeForm.variant_id" style="width:100%" :placeholder="t('client.selectUpgradeVariant')">
            <el-option v-for="v in allVariants" :key="v.id" :label="v.name + ' - ¥' + (v.price/100).toFixed(2) + ' / ' + (v.duration_days < 0 ? t('plan.permanent') : v.duration_days + t('client.days'))" :value="v.id" />
          </el-select>
        </el-form-item>
        <div style="color:#909399;font-size:12px;margin-left:100px;margin-bottom:12px">{{ t('client.upgradeProrationHint') }}</div>
        <el-form-item :label="t('client.promotionCode')">
          <div style="display:flex;gap:8px">
            <el-input v-model="upgradeForm.promotion_code" :placeholder="t('client.enterPromoCode')" />
            <el-button @click="validateUpgradePromo">{{ t('client.validate') }}</el-button>
          </div>
        </el-form-item>
        <el-form-item v-if="upgradePromoResult" :label="t('client.promoResult')">
          <div style="font-size:12px">
            <el-tag :type="upgradePromoResult.valid?'success':'danger'" size="small">{{ upgradePromoResult.valid?t('client.valid'):t('client.invalid') }}</el-tag>
            <span v-if="upgradePromoResult.valid" style="margin-left:8px">
              ¥{{ (upgradePromoResult.original_amount/100).toFixed(2) }} → ¥{{ (upgradePromoResult.paid_amount/100).toFixed(2) }}
              <span style="color:#f56c6c">(-¥{{ (upgradePromoResult.discount_amount/100).toFixed(2) }})</span>
            </span>
            <span v-else style="margin-left:8px;color:#f56c6c">{{ upgradePromoResult.error_message }}</span>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="upgradeDialog=false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="upgradeLoading" @click="doUpgrade">{{ t('client.confirmUpgrade') }}</el-button>
      </template>
    </el-dialog>

    <!-- Downgrade Dialog -->
    <el-dialog v-model="downgradeDialog" :title="t('client.downgradePlan')" width="450px">
      <el-form :model="downgradeForm" label-width="100px" size="small">
        <el-form-item :label="t('client.clientEmail')">{{ downgradeForm.email }}</el-form-item>
        <el-form-item :label="t('client.downgradeToVariant')">
          <el-select v-model="downgradeForm.variant_id" style="width:100%" :placeholder="t('client.selectDowngradeVariant')">
            <el-option v-for="v in allVariants" :key="v.id" :label="v.name + ' - ¥' + (v.price/100).toFixed(2) + ' / ' + (v.duration_days < 0 ? t('plan.permanent') : v.duration_days + t('client.days'))" :value="v.id" />
          </el-select>
        </el-form-item>
        <div style="color:#e6a23c;font-size:12px;margin-left:100px">{{ t('client.downgradeHint') }}</div>
        <div style="color:#909399;font-size:12px;margin-left:100px;margin-top:4px">{{ t('client.downgradePriceHint') }}</div>
      </el-form>
      <template #footer>
        <el-button @click="downgradeDialog=false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="downgradeLoading" @click="doDowngrade">{{ t('client.confirmDowngrade') }}</el-button>
      </template>
    </el-dialog>

    <!-- Order History Dialog -->
    <el-dialog v-model="ordersDialog" :title="t('client.orderHistory')" width="860px">
      <el-table :data="clientOrders" stripe size="small">
        <el-table-column prop="id" label="ID" width="50" />
        <el-table-column :label="t('common.type')" width="80">
          <template #default="{row}">
            <el-tag :type="orderTypeColor(row.order_type)" size="small">{{ orderTypeLabel(row.order_type) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="to_variant_id" :label="t('client.variantId')" width="70" />
        <el-table-column :label="t('client.amount')" width="120">
          <template #default="{row}">¥{{ (row.paid_amount/100).toFixed(2) }}</template>
        </el-table-column>
        <el-table-column prop="promotion_code" :label="t('client.promotionCode')" min-width="100" />
        <el-table-column :label="t('client.effectiveTime')" width="150">
          <template #default="{row}">{{ row.effective_from?.substring(0,10) }}</template>
        </el-table-column>
        <el-table-column :label="t('client.expiryTime')" width="150">
          <template #default="{row}">{{ row.effective_to?.substring(0,10) || '-' }}</template>
        </el-table-column>
        <el-table-column :label="t('common.status')" width="80">
          <template #default="{row}">
            <el-tag :type="orderStatusColor(row.status)" size="small">{{ orderStatusLabel(row.status) }}</el-tag>
          </template>
        </el-table-column>
      </el-table>
    </el-dialog>

    <!-- Traffic Periods Dialog -->
    <el-dialog v-model="periodsDialog" :title="t('client.trafficPeriods') + (periodsClient ? ' - ' + periodsClient.email : '')" width="860px">
      <el-table :data="trafficPeriods" v-loading="periodsLoading" stripe size="small" max-height="480">
        <el-table-column :label="t('client.periodStart')" min-width="150">
          <template #default="{row}">{{ fmtPeriodTime(row.started_at) }}</template>
        </el-table-column>
        <el-table-column :label="t('client.periodEnd')" min-width="150">
          <template #default="{row}">{{ row.ended_at ? fmtPeriodTime(row.ended_at) : t('client.periodActive') }}</template>
        </el-table-column>
        <el-table-column prop="plan_name" :label="t('client.plan')" min-width="110" show-overflow-tooltip />
        <el-table-column :label="t('client.periodSource')" width="110">
          <template #default="{row}">
            <el-tag size="small" :type="periodSourceColor(row.source)">{{ periodSourceLabel(row.source) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="t('client.periodUpload')" width="110">
          <template #default="{row}">{{ formatBytes(row.used_up) }}</template>
        </el-table-column>
        <el-table-column :label="t('client.periodDownload')" width="110">
          <template #default="{row}">{{ formatBytes(row.used_down) }}</template>
        </el-table-column>
        <el-table-column :label="t('client.periodTotal')" width="110">
          <template #default="{row}">{{ formatBytes(row.used_total) }}</template>
        </el-table-column>
        <el-table-column :label="t('common.status')" width="100">
          <template #default="{row}">
            <el-tag size="small" :type="row.status === 'active' ? 'success' : 'info'">
              {{ row.status === 'active' ? t('client.periodActive') : t('client.periodClosed') }}
            </el-tag>
          </template>
        </el-table-column>
      </el-table>
      <el-empty v-if="!periodsLoading && trafficPeriods.length === 0" :description="t('common.noData')" />
      <div class="hint" style="margin-top:8px">{{ t('client.periodHint') }}</div>
    </el-dialog>

    <!-- Reset Password Dialog -->
    <el-dialog v-model="resetPwdDialog" :title="t('client.resetPwd')" width="400">
      <el-form :model="resetPwdForm" label-width="80px">
        <el-form-item :label="t('client.email')">
          <el-input :model-value="resetPwdForm.email" disabled />
        </el-form-item>
        <el-form-item :label="t('client.newPwd')">
          <el-input v-model="resetPwdForm.password" type="password" show-password :placeholder="t('client.enterNewPwd')" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="resetPwdDialog=false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" @click="resetPwd">{{ t('common.confirm') }}</el-button>
      </template>
    </el-dialog>

    <!-- Subscription Detail Dialog -->
    <el-dialog v-model="subDetailDialog" :title="t('client.subDetail')" width="560">
      <div style="margin-bottom:6px;font-weight:500">{{ subDetailEmail }}</div>
      <div style="font-size:12px;color:#909399;margin-bottom:10px">{{ t('client.subFormatHint') }}</div>
      <div style="max-height:56vh;overflow:auto;margin-bottom:10px">
        <div
          v-for="(item, idx) in subDetailLinks"
          :key="item.format + '|' + item.label"
          style="display:flex;align-items:center;gap:8px;padding:8px 10px;border:1px solid #ebeef5;border-radius:6px;margin-bottom:8px;cursor:pointer"
          :style="{ borderColor: idx === subDetailSelected ? '#409eff' : '#ebeef5', background: idx === subDetailSelected ? '#ecf5ff' : '#f5f7fa' }"
          @click="selectSubLink(idx)"
        >
          <div style="flex:1;min-width:0">
            <div style="font-size:13px;font-weight:500">{{ item.label }}</div>
            <div style="word-break:break-all;font-family:monospace;font-size:12px;color:#606266">{{ item.url }}</div>
          </div>
          <el-button size="small" text @click.stop="copyText(item.url)">{{ t('common.copy') }}</el-button>
        </div>
      </div>
      <div style="text-align:center">
        <div v-if="subDetailQr" style="margin:8px 0">
          <img :src="subDetailQr" style="max-width:200px;border:1px solid #eee;border-radius:8px" />
          <div style="font-size:12px;color:#909399;margin-top:8px">{{ t('client.scanToImport') }}</div>
        </div>
        <div v-else-if="subDetailQrLoading" style="margin:8px 0;height:220px;display:flex;align-items:center;justify-content:center;color:#909399">
          {{ t('client.qrGenerating') }}
        </div>
        <el-button v-else size="small" :loading="subDetailQrLoading" @click="generateSubDetailQr" style="margin-top:8px">{{ t('client.showQrCode') }}</el-button>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, onMounted, computed } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { generateQrDataUrl, isQrDataTooLargeError } from '../utils/qrcode'
import client from '../api/client'
import * as planApi from '../api/plan'
import { usePagination } from '../composables/usePagination'
import { useIsMobile } from '../composables/useIsMobile'
import PaginationBar from '../components/PaginationBar.vue'
import MobileCards from '../components/MobileCards.vue'

const { t } = useI18n()
const panelSettings = ref({ listen_port: '8080', subscription_port: '0' })

// Plan v2: Templates & Variants
const planTemplates = ref([])
const allVariants = ref([])
const availableVariants = computed(() => {
  if (!clientForm.value.plan_id) return []
  return allVariants.value.filter(v => v.template_id === clientForm.value.plan_id)
})
const templateName = (id) => planTemplates.value.find(tpl => tpl.id === id)?.name || '-'
const variantName = (id) => allVariants.value.find(v => v.id === id)?.name || '-'

// Clients
const clients = ref([])
const { page: clientPage, pageSize: clientPageSize } = usePagination({ pageKey: 'cliPage', pageSizeKey: 'cliSize' })
const clientTotal = ref(0)
const subscriptions = ref([])
const shortUrlBySub = ref({})
const endpoints = ref([])
const clientLoading = ref(false)
const clientDialog = ref(false)
const editingClient = ref(null)
const clientForm = ref({ email: '', plan_id: null, plan_variant_id: null, quota_gb: 0, speed_limit_mbps: 0, speed_limit_up_mbps: 0, concurrent_limit: 0, expires_at: '', remark: '' })
const filterPlan = ref(null)

// Renew / Upgrade / Downgrade
const renewDialog = ref(false)
const renewForm = ref({ email: '', client_id: 0, variant_id: null, promotion_code: '' })
const renewPromoResult = ref(null)
const renewLoading = ref(false)
const upgradeDialog = ref(false)
const upgradeForm = ref({ email: '', client_id: 0, variant_id: null, promotion_code: '' })
const upgradePromoResult = ref(null)
const upgradeLoading = ref(false)
const downgradeDialog = ref(false)
const downgradeForm = ref({ email: '', client_id: 0, variant_id: null })
const downgradeLoading = ref(false)

// Orders
const ordersDialog = ref(false)
const clientOrders = ref([])
const periodsDialog = ref(false)
const periodsLoading = ref(false)
const periodsClient = ref(null)
const trafficPeriods = ref([])

// Reset Password
const resetPwdDialog = ref(false)
const resetPwdForm = ref({ id: 0, email: '', password: '' })

// Subscription Detail
const subDetailDialog = ref(false)
const subDetailEmail = ref('')
// 可用的订阅格式来自「订阅格式」（mihomo configs）：只有已创建且绑定了本客户套餐的
// 格式才出现在详情里；Clash 另给一条 providers=1（proxy-providers）地址。
const mihomoConfigs = ref([])
const subDetailLinks = ref([])
const subDetailSelected = ref(0)
const subDetailUrl = computed(() => subDetailLinks.value[subDetailSelected.value]?.url || '')
const subDetailQr = ref('')
const subDetailQrLoading = ref(false)

// Get subscription token for a client
const getClientToken = (row) => {
  if (!row.subscription_id) return ''
  const sub = subscriptions.value.find(s => s.id === row.subscription_id)
  const token = sub?.token || ''
  // viewer 拿到的 token 是脱敏值（前 8 位 + ***）：不能当订阅链接用，
  // 直接不显示「查看详情」按钮（operator+ 才会返回完整 token）。
  return token.includes('***') ? '' : token
}
const isPrivateHost = (h) => {
  if (!h) return true
  const host = String(h).replace(/^\[|\]$/g, '')
  const v4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host)
  if (v4) {
    const a = Number(v4[1]); const b = Number(v4[2])
    return a === 10 || a === 127 || a === 0 || (a === 172 && b >= 16 && b <= 31) ||
      (a === 192 && b === 168) || (a === 169 && b === 254) || (a === 100 && b >= 64 && b <= 127)
  }
  return host === '::1' || host === 'localhost' || /^f[cd]/i.test(host) || /^fe80/i.test(host)
}
// 长链接基址（token）：只在短链未启用/接口不可用时兜底。
const longSubUrl = (row) => {
  const token = getClientToken(row)
  if (!token) return ''
  const ep = endpoints.value.find(e => e.enabled) || endpoints.value[0]
  if (ep && ep.domain) {
    const path = ep.path || '/'
    const basePath = path.endsWith('/') ? path : path + '/'
    return 'https://' + ep.domain + basePath + token
  }
  const scheme = window.location.protocol === 'https:' ? 'https' : 'http'
  const host = window.location.hostname
  if (scheme === 'http' && !isPrivateHost(host)) return ''
  const subPort = panelSettings.value.subscription_port
  const isDedicatedPort = subPort && subPort !== '0' && subPort !== panelSettings.value.listen_port
  if (isDedicatedPort) return scheme + '://' + host + ':' + subPort + '/' + token
  return scheme + '://' + host + '/sub/' + token
}

// 订阅链接基址：启用短链时优先展示短链（服务端已按订阅端点域名拼好）。
const subUrl = (row) => {
  const token = getClientToken(row)
  if (!token) return ''
  const short = shortUrlBySub.value[row.subscription_id]
  if (short) return short
  return longSubUrl(row)
}

// 「订阅格式」列表：mihomo configs（含 format/platform/plan_ids/enabled）。
async function fetchMihomoConfigs() {
  try {
    const r = await client.get('/mihomo/configs', { params: { limit: 500, offset: 0 } })
    const list = Array.isArray(r) ? r : (r?.items || [])
    mihomoConfigs.value = list.filter(c => c && c.enabled !== false)
  } catch {
    mihomoConfigs.value = []
  }
}

// 配置对本客户套餐是否可见：plan_ids 为空 = 通用。
const configFitsPlan = (cfg, planID) => {
  const ids = Array.isArray(cfg.plan_ids) ? cfg.plan_ids : []
  return ids.length === 0 || (!!planID && ids.includes(planID))
}

// 某格式下可用的配置（全部）：绑定到本客户套餐的都列出来，一个配置一条链接。
// 以前只取一份（绑定的 / 通用的 / 第一份），导致同一套餐关联了多个 Mihomo 配置时
// 订阅详情只显示其中一个（真机报过：套餐 2 关联 office/luyou/mobile，只显示一个）。
const listConfigsForFormat = (format, row) => {
  const sub = subscriptions.value.find(s => s.id === row.subscription_id)
  const boundID = sub?.mihomo_config_id
  return mihomoConfigs.value
    .filter(c => (c.format || 'mihomo_yaml') === format && configFitsPlan(c, row.plan_id))
    .slice()
    .sort((a, b) => {
      if (boundID) {
        if (a.id === boundID) return -1
        if (b.id === boundID) return 1
      }
      // 配置列表按「排序值 → 记录顺序」排列，与「订阅格式」页面的顺序一致，
      // 不用 localeCompare（结果依赖浏览器语言，跨环境会跳来跳去）。
      return (a.sort_order || 0) - (b.sort_order || 0) || (a.id || 0) - (b.id || 0)
    })
}

const SUB_LINK_FORMAT_LABELS = {
  mihomo_yaml: 'Clash / Mihomo',
  singbox_json: 'Sing-box',
  xray_json: 'Xray / V2Ray',
  base64_uri: 'Base64 URI',
  raw_uri: 'Raw URI',
}
const SUB_LINK_FORMAT_ORDER = { mihomo_yaml: 1, singbox_json: 2, xray_json: 3, base64_uri: 4, raw_uri: 5 }

const shortLinkLabel = (l) => {
  let label = SUB_LINK_FORMAT_LABELS[l.format] || l.format
  if (l.config_name) label += ' · ' + l.config_name
  if (l.providers) label += ' · providers'
  return label
}

// 详情里的链接：优先用后端按「格式 × 配置」展开的短链，URL 本身不带任何 query。
// 短链未启用或接口不可用时，才退回长链接（仍然是干净的 token 地址 + 参数）。
async function buildSubLinks(row) {
  if (row.subscription_id) {
    try {
      const r = await client.get(`/subscriptions/${row.subscription_id}/short-links`, { params: { expand: 1 } })
      const items = Array.isArray(r) ? r : (r?.items || [])
      // 与长链接逻辑保持一致：sing-box / xray 只展示「配置」条目；
      // 后端为保证默认订阅地址会额外返回一条无配置的同格式短链，这里不展示。
      const usable = items.filter(i => {
        if (!i || !i.url) return false
        if (i.config_name || i.providers) return true
        if (i.format === 'base64_uri' || i.format === 'raw_uri') return true
        return !items.some(x => x && x.url && x.format === i.format && x.config_name)
      })
      if (usable.length) {
        usable.sort((a, b) =>
          (SUB_LINK_FORMAT_ORDER[a.format] || 9) - (SUB_LINK_FORMAT_ORDER[b.format] || 9) ||
          String(a.config_name || '').localeCompare(String(b.config_name || '')) ||
          (a.providers ? 1 : 0) - (b.providers ? 1 : 0))
        return usable.map(i => ({
          format: i.providers ? `${i.format}_providers` : i.format,
          label: shortLinkLabel(i),
          url: i.url,
        }))
      }
    } catch {}
  }
  return buildSubLinksLegacy(row)
}

// 无短链时的旧逻辑：用长链接 + query 参数。
function buildSubLinksLegacy(row) {
  const base = longSubUrl(row)
  if (!base) return []
  const sep = base.indexOf('?') >= 0 ? '&' : '?'
  const withQuery = (format, extra) => base + sep + 'format=' + format + (extra || '')
  const withConfig = (cfg) => '&config=' + encodeURIComponent(cfg.name)
  const links = []

  for (const cfg of listConfigsForFormat('mihomo_yaml', row)) {
    const label = 'Clash / Mihomo · ' + cfg.name
    links.push({ format: 'mihomo_yaml', label, url: withQuery('mihomo_yaml', withConfig(cfg)) })
    links.push({ format: 'mihomo_yaml_providers', label: label + ' · providers', url: withQuery('mihomo_yaml', withConfig(cfg) + '&providers=1') })
  }

  for (const cfg of listConfigsForFormat('singbox_json', row)) {
    links.push({ format: 'singbox_json', label: 'Sing-box · ' + cfg.name, url: withQuery('singbox_json', withConfig(cfg)) })
  }

  for (const cfg of listConfigsForFormat('xray_json', row)) {
    links.push({ format: 'xray_json', label: 'Xray / V2Ray · ' + cfg.name, url: withQuery('xray_json', withConfig(cfg)) })
  }

  links.push({ format: 'base64_uri', label: 'Base64 URI', url: withQuery('base64_uri') })
  links.push({ format: 'raw_uri', label: 'Raw URI', url: withQuery('raw_uri') })
  return links
}

// Helpers
// 0 字节就是 0 B；「不限流量」只属于配额字段（formatQuota）。
const formatBytes = (b) => {
  const n = Number(b) || 0
  if (n <= 0) return '0 B'
  if (n >= 1099511627776) return (n / 1099511627776).toFixed(2) + ' TB'
  if (n >= 1073741824) return (n / 1073741824).toFixed(2) + ' GB'
  if (n >= 1048576) return (n / 1048576).toFixed(1) + ' MB'
  if (n >= 1024) return (n / 1024).toFixed(1) + ' KB'
  return n + ' B'
}
const formatQuota = (b) => (Number(b) > 0 ? formatBytes(b) : t('client.unlimited'))
const usagePercent = (row) => row.quota_bytes > 0 ? Math.min(100, Math.round(row.used_bytes / row.quota_bytes * 100)) : 0
const usageColor = (row) => usagePercent(row) > 80 ? '#f56c6c' : '#409eff'
const statusType = (s) => ({ active: 'success', suspended: 'danger', expired: 'warning' }[s] || 'info')
const statusLabel = (s) => ({ active: t('client.statusActive'), suspended: t('client.statusSuspended'), expired: t('client.statusExpired') }[s] || s)

const { isMobile } = useIsMobile()
// 手机端卡片字段（与桌面表格列对应）
const clientCardFields = computed(() => [
  { label: t('client.plan'), text: (row) => row.plan_id ? templateName(row.plan_id) + (row.plan_variant_id ? ' / ' + variantName(row.plan_variant_id) : '') : '-' },
  { label: t('client.downloadSpeedLimit'), text: (row) => row.speed_limit_mbps ? row.speed_limit_mbps + 'Mbps' : '-' },
  { label: t('client.uploadSpeedLimit'), text: (row) => row.speed_limit_up_mbps ? row.speed_limit_up_mbps + 'Mbps' : '-' },
  { label: t('client.usage'), text: (row) => formatBytes(row.used_bytes) + ' / ' + formatQuota(row.quota_bytes) },
  { label: t('client.expires'), text: (row) => row.expires_at ? row.expires_at.substring(0, 10) : '-' },
  { label: t('client.status'), text: (row) => statusLabel(row.status) },
])

// Fetch
async function fetchPlanTemplates() {
  try {
    const res = await planApi.listPlanTemplates()
    planTemplates.value = res?.items || res || []
    const vPromises = planTemplates.value.map(tpl => planApi.listPlanVariants(tpl.id).then(r => r?.items || r).catch(() => []))
    const results = await Promise.all(vPromises)
    allVariants.value = results.flat()
  } catch {}
}
function onTemplateChange() {
  clientForm.value.plan_variant_id = null
}
async function validateRenewPromo() {
  if (!renewForm.value.promotion_code || !renewForm.value.variant_id) { ElMessage.warning(t('client.selectVariantAndPromoFirst')); return }
  try {
    renewPromoResult.value = await planApi.validatePromotion(renewForm.value.promotion_code, renewForm.value.variant_id)
  } catch {}
}
async function doRenew() {
  if (!renewForm.value.variant_id) { ElMessage.warning(t('client.selectRenewVariant')); return }
  renewLoading.value = true
  try {
    await planApi.renewClient(renewForm.value.client_id, { variant_id: renewForm.value.variant_id, promotion_code: renewForm.value.promotion_code || undefined })
    ElMessage.success(t('client.renewSuccess'))
    renewDialog.value = false
    fetchClients()
  } catch (err) {
    ElMessage.error(err?.response?.data?.message || t('common.operationFailed'))
  } finally { renewLoading.value = false }
}
async function validateUpgradePromo() {
  if (!upgradeForm.value.promotion_code || !upgradeForm.value.variant_id) { ElMessage.warning(t('client.selectVariantAndPromoFirst')); return }
  try {
    upgradePromoResult.value = await planApi.validatePromotion(upgradeForm.value.promotion_code, upgradeForm.value.variant_id)
  } catch {}
}
async function doUpgrade() {
  if (!upgradeForm.value.variant_id) { ElMessage.warning(t('client.selectUpgradeVariant')); return }
  upgradeLoading.value = true
  try {
    await planApi.upgradeClient(upgradeForm.value.client_id, { variant_id: upgradeForm.value.variant_id, promotion_code: upgradeForm.value.promotion_code || undefined })
    ElMessage.success(t('client.upgradeSuccess'))
    upgradeDialog.value = false
    fetchClients()
  } catch (err) {
    ElMessage.error(err?.response?.data?.message || t('common.operationFailed'))
  } finally { upgradeLoading.value = false }
}
async function doDowngrade() {
  if (!downgradeForm.value.variant_id) { ElMessage.warning(t('client.selectDowngradeVariant')); return }
  downgradeLoading.value = true
  try {
    await planApi.downgradeClient(downgradeForm.value.client_id, { variant_id: downgradeForm.value.variant_id })
    ElMessage.success(t('client.downgradeScheduled'))
    downgradeDialog.value = false
    fetchClients()
  } catch (err) {
    ElMessage.error(err?.response?.data?.message || t('common.operationFailed'))
  } finally { downgradeLoading.value = false }
}
function showRenewDialog(row) {
  renewForm.value = { email: row.email, client_id: row.id, variant_id: row.plan_variant_id || null, promotion_code: '' }
  renewPromoResult.value = null
  renewDialog.value = true
}
function showUpgradeDialog(row) {
  upgradeForm.value = { email: row.email, client_id: row.id, variant_id: null, promotion_code: '' }
  upgradePromoResult.value = null
  upgradeDialog.value = true
}
function showDowngradeDialog(row) {
  downgradeForm.value = { email: row.email, client_id: row.id, variant_id: null }
  downgradeDialog.value = true
}
async function showOrdersDialog(row) {
  ordersDialog.value = true
  try {
    const r = await planApi.listClientOrders(row.id, { limit: 50 })
    clientOrders.value = r.items || []
  } catch { clientOrders.value = [] }
}
async function showTrafficPeriods(row) {
  periodsClient.value = row
  periodsDialog.value = true
  periodsLoading.value = true
  trafficPeriods.value = []
  try {
    const r = await client.get(`/clients/${row.id}/traffic-periods`, { params: { limit: 24 } })
    trafficPeriods.value = Array.isArray(r) ? r : (r?.items || [])
  } catch { trafficPeriods.value = [] } finally { periodsLoading.value = false }
}
const fmtPeriodTime = (v) => v ? String(v).replace('T', ' ').substring(0, 19) : '-'
const periodSourceLabel = (s) => ({
  new: t('client.periodSourceNew'), renew: t('client.periodSourceRenew'),
  upgrade: t('client.periodSourceUpgrade'), downgrade: t('client.periodSourceDowngrade'),
  trial_convert: t('client.periodSourceTrial'), admin_change: t('client.periodSourceAdmin'),
  auto: t('client.periodSourceAuto')
})[s] || s
const periodSourceColor = (s) => ({ new: 'success', renew: '', upgrade: 'warning', downgrade: 'info', trial_convert: 'danger', admin_change: 'warning', auto: 'info' })[s] || ''

const orderTypeLabel = (type) => ({ new:t('client.orderNew'), renew:t('client.renew'), upgrade:t('client.upgrade'), downgrade:t('client.downgrade'), trial_convert:t('client.trialConvert') })[type] || type
const orderTypeColor = (type) => ({ new:'success', renew:'', upgrade:'warning', downgrade:'info', trial_convert:'danger' })[type] || ''
const orderStatusLabel = (s) => ({ pending:t('client.orderPending'), paid:t('client.orderPaid'), scheduled:t('client.orderScheduled'), completed:t('client.orderCompleted'), cancelled:t('client.orderCancelled'), refunded:t('client.orderRefunded') })[s] || s
const orderStatusColor = (s) => ({ pending:'warning', paid:'info', scheduled:'warning', completed:'success', cancelled:'danger', refunded:'danger' })[s] || ''
async function fetchClients() {
  clientLoading.value = true
  try {
    const p = {}; if (filterPlan.value) p.plan_id = filterPlan.value
    const [clientRes, epRes] = await Promise.all([
      client.get('/clients', { params: { limit: clientPageSize.value, offset: (clientPage.value - 1) * clientPageSize.value, ...p } }),
      client.get('/subscription-endpoints')
    ])
    clients.value = clientRes.items || []
    clientTotal.value = clientRes.total || 0
    endpoints.value = Array.isArray(epRes) ? epRes : (epRes?.items || [])
    // Fetch full token for each client's subscription
    const subIds = clients.value.filter(c => c.subscription_id).map(c => c.subscription_id)
    const [subs, shortLists] = await Promise.all([
      Promise.all(subIds.map(id => client.get(`/subscriptions/${id}`).catch(() => null))),
      Promise.all(subIds.map(id => client.get(`/subscriptions/${id}/short-links`).catch(() => null)))
    ])
    subscriptions.value = subs.filter(Boolean)
    const map = {}
    subIds.forEach((id, i) => {
      const r = shortLists[i]
      const items = Array.isArray(r) ? r : (r?.items || [])
      const usable = items.filter(l => l && l.url)
      const sub = subs[i]
      // 优先订阅自身默认格式（无配置、非 providers），避免列表显示成 base64。
      const want = usable.find(l =>
        l.format === (sub?.format || '') && !l.config_name && !l.providers) || usable[0]
      if (want) map[id] = want.url
    })
    shortUrlBySub.value = map
  } catch {} finally { clientLoading.value = false }
}

// Client CRUD
function showCreateClient() { editingClient.value = null; clientForm.value = { email: '', plan_id: planTemplates.value[0]?.id || null, plan_variant_id: null, quota_gb: 0, speed_limit_mbps: 0, speed_limit_up_mbps: 0, concurrent_limit: 0, expires_at: '', remark: '' }; clientDialog.value = true }
function showEditClient(row) { editingClient.value = row; clientForm.value = { email: row.email, plan_id: row.plan_id, plan_variant_id: row.plan_variant_id || null, quota_gb: row.quota_bytes / 1073741824, speed_limit_mbps: row.speed_limit_mbps || 0, speed_limit_up_mbps: row.speed_limit_up_mbps || 0, concurrent_limit: row.concurrent_limit || 0, expires_at: row.expires_at?.substring(0,10) || '', remark: row.remark || '' }; clientDialog.value = true }
async function saveClient() {
  try {
    const payload = { ...clientForm.value, quota_bytes: Math.round((clientForm.value.quota_gb || 0) * 1073741824) }
    delete payload.quota_gb
    if (editingClient.value) { await client.put(`/clients/${editingClient.value.id}`, { plan_id: payload.plan_id, plan_variant_id: payload.plan_variant_id, quota_bytes: payload.quota_bytes, speed_limit_mbps: payload.speed_limit_mbps, speed_limit_up_mbps: payload.speed_limit_up_mbps, concurrent_limit: payload.concurrent_limit, expires_at: payload.expires_at, remark: payload.remark }) } else { await client.post('/clients', payload) }
    ElMessage.success(t('common.success')); clientDialog.value = false; fetchClients()
  } catch {}
}
async function deleteClient(row) { await ElMessageBox.confirm(t('client.deleteClientConfirm', { email: row.email }), t('common.confirm')); await client.delete(`/clients/${row.id}`); ElMessage.success(t('common.success')); fetchClients() }
async function suspendClient(row) { await client.post(`/clients/${row.id}/suspend`); ElMessage.success(t('common.success')); fetchClients() }
async function restoreClient(row) { await client.post(`/clients/${row.id}/restore`); ElMessage.success(t('common.success')); fetchClients() }
async function resetUsage(row) { await client.post(`/clients/${row.id}/reset-usage`); ElMessage.success(t('common.success')); fetchClients() }

function showResetPwd(row) { resetPwdForm.value = { id: row.id, email: row.email, password: '' }; resetPwdDialog.value = true }
async function resetPwd() {
  if (!resetPwdForm.value.password || resetPwdForm.value.password.length < 6) { ElMessage.error(t('client.pwdMinLen')); return }
  try {
    await client.put(`/clients/${resetPwdForm.value.id}`, { password: resetPwdForm.value.password })
    ElMessage.success(t('client.pwdResetSuccess'))
    resetPwdDialog.value = false
  } catch {}
}

async function showSubDetail(row) {
  subDetailEmail.value = row.email
  await fetchMihomoConfigs()
  const links = await buildSubLinks(row)
  subDetailLinks.value = links
  subDetailSelected.value = 0
  if (!links.length) ElMessage.warning(t('client.subInsecureHidden'))
  else if (links[0].url.startsWith('http://')) ElMessage.warning(t('client.subInsecure'))
  subDetailQr.value = ''
  subDetailQrLoading.value = false
  subDetailDialog.value = true
  void generateSubDetailQr()
}

function selectSubLink(idx) {
  if (idx === subDetailSelected.value) return
  subDetailSelected.value = idx
  subDetailQr.value = ''
  void generateSubDetailQr()
}

async function generateSubDetailQr() {
  if (!subDetailUrl.value) return
  subDetailQrLoading.value = true
  subDetailQr.value = ''
  try {
    subDetailQr.value = await generateQrDataUrl(subDetailUrl.value, { width: 200 })
  } catch (error) {
    const message = isQrDataTooLargeError(error) ? t('client.qrDataTooLarge') : t('client.qrGenerateFailed')
    ElMessage.error(message)
  } finally {
    subDetailQrLoading.value = false
  }
}

function copyText(text) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(text).then(() => ElMessage.success(t('common.copied')))
  } else {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.style.position = 'fixed'
    ta.style.left = '-9999px'
    document.body.appendChild(ta)
    ta.select()
    document.execCommand('copy')
    document.body.removeChild(ta)
    ElMessage.success(t('common.copied'))
  }
}

onMounted(() => { fetchPlanTemplates(); fetchClients(); fetchPanelSettings() })

async function fetchPanelSettings() {
  try {
    const d = await client.get('/system/panel-config')
    if (d) panelSettings.value = { ...panelSettings.value, ...d }
  } catch {}
}
</script>
<style scoped>
.hint { font-size:12px; color:#909399; margin-top:4px }
.usage-cell { display:flex; flex-direction:column; gap:4px }
.usage-text { font-size:12px; color:#606266; line-height:1 }
</style>
