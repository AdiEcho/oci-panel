import {
  AlertTriangle,
  Copy,
  Globe,
  Play,
  RotateCcw,
  Server,
  Settings,
  Square,
  Terminal,
  Trash2,
  Zap
} from 'lucide-react'
import { Badge, type Tone } from '@/components/ui/status-badge'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { copyToClipboard } from '@/lib/utils'
import { toast } from '@/lib/toast'
import { useConfirm } from '../confirm'
import type { Instance } from '../../types'

interface InstancesTabProps {
  instances: Instance[]
  loading: boolean
  actionLoading: Record<string, boolean>
  onControl: (instanceId: string, action: string) => void
  onTerminate: (instanceId: string) => void
  onChangeIp: (instanceId: string) => void
  onEdit: (instance: Instance) => void
  onCloudShell: (instanceId: string) => void
}

const stateTone = (state: string): Tone =>
  state === 'RUNNING' ? 'success' : state === 'STOPPED' ? 'danger' : 'warning'

async function copyText(text: string, label: string) {
  try {
    await copyToClipboard(text)
    toast.success(`${label}已复制`)
  } catch {
    toast.error('复制失败，请手动复制')
  }
}

async function copySsh(instance: Instance) {
  const bw = instance.bandwidth500
  if (bw?.enabled && bw.accessIp) {
    let port = 22
    if (bw.endpoints && bw.endpoints.length > 0) {
      const sshEp = bw.endpoints.find(e => e.id === 'ssh' || e.backendPort === 22) ?? bw.endpoints[0]
      if (sshEp && sshEp.listenPort > 0) port = sshEp.listenPort
    }
    const cmd = port === 22 ? `ssh root@${bw.accessIp}` : `ssh -p ${port} root@${bw.accessIp}`
    await copyText(cmd, 'SSH 命令')
    return
  }

  const primaryIp = instance.publicIps?.[0]
  if (primaryIp) {
    await copyText(`ssh root@${primaryIp}`, 'SSH 命令')
  } else {
    toast.warning('实例暂无可用公网 IP')
  }
}

function SpecTile({ label, value, mono }: { label: string; value: React.ReactNode; mono?: boolean }) {
  return (
    <div className="rounded-lg border border-border bg-muted/40 px-3 py-2.5">
      <span className="mb-1 block text-[11.5px] font-medium text-muted-foreground">{label}</span>
      <span className={mono ? 'font-mono text-[12.5px] text-foreground' : 'font-medium text-foreground'}>{value}</span>
    </div>
  )
}

/** 配置详情「实例列表」标签页：实例卡片、状态、500Mbps 访问入口与生命周期动作。 */
export function InstancesTab(props: InstancesTabProps) {
  const { instances, loading, actionLoading, onControl, onTerminate, onChangeIp, onEdit, onCloudShell } = props
  const [confirm, confirmDialog] = useConfirm()

  const handleChangeIpClick = async (instance: Instance) => {
    if (instance.bandwidth500?.enabled) {
      const ok = await confirm(
        '提示：当前实例已启用 500Mbps，主访问入口为负载均衡器(NLB)公网地址。更改此处的网卡IP不会改变 NLB 的访问入口，确定继续更改实例网卡IP吗？'
      )
      if (!ok) return
    }
    onChangeIp(instance.id)
  }

  let content: React.ReactNode
  if (loading) {
    content = (
      <div className="flex items-center justify-center py-12">
        <Spinner aria-label="加载中" />
      </div>
    )
  } else if (instances.length === 0) {
    content = (
      <Empty>
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <Server />
          </EmptyMedia>
          <EmptyTitle>暂无实例</EmptyTitle>
          <EmptyDescription>该配置下还没有创建实例。</EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  } else {
    content = (
      <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
        {instances.map(instance => {
          const bw = instance.bandwidth500
          const busy = actionLoading[instance.id] === true
          return (
            <section key={instance.id} className="overflow-hidden rounded-xl border border-border bg-card">
              <header className="flex items-start justify-between gap-4 border-b border-border px-4 py-3.5">
                <div className="min-w-0 flex-1">
                  <h4 className="truncate text-[13.5px] font-medium text-foreground">{instance.displayName}</h4>
                  <p className="mt-0.5 truncate font-mono text-[11.5px] text-muted-foreground">{instance.id}</p>
                </div>
                <Badge tone={stateTone(instance.state)} dot className="shrink-0 font-mono">
                  {instance.state}
                </Badge>
              </header>

              <div className="grid grid-cols-2 gap-2.5 p-4 text-[13px]">
                <SpecTile label="规格" value={<span className="font-mono text-[12px]">{instance.shape}</span>} />
                <SpecTile label="CPU / 内存" mono value={`${instance.ocpus}核 / ${instance.memory}GB`} />
                <SpecTile label="引导卷" mono value={`${instance.bootVolumeSize || '-'} GB`} />
                <SpecTile label="区域" value={<span className="font-mono text-[12px]">{instance.region}</span>} />

                {bw?.enabled && bw.accessIp ? (
                  <div className="col-span-2 space-y-2 rounded-lg border border-primary/30 bg-primary/5 p-3">
                    <div className="flex items-center justify-between gap-2">
                      <span className="flex items-center gap-1.5 text-[12px] font-medium text-primary">
                        <Zap className="size-3.5" />
                        访问 IP (500Mbps / NLB)
                      </span>
                      <Badge tone="success">{bw.mode === 'shared-ports' ? '共享 NLB' : '独享 NLB'}</Badge>
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="break-all font-mono text-[13px] font-medium text-foreground">{bw.accessIp}</span>
                      <div className="flex shrink-0 items-center gap-1.5">
                        <Button size="sm" variant="outline" onClick={() => void copyText(bw.accessIp ?? '', 'NLB IP')}>
                          <Copy />
                          复制IP
                        </Button>
                        <Button size="sm" variant="outline" onClick={() => void copySsh(instance)}>
                          <Terminal />
                          复制SSH
                        </Button>
                      </div>
                    </div>
                    {bw.mode === 'shared-ports' && bw.endpoints && bw.endpoints.length > 0 ? (
                      <div className="flex flex-wrap items-center gap-1.5 pt-1 text-[11px]">
                        <span className="text-muted-foreground">端口映射:</span>
                        {bw.endpoints.map(ep => (
                          <span
                            key={ep.id}
                            className="rounded border border-border bg-muted/50 px-1.5 py-0.5 font-mono text-foreground"
                          >
                            {ep.protocol} {ep.listenPort} → {ep.backendPort}
                          </span>
                        ))}
                      </div>
                    ) : (
                      <div className="pt-0.5 text-[11px] text-muted-foreground">TCP/UDP 全端口透明转发 (独享模式)</div>
                    )}
                    <div className="flex items-center justify-between border-t border-border pt-1.5 text-[11px] text-muted-foreground">
                      <span>实例原公网 IP (非当前推荐入口): {instance.publicIps?.join(', ') || '无'}</span>
                    </div>
                  </div>
                ) : bw?.enabled ? (
                  <div className="col-span-2 space-y-1.5 rounded-lg border border-warning/30 bg-warning/10 p-3">
                    <div className="flex items-center justify-between text-[12px] font-medium text-warning">
                      <span className="flex items-center gap-1.5">
                        <Spinner className="size-3.5" aria-label="核验中" />
                        500Mbps 访问地址获取中 / 待核验
                      </span>
                      <Badge tone="warning">已启用</Badge>
                    </div>
                    <p className="text-[11px] text-muted-foreground">当前配置已生效，正在核验外部 NLB 访问地址，请稍候刷新。</p>
                    <div className="text-[11px] text-muted-foreground">
                      实例原公网 IP: {instance.publicIps?.join(', ') || '无'}
                    </div>
                  </div>
                ) : bw?.status === 'enabling' || bw?.status === 'disabling' || bw?.status === 'migrating' ? (
                  <div className="col-span-2 space-y-1.5 rounded-lg border border-info/30 bg-info/10 p-3">
                    <div className="flex items-center justify-between text-[12px] font-medium text-info">
                      <span className="flex items-center gap-1.5">
                        <Spinner className="size-3.5" aria-label="执行中" />
                        500Mbps 任务执行中 ({bw.status})
                      </span>
                      <Badge tone="info">配置中</Badge>
                    </div>
                    <p className="text-[11px] text-muted-foreground">正在与 OCI 云端配置负载均衡器与路由，请稍候...</p>
                    <div className="text-[11px] text-muted-foreground">
                      实例原公网 IP: {instance.publicIps?.join(', ') || '无'}
                    </div>
                  </div>
                ) : bw?.status === 'repair-required' || bw?.status === 'failed' ? (
                  <div className="col-span-2 space-y-2 rounded-lg border border-destructive/30 bg-destructive/10 p-3">
                    <div className="flex items-center justify-between text-[12px] font-medium text-destructive">
                      <span className="flex items-center gap-1.5">
                        <AlertTriangle className="size-3.5" />
                        500Mbps 开启失败 / 配额超限
                      </span>
                      <Badge tone="danger">需关注</Badge>
                    </div>
                    <p
                      className="line-clamp-2 text-[11px] text-muted-foreground"
                      title={bw.actionBlockedReason || bw.lastError}
                    >
                      {bw.actionBlockedReason || bw.lastError || 'NLB 配额超限或云端网络配置异常'}
                    </p>
                    <div className="flex items-center justify-between pt-0.5">
                      <span className="text-[11px] text-muted-foreground">
                        实例原公网 IP: {instance.publicIps?.join(', ') || '无'}
                      </span>
                      <Button size="sm" variant="destructive" onClick={() => onEdit(instance)}>
                        查看并修复
                      </Button>
                    </div>
                  </div>
                ) : (
                  <div className="col-span-2 rounded-lg border border-border bg-muted/40 px-3 py-2.5">
                    <div className="mb-1 flex items-center justify-between">
                      <span className="block text-[11.5px] font-medium text-muted-foreground">实例公网IP</span>
                      {instance.publicIps?.[0] ? (
                        <Button size="sm" variant="outline" onClick={() => void copySsh(instance)}>
                          <Terminal />
                          复制SSH
                        </Button>
                      ) : null}
                    </div>
                    <span className="font-mono text-[13px] font-medium text-foreground">
                      {instance.publicIps?.join(', ') || '无'}
                    </span>
                  </div>
                )}

                {instance.ipv6 ? (
                  <div className="col-span-2 rounded-lg border border-border bg-muted/40 px-3 py-2.5">
                    <span className="mb-1 block text-[11.5px] font-medium text-muted-foreground">IPv6</span>
                    <span className="font-mono text-[12px] text-foreground">{instance.ipv6}</span>
                  </div>
                ) : null}
              </div>

              <div className="flex flex-wrap gap-2 border-t border-border px-4 py-3">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={instance.state === 'RUNNING' || busy}
                  onClick={() => onControl(instance.id, 'START')}
                >
                  <Play />
                  启动
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  className="text-warning"
                  disabled={instance.state !== 'RUNNING' || busy}
                  onClick={() => onControl(instance.id, 'STOP')}
                >
                  <Square />
                  停止
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={instance.state !== 'RUNNING' || busy}
                  onClick={() => onControl(instance.id, 'SOFTRESET')}
                >
                  <RotateCcw />
                  重启
                </Button>
                <Button size="sm" variant="outline" disabled={busy} onClick={() => void handleChangeIpClick(instance)}>
                  <Globe />
                  更改IP
                </Button>
                <Button size="sm" variant="outline" onClick={() => onEdit(instance)}>
                  <Settings />
                  编辑配置
                </Button>
                <Button size="sm" variant="outline" onClick={() => onCloudShell(instance.id)}>
                  <Terminal />
                  Cloud Shell
                </Button>
                <Button
                  size="sm"
                  variant="destructive"
                  disabled={busy}
                  onClick={() => onTerminate(instance.id)}
                >
                  <Trash2 />
                  删除
                </Button>
              </div>
            </section>
          )
        })}
      </div>
    )
  }

  return (
    <>
      {content}
      {confirmDialog}
    </>
  )
}
