<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Icon from '@/shared/components/Icon.vue'
import Logo from '@/shared/components/Logo.vue'
import Modal from '@/shared/components/Modal.vue'
import { ADMIN_TOKEN, adminApi, errMsg } from '@/shared/api'
import { toast } from '@/shared/feedback'
import type { Dashboard } from '@/shared/types'

const router = useRouter()
const route = useRoute()
const username = localStorage.getItem('admin_name') || 'admin'

const nav = [
  { to: '/overview', label: '概览', icon: 'grid' },
  { to: '/tasks', label: '任务', icon: 'list' },
  { to: '/cards', label: '卡密', icon: 'card' },
  { to: '/devices', label: '设备', icon: 'phone' },
  { to: '/settings', label: '设置', icon: 'gear' },
  { to: '/logs', label: '日志', icon: 'log' },
]

// Header status: queue depth on the task tab, phones waiting for approval on the
// device tab, and live phone count, refreshed every 15s.
const queued = ref(0)
const waiting = ref(0)
const online = ref<{ on: number; total: number } | null>(null)
let timer = 0
async function refresh() {
  try {
    const d = await adminApi.get<Dashboard>('/dashboard')
    queued.value = d.stats.queued_tasks
    waiting.value = d.stats.waiting_devices
    online.value = { on: d.stats.online_devices, total: d.stats.total_devices }
  } catch {
    online.value = null
  }
}
onMounted(() => {
  refresh()
  timer = window.setInterval(refresh, 15000)
})
// Pages change counts (new tasks, devices), so refresh the header on navigation too.
watch(() => route.path, refresh)
onBeforeUnmount(() => clearInterval(timer))

function logout() {
  localStorage.removeItem(ADMIN_TOKEN)
  router.push('/login')
}

const pw = reactive({ open: false, old: '', next: '', again: '', busy: false, error: '' })
function openPw() {
  Object.assign(pw, { open: true, old: '', next: '', again: '', error: '' })
}
async function submitPw() {
  if (!pw.old) { pw.error = '请输入当前密码'; return }
  if (pw.next.length < 8) { pw.error = '新密码至少 8 位'; return }
  if (pw.next !== pw.again) { pw.error = '两次输入的新密码不一致'; return }
  pw.busy = true
  pw.error = ''
  try {
    await adminApi.post('/password', { old_password: pw.old, new_password: pw.next })
    pw.open = false
    toast('密码已修改')
  } catch (e) {
    pw.error = errMsg(e)
  } finally {
    pw.busy = false
  }
}
</script>

<template>
  <header>
    <div class="topbar">
      <RouterLink to="/overview" class="brand"><Logo /></RouterLink>
      <nav class="pagenav">
        <RouterLink v-for="n in nav" :key="n.to" :to="n.to" active-class="on">
          <Icon :name="n.icon" :size="15" />{{ n.label }}
          <span v-if="n.to === '/tasks' && queued > 0" class="cnt" :title="`${queued} 个任务排队中`">{{ queued }}</span>
          <span v-if="n.to === '/devices' && waiting > 0" class="cnt" :title="`${waiting} 台手机等待接入`">{{ waiting }}</span>
        </RouterLink>
      </nav>
      <div class="account">
        <span v-if="online" class="live" :title="`在线设备 ${online.on} / ${online.total}`">
          <span :class="online.on > 0 ? 'dot-on' : 'dot-off'" />
          <span class="live-text">{{ online.on }}/{{ online.total }} 台在线</span>
        </span>
        <button class="me" title="修改密码" @click="openPw">
          <span class="avatar">管</span>
          <span class="uname">{{ username }}</span>
        </button>
        <button class="logout" title="退出登录" aria-label="退出登录" @click="logout"><Icon name="logout" :size="16" /></button>
      </div>
    </div>
  </header>
  <Modal :open="pw.open" title="修改密码" :width="380" @close="pw.open = false">
    <form class="form" @submit.prevent="submitPw">
      <label class="field">当前密码<input id="pw-old" v-model="pw.old" type="password" autocomplete="current-password" /></label>
      <label class="field">新密码<input id="pw-new" v-model="pw.next" type="password" autocomplete="new-password" /><span class="hint">至少 8 位</span></label>
      <label class="field">再次输入新密码<input id="pw-again" v-model="pw.again" type="password" autocomplete="new-password" /></label>
      <p v-if="pw.error" class="pw-err" role="alert">{{ pw.error }}</p>
      <button type="submit" hidden />
    </form>
    <template #footer>
      <button class="btn" @click="pw.open = false">取消</button>
      <button class="btn primary" :disabled="pw.busy" @click="submitPw">保存</button>
    </template>
  </Modal>
  <main class="shell">
    <RouterView />
  </main>
</template>

<style scoped>
header { background: var(--card); border-bottom: 1px solid var(--line); position: sticky; top: env(safe-area-inset-top, 0px); z-index: 50; }
.shell, .topbar {
  padding-left: max(16px, env(safe-area-inset-left, 0px));
  padding-right: max(16px, env(safe-area-inset-right, 0px));
}
.topbar { max-width: 1172px; margin: 0 auto; height: 52px; display: flex; align-items: center; gap: 8px; }
.brand { display: flex; }
.pagenav { display: flex; gap: 24px; height: 100%; align-items: stretch; margin-left: 28px; }
.pagenav a { position: relative; color: var(--sec); font-size: 14px; display: inline-flex; align-items: center; gap: 6px; font-weight: 500; white-space: nowrap; }
.pagenav a:hover, .pagenav a.on { color: var(--pri); }
.pagenav a.on { font-weight: 650; }
.pagenav a.on::after {
  content: ''; position: absolute; bottom: 0; left: 50%; transform: translateX(-50%);
  width: 65%; max-width: 40px; height: 2.5px; background: var(--pri); border-radius: 2px 2px 0 0;
}
.cnt { font-size: 10px; border-radius: 8px; padding: 1px 5px; font-weight: 650; color: var(--pri); background: var(--soft); }
.account { margin-left: auto; display: flex; align-items: center; gap: 10px; }
.live { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--sec); padding: 3px 9px; border: 1px solid var(--line); border-radius: 14px; }
.avatar { width: 28px; height: 28px; border-radius: 50%; display: grid; place-items: center; font-weight: 600; font-size: 11px; background: linear-gradient(135deg, #DCEFFF, #DCE1FF); color: #345BE3; }
.uname { font-size: 12px; font-weight: 500; }
.me { gap: 8px; padding: 2px 8px 2px 2px; border-radius: 16px; }
.me:hover { background: var(--pri4); }
.pw-err { color: var(--bad); font-size: 13px; background: var(--bad-bg); padding: 8px 12px; border-radius: 7px; }
.logout { width: 28px; height: 28px; border-radius: 6px; color: var(--muted); }
.logout:hover { background: var(--pri4); color: var(--ink); }
.shell { display: block; }
@media (max-width: 860px) {
  .topbar { flex-wrap: wrap; height: auto; }
  .brand { height: 46px; align-items: center; }
  .pagenav {
    order: 3; width: 100%; height: 40px; gap: 0; justify-content: space-between; margin-left: 0;
    overflow-x: auto; scrollbar-width: none; border-top: 1px solid var(--line);
  }
  .pagenav::-webkit-scrollbar { display: none; }
  .pagenav a { padding: 0 8px; font-size: 13px; }
  .uname, .live-text { display: none; }
  .live { padding: 6px; border: 0; }
}
</style>
