import {
  LayoutDashboard,
  ListTodo,
  KeyRound,
  Network,
  Package,
  ScrollText,
  Settings,
  Settings2,
  type LucideIcon
} from 'lucide-react'

export type NavGroup = '工作台' | '资源' | '运维' | '系统'

export interface NavItem {
  label: string
  path: string
  icon: LucideIcon
  description: string
  group: NavGroup
}

export const NAV_ITEMS: NavItem[] = [
  { label: '概览', path: '/', icon: LayoutDashboard, description: '系统状态与入口', group: '工作台' },
  { label: '配置管理', path: '/configs', icon: Settings2, description: 'OCI 账户、实例与分组', group: '资源' },
  { label: '密钥管理', path: '/keys', icon: KeyRound, description: 'SSH 公钥', group: '资源' },
  { label: '代理管理', path: '/proxies', icon: Network, description: '出口代理', group: '资源' },
  { label: '预设配置', path: '/presets', icon: Package, description: '实例配置模板', group: '资源' },
  { label: '任务列表', path: '/tasks', icon: ListTodo, description: '创建与维护任务', group: '运维' },
  { label: '实时日志', path: '/logs', icon: ScrollText, description: '服务端运行日志', group: '运维' },
  { label: '系统设置', path: '/settings', icon: Settings, description: '系统与访问方式', group: '系统' }
]

export const NAV_GROUPS: NavGroup[] = ['工作台', '资源', '运维', '系统']

export function navItemFor(pathname: string): NavItem | undefined {
  if (pathname === '/') return NAV_ITEMS[0]
  return NAV_ITEMS.filter(i => i.path !== '/').find(i => pathname.startsWith(i.path))
}
