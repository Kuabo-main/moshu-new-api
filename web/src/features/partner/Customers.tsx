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
import { Users, UserPlus, WalletCards } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DatePicker } from '@/components/date-picker'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useDebounce } from '@/hooks/use-debounce'
import { toIntlLocale } from '@/i18n/languages'
import dayjs from '@/lib/dayjs'
import { formatNumber, formatTimestamp } from '@/lib/format'

import { usePartner, type Activity, type Customer } from './api'
import { Feedback, Metrics, Records } from './Shared'

function TopUps({ activity }: { activity: Activity }) {
  const values = Object.entries(activity.top_up_money_by_provider)
  if (!values.length) return <>—</>
  return (
    <>
      {values.map(([name, amount]) => (
        <span className='block' key={name}>
          {name} · {amount}
        </span>
      ))}
    </>
  )
}

export function Customers({
  overview = false,
  admin,
  action,
}: {
  overview?: boolean
  admin?: { partner_id?: number }
  action?: (row: Customer) => React.ReactNode
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [period, setPeriod] = useState('all')
  const [joined, setJoined] = useState(false)
  const [from, setFrom] = useState<Date>()
  const [to, setTo] = useState<Date>()
  const [keyword, setQ] = useState('')
  const q = useDebounce(keyword.trim(), 300)
  const [page, setPage] = useState({ pageIndex: 0, pageSize: 10 })
  const reset = () => setPage((prev) => ({ ...prev, pageIndex: 0 }))
  const custom = period === 'custom'
  const valid = !custom || !!(from && to && from <= to)
  const params: Record<string, string | number> = { period, q, ...admin }
  if (custom && valid) {
    if (joined) {
      params.period = 'all'
    }
    params[joined ? 'joined_from' : 'from'] = dayjs(from).format('YYYY-MM-DD')
    params[joined ? 'joined_to' : 'to'] = dayjs(to).format('YYYY-MM-DD')
  }
  const stats = usePartner(admin ? 'admin/stats' : 'me/stats', params, valid)
  const list = usePartner(
    admin ? 'admin/customers' : 'me/customers',
    { ...params, p: page.pageIndex + 1, page_size: page.pageSize },
    valid && !overview
  )
  const total = stats.data?.totals
  const last = (time: number) => (time ? formatTimestamp(time) : '—')
  const quota = (value: string) =>
    Number.isSafeInteger(Number(value))
      ? formatNumber(Number(value), locale)
      : value
  return (
    <section className='min-w-0 space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <h3 className='font-semibold'>
          {t('Customer activity')}{' '}
          <span className='text-muted-foreground text-xs font-normal'>
            UTC+8
          </span>
        </h3>
        <div className='flex flex-wrap gap-1'>
          {Object.entries({
            today: t('Today'),
            month: t('This month'),
            all: t('All time'),
            custom: t('Custom'),
          }).map(([key, label]) => (
            <Button
              key={key}
              size='sm'
              variant={period === key ? 'secondary' : 'ghost'}
              aria-pressed={period === key}
              onClick={() => {
                setPeriod(key)
                reset()
              }}
            >
              {label}
            </Button>
          ))}
        </div>
      </div>
      {custom && (
        <div className='flex flex-wrap items-center gap-2'>
          {!overview && (
            <Button
              variant={joined ? 'secondary' : 'outline'}
              aria-pressed={joined}
              onClick={() => {
                setJoined(!joined)
                reset()
              }}
            >
              {t('Filter by join date')}
            </Button>
          )}
          <DatePicker
            selected={from}
            onSelect={(v) => {
              setFrom(v)
              reset()
            }}
            placeholder={t('Start date')}
          />
          <DatePicker
            selected={to}
            onSelect={(v) => {
              setTo(v)
              reset()
            }}
            placeholder={t('End date')}
          />
          {!valid && (
            <span role='status' className='text-muted-foreground text-sm'>
              {t('Select a valid date range')}
            </span>
          )}
        </div>
      )}
      {!overview && (
        <Input
          type='search'
          className='max-w-sm'
          aria-label={t('Customer ID or username')}
          placeholder={t('Customer ID or username')}
          value={keyword}
          maxLength={20}
          onChange={(e) => {
            setQ(e.target.value)
            reset()
          }}
        />
      )}
      {valid && (
        <>
          {stats.error || !total ? (
            <Feedback query={stats} />
          ) : (
            <Metrics
              items={[
                [
                  t('Customers'),
                  formatNumber(total.customer_count, locale),
                  Users,
                ],
                [
                  t('New customers'),
                  formatNumber(total.new_customer_count, locale),
                  UserPlus,
                ],
                [
                  t('Paying customers'),
                  formatNumber(total.paying_customer_count, locale),
                  WalletCards,
                ],
                [
                  t('Successful top-ups'),
                  <TopUps key='topups' activity={total} />,
                ],
                [t('Consumed quota'), quota(total.consumed_quota)],
                [t('Refunded quota'), quota(total.refunded_quota)],
                [
                  t('Consumption count'),
                  formatNumber(total.consume_count, locale),
                ],
                [t('Last consumption'), last(total.last_consumed_at)],
                [t('Cash refunds'), t('Unverified')],
              ]}
            />
          )}
          <p className='text-muted-foreground text-xs'>
            {t(
              'Top-ups use original provider amounts. Currency is unverified. Quota is not cash.'
            )}
          </p>
          {!overview &&
            (list.error || !list.data ? (
              <Feedback query={list} />
            ) : (
              <Records
                page={list.data}
                pagination={page}
                onPaginationChange={setPage}
                rowKey={(row) => row.customer_id}
                columns={[
                  ...(admin
                    ? [
                        {
                          id: 'partner',
                          header: t('Partner ID'),
                          cell: (r: Customer) => String(r.partner_id),
                        },
                      ]
                    : []),
                  ...(action
                    ? [{ id: 'actions', header: t('Actions'), cell: action }]
                    : []),
                  {
                    id: 'customer',
                    header: t('Customer ID'),
                    cell: (r) => `#${r.customer_id}`,
                  },
                  {
                    id: 'joined',
                    header: t('Joined at'),
                    cell: (r) => formatTimestamp(r.bound_at),
                  },
                  {
                    id: 'topups',
                    header: t('Successful top-ups'),
                    cell: (r) => <TopUps activity={r} />,
                  },
                  {
                    id: 'cash-refunds',
                    header: t('Cash refunds'),
                    cell: () => t('Unverified'),
                  },
                  {
                    id: 'quota',
                    header: t('Consumed quota'),
                    cell: (r) => quota(r.consumed_quota),
                  },
                  {
                    id: 'refund',
                    header: t('Refunded quota'),
                    cell: (r) => quota(r.refunded_quota),
                  },
                  {
                    id: 'count',
                    header: t('Consumption count'),
                    cell: (r) => formatNumber(r.consume_count, locale),
                  },
                  {
                    id: 'last',
                    header: t('Last consumption'),
                    cell: (r) => last(r.last_consumed_at),
                  },
                ]}
              />
            ))}
        </>
      )}
    </section>
  )
}
