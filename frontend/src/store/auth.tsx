import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { sysApi } from '@/api/sys'

export interface User {
  username: string
  account: string
}

export interface LoginResult {
  needMfa: boolean
  needPasskey: boolean
  passkeyEnabled: boolean
  mfaTicket?: string
}

const USER_STORAGE_KEY = 'oci_user'

function safeParseUser(): User | null {
  try {
    return JSON.parse(localStorage.getItem(USER_STORAGE_KEY) || 'null')
  } catch {
    localStorage.removeItem(USER_STORAGE_KEY)
    return null
  }
}

interface AuthContextValue {
  authenticated: boolean
  ready: boolean
  user: User | null
  pendingAccount: string
  pendingMfaTicket: string
  login: (account: string, password: string) => Promise<LoginResult>
  verifyMfa: (code: string) => Promise<void>
  completeLogin: (username: string) => void
  clearPendingVerification: () => void
  bootstrap: () => Promise<boolean>
  logout: () => Promise<void>
}

const AuthContext = createContext<AuthContextValue | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [authenticated, setAuthenticated] = useState(false)
  const [ready, setReady] = useState(false)
  const [user, setUser] = useState<User | null>(safeParseUser)
  const [pendingAccount, setPendingAccount] = useState('')
  const [pendingMfaTicket, setPendingMfaTicket] = useState('')
  const probing = useRef<Promise<boolean> | null>(null)

  // 清理旧版本遗留在 localStorage 的凭据；会话 JWT 只在服务端 HttpOnly Cookie 中。
  useEffect(() => {
    localStorage.removeItem('token')
    localStorage.removeItem('user')
  }, [])

  const persistUser = useCallback((next: User | null) => {
    setUser(next)
    if (next) localStorage.setItem(USER_STORAGE_KEY, JSON.stringify(next))
    else localStorage.removeItem(USER_STORAGE_KEY)
  }, [])

  const clearPendingVerification = useCallback(() => {
    setPendingAccount('')
    setPendingMfaTicket('')
  }, [])

  const completeLogin = useCallback(
    (username: string) => {
      setAuthenticated(true)
      setReady(true)
      persistUser({ username, account: pendingAccount || username })
      clearPendingVerification()
    },
    [clearPendingVerification, pendingAccount, persistUser]
  )

  const login = useCallback(
    async (account: string, password: string): Promise<LoginResult> => {
      const response = await sysApi.login(account, password)
      const data = response.data
      if (data.needMfa || data.needPasskey) {
        setPendingAccount(account)
        setPendingMfaTicket(data.mfaTicket || '')
        return {
          needMfa: data.needMfa || false,
          needPasskey: data.needPasskey || false,
          passkeyEnabled: data.passkeyEnabled || false,
          mfaTicket: data.mfaTicket
        }
      }
      completeLogin(data.username || '')
      return { needMfa: false, needPasskey: false, passkeyEnabled: false }
    },
    [completeLogin]
  )

  const verifyMfa = useCallback(
    async (code: string) => {
      if (!pendingMfaTicket) throw new Error('MFA 登录流程已失效，请重新登录')
      const response = await sysApi.checkMfaCode(pendingMfaTicket, code)
      completeLogin(response.data.username)
    },
    [completeLogin, pendingMfaTicket]
  )

  const bootstrap = useCallback(async () => {
    if (ready) return authenticated
    if (!probing.current) {
      probing.current = (async () => {
        try {
          await sysApi.getAuthStatus({ skipAuthRedirect: true })
          setAuthenticated(true)
          return true
        } catch {
          setAuthenticated(false)
          persistUser(null)
          return false
        } finally {
          setReady(true)
          probing.current = null
        }
      })()
    }
    return probing.current
  }, [authenticated, persistUser, ready])

  useEffect(() => {
    void bootstrap()
  }, [bootstrap])

  const logout = useCallback(async () => {
    setAuthenticated(false)
    setReady(true)
    persistUser(null)
    clearPendingVerification()
    localStorage.removeItem('token')
    localStorage.removeItem('user')
    try {
      await sysApi.logout()
    } catch {
      // 会话可能已失效，登出请求失败不影响本地状态清理。
    }
  }, [clearPendingVerification, persistUser])

  return (
    <AuthContext.Provider
      value={{
        authenticated,
        ready,
        user,
        pendingAccount,
        pendingMfaTicket,
        login,
        verifyMfa,
        completeLogin,
        clearPendingVerification,
        bootstrap,
        logout
      }}
    >
      {children}
    </AuthContext.Provider>
  )
}

export function useAuth() {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth must be used inside AuthProvider')
  return ctx
}
