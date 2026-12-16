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
      { key: 'verify_timeout_seconds', label: '验证等待超时', unit: '秒', min: 30, max: 1800, hint: '短信发出后等待 Google 确认到达的最长时间，超时未确认则判失败并退回次数' },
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

// Parser proxy pool (stored in settings table as parser_proxies).
interface ProxyTestItem {
  proxy: string
  masked: string
  ok: boolean
  status_code?: number
  latency_ms: number
  error?: string
}

const savedProxies = ref<string[]>([])
const proxyText = ref('')
const proxyBusy = ref(false)
const proxyTesting = ref(false)
const proxyTestResults = ref<ProxyTestItem[] | null>(null)

const proxyLines = computed(() =>
  proxyText.value
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean),
)
const proxyMode = computed(() => {
  const n = savedProxies.value.length
  if (n === 0) return { label: '直连（未配置代理）', tone: 'dim' }
  if (n === 1) return { label: '单代理', tone: 'doing' }
  return { label: `代理池 · ${n} 个（轮询）`, tone: 'ok' }
})
const proxyError = computed(() => {
  if (proxyLines.value.length > 200) return '最多配置 200 条代理'
  for (let i = 0; i < proxyLines.value.length; i++) {
    const raw = proxyLines.value[i]
    try {
      const u = new URL(raw)
      if (!['http:', 'https:', 'socks5:', 'socks5h:'].includes(u.protocol)) {
        return `第 ${i + 1} 行协议不支持，仅支持 http / https / socks5 / socks5h`
      }
      // WHATWG URL strips default ports (:80 / :443), so also check raw authority.
      const authority = raw.slice(u.protocol.length + 2).split(/[/?#]/, 1)[0]
      const hostPort = authority.includes('@') ? authority.slice(authority.lastIndexOf('@') + 1) : authority
      const hasPort = !!u.port || /:\d+$/.test(hostPort)
      if (!u.hostname || !hasPort) {
        return `第 ${i + 1} 行必须包含主机和端口`
      }
    } catch {
      return `第 ${i + 1} 行代理格式不正确`
    }
  }
  return ''
})
const proxyDirty = computed(() => {
  if (proxyLines.value.length !== savedProxies.value.length) return true
  return proxyLines.value.some((v, i) => v !== savedProxies.value[i])
})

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
    const [s, devices, p] = await Promise.all([
      adminApi.get<Settings>('/settings'),
      adminApi.get<Device[]>('/devices').catch(() => null),
      adminApi.get<{ proxies: string[] }>('/parser-proxies').catch(() => ({ proxies: [] })),
    ])
    saved.value = s
    form.value = { ...s }
    sims.value = devices?.flatMap((d) => d.sims) ?? null
    savedProxies.value = p.proxies ?? []
    proxyText.value = savedProxies.value.join('\n')
    loadError.value = ''
  } catch (e) {
    loadError.value = errMsg(e)
  }
}
load()

async function saveProxies() {
  if (proxyError.value || !proxyDirty.value) return
  proxyBusy.value = true
  try {
    const r = await adminApi.put<{ proxies: string[] }>('/parser-proxies', { proxies: proxyLines.value })
    savedProxies.value = r.proxies ?? []
    proxyText.value = savedProxies.value.join('\n')
    toast(savedProxies.value.length ? `代理已保存（${savedProxies.value.length} 条），立即生效` : '已切换为服务器直连')
  } catch (e) {
    toast(errMsg(e), true)
  } finally {
    proxyBusy.value = false
  }
}

const proxyOkCount = computed(() => proxyTestResults.value?.filter((r) => r.ok).length ?? 0)
const proxyFailItems = computed(() => proxyTestResults.value?.filter((r) => !r.ok && r.proxy) ?? [])

async function testProxies() {
  if (proxyError.value || proxyTesting.value) return
  if (proxyLines.value.length > 100) {
    toast('单次最多测试 100 条代理', true)
    return
  }
  proxyTesting.value = true
  try {
    const r = await adminApi.post<{ target: string; results: ProxyTestItem[] }>(
      '/parser-proxies/test',
      { proxies: proxyLines.value },
      60000,
    )
    proxyTestResults.value = r.results ?? []
    const ok = proxyTestResults.value.filter((x) => x.ok).length
    const total = proxyTestResults.value.length
    if (total === 1 && !proxyTestResults.value[0].proxy) {
      toast(ok ? `服务器直连可用（${proxyTestResults.value[0].latency_ms} ms）` : `服务器直连失败：${proxyTestResults.value[0].error}`, !ok)
    } else {
      toast(`测试完成：${ok} / ${total} 条可用`, ok === 0)
    }
  } catch (e) {
    toast(errMsg(e), true)
  } finally {
    proxyTesting.value = false
  }
}

function dropFailedProxies() {
  const removed = proxyFailItems.value.length
  if (!removed) return
  const norm = (s: string) => s.trim().replace(/\/+$/, '').toLowerCase()
  const badSet = new Set(proxyFailItems.value.map((x) => norm(x.proxy)))
  const kept = proxyLines.value.filter((line) => !badSet.has(norm(line)))
  proxyText.value = kept.join('\n')
  proxyTestResults.value = proxyTestResults.value?.filter((x) => x.ok) ?? null
  toast(`已剔除 ${removed} 条失效代理，记得点击「保存代理」`)
}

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
    <template v-else-if="saved">
      <div class="set-grid">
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

      <section class="panel proxy-panel">
        <div class="between wrap" style="margin-bottom: 10px">
          <div class="row wrap">
            <h2>链接解析代理</h2>
            <span class="badge" :class="proxyMode.tone"><span class="dot" />{{ proxyMode.label }}</span>
          </div>
          <div class="row wrap">
            <button class="btn sm" :disabled="proxyTesting || proxyBusy || !!proxyError" @click="testProxies">
              {{ proxyTesting ? '测试中…' : (proxyLines.length ? '测试连通' : '测试直连') }}
            </button>
            <button v-if="proxyText.trim()" class="btn sm" :disabled="proxyBusy || proxyTesting" @click="proxyText = ''; proxyTestResults = null">清空直连</button>
            <button class="btn sm" :disabled="!proxyDirty || proxyBusy" @click="proxyText = savedProxies.join('\n')">撤销</button>
            <button class="btn primary sm" :disabled="proxyBusy || !!proxyError || !proxyDirty" @click="saveProxies">
              {{ proxyBusy ? '保存中…' : '保存代理' }}
            </button>
          </div>
        </div>
        <div class="field">
          <textarea
            id="set-parser-proxies"
            v-model="proxyText"
            class="mono proxy-input"
            rows="4"
            spellcheck="false"
            placeholder="留空表示服务器直连；每行一条代理，如：&#10;http://127.0.0.1:7890&#10;socks5://user:pass@1.2.3.4:1080"
            :aria-invalid="!!proxyError"
          />
          <span v-if="proxyError" class="err">{{ proxyError }}</span>
          <span v-else class="hint">
            支持 http://、https://、socks5://、socks5h://（可带账号密码）。填 1 条为单代理，填多条自动作为代理池按任务轮询；单条任务的短链解析与后台验证收尾全程复用同一代理，保存后立即生效。
          </span>
        </div>

        <div v-if="proxyTestResults" class="proxy-test">
          <div class="between wrap proxy-test-head">
            <small>
              探测目标 <span class="mono">accounts.google.com</span>：
              <strong class="ink">{{ proxyOkCount }} / {{ proxyTestResults.length }}</strong> 可用
            </small>
            <div class="row">
              <button v-if="proxyFailItems.length" class="link danger" @click="dropFailedProxies">剔除失效（{{ proxyFailItems.length }}）</button>
              <button class="link" @click="proxyTestResults = null">收起</button>
            </div>
          </div>
          <div class="scroll">
            <table class="proxy-tbl">
              <thead>
                <tr><th>代理</th><th>状态</th><th>延迟</th><th>说明</th></tr>
              </thead>
              <tbody>
                <tr v-for="(r, idx) in proxyTestResults" :key="idx">
                  <td class="mono">{{ r.masked || '服务器直连' }}</td>
                  <td><span class="badge" :class="r.ok ? 'ok' : 'bad'"><span class="dot" />{{ r.ok ? '可用' : '失败' }}</span></td>
                  <td class="mono">{{ r.latency_ms ? `${r.latency_ms} ms` : '—' }}</td>
                  <td :class="r.ok ? 'muted' : 'err-cell'">{{ r.ok ? `HTTP ${r.status_code}` : r.error }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </section>
    </template>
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
.proxy-panel { margin-top: 12px; padding: 16px 18px 18px; }
.proxy-input { font-size: 12px; line-height: 1.6; }
.proxy-input[aria-invalid="true"] { border-color: var(--bad); }
.proxy-test { margin-top: 14px; border: 1px solid var(--line); border-radius: var(--rs); overflow: hidden; }
.proxy-test-head { padding: 8px 12px; background: var(--pri4); border-bottom: 1px solid var(--line); }
.proxy-tbl th, .proxy-tbl td { height: 36px; padding: 0 12px; font-size: 12px; }
.err-cell { color: var(--bad); white-space: normal; }
@media (max-width: 960px) { .set-grid { grid-template-columns: 1fr 1fr; } }
@media (max-width: 640px) { .set-grid { grid-template-columns: 1fr; } }
</style>
