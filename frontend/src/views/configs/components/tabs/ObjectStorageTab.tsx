import { useCallback, useEffect, useRef, useState } from 'react'
import { Box, Download, FolderOpen, Plus, Search, Trash2, Upload } from 'lucide-react'
import { objectStorageApi, type ObjectStorageBucketInfo, type ObjectStorageObjectInfo } from '@/api'
import { toast } from '@/lib/toast'
import { formatFileSize } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Badge } from '@/components/ui/status-badge'
import { Panel } from '@/components/ui/panel'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { useConfirm } from '../confirm'

interface ObjectStorageTabProps {
  userId: string
  refreshKey?: number
  onLoadingChange: (loading: boolean) => void
}

const accessLabel = (value: string) => {
  if (value === 'ObjectRead') return '公共读'
  if (value === 'ObjectReadWithoutList') return '公共读（不可列举）'
  if (value === 'NoPublicAccess') return '私有'
  return value || '-'
}

/** 配置详情「对象存储」标签页：桶管理 + 桶内对象浏览、上传、下载、删除。 */
export function ObjectStorageTab({ userId, refreshKey, onLoadingChange }: ObjectStorageTabProps) {
  const [buckets, setBuckets] = useState<ObjectStorageBucketInfo[]>([])
  const [objects, setObjects] = useState<ObjectStorageObjectInfo[]>([])
  const [loading, setLoading] = useState(false)
  const [loadingObjects, setLoadingObjects] = useState(false)
  const [selectedBucket, setSelectedBucket] = useState('')
  const [prefix, setPrefix] = useState('')
  const prefixRef = useRef('')
  const selectedBucketRef = useRef('')

  const [showCreateBucket, setShowCreateBucket] = useState(false)
  const [creatingBucket, setCreatingBucket] = useState(false)
  const [bucketForm, setBucketForm] = useState({ name: '', storageTier: 'Standard', publicAccessType: 'NoPublicAccess' })

  const [showUpload, setShowUpload] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [uploadForm, setUploadForm] = useState({ objectName: '' })
  const [uploadFile, setUploadFile] = useState<File | null>(null)
  const fileInputRef = useRef<HTMLInputElement | null>(null)

  const [confirm, confirmDialog] = useConfirm()

  useEffect(() => {
    prefixRef.current = prefix
  }, [prefix])

  useEffect(() => {
    selectedBucketRef.current = selectedBucket
  }, [selectedBucket])

  const currentBucket = buckets.find(b => b.name === selectedBucket)

  const loadBuckets = useCallback(async () => {
    if (!userId) return
    setLoading(true)
    onLoadingChange(true)
    try {
      const response = await objectStorageApi.buckets(userId)
      const list = response.data || []
      setBuckets(list)
      const current = selectedBucketRef.current
      if (current && !list.some(b => b.name === current)) {
        setSelectedBucket('')
        setObjects([])
      } else if (!current && list.length > 0) {
        setSelectedBucket(list[0].name)
      }
    } catch (error) {
      setBuckets([])
      toast.error(error instanceof Error ? error.message : '加载存储桶失败')
    } finally {
      setLoading(false)
      onLoadingChange(false)
    }
  }, [userId, onLoadingChange])

  const loadObjects = useCallback(async () => {
    if (!userId || !selectedBucket) {
      setObjects([])
      return
    }
    setLoadingObjects(true)
    try {
      const response = await objectStorageApi.objects({
        configId: userId,
        bucketName: selectedBucket,
        prefix: prefixRef.current.trim() || undefined
      })
      setObjects(response.data || [])
    } catch (error) {
      setObjects([])
      toast.error(error instanceof Error ? error.message : '加载对象列表失败')
    } finally {
      setLoadingObjects(false)
    }
  }, [userId, selectedBucket])

  useEffect(() => {
    void loadBuckets()
  }, [loadBuckets, refreshKey])

  useEffect(() => {
    void loadObjects()
  }, [loadObjects])

  const openCreateBucket = () => {
    setBucketForm({ name: '', storageTier: 'Standard', publicAccessType: 'NoPublicAccess' })
    setShowCreateBucket(true)
  }

  const submitCreateBucket = async () => {
    if (!bucketForm.name.trim()) {
      toast.warning('请输入存储桶名称')
      return
    }
    setCreatingBucket(true)
    try {
      await objectStorageApi.createBucket({
        configId: userId,
        name: bucketForm.name.trim(),
        storageTier: bucketForm.storageTier,
        publicAccessType: bucketForm.publicAccessType
      })
      toast.success('存储桶创建成功')
      setShowCreateBucket(false)
      await loadBuckets()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '创建存储桶失败')
    } finally {
      setCreatingBucket(false)
    }
  }

  const removeBucket = async (bucket: ObjectStorageBucketInfo) => {
    const ok = await confirm(`确定删除存储桶「${bucket.name}」？桶必须为空。`, {
      confirmLabel: '删除',
      destructive: true
    })
    if (!ok) return
    try {
      await objectStorageApi.deleteBucket({ configId: userId, name: bucket.name })
      toast.success('存储桶已删除')
      await loadBuckets()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '删除存储桶失败')
    }
  }

  const openUpload = () => {
    if (!selectedBucket) {
      toast.warning('请先选择存储桶')
      return
    }
    setUploadForm({ objectName: '' })
    setUploadFile(null)
    if (fileInputRef.current) fileInputRef.current.value = ''
    setShowUpload(true)
  }

  const onFileChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0] ?? null
    setUploadFile(file)
    if (file) {
      setUploadForm(form => (form.objectName ? form : { ...form, objectName: file.name }))
    }
  }

  const submitUpload = async () => {
    if (!uploadFile) {
      toast.warning('请选择需要上传的文件')
      return
    }
    setUploading(true)
    try {
      const form = new FormData()
      form.append('configId', userId)
      form.append('bucketName', selectedBucket)
      form.append('objectName', uploadForm.objectName.trim() || uploadFile.name)
      form.append('file', uploadFile)
      await objectStorageApi.upload(form)
      toast.success('上传成功')
      setShowUpload(false)
      await Promise.all([loadObjects(), loadBuckets()])
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '上传失败')
    } finally {
      setUploading(false)
    }
  }

  const openDownload = async (object: ObjectStorageObjectInfo) => {
    try {
      const response = await objectStorageApi.downloadUrl({
        configId: userId,
        bucketName: selectedBucket,
        objectName: object.name
      })
      window.open(response.data.url, '_blank', 'noopener')
      toast.success(`下载链接已生成，有效期至 ${response.data.expires}`)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '生成下载链接失败')
    }
  }

  const removeObject = async (object: ObjectStorageObjectInfo) => {
    const ok = await confirm(`确定删除对象「${object.name}」？`, { confirmLabel: '删除', destructive: true })
    if (!ok) return
    try {
      await objectStorageApi.deleteObject({
        configId: userId,
        bucketName: selectedBucket,
        objectName: object.name
      })
      toast.success('对象已删除')
      await loadObjects()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '删除对象失败')
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <Select value={selectedBucket} onValueChange={setSelectedBucket}>
            <SelectTrigger className="w-72" aria-label="选择存储桶">
              <SelectValue placeholder="选择存储桶" />
            </SelectTrigger>
            <SelectContent>
              {buckets.map(bucket => (
                <SelectItem key={bucket.name} value={bucket.name}>
                  {bucket.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {currentBucket ? (
            <>
              <Badge tone="neutral" className="font-mono">
                {currentBucket.storageTier}
              </Badge>
              <Badge tone="neutral">{accessLabel(currentBucket.publicAccessType)}</Badge>
              <span className="text-[11.5px] text-muted-foreground">
                {currentBucket.approximateCount} 个对象 · {formatFileSize(currentBucket.approximateSize)}
              </span>
            </>
          ) : null}
        </div>
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={openCreateBucket}>
            <Plus />
            创建桶
          </Button>
          <Button size="sm" disabled={!selectedBucket} onClick={openUpload}>
            <Upload />
            上传对象
          </Button>
        </div>
      </div>

      {loading ? (
        <div className="flex items-center justify-center py-12">
          <Spinner aria-label="加载中" />
        </div>
      ) : buckets.length === 0 ? (
        <Empty className="border-0 py-14">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <Box />
            </EmptyMedia>
            <EmptyTitle>暂无存储桶</EmptyTitle>
            <EmptyDescription>创建存储桶后，可在此浏览、上传与下载对象。</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
            {buckets.map(bucket => {
              const selected = selectedBucket === bucket.name
              return (
                <div
                  key={bucket.name}
                  role="button"
                  tabIndex={0}
                  onClick={() => setSelectedBucket(bucket.name)}
                  onKeyDown={event => {
                    if (event.key === 'Enter' || event.key === ' ') {
                      event.preventDefault()
                      setSelectedBucket(bucket.name)
                    }
                  }}
                  className={
                    selected
                      ? 'cursor-pointer rounded-xl border border-primary bg-primary/5 p-4'
                      : 'cursor-pointer rounded-xl border border-border bg-card p-4 transition-colors hover:bg-muted/40'
                  }
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <Box className="size-4 shrink-0 text-primary" />
                      <span className="truncate text-[13px] font-medium text-foreground">{bucket.name}</span>
                    </div>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="text-muted-foreground hover:text-destructive"
                      aria-label={`删除存储桶 ${bucket.name}`}
                      title={`删除存储桶 ${bucket.name}`}
                      onClick={event => {
                        event.stopPropagation()
                        void removeBucket(bucket)
                      }}
                    >
                      <Trash2 />
                    </Button>
                  </div>
                  <div className="mt-2 flex flex-wrap items-center gap-2">
                    <Badge tone="neutral" className="font-mono">
                      {bucket.storageTier}
                    </Badge>
                    <Badge tone="neutral">{accessLabel(bucket.publicAccessType)}</Badge>
                    <span className="text-[11px] text-muted-foreground">
                      {bucket.approximateCount} 对象 / {formatFileSize(bucket.approximateSize)}
                    </span>
                  </div>
                </div>
              )
            })}
          </div>

          <Panel
            flush
            title={
              <span className="flex items-center gap-2">
                <FolderOpen className="size-4 text-primary" />
                {selectedBucket || '对象列表'}
              </span>
            }
            actions={
              <>
                <InputGroup className="w-56">
                  <InputGroupAddon>
                    <Search />
                  </InputGroupAddon>
                  <InputGroupInput
                    aria-label="前缀筛选"
                    placeholder="前缀筛选，如 logs/"
                    value={prefix}
                    onChange={event => setPrefix(event.target.value)}
                    onKeyDown={event => {
                      if (event.key === 'Enter') void loadObjects()
                    }}
                  />
                </InputGroup>
                <Button size="sm" variant="outline" onClick={() => void loadObjects()}>
                  查询
                </Button>
              </>
            }
          >
            {loadingObjects ? (
              <div className="flex items-center justify-center py-8">
                <Spinner aria-label="加载中" />
              </div>
            ) : objects.length === 0 ? (
              <Empty className="border-0 py-10">
                <EmptyHeader>
                  <EmptyMedia variant="icon">
                    <FolderOpen />
                  </EmptyMedia>
                  <EmptyTitle>桶内暂无对象</EmptyTitle>
                  <EmptyDescription>调整前缀筛选，或上传对象到当前存储桶。</EmptyDescription>
                </EmptyHeader>
              </Empty>
            ) : (
              <div className="max-h-[420px] overflow-auto">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>对象</TableHead>
                      <TableHead>大小</TableHead>
                      <TableHead>存储层级</TableHead>
                      <TableHead>修改时间</TableHead>
                      <TableHead className="w-24 text-right">操作</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {objects.map(object => (
                      <TableRow key={object.name}>
                        <TableCell className="font-mono text-[12px] text-foreground">{object.name}</TableCell>
                        <TableCell className="font-mono text-[12px] text-muted-foreground">
                          {formatFileSize(object.size)}
                        </TableCell>
                        <TableCell>
                          <Badge tone="neutral" className="font-mono">
                            {object.storageTier || 'Standard'}
                          </Badge>
                        </TableCell>
                        <TableCell className="font-mono text-[11.5px] text-muted-foreground">
                          {object.timeModified || '-'}
                        </TableCell>
                        <TableCell>
                          <div className="flex justify-end gap-1.5">
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`下载 ${object.name}`}
                              title={`下载 ${object.name}`}
                              onClick={() => void openDownload(object)}
                            >
                              <Download />
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className="text-muted-foreground hover:text-destructive"
                              aria-label={`删除 ${object.name}`}
                              title={`删除 ${object.name}`}
                              onClick={() => void removeObject(object)}
                            >
                              <Trash2 />
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            )}
          </Panel>
        </>
      )}

      <Dialog open={showCreateBucket} onOpenChange={setShowCreateBucket}>
        <DialogContent className="sm:max-w-[560px]">
          <DialogHeader>
            <DialogTitle>创建存储桶</DialogTitle>
            <DialogDescription>存储桶名称需全局唯一，创建后可设置存储层级与访问类型。</DialogDescription>
          </DialogHeader>

          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="bucket-name">存储桶名称</FieldLabel>
              <Input
                id="bucket-name"
                placeholder="小写字母、数字、连字符"
                value={bucketForm.name}
                onChange={event => setBucketForm(form => ({ ...form, name: event.target.value }))}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="bucket-tier">存储层级</FieldLabel>
              <Select
                value={bucketForm.storageTier}
                onValueChange={value => setBucketForm(form => ({ ...form, storageTier: value }))}
              >
                <SelectTrigger id="bucket-tier" className="w-full" aria-label="存储层级">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="Standard">标准 (Standard)</SelectItem>
                  <SelectItem value="Archive">归档 (Archive)</SelectItem>
                </SelectContent>
              </Select>
            </Field>
            <Field>
              <FieldLabel htmlFor="bucket-access">访问类型</FieldLabel>
              <Select
                value={bucketForm.publicAccessType}
                onValueChange={value => setBucketForm(form => ({ ...form, publicAccessType: value }))}
              >
                <SelectTrigger id="bucket-access" className="w-full" aria-label="访问类型">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="NoPublicAccess">私有</SelectItem>
                  <SelectItem value="ObjectRead">公共读</SelectItem>
                  <SelectItem value="ObjectReadWithoutList">公共读（不可列举）</SelectItem>
                </SelectContent>
              </Select>
            </Field>
          </FieldGroup>

          <DialogFooter>
            <Button variant="outline" onClick={() => setShowCreateBucket(false)}>
              取消
            </Button>
            <Button disabled={creatingBucket} onClick={() => void submitCreateBucket()}>
              {creatingBucket ? <Spinner /> : null}
              创建
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={showUpload} onOpenChange={setShowUpload}>
        <DialogContent className="sm:max-w-[560px]">
          <DialogHeader>
            <DialogTitle>上传对象</DialogTitle>
            <DialogDescription>选择本地文件并指定对象名称，上传后会出现在当前前缀下。</DialogDescription>
          </DialogHeader>

          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="upload-bucket">目标存储桶</FieldLabel>
              <Input id="upload-bucket" value={selectedBucket} disabled />
            </Field>
            <Field>
              <FieldLabel htmlFor="upload-file">文件</FieldLabel>
              <Input
                id="upload-file"
                ref={fileInputRef}
                type="file"
                className="text-[12.5px] text-muted-foreground"
                onChange={onFileChange}
              />
              <FieldDescription>单文件上限 512 MB。</FieldDescription>
            </Field>
            <Field>
              <FieldLabel htmlFor="upload-object-name">对象名称</FieldLabel>
              <Input
                id="upload-object-name"
                placeholder="留空使用文件名，可带路径前缀"
                value={uploadForm.objectName}
                onChange={event => setUploadForm({ objectName: event.target.value })}
              />
            </Field>
          </FieldGroup>

          <DialogFooter>
            <Button variant="outline" onClick={() => setShowUpload(false)}>
              取消
            </Button>
            <Button disabled={uploading} onClick={() => void submitUpload()}>
              {uploading ? <Spinner /> : null}
              上传
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {confirmDialog}
    </div>
  )
}
