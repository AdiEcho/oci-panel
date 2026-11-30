import axios from 'axios'
import { toast } from '@/composables/useToast'

declare module 'axios' {
  interface AxiosRequestConfig {
    /** 跳过 401 全局登出跳转（用于登录前的会话探测等场景）。 */
    skipAuthRedirect?: boolean
  }
}

interface ApiAuth {
  onUnauthorized: () => void
}

let auth: ApiAuth | undefined

// 应用入口装配认证回调，HTTP 层不再反向导入依赖 API 的 Pinia store。
export function configureApiAuth(handlers: ApiAuth) {
  auth = handlers
}

// 会话 JWT 由服务端写入 HttpOnly Cookie，前端不再持有也不发送 Authorization 头。
const api = axios.create({
  baseURL: '/api',
  // VCN 等删除/创建需要等待 OCI 异步资源终止，30 秒会提前中断请求。
  timeout: 120000,
  withCredentials: true,
  headers: {
    'Content-Type': 'application/json'
  }
})

api.interceptors.response.use(
  response => {
    const data = response.data
    // 后端统一返回 { code, message, data }。非 JSON 信封（例如被 SPA fallback
    // 误返回的 index.html）必须按失败处理，不能当成删除/更新成功。
    if (!data || typeof data !== 'object' || typeof data.code !== 'number') {
      const msg = '服务端返回了非预期响应'
      toast.error(msg)
      return Promise.reject(new Error(msg))
    }
    if (data.code !== 200) {
      const msg = data.message || '请求失败'
      toast.error(msg)
      return Promise.reject(new Error(msg))
    }
    return data
  },
  error => {
    if (error.response) {
      const { status, data } = error.response

      if (status === 401) {
        if (!error.config?.skipAuthRedirect) {
          auth?.onUnauthorized()
        }
        return Promise.reject(new Error('登录已过期，请重新登录'))
      }

      const body = data as { message?: unknown } | undefined
      const msg = (typeof body?.message === 'string' && body.message) || error.message || '请求失败'
      toast.error(msg)
      return Promise.reject(new Error(msg))
    }

    if (error.code === 'ECONNABORTED' || error.code === 'ETIMEDOUT') {
      toast.error('请求超时，操作可能仍在后台执行，请刷新确认')
    } else if (!error.response) {
      toast.error('网络连接失败，请检查网络')
    }

    return Promise.reject(error)
  }
)

export default api
