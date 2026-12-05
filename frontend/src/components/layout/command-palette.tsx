import { useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import { LogOut, RefreshCcw, Search } from 'lucide-react'
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
  CommandShortcut
} from '@/components/ui/command'
import { NAV_ITEMS } from './nav'

interface CommandPaletteProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onLogout: () => void
}

/** 全局跳转与快捷操作。入口在顶栏，⌘K / Ctrl K 随时唤出。 */
export function CommandPalette({ open, onOpenChange, onLogout }: CommandPaletteProps) {
  const navigate = useNavigate()

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() === 'k' && (event.metaKey || event.ctrlKey)) {
        event.preventDefault()
        onOpenChange(!open)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [onOpenChange, open])

  const run = (action: () => void) => {
    onOpenChange(false)
    action()
  }

  return (
    <CommandDialog open={open} onOpenChange={onOpenChange} title="命令面板" description="跳转页面或执行操作">
      <CommandInput placeholder="搜索页面、操作…" />
      <CommandList>
        <CommandEmpty>没有匹配的结果</CommandEmpty>
        <CommandGroup heading="页面">
          {NAV_ITEMS.map(item => (
            <CommandItem key={item.path} value={`${item.label} ${item.path} ${item.description}`} onSelect={() => run(() => navigate(item.path))}>
              <item.icon className="size-4 text-muted-foreground" />
              <span>{item.label}</span>
              <span className="ml-auto text-[11px] text-muted-foreground">{item.description}</span>
            </CommandItem>
          ))}
        </CommandGroup>
        <CommandSeparator />
        <CommandGroup heading="操作">
          <CommandItem value="刷新 页面 reload" onSelect={() => run(() => window.location.reload())}>
            <RefreshCcw className="size-4 text-muted-foreground" />
            刷新当前页面
            <CommandShortcut>R</CommandShortcut>
          </CommandItem>
          <CommandItem value="退出登录 logout" onSelect={() => run(onLogout)}>
            <LogOut className="size-4 text-muted-foreground" />
            退出登录
          </CommandItem>
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  )
}

export function CommandTrigger({ onClick }: { onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="group flex h-8 w-full max-w-[320px] items-center gap-2 rounded-lg border border-border bg-muted/40 px-2.5 text-left text-[12.5px] text-muted-foreground transition-colors hover:border-input hover:bg-muted/70 focus-visible:ring-2 focus-visible:ring-ring/50 max-sm:w-8 max-sm:justify-center max-sm:px-0"
      aria-label="打开命令面板"
    >
      <Search className="size-3.5 shrink-0" />
      <span className="truncate max-sm:hidden">搜索或跳转…</span>
      <kbd className="ml-auto hidden shrink-0 rounded border border-border bg-background px-1 py-0.5 font-mono text-[10px] text-muted-foreground sm:inline-block">
        ⌘K
      </kbd>
    </button>
  )
}
