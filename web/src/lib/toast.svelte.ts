// A short notification in a corner of the screen, drawn by Toast.svelte.
export const toast = $state<{ message: string; id: number }>({ message: '', id: 0 })

let timer: ReturnType<typeof setTimeout> | undefined

export function showToast(message: string, ms = 2500) {
  clearTimeout(timer)
  toast.message = message
  toast.id++
  timer = setTimeout(() => (toast.message = ''), ms)
}
