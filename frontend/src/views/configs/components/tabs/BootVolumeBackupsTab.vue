<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Archive, Loader2, Plus, RotateCcw, Trash2, HardDrive } from '@lucide/vue'
import { backupApi, ociApi, type BootVolumeBackupInfo, type VolumeInfo } from '@/api'
import { toast } from '@/composables/useToast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Card } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Modal } from '@/components/ui/modal'

// 配置详情「系统盘备份」标签页：按引导卷筛选备份，支持创建、恢复为新引导卷、删除。
const props = defineProps<{
  userId: string
  refreshKey?: number
}>()

const emit = defineEmits<{
  loading: [value: boolean]
}>()

const backups = ref<BootVolumeBackupInfo[]>([])
const volumes = ref<VolumeInfo[]>([])
const loading = ref(false)
const selectedVolumeId = ref('')

const showCreate = ref(false)
const creating = ref(false)
const createForm = ref({ bootVolumeId: '', displayName: '', type: 'FULL' })

const showRestore = ref(false)
const restoring = ref(false)
const restoreForm = ref({ backupId: '', displayName: '', availabilityDomain: '' })

const currentVolume = computed(() => volumes.value.find(v => v.id === selectedVolumeId.value))

const load = async () => {
  if (!props.userId) return
  loading.value = true
  emit('loading', true)
  try {
    const [backupRes, volumeRes] = await Promise.allSettled([
      backupApi.list({ configId: props.userId, bootVolumeId: selectedVolumeId.value || undefined }),
      ociApi.detailsVolumes({ configId: props.userId })
    ])
    if (backupRes.status === 'fulfilled') backups.value = backupRes.value.data || []
    else {
      backups.value = []
      toast.error((backupRes.reason as any)?.message || '加载系统盘备份失败')
    }
    if (volumeRes.status === 'fulfilled') volumes.value = volumeRes.value.data || []
    else toast.error((volumeRes.reason as any)?.message || '加载引导卷失败')
    if (!createForm.value.bootVolumeId) createForm.value.bootVolumeId = selectedVolumeId.value
  } finally {
    loading.value = false
    emit('loading', false)
  }
}

const openCreate = () => {
  createForm.value = {
    bootVolumeId: selectedVolumeId.value,
    displayName: '',
    type: 'FULL'
  }
  showCreate.value = true
}

const submitCreate = async () => {
  if (!createForm.value.bootVolumeId) {
    toast.warning('请选择需要备份的引导卷')
    return
  }
  creating.value = true
  try {
    await backupApi.create({
      configId: props.userId,
      bootVolumeId: createForm.value.bootVolumeId,
      displayName: createForm.value.displayName || undefined,
      type: createForm.value.type
    })
    toast.success('备份创建任务已提交')
    showCreate.value = false
    await load()
  } catch (error: any) {
    toast.error(error.message || '创建备份失败')
  } finally {
    creating.value = false
  }
}

const openRestore = (backup: BootVolumeBackupInfo) => {
  restoreForm.value = {
    backupId: backup.id,
    displayName: `${backup.displayName || 'boot-volume'}-restored`,
    availabilityDomain: ''
  }
  showRestore.value = true
}

const submitRestore = async () => {
  restoring.value = true
  try {
    await backupApi.restore({
      configId: props.userId,
      backupId: restoreForm.value.backupId,
      displayName: restoreForm.value.displayName || undefined,
      availabilityDomain: restoreForm.value.availabilityDomain || undefined
    })
    toast.success('已提交由备份创建引导卷的任务')
    showRestore.value = false
  } catch (error: any) {
    toast.error(error.message || '恢复备份失败')
  } finally {
    restoring.value = false
  }
}

const remove = async (backup: BootVolumeBackupInfo) => {
  if (!window.confirm(`确定删除备份「${backup.displayName || backup.id}」？`)) return
  try {
    await backupApi.delete({ configId: props.userId, backupId: backup.id })
    toast.success('删除任务已提交')
    await load()
  } catch (error: any) {
    toast.error(error.message || '删除备份失败')
  }
}

const stateVariant = (state: string) => {
  if (state === 'AVAILABLE' || state === 'ACTIVE') return 'success'
  if (state === 'CREATING' || state === 'UPDATING') return 'warning'
  return 'secondary'
}

const shortId = (id?: string) => (id ? `${id.slice(0, 32)}...` : '-')

watch(selectedVolumeId, load)

watch(
  () => props.refreshKey,
  () => load()
)

onMounted(load)
</script>

<template>
  <div class="space-y-4">
    <div class="flex items-center justify-between flex-wrap gap-3">
      <div class="flex items-center gap-3">
        <Select v-model="selectedVolumeId" class="w-72">
          <option value="">全部引导卷</option>
          <option v-for="volume in volumes" :key="volume.id" :value="volume.id">
            {{ volume.displayName || volume.id }}
          </option>
        </Select>
        <span v-if="currentVolume" class="text-xs text-muted-foreground">
          {{ currentVolume.sizeInGBs }} GB · {{ String(currentVolume.availabilityDomain || '').split(':').pop() }}
        </span>
      </div>
      <Button size="sm" @click="openCreate">
        <Plus class="w-4 h-4" />
        创建备份
      </Button>
    </div>

    <div v-if="loading" class="flex items-center justify-center py-12">
      <Loader2 class="w-10 h-10 animate-spin text-primary" />
    </div>
    <div v-else-if="!backups.length" class="text-center py-16">
      <div class="w-20 h-20 mx-auto mb-4 rounded-full bg-muted/50 flex items-center justify-center">
        <Archive class="w-10 h-10 text-muted-foreground" />
      </div>
      <p class="text-muted-foreground text-lg">暂无系统盘备份</p>
    </div>
    <div v-else class="space-y-4">
      <Card v-for="backup in backups" :key="backup.id" class="p-5">
        <div class="flex justify-between items-start mb-4 gap-4">
          <div class="flex items-center gap-4 min-w-0">
            <div class="w-12 h-12 rounded-lg bg-primary/10 flex items-center justify-center shrink-0">
              <Archive class="w-6 h-6 text-primary" />
            </div>
            <div class="min-w-0">
              <h4 class="font-semibold text-lg truncate">{{ backup.displayName || '(未命名备份)' }}</h4>
              <p class="text-xs text-muted-foreground font-mono">{{ shortId(backup.id) }}</p>
            </div>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <Badge :variant="stateVariant(backup.lifecycleState)">{{ backup.lifecycleState }}</Badge>
            <Badge variant="secondary">{{ backup.type }}</Badge>
            <Button size="sm" variant="outline" @click="openRestore(backup)">
              <RotateCcw class="w-4 h-4" />
              恢复
            </Button>
            <Button size="sm" variant="outline" @click="remove(backup)">
              <Trash2 class="w-4 h-4" />
              删除
            </Button>
          </div>
        </div>
        <div class="grid grid-cols-2 md:grid-cols-4 gap-4">
          <div class="bg-muted/30 rounded-lg p-4">
            <span class="text-muted-foreground text-xs block mb-1">备份大小</span>
            <span class="font-semibold text-lg">{{ backup.sizeInGBs }} GB</span>
          </div>
          <div class="bg-muted/30 rounded-lg p-4">
            <span class="text-muted-foreground text-xs block mb-1">增量大小</span>
            <span class="font-semibold text-lg">{{ backup.uniqueSizeInGBs || 0 }} GB</span>
          </div>
          <div class="bg-muted/30 rounded-lg p-4">
            <span class="text-muted-foreground text-xs block mb-1">源引导卷</span>
            <span class="text-sm font-mono">{{ shortId(backup.bootVolumeId) }}</span>
          </div>
          <div class="bg-muted/30 rounded-lg p-4">
            <span class="text-muted-foreground text-xs block mb-1">创建时间</span>
            <span class="text-sm">{{ backup.timeCreated || '-' }}</span>
          </div>
        </div>
      </Card>
    </div>

    <Modal v-model:open="showCreate" title="创建系统盘备份">
      <div class="p-6 space-y-4">
        <div>
          <label class="text-sm font-medium mb-2 block">引导卷</label>
          <Select v-model="createForm.bootVolumeId" placeholder="请选择引导卷">
            <option v-for="volume in volumes" :key="volume.id" :value="volume.id">
              {{ volume.displayName || volume.id }} ({{ volume.sizeInGBs }} GB)
            </option>
          </Select>
          <p v-if="!volumes.length" class="text-xs text-muted-foreground mt-2 flex items-center gap-1">
            <HardDrive class="w-3 h-3" />
            当前区域没有可用引导卷
          </p>
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">备份名称</label>
          <Input v-model="createForm.displayName" placeholder="留空由 OCI 生成" />
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">备份类型</label>
          <Select v-model="createForm.type">
            <option value="FULL">完全备份 (FULL)</option>
            <option value="INCREMENTAL">增量备份 (INCREMENTAL)</option>
          </Select>
          <p class="text-xs text-muted-foreground mt-2">增量备份更快、占用更小，但依赖同一卷此前存在完全备份。</p>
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

    <Modal v-model:open="showRestore" title="由备份恢复引导卷">
      <div class="p-6 space-y-4">
        <p class="text-sm text-muted-foreground">恢复会创建一块全新的引导卷，不会覆盖现有系统盘。</p>
        <div>
          <label class="text-sm font-medium mb-2 block">新引导卷名称</label>
          <Input v-model="restoreForm.displayName" placeholder="留空自动生成" />
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">可用域（可选）</label>
          <Input v-model="restoreForm.availabilityDomain" placeholder="留空从源引导卷推导，例如 Abcd:xx-REGION-AD-1" />
        </div>
      </div>
      <div class="p-6 border-t border-border flex justify-end gap-2">
        <Button variant="outline" @click="showRestore = false">取消</Button>
        <Button :disabled="restoring" @click="submitRestore">
          <Loader2 v-if="restoring" class="w-4 h-4 animate-spin" />
          恢复
        </Button>
      </div>
    </Modal>
  </div>
</template>
