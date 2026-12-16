import type { Card, LedgerType, Sim, TaskStatus } from './types'

export type Tone = 'ok' | 'doing' | 'warn' | 'bad' | 'dim'

export const taskStatus: Record<TaskStatus, { label: string; tone: Tone }> = {
  pending: { label: '待解析', tone: 'dim' },
  queued: { label: '排队中', tone: 'dim' },
  assigned: { label: '已派发', tone: 'doing' },
  sending: { label: '发送中', tone: 'doing' },
  verifying: { label: '验证中', tone: 'doing' },
  success: { label: '成功', tone: 'ok' },
  failed: { label: '失败', tone: 'bad' },
  expired: { label: '已过期', tone: 'warn' },
  cancelled: { label: '已取消', tone: 'dim' },
}

/** Filter chips shared by the admin task list and the client feed. */
export const taskFilters: { value: string; label: string }[] = [
  { value: '', label: '全部' },
  { value: 'pending', label: '待解析' },
  { value: 'queued', label: '排队中' },
  { value: 'sending', label: '发送中' },
  { value: 'verifying', label: '验证中' },
  { value: 'success', label: '成功' },
  { value: 'failed', label: '失败' },
  { value: 'expired', label: '已过期' },
]

export const cardStatus: Record<string, { label: string; tone: Tone }> = {
  active: { label: '正常', tone: 'ok' },
  disabled: { label: '已停用', tone: 'dim' },
  expired: { label: '已过期', tone: 'warn' },
}

export const ledgerType: Record<LedgerType, string> = {
  freeze: '提交冻结',
  settle: '发送成功扣除',
  release: '退回',
  recharge: '充值',
  adjust: '调整',
}

export const actorLabel: Record<string, string> = {
  client: '客户',
  admin: '管理员',
  device: '设备',
  system: '系统',
}

export function available(c: Card): number {
  return c.total - c.used - c.frozen
}

/** Card state as the admin sees it: an active card with nothing left reads as used up. */
export function cardTone(c: Card): { label: string; tone: Tone } {
  if (c.status === 'active' && c.expires_at && new Date(c.expires_at) < new Date()) return cardStatus.expired
  if (c.status === 'active' && available(c) <= 0 && c.frozen === 0) return { label: '已用完', tone: 'warn' }
  return cardStatus[c.status] ?? { label: c.status, tone: 'dim' }
}

export function simState(s: Sim): { label: string; tone: Tone } | null {
  if (s.status === 'disabled') return { label: '已停用', tone: 'dim' }
  if (s.no_service) return { label: '无服务', tone: 'bad' }
  if (s.status === 'fused') return { label: '熔断中', tone: 'bad' }
  if (s.total_limit > 0 && s.total_sent >= s.total_limit) return { label: '总量用完', tone: 'bad' }
  if (s.sent_today >= s.daily_limit) return { label: '今日已满', tone: 'warn' }
  if (s.total_limit > 0 && s.total_sent >= s.total_limit * 0.9) return { label: '即将用完', tone: 'warn' }
  return null
}

const pad = (n: number) => String(n).padStart(2, '0')

/** 14:02, or 12-14 14:02 when not today */
export function shortTime(iso: string | null | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  const now = new Date()
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  if (d.toDateString() === now.toDateString()) return hm
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hm}`
}

export function fullTime(iso: string | null | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

export function dateOnly(iso: string | null | undefined): string {
  if (!iso) return '长期'
  const d = new Date(iso)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

export function timeAgo(iso: string | null | undefined): string {
  if (!iso) return '从未'
  const s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000))
  if (s < 60) return `${s} 秒前`
  if (s < 3600) return `${Math.floor(s / 60)} 分钟前`
  if (s < 86400) return `${Math.floor(s / 3600)} 小时前`
  return `${Math.floor(s / 86400)} 天前`
}

export function maskPhone(p: string): string {
  return p && p.length >= 11 ? `${p.slice(0, 3)}****${p.slice(-4)}` : p || '—'
}

/** Drop the scheme so links fit in a table cell. */
export function shortUrl(u: string): string {
  return u.replace(/^https?:\/\//, '')
}

export function formatCardCode(raw: string): string {
  const v = raw.replace(/[^A-Za-z0-9]/g, '').toUpperCase().slice(0, 16)
  return v.match(/.{1,4}/g)?.join('-') ?? ''
}

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    const ok = document.execCommand('copy')
    ta.remove()
    return ok
  }
}
