import { Toaster as Sonner, toast as sonnerToast } from 'sonner'

/** 统一提示出口：底层是 sonner，调用方继续使用 toast.success / error / warning / info。 */
export const toast = {
  success: (message: string) => sonnerToast.success(message),
  error: (message: string) => sonnerToast.error(message),
  warning: (message: string) => sonnerToast.warning(message),
  info: (message: string) => sonnerToast.info(message),
  message: (message: string) => sonnerToast(message)
}

export function Toaster() {
  return (
    <Sonner
      theme="dark"
      position="top-right"
      offset={16}
      duration={3600}
      closeButton={false}
      toastOptions={{
        classNames: {
          toast:
            'group toast !rounded-lg !border !border-border !bg-popover !text-popover-foreground !shadow-[0_18px_50px_-20px_rgba(0,0,0,0.9)] !text-[13px]',
          description: '!text-muted-foreground',
          actionButton: '!bg-primary !text-primary-foreground',
          cancelButton: '!bg-muted !text-muted-foreground'
        }
      }}
    />
  )
}
