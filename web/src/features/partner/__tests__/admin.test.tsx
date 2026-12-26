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

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { AdminPanel, PartnerAdmin } from '../Admin'
import { statementWindows } from '../statement'

const lang = createInstance()
beforeEach(async () => {
  await lang.use(initReactI18next).init({
    lng: 'en',
    fallbackLng: false,
    nsSeparator: false,
    resources: { en, zh },
    interpolation: { escapeValue: false },
  })
  useAuthStore.getState().auth.setUser({ id: 7, username: 'partner', role: 1 })
})
afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.setUser(null)
  vi.restoreAllMocks()
})
function mount(content: React.ReactNode, values: Record<string, unknown>) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const get = vi.spyOn(api, 'get').mockImplementation(async (url: string) => {
    const key = url.replace('/api/partners/', '')
    if (!(key in values)) throw { response: { status: 403 } }
    return { data: { success: true, data: values[key] } }
  })
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={lang}>{content}</I18nextProvider>
    </QueryClientProvider>
  )
  return get
}
const summary = {
  currency: 'CNY',
  unit: 'fen',
  totals: {
    available: '1250',
    paid: '200',
    held: '0',
    reserved: '0',
    pending: '500',
    requestable: '750',
  },
}

const account = {
  rates: [{ id: 1, bps: 1250, effective_at: 3 }],
  states: [{ id: 1, status: 'active', effective_at: 2 }],
  id: 5,
  user_id: 22,
  kind: 'individual',
  status: 'active',
  commission_bps: 1250,
  created_at: 1,
  reviewed_at: 2,
}
const directory = { items: [account], total: 1 }
const activity = {
  top_up_money_by_provider: {},
  consumed_quota: '0',
  refunded_quota: '0',
  consume_count: 0,
  customer_count: 1,
  new_customer_count: 1,
  paying_customer_count: 0,
}
function admin(data: Record<string, unknown> = {}) {
  useAuthStore.getState().auth.setUser({ id: 7, username: 'manager', role: 10 })
  return mount(<AdminPanel actor={7} />, {
    '/api/partners': directory,
    'admin/cash': { enabled: true },
    'admin/stats': { totals: activity },
    'admin/commission-summary': summary,
    ...data,
  })
}
it('denies ordinary users before any admin request', () => {
  const get = mount(<PartnerAdmin />, {})
  expect(screen.getByRole('alert')).toHaveTextContent('Access denied')
  expect(get).not.toHaveBeenCalled()
})
it.each([
  ['pending', 'Approve', 'approve'],
  ['pending', 'Reject', 'reject'],
  ['active', 'Disable', 'disable'],
  ['disabled', 'Enable', 'enable'],
])('confirms %s partner action %s', async (status, label, action) => {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  admin({ '/api/partners': { items: [{ ...account, status }], total: 1 } })
  fireEvent.click(await screen.findByRole('tab', { name: 'Referral partners' }))
  fireEvent.click(await screen.findByRole('button', { name: label }))
  expect(put).not.toHaveBeenCalled()
  fireEvent.click(await screen.findByRole('button', { name: 'Confirm' }))
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith(`/api/partners/5/${action}`, {})
  )
})
it('blocks edits on the administrator’s own account', async () => {
  admin({ '/api/partners': { items: [{ ...account, user_id: 7 }], total: 1 } })
  fireEvent.click(await screen.findByRole('tab', { name: 'Referral partners' }))
  await screen.findByText('#5')
  expect(screen.queryByRole('button', { name: 'Disable' })).toBeNull()
})
it('validates the rate and submits exact basis points', async () => {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  admin()
  fireEvent.click(await screen.findByRole('tab', { name: 'Referral partners' }))
  fireEvent.click(
    await screen.findByRole('button', { name: 'Commission rate' })
  )
  const input = await screen.findByPlaceholderText('0.00')
  fireEvent.change(input, { target: { value: '100.01' } })
  const confirm = screen.getByRole('button', { name: 'Confirm' })
  expect(confirm).toBeDisabled()
  fireEvent.change(input, { target: { value: '1.15' } })
  fireEvent.click(confirm)
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith('/api/partners/5/commission', {
      commission_bps: 115,
    })
  )
})
it('requires verified refunds and sends only net fen and attribution facts', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  admin({
    'admin/customers': {
      total: 1,
      items: [{ ...activity, customer_id: 99, partner_id: 5, bound_at: 100 }],
    },
  })
  fireEvent.click(await screen.findByRole('tab', { name: 'Customer list' }))
  fireEvent.click(
    await screen.findByRole('button', { name: 'Enter commission' })
  )
  fireEvent.change(await screen.findByPlaceholderText('YYYY-MM'), {
    target: { value: '2025-01' },
  })
  fireEvent.change(screen.getByPlaceholderText('0.00'), {
    target: { value: '2.01' },
  })
  fireEvent.change(screen.getByLabelText('Statement reference'), {
    target: { value: 's-1' },
  })
  fireEvent.change(screen.getByLabelText('Calculation basis'), {
    target: { value: 'invoice' },
  })
  const confirm = screen.getByRole('button', { name: 'Confirm' })
  expect(confirm).toBeDisabled()
  fireEvent.click(screen.getByRole('checkbox'))
  fireEvent.click(confirm)
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith('/api/partners/admin/5/commissions', {
      customer_id: 99,
      period: '2025-01',
      currency: 'CNY',
      verified_net_fen: 201,
      statement_id: 'S-1',
      intervals: [{ from: 1735660800, through: 1738339199, net_fen: 201 }],
      refunds_verified: true,
      basis: 'invoice',
    })
  )
})
const record = {
  partner_id: 5,
  id: 51,
  period: '2025-01',
  amount_fen: 125,
  status: 'pending',
}
it.each([7, 8])(
  'gates pending commission review by creator %i',
  async (created_by) => {
    admin({
      'admin/commissions': {
        total: 1,
        items: [
          {
            ...record,
            created_by,
            created_at: 1,
            commission_bps: 100,
            verified_net_fen: 12500,
            customer_id: 2,
            basis: 'invoice',
          },
        ],
      },
    })
    fireEvent.click(await screen.findByRole('tab', { name: 'Commissions' }))
    await screen.findByText('invoice')
    expect(!!screen.queryByRole('button', { name: 'Approve' })).toBe(
      created_by !== 7
    )
    expect(!!screen.queryByRole('button', { name: 'Reject' })).toBe(
      created_by !== 7
    )
  }
)
it('requires a real payment and valid reference and prevents duplicate payment registration', async () => {
  let finish!: () => void
  const waiting = new Promise<void>((resolve) => {
    finish = resolve
  })
  const post = vi.spyOn(api, 'post').mockImplementation(async () => {
    await waiting
    return { data: { success: true } }
  })
  admin({
    'admin/settlements': {
      total: 1,
      items: [{ ...record, status: 'approved', applied_at: 1 }],
    },
  })
  fireEvent.click(
    await screen.findByRole('tab', { name: 'Settlement history' })
  )
  fireEvent.click(await screen.findByRole('button', { name: 'Record payment' }))
  expect(
    await screen.findByText('Pay first. This only records a completed payment.')
  ).toBeVisible()
  const confirm = screen.getByRole('button', { name: 'Confirm' })
  const input = screen.getByLabelText('Payment reference')
  fireEvent.change(input, { target: { value: 'ref-1' } })
  expect(confirm).toBeDisabled()
  fireEvent.click(screen.getByRole('checkbox'))
  fireEvent.change(input, { target: { value: '!' } })
  expect(confirm).toBeDisabled()
  fireEvent.change(input, { target: { value: 'ref-1' } })
  fireEvent.click(confirm)
  fireEvent.click(confirm)
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/partners/admin/5/settlements/51/pay',
      { voucher: 'REF-1' }
    )
  )
  expect(post).toHaveBeenCalledTimes(1)
  await act(async () => {
    finish()
  })
})
it('keeps a rejected settlement operation visible for correction', async () => {
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: false, message: 'Operation failed' },
  })
  admin({
    'admin/settlements': { total: 1, items: [{ ...record, applied_at: 1 }] },
  })
  fireEvent.click(
    await screen.findByRole('tab', { name: 'Settlement history' })
  )
  fireEvent.click(await screen.findByRole('button', { name: 'Reject' }))
  fireEvent.click(await screen.findByRole('button', { name: 'Confirm' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Operation failed')
  expect(screen.getByRole('button', { name: 'Confirm' })).toBeEnabled()
})

it.each([
  ['pending', 'Approve', 'approve'],
  ['pending', 'Reject', 'reject'],
  ['available', 'Reversal', 'reverse'],
])(
  'posts the authorized %s commission action %s',
  async (status, label, action) => {
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValue({ data: { success: true } })
    admin({
      'admin/commissions': {
        total: 1,
        items: [
          {
            ...record,
            status,
            created_by: 8,
            created_at: 1,
            commission_bps: 100,
            verified_net_fen: 12500,
            customer_id: 2,
            basis: 'invoice',
          },
        ],
      },
    })
    fireEvent.click(await screen.findByRole('tab', { name: 'Commissions' }))
    fireEvent.click(await screen.findByRole('button', { name: label }))
    const confirm = await screen.findByRole('button', { name: 'Confirm' })
    if (action === 'reverse') {
      expect(confirm).toBeDisabled()
      fireEvent.change(screen.getByLabelText('Calculation basis'), {
        target: { value: 'refund' },
      })
    }
    fireEvent.click(confirm)
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(
        `/api/partners/admin/5/commissions/51/${action}`,
        action === 'reverse' ? { basis: 'refund' } : {}
      )
    )
  }
)
it('filters monthly activity and audit events by partner ID', async () => {
  const get = admin({
    'admin/finance-events': {
      total: 1,
      items: [
        {
          id: 1,
          action: 'settlement.pay',
          actor_id: 8,
          partner_id: 5,
          settlement_id: 51,
          created_at: 123,
        },
      ],
    },
  })
  fireEvent.change(await screen.findByLabelText('Partner ID'), {
    target: { value: '5' },
  })
  fireEvent.click(await screen.findByRole('button', { name: 'This month' }))
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      '/api/partners/admin/stats',
      expect.objectContaining({
        params: expect.objectContaining({ partner_id: 5, period: 'month' }),
      })
    )
  )
  fireEvent.click(screen.getByRole('tab', { name: 'Financial audit' }))
  expect(await screen.findByText('settlement.pay')).toBeVisible()
  expect(get).toHaveBeenCalledWith(
    '/api/partners/admin/finance-events',
    expect.objectContaining({
      params: expect.objectContaining({ partner_id: 5 }),
    })
  )
})
it('keeps paid settlements read-only and displays the payment reference', async () => {
  admin({
    'admin/settlements': {
      total: 1,
      items: [{ ...record, status: 'paid', applied_at: 1, voucher: 'REF-2' }],
    },
  })
  fireEvent.click(
    await screen.findByRole('tab', { name: 'Settlement history' })
  )
  expect(await screen.findByText('REF-2')).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Record payment' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'Reject' })).toBeNull()
})
it('blocks commission entry for a disabled partner', async () => {
  admin({
    '/api/partners': { total: 1, items: [{ ...account, status: 'disabled' }] },
    'admin/customers': {
      total: 1,
      items: [{ ...activity, customer_id: 99, partner_id: 5, bound_at: 100 }],
    },
  })
  fireEvent.click(await screen.findByRole('tab', { name: 'Customer list' }))
  await screen.findByText('#99')
  expect(screen.queryByRole('button', { name: 'Enter commission' })).toBeNull()
})

it('rejects a malformed partner ID instead of querying another partner', async () => {
  const get = admin()
  const field = await screen.findByLabelText('Partner ID')
  fireEvent.change(field, { target: { value: '5a' } })
  expect(field).toHaveAttribute('aria-invalid', 'true')
  expect(get).not.toHaveBeenCalledWith(
    '/api/partners/admin/stats',
    expect.objectContaining({
      params: expect.objectContaining({ partner_id: 5 }),
    })
  )
})
it('keeps the accounting month when narrowing the settlement scope', async () => {
  const get = admin({
    'admin/settlements': { items: [{ ...record, applied_at: 1 }], total: 11 },
  })
  fireEvent.click(
    await screen.findByRole('tab', { name: 'Settlement history' })
  )
  const month = await screen.findByLabelText('Period')
  fireEvent.change(month, { target: { value: '2025-02' } })
  fireEvent.click(
    await screen.findByRole('button', { name: 'Go to next page' })
  )
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      '/api/partners/admin/settlements',
      expect.objectContaining({
        params: expect.objectContaining({ period: '2025-02', p: 2 }),
      })
    )
  )
  fireEvent.change(screen.getByLabelText('Partner ID'), {
    target: { value: '5a' },
  })
  fireEvent.change(screen.getByLabelText('Partner ID'), {
    target: { value: '5' },
  })
  expect(screen.getByLabelText('Period')).toHaveValue('2025-02')
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      '/api/partners/admin/settlements',
      expect.objectContaining({
        params: expect.objectContaining({
          partner_id: 5,
          period: '2025-02',
          p: 1,
        }),
      })
    )
  )
})

it('keeps history readable with cash off and confirms enabling it', async () => {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  admin({
    'admin/cash': { enabled: false },
    'admin/settlements': {
      total: 1,
      items: [{ ...record, status: 'approved', applied_at: 1 }],
    },
  })
  fireEvent.click(
    await screen.findByRole('tab', { name: 'Settlement history' })
  )
  await screen.findByText('#51')
  expect(screen.queryByRole('button', { name: 'Record payment' })).toBeNull()
  fireEvent.click(
    screen.getByRole('button', {
      name: 'Enable Cash commissions and settlements',
    })
  )
  expect(put).not.toHaveBeenCalled()
  fireEvent.click(await screen.findByRole('button', { name: 'Confirm' }))
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith('/api/partners/admin/cash', {
      enabled: true,
    })
  )
})

it('excludes pre-rate and suspended usage and keeps the earlier month rate', () => {
  const start = 1735660800
  const accountWithHistory = {
    ...account,
    kind: 'individual' as const,
    status: 'active' as const,
    rates: [
      { id: 1, bps: 123, effective_at: start + 100 },
      { id: 2, bps: 0, effective_at: 1738339200 },
    ],
    states: [
      { id: 1, status: 'active', effective_at: start },
      { id: 2, status: 'disabled', effective_at: start + 200 },
      { id: 3, status: 'active', effective_at: start + 300 },
    ],
  }
  expect(
    statementWindows(accountWithHistory, start + 50, '2025-01', start + 500)
  ).toEqual([
    { from: start + 100, through: start + 199 },
    { from: start + 300, through: start + 500 },
  ])
  expect(
    statementWindows(
      { ...accountWithHistory, rates: undefined },
      start,
      '2025-01',
      start + 500
    )
  ).toEqual([])
  expect(
    statementWindows(accountWithHistory, start, '2025-02', 1738340000)
  ).toEqual([])
})
