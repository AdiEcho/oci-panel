import { useEffect, useState } from 'react'
import { Check, Copy, Loader2, Terminal } from 'lucide-react'
import { instanceApi } from '@/api'
import { toast } from '@/lib/toast'
import { copyToClipboard } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle
} from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'

interface CloudShellModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  instanceId: string
  userId: string
}

/** Cloud Shell 连接弹窗：用 SSH 公钥创建 OCI Cloud Shell 连接并展示连接信息。 */
export function CloudShellModal({ open, onOpenChange, instanceId, userId }: CloudShellModalProps) {
  const [creating, setCreating] = useState(false)
  const [publicKey, setPublicKey] = useState('')
  const [result, setResult] = useState({ connectionId: '', connectionString: '' })

  useEffect(() => {
    if (open) {
      setPublicKey('')
      setResult({ connectionId: '', connectionString: '' })
    }
  }, [open])

  const copyText = async (text: string) => {
    try {
      await copyToClipboard(text)
      toast.success('已复制到剪贴板')
    } catch {
      toast.error('复制失败')
    }
  }

  const createCloudShell = async () => {
    if (!publicKey.trim()) {
      toast.warning('请输入SSH公钥')
      return
    }
    setCreating(true)
    try {
      const response = await instanceApi.createCloudShell({
        userId,
        instanceId,
        publicKey
      })
      if (response.data) {
        setResult({
          connectionId: response.data.connectionId || '',
          connectionString: response.data.connectionString || ''
        })
        toast.success('Cloud Shell连接创建成功')
      }
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '创建失败')
    } finally {
      setCreating(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Terminal className="size-4 text-primary" />
            Cloud Shell 连接
          </DialogTitle>
          <DialogDescription>使用 SSH 公钥创建 OCI Cloud Shell 连接，创建后可用 SSH 客户端接入。</DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <div className="rounded-lg border border-info/25 bg-info/10 p-3 text-[12.5px] text-info">
            请提供SSH公钥以创建Cloud Shell连接
          </div>

          {!result.connectionString ? (
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="cloud-shell-public-key">SSH 公钥</FieldLabel>
                <Textarea
                  id="cloud-shell-public-key"
                  rows={5}
                  className="font-mono text-[12px]"
                  placeholder="ssh-rsa AAAA…"
                  value={publicKey}
                  onChange={event => setPublicKey(event.target.value)}
                />
                <FieldDescription>粘贴您的 SSH 公钥（通常位于 ~/.ssh/id_rsa.pub）</FieldDescription>
              </Field>
            </FieldGroup>
          ) : (
            <div className="space-y-4">
              <Field>
                <FieldLabel htmlFor="cloud-shell-connection-id">连接ID</FieldLabel>
                <div className="flex gap-2">
                  <Input
                    id="cloud-shell-connection-id"
                    className="flex-1 font-mono text-[12px]"
                    value={result.connectionId}
                    readOnly
                  />
                  <Button
                    variant="outline"
                    size="icon-sm"
                    aria-label="复制连接ID"
                    title="复制连接ID"
                    onClick={() => void copyText(result.connectionId)}
                  >
                    <Copy />
                  </Button>
                </div>
              </Field>

              <Field>
                <FieldLabel htmlFor="cloud-shell-connection-string">连接字符串</FieldLabel>
                <div className="flex gap-2">
                  <Input
                    id="cloud-shell-connection-string"
                    className="flex-1 font-mono text-[12px]"
                    value={result.connectionString}
                    readOnly
                  />
                  <Button
                    variant="outline"
                    size="icon-sm"
                    aria-label="复制连接字符串"
                    title="复制连接字符串"
                    onClick={() => void copyText(result.connectionString)}
                  >
                    <Copy />
                  </Button>
                </div>
              </Field>

              <div className="flex items-center gap-2 rounded-lg border border-success/30 bg-success/10 p-3 text-[12.5px] text-success">
                <Check className="size-4" />
                连接创建成功！请使用SSH客户端连接。
              </div>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            关闭
          </Button>
          {!result.connectionString ? (
            <Button
              disabled={creating || !publicKey.trim()}
              onClick={() => void createCloudShell()}
            >
              {creating ? <Loader2 className="animate-spin" /> : null}
              {creating ? '创建中...' : '创建连接'}
            </Button>
          ) : null}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
