import { useCallback, useEffect, useRef, useState } from 'react'
import {
  Archive,
  BarChart3,
  Box,
  Database,
  HardDrive,
  Loader2,
  Network,
  Plus,
  RefreshCw,
  Server,
  Settings
} from 'lucide-react'
import { instanceApi, ociApi, type ConfigDetails, type TrafficData, type ValueLabel } from '@/api'
import { toast } from '@/lib/toast'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle
} from '@/components/ui/dialog'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import type { Config, Instance } from '../types'
import { useConfirm } from './confirm'
import { UserListCard } from './UserListCard'
import { EditInstanceModal } from './EditInstanceModal'
import { CreateInstanceModal } from './CreateInstanceModal'
import { CloudShellModal } from './CloudShellModal'
import { VolumeEditModal } from './VolumeEditModal'
import { SecurityListModal } from './SecurityListModal'
import { CreateVcnModal } from './CreateVcnModal'
import { NlbPoolCard } from './NlbPoolCard'
import { BasicInfoTab } from './tabs/BasicInfoTab'
import { InstancesTab } from './tabs/InstancesTab'
import { VolumesTab } from './tabs/VolumesTab'
import { VcnsTab } from './tabs/VcnsTab'
import { TrafficTab, type TrafficFormState } from './tabs/TrafficTab'
import { BootVolumeBackupsTab } from './tabs/BootVolumeBackupsTab'
import { ObjectStorageTab } from './tabs/ObjectStorageTab'
import { MysqlTab } from './tabs/MysqlTab'
import type { TenantDetails, TenantUser, VcnDetails, VolumeDetails } from './types'

const TABS = [
  { key: 'basic', label: '基本信息', icon: Settings },
  { key: 'instances', label: '实例列表', icon: Server },
  { key: 'volumes', label: '引导卷', icon: HardDrive },
  { key: 'vcns', label: 'VCN网络', icon: Network },
  { key: 'traffic', label: '流量统计', icon: BarChart3 },
  { key: 'backups', label: '备份', hint: '系统盘备份', icon: Archive },
  { key: 'objectStorage', label: '对象存储', icon: Box },
  { key: 'mysql', label: 'MySQL', hint: 'MySQL HeatWave', icon: Database }
] as const

type TabKey = (typeof TABS)[number]['key']

const EMPTY_TRAFFIC: TrafficData = { time: [], inbound: [], outbound: [] }

const formatDateTime = (date: Date) => {
  const pad = (n: number) => n.toString().padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(
    date.getMinutes()
  )}:${pad(date.getSeconds())}`
}

interface ConfigDetailsDrawerProps {
  config: Config | null
  open: boolean
  onOpenChange: (open: boolean) => void
}

/**
 * 配置详情抽屉：承载详情数据加载、8 个标签页、用户管理、实例操作、
 * 流量查询与 6 个子组件弹窗。加载时序与懒加载行为与 Vue 版一致。
 */
export function ConfigDetailsDrawer({ config, open, onOpenChange }: ConfigDetailsDrawerProps) {
  const [details, setDetails] = useState<ConfigDetails | null>(null)
  const [loadingDetails, setLoadingDetails] = useState(false)
  const [tabLoading, setTabLoading] = useState(false)
  const [loadingTraffic, setLoadingTraffic] = useState(false)

  const [activeTab, setActiveTab] = useState<TabKey>('basic')
  const [instances, setInstances] = useState<Instance[]>([])
  const [volumes, setVolumes] = useState<VolumeDetails[]>([])
  const [vcns, setVcns] = useState<VcnDetails[]>([])
  const [tenant, setTenant] = useState<TenantDetails | null>(null)
  const [trafficData, setTrafficData] = useState<TrafficData>(EMPTY_TRAFFIC)
  const [extensionRefreshKey, setExtensionRefreshKey] = useState(0)
  const [extensionLoading, setExtensionLoading] = useState(false)
  const [instanceActionLoading, setInstanceActionLoading] = useState<Record<string, boolean>>({})

  const [trafficCondition, setTrafficCondition] = useState<{ instances: ValueLabel[] }>({ instances: [] })
  const [trafficVnics, setTrafficVnics] = useState<ValueLabel[]>([])
  const [trafficForm, setTrafficForm] = useState<TrafficFormState>({
    instanceId: '',
    vnicId: '',
    startTime: '',
    endTime: ''
  })

  const [showEditUser, setShowEditUser] = useState(false)
  const [editingUser, setEditingUser] = useState<TenantUser | null>(null)
  const [userForm, setUserForm] = useState({ email: '', dbUserName: '', description: '' })

  const [showEditInstance, setShowEditInstance] = useState(false)
  const [showCreateInstance, setShowCreateInstance] = useState(false)
  const [showCloudShell, setShowCloudShell] = useState(false)
  const [showVolumeEdit, setShowVolumeEdit] = useState(false)
  const [showSecurityList, setShowSecurityList] = useState(false)
  const [showCreateVcn, setShowCreateVcn] = useState(false)
  const [selectedInstance, setSelectedInstance] = useState<Instance | null>(null)
  const [selectedVolume, setSelectedVolume] = useState<VolumeDetails | null>(null)
  const [selectedVcn, setSelectedVcn] = useState<VcnDetails | null>(null)
  const [cloudShellInstanceId, setCloudShellInstanceId] = useState('')

  const [confirm, confirmDialog] = useConfirm()

  const onOpenChangeRef = useRef(onOpenChange)
  useEffect(() => {
    onOpenChangeRef.current = onOpenChange
  }, [onOpenChange])

  const timersRef = useRef<Set<number>>(new Set())
  useEffect(() => {
    const timers = timersRef.current
    return () => {
      timers.forEach(id => window.clearTimeout(id))
      timers.clear()
    }
  }, [])

  const schedule = useCallback((fn: () => void, ms: number) => {
    const id = window.setTimeout(() => {
      timersRef.current.delete(id)
      fn()
    }, ms)
    timersRef.current.add(id)
  }, [])

  const resetDetails = useCallback(() => {
    setDetails(null)
    setInstances([])
    setVolumes([])
    setVcns([])
    setTenant(null)
    setTrafficData(EMPTY_TRAFFIC)
    setTrafficCondition({ instances: [] })
    setTrafficVnics([])
    setTrafficForm({ instanceId: '', vnicId: '', startTime: '', endTime: '' })
    setExtensionLoading(false)
    setInstanceActionLoading({})
    setActiveTab('basic')
    setShowEditInstance(false)
    setShowCreateInstance(false)
    setShowCloudShell(false)
    setShowVolumeEdit(false)
    setShowSecurityList(false)
    setShowCreateVcn(false)
    setSelectedInstance(null)
    setSelectedVolume(null)
    setSelectedVcn(null)
  }, [])

  const loadTenant = useCallback(async (uid: string, clearCache = false) => {
    if (!uid) return
    setTabLoading(true)
    try {
      const response = await ociApi.tenantInfo({ configId: uid, clearCache })
      setTenant((response.data ?? null) as TenantDetails | null)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '加载租户详情失败')
      setTenant(null)
    } finally {
      setTabLoading(false)
    }
  }, [])

  const loadInstances = useCallback(async (uid: string, clearCache = false) => {
    if (!uid) return
    setTabLoading(true)
    try {
      const response = await ociApi.detailsInstances({ configId: uid, clearCache })
      setInstances(response.data || [])
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '加载实例列表失败')
      setInstances([])
    } finally {
      setTabLoading(false)
    }
  }, [])

  const loadVolumes = useCallback(async (uid: string, clearCache = false) => {
    if (!uid) return
    setTabLoading(true)
    try {
      const response = await ociApi.detailsVolumes({ configId: uid, clearCache })
      setVolumes((response.data || []) as VolumeDetails[])
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '加载存储卷列表失败')
      setVolumes([])
    } finally {
      setTabLoading(false)
    }
  }, [])

  const loadVcns = useCallback(async (uid: string, clearCache = false) => {
    if (!uid) return
    setTabLoading(true)
    try {
      const response = await ociApi.detailsVCNs({ configId: uid, clearCache })
      setVcns((response.data || []) as VcnDetails[])
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '加载VCN列表失败')
      setVcns([])
    } finally {
      setTabLoading(false)
    }
  }, [])

  const loadTrafficCondition = useCallback(async (uid: string) => {
    if (!uid) return
    try {
      const response = await ociApi.trafficCondition(uid)
      setTrafficCondition(response.data || { instances: [] })
      const now = new Date()
      const oneHourAgo = new Date(now.getTime() - 60 * 60 * 1000)
      setTrafficForm(current => ({
        ...current,
        endTime: formatDateTime(now),
        startTime: formatDateTime(oneHourAgo)
      }))
    } catch (error) {
      console.error('加载流量条件失败:', error)
    }
  }, [])

  const loadInstanceVnics = useCallback(async (uid: string, instanceId: string) => {
    if (!uid || !instanceId) return
    try {
      const response = await ociApi.trafficVnics({ configId: uid, instanceId })
      setTrafficVnics(response.data || [])
      setTrafficForm(current => ({ ...current, vnicId: '' }))
    } catch {
      setTrafficVnics([])
    }
  }, [])

  const loadTrafficData = async (uid: string) => {
    if (!trafficForm.instanceId || !trafficForm.vnicId) {
      toast.error('请选择实例和VNIC')
      return
    }
    setLoadingTraffic(true)
    try {
      const response = await ociApi.trafficData({
        configId: uid,
        instanceId: trafficForm.instanceId,
        vnicId: trafficForm.vnicId,
        startTime: trafficForm.startTime,
        endTime: trafficForm.endTime
      })
      setTrafficData(response.data || EMPTY_TRAFFIC)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '加载流量数据失败')
      setTrafficData(EMPTY_TRAFFIC)
    } finally {
      setLoadingTraffic(false)
    }
  }

  // 打开抽屉时初始化详情（details() 只读 DB，先展示；租户信息随后异步加载）
  useEffect(() => {
    if (!open) {
      resetDetails()
      return
    }
    if (!config) return
    let alive = true
    resetDetails()
    setLoadingDetails(true)
    void (async () => {
      try {
        const response = await ociApi.details(config.id)
        if (!alive) return
        setDetails(response.data)
        setLoadingDetails(false)
        void loadTenant(response.data.userId)
      } catch (error) {
        if (!alive) return
        toast.error(error instanceof Error ? error.message : '加载配置详情失败')
        setLoadingDetails(false)
        onOpenChangeRef.current(false)
      }
    })()
    return () => {
      alive = false
    }
  }, [open, config, resetDetails, loadTenant])

  // 标签页懒加载：首次进入某标签页时才请求其数据
  useEffect(() => {
    if (!open || !details) return
    const uid = details.userId
    if (activeTab === 'basic' && !tenant) void loadTenant(uid)
    else if (activeTab === 'instances' && instances.length === 0) void loadInstances(uid)
    else if (activeTab === 'volumes' && volumes.length === 0) void loadVolumes(uid)
    else if (activeTab === 'vcns' && vcns.length === 0) void loadVcns(uid)
    else if (activeTab === 'traffic' && trafficCondition.instances.length === 0) void loadTrafficCondition(uid)
  }, [
    activeTab,
    open,
    details,
    tenant,
    instances.length,
    volumes.length,
    vcns.length,
    trafficCondition.instances.length,
    loadTenant,
    loadInstances,
    loadVolumes,
    loadVcns,
    loadTrafficCondition
  ])

  // 切换实例时重新加载 VNIC 列表
  useEffect(() => {
    if (!open || !details) return
    if (!trafficForm.instanceId) {
      setTrafficVnics([])
      setTrafficForm(current => (current.vnicId ? { ...current, vnicId: '' } : current))
      return
    }
    void loadInstanceVnics(details.userId, trafficForm.instanceId)
  }, [open, details, trafficForm.instanceId, loadInstanceVnics])

  // 切走扩展标签页时清除其 loading 标记
  useEffect(() => {
    setExtensionLoading(false)
  }, [activeTab])

  const refreshCurrentTab = async () => {
    const uid = details?.userId
    if (!uid) return
    if (activeTab === 'basic') await loadTenant(uid, true)
    else if (activeTab === 'instances') await loadInstances(uid, true)
    else if (activeTab === 'volumes') await loadVolumes(uid, true)
    else if (activeTab === 'vcns') await loadVcns(uid, true)
    else if (activeTab === 'traffic') await loadTrafficCondition(uid)
    else {
      setExtensionLoading(true)
      setExtensionRefreshKey(key => key + 1)
    }
  }

  // 用户管理
  const editUser = (user: TenantUser) => {
    setEditingUser(user)
    setUserForm({ email: user.email || '', dbUserName: user.name || '', description: '' })
    setShowEditUser(true)
  }

  const closeEditUser = () => {
    setShowEditUser(false)
    setEditingUser(null)
    setUserForm({ email: '', dbUserName: '', description: '' })
  }

  const saveUserInfo = async () => {
    if (!editingUser) return
    const uid = details?.userId ?? ''
    try {
      await ociApi.updateUserInfo({
        ociCfgId: uid,
        userId: editingUser.id,
        email: userForm.email,
        dbUserName: userForm.dbUserName,
        description: userForm.description
      })
      toast.success('用户信息更新成功')
      closeEditUser()
      await loadTenant(uid, true)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '更新失败')
    }
  }

  const resetUserPassword = async (user: TenantUser) => {
    const ok = await confirm(`确定要重置用户 ${user.name} 的密码吗？`)
    if (!ok) return
    try {
      await ociApi.resetPassword({ ociCfgId: details?.userId ?? '', userId: user.id })
      toast.success('密码重置成功')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '重置密码失败')
    }
  }

  const clearUserMfa = async (user: TenantUser) => {
    const ok = await confirm(`确定要清除用户 ${user.name} 的 MFA 设备吗？`)
    if (!ok) return
    const uid = details?.userId ?? ''
    try {
      await ociApi.deleteMfaDevice({ ociCfgId: uid, userId: user.id })
      toast.success('MFA 设备清除成功')
      await loadTenant(uid, true)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'MFA 清除失败')
    }
  }

  const clearUserApiKeys = async (user: TenantUser) => {
    const ok = await confirm(`确定要清除用户 ${user.name} 的所有 API 密钥吗？`)
    if (!ok) return
    try {
      await ociApi.deleteApiKey({ ociCfgId: details?.userId ?? '', userId: user.id })
      toast.success('API 密钥清除成功')
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'API 密钥清除失败')
    }
  }

  const deleteUser = async (user: TenantUser) => {
    const ok = await confirm(`确定要删除用户 ${user.name} 吗？此操作不可恢复！`, {
      confirmLabel: '删除',
      destructive: true
    })
    if (!ok) return
    const uid = details?.userId ?? ''
    try {
      await ociApi.deleteUser({ ociCfgId: uid, userId: user.id })
      toast.success('用户删除成功')
      await loadTenant(uid, true)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '删除用户失败')
    }
  }

  // 实例操作
  const controlInstance = async (instanceId: string, action: string) => {
    const uid = details?.userId
    if (!uid) return
    const actionMap: Record<string, { fn: (userId: string, instanceId: string) => Promise<unknown>; message: string }> = {
      START: { fn: instanceApi.start, message: '启动' },
      STOP: { fn: instanceApi.stop, message: '停止' },
      SOFTRESET: { fn: instanceApi.reboot, message: '重启' }
    }
    const entry = actionMap[action]
    if (!entry) return
    setInstanceActionLoading(current => ({ ...current, [instanceId]: true }))
    try {
      await entry.fn(uid, instanceId)
      toast.success(`${entry.message}操作已提交`)
      schedule(() => void loadInstances(uid, true), 3000)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '操作失败')
    } finally {
      setInstanceActionLoading(current => {
        const next = { ...current }
        delete next[instanceId]
        return next
      })
    }
  }

  const terminateInstance = async (instanceId: string) => {
    const ok = await confirm('确定要删除此实例吗？此操作不可恢复！', { confirmLabel: '删除', destructive: true })
    if (!ok) return
    const uid = details?.userId
    if (!uid) return
    setInstanceActionLoading(current => ({ ...current, [instanceId]: true }))
    try {
      await instanceApi.terminate(uid, instanceId)
      toast.success('删除操作已提交')
      schedule(() => void loadInstances(uid, true), 3000)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '删除失败')
    } finally {
      setInstanceActionLoading(current => {
        const next = { ...current }
        delete next[instanceId]
        return next
      })
    }
  }

  const changeIP = async (instanceId: string) => {
    const ok = await confirm('确定要更改此实例的公网IP吗？')
    if (!ok) return
    const uid = details?.userId
    if (!uid) return
    setInstanceActionLoading(current => ({ ...current, [instanceId]: true }))
    try {
      const response = await instanceApi.changeIP(uid, instanceId)
      toast.success(response.data?.newIP ? `IP更改成功，新IP: ${response.data.newIP}` : 'IP更换请求已提交')
      schedule(() => void loadInstances(uid, true), 2000)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '更换IP失败')
    } finally {
      setInstanceActionLoading(current => {
        const next = { ...current }
        delete next[instanceId]
        return next
      })
    }
  }

  // 子组件弹窗
  const openEditInstance = (instance: Instance) => {
    setSelectedInstance(instance)
    setShowEditInstance(true)
  }

  const openCloudShell = (instanceId: string) => {
    setCloudShellInstanceId(instanceId)
    setShowCloudShell(true)
  }

  const openVolumeEdit = (volume: VolumeDetails) => {
    setSelectedVolume(volume)
    setShowVolumeEdit(true)
  }

  const openSecurityList = (vcn: VcnDetails) => {
    setSelectedVcn(vcn)
    setShowSecurityList(true)
  }

  // 创建任务提交成功后，等待任务执行片刻再拉取实例列表；用户也可手动刷新。
  const onInstanceCreated = () => {
    const uid = details?.userId
    if (!uid) return
    schedule(() => void loadInstances(uid, true), 3000)
  }

  const refreshInstances = () => {
    if (details) void loadInstances(details.userId, true)
  }
  const refreshVolumes = () => {
    if (details) void loadVolumes(details.userId, true)
  }
  const refreshVcns = () => {
    if (details) void loadVcns(details.userId, true)
  }

  const uid = details?.userId ?? ''
  const subtitle = `${details?.username ?? config?.username ?? '-'} · ${details?.region ?? config?.ociRegion ?? '-'}`
  const refreshing = tabLoading || extensionLoading

  const renderTab = () => {
    if (!details) return null
    switch (activeTab) {
      case 'basic':
        return (
          <div className="space-y-6">
            <BasicInfoTab configDetails={details} tenant={tenant} loading={tabLoading} />
            {tenant?.userList && tenant.userList.length > 0 ? (
              <UserListCard
                users={tenant.userList}
                onEdit={editUser}
                onResetPassword={user => void resetUserPassword(user)}
                onClearMfa={user => void clearUserMfa(user)}
                onClearApiKeys={user => void clearUserApiKeys(user)}
                onDelete={user => void deleteUser(user)}
              />
            ) : null}
          </div>
        )
      case 'instances':
        return (
          <InstancesTab
            instances={instances}
            loading={tabLoading}
            actionLoading={instanceActionLoading}
            onControl={(instanceId, action) => void controlInstance(instanceId, action)}
            onTerminate={instanceId => void terminateInstance(instanceId)}
            onChangeIp={instanceId => void changeIP(instanceId)}
            onEdit={openEditInstance}
            onCloudShell={openCloudShell}
          />
        )
      case 'volumes':
        return <VolumesTab volumes={volumes} loading={tabLoading} onEdit={openVolumeEdit} />
      case 'vcns':
        return (
          <div className="space-y-6">
            <VcnsTab vcns={vcns} loading={tabLoading} onSecurity={openSecurityList} onCreate={() => setShowCreateVcn(true)} />
            <NlbPoolCard userId={uid} />
          </div>
        )
      case 'traffic':
        return (
          <TrafficTab
            form={trafficForm}
            condition={trafficCondition}
            vnics={trafficVnics}
            traffic={trafficData}
            loading={loadingTraffic}
            onFormChange={patch => setTrafficForm(current => ({ ...current, ...patch }))}
            onQuery={() => void loadTrafficData(uid)}
          />
        )
      case 'backups':
        return (
          <BootVolumeBackupsTab
            userId={uid}
            refreshKey={extensionRefreshKey}
            onLoadingChange={setExtensionLoading}
          />
        )
      case 'objectStorage':
        return (
          <ObjectStorageTab userId={uid} refreshKey={extensionRefreshKey} onLoadingChange={setExtensionLoading} />
        )
      case 'mysql':
        return <MysqlTab userId={uid} refreshKey={extensionRefreshKey} onLoadingChange={setExtensionLoading} />
      default:
        return null
    }
  }

  return (
    <>
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetContent
          side="right"
          className="flex w-full flex-col gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[720px]"
        >
          <SheetHeader className="border-b border-border p-5 pr-14">
            <SheetTitle>配置详情</SheetTitle>
            <SheetDescription className="truncate font-mono text-[11.5px]">{subtitle}</SheetDescription>
          </SheetHeader>

          {loadingDetails ? (
            <div className="flex flex-1 items-center justify-center py-12">
              <Spinner aria-label="加载中" />
            </div>
          ) : details ? (
            <>
              <div className="space-y-2 border-b border-border px-4 py-2.5">
                <ToggleGroup
                  type="single"
                  size="sm"
                  value={activeTab}
                  onValueChange={value => {
                    if (value) setActiveTab(value as TabKey)
                  }}
                  className="w-full flex-nowrap justify-start gap-1 overflow-x-auto pb-1"
                >
                  {TABS.map(tab => {
                    const Icon = tab.icon
                    return (
                      <ToggleGroupItem
                        key={tab.key}
                        value={tab.key}
                        title={'hint' in tab ? tab.hint : tab.label}
                        aria-label={'hint' in tab ? tab.hint : tab.label}
                        className="shrink-0 gap-1.5 whitespace-nowrap px-2 text-[12px] text-muted-foreground data-[state=on]:bg-muted data-[state=on]:text-foreground"
                      >
                        <Icon />
                        {tab.label}
                      </ToggleGroupItem>
                    )
                  })}
                </ToggleGroup>

                <div className="flex items-center justify-end gap-2">
                  {activeTab === 'instances' ? (
                    <Button size="sm" onClick={() => setShowCreateInstance(true)}>
                      <Plus />
                      创建实例
                    </Button>
                  ) : null}
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={refreshing}
                    onClick={() => void refreshCurrentTab()}
                  >
                    {refreshing ? <Loader2 className="animate-spin" /> : <RefreshCw />}
                    刷新
                  </Button>
                </div>
              </div>

              <ScrollArea className="min-h-0 flex-1">
                <div className="space-y-5 p-4">{renderTab()}</div>
              </ScrollArea>
            </>
          ) : null}

          <SheetFooter className="flex-row justify-end border-t border-border">
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              关闭
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>

      <Dialog
        open={showEditUser}
        onOpenChange={next => {
          if (!next) closeEditUser()
        }}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>编辑用户信息</DialogTitle>
            <DialogDescription>
              修改用户
              <span className="mx-1 font-medium text-primary">{editingUser?.name}</span>
              的信息
            </DialogDescription>
          </DialogHeader>

          <form
            id="edit-user-form"
            onSubmit={event => {
              event.preventDefault()
              void saveUserInfo()
            }}
          >
            <FieldGroup className="gap-4">
              <Field>
                <FieldLabel htmlFor="edit-user-name">用户名</FieldLabel>
                <Input
                  id="edit-user-name"
                  placeholder="输入用户名"
                  value={userForm.dbUserName}
                  onChange={event => setUserForm(current => ({ ...current, dbUserName: event.target.value }))}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="edit-user-email">邮箱</FieldLabel>
                <Input
                  id="edit-user-email"
                  type="email"
                  placeholder="输入邮箱地址"
                  value={userForm.email}
                  onChange={event => setUserForm(current => ({ ...current, email: event.target.value }))}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="edit-user-description">描述（可选）</FieldLabel>
                <Textarea
                  id="edit-user-description"
                  rows={3}
                  placeholder="输入用户描述"
                  value={userForm.description}
                  onChange={event => setUserForm(current => ({ ...current, description: event.target.value }))}
                />
              </Field>
            </FieldGroup>
          </form>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={closeEditUser}>
              取消
            </Button>
            <Button type="submit" form="edit-user-form">
              保存
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <EditInstanceModal
        open={showEditInstance}
        onOpenChange={setShowEditInstance}
        instance={selectedInstance}
        userId={uid}
        onRefresh={refreshInstances}
      />
      <CloudShellModal
        open={showCloudShell}
        onOpenChange={setShowCloudShell}
        instanceId={cloudShellInstanceId}
        userId={uid}
      />
      <VolumeEditModal
        open={showVolumeEdit}
        onOpenChange={setShowVolumeEdit}
        volume={selectedVolume}
        userId={uid}
        onRefresh={refreshVolumes}
      />
      <SecurityListModal
        open={showSecurityList}
        onOpenChange={setShowSecurityList}
        vcn={selectedVcn}
        userId={uid}
        onRefresh={refreshVcns}
      />
      <CreateInstanceModal
        open={showCreateInstance}
        onOpenChange={setShowCreateInstance}
        userId={uid}
        ociRegion={details?.region ?? config?.ociRegion ?? ''}
        username={details?.username ?? config?.username}
        onCreated={onInstanceCreated}
      />
      <CreateVcnModal
        open={showCreateVcn}
        onOpenChange={setShowCreateVcn}
        userId={uid}
        onRefresh={refreshVcns}
      />

      {confirmDialog}
    </>
  )
}

export default ConfigDetailsDrawer
