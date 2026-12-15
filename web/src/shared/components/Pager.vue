<script setup lang="ts">
import { computed } from 'vue'
import Icon from './Icon.vue'

const props = defineProps<{ page: number; size: number; total: number }>()
const emit = defineEmits<{ 'update:page': [number] }>()

const pages = computed(() => Math.max(1, Math.ceil(props.total / props.size)))
// At most 5 page buttons, centred on the current page.
const window = computed(() => {
  const n = pages.value
  const start = Math.max(1, Math.min(props.page - 2, n - 4))
  return Array.from({ length: Math.min(5, n) }, (_, i) => start + i)
})
</script>

<template>
  <div class="pager between">
    <small>共 {{ total }} 条</small>
    <div v-if="pages > 1" class="row" style="gap: 4px">
      <button class="pgb" :disabled="page <= 1" aria-label="上一页" @click="emit('update:page', page - 1)"><Icon name="chevl" :size="12" /></button>
      <button v-for="p in window" :key="p" class="pgb" :class="{ on: p === page }" @click="emit('update:page', p)">{{ p }}</button>
      <button class="pgb" :disabled="page >= pages" aria-label="下一页" @click="emit('update:page', page + 1)"><Icon name="chevr" :size="12" /></button>
    </div>
  </div>
</template>
