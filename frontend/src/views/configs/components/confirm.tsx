import { useCallback, useRef, useState, type ReactNode } from 'react'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

interface ConfirmOptions {
  title?: ReactNode
  confirmLabel?: string
  destructive?: boolean
}

/**
 * 以 Promise 形式弹出确认对话框：内部使用受控的 AlertDialog（ConfirmDialog），
 * 保持等待结果后再继续动作的行为。
 */
export function useConfirm(): [(message: string, options?: ConfirmOptions) => Promise<boolean>, ReactNode] {
  const [pending, setPending] = useState<{ message: string; options: ConfirmOptions } | null>(null)
  const resolver = useRef<((confirmed: boolean) => void) | null>(null)

  const ask = useCallback((message: string, options: ConfirmOptions = {}) => {
    return new Promise<boolean>(resolve => {
      resolver.current = resolve
      setPending({ message, options })
    })
  }, [])

  const settle = useCallback((confirmed: boolean) => {
    const resolve = resolver.current
    resolver.current = null
    setPending(null)
    resolve?.(confirmed)
  }, [])

  const dialog = (
    <ConfirmDialog
      open={pending !== null}
      onOpenChange={open => {
        if (!open) settle(false)
      }}
      title={pending?.options.title ?? '确认操作'}
      description={pending?.message}
      confirmLabel={pending?.options.confirmLabel ?? '确认'}
      destructive={pending?.options.destructive}
      onConfirm={() => settle(true)}
    />
  )

  return [ask, dialog]
}
