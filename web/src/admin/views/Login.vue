<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import Logo from '@/shared/components/Logo.vue'
import { ADMIN_TOKEN, adminApi, errMsg } from '@/shared/api'

const router = useRouter()
const username = ref('')
const password = ref('')
const error = ref('')
const busy = ref(false)

async function submit() {
  if (!username.value || !password.value) {
    error.value = '请输入用户名和密码'
    return
  }
  busy.value = true
  error.value = ''
  try {
    const r = await adminApi.post<{ token: string; admin: { username: string } }>('/login', {
      username: username.value.trim(),
      password: password.value,
    })
    localStorage.setItem(ADMIN_TOKEN, r.token)
    localStorage.setItem('admin_name', r.admin.username)
    router.replace('/overview')
  } catch (e) {
    error.value = errMsg(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="login-wrap">
    <form class="login panel" @submit.prevent="submit">
      <div class="center"><Logo :size="30" /></div>
      <div class="center head">
        <h1>管理端登录</h1>
        <small>卡密、任务与设备管理</small>
      </div>
      <label class="field">用户名
        <input id="admin-user" v-model="username" autocomplete="username" autofocus />
      </label>
      <label class="field">密码
        <input id="admin-pass" v-model="password" type="password" autocomplete="current-password" />
      </label>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <button class="btn primary lg block" type="submit" :disabled="busy">{{ busy ? '登录中…' : '登录' }}</button>
    </form>
  </div>
</template>

<style scoped>
.login-wrap {
  min-height: 100dvh; display: grid; place-items: center; padding: 16px;
  background: radial-gradient(ellipse at 8% 25%, var(--soft), transparent 55%),
    radial-gradient(ellipse at 95% 95%, var(--pri3), transparent 55%), var(--bg);
}
.login { width: 380px; max-width: 100%; padding: 32px; display: grid; gap: 16px; box-shadow: 0 12px 50px #0d505810; }
.center { display: flex; justify-content: center; }
.head { flex-direction: column; align-items: center; gap: 4px; }
.field input { height: 42px; }
.error { color: var(--bad); font-size: 13px; background: var(--bad-bg); padding: 8px 12px; border-radius: 7px; }
</style>
