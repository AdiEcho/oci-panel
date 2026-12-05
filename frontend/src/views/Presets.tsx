import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Check, KeyRound, Pencil, Plus, RefreshCw, Server, Settings2, Trash2 } from 'lucide-react'
import { keyApi, ociApi, presetApi } from '@/api'
import type { ConfigItem, KeyItem, Preset, ShapeInfo } from '@/api'
import { Badge } from '@/components/ui/status-badge'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { PageHeader } from '@/components/ui/page-header'
import { Panel } from '@/components/ui/panel'
import { Pagination } from '@/components/ui/pagination'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { toast } from '@/lib/toast'
import { cn } from '@/lib/utils'

interface PresetFormState {
  name: string
  ocpus: number
  memory: number
  disk: number
  bootVolumeVpu: number
  architecture: string
  shape: string
  operationSystem: string
  imageId: string
  sshKeyId: string
  description: string
}

const blankForm = (): PresetFormState => ({
  name: '',
  ocpus: 1,
  memory: 6,
  disk: 50,
  bootVolumeVpu: 10,
  architecture: 'ARM',
  shape: '',
  operationSystem: 'Ubuntu',
  imageId: '',
  sshKeyId: '',
  description: ''
})

const alwaysFreeShapeNames = ['VM.Standard.A1.Flex', 'VM.Standard.E2.1.Micro']

const fallbackShape = (architecture: string) => (architecture === 'AMD' ? 'VM.Standard.E2.1.Micro' : 'VM.Standard.A1.Flex')

const architectureOptions = [
  { value: 'ARM', label: 'ARM' },
  { value: 'AMD', label: 'AMD' }
]

const operationSystemOptions = [
  { value: 'Ubuntu', label: 'Ubuntu' },
  { value: 'CentOS', label: 'CentOS' },
  { value: 'Oracle Linux', label: 'Oracle Linux' }
]

const vpuOptions = [10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120].map(vpu => ({
  value: String(vpu),
  label: String(vpu)
}))

const fmt = (value: number) => {
  if (!value) return '0'
  return Number.isInteger(value) ? String(value) : value.toFixed(1)
}

const shapeSummary = (shape: ShapeInfo) =>
  shape.isFlex
    ? `${fmt(shape.minOcpus)}-${fmt(shape.maxOcpus)} 核 · ${fmt(shape.minMemoryInGBs)}-${fmt(shape.maxMemoryInGBs)} GB`
    : `${fmt(shape.ocpus)} 核 · ${fmt(shape.memoryInGBs)} GB`

// 预估价格：官方按需单价（USD），前端按实际选择估算。
const money = (value: number) => value.toFixed(4).replace(/0+$/, '').replace(/\.$/, '')

const hourlyFor = (shape: ShapeInfo, ocpus: number, memory: number): number | null => {
  if (!shape.price) return null
  if (shape.freeTier) {
    // 永久免费规格只对超出免费额度的部分计费。
    const extraOcpus = Math.max(0, ocpus - shape.freeTierMaxOcpus)
    const extraMemory = Math.max(0, memory - shape.freeTierMaxMemoryInGBs)
    if (extraOcpus === 0 && extraMemory === 0) return 0
    return extraOcpus * shape.price.ocpuHourly + extraMemory * shape.price.memoryGbHourly
  }
  if (shape.price.billedBy === 'gpu') {
    return shape.price.gpuHourly * Math.max(1, shape.gpus)
  }
  let hourly = ocpus * shape.price.ocpuHourly + memory * shape.price.memoryGbHourly
  if (shape.price.nvmeTbHourly > 0 && shape.localDisks > 0) {
    hourly += ((shape.localDisks * shape.localDiskSizeInGBs) / 1024) * shape.price.nvmeTbHourly
  }
  return hourly
}

const unitPrice = (shape: ShapeInfo) => {
  if (!shape.price) return ''
  if (shape.price.billedBy === 'gpu') {
    return `$${money(shape.price.gpuHourly)}/GPU·时`
  }
  if (shape.isFlex) {
    return `$${money(shape.price.ocpuHourly)}/核·时 + $${money(shape.price.memoryGbHourly)}/GB·时`
  }
  const hourly = hourlyFor(shape, shape.ocpus, shape.memoryInGBs)
  if (hourly === null) return ''
  if (hourly === 0) return '免费额度内'
  return `≈ $${(hourly * 730).toFixed(2)}/月`
}

const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value))

const errorMessage = (err: unknown, fallback: string) => (err instanceof Error && err.message ? err.message : fallback)

export function Presets() {
  const [presets, setPresets] = useState<Preset[]>([])
  const [sshKeys, setSshKeys] = useState<KeyItem[]>([])
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)

  const [showModal, setShowModal] = useState(false)
  const [editing, setEditing] = useState<Preset | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<Preset | null>(null)
  const [deleting, setDeleting] = useState(false)

  const [ociConfigs, setOciConfigs] = useState<ConfigItem[]>([])
  const [shapeSourceId, setShapeSourceId] = useState('')
  const [shapes, setShapes] = useState<ShapeInfo[]>([])
  const [loadingShapes, setLoadingShapes] = useState(false)
  const [showAdvanced, setShowAdvancedState] = useState(false)
  const [form, setFormState] = useState<PresetFormState>(blankForm)

  // 异步流程（openModal → loadConfigs → loadShapes）需要在同一事件里读取最新值。
  const formRef = useRef<PresetFormState>(form)
  const showAdvancedRef = useRef(false)
  const ociConfigsRef = useRef<ConfigItem[]>([])
  const shapeSourceIdRef = useRef('')
  const shapesRef = useRef<ShapeInfo[]>([])

  const replaceForm = (next: PresetFormState) => {
    formRef.current = next
    setFormState(next)
  }

  const patchForm = (patch: Partial<PresetFormState>) => {
    const next = { ...formRef.current, ...patch }
    formRef.current = next
    setFormState(next)
  }

  const setShowAdvanced = (next: boolean) => {
    showAdvancedRef.current = next
    setShowAdvancedState(next)
  }

  const loadPresets = async () => {
    setLoading(true)
    try {
      const response = await presetApi.list()
      setPresets(response.data ?? [])
    } catch (err) {
      toast.error(errorMessage(err, '加载失败'))
    } finally {
      setLoading(false)
    }
  }

  const loadSSHKeys = async () => {
    try {
      const response = await keyApi.standalone()
      setSshKeys(response.data ?? [])
    } catch {
      setSshKeys([])
    }
  }

  useEffect(() => {
    void loadPresets()
    void loadSSHKeys()
  }, [])

  const selectedShape = shapes.find(shape => shape.shape === form.shape) ?? null
  const visibleShapes = showAdvanced ? shapes : shapes.filter(shape => shape.freeTier)
  const shapeMissing = !!form.shape && !loadingShapes && shapes.length > 0 && !selectedShape
  const isFlexSelected = selectedShape?.isFlex ?? true

  const selectedLimits = (() => {
    const shape = selectedShape
    if (!shape) {
      return { minOcpus: 0.1, maxOcpus: 64, minMemory: 1, maxMemory: 1024 }
    }
    const useFreeCap = shape.freeTier && !showAdvanced
    return {
      minOcpus: shape.minOcpus || 0.1,
      maxOcpus: (useFreeCap ? shape.freeTierMaxOcpus : shape.maxOcpus) || 64,
      minMemory: shape.minMemoryInGBs || 1,
      maxMemory: (useFreeCap ? shape.freeTierMaxMemoryInGBs : shape.maxMemoryInGBs) || 1024
    }
  })()

  const selectedHourly = selectedShape ? hourlyFor(selectedShape, form.ocpus, form.memory) : null

  const pageCount = Math.max(1, Math.ceil(presets.length / pageSize))
  const currentPage = Math.min(page, pageCount)
  const pagedPresets = presets.slice((currentPage - 1) * pageSize, currentPage * pageSize)

  const sshKeyOptions = [{ value: 'none', label: '不预设' }, ...sshKeys.map(key => ({ value: key.id, label: key.name }))]

  const loadConfigs = async () => {
    try {
      const response = await ociApi.userPage({ page: 1, pageSize: 100 })
      const list = response.data.list ?? []
      ociConfigsRef.current = list
      setOciConfigs(list)
      if (!shapeSourceIdRef.current && list.length > 0) {
        shapeSourceIdRef.current = list[0].id
        setShapeSourceId(list[0].id)
      }
    } catch {
      ociConfigsRef.current = []
      setOciConfigs([])
    }
  }

  const selectShapeWith = (shape: ShapeInfo) => {
    const useFreeCap = shape.freeTier && !showAdvancedRef.current
    const maxOcpus = (useFreeCap ? shape.freeTierMaxOcpus || shape.maxOcpus : shape.maxOcpus) || 64
    const maxMemory = (useFreeCap ? shape.freeTierMaxMemoryInGBs || shape.maxMemoryInGBs : shape.maxMemoryInGBs) || 1024

    let ocpus: number
    let memory: number
    if (shape.isFlex) {
      const defaultOcpus = useFreeCap ? shape.freeTierMaxOcpus || shape.ocpus : shape.ocpus
      const defaultMemory = useFreeCap ? shape.freeTierMaxMemoryInGBs || shape.memoryInGBs : shape.memoryInGBs
      ocpus = clamp(defaultOcpus || shape.minOcpus, shape.minOcpus || 0.1, maxOcpus)
      memory = clamp(defaultMemory || shape.minMemoryInGBs, shape.minMemoryInGBs || 1, maxMemory)
    } else {
      ocpus = shape.ocpus || 1
      memory = shape.memoryInGBs || 1
    }

    patchForm({
      shape: shape.shape,
      architecture: shape.architecture || formRef.current.architecture,
      ocpus,
      memory
    })
  }

  const loadShapes = async (clearCache = false) => {
    const config = ociConfigsRef.current.find(item => item.id === shapeSourceIdRef.current)
    if (!config) {
      shapesRef.current = []
      setShapes([])
      return
    }
    setLoadingShapes(true)
    try {
      const response = await ociApi.shapes({
        configId: config.id,
        region: config.ociRegion,
        clearCache
      })
      // 后端已按规格名去重，这里再兜底一次，避免旧缓存或异常响应渲染出重复卡片。
      const unique = new Map<string, ShapeInfo>()
      for (const shape of response.data || []) {
        if (shape.shape && !unique.has(shape.shape)) unique.set(shape.shape, shape)
      }
      const list = [...unique.values()]
      shapesRef.current = list
      setShapes(list)
      if (!formRef.current.shape) {
        const firstFree = list.find(shape => shape.freeTier)
        if (firstFree) selectShapeWith(firstFree)
      }
    } catch (err) {
      shapesRef.current = []
      setShapes([])
      toast.error(errorMessage(err, '获取规格列表失败'))
    } finally {
      setLoadingShapes(false)
    }
  }

  const handleShapeSourceChange = (value: string) => {
    // 切换账号后规格集合会变，保留已选规格名称，由 shapeMissing 提示是否仍可用。
    shapeSourceIdRef.current = value
    setShapeSourceId(value)
    void loadShapes()
  }

  const toggleAdvanced = () => {
    const next = !showAdvancedRef.current
    setShowAdvanced(next)
    if (!next) {
      const freeShapes = shapesRef.current.filter(shape => shape.freeTier)
      if (!freeShapes.some(shape => shape.shape === formRef.current.shape)) {
        if (freeShapes.length > 0) {
          selectShapeWith(freeShapes[0])
        } else {
          patchForm({ shape: fallbackShape(formRef.current.architecture) })
        }
      }
    }
  }

  const openModal = async (preset?: Preset) => {
    setEditing(preset ?? null)
    if (preset) {
      const shape = preset.shape || fallbackShape(preset.architecture)
      replaceForm({
        name: preset.name,
        ocpus: preset.ocpus,
        memory: preset.memory,
        disk: preset.disk,
        bootVolumeVpu: preset.bootVolumeVpu,
        architecture: preset.architecture,
        shape,
        operationSystem: preset.operationSystem,
        imageId: preset.imageId,
        sshKeyId: preset.sshKeyId,
        description: preset.description
      })
      setShowAdvanced(!alwaysFreeShapeNames.includes(shape))
    } else {
      replaceForm(blankForm())
      setShowAdvanced(false)
    }
    setShowModal(true)

    if (ociConfigsRef.current.length === 0) {
      await loadConfigs()
    }
    await loadShapes()

    // 旧预设没有 shape 时按架构补默认；已选规格保持原值，不覆盖 CPU/内存。
    if (!formRef.current.shape) {
      patchForm({ shape: fallbackShape(formRef.current.architecture) })
    }
    // 已存配置超出免费额度时自动展开高级设置，避免编辑时被免费上限误导。
    const shape = shapesRef.current.find(item => item.shape === formRef.current.shape)
    if (!showAdvancedRef.current && shape) {
      const maxOcpus = shape.freeTierMaxOcpus || shape.maxOcpus || 64
      const maxMemory = shape.freeTierMaxMemoryInGBs || shape.maxMemoryInGBs || 1024
      if (formRef.current.ocpus > maxOcpus || formRef.current.memory > maxMemory) {
        setShowAdvanced(true)
      }
    }
  }

  const closeModal = () => {
    setShowModal(false)
    setEditing(null)
  }

  const submitForm = async () => {
    const current = formRef.current
    if (!current.name.trim()) {
      toast.warning('请输入预设名称')
      return
    }
    setSubmitting(true)
    try {
      const payload = {
        name: current.name,
        ocpus: current.ocpus,
        memory: current.memory,
        disk: current.disk,
        bootVolumeVpu: current.bootVolumeVpu,
        architecture: current.architecture,
        shape: current.shape,
        operationSystem: current.operationSystem,
        imageId: current.imageId,
        sshKeyId: current.sshKeyId === 'none' ? '' : current.sshKeyId,
        description: current.description
      }
      if (editing) {
        await presetApi.update({ id: editing.id, ...payload })
        toast.success('预设已更新')
      } else {
        await presetApi.create(payload)
        toast.success('预设已创建')
      }
      closeModal()
      await loadPresets()
    } catch (err) {
      toast.error(errorMessage(err, '操作失败'))
    } finally {
      setSubmitting(false)
    }
  }

  const deletePreset = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await presetApi.delete(deleteTarget.id)
      toast.success('预设已删除')
      setDeleteTarget(null)
      await loadPresets()
    } catch (err) {
      toast.error(errorMessage(err, '删除失败'))
    } finally {
      setDeleting(false)
    }
  }

  return (
    <div className="space-y-5">
      <PageHeader
        title="预设配置"
        description="保存可复用的实例规格、系统与密钥组合，创建实例时一键套用。"
        actions={
          <Button size="sm" onClick={() => void openModal()}>
            <Plus />
            新建预设
          </Button>
        }
      />

      <Panel flush>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>预设</TableHead>
              <TableHead>配置</TableHead>
              <TableHead>架构 / 系统</TableHead>
              <TableHead>SSH 密钥</TableHead>
              <TableHead className="hidden lg:table-cell">创建时间</TableHead>
              <TableHead className="text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              Array.from({ length: 4 }).map((_, index) => (
                <TableRow key={index}>
                  <TableCell colSpan={6}>
                    <Skeleton className="h-7 w-full" />
                  </TableCell>
                </TableRow>
              ))
            ) : !presets.length ? (
              <TableRow>
                <TableCell colSpan={6} className="p-0">
                  <Empty className="border-0 py-14">
                    <EmptyHeader>
                      <EmptyMedia variant="icon">
                        <Server />
                      </EmptyMedia>
                      <EmptyTitle>还没有预设</EmptyTitle>
                      <EmptyDescription>把常用的规格、系统与密钥保存成模板，创建实例时直接选用。</EmptyDescription>
                    </EmptyHeader>
                    <Button size="sm" onClick={() => void openModal()}>
                      <Plus />
                      创建第一个预设
                    </Button>
                  </Empty>
                </TableCell>
              </TableRow>
            ) : (
              pagedPresets.map(preset => (
                <TableRow key={preset.id}>
                  <TableCell>
                    <div className="min-w-0">
                      <p className="text-[12.5px] font-medium">{preset.name}</p>
                      {preset.description ? (
                        <p className="max-w-[220px] truncate text-[11px] text-muted-foreground">{preset.description}</p>
                      ) : null}
                    </div>
                  </TableCell>
                  <TableCell>
                    <p className="font-mono text-[11.5px] tabular-nums">
                      {[
                        preset.ocpus ? `${preset.ocpus} 核` : '',
                        preset.memory ? `${preset.memory} GB` : '',
                        preset.disk ? `${preset.disk} GB 盘` : ''
                      ]
                        .filter(Boolean)
                        .join(' · ') || '—'}
                    </p>
                  </TableCell>
                  <TableCell>
                    <div className="flex flex-wrap gap-1">
                      {preset.architecture ? <Badge tone="info">{preset.architecture}</Badge> : null}
                      {preset.operationSystem ? <Badge>{preset.operationSystem}</Badge> : null}
                    </div>
                    {preset.shape ? (
                      <p className="mt-1 max-w-[220px] truncate font-mono text-[10.5px] text-muted-foreground">{preset.shape}</p>
                    ) : null}
                  </TableCell>
                  <TableCell>
                    {preset.sshKeyName ? (
                      <span className="flex items-center gap-1.5 text-[12px]">
                        <KeyRound className="size-3.5 shrink-0 text-muted-foreground" />
                        {preset.sshKeyName}
                      </span>
                    ) : (
                      <span className="text-[12px] text-muted-foreground/70">未设置</span>
                    )}
                  </TableCell>
                  <TableCell className="hidden font-mono text-[11px] text-muted-foreground lg:table-cell">
                    {preset.createTime || '—'}
                  </TableCell>
                  <TableCell className="text-right">
                    <div className="flex items-center justify-end gap-0.5">
                      <Button variant="ghost" size="sm" onClick={() => void openModal(preset)}>
                        <Pencil />
                        编辑
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className="text-muted-foreground hover:text-destructive"
                        aria-label="删除预设"
                        title="删除预设"
                        onClick={() => setDeleteTarget(preset)}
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

        {presets.length > 0 ? (
          <div className="border-t border-border">
            <Pagination
              page={currentPage}
              pageSize={pageSize}
              total={presets.length}
              onPage={setPage}
              onPageSize={size => {
                setPageSize(size)
                setPage(1)
              }}
            />
          </div>
        ) : null}
      </Panel>

      <Dialog
        open={showModal}
        onOpenChange={open => {
          if (!open) closeModal()
        }}
      >
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[860px]">
          <DialogHeader>
            <DialogTitle>{editing ? '编辑预设' : '新建预设'}</DialogTitle>
            <DialogDescription>选择可创建的实例规格，并配置创建实例时的默认参数。</DialogDescription>
          </DialogHeader>

          <form
            id="preset-form"
            className="space-y-4"
            onSubmit={event => {
              event.preventDefault()
              void submitForm()
            }}
          >
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="preset-name">预设名称</FieldLabel>
                <Input
                  id="preset-name"
                  value={form.name}
                  placeholder="例如：ARM 4 核 24G"
                  onChange={event => patchForm({ name: event.target.value })}
                />
              </Field>

              <Field>
                <FieldLabel htmlFor="preset-source">规格查询账号</FieldLabel>
                <Select value={shapeSourceId} onValueChange={handleShapeSourceChange}>
                  <SelectTrigger id="preset-source" className="w-full">
                    <SelectValue placeholder="选择 OCI 配置" />
                  </SelectTrigger>
                  <SelectContent>
                    {ociConfigs.map(config => (
                      <SelectItem key={config.id} value={config.id}>
                        {config.username} ({config.ociRegion})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FieldDescription>规格来自所选账号所在区域，结果会缓存；默认只显示永久免费规格。</FieldDescription>
              </Field>
            </FieldGroup>

            <div className="space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-[12.5px] font-medium">实例规格</span>
                <div className="flex items-center gap-2">
                  {shapeSourceId ? (
                    <Button
                      size="sm"
                      variant="outline"
                      aria-label="刷新规格缓存"
                      disabled={loadingShapes}
                      onClick={() => void loadShapes(true)}
                    >
                      <RefreshCw className={loadingShapes ? 'animate-spin' : undefined} />
                      刷新
                    </Button>
                  ) : null}
                  <Button size="sm" variant="outline" onClick={toggleAdvanced}>
                    <Settings2 />
                    {showAdvanced ? '仅看免费' : '全部规格'}
                  </Button>
                </div>
              </div>

              {loadingShapes ? (
                <div className="flex h-32 items-center justify-center rounded-lg border border-dashed border-border">
                  <Spinner />
                </div>
              ) : visibleShapes.length ? (
                <div className="grid max-h-[300px] grid-cols-1 gap-2 overflow-y-auto pr-1 sm:grid-cols-2 lg:grid-cols-3">
                  {visibleShapes.map(shape => {
                    const active = form.shape === shape.shape
                    return (
                      <button
                        key={shape.shape}
                        type="button"
                        aria-pressed={active}
                        onClick={() => selectShapeWith(shape)}
                        className={cn(
                          'relative min-w-0 rounded-lg border p-3 text-left transition-colors',
                          active
                            ? 'border-primary bg-primary/10 ring-1 ring-primary'
                            : 'border-border bg-card hover:border-primary/50 hover:bg-muted/50'
                        )}
                      >
                        <div className="flex items-center justify-between gap-1">
                          <div className="flex items-center gap-1">
                            <Badge tone={shape.architecture === 'ARM' ? 'info' : 'neutral'}>{shape.architecture}</Badge>
                            {shape.freeTier ? <Badge tone="success">免费</Badge> : null}
                          </div>
                          {active ? <Check className="size-3.5 shrink-0 text-primary" /> : null}
                        </div>
                        <p className="mt-2 truncate text-[12px] font-medium" title={shape.shape}>
                          {shape.shape}
                        </p>
                        <p className="text-[11px] text-muted-foreground">{shapeSummary(shape)}</p>
                        {shape.price ? (
                          <p
                            className="text-[10.5px] font-medium text-primary"
                            title={`价格来源: ${shape.price.source} · ${shape.price.updatedAt}`}
                          >
                            {unitPrice(shape)}
                          </p>
                        ) : null}
                        <p className="truncate text-[10.5px] text-muted-foreground/80" title={shape.processorDescription}>
                          {shape.processorDescription}
                        </p>
                        {shape.localDisks > 0 ? (
                          <p className="truncate text-[10.5px] text-muted-foreground">
                            本地盘 {shape.localDisks}× {fmt(shape.localDiskSizeInGBs)}GB
                          </p>
                        ) : null}
                        {shape.gpus > 0 ? (
                          <p className="truncate text-[10.5px] text-warning">
                            {shape.gpus}× {shape.gpuDescription}
                          </p>
                        ) : null}
                      </button>
                    )
                  })}
                </div>
              ) : (
                <div className="space-y-3 rounded-lg border border-dashed border-border p-4">
                  <div className="flex items-center gap-2 text-[12px] text-muted-foreground">
                    <Server className="size-4 shrink-0" />
                    {!ociConfigs.length ? (
                      <span>
                        暂无 OCI 配置，无法读取区域规格。
                        <Link to="/configs" className="ml-1 text-primary hover:underline">
                          先添加配置
                        </Link>
                      </span>
                    ) : showAdvanced ? (
                      <span>该区域未返回可用规格，可手动填写 CPU 与内存。</span>
                    ) : (
                      <span>该区域暂无免费规格，可切换到全部规格查看。</span>
                    )}
                  </div>
                  <div className="max-w-[200px]">
                    <Select value={form.architecture} onValueChange={value => patchForm({ architecture: value })}>
                      <SelectTrigger className="w-full" aria-label="架构">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {architectureOptions.map(item => (
                          <SelectItem key={item.value} value={item.value}>
                            {item.label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                </div>
              )}

              {shapeMissing ? (
                <p className="text-[11.5px] text-warning">已选规格不在当前区域可用列表中，提交后由后端按架构回退默认规格。</p>
              ) : selectedShape?.freeTier ? (
                <p className="text-[11.5px] text-muted-foreground">
                  免费额度：{selectedShape.freeTierMaxOcpus} 核 / {selectedShape.freeTierMaxMemoryInGBs} GB
                  {showAdvanced ? '（超出免费额度按量计费）' : ''}
                </p>
              ) : null}
              {selectedHourly !== null ? (
                <p className="text-[11.5px] text-muted-foreground">
                  {selectedHourly === 0 ? (
                    <span>预估 $0.00/月（免费额度内）</span>
                  ) : (
                    <span>
                      预估 ≈ ${(selectedHourly * 730).toFixed(2)}/月 · ${selectedHourly.toFixed(3)}/小时
                    </span>
                  )}{' '}
                  · 按需价 USD，730 小时/月，不含引导卷与网络
                </p>
              ) : null}
            </div>

            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="preset-shape">规格名称</FieldLabel>
                <Input
                  id="preset-shape"
                  className="font-mono text-[12px]"
                  value={form.shape}
                  placeholder="例如：VM.Standard.A1.Flex"
                  onChange={event => patchForm({ shape: event.target.value })}
                />
              </Field>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
                <Field>
                  <FieldLabel htmlFor="preset-ocpus">CPU 核心数</FieldLabel>
                  <Input
                    id="preset-ocpus"
                    type="number"
                    step={1}
                    min={selectedLimits.minOcpus}
                    max={selectedLimits.maxOcpus}
                    disabled={!isFlexSelected}
                    value={String(form.ocpus)}
                    onChange={event => patchForm({ ocpus: event.target.value === '' ? 0 : Number(event.target.value) })}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="preset-memory">内存 (GB)</FieldLabel>
                  <Input
                    id="preset-memory"
                    type="number"
                    step={1}
                    min={selectedLimits.minMemory}
                    max={selectedLimits.maxMemory}
                    disabled={!isFlexSelected}
                    value={String(form.memory)}
                    onChange={event => patchForm({ memory: event.target.value === '' ? 0 : Number(event.target.value) })}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="preset-disk">磁盘 (GB)</FieldLabel>
                  <Input
                    id="preset-disk"
                    type="number"
                    min={50}
                    value={String(form.disk)}
                    onChange={event => patchForm({ disk: event.target.value === '' ? 0 : Number(event.target.value) })}
                  />
                </Field>
              </div>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="preset-arch">架构</FieldLabel>
                  <Select value={form.architecture} onValueChange={value => patchForm({ architecture: value })}>
                    <SelectTrigger id="preset-arch" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {architectureOptions.map(item => (
                        <SelectItem key={item.value} value={item.value}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
                <Field>
                  <FieldLabel htmlFor="preset-os">操作系统</FieldLabel>
                  <Select value={form.operationSystem} onValueChange={value => patchForm({ operationSystem: value })}>
                    <SelectTrigger id="preset-os" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {operationSystemOptions.map(item => (
                        <SelectItem key={item.value} value={item.value}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              </div>

              {showAdvanced ? (
                <div className="space-y-3 rounded-lg border border-dashed border-border p-4">
                  <p className="flex items-center gap-2 text-[12.5px] font-medium">
                    <Settings2 className="size-4 text-muted-foreground" />
                    高级设置
                  </p>
                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <Field>
                      <FieldLabel htmlFor="preset-vpu">VPU / GB</FieldLabel>
                      <Select
                        value={String(form.bootVolumeVpu)}
                        onValueChange={value => patchForm({ bootVolumeVpu: Number(value) })}
                      >
                        <SelectTrigger id="preset-vpu" className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {vpuOptions.map(item => (
                            <SelectItem key={item.value} value={item.value}>
                              {item.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="preset-image">系统版本（镜像 ID）</FieldLabel>
                      <Input
                        id="preset-image"
                        className="font-mono text-[12px]"
                        value={form.imageId}
                        placeholder="留空则自动选择最新版本"
                        onChange={event => patchForm({ imageId: event.target.value })}
                      />
                    </Field>
                  </div>
                </div>
              ) : null}

              <Field>
                <FieldLabel htmlFor="preset-key">SSH 公钥</FieldLabel>
                <Select
                  value={form.sshKeyId || 'none'}
                  onValueChange={value => patchForm({ sshKeyId: value === 'none' ? '' : value })}
                >
                  <SelectTrigger id="preset-key" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {sshKeyOptions.map(item => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FieldDescription>
                  <Link to="/keys" className="text-primary hover:underline">
                    管理密钥
                  </Link>
                </FieldDescription>
              </Field>

              <Field>
                <FieldLabel htmlFor="preset-desc">备注说明</FieldLabel>
                <Textarea
                  id="preset-desc"
                  rows={2}
                  value={form.description}
                  placeholder="可选，记录该预设的用途"
                  onChange={event => patchForm({ description: event.target.value })}
                />
              </Field>
            </FieldGroup>
          </form>

          <DialogFooter>
            <Button variant="outline" onClick={closeModal} disabled={submitting}>
              取消
            </Button>
            <Button type="submit" form="preset-form" disabled={submitting}>
              {submitting ? '提交中' : editing ? '保存' : '创建'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={open => {
          if (!open) setDeleteTarget(null)
        }}
        title="删除预设"
        description={deleteTarget ? `将删除预设「${deleteTarget.name}」，已创建的实例不受影响。` : ''}
        confirmLabel="删除"
        destructive
        loading={deleting}
        onConfirm={() => void deletePreset()}
      />
    </div>
  )
}
