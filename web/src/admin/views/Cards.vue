<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import Icon from '@/shared/components/Icon.vue'
import Modal from '@/shared/components/Modal.vue'
import Drawer from '@/shared/components/Drawer.vue'
import Pager from '@/shared/components/Pager.vue'
import StatusBadge from '@/shared/components/StatusBadge.vue'
import { adminApi, errMsg } from '@/shared/api'
import { available, cardTone, copyText, dateOnly, fullTime, ledgerType, shortTime } from '@/shared/format'
import { confirm, toast } from '@/shared/feedback'
import { downloadCSV, fetchAll, stamp } from '@/shared/csv'
import type { Card, LedgerEntry, PageResult } from '@/shared/types'

const SIZE = 20
const filters = [
  { value: '', label: '全部' },
  { value: 'active', label: '正常' },
  { value: 'disabled', label: '已停用' },
  { value: 'expired', label: '已过期' },
]
const status = ref('')
const search = ref('')
const page = ref(1)
const data = ref<PageResult<Card> | null>(null)
const error = ref('')

async function load() {
  try {
    data.value = await adminApi.get<PageResult<Card>>('/cards', {
      page: page.value, size: SIZE, status: status.value || undefined, search: search.value.trim() || undefined,
    })
    error.value = ''
  } catch (e) {
    error.value = errMsg(e)
  }
}
load()
let debounce = 0
watch(search, () => { clearTimeout(debounce); debounce = window.setTimeout(() => { page.value = 1; load() }, 300) })
watch(status, () => { page.value = 1; load() })
watch(page, load)

async function copy(text: string, what = '卡密') {
  const ok = await copyText(text)
  toast(ok ? `${what}已复制` : '复制失败，请手动选择复制', !ok)
}

// ── generate ──
const gen = reactive({ open: false, busy: false, error: '', count: 10, credits: 100, days: 30, longTerm: false, batch: '', remark: '' })
const generated = ref<{ codes: string[]; credits: number; batch: string } | null>(null)

function openGen() {
  const d = new Date()
  gen.batch = `B${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}`
  gen.error = ''
  gen.open = true
}
async function submitGen() {
  if (!(gen.count >= 1 && gen.count <= 100)) { gen.error = '生成数量需在 1 到 100 之间'; return }
  if (!(gen.credits >= 1)) { gen.error = '每张次数至少为 1'; return }
  if (!gen.longTerm && !(gen.days >= 1)) { gen.error = '有效期至少 1 天，或选择长期有效'; return }
  gen.busy = true
  gen.error = ''
  try {
    const r = await adminApi.post<{ codes: string[] }>('/cards/generate', {
      count: gen.count, credits: gen.credits, expires_days: gen.longTerm ? 0 : gen.days,
      batch_no: gen.batch.trim(), remark: gen.remark.trim(),
    })
    generated.value = { codes: r.codes, credits: gen.credits, batch: gen.batch.trim() }
    gen.open = false
    status.value = ''
    search.value = ''
    page.value = 1
    load()
  } catch (e) {
    gen.error = errMsg(e)
  } finally {
    gen.busy = false
  }
}

// ── recharge / adjust ──
const edit = reactive({ open: false, mode: 'recharge' as 'recharge' | 'adjust', card: null as Card | null, amount: 100, remark: '', busy: false, error: '' })
function openEdit(card: Card, mode: 'recharge' | 'adjust') {
  Object.assign(edit, { open: true, mode, card, amount: mode === 'recharge' ? 100 : -10, remark: '', error: '' })
}
const editPreview = computed(() => (edit.card ? available(edit.card) + (Number(edit.amount) || 0) : 0))
async function submitEdit() {
  const c = edit.card!
  const n = Math.trunc(Number(edit.amount))
  if (edit.mode === 'recharge' && !(n >= 1)) { edit.error = '充值次数至少为 1'; return }
  if (edit.mode === 'adjust') {
    if (!n) { edit.error = '请输入调整的次数，减少用负数'; return }
    if (!edit.remark.trim()) { edit.error = '调整次数需要填写原因'; return }
    if (c.total + n < c.used + c.frozen) { edit.error = `最多只能减少 ${available(c)} 次`; return }
  }
  edit.busy = true
  edit.error = ''
  try {
    if (edit.mode === 'recharge') await adminApi.post(`/cards/${c.id}/recharge`, { amount: n, remark: edit.remark.trim() })
    else await adminApi.post(`/cards/${c.id}/adjust`, { delta: n, remark: edit.remark.trim() })
    toast(edit.mode === 'recharge' ? `已充值 ${n} 次` : `已调整 ${n > 0 ? '+' : ''}${n} 次`)
    edit.open = false
    load()
  } catch (e) {
    edit.error = errMsg(e)
  } finally {
    edit.busy = false
  }
}

// ── enable / disable ──
async function toggle(c: Card) {
  const disabling = c.status === 'active'
  const ok = await confirm(disabling
    ? { title: '停用卡密', message: `停用后 ${c.code} 无法登录和提交新任务，已提交的任务继续执行。`, okText: '停用', danger: true }
    : { title: '启用卡密', message: `启用 ${c.code}，客户可以重新登录提交任务。`, okText: '启用' })
  if (!ok) return
  try {
    await adminApi.post(`/cards/${c.id}/toggle`)
    toast(disabling ? '已停用' : '已启用')
    load()
  } catch (e) {
    toast(errMsg(e), true)
  }
}

// ── export (current filter and search) ──
const exporting = ref(false)
async function exportCSV() {
  exporting.value = true
  try {
    const rows = await fetchAll((p, size) => adminApi.get<PageResult<Card>>('/cards', {
      page: p, size, status: status.value || undefined, search: search.value.trim() || undefined,
    }))
    downloadCSV(`卡密-${stamp()}.csv`,
      ['卡密', '剩余', '已用', '冻结', '总次数', '状态', '批次', '备注', '有效期至', '创建时间'],
      rows.map((c) => [c.code, available(c), c.used, c.frozen, c.total, cardTone(c).label, c.batch_no, c.remark, dateOnly(c.expires_at), fullTime(c.created_at)]))
    toast(`已导出 ${rows.length} 张卡密`)
  } catch (e) {
    toast(errMsg(e), true)
  } finally {
    exporting.value = false
  }
}

// ── ledger ──
const ledger = reactive({ card: null as Card | null, page: 1, data: null as PageResult<LedgerEntry> | null, error: '' })
async function loadLedger() {
  try {
    ledger.data = await adminApi.get<PageResult<LedgerEntry>>(`/cards/${ledger.card!.id}/ledger`, { page: ledger.page, size: 20 })
    ledger.error = ''
  } catch (e) {
    ledger.error = errMsg(e)
  }
}
function openLedger(c: Card) {
  Object.assign(ledger, { card: c, page: 1, data: null, error: '' })
  loadLedger()
}
watch(() => ledger.page, () => ledger.card && loadLedger())
</script>

<template>
  <div class="content">
    <div class="page-head">
      <h1>卡密管理</h1>
      <div class="row">
        <button class="btn sm" :disabled="exporting" @click="exportCSV">{{ exporting ? '导出中…' : '导出' }}</button>
        <button class="btn primary sm" @click="openGen"><Icon name="plus" :size="14" />批量生成</button>
      </div>
    </div>
    <div class="fbar">
      <button v-for="f in filters" :key="f.value" class="fb" :class="{ on: status === f.value }" @click="status = f.value">{{ f.label }}</button>
      <label class="sbox">
        <Icon name="search" :size="13" />
        <input id="card-search" v-model="search" placeholder="卡密、批次或备注" aria-label="搜索卡密" />
      </label>
    </div>
    <div v-if="error" class="callout warn" style="margin-bottom: 12px">{{ error }}</div>

    <div class="panel" style="overflow: hidden">
      <div class="scroll reflow">
        <table>
          <thead>
            <tr><th>卡密</th><th>剩余</th><th>已用</th><th>冻结</th><th>总次数</th><th>状态</th><th>批次 / 备注</th><th>有效期至</th><th>创建</th><th /></tr>
          </thead>
          <tbody>
            <tr v-for="c in data?.items ?? []" :key="c.id">
              <td>
                <span class="mono code">{{ c.code }}</span>
                <button class="copy" title="复制卡密" aria-label="复制卡密" @click="copy(c.code)"><Icon name="copy" :size="13" /></button>
              </td>
              <td data-l="剩余" class="num" :class="available(c) > 0 ? 'pri strong' : 'muted'">{{ available(c) }}</td>
              <td data-l="已用" class="num">{{ c.used }}</td>
              <td data-l="冻结" class="num" :title="'已提交未完成的任务占用的次数'">{{ c.frozen }}</td>
              <td data-l="总次数" class="num">{{ c.total }}</td>
              <td><StatusBadge v-bind="cardTone(c)" /></td>
              <td data-l="批次" class="note">
                <span>{{ c.batch_no || '—' }}</span>
                <small v-if="c.remark" class="ellipsis" :title="c.remark">{{ c.remark }}</small>
              </td>
              <td data-l="有效期" class="mono">{{ dateOnly(c.expires_at) }}</td>
              <td data-l="创建" class="mono">{{ shortTime(c.created_at) }}</td>
              <td class="actions">
                <button class="link" @click="openEdit(c, 'recharge')">充值</button>
                <button class="link" @click="openEdit(c, 'adjust')">调整</button>
                <button class="link" @click="openLedger(c)">流水</button>
                <button class="link" :class="{ danger: c.status === 'active' }" @click="toggle(c)">{{ c.status === 'active' ? '停用' : '启用' }}</button>
              </td>
            </tr>
            <tr v-if="data && !data.items.length" class="none">
              <td colspan="10"><div class="empty"><Icon name="card" :size="36" />
                <span v-if="status || search">没有符合条件的卡密</span>
                <template v-else><span>还没有卡密</span><button class="btn primary sm" @click="openGen">批量生成第一批</button></template>
              </div></td>
            </tr>
          </tbody>
        </table>
      </div>
      <Pager v-if="data" v-model:page="page" :size="SIZE" :total="data.total" />
    </div>

    <!-- generate -->
    <Modal :open="gen.open" title="批量生成卡密" @close="gen.open = false">
      <form class="form" @submit.prevent="submitGen">
        <div class="grid2">
          <label class="field">生成数量<span class="inline-unit"><input id="gen-count" v-model.number="gen.count" type="number" min="1" max="100" /><span>张</span></span></label>
          <label class="field">每张次数<span class="inline-unit"><input id="gen-credits" v-model.number="gen.credits" type="number" min="1" /><span>次</span></span></label>
        </div>
        <div class="field">有效期
          <div class="inline-unit">
            <input id="gen-days" v-model.number="gen.days" type="number" min="1" :disabled="gen.longTerm" aria-label="有效天数" /><span>天</span>
            <label class="check"><input id="gen-longterm" v-model="gen.longTerm" type="checkbox" />长期有效</label>
          </div>
        </div>
        <label class="field">批次号<input id="gen-batch" v-model="gen.batch" maxlength="64" /><span class="hint">同一批卡密用相同批次号，方便查找</span></label>
        <label class="field">备注<input id="gen-remark" v-model="gen.remark" placeholder="客户名称或用途（选填）" /></label>
        <p class="callout">共 {{ gen.count || 0 }} 张 × {{ gen.credits || 0 }} 次 = <b class="num">{{ (gen.count || 0) * (gen.credits || 0) }}</b> 次</p>
        <p v-if="gen.error" class="field-err" role="alert">{{ gen.error }}</p>
      </form>
      <template #footer>
        <button class="btn" @click="gen.open = false">取消</button>
        <button class="btn primary" :disabled="gen.busy" @click="submitGen">{{ gen.busy ? '生成中…' : '生成' }}</button>
      </template>
    </Modal>

    <!-- generated result -->
    <Modal :open="!!generated" title="卡密已生成" :width="460" @close="generated = null">
      <template v-if="generated">
        <p class="muted" style="font-size: 13px; margin-bottom: 10px">{{ generated.codes.length }} 张，每张 {{ generated.credits }} 次<template v-if="generated.batch">，批次 {{ generated.batch }}</template>。复制后发给客户即可登录使用。</p>
        <ol class="codes">
          <li v-for="code in generated.codes" :key="code">
            <span class="mono">{{ code }}</span>
            <button class="copy" title="复制" aria-label="复制" @click="copy(code)"><Icon name="copy" :size="13" /></button>
          </li>
        </ol>
      </template>
      <template #footer>
        <button class="btn" @click="generated = null">关闭</button>
        <button class="btn primary" @click="copy(generated!.codes.join('\n'), `${generated!.codes.length} 张卡密`)"><Icon name="copy" :size="14" />复制全部</button>
      </template>
    </Modal>

    <!-- recharge / adjust -->
    <Modal :open="edit.open" :title="edit.mode === 'recharge' ? '充值' : '调整次数'" :width="400" @close="edit.open = false">
      <form v-if="edit.card" class="form" @submit.prevent="submitEdit">
        <div class="callout">
          <div class="between"><span class="mono">{{ edit.card.code }}</span><span class="muted">当前剩余 <b class="num pri">{{ available(edit.card) }}</b> 次</span></div>
        </div>
        <label v-if="edit.mode === 'recharge'" class="field">充值次数<span class="inline-unit"><input id="edit-amount" v-model.number="edit.amount" type="number" min="1" /><span>次</span></span></label>
        <label v-else class="field">调整次数<span class="inline-unit"><input id="edit-delta" v-model.number="edit.amount" type="number" /><span>次</span></span><span class="hint">增加填正数，扣减填负数</span></label>
        <label class="field">{{ edit.mode === 'recharge' ? '备注（选填）' : '原因' }}<input id="edit-remark" v-model="edit.remark" :placeholder="edit.mode === 'recharge' ? '例如：客户续费' : '例如：补偿发送失败'" /></label>
        <p class="muted" style="font-size: 12px">操作后剩余 <b class="num ink">{{ editPreview }}</b> 次</p>
        <p v-if="edit.error" class="field-err" role="alert">{{ edit.error }}</p>
      </form>
      <template #footer>
        <button class="btn" @click="edit.open = false">取消</button>
        <button class="btn primary" :disabled="edit.busy" @click="submitEdit">{{ edit.mode === 'recharge' ? '确认充值' : '确认调整' }}</button>
      </template>
    </Modal>

    <!-- ledger -->
    <Drawer :open="!!ledger.card" title="次数流水" @close="ledger.card = null">
      <template v-if="ledger.card">
        <div class="ledger-head">
          <span class="mono ink">{{ ledger.card.code }}</span>
          <small>总 {{ ledger.card.total }} · 已用 {{ ledger.card.used }} · 冻结 {{ ledger.card.frozen }} · 剩余 {{ available(ledger.card) }}</small>
        </div>
        <div v-if="ledger.error" class="empty">{{ ledger.error }}</div>
        <ul v-else-if="ledger.data" class="ledger">
          <li v-for="l in ledger.data.items" :key="l.id">
            <div class="grow">
              <strong>{{ ledgerType[l.type] ?? l.type }}</strong>
              <small>{{ fullTime(l.created_at) }}<template v-if="l.task_id"> · 任务 #{{ l.task_id }}</template><template v-if="l.remark"> · {{ l.remark }}</template></small>
            </div>
            <div class="right">
              <span class="num" :class="l.delta > 0 ? 'plus' : 'minus'">{{ l.delta > 0 ? '+' : '' }}{{ l.delta }}</span>
              <small>剩余 {{ l.balance_after }}</small>
            </div>
          </li>
          <li v-if="!ledger.data.items.length" class="empty">暂无流水</li>
        </ul>
        <Pager v-if="ledger.data && ledger.data.total > 20" v-model:page="ledger.page" :size="20" :total="ledger.data.total" />
      </template>
    </Drawer>
  </div>
</template>

<style scoped>
.code { color: var(--ink); font-weight: 500; }
.copy { width: 24px; height: 24px; border-radius: 5px; color: var(--muted); margin-left: 4px; }
.copy:hover { background: var(--pri3); color: var(--pri); }
.strong { font-weight: 600; }
.note { display: flex; flex-direction: column; justify-content: center; gap: 0; line-height: 1.3; max-width: 180px; height: 46px; }
.note small { max-width: 180px; }
.check { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; font-weight: 400; white-space: nowrap; }
.check input { width: auto; }
.field-err { color: var(--bad); font-size: 13px; background: var(--bad-bg); padding: 8px 12px; border-radius: 7px; }
.codes { margin: 0; padding: 0 0 0 0; list-style: none; max-height: 320px; overflow: auto; border: 1px solid var(--line); border-radius: 9px; }
.codes li { display: flex; align-items: center; justify-content: space-between; padding: 6px 8px 6px 14px; border-bottom: 1px solid var(--line); font-size: 14px; }
.codes li:last-child { border-bottom: 0; }
.ledger-head { padding: 12px 18px; border-bottom: 1px solid var(--line); display: grid; gap: 2px; }
.ledger { list-style: none; margin: 0; padding: 0 18px; }
.ledger li { display: flex; gap: 12px; align-items: center; padding: 10px 0; border-bottom: 1px solid var(--line); font-size: 13px; }
.ledger strong { display: block; font-weight: 600; color: var(--ink); }
.ledger small { display: block; }
.right { text-align: right; }
.plus { color: var(--ok); font-weight: 600; }
.minus { color: var(--sec); font-weight: 600; }
.none:hover td { background: none !important; }
@media (max-width: 640px) { .note { height: auto; } }
</style>
