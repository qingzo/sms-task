<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import Logo from '@/shared/components/Logo.vue'
import { CLIENT_TOKEN, clientApi, errMsg } from '@/shared/api'
import { formatCardCode } from '@/shared/format'

const router = useRouter()
const code = ref('')
const error = ref('')
const busy = ref(false)

function onInput(e: Event) {
  code.value = formatCardCode((e.target as HTMLInputElement).value)
}

async function submit() {
  if (code.value.replace(/-/g, '').length < 12) {
    error.value = '请输入完整的卡密'
    return
  }
  busy.value = true
  error.value = ''
  try {
    const r = await clientApi.post<{ token: string }>('/login', { code: code.value })
    localStorage.setItem(CLIENT_TOKEN, r.token)
    router.replace('/')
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
        <h1>登录</h1>
        <small>输入卡密进入工作台</small>
      </div>
      <label class="field">卡密
        <input id="card-code" :value="code" class="code" placeholder="XXXX-XXXX-XXXX" maxlength="19"
          autocomplete="off" autocapitalize="characters" spellcheck="false" autofocus @input="onInput" />
      </label>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <button class="btn primary lg block" type="submit" :disabled="busy">{{ busy ? '登录中…' : '进入工作台' }}</button>
      <small class="center">卡密由管理员提供，请妥善保管</small>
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
.center { display: flex; justify-content: center; text-align: center; }
.head { flex-direction: column; align-items: center; gap: 4px; }
.code { height: 44px; font-family: var(--m); font-size: 16px; letter-spacing: .08em; text-align: center; }
.error { color: var(--bad); font-size: 13px; background: var(--bad-bg); padding: 8px 12px; border-radius: 7px; }
</style>
