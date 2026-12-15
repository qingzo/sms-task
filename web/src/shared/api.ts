import axios, { AxiosError, type AxiosInstance } from 'axios'

/** Raised for any failed request; `message` is ready to show to the user. */
export class ApiError extends Error {
  constructor(message: string, public code: number, public data?: unknown) {
    super(message)
  }
}

interface Envelope<T> {
  code: number
  msg: string
  data: T
}

/**
 * Builds a client for one side of the API. Every server reply is wrapped as
 * {code, msg, data}; callers get `data` back or an ApiError with `msg`.
 * A 401 from the auth middleware clears the session and returns to login.
 */
function createClient(baseURL: string, tokenKey: string, loginHash: string, loginPage: string) {
  const http: AxiosInstance = axios.create({ baseURL, timeout: 15000 })

  http.interceptors.request.use((cfg) => {
    const token = localStorage.getItem(tokenKey)
    if (token) cfg.headers.Authorization = `Bearer ${token}`
    return cfg
  })

  http.interceptors.response.use(
    (res) => {
      const body = res.data as Envelope<unknown>
      if (body && typeof body === 'object' && 'code' in body && body.code !== 0) {
        return Promise.reject(new ApiError(body.msg || '操作失败', body.code, body.data))
      }
      return res
    },
    (err: AxiosError<Envelope<unknown>>) => {
      if (err.response?.status === 401 && !err.config?.url?.endsWith('/login')) {
        localStorage.removeItem(tokenKey)
        if (!location.hash.startsWith(loginHash)) location.href = loginPage + loginHash
        return Promise.reject(new ApiError('登录已过期，请重新登录', 401))
      }
      const msg = err.response?.data?.msg
      if (msg) return Promise.reject(new ApiError(msg, err.response!.data.code, err.response!.data.data))
      if (err.code === 'ECONNABORTED') return Promise.reject(new ApiError('请求超时，请检查网络', -1))
      return Promise.reject(new ApiError('无法连接服务器，请稍后重试', -1))
    },
  )

  return {
    async get<T>(url: string, params?: Record<string, unknown>): Promise<T> {
      return (await http.get<Envelope<T>>(url, { params })).data.data
    },
    async post<T>(url: string, body?: unknown, timeout?: number): Promise<T> {
      return (await http.post<Envelope<T>>(url, body ?? {}, timeout ? { timeout } : undefined)).data.data
    },
    async put<T>(url: string, body?: unknown): Promise<T> {
      return (await http.put<Envelope<T>>(url, body ?? {})).data.data
    },
    async del<T>(url: string): Promise<T> {
      return (await http.delete<Envelope<T>>(url)).data.data
    },
  }
}

export const ADMIN_TOKEN = 'admin_token'
export const CLIENT_TOKEN = 'client_token'

export const adminApi = createClient('/api/admin', ADMIN_TOKEN, '#/login', '/')
export const clientApi = createClient('/api/client', CLIENT_TOKEN, '#/login', '/client.html')

export function errMsg(e: unknown): string {
  return e instanceof Error ? e.message : '操作失败'
}
