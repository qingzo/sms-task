// Shapes returned by the Go server (server/internal/model).

export interface PageResult<T> {
  items: T[]
  total: number
  page: number
  size: number
}

export type CardStatus = 'active' | 'disabled' | 'expired'

export interface Card {
  id: number
  code: string
  total: number
  used: number
  frozen: number
  status: CardStatus
  expires_at: string | null
  batch_no: string
  remark: string
  created_at: string
}

export type LedgerType = 'freeze' | 'settle' | 'release' | 'recharge' | 'adjust'

export interface LedgerEntry {
  id: number
  card_id: number
  type: LedgerType
  delta: number
  balance_after: number
  task_id: number | null
  operator_type: string
  remark: string
  created_at: string
}

export type TaskStatus = 'pending' | 'queued' | 'assigned' | 'sending' | 'verifying' | 'success' | 'failed' | 'expired' | 'cancelled'

export interface Task {
  id: number
  task_no: string
  card_id: number
  source_url: string
  target_phone: string
  content: string
  status: TaskStatus
  sim_id: number | null
  device_id: number | null
  attempt: number
  max_retry: number
  expire_at: string | null
  finished_at: string | null
  fail_reason: string
  created_at: string
  card_code: string
  device_name: string
  sim_phone: string
}

export interface TaskEvent {
  id: number
  task_id: number
  from_status: string
  to_status: TaskStatus
  actor_type: '' | 'client' | 'admin' | 'device' | 'system'
  sim_id: number | null
  device_id: number | null
  detail: Record<string, unknown> | null
  created_at: string
}

export interface TaskDetail {
  task: Task
  events: TaskEvent[]
}

export type SimStatus = 'active' | 'disabled' | 'fused'

export interface Sim {
  id: number
  device_id: number
  slot: number
  phone_number: string
  iccid: string
  carrier: string
  status: SimStatus
  /** The phone reports the card is not registered on any network; it gets no tasks */
  no_service: boolean
  /** Limits in effect: the card's own value when *_custom, otherwise the default in settings */
  total_limit: number
  total_custom: boolean
  total_sent: number
  daily_limit: number
  daily_custom: boolean
  sent_today: number
  fail_streak: number
  last_sent_at: string | null
  cool_until: string | null
}

export interface Device {
  id: number
  name: string
  status: 'online' | 'offline'
  last_heartbeat_at: string | null
  app_version: string
  ip: string
  meta: { model?: string; battery?: number; signal?: number } | null
  created_at: string
  sims: Sim[]
}

/** A phone waiting for an admin to approve it */
export interface Enrollment {
  id: number
  pair_code: string
  model: string
  app_version: string
  ip: string
  last_seen_at: string
  created_at: string
}

export interface Settings {
  task_expire_minutes: number
  ack_timeout_seconds: number
  verify_timeout_seconds: number
  max_retry: number
  sim_daily_limit: number
  sim_total_limit: number
  send_interval_seconds: number
  fuse_threshold: number
  fuse_duration_minutes: number
  heartbeat_timeout_seconds: number
}

export interface AuditLog {
  id: number
  admin_id: number | null
  action: string
  target_type: string
  target_id: number | null
  before_data: Record<string, unknown> | null
  after_data: Record<string, unknown> | null
  ip: string
  created_at: string
}

export interface ParserLog {
  id: number
  task_id: number
  task_no?: string
  step: string
  attempt: number
  proxy: string
  http_status: number
  latency_ms: number
  payload: string
  error: string
  created_at: string
}

export interface Dashboard {
  stats: {
    today_tasks: number
    success_rate: number
    online_devices: number
    total_devices: number
    available_sims: number
    total_sims: number
    queued_tasks: number
    waiting_devices: number
  }
  hourly: { hour: number; count: number }[]
  fail_reasons: { reason: string; count: number }[]
}
