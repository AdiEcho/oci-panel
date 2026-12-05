import { useEffect, useState } from 'react'
import { Loader2, Network } from 'lucide-react'
import { vcnApi } from '@/api'
import { toast } from '@/lib/toast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'

interface CreateVcnModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  userId: string
  onRefresh: () => void
}

const parseIpv4CidrPrefix = (cidr: string): number | null => {
  const match = cidr.trim().match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/(\d{1,2})$/)
  if (!match) return null
  const octets = match.slice(1, 5).map(Number)
  const prefix = Number(match[5])
  if (octets.some(octet => octet > 255) || prefix < 0 || prefix > 32) return null
  return prefix
}

/** 新建 VCN 弹窗：与新建机器时的自动建网逻辑一致（VCN → Internet 网关 → 0.0.0.0/0 路由 → 公有子网）。 */
export function CreateVcnModal({ open, onOpenChange, userId, onRefresh }: CreateVcnModalProps) {
  const [creating, setCreating] = useState(false)
  const [displayName, setDisplayName] = useState('')
  const [cidrBlock, setCidrBlock] = useState('10.0.0.0/16')
  const [isIpv6Enabled, setIsIpv6Enabled] = useState(true)

  useEffect(() => {
    if (!open) return
    setDisplayName(`oci-panel-vcn-${Date.now().toString().slice(-6)}`)
    setCidrBlock('10.0.0.0/16')
    setIsIpv6Enabled(true)
  }, [open])

  const subnetHint = (() => {
    const cidr = cidrBlock.trim()
    if (!cidr) return '将自动从 VCN 网段切出公有子网'
    const prefix = parseIpv4CidrPrefix(cidr)
    if (prefix === 24) return `VCN 网段 ${cidr}（/24，子网与 VCN 同段）`
    if (prefix !== null && prefix >= 16 && prefix < 24) return `VCN 网段 ${cidr}，将自动切出首个可用 /24 作为公有子网`
    return `VCN 网段 ${cidr}`
  })()

  const submit = async () => {
    if (!displayName.trim()) {
      toast.warning('请输入VCN名称')
      return
    }
    if (!cidrBlock.trim()) {
      toast.warning('请输入CIDR地址')
      return
    }
    setCreating(true)
    try {
      await vcnApi.create({
        configId: userId,
        displayName: displayName.trim(),
        cidrBlock: cidrBlock.trim(),
        isIpv6Enabled
      })
      toast.success('VCN创建成功')
      onRefresh()
      onOpenChange(false)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '创建VCN失败')
    } finally {
      setCreating(false)
    }
  }

  const nameForResources = displayName || 'oci-panel-vcn'

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-[520px]">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Network className="size-4 text-primary" />
            新建VCN
          </DialogTitle>
          <DialogDescription>创建 VCN、Internet 网关、默认路由与公有子网，并可同时启用 IPv6。</DialogDescription>
        </DialogHeader>

        <FieldGroup>
          <Field>
            <FieldLabel htmlFor="vcn-display-name">VCN名称</FieldLabel>
            <Input
              id="vcn-display-name"
              placeholder="oci-panel-vcn"
              value={displayName}
              onChange={event => setDisplayName(event.target.value)}
            />
          </Field>

          <Field>
            <FieldLabel htmlFor="vcn-cidr-block">CIDR 地址块</FieldLabel>
            <Input
              id="vcn-cidr-block"
              className="font-mono"
              placeholder="10.0.0.0/16"
              value={cidrBlock}
              onChange={event => setCidrBlock(event.target.value)}
            />
            <FieldDescription>用于 VCN 网段，配套公有子网会自动从中切分，默认 10.0.0.0/16</FieldDescription>
          </Field>

          <Field orientation="horizontal" className="rounded-lg border border-border p-3">
            <div className="flex-1 space-y-1">
              <FieldLabel htmlFor="vcn-ipv6">启用 IPv6</FieldLabel>
              <FieldDescription>为VCN分配 IPv6 /56，并为子网分配 /64</FieldDescription>
            </div>
            <Switch id="vcn-ipv6" aria-label="启用 IPv6" checked={isIpv6Enabled} onCheckedChange={setIsIpv6Enabled} />
          </Field>

          <div className="space-y-1 rounded-lg border border-border bg-muted/30 p-3 font-mono text-[11px] text-muted-foreground">
            <p className="font-sans text-foreground">将同时创建:</p>
            <p>- Internet 网关 {nameForResources}-igw</p>
            <p>- 默认路由 0.0.0.0/0 与 ::/0 指向该网关</p>
            <p>- 公有子网 {nameForResources}-subnet：{subnetHint}</p>
            {isIpv6Enabled ? <p>- 子网自动分配 IPv6 /64 前缀</p> : null}
            <p>- 安全列表入站放行所有协议（含 UDP/ICMP）与全部端口{isIpv6Enabled ? '，含 IPv6' : ''}</p>
          </div>
        </FieldGroup>

        <DialogFooter>
          <Button variant="outline" disabled={creating} onClick={() => onOpenChange(false)}>
            取消
          </Button>
          <Button type="button" disabled={creating} onClick={() => void submit()}>
            {creating ? <Loader2 className="animate-spin" /> : null}
            {creating ? '创建中...' : '创建'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
