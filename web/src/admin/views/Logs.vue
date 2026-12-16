<script setup lang="ts">
import { ref, watch } from 'vue'
import Icon from '@/shared/components/Icon.vue'
import Pager from '@/shared/components/Pager.vue'
import { adminApi, errMsg } from '@/shared/api'
import { downloadCSV, fetchAll, stamp } from '@/shared/csv'
import { toast } from '@/shared/feedback'
import { fullTime } from '@/shared/format'
import type { AuditLog, PageResult, ParserLog } from '@/shared/types'

interface DeviceEventRow {
  id: number
  type: string
  detail: Record<string, unknown> | null
  created_at: string
  device_name: string
  sim_phone: string
}

const SIZE = 30
const tab = ref<'audit' | 'device' | 'parser'>('audit')
const action = ref('')
const step = ref('')
const search = ref('')
const onlyError = ref(false)
const page = ref(1)
const audit = ref<PageResult<AuditLog> | null>(null)
const events = ref<PageResult<DeviceEventRow> | null>(null)
const parserLogs = ref<PageResult<ParserLog> | null>(null)
const exporting = ref(false)
const error = ref('')

const parserSteps = [
  'shorturl', 'begin', 'initiate_parse', 'MypxBd', 'MypxBd2',
  'yIUmVe', 'browserinfo', 'MTflnb', 'JjY9N', 'YDtwf', 'wcuxue',
]

const actions: Record<string, string> = {
  generate_cards: '生成卡密',
  recharge: '充值',
  adjust_card: '调整次数',
  toggle_card: '停用/启用卡密',
  approve_device: '接入设备',
  reject_device: '拒绝接入',
  delete_device: '删除设备',
  toggle_sim: '停用/启用 SIM',
  set_sim_limit: '修改 SIM 限额',
  unfuse_sim: '解除熔断',
  cancel_task: '取消任务',
  retry_task: '重试任务',
  update_settings: '修改设置',
  update_parser_proxies: '修改解析代理',
  change_password: '修改密码',
  set_sim_phone: '填写 SIM 号码',
}

const settingNames: Record<string, string> = {
  task_expire_minutes: '任务有效期', ack_timeout_seconds: '接单确认超时', verify_timeout_seconds: '验证等待超时',
  max_retry: '失败重试次数', sim_daily_limit: '每日上限', sim_total_limit: '总上限', send_interval_seconds: '发送间隔',
  fuse_threshold: '熔断阈值', fuse_duration_minutes: '熔断时长', heartbeat_timeout_seconds: '心跳超时',
}

const eventTypes: Record<string, { label: string; tone: string }> = {
  registered: { label: '接入', tone: 'ok' },
  online: { label: '上线', tone: 'ok' },
  offline: { label: '离线', tone: 'bad' },
  sim_changed: { label: '更换 SIM 卡', tone: 'warn' },
  sim_fused: { label: 'SIM 熔断', tone: 'bad' },
  deleted: { label: '已删除', tone: 'bad' },
}

type Rec = Record<string, unknown> | null
const g = (o: Rec, k: string) => (o ? o[k] : undefined)

function target(l: AuditLog): string {
  if (l.action === 'generate_cards') return String(g(l.after_data, 'batch') || '—')
  if (l.target_type === 'card') return String(g(l.before_data, 'code') ?? `卡密 #${l.target_id}`)
  if (l.target_type === 'task') return `任务 #${l.target_id}`
  if (l.target_type === 'sim') return String(g(l.after_data, 'phone') || `SIM #${l.target_id}`)
  if (l.target_type === 'device') return String(g(l.after_data, 'name') ?? `设备 #${l.target_id}`)
  if (l.target_type === 'enrollment') return '接入申请'
  return '—'
}

function summary(l: AuditLog): string {
  const a = l.after_data
  const b = l.before_data
  switch (l.action) {
    case 'generate_cards':
      return `${g(a, 'count')} 张 × ${g(a, 'credits')} 次${g(a, 'batch') ? `，批次 ${g(a, 'batch')}` : ''}`
    case 'recharge': {
      const add = Number(g(a, 'total')) - Number(g(b, 'total'))
      return `+${add} 次，总次数 ${g(b, 'total')} → ${g(a, 'total')}`
    }
    case 'adjust_card': {
      const d = Number(g(a, 'delta'))
      return `${d > 0 ? '+' : ''}${d} 次${g(a, 'remark') ? `，${g(a, 'remark')}` : ''}`
    }
    case 'toggle_card':
    case 'toggle_sim':
      return g(a, 'status') === 'active' ? '启用' : '停用'
    case 'approve_device':
    case 'reject_device':
      return [g(a, 'model'), `配对码 ${g(a, 'pair_code')}`, g(a, 'ip')].filter(Boolean).join(' · ')
    case 'set_sim_limit': {
      const d = g(a, 'daily_limit')
      const t = g(a, 'total_limit')
      const daily = d == null ? '每日跟随默认' : `每日 ${d} 次`
      const total = t == null ? '总量跟随默认' : `总量 ${t || '不限'}`
      return `${daily}，${total}`
    }
    case 'unfuse_sim':
      return '手动解除熔断，恢复派发'
    case 'set_sim_phone':
      return g(a, 'phone') ? `号码设为 ${g(a, 'phone')}` : '清除号码'
    case 'update_settings': {
      if (!a || !b) return ''
      return Object.keys(a)
        .filter((k) => a[k] !== b[k])
        .map((k) => `${settingNames[k] ?? k} ${b[k]} → ${a[k]}`)
        .join('；')
    }
    case 'update_parser_proxies': {
      const bc = Number(g(b, 'count') ?? 0)
      const ac = Number(g(a, 'count') ?? 0)
      const fmt = (n: number) => (n === 0 ? '直连' : `${n} 个代理`)
      return `${fmt(bc)} → ${fmt(ac)}`
    }
    default:
      return ''
  }
}

function eventDetail(e: DeviceEventRow): string {
  const d = e.detail
  switch (e.type) {
    case 'online': return g(d, 'ip') ? `IP ${g(d, 'ip')}` : ''
    case 'offline': return g(d, 'reason') === 'heartbeat_timeout' ? '心跳超时' : '连接断开'
    case 'registered': return [g(d, 'model'), g(d, 'app_version') && `APP ${g(d, 'app_version')}`].filter(Boolean).join(' · ')
    case 'sim_changed': return `卡${Number(g(d, 'slot')) + 1} 换为 ${g(d, 'phone')}`
    case 'sim_fused': return `${e.sim_phone} 连续失败 ${g(d, 'fail_streak')} 次，暂停 ${g(d, 'minutes')} 分钟`
    default: return d ? JSON.stringify(d) : ''
  }
}

async function load() {
  try {
    if (tab.value === 'audit') {
      audit.value = await adminApi.get<PageResult<AuditLog>>('/logs', { page: page.value, size: SIZE, action: action.value || undefined })
    } else if (tab.value === 'device') {
      events.value = await adminApi.get<PageResult<DeviceEventRow>>('/device-events', { page: page.value, size: SIZE })
    } else {
      parserLogs.value = await adminApi.get<PageResult<ParserLog>>('/parser-logs', {
        page: page.value,
        size: SIZE,
        step: step.value || undefined,
        search: search.value.trim() || undefined,
        only_error: onlyError.value ? '1' : undefined,
      })
    }
    error.value = ''
  } catch (e) {
    error.value = errMsg(e)
  }
}

async function exportParserLogs() {
  exporting.value = true
  try {
    const rows = await fetchAll((p, size) => adminApi.get<PageResult<ParserLog>>('/parser-logs', {
      page: p,
      size,
      step: step.value || undefined,
      search: search.value.trim() || undefined,
      only_error: onlyError.value ? '1' : undefined,
    }))
    downloadCSV(
      `解析执行日志-${stamp()}.csv`,
      ['时间', '任务ID', '任务号', '步骤', '次序', '代理', 'HTTP状态', '耗时(ms)', '响应摘要', '错误'],
      rows.map((l) => [
        fullTime(l.created_at), l.task_id, l.task_no ?? '', l.step, l.attempt,
        l.proxy || 'direct', l.http_status || '', l.latency_ms, l.payload, l.error,
      ]),
    )
    toast(`已导出 ${rows.length} 条解析日志`)
  } catch (e) {
    toast(errMsg(e), true)
  } finally {
    exporting.value = false
  }
}

load()
let searchTimer = 0
watch(search, () => {
  if (tab.value !== 'parser') return
  clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => { page.value = 1; load() }, 300)
})
watch([tab, action, step, onlyError], () => { page.value = 1; load() })
watch(page, load)
</script>

<template>
  <div class="content">
    <div class="page-head">
      <h1>日志</h1>
      <div v-if="tab === 'parser'" class="row">
        <button class="btn sm" :disabled="exporting" @click="exportParserLogs">{{ exporting ? '导出中…' : '导出 CSV' }}</button>
        <button class="btn sm" @click="load"><Icon name="refresh" :size="14" />刷新</button>
      </div>
    </div>
    <div class="fbar">
      <button class="fb" :class="{ on: tab === 'audit' }" @click="tab = 'audit'">管理员操作</button>
      <button class="fb" :class="{ on: tab === 'device' }" @click="tab = 'device'">设备事件</button>
      <button class="fb" :class="{ on: tab === 'parser' }" @click="tab = 'parser'">解析日志</button>
      <select v-if="tab === 'audit'" id="log-action" v-model="action" class="action-filter" aria-label="按操作筛选">
        <option value="">全部操作</option>
        <option v-for="(label, key) in actions" :key="key" :value="key">{{ label }}</option>
      </select>
      <template v-if="tab === 'parser'">
        <button class="fb" :class="{ on: onlyError }" @click="onlyError = !onlyError">仅看异常</button>
        <select id="log-step" v-model="step" class="step-filter" aria-label="按步骤筛选">
          <option value="">全部步骤</option>
          <option v-for="s in parserSteps" :key="s" :value="s">{{ s }}</option>
        </select>
        <label class="sbox">
          <Icon name="search" :size="13" />
          <input id="parser-log-search" v-model="search" placeholder="任务号、代理、响应或报错" aria-label="搜索解析日志" />
        </label>
      </template>
    </div>
    <div v-if="error" class="callout warn" style="margin-bottom: 12px">{{ error }}</div>

    <div v-if="tab === 'audit'" class="panel" style="overflow: hidden">
      <div class="scroll reflow">
        <table>
          <thead><tr><th>时间</th><th>操作</th><th>对象</th><th>内容</th><th>IP</th></tr></thead>
          <tbody>
            <tr v-for="l in audit?.items ?? []" :key="l.id">
              <td class="mono">{{ fullTime(l.created_at) }}</td>
              <td data-l="操作"><span class="act">{{ actions[l.action] ?? l.action }}</span></td>
              <td data-l="对象" class="mono">{{ target(l) }}</td>
              <td data-l="内容" class="detail">{{ summary(l) }}</td>
              <td data-l="IP" class="mono muted">{{ l.ip }}</td>
            </tr>
            <tr v-if="audit && !audit.items.length"><td colspan="5"><div class="empty"><Icon name="log" :size="36" />暂无记录</div></td></tr>
          </tbody>
        </table>
      </div>
      <Pager v-if="audit" v-model:page="page" :size="SIZE" :total="audit.total" />
    </div>

    <div v-else-if="tab === 'device'" class="panel" style="overflow: hidden">
      <div class="scroll reflow">
        <table>
          <thead><tr><th>时间</th><th>设备</th><th>事件</th><th>详情</th></tr></thead>
          <tbody>
            <tr v-for="e in events?.items ?? []" :key="e.id">
              <td class="mono">{{ fullTime(e.created_at) }}</td>
              <td data-l="设备" class="ink">{{ e.device_name || '已删除设备' }}</td>
              <td data-l="事件"><span class="evt" :class="eventTypes[e.type]?.tone">{{ eventTypes[e.type]?.label ?? e.type }}</span></td>
              <td data-l="详情" class="detail">{{ eventDetail(e) }}</td>
            </tr>
            <tr v-if="events && !events.items.length"><td colspan="4"><div class="empty"><Icon name="phone" :size="36" />暂无设备事件</div></td></tr>
          </tbody>
        </table>
      </div>
      <Pager v-if="events" v-model:page="page" :size="SIZE" :total="events.total" />
    </div>

    <div v-else class="panel" style="overflow: hidden">
      <div class="scroll reflow">
        <table>
          <thead><tr><th>时间</th><th>任务号</th><th>步骤</th><th>HTTP</th><th>耗时</th><th>代理</th><th>响应 / 错误</th></tr></thead>
          <tbody>
            <tr v-for="l in parserLogs?.items ?? []" :key="l.id">
              <td class="mono">{{ fullTime(l.created_at) }}</td>
              <td data-l="任务号" class="mono">{{ l.task_no || `#${l.task_id}` }}</td>
              <td data-l="步骤" class="mono">
                <span class="act">{{ l.step }}<template v-if="l.attempt > 1 || l.step === 'YDtwf'"> #{{ l.attempt }}</template></span>
              </td>
              <td data-l="HTTP">
                <span v-if="l.http_status" class="evt" :class="l.http_status >= 400 ? 'bad' : 'ok'">{{ l.http_status }}</span>
                <span v-else class="muted">—</span>
              </td>
              <td data-l="耗时" class="mono">{{ l.latency_ms }} ms</td>
              <td data-l="代理" class="mono muted">{{ l.proxy || 'direct' }}</td>
              <td data-l="详情" class="detail mono">
                <span v-if="l.error" class="err-txt">{{ l.error }}</span>
                <span v-else>{{ l.payload || '—' }}</span>
              </td>
            </tr>
            <tr v-if="parserLogs && !parserLogs.items.length"><td colspan="7"><div class="empty"><Icon name="log" :size="36" />暂无解析执行日志</div></td></tr>
          </tbody>
        </table>
      </div>
      <Pager v-if="parserLogs" v-model:page="page" :size="SIZE" :total="parserLogs.total" />
    </div>
  </div>
</template>

<style scoped>
.action-filter { margin-left: auto; height: 32px; padding: 4px 10px; font-size: 12px; }
.step-filter { height: 32px; padding: 4px 10px; font-size: 12px; }
.act { display: inline-flex; font-size: 12px; font-weight: 600; padding: 2px 8px; border-radius: 4px; background: var(--soft); color: var(--pri); }
.evt { display: inline-flex; font-size: 12px; font-weight: 600; padding: 2px 8px; border-radius: 4px; background: var(--dim-bg); color: var(--dim); }
.evt.ok { background: var(--ok-bg); color: var(--ok); }
.evt.bad { background: var(--bad-bg); color: var(--bad); }
.evt.warn { background: var(--warn-bg); color: var(--warn); }
.detail { white-space: normal; color: var(--sec); min-width: 220px; overflow-wrap: anywhere; }
.err-txt { color: var(--bad); }
@media (max-width: 640px) { .action-filter, .step-filter { margin-left: 0; width: 100%; } .detail { min-width: 0; } }
</style>
