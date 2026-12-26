import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import {
  Check,
  Folder,
  FolderPlus,
  Info,
  MoreHorizontal,
  Network,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Trash2,
  Upload,
  X
} from 'lucide-react'
import {
  keyApi,
  ociApi,
  presetApi,
  proxyApi,
  taskApi,
  type ConfigGroupItem,
  type ConfigInlineProxy,
  type KeyItem,
  type Preset,
  type ProxyItem,
  type ProxyTestResult
} from '@/api'
import { toast } from '@/lib/toast'
import { parseProxyInput } from '@/lib/proxy'
import { formatFileSize } from '@/lib/utils'
import { PageHeader } from '@/components/ui/page-header'
import { Panel } from '@/components/ui/panel'
import { Badge } from '@/components/ui/status-badge'
import { Pagination } from '@/components/ui/pagination'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Checkbox } from '@/components/ui/checkbox'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import type { Config } from './configs/types'
import { ConfigDetailsDrawer } from './configs/components/ConfigDetailsDrawer'
import { CreateInstanceModal } from './configs/components/CreateInstanceModal'

const PAGE_SIZE = 10

const NONE = '__none'
const MANUAL_PROXY = '__manual__'

interface ManualProxyForm {
  protocol: 'http' | 'https' | 'socks5'
  host: string
  port: string
  username: string
  password: string
}

const EMPTY_MANUAL_PROXY: ManualProxyForm = {
  protocol: 'http',
  host: '',
  port: '8080',
  username: '',
  password: ''
}

function toInlineProxy(form: ManualProxyForm): ConfigInlineProxy | null {
  const host = form.host.trim()
  const port = Number(form.port)
  if (!host || !Number.isInteger(port) || port < 1 || port > 65535) return null
  return {
    protocol: form.protocol,
    host,
    port,
    username: form.username.trim(),
    password: form.password
  }
}

interface InstanceForm {
  ociRegion: string
  ocpus: number
  memory: number
  disk: number
  bootVolumeVpu: number
  architecture: string
  shape: string
  operationSystem: string
  imageId: string
  sshKeyId: string
  interval: number
  isTaskMode: boolean
  enableIpv6: boolean
}

const EMPTY_INSTANCE_FORM: InstanceForm = {
  ociRegion: '',
  ocpus: 1,
  memory: 6,
  disk: 50,
  bootVolumeVpu: 10,
  architecture: 'ARM',
  shape: '',
  operationSystem: 'Ubuntu',
  imageId: '',
  sshKeyId: '',
  interval: 60,
  isTaskMode: true,
  enableIpv6: true
}

const VPU_OPTIONS = [10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120]

const OS_OPTIONS = ['Ubuntu', 'CentOS', 'Oracle Linux']

function parseConfigContent(content: string) {
  const config: Record<string, string> = {}
  content.split('\n').forEach(line => {
    const [key, value] = line.split('=').map(s => s.trim())
    if (key && value) config[key.toLowerCase()] = value
  })
  return {
    ociTenantId: config.tenancy || '',
    ociUserId: config.user || '',
    ociFingerprint: config.fingerprint || '',
    ociRegion: config.region || ''
  }
}

function errorMessage(error: unknown, fallback: string) {
  return error instanceof Error ? error.message : fallback
}

interface SelectOption {
  value: string
  label: string
  disabled?: boolean
}

function OptionSelect({
  ariaLabel,
  value,
  items,
  onChange,
  placeholder
}: {
  ariaLabel: string
  value: string
  items: SelectOption[]
  onChange: (value: string) => void
  placeholder?: string
}) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className="w-full" aria-label={ariaLabel}>
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>
      <SelectContent>
        {items.map(item => (
          <SelectItem key={item.value} value={item.value} disabled={item.disabled}>
            {item.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

function optionLabelSummary(groupFilter: string, groups: ConfigGroupItem[]) {
  if (groupFilter === 'ungrouped') return '未分组的账户'
  const group = groups.find(g => g.id === groupFilter)
  return group ? `分组：${group.name}` : '全部账户'
}

export function Configs() {
  const [configs, setConfigs] = useState<Config[]>([])
  const [loading, setLoading] = useState(false)
  const [searchText, setSearchText] = useState('')
  const [groups, setGroups] = useState<ConfigGroupItem[]>([])
  const [groupFilter, setGroupFilter] = useState('all')
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(0)
  const [selected, setSelected] = useState<string[]>([])

  const [addOpen, setAddOpen] = useState(false)
  const [createInstanceOpen, setCreateInstanceOpen] = useState(false)
  const [batchCreateOpen, setBatchCreateOpen] = useState(false)
  const [batchProxyOpen, setBatchProxyOpen] = useState(false)
  const [groupManageOpen, setGroupManageOpen] = useState(false)
  const [batchGroupOpen, setBatchGroupOpen] = useState(false)
  const [detailsOpen, setDetailsOpen] = useState(false)

  const [editing, setEditing] = useState<Config | null>(null)
  const [instanceConfig, setInstanceConfig] = useState<Config | null>(null)
  const [detailsConfig, setDetailsConfig] = useState<Config | null>(null)

  const [newGroupName, setNewGroupName] = useState('')
  const [groupBusy, setGroupBusy] = useState(false)
  const [batchGroupId, setBatchGroupId] = useState(NONE)
  const [batchProxyId, setBatchProxyId] = useState(NONE)
  const [bindingProxy, setBindingProxy] = useState(false)

  const [submitting, setSubmitting] = useState(false)
  const [submittingInstance, setSubmittingInstance] = useState(false)

  const [dragging, setDragging] = useState(false)
  const [uploadedFile, setUploadedFile] = useState<File | null>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)

  const [form, setForm] = useState({ username: '', configContent: '', proxyId: NONE, groupId: NONE, enabled: true })
  const [manualProxy, setManualProxy] = useState<ManualProxyForm>(EMPTY_MANUAL_PROXY)
  const [manualProxyPaste, setManualProxyPaste] = useState('')
  const [proxyTesting, setProxyTesting] = useState(false)
  const [proxyTestResult, setProxyTestResult] = useState<ProxyTestResult | null>(null)
  const [instanceForm, setInstanceForm] = useState<InstanceForm>(EMPTY_INSTANCE_FORM)
  const [sshKeys, setSSHKeys] = useState<KeyItem[]>([])
  const [presets, setPresets] = useState<Preset[]>([])
  const [selectedPresetId, setSelectedPresetId] = useState(NONE)
  const [proxies, setProxies] = useState<ProxyItem[]>([])

  const [confirm, setConfirm] = useState<{
    title: string
    description?: string
    confirmLabel: string
    onConfirm: () => void
  } | null>(null)

  const loadConfigs = useCallback(
    async (targetPage = 1) => {
      setLoading(true)
      try {
        const req: { page: number; pageSize: number; username?: string; groupId?: string } = {
          page: targetPage,
          pageSize: PAGE_SIZE,
          username: searchText
        }
        if (groupFilter === 'ungrouped') req.groupId = ''
        else if (groupFilter !== 'all') req.groupId = groupFilter
        const response = await ociApi.userPage(req)
        setConfigs(response.data.list || [])
        setPage(response.data.page)
        setTotal(response.data.total)
      } catch (error) {
        toast.error(errorMessage(error, '加载失败'))
      } finally {
        setLoading(false)
      }
    },
    [groupFilter, searchText]
  )

  const loadGroups = useCallback(async () => {
    try {
      const response = await ociApi.groupList()
      const list = response.data || []
      setGroups(list)
      if (groupFilter !== 'all' && groupFilter !== 'ungrouped' && !list.some(g => g.id === groupFilter)) {
        setGroupFilter('all')
      }
    } catch {
      setGroups([])
    }
  }, [groupFilter])

  const loadSSHKeys = useCallback(async () => {
    try {
      const response = await keyApi.standalone()
      setSSHKeys(response.data || [])
    } catch {
      setSSHKeys([])
    }
  }, [])

  const loadProxies = useCallback(async () => {
    try {
      const response = await proxyApi.list()
      setProxies(response.data || [])
    } catch {
      setProxies([])
    }
  }, [])

  const loadPresets = useCallback(async () => {
    try {
      const response = await presetApi.list()
      setPresets(response.data || [])
    } catch {
      setPresets([])
    }
  }, [])

  useEffect(() => {
    void loadConfigs(1)
    void loadGroups()
    // 搜索输入由 debounce 触发，不在依赖中重复加载。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setSelected([])
      void loadConfigs(1)
    }, 300)
    return () => window.clearTimeout(timer)
  }, [searchText, groupFilter, loadConfigs])

  // 翻页/筛选后丢弃已不可见的选中项，避免批量操作误用旧页 ID。
  useEffect(() => {
    const visible = new Set(configs.map(c => c.id))
    setSelected(prev => prev.filter(id => visible.has(id)))
  }, [configs])

  const isAllSelected = configs.length > 0 && selected.length === configs.length
  const isIndeterminate = selected.length > 0 && selected.length < configs.length

  const toggleSelect = (id: string) => {
    setSelected(prev => (prev.includes(id) ? prev.filter(x => x !== id) : [...prev, id]))
  }

  const toggleAll = () => {
    setSelected(isAllSelected ? [] : configs.map(c => c.id))
  }

  const openAddModal = async () => {
    await Promise.all([loadProxies(), loadGroups()])
    setAddOpen(true)
  }

  const closeModal = () => {
    setAddOpen(false)
    setEditing(null)
    setForm({ username: '', configContent: '', proxyId: NONE, groupId: NONE, enabled: true })
    setManualProxy(EMPTY_MANUAL_PROXY)
    setManualProxyPaste('')
    setProxyTestResult(null)
    setProxyTesting(false)
    setUploadedFile(null)
  }

  const applyManualPaste = (value: string) => {
    setManualProxyPaste(value)
    const parsed = parseProxyInput(value)
    if (!parsed) return
    setProxyTestResult(null)
    setManualProxy(prev => ({
      protocol: parsed.protocol ?? prev.protocol,
      host: parsed.host,
      port: String(parsed.port),
      username: parsed.username,
      password: parsed.password
    }))
  }

  const testManualProxy = async () => {
    const proxy = toInlineProxy(manualProxy)
    if (!proxy) {
      toast.error('请填写有效的代理地址和端口（1-65535）')
      return
    }
    setProxyTesting(true)
    setProxyTestResult(null)
    try {
      const response = await proxyApi.test({ ...proxy })
      setProxyTestResult(response.data)
      if (response.data.reachable) {
        toast.success(`代理可用${response.data.egressIp ? `，出口 IP：${response.data.egressIp}` : ''}`)
      } else {
        toast.error(response.data.message || '代理不可用')
      }
    } catch (error) {
      toast.error(errorMessage(error, '代理测试失败'))
    } finally {
      setProxyTesting(false)
    }
  }

  const editConfig = async (config: Config) => {
    setEditing(config)
    setForm({
      username: config.username,
      configContent: `user=${config.ociUserId || ''}\nfingerprint=${config.ociFingerprint || ''}\ntenancy=${config.ociTenantId || ''}\nregion=${config.ociRegion || ''}`,
      proxyId: config.proxyId || NONE,
      groupId: config.groupId || NONE,
      enabled: config.enabled !== false
    })
    setManualProxy(EMPTY_MANUAL_PROXY)
    setManualProxyPaste('')
    setProxyTestResult(null)
    await Promise.all([loadProxies(), loadGroups()])
    setAddOpen(true)
  }

  const submitForm = async () => {
    if (!uploadedFile && !editing) {
      toast.error('请选择密钥文件')
      return
    }
    const manualProxySelected = form.proxyId === MANUAL_PROXY
    const inlineProxy = manualProxySelected ? toInlineProxy(manualProxy) : null
    if (manualProxySelected && !inlineProxy) {
      toast.error('请填写有效的代理地址和端口（1-65535）')
      return
    }
    setSubmitting(true)
    try {
      let keyPath = ''
      if (uploadedFile) {
        const formData = new FormData()
        formData.append('file', uploadedFile)
        const uploadResponse = await ociApi.uploadKey(formData)
        keyPath = uploadResponse.data
      }
      if (editing) {
        await ociApi.updateCfgName({
          id: editing.id,
          username: form.username,
          ociKeyPath: uploadedFile ? keyPath : undefined,
          proxyId: manualProxySelected ? undefined : form.proxyId === NONE ? '' : form.proxyId,
          proxy: inlineProxy || undefined,
          groupId: form.groupId === NONE ? '' : form.groupId,
          enabled: form.enabled
        })
        toast.success('配置已更新')
      } else {
        await ociApi.addCfg({
          username: form.username,
          tenantName: form.username,
          ...parseConfigContent(form.configContent),
          ociKeyPath: keyPath,
          proxyId: manualProxySelected || form.proxyId === NONE ? undefined : form.proxyId,
          proxy: inlineProxy || undefined,
          groupId: form.groupId === NONE ? '' : form.groupId,
          enabled: form.enabled
        })
        toast.success('配置已添加')
      }
      closeModal()
      await loadConfigs(page)
    } catch (error) {
      toast.error(errorMessage(error, '操作失败'))
    } finally {
      setSubmitting(false)
    }
  }

  const toggleConfigEnabled = async (config: Config, enabled: boolean) => {
    try {
      const res = await ociApi.updateCfgEnabled({ id: config.id, enabled })
      toast.success(res.message || (enabled ? '配置已启用' : '配置已停用'))
      await loadConfigs(page)
    } catch (error) {
      toast.error(errorMessage(error, '操作失败'))
    }
  }

  const deleteConfig = (config: Config) => {
    setConfirm({
      title: '删除配置',
      description: `确定要删除配置「${config.username}」吗？关联的实例信息也会移除。`,
      confirmLabel: '删除',
      onConfirm: async () => {
        try {
          const res = await ociApi.removeCfg([config.id])
          toast.success(res.message || '配置已删除')
          setConfirm(null)
          await loadConfigs(page)
        } catch (error) {
          toast.error(errorMessage(error, '删除失败'))
        }
      }
    })
  }

  const batchDeleteConfigs = () => {
    if (selected.length === 0) return
    setConfirm({
      title: '批量删除配置',
      description: `确定要删除选中的 ${selected.length} 个配置吗？`,
      confirmLabel: `删除 ${selected.length} 个`,
      onConfirm: async () => {
        try {
          const res = await ociApi.removeCfg(selected)
          toast.success(res.message || `成功删除 ${selected.length} 个配置`)
          setSelected([])
          setConfirm(null)
          await loadConfigs(page)
        } catch (error) {
          toast.error(errorMessage(error, '批量删除失败'))
        }
      }
    })
  }

  const openBatchProxy = async () => {
    setBatchProxyId(NONE)
    await loadProxies()
    setBatchProxyOpen(true)
  }

  const submitBatchProxy = async () => {
    setBindingProxy(true)
    try {
      const response = await proxyApi.batchBind([...selected], batchProxyId === NONE ? '' : batchProxyId)
      toast.success(`已更新 ${response.data.updated} 个配置的代理`)
      setBatchProxyOpen(false)
      setBatchProxyId(NONE)
      setSelected([])
      await loadConfigs(page)
    } catch (error) {
      toast.error(errorMessage(error, '设置代理失败'))
    } finally {
      setBindingProxy(false)
    }
  }

  const openBatchGroup = async () => {
    setBatchGroupId(NONE)
    await loadGroups()
    setBatchGroupOpen(true)
  }

  const submitBatchGroup = async () => {
    setGroupBusy(true)
    try {
      const response = await ociApi.groupBind([...selected], batchGroupId === NONE ? '' : batchGroupId)
      toast.success(`已更新 ${response.data.updated} 个配置的分组`)
      setBatchGroupOpen(false)
      setBatchGroupId(NONE)
      setSelected([])
      await loadGroups()
      await loadConfigs(page)
    } catch (error) {
      toast.error(errorMessage(error, '设置分组失败'))
    } finally {
      setGroupBusy(false)
    }
  }

  const openGroupModal = async () => {
    setNewGroupName('')
    await loadGroups()
    setGroupManageOpen(true)
  }

  const createGroup = async () => {
    const name = newGroupName.trim()
    if (!name) return
    setGroupBusy(true)
    try {
      await ociApi.groupCreate(name)
      setNewGroupName('')
      toast.success('分组已创建')
      await loadGroups()
    } catch (error) {
      toast.error(errorMessage(error, '创建分组失败'))
    } finally {
      setGroupBusy(false)
    }
  }

  const renameGroup = async (group: ConfigGroupItem) => {
    const name = window.prompt('重命名分组', group.name)
    if (name === null) return
    const trimmed = name.trim()
    if (!trimmed || trimmed === group.name) return
    setGroupBusy(true)
    try {
      await ociApi.groupUpdate({ id: group.id, name: trimmed })
      toast.success('分组已更新')
      await loadGroups()
      await loadConfigs(page)
    } catch (error) {
      toast.error(errorMessage(error, '更新分组失败'))
    } finally {
      setGroupBusy(false)
    }
  }

  const deleteGroup = (group: ConfigGroupItem) => {
    setConfirm({
      title: '删除分组',
      description: `确定删除分组「${group.name}」吗？组内配置将移至未分组。`,
      confirmLabel: '删除分组',
      onConfirm: async () => {
        setGroupBusy(true)
        try {
          const res = await ociApi.groupDelete(group.id)
          toast.success(res.message || '分组已删除')
          setConfirm(null)
          await loadGroups()
          await loadConfigs(1)
        } catch (error) {
          toast.error(errorMessage(error, '删除分组失败'))
        } finally {
          setGroupBusy(false)
        }
      }
    })
  }

  const createInstance = (config: Config) => {
    setInstanceConfig(config)
    setCreateInstanceOpen(true)
  }

  const viewConfigDetails = (config: Config) => {
    setDetailsConfig(config)
    setDetailsOpen(true)
  }

  const batchCreateInstance = async () => {
    if (selected.length === 0) {
      toast.warning('请先选择配置')
      return
    }
    setSelectedPresetId(NONE)
    // 每次打开重置预设相关字段，避免上一个预设的 VPU / 镜像残留。
    setInstanceForm(prev => ({ ...prev, shape: '', bootVolumeVpu: 10, imageId: '' }))
    await Promise.all([loadSSHKeys(), loadPresets()])
    setBatchCreateOpen(true)
  }

  const applyPreset = (presetId: string) => {
    setSelectedPresetId(presetId)
    if (presetId === NONE) return
    const preset = presets.find(p => p.id === presetId)
    if (!preset) return
    setInstanceForm(prev => ({
      ...prev,
      ocpus: preset.ocpus,
      memory: preset.memory,
      disk: preset.disk,
      bootVolumeVpu: preset.bootVolumeVpu,
      architecture: preset.architecture,
      shape: preset.shape || (preset.architecture === 'AMD' ? 'VM.Standard.E2.1.Micro' : 'VM.Standard.A1.Flex'),
      operationSystem: preset.operationSystem,
      sshKeyId: preset.sshKeyId || prev.sshKeyId,
      imageId: preset.imageId || prev.imageId
    }))
    toast.success(`已应用预设: ${preset.name}`)
  }

  const submitBatchInstanceTask = async () => {
    if (!instanceForm.sshKeyId) {
      toast.warning('请选择SSH公钥')
      return
    }
    setSubmittingInstance(true)
    try {
      const ids = [...selected]
      const results = await Promise.allSettled(
        ids.map(configId => {
          const config = configs.find(c => c.id === configId)
          return taskApi.create({
            userId: configId,
            ociRegion: config?.ociRegion || instanceForm.ociRegion,
            ocpus: instanceForm.ocpus,
            memory: instanceForm.memory,
            disk: instanceForm.disk,
            bootVolumeVpu: instanceForm.bootVolumeVpu,
            architecture: instanceForm.architecture,
            shape: instanceForm.shape || undefined,
            operationSystem: instanceForm.operationSystem,
            imageId: instanceForm.imageId || undefined,
            sshKeyId: instanceForm.sshKeyId,
            interval: instanceForm.interval || 60,
            enableIpv6: instanceForm.enableIpv6
          })
        })
      )
      const succeeded = results.filter(r => r.status === 'fulfilled').length
      const failedIds = ids.filter((_, i) => results[i].status === 'rejected')
      if (failedIds.length === 0) {
        toast.success(`已为 ${succeeded} 个配置创建定时任务`)
      } else {
        const failedNames = failedIds.map(id => configs.find(c => c.id === id)?.username || `#${id}`)
        toast.warning(`成功 ${succeeded} 个，失败 ${failedIds.length} 个：${failedNames.join('、')}`)
      }
      setBatchCreateOpen(false)
      setSelected([])
      setInstanceForm(EMPTY_INSTANCE_FORM)
    } catch (error) {
      toast.error(errorMessage(error, '批量创建失败'))
    } finally {
      setSubmittingInstance(false)
    }
  }

  const groupFilterItems = useMemo<SelectOption[]>(
    () => [
      { value: 'all', label: '全部分组' },
      { value: 'ungrouped', label: '未分组' },
      ...groups.map(g => ({ value: g.id, label: `${g.name}（${g.configCount}）` }))
    ],
    [groups]
  )

  const groupOptions = useMemo<SelectOption[]>(
    () => [{ value: NONE, label: '未分组' }, ...groups.map(g => ({ value: g.id, label: g.name }))],
    [groups]
  )

  const proxyOptions = useMemo<SelectOption[]>(
    () => [
      { value: NONE, label: '直连（不使用代理）' },
      ...proxies.map(p => ({
        value: p.id,
        label: `${p.name}（${p.protocol.toUpperCase()} ${p.host}:${p.port}）${p.enabled ? '' : ' [已禁用]'}`,
        disabled: !p.enabled
      })),
      { value: MANUAL_PROXY, label: '手动输入代理（验证后保存）' }
    ],
    [proxies]
  )

  const presetOptions = useMemo<SelectOption[]>(
    () => [
      { value: NONE, label: '手动填写配置' },
      ...presets.map(p => ({ value: p.id, label: `${p.name}（${p.ocpus}核 ${p.memory}GB ${p.architecture}）` }))
    ],
    [presets]
  )

  const sshKeyOptions = useMemo<SelectOption[]>(
    () => [
      { value: NONE, label: sshKeys.length ? '请选择 SSH 公钥' : '暂无独立密钥，请先在密钥管理中添加' },
      ...sshKeys.map(k => ({ value: k.id, label: k.name }))
    ],
    [sshKeys]
  )

  return (
    <div className="space-y-5">
      <PageHeader
        title="配置管理"
        description="管理 OCI 账户配置、密钥文件、代理绑定与分组。"
        actions={
          <Button size="sm" onClick={() => void openAddModal()}>
            <Plus />
            添加配置
          </Button>
        }
      />

      <Panel
        flush
        title="配置列表"
        description={optionLabelSummary(groupFilter, groups)}
        actions={
          <Button variant="outline" size="sm" onClick={() => void openGroupModal()}>
            <Folder />
            分组管理
          </Button>
        }
      >
        <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-3">
          <InputGroup className="w-full sm:w-64">
            <InputGroupAddon>
              <Search />
            </InputGroupAddon>
            <InputGroupInput
              value={searchText}
              placeholder="搜索配置名"
              aria-label="搜索配置名"
              onChange={event => setSearchText(event.target.value)}
            />
          </InputGroup>
          <div className="w-40">
            <Select value={groupFilter} onValueChange={setGroupFilter}>
              <SelectTrigger className="w-full" aria-label="分组筛选">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {groupFilterItems.map(item => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <Button
            variant="ghost"
            size="icon-sm"
            className="text-muted-foreground"
            aria-label="刷新列表"
            title="刷新列表"
            onClick={() => void loadConfigs(page)}
          >
            <RefreshCw className={loading ? 'animate-spin' : undefined} />
          </Button>
        </div>

        {selected.length > 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-primary/[0.06] px-4 py-2.5">
            <div className="flex items-center gap-2 text-[12px]">
              <Badge tone="primary" dot>
                已选 {selected.length} 项
              </Badge>
              <button
                type="button"
                className="text-[11.5px] text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
                onClick={() => setSelected([])}
              >
                取消选择
              </button>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              <Button variant="outline" size="sm" onClick={() => void openBatchGroup()}>
                <FolderPlus />
                设置分组
              </Button>
              <Button variant="outline" size="sm" onClick={() => void openBatchProxy()}>
                <Network />
                批量代理
              </Button>
              <Button size="sm" onClick={() => void batchCreateInstance()}>
                <Plus />
                批量创建
              </Button>
              <Button variant="destructive" size="sm" onClick={batchDeleteConfigs}>
                <Trash2 />
                批量删除
              </Button>
            </div>
          </div>
        ) : null}

        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-10">
                <Checkbox
                  aria-label="全选当前页"
                  checked={isIndeterminate ? 'indeterminate' : isAllSelected}
                  onCheckedChange={toggleAll}
                />
              </TableHead>
              <TableHead>配置名</TableHead>
              <TableHead>状态</TableHead>
              <TableHead className="hidden md:table-cell">租户</TableHead>
              <TableHead>分组</TableHead>
              <TableHead className="hidden lg:table-cell">区域</TableHead>
              <TableHead>代理</TableHead>
              <TableHead>实例</TableHead>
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
            ) : configs.length === 0 ? (
              <TableRow>
                <TableCell colSpan={9} className="p-0">
                  <Empty className="border-0 py-14">
                    <EmptyHeader>
                      <EmptyMedia variant="icon">
                        <Folder />
                      </EmptyMedia>
                      <EmptyTitle>暂无配置</EmptyTitle>
                      <EmptyDescription>添加 OCI 账户配置与 API 密钥后即可创建实例、绑定代理。</EmptyDescription>
                    </EmptyHeader>
                    <Button size="sm" onClick={() => void openAddModal()}>
                      <Plus />
                      添加配置
                    </Button>
                  </Empty>
                </TableCell>
              </TableRow>
            ) : (
              configs.map(config => (
                <TableRow key={config.id} data-state={selected.includes(config.id) ? 'selected' : undefined}>
                  <TableCell>
                    <Checkbox
                      aria-label={`选择 ${config.username}`}
                      checked={selected.includes(config.id)}
                      onCheckedChange={() => toggleSelect(config.id)}
                    />
                  </TableCell>
                  <TableCell>
                    <button
                      type="button"
                      className="min-w-0 text-left"
                      onClick={() => viewConfigDetails(config)}
                      title="查看配置详情"
                    >
                      <p className="truncate text-[12.5px] font-medium hover:text-primary">{config.username}</p>
                      <p className="truncate font-mono text-[11px] text-muted-foreground">
                        {config.tenantCreateTime || '—'}
                      </p>
                    </button>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-2">
                      <Switch
                        aria-label={`${config.enabled !== false ? '停用' : '启用'} ${config.username}`}
                        checked={config.enabled !== false}
                        onCheckedChange={checked => void toggleConfigEnabled(config, checked)}
                      />
                      <span
                        className={
                          'text-[11.5px] ' +
                          (config.enabled !== false ? 'text-[var(--success)]' : 'text-muted-foreground')
                        }
                      >
                        {config.enabled !== false ? '启用' : '停用'}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell className="hidden max-w-[180px] md:table-cell">
                    <span className="block truncate text-[12px] text-muted-foreground">{config.tenantName || '—'}</span>
                  </TableCell>
                  <TableCell>
                    {config.groupName ? <Badge>{config.groupName}</Badge> : <span className="text-[11.5px] text-muted-foreground">未分组</span>}
                  </TableCell>
                  <TableCell className="hidden lg:table-cell">
                    <span className="font-mono text-[11px] text-muted-foreground">{config.ociRegion}</span>
                  </TableCell>
                  <TableCell>
                    {config.proxyName ? (
                      <Badge tone="success">{config.proxyName}</Badge>
                    ) : (
                      <span className="text-[11.5px] text-muted-foreground">直连</span>
                    )}
                  </TableCell>
                  <TableCell>
                    <span className="font-mono text-[12px] tabular-nums">{config.instanceCount || 0}</span>
                    {config.runningInstances ? (
                      <span className="ml-2 border-l border-border pl-2 text-[11px] text-[var(--success)]">
                        {config.runningInstances} 运行
                      </span>
                    ) : null}
                  </TableCell>
                  <TableCell className="text-right">
                    <div className="flex items-center justify-end gap-0.5">
                      <Button
                        variant="ghost"
                        size="sm"
                        className="gap-1.5 px-2 text-[12px] text-muted-foreground hover:text-foreground"
                        onClick={() => viewConfigDetails(config)}
                      >
                        <Info />
                        详情
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        className="gap-1.5 px-2 text-[12px] text-muted-foreground hover:text-foreground"
                        onClick={() => createInstance(config)}
                      >
                        <Plus />
                        创建实例
                      </Button>
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <Button variant="ghost" size="icon-sm" aria-label={`${config.username} 更多操作`}>
                            <MoreHorizontal />
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem onSelect={() => viewConfigDetails(config)}>
                            <Info />
                            查看详情
                          </DropdownMenuItem>
                          <DropdownMenuItem onSelect={() => void editConfig(config)}>
                            <Pencil />
                            编辑配置
                          </DropdownMenuItem>
                          <DropdownMenuItem variant="destructive" onSelect={() => deleteConfig(config)}>
                            <Trash2 />
                            删除配置
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </div>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>

        <div className="border-t border-border">
          <Pagination
            page={page}
            pageSize={PAGE_SIZE}
            total={total}
            onPage={next => void loadConfigs(next)}
            onPageSize={size => {
              if (size !== PAGE_SIZE) toast.info('每页条数固定为 10 条')
            }}
            sizeOptions={[PAGE_SIZE]}
          />
        </div>
      </Panel>

      <Dialog
        open={addOpen}
        onOpenChange={open => {
          if (!open) closeModal()
        }}
      >
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[600px]">
          <DialogHeader>
            <DialogTitle>{editing ? '编辑配置' : '添加 OCI 配置'}</DialogTitle>
            <DialogDescription>
              {editing ? '可修改名称、代理与分组，重新选择密钥文件会替换原密钥。' : '填写 OCI API 密钥信息并上传私钥文件。'}
            </DialogDescription>
          </DialogHeader>

          <form
            id="config-form"
            className="space-y-4"
            onSubmit={event => {
              event.preventDefault()
              void submitForm()
            }}
          >
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="config-name">配置名称</FieldLabel>
                <Input
                  id="config-name"
                  value={form.username}
                  placeholder="例：主账号 · 新加坡"
                  onChange={event => setForm(prev => ({ ...prev, username: event.target.value }))}
                />
              </Field>

              <Field orientation="horizontal">
                <div className="flex flex-col gap-0.5">
                  <FieldLabel htmlFor="config-enabled">启用配置</FieldLabel>
                  <FieldDescription>
                    停用后不会参与实例自动刷新、自动开机任务等后台操作。
                  </FieldDescription>
                </div>
                <Switch
                  id="config-enabled"
                  checked={form.enabled}
                  onCheckedChange={enabled => setForm(prev => ({ ...prev, enabled }))}
                />
              </Field>

              <div className="grid gap-4 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="config-group">分组</FieldLabel>
                  <Select
                    value={form.groupId}
                    onValueChange={groupId => setForm(prev => ({ ...prev, groupId }))}
                  >
                    <SelectTrigger id="config-group" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {groupOptions.map(item => (
                        <SelectItem key={item.value} value={item.value}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
                <Field>
                  <FieldLabel htmlFor="config-proxy">代理</FieldLabel>
                  <Select
                    value={form.proxyId}
                    onValueChange={proxyId => {
                      setProxyTestResult(null)
                      setForm(prev => ({ ...prev, proxyId }))
                    }}
                  >
                    <SelectTrigger id="config-proxy" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {proxyOptions.map(item => (
                        <SelectItem key={item.value} value={item.value} disabled={item.disabled}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <FieldDescription>
                    在
                    <Link to="/proxies" className="mx-1 text-primary hover:underline">
                      代理管理
                    </Link>
                    中维护；直连使用服务器出口 IP。
                  </FieldDescription>
                  {form.proxyId === MANUAL_PROXY ? (
                    <div className="mt-1 space-y-3 rounded-lg border border-border p-3">
                      <Field>
                        <FieldLabel htmlFor="manual-proxy-paste">快速粘贴</FieldLabel>
                        <Input
                          id="manual-proxy-paste"
                          value={manualProxyPaste}
                          placeholder="粘贴代理，例如 host:port:用户名:密码"
                          autoComplete="off"
                          onChange={event => applyManualPaste(event.target.value)}
                        />
                        <FieldDescription className="text-[11px]">
                          支持 host:port:用户名:密码 或 http://用户名:密码@host:port，粘贴后自动填充下方字段。
                        </FieldDescription>
                      </Field>
                      <div className="grid gap-3 sm:grid-cols-[110px_1fr_100px]">
                        <Field>
                          <FieldLabel htmlFor="manual-proxy-protocol">协议</FieldLabel>
                          <Select
                            value={manualProxy.protocol}
                            onValueChange={value => {
                              setProxyTestResult(null)
                              setManualProxy(prev => ({ ...prev, protocol: value as ManualProxyForm['protocol'] }))
                            }}
                          >
                            <SelectTrigger id="manual-proxy-protocol" className="w-full">
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="http">HTTP</SelectItem>
                              <SelectItem value="https">HTTPS</SelectItem>
                              <SelectItem value="socks5">SOCKS5</SelectItem>
                            </SelectContent>
                          </Select>
                        </Field>
                        <Field>
                          <FieldLabel htmlFor="manual-proxy-host">代理地址</FieldLabel>
                          <Input
                            id="manual-proxy-host"
                            value={manualProxy.host}
                            placeholder="例如 1.2.3.4"
                            onChange={event => setManualProxy(prev => ({ ...prev, host: event.target.value }))}
                          />
                        </Field>
                        <Field>
                          <FieldLabel htmlFor="manual-proxy-port">端口</FieldLabel>
                          <Input
                            id="manual-proxy-port"
                            type="number"
                            min={1}
                            max={65535}
                            value={manualProxy.port}
                            onChange={event => setManualProxy(prev => ({ ...prev, port: event.target.value }))}
                          />
                        </Field>
                      </div>
                      <div className="grid gap-3 sm:grid-cols-2">
                        <Field>
                          <FieldLabel htmlFor="manual-proxy-username">用户名（可选）</FieldLabel>
                          <Input
                            id="manual-proxy-username"
                            value={manualProxy.username}
                            autoComplete="off"
                            onChange={event => setManualProxy(prev => ({ ...prev, username: event.target.value }))}
                          />
                        </Field>
                        <Field>
                          <FieldLabel htmlFor="manual-proxy-password">密码（可选）</FieldLabel>
                          <Input
                            id="manual-proxy-password"
                            type="password"
                            value={manualProxy.password}
                            autoComplete="new-password"
                            onChange={event => setManualProxy(prev => ({ ...prev, password: event.target.value }))}
                          />
                        </Field>
                      </div>
                      <div className="flex flex-wrap items-center gap-3">
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={proxyTesting}
                          onClick={() => void testManualProxy()}
                        >
                          {proxyTesting ? '测试中' : '测试代理'}
                        </Button>
                        {proxyTestResult ? (
                          <span
                            className={
                              'text-[11.5px] ' +
                              (proxyTestResult.reachable ? 'text-[var(--success)]' : 'text-destructive')
                            }
                          >
                            {proxyTestResult.reachable
                              ? `可用${proxyTestResult.egressIp ? ` · 出口 IP ${proxyTestResult.egressIp}` : ''} · ${proxyTestResult.latencyMs}ms`
                              : proxyTestResult.message || '不可用'}
                          </span>
                        ) : (
                          <span className="text-[11.5px] text-muted-foreground">保存前会再次验证代理连通性。</span>
                        )}
                      </div>
                    </div>
                  ) : null}
                </Field>
              </div>

              <Field>
                <FieldLabel htmlFor="config-content">配置内容</FieldLabel>
                <Textarea
                  id="config-content"
                  rows={5}
                  value={form.configContent}
                  onChange={event => setForm(prev => ({ ...prev, configContent: event.target.value }))}
                  placeholder={'user=ocid1.user.oc1..xxx\nfingerprint=xx:xx:xx\ntenancy=ocid1.tenancy.oc1..xxx\nregion=ap-singapore-1'}
                  className="font-mono text-[12px]"
                />
                <FieldDescription>每行一个键值：user、fingerprint、tenancy、region。</FieldDescription>
              </Field>

              <Field>
                <FieldLabel htmlFor="config-key">密钥文件</FieldLabel>
                <div
                  role="button"
                  tabIndex={0}
                  aria-label="上传密钥文件"
                  onClick={() => fileInputRef.current?.click()}
                  onKeyDown={event => {
                    if (event.key === 'Enter' || event.key === ' ') fileInputRef.current?.click()
                  }}
                  onDragOver={event => {
                    event.preventDefault()
                    setDragging(true)
                  }}
                  onDragLeave={() => setDragging(false)}
                  onDrop={event => {
                    event.preventDefault()
                    setDragging(false)
                    if (event.dataTransfer.files.length > 0) setUploadedFile(event.dataTransfer.files[0])
                  }}
                  className={
                    'cursor-pointer rounded-lg border border-dashed px-3 py-4 text-center transition-colors ' +
                    (dragging ? 'border-primary bg-primary/[0.06]' : 'border-border hover:border-primary/50')
                  }
                >
                  <input
                    id="config-key"
                    ref={fileInputRef}
                    type="file"
                    accept=".pem,.key"
                    className="sr-only"
                    onChange={event => {
                      const file = event.target.files?.[0]
                      if (file) setUploadedFile(file)
                    }}
                  />
                  {uploadedFile ? (
                    <div className="flex items-center justify-between gap-3 text-left">
                      <div className="flex min-w-0 items-center gap-2.5">
                        <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-[var(--success)]/15">
                          <Check className="size-3.5 text-[var(--success)]" />
                        </span>
                        <span className="min-w-0">
                          <span className="block truncate text-[12.5px] font-medium">{uploadedFile.name}</span>
                          <span className="block font-mono text-[11px] text-muted-foreground">
                            {formatFileSize(uploadedFile.size)}
                          </span>
                        </span>
                      </div>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label="移除文件"
                        onClick={event => {
                          event.stopPropagation()
                          setUploadedFile(null)
                          if (fileInputRef.current) fileInputRef.current.value = ''
                        }}
                      >
                        <X />
                      </Button>
                    </div>
                  ) : (
                    <div className="flex items-center justify-center gap-2 text-[12.5px] text-muted-foreground">
                      <Upload className="size-4" />
                      点击或拖拽 .pem / .key 文件到此处
                    </div>
                  )}
                </div>
                <FieldDescription>{editing ? '已上传过密钥时无需重新选择。' : '必需，用于调用 OCI API。'}</FieldDescription>
              </Field>
            </FieldGroup>
          </form>

          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={closeModal} disabled={submitting}>
              取消
            </Button>
            <Button type="submit" form="config-form" disabled={submitting}>
              {submitting ? '提交中' : editing ? '保存' : '添加'}
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      <Dialog open={batchProxyOpen} onOpenChange={setBatchProxyOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>批量设置代理</DialogTitle>
            <DialogDescription>
              为选中的 {selected.length} 个配置统一指定代理，已绑定的代理会被覆盖。
            </DialogDescription>
          </DialogHeader>
          <OptionSelect ariaLabel="批量选择代理" value={batchProxyId} items={proxyOptions} onChange={setBatchProxyId} />
          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={() => setBatchProxyOpen(false)} disabled={bindingProxy}>
              取消
            </Button>
            <Button disabled={bindingProxy} onClick={() => void submitBatchProxy()}>
              确定
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      <Dialog open={batchGroupOpen} onOpenChange={setBatchGroupOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>批量设置分组</DialogTitle>
            <DialogDescription>为选中的 {selected.length} 个配置统一指定分组。</DialogDescription>
          </DialogHeader>
          <OptionSelect ariaLabel="批量选择分组" value={batchGroupId} items={groupOptions} onChange={setBatchGroupId} />
          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={() => setBatchGroupOpen(false)} disabled={groupBusy}>
              取消
            </Button>
            <Button disabled={groupBusy} onClick={() => void submitBatchGroup()}>
              确定
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      <Dialog open={groupManageOpen} onOpenChange={setGroupManageOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>分组管理</DialogTitle>
            <DialogDescription>分组用于在列表中筛选配置，删除分组不会删除配置。</DialogDescription>
          </DialogHeader>

          <div className="flex gap-2">
            <Input
              value={newGroupName}
              placeholder="新分组名称"
              maxLength={40}
              aria-label="新分组名称"
              onChange={event => setNewGroupName(event.target.value)}
              onKeyDown={event => {
                if (event.key === 'Enter') {
                  event.preventDefault()
                  void createGroup()
                }
              }}
            />
            <Button disabled={!newGroupName.trim() || groupBusy} onClick={() => void createGroup()}>
              新建
            </Button>
          </div>

          {groups.length === 0 ? (
            <p className="py-6 text-center text-[12px] text-muted-foreground">暂无分组</p>
          ) : (
            <ul className="max-h-80 space-y-1 overflow-y-auto">
              {groups.map(group => (
                <li key={group.id} className="flex items-center justify-between gap-3 rounded-lg border border-border px-3 py-2">
                  <div className="min-w-0">
                    <p className="truncate text-[12.5px] font-medium">{group.name}</p>
                    <p className="text-[11px] text-muted-foreground">{group.configCount} 个配置</p>
                  </div>
                  <div className="flex shrink-0 gap-0.5">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label="重命名分组"
                      title="重命名"
                      disabled={groupBusy}
                      onClick={() => void renameGroup(group)}
                    >
                      <Pencil />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="text-muted-foreground hover:text-destructive"
                      aria-label="删除分组"
                      title="删除"
                      disabled={groupBusy}
                      onClick={() => deleteGroup(group)}
                    >
                      <Trash2 />
                    </Button>
                  </div>
                </li>
              ))}
            </ul>
          )}

          <div className="flex justify-end">
            <Button variant="outline" onClick={() => setGroupManageOpen(false)}>
              关闭
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      <Dialog open={batchCreateOpen} onOpenChange={setBatchCreateOpen}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[640px]">
          <DialogHeader>
            <DialogTitle>批量创建实例任务</DialogTitle>
            <DialogDescription>
              为选中的 {selected.length} 个配置各创建一个定时抢占任务，可先套用预设。
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4">
            {presets.length > 0 ? (
              <Field>
                <FieldLabel htmlFor="batch-preset">选择预设</FieldLabel>
                <Select value={selectedPresetId} onValueChange={applyPreset}>
                  <SelectTrigger id="batch-preset" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {presetOptions.map(item => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FieldDescription>套用预设会自动填入规格、磁盘、系统与密钥。</FieldDescription>
              </Field>
            ) : null}

            <div className="grid grid-cols-2 gap-3">
              <Field>
                <FieldLabel htmlFor="batch-ocpus">CPU 核心数</FieldLabel>
                <Input
                  id="batch-ocpus"
                  type="number"
                  step={0.1}
                  min={0.1}
                  value={String(instanceForm.ocpus)}
                  onChange={event =>
                    setInstanceForm(prev => ({ ...prev, ocpus: Number(event.target.value) || 0 }))
                  }
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="batch-memory">内存 (GB)</FieldLabel>
                <Input
                  id="batch-memory"
                  type="number"
                  step={0.1}
                  min={0.1}
                  value={String(instanceForm.memory)}
                  onChange={event =>
                    setInstanceForm(prev => ({ ...prev, memory: Number(event.target.value) || 0 }))
                  }
                />
              </Field>
            </div>

            <div className="grid grid-cols-3 gap-3">
              <Field>
                <FieldLabel htmlFor="batch-disk">磁盘 (GB)</FieldLabel>
                <Input
                  id="batch-disk"
                  type="number"
                  min={50}
                  value={String(instanceForm.disk)}
                  onChange={event => setInstanceForm(prev => ({ ...prev, disk: Number(event.target.value) || 0 }))}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="batch-vpu">VPU / GB</FieldLabel>
                <Select
                  value={String(instanceForm.bootVolumeVpu)}
                  onValueChange={value => setInstanceForm(prev => ({ ...prev, bootVolumeVpu: Number(value) }))}
                >
                  <SelectTrigger id="batch-vpu" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {VPU_OPTIONS.map(vpu => (
                      <SelectItem key={vpu} value={String(vpu)}>
                        {vpu}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel htmlFor="batch-arch">架构</FieldLabel>
                <Select
                  value={instanceForm.architecture}
                  onValueChange={architecture => setInstanceForm(prev => ({ ...prev, architecture, shape: '' }))}
                >
                  <SelectTrigger id="batch-arch" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="ARM">ARM</SelectItem>
                    <SelectItem value="AMD">AMD</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
            </div>

            <div className="rounded-lg border border-border bg-muted/40 px-3 py-2 text-[11.5px] text-muted-foreground">
              规格 <span className="font-mono text-foreground">{instanceForm.shape || '按架构自动选择'}</span>
              <span className="mx-1.5">·</span>
              镜像{' '}
              <span className="font-mono text-foreground">
                {instanceForm.imageId ? '已由预设指定' : '后端按系统选择最新镜像'}
              </span>
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="batch-os">操作系统</FieldLabel>
                <Select
                  value={instanceForm.operationSystem}
                  onValueChange={operationSystem => setInstanceForm(prev => ({ ...prev, operationSystem }))}
                >
                  <SelectTrigger id="batch-os" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {OS_OPTIONS.map(os => (
                      <SelectItem key={os} value={os}>
                        {os}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel htmlFor="batch-ssh">SSH 公钥</FieldLabel>
                <Select
                  value={instanceForm.sshKeyId || NONE}
                  onValueChange={value =>
                    setInstanceForm(prev => ({ ...prev, sshKeyId: value === NONE ? '' : value }))
                  }
                >
                  <SelectTrigger id="batch-ssh" className="w-full">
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
                <FieldDescription>必填，密钥可在密钥管理中导入。</FieldDescription>
              </Field>
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="batch-interval">执行间隔（秒）</FieldLabel>
                <Input
                  id="batch-interval"
                  type="number"
                  min={10}
                  value={String(instanceForm.interval)}
                  onChange={event => setInstanceForm(prev => ({ ...prev, interval: Number(event.target.value) || 0 }))}
                />
              </Field>
              <label className="flex items-start gap-2.5 rounded-lg border border-border px-3 py-2.5">
                <Checkbox
                  checked={instanceForm.enableIpv6}
                  className="mt-0.5"
                  onCheckedChange={checked => setInstanceForm(prev => ({ ...prev, enableIpv6: checked === true }))}
                />
                <span className="min-w-0">
                  <span className="block text-[12.5px] font-medium">启用 IPv6</span>
                  <span className="block text-[11px] text-muted-foreground">创建成功后自动分配公网 IPv6</span>
                </span>
              </label>
            </div>
          </div>

          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={() => setBatchCreateOpen(false)} disabled={submittingInstance}>
              取消
            </Button>
            <Button disabled={submittingInstance} onClick={() => void submitBatchInstanceTask()}>
              {submittingInstance ? '创建中' : `为 ${selected.length} 个配置创建`}
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={confirm !== null}
        onOpenChange={open => {
          if (!open) setConfirm(null)
        }}
        title={confirm?.title ?? ''}
        description={confirm?.description}
        confirmLabel={confirm?.confirmLabel}
        destructive
        onConfirm={() => confirm?.onConfirm()}
      />

      <CreateInstanceModal
        open={createInstanceOpen}
        onOpenChange={setCreateInstanceOpen}
        userId={instanceConfig?.id || ''}
        ociRegion={instanceConfig?.ociRegion || ''}
        username={instanceConfig?.username}
      />

      <ConfigDetailsDrawer config={detailsConfig} open={detailsOpen} onOpenChange={setDetailsOpen} />
    </div>
  )
}
