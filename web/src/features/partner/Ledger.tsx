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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toIntlLocale } from '@/i18n/languages'
import { formatCnyFen } from '@/lib/currency'
import { formatTimestamp, formatNumber } from '@/lib/format'

import type { OpenTask } from './AdminConfirm'
import { usePartner, type Account, type Entry, type Payout } from './api'
import { CommissionOverview } from './Finance'
import { Feedback, Records, StateBadge } from './Shared'
import { statementTime } from './statement'

type Props = {
  enabled: boolean
  accounts: Map<number, Account>
  actor: number
  open: OpenTask
  partner_id?: number
}
export function Ledger({
  kind,
  period,
  setPeriod,
  ...props
}: Props & {
  kind: 'commissions' | 'settlements'
  period: string
  setPeriod: (period: string) => void
}) {
  const { t } = useTranslation()
  const valid = !period || /^\d{4}-(0[1-9]|1[0-2])$/.test(period)
  return (
    <div className='min-w-0 space-y-4'>
      <label className='flex items-center gap-3'>
        {t('Period')}
        <Input
          className='w-48'
          type='month'
          value={period}
          onChange={(e) => setPeriod(e.target.value)}
        />
      </label>
      {valid ? (
        <>
          {kind === 'commissions' && (
            <CommissionOverview
              admin={props.partner_id ? { partner_id: props.partner_id } : {}}
              disabled
              period={period}
            />
          )}
          <History key={period} {...props} period={period} kind={kind} />
        </>
      ) : (
        <p role='alert'>{t('Select a valid date range')}</p>
      )}
    </div>
  )
}
function History({
  kind,
  actor,
  accounts,
  open,
  period,
  partner_id,
  enabled,
}: Props & { kind: 'commissions' | 'settlements'; period: string }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [page, setPage] = useState({ pageIndex: 0, pageSize: 10 })
  const query = usePartner(
    kind === 'commissions' ? 'admin/commissions' : 'admin/settlements',
    {
      period,
      ...(partner_id ? { partner_id } : {}),
      p: page.pageIndex + 1,
      page_size: page.pageSize,
    }
  )
  if (query.error || !query.data) return <Feedback query={query} />
  function actions(row: Entry | Payout) {
    const partner = accounts.get(row.partner_id)
    if (
      !enabled ||
      !partner ||
      partner.user_id === actor ||
      !['active', 'disabled'].includes(partner.status)
    ) {
      return '—'
    }
    const approve = t('Approve')
    const reject = t('Reject')
    if ('created_by' in row) {
      if (
        row.status === 'pending' &&
        row.created_by &&
        row.created_by !== actor
      ) {
        return (
          <div className='flex gap-2'>
            {(partner.status === 'active' || row.reversal_of) && (
              <Button
                size='sm'
                onClick={() =>
                  open({
                    partner,
                    row,
                    type: 'commissions',
                    action: 'approve',
                    title: approve,
                  })
                }
              >
                {approve}
              </Button>
            )}
            <Button
              variant='outline'
              size='sm'
              onClick={() =>
                open({
                  partner,
                  row,
                  type: 'commissions',
                  action: 'reject',
                  title: reject,
                })
              }
            >
              {reject}
            </Button>
          </div>
        )
      }
      if (!row.reversal_of && ['available', 'paid'].includes(row.status)) {
        return (
          <Button
            size='sm'
            variant='outline'
            onClick={() =>
              open({
                partner,
                row,
                type: 'commissions',
                action: 'reverse',
                title: t('Reversal'),
              })
            }
          >
            {t('Reversal')}
          </Button>
        )
      }
    } else if (['pending', 'approved'].includes(row.status)) {
      const pending = row.status === 'pending'
      const title = pending ? approve : t('Record payment')
      return (
        <div className='flex gap-2'>
          <Button
            size='sm'
            onClick={() =>
              open({
                partner,
                row,
                type: 'settlements',
                action: pending ? 'approve' : 'pay',
                title,
              })
            }
          >
            {title}
          </Button>
          <Button
            variant='outline'
            size='sm'
            onClick={() =>
              open({
                partner,
                row,
                type: 'settlements',
                action: 'reject',
                title: reject,
              })
            }
          >
            {reject}
          </Button>
        </div>
      )
    }
    return '—'
  }
  return (
    <Records<Entry | Payout>
      page={query.data}
      pagination={page}
      onPaginationChange={setPage}
      rowKey={(r) => r.id}
      columns={[
        {
          id: 'id',
          header: t('ID'),
          cell: (r) => (
            <>
              #{r.id}
              {'reversal_of' in r && r.reversal_of && (
                <p className='text-destructive'>
                  {t('Reversal')} #{r.reversal_of}
                </p>
              )}
            </>
          ),
        },
        { id: 'partner', header: t('Partner ID'), cell: (r) => r.partner_id },
        { id: 'period', header: t('Period'), cell: (r) => r.period },
        {
          id: 'amount',
          header: t('Amount'),
          cell: (r) => formatCnyFen(r.amount_fen, locale),
        },
        {
          id: 'status',
          header: t('Status'),
          cell: (r) => <StateBadge status={r.status} />,
        },
        { id: 'actions', header: t('Actions'), cell: actions },
        {
          id: 'details',
          header:
            kind === 'commissions'
              ? t('Calculation basis')
              : t('Payment reference'),
          cell: (r) =>
            'created_by' in r ? (
              <div className='w-64 wrap-anywhere whitespace-normal'>
                {t('Customer ID')} #{r.customer_id} ·{' '}
                {formatCnyFen(r.verified_net_fen, locale)} ×{' '}
                {formatNumber(r.commission_bps / 100, locale)}%
                <p>
                  {r.refunds_verified ? t('Refunds verified') : t('Unverified')}
                </p>
                <p>
                  {t('Statement reference')} ·{' '}
                  {r.statement_id || t('Unverified')}
                </p>
                <p>{r.basis}</p>
                {r.intervals && (
                  <div>
                    {(
                      JSON.parse(r.intervals) as {
                        from: number
                        through: number
                        net_fen: number
                      }[]
                    ).map((s) => (
                      <p key={s.from}>
                        {statementTime(s.from)} – {statementTime(s.through)}{' '}
                        UTC+8 · {formatCnyFen(s.net_fen, locale)}
                      </p>
                    ))}
                  </div>
                )}
                {r.settlement_id && (
                  <p>
                    {t('Settlement history')} #{r.settlement_id}
                  </p>
                )}
              </div>
            ) : (
              <>
                {r.voucher || '—'}
                {r.paid_at && (
                  <p>
                    {t('Paid at')} {formatTimestamp(r.paid_at)} · #{r.paid_by}
                  </p>
                )}
              </>
            ),
        },
        {
          id: 'created',
          header: t('Created at'),
          cell: (r) =>
            'created_by' in r ? (
              <>
                {formatTimestamp(r.created_at)} · #{r.created_by}
              </>
            ) : (
              formatTimestamp(r.applied_at)
            ),
        },
        {
          id: 'review',
          header: t('Reviewed at'),
          cell: (r) =>
            r.reviewed_at ? (
              <>
                {formatTimestamp(r.reviewed_at)} · #{r.reviewer_id}
              </>
            ) : (
              '—'
            ),
        },
      ]}
    />
  )
}
export function Audit({ partner_id }: { partner_id?: number }) {
  const { t } = useTranslation()
  const [page, setPage] = useState({ pageIndex: 0, pageSize: 10 })
  const query = usePartner('admin/finance-events', {
    ...(partner_id ? { partner_id } : {}),
    p: page.pageIndex + 1,
    page_size: page.pageSize,
  })
  if (query.error || !query.data) return <Feedback query={query} />
  return (
    <Records
      page={query.data}
      pagination={page}
      onPaginationChange={setPage}
      rowKey={(r) => r.id}
      columns={[
        { id: 'id', header: t('ID'), cell: (r) => r.id },
        {
          id: 'time',
          header: t('Created at'),
          cell: (r) => formatTimestamp(r.created_at),
        },
        { id: 'actor', header: t('Operator ID'), cell: (r) => r.actor_id },
        {
          id: 'action',
          header: t('Actions'),
          cell: (r) => <code>{r.action}</code>,
        },
        { id: 'partner', header: t('Partner ID'), cell: (r) => r.partner_id },
        {
          id: 'commission',
          header: t('Commission'),
          cell: (r) => r.commission_id || '—',
        },
        {
          id: 'settlement',
          header: t('Settlement history'),
          cell: (r) => r.settlement_id || '—',
        },
      ]}
    />
  )
}
