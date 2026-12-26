import {
  useReactTable,
  getCoreRowModel,
  type PaginationState,
  type OnChangeFn,
} from '@tanstack/react-table'
import type { LucideIcon } from 'lucide-react'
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
import { useTranslation } from 'react-i18next'

import {
  DataTablePagination,
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { IconBadge } from '@/components/ui/icon-badge'
import {
  getServerErrorMessage,
  getServerErrorStatus,
} from '@/lib/server-error-message'

import type { Page } from './api'

export function Feedback(props: {
  query: { error: unknown; refetch: () => unknown }
}) {
  const { t } = useTranslation()
  const error = props.query.error
  if (!error) return <LoadingState message={t('Loading...')} />
  return (
    <ErrorState
      title={
        getServerErrorStatus(error) === 403
          ? t('Access denied')
          : t('Failed to load data')
      }
      description={getServerErrorMessage(error)}
      onRetry={() => void props.query.refetch()}
    />
  )
}

export function StateBadge({ status }: { status: string }) {
  const { t } = useTranslation()
  const labels: Record<string, string> = {
    pending: t('Pending review'),
    active: t('Active'),
    disabled: t('Disabled'),
    rejected: t('Rejected'),
    available: t('Available for settlement'),
    reserved: t('Reserved for settlement'),
    held: t('Pending reversal'),
    paid: t('Paid'),
    approved: t('Approved'),
    reversed: t('Reversed'),
    offset: t('Offset applied'),
  }
  return (
    <Badge
      variant={
        ['paid', 'active', 'available'].includes(status)
          ? 'default'
          : 'secondary'
      }
    >
      {labels[status] ?? t('Unknown')}
    </Badge>
  )
}

export type Pager = {
  pagination: PaginationState
  onPaginationChange: OnChangeFn<PaginationState>
}
export function Records<T>(
  props: Pager & {
    page: Page<T>
    columns: StaticDataTableColumn<T>[]
    rowKey: (row: T) => number
  }
) {
  const { t } = useTranslation()
  const table = useReactTable({
    data: props.page.items,
    columns: [],
    manualPagination: true,
    rowCount: props.page.total,
    getCoreRowModel: getCoreRowModel(),
    state: { pagination: props.pagination },
    onPaginationChange: props.onPaginationChange,
  })
  return (
    <div className='min-w-0 space-y-3'>
      {props.page.items.length ? (
        <div className='min-w-0'>
          <StaticDataTable
            className='overflow-x-auto'
            data={props.page.items}
            columns={props.columns}
            getRowKey={props.rowKey}
          />
        </div>
      ) : (
        <EmptyState bordered title={t('No records found')} />
      )}
      {props.page.total > 0 && <DataTablePagination table={table} compact />}
    </div>
  )
}

export function Metrics({
  items,
}: {
  items: [string, React.ReactNode, LucideIcon?][]
}) {
  return (
    <dl className='bg-border grid grid-cols-2 gap-px overflow-hidden rounded-xl border lg:grid-cols-3'>
      {items.map(([name, value, Icon]) => (
        <div key={name} className='bg-card min-w-0 p-4 sm:p-5'>
          <dt className='text-muted-foreground flex items-center gap-2 text-xs font-medium'>
            {Icon && (
              <IconBadge size='stat' tone='info'>
                <Icon />
              </IconBadge>
            )}
            {name}
          </dt>
          <dd className='mt-2 font-mono text-base font-semibold tracking-tight wrap-anywhere tabular-nums sm:text-xl'>
            {value}
          </dd>
        </div>
      ))}
    </dl>
  )
}
