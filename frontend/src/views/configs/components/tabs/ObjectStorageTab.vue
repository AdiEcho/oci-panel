<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Box, Download, FolderOpen, Loader2, Plus, Trash2, Upload } from '@lucide/vue'
import {
  objectStorageApi,
  type ObjectStorageBucketInfo,
  type ObjectStorageObjectInfo
} from '@/api'
import { toast } from '@/composables/useToast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Card } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Modal } from '@/components/ui/modal'

// 配置详情「对象存储」标签页：桶管理 + 桶内对象浏览、上传、下载、删除。
const props = defineProps<{
  userId: string
  refreshKey?: number
}>()

const emit = defineEmits<{
  loading: [value: boolean]
}>()

const buckets = ref<ObjectStorageBucketInfo[]>([])
const objects = ref<ObjectStorageObjectInfo[]>([])
const loading = ref(false)
const loadingObjects = ref(false)
const selectedBucket = ref('')
const prefix = ref('')

const showCreateBucket = ref(false)
const creatingBucket = ref(false)
const bucketForm = ref({ name: '', storageTier: 'Standard', publicAccessType: 'NoPublicAccess' })

const showUpload = ref(false)
const uploading = ref(false)
const uploadForm = ref({ objectName: '' })
const uploadFile = ref<File | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)

const currentBucket = computed(() => buckets.value.find(b => b.name === selectedBucket.value))

const formatSize = (bytes: number) => {
  if (!bytes) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let value = bytes
  let index = 0
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024
    index++
  }
  return `${value.toFixed(value >= 10 || index === 0 ? 0 : 1)} ${units[index]}`
}

const accessLabel = (value: string) => {
  if (value === 'ObjectRead') return '公共读'
  if (value === 'ObjectReadWithoutList') return '公共读（不可列举）'
  if (value === 'NoPublicAccess') return '私有'
  return value || '-'
}

const loadBuckets = async () => {
  if (!props.userId) return
  loading.value = true
  emit('loading', true)
  try {
    const response = await objectStorageApi.buckets(props.userId)
    buckets.value = response.data || []
    if (selectedBucket.value && !buckets.value.some(b => b.name === selectedBucket.value)) {
      selectedBucket.value = ''
      objects.value = []
    }
    if (!selectedBucket.value && buckets.value.length) selectedBucket.value = buckets.value[0].name
  } catch (error: any) {
    buckets.value = []
    toast.error(error.message || '加载存储桶失败')
  } finally {
    loading.value = false
    emit('loading', false)
  }
}

const loadObjects = async () => {
  if (!props.userId || !selectedBucket.value) {
    objects.value = []
    return
  }
  loadingObjects.value = true
  try {
    const response = await objectStorageApi.objects({
      configId: props.userId,
      bucketName: selectedBucket.value,
      prefix: prefix.value || undefined
    })
    objects.value = response.data || []
  } catch (error: any) {
    objects.value = []
    toast.error(error.message || '加载对象列表失败')
  } finally {
    loadingObjects.value = false
  }
}

const openCreateBucket = () => {
  bucketForm.value = { name: '', storageTier: 'Standard', publicAccessType: 'NoPublicAccess' }
  showCreateBucket.value = true
}

const submitCreateBucket = async () => {
  if (!bucketForm.value.name.trim()) {
    toast.warning('请输入存储桶名称')
    return
  }
  creatingBucket.value = true
  try {
    await objectStorageApi.createBucket({
      configId: props.userId,
      name: bucketForm.value.name.trim(),
      storageTier: bucketForm.value.storageTier,
      publicAccessType: bucketForm.value.publicAccessType
    })
    toast.success('存储桶创建成功')
    showCreateBucket.value = false
    await loadBuckets()
  } catch (error: any) {
    toast.error(error.message || '创建存储桶失败')
  } finally {
    creatingBucket.value = false
  }
}

const removeBucket = async (bucket: ObjectStorageBucketInfo) => {
  if (!window.confirm(`确定删除存储桶「${bucket.name}」？桶必须为空。`)) return
  try {
    await objectStorageApi.deleteBucket({ configId: props.userId, name: bucket.name })
    toast.success('存储桶已删除')
    await loadBuckets()
  } catch (error: any) {
    toast.error(error.message || '删除存储桶失败')
  }
}

const openUpload = () => {
  if (!selectedBucket.value) {
    toast.warning('请先选择存储桶')
    return
  }
  uploadForm.value = { objectName: '' }
  uploadFile.value = null
  if (fileInput.value) fileInput.value.value = ''
  showUpload.value = true
}

const onFileChange = (event: Event) => {
  const target = event.target as HTMLInputElement
  uploadFile.value = target.files?.[0] || null
  if (uploadFile.value && !uploadForm.value.objectName) uploadForm.value.objectName = uploadFile.value.name
}

const submitUpload = async () => {
  if (!uploadFile.value) {
    toast.warning('请选择需要上传的文件')
    return
  }
  uploading.value = true
  try {
    const form = new FormData()
    form.append('configId', props.userId)
    form.append('bucketName', selectedBucket.value)
    form.append('objectName', uploadForm.value.objectName.trim() || uploadFile.value.name)
    form.append('file', uploadFile.value)
    await objectStorageApi.upload(form)
    toast.success('上传成功')
    showUpload.value = false
    await Promise.all([loadObjects(), loadBuckets()])
  } catch (error: any) {
    toast.error(error.message || '上传失败')
  } finally {
    uploading.value = false
  }
}

const openDownload = async (object: ObjectStorageObjectInfo) => {
  try {
    const response = await objectStorageApi.downloadUrl({
      configId: props.userId,
      bucketName: selectedBucket.value,
      objectName: object.name
    })
    window.open(response.data.url, '_blank', 'noopener')
    toast.success(`下载链接已生成，有效期至 ${response.data.expires}`)
  } catch (error: any) {
    toast.error(error.message || '生成下载链接失败')
  }
}

const removeObject = async (object: ObjectStorageObjectInfo) => {
  if (!window.confirm(`确定删除对象「${object.name}」？`)) return
  try {
    await objectStorageApi.deleteObject({
      configId: props.userId,
      bucketName: selectedBucket.value,
      objectName: object.name
    })
    toast.success('对象已删除')
    await loadObjects()
  } catch (error: any) {
    toast.error(error.message || '删除对象失败')
  }
}

watch(selectedBucket, loadObjects)
watch(
  () => props.refreshKey,
  () => loadBuckets()
)
onMounted(loadBuckets)
</script>

<template>
  <div class="space-y-4">
    <div class="flex items-center justify-between flex-wrap gap-3">
      <div class="flex items-center gap-3">
        <Select v-model="selectedBucket" class="w-72" placeholder="选择存储桶">
          <option v-for="bucket in buckets" :key="bucket.name" :value="bucket.name">{{ bucket.name }}</option>
        </Select>
        <Badge v-if="currentBucket" variant="secondary">{{ currentBucket.storageTier }}</Badge>
        <Badge v-if="currentBucket" variant="secondary">{{ accessLabel(currentBucket.publicAccessType) }}</Badge>
        <span v-if="currentBucket" class="text-xs text-muted-foreground">
          {{ currentBucket.approximateCount }} 个对象 · {{ formatSize(currentBucket.approximateSize) }}
        </span>
      </div>
      <div class="flex items-center gap-2">
        <Button size="sm" variant="outline" @click="openCreateBucket">
          <Plus class="w-4 h-4" />
          创建桶
        </Button>
        <Button size="sm" :disabled="!selectedBucket" @click="openUpload">
          <Upload class="w-4 h-4" />
          上传对象
        </Button>
      </div>
    </div>

    <div v-if="loading" class="flex items-center justify-center py-12">
      <Loader2 class="w-10 h-10 animate-spin text-primary" />
    </div>
    <div v-else-if="!buckets.length" class="text-center py-16">
      <div class="w-20 h-20 mx-auto mb-4 rounded-full bg-muted/50 flex items-center justify-center">
        <Box class="w-10 h-10 text-muted-foreground" />
      </div>
      <p class="text-muted-foreground text-lg">暂无存储桶</p>
    </div>
    <template v-else>
      <div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
        <div
          v-for="bucket in buckets"
          :key="bucket.name"
          :class="[
            'rounded-lg border p-4 transition-colors cursor-pointer',
            selectedBucket === bucket.name ? 'border-primary bg-primary/5' : 'border-border bg-card hover:bg-muted/30'
          ]"
          @click="selectedBucket = bucket.name"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2 min-w-0">
              <Box class="w-4 h-4 text-primary shrink-0" />
              <span class="font-semibold truncate">{{ bucket.name }}</span>
            </div>
            <Button size="icon" variant="ghost" class="shrink-0" @click.stop="removeBucket(bucket)">
              <Trash2 class="w-4 h-4" />
            </Button>
          </div>
          <div class="mt-2 flex items-center gap-2 flex-wrap">
            <Badge variant="secondary">{{ bucket.storageTier }}</Badge>
            <Badge variant="secondary">{{ accessLabel(bucket.publicAccessType) }}</Badge>
            <span class="text-xs text-muted-foreground">
              {{ bucket.approximateCount }} 对象 / {{ formatSize(bucket.approximateSize) }}
            </span>
          </div>
        </div>
      </div>

      <Card class="p-5">
        <div class="flex items-center justify-between flex-wrap gap-3 mb-4">
          <div class="flex items-center gap-2">
            <FolderOpen class="w-5 h-5 text-primary" />
            <h4 class="font-semibold">{{ selectedBucket || '对象列表' }}</h4>
          </div>
          <div class="flex items-center gap-2">
            <Input v-model="prefix" class="w-56" placeholder="前缀筛选，如 logs/" @keyup.enter="loadObjects" />
            <Button size="sm" variant="outline" @click="loadObjects">查询</Button>
          </div>
        </div>
        <div v-if="loadingObjects" class="flex items-center justify-center py-8">
          <Loader2 class="w-8 h-8 animate-spin text-primary" />
        </div>
        <div v-else-if="!objects.length" class="text-center py-8 text-muted-foreground">桶内暂无对象</div>
        <div v-else class="space-y-2 max-h-[420px] overflow-auto pr-1">
          <div
            v-for="object in objects"
            :key="object.name"
            class="flex items-center justify-between gap-3 bg-muted/30 rounded-lg px-4 py-3"
          >
            <div class="min-w-0">
              <p class="font-mono text-sm truncate">{{ object.name }}</p>
              <p class="text-xs text-muted-foreground">
                {{ formatSize(object.size) }} · {{ object.storageTier || 'Standard' }} · {{ object.timeModified || '-' }}
              </p>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <Button size="sm" variant="outline" @click="openDownload(object)">
                <Download class="w-4 h-4" />
              </Button>
              <Button size="sm" variant="outline" @click="removeObject(object)">
                <Trash2 class="w-4 h-4" />
              </Button>
            </div>
          </div>
        </div>
      </Card>
    </template>

    <Modal v-model:open="showCreateBucket" title="创建存储桶">
      <div class="p-6 space-y-4">
        <div>
          <label class="text-sm font-medium mb-2 block">存储桶名称</label>
          <Input v-model="bucketForm.name" placeholder="小写字母、数字、连字符" />
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">存储层级</label>
          <Select v-model="bucketForm.storageTier">
            <option value="Standard">标准 (Standard)</option>
            <option value="Archive">归档 (Archive)</option>
          </Select>
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">访问类型</label>
          <Select v-model="bucketForm.publicAccessType">
            <option value="NoPublicAccess">私有</option>
            <option value="ObjectRead">公共读</option>
            <option value="ObjectReadWithoutList">公共读（不可列举）</option>
          </Select>
        </div>
      </div>
      <div class="p-6 border-t border-border flex justify-end gap-2">
        <Button variant="outline" @click="showCreateBucket = false">取消</Button>
        <Button :disabled="creatingBucket" @click="submitCreateBucket">
          <Loader2 v-if="creatingBucket" class="w-4 h-4 animate-spin" />
          创建
        </Button>
      </div>
    </Modal>

    <Modal v-model:open="showUpload" title="上传对象">
      <div class="p-6 space-y-4">
        <div>
          <label class="text-sm font-medium mb-2 block">目标存储桶</label>
          <Input :model-value="selectedBucket" disabled />
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">文件</label>
          <input
            ref="fileInput"
            type="file"
            class="block w-full text-sm text-muted-foreground file:mr-3 file:rounded-md file:border-0 file:bg-primary file:px-3 file:py-2 file:text-primary-foreground"
            @change="onFileChange"
          />
          <p class="text-xs text-muted-foreground mt-2">单文件上限 512 MB。</p>
        </div>
        <div>
          <label class="text-sm font-medium mb-2 block">对象名称</label>
          <Input v-model="uploadForm.objectName" placeholder="留空使用文件名，可带路径前缀" />
        </div>
      </div>
      <div class="p-6 border-t border-border flex justify-end gap-2">
        <Button variant="outline" @click="showUpload = false">取消</Button>
        <Button :disabled="uploading" @click="submitUpload">
          <Loader2 v-if="uploading" class="w-4 h-4 animate-spin" />
          上传
        </Button>
      </div>
    </Modal>
  </div>
</template>
