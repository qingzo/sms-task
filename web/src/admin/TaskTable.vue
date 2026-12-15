<script setup lang="ts">
import StatusBadge from '@/shared/components/StatusBadge.vue'
import Icon from '@/shared/components/Icon.vue'
import { maskPhone, shortTime, shortUrl, taskStatus } from '@/shared/format'
import type { Task } from '@/shared/types'

defineProps<{ tasks: Task[]; loading?: boolean; compact?: boolean }>()
const emit = defineEmits<{ open: [id: number] }>()
</script>

<template>
  <div class="scroll reflow">
    <table>
      <thead>
        <tr>
          <th>任务号</th><th>链接</th><th v-if="!compact">目标号码</th><th>状态</th><th>卡密</th>
          <th>设备 / SIM</th><th>提交时间</th><th />
        </tr>
      </thead>
      <tbody>
        <tr v-for="t in tasks" :key="t.id" class="clickable" @click="emit('open', t.id)">
          <td class="mono">{{ t.task_no }}</td>
          <td data-l="链接" class="mono url" :title="t.source_url">{{ shortUrl(t.source_url) }}</td>
          <td v-if="!compact" data-l="号码" class="mono">{{ t.target_phone ? maskPhone(t.target_phone) : '—' }}</td>
          <td><StatusBadge :tone="taskStatus[t.status].tone" :label="taskStatus[t.status].label" />
            <span v-if="t.attempt > 0" class="retry" :title="`已重试 ${t.attempt} 次`">重试 {{ t.attempt }}</span></td>
          <td data-l="卡密" class="mono">{{ t.card_code.slice(0, 9) }}</td>
          <td data-l="设备" class="dev">
            <template v-if="t.device_name">{{ t.device_name }} <span class="mono muted">{{ maskPhone(t.sim_phone) }}</span></template>
            <span v-else class="muted">—</span>
          </td>
          <td data-l="时间" class="mono">{{ shortTime(t.created_at) }}</td>
          <td class="actions"><button class="link" @click.stop="emit('open', t.id)">详情</button></td>
        </tr>
        <tr v-if="!tasks.length && !loading" class="none">
          <td colspan="8"><div class="empty"><Icon name="inbox" :size="36" />暂无任务</div></td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.clickable { cursor: pointer; }
.url { max-width: 220px; overflow: hidden; text-overflow: ellipsis; color: var(--sec) !important; }
.dev { font-size: 12px; }
.retry { margin-left: 6px; font-size: 11px; color: var(--warn); }
.none:hover td { background: none !important; }
.none td { display: table-cell !important; }
</style>
