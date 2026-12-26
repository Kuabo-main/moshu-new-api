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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { api } from '@/lib/api'
import { formatNumber, formatTimestamp } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { AdminConfirm, type Task, type OpenTask } from './AdminConfirm'
import { usePartner, type Account, type Page } from './api'
import { CashControl } from './CashControl'
import { Customers } from './Customers'
import { CommissionOverview } from './Finance'
import { Ledger, Audit } from './Ledger'
import { Feedback, Records, StateBadge } from './Shared'
import { statementTime } from './statement'

export function PartnerAdmin() {
  const { t } = useTranslation()
  const user = useAuthStore((s) => s.auth.user)
  if (!user || user.role < ROLE.ADMIN) {
    return <p role='alert'>{t('Access denied')}</p>
  }
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Referral channel management')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <AdminPanel key={user.id} actor={user.id} />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}

export function AdminPanel({ actor }: { actor: number }) {
  const { t } = useTranslation()
  const cash = usePartner('admin/cash')
  const enabled = cash.data?.enabled === true && !cash.error
  const [task, open] = useState<Task>()
  const [filter, setFilter] = useState('')
  const [commissionMonth, setCommissionMonth] = useState('')
  const [settlementMonth, setSettlementMonth] = useState('')
  const [tab, setTab] = useState('overview')
  const query = useQuery({
    queryKey: ['partner', actor, 'directory'],
    gcTime: 0,
    retry: false,
    queryFn: async ({ signal }) => {
      // The directory API accepts pagination only. Index by ID for cross-page lookup and self-review checks.
      const accounts = new Map<number, Account>()
      for (let p = 1; ; p++) {
        const res = await api.get<{ success: boolean; data: Page<Account> }>(
          '/api/partners',
          { params: { p, page_size: 100 }, signal }
        )
        const { items, total } = requireServerSuccess(res.data).data
        const previous = accounts.size
        for (const row of items) accounts.set(row.id, row)
        if (accounts.size >= total) return accounts
        if (accounts.size === previous) {
          throw new Error(t('Failed to load data'))
        }
      }
    },
  })
  if (query.error || !query.data) return <Feedback query={query} />
  const accounts = query.data
  const partner_id = filter ? Number(filter) : undefined
  const scope = partner_id ? { partner_id } : {}
  const valid =
    !filter ||
    (/^[1-9]\d*$/.test(filter) &&
      Number.isSafeInteger(partner_id) &&
      accounts.has(Number(filter)))
  const props = { actor, accounts, open, enabled, ...scope }
  return (
    <Tabs
      className='mx-auto w-full max-w-7xl min-w-0 gap-5'
      value={tab}
      onValueChange={(v) => setTab(String(v))}
    >
      {cash.data && !cash.error ? (
        <CashControl key={String(enabled)} enabled={enabled} />
      ) : (
        <Feedback query={cash} />
      )}
      <TabsList
        variant='line'
        className='max-w-full justify-start overflow-x-auto'
      >
        <TabsTrigger value='overview'>{t('Overview')}</TabsTrigger>
        <TabsTrigger value='accounts'>{t('Referral partners')}</TabsTrigger>
        <TabsTrigger value='customers'>{t('Customer list')}</TabsTrigger>
        <TabsTrigger value='commissions'>{t('Commissions')}</TabsTrigger>
        <TabsTrigger value='settlements'>{t('Settlement history')}</TabsTrigger>
        <TabsTrigger value='audit'>{t('Financial audit')}</TabsTrigger>
      </TabsList>
      {tab !== 'accounts' && (
        <div className='flex flex-wrap items-center gap-2'>
          <label htmlFor='partner-filter'>{t('Partner ID')}</label>
          <Input
            id='partner-filter'
            className='w-40'
            placeholder={t('All')}
            inputMode='numeric'
            value={filter}
            aria-invalid={!valid}
            onChange={(e) => setFilter(e.target.value)}
          />
          <Button variant='outline' onClick={() => setFilter('')}>
            {t('Reset')}
          </Button>
          {!valid && <span role='status'>{t('No records found')}</span>}
        </div>
      )}
      <TabsContent value='accounts'>
        <Directory
          enabled={enabled}
          accounts={accounts}
          actor={actor}
          open={open}
          select={(id) => {
            setFilter(String(id))
            setTab('overview')
          }}
        />
      </TabsContent>
      {valid && (
        <div key={filter} className='min-w-0'>
          <TabsContent value='overview' className='space-y-6'>
            <Customers admin={scope} overview />
            <CommissionOverview admin={scope} disabled />
          </TabsContent>
          <TabsContent value='customers'>
            <Customers
              admin={scope}
              action={(row) => {
                const partner = accounts.get(row.partner_id)
                if (
                  !partner ||
                  partner.user_id === actor ||
                  partner.status !== 'active' ||
                  !enabled ||
                  !partner.rates?.some((rate) => rate.bps > 0) ||
                  !partner.reviewed_at ||
                  partner.reviewed_at > row.bound_at ||
                  row.bound_at > Date.now() / 1000
                ) {
                  return '—'
                }
                return (
                  <Button
                    size='sm'
                    onClick={() =>
                      open({
                        type: 'create',
                        partner,
                        row,
                        title: t('Enter commission'),
                      })
                    }
                  >
                    {t('Enter commission')}
                  </Button>
                )
              }}
            />
          </TabsContent>
          <TabsContent value='commissions'>
            <Ledger
              {...props}
              kind='commissions'
              period={commissionMonth}
              setPeriod={setCommissionMonth}
            />
          </TabsContent>
          <TabsContent value='settlements'>
            <Ledger
              {...props}
              kind='settlements'
              period={settlementMonth}
              setPeriod={setSettlementMonth}
            />
          </TabsContent>
          <TabsContent value='audit'>
            <Audit {...scope} />
          </TabsContent>
        </div>
      )}
      {task &&
        (enabled ||
          (task.type === 'account' && task.action !== 'commission')) && (
          <AdminConfirm task={task} close={() => open(undefined)} />
        )}
    </Tabs>
  )
}
function Directory({
  enabled,
  accounts,
  actor,
  open,
  select,
}: {
  accounts: Map<number, Account>
  enabled: boolean
  actor: number
  open: OpenTask
  select: (id: number) => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [search, setSearch] = useState('')
  const [page, setPage] = useState({ pageIndex: 0, pageSize: 10 })
  const rows = [...accounts.values()].filter((r) =>
    [r.id, r.user_id].some((id) => String(id).includes(search.trim()))
  )
  const start = page.pageIndex * page.pageSize
  const labels = {
    approve: t('Approve'),
    reject: t('Reject'),
    disable: t('Disable'),
    enable: t('Enable'),
    commission: t('Commission rate'),
  }
  const options: Record<Account['status'], (keyof typeof labels)[]> = {
    pending: ['approve', 'reject'],
    active: enabled ? ['commission', 'disable'] : ['disable'],
    disabled: ['enable'],
    rejected: [],
  }
  return (
    <div className='min-w-0 space-y-4'>
      <Input
        type='search'
        className='max-w-sm'
        aria-label={t('Search')}
        placeholder={`${t('Partner ID')} / ${t('User ID')}`}
        value={search}
        onChange={(e) => {
          setSearch(e.target.value)
          setPage({ ...page, pageIndex: 0 })
        }}
      />
      <Records
        pagination={page}
        onPaginationChange={setPage}
        page={{
          items: rows.slice(start, start + page.pageSize),
          total: rows.length,
        }}
        rowKey={(r) => r.id}
        columns={[
          {
            id: 'partner',
            header: t('Partner ID'),
            cell: (r) => (
              <Button variant='link' onClick={() => select(r.id)}>
                #{r.id}
              </Button>
            ),
          },
          { id: 'user', header: t('User ID'), cell: (r) => r.user_id },
          {
            id: 'kind',
            header: t('Type'),
            cell: (r) =>
              r.kind === 'individual'
                ? t('Individual partner')
                : t('Business partner'),
          },
          {
            id: 'status',
            header: t('Status'),
            cell: (r) => <StateBadge status={r.status} />,
          },
          {
            id: 'rate',
            header: t('Commission rate'),
            cell: (r) => (
              <>
                <strong>
                  {r.rates?.length
                    ? `${formatNumber(r.commission_bps / 100, locale)}%`
                    : t('Unverified')}
                </strong>
                <details>
                  <summary className='cursor-pointer'>
                    {t('Effective history')} · UTC+8
                  </summary>
                  {r.rates?.map((rate) => (
                    <p key={rate.id}>
                      {statementTime(rate.effective_at)} ·{' '}
                      {formatNumber(rate.bps / 100, locale)}%
                    </p>
                  ))}
                  {r.states?.map((s) => (
                    <p key={s.id}>
                      {statementTime(s.effective_at)} ·{' '}
                      <StateBadge status={s.status} />
                    </p>
                  ))}
                </details>
              </>
            ),
          },
          {
            id: 'actions',
            header: t('Actions'),
            cell: (r) =>
              r.user_id === actor ? (
                '—'
              ) : (
                <div className='flex gap-2'>
                  {options[r.status]?.map((action) => (
                    <Button
                      key={action}
                      size='sm'
                      variant='outline'
                      onClick={() =>
                        open({
                          partner: r,
                          type: 'account',
                          action,
                          title: labels[action],
                        })
                      }
                    >
                      {labels[action]}
                    </Button>
                  ))}
                </div>
              ),
          },
          {
            id: 'created',
            header: t('Application time'),
            cell: (r) => formatTimestamp(r.created_at),
          },
          {
            id: 'review',
            header: t('Reviewed at'),
            cell: (r) => (r.reviewed_at ? formatTimestamp(r.reviewed_at) : '—'),
          },
        ]}
      />
    </div>
  )
}
