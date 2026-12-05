import { useState, type CSSProperties } from 'react'
import { Link, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { ChevronDown, LogOut, RefreshCcw, Settings, ShieldCheck, UserRound } from 'lucide-react'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger
} from '@/components/ui/sidebar'
import { TooltipProvider } from '@/components/ui/tooltip'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from '@/components/ui/dropdown-menu'
import { useAuth } from '@/store/auth'
import { BrandMark } from './brand-mark'
import { Clock } from './Clock'
import { CommandPalette, CommandTrigger } from './command-palette'
import { NAV_GROUPS, NAV_ITEMS, navItemFor } from './nav'

export function AppShell() {
  const { user, logout } = useAuth()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const [commandOpen, setCommandOpen] = useState(false)

  const handleLogout = async () => {
    await logout()
    navigate('/login', { replace: true })
  }

  return (
    <TooltipProvider delayDuration={200}>
      <SidebarProvider
        className="min-h-dvh bg-background"
        style={{ '--sidebar-width': '15rem' } as CSSProperties}
      >
        <AppSidebar pathname={pathname} onLogout={handleLogout} />
        <SidebarInset className="app-surface bg-transparent md:border md:border-border/60 md:shadow-none">
          <AppTopbar
            onOpenCommand={() => setCommandOpen(true)}
            onLogout={handleLogout}
            username={user?.username ?? '管理员'}
            account={user?.account ?? ''}
          />
          <div className="mx-auto w-full max-w-[1440px] flex-1 px-4 pt-5 pb-14 sm:px-6 lg:px-8">
            <Outlet />
          </div>
        </SidebarInset>
        <CommandPalette open={commandOpen} onOpenChange={setCommandOpen} onLogout={handleLogout} />
      </SidebarProvider>
    </TooltipProvider>
  )
}

function AppSidebar({ pathname, onLogout }: { pathname: string; onLogout: () => void }) {
  return (
    <Sidebar collapsible="icon" className="border-r border-sidebar-border">
      <SidebarHeader className="h-14 justify-center px-2">
        <Link to="/" className="flex min-w-0 items-center gap-2.5 px-1.5" aria-label="OCI Panel 概览">
          <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-primary text-primary-foreground shadow-[inset_0_1px_0_rgba(255,255,255,0.18)]">
            <BrandMark className="size-4.5" />
          </span>
          <span className="min-w-0 leading-tight group-data-[collapsible=icon]:hidden">
            <span className="block truncate text-[13.5px] font-semibold tracking-tight text-foreground">OCI Panel</span>
            <span className="block truncate text-[11px] text-muted-foreground">Oracle Cloud 控制台</span>
          </span>
        </Link>
      </SidebarHeader>

      <SidebarContent className="px-0 py-1">
        {NAV_GROUPS.map(group => {
          const items = NAV_ITEMS.filter(item => item.group === group)
          if (!items.length) return null
          return (
            <SidebarGroup key={group} className="px-2 py-1.5">
              <SidebarGroupLabel className="h-6 px-2 text-[11px] font-medium text-muted-foreground/80 group-data-[collapsible=icon]:hidden">
                {group}
              </SidebarGroupLabel>
              <SidebarGroupContent>
                <SidebarMenu>
                  {items.map(item => {
                    const active = item.path === '/' ? pathname === '/' : pathname.startsWith(item.path)
                    return (
                      <SidebarMenuItem key={item.path}>
                        <SidebarMenuButton
                          asChild
                          isActive={active}
                          tooltip={item.label}
                          className="h-8 gap-2.5 rounded-md px-2 text-[13px] text-sidebar-foreground data-active:!bg-primary/10 data-active:!font-medium data-active:!text-primary [&>svg]:text-muted-foreground data-active:[&>svg]:!text-primary"
                        >
                          <Link to={item.path}>
                            <item.icon className="size-4 shrink-0" />
                            <span>{item.label}</span>
                          </Link>
                        </SidebarMenuButton>
                      </SidebarMenuItem>
                    )
                  })}
                </SidebarMenu>
              </SidebarGroupContent>
            </SidebarGroup>
          )
        })}
      </SidebarContent>

      <SidebarFooter className="border-t border-sidebar-border p-2">
        <div className="flex items-center gap-2 rounded-md px-2 py-1.5 text-[11px] text-muted-foreground group-data-[collapsible=icon]:hidden">
          <ShieldCheck className="size-3.5 shrink-0 text-success" />
          <span className="truncate">本机控制台 · v1.0.0</span>
        </div>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton tooltip="退出登录" onClick={onLogout} className="text-muted-foreground hover:text-destructive">
              <LogOut className="size-4 shrink-0" />
              <span className="group-data-[collapsible=icon]:hidden">退出登录</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}

function AppTopbar({
  onOpenCommand,
  onLogout,
  username,
  account
}: {
  onOpenCommand: () => void
  onLogout: () => void
  username: string
  account: string
}) {
  const { pathname } = useLocation()
  const item = navItemFor(pathname)

  return (
    <header className="sticky top-0 z-30 flex h-14 shrink-0 items-center gap-2.5 border-b border-border/70 bg-background/80 px-3 backdrop-blur-xl sm:px-5">
      <SidebarTrigger className="-ml-0.5 size-8 text-muted-foreground" aria-label="显示或隐藏导航" />
      <span className="hidden text-[12px] text-muted-foreground md:inline">{item?.label ?? '控制台'}</span>
      <span className="hidden text-border md:inline">/</span>
      <CommandTrigger onClick={onOpenCommand} />
      <div className="ml-auto flex items-center gap-2">
        <Clock />
        <Button
          variant="ghost"
          size="icon-sm"
          className="text-muted-foreground"
          aria-label="刷新页面"
          onClick={() => window.location.reload()}
        >
          <RefreshCcw />
        </Button>
        <span className="h-4 w-px bg-border" aria-hidden />
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <button className="flex h-8 items-center gap-2 rounded-md pr-1 pl-1 text-[12.5px] transition-colors hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring/50">
              <span className="grid size-6.5 shrink-0 place-items-center rounded-full bg-primary/15 font-mono text-[10px] font-medium text-primary">
                {username.slice(0, 2).toUpperCase()}
              </span>
              <span className="hidden max-w-28 truncate sm:inline">{username}</span>
              <ChevronDown className="size-3.5 text-muted-foreground" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" sideOffset={8} className="w-56">
            <DropdownMenuLabel className="flex items-center gap-2 font-normal">
              <UserRound className="size-4 text-muted-foreground" />
              <span className="min-w-0 leading-tight">
                <span className="block truncate text-[12.5px] font-medium text-foreground">{username}</span>
                <span className="block truncate text-[11px] text-muted-foreground">{account || '系统管理员'}</span>
              </span>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild>
              <Link to="/settings">
                <Settings />
                系统设置
              </Link>
            </DropdownMenuItem>
            <DropdownMenuItem variant="destructive" onSelect={onLogout}>
              <LogOut />
              退出登录
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </header>
  )
}
