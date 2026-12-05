import { useCallback, useEffect, useState } from 'react'
import { Database, Flame, Play, Plus, RotateCcw, Square, Trash2 } from 'lucide-react'
import { mysqlApi, ociApi, type MysqlAction, type MysqlDbSystemInfo, type MysqlShapeInfo } from '@/api'
import { toast } from '@/lib/toast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { Badge, type Tone } from '@/components/ui/status-badge'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { useConfirm } from '../confirm'
import type { VcnDetails } from '../types'

interface MysqlTabProps {
  userId: string
  refreshKey?: number
  onLoadingChange: (loading: boolean) => void
}

interface SubnetOption {
  id: string
  label: string
}

const AD_AUTO = '__auto__'

const stateTone = (state: string): Tone => {
  if (state === 'ACTIVE') return 'success'
  if (state === 'INACTIVE') return 'neutral'
  if (state === 'CREATING' || state === 'UPDATING') return 'warning'
  return 'warning'
}

function SystemTile({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="rounded-lg bg-muted/40 p-3">
      <span className="mb-1 block text-[11.5px] text-muted-foreground">{label}</span>
      {children}
    </div>
  )
}

/** 配置详情「MySQL HeatWave」标签页：DB System 生命周期、创建，以及 HeatWave 集群管理。 */
export function MysqlTab({ userId, refreshKey, onLoadingChange }: MysqlTabProps) {
  const [systems, setSystems] = useState<MysqlDbSystemInfo[]>([])
  const [shapes, setShapes] = useState<MysqlShapeInfo[]>([])
  const [ads, setAds] = useState<string[]>([])
  const [subnets, setSubnets] = useState<SubnetOption[]>([])
  const [loading, setLoading] = useState(false)
  const [actionLoading, setActionLoading] = useState<Record<string, boolean>>({})

  const [showCreate, setShowCreate] = useState(false)
  const [creating, setCreating] = useState(false)
  const [createForm, setCreateForm] = useState({
    displayName: '',
    shapeName: '',
    subnetId: '',
    availabilityDomain: '',
    adminUsername: 'admin',
    adminPassword: '',
    dataStorageSizeInGBs: '50',
    isHighlyAvailable: false,
    mysqlVersion: ''
  })

  const [showAddHeatWave, setShowAddHeatWave] = useState(false)
  const [addingHeatWave, setAddingHeatWave] = useState(false)
  const [heatWaveForm, setHeatWaveForm] = useState({
    dbSystemId: '',
    shapeName: '',
    clusterSize: '2',
    isLakehouseEnabled: false
  })

  const [confirm, confirmDialog] = useConfirm()

  const heatWaveShapes = shapes.filter(shape => shape.supportsHeatWave)
  const dbShapes = shapes.filter(shape => !shape.isSupportedFor.length || shape.isSupportedFor.includes('DBSYSTEM'))

  const load = useCallback(async () => {
    if (!userId) return
    setLoading(true)
    onLoadingChange(true)
    try {
      const [systemRes, shapeRes, adRes, vcnRes] = await Promise.allSettled([
        mysqlApi.systems(userId),
        mysqlApi.shapes({ configId: userId }),
        mysqlApi.availabilityDomains(userId),
        ociApi.detailsVCNs({ configId: userId })
      ])

      if (systemRes.status === 'fulfilled') {
        setSystems(systemRes.value.data || [])
      } else {
        setSystems([])
        toast.error(systemRes.reason instanceof Error ? systemRes.reason.message : '加载 MySQL DB System 失败')
      }

      if (shapeRes.status === 'fulfilled') {
        setShapes(shapeRes.value.data || [])
      } else {
        toast.error(shapeRes.reason instanceof Error ? shapeRes.reason.message : '加载 MySQL 形状失败')
      }

      if (adRes.status === 'fulfilled') setAds(adRes.value.data || [])

      if (vcnRes.status === 'fulfilled') {
        const options: SubnetOption[] = []
        for (const vcn of (vcnRes.value.data || []) as VcnDetails[]) {
          for (const subnet of vcn.subnets || []) {
            options.push({
              id: subnet.id,
              label: `${vcn.displayName || vcn.id} / ${subnet.displayName || subnet.id}${
                subnet.cidrBlock ? ` (${subnet.cidrBlock})` : ''
              }`
            })
          }
        }
        setSubnets(options)
      }
    } finally {
      setLoading(false)
      onLoadingChange(false)
    }
  }, [userId, onLoadingChange])

  useEffect(() => {
    void load()
  }, [load, refreshKey])

  const markAction = (key: string, busy: boolean) => {
    setActionLoading(current => {
      if (busy) return { ...current, [key]: true }
      const next = { ...current }
      delete next[key]
      return next
    })
  }

  const openCreate = () => {
    setCreateForm({
      displayName: '',
      shapeName: dbShapes[0]?.name || '',
      subnetId: '',
      availabilityDomain: '',
      adminUsername: 'admin',
      adminPassword: '',
      dataStorageSizeInGBs: '50',
      isHighlyAvailable: false,
      mysqlVersion: ''
    })
    setShowCreate(true)
  }

  const submitCreate = async () => {
    if (!createForm.shapeName || !createForm.subnetId) {
      toast.warning('请选择形状与子网')
      return
    }
    if (!createForm.adminUsername.trim() || !createForm.adminPassword) {
      toast.warning('请填写管理员用户名与密码')
      return
    }
    setCreating(true)
    try {
      await mysqlApi.create({
        configId: userId,
        displayName: createForm.displayName || undefined,
        shapeName: createForm.shapeName,
        subnetId: createForm.subnetId,
        availabilityDomain: createForm.availabilityDomain || undefined,
        adminUsername: createForm.adminUsername.trim(),
        adminPassword: createForm.adminPassword,
        dataStorageSizeInGBs: Number(createForm.dataStorageSizeInGBs) || undefined,
        isHighlyAvailable: createForm.isHighlyAvailable,
        mysqlVersion: createForm.mysqlVersion || undefined
      })
      toast.success('DB System 创建任务已提交')
      setShowCreate(false)
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '创建 MySQL DB System 失败')
    } finally {
      setCreating(false)
    }
  }

  const runAction = async (system: MysqlDbSystemInfo, action: MysqlAction) => {
    const key = `${system.id}:${action}`
    markAction(key, true)
    try {
      await mysqlApi.action({ configId: userId, dbSystemId: system.id, action })
      toast.success(`${action} 操作已提交`)
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '操作失败')
    } finally {
      markAction(key, false)
    }
  }

  const removeSystem = async (system: MysqlDbSystemInfo) => {
    const ok = await confirm(`确定删除 DB System「${system.displayName}」？此操作不可恢复。`, {
      confirmLabel: '删除',
      destructive: true
    })
    if (!ok) return
    const key = `${system.id}:DELETE`
    markAction(key, true)
    try {
      await mysqlApi.remove({ configId: userId, dbSystemId: system.id })
      toast.success('删除任务已提交')
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '删除失败')
    } finally {
      markAction(key, false)
    }
  }

  const openAddHeatWave = (system: MysqlDbSystemInfo) => {
    setHeatWaveForm({
      dbSystemId: system.id,
      shapeName: heatWaveShapes[0]?.name || '',
      clusterSize: '2',
      isLakehouseEnabled: false
    })
    setShowAddHeatWave(true)
  }

  const submitAddHeatWave = async () => {
    if (!heatWaveForm.shapeName) {
      toast.warning('请选择 HeatWave 形状')
      return
    }
    setAddingHeatWave(true)
    try {
      await mysqlApi.addHeatWave({
        configId: userId,
        dbSystemId: heatWaveForm.dbSystemId,
        shapeName: heatWaveForm.shapeName,
        clusterSize: Number(heatWaveForm.clusterSize) || 1,
        isLakehouseEnabled: heatWaveForm.isLakehouseEnabled
      })
      toast.success('HeatWave 集群创建任务已提交')
      setShowAddHeatWave(false)
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '添加 HeatWave 集群失败')
    } finally {
      setAddingHeatWave(false)
    }
  }

  const runHeatWaveAction = async (system: MysqlDbSystemInfo, action: MysqlAction) => {
    const key = `${system.id}:HW:${action}`
    markAction(key, true)
    try {
      await mysqlApi.heatWaveAction({ configId: userId, dbSystemId: system.id, action })
      toast.success(`HeatWave ${action} 操作已提交`)
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'HeatWave 操作失败')
    } finally {
      markAction(key, false)
    }
  }

  const removeHeatWave = async (system: MysqlDbSystemInfo) => {
    const ok = await confirm(`确定删除「${system.displayName}」的 HeatWave 集群？`, {
      confirmLabel: '删除',
      destructive: true
    })
    if (!ok) return
    const key = `${system.id}:HW:DELETE`
    markAction(key, true)
    try {
      await mysqlApi.deleteHeatWave({ configId: userId, dbSystemId: system.id })
      toast.success('HeatWave 集群删除任务已提交')
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '删除 HeatWave 集群失败')
    } finally {
      markAction(key, false)
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-[12.5px] text-muted-foreground">MySQL HeatWave 数据库系统与分析集群</p>
        <Button size="sm" onClick={openCreate}>
          <Plus />
          创建 DB System
        </Button>
      </div>

      {loading ? (
        <div className="flex items-center justify-center py-12">
          <Spinner aria-label="加载中" />
        </div>
      ) : systems.length === 0 ? (
        <Empty className="border-0 py-14">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <Database />
            </EmptyMedia>
            <EmptyTitle>暂无 MySQL DB System</EmptyTitle>
            <EmptyDescription>创建 DB System 后，可在此管理运行状态与 HeatWave 集群。</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <div className="space-y-3">
          {systems.map(system => (
            <section key={system.id} className="rounded-xl border border-border bg-card p-4">
              <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
                <div className="flex min-w-0 items-center gap-3">
                  <div className="grid size-9 shrink-0 place-items-center rounded-lg border border-border bg-muted/40">
                    <Database className="size-4 text-muted-foreground" />
                  </div>
                  <div className="min-w-0">
                    <h4 className="truncate text-[13.5px] font-medium text-foreground">{system.displayName}</h4>
                    <p className="truncate font-mono text-[11px] text-muted-foreground">
                      {system.id.slice(0, 40)}...
                    </p>
                  </div>
                </div>
                <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">
                  <Badge tone={stateTone(system.lifecycleState)} className="font-mono">
                    {system.lifecycleState}
                  </Badge>
                  {system.isHighlyAvailable ? <Badge tone="success">高可用</Badge> : null}
                  {system.isHeatWaveClusterAttached ? <Badge tone="success">HeatWave</Badge> : null}
                  <Badge tone="neutral" className="font-mono">
                    MySQL {system.mysqlVersion || '-'}
                  </Badge>
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
                <SystemTile label="形状">
                  <span className="font-mono text-[12.5px] font-medium text-foreground">{system.shapeName || '-'}</span>
                </SystemTile>
                <SystemTile label="数据盘">
                  <span className="font-mono text-[12.5px] font-medium text-foreground">
                    {system.dataStorageSizeInGBs || '-'} GB
                  </span>
                </SystemTile>
                <SystemTile label="可用域">
                  <span className="font-mono text-[12px] text-foreground">
                    {system.availabilityDomain?.split(':').pop() || '-'}
                  </span>
                </SystemTile>
                <SystemTile label="创建时间">
                  <span className="font-mono text-[12px] text-foreground">{system.timeCreated || '-'}</span>
                </SystemTile>
              </div>

              {system.endpoints && system.endpoints.length > 0 ? (
                <div className="mt-3 rounded-lg bg-muted/40 p-3">
                  <span className="mb-2 block text-[11.5px] text-muted-foreground">连接端点</span>
                  <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
                    {system.endpoints.map(endpoint => (
                      <div
                        key={`${endpoint.ipAddress}:${endpoint.port}`}
                        className="font-mono text-[12px] text-foreground"
                      >
                        {endpoint.ipAddress}:{endpoint.port}
                        <span className="ml-1 font-sans text-[11px] text-muted-foreground">
                          (X {endpoint.portX}
                          {endpoint.status ? ` · ${endpoint.status}` : ''})
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              ) : null}

              <div className="mt-3 rounded-lg border border-border p-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex items-center gap-2">
                    <Flame className="size-4 text-primary" />
                    <span className="text-[12.5px] font-medium text-foreground">HeatWave 集群</span>
                    {system.heatWaveCluster ? (
                      <Badge tone={stateTone(system.heatWaveCluster.lifecycleState)} className="font-mono">
                        {system.heatWaveCluster.lifecycleState}
                      </Badge>
                    ) : null}
                  </div>
                  {system.heatWaveCluster ? (
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="mr-2 text-[11px] text-muted-foreground">
                        {system.heatWaveCluster.shapeName} × {system.heatWaveCluster.clusterSize}
                      </span>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label="启动 HeatWave 集群"
                        title="启动 HeatWave 集群"
                        disabled={actionLoading[`${system.id}:HW:START`] === true}
                        onClick={() => void runHeatWaveAction(system, 'START')}
                      >
                        {actionLoading[`${system.id}:HW:START`] === true ? <Spinner /> : <Play />}
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label="停止 HeatWave 集群"
                        title="停止 HeatWave 集群"
                        disabled={actionLoading[`${system.id}:HW:STOP`] === true}
                        onClick={() => void runHeatWaveAction(system, 'STOP')}
                      >
                        {actionLoading[`${system.id}:HW:STOP`] === true ? <Spinner /> : <Square />}
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label="重启 HeatWave 集群"
                        title="重启 HeatWave 集群"
                        disabled={actionLoading[`${system.id}:HW:RESTART`] === true}
                        onClick={() => void runHeatWaveAction(system, 'RESTART')}
                      >
                        {actionLoading[`${system.id}:HW:RESTART`] === true ? <Spinner /> : <RotateCcw />}
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className="text-muted-foreground hover:text-destructive"
                        aria-label="删除 HeatWave 集群"
                        title="删除 HeatWave 集群"
                        disabled={actionLoading[`${system.id}:HW:DELETE`] === true}
                        onClick={() => void removeHeatWave(system)}
                      >
                        {actionLoading[`${system.id}:HW:DELETE`] === true ? <Spinner /> : <Trash2 />}
                      </Button>
                    </div>
                  ) : (
                    <Button
                      size="sm"
                      disabled={system.lifecycleState !== 'ACTIVE'}
                      onClick={() => openAddHeatWave(system)}
                    >
                      <Plus />
                      添加集群
                    </Button>
                  )}
                </div>
                {system.heatWaveCluster?.isLakehouseEnabled ? (
                  <p className="mt-2 text-[11px] text-muted-foreground">Lakehouse 已启用</p>
                ) : null}
              </div>

              <div className="mt-3 flex flex-wrap items-center justify-end gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={actionLoading[`${system.id}:START`] === true}
                  onClick={() => void runAction(system, 'START')}
                >
                  <Play />
                  启动
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={actionLoading[`${system.id}:STOP`] === true}
                  onClick={() => void runAction(system, 'STOP')}
                >
                  <Square />
                  停止
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={actionLoading[`${system.id}:RESTART`] === true}
                  onClick={() => void runAction(system, 'RESTART')}
                >
                  <RotateCcw />
                  重启
                </Button>
                <Button
                  variant="destructive"
                  size="sm"
                  disabled={actionLoading[`${system.id}:DELETE`] === true}
                  onClick={() => void removeSystem(system)}
                >
                  <Trash2 />
                  删除
                </Button>
              </div>
            </section>
          ))}
        </div>
      )}

      <Dialog open={showCreate} onOpenChange={setShowCreate}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[640px]">
          <DialogHeader>
            <DialogTitle>创建 MySQL DB System</DialogTitle>
            <DialogDescription>选择形状、子网与管理员账号，提交后由 OCI 异步创建。</DialogDescription>
          </DialogHeader>

          <FieldGroup className="gap-4">
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="mysql-name">名称</FieldLabel>
                <Input
                  id="mysql-name"
                  placeholder="留空由 OCI 生成"
                  value={createForm.displayName}
                  onChange={event => setCreateForm(form => ({ ...form, displayName: event.target.value }))}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="mysql-version">MySQL 版本（可选）</FieldLabel>
                <Input
                  id="mysql-version"
                  placeholder="留空使用默认版本"
                  value={createForm.mysqlVersion}
                  onChange={event => setCreateForm(form => ({ ...form, mysqlVersion: event.target.value }))}
                />
              </Field>
            </div>

            <Field>
              <FieldLabel htmlFor="mysql-shape">形状</FieldLabel>
              <Select
                value={createForm.shapeName}
                onValueChange={value => setCreateForm(form => ({ ...form, shapeName: value }))}
              >
                <SelectTrigger id="mysql-shape" className="w-full" aria-label="形状">
                  <SelectValue placeholder="请选择形状" />
                </SelectTrigger>
                <SelectContent>
                  {dbShapes.map(shape => (
                    <SelectItem key={shape.name} value={shape.name}>
                      {`${shape.name} (${shape.cpuCoreCount} OCPU / ${shape.memorySizeInGBs} GB)`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>

            <Field>
              <FieldLabel htmlFor="mysql-subnet">子网</FieldLabel>
              <Select
                value={createForm.subnetId}
                onValueChange={value => setCreateForm(form => ({ ...form, subnetId: value }))}
              >
                <SelectTrigger id="mysql-subnet" className="w-full" aria-label="子网">
                  <SelectValue placeholder="请选择子网" />
                </SelectTrigger>
                <SelectContent>
                  {subnets.map(subnet => (
                    <SelectItem key={subnet.id} value={subnet.id}>
                      {subnet.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {subnets.length === 0 ? (
                <FieldDescription>当前配置下没有可用子网，请先在 VCN 中创建。</FieldDescription>
              ) : null}
            </Field>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="mysql-ad">可用域（可选）</FieldLabel>
                <Select
                  value={createForm.availabilityDomain === '' ? AD_AUTO : createForm.availabilityDomain}
                  onValueChange={value =>
                    setCreateForm(form => ({ ...form, availabilityDomain: value === AD_AUTO ? '' : value }))
                  }
                >
                  <SelectTrigger id="mysql-ad" className="w-full" aria-label="可用域">
                    <SelectValue placeholder="由 OCI 选择" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={AD_AUTO}>由 OCI 选择</SelectItem>
                    {ads.map(ad => (
                      <SelectItem key={ad} value={ad}>
                        {ad}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel htmlFor="mysql-storage">数据盘容量 (GB)</FieldLabel>
                <Input
                  id="mysql-storage"
                  type="number"
                  min="50"
                  value={createForm.dataStorageSizeInGBs}
                  onChange={event => setCreateForm(form => ({ ...form, dataStorageSizeInGBs: event.target.value }))}
                />
              </Field>
            </div>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="mysql-admin-user">管理员用户名</FieldLabel>
                <Input
                  id="mysql-admin-user"
                  value={createForm.adminUsername}
                  onChange={event => setCreateForm(form => ({ ...form, adminUsername: event.target.value }))}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="mysql-admin-password">管理员密码</FieldLabel>
                <Input
                  id="mysql-admin-password"
                  type="password"
                  placeholder="8-32 位，含大小写、数字、符号"
                  value={createForm.adminPassword}
                  onChange={event => setCreateForm(form => ({ ...form, adminPassword: event.target.value }))}
                />
              </Field>
            </div>

            <div className="flex items-center justify-between gap-3 rounded-lg bg-muted/40 p-3">
              <div>
                <p className="text-[12.5px] font-medium text-foreground">高可用</p>
                <p className="text-[11px] text-muted-foreground">跨可用域部署主备实例</p>
              </div>
              <Switch
                aria-label="高可用"
                checked={createForm.isHighlyAvailable}
                onCheckedChange={checked => setCreateForm(form => ({ ...form, isHighlyAvailable: checked }))}
              />
            </div>
          </FieldGroup>

          <DialogFooter>
            <Button variant="outline" onClick={() => setShowCreate(false)}>
              取消
            </Button>
            <Button disabled={creating} onClick={() => void submitCreate()}>
              {creating ? <Spinner /> : null}
              创建
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={showAddHeatWave} onOpenChange={setShowAddHeatWave}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[520px]">
          <DialogHeader>
            <DialogTitle>添加 HeatWave 集群</DialogTitle>
            <DialogDescription>为 DB System 挂载 HeatWave 分析集群，可额外启用 Lakehouse。</DialogDescription>
          </DialogHeader>

          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="mysql-hw-shape">HeatWave 形状</FieldLabel>
              <Select
                value={heatWaveForm.shapeName}
                onValueChange={value => setHeatWaveForm(form => ({ ...form, shapeName: value }))}
              >
                <SelectTrigger id="mysql-hw-shape" className="w-full" aria-label="HeatWave 形状">
                  <SelectValue placeholder="请选择形状" />
                </SelectTrigger>
                <SelectContent>
                  {heatWaveShapes.map(shape => (
                    <SelectItem key={shape.name} value={shape.name}>
                      {`${shape.name} (${shape.cpuCoreCount} OCPU / ${shape.memorySizeInGBs} GB)`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {heatWaveShapes.length === 0 ? (
                <FieldDescription>未找到支持 HeatWave 的形状。</FieldDescription>
              ) : null}
            </Field>

            <Field>
              <FieldLabel htmlFor="mysql-hw-size">节点数</FieldLabel>
              <Input
                id="mysql-hw-size"
                type="number"
                min="1"
                value={heatWaveForm.clusterSize}
                onChange={event => setHeatWaveForm(form => ({ ...form, clusterSize: event.target.value }))}
              />
            </Field>

            <div className="flex items-center justify-between gap-3 rounded-lg bg-muted/40 p-3">
              <div>
                <p className="text-[12.5px] font-medium text-foreground">启用 Lakehouse</p>
                <p className="text-[11px] text-muted-foreground">为集群开启 Lakehouse 能力</p>
              </div>
              <Switch
                aria-label="启用 Lakehouse"
                checked={heatWaveForm.isLakehouseEnabled}
                onCheckedChange={checked => setHeatWaveForm(form => ({ ...form, isLakehouseEnabled: checked }))}
              />
            </div>
          </FieldGroup>

          <DialogFooter>
            <Button variant="outline" onClick={() => setShowAddHeatWave(false)}>
              取消
            </Button>
            <Button disabled={addingHeatWave} onClick={() => void submitAddHeatWave()}>
              {addingHeatWave ? <Spinner /> : null}
              添加
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {confirmDialog}
    </div>
  )
}
