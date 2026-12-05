import { Edit, HardDrive } from 'lucide-react'
import { Badge } from '@/components/ui/status-badge'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import type { VolumeDetails } from '../types'

interface VolumesTabProps {
  volumes: VolumeDetails[]
  loading: boolean
  onEdit: (volume: VolumeDetails) => void
}

/** 配置详情「引导卷」标签页：引导卷列表与容量/性能信息。 */
export function VolumesTab({ volumes, loading, onEdit }: VolumesTabProps) {
  return (
    <div className="overflow-hidden rounded-lg border border-border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>引导卷</TableHead>
            <TableHead>状态</TableHead>
            <TableHead>磁盘大小</TableHead>
            <TableHead>性能 (VPU/GB)</TableHead>
            <TableHead>附加实例</TableHead>
            <TableHead>可用域</TableHead>
            <TableHead className="text-right">操作</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {loading ? (
            Array.from({ length: 3 }).map((_, index) => (
              <TableRow key={index}>
                <TableCell colSpan={7}>
                  <Skeleton className="h-7 w-full" />
                </TableCell>
              </TableRow>
            ))
          ) : volumes.length === 0 ? (
            <TableRow>
              <TableCell colSpan={7} className="p-0">
                <Empty className="border-0 py-14">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <HardDrive />
                    </EmptyMedia>
                    <EmptyTitle>暂无引导卷</EmptyTitle>
                    <EmptyDescription>该配置下还没有可管理的引导卷。</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              </TableCell>
            </TableRow>
          ) : (
            volumes.map(volume => (
              <TableRow key={volume.id}>
                <TableCell>
                  <div className="flex min-w-0 items-center gap-3">
                    <div className="grid size-8 shrink-0 place-items-center rounded-lg bg-muted text-muted-foreground">
                      <HardDrive className="size-4" />
                    </div>
                    <div className="min-w-0">
                      <p className="truncate text-[12.5px] font-medium text-foreground">{volume.displayName}</p>
                      <p className="truncate font-mono text-[11px] text-muted-foreground">
                        {volume.id.substring(0, 40)}...
                      </p>
                    </div>
                  </div>
                </TableCell>
                <TableCell>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge tone={volume.attached ? 'success' : 'warning'}>
                      {volume.attached ? '已附加' : '未附加'}
                    </Badge>
                    <Badge tone={volume.state === 'AVAILABLE' ? 'success' : 'warning'} className="font-mono">
                      {volume.state ?? '-'}
                    </Badge>
                  </div>
                </TableCell>
                <TableCell className="font-mono text-[12px]">{volume.sizeInGBs} GB</TableCell>
                <TableCell className="font-mono text-[12px]">{volume.vpusPerGB || 10}</TableCell>
                <TableCell>
                  {volume.instanceName ? (
                    <span className="text-[12px] font-medium text-primary">{volume.instanceName}</span>
                  ) : (
                    <span className="text-[12px] text-muted-foreground">-</span>
                  )}
                </TableCell>
                <TableCell className="font-mono text-[12px]">
                  {volume.availabilityDomain?.split(':').pop() || '-'}
                </TableCell>
                <TableCell className="text-right">
                  <Button size="sm" variant="outline" onClick={() => onEdit(volume)}>
                    <Edit />
                    编辑
                  </Button>
                </TableCell>
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
    </div>
  )
}
