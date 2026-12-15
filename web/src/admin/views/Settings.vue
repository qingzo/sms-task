<script setup lang="ts">
import { computed, ref } from 'vue'
import { adminApi, errMsg } from '@/shared/api'
import { toast } from '@/shared/feedback'
import type { Device, Settings, Sim } from '@/shared/types'

type Key = keyof Settings
interface Item { key: Key; label: string; unit: string; min: number; max: number; hint: string }

const groups: { title: string; items: Item[] }[] = [
  {
    title: '任务规则',
    items: [
      { key: 'task_expire_minutes', label: '任务有效期', unit: '分钟', min: 1, max: 1440, hint: '排队超过这个时间仍没有设备接单，任务过期并退回次数' },
      { key: 'ack_timeout_seconds', label: '接单确认超时', unit: '秒', min: 5, max: 600, hint: '派发后设备在这个时间内没有确认，任务改派给其他卡' },
      { key: 'max_retry', label: '失败重试次数', unit: '次', min: 0, max: 10, hint: '发送失败后自动换卡重试，用完后才算最终失败' },
    ],
  },
  {
    title: 'SIM 卡默认限额',
    items: [
      { key: 'sim_daily_limit', label: '每日上限', unit: '次 / 天', min: 1, max: 10000, hint: '所有 SIM 卡默认使用，保存后立即生效；在「设备」里单独设置过的卡除外' },
      { key: 'sim_total_limit', label: '总上限', unit: '次', min: 0, max: 1000000, hint: '0 表示不限；卡累计用满后不再派发。单独设置过的卡除外' },
      { key: 'send_interval_seconds', label: '发送间隔', unit: '秒', min: 0, max: 3600, hint: '同一张卡两次发送之间至少间隔这么久' },
    ],
  },
  {
    title: '异常处理',
    items: [
      { key: 'fuse_threshold', label: '熔断阈值', unit: '次连续失败', min: 0, max: 100, hint: '一张卡连续失败达到次数后暂停使用，0 表示不熔断' },
      { key: 'fuse_duration_minutes', label: '熔断时长', unit: '分钟', min: 1, max: 1440, hint: '暂停结束后自动恢复，也可以在「设备」中手动解除' },
      { key: 'heartbeat_timeout_seconds', label: '心跳超时', unit: '秒', min: 30, max: 3600, hint: '设备超过这个时间没有心跳就判定离线，未确认的任务改派' },
    ],
  },
]
const all = groups.flatMap((g) => g.items)

const saved = ref<Settings | null>(null)
const form = ref<Record<Key, number | ''>>({} as Record<Key, number | ''>)
const loadError = ref('')
const busy = ref(false)

// How many cards follow the default limits and how many have their own.
const sims = ref<Sim[] | null>(null)
const simNote = computed(() => {
  if (!sims.value?.length) return ''
  const own = sims.value.filter((s) => s.daily_custom || s.total_custom).length
  const follow = sims.value.length - own
  return own ? `${follow} 张卡跟随默认，${own} 张单独设置` : `全部 ${follow} 张卡跟随默认`
})

async function load() {
  try {
    const [s, devices] = await Promise.all([
      adminApi.get<Settings>('/settings'),
      adminApi.get<Device[]>('/devices').catch(() => null),
    ])
    saved.value = s
    form.value = { ...s }
    sims.value = devices?.flatMap((d) => d.sims) ?? null
    loadError.value = ''
  } catch (e) {
    loadError.value = errMsg(e)
  }
}
load()

function invalid(it: Item): string {
  const v = form.value[it.key]
  if (v === '' || !Number.isInteger(v)) return '请输入整数'
  if (v < it.min || v > it.max) return `需在 ${it.min} 到 ${it.max} 之间`
  return ''
}
const changed = computed(() => all.filter((it) => saved.value && form.value[it.key] !== saved.value[it.key]))
const hasError = computed(() => all.some((it) => invalid(it)))

async function save() {
  if (hasError.value || !changed.value.length) return
  busy.value = true
  try {
    const body = Object.fromEntries(changed.value.map((it) => [it.key, form.value[it.key]]))
    const s = await adminApi.put<Settings>('/settings', body)
    saved.value = s
    form.value = { ...s }
    const simChanged = changed.value.some((it) => it.key === 'sim_daily_limit' || it.key === 'sim_total_limit')
    toast(simChanged ? '设置已保存，跟随默认的 SIM 卡已同步' : '设置已保存，立即生效')
  } catch (e) {
    toast(errMsg(e), true)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="content">
    <div class="page-head">
      <h1>系统设置</h1>
      <div class="row">
        <small v-if="changed.length">{{ changed.length }} 项未保存</small>
        <button class="btn sm" :disabled="!changed.length" @click="form = { ...saved! }">撤销</button>
        <button class="btn primary sm" :disabled="busy || hasError || !changed.length" @click="save">{{ busy ? '保存中…' : '保存' }}</button>
      </div>
    </div>
    <div v-if="loadError" class="callout warn">{{ loadError }}</div>
    <div v-else-if="saved" class="set-grid">
      <section v-for="g in groups" :key="g.title" class="panel set">
        <div class="gh">
          <h2>{{ g.title }}</h2>
          <RouterLink v-if="g.title === 'SIM 卡默认限额' && simNote" to="/devices" class="note">{{ simNote }}</RouterLink>
        </div>
        <label v-for="it in g.items" :key="it.key" class="sg" :class="{ dirty: form[it.key] !== saved[it.key] }">
          <span class="lbl">{{ it.label }}</span>
          <span class="inline-unit">
            <input :id="`set-${it.key}`" v-model.number="form[it.key]" type="number" :min="it.min" :max="it.max" :aria-invalid="!!invalid(it)" />
            <span>{{ it.unit }}</span>
          </span>
          <span v-if="invalid(it)" class="err">{{ invalid(it) }}</span>
          <span v-else class="hint">{{ it.hint }}</span>
        </label>
      </section>
    </div>
  </div>
</template>

<style scoped>
.set-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 12px; align-items: start; }
.set { padding: 16px 18px 4px; }
.gh { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; flex-wrap: wrap; margin-bottom: 12px; }
.note { font-size: 11px; color: var(--muted); }
.note:hover { color: var(--pri); }
.sg { display: grid; gap: 4px; margin-bottom: 14px; }
.lbl { font-size: 13px; font-weight: 600; color: var(--ink); }
.sg.dirty .lbl::after { content: ' ·'; color: var(--pri); }
.sg input { max-width: 110px; text-align: center; padding: 6px 8px; }
.sg input[aria-invalid="true"] { border-color: var(--bad); }
.hint { font-size: 11px; color: var(--muted); line-height: 1.5; }
.err { font-size: 11px; color: var(--bad); }
@media (max-width: 960px) { .set-grid { grid-template-columns: 1fr 1fr; } }
@media (max-width: 640px) { .set-grid { grid-template-columns: 1fr; } }
</style>
