<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Drawer from '@/shared/components/Drawer.vue'
import TaskTimeline from '@/shared/components/TaskTimeline.vue'
import { adminApi, errMsg } from '@/shared/api'
import { confirm, toast } from '@/shared/feedback'
import type { Device, TaskDetail } from '@/shared/types'

const props = defineProps<{ taskId: number | null }>()
const emit = defineEmits<{ close: []; changed: [] }>()

const detail = ref<TaskDetail | null>(null)
const loadError = ref('')
const busy = ref(false)
const deviceNames = ref<Record<number, string>>({})
const simPhones = ref<Record<number, string>>({})

async function load(id: number) {
  loadError.value = ''
  try {
    const [d, devices] = await Promise.all([
      adminApi.get<TaskDetail>(`/tasks/${id}`),
      adminApi.get<Device[]>('/devices'),
    ])
    detail.value = d
    deviceNames.value = Object.fromEntries(devices.map((x) => [x.id, x.name]))
    simPhones.value = Object.fromEntries(devices.flatMap((x) => x.sims.map((s) => [s.id, s.phone_number])))
  } catch (e) {
    loadError.value = errMsg(e)
  }
}

watch(() => props.taskId, (id) => {
  detail.value = null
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
</script>

<template>
  <Drawer :open="taskId !== null" title="任务详情" @close="emit('close')">
    <div v-if="loadError" class="empty">{{ loadError }}<button class="btn sm" @click="load(taskId!)">重新加载</button></div>
    <div v-else-if="!detail" class="pad"><div v-for="i in 6" :key="i" class="skeleton" style="height: 18px; margin: 10px 0" /></div>
    <template v-else>
      <div v-if="canCancel || canRetry" class="actions">
        <button v-if="canRetry" class="btn sm" :disabled="busy" @click="act('retry')">重试</button>
        <button v-if="canCancel" class="btn sm danger" :disabled="busy" @click="act('cancel')">取消任务</button>
      </div>
      <TaskTimeline :detail="detail" :device-names="deviceNames" :sim-phones="simPhones" show-devices />
    </template>
  </Drawer>
</template>

<style scoped>
.pad { padding: 18px; }
.actions { display: flex; gap: 8px; justify-content: flex-end; padding: 12px 18px 0; }
</style>
