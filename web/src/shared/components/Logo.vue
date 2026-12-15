<script setup lang="ts">
defineProps<{ size?: number }>()
const id = `lg${Math.random().toString(36).slice(2, 8)}`
</script>

<template>
  <span class="logo">
    <svg :width="size ?? 24" :height="size ?? 24" viewBox="0 0 40 40" aria-hidden="true">
      <defs>
        <linearGradient :id="id" x1="0" x2=".85" y2="1">
          <stop stop-color="#7BA4FF" /><stop offset="1" stop-color="#4361EE" />
        </linearGradient>
      </defs>
      <path d="M16 4h8L11 36H1z" :fill="`url(#${id})`" />
      <path d="M16 4h8l15 32H29z" fill="#3651D4" />
      <path d="M16 4h8l-4 10z" fill="#2A3FBB" />
      <rect x="16.5" y="25" width="7" height="7" rx="1.5" fill="#6B8AFF" />
    </svg>
    <span>AntCode</span>
  </span>
</template>

<style scoped>
.logo { display: inline-flex; align-items: center; gap: 7px; font: 800 18px/1 var(--f); letter-spacing: -.6px; color: var(--ink); white-space: nowrap; }
</style>
