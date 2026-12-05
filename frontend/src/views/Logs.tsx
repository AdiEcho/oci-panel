import { useCallback, useEffect, useRef, useState } from 'react'
import { ArrowDown, Terminal, Trash2, Wifi, WifiOff } from 'lucide-react'
import { sysApi } from '@/api'
import { useAuth } from '@/store/auth'
import { toast } from '@/lib/toast'
import { cn } from '@/lib/utils'
import { PageHeader } from '@/components/ui/page-header'
import { Panel } from '@/components/ui/panel'
import { Badge } from '@/components/ui/status-badge'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { Label } from '@/components/ui/label'

type LogLevel = 'info' | 'error' | 'warning' | 'success'

interface LogEntry {
  id: number
  time: string
  message: string
  type: LogLevel
}

// 日志缓冲上限：实时日志流可能无限增长，超过上限后丢弃最旧的条目，
// 避免 DOM 节点与内存无界膨胀导致页面卡顿。
const MAX_LOG_ENTRIES = 1000

const LEVEL_META: Record<LogLevel, { label: string; className: string }> = {
  success: { label: 'OK', className: 'text-[var(--success)]' },
  error: { label: 'ERR', className: 'text-destructive' },
  warning: { label: 'WARN', className: 'text-[var(--warning)]' },
  info: { label: 'INFO', className: 'text-primary' }
}

export function Logs() {
  const { authenticated } = useAuth()

  const [entries, setEntries] = useState<LogEntry[]>([])
  const [connected, setConnected] = useState(false)
  const [connecting, setConnecting] = useState(false)
  const [autoScroll, setAutoScroll] = useState(true)
  const [atBottom, setAtBottom] = useState(true)

  const consoleRef = useRef<HTMLDivElement | null>(null)
  const socketRef = useRef<WebSocket | null>(null)
  const connectingRef = useRef(false)
  const disposedRef = useRef(false)
  const attemptRef = useRef(0)
  const seqRef = useRef(0)

  const addLog = useCallback((message: string, type: LogLevel = 'info') => {
    const entry: LogEntry = {
      id: seqRef.current++,
      time: new Date().toLocaleTimeString('zh-CN'),
      message,
      type
    }
    setEntries(prev => {
      const next = [...prev, entry]
      return next.length > MAX_LOG_ENTRIES ? next.slice(next.length - MAX_LOG_ENTRIES) : next
    })
  }, [])

  const disconnectWebSocket = useCallback(() => {
    attemptRef.current++
    connectingRef.current = false
    setConnecting(false)
    setConnected(false)
    const socket = socketRef.current
    socketRef.current = null
    if (socket) {
      socket.onopen = null
      socket.onmessage = null
      socket.onerror = null
      socket.onclose = null
      socket.close()
      if (!disposedRef.current) addLog('WebSocket 连接已断开', 'warning')
    }
  }, [addLog])

  const connectWebSocket = useCallback(async () => {
    if (disposedRef.current || socketRef.current || connectingRef.current) return
    const attempt = ++attemptRef.current
    connectingRef.current = true
    setConnecting(true)
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'

    try {
      if (!authenticated) {
        toast.error('未登录，无法连接日志流')
        return
      }
      const ticketResponse = await sysApi.issueWebSocketTicket()
      if (disposedRef.current || attempt !== attemptRef.current) return
      const wsUrl = `${protocol}//${window.location.host}/ws/logs?ticket=${encodeURIComponent(ticketResponse.data.ticket)}`
      const socket = new WebSocket(wsUrl)
      socketRef.current = socket

      socket.onopen = () => {
        if (socketRef.current !== socket) return
        connectingRef.current = false
        setConnecting(false)
        setConnected(true)
        addLog('WebSocket 连接成功', 'success')
        toast.success('日志连接成功')
      }

      socket.onmessage = event => {
        if (socketRef.current !== socket) return
        addLog(typeof event.data === 'string' ? event.data : String(event.data), 'info')
      }

      socket.onerror = () => {
        if (socketRef.current !== socket) return
        addLog('WebSocket 连接错误', 'error')
        toast.error('WebSocket连接错误')
      }

      socket.onclose = () => {
        if (socketRef.current !== socket) return
        socketRef.current = null
        connectingRef.current = false
        setConnecting(false)
        setConnected(false)
        addLog('WebSocket 连接已断开', 'warning')
      }
    } catch {
      if (!disposedRef.current && attempt === attemptRef.current) toast.error('无法建立WebSocket连接')
    } finally {
      if (attempt === attemptRef.current && !socketRef.current) {
        connectingRef.current = false
        setConnecting(false)
      }
    }
  }, [addLog, authenticated])

  const toggleConnection = () => {
    if (socketRef.current || connectingRef.current) {
      disconnectWebSocket()
      toast.info('已断开连接')
    } else {
      void connectWebSocket()
    }
  }

  const clearLogs = () => {
    setEntries([])
    setAtBottom(true)
    toast.info('日志已清空')
  }

  const scrollToBottom = () => {
    setAutoScroll(true)
    setAtBottom(true)
    const el = consoleRef.current
    if (el) el.scrollTop = el.scrollHeight
  }

  const handleScroll = () => {
    const el = consoleRef.current
    if (!el) return
    const bottom = el.scrollHeight - el.scrollTop - el.clientHeight < 24
    setAtBottom(bottom)
    if (!bottom) setAutoScroll(false)
  }

  useEffect(() => {
    if (!autoScroll) return
    const el = consoleRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [entries, autoScroll])

  useEffect(() => {
    disposedRef.current = false
    return () => {
      disposedRef.current = true
      disconnectWebSocket()
    }
  }, [disconnectWebSocket])

  return (
    <div className="space-y-5">
      <PageHeader
        title="实时日志"
        description="通过 WebSocket 订阅服务端输出，排查任务执行与接口异常。"
        meta={<Badge dot tone={connected ? 'success' : 'neutral'}>{connected ? '已连接' : '未连接'}</Badge>}
        actions={
          <>
            <Button variant="outline" size="sm" onClick={clearLogs}>
              <Trash2 />
              清空
            </Button>
            <Button
              size="sm"
              variant={connected ? 'outline' : 'default'}
              aria-busy={connecting}
              disabled={connecting}
              onClick={toggleConnection}
            >
              {connected ? <WifiOff /> : <Wifi />}
              {connecting ? '连接中' : connected ? '断开' : '连接'}
            </Button>
          </>
        }
      />

      <Panel
        flush
        title={
          <span className="flex items-center gap-2">
            <Terminal className="size-4 text-muted-foreground" />
            控制台输出
          </span>
        }
        actions={
          <div className="flex items-center gap-2">
            <Badge>{entries.length} 条</Badge>
            <span className="font-mono text-[10.5px] tracking-[0.12em] text-muted-foreground">STDOUT</span>
          </div>
        }
      >
        <div className="flex h-[600px] max-h-[calc(100dvh-300px)] flex-col bg-[#06070a]">
          <div
            ref={consoleRef}
            onScroll={handleScroll}
            className="min-h-0 flex-1 overflow-y-auto px-4 py-3 font-mono text-[11.5px] leading-relaxed"
          >
            {entries.length > 0 ? (
              entries.map(entry => {
                const meta = LEVEL_META[entry.type]
                return (
                  <div key={entry.id} className="mb-0.5 flex gap-2">
                    <span className="shrink-0 text-muted-foreground/60">{entry.time}</span>
                    <span className={cn('w-9 shrink-0 font-medium', meta.className)}>{meta.label}</span>
                    <span className="min-w-0 break-all text-foreground/90">{entry.message}</span>
                  </div>
                )
              })
            ) : (
              <div className="flex h-full flex-col items-center justify-center gap-3 text-center">
                <Terminal className="size-9 text-muted-foreground/40" />
                <div>
                  <p className="text-[12.5px] text-foreground/80">{connected ? '等待日志输出' : '尚未连接日志流'}</p>
                  <p className="mt-1 text-[11.5px] text-muted-foreground">
                    {connected ? '有新的服务端输出时会实时追加到这里' : '点击右上角「连接」开始接收服务端日志'}
                  </p>
                </div>
              </div>
            )}
          </div>

          <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-t border-border px-4 py-2">
            <div className="flex items-center gap-2">
              <Switch id="log-autoscroll" checked={autoScroll} onCheckedChange={setAutoScroll} />
              <Label htmlFor="log-autoscroll" className="text-[11.5px] font-normal text-muted-foreground">
                自动滚动
              </Label>
            </div>
            <Button variant="outline" size="sm" disabled={atBottom} onClick={scrollToBottom}>
              <ArrowDown />
              回到底部
            </Button>
          </div>
        </div>
      </Panel>
    </div>
  )
}
