import { cn } from '@/lib/utils'

/** 任务状态 → 中文文案；未知状态原样显示。 */
export const TASK_STATUS_LABEL: Record<string, string> = {
  running: '运行中',
  stopped: '已停止',
  completed: '已完成',
  error: '失败'
}

export function taskStatusLabel(status?: string | null): string {
  if (!status) return '未知'
  return TASK_STATUS_LABEL[status] ?? status
}

/** 状态点颜色，比值语义在 status-badge 的 tone 之外单独需要时使用。 */
export const TASK_STATUS_DOT: Record<string, string> = {
  running: 'bg-success',
  stopped: 'bg-muted-foreground',
  completed: 'bg-info',
  error: 'bg-destructive'
}

/** 日志级别配色。 */
export const LOG_LEVEL_CLASS: Record<string, string> = {
  error: 'text-destructive',
  warn: 'text-warning',
  warning: 'text-warning',
  info: 'text-info',
  debug: cn('text-muted-foreground')
}
