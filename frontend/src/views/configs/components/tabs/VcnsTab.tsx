import { Network, Plus, Shield } from 'lucide-react'
import { Badge } from '@/components/ui/status-badge'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import type { VcnDetails } from '../types'

interface VcnsTabProps {
  vcns: VcnDetails[]
  loading: boolean
  onSecurity: (vcn: VcnDetails) => void
  onCreate: () => void
}

/** 配置详情「VCN 网络」标签页：VCN、CIDR、子网与安全列表入口。 */
export function VcnsTab({ vcns, loading, onSecurity, onCreate }: VcnsTabProps) {
  return (
    <div className="space-y-4">
      <div className="flex justify-end">
        <Button size="sm" onClick={onCreate}>
          <Plus />
          新建VCN
        </Button>
      </div>

      <div className="overflow-hidden rounded-lg border border-border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>VCN</TableHead>
              <TableHead>子网</TableHead>
              <TableHead>创建时间</TableHead>
              <TableHead>状态</TableHead>
              <TableHead className="text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              Array.from({ length: 3 }).map((_, index) => (
                <TableRow key={index}>
                  <TableCell colSpan={5}>
                    <Skeleton className="h-7 w-full" />
                  </TableCell>
                </TableRow>
              ))
            ) : vcns.length === 0 ? (
              <TableRow>
                <TableCell colSpan={5} className="p-0">
                  <Empty className="border-0 py-14">
                    <EmptyHeader>
                      <EmptyMedia variant="icon">
                        <Network />
                      </EmptyMedia>
                      <EmptyTitle>暂无VCN</EmptyTitle>
                      <EmptyDescription>该配置下还没有创建 VCN。</EmptyDescription>
                    </EmptyHeader>
                    <Button size="sm" onClick={onCreate}>
                      <Plus />
                      新建VCN
                    </Button>
                  </Empty>
                </TableCell>
              </TableRow>
            ) : (
              vcns.map(vcn => (
                <TableRow key={vcn.id}>
                  <TableCell>
                    <div className="flex min-w-0 items-center gap-3">
                      <div className="grid size-8 shrink-0 place-items-center rounded-lg bg-muted text-muted-foreground">
                        <Network className="size-4" />
                      </div>
                      <div className="min-w-0">
                        <p className="truncate text-[12.5px] font-medium text-foreground">{vcn.displayName}</p>
                        <p className="font-mono text-[11px] text-muted-foreground">CIDR: {vcn.cidrBlock || '-'}</p>
                        {vcn.ipv6CidrBlock ? (
                          <p className="font-mono text-[11px] text-muted-foreground">IPv6: {vcn.ipv6CidrBlock}</p>
                        ) : null}
                      </div>
                    </div>
                  </TableCell>
                  <TableCell>
                    {vcn.subnets && vcn.subnets.length > 0 ? (
                      <div className="space-y-1.5 whitespace-normal">
                        <p className="text-[11px] text-muted-foreground">{vcn.subnets.length} 个</p>
                        {vcn.subnets.map(subnet => (
                          <div key={subnet.id} className="flex flex-wrap items-center gap-1.5">
                            <span className="text-[12px] font-medium text-foreground">{subnet.displayName}</span>
                            <Badge tone={subnet.isPublic ? 'success' : 'warning'}>
                              {subnet.isPublic ? '公有' : '私有'}
                            </Badge>
                            <span className="font-mono text-[11px] text-muted-foreground">{subnet.cidrBlock || '-'}</span>
                            {subnet.ipv6CidrBlock ? (
                              <span className="font-mono text-[11px] text-muted-foreground">
                                IPv6: {subnet.ipv6CidrBlock}
                              </span>
                            ) : null}
                          </div>
                        ))}
                      </div>
                    ) : (
                      <span className="text-[12px] text-muted-foreground">-</span>
                    )}
                  </TableCell>
                  <TableCell className="font-mono text-[11.5px] text-muted-foreground">{vcn.createTime || '-'}</TableCell>
                  <TableCell>
                    <Badge tone="success" className="font-mono">
                      {vcn.state ?? '-'}
                    </Badge>
                  </TableCell>
                  <TableCell className="text-right">
                    <Button size="sm" variant="outline" onClick={() => onSecurity(vcn)}>
                      <Shield />
                      安全列表
                    </Button>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
