<script setup lang="ts">
// Line icons from the prototype, drawn on a 20×20 grid.
const paths: Record<string, string> = {
  grid: '<rect x="2" y="2" width="7" height="7" rx="1.5"/><rect x="11" y="2" width="7" height="7" rx="1.5"/><rect x="2" y="11" width="7" height="7" rx="1.5"/><rect x="11" y="11" width="7" height="7" rx="1.5"/>',
  list: '<rect x="2" y="2" width="16" height="16" rx="2"/><path d="M6 7h8M6 10h8M6 13h5"/>',
  card: '<rect x="2" y="4" width="16" height="12" rx="2"/><path d="M2 8h16M6 12h3"/>',
  phone: '<rect x="5" y="1.5" width="10" height="17" rx="2"/><circle cx="10" cy="15.5" r=".9"/>',
  sim: '<path d="M6 2h6l4 4v11a1 1 0 01-1 1H6a1 1 0 01-1-1V3a1 1 0 011-1z"/><rect x="7.5" y="9" width="5" height="6" rx=".8"/>',
  gear: '<circle cx="10" cy="10" r="3"/><path d="M10 1v3m0 12v3M1 10h3m12 0h3M3.5 3.5l2 2m9 9 2 2M16.5 3.5l-2 2m-9 9-2 2"/>',
  log: '<path d="M4 2h12a2 2 0 012 2v14l-3-2-3 2-3-2-3 2V4a2 2 0 012-2z"/><path d="M7 7h6M7 10h4"/>',
  send: '<path d="M4 10h12M12 6l4 4-4 4"/>',
  link: '<path d="M8.5 11.5a3.5 3.5 0 005 0l2.5-2.5a3.5 3.5 0 00-5-5l-1 1"/><path d="M11.5 8.5a3.5 3.5 0 00-5 0L4 11a3.5 3.5 0 005 5l1-1"/>',
  search: '<circle cx="9" cy="9" r="6"/><path d="M14 14l4 4"/>',
  plus: '<path d="M10 4v12M4 10h12"/>',
  check: '<path d="M5 10l3 3 7-7"/>',
  x: '<path d="M5 5l10 10M15 5L5 15"/>',
  clock: '<circle cx="10" cy="10" r="8"/><path d="M10 6v4l3 2"/>',
  alert: '<circle cx="10" cy="10" r="8"/><path d="M10 6v5M10 14v.01"/>',
  chevl: '<path d="M12 4l-6 6 6 6"/>',
  chevr: '<path d="M8 4l6 6-6 6"/>',
  copy: '<rect x="7" y="7" width="10" height="10" rx="2"/><path d="M13 7V5a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2"/>',
  refresh: '<path d="M16 10a6 6 0 11-1.8-4.3M16 3v3.5h-3.5"/>',
  logout: '<path d="M8 17H5a2 2 0 01-2-2V5a2 2 0 012-2h3M13 14l4-4-4-4M17 10H8"/>',
  wallet: '<rect x="2" y="5" width="16" height="12" rx="2"/><path d="M14 11h1M2 8h16M5 5V4a1 1 0 011-1h8"/>',
  inbox: '<path d="M2 11l2.5-7h11L18 11v5a1 1 0 01-1 1H3a1 1 0 01-1-1v-5z"/><path d="M2 11h4.5l1.5 2h4l1.5-2H18"/>',
  key: '<circle cx="6.5" cy="13.5" r="3.5"/><path d="M9 11l8-8M14 6l2 2M12 8l1.5 1.5"/>',
  edit: '<path d="M13 3l4 4-9.5 9.5H3.5v-4L13 3z"/>',
  trash: '<path d="M3 5h14M8 5V3h4v2M5 5l1 12h8l1-12"/>',
  bolt: '<path d="M11 2L4 11h5l-1 7 7-9h-5l1-7z"/>',
}

defineProps<{ name: string; size?: number }>()
</script>

<template>
  <svg :width="size ?? 16" :height="size ?? 16" viewBox="0 0 20 20" fill="none" stroke="currentColor"
    stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" v-html="paths[name]" />
</template>
