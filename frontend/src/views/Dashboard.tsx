import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Activity, ArrowUpRight, KeyRound, ListTodo, Network, Plus, RefreshCcw, Settings2 } from 'lucide-react'
import { keyApi, presetApi, proxyApi, sysApi, taskApi, type TaskItem } from '@/api'
import { useAuth } from '@/store/auth'
import { toast } from '@/lib/toast'
import { PageHeader } from '@/components/ui/page-header'
import { Panel } from '@/components/ui/panel'
import { Badge, statusTone } from '@/components/ui/status-badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { NAV_ITEMS } from '@/components/layout/nav'
import { taskStatusLabel } from '@/lib/status'

interface Overview {
  configs: number
  tasks: number
  keys: number
  proxies: number
  presets: number
}

const EMPTY: Overview = { configs: 0, tasks: 0, keys: 0, proxies: 0, presets: 0 }

export function Dashboard() {
  const { user } = useAuth()
  const [overview, setOverview] = useState<Overview>(EMPTY)
  const [recentTasks, setRecentTasks] = useState<TaskItem[]>([])
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)

  const load = useCallback(async (alive = true) => {
    setLoading(true)
    const [glance, keys, proxies, presets, tasks] = await Promise.allSettled([
      sysApi.getGlance(),
      keyApi.list({ page: 1, pageSize: 1 }),
      proxyApi.page({ page: 1, pageSize: 1 }),
      presetApi.list(),
      taskApi.list({ page: 1, pageSize: 5 })
    ])
    if (!alive) return

    setOverview({
      configs: glance.status === 'fulfilled' ? (glance.value.data?.totalConfigs ?? 0) : 0,
      tasks: glance.status === 'fulfilled' ? (glance.value.data?.totalTasks ?? 0) : 0,
      keys: keys.status === 'fulfilled' ? (keys.value.data?.total ?? 0) : 0,
      proxies: proxies.status === 'fulfilled' ? (proxies.value.data?.total ?? 0) : 0,
      presets: presets.status === 'fulfilled' ? (presets.value.data?.length ?? 0) : 0
    })
    setRecentTasks(tasks.status === 'fulfilled' ? (tasks.value.data?.list ?? []) : [])
    const anyFailed = [glance, keys, proxies, presets, tasks].some(item => item.status === 'rejected')
    setFailed(anyFailed)
    setLoading(false)
    if (glance.status === 'rejected') {
      toast.error('加载概览数据失败')
    }
  }, [])

  useEffect(() => {
    let alive = true
    void load(alive)
    return () => {
      alive = false
    }
  }, [load])

  return (
    <div className="space-y-5">
      <PageHeader
        title="概览"
        description={
          user?.username ? `${user.username}，这里汇总本机控制台的账户、任务与资源状态。` : '本机控制台，汇总 OCI 账户、任务与资源状态。'
        }
        actions={
          <>
            <Button variant="outline" size="sm" onClick={() => void load()} disabled={loading}>
              <RefreshCcw className={loading ? 'animate-spin' : undefined} />
              刷新
            </Button>
            <Button size="sm" asChild>
              <Link to="/configs">
                <Plus />
                添加配置
              </Link>
            </Button>
          </>
        }
      />

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <MetricTile label="配置总数" hint="OCI 账户与租户" value={overview.configs} loading={loading} to="/configs" icon={Settings2} />
        <MetricTile label="任务总数" hint="创建与维护任务" value={overview.tasks} loading={loading} to="/tasks" icon={ListTodo} />
        <MetricTile label="SSH 密钥" hint="可绑定的公钥" value={overview.keys} loading={loading} to="/keys" icon={KeyRound} />
        <MetricTile label="出口代理" hint="已登记的代理" value={overview.proxies} loading={loading} to="/proxies" icon={Network} />
      </div>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <Panel
          title="最近任务"
          description="按最近更新展示 5 条"
          actions={
            <Button variant="ghost" size="sm" asChild>
              <Link to="/tasks">
                全部任务
                <ArrowUpRight />
              </Link>
            </Button>
          }
          flush
        >
          {loading ? (
            <div className="space-y-2 p-4">
              {Array.from({ length: 3 }).map((_, index) => (
                <Skeleton key={index} className="h-12 w-full" />
              ))}
            </div>
          ) : recentTasks.length ? (
            <ul className="divide-y divide-border">
              {recentTasks.map(task => (
                <li key={task.id} className="flex items-center gap-3 px-4 py-3">
                  <span className="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-muted/50">
                    <ListTodo className="size-3.5 text-muted-foreground" />
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="truncate text-[12.5px] font-medium text-foreground">{task.username}</span>
                      <Badge tone={statusTone(task.status)} dot>
                        {taskStatusLabel(task.status)}
                      </Badge>
                    </div>
                    <p className="truncate text-[11.5px] text-muted-foreground">
                      {task.ociRegion} · {task.shape || task.architecture} · {task.ocpus} OCPU / {task.memory} GB
                    </p>
                  </div>
                  <div className="hidden shrink-0 text-right text-[11px] text-muted-foreground sm:block">
                    <span className="block font-mono tabular-nums">
                      {task.successCount} / {task.executeCount}
                    </span>
                    <span>成功 / 执行</span>
                  </div>
                </li>
              ))}
            </ul>
          ) : (
            <Empty className="border-0 py-10">
              <EmptyHeader>
                <EmptyMedia variant="icon">
                  <ListTodo />
                </EmptyMedia>
                <EmptyTitle>还没有任务</EmptyTitle>
                <EmptyDescription>创建任务后，最近的执行状态会显示在这里。</EmptyDescription>
              </EmptyHeader>
            </Empty>
          )}
        </Panel>

        <div className="space-y-4">
          <Panel title="服务状态" icon={<Activity />}>
            <dl className="space-y-2.5 text-[12.5px]">
              <Row label="本机服务" value={<Badge tone={failed ? 'danger' : 'success'} dot>{failed ? '部分接口异常' : '正常运行'}</Badge>} />
              <Row label="接口地址" value={<span className="font-mono text-[11.5px] text-muted-foreground">/api</span>} />
              <Row label="配置模板" value={<span className="font-mono text-foreground">{overview.presets}</span>} />
              <Row label="控制台版本" value={<span className="font-mono text-[11.5px] text-muted-foreground">v1.0.0</span>} />
            </dl>
          </Panel>

          <Panel title="快捷入口" flush>
            <div className="divide-y divide-border">
              <QuickAction to="/configs" icon={<Settings2 />} title="管理配置" description="账户、实例与网络资源" />
              <QuickAction to="/tasks" icon={<ListTodo />} title="查看任务" description="执行记录与运行日志" />
              <QuickAction to="/logs" icon={<Activity />} title="实时日志" description="服务端运行输出" />
            </div>
          </Panel>
        </div>
      </div>

      <Panel title="全部功能" description="控制台模块入口" flush>
        <div className="grid grid-cols-1 gap-px bg-border sm:grid-cols-2 xl:grid-cols-4">
          {NAV_ITEMS.filter(item => item.path !== '/').map(item => (
            <Link
              key={item.path}
              to={item.path}
              className="group flex items-center gap-3 bg-card px-4 py-3.5 transition-colors hover:bg-muted/60"
            >
              <span className="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-muted/40 text-muted-foreground transition-colors group-hover:text-primary">
                <item.icon className="size-4" />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-[12.5px] font-medium text-foreground">{item.label}</span>
                <span className="block truncate text-[11px] text-muted-foreground">{item.description}</span>
              </span>
              <ArrowUpRight className="size-3.5 shrink-0 text-muted-foreground/40 transition-colors group-hover:text-foreground" />
            </Link>
          ))}
        </div>
      </Panel>
    </div>
  )
}

function MetricTile({
  label,
  hint,
  value,
  loading,
  to,
  icon: Icon
}: {
  label: string
  hint: string
  value: number
  loading: boolean
  to: string
  icon: typeof Settings2
}) {
  return (
    <Link
      to={to}
      className="group relative overflow-hidden rounded-xl border border-border bg-card p-4 transition-colors hover:border-input hover:bg-muted/30"
    >
      <div className="flex items-start justify-between">
        <span className="text-[12px] text-muted-foreground">{label}</span>
        <Icon className="size-3.5 text-muted-foreground/60 transition-colors group-hover:text-primary" />
      </div>
      <div className="mt-4 font-mono text-[30px] leading-none font-medium tracking-tight text-foreground">
        {loading ? <Skeleton className="h-7 w-14" /> : value}
      </div>
      <div className="mt-2 flex items-center justify-between">
        <span className="text-[11px] text-muted-foreground">{hint}</span>
        <ArrowUpRight className="size-3 text-muted-foreground/0 transition-all group-hover:text-muted-foreground" />
      </div>
    </Link>
  )
}

function Row({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-3">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="text-foreground">{value}</dd>
    </div>
  )
}

function QuickAction({ to, icon, title, description }: { to: string; icon: React.ReactNode; title: string; description: string }) {
  return (
    <Link to={to} className="group flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/50">
      <span className="grid size-7 shrink-0 place-items-center rounded-md border border-border bg-muted/40 text-muted-foreground transition-colors group-hover:text-foreground">
        {icon}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[12.5px] font-medium text-foreground">{title}</span>
        <span className="block truncate text-[11px] text-muted-foreground">{description}</span>
      </span>
      <ArrowUpRight className="size-3.5 shrink-0 text-muted-foreground/40" />
    </Link>
  )
}
