import { useCallback, useEffect, useState } from 'react'
import { AlertTriangle, Copy, Info, Layers, Plus, Recycle, RefreshCw, Server, Trash2, X } from 'lucide-react'
import { ociApi, type NlbPoolItem } from '@/api'
import { toast } from '@/lib/toast'
import { copyToClipboard } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Panel } from '@/components/ui/panel'
import { Badge, type Tone } from '@/components/ui/status-badge'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { useConfirm } from './confirm'
import type { VcnDetails } from './types'

interface NlbPoolCardProps {
  userId: string
}

const statusMeta = (status: string): { label: string; tone: Tone } => {
  switch (status) {
    case 'provisioning':
      return { label: '创建中', tone: 'info' }
    case 'available':
      return { label: '待分配', tone: 'warning' }
    case 'assigned':
      return { label: '已分配', tone: 'success' }
    case 'missing':
      return { label: '云端丢失', tone: 'danger' }
    case 'failed':
      return { label: '创建失败', tone: 'danger' }
    default:
      return { label: status || '未知', tone: 'neutral' }
  }
}

/** 配置详情「500Mbps NLB」卡片：先创建 NLB 占住配额，之后再在实例的 500Mbps 卡片里分配。 */
export function NlbPoolCard({ userId }: NlbPoolCardProps) {
  const [loading, setLoading] = useState(false)
  const [creating, setCreating] = useState(false)
  const [deletingId, setDeletingId] = useState('')
  const [reclaimingId, setReclaimingId] = useState('')
  const [showCreate, setShowCreate] = useState(false)
  const [pools, setPools] = useState<NlbPoolItem[]>([])
  const [vcns, setVcns] = useState<VcnDetails[]>([])
  const [form, setForm] = useState({ vcnId: '', nlbName: '' })
  const [confirm, confirmDialog] = useConfirm()

  const availableCount = pools.filter(p => p.status === 'available').length
  const assignedCount = pools.filter(p => p.status === 'assigned').length
  const provisioningCount = pools.filter(p => p.status === 'provisioning').length

  const load = useCallback(
    async (silent = false) => {
      if (!userId) return
      if (!silent) setLoading(true)
      try {
        const res = await ociApi.nlbList(userId)
        setPools(res.data || [])
      } catch (error) {
        toast.error(error instanceof Error ? error.message : '加载 NLB 列表失败')
        setPools([])
      } finally {
        setLoading(false)
      }
    },
    [userId]
  )

  useEffect(() => {
    if (!userId) return
    void load()
  }, [userId, load])

  // 创建中的 NLB 由后端异步等待，这里轻量轮询直到拿到公网 IP 或失败
  useEffect(() => {
    if (!pools.some(p => p.status === 'provisioning')) return
    const timer = window.setTimeout(() => {
      void load(true)
    }, 8000)
    return () => window.clearTimeout(timer)
  }, [pools, load])

  const loadVcns = async () => {
    if (!userId || vcns.length > 0) return
    try {
      const res = await ociApi.detailsVCNs({ configId: userId })
      const list = (res.data || []) as VcnDetails[]
      setVcns(list)
      setForm(current => (current.vcnId || list.length === 0 ? current : { ...current, vcnId: list[0].id }))
    } catch {
      setVcns([])
    }
  }

  const openCreate = async () => {
    setShowCreate(true)
    await loadVcns()
  }

  const resetForm = () => {
    setForm({ vcnId: vcns[0]?.id || '', nlbName: '' })
    setShowCreate(false)
  }

  const createPool = async () => {
    if (!form.vcnId) {
      toast.warning('请选择 NLB 所属 VCN')
      return
    }
    setCreating(true)
    try {
      await ociApi.nlbCreate({
        configId: userId,
        vcnId: form.vcnId,
        nlbName: form.nlbName.trim() || undefined
      })
      toast.info('NLB 创建任务已提交，通常 1-3 分钟完成，完成后状态变为「待分配」')
      resetForm()
      await load(true)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '创建 NLB 失败')
      await load(true)
    } finally {
      setCreating(false)
    }
  }

  const deletePool = async (pool: NlbPoolItem) => {
    const ok = await confirm(
      pool.status === 'available'
        ? `确定删除 NLB「${pool.nlbName || pool.nlbId}」吗？删除后需重新创建才能使用。`
        : `NLB「${pool.nlbName || pool.nlbId}」当前状态为 ${statusMeta(pool.status).label}，确定清理该记录/资源吗？`,
      { confirmLabel: '删除', destructive: true }
    )
    if (!ok) return
    setDeletingId(pool.nlbId)
    try {
      await ociApi.nlbDelete({ configId: userId, nlbId: pool.nlbId })
      toast.success('NLB 已删除')
      await load(true)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '删除失败')
      await load(true)
    } finally {
      setDeletingId('')
    }
  }

  const reclaimPool = async (pool: NlbPoolItem) => {
    const ok = await confirm(
      `NLB「${pool.nlbName || pool.nlbId}」的原归属实例已被删除，NLB 实际未被使用。\n回收将清理残留监听器、绑定与归属标签，之后可在任意实例的 500Mbps 卡片中重新分配。确定回收吗？`
    )
    if (!ok) return
    setReclaimingId(pool.nlbId)
    try {
      await ociApi.nlbReclaim({ configId: userId, nlbId: pool.nlbId })
      toast.success('NLB 已回收，可重新分配')
      await load(true)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '回收失败')
      await load(true)
    } finally {
      setReclaimingId('')
    }
  }

  const copyIp = async (ip?: string) => {
    if (!ip) return
    try {
      await copyToClipboard(ip)
      toast.success('访问 IP 已复制')
    } catch {
      toast.error('复制失败')
    }
  }

  return (
    <>
      <Panel
        title="500Mbps NLB (网络负载均衡器)"
        icon={<Layers />}
        actions={
          <>
            <Button
              variant="outline"
              size="icon-sm"
              aria-label="刷新 NLB 列表"
              title="刷新 NLB 列表"
              disabled={loading}
              onClick={() => void load(true)}
            >
              <RefreshCw />
            </Button>
            <Button size="sm" disabled={!userId} onClick={() => (showCreate ? resetForm() : void openCreate())}>
              {showCreate ? <X /> : <Plus />}
              {showCreate ? '取消' : '新建NLB'}
            </Button>
          </>
        }
      >
        <p className="mb-3 text-[11px] text-muted-foreground">
          先创建 NLB 占住配额，之后可分配给任意 AMD 实例；待分配 {availableCount} · 已分配 {assignedCount}
          {provisioningCount ? ` · 创建中 ${provisioningCount}` : ''}
        </p>

        {showCreate ? (
          <div className="mb-3 space-y-3 rounded-lg border border-border bg-muted/40 p-3">
            <div className="flex items-start gap-1.5 rounded-lg border border-info/25 bg-info/10 p-2.5 text-[11px] text-info">
              <Info className="mt-0.5 size-3.5 shrink-0" />
              <span>
                只创建负载均衡器本身，不绑定机器、不占用 NAT/路由。创建后状态为「待分配」，可在实例的 500Mbps
                卡片里选择它开启，届时才接入端口映射与路由。
              </span>
            </div>
            <FieldGroup className="gap-3">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="nlb-pool-vcn">所属 VCN</FieldLabel>
                  <Select
                    value={form.vcnId}
                    onValueChange={value => setForm(current => ({ ...current, vcnId: value }))}
                  >
                    <SelectTrigger id="nlb-pool-vcn" className="w-full" aria-label="所属 VCN">
                      <SelectValue placeholder="选择 VCN" />
                    </SelectTrigger>
                    <SelectContent>
                      {vcns.map(vcn => (
                        <SelectItem key={vcn.id} value={vcn.id}>
                          {vcn.displayName}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <FieldDescription>将自动选择该 VCN 下的公有子网</FieldDescription>
                </Field>
                <Field>
                  <FieldLabel htmlFor="nlb-pool-name">NLB 名称 (可选)</FieldLabel>
                  <Input
                    id="nlb-pool-name"
                    placeholder="oci-panel-shared-nlb-时间戳"
                    value={form.nlbName}
                    onChange={event => setForm(current => ({ ...current, nlbName: event.target.value }))}
                  />
                </Field>
              </div>
            </FieldGroup>
            <Button className="w-full" disabled={creating} onClick={() => void createPool()}>
              {creating ? <Spinner /> : null}
              {creating ? '正在创建 NLB，约需 1-3 分钟...' : '创建 NLB'}
            </Button>
          </div>
        ) : null}

        {loading ? (
          <div className="flex items-center justify-center gap-2 py-6 text-[12px] text-muted-foreground">
            <Spinner aria-label="加载中" />
            正在核验 NLB 与云端状态...
          </div>
        ) : pools.length === 0 ? (
          <Empty className="border-0 py-8">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Layers />
              </EmptyMedia>
              <EmptyTitle>暂无 NLB</EmptyTitle>
              <EmptyDescription>可先创建一个，再在实例的 500Mbps 卡片中分配使用。</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <div className="space-y-2">
            {pools.map(pool => {
              const meta = statusMeta(pool.status)
              return (
                <div
                  key={pool.nlbId}
                  className="space-y-2 rounded-lg border border-border bg-muted/30 p-3 text-[11px]"
                >
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="truncate text-[12.5px] font-medium text-foreground">
                          {pool.nlbName || '未命名 NLB'}
                        </span>
                        <Badge tone={meta.tone}>{meta.label}</Badge>
                        {pool.origin === 'adopted' ? <Badge tone="neutral">纳管</Badge> : null}
                        {pool.mode === 'dedicated' ? <Badge tone="warning">独享全端口</Badge> : null}
                        {pool.ownerMissing ? <Badge tone="danger">归属失效</Badge> : null}
                      </div>
                      <div className="mt-1 flex flex-wrap items-center gap-3 text-muted-foreground">
                        <span>{pool.vcnName || pool.vcnId || '未知 VCN'}</span>
                        {pool.createdAt ? <span>创建于 {pool.createdAt}</span> : null}
                        {pool.memberCount ? <span>成员 {pool.memberCount} 台</span> : null}
                      </div>
                    </div>
                    <div className="flex items-center gap-2">
                      {pool.canReclaim ? (
                        <Button
                          variant="outline"
                          size="icon-sm"
                          className="text-[var(--warning)]"
                          aria-label="回收 NLB"
                          title="原分配实例已删除，点击清理残留归属并放回池中"
                          disabled={reclaimingId === pool.nlbId}
                          onClick={() => void reclaimPool(pool)}
                        >
                          {reclaimingId === pool.nlbId ? <Spinner /> : <Recycle />}
                        </Button>
                      ) : null}
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className="text-muted-foreground hover:text-destructive"
                        aria-label="删除 NLB"
                        title={
                          pool.status === 'missing'
                            ? '清理失效记录'
                            : pool.canDelete
                              ? '删除该 NLB'
                              : '仍有实例占用，需先关闭 500Mbps'
                        }
                        disabled={deletingId === pool.nlbId || !pool.canDelete}
                        onClick={() => void deletePool(pool)}
                      >
                        {deletingId === pool.nlbId ? <Spinner /> : <Trash2 />}
                      </Button>
                    </div>
                  </div>

                  {pool.accessIp && pool.status !== 'missing' ? (
                    <div className="flex items-center gap-2 rounded-md bg-muted/60 p-2 font-mono text-[11px]">
                      <span className="font-sans text-muted-foreground">公网访问 IP:</span>
                      <span className="break-all text-primary">{pool.accessIp}</span>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label="复制访问 IP"
                        title="复制访问 IP"
                        onClick={() => void copyIp(pool.accessIp)}
                      >
                        <Copy />
                      </Button>
                    </div>
                  ) : null}

                  {pool.instanceId ? (
                    <div className="flex items-center gap-1.5 text-success">
                      <Server className="size-3.5 shrink-0" />
                      <span>
                        已分配给 {pool.instanceName || pool.instanceId}
                        {(pool.memberCount || 0) > 1 ? `，共 ${pool.memberCount} 台实例共享` : ''}
                      </span>
                    </div>
                  ) : pool.status === 'provisioning' ? (
                    <div className="flex items-center gap-1.5 text-info">
                      <Spinner aria-label="创建中" />
                      <span>云端正在创建 NLB，通常需要 1-3 分钟，完成后自动变为「待分配」。</span>
                    </div>
                  ) : pool.ownerMissing && pool.status === 'available' ? (
                    <div className="flex items-start gap-1.5 text-muted-foreground">
                      <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                      <span>
                        原分配实例已被删除，NLB 实际未被使用。点击右侧回收按钮清理归属，之后可在任意实例的 500Mbps
                        卡片中重新分配{pool.mode === 'dedicated' ? '（独享模式）' : ''}。
                      </span>
                    </div>
                  ) : pool.status === 'available' && pool.canClaimDedicated ? (
                    <div className="flex items-center gap-1.5 text-muted-foreground">
                      <Info className="size-3.5 shrink-0" />
                      <span>待分配：在实例「编辑配置 → 500Mbps 下行带宽」的「独享全端口」模式中选择此 NLB 开启。</span>
                    </div>
                  ) : pool.status === 'available' && pool.canAssign ? (
                    <div className="flex items-center gap-1.5 text-muted-foreground">
                      <Info className="size-3.5 shrink-0" />
                      <span>待分配：在实例「编辑配置 → 500Mbps 下行带宽」中选择此 NLB 开启。</span>
                    </div>
                  ) : null}

                  {pool.lastError ? (
                    <div className="flex items-start gap-1.5 rounded-md border border-destructive/25 bg-destructive/10 p-2 text-destructive">
                      <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                      <span className="break-all">{pool.lastError}</span>
                    </div>
                  ) : null}
                </div>
              )
            })}
          </div>
        )}
      </Panel>

      {confirmDialog}
    </>
  )
}
