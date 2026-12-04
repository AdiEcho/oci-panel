<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Database, Flame, Loader2, Plus, Play, RotateCcw, Square, Trash2 } from '@lucide/vue'
import {
  mysqlApi,
  ociApi,
  type MysqlAction,
  type MysqlDbSystemInfo,
  type MysqlShapeInfo
} from '@/api'
import { toast } from '@/composables/useToast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Card } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Switch } from '@/components/ui/switch'
import { Modal } from '@/components/ui/modal'

// 配置详情「MySQL HeatWave」标签页：DB System 生命周期、创建，以及 HeatWave 集群管理。
const props = defineProps<{
  userId: string
  refreshKey?: number
}>()

const emit = defineEmits<{
  loading: [value: boolean]
}>()

interface SubnetOption {
  id: string
  label: string
}

const systems = ref<MysqlDbSystemInfo[]>([])
const shapes = ref<MysqlShapeInfo[]>([])
const ads = ref<string[]>([])
const subnets = ref<SubnetOption[]>([])
const loading = ref(false)
const actionLoading = ref<Record<string, boolean>>({})

const showCreate = ref(false)
const creating = ref(false)
const createForm = ref({
  displayName: '',
  shapeName: '',
  subnetId: '',
  availabilityDomain: '',
  adminUsername: 'admin',
  adminPassword: '',
  dataStorageSizeInGBs: 50,
  isHighlyAvailable: false,
  mysqlVersion: ''
})

const showAddHeatWave = ref(false)
const addingHeatWave = ref(false)
const heatWaveForm = ref({ dbSystemId: '', shapeName: '', clusterSize: 2, isLakehouseEnabled: false })

const heatWaveShapes = computed(() => shapes.value.filter(shape => shape.supportsHeatWave))
const dbShapes = computed(() => shapes.value.filter(shape => !shape.isSupportedFor.length || shape.isSupportedFor.includes('DBSYSTEM')))

const stateVariant = (state: string) => {
  if (state === 'ACTIVE') return 'success'
  if (state === 'INACTIVE') return 'secondary'
  if (state === 'CREATING' || state === 'UPDATING') return 'warning'
  return 'warning'
}

const load = async () => {
  if (!props.userId) return
  loading.value = true
  emit('loading', true)
  try {
    const [systemRes, shapeRes, adRes, vcnRes] = await Promise.allSettled([
      mysqlApi.systems(props.userId),
      mysqlApi.shapes({ configId: props.userId }),
      mysqlApi.availabilityDomains(props.userId),
      ociApi.detailsVCNs({ configId: props.userId })
    ])
    if (systemRes.status === 'fulfilled') systems.value = systemRes.value.data || []
    else {
      systems.value = []
      toast.error((systemRes.reason as any)?.message || '加载 MySQL DB System 失败')
    }
    if (shapeRes.status === 'fulfilled') shapes.value = shapeRes.value.data || []
    else toast.error((shapeRes.reason as any)?.message || '加载 MySQL 形状失败')
    if (adRes.status === 'fulfilled') ads.value = adRes.value.data || []
    if (vcnRes.status === 'fulfilled') {
      const options: SubnetOption[] = []
      for (const vcn of vcnRes.value.data || []) {
        for (const subnet of vcn.subnets || []) {
          options.push({
            id: subnet.id,
            label: `${vcn.displayName || vcn.id} / ${subnet.displayName || subnet.id}${subnet.cidrBlock ? ` (${subnet.cidrBlock})` : ''}`
          })
        }
      }
      subnets.value = options
    }
  } finally {
    loading.value = false
    emit('loading', false)
  }
}

const openCreate = () => {
  createForm.value = {
    displayName: '',
    shapeName: dbShapes.value[0]?.name || '',
    subnetId: '',
    availabilityDomain: '',
    adminUsername: 'admin',
    adminPassword: '',
    dataStorageSizeInGBs: 50,
    isHighlyAvailable: false,
    mysqlVersion: ''
  }
  showCreate.value = true
}

const submitCreate = async () => {
  if (!createForm.value.shapeName || !createForm.value.subnetId) {
    toast.warning('请选择形状与子网')
    return
  }
  if (!createForm.value.adminUsername.trim() || !createForm.value.adminPassword) {
    toast.warning('请填写管理员用户名与密码')
    return
  }
  creating.value = true
  try {
    await mysqlApi.create({
      configId: props.userId,
      displayName: createForm.value.displayName || undefined,
      shapeName: createForm.value.shapeName,
      subnetId: createForm.value.subnetId,
      availabilityDomain: createForm.value.availabilityDomain || undefined,
      adminUsername: createForm.value.adminUsername.trim(),
      adminPassword: createForm.value.adminPassword,
      dataStorageSizeInGBs: createForm.value.dataStorageSizeInGBs || undefined,
      isHighlyAvailable: createForm.value.isHighlyAvailable,
      mysqlVersion: createForm.value.mysqlVersion || undefined
    })
    toast.success('DB System 创建任务已提交')
    showCreate.value = false
    await load()
  } catch (error: any) {
    toast.error(error.message || '创建 MySQL DB System 失败')
  } finally {
    creating.value = false
  }
}

const runAction = async (system: MysqlDbSystemInfo, action: MysqlAction) => {
  const key = `${system.id}:${action}`
  actionLoading.value[key] = true
  try {
    await mysqlApi.action({ configId: props.userId, dbSystemId: system.id, action })
    toast.success(`${action} 操作已提交`)
    await load()
  } catch (error: any) {
    toast.error(error.message || '操作失败')
  } finally {
    actionLoading.value[key] = false
  }
}

const removeSystem = async (system: MysqlDbSystemInfo) => {
  if (!window.confirm(`确定删除 DB System「${system.displayName}」？此操作不可恢复。`)) return
  const key = `${system.id}:DELETE`
  actionLoading.value[key] = true
  try {
    await mysqlApi.remove({ configId: props.userId, dbSystemId: system.id })
    toast.success('删除任务已提交')
    await load()
  } catch (error: any) {
    toast.error(error.message || '删除失败')
  } finally {
    actionLoading.value[key] = false
  }
}

const openAddHeatWave = (system: MysqlDbSystemInfo) => {
  heatWaveForm.value = {
    dbSystemId: system.id,
    shapeName: heatWaveShapes.value[0]?.name || '',
    clusterSize: 2,
    isLakehouseEnabled: false
  }
  showAddHeatWave.value = true
}

const submitAddHeatWave = async () => {
  if (!heatWaveForm.value.shapeName) {
    toast.warning('请选择 HeatWave 形状')
    return
  }
  addingHeatWave.value = true
  try {
    await mysqlApi.addHeatWave({
      configId: props.userId,
      dbSystemId: heatWaveForm.value.dbSystemId,
      shapeName: heatWaveForm.value.shapeName,
      clusterSize: heatWaveForm.value.clusterSize,
      isLakehouseEnabled: heatWaveForm.value.isLakehouseEnabled
    })
    toast.success('HeatWave 集群创建任务已提交')
    showAddHeatWave.value = false
    await load()
  } catch (error: any) {
    toast.error(error.message || '添加 HeatWave 集群失败')
  } finally {
    addingHeatWave.value = false
  }
}

const runHeatWaveAction = async (system: MysqlDbSystemInfo, action: MysqlAction) => {
  const key = `${system.id}:HW:${action}`
  actionLoading.value[key] = true
  try {
    await mysqlApi.heatWaveAction({ configId: props.userId, dbSystemId: system.id, action })
    toast.success(`HeatWave ${action} 操作已提交`)
    await load()
  } catch (error: any) {
    toast.error(error.message || 'HeatWave 操作失败')
  } finally {
    actionLoading.value[key] = false
  }
}

const removeHeatWave = async (system: MysqlDbSystemInfo) => {
  if (!window.confirm(`确定删除「${system.displayName}」的 HeatWave 集群？`)) return
  const key = `${system.id}:HW:DELETE`
  actionLoading.value[key] = true
  try {
    await mysqlApi.deleteHeatWave({ configId: props.userId, dbSystemId: system.id })
    toast.success('HeatWave 集群删除任务已提交')
    await load()
  } catch (error: any) {
    toast.error(error.message || '删除 HeatWave 集群失败')
  } finally {
    actionLoading.value[key] = false
  }
}

watch(
  () => props.refreshKey,
  () => load()
)
onMounted(load)
</script>

<template>
  <div class="space-y-4">
    <div class="flex items-center justify-between flex-wrap gap-3">
      <p class="text-sm text-muted-foreground">MySQL HeatWave 数据库系统与分析集群</p>
      <Button size="sm" @click="openCreate">
        <Plus class="w-4 h-4" />
        创建 DB System
      </Button>
    </div>

    <div v-if="loading" class="flex items-center justify-center py-12">
      <Loader2 class="w-10 h-10 animate-spin text-primary" />
    </div>
    <div v-else-if="!systems.length" class="text-center py-16">
      <div class="w-20 h-20 mx-auto mb-4 rounded-full bg-muted/50 flex items-center justify-center">
        <Database class="w-10 h-10 text-muted-foreground" />
      </div>
      <p class="text-muted-foreground text-lg">暂无 MySQL DB System</p>
    </div>
    <div v-else class="space-y-4">
      <Card v-for="system in systems" :key="system.id" class="p-5">
        <div class="flex justify-between items-start mb-4 gap-4">
          <div class="flex items-center gap-4 min-w-0">
            <div class="w-12 h-12 rounded-lg bg-primary/10 flex items-center justify-center shrink-0">
              <Database class="w-6 h-6 text-primary" />
            </div>
            <div class="min-w-0">
              <h4 class="font-semibold text-lg truncate">{{ system.displayName }}</h4>
              <p class="text-xs text-muted-foreground font-mono">{{ system.id.slice(0, 40) }}...</p>
            </div>
          </div>
          <div class="flex items-center gap-2 flex-wrap justify-end shrink-0">
            <Badge :variant="stateVariant(system.lifecycleState)">{{ system.lifecycleState }}</Badge>
            <Badge v-if="system.isHighlyAvailable" variant="success">高可用</Badge>
            <Badge v-if="system.isHeatWaveClusterAttached" variant="success">HeatWave</Badge>
            <Badge variant="secondary">MySQL {{ system.mysqlVersion || '-' }}</Badge>
          </div>
        </div>

        <div class="grid grid-cols-2 md:grid-cols-4 gap-4">
          <div class="bg-muted/30 rounded-lg p-4">
            <span class="text-muted-foreground text-xs block mb-1">形状</span>
            <span class="text-sm font-semibold">{{ system.shapeName || '-' }}</span>
          </div>
          <div class="bg-muted/30 rounded-lg p-4">
            <span class="text-muted-foreground text-xs block mb-1">数据盘</span>
            <span class="text-sm font-semibold">{{ system.dataStorageSizeInGBs || '-' }} GB</span>
          </div>
          <div class="bg-muted/30 rounded-lg p-4">
            <span class="text-muted-foreground text-xs block mb-1">可用域</span>
            <span class="text-sm">{{ system.availabilityDomain?.split(':').pop() || '-' }}</span>
          </div>
          <div class="bg-muted/30 rounded-lg p-4">
            <span class="text-muted-foreground text-xs block mb-1">创建时间</span>
            <span class="text-sm">{{ system.timeCreated || '-' }}</span>
          </div>
        </div>

        <div v-if="system.endpoints?.length" class="mt-4 bg-muted/30 rounded-lg p-4">
          <span class="text-muted-foreground text-xs block mb-2">连接端点</span>
          <div class="grid grid-cols-1 md:grid-cols-2 gap-2">
            <div v-for="(endpoint, index) in system.endpoints" :key="index" class="text-sm font-mono">
              {{ endpoint.ipAddress }}:{{ endpoint.port }}
              <span class="text-xs text-muted-foreground font-sans">
                (X {{ endpoint.portX }}<template v-if="endpoint.status"> · {{ endpoint.status }}</template>)
              </span>
            </div>
          </div>
        </div>

        <div class="mt-4 border border-border rounded-lg p-4">
          <div class="flex items-center justify-between gap-3 flex-wrap">
            <div class="flex items-center gap-2">
              <Flame class="w-4 h-4 text-primary" />
              <span class="font-medium">HeatWave 集群</span>
              <Badge v-if="system.heatWaveCluster" :variant="stateVariant(system.heatWaveCluster.lifecycleState)">
                {{ system.heatWaveCluster.lifecycleState }}
              </Badge>
            </div>
            <div v-if="system.heatWaveCluster" class="flex items-center gap-2 flex-wrap">
              <span class="text-xs text-muted-foreground mr-2">
                {{ system.heatWaveCluster.shapeName }} × {{ system.heatWaveCluster.clusterSize }}
              </span>
              <Button size="sm" variant="outline" :disabled="actionLoading[`${system.id}:HW:START`]" @click="runHeatWaveAction(system, 'START')">
                <Play class="w-4 h-4" />
              </Button>
              <Button size="sm" variant="outline" :disabled="actionLoading[`${system.id}:HW:STOP`]" @click="runHeatWaveAction(system, 'STOP')">
                <Square class="w-4 h-4" />
              </Button>
              <Button size="sm" variant="outline" :disabled="actionLoading[`${system.id}:HW:RESTART`]" @click="runHeatWaveAction(system, 'RESTART')">
                <RotateCcw class="w-4 h-4" />
              </Button>
              <Button size="sm" variant="outline" :disabled="actionLoading[`${system.id}:HW:DELETE`]" @click="removeHeatWave(system)">
                <Trash2 class="w-4 h-4" />
              </Button>
            </div>
            <Button v-else size="sm" variant="outline" :disabled="system.lifecycleState !== 'ACTIVE'" @click="openAddHeatWave(system)">
              <Plus class="w-4 h-4" />
              添加集群
            </Button>
          </div>
          <p v-if="system.heatWaveCluster?.isLakehouseEnabled" class="text-xs text-muted-foreground mt-2">
            Lakehouse 已启用
          </p>
        </div>

        <div class="mt-4 flex items-center justify-end gap-2">
          <Button size="sm" variant="outline" :disabled="actionLoading[`${system.id}:START`]" @click="runAction(system, 'START')">
            <Play class="w-4 h-4" />
            启动
          </Button>
          <Button size="sm" variant="outline" :disabled="actionLoading[`${system.id}:STOP`]" @click="runAction(system, 'STOP')">
            <Square class="w-4 h-4" />
            停止
          </Button>
          <Button size="sm" variant="outline" :disabled="actionLoading[`${system.id}:RESTART`]" @click="runAction(system, 'RESTART')">
            <RotateCcw class="w-4 h-4" />
            重启
          </Button>
          <Button size="sm" variant="outline" :disabled="actionLoading[`${system.id}:DELETE`]" @click="removeSystem(system)">
            <Trash2 class="w-4 h-4" />
            删除
          </Button>
        </div>
      </Card>
    </div>

    <Modal v-model:open="showCreate" title="创建 MySQL DB System" max-width="max-w-2xl" panel-class="max-h-[90vh] flex flex-col">
      <div class="p-6 space-y-4 overflow-auto">
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <label class="text-sm font-medium mb-2 block">名称</label>
            <Input v-model="createForm.displayName" placeholder="留空由 OCI 生成" />
          </div>
          <div>
            <label class="text-sm font-medium mb-2 block">MySQL 版本（可选）</label>
            <Input v-model="createForm.mysqlVersion" placeholder="留空使用默认版本" />
          </div>
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">形状</label>
          <Select v-model="createForm.shapeName" placeholder="请选择形状">
            <option v-for="shape in dbShapes" :key="shape.name" :value="shape.name">
              {{ shape.name }} ({{ shape.cpuCoreCount }} OCPU / {{ shape.memorySizeInGBs }} GB)
            </option>
          </Select>
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">子网</label>
          <Select v-model="createForm.subnetId" placeholder="请选择子网">
            <option v-for="subnet in subnets" :key="subnet.id" :value="subnet.id">{{ subnet.label }}</option>
          </Select>
          <p v-if="!subnets.length" class="text-xs text-muted-foreground mt-2">当前配置下没有可用子网，请先在 VCN 中创建。</p>
        </div>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <label class="text-sm font-medium mb-2 block">可用域（可选）</label>
            <Select v-model="createForm.availabilityDomain" placeholder="由 OCI 选择">
              <option v-for="ad in ads" :key="ad" :value="ad">{{ ad }}</option>
            </Select>
          </div>
          <div>
            <label class="text-sm font-medium mb-2 block">数据盘容量 (GB)</label>
            <Input v-model.number="createForm.dataStorageSizeInGBs" type="number" min="50" />
          </div>
        </div>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <label class="text-sm font-medium mb-2 block">管理员用户名</label>
            <Input v-model="createForm.adminUsername" />
          </div>
          <div>
            <label class="text-sm font-medium mb-2 block">管理员密码</label>
            <Input v-model="createForm.adminPassword" type="password" placeholder="8-32 位，含大小写、数字、符号" />
          </div>
        </div>
        <div class="flex items-center justify-between bg-muted/30 rounded-lg p-4">
          <div>
            <p class="text-sm font-medium">高可用</p>
            <p class="text-xs text-muted-foreground">跨可用域部署主备实例</p>
          </div>
          <Switch v-model="createForm.isHighlyAvailable" />
        </div>
      </div>
      <div class="p-6 border-t border-border flex justify-end gap-2">
        <Button variant="outline" @click="showCreate = false">取消</Button>
        <Button :disabled="creating" @click="submitCreate">
          <Loader2 v-if="creating" class="w-4 h-4 animate-spin" />
          创建
        </Button>
      </div>
    </Modal>

    <Modal v-model:open="showAddHeatWave" title="添加 HeatWave 集群">
      <div class="p-6 space-y-4">
        <div>
          <label class="text-sm font-medium mb-2 block">HeatWave 形状</label>
          <Select v-model="heatWaveForm.shapeName" placeholder="请选择形状">
            <option v-for="shape in heatWaveShapes" :key="shape.name" :value="shape.name">
              {{ shape.name }} ({{ shape.cpuCoreCount }} OCPU / {{ shape.memorySizeInGBs }} GB)
            </option>
          </Select>
          <p v-if="!heatWaveShapes.length" class="text-xs text-muted-foreground mt-2">未找到支持 HeatWave 的形状。</p>
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">节点数</label>
          <Input v-model.number="heatWaveForm.clusterSize" type="number" min="1" />
        </div>
        <div class="flex items-center justify-between bg-muted/30 rounded-lg p-4">
          <div>
            <p class="text-sm font-medium">启用 Lakehouse</p>
            <p class="text-xs text-muted-foreground">为集群开启 Lakehouse 能力</p>
          </div>
          <Switch v-model="heatWaveForm.isLakehouseEnabled" />
        </div>
      </div>
      <div class="p-6 border-t border-border flex justify-end gap-2">
        <Button variant="outline" @click="showAddHeatWave = false">取消</Button>
        <Button :disabled="addingHeatWave" @click="submitAddHeatWave">
          <Loader2 v-if="addingHeatWave" class="w-4 h-4 animate-spin" />
          添加
        </Button>
      </div>
    </Modal>
  </div>
</template>
