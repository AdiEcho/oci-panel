import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import {
  Activity,
  Code,
  Database,
  FileText,
  Fingerprint,
  FolderOpen,
  Github,
  Info,
  KeyRound,
  Play,
  RefreshCw,
  Send,
  Server,
  Shield,
  ShieldCheck,
  ShieldOff,
  Square,
  TestTube,
  Trash2
} from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { passkeyApi, sysApi, telegramApi } from '@/api'
import type { TelegramConfig } from '@/api'
import { Badge } from '@/components/ui/status-badge'
import { PageHeader } from '@/components/ui/page-header'
import { Panel } from '@/components/ui/panel'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { createPasskeyCredential } from '@/lib/webauthn'
import { toast } from '@/lib/toast'

const systemInfo: { label: string; value: string; icon: LucideIcon }[] = [
  { label: '应用名称', value: 'OCI Panel', icon: Server },
  { label: '版本号', value: 'v1.0.0', icon: Info },
  { label: '后端框架', value: 'Gin (Go)', icon: Code },
  { label: '前端框架', value: 'React 19 + Vite + Tailwind CSS', icon: Code },
  { label: '数据库', value: 'SQLite', icon: Database }
]

const LOG_LEVELS = ['trace', 'debug', 'info', 'warn', 'error', 'fatal']

function SettingRow({ label, description, children }: { label: string; description?: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
      <div className="min-w-0">
        <p className="text-[12.5px] font-medium">{label}</p>
        {description ? <p className="mt-0.5 text-[11.5px] leading-relaxed text-muted-foreground">{description}</p> : null}
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-2">{children}</div>
    </div>
  )
}

export function Settings() {
  const [loading, setLoading] = useState(false)
  const [refreshing, setRefreshing] = useState(false)
  const [config, setConfig] = useState({ logLevel: '' })
  const [cacheConfig, setCacheConfig] = useState({ cacheEnabled: false, cacheInterval: 30 })

  const [telegramConfig, setTelegramConfig] = useState<TelegramConfig>({
    botToken: '',
    chatId: '',
    enabled: false,
    running: false
  })
  const [telegramLoading, setTelegramLoading] = useState(false)
  const [testingConnection, setTestingConnection] = useState(false)
  const [sendingTestMessage, setSendingTestMessage] = useState(false)

  const [mfaEnabled, setMfaEnabled] = useState(false)
  const [mfaSecret, setMfaSecret] = useState('')
  const [mfaQrCode, setMfaQrCode] = useState('')
  const [mfaLoading, setMfaLoading] = useState(false)
  const [mfaCode, setMfaCode] = useState('')
  const [showMfaSetup, setShowMfaSetup] = useState(false)
  const [showMfaSecret, setShowMfaSecret] = useState(false)
  const [enablingMfa, setEnablingMfa] = useState(false)

  const [passkeyEnabled, setPasskeyEnabled] = useState(false)
  const [passkeyLoading, setPasskeyLoading] = useState(false)
  const [registeringPasskey, setRegisteringPasskey] = useState(false)

  // 只接受 data:image/ 的二维码，避免后端返回外部 URL 时被浏览器直接请求。
  const safeMfaQrSrc = mfaQrCode.startsWith('data:image/') ? mfaQrCode : ''
  const logLevelValue = config.logLevel || 'N/A'
  const logLevelOptions = [...new Set([...LOG_LEVELS, logLevelValue])]

  const loadConfig = async () => {
    setLoading(true)
    try {
      const response = await sysApi.getSysCfg()
      if (response.data) {
        setConfig({ logLevel: response.data.logLevel })
        setCacheConfig({
          cacheEnabled: response.data.cacheEnabled || false,
          cacheInterval: response.data.cacheInterval || 30
        })
      }
    } catch {
      toast.error('加载系统配置失败')
    } finally {
      setLoading(false)
    }
  }

  const updateCacheConfig = async (next = cacheConfig) => {
    try {
      await sysApi.updateCacheCfg({ cacheEnabled: next.cacheEnabled, cacheInterval: next.cacheInterval })
      toast.success('缓存配置已更新')
    } catch {
      toast.error('更新缓存配置失败')
    }
  }

  const refreshCache = async () => {
    setRefreshing(true)
    try {
      await sysApi.refreshCache()
      toast.success('缓存刷新任务已启动')
    } catch {
      toast.error('刷新缓存失败')
    } finally {
      setRefreshing(false)
    }
  }

  const loadTelegramConfig = async () => {
    setTelegramLoading(true)
    try {
      const response = await telegramApi.getConfig()
      if (response.data) setTelegramConfig(response.data)
    } catch {
      toast.error('加载 Telegram 配置失败')
    } finally {
      setTelegramLoading(false)
    }
  }

  const updateTelegramConfig = async (next = telegramConfig) => {
    try {
      await telegramApi.updateConfig({ botToken: next.botToken, chatId: next.chatId, enabled: next.enabled })
      toast.success('Telegram 配置已更新')
      await loadTelegramConfig()
    } catch {
      toast.error('更新 Telegram 配置失败')
    }
  }

  const testTelegramConnection = async () => {
    setTestingConnection(true)
    try {
      await telegramApi.testConnection()
      toast.success('连接测试成功')
    } catch {
      toast.error('连接测试失败，请检查 Bot Token')
    } finally {
      setTestingConnection(false)
    }
  }

  const sendTelegramTestMessage = async () => {
    setSendingTestMessage(true)
    try {
      await telegramApi.sendTestMessage()
      toast.success('测试消息发送成功')
    } catch {
      toast.error('发送测试消息失败')
    } finally {
      setSendingTestMessage(false)
    }
  }

  const startTelegramBot = async () => {
    try {
      await telegramApi.startBot()
      toast.success('Telegram Bot 已启动')
      await loadTelegramConfig()
    } catch {
      toast.error('启动 Bot 失败')
    }
  }

  const stopTelegramBot = async () => {
    try {
      await telegramApi.stopBot()
      toast.success('Telegram Bot 已停止')
      await loadTelegramConfig()
    } catch {
      toast.error('停止 Bot 失败')
    }
  }

  const loadAuthStatus = async () => {
    setMfaLoading(true)
    setPasskeyLoading(true)
    try {
      const response = await sysApi.getAuthStatus()
      if (response.data) {
        setMfaEnabled(response.data.mfaEnabled)
        setPasskeyEnabled(response.data.passkeyEnabled)
      }
    } catch {
      toast.error('加载认证状态失败')
    } finally {
      setMfaLoading(false)
      setPasskeyLoading(false)
    }
  }

  const toggleMfaSetup = async () => {
    if (mfaEnabled) {
      try {
        await sysApi.disableMfa()
        setMfaEnabled(false)
        setMfaSecret('')
        setMfaQrCode('')
        setShowMfaSetup(false)
        setShowMfaSecret(false)
        toast.success('MFA 已禁用')
      } catch {
        toast.error('禁用 MFA 失败')
      }
      return
    }
    if (passkeyEnabled) {
      toast.error('请先禁用 Passkey 后再启用 MFA')
      return
    }
    setShowMfaSetup(true)
    setShowMfaSecret(false)
    try {
      const response = await sysApi.generateMfaSecret()
      if (response.data) {
        setMfaSecret(response.data.secret)
        setMfaQrCode(response.data.qrCode)
      }
    } catch {
      toast.error('生成 MFA 密钥失败')
      setShowMfaSetup(false)
      setShowMfaSecret(false)
    }
  }

  const cancelMfaSetup = () => {
    setShowMfaSetup(false)
    setShowMfaSecret(false)
    setMfaSecret('')
    setMfaQrCode('')
    setMfaCode('')
  }

  const enableMfa = async () => {
    if (!mfaCode || mfaCode.length !== 6) {
      toast.error('请输入6位验证码')
      return
    }
    setEnablingMfa(true)
    try {
      await sysApi.enableMfa({ secret: mfaSecret, code: mfaCode })
      setMfaEnabled(true)
      setMfaSecret('')
      setMfaQrCode('')
      setShowMfaSetup(false)
      setShowMfaSecret(false)
      setMfaCode('')
      toast.success('MFA 已启用')
    } catch {
      toast.error('验证码错误，请重试')
    } finally {
      setEnablingMfa(false)
    }
  }

  const registerPasskey = async () => {
    if (mfaEnabled) {
      toast.error('请先禁用 MFA 后再启用 Passkey')
      return
    }
    setRegisteringPasskey(true)
    try {
      const beginResponse = await passkeyApi.beginRegistration()
      const credentialData = await createPasskeyCredential(beginResponse.data.publicKey)
      await passkeyApi.finishRegistration(credentialData)
      setPasskeyEnabled(true)
      toast.success('Passkey 注册成功')
    } catch (err) {
      if (err instanceof DOMException && err.name === 'NotAllowedError') {
        toast.error('用户取消了操作')
      } else {
        toast.error('Passkey 注册失败: ' + (err instanceof Error && err.message ? err.message : '未知错误'))
      }
    } finally {
      setRegisteringPasskey(false)
    }
  }

  const disablePasskey = async () => {
    try {
      await passkeyApi.disable()
      setPasskeyEnabled(false)
      toast.success('Passkey 已禁用')
    } catch {
      toast.error('禁用 Passkey 失败')
    }
  }

  useEffect(() => {
    void loadConfig()
    void loadTelegramConfig()
    void loadAuthStatus()
  }, [])

  return (
    <div className="space-y-5">
      <PageHeader title="系统设置" description="系统信息、缓存策略、通知渠道与登录验证方式。" />

      <div className="grid items-start gap-5 xl:grid-cols-2">
        <div className="space-y-5">
          <Panel title="系统信息" icon={<Info className="size-4 text-muted-foreground" />} flush>
            <div className="divide-y divide-border">
              {systemInfo.map(item => {
                const Icon = item.icon
                return (
                  <div key={item.label} className="flex items-center justify-between gap-3 px-4 py-3">
                    <span className="flex items-center gap-2.5 text-[12px] text-muted-foreground">
                      <Icon className="size-3.5 shrink-0" />
                      {item.label}
                    </span>
                    <span className="text-[12px] font-medium">{item.value}</span>
                  </div>
                )
              })}
              <div className="flex items-center justify-between gap-3 px-4 py-3">
                <span className="flex items-center gap-2.5 text-[12px] text-muted-foreground">
                  <Activity className="size-3.5 text-[var(--success)]" />
                  运行状态
                </span>
                <Badge dot tone="success">正常运行</Badge>
              </div>
            </div>
          </Panel>

          <Panel
            title="缓存设置"
            description="缓存 OCI 实例数据，减少 API 调用与限流风险。"
            icon={<Database className="size-4 text-muted-foreground" />}
            flush
          >
            <div className="divide-y divide-border">
              <SettingRow label="启用数据缓存" description="定时抓取实例数据并写入本地数据库">
                <Switch
                  aria-label="启用数据缓存"
                  checked={cacheConfig.cacheEnabled}
                  onCheckedChange={checked => {
                    const next = { ...cacheConfig, cacheEnabled: checked }
                    setCacheConfig(next)
                    void updateCacheConfig(next)
                  }}
                />
              </SettingRow>
              <SettingRow label="刷新间隔" description="后台任务检查并更新缓存的周期">
                <Input
                  aria-label="缓存刷新间隔"
                  type="number"
                  min={5}
                  max={1440}
                  className="w-20 text-center"
                  disabled={!cacheConfig.cacheEnabled}
                  value={String(cacheConfig.cacheInterval)}
                  onChange={event =>
                    setCacheConfig(prev => ({
                      ...prev,
                      cacheInterval: event.target.value === '' ? 0 : Number(event.target.value)
                    }))
                  }
                  onBlur={() => void updateCacheConfig()}
                />
                <span className="text-[12px] text-muted-foreground">分钟</span>
              </SettingRow>
              <SettingRow label="手动刷新" description="立即更新所有配置的缓存数据">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={!cacheConfig.cacheEnabled || refreshing}
                  onClick={() => void refreshCache()}
                >
                  <RefreshCw className={refreshing ? 'animate-spin' : undefined} />
                  {refreshing ? '刷新中' : '立即刷新'}
                </Button>
              </SettingRow>
            </div>
          </Panel>

          <Panel
            title="系统配置"
            description="以下参数由后端配置文件决定，此处只读。"
            icon={<FolderOpen className="size-4 text-muted-foreground" />}
            flush
          >
            {loading ? (
              <div className="flex items-center justify-center py-8">
                <Spinner />
              </div>
            ) : (
              <SettingRow label="日志级别" description="修改后需要重启后端服务生效">
                <Select value={logLevelValue} disabled>
                  <SelectTrigger className="w-32" aria-label="日志级别">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {logLevelOptions.map(level => (
                      <SelectItem key={level} value={level}>
                        {level}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </SettingRow>
            )}
          </Panel>

          <Panel title="关于" icon={<Info className="size-4 text-muted-foreground" />}>
            <p className="text-[12.5px] leading-relaxed text-muted-foreground">
              OCI Panel 是 Oracle Cloud Infrastructure 的管理面板，覆盖实例、网络、引导卷备份与任务调度。
            </p>
            <div className="mt-4 flex flex-wrap gap-2">
              <Button
                variant="outline"
                size="sm"
                onClick={() => window.open('https://github.com', '_blank', 'noopener,noreferrer')}
              >
                <Github />
                GitHub
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => window.open('https://docs.oracle.com/iaas', '_blank', 'noopener,noreferrer')}
              >
                <FileText />
                OCI 文档
              </Button>
            </div>
          </Panel>
        </div>

        <div className="space-y-5">
          <Panel
            title="Telegram 通知"
            description="接收任务执行结果与系统告警。"
            icon={<Send className="size-4 text-muted-foreground" />}
            flush
            actions={
              <Badge dot tone={telegramConfig.running ? 'success' : 'neutral'}>
                {telegramConfig.running ? 'Bot 运行中' : 'Bot 已停止'}
              </Badge>
            }
          >
            {telegramLoading ? (
              <div className="flex items-center justify-center py-8">
                <Spinner />
              </div>
            ) : (
              <div className="divide-y divide-border">
                <SettingRow label="启用通知" description="任务结束或出现异常时推送到 Telegram">
                  <Switch
                    aria-label="启用 Telegram 通知"
                    checked={telegramConfig.enabled}
                    onCheckedChange={checked => {
                      const next = { ...telegramConfig, enabled: checked }
                      setTelegramConfig(next)
                      void updateTelegramConfig(next)
                    }}
                  />
                </SettingRow>

                <div className="space-y-3 px-4 py-3.5">
                  <div className="space-y-1.5">
                    <Label htmlFor="tg-token" className="text-[12px]">
                      Bot Token
                    </Label>
                    <Input
                      id="tg-token"
                      className="font-mono text-[12px]"
                      placeholder="123456:ABC-DEF..."
                      value={telegramConfig.botToken}
                      onChange={event => setTelegramConfig(prev => ({ ...prev, botToken: event.target.value }))}
                      onBlur={() => void updateTelegramConfig()}
                    />
                    <p className="text-[11px] text-muted-foreground">从 @BotFather 获取</p>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="tg-chat" className="text-[12px]">
                      Chat ID
                    </Label>
                    <Input
                      id="tg-chat"
                      className="font-mono text-[12px]"
                      placeholder="123456789"
                      value={telegramConfig.chatId}
                      onChange={event => setTelegramConfig(prev => ({ ...prev, chatId: event.target.value }))}
                      onBlur={() => void updateTelegramConfig()}
                    />
                    <p className="text-[11px] text-muted-foreground">从 @userinfobot 获取</p>
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-2 px-4 py-3.5">
                  {telegramConfig.running ? (
                    <Button variant="outline" size="sm" onClick={() => void stopTelegramBot()}>
                      <Square />
                      停止 Bot
                    </Button>
                  ) : (
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={!telegramConfig.enabled || !telegramConfig.botToken || !telegramConfig.chatId}
                      onClick={() => void startTelegramBot()}
                    >
                      <Play />
                      启动 Bot
                    </Button>
                  )}
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={!telegramConfig.botToken || testingConnection}
                    onClick={() => void testTelegramConnection()}
                  >
                    <TestTube />
                    测试连接
                  </Button>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={
                      !telegramConfig.enabled ||
                      !telegramConfig.botToken ||
                      !telegramConfig.chatId ||
                      sendingTestMessage
                    }
                    onClick={() => void sendTelegramTestMessage()}
                  >
                    <Send />
                    发送测试
                  </Button>
                </div>
              </div>
            )}
          </Panel>

          <Panel
            title="双因素认证"
            description="登录时额外校验一次性动态验证码。"
            icon={<Shield className="size-4 text-muted-foreground" />}
            flush
            actions={
              mfaLoading ? null : (
                <Badge dot tone={mfaEnabled ? 'success' : 'neutral'}>
                  {mfaEnabled ? '已启用' : '未启用'}
                </Badge>
              )
            }
          >
            {mfaLoading ? (
              <div className="flex items-center justify-center py-8">
                <Spinner />
              </div>
            ) : (
              <div className="divide-y divide-border">
                <SettingRow label="MFA 验证" description="支持 Google / Microsoft Authenticator 等 TOTP 应用">
                  <Button
                    variant={mfaEnabled ? 'outline' : 'default'}
                    size="sm"
                    onClick={() => void toggleMfaSetup()}
                  >
                    {mfaEnabled ? <ShieldOff /> : <ShieldCheck />}
                    {mfaEnabled ? '禁用' : '启用'}
                  </Button>
                </SettingRow>

                {showMfaSetup && !mfaEnabled ? (
                  <div className="space-y-4 px-4 py-4">
                    <p className="text-[11.5px] leading-relaxed text-muted-foreground">
                      使用验证器扫描下方二维码，然后输入当前 6 位验证码完成绑定。
                    </p>
                    {safeMfaQrSrc ? (
                      <img
                        src={safeMfaQrSrc}
                        alt="MFA 绑定二维码"
                        className="size-44 rounded-lg border border-border bg-white p-2"
                      />
                    ) : null}
                    <Button variant="ghost" size="sm" className="-ml-2" onClick={() => setShowMfaSecret(prev => !prev)}>
                      {showMfaSecret ? '隐藏密钥' : '显示密钥'}
                    </Button>
                    {showMfaSecret ? (
                      <code className="block break-all rounded-md bg-muted px-2 py-1.5 font-mono text-[11px]">{mfaSecret}</code>
                    ) : null}
                    <div className="flex flex-wrap items-end gap-2">
                      <div className="space-y-1.5">
                        <Label htmlFor="mfa-code" className="text-[12px]">
                          验证码
                        </Label>
                        <Input
                          id="mfa-code"
                          inputMode="numeric"
                          placeholder="000000"
                          maxLength={6}
                          className="w-32 text-center font-mono tracking-[0.3em]"
                          value={mfaCode}
                          onChange={event => setMfaCode(event.target.value.replace(/\D/g, '').slice(0, 6))}
                          onKeyDown={event => {
                            if (event.key === 'Enter') {
                              event.preventDefault()
                              void enableMfa()
                            }
                          }}
                        />
                      </div>
                      <Button size="sm" disabled={mfaCode.length !== 6 || enablingMfa} onClick={() => void enableMfa()}>
                        {enablingMfa ? '验证中' : '确认启用'}
                      </Button>
                      <Button variant="ghost" size="sm" onClick={cancelMfaSetup}>
                        取消
                      </Button>
                    </div>
                  </div>
                ) : null}
              </div>
            )}
          </Panel>

          <Panel
            title="通行密钥"
            description="使用指纹、面容或安全密钥直接登录。"
            icon={<Fingerprint className="size-4 text-muted-foreground" />}
            flush
            actions={
              passkeyLoading ? null : (
                <Badge dot tone={passkeyEnabled ? 'success' : 'neutral'}>
                  {passkeyEnabled ? '已注册' : '未注册'}
                </Badge>
              )
            }
          >
            {passkeyLoading ? (
              <div className="flex items-center justify-center py-8">
                <Spinner />
              </div>
            ) : (
              <div className="divide-y divide-border">
                <SettingRow label="Passkey 登录" description="与 MFA 互斥，二者只能启用一种">
                  {passkeyEnabled ? (
                    <Button variant="outline" size="sm" className="text-destructive" onClick={() => void disablePasskey()}>
                      <Trash2 />
                      删除
                    </Button>
                  ) : (
                    <Button variant="default" size="sm" disabled={registeringPasskey} onClick={() => void registerPasskey()}>
                      <KeyRound />
                      {registeringPasskey ? '注册中' : '注册'}
                    </Button>
                  )}
                </SettingRow>
                <p className="px-4 py-3 text-[11.5px] leading-relaxed text-muted-foreground">
                  启用 Passkey 后，登录页可直接用生物识别完成验证，仍保留账号密码作为备用方式。
                </p>
              </div>
            )}
          </Panel>
        </div>
      </div>
    </div>
  )
}
