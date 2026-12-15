import type { PageResult } from './types'

const MAX_ROWS = 10000

/** Fetches every page of a list endpoint (up to MAX_ROWS rows). */
export async function fetchAll<T>(get: (page: number, size: number) => Promise<PageResult<T>>): Promise<T[]> {
  const out: T[] = []
  for (let page = 1; out.length < MAX_ROWS; page++) {
    const r = await get(page, 100)
    out.push(...r.items)
    if (r.items.length < 100 || out.length >= r.total) break
  }
  return out
}

/** Saves rows as a CSV file that Excel opens with Chinese text intact. */
export function downloadCSV(filename: string, header: string[], rows: (string | number | null | undefined)[][]) {
  const cell = (v: string | number | null | undefined) => {
    const s = v == null ? '' : String(v)
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const text = [header, ...rows].map((r) => r.map(cell).join(',')).join('\r\n')
  const blob = new Blob(['﻿' + text], { type: 'text/csv;charset=utf-8' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = filename
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

export function stamp(): string {
  const d = new Date()
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}`
}
