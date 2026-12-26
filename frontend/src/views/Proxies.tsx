import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { CheckCircle2, Network, Pencil, Plus, Search, Trash2, Upload, XCircle, Zap } from 'lucide-react'
import { proxyApi } from '@/api'
import type { ProxyImportResult, ProxyItem, ProxyProtocol, ProxyTestResult } from '@/api'
import { Badge } from '@/components/ui/status-badge'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { PageHeader } from '@/components/ui/page-header'
import { Panel } from '@/components/ui/panel'
import { Pagination } from '@/components/ui/pagination'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { toast } from '@/lib/toast'
import { parseProxyInput } from '@/lib/proxy'
import { cn, debounce } from '@/lib/utils'

interface ProxyFormState {
  name: string
  protocol: ProxyProtocol
  host: string
  port: number
  username: string
  password: string
  enabled: boolean
  remark: string
}

const blankForm = (): ProxyFormState => ({
  name: '',
  protocol: 'http',
  host: '',
  port: 8080,
  username: '',
  password: '',
  enabled: true,
  remark: ''
})

const protocolLabels: Record<string, string> = {
  http: 'HTTP',
  https: 'HTTPS',
  socks5: 'SOCKS5'
}

const protocolOptions = [
  { value: 'all', label: '全部协议' },
  { value: 'http', label: 'HTTP' },
  { value: 'https', label: 'HTTPS' },
  { value: 'socks5', label: 'SOCKS5' }
]

const errorMessage = (err: unknown, fallback: string) => (err instanceof Error && err.message ? err.message : fallback)

export function Proxies() {
  const [proxies, setProxies] = useState<ProxyItem[]>([])
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [total, setTotal] = useState(0)
  const [searchText, setSearchText] = useState('')
  const [filterProtocol, setFilterProtocol] = useState('all')

  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set())

  const [showEditModal, setShowEditModal] = useState(false)
  const [editingProxy, setEditingProxy] = useState<ProxyItem | null>(null)
  const [form, setForm] = useState<ProxyFormState>(blankForm)
  const [quickPaste, setQuickPaste] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<ProxyTestResult | null>(null)

  const [testingId, setTestingId] = useState('')
  const [batchTesting, setBatchTesting] = useState(false)
  const [probeResults, setProbeResults] = useState<Record<string, ProxyTestResult>>({})

  const [showImportModal, setShowImportModal] = useState(false)
  const [importText, setImportText] = useState('')
  const [importPrefix, setImportPrefix] = useState('导入代理')
  const [importResult, setImportResult] = useState<ProxyImportResult | null>(null)
  const [importing, setImporting] = useState(false)

  const [deleteTarget, setDeleteTarget] = useState<ProxyItem | null>(null)
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)

  // 请求参数镜像：加载函数保持稳定，避免搜索防抖闭包读到旧值。
  const searchRef = useRef('')
  const protocolRef = useRef('')
  const pageSizeRef = useRef(10)

  const loadProxies = useCallback(async (targetPage = 1) => {
    setLoading(true)
    try {
      const response = await proxyApi.page({
        page: targetPage,
        pageSize: pageSizeRef.current,
        name: searchRef.current,
        protocol: protocolRef.current === 'all' ? '' : protocolRef.current
      })
      const data = response.data
      setProxies(data.list ?? [])
      setTotal(data.total ?? 0)
      setPage(data.page || targetPage)
      if (data.pageSize) {
        pageSizeRef.current = data.pageSize
        setPageSize(data.pageSize)
      }
    } catch (err) {
      toast.error(errorMessage(err, '加载失败'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void loadProxies(1)
  }, [loadProxies])

  const debouncedSearch = useMemo(() => debounce(() => void loadProxies(1), 300), [loadProxies])

  const handleSearchChange = (value: string) => {
    setSearchText(value)
    searchRef.current = value
    debouncedSearch()
  }

  const allSelected = proxies.length > 0 && proxies.every(proxy => selectedIds.has(proxy.id))
  const someSelected = proxies.some(proxy => selectedIds.has(proxy.id))

  const toggleSelect = (id: string) => {
    setSelectedIds(prev => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  const toggleSelectAll = () => {
    setSelectedIds(prev => {
      const next = new Set(prev)
      for (const proxy of proxies) {
        if (allSelected) next.delete(proxy.id)
        else next.add(proxy.id)
      }
      return next
    })
  }

  const openCreate = () => {
    setEditingProxy(null)
    setTestResult(null)
    setForm(blankForm())
    setQuickPaste('')
    setShowEditModal(true)
  }

  const editProxy = (proxy: ProxyItem) => {
    setEditingProxy(proxy)
    setTestResult(null)
    setQuickPaste('')
    setForm({
      name: proxy.name,
      protocol: proxy.protocol,
      host: proxy.host,
      port: proxy.port,
      username: proxy.username,
      password: '',
      enabled: proxy.enabled,
      remark: proxy.remark || ''
    })
    setShowEditModal(true)
  }

  const closeModal = () => {
    setShowEditModal(false)
    setEditingProxy(null)
    setTestResult(null)
    setQuickPaste('')
  }

  // 粘贴整段代理信息时自动解析并填充表单，例如 host:port:用户名:密码。
  const applyParsedProxy = (value: string): boolean => {
    const parsed = parseProxyInput(value)
    if (!parsed) return false
    setTestResult(null)
    setForm(prev => ({
      ...prev,
      protocol: (parsed.protocol ?? prev.protocol) as ProxyProtocol,
      name: prev.name.trim() || editingProxy ? prev.name : parsed.host,
      host: parsed.host,
      port: parsed.port,
      username: parsed.username,
      password: parsed.password || prev.password
    }))
    return true
  }

  const handleQuickPaste = (value: string) => {
    setQuickPaste(value)
    applyParsedProxy(value)
  }

  const submitForm = async () => {
    if (!form.name.trim() || !form.host.trim()) {
      toast.warning('请填写代理名称与地址')
      return
    }
    setSubmitting(true)
    try {
      const payload = {
        name: form.name.trim(),
        protocol: form.protocol,
        host: form.host.trim(),
        port: Number(form.port),
        username: form.username,
        // 编辑时密码留空表示保持原值，交由后端处理。
        password: form.password || undefined,
        enabled: form.enabled,
        remark: form.remark
      }
      if (editingProxy) {
        await proxyApi.update({ id: editingProxy.id, ...payload })
        toast.success('代理已更新')
      } else {
        await proxyApi.create(payload)
        toast.success('代理已添加')
      }
      closeModal()
      await loadProxies(page)
    } catch (err) {
      toast.error(errorMessage(err, '操作失败'))
    } finally {
      setSubmitting(false)
    }
  }

  const testForm = async () => {
    if (!form.host.trim()) {
      toast.warning('请先填写代理地址')
      return
    }
    setTesting(true)
    setTestResult(null)
    try {
      const response = await proxyApi.test({
        id: editingProxy?.id,
        protocol: form.protocol,
        host: form.host.trim(),
        port: Number(form.port),
        username: form.username,
        password: form.password || undefined
      })
      setTestResult(response.data)
      if (response.data.reachable) {
        toast.success(`连接成功，出口 IP：${response.data.egressIp || '未知'}`)
      } else {
        toast.error(response.data.message || '连接失败')
      }
    } catch (err) {
      toast.error(errorMessage(err, '测试失败'))
    } finally {
      setTesting(false)
    }
  }

  const testSaved = async (proxy: ProxyItem) => {
    setTestingId(proxy.id)
    try {
      const response = await proxyApi.test({ id: proxy.id })
      setProbeResults(prev => ({ ...prev, [proxy.id]: response.data }))
      if (response.data.reachable) {
        toast.success(`${proxy.name} 连接成功，延迟 ${response.data.latencyMs}ms`)
      } else {
        toast.error(`${proxy.name}：${response.data.message || '连接失败'}`)
      }
    } catch (err) {
      toast.error(errorMessage(err, '测试失败'))
    } finally {
      setTestingId('')
    }
  }

  const runBatchTest = async () => {
    const targets = selectedIds.size ? [...selectedIds] : proxies.map(proxy => proxy.id)
    if (!targets.length) {
      toast.warning('当前没有可探测的代理')
      return
    }
    setBatchTesting(true)
    try {
      const response = await proxyApi.batchTest(targets)
      const results = response.data
      const entries: [string, ProxyTestResult][] = []
      let reachable = 0
      for (const item of results) {
        entries.push([item.id, item.result])
        if (item.result.reachable) reachable++
      }
      setProbeResults(prev => {
        const next = { ...prev }
        for (const [id, result] of entries) next[id] = result
        return next
      })
      if (reachable === results.length) {
        toast.success(`探测完成：${reachable}/${results.length} 个代理可用`)
      } else {
        toast.warning(`探测完成：${reachable}/${results.length} 个代理可用`)
      }
    } catch (err) {
      toast.error(errorMessage(err, '批量探测失败'))
    } finally {
      setBatchTesting(false)
    }
  }

  const openImport = () => {
    setImportText('')
    setImportPrefix('导入代理')
    setImportResult(null)
    setShowImportModal(true)
  }

  const submitImport = async () => {
    if (!importText.trim()) {
      toast.warning('请粘贴代理列表')
      return
    }
    setImporting(true)
    try {
      const response = await proxyApi.importText(importText, importPrefix.trim() || undefined)
      setImportResult(response.data)
      if (response.data.imported > 0) {
        toast.success(`成功导入 ${response.data.imported} 个代理`)
        await loadProxies(1)
      } else {
        toast.warning('没有新增代理，请检查重复或格式')
      }
    } catch (err) {
      toast.error(errorMessage(err, '导入失败'))
    } finally {
      setImporting(false)
    }
  }

  const deleteProxy = async () => {
    if (!deleteTarget) return
    const proxy = deleteTarget
    setDeleting(true)
    try {
      await proxyApi.delete([proxy.id])
      toast.success('代理已删除')
      setDeleteTarget(null)
      await loadProxies(page)
    } catch (err) {
      toast.error(errorMessage(err, '删除失败'))
    } finally {
      setDeleting(false)
    }
  }

  const batchDelete = async () => {
    const ids = [...selectedIds]
    if (!ids.length) return
    setDeleting(true)
    try {
      await proxyApi.delete(ids)
      toast.success(`已删除 ${ids.length} 个代理`)
      setSelectedIds(new Set())
      setBatchDeleteOpen(false)
      await loadProxies(page)
    } catch (err) {
      toast.error(errorMessage(err, '批量删除失败'))
    } finally {
      setDeleting(false)
    }
  }

  const deleteSuffix = deleteTarget && deleteTarget.bindCount > 0 ? `，${deleteTarget.bindCount} 个配置将改为直连` : ''

  return (
    <div className="space-y-5">
      <PageHeader
        title="代理管理"
        description="登记实例创建与 OCI 请求使用的出口代理，支持批量导入与连通性探测。"
        actions={
          <>
            <Button variant="outline" size="sm" onClick={openImport}>
              <Upload />
              批量导入
            </Button>
            <Button size="sm" onClick={openCreate}>
              <Plus />
              添加代理
            </Button>
          </>
        }
      />

      <Panel flush>
        <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-3">
          <InputGroup className="h-8 w-full max-w-[280px]">
            <InputGroupAddon>
              <Search />
            </InputGroupAddon>
            <InputGroupInput
              aria-label="搜索代理名称"
              placeholder="搜索代理名称"
              value={searchText}
              onChange={event => handleSearchChange(event.target.value)}
            />
          </InputGroup>

          <Select
            value={filterProtocol}
            onValueChange={value => {
              setFilterProtocol(value)
              protocolRef.current = value
              void loadProxies(1)
            }}
          >
            <SelectTrigger size="sm" className="w-[120px]" aria-label="按协议筛选">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {protocolOptions.map(item => (
                <SelectItem key={item.value} value={item.value}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <div className="ml-auto flex items-center gap-2">
            {selectedIds.size > 0 ? (
              <>
                <span className="text-[11.5px] text-muted-foreground">
                  已选择 <span className="font-mono text-foreground">{selectedIds.size}</span> 个
                </span>
                <Button variant="outline" size="sm" disabled={batchTesting} onClick={() => void runBatchTest()}>
                  <Zap />
                  {batchTesting ? '探测中' : '探测选中'}
                </Button>
                <Button variant="destructive" size="sm" onClick={() => setBatchDeleteOpen(true)}>
                  <Trash2 />
                  删除
                </Button>
              </>
            ) : (
              <>
                <span className="text-[11.5px] text-muted-foreground">
                  共 <span className="font-mono text-foreground">{total}</span> 个代理
                </span>
                <Button variant="outline" size="sm" disabled={!proxies.length || batchTesting} onClick={() => void runBatchTest()}>
                  <Zap />
                  {batchTesting ? '探测中' : '全页探测'}
                </Button>
              </>
            )}
          </div>
        </div>

        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-10">
                <Checkbox
                  aria-label="全选当前页"
                  checked={allSelected ? true : someSelected ? 'indeterminate' : false}
                  onCheckedChange={toggleSelectAll}
                />
              </TableHead>
              <TableHead>名称</TableHead>
              <TableHead>协议</TableHead>
              <TableHead>地址</TableHead>
              <TableHead>认证</TableHead>
              <TableHead>绑定</TableHead>
              <TableHead>状态</TableHead>
              <TableHead>最近探测</TableHead>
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
            ) : !proxies.length ? (
              <TableRow>
                <TableCell colSpan={9} className="p-0">
                  <Empty className="border-0 py-14">
                    <EmptyHeader>
                      <EmptyMedia variant="icon">
                        <Network />
                      </EmptyMedia>
                      <EmptyTitle>{searchText || filterProtocol !== 'all' ? '没有匹配的代理' : '还没有代理'}</EmptyTitle>
                      <EmptyDescription>
                        {searchText || filterProtocol !== 'all'
                          ? '换个关键词或协议再试。'
                          : '添加 HTTP 或 SOCKS5 出口代理，创建实例时可绑定使用。'}
                      </EmptyDescription>
                    </EmptyHeader>
                    {searchText || filterProtocol !== 'all' ? null : (
                      <Button size="sm" onClick={openCreate}>
                        <Plus />
                        添加代理
                      </Button>
                    )}
                  </Empty>
                </TableCell>
              </TableRow>
            ) : (
              proxies.map(proxy => {
                const probe = probeResults[proxy.id]
                return (
                  <TableRow key={proxy.id} data-state={selectedIds.has(proxy.id) ? 'selected' : undefined}>
                    <TableCell>
                      <Checkbox
                        aria-label={`选择 ${proxy.name}`}
                        checked={selectedIds.has(proxy.id)}
                        onCheckedChange={() => toggleSelect(proxy.id)}
                      />
                    </TableCell>
                    <TableCell>
                      <div className="flex items-center gap-2">
                        <Network className="size-3.5 shrink-0 text-muted-foreground" />
                        <div className="min-w-0">
                          <div className="text-[12.5px] font-medium">{proxy.name}</div>
                          {proxy.remark ? <div className="text-[11px] text-muted-foreground">{proxy.remark}</div> : null}
                        </div>
                      </div>
                    </TableCell>
                    <TableCell>
                      <Badge tone="info">{protocolLabels[proxy.protocol] || proxy.protocol}</Badge>
                    </TableCell>
                    <TableCell>
                      <span className="font-mono text-[11.5px]">
                        {proxy.host}:{proxy.port}
                      </span>
                    </TableCell>
                    <TableCell className="text-muted-foreground">{proxy.hasAuth ? proxy.username || '已配置' : '无'}</TableCell>
                    <TableCell>
                      <span className="font-mono text-[12px]">{proxy.bindCount}</span>
                    </TableCell>
                    <TableCell>
                      <Badge tone={proxy.enabled ? 'success' : 'neutral'} dot>
                        {proxy.enabled ? '启用' : '禁用'}
                      </Badge>
                    </TableCell>
                    <TableCell>
                      {probe ? (
                        <span title={probe.message}>
                          <Badge tone={probe.reachable ? 'success' : 'danger'}>
                            {probe.reachable ? `${probe.latencyMs}ms` : '失败'}
                          </Badge>
                        </span>
                      ) : (
                        <span className="text-[11.5px] text-muted-foreground/60">-</span>
                      )}
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex items-center justify-end gap-0.5">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          aria-label="测试连接"
                          title="测试连接"
                          disabled={testingId === proxy.id}
                          onClick={() => void testSaved(proxy)}
                        >
                          <Zap className={testingId === proxy.id ? 'animate-pulse' : undefined} />
                        </Button>
                        <Button variant="ghost" size="icon-sm" aria-label="编辑" title="编辑" onClick={() => editProxy(proxy)}>
                          <Pencil />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="text-muted-foreground hover:text-destructive"
                          aria-label="删除"
                          title="删除"
                          onClick={() => setDeleteTarget(proxy)}
                        >
                          <Trash2 />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                )
              })
            )}
          </TableBody>
        </Table>

        {total > 0 ? (
          <div className="border-t border-border">
            <Pagination
              page={page}
              pageSize={pageSize}
              total={total}
              onPage={next => void loadProxies(next)}
              onPageSize={size => {
                pageSizeRef.current = size
                setPageSize(size)
                void loadProxies(1)
              }}
            />
          </div>
        ) : null}
      </Panel>

      <Dialog
        open={showEditModal}
        onOpenChange={open => {
          if (!open) closeModal()
        }}
      >
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[620px]">
          <DialogHeader>
            <DialogTitle>{editingProxy ? '编辑代理' : '添加代理'}</DialogTitle>
            <DialogDescription>支持 HTTP、HTTPS 与 SOCKS5，绑定后 OCI 请求经代理转发。</DialogDescription>
          </DialogHeader>

          <form
            id="proxy-form"
            className="space-y-4"
            onSubmit={event => {
              event.preventDefault()
              void submitForm()
            }}
          >
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="proxy-quick-paste">快速粘贴</FieldLabel>
                <Input
                  id="proxy-quick-paste"
                  value={quickPaste}
                  placeholder="粘贴代理，例如 host:port:用户名:密码"
                  autoComplete="off"
                  onChange={event => handleQuickPaste(event.target.value)}
                />
                <FieldDescription className="text-[11px]">
                  支持 host:port:用户名:密码 或 http://用户名:密码@host:port，粘贴后自动填充下方字段。
                </FieldDescription>
              </Field>
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-[minmax(0,1fr)_140px]">
                <Field>
                  <FieldLabel htmlFor="proxy-name">代理名称</FieldLabel>
                  <Input
                    id="proxy-name"
                    value={form.name}
                    placeholder="例如：新加坡出口"
                    onChange={event => setForm(prev => ({ ...prev, name: event.target.value }))}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="proxy-protocol">协议</FieldLabel>
                  <Select
                    value={form.protocol}
                    onValueChange={value => setForm(prev => ({ ...prev, protocol: value as ProxyProtocol }))}
                  >
                    <SelectTrigger id="proxy-protocol" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {protocolOptions
                        .filter(item => item.value !== 'all')
                        .map(item => (
                          <SelectItem key={item.value} value={item.value}>
                            {item.label}
                          </SelectItem>
                        ))}
                    </SelectContent>
                  </Select>
                </Field>
              </div>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-[minmax(0,1fr)_120px]">
                <Field>
                  <FieldLabel htmlFor="proxy-host">代理地址</FieldLabel>
                  <Input
                    id="proxy-host"
                    value={form.host}
                    placeholder="127.0.0.1 或 proxy.example.com"
                    onChange={event => setForm(prev => ({ ...prev, host: event.target.value }))}
                    onPaste={event => {
                      const text = event.clipboardData.getData('text')
                      if (text.includes(':')) {
                        if (applyParsedProxy(text)) {
                          event.preventDefault()
                          setQuickPaste(text.trim())
                        }
                      }
                    }}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="proxy-port">端口</FieldLabel>
                  <Input
                    id="proxy-port"
                    type="number"
                    min={1}
                    max={65535}
                    value={String(form.port)}
                    onChange={event => setForm(prev => ({ ...prev, port: event.target.value === '' ? 0 : Number(event.target.value) }))}
                  />
                </Field>
              </div>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="proxy-user">用户名</FieldLabel>
                  <Input
                    id="proxy-user"
                    value={form.username}
                    placeholder="可选"
                    autoComplete="off"
                    onChange={event => setForm(prev => ({ ...prev, username: event.target.value }))}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="proxy-pass">密码</FieldLabel>
                  <Input
                    id="proxy-pass"
                    type="password"
                    value={form.password}
                    placeholder={editingProxy ? '留空表示不修改' : '可选'}
                    autoComplete="new-password"
                    onChange={event => setForm(prev => ({ ...prev, password: event.target.value }))}
                  />
                </Field>
              </div>

              <Field>
                <FieldLabel htmlFor="proxy-remark">备注</FieldLabel>
                <Textarea
                  id="proxy-remark"
                  rows={2}
                  value={form.remark}
                  placeholder="可选，例如：仅用于 ap-singapore-1"
                  onChange={event => setForm(prev => ({ ...prev, remark: event.target.value }))}
                />
              </Field>
            </FieldGroup>

            <div className="flex items-center justify-between gap-3 border-t border-border pt-4">
              <label className="flex items-center gap-2 text-[12px] text-muted-foreground">
                <Switch
                  aria-label="启用代理"
                  checked={form.enabled}
                  onCheckedChange={checked => setForm(prev => ({ ...prev, enabled: checked }))}
                />
                {form.enabled ? '启用' : '禁用'}
              </label>
              <Button type="button" variant="outline" size="sm" disabled={testing} onClick={() => void testForm()}>
                <Zap className={testing ? 'animate-pulse' : undefined} />
                {testing ? '测试中' : '测试连接'}
              </Button>
            </div>

            {testResult ? (
              <Alert
                variant={testResult.reachable ? 'default' : 'destructive'}
                className={cn(testResult.reachable && 'border-success/30 bg-success/5 text-success')}
              >
                {testResult.reachable ? <CheckCircle2 /> : <XCircle />}
                <AlertTitle>{testResult.message}</AlertTitle>
                {testResult.reachable ? (
                  <AlertDescription className="text-[11.5px]">
                    延迟 {testResult.latencyMs}ms{testResult.egressIp ? ` · 出口 IP ${testResult.egressIp}` : ''}
                  </AlertDescription>
                ) : null}
              </Alert>
            ) : null}
          </form>

          <DialogFooter>
            <Button variant="outline" onClick={closeModal} disabled={submitting}>
              取消
            </Button>
            <Button type="submit" form="proxy-form" disabled={submitting}>
              {submitting ? '提交中' : editingProxy ? '保存' : '添加'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={showImportModal} onOpenChange={setShowImportModal}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[620px]">
          <DialogHeader>
            <DialogTitle>批量导入代理</DialogTitle>
            <DialogDescription>每行一个代理，重复代理自动跳过，格式错误会按行提示。</DialogDescription>
          </DialogHeader>

          <form
            id="proxy-import-form"
            className="space-y-4"
            onSubmit={event => {
              event.preventDefault()
              void submitImport()
            }}
          >
            <Field>
              <FieldLabel htmlFor="import-prefix">名称前缀</FieldLabel>
              <Input
                id="import-prefix"
                value={importPrefix}
                maxLength={32}
                placeholder="导入代理"
                onChange={event => setImportPrefix(event.target.value)}
              />
              <FieldDescription>未在行尾指定 #名称 时，按「前缀-序号」自动命名。</FieldDescription>
            </Field>

            <Field>
              <FieldLabel htmlFor="import-list">代理列表</FieldLabel>
              <Textarea
                id="import-list"
                rows={8}
                className="font-mono text-[12px]"
                value={importText}
                placeholder={`1.2.3.4:8080
5.6.7.8:1080:user:pass
socks5://user:pass@9.9.9.9:1080#新加坡
https://proxy.example.com:8443`}
                onChange={event => setImportText(event.target.value)}
              />
              <FieldDescription>
                host:port、host:port:user:pass、http/https/socks5 URL 三种写法；行尾 #名称 可命名，# 开头的整行视为注释。
              </FieldDescription>
            </Field>

            {importResult ? (
              <div className="space-y-2 rounded-lg border border-border bg-muted/40 p-3 text-[12px]">
                <div className="flex flex-wrap gap-4">
                  <span className="text-success">导入 {importResult.imported}</span>
                  <span className="text-muted-foreground">跳过 {importResult.skipped}</span>
                  <span className={importResult.failed ? 'text-destructive' : 'text-muted-foreground'}>
                    失败 {importResult.failed}
                  </span>
                </div>
                {importResult.errors.length ? (
                  <ul className="max-h-32 space-y-1 overflow-y-auto font-mono text-[11px] text-destructive">
                    {importResult.errors.map((error, index) => (
                      <li key={index}>{error}</li>
                    ))}
                  </ul>
                ) : null}
              </div>
            ) : null}
          </form>

          <DialogFooter>
            <Button variant="outline" onClick={() => setShowImportModal(false)} disabled={importing}>
              关闭
            </Button>
            <Button type="submit" form="proxy-import-form" disabled={importing}>
              {importing ? '导入中' : '开始导入'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={open => {
          if (!open) setDeleteTarget(null)
        }}
        title="删除代理"
        description={deleteTarget ? `删除「${deleteTarget.name}」${deleteSuffix}。` : ''}
        confirmLabel="删除"
        destructive
        loading={deleting}
        onConfirm={() => void deleteProxy()}
      />

      <ConfirmDialog
        open={batchDeleteOpen}
        onOpenChange={setBatchDeleteOpen}
        title="批量删除代理"
        description={`将删除选中的 ${selectedIds.size} 个代理，相关配置改为直连。`}
        confirmLabel="删除"
        destructive
        loading={deleting}
        onConfirm={() => void batchDelete()}
      />
    </div>
  )
}
