import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export type Tone = 'neutral' | 'success' | 'warning' | 'danger' | 'info' | 'primary'

const toneClass: Record<Tone, string> = {
  neutral: 'border-border bg-muted/60 text-muted-foreground',
  success: 'border-success/25 bg-success/10 text-success',
  warning: 'border-warning/25 bg-warning/10 text-warning',
  danger: 'border-destructive/25 bg-destructive/10 text-destructive',
  info: 'border-info/25 bg-info/10 text-info',
  primary: 'border-primary/25 bg-primary/10 text-primary'
}

const dotClass: Record<Tone, string> = {
  neutral: 'bg-muted-foreground',
  success: 'bg-success',
  warning: 'bg-warning',
  danger: 'bg-destructive',
  info: 'bg-info',
  primary: 'bg-primary'
}

export function Badge({
  tone = 'neutral',
  dot,
  children,
  className
}: {
  tone?: Tone
  dot?: boolean
  children: ReactNode
  className?: string
}) {
  return (
    <span
      className={cn(
        'inline-flex h-5.5 items-center gap-1.5 rounded-md border px-1.5 text-[11px] font-medium whitespace-nowrap',
        toneClass[tone],
        className
      )}
    >
      {dot ? <span className={cn('size-1.5 rounded-full', dotClass[tone])} aria-hidden /> : null}
      {children}
    </span>
  )
}

/** Map backend status strings to a colour tone. */
export function statusTone(status?: string | null): Tone {
  const value = (status ?? '').toLowerCase()
  if (!value) return 'neutral'
  if (/(run|active|enabled|success|available|healthy|online|up|connected|completed|正常|运行)/.test(value)) return 'success'
  if (/(pending|queued|creating|provisioning|starting|warning|degraded|partial|等待|进行)/.test(value)) return 'warning'
  if (/(error|fail|stop|disabled|down|terminated|deleted|offline|异常|失败|停止)/.test(value)) return 'danger'
  if (/(info|working|updating|正在)/.test(value)) return 'info'
  return 'neutral'
}
