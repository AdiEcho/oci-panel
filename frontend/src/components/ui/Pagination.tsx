import { ChevronLeft, ChevronRight } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'

interface PaginationProps {
  page: number
  pageSize: number
  total: number
  onPage: (page: number) => void
  onPageSize?: (size: number) => void
  sizeOptions?: number[]
}

export function Pagination({ page, pageSize, total, onPage, onPageSize, sizeOptions = [10, 20, 50, 100] }: PaginationProps) {
  const pages = Math.max(1, Math.ceil(total / pageSize))
  if (total <= 0) return null

  const from = (page - 1) * pageSize + 1
  const to = Math.min(page * pageSize, total)

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
      <p className="text-[12px] text-muted-foreground">
        <span className="font-mono text-foreground">{from}</span>–<span className="font-mono text-foreground">{to}</span>
        <span className="mx-1.5 text-border">/</span>
        <span className="font-mono text-foreground">{total}</span> 条
      </p>
      <div className="flex items-center gap-2">
        {onPageSize && sizeOptions.length > 1 ? (
          <Select value={String(pageSize)} onValueChange={value => onPageSize(Number(value))}>
            <SelectTrigger size="sm" className="w-24" aria-label="每页条数">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {sizeOptions.map(n => (
                <SelectItem key={n} value={String(n)}>
                  {n} / 页
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
        <Button
          variant="outline"
          size="icon-sm"
          aria-label="上一页"
          disabled={page <= 1}
          onClick={() => onPage(page - 1)}
        >
          <ChevronLeft />
        </Button>
        <span className="min-w-20 text-center text-[12px] text-muted-foreground">
          第 <span className="font-mono text-foreground">{page}</span> / {pages} 页
        </span>
        <Button
          variant="outline"
          size="icon-sm"
          aria-label="下一页"
          disabled={page >= pages}
          onClick={() => onPage(page + 1)}
        >
          <ChevronRight />
        </Button>
      </div>
    </div>
  )
}
