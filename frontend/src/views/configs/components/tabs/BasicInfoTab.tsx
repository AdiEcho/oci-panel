import { useEffect, useState } from 'react'
import { Check, Copy, Edit, Settings, X } from 'lucide-react'
import { ociApi, type ConfigDetails } from '@/api'
import { toast } from '@/lib/toast'
import { copyToClipboard } from '@/lib/utils'
import { Badge } from '@/components/ui/status-badge'
import { Panel } from '@/components/ui/panel'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Spinner } from '@/components/ui/spinner'
import type { TenantDetails } from '../types'

interface BasicInfoTabProps {
  configDetails: ConfigDetails
  tenant: TenantDetails | null
  loading: boolean
}

function InfoBlock({ label, children, className }: { label: string; children: React.ReactNode; className?: string }) {
  return (
    <div className={className}>
      <p className="text-[11.5px] font-medium text-muted-foreground">{label}</p>
      <div className="mt-1 min-w-0">{children}</div>
    </div>
  )
}

/** 配置详情「基本信息」标签页：配置与租户信息卡片，含密码过期时间就地编辑。 */
export function BasicInfoTab({ configDetails, tenant, loading }: BasicInfoTabProps) {
  const [editingPasswordExpiry, setEditingPasswordExpiry] = useState(false)
  const [passwordExpiry, setPasswordExpiry] = useState(0)
  const [passwordExpiryInput, setPasswordExpiryInput] = useState('0')
  const [updatingPasswordExpiry, setUpdatingPasswordExpiry] = useState(false)

  useEffect(() => {
    setPasswordExpiry(tenant?.passwordExpiresAfter ?? 0)
  }, [tenant])

  const copyTenantId = async (text: string) => {
    try {
      await copyToClipboard(text)
      toast.success('已复制到剪贴板')
    } catch {
      toast.error('复制失败')
    }
  }

  const startEditPasswordExpiry = () => {
    setPasswordExpiryInput(String(passwordExpiry))
    setEditingPasswordExpiry(true)
  }

  const savePasswordExpiry = async () => {
    const next = Number(passwordExpiryInput) || 0
    setUpdatingPasswordExpiry(true)
    try {
      await ociApi.updatePwdEx({
        cfgId: configDetails.userId,
        passwordExpiresAfter: next
      })
      toast.success('密码过期时间更新成功')
      setPasswordExpiry(next)
      setEditingPasswordExpiry(false)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '更新失败')
    } finally {
      setUpdatingPasswordExpiry(false)
    }
  }

  if (loading) {
    return (
      <Panel>
        <div className="flex items-center justify-center py-8">
          <Spinner aria-label="加载中" />
        </div>
      </Panel>
    )
  }

  return (
    <Panel icon={<Settings className="size-4 text-muted-foreground" />} title="配置与租户信息">
      <div className="grid grid-cols-1 gap-5 text-[13px] md:grid-cols-2">
        <InfoBlock label="配置名称">
          <p className="font-medium text-foreground">{configDetails.username}</p>
        </InfoBlock>

        <InfoBlock label="当前区域">
          <Badge tone="info">{configDetails.region}</Badge>
        </InfoBlock>

        {tenant ? (
          <InfoBlock label="租户名称" className="md:col-span-2">
            <p className="font-medium text-foreground">{tenant.name}</p>
          </InfoBlock>
        ) : null}

        {tenant ? (
          <InfoBlock label="租户ID" className="md:col-span-2">
            <div className="flex items-center gap-2 rounded-lg border border-border bg-muted/40 px-3 py-2">
              <code className="min-w-0 flex-1 break-all font-mono text-[12px] text-foreground">{tenant.id}</code>
              <Button
                size="icon-sm"
                variant="outline"
                aria-label="复制租户ID"
                title="复制租户ID"
                onClick={() => void copyTenantId(tenant.id ?? '')}
              >
                <Copy />
              </Button>
            </div>
          </InfoBlock>
        ) : null}

        {tenant ? (
          <InfoBlock label="主区域">
            <p className="font-medium text-foreground">{tenant.homeRegionKey}</p>
          </InfoBlock>
        ) : null}

        {tenant?.createTime ? (
          <InfoBlock label="账户创建时间">
            <p className="text-foreground">{tenant.createTime}</p>
          </InfoBlock>
        ) : null}

        <InfoBlock label="用户ID" className="md:col-span-2">
          <div className="rounded-lg border border-border bg-muted/40 px-3 py-2">
            <code className="break-all font-mono text-[12px] text-foreground">{configDetails.userId}</code>
          </div>
        </InfoBlock>

        <InfoBlock label="密钥文件">
          <p className="text-[13px] text-foreground">{configDetails.keyPath}</p>
        </InfoBlock>
      </div>

      {tenant ? (
        <div className="mt-6 border-t border-border pt-6">
          <Field>
            <FieldLabel>密码过期时间</FieldLabel>
            <div className="flex items-center gap-2">
              {editingPasswordExpiry ? (
                <Input
                  type="number"
                  min="0"
                  className="w-28"
                  placeholder="0"
                  aria-label="密码过期天数"
                  value={passwordExpiryInput}
                  onChange={event => setPasswordExpiryInput(event.target.value)}
                />
              ) : (
                <span className="font-medium text-foreground">
                  {passwordExpiry === 0 ? '永不过期' : `${passwordExpiry} 天`}
                </span>
              )}
              {!editingPasswordExpiry ? (
                <Button
                  size="icon-sm"
                  variant="outline"
                  aria-label="编辑密码过期时间"
                  title="编辑密码过期时间"
                  onClick={startEditPasswordExpiry}
                >
                  <Edit />
                </Button>
              ) : (
                <div className="flex gap-1">
                  <Button
                    size="icon-sm"
                    aria-label="保存密码过期时间"
                    title="保存密码过期时间"
                    disabled={updatingPasswordExpiry}
                    onClick={() => void savePasswordExpiry()}
                  >
                    {updatingPasswordExpiry ? <Spinner className="size-3.5" /> : <Check />}
                  </Button>
                  <Button
                    size="icon-sm"
                    variant="destructive"
                    aria-label="取消编辑密码过期时间"
                    title="取消编辑密码过期时间"
                    disabled={updatingPasswordExpiry}
                    onClick={() => setEditingPasswordExpiry(false)}
                  >
                    <X />
                  </Button>
                </div>
              )}
            </div>
            <FieldDescription className="text-[11.5px]">设置为 0 表示永不过期</FieldDescription>
          </Field>
        </div>
      ) : null}

      {tenant?.regions && tenant.regions.length > 0 ? (
        <div className="mt-6 border-t border-border pt-6">
          <p className="mb-2 text-[11.5px] font-medium text-muted-foreground">订阅区域 ({tenant.regions.length})</p>
          <div className="flex flex-wrap gap-2">
            {tenant.regions.map(region => (
              <Badge key={region} tone="neutral" className="font-mono">
                {region}
              </Badge>
            ))}
          </div>
        </div>
      ) : null}
    </Panel>
  )
}
