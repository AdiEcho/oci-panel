import { useEffect, useState } from 'react'
import { FileText, Play, RefreshCw, Square, Trash2 } from 'lucide-react'
import { taskApi, type TaskItem, type TaskLog } from '@/api'
import { toast } from '@/lib/toast'
import { PageHeader } from '@/components/ui/page-header'
import { Panel } from '@/components/ui/panel'
import { Badge, statusTone } from '@/components/ui/status-badge'
import { Pagination } from '@/components/ui/pagination'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Separator } from '@/components/ui/separator'
import { taskStatusLabel } from '@/lib/status'

const STATUS_FILTERS = [
  { value: 'all', label: '全部状态' },
  { value: 'running', label: '运行中' },
  { value: 'stopped', label: '已停止' },
  { value: 'completed', label: '已完成' },
  { value: 'error', label: '失败' }
]

const LOG_STATUS: Record<string, { label: string; className: string }> = {
  success: { label: '成功', className: 'border-success/30 bg-success/10 text-success' },
  error: { label: '失败', className: 'border-destructive/30 bg-destructive/10 text-destructive' },
  info: { label: '信息', className: 'border-info/30 bg-info/10 text-info' }
}

function formatTime(time?: string): string {
  if (!time) return '-'
  return time.replace('T', ' ').substring(0, 19)
}

function errorMessage(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback
}

export function Tasks() {
  const [tasks, setTasks] = useState<TaskItem[]>([])
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [total, setTotal] = useState(0)
  const [statusFilter, setStatusFilter] = useState('all')
  const [reloadKey, setReloadKey] = useState(0)
  const [selectedIds, setSelectedIds] = useState<string[]>([])
  const [actionLoading, setActionLoading] = useState<Record<string, boolean>>({})

  const [deleteTarget, setDeleteTarget] = useState<TaskItem | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [batchOpen, setBatchOpen] = useState(false)
  const [batchDeleting, setBatchDeleting] = useState(false)

  const [logsOpen, setLogsOpen] = useState(false)
  const [currentTask, setCurrentTask] = useState<TaskItem | null>(null)
  const [logs, setLogs] = useState<TaskLog[]>([])
  const [logsLoading, setLogsLoading] = useState(false)
  const [logsPage, setLogsPage] = useState(1)
  const [logsPageSize, setLogsPageSize] = useState(20)
  const [logsTotal, setLogsTotal] = useState(0)
  const [clearLogsOpen, setClearLogsOpen] = useState(false)
  const [clearingLogs, setClearingLogs] = useState(false)

  useEffect(() => {
    let active = true
    setLoading(true)
    taskApi
      .list({ page, pageSize, status: statusFilter === 'all' ? '' : statusFilter })
      .then(response => {
        if (!active) return
        setTasks(response.data.list || [])
        setTotal(response.data.total)
        setPage(response.data.page)
      })
      .catch((error: unknown) => {
        if (!active) return
        toast.error(errorMessage(error, '加载失败'))
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [page, pageSize, statusFilter, reloadKey])

  // 翻页或筛选后丢弃不可见的选中项，避免批量操作使用旧页 ID。
  useEffect(() => {
    setSelectedIds(prev => prev.filter(id => tasks.some(task => task.id === id)))
  }, [tasks])

  const allSelected = tasks.length > 0 && selectedIds.length === tasks.length
  const someSelected = selectedIds.length > 0 && selectedIds.length < tasks.length

  const reload = () => setReloadKey(key => key + 1)

  const setBusy = (taskId: string, busy: boolean) => {
    setActionLoading(prev => {
      const next = { ...prev }
      if (busy) next[taskId] = true
      else delete next[taskId]
      return next
    })
  }

  const toggleSelect = (taskId: string) => {
    setSelectedIds(prev => (prev.includes(taskId) ? prev.filter(id => id !== taskId) : [...prev, taskId]))
  }

  const toggleSelectAll = () => {
    setSelectedIds(allSelected ? [] : tasks.map(task => task.id))
  }

  const refreshAfterRemoval = (removed: number) => {
    if (removed > 0 && removed >= tasks.length && page > 1) setPage(page - 1)
    else reload()
  }

  const startTask = async (taskId: string) => {
    setBusy(taskId, true)
    try {
      await taskApi.start(taskId)
      toast.success('任务已启动')
      reload()
    } catch (error: unknown) {
      toast.error(errorMessage(error, '启动失败'))
    } finally {
      setBusy(taskId, false)
    }
  }

  const stopTask = async (taskId: string) => {
    setBusy(taskId, true)
    try {
      await taskApi.stop(taskId)
      toast.success('任务已停止')
      reload()
    } catch (error: unknown) {
      toast.error(errorMessage(error, '停止失败'))
    } finally {
      setBusy(taskId, false)
    }
  }

  const confirmDelete = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await taskApi.delete(deleteTarget.id)
      toast.success('任务已删除')
      setDeleteTarget(null)
      refreshAfterRemoval(1)
    } catch (error: unknown) {
      toast.error(errorMessage(error, '删除失败'))
    } finally {
      setDeleting(false)
    }
  }

  const confirmBatchDelete = async () => {
    const count = selectedIds.length
    setBatchDeleting(true)
    try {
      const res = await taskApi.batchDelete(selectedIds)
      if (res.data.failed > 0) {
        toast.error(`删除完成，${res.data.failed} 个任务删除失败`)
      } else {
        toast.success(`已删除 ${count} 个任务`)
      }
      setSelectedIds([])
      setBatchOpen(false)
      refreshAfterRemoval(count)
    } catch (error: unknown) {
      toast.error(errorMessage(error, '批量删除失败'))
    } finally {
      setBatchDeleting(false)
    }
  }

  const loadLogs = async (taskId: string, nextPage: number, size: number) => {
    setLogsLoading(true)
    try {
      const response = await taskApi.logs({ taskId, page: nextPage, pageSize: size })
      setLogs(response.data.list || [])
      setLogsTotal(response.data.total)
      setLogsPage(response.data.page)
    } catch (error: unknown) {
      toast.error(errorMessage(error, '加载日志失败'))
    } finally {
      setLogsLoading(false)
    }
  }

  const viewLogs = (task: TaskItem) => {
    setCurrentTask(task)
    setLogsOpen(true)
    setLogsPage(1)
    void loadLogs(task.id, 1, logsPageSize)
  }

  const closeLogs = () => {
    setLogsOpen(false)
    setCurrentTask(null)
    setLogs([])
    setLogsTotal(0)
    setLogsPage(1)
  }

  const confirmClearLogs = async () => {
    if (!currentTask) return
    setClearingLogs(true)
    try {
      await taskApi.clearLogs(currentTask.id)
      toast.success('日志已清空')
      setLogs([])
      setLogsTotal(0)
      setLogsPage(1)
      setClearLogsOpen(false)
    } catch (error: unknown) {
      toast.error(errorMessage(error, '清空日志失败'))
    } finally {
      setClearingLogs(false)
    }
  }

  return (
    <div className="space-y-5">
      <PageHeader
        title="任务列表"
        description="实例创建与维护任务的执行状态、运行日志。"
        actions={
          <Button variant="outline" size="sm" onClick={reload} disabled={loading}>
            <RefreshCw className={loading ? 'animate-spin' : undefined} />
            刷新
          </Button>
        }
      />

      <Panel flush>
        <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-3">
          <Select
            value={statusFilter}
            onValueChange={value => {
              setStatusFilter(value)
              setPage(1)
            }}
          >
            <SelectTrigger size="sm" className="w-[128px]" aria-label="按状态筛选">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {STATUS_FILTERS.map(item => (
                <SelectItem key={item.value} value={item.value}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <div className="ml-auto flex items-center gap-2">
            {selectedIds.length > 0 ? (
              <>
                <span className="text-[11.5px] text-muted-foreground">
                  已选择 <span className="font-mono text-foreground">{selectedIds.length}</span> 个
                </span>
                <Button variant="destructive" size="sm" onClick={() => setBatchOpen(true)}>
                  <Trash2 />
                  删除选中
                </Button>
              </>
            ) : (
              <span className="text-[11.5px] text-muted-foreground">
                共 <span className="font-mono text-foreground">{total}</span> 个任务
              </span>
            )}
          </div>
        </div>

        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-10">
                <Checkbox
                  aria-label="全选任务"
                  checked={allSelected ? true : someSelected ? 'indeterminate' : false}
                  onCheckedChange={toggleSelectAll}
                />
              </TableHead>
              <TableHead>配置名</TableHead>
              <TableHead>区域</TableHead>
              <TableHead>规格</TableHead>
              <TableHead>间隔</TableHead>
              <TableHead>状态</TableHead>
              <TableHead>执行</TableHead>
              <TableHead>最后执行</TableHead>
              <TableHead className="text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              Array.from({ length: 5 }).map((_, index) => (
                <TableRow key={index}>
                  <TableCell colSpan={9}>
                    <Skeleton className="h-7 w-full" />
                  </TableCell>
                </TableRow>
              ))
            ) : tasks.length === 0 ? (
              <TableRow>
                <TableCell colSpan={9} className="p-0">
                  <Empty className="border-0 py-14">
                    <EmptyHeader>
                      <EmptyMedia variant="icon">
                        <FileText />
                      </EmptyMedia>
                      <EmptyTitle>{statusFilter !== 'all' ? '该状态下没有任务' : '还没有任务'}</EmptyTitle>
                      <EmptyDescription>
                        {statusFilter !== 'all' ? '切换状态筛选或刷新列表。' : '在配置管理中创建实例后，任务会出现在这里。'}
                      </EmptyDescription>
                    </EmptyHeader>
                  </Empty>
                </TableCell>
              </TableRow>
            ) : (
              tasks.map(task => (
                <TableRow key={task.id} data-state={selectedIds.includes(task.id) ? 'selected' : undefined}>
                  <TableCell>
                    <Checkbox
                      aria-label={`选择任务 ${task.username || task.id}`}
                      checked={selectedIds.includes(task.id)}
                      onCheckedChange={() => toggleSelect(task.id)}
                    />
                  </TableCell>
                  <TableCell className="font-medium">{task.username || '-'}</TableCell>
                  <TableCell>
                    <Badge tone="neutral">{task.ociRegion || '-'}</Badge>
                  </TableCell>
                  <TableCell>
                    <div className="text-[12px]">
                      {task.architecture} / {task.operationSystem}
                    </div>
                    <div className="text-[11.5px] text-muted-foreground">
                      <span className="font-mono">{task.ocpus}</span> 核 · <span className="font-mono">{task.memory}</span> GB ·{' '}
                      <span className="font-mono">{task.disk}</span> GB
                    </div>
                    {task.shape ? (
                      <div className="max-w-[220px] truncate font-mono text-[11px] text-muted-foreground/80" title={task.shape}>
                        {task.shape}
                      </div>
                    ) : null}
                  </TableCell>
                  <TableCell className="font-mono text-[12px]">{task.interval}s</TableCell>
                  <TableCell>
                    <Badge tone={statusTone(task.status)} dot>
                      {taskStatusLabel(task.status)}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-baseline gap-2 font-mono tabular-nums text-[12px]">
                      <span>{task.executeCount}</span>
                      <span className="border-l border-border pl-2 text-[11px] text-success">{task.successCount} 成功</span>
                    </div>
                  </TableCell>
                  <TableCell>
                    <div className="font-mono text-[11.5px]">{formatTime(task.lastExecuteTime)}</div>
                    <div className="max-w-[170px] truncate text-[11.5px] text-muted-foreground" title={task.lastMessage}>
                      {task.lastMessage || '-'}
                    </div>
                  </TableCell>
                  <TableCell className="text-right">
                    <div className="flex justify-end gap-0.5">
                      {task.status === 'stopped' ? (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          aria-label="启动"
                          title="启动"
                          disabled={actionLoading[task.id]}
                          onClick={() => void startTask(task.id)}
                        >
                          <Play />
                        </Button>
                      ) : null}
                      {task.status === 'running' ? (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          aria-label="停止"
                          title="停止"
                          disabled={actionLoading[task.id]}
                          onClick={() => void stopTask(task.id)}
                        >
                          <Square />
                        </Button>
                      ) : null}
                      <Button variant="ghost" size="icon-sm" aria-label="查看日志" title="查看日志" onClick={() => viewLogs(task)}>
                        <FileText />
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className="text-muted-foreground hover:text-destructive"
                        aria-label="删除"
                        title="删除"
                        disabled={actionLoading[task.id]}
                        onClick={() => setDeleteTarget(task)}
                      >
                        <Trash2 />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>

        {total > 0 ? (
          <div className="border-t border-border">
            <Pagination
              page={page}
              pageSize={pageSize}
              total={total}
              onPage={setPage}
              onPageSize={size => {
                setPageSize(size)
                setPage(1)
              }}
            />
          </div>
        ) : null}
      </Panel>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={open => {
          if (!open) setDeleteTarget(null)
        }}
        title="删除任务"
        description={`删除后任务及其日志都会移除。${deleteTarget?.username ? `配置名：${deleteTarget.username}` : ''}`}
        confirmLabel="删除"
        destructive
        loading={deleting}
        onConfirm={() => void confirmDelete()}
      />

      <ConfirmDialog
        open={batchOpen}
        onOpenChange={setBatchOpen}
        title="批量删除任务"
        description={`将删除选中的 ${selectedIds.length} 个任务及其日志，操作不可撤销。`}
        confirmLabel="删除"
        destructive
        loading={batchDeleting}
        onConfirm={() => void confirmBatchDelete()}
      />

      <Sheet
        open={logsOpen}
        onOpenChange={open => {
          if (!open) closeLogs()
        }}
      >
        <SheetContent side="right" className="flex w-full flex-col gap-0 p-0 sm:max-w-[560px]">
          <SheetHeader className="border-b border-border p-5">
            <SheetTitle>任务执行日志</SheetTitle>
            <SheetDescription className="font-mono text-[11.5px]">
              {currentTask?.username || '-'} · {currentTask?.ociRegion || '-'}
            </SheetDescription>
          </SheetHeader>

          <div className="flex items-center justify-between gap-2 px-5 py-3">
            <span className="text-[11.5px] text-muted-foreground">
              共 <span className="font-mono text-foreground">{logsTotal}</span> 条记录
            </span>
            <Button
              variant="outline"
              size="sm"
              disabled={logsLoading || !currentTask || logsTotal === 0}
              onClick={() => setClearLogsOpen(true)}
            >
              <Trash2 />
              清空日志
            </Button>
          </div>
          <Separator />

          <ScrollArea className="min-h-0 flex-1">
            <div className="space-y-2 p-4">
              {logsLoading ? (
                Array.from({ length: 4 }).map((_, index) => <Skeleton key={index} className="h-16 w-full" />)
              ) : logs.length === 0 ? (
                <Empty className="border-0 py-16">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <FileText />
                    </EmptyMedia>
                    <EmptyTitle>暂无日志</EmptyTitle>
                    <EmptyDescription>任务执行后会在此处留下记录。</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              ) : (
                logs.map(log => {
                  const meta = LOG_STATUS[log.status] ?? LOG_STATUS.info
                  return (
                    <div key={log.id} className="rounded-lg border border-border bg-card px-3 py-2.5">
                      <div className="mb-1.5 flex items-center justify-between gap-3">
                        <span className={`rounded border px-1.5 py-0.5 text-[10.5px] font-medium ${meta.className}`}>{meta.label}</span>
                        <span className="font-mono text-[11px] text-muted-foreground">{formatTime(log.executeTime)}</span>
                      </div>
                      <p className="break-all font-mono text-[11.5px] leading-relaxed text-foreground">{log.message}</p>
                    </div>
                  )
                })
              )}
            </div>
          </ScrollArea>

          {logsTotal > 0 ? (
            <div className="border-t border-border">
              <Pagination
                page={logsPage}
                pageSize={logsPageSize}
                total={logsTotal}
                onPage={next => {
                  if (!currentTask) return
                  setLogsPage(next)
                  void loadLogs(currentTask.id, next, logsPageSize)
                }}
                onPageSize={size => {
                  if (!currentTask) return
                  setLogsPageSize(size)
                  setLogsPage(1)
                  void loadLogs(currentTask.id, 1, size)
                }}
              />
            </div>
          ) : null}
        </SheetContent>
      </Sheet>

      <ConfirmDialog
        open={clearLogsOpen}
        onOpenChange={setClearLogsOpen}
        title="清空任务日志"
        description="该任务的所有执行日志都会被删除。"
        confirmLabel="清空"
        destructive
        loading={clearingLogs}
        onConfirm={() => void confirmClearLogs()}
      />
    </div>
  )
}
