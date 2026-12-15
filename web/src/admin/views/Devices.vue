<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import Icon from '@/shared/components/Icon.vue'
import Modal from '@/shared/components/Modal.vue'
import StatusBadge from '@/shared/components/StatusBadge.vue'
import { adminApi, errMsg } from '@/shared/api'
import { copyText, simState, timeAgo } from '@/shared/format'
import { confirm, toast } from '@/shared/feedback'
import { usePolling } from '@/shared/polling'
import type { Device, Enrollment, Settings, Sim } from '@/shared/types'

const devices = ref<Device[] | null>(null)
const error = ref('')

async function load() {
  try {
    devices.value = await adminApi.get<Device[]>('/devices')
    error.value = ''
  } catch (e) {
    error.value = errMsg(e)
  }
}
usePolling(load, 10000)

// Phones waiting for approval poll every few seconds, so check often too.
const waiting = ref<Enrollment[]>([])
async function loadWaiting() {
  try {
    waiting.value = await adminApi.get<Enrollment[]>('/enrollments')
  } catch {
    /* the device list shows the error */
  }
}
usePolling(loadWaiting, 3000)

const onlineCount = computed(() => devices.value?.filter((d) => d.status === 'online').length ?? 0)
const simCount = computed(() => devices.value?.reduce((n, d) => n + d.sims.length, 0) ?? 0)

async function copy(text: string, what: string) {
  const ok = await copyText(text)
  toast(ok ? `${what}已复制` : '复制失败，请手动选择复制', !ok)
}

// The address the app connects to; behind nginx this is the same host as this page.
const serverURL = location.origin
const helpOpen = ref(false)

// ── approve a waiting phone ──
const ap = reactive({ item: null as Enrollment | null, name: '', busy: false, error: '' })
function openApprove(e: Enrollment) {
  Object.assign(ap, { item: e, name: `${(devices.value?.length ?? 0) + 1} 号机`, error: '' })
}
async function submitApprove() {
  ap.busy = true
  ap.error = ''
  try {
    await adminApi.post(`/enrollments/${ap.item!.id}/approve`, { name: ap.name.trim() })
    toast(`「${ap.name.trim() || ap.item!.model}」已接入，手机几秒内会自动连上`)
    ap.item = null
    loadWaiting()
    load()
  } catch (e) {
    ap.error = errMsg(e)
  } finally {
    ap.busy = false
  }
}
async function reject(e: Enrollment) {
  if (!(await confirm({ title: '拒绝接入', message: `拒绝配对码 ${e.pair_code}（${e.model || '未知型号'}）的接入申请？`, okText: '拒绝', danger: true }))) return
  try {
    await adminApi.post(`/enrollments/${e.id}/reject`)
    toast('已拒绝')
    ap.item = null
    loadWaiting()
  } catch (err) {
    toast(errMsg(err), true)
  }
}

async function removeDevice(d: Device) {
  const ok = await confirm({
    title: '删除设备',
    message: `删除「${d.name}」？手机会立即断开，不再接收任务，历史任务记录保留。这台手机再打开 APP 会作为新设备重新申请接入。`,
    okText: '删除',
    danger: true,
  })
  if (!ok) return
  try {
    await adminApi.del(`/devices/${d.id}`)
    toast('已删除')
    load()
  } catch (e) {
    toast(errMsg(e), true)
  }
}

// ── SIM actions ──
const defaults = ref<Settings | null>(null)
// Each limit either follows the default in 设置 or is set for this card only.
const lim = reactive({
  sim: null as Sim | null, dailyFollow: true, daily: 100, totalFollow: true, total: 0, busy: false, error: '',
})
async function openLimit(s: Sim) {
  Object.assign(lim, {
    sim: s, dailyFollow: !s.daily_custom, daily: s.daily_limit, totalFollow: !s.total_custom, total: s.total_limit, error: '',
  })
  defaults.value = await adminApi.get<Settings>('/settings').catch(() => defaults.value)
}
async function submitLimit() {
  const daily = Math.trunc(Number(lim.daily))
  const total = Math.trunc(Number(lim.total))
  if (!lim.dailyFollow && !(daily >= 1)) { lim.error = '每日上限至少为 1'; return }
  if (!lim.totalFollow && !(total >= 0)) { lim.error = '总上限不能为负数，0 表示不限'; return }
  lim.busy = true
  try {
    await adminApi.post(`/sims/${lim.sim!.id}/limit`, {
      daily_limit: lim.dailyFollow ? null : daily,
      total_limit: lim.totalFollow ? null : total,
    })
    toast('限额已更新')
    lim.sim = null
    load()
  } catch (e) {
    lim.error = errMsg(e)
  } finally {
    lim.busy = false
  }
}

function simLabel(s: Sim) {
  return s.phone_number || `卡${s.slot + 1}（号码未知）`
}

// ── SIM number (when the phone cannot read it) ──
const ph = reactive({ sim: null as Sim | null, phone: '', busy: false, error: '' })
function openPhone(s: Sim) {
  Object.assign(ph, { sim: s, phone: s.phone_number, error: '' })
}
async function submitPhone() {
  const phone = ph.phone.replace(/\s/g, '')
  if (phone && !/^\+?\d{5,20}$/.test(phone)) { ph.error = '号码只能包含数字，可以以 + 开头'; return }
  ph.busy = true
  try {
    await adminApi.post(`/sims/${ph.sim!.id}/phone`, { phone })
    toast(phone ? '号码已保存' : '号码已清除')
    ph.sim = null
    load()
  } catch (e) {
    ph.error = errMsg(e)
  } finally {
    ph.busy = false
  }
}

const host = location.hostname
const isLocal = ['localhost', '127.0.0.1'].includes(host)

async function toggleSim(s: Sim) {
  const disabling = s.status !== 'disabled'
  if (disabling && !(await confirm({ title: '停用 SIM 卡', message: `停用 ${simLabel(s)} 后不再给它派发任务。`, okText: '停用', danger: true }))) return
  try {
    await adminApi.post(`/sims/${s.id}/toggle`)
    toast(disabling ? '已停用' : '已启用')
    load()
  } catch (e) {
    toast(errMsg(e), true)
  }
}

async function unfuse(s: Sim) {
  try {
    await adminApi.post(`/sims/${s.id}/unfuse`)
    toast('已恢复，可以继续派发')
    load()
  } catch (e) {
    toast(errMsg(e), true)
  }
}

function pct(n: number, max: number) {
  return max > 0 ? Math.min(100, (n / max) * 100) : 0
}
function barTone(n: number, max: number) {
  const p = pct(n, max)
  return p >= 100 ? 'full' : p >= 80 ? 'hot' : ''
}
</script>

<template>
  <div class="content">
    <div class="page-head">
      <div>
        <h1>设备管理</h1>
        <small v-if="devices">在线 {{ onlineCount }} / {{ devices.length }} 台 · {{ simCount }} 张 SIM 卡</small>
      </div>
      <button class="btn sm" @click="helpOpen = true"><Icon name="plus" :size="14" />添加设备</button>
    </div>
    <div v-if="error" class="callout warn" style="margin-bottom: 12px">{{ error }}</div>

    <!-- phones waiting for approval -->
    <section v-if="waiting.length" class="pending panel">
      <div class="panel-head between"><h2>待接入 <span class="count">{{ waiting.length }}</span></h2><small>核对手机屏幕上的配对码后点「接入」</small></div>
      <div v-for="e in waiting" :key="e.id" class="pend-row">
        <span class="dot-wait" />
        <span class="mono paircode">{{ e.pair_code }}</span>
        <span class="ink pname">{{ e.model || '未知型号' }}</span>
        <small class="mono">{{ e.ip }}</small>
        <small class="grow">{{ timeAgo(e.created_at) }}申请</small>
        <button class="link danger" @click="reject(e)">拒绝</button>
        <button class="btn primary sm" @click="openApprove(e)">接入</button>
      </div>
    </section>

    <div v-if="!devices" class="dev-grid">
      <div v-for="i in 3" :key="i" class="panel dev-card"><div class="skeleton" style="height: 110px" /></div>
    </div>
    <div v-else-if="!devices.length" class="panel empty big-empty">
      <Icon name="phone" :size="40" />
      <span>还没有设备接入</span>
      <small>在手机上打开 APP 并授予权限，手机会自动申请接入，出现在本页「待接入」中</small>
      <button class="btn sm" @click="helpOpen = true">查看接入说明</button>
    </div>
    <div v-else class="dev-grid">
      <article v-for="d in devices" :key="d.id" class="panel dev-card" :class="{ off: d.status !== 'online' }">
        <header class="between">
          <div class="row"><span :class="d.status === 'online' ? 'dot-on' : 'dot-off'" /><h3>{{ d.name }}</h3></div>
          <div class="row" style="gap: 10px">
            <small class="mono">{{ d.ip || '—' }}</small>
            <button class="link danger del" :title="`删除 ${d.name}`" @click="removeDevice(d)">删除</button>
          </div>
        </header>
        <div class="meta">
          <span>{{ d.status === 'online' ? '在线' : '离线' }} · 心跳 {{ timeAgo(d.last_heartbeat_at) }}</span>
          <span>{{ [d.meta?.model, d.app_version && `APP ${d.app_version}`].filter(Boolean).join(' · ') }}</span>
        </div>
        <div v-for="s in d.sims" :key="s.id" class="sim" :class="{ dis: s.status === 'disabled' }">
          <div class="between">
            <div class="row" style="gap: 6px; min-width: 0">
              <span class="slot">卡{{ s.slot + 1 }}</span>
              <button class="phone" :class="{ unknown: !s.phone_number }" :title="s.phone_number ? '修改号码' : '这张卡读不到本机号码，点击手动填写'" @click="openPhone(s)">
                {{ s.phone_number || '号码未知' }}<Icon name="edit" :size="11" />
              </button>
              <span v-if="s.carrier" class="carrier">{{ s.carrier.replace('中国', '') }}</span>
              <span v-if="s.daily_custom || s.total_custom" class="custom" title="这张卡单独设置了限额，不跟随默认值">单独限额</span>
              <StatusBadge v-if="simState(s)" v-bind="simState(s)!" xs />
            </div>
            <div class="row sim-actions">
              <button v-if="s.status === 'fused'" class="link" @click="unfuse(s)">解除熔断</button>
              <button class="link" @click="openLimit(s)">限额</button>
              <button class="link" :class="{ danger: s.status !== 'disabled' }" @click="toggleSim(s)">{{ s.status === 'disabled' ? '启用' : '停用' }}</button>
            </div>
          </div>
          <div class="usage">
            <span class="lbl">今日</span>
            <div class="bar"><div class="fill" :class="barTone(s.sent_today, s.daily_limit)" :style="{ width: pct(s.sent_today, s.daily_limit) + '%' }" /></div>
            <span class="num">{{ s.sent_today }}/{{ s.daily_limit }}</span>
            <span class="lbl">累计</span>
            <div class="bar"><div v-if="s.total_limit" class="fill" :class="barTone(s.total_sent, s.total_limit)" :style="{ width: pct(s.total_sent, s.total_limit) + '%' }" /></div>
            <span class="num">{{ s.total_sent }}/{{ s.total_limit || '不限' }}</span>
          </div>
          <small v-if="s.status === 'fused' && s.cool_until" class="fuse-note">连续失败 {{ s.fail_streak }} 次，{{ new Date(s.cool_until).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' }) }} 自动恢复</small>
        </div>
        <div v-if="!d.sims.length" class="nosim">APP 还没有上报 SIM 卡</div>
      </article>
    </div>

    <!-- how to add a phone -->
    <Modal :open="helpOpen" title="添加设备" :width="440" @close="helpOpen = false">
      <div class="form">
        <ol class="steps">
          <li>在手机上安装并打开 APP，按提示授予权限。</li>
          <li>手机屏幕上会显示一个 4 位配对码，同时出现在本页「待接入」中。</li>
          <li>核对配对码，点「接入」。手机几秒内自动连上，SIM 卡由 APP 自动上报。</li>
        </ol>
        <div class="kv"><span>APP 连接的服务器地址</span><span class="row" style="gap: 8px"><span class="mono">{{ serverURL }}</span><button class="link" @click="copy(serverURL, '地址')">复制</button></span></div>
        <p v-if="isLocal" class="callout warn" style="font-size: 12px">手机访问不了 {{ host }}，APP 里的地址要用电脑的局域网 IP（用 ipconfig 查看），并让手机和电脑连同一个 Wi-Fi。</p>
      </div>
      <template #footer><button class="btn primary" @click="helpOpen = false">知道了</button></template>
    </Modal>

    <!-- approve -->
    <Modal :open="!!ap.item" title="接入设备" :width="400" @close="ap.item = null">
      <form v-if="ap.item" class="form" @submit.prevent="submitApprove">
        <div class="pair-box">
          <small>配对码</small>
          <span class="mono">{{ ap.item.pair_code }}</span>
          <small>{{ ap.item.model || '未知型号' }} · {{ ap.item.ip }}</small>
        </div>
        <p class="muted" style="font-size: 12px">请确认和手机屏幕上显示的配对码一致。</p>
        <label class="field">设备名称<input id="approve-name" v-model="ap.name" maxlength="32" placeholder="例如：3 号机" /></label>
        <p v-if="ap.error" class="field-err" role="alert">{{ ap.error }}</p>
      </form>
      <template #footer>
        <button class="btn" @click="ap.item = null">取消</button>
        <button class="btn primary" :disabled="ap.busy" @click="submitApprove">接入</button>
      </template>
    </Modal>

    <!-- SIM number -->
    <Modal :open="!!ph.sim" title="SIM 卡号码" :width="380" @close="ph.sim = null">
      <form v-if="ph.sim" class="form" @submit.prevent="submitPhone">
        <label class="field">卡{{ ph.sim.slot + 1 }} 的号码
          <input id="sim-phone" v-model="ph.phone" inputmode="tel" placeholder="例如 13800138000" autocomplete="off" />
          <span class="hint">有些 SIM 卡读不到本机号码，可以在这里手动填写，运营商按号段自动识别。留空表示清除。</span>
        </label>
        <p v-if="ph.error" class="field-err" role="alert">{{ ph.error }}</p>
      </form>
      <template #footer>
        <button class="btn" @click="ph.sim = null">取消</button>
        <button class="btn primary" :disabled="ph.busy" @click="submitPhone">保存</button>
      </template>
    </Modal>

    <!-- SIM limits -->
    <Modal :open="!!lim.sim" title="SIM 卡限额" :width="400" @close="lim.sim = null">
      <form v-if="lim.sim" class="form" @submit.prevent="submitLimit">
        <div class="callout between">
          <span class="mono ink">{{ simLabel(lim.sim) }}</span>
          <small>今日 {{ lim.sim.sent_today }} · 累计 {{ lim.sim.total_sent }}</small>
        </div>
        <div class="field">每日上限
          <div class="mode">
            <label><input id="lim-daily-follow" v-model="lim.dailyFollow" type="radio" :value="true" />跟随默认（{{ defaults?.sim_daily_limit ?? '…' }} 次）</label>
            <label><input id="lim-daily-own" v-model="lim.dailyFollow" type="radio" :value="false" />单独设置</label>
          </div>
          <span v-if="!lim.dailyFollow" class="inline-unit"><input id="lim-daily" v-model.number="lim.daily" type="number" min="1" /><span>次 / 天</span></span>
          <span class="hint">当天发够后不再派发，次日零点清零</span>
        </div>
        <div class="field">总上限
          <div class="mode">
            <label><input id="lim-total-follow" v-model="lim.totalFollow" type="radio" :value="true" />跟随默认（{{ defaults ? (defaults.sim_total_limit ? `${defaults.sim_total_limit} 次` : '不限') : '…' }}）</label>
            <label><input id="lim-total-own" v-model="lim.totalFollow" type="radio" :value="false" />单独设置</label>
          </div>
          <span v-if="!lim.totalFollow" class="inline-unit"><input id="lim-total" v-model.number="lim.total" type="number" min="0" /><span>次</span></span>
          <span class="hint">累计发够后这张卡不再使用，0 表示不限</span>
        </div>
        <p class="muted" style="font-size: 12px">跟随默认的卡会随「设置」里的默认值一起变化。</p>
        <p v-if="lim.error" class="field-err" role="alert">{{ lim.error }}</p>
      </form>
      <template #footer>
        <button class="btn" @click="lim.sim = null">取消</button>
        <button class="btn primary" :disabled="lim.busy" @click="submitLimit">保存</button>
      </template>
    </Modal>
  </div>
</template>

<style scoped>
.pending { margin-bottom: 12px; overflow: hidden; }
.pend-row { display: flex; align-items: center; gap: 10px; padding: 10px 18px; border-top: 1px solid var(--line); font-size: 13px; flex-wrap: wrap; }
.pname { font-weight: 600; }
.pend-row small { white-space: nowrap; }
.paircode { font-size: 15px; font-weight: 600; color: var(--ink); letter-spacing: .12em; background: var(--pri4); padding: 2px 8px; border-radius: 5px; }
.count { font-size: 11px; font-weight: 600; color: #fff; background: var(--pri); border-radius: 9px; padding: 1px 7px; margin-left: 4px; vertical-align: 2px; }
.steps { margin: 0; padding-left: 18px; display: grid; gap: 6px; font-size: 13px; color: var(--sec); }
.pair-box { display: grid; justify-items: center; gap: 4px; background: var(--pri4); border: 1px dashed var(--pri); border-radius: 10px; padding: 14px 16px; }
.pair-box .mono { font-size: 30px; font-weight: 600; color: var(--ink); letter-spacing: .3em; padding-left: .3em; }
.dev-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap: 10px; }
.dev-card { padding: 14px 16px 6px; }
.dev-card.off { opacity: .75; }
.dev-card h3 { font-size: 14px; }
.del { font-size: 12px; }
.meta { display: flex; justify-content: space-between; font-size: 11px; color: var(--muted); margin: 2px 0 8px; }
.sim { padding: 9px 0; border-top: 1px solid var(--line); display: grid; gap: 6px; }
.sim.dis { opacity: .55; }
.slot { font-size: 10px; font-weight: 600; color: var(--muted); border: 1px solid var(--line); border-radius: 4px; padding: 0 4px; }
.phone { color: var(--ink); font: 500 13px var(--m); gap: 4px; border-radius: 4px; padding: 0 2px; }
.phone svg { opacity: 0; color: var(--muted); }
.phone:hover svg, .phone.unknown svg { opacity: 1; }
.phone.unknown { color: var(--warn); font-family: var(--f); font-size: 12px; }
.carrier { font-size: 10px; font-weight: 600; padding: 1px 6px; border-radius: 3px; background: var(--dim-bg); color: var(--dim); }
.custom { font-size: 10px; font-weight: 600; padding: 1px 6px; border-radius: 3px; background: var(--soft); color: var(--pri); white-space: nowrap; }
.mode { display: flex; gap: 16px; flex-wrap: wrap; font-weight: 400; }
.mode label { display: inline-flex; align-items: center; gap: 6px; cursor: pointer; }
.mode input { width: auto; margin: 0; accent-color: var(--pri); }
.sim-actions { gap: 10px; flex-shrink: 0; }
.usage { display: grid; grid-template-columns: auto 1fr auto auto 1fr auto; align-items: center; gap: 6px; font-size: 11px; color: var(--muted); }
.usage .num { color: var(--sec); font-size: 11px; min-width: 44px; }
.lbl { font-size: 11px; }
.bar { height: 4px; background: var(--line); border-radius: 2px; overflow: hidden; }
.fill { height: 100%; background: var(--pri); border-radius: 2px; }
.fill.hot { background: var(--warn); }
.fill.full { background: var(--bad); }
.fuse-note { color: var(--bad); }
.nosim { font-size: 12px; color: var(--muted); padding: 14px 0; border-top: 1px solid var(--line); text-align: center; }
.big-empty { padding: 56px 16px; }
.big-empty span { color: var(--ink); font-weight: 600; font-size: 14px; }
.field-err { color: var(--bad); font-size: 13px; background: var(--bad-bg); padding: 8px 12px; border-radius: 7px; }
@media (max-width: 520px) {
  .dev-grid { grid-template-columns: 1fr; }
  .usage { grid-template-columns: auto 1fr auto; }
}
</style>
