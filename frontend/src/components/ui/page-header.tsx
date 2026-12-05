import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

interface PageHeaderProps {
  title: ReactNode
  description?: ReactNode
  meta?: ReactNode
  actions?: ReactNode
  className?: string
}

export function PageHeader({ title, description, meta, actions, className }: PageHeaderProps) {
  return (
    <div className={cn('flex flex-col gap-4 pb-5 sm:flex-row sm:items-start sm:justify-between', className)}>
      <div className="min-w-0 space-y-1">
        <h1 className="text-[19px] leading-tight font-semibold tracking-tight text-foreground">{title}</h1>
        {description ? <p className="max-w-2xl text-[13px] text-muted-foreground">{description}</p> : null}
        {meta ? <div className="flex flex-wrap items-center gap-x-3 gap-y-1 pt-1 text-[12px] text-muted-foreground">{meta}</div> : null}
      </div>
      {actions ? <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div> : null}
    </div>
  )
}
