import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Copy, KeyRound, Pencil, Plus, Search, Trash2 } from 'lucide-react'
import { keyApi, type KeyItem } from '@/api'
import { toast } from '@/lib/toast'
import { copyToClipboard, debounce, truncateId } from '@/lib/utils'
import { PageHeader } from '@/components/ui/page-header'
import { Panel } from '@/components/ui/panel'
import { Badge } from '@/components/ui/status-badge'
import { Pagination } from '@/components/ui/pagination'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Textarea } from '@/components/ui/textarea'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'

const TYPE_FILTERS = [
  { value: 'all', label: '全部类型' },
  { value: 'standalone', label: '独立上传' },
  { value: 'config', label: '配置关联' }
]

interface FormErrors {
  name?: string
  publicKey?: string
}

function errorMessage(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback
}

export function Keys() {
  const [keys, setKeys] = useState<KeyItem[]>([])
  const [loading, setLoading] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [total, setTotal] = useState(0)
  const [searchText, setSearchText] = useState('')
  const [appliedSearch, setAppliedSearch] = useState('')
  const [filterType, setFilterType] = useState('all')
  const [reloadKey, setReloadKey] = useState(0)

  const [modalOpen, setModalOpen] = useState(false)
  const [editingKey, setEditingKey] = useState<KeyItem | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [name, setName] = useState('')
  const [publicKey, setPublicKey] = useState('')
  const [errors, setErrors] = useState<FormErrors>({})

  const [deleteTarget, setDeleteTarget] = useState<KeyItem | null>(null)
  const [deleting, setDeleting] = useState(false)

  useEffect(() => {
    let active = true
    setLoading(true)
    keyApi
      .list({ page, pageSize, name: appliedSearch, keyType: filterType === 'all' ? '' : filterType })
      .then(response => {
        if (!active) return
        setKeys(response.data.list || [])
        setTotal(response.data.total)
        setPage(response.data.page)
      })
      .catch((error: unknown) => {
        if (!active) return
        toast.error(errorMessage(error, '加载失败'))
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [page, pageSize, appliedSearch, filterType, reloadKey])

  const applySearch = useMemo(
    () =>
      debounce((...args: unknown[]) => {
        setAppliedSearch(String(args[0] ?? ''))
        setPage(1)
      }, 300),
    []
  )

  const reload = () => setReloadKey(key => key + 1)

  const openAdd = () => {
    setEditingKey(null)
    setName('')
    setPublicKey('')
    setErrors({})
    setModalOpen(true)
  }

  const closeModal = () => {
    setModalOpen(false)
    setEditingKey(null)
    setName('')
    setPublicKey('')
    setErrors({})
  }

  const editKey = (key: KeyItem) => {
    setEditingKey(key)
    setName(key.name)
    setPublicKey(key.publicKey)
    setErrors({})
    setModalOpen(true)
  }

  const submitForm = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const nextErrors: FormErrors = {}
    if (!name.trim()) nextErrors.name = '请输入密钥名称'
    if (!publicKey.trim()) nextErrors.publicKey = '请输入公钥内容'
    setErrors(nextErrors)
    if (nextErrors.name || nextErrors.publicKey) return

    setSubmitting(true)
    try {
      if (editingKey) {
        await keyApi.update({ id: editingKey.id, name, publicKey })
        toast.success('公钥已更新')
      } else {
        await keyApi.create({ name, publicKey })
        toast.success('公钥已添加')
      }
      closeModal()
      reload()
    } catch (error: unknown) {
      toast.error(errorMessage(error, '操作失败'))
    } finally {
      setSubmitting(false)
    }
  }

  const confirmDelete = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await keyApi.delete([deleteTarget.id])
      toast.success('公钥已删除')
      setDeleteTarget(null)
      if (keys.length === 1 && page > 1) setPage(page - 1)
      else reload()
    } catch (error: unknown) {
      toast.error(errorMessage(error, '删除失败'))
    } finally {
      setDeleting(false)
    }
  }

  const handleCopy = async (text: string) => {
    try {
      await copyToClipboard(text)
      toast.success('已复制到剪贴板')
    } catch {
      toast.error('复制失败')
    }
  }

  return (
    <div className="space-y-5">
      <PageHeader
        title="密钥管理"
        description="登记用于实例登录的 SSH 公钥，创建实例时直接选用。"
        actions={
          <Button size="sm" onClick={openAdd}>
            <Plus />
            添加公钥
          </Button>
        }
      />

      <Panel flush>
        <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-3">
          <InputGroup className="h-8 w-full max-w-[280px]">
            <InputGroupAddon>
              <Search />
            </InputGroupAddon>
            <InputGroupInput
              aria-label="搜索密钥名"
              placeholder="搜索密钥名"
              value={searchText}
              onChange={event => {
                setSearchText(event.target.value)
                applySearch(event.target.value)
              }}
            />
          </InputGroup>

          <Select
            value={filterType}
            onValueChange={value => {
              setFilterType(value)
              setPage(1)
            }}
          >
            <SelectTrigger size="sm" className="w-[128px]" aria-label="按类型筛选">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {TYPE_FILTERS.map(item => (
                <SelectItem key={item.value} value={item.value}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <span className="ml-auto text-[11.5px] text-muted-foreground">
            共 <span className="font-mono text-foreground">{total}</span> 个公钥
          </span>
        </div>

        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>名称</TableHead>
              <TableHead>类型</TableHead>
              <TableHead>公钥</TableHead>
              <TableHead>关联配置</TableHead>
              <TableHead>创建时间</TableHead>
              <TableHead className="text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              Array.from({ length: 4 }).map((_, index) => (
                <TableRow key={index}>
                  <TableCell colSpan={6}>
                    <Skeleton className="h-6 w-full" />
                  </TableCell>
                </TableRow>
              ))
            ) : keys.length === 0 ? (
              <TableRow>
                <TableCell colSpan={6} className="p-0">
                  <Empty className="border-0 py-12">
                    <EmptyHeader>
                      <EmptyMedia variant="icon">
                        <KeyRound />
                      </EmptyMedia>
                      <EmptyTitle>{appliedSearch || filterType !== 'all' ? '没有匹配的公钥' : '还没有公钥'}</EmptyTitle>
                      <EmptyDescription>
                        {appliedSearch || filterType !== 'all' ? '换个关键词或类型再试。' : '添加 SSH 公钥后即可在创建实例时选用。'}
                      </EmptyDescription>
                    </EmptyHeader>
                    {appliedSearch || filterType !== 'all' ? null : (
                      <Button size="sm" onClick={openAdd}>
                        <Plus />
                        添加公钥
                      </Button>
                    )}
                  </Empty>
                </TableCell>
              </TableRow>
            ) : (
              keys.map(key => (
                <TableRow key={key.id}>
                  <TableCell>
                    <div className="flex items-center gap-2 font-medium">
                      <KeyRound className="size-3.5 shrink-0 text-muted-foreground" />
                      <span className="truncate">{key.name}</span>
                    </div>
                  </TableCell>
                  <TableCell>
                    <Badge tone={key.keyType === 'standalone' ? 'info' : 'neutral'}>
                      {key.keyType === 'standalone' ? '独立上传' : '配置关联'}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-1.5">
                      <span
                        className="max-w-[300px] truncate font-mono text-[11.5px] text-muted-foreground"
                        title={key.publicKey}
                      >
                        {truncateId(key.publicKey, 40)}
                      </span>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label="复制公钥"
                        title="复制公钥"
                        onClick={() => void handleCopy(key.publicKey)}
                      >
                        <Copy />
                      </Button>
                    </div>
                  </TableCell>
                  <TableCell className="text-muted-foreground">{key.configName || '-'}</TableCell>
                  <TableCell className="font-mono text-[11.5px] text-muted-foreground">{key.createTime || '-'}</TableCell>
                  <TableCell className="text-right">
                    {key.keyType === 'standalone' ? (
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="icon-sm" aria-label="编辑" title="编辑" onClick={() => editKey(key)}>
                          <Pencil />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="text-muted-foreground hover:text-destructive"
                          aria-label="删除"
                          title="删除"
                          onClick={() => setDeleteTarget(key)}
                        >
                          <Trash2 />
                        </Button>
                      </div>
                    ) : (
                      <span className="text-[11.5px] text-muted-foreground/60">-</span>
                    )}
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>

        {total > 0 ? (
          <div className="border-t border-border">
            <Pagination
              page={page}
              pageSize={pageSize}
              total={total}
              onPage={setPage}
              onPageSize={size => {
                setPageSize(size)
                setPage(1)
              }}
            />
          </div>
        ) : null}
      </Panel>

      <Dialog
        open={modalOpen}
        onOpenChange={open => {
          if (!open) closeModal()
        }}
      >
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[520px]">
          <DialogHeader>
            <DialogTitle>{editingKey ? '编辑公钥' : '添加公钥'}</DialogTitle>
            <DialogDescription>
              {editingKey ? '修改现有 SSH 公钥信息。' : '公钥通常位于本机 ~/.ssh/id_ed25519.pub。'}
            </DialogDescription>
          </DialogHeader>

          <form id="key-form" onSubmit={event => void submitForm(event)} noValidate>
            <FieldGroup>
              <Field data-invalid={Boolean(errors.name)}>
                <FieldLabel htmlFor="key-name">密钥名称</FieldLabel>
                <Input
                  id="key-name"
                  value={name}
                  aria-invalid={Boolean(errors.name)}
                  placeholder="例如：日常运维"
                  onChange={event => setName(event.target.value)}
                />
                {errors.name ? <FieldError>{errors.name}</FieldError> : null}
              </Field>

              <Field data-invalid={Boolean(errors.publicKey)}>
                <FieldLabel htmlFor="key-public">公钥内容</FieldLabel>
                <Textarea
                  id="key-public"
                  rows={6}
                  className="font-mono text-[12px]"
                  value={publicKey}
                  aria-invalid={Boolean(errors.publicKey)}
                  placeholder="ssh-ed25519 AAAA…"
                  onChange={event => setPublicKey(event.target.value)}
                />
                {errors.publicKey ? (
                  <FieldError>{errors.publicKey}</FieldError>
                ) : (
                  <FieldDescription>粘贴完整的公钥字符串，不要包含多余换行。</FieldDescription>
                )}
              </Field>
            </FieldGroup>
          </form>

          <DialogFooter>
            <Button variant="outline" onClick={closeModal} disabled={submitting}>
              取消
            </Button>
            <Button type="submit" form="key-form" disabled={submitting}>
              {submitting ? '提交中' : editingKey ? '保存' : '添加'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={open => {
          if (!open) setDeleteTarget(null)
        }}
        title="删除公钥"
        description={`删除后无法恢复。${deleteTarget ? `密钥名称：${deleteTarget.name}` : ''}`}
        confirmLabel="删除"
        destructive
        loading={deleting}
        onConfirm={() => void confirmDelete()}
      />
    </div>
  )
}
