import { onBeforeUnmount, onMounted } from 'vue'

/** Runs `fn` on mount and then every `ms`, skipping ticks while the tab is hidden. */
export function usePolling(fn: () => unknown, ms: number) {
  let timer = 0
  const tick = () => {
    if (document.visibilityState === 'visible') fn()
  }
  const onVisible = () => {
    if (document.visibilityState === 'visible') fn()
  }
  onMounted(() => {
    fn()
    timer = window.setInterval(tick, ms)
    document.addEventListener('visibilitychange', onVisible)
  })
  onBeforeUnmount(() => {
    clearInterval(timer)
    document.removeEventListener('visibilitychange', onVisible)
  })
}
