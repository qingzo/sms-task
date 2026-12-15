<script setup lang="ts">
import { onBeforeUnmount, watch } from 'vue'
import Icon from './Icon.vue'

const props = defineProps<{ open: boolean; title: string }>()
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
    <Transition name="drawer">
      <div v-if="open" class="wrap">
        <div class="bg" @click="emit('close')" />
        <aside class="drawer" role="dialog" aria-modal="true" :aria-label="title">
          <div class="dhead">
            <h2>{{ title }}</h2>
            <button class="close" aria-label="关闭" @click="emit('close')"><Icon name="x" :size="18" /></button>
          </div>
          <slot />
        </aside>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.wrap { position: fixed; inset: 0; z-index: 60; }
.bg { position: absolute; inset: 0; background: var(--overlay); backdrop-filter: blur(2px); }
.drawer {
  position: absolute; right: 0; top: 0; bottom: 0; width: 440px; max-width: 100%; background: var(--card);
  box-shadow: -8px 0 40px #0b24331a; overflow-y: auto; padding-bottom: env(safe-area-inset-bottom, 0px);
}
.dhead { padding: 14px 18px; border-bottom: 1px solid var(--line); display: flex; align-items: center; justify-content: space-between; position: sticky; top: 0; background: var(--card); z-index: 1; }
.dhead h2 { font-size: 16px; }
.close { color: var(--muted); width: 28px; height: 28px; border-radius: 6px; }
.close:hover { background: var(--pri4); color: var(--ink); }
.drawer-enter-active, .drawer-leave-active { transition: opacity .2s; }
.drawer-enter-active .drawer, .drawer-leave-active .drawer { transition: transform .2s ease; }
.drawer-enter-from, .drawer-leave-to { opacity: 0; }
.drawer-enter-from .drawer, .drawer-leave-to .drawer { transform: translateX(100%); }
</style>
