// A promise-based replacement for window.confirm, drawn by ConfirmDialog.svelte. The desktop
// webview (Wails) blocks the native dialogs, so every confirmation goes through here.
export type Choice = { value: string; label: string; danger?: boolean }

type Request = { title: string; message: string; choices: Choice[]; resolve: (value: string | null) => void }

export const confirmState = $state<{ current: Request | null }>({ current: null })

// choose resolves to the value of the picked choice, or null when the dialog is dismissed.
export function choose(title: string, message: string, choices: Choice[]): Promise<string | null> {
  return new Promise((resolve) => {
    confirmState.current?.resolve(null)
    confirmState.current = { title, message, choices, resolve }
  })
}

export async function confirmAction(message: string, opts: { title?: string; confirmLabel?: string; danger?: boolean } = {}): Promise<boolean> {
  const picked = await choose(opts.title ?? 'Confirmar', message, [
    { value: 'yes', label: opts.confirmLabel ?? 'Aceptar', danger: opts.danger },
  ])
  return picked === 'yes'
}
