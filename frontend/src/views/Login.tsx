import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { ArrowLeft, Fingerprint, KeyRound, Loader2, Radio, Server, ShieldCheck, Terminal } from 'lucide-react'
import { passkeyApi } from '@/api'
import { useAuth } from '@/store/auth'
import { toast } from '@/lib/toast'
import { getPasskeyCredential } from '@/lib/webauthn'
import { BrandMark } from '@/components/layout/brand-mark'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Alert, AlertDescription } from '@/components/ui/alert'

export function Login() {
  const navigate = useNavigate()
  const { login, verifyMfa, completeLogin, clearPendingVerification } = useAuth()

  const [account, setAccount] = useState('')
  const [password, setPassword] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [needMfa, setNeedMfa] = useState(false)
  const [needPasskey, setNeedPasskey] = useState(false)
  const [passkeyEnabled, setPasskeyEnabled] = useState(false)
  const [mfaCode, setMfaCode] = useState('')
  const [verifyingMfa, setVerifyingMfa] = useState(false)
  const [verifyingPasskey, setVerifyingPasskey] = useState(false)
  const [mode, setMode] = useState<'passkey' | 'password'>('password')
  const [checking, setChecking] = useState(true)

  useEffect(() => {
    let alive = true
    passkeyApi
      .status()
      .then(res => {
        if (!alive) return
        if (res.data?.enabled) {
          setMode('passkey')
          setPasskeyEnabled(true)
        }
      })
      .catch(() => {})
      .finally(() => {
        if (alive) setChecking(false)
      })
    return () => {
      alive = false
    }
  }, [])

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      const result = await login(account, password)
      if (result.needMfa || result.needPasskey) {
        setNeedMfa(result.needMfa)
        setNeedPasskey(result.needPasskey)
        setPasskeyEnabled(result.passkeyEnabled)
        return
      }
      toast.success('登录成功')
      navigate('/', { replace: true })
    } catch (err) {
      const message = err instanceof Error ? err.message : '登录失败，请检查账号密码'
      setError(message)
      toast.error(message)
    } finally {
      setLoading(false)
    }
  }

  const handleMfaVerify = async (e: React.FormEvent) => {
    e.preventDefault()
    if (mfaCode.length !== 6) {
      setError('请输入 6 位验证码')
      return
    }
    setError('')
    setVerifyingMfa(true)
    try {
      await verifyMfa(mfaCode)
      toast.success('登录成功')
      navigate('/', { replace: true })
    } catch (err) {
      const message = err instanceof Error ? err.message : '验证码错误'
      setError(message)
      toast.error(message)
    } finally {
      setVerifyingMfa(false)
    }
  }

  const handlePasskeyLogin = async () => {
    setError('')
    setVerifyingPasskey(true)
    try {
      const begin = await passkeyApi.beginLogin()
      const credential = await getPasskeyCredential(begin.data.publicKey)
      const finish = await passkeyApi.finishLogin(credential)
      completeLogin(finish.data.username)
      toast.success('登录成功')
      navigate('/', { replace: true })
    } catch (err) {
      const e = err as Error
      const message = e.name === 'NotAllowedError' ? '用户取消了操作' : e.message || 'Passkey 验证失败'
      setError(message)
      toast.error(message)
    } finally {
      setVerifyingPasskey(false)
    }
  }

  const backToLogin = () => {
    setNeedMfa(false)
    setNeedPasskey(false)
    setMfaCode('')
    setError('')
    clearPendingVerification()
  }

  const verifying = needMfa || needPasskey

  return (
    <div className="app-surface grid min-h-dvh lg:grid-cols-[minmax(0,0.9fr)_minmax(0,1fr)]">
      <aside className="relative hidden flex-col justify-between overflow-hidden border-r border-border/70 p-10 lg:flex xl:p-14">
        <div className="flex items-center gap-2.5">
          <span className="grid size-8 place-items-center rounded-lg bg-primary text-primary-foreground">
            <BrandMark className="size-4.5" />
          </span>
          <span className="text-[13.5px] font-semibold tracking-tight">OCI Panel</span>
        </div>

        <div className="max-w-[420px]">
          <h1 className="text-[34px] leading-[1.12] font-semibold tracking-[-0.03em] text-balance">
            把 OCI 的日常运维，收进一个控制台。
          </h1>
          <p className="mt-4 max-w-[360px] text-[13.5px] leading-relaxed text-muted-foreground">
            账户凭据、实例、任务与网络资源集中管理。所有操作在本机完成，凭据不离开这台机器。
          </p>
          <ul className="mt-10 space-y-3.5 border-t border-border/70 pt-6">
            {[
              { icon: Server, label: '多账户配置与实例管理' },
              { icon: Radio, label: '任务调度、执行记录与实时日志' },
              { icon: ShieldCheck, label: 'MFA 与通行密钥双重保护' }
            ].map(item => (
              <li key={item.label} className="flex items-center gap-3 text-[12.5px] text-muted-foreground">
                <span className="grid size-7 place-items-center rounded-md border border-border bg-card text-muted-foreground">
                  <item.icon className="size-3.5" />
                </span>
                {item.label}
              </li>
            ))}
          </ul>
        </div>

        <div className="flex items-center gap-2 text-[11px] text-muted-foreground">
          <span className="size-1.5 rounded-full bg-success" aria-hidden />
          本机控制台
          <span className="text-border">/</span>
          <span className="font-mono">v1.0.0</span>
        </div>
      </aside>

      <main className="flex min-h-dvh flex-col justify-center px-5 py-10 sm:px-10">
        <div className="mx-auto w-full max-w-[360px]">
          <div className="mb-8 flex items-center gap-2.5 lg:hidden">
            <span className="grid size-8 place-items-center rounded-lg bg-primary text-primary-foreground">
              <BrandMark className="size-4.5" />
            </span>
            <span className="text-[13.5px] font-semibold tracking-tight">OCI Panel</span>
          </div>

          {checking ? (
            <div className="flex items-center gap-2.5 py-12 text-[13px] text-muted-foreground">
              <Loader2 className="size-4 animate-spin" aria-label="正在检查登录方式" />
              正在检查登录方式
            </div>
          ) : verifying ? (
            <div className="space-y-6">
              <div className="space-y-1.5">
                <h2 className="text-[22px] font-semibold tracking-tight">二次验证</h2>
                <p className="text-[13px] text-muted-foreground">完成验证后进入控制台。</p>
              </div>

              {passkeyEnabled ? (
                <div className="space-y-4">
                  <Button
                    className="h-9 w-full"
                    size="lg"
                    disabled={verifyingPasskey}
                    onClick={handlePasskeyLogin}
                  >
                    {verifyingPasskey ? <Loader2 className="size-4 animate-spin" /> : <Fingerprint className="size-4" />}
                    使用 Passkey 登录
                  </Button>
                  {needMfa ? (
                    <div className="relative">
                      <div className="absolute inset-0 flex items-center">
                        <span className="w-full border-t border-border" />
                      </div>
                      <div className="relative flex justify-center">
                        <span className="bg-background px-2 text-[11px] text-muted-foreground">或使用验证码</span>
                      </div>
                    </div>
                  ) : null}
                </div>
              ) : null}

              {needMfa ? (
                <form className="space-y-4" onSubmit={handleMfaVerify}>
                  {!passkeyEnabled ? (
                    <p className="text-[12.5px] text-muted-foreground">请输入验证器 App 中的 6 位验证码。</p>
                  ) : null}
                  <div className="space-y-2">
                    <Label htmlFor="mfa" className="sr-only">
                      验证码
                    </Label>
                    <Input
                      id="mfa"
                      inputMode="numeric"
                      placeholder="000000"
                      maxLength={6}
                      autoFocus={!passkeyEnabled}
                      className="h-11 text-center font-mono text-[18px] tracking-[0.4em]"
                      value={mfaCode}
                      onChange={e => setMfaCode(e.target.value.replace(/\D/g, ''))}
                    />
                  </div>
                  <Button type="submit" className="h-9 w-full" size="lg" disabled={verifyingMfa || mfaCode.length !== 6}>
                    {verifyingMfa ? <Loader2 className="size-4 animate-spin" /> : <ShieldCheck className="size-4" />}
                    验证并登录
                  </Button>
                </form>
              ) : null}

              <button
                type="button"
                className="inline-flex items-center gap-1.5 text-[12.5px] text-muted-foreground transition-colors hover:text-foreground"
                onClick={backToLogin}
              >
                <ArrowLeft className="size-3.5" />
                返回登录
              </button>
            </div>
          ) : mode === 'passkey' ? (
            <div className="space-y-6">
              <div className="space-y-1.5">
                <h2 className="text-[22px] font-semibold tracking-tight">通行密钥登录</h2>
                <p className="text-[13px] text-muted-foreground">使用设备上的通行密钥完成身份验证。</p>
              </div>
              <Button
                className="h-9 w-full"
                size="lg"
                disabled={verifyingPasskey}
                onClick={handlePasskeyLogin}
              >
                {verifyingPasskey ? <Loader2 className="size-4 animate-spin" /> : <Fingerprint className="size-4" />}
                使用通行密钥登录
              </Button>
              <button
                type="button"
                className="text-[12.5px] text-muted-foreground transition-colors hover:text-foreground"
                onClick={() => {
                  setMode('password')
                  setError('')
                }}
              >
                使用密码登录
              </button>
            </div>
          ) : (
            <form className="space-y-5" onSubmit={handleLogin}>
              <div className="space-y-1.5">
                <h2 className="text-[22px] font-semibold tracking-tight">登录控制台</h2>
                <p className="text-[13px] text-muted-foreground">使用管理员账号继续。</p>
              </div>

              <div className="space-y-2">
                <Label htmlFor="account">账号</Label>
                <Input
                  id="account"
                  type="text"
                  placeholder="请输入账号"
                  autoComplete="username"
                  className="h-9"
                  value={account}
                  onChange={e => setAccount(e.target.value)}
                  required
                />
              </div>

              <div className="space-y-2">
                <Label htmlFor="password">密码</Label>
                <Input
                  id="password"
                  type="password"
                  placeholder="请输入密码"
                  autoComplete="current-password"
                  className="h-9"
                  value={password}
                  onChange={e => setPassword(e.target.value)}
                  required
                />
              </div>

              <Button type="submit" className="h-9 w-full" size="lg" disabled={loading}>
                {loading ? <Loader2 className="size-4 animate-spin" /> : <KeyRound className="size-4" />}
                登录
              </Button>

              {passkeyEnabled ? (
                <button
                  type="button"
                  className="inline-flex items-center gap-1.5 text-[12.5px] text-muted-foreground transition-colors hover:text-foreground"
                  onClick={() => {
                    setMode('passkey')
                    setError('')
                  }}
                >
                  <Fingerprint className="size-3.5" />
                  使用通行密钥登录
                </button>
              ) : null}
            </form>
          )}

          {error ? (
            <Alert variant="destructive" className="mt-5">
              <Terminal className="size-4" />
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          ) : null}

          <div className="mt-10 flex items-center justify-between border-t border-border/70 pt-4 text-[11px] text-muted-foreground">
            <span>安全登录 · 数据加密传输</span>
            <span className="font-mono">v1.0.0</span>
          </div>
        </div>
      </main>
    </div>
  )
}
