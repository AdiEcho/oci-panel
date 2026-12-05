import { useCallback, useEffect, useRef, useState } from 'react'
import {
  AlertTriangle,
  Globe,
  HardDrive,
  Info,
  Layers,
  Loader2,
  Settings,
  ShieldCheck,
  Wrench,
  Zap
} from 'lucide-react'
import { instanceApi, ociApi } from '@/api'
import type { Bandwidth500PlanResponse, Bandwidth500Summary, NlbPoolItem } from '@/api/oci'
import { toast } from '@/lib/toast'
import { Badge } from '@/components/ui/status-badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Separator } from '@/components/ui/separator'
import { useConfirm } from './confirm'
import type { Instance } from '../types'

interface EditInstanceModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  instance: Instance | null
  userId: string
  onRefresh: () => void
}

type BwMode = 'shared-ports' | 'dedicated'

const VPU_VALUES = [10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120]

// Radix Select 不允许空字符串 value，用哨兵值承载“自动选择”，回调仍还原为 ''
const AUTO_NLB = '__auto__'

const portOr = (value: string, fallback: number) => {
  const parsed = Number(value)
  return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback
}

/** 编辑实例配置：名称、CPU/内存、引导卷、IPv6、自动救援与 500Mbps 下行带宽。 */
export function EditInstanceModal({ open, onOpenChange, instance, userId, onRefresh }: EditInstanceModalProps) {
  const [updating, setUpdating] = useState(false)
  const [bwLoading, setBwLoading] = useState(true)
  const [bwStatus, setBwStatus] = useState<Bandwidth500Summary | null>(null)
  const [bwPlan, setBwPlan] = useState<Bandwidth500PlanResponse | null>(null)
  const [nlbOptions, setNlbOptions] = useState<NlbPoolItem[]>([])
  const [nlbLoading, setNlbLoading] = useState(false)

  const [form, setForm] = useState({
    displayName: '',
    ocpus: '2',
    memoryInGBs: '12',
    bootVolumeSize: '50',
    vpusPerGB: '10',
    currentIpv6: '',
    keepBackup: false,
    autoRestart: false
  })

  const [bwForm, setBwForm] = useState({
    mode: 'shared-ports' as BwMode,
    nlbId: '',
    dedicatedNlbId: '',
    listenPort: '2202',
    backendPort: '22',
    sshPort: '22',
    retainNatGw: true,
    retainNlb: true
  })

  const [confirm, confirmDialog] = useConfirm()

  const instanceId = instance?.id ?? ''
  const nlbRequestId = useRef(0)
  const bwRequestId = useRef(0)
  const bwFormRef = useRef(bwForm)
  const bwStatusRef = useRef<Bandwidth500Summary | null>(null)
  const openRef = useRef(open)
  const pollToken = useRef(0)
  const pollTimerRef = useRef<number | null>(null)

  // 卸载时清理轮询等待计时器，避免残留回调
  useEffect(() => {
    return () => {
      if (pollTimerRef.current !== null) {
        window.clearTimeout(pollTimerRef.current)
        pollTimerRef.current = null
      }
    }
  }, [])

  const sleep = useCallback((ms: number) => {
    return new Promise<void>(resolve => {
      pollTimerRef.current = window.setTimeout(() => {
        pollTimerRef.current = null
        resolve()
      }, ms)
    })
  }, [])

  useEffect(() => {
    bwFormRef.current = bwForm
  }, [bwForm])

  useEffect(() => {
    bwStatusRef.current = bwStatus
  }, [bwStatus])

  useEffect(() => {
    openRef.current = open
    if (!open) pollToken.current++
  }, [open])

  // 加载可用于本实例的 NLB：待分配的 + 当前已分配给本实例的
  const nlbLabel = (nlbId?: string) => {
    if (!nlbId) return ''
    const nlb = nlbOptions.find(p => p.nlbId === nlbId)
    return nlb?.nlbName || nlbId
  }

  const fetchBwPlan = useCallback(async (uid: string, iid: string) => {
    if (!uid || !iid) return
    const current = bwFormRef.current
    try {
      const res = await instanceApi.plan500Mbps({
        userId: uid,
        instanceId: iid,
        mode: current.mode,
        sshPort: portOr(current.sshPort, 22),
        nlbId: current.mode === 'shared-ports' ? current.nlbId || undefined : current.dedicatedNlbId || undefined,
        mappings:
          current.mode === 'shared-ports'
            ? [
                {
                  id: 'ssh',
                  protocol: 'TCP',
                  listenPort: portOr(current.listenPort, 2202),
                  backendPort: portOr(current.backendPort, 22)
                }
              ]
            : []
      })
      if (res.data) setBwPlan(res.data)
    } catch {
      // non-fatal：计划信息仅用于提示，失败不阻断操作
    }
  }, [])

  const fetchBwStatus = useCallback(
    async (uid: string, iid: string) => {
      const currentReq = ++bwRequestId.current
      setBwLoading(true)
      try {
        const res = await instanceApi.getStatus500Mbps(uid, iid)
        if (currentReq !== bwRequestId.current || !res.data) return
        setBwStatus(res.data)
        if (res.data.endpoints && res.data.endpoints.length > 0) {
          const ep = res.data.endpoints[0]
          setBwForm(current => ({
            ...current,
            listenPort: String(ep.listenPort),
            backendPort: String(ep.backendPort)
          }))
        }
        if (res.data.status !== 'enabled') {
          void fetchBwPlan(uid, iid)
        }
      } catch (error) {
        if (currentReq === bwRequestId.current) {
          setBwStatus({
            status: 'unknown',
            enabled: null,
            canEnable: false,
            canDisable: false,
            actionBlockedReason: error instanceof Error ? error.message : '获取状态失败'
          })
        }
      } finally {
        if (currentReq === bwRequestId.current) setBwLoading(false)
      }
    },
    [fetchBwPlan]
  )

  const loadNlbOptions = useCallback(async (uid: string, iid: string) => {
    if (!uid) return
    const reqId = ++nlbRequestId.current
    setNlbLoading(true)
    try {
      const res = await ociApi.nlbList(uid)
      if (reqId !== nlbRequestId.current) return
      const filtered = (res.data || []).filter(
        p => p.status !== 'failed' && (p.canAssign || p.canClaimDedicated || (p.instanceId && p.instanceId === iid))
      )
      setNlbOptions(filtered)
      const current = filtered.find(p => p.instanceId === iid)
      if (current) {
        if (current.mode === 'dedicated') {
          setBwForm(state => (state.dedicatedNlbId ? state : { ...state, dedicatedNlbId: current.nlbId }))
        } else {
          setBwForm(state => (state.nlbId ? state : { ...state, nlbId: current.nlbId }))
        }
      }
    } catch {
      if (reqId === nlbRequestId.current) setNlbOptions([])
    } finally {
      if (reqId === nlbRequestId.current) setNlbLoading(false)
    }
  }, [])

  useEffect(() => {
    if (open && instance) {
      setForm({
        displayName: instance.displayName,
        ocpus: String(instance.ocpus || 2),
        memoryInGBs: String(instance.memory || 12),
        bootVolumeSize: String(instance.bootVolumeSize || 50),
        vpusPerGB: String(instance.bootVolumeVpu || 10),
        currentIpv6: instance.ipv6 || '',
        keepBackup: false,
        autoRestart: false
      })
      setBwForm(current => ({ ...current, nlbId: '', dedicatedNlbId: '' }))
      setNlbOptions([])
      if (userId && instance.id) {
        void fetchBwStatus(userId, instance.id)
        void loadNlbOptions(userId, instance.id)
      }
    } else {
      setBwStatus(null)
      setBwPlan(null)
      setBwForm(current => ({ ...current, nlbId: '', dedicatedNlbId: '' }))
      setNlbOptions([])
    }
  }, [open, userId, instance, fetchBwStatus, loadNlbOptions])

  // 仅在切换模式时重新拉取计划信息；状态轮询期间不重复请求
  useEffect(() => {
    if (!open || !userId || !instanceId) return
    const status = bwStatusRef.current
    if (status === null || status.status === 'enabled') return
    void fetchBwPlan(userId, instanceId)
  }, [bwForm.mode, open, userId, instanceId, fetchBwPlan])

  const dedicatedNlbOptions = nlbOptions.filter(
    p => p.mode === 'dedicated' && (p.canClaimDedicated || p.instanceId === instanceId)
  )
  const sharedNlbOptions = nlbOptions

  const updateInstanceName = async () => {
    if (!form.displayName) {
      toast.warning('请输入实例名称')
      return
    }
    setUpdating(true)
    try {
      await instanceApi.updateName({
        userId,
        instanceId: instance?.id,
        displayName: form.displayName
      })
      toast.success('实例名称更新成功')
      onRefresh()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '更新失败')
    } finally {
      setUpdating(false)
    }
  }

  const updateInstanceConfig = async () => {
    // 后端仅在 autoRestart && 实例原本运行中 时才重启；提交前记录原始状态用于准确提示
    const wasRunning = instance?.state === 'RUNNING'
    setUpdating(true)
    try {
      await instanceApi.updateConfig({
        userId,
        instanceId: instance?.id,
        ocpus: Number(form.ocpus),
        memoryInGBs: Number(form.memoryInGBs),
        autoRestart: form.autoRestart
      })
      if (form.autoRestart) {
        toast.success(
          wasRunning
            ? '实例配置更新成功，实例已自动重启'
            : '实例配置更新成功；实例原为关机状态，未自动启动，请手动启动'
        )
      } else {
        toast.success('实例配置更新成功，实例已保持关机，请手动启动')
      }
      onRefresh()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '更新失败')
    } finally {
      setUpdating(false)
    }
  }

  const updateBootVolume = async () => {
    setUpdating(true)
    try {
      await instanceApi.updateBootVolume({
        userId,
        instanceId: instance?.id,
        sizeInGBs: Number(form.bootVolumeSize),
        vpusPerGB: Number(form.vpusPerGB)
      })
      toast.success('引导卷配置更新成功')
      onRefresh()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '更新失败')
    } finally {
      setUpdating(false)
    }
  }

  const attachIPv6 = async () => {
    if (form.currentIpv6) {
      toast.warning('该实例已有IPv6地址')
      return
    }
    const ok = await confirm('确定要为该实例附加IPv6地址吗？')
    if (!ok) return
    setUpdating(true)
    try {
      const response = await instanceApi.attachIPv6({
        userId,
        instanceId: instance?.id
      })
      if (response.data?.ipv6) {
        setForm(current => ({ ...current, currentIpv6: response.data?.ipv6 ?? '' }))
        toast.success(`IPv6附加成功: ${response.data.ipv6}`)
      } else {
        toast.success('IPv6附加成功')
      }
      onRefresh()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '附加失败')
    } finally {
      setUpdating(false)
    }
  }

  const startAutoRescue = async () => {
    const ok = await confirm(
      '自动救援将会关闭实例，备份引导卷，创建47GB新引导卷并重新启动。此操作需要5-10分钟，确定继续吗？'
    )
    if (!ok) return
    setUpdating(true)
    try {
      await instanceApi.autoRescue({
        userId,
        instanceId: instance?.id,
        instanceName: form.displayName,
        keepBackup: form.keepBackup
      })
      toast.success('自动救援任务已启动，请等待5-10分钟完成')
      onOpenChange(false)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '启动失败')
    } finally {
      setUpdating(false)
    }
  }

  const pollBwStatusUntilSettled = async (
    uid: string,
    iid: string,
    expectedAction: 'enable' | 'disable' | 'migrate',
    baselineOperationId = ''
  ) => {
    const token = ++pollToken.current
    const maxAttempts = 120 // 120 * 5s = 10min，覆盖后端开启/关闭的最长等待时间
    for (let i = 0; i < maxAttempts; i++) {
      await sleep(5000)
      if (pollToken.current !== token || !openRef.current) {
        // 弹窗已关闭，停止弹窗内轮询
        onRefresh()
        return false
      }
      try {
        const res = await instanceApi.getStatus500Mbps(uid, iid)
        if (res.data) {
          const status = res.data
          setBwStatus(status)
          const operationStatus = status.operationStatus || ''
          // 只认本次动作之后产生的新 operation，避免被上一次遗留的终态误判
          const operationSettled =
            !!status.operationId &&
            status.operationId !== baselineOperationId &&
            ['succeeded', 'failed', 'rolled-back', 'repair-required'].includes(operationStatus)

          if (expectedAction === 'enable') {
            if (status.status === 'enabled') {
              toast.success(`500Mbps 开启成功！NLB 访问 IP: ${status.accessIp || '已就绪'}`)
              onRefresh()
              return true
            }
            if (status.status === 'repair-required' || status.status === 'failed') {
              const err =
                status.operationMessage || status.actionBlockedReason || status.lastError || '开启 500Mbps 失败'
              toast.error(err)
              onRefresh()
              return false
            }
            if (operationSettled) {
              if (operationStatus === 'succeeded') {
                toast.success(`500Mbps 开启成功！NLB 访问 IP: ${status.accessIp || '已就绪'}`)
                onRefresh()
                return true
              }
              toast.error(status.operationMessage || status.lastError || '开启 500Mbps 失败')
              onRefresh()
              return false
            }
          } else if (expectedAction === 'disable') {
            if (status.status === 'disabled') {
              toast.success('500Mbps 已成功关闭，实例网络已恢复')
              onRefresh()
              return true
            }
            if (operationSettled && operationStatus !== 'succeeded') {
              toast.error(status.operationMessage || status.lastError || '关闭 500Mbps 失败')
              onRefresh()
              return false
            }
          } else if (expectedAction === 'migrate') {
            if (status.mode === 'shared-ports' && status.status === 'enabled') {
              toast.success('已成功升级为共享池！')
              onRefresh()
              return true
            }
            if (operationSettled && operationStatus !== 'succeeded') {
              toast.error(status.operationMessage || status.lastError || '升级共享池失败')
              onRefresh()
              return false
            }
          }
        }
      } catch {
        // 容忍临时网络波动
      }
    }
    toast.warning('操作仍在进行，请稍后刷新查看结果')
    onRefresh()
    return false
  }

  const enable500Mbps = async (modeOverride?: BwMode) => {
    if (!instance?.id) return
    const mode = modeOverride ?? bwForm.mode
    if (mode === 'shared-ports') {
      const selectedNlbName = nlbOptions.find(p => p.nlbId === bwForm.nlbId)?.nlbName || bwForm.nlbId
      const ok = await confirm(
        `将通过共享 NLB${bwForm.nlbId ? `（${selectedNlbName}）` : ''}（监听端口 ${portOr(bwForm.listenPort, 2202)} -> 后端 ${portOr(bwForm.backendPort, 22)}）及 NAT 网关开启 500Mbps，复用现有 NLB 避免配额超限，确定继续吗？`
      )
      if (!ok) return
    } else {
      const ok = await confirm(
        `此操作将${bwForm.dedicatedNlbId ? '复用选中的独享 NLB' : '创建独享 NAT 网关和网络负载均衡器（占用 1 个 NLB 配额）'}来实现 500Mbps 下行带宽。确定继续吗？`
      )
      if (!ok) return
    }

    setUpdating(true)
    const baselineOperationId = bwStatus?.operationId || ''
    setBwStatus({
      status: 'enabling',
      enabled: null,
      canEnable: false,
      canDisable: false,
      actionBlockedReason: '正在与 OCI 云端通信并配置网络负载均衡器与 NAT 网关...'
    })
    try {
      const mappings =
        mode === 'shared-ports'
          ? [
              {
                id: 'ssh',
                protocol: 'TCP',
                listenPort: portOr(bwForm.listenPort, 2202),
                backendPort: portOr(bwForm.backendPort, 22)
              }
            ]
          : []

      await instanceApi.enable500Mbps({
        userId,
        instanceId: instance.id,
        sshPort: portOr(bwForm.sshPort, 22),
        mode,
        mappings,
        nlbId: mode === 'shared-ports' ? bwForm.nlbId || undefined : bwForm.dedicatedNlbId || undefined
      })
      toast.info('500Mbps 开启任务已提交，正在等待 OCI 云端配置生效...')
      await pollBwStatusUntilSettled(userId, instance.id, 'enable', baselineOperationId)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '开启失败')
      await fetchBwStatus(userId, instance.id)
    } finally {
      setUpdating(false)
    }
  }

  const disable500Mbps = async () => {
    if (!instance?.id) return
    const ok = await confirm(
      '确定要为该实例关闭 500Mbps 吗？实例将恢复原始路由。若保留 NLB/NAT，其他实例的访问不受影响。'
    )
    if (!ok) return

    setUpdating(true)
    const baselineOperationId = bwStatus?.operationId || ''
    setBwStatus({
      status: 'disabling',
      enabled: null,
      canEnable: false,
      canDisable: false,
      actionBlockedReason: '正在恢复实例原始网络路由与网卡设置...'
    })
    try {
      await instanceApi.disable500Mbps({
        userId,
        instanceId: instance.id,
        retainNatGw: bwForm.retainNatGw,
        retainNlb: bwForm.retainNlb
      })
      toast.info('500Mbps 关闭任务已提交，正在等待恢复实例网络配置...')
      await pollBwStatusUntilSettled(userId, instance.id, 'disable', baselineOperationId)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '关闭失败')
      await fetchBwStatus(userId, instance.id)
    } finally {
      setUpdating(false)
    }
  }

  const migrateToShared = async () => {
    if (!instance?.id) return
    const ok = await confirm(
      '将把该实例现有的独享 NLB 原地改造为受管共享池（保留公网 IP 不变），并将通配端口转换为显式端口映射（外部端口 ' +
        `${portOr(bwForm.listenPort, 2202)} -> 实例内部 ${portOr(bwForm.sshPort, 22)}）。完成后其他实例可直接共享该 NLB，确定继续吗？`
    )
    if (!ok) return

    setUpdating(true)
    const baselineOperationId = bwStatus?.operationId || ''
    setBwStatus({
      status: 'migrating',
      enabled: null,
      canEnable: false,
      canDisable: false,
      actionBlockedReason: '正在将当前独享 NLB 原地升级为共享池...'
    })
    try {
      await instanceApi.migrate500Mbps({
        userId,
        instanceId: instance.id,
        sshPort: portOr(bwForm.sshPort, 22),
        mappings: [
          {
            id: 'ssh',
            protocol: 'TCP',
            listenPort: portOr(bwForm.listenPort, 2202),
            backendPort: portOr(bwForm.sshPort, 22)
          }
        ]
      })
      toast.info('已提交升级共享池任务，正在生效...')
      await pollBwStatusUntilSettled(userId, instance.id, 'migrate', baselineOperationId)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '迁移失败')
      await fetchBwStatus(userId, instance.id)
    } finally {
      setUpdating(false)
    }
  }

  const resetBwStatus = async () => {
    if (!instance?.id) return
    setUpdating(true)
    try {
      await instanceApi.reset500Mbps({ userId, instanceId: instance.id })
      toast.success('已清除 500Mbps 异常状态')
      await fetchBwStatus(userId, instance.id)
      onRefresh()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '清除失败')
    } finally {
      setUpdating(false)
    }
  }

  const quotaRiskMessage = bwStatus?.actionBlockedReason?.includes('NLB_QUOTA_EXCEEDED') ||
    bwStatus?.actionBlockedReason?.includes('max-nlb-flexible-count') ||
    bwForm.mode === 'dedicated'

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>编辑实例配置</DialogTitle>
            <DialogDescription>修改实例名称、CPU 与内存、引导卷、IPv6 及 500Mbps 下行带宽。</DialogDescription>
          </DialogHeader>

          <Tabs defaultValue="config" className="gap-4">
            <TabsList className="w-full">
              <TabsTrigger value="config">改配置</TabsTrigger>
              <TabsTrigger value="volume">引导卷</TabsTrigger>
              <TabsTrigger value="network">网络</TabsTrigger>
              <TabsTrigger value="advanced">高级</TabsTrigger>
            </TabsList>

            <TabsContent value="config" className="space-y-4">
              <section className="space-y-3">
                <h4 className="flex items-center gap-2 text-[12.5px] font-medium text-foreground">
                  <Settings className="size-3.5 text-muted-foreground" />
                  修改实例名称
                </h4>
                <div className="flex flex-col gap-2 sm:flex-row">
                  <Input
                    className="flex-1"
                    placeholder="请输入实例名称"
                    value={form.displayName}
                    onChange={event => setForm(current => ({ ...current, displayName: event.target.value }))}
                  />
                  <Button disabled={updating} onClick={() => void updateInstanceName()}>
                    {updating ? <Loader2 className="animate-spin" /> : null}
                    修改名称
                  </Button>
                </div>
              </section>

              <Separator />

              <section className="space-y-3">
                <h4 className="flex items-center gap-2 text-[12.5px] font-medium text-foreground">
                  <Settings className="size-3.5 text-muted-foreground" />
                  修改CPU和内存
                </h4>
                <div className="flex items-center gap-2 rounded-lg border border-warning/30 bg-warning/10 p-3 text-[11.5px] text-warning">
                  <AlertTriangle className="size-4 shrink-0" />
                  修改CPU和内存需要停止实例
                </div>
                <FieldGroup>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Field>
                      <FieldLabel htmlFor="edit-instance-ocpus">CPU核心数 (OCPUs)</FieldLabel>
                      <Input
                        id="edit-instance-ocpus"
                        type="number"
                        min="1"
                        max="64"
                        value={form.ocpus}
                        onChange={event => setForm(current => ({ ...current, ocpus: event.target.value }))}
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="edit-instance-memory">内存 (GB)</FieldLabel>
                      <Input
                        id="edit-instance-memory"
                        type="number"
                        min="1"
                        max="1024"
                        value={form.memoryInGBs}
                        onChange={event => setForm(current => ({ ...current, memoryInGBs: event.target.value }))}
                      />
                    </Field>
                  </div>
                </FieldGroup>
                <label className="flex items-start gap-2 text-[11.5px]">
                  <Checkbox
                    className="mt-0.5"
                    checked={form.autoRestart}
                    onCheckedChange={checked =>
                      setForm(current => ({ ...current, autoRestart: checked === true }))
                    }
                  />
                  <span>
                    <span className="font-medium text-foreground">修改后自动重启</span>
                    <span className="mt-0.5 block text-muted-foreground">
                      修改需实例停止；关闭时只改规格并保持关机，需自行启动。
                    </span>
                    <span className="block text-muted-foreground">
                      开启后，若实例原为运行状态将自动重启（短暂停机）；原为关机则保持关机。
                    </span>
                  </span>
                </label>
                <Button className="w-full" disabled={updating} onClick={() => void updateInstanceConfig()}>
                  {updating ? <Loader2 className="animate-spin" /> : null}
                  修改CPU和内存
                </Button>
              </section>
            </TabsContent>

            <TabsContent value="volume" className="space-y-4">
              <section className="space-y-3">
                <h4 className="flex items-center gap-2 text-[12.5px] font-medium text-foreground">
                  <HardDrive className="size-4 text-primary" />
                  修改引导卷大小及VPU
                </h4>
                <FieldGroup>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Field>
                      <FieldLabel htmlFor="edit-instance-boot-volume">引导卷大小 (GB)</FieldLabel>
                      <Input
                        id="edit-instance-boot-volume"
                        type="number"
                        min="50"
                        max="32768"
                        value={form.bootVolumeSize}
                        onChange={event => setForm(current => ({ ...current, bootVolumeSize: event.target.value }))}
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="edit-instance-vpu">VPU/GB (性能)</FieldLabel>
                      <Select
                        value={form.vpusPerGB}
                        onValueChange={value => setForm(current => ({ ...current, vpusPerGB: value }))}
                      >
                        <SelectTrigger id="edit-instance-vpu" className="w-full" aria-label="VPU/GB (性能)">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {VPU_VALUES.map(vpu => (
                            <SelectItem key={vpu} value={String(vpu)}>
                              {vpu} VPU
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </Field>
                  </div>
                </FieldGroup>
                <Button className="w-full" disabled={updating} onClick={() => void updateBootVolume()}>
                  {updating ? <Loader2 className="animate-spin" /> : null}
                  修改引导卷配置
                </Button>
              </section>
            </TabsContent>

            <TabsContent value="network" className="space-y-4">
              <section className="space-y-3">
                <h4 className="flex items-center gap-2 text-[12.5px] font-medium text-foreground">
                  <Globe className="size-4 text-primary" />
                  附加IPv6地址
                </h4>
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="text-[12.5px] text-muted-foreground">
                    {form.currentIpv6 ? (
                      <span>
                        当前IPv6:
                        <span className="ml-1 font-mono text-primary">{form.currentIpv6}</span>
                      </span>
                    ) : (
                      <span>该实例未分配IPv6地址</span>
                    )}
                  </div>
                  <Button disabled={updating || !!form.currentIpv6} onClick={() => void attachIPv6()}>
                    {form.currentIpv6 ? '已有IPv6' : '附加IPv6'}
                  </Button>
                </div>
              </section>

              <Separator />

              <section className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h4 className="flex items-center gap-2 text-[12.5px] font-medium text-foreground">
                    <Zap className="size-4 text-primary" />
                    500Mbps下行带宽 (仅AMD实例)
                  </h4>
                  {!bwLoading && userId && instance?.id ? (
                    <Button
                      size="sm"
                      onClick={() => {
                        if (instance?.id) void fetchBwStatus(userId, instance.id)
                      }}
                    >
                      刷新状态
                    </Button>
                  ) : null}
                </div>

                {bwLoading ? (
                  <div className="flex flex-col items-center justify-center gap-2 py-6 text-[12.5px] text-muted-foreground">
                    <Spinner aria-label="核验中" />
                    <span>正在核验 500Mbps 状态与云端拓扑...</span>
                  </div>
                ) : bwStatus && bwStatus.enabled !== true && !bwStatus.canEnable && bwStatus.status === 'disabled' ? (
                  <div className="flex items-center gap-2 rounded-lg border border-border bg-muted/30 p-3 text-[11.5px] text-muted-foreground">
                    <Info className="size-4 shrink-0" />
                    <span>{bwStatus.actionBlockedReason || '当前实例暂不支持或暂不可开启 500Mbps 功能。'}</span>
                  </div>
                ) : bwStatus?.status === 'enabling' || bwStatus?.status === 'disabling' || bwStatus?.status === 'migrating' ? (
                  <div className="space-y-2 rounded-lg border border-info/30 bg-info/10 p-3 text-[11.5px] text-info">
                    <div className="flex items-center gap-2 font-medium">
                      <Spinner aria-label="执行中" />
                      <span>当前正在执行操作: {bwStatus.status}，请等待完成...</span>
                    </div>
                    <p className="text-muted-foreground">任务正在 OCI 云端异步执行中，请稍候在实例列表或刷新状态查看结果。</p>
                  </div>
                ) : bwStatus?.status === 'repair-required' || bwStatus?.status === 'failed' || bwStatus?.status === 'unknown' ? (
                  <div className="space-y-2.5 rounded-lg border border-destructive/30 bg-destructive/10 p-3.5 text-[11.5px] text-destructive">
                    <div className="flex items-center gap-2 text-[12.5px] font-medium">
                      <AlertTriangle className="size-4 shrink-0" />
                      <span>500Mbps 开启失败 / 状态异常</span>
                    </div>
                    <div className="whitespace-pre-wrap break-all rounded-md border border-destructive/20 bg-muted/50 p-2.5 font-mono text-[11px] leading-relaxed text-foreground">
                      {bwStatus.actionBlockedReason ||
                        bwStatus.lastError ||
                        '无法核验云端 NLB/路由配置，请检查凭据权限或云端资源'}
                    </div>
                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      {quotaRiskMessage ? (
                        <Button size="sm" disabled={updating} onClick={() => void enable500Mbps('shared-ports')}>
                          {updating ? <Loader2 className="animate-spin" /> : null}
                          一键切换为共享端口模式开启 (推荐)
                        </Button>
                      ) : null}
                      <Button
                        size="sm"
                        disabled={updating}
                        onClick={() => {
                          if (instance?.id) void fetchBwStatus(userId, instance.id)
                        }}
                      >
                        重新核验
                      </Button>
                      <Button size="sm" disabled={updating} onClick={() => void resetBwStatus()}>
                        清除异常标记
                      </Button>
                    </div>
                  </div>
                ) : bwStatus?.enabled === true ? (
                  <div className="space-y-3">
                    <div className="space-y-2 rounded-lg border border-success/30 bg-success/10 p-3 text-[11.5px]">
                      <div className="flex items-center justify-between">
                        <span className="flex items-center gap-1.5 font-medium text-success">
                          <ShieldCheck className="size-4" />
                          500Mbps 已启用 ({bwStatus.mode === 'shared-ports' ? '共享 NLB' : '独享 NLB'})
                        </span>
                        <Badge tone="success">正常生效中</Badge>
                      </div>
                      {bwStatus.nlbId ? (
                        <div className="text-foreground">
                          <span className="text-muted-foreground">NLB:</span>
                          <span className="ml-1 font-mono">{nlbLabel(bwStatus.nlbId)}</span>
                        </div>
                      ) : null}
                      <div className="text-foreground">
                        <span className="text-muted-foreground">NLB 公网访问 IP:</span>
                        <span className="ml-1 font-mono font-medium text-foreground">{bwStatus.accessIp || '获取中...'}</span>
                      </div>
                      {bwStatus.endpoints && bwStatus.endpoints.length > 0 ? (
                        <div className="flex flex-wrap items-center gap-1.5 text-foreground">
                          <span className="text-muted-foreground">映射端口:</span>
                          {bwStatus.endpoints.map(ep => (
                            <span
                              key={ep.id}
                              className="rounded-[4px] border border-border bg-muted/40 px-1.5 py-0.5 font-mono"
                            >
                              {ep.protocol} {ep.listenPort} → {ep.backendPort}
                            </span>
                          ))}
                        </div>
                      ) : null}
                    </div>

                    {bwStatus.canMigrateToShared ? (
                      <div className="space-y-1.5 rounded-lg border border-primary/20 bg-primary/5 p-2.5 text-[11.5px]">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <span className="font-medium text-primary">可升级为共享池 (复用额度)</span>
                          <Button size="sm" disabled={updating} onClick={() => void migrateToShared()}>
                            升级为共享NLB
                          </Button>
                        </div>
                        <p className="text-muted-foreground">
                          将当前独享 NLB 原地升级为共享池（IP 不变），升级后第二台实例即可直接共享该 NLB，彻底避开配额超限。
                        </p>
                      </div>
                    ) : null}

                    {!bwStatus.canDisable ? (
                      <div className="flex items-start gap-2 rounded-lg border border-warning/30 bg-warning/10 p-2.5 text-[11.5px] text-warning">
                        <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                        <span>
                          {bwStatus.actionBlockedReason ||
                            '已识别历史受管 500Mbps 配置，但无初始路由快照。请先在控制台或迁移中确认恢复目标后再关闭。'}
                        </span>
                      </div>
                    ) : null}

                    <div className="pt-1">
                      <Button
                        className="w-full"
                        variant="destructive"
                        disabled={updating || !bwStatus.canDisable}
                        onClick={() => void disable500Mbps()}
                      >
                        {updating ? <Loader2 className="animate-spin" /> : null}
                        关闭500Mbps
                      </Button>
                      <div className="mt-2.5 flex items-center gap-4 text-[11.5px] text-muted-foreground">
                        <label className="flex items-center gap-1.5">
                          <Checkbox
                            checked={bwForm.retainNatGw}
                            onCheckedChange={checked =>
                              setBwForm(current => ({ ...current, retainNatGw: checked === true }))
                            }
                          />
                          <span>保留NAT网关 (推荐)</span>
                        </label>
                        <label className="flex items-center gap-1.5">
                          <Checkbox
                            checked={bwForm.retainNlb}
                            onCheckedChange={checked =>
                              setBwForm(current => ({ ...current, retainNlb: checked === true }))
                            }
                          />
                          <span>保留负载均衡器 (推荐)</span>
                        </label>
                      </div>
                    </div>
                  </div>
                ) : (
                  <div className="space-y-3">
                    <div className="space-y-1 rounded-lg border border-info/30 bg-info/10 p-3 text-[11.5px] text-info">
                      <div className="flex items-center gap-1.5 font-medium">
                        <Info className="size-3.5" />
                        通过 NAT 网关和网络负载均衡器实现 500Mbps 下行带宽
                      </div>
                      <p className="text-[11px] text-muted-foreground">
                        推荐使用「共享端口」模式：多台 AMD 实例共用同一 NLB 公网 IP，通过不同外部端口访问各自的 SSH，极大避免触碰
                        OCI 区域 NLB 数量限制。
                      </p>
                    </div>

                    {bwPlan?.quotaRisk && bwForm.mode === 'dedicated' ? (
                      <div className="space-y-1.5 rounded-lg border border-destructive/30 bg-destructive/10 p-3 text-[11.5px] text-destructive">
                        <div className="flex items-center gap-1.5 font-medium">
                          <AlertTriangle className="size-4 shrink-0" />
                          <span>NLB 免费配额风险提示</span>
                        </div>
                        <p className="text-[11px] leading-relaxed text-muted-foreground">
                          检测到当前区域/区间已存在运行中的 NLB。OCI 免费账户仅提供 1 个 NLB 配额
                          (max-nlb-flexible-count)。若继续选择「独享全端口」模式，将在创建时报错配额超限。强烈建议切换至「共享端口」模式以复用同
                          VCN 的 NLB。
                        </p>
                        <Button
                          size="sm"
                          onClick={() => setBwForm(current => ({ ...current, mode: 'shared-ports' }))}
                        >
                          切换为共享端口模式 (推荐)
                        </Button>
                      </div>
                    ) : null}

                    <div className="grid gap-2 sm:grid-cols-2">
                      <label
                        className={
                          bwForm.mode === 'shared-ports'
                            ? 'flex cursor-pointer flex-col gap-1 rounded-lg border border-primary bg-primary/5 p-2.5 text-[11.5px] text-primary'
                            : 'flex cursor-pointer flex-col gap-1 rounded-lg border border-border bg-muted/30 p-2.5 text-[11.5px] transition-colors hover:border-primary/50'
                        }
                      >
                        <div className="flex items-center gap-2">
                          <input
                            type="radio"
                            name="bw-mode"
                            className="accent-primary"
                            value="shared-ports"
                            checked={bwForm.mode === 'shared-ports'}
                            onChange={() => setBwForm(current => ({ ...current, mode: 'shared-ports' }))}
                          />
                          <span className="font-medium">共享端口 (推荐)</span>
                        </div>
                        <span className="text-[11px] text-muted-foreground">共用 NLB，独立端口转发，节省配额</span>
                      </label>
                      <label
                        className={
                          bwForm.mode === 'dedicated'
                            ? 'flex cursor-pointer flex-col gap-1 rounded-lg border border-primary bg-primary/5 p-2.5 text-[11.5px] text-primary'
                            : 'flex cursor-pointer flex-col gap-1 rounded-lg border border-border bg-muted/30 p-2.5 text-[11.5px] transition-colors hover:border-primary/50'
                        }
                      >
                        <div className="flex items-center justify-between">
                          <div className="flex items-center gap-2">
                            <input
                              type="radio"
                              name="bw-mode"
                              className="accent-primary"
                              value="dedicated"
                              checked={bwForm.mode === 'dedicated'}
                              onChange={() => setBwForm(current => ({ ...current, mode: 'dedicated' }))}
                            />
                            <span className="font-medium">独享全端口</span>
                          </div>
                          {bwPlan?.quotaRisk ? <Badge tone="danger">超额风险</Badge> : null}
                        </div>
                        <span className="text-[11px] text-muted-foreground">全端口透明转发，需占用 1 个 NLB 配额</span>
                      </label>
                    </div>

                    {bwPlan?.requiresMigration && bwForm.mode === 'shared-ports' ? (
                      <div className="space-y-1 rounded-lg border border-primary/20 bg-primary/5 p-2.5 text-[11.5px] text-primary">
                        <div className="flex items-center gap-1.5 font-medium">
                          <Zap className="size-3.5" />
                          <span>将自动复用同 VCN 现有独享 NLB 并升级为共享池</span>
                        </div>
                        <p className="text-[11px] leading-relaxed text-muted-foreground">
                          检测到第一台实例运行中，开启时系统将自动把现有 NLB 升级为共享池，使两台实例共享同一个 NLB
                          公网IP，彻底规避配额超限。
                        </p>
                      </div>
                    ) : null}

                    {bwForm.mode === 'shared-ports' ? (
                      <div className="space-y-1.5 rounded-lg border border-border bg-muted/30 p-3">
                        <FieldLabel
                          htmlFor="bw-shared-nlb"
                          className="flex items-center gap-1.5 text-[11.5px] font-normal text-muted-foreground"
                        >
                          <Layers className="size-3.5" />
                          使用的 NLB (网络负载均衡器)
                        </FieldLabel>
                        <Select
                          value={bwForm.nlbId || AUTO_NLB}
                          onValueChange={value =>
                            setBwForm(current => ({ ...current, nlbId: value === AUTO_NLB ? '' : value }))
                          }
                        >
                          <SelectTrigger
                            id="bw-shared-nlb"
                            className="w-full"
                            aria-label="使用的 NLB (网络负载均衡器)"
                            disabled={nlbLoading}
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value={AUTO_NLB}>自动选择 / 新建共享 NLB</SelectItem>
                            {sharedNlbOptions.map(nlb => (
                              <SelectItem key={nlb.nlbId} value={nlb.nlbId}>
                                {`${nlb.nlbName || nlb.nlbId}${nlb.accessIp ? ` (${nlb.accessIp})` : ''}${
                                  nlb.instanceId === instanceId
                                    ? ' - 当前实例'
                                    : nlb.mode === 'dedicated'
                                      ? ' - 独享（开启时转为共享）'
                                      : ' - 待分配'
                                }`}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <span className="block text-[10px] text-muted-foreground">
                          可先在配置详情「500Mbps NLB」卡片预建；留空则沿用自动复用/新建逻辑。
                        </span>
                      </div>
                    ) : (
                      <div className="space-y-1.5 rounded-lg border border-border bg-muted/30 p-3">
                        <FieldLabel
                          htmlFor="bw-dedicated-nlb"
                          className="flex items-center gap-1.5 text-[11.5px] font-normal text-muted-foreground"
                        >
                          <Layers className="size-3.5" />
                          使用的独享 NLB
                        </FieldLabel>
                        <Select
                          value={bwForm.dedicatedNlbId || AUTO_NLB}
                          onValueChange={value =>
                            setBwForm(current => ({ ...current, dedicatedNlbId: value === AUTO_NLB ? '' : value }))
                          }
                        >
                          <SelectTrigger
                            id="bw-dedicated-nlb"
                            className="w-full"
                            aria-label="使用的独享 NLB"
                            disabled={nlbLoading}
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value={AUTO_NLB}>自动新建独享 NLB（占用 1 个配额）</SelectItem>
                            {dedicatedNlbOptions.map(nlb => (
                              <SelectItem key={nlb.nlbId} value={nlb.nlbId}>
                                {`${nlb.nlbName || nlb.nlbId}${nlb.accessIp ? ` (${nlb.accessIp})` : ''}${
                                  nlb.instanceId === instanceId ? ' - 当前实例' : ' - 原归属已失效，可重新占用'
                                }`}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <span className="block text-[10px] text-muted-foreground">
                          选择后会复用该 NLB 的公网 IP 与配额，仅把全端口后端改为当前实例；留空则新建。
                        </span>
                      </div>
                    )}

                    {bwForm.mode === 'shared-ports' ? (
                      <div className="grid gap-3 rounded-lg border border-border bg-muted/30 p-3 sm:grid-cols-2">
                        <Field>
                          <FieldLabel htmlFor="bw-listen-port">外部访问端口 (NLB)</FieldLabel>
                          <Input
                            id="bw-listen-port"
                            type="number"
                            min="1"
                            max="65535"
                            placeholder="2202"
                            value={bwForm.listenPort}
                            onChange={event => setBwForm(current => ({ ...current, listenPort: event.target.value }))}
                          />
                          <FieldDescription>外部客户端连接端口</FieldDescription>
                        </Field>
                        <Field>
                          <FieldLabel htmlFor="bw-backend-port">实例内部端口 (SSH)</FieldLabel>
                          <Input
                            id="bw-backend-port"
                            type="number"
                            min="1"
                            max="65535"
                            placeholder="22"
                            value={bwForm.backendPort}
                            onChange={event => setBwForm(current => ({ ...current, backendPort: event.target.value }))}
                          />
                          <FieldDescription>转发至实例内的端口</FieldDescription>
                        </Field>
                      </div>
                    ) : (
                      <div className="flex items-center gap-2">
                        <label
                          htmlFor="bw-ssh-port"
                          className="whitespace-nowrap text-[11.5px] text-muted-foreground"
                        >
                          实例健康检查端口:
                        </label>
                        <div className="w-24">
                          <Input
                            id="bw-ssh-port"
                            type="number"
                            min="1"
                            max="65535"
                            placeholder="22"
                            value={bwForm.sshPort}
                            onChange={event => setBwForm(current => ({ ...current, sshPort: event.target.value }))}
                          />
                        </div>
                      </div>
                    )}

                    <Button className="w-full" disabled={updating} onClick={() => void enable500Mbps()}>
                      {updating ? <Loader2 className="animate-spin" /> : null}
                      开启500Mbps
                    </Button>
                  </div>
                )}
              </section>
            </TabsContent>

            <TabsContent value="advanced" className="space-y-4">
              <section className="space-y-3">
                <h4 className="flex items-center gap-2 text-[12.5px] font-medium text-foreground">
                  <Wrench className="size-4 text-primary" />
                  自动救援/缩小硬盘
                </h4>
                <div className="rounded-lg border border-warning/30 bg-warning/10 p-3 text-[11.5px] text-warning">
                  此操作会关闭实例，备份引导卷，创建47GB新引导卷并重新启动。过程需要5-10分钟。
                </div>
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <label className="flex items-center gap-2 text-[12.5px]">
                    <Checkbox
                      checked={form.keepBackup}
                      onCheckedChange={checked =>
                        setForm(current => ({ ...current, keepBackup: checked === true }))
                      }
                    />
                    <span>保留原引导卷备份</span>
                  </label>
                  <Button
                    variant="outline"
                    className="border-warning/40 text-warning hover:bg-warning/10 hover:text-warning"
                    disabled={updating}
                    onClick={() => void startAutoRescue()}
                  >
                    {updating ? <Loader2 className="animate-spin" /> : null}
                    开始救援
                  </Button>
                </div>
              </section>
            </TabsContent>
          </Tabs>

          <DialogFooter>
            <Button className="w-full" variant="outline" onClick={() => onOpenChange(false)}>
              关闭
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {confirmDialog}
    </>
  )
}
