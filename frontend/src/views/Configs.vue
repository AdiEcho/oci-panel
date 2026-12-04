<script setup lang="ts">
import { ref, watch, onMounted } from 'vue'
import { useMotion } from '@vueuse/motion'
import { RouterLink } from 'vue-router'
import {
  Plus,
  Search,
  Trash2,
  Edit,
  Eye,
  ChevronLeft,
  ChevronRight,
  Loader2,
  Upload,
  X,
  Check,
  MoreHorizontal,
  Network,
  Folder,
  FolderPlus
} from '@lucide/vue'
import {
  ociApi,
  taskApi,
  presetApi,
  keyApi,
  proxyApi,
  type KeyItem,
  type Preset,
  type ProxyItem,
  type ConfigGroupItem
} from '@/api'
import { toast } from '@/composables/useToast'
import { useSelection } from '@/composables/useSelection'
import { usePagination } from '@/composables/usePagination'
import { formatFileSize, debounce } from '@/lib/utils'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Badge } from '@/components/ui/badge'
import { Checkbox } from '@/components/ui/checkbox'
import { Select } from '@/components/ui/select'
import { Table, TableHeader, TableBody, TableRow, TableHead, TableCell } from '@/components/ui/table'
import { Dialog, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from '@/components/ui/dialog'
import { Dropdown, DropdownItem } from '@/components/ui/dropdown'
import type { Config } from '@/views/configs/types'
import ConfigDetailsDrawer from './configs/components/ConfigDetailsDrawer.vue'
import CreateInstanceModal from './configs/components/CreateInstanceModal.vue'

// 配置列表状态
const configs = ref<Config[]>([])
const loading = ref(false)
const searchText = ref('')
const groups = ref<ConfigGroupItem[]>([])
// 'all' = 全部分组，'ungrouped' = 未分组，其余为分组 ID
const groupFilter = ref('all')
const { currentPage, pageSize, totalPages, applyResult } = usePagination()
const {
  selectedIds: selectedConfigIds,
  isAllSelected,
  isIndeterminate,
  toggle: toggleSelectConfig,
  toggleAll: toggleSelectAll,
  clear: clearSelection
} = useSelection(configs, c => c.id)

// 弹窗状态
const showAddModal = ref(false)
const showCreateInstanceModal = ref(false)
const showBatchCreateModal = ref(false)
const showBatchProxyModal = ref(false)
const detailsOpen = ref(false)
const editingConfig = ref<Config | null>(null)
const selectedConfigForInstance = ref<Config | null>(null)
const selectedConfigForDetails = ref<Config | null>(null)

// 分组弹窗状态
const showGroupModal = ref(false)
const newGroupName = ref('')
const groupBusy = ref(false)
const showBatchGroupModal = ref(false)
const batchGroupId = ref('')

// 加载状态
const submitting = ref(false)
const submittingInstance = ref(false)

// 文件上传
const isDragging = ref(false)
const uploadedFile = ref<File | null>(null)
const fileInput = ref<HTMLInputElement>()

// 表单
const form = ref({ username: '', configContent: '', proxyId: '', groupId: '' })
const instanceForm = ref({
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
})
const sshKeys = ref<KeyItem[]>([])
const presets = ref<Preset[]>([])
const selectedPresetId = ref('')
const proxies = ref<ProxyItem[]>([])
const batchProxyId = ref('')
const bindingProxy = ref(false)

// 工具函数
const parseConfigContent = (content: string) => {
  const config: Record<string, string> = {}
  content.split('\n').forEach(line => {
    const [key, value] = line.split('=').map(s => s.trim())
    if (key && value) config[key.toLowerCase()] = value
  })
  return {
    ociTenantId: config['tenancy'] || '',
    ociUserId: config['user'] || '',
    ociFingerprint: config['fingerprint'] || '',
    ociRegion: config['region'] || ''
  }
}

// API 操作
const loadConfigs = async (page = 1) => {
  loading.value = true
  try {
    const req: { page: number; pageSize: number; username?: string; groupId?: string } = {
      page,
      pageSize,
      username: searchText.value
    }
    // groupId 缺省表示全部；空字符串表示未分组。
    if (groupFilter.value === 'ungrouped') {
      req.groupId = ''
    } else if (groupFilter.value !== 'all') {
      req.groupId = groupFilter.value
    }
    const response = await ociApi.userPage(req)
    configs.value = response.data.list || []
    applyResult(response.data)
  } catch (error: any) {
    toast.error(error.message || '加载失败')
  } finally {
    loading.value = false
  }
}

const loadSSHKeys = async () => {
  try {
    const response = await keyApi.standalone()
    sshKeys.value = response.data || []
  } catch {
    sshKeys.value = []
  }
}

const loadProxies = async () => {
  try {
    const response = await proxyApi.list()
    proxies.value = response.data || []
  } catch {
    proxies.value = []
  }
}

const loadPresets = async () => {
  try {
    const response = await presetApi.list()
    presets.value = response.data || []
  } catch {
    presets.value = []
  }
}

const loadGroups = async () => {
  try {
    const response = await ociApi.groupList()
    groups.value = response.data || []
    // 当前筛选的分组已被删除时回到全部，避免列表锁死在空结果上。
    if (
      groupFilter.value !== 'all' &&
      groupFilter.value !== 'ungrouped' &&
      !groups.value.some(g => g.id === groupFilter.value)
    ) {
      groupFilter.value = 'all'
    }
  } catch {
    groups.value = []
  }
}

watch(groupFilter, () => {
  clearSelection()
  loadConfigs(1)
})

const applyPreset = (presetId: string) => {
  if (!presetId) return
  const preset = presets.value.find(p => p.id === presetId)
  if (preset) {
    instanceForm.value.ocpus = preset.ocpus
    instanceForm.value.memory = preset.memory
    instanceForm.value.disk = preset.disk
    instanceForm.value.bootVolumeVpu = preset.bootVolumeVpu
    instanceForm.value.architecture = preset.architecture
    instanceForm.value.shape =
      preset.shape || (preset.architecture === 'AMD' ? 'VM.Standard.E2.1.Micro' : 'VM.Standard.A1.Flex')
    instanceForm.value.operationSystem = preset.operationSystem
    if (preset.sshKeyId) {
      instanceForm.value.sshKeyId = preset.sshKeyId
    }
    if (preset.imageId) {
      instanceForm.value.imageId = preset.imageId
    }
    toast.success(`已应用预设: ${preset.name}`)
  }
}

// 配置操作
const handleSearch = debounce(() => {
  clearSelection()
  loadConfigs(1)
}, 300)
const openAddModal = async () => {
  await Promise.all([loadProxies(), loadGroups()])
  showAddModal.value = true
}
const closeModal = () => {
  showAddModal.value = false
  editingConfig.value = null
  form.value = { username: '', configContent: '', proxyId: '', groupId: '' }
  uploadedFile.value = null
}
const handleFileDrop = (e: DragEvent) => {
  isDragging.value = false
  if (e.dataTransfer?.files?.length) uploadedFile.value = e.dataTransfer.files[0]
}
const handleFileSelect = (e: Event) => {
  const target = e.target as HTMLInputElement
  if (target.files?.length) uploadedFile.value = target.files[0]
}
const clearFile = () => {
  uploadedFile.value = null
  if (fileInput.value) fileInput.value.value = ''
}

const submitForm = async () => {
  if (!uploadedFile.value && !editingConfig.value) {
    toast.error('请选择密钥文件')
    return
  }
  submitting.value = true
  try {
    let keyPath = ''
    if (uploadedFile.value) {
      const formData = new FormData()
      formData.append('file', uploadedFile.value)
      const uploadResponse = await ociApi.uploadKey(formData)
      keyPath = uploadResponse.data
    }
    const parsedConfig = parseConfigContent(form.value.configContent)
    if (editingConfig.value) {
      await ociApi.updateCfgName({
        id: editingConfig.value.id,
        username: form.value.username,
        ociKeyPath: uploadedFile.value ? keyPath : undefined,
        proxyId: form.value.proxyId,
        groupId: form.value.groupId
      })
      toast.success('配置已更新')
    } else {
      await ociApi.addCfg({
        username: form.value.username,
        tenantName: form.value.username,
        ...parsedConfig,
        ociKeyPath: keyPath,
        proxyId: form.value.proxyId || undefined,
        groupId: form.value.groupId
      })
      toast.success('配置已添加')
    }
    closeModal()
    await loadConfigs(currentPage.value)
  } catch (error: any) {
    toast.error(error.message || '操作失败')
  } finally {
    submitting.value = false
  }
}

const editConfig = async (config: Config) => {
  editingConfig.value = config
  form.value = {
    username: config.username,
    configContent: `user=${config.ociUserId || ''}\nfingerprint=${config.ociFingerprint || ''}\ntenancy=${config.ociTenantId || ''}\nregion=${config.ociRegion || ''}`,
    proxyId: config.proxyId || '',
    groupId: config.groupId || ''
  }
  await Promise.all([loadProxies(), loadGroups()])
  showAddModal.value = true
}

const deleteConfig = async (id: string) => {
  if (!confirm('确定要删除此配置吗？')) return
  try {
    const res = await ociApi.removeCfg([id])
    toast.success(res.message || '配置已删除')
    await loadConfigs(currentPage.value)
  } catch (error: any) {
    toast.error(error.message || '删除失败')
  }
}

const batchDeleteConfigs = async () => {
  if (!confirm(`确定要删除选中的 ${selectedConfigIds.value.length} 个配置吗？`)) return
  try {
    const res = await ociApi.removeCfg(selectedConfigIds.value)
    toast.success(res.message || `成功删除 ${selectedConfigIds.value.length} 个配置`)
    clearSelection()
    await loadConfigs(currentPage.value)
  } catch (error: any) {
    toast.error(error.message || '批量删除失败')
  }
}

// 批量设置代理
const openBatchProxy = async () => {
  batchProxyId.value = ''
  await loadProxies()
  showBatchProxyModal.value = true
}
const closeBatchProxyModal = () => {
  showBatchProxyModal.value = false
  batchProxyId.value = ''
}
const submitBatchProxy = async () => {
  bindingProxy.value = true
  try {
    const response = await proxyApi.batchBind([...selectedConfigIds.value], batchProxyId.value)
    toast.success(`已更新 ${response.data.updated} 个配置的代理`)
    closeBatchProxyModal()
    clearSelection()
    await loadConfigs(currentPage.value)
  } catch (error: any) {
    toast.error(error.message || '设置代理失败')
  } finally {
    bindingProxy.value = false
  }
}

// 分组管理
const openGroupModal = async () => {
  newGroupName.value = ''
  await loadGroups()
  showGroupModal.value = true
}
const createGroup = async () => {
  const name = newGroupName.value.trim()
  if (!name) return
  groupBusy.value = true
  try {
    await ociApi.groupCreate(name)
    newGroupName.value = ''
    toast.success('分组已创建')
    await loadGroups()
  } catch (error: any) {
    toast.error(error.message || '创建分组失败')
  } finally {
    groupBusy.value = false
  }
}
const renameGroup = async (group: ConfigGroupItem) => {
  const name = window.prompt('重命名分组', group.name)
  if (name === null) return
  const trimmed = name.trim()
  if (!trimmed || trimmed === group.name) return
  groupBusy.value = true
  try {
    await ociApi.groupUpdate({ id: group.id, name: trimmed })
    toast.success('分组已更新')
    await loadGroups()
    await loadConfigs(currentPage.value)
  } catch (error: any) {
    toast.error(error.message || '更新分组失败')
  } finally {
    groupBusy.value = false
  }
}
const deleteGroup = async (group: ConfigGroupItem) => {
  if (!confirm(`确定删除分组「${group.name}」吗？组内配置将移至未分组`)) return
  groupBusy.value = true
  try {
    const res = await ociApi.groupDelete(group.id)
    toast.success(res.message || '分组已删除')
    await loadGroups()
    await loadConfigs(1)
  } catch (error: any) {
    toast.error(error.message || '删除分组失败')
  } finally {
    groupBusy.value = false
  }
}

// 批量设置分组
const openBatchGroup = async () => {
  batchGroupId.value = ''
  await loadGroups()
  showBatchGroupModal.value = true
}
const closeBatchGroupModal = () => {
  showBatchGroupModal.value = false
  batchGroupId.value = ''
}
const submitBatchGroup = async () => {
  groupBusy.value = true
  try {
    const response = await ociApi.groupBind([...selectedConfigIds.value], batchGroupId.value)
    toast.success(`已更新 ${response.data.updated} 个配置的分组`)
    closeBatchGroupModal()
    clearSelection()
    await loadGroups()
    await loadConfigs(currentPage.value)
  } catch (error: any) {
    toast.error(error.message || '设置分组失败')
  } finally {
    groupBusy.value = false
  }
}

// 创建实例（表单与提交由 CreateInstanceModal 承载，配置列表与详情共用）
const createInstance = (config: Config) => {
  selectedConfigForInstance.value = config
  showCreateInstanceModal.value = true
}

// 批量创建实例
const batchCreateInstance = async () => {
  if (selectedConfigIds.value.length === 0) {
    toast.warning('请先选择配置')
    return
  }
  selectedPresetId.value = ''
  // 每次打开重置预设相关字段，避免上一次预设的 VPU / 镜像残留导致批量任务静默沿用旧值
  instanceForm.value.shape = ''
  instanceForm.value.bootVolumeVpu = 10
  instanceForm.value.imageId = ''
  await Promise.all([loadSSHKeys(), loadPresets()])
  showBatchCreateModal.value = true
}
const closeBatchCreateModal = () => {
  showBatchCreateModal.value = false
}

const submitBatchInstanceTask = async () => {
  if (!instanceForm.value.sshKeyId) {
    toast.warning('请选择SSH公钥')
    return
  }
  submittingInstance.value = true
  try {
    const ids = [...selectedConfigIds.value]
    // 并发创建（替代逐个 await 的串行），并逐项汇总成功/失败结果
    const results = await Promise.allSettled(
      ids.map(configId => {
        const config = configs.value.find(c => c.id === configId)
        return taskApi.create({
          userId: configId,
          ociRegion: config?.ociRegion || instanceForm.value.ociRegion,
          ocpus: instanceForm.value.ocpus,
          memory: instanceForm.value.memory,
          disk: instanceForm.value.disk,
          bootVolumeVpu: instanceForm.value.bootVolumeVpu,
          architecture: instanceForm.value.architecture,
          shape: instanceForm.value.shape || undefined,
          operationSystem: instanceForm.value.operationSystem,
          imageId: instanceForm.value.imageId || undefined,
          sshKeyId: instanceForm.value.sshKeyId,
          interval: instanceForm.value.interval || 60,
          enableIpv6: instanceForm.value.enableIpv6
        })
      })
    )
    const succeeded = results.filter(r => r.status === 'fulfilled').length
    const failedIds = ids.filter((_, i) => results[i].status === 'rejected')
    if (failedIds.length === 0) {
      toast.success(`已为 ${succeeded} 个配置创建定时任务`)
    } else {
      const failedNames = failedIds.map(id => configs.value.find(c => c.id === id)?.username || `#${id}`)
      toast.warning(`成功 ${succeeded} 个，失败 ${failedIds.length} 个：${failedNames.join('、')}`)
    }
    closeBatchCreateModal()
    clearSelection()
  } catch (error: any) {
    toast.error(error.message || '批量创建失败')
  } finally {
    submittingInstance.value = false
  }
}

// 配置详情（打开抽屉，详情逻辑由 ConfigDetailsDrawer 承载）
const viewConfigDetails = (config: Config) => {
  selectedConfigForDetails.value = config
  detailsOpen.value = true
}

onMounted(() => {
  loadConfigs()
  loadGroups()
})

const headerRef = ref<HTMLElement>()
useMotion(headerRef, { initial: { opacity: 0, y: -20 }, enter: { opacity: 1, y: 0 } })
</script>

<template>
  <div class="space-y-6">
    <!-- Header -->
    <div ref="headerRef" class="flex flex-col sm:flex-row justify-between items-start sm:items-center gap-4">
      <div class="flex items-center gap-4">
        <h1 class="text-3xl font-display font-bold">配置管理</h1>
        <Badge v-if="selectedConfigIds.length > 0" variant="secondary">已选择 {{ selectedConfigIds.length }} 项</Badge>
      </div>
      <div class="flex gap-2">
        <Button v-if="selectedConfigIds.length > 0" variant="outline" @click="openBatchGroup">
          <FolderPlus class="w-4 h-4" />
          设置分组
        </Button>
        <Button v-if="selectedConfigIds.length > 0" variant="outline" @click="openBatchProxy">
          <Network class="w-4 h-4" />
          批量设置代理
        </Button>
        <Button v-if="selectedConfigIds.length > 0" variant="success" @click="batchCreateInstance">
          <Plus class="w-4 h-4" />
          批量创建实例
        </Button>
        <Button v-if="selectedConfigIds.length > 0" variant="destructive" @click="batchDeleteConfigs">
          <Trash2 class="w-4 h-4" />
          批量删除
        </Button>
        <Button @click="openAddModal">
          <Plus class="w-4 h-4" />
          添加配置
        </Button>
      </div>
    </div>

    <!-- Main Card -->
    <Card
      v-motion
      :initial="{ opacity: 0, y: 20 }"
      :enter="{ opacity: 1, y: 0, transition: { delay: 100 } }"
      class="border-border/50"
    >
      <CardHeader class="border-b border-border/50 pb-4">
        <div class="flex flex-col sm:flex-row sm:items-center gap-3">
          <div class="relative flex-1 max-w-md">
            <Search class="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
            <Input v-model="searchText" placeholder="搜索配置名..." class="pl-10" @input="handleSearch" />
          </div>
          <Select v-model="groupFilter" class="w-full sm:w-48">
            <option value="all">全部分组</option>
            <option value="ungrouped">未分组</option>
            <option v-for="group in groups" :key="group.id" :value="group.id">
              {{ group.name }}（{{ group.configCount }}）
            </option>
          </Select>
          <Button variant="outline" @click="openGroupModal">
            <Folder class="w-4 h-4" />
            分组管理
          </Button>
        </div>
      </CardHeader>
      <CardContent class="p-0">
        <Table>
          <TableHeader>
            <TableRow class="hover:bg-transparent">
              <TableHead class="w-12">
                <Checkbox
                  :model-value="isAllSelected"
                  :indeterminate="isIndeterminate"
                  @update:model-value="toggleSelectAll"
                />
              </TableHead>
              <TableHead>配置名</TableHead>
              <TableHead>租户名称</TableHead>
              <TableHead>分组</TableHead>
              <TableHead class="hidden lg:table-cell">创建时间</TableHead>
              <TableHead>区域</TableHead>
              <TableHead>代理</TableHead>
              <TableHead>实例</TableHead>
              <TableHead class="text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="loading">
              <TableCell colspan="9" class="h-32 text-center">
                <Loader2 class="w-8 h-8 mx-auto animate-spin text-primary" />
              </TableCell>
            </TableRow>
            <TableRow v-else-if="!configs.length">
              <TableCell colspan="9" class="h-32 text-center text-muted-foreground">暂无配置</TableCell>
            </TableRow>
            <TableRow
              v-for="(config, index) in configs"
              v-else
              :key="config.id"
              v-motion
              :initial="{ opacity: 0, x: -20 }"
              :enter="{ opacity: 1, x: 0, transition: { delay: Math.min(50 * index, 300) } }"
            >
              <TableCell>
                <Checkbox
                  :model-value="selectedConfigIds.includes(config.id)"
                  @update:model-value="toggleSelectConfig(config.id)"
                />
              </TableCell>
              <TableCell class="font-medium">{{ config.username }}</TableCell>
              <TableCell class="text-muted-foreground">{{ config.tenantName || '-' }}</TableCell>
              <TableCell>
                <Badge v-if="config.groupName" variant="secondary">{{ config.groupName }}</Badge>
                <span v-else class="text-sm text-muted-foreground">未分组</span>
              </TableCell>
              <TableCell class="text-sm text-muted-foreground hidden lg:table-cell">
                {{ config.tenantCreateTime || '-' }}
              </TableCell>
              <TableCell>
                <Badge variant="info">{{ config.ociRegion }}</Badge>
              </TableCell>
              <TableCell>
                <Badge v-if="config.proxyName" variant="success">{{ config.proxyName }}</Badge>
                <span v-else class="text-sm text-muted-foreground">直连</span>
              </TableCell>
              <TableCell>
                <span>{{ config.instanceCount || 0 }}</span>
                <span v-if="config.runningInstances" class="text-success text-xs ml-1">
                  ({{ config.runningInstances }}运行)
                </span>
              </TableCell>
              <TableCell class="text-right">
                <div class="flex justify-end items-center gap-1">
                  <Button size="sm" variant="success" @click="createInstance(config)">
                    <Plus class="w-3.5 h-3.5" />
                    <span class="hidden sm:inline ml-1">创建实例</span>
                  </Button>
                  <Button size="sm" variant="outline" @click="viewConfigDetails(config)">
                    <Eye class="w-3.5 h-3.5" />
                    <span class="hidden sm:inline ml-1">详情</span>
                  </Button>
                  <Dropdown align="right">
                    <template #trigger>
                      <Button size="sm" variant="ghost"><MoreHorizontal class="w-4 h-4" /></Button>
                    </template>
                    <DropdownItem @click="editConfig(config)">
                      <Edit class="w-4 h-4" />
                      编辑配置
                    </DropdownItem>
                    <DropdownItem destructive @click="deleteConfig(config.id)">
                      <Trash2 class="w-4 h-4" />
                      删除配置
                    </DropdownItem>
                  </Dropdown>
                </div>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <div v-if="totalPages > 1" class="flex items-center justify-center gap-2 p-4 border-t border-border/50">
          <Button variant="outline" size="sm" :disabled="currentPage === 1" @click="loadConfigs(currentPage - 1)">
            <ChevronLeft class="w-4 h-4" />
            上一页
          </Button>
          <span class="px-4 text-sm text-muted-foreground">第 {{ currentPage }} / {{ totalPages }} 页</span>
          <Button
            variant="outline"
            size="sm"
            :disabled="currentPage === totalPages"
            @click="loadConfigs(currentPage + 1)"
          >
            下一页
            <ChevronRight class="w-4 h-4" />
          </Button>
        </div>
      </CardContent>
    </Card>

    <!-- Add/Edit Config Modal -->
    <Dialog v-model:open="showAddModal">
      <DialogHeader class="mb-4">
        <DialogTitle>{{ editingConfig ? '编辑配置' : '添加OCI配置' }}</DialogTitle>
        <DialogDescription>{{ editingConfig ? '修改现有配置信息' : '添加新的Oracle Cloud配置' }}</DialogDescription>
      </DialogHeader>
      <form class="space-y-4" @submit.prevent="submitForm">
        <div>
          <label class="block text-sm font-medium mb-2">配置名称</label>
          <Input v-model="form.username" placeholder="例: 我的OCI配置" required />
        </div>
        <div>
          <label class="block text-sm font-medium mb-2">分组</label>
          <Select v-model="form.groupId">
            <option value="">未分组</option>
            <option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }}</option>
          </Select>
        </div>
        <div>
          <label class="block text-sm font-medium mb-2">代理</label>
          <Select v-model="form.proxyId">
            <option value="">直连（不使用代理）</option>
            <option v-for="proxy in proxies" :key="proxy.id" :value="proxy.id" :disabled="!proxy.enabled">
              {{ proxy.name }}（{{ proxy.protocol.toUpperCase() }} {{ proxy.host }}:{{ proxy.port }}）{{
                proxy.enabled ? '' : ' [已禁用]'
              }}
            </option>
          </Select>
          <p class="text-xs text-muted-foreground mt-1">
            在
            <RouterLink to="/proxies" class="text-primary hover:underline">代理管理</RouterLink>
            中维护代理；直连时使用服务器出口 IP
          </p>
        </div>
        <div>
          <label class="block text-sm font-medium mb-2">配置内容</label>
          <Textarea
            v-model="form.configContent"
            :rows="6"
            class="font-mono text-sm"
            placeholder="user=ocid1.user.oc1..xxx&#10;fingerprint=xx:xx:xx&#10;tenancy=ocid1.tenancy.oc1..xxx&#10;region=ap-singapore-1"
            required
          />
          <p class="text-xs text-muted-foreground mt-2">格式：user、fingerprint、tenancy、region（每行一个）</p>
        </div>
        <div>
          <label class="block text-sm font-medium mb-2">密钥文件</label>
          <div
            :class="[
              'border-2 border-dashed rounded-lg p-6 transition-colors cursor-pointer text-center',
              isDragging ? 'border-primary bg-primary/5' : 'border-border hover:border-primary/50'
            ]"
            @drop.prevent="handleFileDrop"
            @dragover.prevent="isDragging = true"
            @dragleave.prevent="isDragging = false"
            @click="fileInput?.click()"
          >
            <input ref="fileInput" type="file" accept=".pem,.key" class="hidden" @change="handleFileSelect" />
            <div v-if="!uploadedFile">
              <Upload class="mx-auto h-10 w-10 text-muted-foreground mb-2" />
              <p class="text-sm text-muted-foreground">点击或拖拽文件</p>
              <p class="text-xs text-muted-foreground mt-1">支持 .pem 或 .key</p>
            </div>
            <div v-else class="flex items-center justify-between">
              <div class="flex items-center gap-3">
                <div class="w-10 h-10 rounded-lg bg-success/10 flex items-center justify-center">
                  <Check class="w-5 h-5 text-success" />
                </div>
                <div class="text-left">
                  <p class="text-sm font-medium">{{ uploadedFile.name }}</p>
                  <p class="text-xs text-muted-foreground">{{ formatFileSize(uploadedFile.size) }}</p>
                </div>
              </div>
              <Button type="button" variant="ghost" size="icon" @click.stop="clearFile"><X class="w-4 h-4" /></Button>
            </div>
          </div>
        </div>
        <DialogFooter class="mt-6">
          <Button type="button" variant="outline" @click="closeModal">取消</Button>
          <Button type="submit" :disabled="submitting">
            <Loader2 v-if="submitting" class="w-4 h-4 animate-spin" />
            {{ submitting ? '提交中...' : '提交' }}
          </Button>
        </DialogFooter>
      </form>
    </Dialog>

    <!-- Batch Proxy Modal -->
    <Dialog v-model:open="showBatchProxyModal">
      <DialogHeader class="mb-4">
        <DialogTitle>批量设置代理</DialogTitle>
        <DialogDescription>为选中的 {{ selectedConfigIds.length }} 个配置统一指定代理</DialogDescription>
      </DialogHeader>
      <form class="space-y-4" @submit.prevent="submitBatchProxy">
        <div>
          <label class="block text-sm font-medium mb-2">代理</label>
          <Select v-model="batchProxyId">
            <option value="">直连（不使用代理）</option>
            <option v-for="proxy in proxies" :key="proxy.id" :value="proxy.id" :disabled="!proxy.enabled">
              {{ proxy.name }}（{{ proxy.protocol.toUpperCase() }} {{ proxy.host }}:{{ proxy.port }}）{{
                proxy.enabled ? '' : ' [已禁用]'
              }}
            </option>
          </Select>
          <p class="text-xs text-muted-foreground mt-1">已绑定其他代理的配置将被覆盖；留空则改为直连</p>
        </div>
        <DialogFooter class="mt-6">
          <Button type="button" variant="outline" @click="closeBatchProxyModal">取消</Button>
          <Button type="submit" :disabled="bindingProxy">
            <Loader2 v-if="bindingProxy" class="w-4 h-4 animate-spin" />
            {{ bindingProxy ? '设置中...' : '确定' }}
          </Button>
        </DialogFooter>
      </form>
    </Dialog>

    <!-- Batch Group Modal -->
    <Dialog v-model:open="showBatchGroupModal">
      <DialogHeader class="mb-4">
        <DialogTitle>批量设置分组</DialogTitle>
        <DialogDescription>为选中的 {{ selectedConfigIds.length }} 个配置统一指定分组</DialogDescription>
      </DialogHeader>
      <form class="space-y-4" @submit.prevent="submitBatchGroup">
        <div>
          <label class="block text-sm font-medium mb-2">分组</label>
          <Select v-model="batchGroupId">
            <option value="">未分组</option>
            <option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }}</option>
          </Select>
          <p class="text-xs text-muted-foreground mt-1">已属于其他分组的配置将被移入所选分组</p>
        </div>
        <DialogFooter class="mt-6">
          <Button type="button" variant="outline" @click="closeBatchGroupModal">取消</Button>
          <Button type="submit" :disabled="groupBusy">
            <Loader2 v-if="groupBusy" class="w-4 h-4 animate-spin" />
            {{ groupBusy ? '设置中...' : '确定' }}
          </Button>
        </DialogFooter>
      </form>
    </Dialog>

    <!-- Group Manage Modal -->
    <Dialog v-model:open="showGroupModal">
      <DialogHeader class="mb-4">
        <DialogTitle>分组管理</DialogTitle>
        <DialogDescription>创建分组后可在列表中筛选；删除分组不会删除配置</DialogDescription>
      </DialogHeader>
      <div class="space-y-4">
        <form class="flex gap-2" @submit.prevent="createGroup">
          <Input v-model="newGroupName" placeholder="新分组名称..." maxlength="40" />
          <Button type="submit" :disabled="groupBusy || !newGroupName.trim()">新建</Button>
        </form>
        <div v-if="!groups.length" class="py-6 text-center text-sm text-muted-foreground">暂无分组</div>
        <div v-else class="space-y-2 max-h-80 overflow-y-auto">
          <div
            v-for="group in groups"
            :key="group.id"
            class="flex items-center justify-between rounded-md border border-border/60 px-3 py-2"
          >
            <div>
              <p class="text-sm font-medium">{{ group.name }}</p>
              <p class="text-xs text-muted-foreground">{{ group.configCount }} 个配置</p>
            </div>
            <div class="flex gap-1">
              <Button size="sm" variant="ghost" :disabled="groupBusy" @click="renameGroup(group)">
                <Edit class="w-4 h-4" />
              </Button>
              <Button size="sm" variant="ghost" :disabled="groupBusy" @click="deleteGroup(group)">
                <Trash2 class="w-4 h-4 text-destructive" />
              </Button>
            </div>
          </div>
        </div>
      </div>
      <DialogFooter class="mt-6">
        <Button variant="outline" @click="showGroupModal = false">关闭</Button>
      </DialogFooter>
    </Dialog>

    <!-- Create Instance Modal（配置列表与配置详情实例列表共用） -->
    <CreateInstanceModal
      v-model:open="showCreateInstanceModal"
      :user-id="selectedConfigForInstance?.id || ''"
      :oci-region="selectedConfigForInstance?.ociRegion || ''"
      :username="selectedConfigForInstance?.username"
    />

    <!-- Batch Create Instance Modal -->
    <Dialog v-model:open="showBatchCreateModal">
      <DialogHeader class="mb-4">
        <DialogTitle>批量创建实例任务</DialogTitle>
        <DialogDescription>
          将为
          <span class="text-primary font-medium">{{ selectedConfigIds.length }}</span>
          个配置批量创建实例
        </DialogDescription>
      </DialogHeader>
      <form class="space-y-4" @submit.prevent="submitBatchInstanceTask">
        <div v-if="presets.length > 0">
          <label class="block text-sm font-medium mb-2">选择预设</label>
          <select
            v-model="selectedPresetId"
            class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
            @change="applyPreset(selectedPresetId)"
          >
            <option value="">手动填写配置</option>
            <option v-for="preset in presets" :key="preset.id" :value="preset.id">
              {{ preset.name }} ({{ preset.ocpus }}核 {{ preset.memory }}GB {{ preset.architecture }})
            </option>
          </select>
        </div>
        <div class="grid grid-cols-2 gap-4">
          <div>
            <label class="block text-sm font-medium mb-2">CPU核心数</label>
            <Input v-model.number="instanceForm.ocpus" type="number" step="0.1" min="0.1" required />
          </div>
          <div>
            <label class="block text-sm font-medium mb-2">内存(GB)</label>
            <Input v-model.number="instanceForm.memory" type="number" step="0.1" min="0.1" required />
          </div>
        </div>
        <div class="grid grid-cols-3 gap-4">
          <div>
            <label class="block text-sm font-medium mb-2">磁盘(GB)</label>
            <Input v-model.number="instanceForm.disk" type="number" min="50" required />
          </div>
          <div>
            <label class="block text-sm font-medium mb-2">VPU/GB</label>
            <select
              v-model.number="instanceForm.bootVolumeVpu"
              class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
            >
              <option v-for="vpu in [10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120]" :key="vpu" :value="vpu">
                {{ vpu }}
              </option>
            </select>
          </div>
          <div>
            <label class="block text-sm font-medium mb-2">架构</label>
            <select
              v-model="instanceForm.architecture"
              class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
              @change="instanceForm.shape = ''"
            >
              <option value="ARM">ARM</option>
              <option value="AMD">AMD</option>
            </select>
          </div>
        </div>
        <p v-if="instanceForm.shape" class="text-xs text-muted-foreground">
          规格:
          <span class="font-mono">{{ instanceForm.shape }}</span>
        </p>
        <p class="text-xs text-muted-foreground">
          系统镜像:
          <span v-if="instanceForm.imageId" class="font-mono">已由预设指定</span>
          <span v-else>未指定（后端按所选操作系统选择最新镜像）</span>
          <span class="text-muted-foreground">（需指定镜像请先选择预设）</span>
        </p>
        <div>
          <label class="block text-sm font-medium mb-2">操作系统</label>
          <select
            v-model="instanceForm.operationSystem"
            class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
          >
            <option value="Ubuntu">Ubuntu</option>
            <option value="CentOS">CentOS</option>
            <option value="Oracle Linux">Oracle Linux</option>
          </select>
        </div>
        <div>
          <label class="block text-sm font-medium mb-2">SSH公钥</label>
          <select
            v-model="instanceForm.sshKeyId"
            class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
            required
          >
            <option value="">请选择SSH公钥</option>
            <option v-for="key in sshKeys" :key="key.id" :value="key.id">{{ key.name }}</option>
          </select>
        </div>
        <div class="flex items-center gap-2 py-1">
          <Checkbox v-model="instanceForm.enableIpv6" />
          <span class="text-sm font-medium">启用 IPv6</span>
          <span class="text-xs text-muted-foreground">（自动分配公网 IPv6）</span>
        </div>
        <div>
          <label class="block text-sm font-medium mb-2">执行间隔（秒）</label>
          <Input v-model.number="instanceForm.interval" type="number" min="10" placeholder="60" />
        </div>
        <DialogFooter class="mt-6">
          <Button type="button" variant="outline" @click="closeBatchCreateModal">取消</Button>
          <Button type="submit" :disabled="submittingInstance">
            <Loader2 v-if="submittingInstance" class="w-4 h-4 animate-spin" />
            {{ submittingInstance ? '创建中...' : '批量创建' }}
          </Button>
        </DialogFooter>
      </form>
    </Dialog>

    <!-- 配置详情抽屉 -->
    <ConfigDetailsDrawer v-model:open="detailsOpen" :config="selectedConfigForDetails" />
  </div>
</template>
