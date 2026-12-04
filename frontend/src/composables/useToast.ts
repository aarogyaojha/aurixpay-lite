/**
 * Reactive toast notification composable for transient feedback across customer views.
 */
import { readonly, ref } from 'vue'

/** Visual severity variant for toast notifications. */
export type ToastVariant = 'success' | 'error' | 'info'

/** Single toast message displayed in ToastContainer. */
export interface ToastItem {
  id: number
  message: string
  variant: ToastVariant
}

const toasts = ref<ToastItem[]>([])
let nextToastId = 1

/**
 * Exposes reactive toast state and helpers to show or dismiss transient notifications.
 */
export function useToast() {
  /** Adds a toast notification and automatically dismisses it after durationMs. */
  function show(message: string, variant: ToastVariant = 'info', durationMs = 4000): number {
    const id = nextToastId++
    toasts.value.push({ id, message, variant })
    if (durationMs > 0) {
      setTimeout(() => {
        dismiss(id)
      }, durationMs)
    }
    return id
  }

  /** Removes a toast by ID. */
  function dismiss(id: number): void {
    toasts.value = toasts.value.filter((item) => item.id !== id)
  }

  return {
    toasts: readonly(toasts),
    show,
    dismiss,
  }
}
