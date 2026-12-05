import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Loader2, Server } from 'lucide-react'
import { keyApi, ociApi, presetApi, taskApi, type ImageInfo, type KeyItem, type Preset } from '@/api'
import { toast } from '@/lib/toast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'

interface CreateInstanceModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  userId: string
  ociRegion: string
  username?: string
  onCreated?: () => void
}

interface ImageQuery {
  region: string
  architecture: string
  shape: string
  operationSystem: string
}

const ARCHITECTURES = [
  { value: 'ARM', label: 'ARM' },
  { value: 'AMD', label: 'AMD' }
]

const OPERATING_SYSTEMS = [
  { value: 'Ubuntu', label: 'Ubuntu' },
  { value: 'CentOS', label: 'CentOS' },
  { value: 'Oracle Linux', label: 'Oracle Linux' }
]

const VPU_VALUES = [10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120]

// Radix Select 不允许空字符串 value，用哨兵值承载“手动/自动/未选择”，回调仍还原为 ''
const MANUAL_PRESET = '__manual__'
const AUTO_IMAGE = '__auto__'
const NO_SSH_KEY = '__none__'

/** 创建实例弹窗（配置列表与配置详情「实例列表」共用同一套表单与提交逻辑）。 */
export function CreateInstanceModal({ open, onOpenChange, userId, ociRegion, username, onCreated }: CreateInstanceModalProps) {
  const [submitting, setSubmitting] = useState(false)
  const [loadingImages, setLoadingImages] = useState(false)
  const [sshKeys, setSSHKeys] = useState<KeyItem[]>([])
  const [presets, setPresets] = useState<Preset[]>([])
  const [availableImages, setAvailableImages] = useState<ImageInfo[]>([])
  const [filteredImages, setFilteredImages] = useState<ImageInfo[]>([])
  const [selectedPresetId, setSelectedPresetId] = useState('')
  const imagesRequestId = useRef(0)

  const [form, setForm] = useState({
    ociRegion: '',
    ocpus: '1',
    memory: '6',
    disk: '50',
    bootVolumeVpu: '10',
    architecture: 'ARM',
    shape: '',
    operationSystem: 'Ubuntu',
    imageId: '',
    sshKeyId: '',
    interval: '60',
    isTaskMode: true,
    enableIpv6: true
  })

  const loadSSHKeys = useCallback(async () => {
    try {
      const response = await keyApi.standalone()
      setSSHKeys(response.data || [])
    } catch {
      setSSHKeys([])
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

  const filterImagesByOS = useCallback((list: ImageInfo[], operationSystem: string) => {
    const os = operationSystem.toLowerCase()
    const filtered = list.filter(img =>
      img.operatingSystem.toLowerCase().includes(os === 'oracle linux' ? 'oracle' : os)
    )
    setFilteredImages(filtered)
    setForm(current => ({ ...current, imageId: filtered.length > 0 ? filtered[0].id : '' }))
  }, [])

  const loadImages = useCallback(
    async (query: ImageQuery): Promise<ImageInfo[]> => {
      if (!userId || !query.region || !query.architecture) return []
      const requestId = ++imagesRequestId.current
      setLoadingImages(true)
      try {
        const response = await ociApi.images({
          configId: userId,
          region: query.region,
          architecture: query.architecture,
          shape: query.shape || undefined
        })
        if (requestId !== imagesRequestId.current) return []
        const list = response.data || []
        setAvailableImages(list)
        const os = query.operationSystem.toLowerCase()
        const filtered = list.filter(img =>
          img.operatingSystem.toLowerCase().includes(os === 'oracle linux' ? 'oracle' : os)
        )
        setFilteredImages(filtered)
        setForm(current => ({ ...current, imageId: filtered.length > 0 ? filtered[0].id : '' }))
        return filtered
      } catch {
        if (requestId !== imagesRequestId.current) return []
        setAvailableImages([])
        setFilteredImages([])
        setForm(current => ({ ...current, imageId: '' }))
        return []
      } finally {
        if (requestId === imagesRequestId.current) setLoadingImages(false)
      }
    },
    [userId]
  )

  const applyPreset = async (presetId: string) => {
    if (!presetId) return
    const preset = presets.find(p => p.id === presetId)
    if (!preset) return
    const nextArchitecture = preset.architecture
    const nextShape = preset.shape || (preset.architecture === 'AMD' ? 'VM.Standard.E2.1.Micro' : 'VM.Standard.A1.Flex')
    const nextOS = preset.operationSystem
    const nextRegion = form.ociRegion
    setForm(current => ({
      ...current,
      ocpus: String(preset.ocpus),
      memory: String(preset.memory),
      disk: String(preset.disk),
      bootVolumeVpu: String(preset.bootVolumeVpu),
      architecture: nextArchitecture,
      shape: nextShape,
      operationSystem: nextOS,
      sshKeyId: preset.sshKeyId || current.sshKeyId
    }))
    const filtered = await loadImages({
      region: nextRegion,
      architecture: nextArchitecture,
      shape: nextShape,
      operationSystem: nextOS
    })
    if (preset.imageId && filtered.some(img => img.id === preset.imageId)) {
      setForm(current => ({ ...current, imageId: preset.imageId }))
    }
    toast.success(`已应用预设: ${preset.name}`)
  }

  useEffect(() => {
    if (!open) return
    setForm({
      ociRegion,
      ocpus: '1',
      memory: '6',
      disk: '50',
      bootVolumeVpu: '10',
      architecture: 'ARM',
      shape: '',
      operationSystem: 'Ubuntu',
      imageId: '',
      sshKeyId: '',
      interval: '60',
      isTaskMode: true,
      enableIpv6: true
    })
    setSelectedPresetId('')
    setAvailableImages([])
    setFilteredImages([])
    void Promise.all([loadSSHKeys(), loadPresets()])
    void loadImages({ region: ociRegion, architecture: 'ARM', shape: '', operationSystem: 'Ubuntu' })
  }, [open, ociRegion, loadSSHKeys, loadPresets, loadImages])

  const onArchitectureChange = (architecture: string) => {
    setForm(current => ({ ...current, architecture, shape: '' }))
    void loadImages({
      region: form.ociRegion,
      architecture,
      shape: '',
      operationSystem: form.operationSystem
    })
  }

  const onOperationSystemChange = (operationSystem: string) => {
    setForm(current => ({ ...current, operationSystem }))
    filterImagesByOS(availableImages, operationSystem)
  }

  const close = () => onOpenChange(false)

  const submit = async () => {
    if (!userId) {
      toast.warning('缺少配置信息')
      return
    }
    if (!form.sshKeyId) {
      toast.warning('请选择SSH公钥')
      return
    }
    setSubmitting(true)
    try {
      await taskApi.create({
        userId,
        ociRegion: form.ociRegion,
        ocpus: Number(form.ocpus),
        memory: Number(form.memory),
        disk: Number(form.disk),
        bootVolumeVpu: Number(form.bootVolumeVpu),
        architecture: form.architecture,
        shape: form.shape || undefined,
        operationSystem: form.operationSystem,
        imageId: form.imageId || undefined,
        sshKeyId: form.sshKeyId,
        interval: Number(form.interval) || 60,
        executeOnce: !form.isTaskMode,
        enableIpv6: form.enableIpv6
      })
      toast.success(form.isTaskMode ? '任务已创建，可在任务列表查看' : '实例创建请求已提交')
      onCreated?.()
      close()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '创建失败')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Server className="size-4 text-primary" />
            创建实例
          </DialogTitle>
          <DialogDescription>填写实例规格、系统镜像与网络参数，创建后可在任务或实例列表查看。</DialogDescription>
        </DialogHeader>

        <form
          id="create-instance-form"
          className="space-y-4"
          onSubmit={event => {
            event.preventDefault()
            void submit()
          }}
        >
          {username ? (
            <p className="text-[12.5px] text-muted-foreground">
              为配置
              <span className="mx-1 font-medium text-primary">{username}</span>
              创建实例
            </p>
          ) : null}

          <FieldGroup>
            {presets.length > 0 ? (
              <Field>
                <FieldLabel htmlFor="create-instance-preset">选择预设</FieldLabel>
                <Select
                  value={selectedPresetId || MANUAL_PRESET}
                  onValueChange={value => {
                    const presetId = value === MANUAL_PRESET ? '' : value
                    setSelectedPresetId(presetId)
                    void applyPreset(presetId)
                  }}
                >
                  <SelectTrigger id="create-instance-preset" className="w-full" aria-label="选择预设">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={MANUAL_PRESET}>手动填写配置</SelectItem>
                    {presets.map(preset => (
                      <SelectItem key={preset.id} value={preset.id}>
                        {preset.name} ({preset.ocpus}核 {preset.memory}GB {preset.architecture})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FieldDescription>
                  选择预设后自动填充配置，或在
                  <Link to="/presets" className="mx-1 text-primary hover:underline">
                    预设配置
                  </Link>
                  中管理
                </FieldDescription>
              </Field>
            ) : null}

            <Field>
              <FieldLabel htmlFor="create-instance-region">
                区域 <span className="text-destructive">*</span>
              </FieldLabel>
              <Input
                id="create-instance-region"
                placeholder="例: ap-singapore-1"
                value={form.ociRegion}
                onChange={event => setForm(current => ({ ...current, ociRegion: event.target.value }))}
              />
            </Field>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="create-instance-ocpus">
                  CPU核心数 <span className="text-destructive">*</span>
                </FieldLabel>
                <Input
                  id="create-instance-ocpus"
                  type="number"
                  step="0.1"
                  min="0.1"
                  value={form.ocpus}
                  onChange={event => setForm(current => ({ ...current, ocpus: event.target.value }))}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="create-instance-memory">
                  内存(GB) <span className="text-destructive">*</span>
                </FieldLabel>
                <Input
                  id="create-instance-memory"
                  type="number"
                  step="0.1"
                  min="0.1"
                  value={form.memory}
                  onChange={event => setForm(current => ({ ...current, memory: event.target.value }))}
                />
              </Field>
            </div>

            <div className="grid gap-4 sm:grid-cols-3">
              <Field>
                <FieldLabel htmlFor="create-instance-disk">
                  磁盘(GB) <span className="text-destructive">*</span>
                </FieldLabel>
                <Input
                  id="create-instance-disk"
                  type="number"
                  min="50"
                  value={form.disk}
                  onChange={event => setForm(current => ({ ...current, disk: event.target.value }))}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="create-instance-vpu">VPU/GB</FieldLabel>
                <Select
                  value={form.bootVolumeVpu}
                  onValueChange={value => setForm(current => ({ ...current, bootVolumeVpu: value }))}
                >
                  <SelectTrigger id="create-instance-vpu" className="w-full" aria-label="VPU/GB">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {VPU_VALUES.map(vpu => (
                      <SelectItem key={vpu} value={String(vpu)}>
                        {vpu}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel htmlFor="create-instance-arch">架构</FieldLabel>
                <Select value={form.architecture} onValueChange={onArchitectureChange}>
                  <SelectTrigger id="create-instance-arch" className="w-full" aria-label="架构">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {ARCHITECTURES.map(item => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </div>

            {form.shape ? (
              <p className="text-[11.5px] text-muted-foreground">
                规格: <span className="font-mono text-foreground">{form.shape}</span>
              </p>
            ) : null}

            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="create-instance-os">操作系统</FieldLabel>
                <Select value={form.operationSystem} onValueChange={onOperationSystemChange}>
                  <SelectTrigger id="create-instance-os" className="w-full" aria-label="操作系统">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {OPERATING_SYSTEMS.map(item => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel htmlFor="create-instance-image">系统版本</FieldLabel>
                <Select
                  value={form.imageId || AUTO_IMAGE}
                  onValueChange={value =>
                    setForm(current => ({ ...current, imageId: value === AUTO_IMAGE ? '' : value }))
                  }
                >
                  <SelectTrigger
                    id="create-instance-image"
                    className="w-full"
                    aria-label="系统版本"
                    disabled={loadingImages}
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={AUTO_IMAGE}>
                      {loadingImages ? '加载中...' : filteredImages.length === 0 ? '无可用镜像' : '自动选择最新'}
                    </SelectItem>
                    {filteredImages.map(img => (
                      <SelectItem key={img.id} value={img.id}>
                        {img.operatingSystem} {img.operatingSystemVersion}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </div>

            <Field>
              <FieldLabel htmlFor="create-instance-ssh-key">
                SSH公钥 <span className="text-destructive">*</span>
              </FieldLabel>
              <Select
                value={form.sshKeyId || NO_SSH_KEY}
                onValueChange={value =>
                  setForm(current => ({ ...current, sshKeyId: value === NO_SSH_KEY ? '' : value }))
                }
              >
                <SelectTrigger id="create-instance-ssh-key" className="w-full" aria-label="SSH公钥">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NO_SSH_KEY}>请选择SSH公钥</SelectItem>
                  {sshKeys.map(key => (
                    <SelectItem key={key.id} value={key.id}>
                      {key.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <FieldDescription>
                请先在
                <Link to="/keys" className="mx-1 text-primary hover:underline">
                  密钥管理
                </Link>
                中添加SSH公钥
              </FieldDescription>
            </Field>

            <Field orientation="horizontal">
              <Switch
                id="create-instance-ipv6"
                aria-label="启用 IPv6"
                checked={form.enableIpv6}
                onCheckedChange={checked => setForm(current => ({ ...current, enableIpv6: checked }))}
              />
              <div className="flex flex-1 flex-wrap items-baseline gap-x-2 gap-y-0.5">
                <FieldLabel htmlFor="create-instance-ipv6" className="font-medium">
                  启用 IPv6
                </FieldLabel>
                <span className="text-[11.5px] text-muted-foreground">
                  （自动分配公网 IPv6，并放行路由与安全列表）
                </span>
              </div>
            </Field>

            <Field orientation="horizontal">
              <Switch
                id="create-instance-task-mode"
                aria-label="抢占实例任务"
                checked={form.isTaskMode}
                onCheckedChange={checked => setForm(current => ({ ...current, isTaskMode: checked }))}
              />
              <div className="flex flex-1 flex-wrap items-baseline gap-x-2 gap-y-0.5">
                <FieldLabel htmlFor="create-instance-task-mode" className="font-medium">
                  抢占实例任务
                </FieldLabel>
                <span className="text-[11.5px] text-muted-foreground">（持续尝试直到成功）</span>
              </div>
            </Field>

            {form.isTaskMode ? (
              <Field>
                <FieldLabel htmlFor="create-instance-interval">执行间隔（秒）</FieldLabel>
                <Input
                  id="create-instance-interval"
                  type="number"
                  min="10"
                  placeholder="60"
                  value={form.interval}
                  onChange={event => setForm(current => ({ ...current, interval: event.target.value }))}
                />
              </Field>
            ) : null}
          </FieldGroup>
        </form>

        <DialogFooter>
          <Button type="button" variant="outline" disabled={submitting} onClick={close}>
            取消
          </Button>
          <Button type="submit" form="create-instance-form" disabled={submitting}>
            {submitting ? <Loader2 className="animate-spin" /> : null}
            {submitting ? '创建中...' : form.isTaskMode ? '创建任务' : '创建实例'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
