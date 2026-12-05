import { useEffect, useState } from 'react'
import { AlertTriangle, HardDrive, Loader2, Trash2 } from 'lucide-react'
import { bootVolumeApi } from '@/api'
import { toast } from '@/lib/toast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { useConfirm } from './confirm'
import type { VolumeDetails } from './types'

interface VolumeEditModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  volume: VolumeDetails | null
  userId: string
  onRefresh: () => void
}

const VPU_OPTIONS = [10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120]
const VPU_LABELS: Record<number, string> = {
  10: '平衡性能',
  20: '高性能',
  30: '更高性能',
  40: '高级性能',
  50: '极高性能',
  60: '超高性能',
  70: '顶级性能',
  80: '旗舰性能',
  90: '极致性能',
  100: '最高性能',
  110: '超旗舰',
  120: '极限性能'
}

/** 编辑引导卷：调整容量与 VPU 性能，或删除引导卷。 */
export function VolumeEditModal({ open, onOpenChange, volume, userId, onRefresh }: VolumeEditModalProps) {
  const [updating, setUpdating] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [form, setForm] = useState({
    volumeId: '',
    displayName: '',
    instanceName: '',
    sizeInGBs: '50',
    vpusPerGB: '10',
    originalSize: '50',
    originalVpu: '10'
  })
  const [confirm, confirmDialog] = useConfirm()

  useEffect(() => {
    if (!volume) return
    setForm({
      volumeId: volume.id,
      displayName: volume.displayName,
      instanceName: volume.instanceName || '',
      sizeInGBs: String(volume.sizeInGBs || 50),
      vpusPerGB: String(volume.vpusPerGB || 10),
      originalSize: String(volume.sizeInGBs || 50),
      originalVpu: String(volume.vpusPerGB || 10)
    })
  }, [volume])

  const updateVolumeConfig = async () => {
    if (!form.volumeId) {
      toast.warning('缺少引导卷ID')
      return
    }
    if (Number(form.sizeInGBs) < Number(form.originalSize)) {
      toast.warning('磁盘大小只能增大，不能缩小')
      return
    }
    const ok = await confirm('确定要修改引导卷配置吗？修改可能需要重启实例才能生效。')
    if (!ok) return

    setUpdating(true)
    try {
      await bootVolumeApi.update({
        userId,
        bootVolumeId: form.volumeId,
        sizeInGBs: Number(form.sizeInGBs),
        vpusPerGB: Number(form.vpusPerGB)
      })
      toast.success('引导卷配置更新成功')
      onRefresh()
      onOpenChange(false)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '更新失败')
    } finally {
      setUpdating(false)
    }
  }

  const deleteVolume = async () => {
    if (!form.volumeId) {
      toast.warning('缺少引导卷ID')
      return
    }
    const ok = await confirm(`确定要删除引导卷 "${form.displayName}" 吗？此操作不可恢复！`, {
      confirmLabel: '删除',
      destructive: true
    })
    if (!ok) return

    setDeleting(true)
    try {
      await bootVolumeApi.delete({
        userId,
        bootVolumeId: form.volumeId
      })
      toast.success('引导卷删除成功')
      onRefresh()
      onOpenChange(false)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '删除失败')
    } finally {
      setDeleting(false)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>编辑引导卷</DialogTitle>
            <DialogDescription>调整引导卷容量与读取性能，或删除该引导卷。</DialogDescription>
          </DialogHeader>

          <div className="space-y-3 rounded-lg border border-border bg-muted/30 p-3">
            <div className="flex items-center gap-2.5">
              <HardDrive className="size-4 shrink-0 text-muted-foreground" />
              <div className="min-w-0">
                <p className="truncate text-[13px] font-medium text-foreground">{form.displayName}</p>
                <p className="truncate font-mono text-[11px] text-muted-foreground">{form.volumeId.slice(0, 40)}...</p>
              </div>
            </div>
            {form.instanceName ? (
              <div className="text-[12.5px] text-muted-foreground">
                附加实例:
                <span className="ml-2 text-primary">{form.instanceName}</span>
              </div>
            ) : null}
          </div>

          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="volume-size">磁盘大小 (GB)</FieldLabel>
              <div className="flex items-center gap-3">
                <Input
                  id="volume-size"
                  type="number"
                  min="50"
                  max="32768"
                  className="flex-1"
                  placeholder="输入磁盘大小"
                  value={form.sizeInGBs}
                  onChange={event => setForm(current => ({ ...current, sizeInGBs: event.target.value }))}
                />
                <span className="shrink-0 font-mono text-[11.5px] text-muted-foreground">
                  当前: {form.originalSize} GB
                </span>
              </div>
              <FieldDescription>最小 50GB，最大 32768GB。只能增大，不能缩小。</FieldDescription>
            </Field>

            <Field>
              <FieldLabel htmlFor="volume-vpu">性能 (VPU/GB)</FieldLabel>
              <Select value={form.vpusPerGB} onValueChange={value => setForm(current => ({ ...current, vpusPerGB: value }))}>
                <SelectTrigger id="volume-vpu" className="w-full" aria-label="性能 (VPU/GB)">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {VPU_OPTIONS.map(vpu => (
                    <SelectItem key={vpu} value={String(vpu)}>
                      {vpu} VPU/GB - {VPU_LABELS[vpu]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <FieldDescription>当前: {form.originalVpu} VPU/GB</FieldDescription>
            </Field>
          </FieldGroup>

          <div className="flex items-start gap-2 rounded-lg border border-warning/30 bg-warning/10 p-3">
            <AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" />
            <p className="text-[11.5px] text-warning">
              修改引导卷配置可能需要重启实例才能生效。磁盘大小只能增大，不能缩小。
            </p>
          </div>

          <DialogFooter>
            <div className="flex w-full flex-col gap-2">
              <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
                <Button variant="outline" onClick={() => onOpenChange(false)}>
                  取消
                </Button>
                <Button disabled={updating} onClick={() => void updateVolumeConfig()}>
                  {updating ? <Loader2 className="animate-spin" /> : null}
                  {updating ? '更新中...' : '保存修改'}
                </Button>
              </div>
              <Button variant="destructive" disabled={deleting} onClick={() => void deleteVolume()}>
                {deleting ? <Loader2 className="animate-spin" /> : <Trash2 />}
                {deleting ? '删除中...' : '删除引导卷'}
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      {confirmDialog}
    </>
  )
}
