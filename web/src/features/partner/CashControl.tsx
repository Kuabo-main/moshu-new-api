import { useMutation, useQueryClient } from '@tanstack/react-query'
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
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

export function CashControl({ enabled }: { enabled: boolean }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const client = useQueryClient()
  const mutation = useMutation({
    retry: false,
    mutationFn: async () =>
      requireServerSuccess(
        (await api.put('/api/partners/admin/cash', { enabled: !enabled })).data
      ),
    onSettled: async () => {
      setOpen(false)
      await client.invalidateQueries({ queryKey: ['partner'] })
    },
  })
  const title = enabled ? t('Disable') : t('Enable')
  return (
    <div className='bg-muted/40 flex flex-wrap items-center gap-3 rounded-xl border p-3 text-sm'>
      <strong>{t('Cash commissions and settlements')}</strong>
      <span>{enabled ? t('Enabled') : t('Disabled')}</span>
      <Button
        className='ms-auto'
        variant='outline'
        size='sm'
        aria-label={`${title} ${t('Cash commissions and settlements')}`}
        disabled={mutation.isPending}
        onClick={() => setOpen(true)}
      >
        {title}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={`${title} · ${t('Cash commissions and settlements')}`}
        desc={t(
          'Applies to all partners. When disabled, financial records are read-only.'
        )}
        confirmText={t('Confirm')}
        isLoading={mutation.isPending}
        handleConfirm={() => {
          if (!mutation.isPending) mutation.mutate()
        }}
      />
    </div>
  )
}
