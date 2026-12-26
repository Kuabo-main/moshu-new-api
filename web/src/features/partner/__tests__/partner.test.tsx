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

import { Customers } from '../Customers'
import { Finance } from '../Finance'
import { PartnerPanel } from '../index'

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
  cash_enabled: true,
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
const empty = { total: 0, items: [] }
it('requires confirmation and sends only the chosen business type', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  mount(<PartnerPanel />, { me: null })
  fireEvent.click(
    await screen.findByRole('button', { name: 'Apply as a business' })
  )
  expect(post).not.toHaveBeenCalled()
  fireEvent.click(await screen.findByRole('button', { name: 'Submit' }))
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith('/api/partners/apply', {
      kind: 'enterprise',
    })
  )
})
it.each(['pending', 'rejected'])(
  'does not request protected lists for %s accounts',
  async (status) => {
    const get = mount(<PartnerPanel />, {
      me: { kind: 'individual', status, created_at: 100 },
    })
    await screen.findByText('Individual partner')
    expect(get).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('tab')).toBeNull()
  }
)
it('shows only financial history for a disabled account', async () => {
  const get = mount(<PartnerPanel />, {
    me: { kind: 'enterprise', status: 'disabled', created_at: 1 },
    'me/commission-summary': summary,
    'me/commissions': empty,
  })
  await screen.findByText('No records found')
  expect(screen.queryByText('Request full settlement')).toBeNull()
  expect(
    get.mock.calls.some(
      ([url]) => url.endsWith('/link') || url.endsWith('/stats')
    )
  ).toBe(false)
})
it('uses the encoded referral and marks missing cash refunds as unverified across languages', async () => {
  const link = 'https://example.org/sign-up?aff=A%2BB'
  mount(<PartnerPanel />, {
    me: {
      kind: 'individual',
      status: 'active',
      commission_bps: 1250,
      created_at: 1,
    },
    'me/link': { link },
    'me/stats': {
      totals: {
        customer_count: 3,
        new_customer_count: 2,
        paying_customer_count: 1,
        consumed_quota: '500000',
        refunded_quota: '10',
        consume_count: 4,
        top_up_money_by_provider: { stripe: '1.05' },
      },
    },
    'me/commission-summary': summary,
  })
  await screen.findByText('A+B')
  expect(screen.getByText(link)).toBeVisible()
  expect(await screen.findByText('Unverified')).toBeVisible()
  await act(async () => {
    await lang.changeLanguage('zh')
  })
  expect(screen.getByText('未核验')).toBeVisible()
})
it('resolves a relative referral link against the console origin', async () => {
  mount(<PartnerPanel />, {
    me: {
      kind: 'individual',
      status: 'active',
      commission_bps: 100,
      created_at: 1,
    },
    'me/link': { link: '/sign-up?aff=x%2By' },
    'me/commission-summary': summary,
  })
  await screen.findByText('x+y')
  expect(
    screen.getByText(`${window.location.origin}/sign-up?aff=x%2By`)
  ).toBeVisible()
})

it('blocks submission on missing requestable amount', async () => {
  mount(<Finance disabled={false} />, {
    'me/commission-summary': {
      ...summary,
      totals: { ...summary.totals, requestable: undefined },
    },
    'me/commissions': empty,
  })
  expect(
    await screen.findByRole('button', { name: 'Request full settlement' })
  ).toBeDisabled()
})
it('submits the full server amount once while confirmation is pending', async () => {
  let finish!: () => void
  const wait = new Promise<void>((resolve) => {
    finish = resolve
  })
  const post = vi.spyOn(api, 'post').mockImplementation(async () => {
    await wait
    return { data: { success: true } }
  })
  mount(<Finance disabled={false} />, {
    'me/commission-summary': summary,
    'me/commissions': empty,
  })
  fireEvent.click(
    await screen.findByRole('button', { name: 'Request full settlement' })
  )
  const confirm = await screen.findByRole('button', { name: 'Confirm' })
  fireEvent.click(confirm)
  await waitFor(() => expect(confirm).toBeDisabled())
  fireEvent.click(confirm)
  expect(post).toHaveBeenCalledTimes(1)
  expect(post).toHaveBeenCalledWith('/api/partners/me/settlements', {
    amount_fen: 750,
    currency: 'CNY',
    period: expect.stringMatching(/^\d{4}-\d\d$/),
  })
  await act(async () => {
    finish()
  })
})
it('shows permission errors instead of an application after a denied status request', async () => {
  mount(<PartnerPanel />, {})
  expect(await screen.findByText('Access denied')).toBeVisible()
  expect(screen.queryByText('Become a partner')).toBeNull()
})
it('pages customer data and resets to page one for searches', async () => {
  const row = {
    customer_id: 33,
    bound_at: 1,
    consumed_quota: '42',
    refunded_quota: '2',
    consume_count: 1,
    top_up_money_by_provider: {},
  }
  const get = mount(<Customers />, {
    'me/customers': { items: [row], total: 11 },
    'me/stats': { totals: row },
  })
  await screen.findByText('#33')
  expect(screen.getAllByText('Unverified')).toHaveLength(2)
  fireEvent.click(screen.getByRole('button', { name: 'Go to next page' }))
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      '/api/partners/me/customers',
      expect.objectContaining({ params: expect.objectContaining({ p: 2 }) })
    )
  )
  fireEvent.change(screen.getByRole('searchbox'), {
    target: { value: 'alice' },
  })
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      '/api/partners/me/customers',
      expect.objectContaining({
        params: expect.objectContaining({ q: 'alice', p: 1 }),
      })
    )
  )
})

it('requires both date boundaries before sending custom reports', async () => {
  const get = mount(<Customers />, {
    'me/customers': empty,
    'me/stats': {
      totals: {
        consumed_quota: '0',
        refunded_quota: '0',
        top_up_money_by_provider: {},
      },
    },
  })
  await screen.findByText('No records found')
  fireEvent.click(screen.getByRole('button', { name: 'Custom' }))
  expect(await screen.findByRole('status')).toHaveTextContent(
    'Select a valid date range'
  )
  expect(get).not.toHaveBeenCalledWith(
    '/api/partners/me/stats',
    expect.objectContaining({
      params: expect.objectContaining({ period: 'custom' }),
    })
  )
  fireEvent.click(screen.getByRole('button', { name: 'Today' }))
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      '/api/partners/me/stats',
      expect.objectContaining({
        params: expect.objectContaining({ period: 'today' }),
      })
    )
  )
})

it('links a negative reversal to its source and displays settlement history', async () => {
  const entry = {
    id: 42,
    period: '2024-01',
    amount_fen: -50,
    verified_net_fen: -500,
    customer_id: 33,
    commission_bps: 1000,
    status: 'offset',
    reversal_of: 12,
    settlement_id: 19,
    created_at: 100,
  }
  mount(<Finance disabled={false} />, {
    'me/commission-summary': summary,
    'me/commissions': { total: 1, items: [entry] },
    'me/settlements': {
      total: 1,
      items: [
        {
          id: 19,
          period: '2024-01',
          amount_fen: 100,
          status: 'approved',
          applied_at: 200,
        },
      ],
    },
  })
  expect(await screen.findByText('Reversal #12')).toBeVisible()
  expect(screen.getByText('#19')).toBeVisible()
  expect(screen.getByText('Offset applied')).toBeVisible()
  fireEvent.click(screen.getByRole('tab', { name: 'Settlement history' }))
  expect(await screen.findByText('#19')).toBeVisible()
  expect(screen.getByText('Approved')).toBeVisible()
})
