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
import { BadgeCheck, WalletCards, Receipt } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { formatCnyFen } from '@/lib/currency'
import { formatNumber, formatTimestamp } from '@/lib/format'

import { usePartner, usePartnerWrite } from './api'
import { Feedback, Metrics, Records, StateBadge } from './Shared'

export function CommissionOverview({
  period,
  disabled = false,
  admin,
}: {
  period?: string
  disabled?: boolean
  admin?: { partner_id?: number }
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const summary = usePartner(
    admin ? 'admin/commission-summary' : 'me/commission-summary',
    { ...admin, ...(period ? { period } : {}) }
  )
  const apply = usePartnerWrite('me/settlements')
  const [proposal, setProposal] = useState<number>()
  if (summary.error || !summary.data) return <Feedback query={summary} />
  const { totals, currency, unit } = summary.data
  const money = (amount: string) => formatCnyFen(amount, locale)
  const confirmed = [
    totals.available,
    totals.held,
    totals.reserved,
    totals.paid,
  ].reduce((sum, value) => sum + BigInt(value), 0n)
  const amount = Number(totals.requestable)
  const allowed =
    !!period &&
    summary.data.cash_enabled &&
    !disabled &&
    currency === 'CNY' &&
    unit === 'fen' &&
    Number.isSafeInteger(amount) &&
    amount > 0 &&
    !summary.isFetching &&
    !apply.isPending
  function submit() {
    if (!allowed || !period || proposal !== amount) return
    apply.mutate(
      { period, currency: 'CNY', amount_fen: amount },
      {
        onSuccess: () => toast.success(t('Settlement requested')),
        onSettled: () => setProposal(undefined),
      }
    )
  }
  return (
    <section className='space-y-3'>
      <h3 className='font-semibold'>
        {t('Commissions')} · {period || t('All time')} · CNY
      </h3>
      <Metrics
        items={[
          [t('Confirmed commissions'), money(confirmed.toString()), BadgeCheck],
          [t('Available for settlement'), money(totals.available), WalletCards],
          [t('Paid'), money(totals.paid), Receipt],
          [t('Reserved for settlement'), money(totals.reserved)],
          [t('Pending reversal'), money(totals.held)],
          [t('Pending review'), money(totals.pending)],
        ]}
      />
      <p className='text-muted-foreground text-xs'>
        {t(
          'Confirmed commissions include available, reserved, held and paid entries.'
        )}
      </p>
      {period && !disabled && summary.data.cash_enabled && (
        <div className='bg-muted/30 flex flex-wrap items-center justify-between gap-3 rounded-xl border p-4'>
          <div>
            <p className='font-semibold'>
              {t('Requestable this period')} ·{' '}
              {totals.requestable != null ? money(totals.requestable) : '—'}
            </p>
            <p className='text-muted-foreground text-sm'>
              {t('The full amount includes outstanding reversals.')}
            </p>
          </div>
          <Button disabled={!allowed} onClick={() => setProposal(amount)}>
            {t('Request full settlement')}
          </Button>
          <ConfirmDialog
            open={proposal !== undefined}
            onOpenChange={(open) => {
              if (!open && !apply.isPending) setProposal(undefined)
            }}
            title={t('Request full settlement')}
            desc={`${period} · ${formatCnyFen(proposal ?? 0, locale)}`}
            disabled={!allowed || proposal !== amount}
            isLoading={apply.isPending}
            handleConfirm={submit}
            confirmText={t('Confirm')}
          />
        </div>
      )}
    </section>
  )
}

function CommissionList({ period }: { period: string }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [page, setPage] = useState({ pageIndex: 0, pageSize: 10 })
  const query = usePartner('me/commissions', {
    period,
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
        {
          id: 'id',
          header: t('ID'),
          cell: (r) => (
            <span>
              #{r.id}
              {r.reversal_of && (
                <span className='text-destructive block'>
                  {t('Reversal')} #{r.reversal_of}
                </span>
              )}
            </span>
          ),
        },
        { id: 'period', header: t('Period'), cell: (r) => r.period },
        {
          id: 'customer',
          header: t('Customer ID'),
          cell: (r) => `#${r.customer_id}`,
        },
        {
          id: 'net',
          header: t('Verified paid usage'),
          cell: (r) => formatCnyFen(r.verified_net_fen, locale),
        },
        {
          id: 'rate',
          header: t('Commission rate'),
          cell: (r) => `${formatNumber(r.commission_bps / 100, locale)}%`,
        },
        {
          id: 'amount',
          header: t('Commission'),
          cell: (r) => (
            <span className={r.amount_fen < 0 ? 'text-destructive' : undefined}>
              {formatCnyFen(r.amount_fen, locale)}
            </span>
          ),
        },
        {
          id: 'status',
          header: t('Status'),
          cell: (r) => <StateBadge status={r.status} />,
        },
        {
          id: 'settlement',
          header: `${t('Settlement history')} · ${t('ID')}`,
          cell: (r) => (r.settlement_id ? `#${r.settlement_id}` : '—'),
        },
        {
          id: 'created',
          header: t('Created at'),
          cell: (r) => formatTimestamp(r.created_at),
        },
      ]}
    />
  )
}

function SettlementList({ period }: { period: string }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [page, setPage] = useState({ pageIndex: 0, pageSize: 10 })
  const query = usePartner('me/settlements', {
    period,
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
        { id: 'id', header: t('ID'), cell: (r) => `#${r.id}` },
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
        {
          id: 'applied',
          header: t('Application time'),
          cell: (r) => formatTimestamp(r.applied_at),
        },
        {
          id: 'review',
          header: t('Reviewed at'),
          cell: (r) => (r.reviewed_at ? formatTimestamp(r.reviewed_at) : '—'),
        },
        {
          id: 'paid',
          header: t('Paid at'),
          cell: (r) => (r.paid_at ? formatTimestamp(r.paid_at) : '—'),
        },
      ]}
    />
  )
}

export function Finance({ disabled }: { disabled: boolean }) {
  const { t } = useTranslation()
  const [period, setPeriod] = useState(() =>
    new Date(Date.now() + 8 * 3600000).toISOString().slice(0, 7)
  )
  const valid = !period || /^\d{4}-(0[1-9]|1[0-2])$/.test(period)
  return (
    <div className='min-w-0 space-y-5'>
      <div className='flex flex-wrap items-center gap-3'>
        <label htmlFor='partner-period' className='text-sm font-medium'>
          {t('Period')} · UTC+8
        </label>
        <Input
          id='partner-period'
          type='month'
          placeholder='YYYY-MM'
          className='w-48'
          value={period}
          aria-invalid={!valid}
          onChange={(e) => setPeriod(e.target.value)}
        />
        <Button variant='outline' size='sm' onClick={() => setPeriod('')}>
          {t('All time')}
        </Button>
      </div>
      {!valid && <p role='alert'>{t('Select a valid date range')}</p>}
      {valid && (
        <>
          <CommissionOverview
            key={period}
            period={period}
            disabled={disabled}
          />
          <Tabs defaultValue='commissions' className='min-w-0 gap-4'>
            <TabsList className='max-w-full overflow-x-auto'>
              <TabsTrigger value='commissions'>{t('Commissions')}</TabsTrigger>
              <TabsTrigger value='history'>
                {t('Settlement history')}
              </TabsTrigger>
            </TabsList>
            <TabsContent value='commissions'>
              <CommissionList key={period} period={period} />
            </TabsContent>
            <TabsContent value='history'>
              <SettlementList key={period} period={period} />
            </TabsContent>
          </Tabs>
        </>
      )}
    </div>
  )
}
