import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

interface PanelProps {
  title?: ReactNode
  description?: ReactNode
  actions?: ReactNode
  icon?: ReactNode
  children: ReactNode
  className?: string
  bodyClassName?: string
  flush?: boolean
}

/** Bordered surface with a compact header. The one card shell used across the panel. */
export function Panel({ title, description, actions, icon, children, className, bodyClassName, flush }: PanelProps) {
  return (
    <section className={cn('overflow-hidden rounded-xl border border-border bg-card', className)}>
      {title || actions ? (
        <header className="flex min-h-12 items-center gap-3 border-b border-border px-4 py-2.5">
          {icon ? <span className="grid size-7 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground">{icon}</span> : null}
          <div className="min-w-0 flex-1">
            {title ? <h2 className="truncate text-[13.5px] font-medium text-foreground">{title}</h2> : null}
            {description ? <p className="truncate text-[12px] text-muted-foreground">{description}</p> : null}
          </div>
          {actions ? <div className="flex shrink-0 items-center gap-1.5">{actions}</div> : null}
        </header>
      ) : null}
      <div className={cn(flush ? '' : 'p-4', bodyClassName)}>{children}</div>
    </section>
  )
}
