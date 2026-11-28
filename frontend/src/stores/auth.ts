import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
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

// 只持久化展示用的用户信息；会话 JWT 仅存在于服务端下发的 HttpOnly Cookie 中。
function safeParseUser(): User | null {
  try {
    return JSON.parse(localStorage.getItem(USER_STORAGE_KEY) || 'null')
  } catch {
    localStorage.removeItem(USER_STORAGE_KEY)
    return null
  }
}

export const useAuthStore = defineStore('auth', () => {
  // 清理旧版本遗留在 localStorage 的凭据，避免过期会话残留。
  localStorage.removeItem('token')
  localStorage.removeItem('user')

  const authenticated = ref(false)
  const user = ref<User | null>(safeParseUser())
  const pendingAccount = ref<string>('')
  const pendingMfaTicket = ref<string>('')
  // 是否已向服务端探测过会话状态；避免路由守卫每次导航都重复请求。
  const probed = ref(false)
  let probing: Promise<boolean> | null = null

  const isAuthenticated = computed(() => authenticated.value)

  function persistUser() {
    if (user.value) {
      localStorage.setItem(USER_STORAGE_KEY, JSON.stringify(user.value))
    } else {
      localStorage.removeItem(USER_STORAGE_KEY)
    }
  }

  function clearPendingVerification() {
    pendingAccount.value = ''
    pendingMfaTicket.value = ''
  }

  async function completeLogin(username: string): Promise<void> {
    authenticated.value = true
    probed.value = true
    user.value = {
      username,
      account: pendingAccount.value || username
    }
    clearPendingVerification()
    persistUser()
  }

  async function login(account: string, password: string): Promise<LoginResult> {
    const response = await sysApi.login(account, password)

    if (response.data.needMfa || response.data.needPasskey) {
      pendingAccount.value = account
      pendingMfaTicket.value = response.data.mfaTicket || ''
      return {
        needMfa: response.data.needMfa || false,
        needPasskey: response.data.needPasskey || false,
        passkeyEnabled: response.data.passkeyEnabled || false,
        mfaTicket: response.data.mfaTicket
      }
    }

    await completeLogin(response.data.username || '')
    return { needMfa: false, needPasskey: false, passkeyEnabled: false }
  }

  async function verifyMfa(code: string): Promise<void> {
    if (!pendingMfaTicket.value) {
      throw new Error('MFA 登录流程已失效，请重新登录')
    }
    const response = await sysApi.checkMfaCode(pendingMfaTicket.value, code)
    await completeLogin(response.data.username)
  }

  async function bootstrap(): Promise<boolean> {
    if (probed.value) {
      return authenticated.value
    }
    if (!probing) {
      probing = (async () => {
        try {
          await sysApi.getAuthStatus({ skipAuthRedirect: true })
          authenticated.value = true
        } catch {
          authenticated.value = false
          user.value = null
          localStorage.removeItem(USER_STORAGE_KEY)
        } finally {
          probed.value = true
          probing = null
        }
        return authenticated.value
      })()
    }
    return probing
  }

  async function logout(): Promise<void> {
    // 先清理本地状态，避免会话已经失效时路由守卫拿到旧状态而回弹到受保护页面。
    authenticated.value = false
    probed.value = true
    user.value = null
    clearPendingVerification()
    localStorage.removeItem(USER_STORAGE_KEY)
    localStorage.removeItem('token')
    localStorage.removeItem('user')
    try {
      await sysApi.logout()
    } catch {
      // 会话可能已失效，登出请求失败不影响本地状态清理。
    }
  }

  async function checkAuth(): Promise<boolean> {
    return bootstrap()
  }

  return {
    user,
    isAuthenticated,
    login,
    verifyMfa,
    completeLogin,
    bootstrap,
    clearPendingVerification,
    logout,
    checkAuth
  }
})
