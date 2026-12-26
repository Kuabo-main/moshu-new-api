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
import {
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'

import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

export type Partner = {
  kind: 'individual' | 'enterprise'
  status: 'pending' | 'active' | 'disabled' | 'rejected'
  commission_bps: number
  created_at: number
  reviewed_at: number | null
}
export type Activity = {
  consumed_quota: string
  refunded_quota: string
  consume_count: number
  last_consumed_at: number
  top_up_money_by_provider: Record<string, string>
}
export type Stats = Activity & {
  customer_count: number
  new_customer_count: number
  paying_customer_count: number
}
export type Customer = Activity & {
  partner_id: number
  customer_id: number
  bound_at: number
}
export type Commission = {
  id: number
  customer_id: number
  period: string
  commission_bps: number
  amount_fen: number
  verified_net_fen: number
  status: string
  reversal_of?: number
  created_at: number
  settlement_id?: number
}
export type Settlement = {
  id: number
  period: string
  amount_fen: number
  status: string
  applied_at: number
  reviewed_at?: number
  paid_at?: number
}
export type Page<T> = { items: T[]; total: number }
type Summary = {
  cash_enabled: boolean
  currency: 'CNY'
  unit: 'fen'
  totals: {
    pending: string
    available: string
    held: string
    reserved: string
    paid: string
    requestable?: string
  }
}
export type Account = Partner & {
  rates?: { id: number; effective_at: number; bps: number }[]
  states?: { id: number; effective_at: number; status: string }[]
  id: number
  user_id: number
  reviewer_id?: number
}
export type Entry = Commission & {
  statement_id?: string
  intervals?: string
  partner_id: number
  created_by: number
  basis: string
  refunds_verified: boolean
  reviewer_id?: number
  reviewed_at?: number
}
export type Payout = Settlement & {
  partner_id: number
  voucher?: string
  paid_by?: number
  reviewer_id?: number
}
type Audit = {
  id: number
  partner_id: number
  action: string
  actor_id: number
  commission_id: number
  settlement_id: number
  created_at: number
}
type Endpoints = {
  'admin/cash': { enabled: boolean }
  'admin/customers': Page<Customer>
  'admin/stats': { totals: Stats }
  'admin/commission-summary': Summary
  'admin/commissions': Page<Entry>
  'admin/settlements': Page<Payout>
  'admin/finance-events': Page<Audit>
  me: Partner | null
  'me/link': { link: string; aff_count: number }
  'me/stats': { totals: Stats }
  'me/customers': Page<Customer>
  'me/commission-summary': Summary
  'me/commissions': Page<Commission>
  'me/settlements': Page<Settlement>
}
type Envelope<T> = { success: boolean; data: T }

export function usePartner<K extends keyof Endpoints>(
  path: K,
  params: Record<string, string | number> = {},
  enabled = true
) {
  const id = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['partner', id, path, params],
    enabled: !!id && enabled,
    retry: false,
    staleTime: 0,
    gcTime: 0,
    queryFn: async ({ signal }) => {
      const res = await api.get<Envelope<Endpoints[K]>>(
        `/api/partners/${path}`,
        { params, signal }
      )
      return requireServerSuccess(res.data).data
    },
  })
}

type Writes = {
  apply: { kind: Partner['kind'] }
  'me/settlements': { period: string; currency: 'CNY'; amount_fen: number }
}
export function usePartnerWrite<K extends keyof Writes>(path: K) {
  const client = useQueryClient()
  const id = useAuthStore((s) => s.auth.user?.id)
  const busy = useIsMutating({ mutationKey: ['partner', id, path] }) > 0
  const mutation = useMutation({
    mutationKey: ['partner', id, path],
    retry: false,
    mutationFn: async (body: Writes[K]) => {
      requireServerSuccess((await api.post(`/api/partners/${path}`, body)).data)
    },
    onSettled: () => client.invalidateQueries({ queryKey: ['partner', id] }),
  })
  return {
    mutate: mutation.mutate,
    isPending: busy || mutation.isPending,
    isSuccess: mutation.isSuccess,
  }
}
