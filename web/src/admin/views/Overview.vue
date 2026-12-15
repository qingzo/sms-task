<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef } from 'vue'
import { useRouter } from 'vue-router'
import {
  BarController, BarElement, CategoryScale, Chart, Filler, LinearScale, LineController, LineElement, PointElement, Tooltip,
} from 'chart.js'
import Icon from '@/shared/components/Icon.vue'
import TaskTable from '../TaskTable.vue'
import TaskDrawer from '../TaskDrawer.vue'
import { adminApi, errMsg } from '@/shared/api'
import { usePolling } from '@/shared/polling'
import type { Dashboard, PageResult, Task } from '@/shared/types'

Chart.register(LineController, LineElement, PointElement, BarController, BarElement, CategoryScale, LinearScale, Filler, Tooltip)

const router = useRouter()
const dash = ref<Dashboard | null>(null)
const recent = ref<Task[]>([])
const error = ref('')
const openId = ref<number | null>(null)

const trendEl = ref<HTMLCanvasElement>()
const failEl = ref<HTMLCanvasElement>()
const trend = shallowRef<Chart>()
const fail = shallowRef<Chart>()

const today = new Date().toLocaleDateString('zh-CN', { month: 'long', day: 'numeric', weekday: 'short' })

const tiles = computed(() => {
  const s = dash.value?.stats
  if (!s) return []
  return [
    { label: '今日任务', value: String(s.today_tasks), icon: 'send', tone: '' },
    { label: '今日成功率', value: s.today_tasks ? `${s.success_rate.toFixed(1)}%` : '—', icon: 'check', tone: 'g' },
    { label: '在线设备', value: `${s.online_devices}`, sub: `/${s.total_devices}`, icon: 'phone', tone: s.total_devices && !s.online_devices ? 'r' : '' },
    { label: '可用 SIM', value: `${s.available_sims}`, sub: `/${s.total_sims}`, icon: 'sim', tone: '' },
    { label: '排队中', value: String(s.queued_tasks), icon: 'clock', tone: s.queued_tasks > 0 ? 'o' : '' },
  ]
})

function tokens() {
  const cs = getComputedStyle(document.documentElement)
  const v = (n: string) => cs.getPropertyValue(n).trim()
  return { pri: v('--pri'), text: v('--muted'), grid: v('--line'), bar: v('--line'), soft: v('--pri3') }
}

const tooltip = {
  backgroundColor: 'rgba(15,23,42,.9)', titleColor: '#fff', bodyColor: '#CBD5E1',
  cornerRadius: 6, padding: 8, displayColors: false,
}

function drawCharts(d: Dashboard) {
  const c = tokens()
  const hourly = d.hourly.map((h) => h.count)
  const labels = d.hourly.map((h) => `${String(h.hour).padStart(2, '0')}:00`)
  if (trend.value) {
    trend.value.data.datasets[0].data = hourly
    trend.value.update('none')
  } else if (trendEl.value) {
    trend.value = new Chart(trendEl.value, {
      type: 'line',
      data: { labels, datasets: [{ data: hourly, borderColor: c.pri, backgroundColor: c.soft, fill: true, tension: 0.35, borderWidth: 2, pointRadius: 0, pointHoverRadius: 4, pointHoverBackgroundColor: c.pri }] },
      options: {
        responsive: true, maintainAspectRatio: false, interaction: { mode: 'index', intersect: false },
        plugins: { legend: { display: false }, tooltip: { ...tooltip, callbacks: { label: (x) => `${x.parsed.y} 条` } } },
        scales: {
          x: { grid: { display: false }, ticks: { color: c.text, font: { size: 10 }, maxTicksLimit: 8 }, border: { display: false } },
          y: { grid: { color: c.grid }, ticks: { color: c.text, font: { size: 10 }, maxTicksLimit: 4, precision: 0 }, border: { display: false }, beginAtZero: true, suggestedMax: 4 },
        },
      },
    })
  }

  const reasons = d.fail_reasons.slice(0, 6)
  if (fail.value) {
    fail.value.data.labels = reasons.map((r) => r.reason)
    fail.value.data.datasets[0].data = reasons.map((r) => r.count)
    fail.value.update('none')
  } else if (failEl.value) {
    fail.value = new Chart(failEl.value, {
      type: 'bar',
      data: { labels: reasons.map((r) => r.reason), datasets: [{ data: reasons.map((r) => r.count), backgroundColor: c.bar, hoverBackgroundColor: c.pri, borderRadius: 4, borderSkipped: false, barThickness: 16 }] },
      options: {
        indexAxis: 'y', responsive: true, maintainAspectRatio: false,
        plugins: { legend: { display: false }, tooltip: { ...tooltip, callbacks: { label: (x) => `${x.parsed.x} 次` } } },
        scales: {
          x: { grid: { color: c.grid }, ticks: { color: c.text, font: { size: 10 }, maxTicksLimit: 4, precision: 0 }, border: { display: false }, beginAtZero: true },
          y: { grid: { display: false }, ticks: { color: c.text, font: { size: 11 } }, border: { display: false } },
        },
      },
    })
  }
}

async function load() {
  try {
    const [d, t] = await Promise.all([
      adminApi.get<Dashboard>('/dashboard'),
      adminApi.get<PageResult<Task>>('/tasks', { page: 1, size: 6 }),
    ])
    dash.value = d
    recent.value = t.items
    error.value = ''
    await nextTick()
    drawCharts(d)
  } catch (e) {
    error.value = errMsg(e)
  }
}
usePolling(load, 10000)

// Chart colours come from CSS tokens, so rebuild them when the OS theme flips.
const mq = window.matchMedia('(prefers-color-scheme: dark)')
const onScheme = () => {
  trend.value?.destroy(); fail.value?.destroy()
  trend.value = undefined; fail.value = undefined
  if (dash.value) drawCharts(dash.value)
}
mq.addEventListener('change', onScheme)
onBeforeUnmount(() => {
  mq.removeEventListener('change', onScheme)
  trend.value?.destroy(); fail.value?.destroy()
})
</script>

<template>
  <div class="content">
    <div class="page-head">
      <h1>概览</h1>
      <small>{{ today }} · 每 10 秒自动刷新</small>
    </div>

    <div v-if="error" class="callout warn" style="margin-bottom: 14px">{{ error }}</div>

    <div class="stats">
      <template v-if="dash">
        <div v-for="t in tiles" :key="t.label" class="panel st">
          <div class="st-ic" :class="t.tone"><Icon :name="t.icon" :size="18" /></div>
          <div><small>{{ t.label }}</small><div class="num big">{{ t.value }}<span v-if="t.sub" class="sub">{{ t.sub }}</span></div></div>
        </div>
      </template>
      <template v-else>
        <div v-for="i in 5" :key="i" class="panel st"><div class="skeleton" style="height: 36px; width: 100%" /></div>
      </template>
    </div>

    <div class="charts">
      <div class="panel cbox">
        <div class="between"><h2>今日每小时提交量</h2><small>按提交时间</small></div>
        <div class="cwrap"><canvas ref="trendEl" aria-label="今日每小时提交量折线图" role="img" /></div>
      </div>
      <div class="panel cbox">
        <div class="between"><h2>今日失败原因</h2><small>按设备回报</small></div>
        <div class="cwrap">
          <canvas v-show="dash?.fail_reasons.length" ref="failEl" aria-label="失败原因条形图" role="img" />
          <div v-if="dash && !dash.fail_reasons.length" class="empty"><Icon name="check" :size="28" />今天还没有失败的任务</div>
        </div>
      </div>
    </div>

    <div class="panel" style="overflow: hidden">
      <div class="panel-head between">
        <h2>最新任务</h2>
        <button class="btn sm" @click="router.push('/tasks')">全部任务</button>
      </div>
      <TaskTable :tasks="recent" :loading="!dash" compact @open="openId = $event" />
    </div>

    <TaskDrawer :task-id="openId" @close="openId = null" @changed="load" />
  </div>
</template>

<style scoped>
.stats { display: grid; grid-template-columns: repeat(5, 1fr); gap: 10px; margin-bottom: 12px; }
.st { padding: 14px 16px; display: flex; align-items: center; gap: 12px; }
.st-ic { width: 36px; height: 36px; border-radius: 10px; display: grid; place-items: center; background: var(--soft); color: var(--pri); flex-shrink: 0; }
.st-ic.g { background: var(--ok-bg); color: var(--ok); }
.st-ic.o { background: var(--warn-bg); color: var(--warn); }
.st-ic.r { background: var(--bad-bg); color: var(--bad); }
.big { font-size: 20px; font-weight: 600; line-height: 1.15; color: var(--ink); letter-spacing: -.4px; }
.sub { font-size: 13px; color: var(--muted); }
.charts { display: grid; grid-template-columns: 1.6fr 1fr; gap: 10px; margin-bottom: 12px; }
.cbox { padding: 14px 16px; }
.cbox h2 { font-size: 13px; }
.cwrap { position: relative; height: 170px; margin-top: 10px; }
.cwrap .empty { height: 100%; padding: 0; align-content: center; }
.cwrap .empty svg { color: var(--ok); }
.content { padding-left: 0; padding-right: 0; }
@media (max-width: 860px) {
  .stats { grid-template-columns: repeat(3, 1fr); gap: 8px; }
  .charts { grid-template-columns: 1fr; }
  .st { padding: 10px; gap: 8px; }
  .st-ic { width: 30px; height: 30px; }
  .big { font-size: 17px; }
}
@media (max-width: 520px) {
  .stats { grid-template-columns: repeat(2, 1fr); }
  .st-ic { display: none; }
}
</style>
