<script setup lang="ts">
import { computed } from 'vue'
import Icon from './Icon.vue'
import StatusBadge from './StatusBadge.vue'
import { actorLabel, fullTime, taskStatus, type Tone } from '../format'
import type { TaskDetail, TaskEvent } from '../types'

const props = defineProps<{
  detail: TaskDetail
  /** id → display name, so events on earlier devices/SIMs read correctly (admin only) */
  deviceNames?: Record<number, string>
  simPhones?: Record<number, string>
  /** The client view hides which phone handled the task */
  showDevices?: boolean
}>()

const t = computed(() => props.detail.task)

function where(e: TaskEvent): string {
  if (!props.showDevices) return ''
  const dev = e.device_id ? props.deviceNames?.[e.device_id] || `设备 #${e.device_id}` : ''
  const sim = e.sim_id ? props.simPhones?.[e.sim_id] || `SIM #${e.sim_id}` : ''
  return [dev, sim].filter(Boolean).join(' / ')
}

function describe(e: TaskEvent): { title: string; note: string; tone: Tone } {
  const err = typeof e.detail?.error === 'string' ? e.detail.error : ''
  const phone = typeof e.detail?.phone === 'string' ? e.detail.phone : ''
  const verify = typeof e.detail?.verify === 'string' ? e.detail.verify : ''
  const elapsed = typeof e.detail?.elapsed_s === 'number' ? `，耗时 ${e.detail.elapsed_s} 秒` : ''
  const loc = where(e)

  const polls = typeof e.detail?.polls === 'number' ? e.detail.polls : 0
  const errCount = typeof e.detail?.errors === 'number' ? e.detail.errors : 0
  const lastHttp = typeof e.detail?.last_http === 'number' ? e.detail.last_http : 0
  const lastPayload = typeof e.detail?.last_payload === 'string' ? e.detail.last_payload : ''
  const lastErr = typeof e.detail?.last_error === 'string' ? e.detail.last_error : ''
  const pollMeta = [
    polls ? `轮询 ${polls} 次` : '',
    errCount ? `异常 ${errCount} 次` : '',
    lastHttp ? `最后响应 HTTP ${lastHttp}${lastPayload ? ` ${lastPayload}` : ''}` : '',
    lastErr ? `错误：${lastErr}` : '',
  ].filter(Boolean).join(' · ')

  if (verify === 'init_failed') {
    return { title: 'Google 验证监控未启动', note: err || 'JjY9N 未返回有效会话', tone: 'warn' }
  }
  if (verify === 'ok') {
    const wcErr = typeof e.detail?.wcuxue_error === 'string' ? e.detail.wcuxue_error : ''
    const base = wcErr ? `短信已到达，wcuxue 收尾异常（${wcErr}）` : `已调用 wcuxue 收尾${elapsed}`
    const settled = e.to_status === 'success' ? '扣除 1 次' : ''
    return {
      title: 'Google 验证已确认',
      note: [loc, base, polls ? `轮询 ${polls} 次` : '', settled].filter(Boolean).join(' · '),
      tone: 'ok',
    }
  }
  if (verify === 'wcuxue_failed') {
    const wcErr = typeof e.detail?.wcuxue_error === 'string' ? e.detail.wcuxue_error : ''
    return {
      title: 'Google 验证收尾失败',
      note: [loc, wcErr || err, '次数已退回'].filter(Boolean).join(' · '),
      tone: 'bad',
    }
  }
  if (verify === 'invalid') {
    const refunded = e.to_status === 'failed' ? '次数已退回' : ''
    return {
      title: 'Google 验证会话失效',
      note: [loc, `对方返回回退态或会话失效${elapsed}`, pollMeta, refunded].filter(Boolean).join(' · '),
      tone: e.to_status === 'failed' ? 'bad' : 'warn',
    }
  }
  if (verify === 'timeout') {
    const refunded = e.to_status === 'failed' ? '次数已退回' : ''
    return {
      title: 'Google 验证轮询超时',
      note: [loc, pollMeta || '超时未收到到达确认', refunded].filter(Boolean).join(' · '),
      tone: e.to_status === 'failed' ? 'bad' : 'warn',
    }
  }

  switch (e.to_status) {
    case 'pending':
      if (!e.from_status) return { title: '已提交，等待解析', note: '冻结 1 次', tone: 'dim' }
      return { title: '重新等待解析', note: `${actorLabel[e.actor_type] ?? ''}手动重试，重新冻结 1 次`, tone: 'dim' }
    case 'queued':
      if (!e.from_status) return { title: '已提交', note: '冻结 1 次', tone: 'dim' }
      if (e.from_status === 'pending') {
        return { title: '链接解析完成，进入排队', note: phone ? `目标号码 ${phone}` : '', tone: 'dim' }
      }
      if (e.from_status === 'sending') {
        return { title: `发送失败，换卡重试（第 ${e.detail?.retry ?? ''} 次）`, note: [loc, err].filter(Boolean).join(' · '), tone: 'warn' }
      }
      if (e.from_status === 'assigned') {
        const why = e.detail?.reason === 'device_offline' ? '设备离线' : '设备未在规定时间内接单'
        return { title: `${why}，退回排队`, note: loc, tone: 'warn' }
      }
      return { title: '重新排队', note: `${actorLabel[e.actor_type] ?? ''}手动重试，重新冻结 1 次`, tone: 'dim' }
    case 'assigned':
      return { title: '已派发', note: loc, tone: 'doing' }
    case 'sending':
      return { title: '设备已接单，发送中', note: loc, tone: 'doing' }
    case 'verifying':
      return { title: '短信已发出，等待 Google 验证', note: [loc, '等待对方确认到达'].filter(Boolean).join(' · '), tone: 'doing' }
    case 'success':
      return { title: '发送成功', note: [loc, '扣除 1 次'].filter(Boolean).join(' · '), tone: 'ok' }
    case 'failed':
      if (e.from_status === 'pending') {
        return { title: '链接解析失败', note: [err, '次数已退回'].filter(Boolean).join(' · '), tone: 'bad' }
      }
      if (e.from_status === 'verifying') {
        return { title: 'Google 验证失败', note: [loc, err, '次数已退回'].filter(Boolean).join(' · '), tone: 'bad' }
      }
      return { title: '发送失败', note: [loc, err, '次数已退回'].filter(Boolean).join(' · '), tone: 'bad' }
    case 'expired':
      return { title: '超时无人接单，已过期', note: '次数已退回', tone: 'warn' }
    case 'cancelled':
      return { title: '已取消', note: `${actorLabel[e.actor_type] ?? ''}操作，次数已退回`, tone: 'dim' }
    default: {
      const st = e.to_status as string
      return { title: st, note: loc, tone: 'dim' }
    }
  }
}

const items = computed(() => [...props.detail.events].reverse().map((e) => ({ e, ...describe(e) })))
const st = computed(() => taskStatus[t.value.status])
</script>

<template>
  <div class="sect">
    <div class="kv"><span>任务号</span><span class="mono">{{ t.task_no }}</span></div>
    <div class="kv"><span>状态</span><span><StatusBadge :tone="st.tone" :label="st.label" /></span></div>
    <div class="kv"><span>链接</span><span><a :href="t.source_url" target="_blank" rel="noopener" class="mono url">{{ t.source_url }}</a></span></div>
    <div v-if="t.target_phone" class="kv"><span>目标号码</span><span class="mono">{{ t.target_phone }}</span></div>
    <div v-if="t.content" class="kv"><span>短信内容</span><span class="sms-content">{{ t.content }}</span></div>
    <div v-if="showDevices" class="kv"><span>卡密</span><span class="mono">{{ t.card_code }}</span></div>
    <div v-if="showDevices && t.device_name" class="kv"><span>设备 / SIM</span><span>{{ t.device_name }} / <span class="mono">{{ t.sim_phone || '号码未知' }}</span></span></div>
    <div v-if="t.attempt > 0" class="kv"><span>重试</span><span>{{ t.attempt }} / {{ t.max_retry }}</span></div>
    <div v-if="t.fail_reason" class="kv"><span>失败原因</span><span style="color: var(--bad)">{{ t.fail_reason }}</span></div>
    <div class="kv"><span>提交时间</span><span class="mono">{{ fullTime(t.created_at) }}</span></div>
    <div v-if="t.finished_at" class="kv"><span>完成时间</span><span class="mono">{{ fullTime(t.finished_at) }}</span></div>
  </div>
  <div class="tl-head"><h2>处理记录</h2></div>
  <ol class="timeline">
    <li v-for="{ e, title, note, tone } in items" :key="e.id" class="tl-item">
      <span class="tl-dot" :class="tone">
        <Icon v-if="tone === 'ok'" name="check" :size="11" />
        <Icon v-else-if="tone === 'bad'" name="x" :size="11" />
      </span>
      <div class="tl-body">
        <strong>{{ title }}</strong>
        <small>{{ fullTime(e.created_at) }}<template v-if="note"> · {{ note }}</template></small>
      </div>
    </li>
  </ol>
</template>

<style scoped>
.sect { padding: 12px 18px; border-bottom: 1px solid var(--line); }
.url { font-size: 12px; }
.sms-content { white-space: pre-wrap; }
.tl-head { padding: 14px 18px 4px; }
.timeline { list-style: none; margin: 0; padding: 0 18px 18px; }
.tl-item { display: flex; gap: 12px; padding: 9px 0; position: relative; }
.tl-item:not(:last-child)::before { content: ''; position: absolute; left: 10px; top: 32px; bottom: -4px; width: 1px; background: var(--line); }
.tl-dot { width: 21px; height: 21px; border-radius: 50%; border: 2px solid var(--line); display: grid; place-items: center; background: var(--card); flex-shrink: 0; z-index: 1; }
.tl-dot.ok { border-color: var(--ok); color: var(--ok); }
.tl-dot.doing { border-color: var(--doing); }
.tl-dot.bad { border-color: var(--bad); color: var(--bad); }
.tl-dot.warn { border-color: var(--warn); }
.tl-body { font-size: 13px; padding-top: 1px; min-width: 0; }
.tl-body strong { color: var(--ink); font-weight: 600; display: block; }
.tl-body small { display: block; margin-top: 2px; overflow-wrap: anywhere; }
</style>
