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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { toIntlLocale } from '@/i18n/languages'
import { api } from '@/lib/api'
import { formatCnyFen } from '@/lib/currency'
import {
  requireServerSuccess,
  getServerErrorMessage,
} from '@/lib/server-error-message'

import type { Account, Customer, Entry, Payout } from './api'

export type Task = { partner: Account; title: string } & (
  | {
      type: 'account'
      action: 'approve' | 'reject' | 'enable' | 'disable' | 'commission'
    }
  | { type: 'create'; row: Customer }
  | {
      type: 'commissions'
      row: Entry
      action: 'approve' | 'reject' | 'reverse'
    }
  | { type: 'settlements'; row: Payout; action: 'approve' | 'reject' | 'pay' }
)
export type OpenTask = (task: Task) => void

function monthAt(seconds: number) {
  return new Date((seconds + 28800) * 1000).toISOString().slice(0, 7)
}
function minorUnits(value: string) {
  if (!/^\d+(?:\.\d{1,2})?$/.test(value)) return Number.NaN
  const [whole, decimal = ''] = value.split('.')
  const n = Number(whole + decimal.padEnd(2, '0'))
  return Number.isSafeInteger(n) ? n : Number.NaN
}
export function AdminConfirm({
  task,
  close,
}: {
  task: Task
  close: () => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const client = useQueryClient()
  const locked = useRef(false)
  const [value, setValue] = useState('')
  const [basis, setBasis] = useState('')
  const [checked, setChecked] = useState(false)
  const [period, setPeriod] = useState('')
  const [voucher, setVoucher] = useState('')
  const { partner: p } = task
  const base = '/api/partners'
  let path = `${base}/admin/${p.id}`
  let body: Record<string, string | number | boolean> = {}
  let valid = true
  const rate = task.type === 'account' && task.action === 'commission'
  const pay = task.type === 'settlements' && task.action === 'pay'
  const reason =
    task.type === 'create' ||
    (task.type === 'commissions' && task.action === 'reverse')
  const n = minorUnits(value)
  const current = monthAt(Date.now() / 1000)
  const first = task.type === 'create' ? monthAt(task.row.bound_at) : ''
  let desc = `${t('Partner ID')} #${p.id} · ${t('User ID')} #${p.user_id}`
  if (task.type === 'account') {
    path = `${base}/${p.id}/${task.action}`
    if (rate) {
      body = { commission_bps: n }
      valid = n >= 0 && n <= 10000 && n !== p.commission_bps
      desc += ` · ${p.commission_bps} bps`
    }
  } else if (task.type === 'create') {
    path += '/commissions'
    desc += ` · ${t('Customer ID')} #${task.row.customer_id}`
    valid =
      checked &&
      n > 0 &&
      /^\d{4}-(0[1-9]|1[0-2])$/.test(period) &&
      period >= first &&
      period <= current
    body = {
      customer_id: task.row.customer_id,
      period,
      currency: 'CNY',
      verified_net_fen: n,
      refunds_verified: checked,
      basis: basis.trim(),
    }
  } else {
    path += `/${task.type}/${task.row.id}/${task.action}`
    desc += ` · ${
      task.type === 'commissions' ? t('Commission') : t('Settlement history')
    } #${task.row.id} · ${task.row.period} · ${formatCnyFen(
      task.row.amount_fen,
      locale
    )}`
    if (reason) body = { basis: basis.trim() }
    if (pay) {
      const code = voucher.trim().toUpperCase()
      valid = checked && /^[A-Z0-9][A-Z0-9._/-]{0,63}$/.test(code)
      body = { voucher: code }
    }
  }
  if (reason && !basis.trim()) valid = false
  const write = useMutation({
    retry: false,
    mutationFn: async () => {
      const response =
        task.type === 'account'
          ? await api.put(path, body)
          : await api.post(path, body)
      requireServerSuccess(response.data)
    },
    onError: () => {
      locked.current = false
    },
    onSuccess: async () => {
      toast.success(t('Success'))
      await client.invalidateQueries({ queryKey: ['partner'] })
      close()
    },
  })
  return (
    <ConfirmDialog
      title={task.title}
      desc={desc}
      open
      onOpenChange={(open) => {
        if (!open && !locked.current) close()
      }}
      disabled={!valid}
      isLoading={write.isPending}
      confirmText={t('Confirm')}
      handleConfirm={() => {
        if (locked.current || !valid) return
        locked.current = true
        write.mutate()
      }}
    >
      <div className='max-h-[55dvh] space-y-4 overflow-y-auto text-sm'>
        {task.type === 'create' && (
          <label className='block'>
            {t('Period')} · UTC+8
            <Input
              type='month'
              placeholder='YYYY-MM'
              min={first}
              max={current}
              value={period}
              onChange={(e) => setPeriod(e.target.value)}
            />
          </label>
        )}
        {(rate || task.type === 'create') && (
          <label className='block'>
            {rate
              ? `${t('Commission rate')} % (0–100)`
              : `${t('Verified net usage')} (CNY)`}
            <Input
              inputMode='decimal'
              maxLength={18}
              value={value}
              placeholder='0.00'
              aria-invalid={
                !!value && (!Number.isFinite(n) || (rate ? n > 10000 : n === 0))
              }
              onChange={(e) => setValue(e.target.value)}
            />
            {Number.isFinite(n) && (
              <strong>{rate ? `${n} bps` : formatCnyFen(n, locale)}</strong>
            )}
          </label>
        )}
        {reason && (
          <label className='block'>
            {t('Calculation basis')}
            <Textarea
              value={basis}
              maxLength={1000}
              onChange={(e) => setBasis(e.target.value)}
            />
          </label>
        )}
        {pay && (
          <>
            <p className='text-destructive font-medium'>
              {t('Pay first. This only records a completed payment.')}
            </p>
            <label className='block'>
              {t('Payment reference')}
              <Input
                value={voucher}
                maxLength={64}
                placeholder='A–Z 0–9 . _ / -'
                onChange={(e) => setVoucher(e.target.value)}
              />
            </label>
          </>
        )}
        {(pay || task.type === 'create') && (
          <label className='flex items-center gap-2'>
            <Checkbox checked={checked} onCheckedChange={setChecked} />
            {pay ? t('Payment completed') : t('Refunds verified')}
          </label>
        )}
        {write.error && (
          <p role='alert' className='text-destructive'>
            {getServerErrorMessage(write.error) || t('Operation failed')}
          </p>
        )}
      </div>
    </ConfirmDialog>
  )
}
