<script setup lang="ts">
import Icon from './Icon.vue'
import Modal from './Modal.vue'
import { confirmState, settleConfirm, toasts } from '../feedback'
</script>

<template>
  <Teleport to="body">
    <div class="toasts" aria-live="polite">
      <TransitionGroup name="toast">
        <div v-for="t in toasts" :key="t.id" class="toast" :class="{ error: t.error }">
          <Icon :name="t.error ? 'alert' : 'check'" :size="16" />{{ t.text }}
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
  <Modal :open="confirmState.open" :title="confirmState.opts.title" :width="380" @close="settleConfirm(false)">
    <p class="msg">{{ confirmState.opts.message }}</p>
    <template #footer>
      <button class="btn" @click="settleConfirm(false)">取消</button>
      <button class="btn" :class="confirmState.opts.danger ? 'danger' : 'primary'" @click="settleConfirm(true)">
        {{ confirmState.opts.okText ?? '确定' }}
      </button>
    </template>
  </Modal>
</template>

<style scoped>
.toasts {
  position: fixed; z-index: 100; left: 50%; bottom: calc(24px + env(safe-area-inset-bottom, 0px)); transform: translateX(-50%);
  display: grid; gap: 8px; justify-items: center; pointer-events: none; width: max-content; max-width: 90vw;
}
.toast {
  background: var(--card); border: 1px solid var(--line); display: flex; align-items: center; gap: 8px;
  padding: 10px 16px; border-radius: 9px; box-shadow: 0 6px 24px #142f4518; font-size: 13px;
}
.toast svg { color: var(--ok); }
.toast.error svg { color: var(--bad); }
.toast-enter-active, .toast-leave-active { transition: all .18s; }
.toast-enter-from, .toast-leave-to { opacity: 0; transform: translateY(6px); }
.msg { font-size: 14px; color: var(--sec); line-height: 1.65; white-space: pre-line; }
</style>
