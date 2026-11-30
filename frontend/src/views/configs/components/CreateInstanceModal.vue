<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { Loader2, Server } from '@lucide/vue'
import { keyApi, ociApi, presetApi, taskApi, type ImageInfo, type KeyItem, type Preset } from '@/api'
import { toast } from '@/composables/useToast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Modal } from '@/components/ui/modal'
import { Switch } from '@/components/ui/switch'

// 创建实例弹窗（从 Configs.vue 抽出，配置列表与配置详情「实例列表」共用同一套表单与提交逻辑）。
const props = defineProps<{
  open: boolean
  userId: string
  ociRegion: string
  username?: string
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  created: []
}>()

const submitting = ref(false)
const loadingImages = ref(false)
const sshKeys = ref<KeyItem[]>([])
const presets = ref<Preset[]>([])
const selectedPresetId = ref('')
const availableImages = ref<ImageInfo[]>([])
const filteredImages = ref<ImageInfo[]>([])
let imagesRequestId = 0

const form = reactive({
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

const loadSSHKeys = async () => {
  try {
    const response = await keyApi.standalone()
    sshKeys.value = response.data || []
  } catch {
    sshKeys.value = []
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

const filterImagesByOS = () => {
  const os = form.operationSystem.toLowerCase()
  filteredImages.value = availableImages.value.filter(img =>
    img.operatingSystem.toLowerCase().includes(os === 'oracle linux' ? 'oracle' : os)
  )
  form.imageId = filteredImages.value.length > 0 ? filteredImages.value[0].id : ''
}

const loadImages = async () => {
  if (!props.userId || !form.ociRegion || !form.architecture) return
  const requestId = ++imagesRequestId
  loadingImages.value = true
  try {
    const response = await ociApi.images({
      configId: props.userId,
      region: form.ociRegion,
      architecture: form.architecture,
      shape: form.shape || undefined
    })
    if (requestId !== imagesRequestId) return
    availableImages.value = response.data || []
    filterImagesByOS()
  } catch {
    if (requestId !== imagesRequestId) return
    availableImages.value = []
    filteredImages.value = []
    form.imageId = ''
  } finally {
    if (requestId === imagesRequestId) loadingImages.value = false
  }
}

const applyPreset = async (presetId: string) => {
  if (!presetId) return
  const preset = presets.value.find(p => p.id === presetId)
  if (!preset) return
  form.ocpus = preset.ocpus
  form.memory = preset.memory
  form.disk = preset.disk
  form.bootVolumeVpu = preset.bootVolumeVpu
  form.architecture = preset.architecture
  form.shape = preset.shape || (preset.architecture === 'AMD' ? 'VM.Standard.E2.1.Micro' : 'VM.Standard.A1.Flex')
  form.operationSystem = preset.operationSystem
  if (preset.sshKeyId) form.sshKeyId = preset.sshKeyId
  await loadImages()
  if (preset.imageId && filteredImages.value.some(img => img.id === preset.imageId)) {
    form.imageId = preset.imageId
  }
  toast.success(`已应用预设: ${preset.name}`)
}

const onArchitectureChange = () => {
  // 手动切换架构后旧规格不再适用，回到该架构的默认免费规格。
  form.shape = ''
  loadImages()
}

const onOperationSystemChange = () => {
  filterImagesByOS()
}

const close = () => emit('update:open', false)

const reset = () => {
  form.ociRegion = props.ociRegion
  form.ocpus = 1
  form.memory = 6
  form.disk = 50
  form.bootVolumeVpu = 10
  form.architecture = 'ARM'
  form.shape = ''
  form.operationSystem = 'Ubuntu'
  form.imageId = ''
  form.sshKeyId = ''
  form.interval = 60
  form.isTaskMode = true
  form.enableIpv6 = true
  selectedPresetId.value = ''
  availableImages.value = []
  filteredImages.value = []
}

watch(
  () => props.open,
  async open => {
    if (!open) return
    reset()
    await Promise.all([loadSSHKeys(), loadPresets()])
    await loadImages()
  }
)

const submit = async () => {
  if (!props.userId) {
    toast.warning('缺少配置信息')
    return
  }
  if (!form.sshKeyId) {
    toast.warning('请选择SSH公钥')
    return
  }
  submitting.value = true
  try {
    await taskApi.create({
      userId: props.userId,
      ociRegion: form.ociRegion,
      ocpus: form.ocpus,
      memory: form.memory,
      disk: form.disk,
      bootVolumeVpu: form.bootVolumeVpu,
      architecture: form.architecture,
      shape: form.shape || undefined,
      operationSystem: form.operationSystem,
      imageId: form.imageId || undefined,
      sshKeyId: form.sshKeyId,
      interval: form.interval || 60,
      executeOnce: !form.isTaskMode,
      enableIpv6: form.enableIpv6
    })
    toast.success(form.isTaskMode ? '任务已创建，可在任务列表查看' : '实例创建请求已提交')
    emit('created')
    close()
  } catch (error: any) {
    toast.error(error.message || '创建失败')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <Modal
    :open="open"
    max-width="max-w-2xl"
    panel-class="max-h-[90vh] flex flex-col"
    @update:open="emit('update:open', $event)"
  >
    <template #title>
      <Server class="w-5 h-5 text-primary" />
      创建实例
    </template>

    <form class="flex-1 overflow-y-auto p-6 space-y-4" @submit.prevent="submit">
      <p v-if="username" class="text-sm text-muted-foreground">
        为配置
        <span class="text-primary font-medium">{{ username }}</span>
        创建实例
      </p>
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
        <p class="text-xs text-muted-foreground mt-1">
          选择预设后自动填充配置，或在
          <RouterLink to="/presets" class="text-primary hover:underline">预设配置</RouterLink>
          中管理
        </p>
      </div>
      <div>
        <label class="block text-sm font-medium mb-2">区域</label>
        <Input v-model="form.ociRegion" placeholder="例: ap-singapore-1" required />
      </div>
      <div class="grid grid-cols-2 gap-4">
        <div>
          <label class="block text-sm font-medium mb-2">CPU核心数</label>
          <Input v-model.number="form.ocpus" type="number" step="0.1" min="0.1" required />
        </div>
        <div>
          <label class="block text-sm font-medium mb-2">内存(GB)</label>
          <Input v-model.number="form.memory" type="number" step="0.1" min="0.1" required />
        </div>
      </div>
      <div class="grid grid-cols-3 gap-4">
        <div>
          <label class="block text-sm font-medium mb-2">磁盘(GB)</label>
          <Input v-model.number="form.disk" type="number" min="50" required />
        </div>
        <div>
          <label class="block text-sm font-medium mb-2">VPU/GB</label>
          <select
            v-model.number="form.bootVolumeVpu"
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
            v-model="form.architecture"
            class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
            @change="onArchitectureChange"
          >
            <option value="ARM">ARM</option>
            <option value="AMD">AMD</option>
          </select>
        </div>
      </div>
      <p v-if="form.shape" class="text-xs text-muted-foreground">
        规格:
        <span class="font-mono">{{ form.shape }}</span>
      </p>
      <div class="grid grid-cols-2 gap-4">
        <div>
          <label class="block text-sm font-medium mb-2">操作系统</label>
          <select
            v-model="form.operationSystem"
            class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
            @change="onOperationSystemChange"
          >
            <option value="Ubuntu">Ubuntu</option>
            <option value="CentOS">CentOS</option>
            <option value="Oracle Linux">Oracle Linux</option>
          </select>
        </div>
        <div>
          <label class="block text-sm font-medium mb-2">系统版本</label>
          <select
            v-model="form.imageId"
            class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
            :disabled="loadingImages"
          >
            <option value="">
              {{ loadingImages ? '加载中...' : filteredImages.length === 0 ? '无可用镜像' : '自动选择最新' }}
            </option>
            <option v-for="img in filteredImages" :key="img.id" :value="img.id">
              {{ img.operatingSystem }} {{ img.operatingSystemVersion }}
            </option>
          </select>
        </div>
      </div>
      <div>
        <label class="block text-sm font-medium mb-2">SSH公钥</label>
        <select
          v-model="form.sshKeyId"
          class="w-full h-10 px-3 rounded-md border border-input bg-background text-sm"
          required
        >
          <option value="">请选择SSH公钥</option>
          <option v-for="key in sshKeys" :key="key.id" :value="key.id">{{ key.name }}</option>
        </select>
        <p class="text-xs text-muted-foreground mt-2">
          请先在
          <RouterLink to="/keys" class="text-primary hover:underline">密钥管理</RouterLink>
          中添加SSH公钥
        </p>
      </div>
      <div class="flex items-center gap-3 py-2">
        <Switch v-model="form.enableIpv6" />
        <span class="text-sm font-medium">启用 IPv6</span>
        <span class="text-xs text-muted-foreground">（自动分配公网 IPv6，并放行路由与安全列表）</span>
      </div>
      <div class="flex items-center gap-3 py-2">
        <Switch v-model="form.isTaskMode" />
        <span class="text-sm font-medium">抢占实例任务</span>
        <span class="text-xs text-muted-foreground">（持续尝试直到成功）</span>
      </div>
      <div v-if="form.isTaskMode">
        <label class="block text-sm font-medium mb-2">执行间隔（秒）</label>
        <Input v-model.number="form.interval" type="number" min="10" placeholder="60" />
      </div>
      <div class="flex gap-3 border-t border-border pt-4">
        <Button type="button" variant="outline" class="flex-1" :disabled="submitting" @click="close">取消</Button>
        <Button type="submit" class="flex-1" :disabled="submitting">
          <Loader2 v-if="submitting" class="w-4 h-4 animate-spin" />
          {{ submitting ? '创建中...' : form.isTaskMode ? '创建任务' : '创建实例' }}
        </Button>
      </div>
    </form>
  </Modal>
</template>
