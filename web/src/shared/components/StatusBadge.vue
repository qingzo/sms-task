<script setup lang="ts">
import type { Tone } from '../format'

defineProps<{ tone: Tone; label: string; xs?: boolean }>()
</script>

<template>
  <span class="badge" :class="[tone, { xs }]"><span class="dot" />{{ label }}</span>
</template>
