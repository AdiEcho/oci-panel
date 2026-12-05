import { BarChart3, Loader2 } from 'lucide-react'
import type { TrafficData, ValueLabel } from '@/api'
import { Panel } from '@/components/ui/panel'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldLabel } from '@/components/ui/field'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'

export interface TrafficFormState {
  instanceId: string
  vnicId: string
  startTime: string
  endTime: string
}

interface TrafficTabProps {
  form: TrafficFormState
  condition: { instances: ValueLabel[] }
  vnics: ValueLabel[]
  traffic: TrafficData
  loading: boolean
  onFormChange: (patch: Partial<TrafficFormState>) => void
  onQuery: () => void
}

/** Select 不接受空字符串选项，用哨兵值承载「请选择」并在回写时还原为空。 */
const NONE_VALUE = '__none__'

/** 配置详情「流量统计」标签页：按实例/VNIC 与时间范围查询入站/出站流量。 */
export function TrafficTab({ form, condition, vnics, traffic, loading, onFormChange, onQuery }: TrafficTabProps) {
  return (
    <div className="space-y-3">
      <Panel
        icon={<BarChart3 className="size-4 text-muted-foreground" />}
        title="查询条件"
      >
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <Field>
            <FieldLabel>选择实例</FieldLabel>
            <Select
              value={form.instanceId || NONE_VALUE}
              onValueChange={value => onFormChange({ instanceId: value === NONE_VALUE ? '' : value })}
            >
              <SelectTrigger className="w-full" aria-label="选择实例">
                <SelectValue placeholder="请选择实例" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE_VALUE}>请选择实例</SelectItem>
                {condition.instances.map(inst => (
                  <SelectItem key={inst.value} value={inst.value}>
                    {inst.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>

          <Field>
            <FieldLabel>选择VNIC</FieldLabel>
            <Select
              value={form.vnicId || NONE_VALUE}
              onValueChange={value => onFormChange({ vnicId: value === NONE_VALUE ? '' : value })}
              disabled={vnics.length === 0}
            >
              <SelectTrigger className="w-full" aria-label="选择VNIC">
                <SelectValue placeholder="请选择VNIC" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE_VALUE}>请选择VNIC</SelectItem>
                {vnics.map(vnic => (
                  <SelectItem key={vnic.value} value={vnic.value}>
                    {vnic.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>

          <Field>
            <FieldLabel>开始时间</FieldLabel>
            <Input
              aria-label="开始时间"
              placeholder="YYYY-MM-DD HH:mm:ss"
              value={form.startTime}
              onChange={event => onFormChange({ startTime: event.target.value })}
            />
          </Field>

          <Field>
            <FieldLabel>结束时间</FieldLabel>
            <Input
              aria-label="结束时间"
              placeholder="YYYY-MM-DD HH:mm:ss"
              value={form.endTime}
              onChange={event => onFormChange({ endTime: event.target.value })}
            />
          </Field>
        </div>

        <Button className="mt-4" disabled={loading} onClick={onQuery}>
          {loading ? <Loader2 className="animate-spin" /> : null}
          {loading ? '查询中...' : '查询流量'}
        </Button>
      </Panel>

      {loading ? (
        <div className="flex items-center justify-center py-12">
          <Spinner aria-label="加载中" />
        </div>
      ) : traffic.time.length > 0 ? (
        <Panel title="流量数据 (单位: MB)" flush>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>时间</TableHead>
                <TableHead className="text-success">入站 (MB)</TableHead>
                <TableHead className="text-primary">出站 (MB)</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {traffic.time.map((time, index) => (
                <TableRow key={`${time}-${index}`}>
                  <TableCell className="font-mono text-[12px] text-muted-foreground">{time}</TableCell>
                  <TableCell className="font-mono text-[12px] text-success">{traffic.inbound[index] || '0'}</TableCell>
                  <TableCell className="font-mono text-[12px] text-primary">{traffic.outbound[index] || '0'}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Panel>
      ) : (
        <Empty>
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <BarChart3 />
            </EmptyMedia>
            <EmptyTitle>暂无流量数据</EmptyTitle>
            <EmptyDescription>请选择实例和VNIC后查询流量数据</EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}
    </div>
  )
}
