<script setup lang="ts">
import { ref, watch } from 'vue'
import Icon from '@/shared/components/Icon.vue'
import Pager from '@/shared/components/Pager.vue'
import TaskTable from '../TaskTable.vue'
import TaskDrawer from '../TaskDrawer.vue'
import { adminApi, errMsg } from '@/shared/api'
import { fullTime, taskFilters, taskStatus } from '@/shared/format'
import { toast } from '@/shared/feedback'
import { downloadCSV, fetchAll, stamp } from '@/shared/csv'
import { usePolling } from '@/shared/polling'
import type { PageResult, Task } from '@/shared/types'

const SIZE = 20
const status = ref('')
const search = ref('')
const page = ref(1)
const data = ref<PageResult<Task> | null>(null)
const error = ref('')
const loading = ref(false)
const openId = ref<number | null>(null)

async function load() {
  loading.value = true
  try {
    data.value = await adminApi.get<PageResult<Task>>('/tasks', {
      page: page.value, size: SIZE, status: status.value || undefined, search: search.value.trim() || undefined,
    })
    error.value = ''
  } catch (e) {
    error.value = errMsg(e)
  } finally {
    loading.value = false
  }
}
usePolling(load, 8000)

// Exports the tasks matching the current filter and search.
const exporting = ref(false)
async function exportCSV() {
  exporting.value = true
  try {
    const rows = await fetchAll((p, size) => adminApi.get<PageResult<Task>>('/tasks', {
      page: p, size, status: status.value || undefined, search: search.value.trim() || undefined,
    }))
    downloadCSV(`任务-${stamp()}.csv`,
      ['任务号', '链接', '目标号码', '短信内容', '状态', '卡密', '设备', 'SIM 号码', '重试次数', '失败原因', '提交时间', '完成时间'],
      rows.map((t) => [t.task_no, t.source_url, t.target_phone, t.content, taskStatus[t.status].label, t.card_code, t.device_name,
        t.sim_phone, t.attempt, t.fail_reason, fullTime(t.created_at), t.finished_at ? fullTime(t.finished_at) : '']))
    toast(`已导出 ${rows.length} 条任务`)
  } catch (e) {
    toast(errMsg(e), true)
  } finally {
    exporting.value = false
  }
}

let debounce = 0
watch(search, () => {
  clearTimeout(debounce)
  debounce = window.setTimeout(() => { page.value = 1; load() }, 300)
})
watch(status, () => { page.value = 1; load() })
watch(page, load)
</script>

<template>
  <div class="content">
    <div class="page-head">
      <h1>任务管理</h1>
      <div class="row">
        <button class="btn sm" :disabled="exporting" @click="exportCSV">{{ exporting ? '导出中…' : '导出' }}</button>
        <button class="btn sm" :disabled="loading" @click="load"><Icon name="refresh" :size="14" />刷新</button>
      </div>
    </div>
    <div class="fbar">
      <button v-for="f in taskFilters" :key="f.value" class="fb" :class="{ on: status === f.value }" @click="status = f.value">{{ f.label }}</button>
      <label class="sbox">
        <Icon name="search" :size="13" />
        <input id="task-search" v-model="search" placeholder="任务号、链接或号码" aria-label="搜索任务" />
      </label>
    </div>
    <div v-if="error" class="callout warn" style="margin-bottom: 12px">{{ error }}</div>
    <div class="panel" style="overflow: hidden">
      <TaskTable :tasks="data?.items ?? []" :loading="!data" @open="openId = $event" />
      <Pager v-if="data" v-model:page="page" :size="SIZE" :total="data.total" />
    </div>
    <TaskDrawer :task-id="openId" @close="openId = null" @changed="load" />
  </div>
</template>
