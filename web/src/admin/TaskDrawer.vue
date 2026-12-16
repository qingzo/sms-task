<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Drawer from '@/shared/components/Drawer.vue'
import TaskTimeline from '@/shared/components/TaskTimeline.vue'
import { adminApi, errMsg } from '@/shared/api'
import { downloadCSV } from '@/shared/csv'
import { fullTime } from '@/shared/format'
import { confirm, toast } from '@/shared/feedback'
import type { Device, ParserLog, TaskDetail } from '@/shared/types'

const props = defineProps<{ taskId: number | null }>()
const emit = defineEmits<{ close: []; changed: [] }>()

const detail = ref<TaskDetail | null>(null)
const parserLogs = ref<ParserLog[]>([])
const loadError = ref('')
const busy = ref(false)
const deviceNames = ref<Record<number, string>>({})
const simPhones = ref<Record<number, string>>({})

async function load(id: number) {
  loadError.value = ''
  try {
    const [d, devices, logs] = await Promise.all([
      adminApi.get<TaskDetail>(`/tasks/${id}`),
      adminApi.get<Device[]>('/devices'),
      adminApi.get<ParserLog[]>(`/tasks/${id}/parser-logs`).catch(() => []),
    ])
    detail.value = d
    parserLogs.value = logs
    deviceNames.value = Object.fromEntries(devices.map((x) => [x.id, x.name]))
    simPhones.value = Object.fromEntries(devices.flatMap((x) => x.sims.map((s) => [s.id, s.phone_number])))
  } catch (e) {
    loadError.value = errMsg(e)
  }
}

watch(() => props.taskId, (id) => {
  detail.value = null
  parserLogs.value = []
  if (id) load(id)
}, { immediate: true })

const canCancel = computed(() => ['pending', 'queued', 'assigned'].includes(detail.value?.task.status ?? ''))
const canRetry = computed(() => ['failed', 'expired'].includes(detail.value?.task.status ?? ''))

async function act(kind: 'cancel' | 'retry') {
  const t = detail.value!.task
  const needParse = !t.target_phone
  const ok = await confirm(kind === 'cancel'
    ? { title: '取消任务', message: `取消任务 ${t.task_no}？冻结的 1 次会退回到卡密 ${t.card_code}。`, okText: '取消任务', danger: true }
    : {
        title: '重试任务',
        message: needParse
          ? `将任务 ${t.task_no} 重新提交解析，并从卡密 ${t.card_code} 重新冻结 1 次。`
          : `将任务 ${t.task_no} 重新放入队列，并从卡密 ${t.card_code} 重新冻结 1 次。`,
        okText: '重试',
      })
  if (!ok) return
  busy.value = true
  try {
    await adminApi.post(`/tasks/${t.id}/${kind}`)
    toast(kind === 'cancel' ? '任务已取消，次数已退回' : (needParse ? '任务已重新提交解析' : '任务已重新排队'))
    emit('changed')
    await load(t.id)
  } catch (e) {
    toast(errMsg(e), true)
  } finally {
    busy.value = false
  }
}

function exportLogs() {
  const t = detail.value?.task
  if (!t || !parserLogs.value.length) return
  downloadCSV(
    `执行日志-${t.task_no}.csv`,
    ['时间', '任务号', '步骤', '次序', '代理', 'HTTP状态', '耗时(ms)', '响应摘要', '错误'],
    parserLogs.value.map((l) => [
      fullTime(l.created_at), t.task_no, l.step, l.attempt, l.proxy || 'direct',
      l.http_status || '', l.latency_ms, l.payload, l.error,
    ]),
  )
  toast(`已导出 ${parserLogs.value.length} 条执行日志`)
}
</script>

<template>
  <Drawer :open="taskId !== null" title="任务详情" @close="emit('close')">
    <div v-if="loadError" class="empty">{{ loadError }}<button class="btn sm" @click="load(taskId!)">重新加载</button></div>
    <div v-else-if="!detail" class="pad"><div v-for="i in 6" :key="i" class="skeleton" style="height: 18px; margin: 10px 0" /></div>
    <template v-else>
      <div class="actions">
        <button
          class="btn sm"
          :disabled="!parserLogs.length"
          :title="parserLogs.length ? '导出该任务的解析与验证 HTTP 执行日志' : '该任务暂无 HTTP 执行日志（旧任务升级前未记录）'"
          @click="exportLogs"
        >
          {{ parserLogs.length ? `导出执行日志 (${parserLogs.length})` : '导出执行日志' }}
        </button>
        <button class="btn sm" :disabled="busy" @click="load(detail.task.id)">刷新</button>
        <button v-if="canRetry" class="btn sm" :disabled="busy" @click="act('retry')">重试</button>
        <button v-if="canCancel" class="btn sm danger" :disabled="busy" @click="act('cancel')">取消任务</button>
      </div>
      <TaskTimeline :detail="detail" :device-names="deviceNames" :sim-phones="simPhones" show-devices />

      <div class="plog-sect">
        <div class="between plog-head">
          <h2>执行日志 <small class="mono">{{ parserLogs.length }}</small></h2>
          <button v-if="parserLogs.length" class="link" @click="exportLogs">导出 CSV</button>
        </div>
        <div v-if="!parserLogs.length" class="plog-empty">暂无解析/验证 HTTP 执行日志</div>
        <ol v-else class="plog-list">
          <li v-for="l in parserLogs" :key="l.id" class="plog-row" :class="{ bad: !!l.error || l.http_status >= 400 }">
            <div class="between">
              <span class="row" style="gap: 6px">
                <strong class="mono">{{ l.step }}<template v-if="l.attempt > 1 || l.step === 'YDtwf'"> #{{ l.attempt }}</template></strong>
                <span v-if="l.http_status" class="badge xs" :class="l.http_status >= 400 ? 'bad' : 'ok'">HTTP {{ l.http_status }}</span>
                <span class="mono muted">{{ l.latency_ms }}ms</span>
              </span>
              <small class="mono">{{ fullTime(l.created_at).slice(11) }}</small>
            </div>
            <div class="plog-meta mono">
              <span class="muted">{{ l.proxy || 'direct' }}</span>
              <span v-if="l.payload"> · {{ l.payload }}</span>
            </div>
            <div v-if="l.error" class="plog-err">{{ l.error }}</div>
          </li>
        </ol>
      </div>
    </template>
  </Drawer>
</template>

<style scoped>
.pad { padding: 18px; }
.actions { display: flex; gap: 8px; justify-content: flex-end; padding: 12px 18px 0; }
.plog-sect { border-top: 1px solid var(--line); padding: 14px 18px 20px; }
.plog-head { margin-bottom: 10px; }
.plog-empty { font-size: 12px; color: var(--muted); padding: 8px 0; }
.plog-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 8px; }
.plog-row { padding: 8px 10px; border: 1px solid var(--line); border-radius: var(--rs); background: var(--pri4); font-size: 12px; }
.plog-row.bad { border-color: var(--bad); background: var(--bad-bg); }
.plog-meta { margin-top: 4px; font-size: 11px; overflow-wrap: anywhere; color: var(--sec); }
.plog-err { margin-top: 4px; font-size: 11px; color: var(--bad); overflow-wrap: anywhere; }
</style>
