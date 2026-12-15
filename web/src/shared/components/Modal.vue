<script setup lang="ts">
import { onBeforeUnmount, watch } from 'vue'
import Icon from './Icon.vue'

const props = defineProps<{ open: boolean; title: string; width?: number }>()
const emit = defineEmits<{ close: [] }>()

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}
watch(() => props.open, (v) => {
  if (v) document.addEventListener('keydown', onKey)
  else document.removeEventListener('keydown', onKey)
}, { immediate: true })
onBeforeUnmount(() => document.removeEventListener('keydown', onKey))
</script>

<template>
  <Teleport to="body">
    <Transition name="modal">
      <div v-if="open" class="overlay" @mousedown.self="emit('close')">
        <div class="modal" role="dialog" aria-modal="true" :aria-label="title" :style="{ width: `${width ?? 420}px` }">
          <div class="mhead">
            <h2>{{ title }}</h2>
            <button class="close" aria-label="关闭" @click="emit('close')"><Icon name="x" :size="18" /></button>
          </div>
          <div class="mbody"><slot /></div>
          <div v-if="$slots.footer" class="mfoot"><slot name="footer" /></div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.overlay {
  position: fixed; z-index: 60; inset: 0; background: var(--overlay); display: flex; align-items: center;
  justify-content: center; padding: 16px; backdrop-filter: blur(2px);
}
.modal { max-width: 100%; max-height: 88dvh; overflow: auto; background: var(--card); box-shadow: var(--shadow-pop); border-radius: 14px; }
.mhead { padding: 14px 18px; border-bottom: 1px solid var(--line); display: flex; align-items: center; justify-content: space-between; position: sticky; top: 0; background: var(--card); z-index: 1; }
.mhead h2 { font-size: 16px; }
.close { color: var(--muted); width: 28px; height: 28px; border-radius: 6px; }
.close:hover { background: var(--pri4); color: var(--ink); }
.mbody { padding: 18px; }
.mfoot { display: flex; justify-content: flex-end; gap: 8px; padding: 12px 18px; border-top: 1px solid var(--line); }
.modal-enter-active, .modal-leave-active { transition: opacity .15s; }
.modal-enter-active .modal, .modal-leave-active .modal { transition: transform .15s; }
.modal-enter-from, .modal-leave-to { opacity: 0; }
.modal-enter-from .modal, .modal-leave-to .modal { transform: translateY(8px); }
</style>
