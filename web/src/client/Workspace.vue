<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import Icon from '@/shared/components/Icon.vue'
import Logo from '@/shared/components/Logo.vue'
import Drawer from '@/shared/components/Drawer.vue'
import Pager from '@/shared/components/Pager.vue'
import StatusBadge from '@/shared/components/StatusBadge.vue'
import TaskTimeline from '@/shared/components/TaskTimeline.vue'
import { CLIENT_TOKEN, clientApi, errMsg } from '@/shared/api'
import { dateOnly, shortTime, shortUrl, taskFilters, taskStatus } from '@/shared/format'
import { toast } from '@/shared/feedback'
import { usePolling } from '@/shared/polling'
import type { Card, PageResult, Task, TaskDetail } from '@/shared/types'

const router = useRouter()
const SIZE = 10
const MAX_BATCH = 100

// ── account ──
const card = ref<Card | null>(null)
const remaining = ref(0)
async function loadMe() {
  try {
    const r = await clientApi.get<{ card: Card; remaining: number }>('/me')
    card.value = r.card
    remaining.value = r.remaining
  } catch { /* the 401 handler redirects; other errors keep the last value */ }
}
function logout() {
  localStorage.removeItem(CLIENT_TOKEN)
  router.replace('/login')
}

// ── compose ──
const text = ref('')
const busy = ref(false)
const lines = computed(() => text.value.split(/\r?\n/).map((l) => l.trim()).filter(Boolean))
const badLines = computed(() => lines.value.filter((l) => !/^https?:\/\/\S+$/i.test(l)))
const composeError = computed(() => {
  if (!lines.value.length) return ''
  if (badLines.value.length) return `${badLines.value.length} 行不是有效链接（需以 http:// 或 https:// 开头）`
  if (lines.value.length > MAX_BATCH) return `一次最多提交 ${MAX_BATCH} 条`
  if (lines.value.length > remaining.value) return `剩余 ${remaining.value} 次，不够提交 ${lines.value.length} 条`
  return ''
})

async function submit() {
  if (!lines.value.length || composeError.value) return
  busy.value = true
  try {
    const r = await clientApi.post<{ count: number }>('/tasks', { urls: lines.value })
    toast(`已提交 ${r.count} 条任务`)
    text.value = ''
    status.value = ''
    page.value = 1
    await Promise.all([loadMe(), loadTasks()])
  } catch (e) {
    toast(errMsg(e), true)
  } finally {
    busy.value = false
  }
}

// ── feed ──
const status = ref('')
const page = ref(1)
const feed = ref<PageResult<Task> | null>(null)
const feedError = ref('')
async function loadTasks() {
  try {
    feed.value = await clientApi.get<PageResult<Task>>('/tasks', { page: page.value, size: SIZE, status: status.value || undefined })
    feedError.value = ''
  } catch (e) {
    feedError.value = errMsg(e)
  }
}
watch([status, page], loadTasks)
usePolling(() => Promise.all([loadMe(), loadTasks()]), 5000)

// ── detail ──
const openId = ref<number | null>(null)
const detail = ref<TaskDetail | null>(null)
watch(openId, async (id) => {
  detail.value = null
  if (!id) return
  try {
    detail.value = await clientApi.get<TaskDetail>(`/tasks/${id}`)
  } catch (e) {
    toast(errMsg(e), true)
    openId.value = null
  }
})

const codeShort = computed(() => (card.value ? `${card.value.code.slice(0, 4)}-••••` : ''))
</script>

<template>
  <header>
    <div class="topbar">
      <Logo />
      <div class="account">
        <span class="balance">剩余 <b class="num">{{ remaining }}</b> 次</span>
        <span class="avatar">客</span>
        <button class="logout" title="退出登录" aria-label="退出登录" @click="logout"><Icon name="logout" :size="16" /></button>
      </div>
    </div>
  </header>

  <main class="shell">
    <div class="content">
      <div class="summary">
        <div><small>卡密</small><span class="mono">{{ codeShort }}</span></div>
        <div><small>剩余</small><span class="num pri">{{ remaining }}</span></div>
        <div><small>处理中</small><span class="num">{{ card?.frozen ?? 0 }}</span></div>
        <div><small>已用</small><span class="num">{{ card?.used ?? 0 }}</span></div>
        <div><small>有效期至</small><span class="mono">{{ card ? dateOnly(card.expires_at) : '' }}</span></div>
      </div>

      <div class="ws">
        <!-- compose -->
        <section class="panel compose">
          <div class="between"><h2>提交链接</h2><small v-if="lines.length">{{ lines.length }} 条</small></div>
          <div class="drop" :class="{ bad: composeError }">
            <textarea id="url-input" v-model="text" placeholder=" " spellcheck="false" aria-label="粘贴链接，一行一个" @keydown.ctrl.enter="submit" @keydown.meta.enter="submit" />
            <div class="ph">
              <Icon name="link" :size="26" />
              <p>粘贴链接，一行一个</p>
              <small>支持批量，单次最多 {{ MAX_BATCH }} 条</small>
            </div>
          </div>
          <p v-if="composeError" class="cerr" role="alert">{{ composeError }}</p>
          <button class="btn primary lg block" :disabled="busy || !lines.length || !!composeError" @click="submit">
            <Icon name="send" :size="16" />{{ busy ? '提交中…' : lines.length ? `提交 ${lines.length} 条` : '提交任务' }}
          </button>
          <small class="cost"><Icon name="clock" :size="12" /> 每条消耗 1 次，发送或验证失败自动退回</small>
        </section>

        <!-- feed -->
        <section class="panel feed">
          <div class="feed-head between"><h2>我的任务</h2><small>每 5 秒刷新</small></div>
          <div class="chips">
            <button v-for="f in taskFilters" :key="f.value" :class="{ on: status === f.value }" @click="status = f.value; page = 1">{{ f.label }}</button>
          </div>
          <p v-if="feedError" class="cerr">{{ feedError }}</p>
          <div class="rows">
            <template v-if="feed">
              <button v-for="t in feed.items" :key="t.id" class="taskline" @click="openId = t.id">
                <span class="tk-id">
                  <span class="tk-pic"><Icon name="link" :size="14" /></span>
                  <span class="tk-text"><strong>{{ t.task_no }}</strong><small>{{ shortUrl(t.source_url) }}</small></span>
                </span>
                <StatusBadge :tone="taskStatus[t.status].tone" :label="taskStatus[t.status].label" />
                <span class="tk-time">{{ shortTime(t.created_at) }}</span>
                <Icon name="chevr" :size="14" class="tk-go" />
              </button>
              <div v-if="!feed.items.length" class="empty">
                <Icon name="inbox" :size="36" />{{ status ? '没有这个状态的任务' : '还没有任务，在左侧粘贴链接提交' }}
              </div>
            </template>
            <template v-else>
              <div v-for="i in 5" :key="i" class="skeleton" style="height: 44px; margin: 8px 0" />
            </template>
          </div>
          <Pager v-if="feed && feed.total > SIZE" v-model:page="page" :size="SIZE" :total="feed.total" class="feed-pager" />
        </section>
      </div>
    </div>
  </main>

  <Drawer :open="openId !== null" title="任务详情" @close="openId = null">
    <TaskTimeline v-if="detail" :detail="detail" />
    <div v-else style="padding: 18px"><div v-for="i in 5" :key="i" class="skeleton" style="height: 18px; margin: 10px 0" /></div>
  </Drawer>
</template>

<style scoped>
header { background: var(--card); border-bottom: 1px solid var(--line); position: sticky; top: env(safe-area-inset-top, 0px); z-index: 50; }
.shell, .topbar { padding-left: max(16px, env(safe-area-inset-left, 0px)); padding-right: max(16px, env(safe-area-inset-right, 0px)); }
.shell { display: block; }
.topbar { max-width: 1172px; margin: 0 auto; height: 52px; display: flex; align-items: center; gap: 8px; }
.account { margin-left: auto; display: flex; align-items: center; gap: 10px; }
.balance { font-size: 12px; color: var(--sec); }
.balance b { color: var(--pri); font-size: 15px; }
.avatar { width: 28px; height: 28px; border-radius: 50%; display: grid; place-items: center; font-weight: 600; font-size: 11px; background: linear-gradient(135deg, #DCEFFF, #DCE1FF); color: #345BE3; }
.logout { width: 28px; height: 28px; border-radius: 6px; color: var(--muted); }
.logout:hover { background: var(--pri4); color: var(--ink); }

.summary { display: flex; gap: 28px; flex-wrap: wrap; margin-bottom: 14px; padding: 2px 2px 0; }
.summary > div { display: grid; gap: 1px; }
.summary span { font-size: 17px; font-weight: 600; color: var(--ink); }
.summary .pri { color: var(--pri); }

.ws { display: grid; grid-template-columns: minmax(280px, .58fr) minmax(0, 1fr); gap: 14px; align-items: start; }
.compose { padding: 18px; display: flex; flex-direction: column; gap: 12px; min-width: 0; position: sticky; top: 68px; }
.drop { border: 1.5px dashed var(--line); border-radius: 10px; height: 210px; position: relative; background: var(--pri4); transition: .15s; }
.drop:focus-within { border-color: var(--pri); background: var(--soft); }
.drop.bad { border-color: var(--bad); }
/* The dashed box shows focus (:focus-within), so the textarea itself draws none. */
.drop textarea:focus, .drop textarea:focus-visible { outline: none; box-shadow: none; }
.drop textarea { position: absolute; inset: 10px; width: calc(100% - 20px); height: calc(100% - 20px); border: 0; background: transparent; resize: none; font: 13px/1.7 var(--m); padding: 0; box-shadow: none; }
.ph { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 4px; pointer-events: none; color: var(--pri); transition: opacity .12s; }
.ph svg { opacity: .45; }
.ph p { font-size: 13px; color: var(--sec); font-weight: 500; margin-top: 4px; }
.drop textarea:not(:placeholder-shown) + .ph { opacity: 0; }
.cerr { color: var(--bad); font-size: 12px; }
.cost { display: flex; align-items: center; justify-content: center; gap: 4px; }

.feed { padding: 16px 16px 0; display: flex; flex-direction: column; min-width: 0; overflow: hidden; }
.chips { display: flex; gap: 3px; margin: 10px 0 4px; overflow-x: auto; scrollbar-width: none; }
.chips::-webkit-scrollbar { display: none; }
.chips button { font-size: 12px; color: var(--sec); padding: 4px 10px; border-radius: 6px; font-weight: 500; min-height: 28px; }
.chips .on, .chips button:hover { color: var(--pri); background: var(--soft); }
.chips .on { font-weight: 600; }
.rows { min-height: 300px; padding-bottom: 6px; }
.taskline {
  width: 100%; display: grid; align-items: center; grid-template-columns: minmax(0, 1fr) auto 64px 16px; gap: 10px;
  min-height: 60px; font-size: 13px; border-bottom: 1px solid var(--line); padding: 0 4px; text-align: left; border-radius: 0;
}
.taskline:last-of-type { border-bottom: 0; }
.taskline:hover { background: var(--pri3); }
.tk-id { display: flex; align-items: center; gap: 10px; min-width: 0; }
.tk-pic { display: grid; place-items: center; width: 32px; height: 32px; flex-shrink: 0; border-radius: 9px; background: var(--soft); color: var(--pri); }
.tk-text { display: grid; min-width: 0; }
.tk-text strong { font-size: 13px; color: var(--ink); font-weight: 600; font-family: var(--m); }
.tk-text small { font-size: 11px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tk-time { color: var(--muted); font-size: 11px; text-align: right; font-family: var(--m); }
.tk-go { color: var(--muted); }
.feed-pager { margin: 0 -16px; }

@media (max-width: 860px) {
  .ws { grid-template-columns: 1fr; }
  .compose { position: static; }
  .drop { height: 150px; }
}
@media (max-width: 520px) {
  .summary { gap: 16px; }
  .summary > div:nth-child(n+4) { display: none; }
  .taskline { grid-template-columns: minmax(0, 1fr) auto 16px; }
  .tk-time { display: none; }
}
</style>
