import { useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { toast } from '@/lib/toast'
import { copyToClipboard, cn } from '@/lib/utils'

interface CopyValueProps {
  value: string
  display?: string
  label?: string
  className?: string
}

export function CopyValue({ value, display, label = '复制', className }: CopyValueProps) {
  const [copied, setCopied] = useState(false)

  const copy = async (event: React.MouseEvent) => {
    event.stopPropagation()
    try {
      await copyToClipboard(value)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1400)
    } catch {
      toast.error('复制失败，请手动选择文本')
    }
  }

  return (
    <span className={cn('inline-flex min-w-0 items-center gap-1', className)}>
      <span className="mono-value truncate text-foreground select-all">{display ?? value}</span>
      <button
        type="button"
        aria-label={label}
        onClick={copy}
        className="grid size-5 shrink-0 place-items-center rounded text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
      >
        {copied ? <Check className="size-3 text-success" /> : <Copy className="size-3" />}
      </button>
    </span>
  )
}
