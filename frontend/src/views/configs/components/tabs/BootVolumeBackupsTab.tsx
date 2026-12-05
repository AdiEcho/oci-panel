import { useCallback, useEffect, useState } from 'react'
import { Archive, HardDrive, Plus, RotateCcw, Trash2 } from 'lucide-react'
import { backupApi, ociApi, type BootVolumeBackupInfo } from '@/api'
import { toast } from '@/lib/toast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Badge, type Tone } from '@/components/ui/status-badge'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { useConfirm } from '../confirm'
import type { VolumeDetails } from '../types'

interface BootVolumeBackupsTabProps {
  userId: string
  refreshKey?: number
  onLoadingChange: (loading: boolean) => void
}

const ALL_VOLUMES = '__all__'

const shortId = (id?: string) => (id ? `${id.slice(0, 32)}...` : '-')

const stateTone = (state: string): Tone => {
  if (state === 'AVAILABLE' || state === 'ACTIVE') return 'success'
  if (state === 'CREATING' || state === 'UPDATING') return 'warning'
  return 'neutral'
}

function BackupTile({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="rounded-lg bg-muted/40 p-3">
      <span className="mb-1 block text-[11.5px] text-muted-foreground">{label}</span>
      {children}
    </div>
  )
}

/** 配置详情「系统盘备份」标签页：按引导卷筛选备份，支持创建、恢复为新引导卷、删除。 */
export function BootVolumeBackupsTab({ userId, refreshKey, onLoadingChange }: BootVolumeBackupsTabProps) {
  const [backups, setBackups] = useState<BootVolumeBackupInfo[]>([])
  const [volumes, setVolumes] = useState<VolumeDetails[]>([])
  const [loading, setLoading] = useState(false)
  const [selectedVolumeId, setSelectedVolumeId] = useState('')

  const [showCreate, setShowCreate] = useState(false)
  const [creating, setCreating] = useState(false)
  const [createForm, setCreateForm] = useState({ bootVolumeId: '', displayName: '', type: 'FULL' })

  const [showRestore, setShowRestore] = useState(false)
  const [restoring, setRestoring] = useState(false)
  const [restoreForm, setRestoreForm] = useState({ backupId: '', displayName: '', availabilityDomain: '' })

  const [confirm, confirmDialog] = useConfirm()

  const currentVolume = volumes.find(v => v.id === selectedVolumeId)

  const load = useCallback(async () => {
    if (!userId) return
    setLoading(true)
    onLoadingChange(true)
    try {
      const [backupRes, volumeRes] = await Promise.allSettled([
        backupApi.list({ configId: userId, bootVolumeId: selectedVolumeId || undefined }),
        ociApi.detailsVolumes({ configId: userId })
      ])
      if (backupRes.status === 'fulfilled') {
        setBackups(backupRes.value.data || [])
      } else {
        setBackups([])
        toast.error(backupRes.reason instanceof Error ? backupRes.reason.message : '加载系统盘备份失败')
      }
      if (volumeRes.status === 'fulfilled') {
        setVolumes((volumeRes.value.data || []) as VolumeDetails[])
      } else {
        toast.error(volumeRes.reason instanceof Error ? volumeRes.reason.message : '加载引导卷失败')
      }
    } finally {
      setLoading(false)
      onLoadingChange(false)
    }
  }, [userId, selectedVolumeId, onLoadingChange])

  useEffect(() => {
    void load()
  }, [load, refreshKey])

  const openCreate = () => {
    setCreateForm({ bootVolumeId: selectedVolumeId, displayName: '', type: 'FULL' })
    setShowCreate(true)
  }

  const submitCreate = async () => {
    if (!createForm.bootVolumeId) {
      toast.warning('请选择需要备份的引导卷')
      return
    }
    setCreating(true)
    try {
      await backupApi.create({
        configId: userId,
        bootVolumeId: createForm.bootVolumeId,
        displayName: createForm.displayName || undefined,
        type: createForm.type
      })
      toast.success('备份创建任务已提交')
      setShowCreate(false)
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '创建备份失败')
    } finally {
      setCreating(false)
    }
  }

  const openRestore = (backup: BootVolumeBackupInfo) => {
    setRestoreForm({
      backupId: backup.id,
      displayName: `${backup.displayName || 'boot-volume'}-restored`,
      availabilityDomain: ''
    })
    setShowRestore(true)
  }

  const submitRestore = async () => {
    setRestoring(true)
    try {
      await backupApi.restore({
        configId: userId,
        backupId: restoreForm.backupId,
        displayName: restoreForm.displayName || undefined,
        availabilityDomain: restoreForm.availabilityDomain || undefined
      })
      toast.success('已提交由备份创建引导卷的任务')
      setShowRestore(false)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '恢复备份失败')
    } finally {
      setRestoring(false)
    }
  }

  const remove = async (backup: BootVolumeBackupInfo) => {
    const ok = await confirm(`确定删除备份「${backup.displayName || backup.id}」？`, {
      confirmLabel: '删除',
      destructive: true
    })
    if (!ok) return
    try {
      await backupApi.delete({ configId: userId, backupId: backup.id })
      toast.success('删除任务已提交')
      await load()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '删除备份失败')
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <Select
            value={selectedVolumeId === '' ? ALL_VOLUMES : selectedVolumeId}
            onValueChange={value => setSelectedVolumeId(value === ALL_VOLUMES ? '' : value)}
          >
            <SelectTrigger className="w-72" aria-label="筛选引导卷">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_VOLUMES}>全部引导卷</SelectItem>
              {volumes.map(volume => (
                <SelectItem key={volume.id} value={volume.id}>
                  {volume.displayName || volume.id}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {currentVolume ? (
            <span className="text-[11.5px] text-muted-foreground">
              {currentVolume.sizeInGBs} GB · {String(currentVolume.availabilityDomain || '').split(':').pop()}
            </span>
          ) : null}
        </div>
        <Button size="sm" onClick={openCreate}>
          <Plus />
          创建备份
        </Button>
      </div>

      {loading ? (
        <div className="flex items-center justify-center py-12">
          <Spinner aria-label="加载中" />
        </div>
      ) : backups.length === 0 ? (
        <Empty className="border-0 py-14">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <Archive />
            </EmptyMedia>
            <EmptyTitle>暂无系统盘备份</EmptyTitle>
            <EmptyDescription>创建系统盘备份后，可在列表中恢复为新引导卷或删除。</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <div className="space-y-3">
          {backups.map(backup => (
            <section key={backup.id} className="rounded-xl border border-border bg-card p-4">
              <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
                <div className="flex min-w-0 items-center gap-3">
                  <div className="grid size-9 shrink-0 place-items-center rounded-lg border border-border bg-muted/40">
                    <Archive className="size-4 text-muted-foreground" />
                  </div>
                  <div className="min-w-0">
                    <h4 className="truncate text-[13.5px] font-medium text-foreground">
                      {backup.displayName || '(未命名备份)'}
                    </h4>
                    <p className="font-mono text-[11px] text-muted-foreground">{shortId(backup.id)}</p>
                  </div>
                </div>
                <div className="flex shrink-0 flex-wrap items-center gap-2">
                  <Badge tone={stateTone(backup.lifecycleState)} className="font-mono">
                    {backup.lifecycleState}
                  </Badge>
                  <Badge tone="neutral" className="font-mono">
                    {backup.type}
                  </Badge>
                  <Button size="sm" variant="outline" onClick={() => openRestore(backup)}>
                    <RotateCcw />
                    恢复
                  </Button>
                  <Button size="sm" variant="destructive" onClick={() => void remove(backup)}>
                    <Trash2 />
                    删除
                  </Button>
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
                <BackupTile label="备份大小">
                  <span className="font-mono text-[13px] font-medium text-foreground">{backup.sizeInGBs} GB</span>
                </BackupTile>
                <BackupTile label="增量大小">
                  <span className="font-mono text-[13px] font-medium text-foreground">
                    {backup.uniqueSizeInGBs || 0} GB
                  </span>
                </BackupTile>
                <BackupTile label="源引导卷">
                  <span className="font-mono text-[12px] text-foreground">{shortId(backup.bootVolumeId)}</span>
                </BackupTile>
                <BackupTile label="创建时间">
                  <span className="font-mono text-[12px] text-foreground">{backup.timeCreated || '-'}</span>
                </BackupTile>
              </div>
            </section>
          ))}
        </div>
      )}

      <Dialog open={showCreate} onOpenChange={setShowCreate}>
        <DialogContent className="sm:max-w-[560px]">
          <DialogHeader>
            <DialogTitle>创建系统盘备份</DialogTitle>
            <DialogDescription>为选定的引导卷创建完全或增量备份。</DialogDescription>
          </DialogHeader>

          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="boot-backup-volume">引导卷</FieldLabel>
              <Select
                value={createForm.bootVolumeId}
                onValueChange={value => setCreateForm(form => ({ ...form, bootVolumeId: value }))}
              >
                <SelectTrigger id="boot-backup-volume" className="w-full" aria-label="引导卷">
                  <SelectValue placeholder="请选择引导卷" />
                </SelectTrigger>
                <SelectContent>
                  {volumes.map(volume => (
                    <SelectItem key={volume.id} value={volume.id}>
                      {`${volume.displayName || volume.id} (${volume.sizeInGBs} GB)`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {volumes.length === 0 ? (
                <FieldDescription className="flex items-center gap-1">
                  <HardDrive className="size-3" />
                  当前区域没有可用引导卷
                </FieldDescription>
              ) : null}
            </Field>

            <Field>
              <FieldLabel htmlFor="boot-backup-name">备份名称</FieldLabel>
              <Input
                id="boot-backup-name"
                placeholder="留空由 OCI 生成"
                value={createForm.displayName}
                onChange={event => setCreateForm(form => ({ ...form, displayName: event.target.value }))}
              />
            </Field>

            <Field>
              <FieldLabel htmlFor="boot-backup-type">备份类型</FieldLabel>
              <Select
                value={createForm.type}
                onValueChange={value => setCreateForm(form => ({ ...form, type: value }))}
              >
                <SelectTrigger id="boot-backup-type" className="w-full" aria-label="备份类型">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="FULL">完全备份 (FULL)</SelectItem>
                  <SelectItem value="INCREMENTAL">增量备份 (INCREMENTAL)</SelectItem>
                </SelectContent>
              </Select>
              <FieldDescription>增量备份更快、占用更小，但依赖同一卷此前存在完全备份。</FieldDescription>
            </Field>
          </FieldGroup>

          <DialogFooter>
            <Button variant="outline" onClick={() => setShowCreate(false)}>
              取消
            </Button>
            <Button disabled={creating} onClick={() => void submitCreate()}>
              {creating ? <Spinner /> : null}
              创建
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={showRestore} onOpenChange={setShowRestore}>
        <DialogContent className="sm:max-w-[560px]">
          <DialogHeader>
            <DialogTitle>由备份恢复引导卷</DialogTitle>
            <DialogDescription>恢复会创建一块全新的引导卷，不会覆盖现有系统盘。</DialogDescription>
          </DialogHeader>

          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="boot-restore-name">新引导卷名称</FieldLabel>
              <Input
                id="boot-restore-name"
                placeholder="留空自动生成"
                value={restoreForm.displayName}
                onChange={event => setRestoreForm(form => ({ ...form, displayName: event.target.value }))}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="boot-restore-ad">可用域（可选）</FieldLabel>
              <Input
                id="boot-restore-ad"
                placeholder="留空从源引导卷推导，例如 Abcd:xx-REGION-AD-1"
                value={restoreForm.availabilityDomain}
                onChange={event => setRestoreForm(form => ({ ...form, availabilityDomain: event.target.value }))}
              />
            </Field>
          </FieldGroup>

          <DialogFooter>
            <Button variant="outline" onClick={() => setShowRestore(false)}>
              取消
            </Button>
            <Button disabled={restoring} onClick={() => void submitRestore()}>
              {restoring ? <Spinner /> : null}
              恢复
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {confirmDialog}
    </div>
  )
}
