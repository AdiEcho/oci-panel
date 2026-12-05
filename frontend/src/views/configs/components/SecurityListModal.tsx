import { useCallback, useEffect, useState } from 'react'
import { Plus, Shield, Trash2, Unlock } from 'lucide-react'
import { vcnApi, type AddSecurityRuleReq, type SecurityListData, type SecurityRule } from '@/api'
import { toast } from '@/lib/toast'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Badge } from '@/components/ui/status-badge'
import { Panel } from '@/components/ui/panel'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Skeleton } from '@/components/ui/skeleton'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Spinner } from '@/components/ui/spinner'
import { useConfirm } from './confirm'
import type { VcnDetails } from './types'

interface SecurityListModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  vcn: VcnDetails | null
  userId: string
  onRefresh: () => void
}

const PROTOCOLS = [
  { value: 'all', label: '所有协议' },
  { value: '6', label: 'TCP' },
  { value: '17', label: 'UDP' },
  { value: '1', label: 'ICMP' }
]

const formatPortRange = (rule: SecurityRule) => {
  if (rule.protocolName === '所有协议' || rule.protocolName === 'all') return '所有'
  if (rule.protocolName === 'ICMP' || rule.protocolName === 'ICMPv6') {
    if (rule.icmpType !== undefined && rule.icmpType !== null) {
      return `Type: ${rule.icmpType}${
        rule.icmpCode !== undefined && rule.icmpCode !== null ? ', Code: ' + rule.icmpCode : ''
      }`
    }
    return '所有'
  }
  // 后端字段为 portRangeMin/portRangeMax，旧字段 portMin/portMax 仅作兼容回退
  const portMin = rule.portRangeMin ?? rule.portMin
  const portMax = rule.portRangeMax ?? rule.portMax
  if (portMin && portMax) {
    if (portMin === portMax) return String(portMin)
    return `${portMin}-${portMax}`
  }
  return '所有'
}

const toPortNumber = (value: string): number => (value.trim() === '' ? Number.NaN : Number(value))
const isValidPort = (value: number) => Number.isInteger(value) && value >= 1 && value <= 65535

function RuleTable({
  title,
  tag,
  direction,
  rules,
  sourceLabel,
  emptyTitle,
  loading,
  onAdd
}: {
  title: string
  tag: string
  direction: 'ingress' | 'egress'
  rules: SecurityRule[]
  sourceLabel: string
  emptyTitle: string
  loading: boolean
  onAdd: (direction: 'ingress' | 'egress') => void
}) {
  return (
    <Panel
      flush
      title={
        <span className="text-[13px] font-medium text-foreground">
          {title} <span className="ml-1.5 font-mono text-[11px] text-muted-foreground">{tag}</span>
        </span>
      }
      actions={
        <Button size="sm" variant="outline" onClick={() => onAdd(direction)}>
          <Plus />
          添加规则
        </Button>
      }
    >
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>协议</TableHead>
            <TableHead>{sourceLabel}</TableHead>
            <TableHead>端口</TableHead>
            <TableHead>描述</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {loading ? (
            Array.from({ length: 3 }).map((_, index) => (
              <TableRow key={index}>
                <TableCell colSpan={4}>
                  <Skeleton className="h-6 w-full" />
                </TableCell>
              </TableRow>
            ))
          ) : rules.length === 0 ? (
            <TableRow>
              <TableCell colSpan={4} className="p-0">
                <Empty className="border-0 py-10">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <Shield />
                    </EmptyMedia>
                    <EmptyTitle>{emptyTitle}</EmptyTitle>
                    <EmptyDescription>{
                      `点击「添加规则」为${direction === 'ingress' ? '入站' : '出站'}流量配置放行策略。`
                    }</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              </TableCell>
            </TableRow>
          ) : (
            rules.map((rule, index) => (
              <TableRow key={`${direction}-${rule.protocol ?? ''}-${index}`}>
                <TableCell>
                  <Badge tone="info">{rule.protocolName || rule.protocol || '-'}</Badge>
                </TableCell>
                <TableCell className="font-mono text-[11.5px] text-foreground">
                  {direction === 'ingress' ? rule.source || '-' : rule.destination || '-'}
                </TableCell>
                <TableCell className="font-mono text-[12px] text-foreground">{formatPortRange(rule)}</TableCell>
                <TableCell className="text-muted-foreground">{rule.description || '-'}</TableCell>
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
    </Panel>
  )
}

/** 安全列表：查看/添加入站与出站规则、放行所有规则、删除 VCN。 */
export function SecurityListModal({ open, onOpenChange, vcn, userId, onRefresh }: SecurityListModalProps) {
  const [loading, setLoading] = useState(false)
  const [releasing, setReleasing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [addingRule, setAddingRule] = useState(false)
  const [showAddRuleModal, setShowAddRuleModal] = useState(false)
  const [securityList, setSecurityList] = useState<SecurityListData | null>(null)
  const [addRuleForm, setAddRuleForm] = useState({
    isIngress: true,
    protocol: 'all',
    cidr: '0.0.0.0/0',
    portMin: '1',
    portMax: '65535',
    description: ''
  })
  const [confirm, confirmDialog] = useConfirm()

  const requireVcn = (): VcnDetails | null => {
    if (!vcn?.id) {
      toast.warning('未选择 VCN，请先关闭弹窗并从 VCN 列表重新打开安全列表')
      return null
    }
    return vcn
  }

  const loadSecurityList = useCallback(async () => {
    if (!vcn?.id) {
      requireVcn()
      return
    }
    setLoading(true)
    try {
      const response = await vcnApi.securityList({ configId: userId, vcnId: vcn.id })
      setSecurityList(response.data)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '获取安全列表失败')
    } finally {
      setLoading(false)
    }
  }, [userId, vcn])

  useEffect(() => {
    if (!open) return
    void loadSecurityList()
  }, [open, loadSecurityList])

  const openAddRuleForm = (direction: 'ingress' | 'egress') => {
    if (!requireVcn()) return
    setAddRuleForm({
      isIngress: direction === 'ingress',
      protocol: 'all',
      cidr: '0.0.0.0/0',
      portMin: '1',
      portMax: '65535',
      description: ''
    })
    setShowAddRuleModal(true)
  }

  const portMinValue = toPortNumber(addRuleForm.portMin)
  const portMaxValue = toPortNumber(addRuleForm.portMax)
  const usesPorts = addRuleForm.protocol === '6' || addRuleForm.protocol === '17'
  const allPortsSelected = usesPorts && portMinValue === 1 && portMaxValue === 65535

  const submitAddRule = async () => {
    if (!addRuleForm.cidr) {
      toast.warning('请输入CIDR地址')
      return
    }
    if (usesPorts && !allPortsSelected && (!isValidPort(portMinValue) || !isValidPort(portMaxValue) || portMinValue > portMaxValue)) {
      toast.warning('端口范围无效：请输入 1-65535 的整数，且最小端口不能大于最大端口')
      return
    }
    const current = requireVcn()
    if (!current) return
    setAddingRule(true)
    try {
      const protocol = allPortsSelected ? 'all' : addRuleForm.protocol
      const params: AddSecurityRuleReq = {
        configId: userId,
        vcnId: current.id,
        isIngress: addRuleForm.isIngress,
        protocol,
        description: addRuleForm.description || undefined
      }
      if (protocol === '6' || protocol === '17') {
        params.portMin = portMinValue
        params.portMax = portMaxValue
      }
      if (addRuleForm.isIngress) {
        params.source = addRuleForm.cidr
      } else {
        params.destination = addRuleForm.cidr
      }
      await vcnApi.addSecurityRule(params)
      toast.success('安全规则添加成功')
      setShowAddRuleModal(false)
      await loadSecurityList()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '添加失败')
    } finally {
      setAddingRule(false)
    }
  }

  const releaseAllRules = async () => {
    const ok = await confirm('确定要放行所有规则吗？这将允许所有入站和出站流量。')
    if (!ok) return
    const current = requireVcn()
    if (!current) return
    setReleasing(true)
    try {
      await vcnApi.releaseSecurityRules({ configId: userId, vcnId: current.id })
      toast.success('安全规则已放行')
      await loadSecurityList()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '放行失败')
    } finally {
      setReleasing(false)
    }
  }

  const deleteVcn = async () => {
    const ok = await confirm(
      `确定要删除VCN "${vcn?.displayName}" 吗？此操作将删除VCN及其所有子网、网关等资源，且不可恢复！`,
      { confirmLabel: '删除', destructive: true }
    )
    if (!ok) return
    const current = requireVcn()
    if (!current) return
    setDeleting(true)
    try {
      await vcnApi.delete({ configId: userId, vcnId: current.id })
      toast.success('VCN删除成功')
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
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-4xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <Shield className="size-4 text-primary" />
              安全列表 - {vcn?.displayName}
            </DialogTitle>
            <DialogDescription>管理该 VCN 的入站与出站安全规则，也可放行全部流量或删除整个 VCN。</DialogDescription>
          </DialogHeader>

          <div className="space-y-5">
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" disabled={releasing} onClick={() => void releaseAllRules()}>
                {releasing ? <Spinner /> : <Unlock />}
                放行所有规则
              </Button>
              <Button variant="destructive" disabled={deleting} onClick={() => void deleteVcn()}>
                {deleting ? <Spinner /> : <Trash2 />}
                删除VCN
              </Button>
            </div>

            <RuleTable
              title="入站规则"
              tag="INGRESS"
              direction="ingress"
              rules={securityList?.ingressRules ?? []}
              sourceLabel="来源"
              emptyTitle="暂无入站规则"
              loading={loading}
              onAdd={openAddRuleForm}
            />

            <RuleTable
              title="出站规则"
              tag="EGRESS"
              direction="egress"
              rules={securityList?.egressRules ?? []}
              sourceLabel="目标"
              emptyTitle="暂无出站规则"
              loading={loading}
              onAdd={openAddRuleForm}
            />

            {!loading && !securityList ? (
              <p className="text-center text-[12px] text-muted-foreground">暂无安全列表数据</p>
            ) : null}
          </div>

          <DialogFooter>
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              关闭
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={showAddRuleModal} onOpenChange={setShowAddRuleModal}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-md">
          <DialogHeader>
            <DialogTitle>添加{addRuleForm.isIngress ? '入站' : '出站'}规则</DialogTitle>
            <DialogDescription>按协议与 CIDR 放行流量，TCP/UDP 可指定端口范围。</DialogDescription>
          </DialogHeader>

          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="security-rule-protocol">协议</FieldLabel>
              <Select
                value={addRuleForm.protocol}
                onValueChange={value => setAddRuleForm(form => ({ ...form, protocol: value }))}
              >
                <SelectTrigger id="security-rule-protocol" className="w-full" aria-label="协议">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {PROTOCOLS.map(item => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>

            <Field>
              <FieldLabel htmlFor="security-rule-cidr">
                {addRuleForm.isIngress ? '来源 CIDR' : '目标 CIDR'}
              </FieldLabel>
              <Input
                id="security-rule-cidr"
                placeholder="0.0.0.0/0 或 ::/0"
                value={addRuleForm.cidr}
                onChange={event => setAddRuleForm(form => ({ ...form, cidr: event.target.value }))}
              />
            </Field>

            {usesPorts ? (
              <div className="space-y-2">
                <div className="grid grid-cols-2 gap-4">
                  <Field>
                    <FieldLabel htmlFor="security-rule-port-min">端口范围(最小)</FieldLabel>
                    <Input
                      id="security-rule-port-min"
                      type="number"
                      min="1"
                      max="65535"
                      placeholder="1"
                      value={addRuleForm.portMin}
                      onChange={event => setAddRuleForm(form => ({ ...form, portMin: event.target.value }))}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="security-rule-port-max">端口范围(最大)</FieldLabel>
                    <Input
                      id="security-rule-port-max"
                      type="number"
                      min="1"
                      max="65535"
                      placeholder="65535"
                      value={addRuleForm.portMax}
                      onChange={event => setAddRuleForm(form => ({ ...form, portMax: event.target.value }))}
                    />
                  </Field>
                </div>
                {allPortsSelected ? (
                  <FieldDescription>端口 1-65535 将按「所有协议」放行，同时覆盖 UDP 与 ICMP</FieldDescription>
                ) : null}
              </div>
            ) : null}

            <Field>
              <FieldLabel htmlFor="security-rule-description">描述(可选)</FieldLabel>
              <Input
                id="security-rule-description"
                placeholder="规则描述"
                value={addRuleForm.description}
                onChange={event => setAddRuleForm(form => ({ ...form, description: event.target.value }))}
              />
            </Field>
          </FieldGroup>

          <DialogFooter>
            <Button variant="outline" onClick={() => setShowAddRuleModal(false)}>
              取消
            </Button>
            <Button disabled={addingRule} onClick={() => void submitAddRule()}>
              {addingRule ? <Spinner /> : null}
              {addingRule ? '添加中...' : '添加规则'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {confirmDialog}
    </>
  )
}
