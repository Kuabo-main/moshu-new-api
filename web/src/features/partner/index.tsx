import { Building2, UserRound, Megaphone } from 'lucide-react'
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

import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { formatTimestamp, formatNumber } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

import { usePartner, usePartnerWrite, type Partner } from './api'
import { Customers } from './Customers'
import { Finance, CommissionOverview } from './Finance'
import { Feedback, StateBadge } from './Shared'

function Apply() {
  const { t } = useTranslation()
  const [kind, setKind] = useState<Partner['kind']>()
  const apply = usePartnerWrite('apply')
  return (
    <Card className='mx-auto mt-6 w-full max-w-xl'>
      <CardContent className='space-y-5 p-6'>
        <Megaphone
          className='bg-primary/10 text-primary size-10 rounded-xl p-2'
          aria-hidden
        />
        <h2 className='text-xl font-semibold'>{t('Become a partner')}</h2>
        <p className='text-muted-foreground text-sm'>
          {t('Only new referrals after approval count as partner customers.')}
        </p>
        <div className='grid gap-3 sm:grid-cols-2'>
          <Button
            disabled={apply.isPending || apply.isSuccess}
            onClick={() => setKind('individual')}
          >
            <UserRound />
            {t('Apply as an individual')}
          </Button>
          <Button
            variant='outline'
            disabled={apply.isPending || apply.isSuccess}
            onClick={() => setKind('enterprise')}
          >
            <Building2 />
            {t('Apply as a business')}
          </Button>
        </div>
        <ConfirmDialog
          open={!!kind}
          onOpenChange={(open) => {
            if (!open && !apply.isPending) setKind(undefined)
          }}
          title={
            kind === 'individual'
              ? t('Apply as an individual')
              : t('Apply as a business')
          }
          desc={t('You can submit only one application.')}
          confirmText={t('Submit')}
          isLoading={apply.isPending}
          handleConfirm={() => {
            if (kind && !apply.isPending) {
              apply.mutate({ kind }, { onSuccess: () => setKind(undefined) })
            }
          }}
        />
      </CardContent>
    </Card>
  )
}

function Referral() {
  const { t } = useTranslation()
  const query = usePartner('me/link')
  if (query.error || !query.data) return <Feedback query={query} />
  const raw = query.data.link
  const link = raw.startsWith('/') ? window.location.origin + raw : raw
  const code = new URLSearchParams(link.split('?')[1]).get('aff')
  return (
    <div className='grid min-w-0 gap-3 md:grid-cols-[1fr_2fr]'>
      {[
        [t('Invitation code'), code],
        [t('Referral link'), link],
      ].map(([label, value]) => (
        <div
          key={label}
          className='bg-card flex min-w-0 items-center gap-3 rounded-xl border p-4'
        >
          <div className='min-w-0 flex-1'>
            <div className='text-muted-foreground text-xs'>{label}</div>
            <div
              className='mt-1 truncate font-mono text-sm'
              title={value ?? undefined}
            >
              {value || '—'}
            </div>
          </div>
          {value && (
            <CopyButton
              value={value}
              aria-label={`${t('Copy')} ${label}`}
              variant='outline'
            />
          )}
        </div>
      ))}
    </div>
  )
}

export function PartnerPanel() {
  const { t, i18n } = useTranslation()
  const query = usePartner('me')
  if (query.error || query.data === undefined) return <Feedback query={query} />
  if (query.data === null) return <Apply />
  const partner = query.data
  const active = partner.status === 'active'
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return (
    <div className='mx-auto flex w-full max-w-7xl min-w-0 flex-col gap-5'>
      <header className='from-primary/5 to-card flex flex-wrap items-center gap-3 rounded-xl border bg-gradient-to-r p-5'>
        <Megaphone
          className='bg-primary/10 text-primary size-10 rounded-xl p-2'
          aria-hidden
        />
        <div className='flex-1'>
          <div className='flex flex-wrap items-center gap-2'>
            <h2 className='font-semibold'>
              {partner.kind === 'individual'
                ? t('Individual partner')
                : t('Business partner')}
            </h2>
            <StateBadge status={partner.status} />
          </div>
          <p className='text-muted-foreground mt-1 text-xs'>
            {t('Application time')} · {formatTimestamp(partner.created_at)}
            {partner.reviewed_at &&
              ` · ${t('Reviewed at')} ${formatTimestamp(partner.reviewed_at)}`}
          </p>
        </div>
        {active && (
          <div className='text-muted-foreground text-sm'>
            {t('Commission rate')}{' '}
            <strong className='text-foreground text-lg'>
              {formatNumber(partner.commission_bps / 100, locale)}%
            </strong>
          </div>
        )}
      </header>
      {partner.status === 'pending' && <p>{t('Pending review')}</p>}
      {partner.status === 'rejected' && <p>{t('Application rejected')}</p>}
      {partner.status === 'disabled' && (
        <>
          <p>{t('Disabled partners can only view financial history.')}</p>
          <Finance disabled />
        </>
      )}
      {active && (
        <Tabs defaultValue='overview' className='min-w-0 gap-5'>
          <TabsList
            variant='line'
            className='max-w-full justify-start overflow-x-auto'
          >
            <TabsTrigger value='overview'>{t('Overview')}</TabsTrigger>
            <TabsTrigger value='customers'>{t('Customer list')}</TabsTrigger>
            <TabsTrigger value='finance'>
              {t('Commissions and settlements')}
            </TabsTrigger>
          </TabsList>
          <TabsContent value='overview' className='space-y-5'>
            <Referral />
            <Customers overview />
            <CommissionOverview />
          </TabsContent>
          <TabsContent value='customers'>
            <Customers />
          </TabsContent>
          <TabsContent value='finance'>
            <Finance disabled={false} />
          </TabsContent>
        </Tabs>
      )}
    </div>
  )
}

export function PartnerCenter() {
  const { t } = useTranslation()
  const id = useAuthStore((s) => s.auth.user?.id)
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Partner center')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <PartnerPanel key={id} />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
