/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { Account } from './api'

export function statementTime(seconds: number) {
  return new Date((seconds + 28800) * 1000)
    .toISOString()
    .slice(0, 19)
    .replace('T', ' ')
}

export function statementWindows(
  partner: Account,
  bound: number,
  month: string,
  now: number
) {
  if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) return []
  const start = Date.parse(`${month}-01T00:00:00+08:00`) / 1000
  const end =
    Date.UTC(Number(month.slice(0, 4)), Number(month.slice(5)), 1) / 1000 -
    28800
  const rate = [...(partner.rates ?? [])]
    .reverse()
    .find((r) => r.effective_at < end)
  if (!rate?.bps) return []
  const lower = Math.max(start, bound, rate.effective_at)
  const upper = Math.min(end - 1, now)
  const windows: { from: number; through: number }[] = []
  const states = partner.states ?? []
  for (const [i, state] of states.entries()) {
    if (state.status !== 'active') continue
    const from = Math.max(lower, state.effective_at)
    const through = Math.min(upper, (states[i + 1]?.effective_at ?? end) - 1)
    if (from <= through) windows.push({ from, through })
  }
  return windows
}
