import { reactive } from 'vue'

export interface ToastItem {
  id: number
  text: string
  error: boolean
}

export const toasts = reactive<ToastItem[]>([])
let seq = 0

export function toast(text: string, error = false) {
  const id = ++seq
  toasts.push({ id, text, error })
  setTimeout(() => {
    const i = toasts.findIndex((t) => t.id === id)
    if (i >= 0) toasts.splice(i, 1)
  }, error ? 4000 : 2400)
}

export interface ConfirmOptions {
  title: string
  message: string
  okText?: string
  danger?: boolean
}

export const confirmState = reactive<{ open: boolean; opts: ConfirmOptions; resolve: ((ok: boolean) => void) | null }>({
  open: false,
  opts: { title: '', message: '' },
  resolve: null,
})

/** Shows the shared confirm dialog; resolves true when the user confirms. */
export function confirm(opts: ConfirmOptions): Promise<boolean> {
  confirmState.resolve?.(false)
  return new Promise((resolve) => {
    confirmState.opts = opts
    confirmState.resolve = resolve
    confirmState.open = true
  })
}

export function settleConfirm(ok: boolean) {
  confirmState.open = false
  confirmState.resolve?.(ok)
  confirmState.resolve = null
}
