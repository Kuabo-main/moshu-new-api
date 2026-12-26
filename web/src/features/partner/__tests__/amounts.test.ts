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
import { it, expect } from 'vitest'

import { toIntlLocale } from '@/i18n/languages'
import { formatCnyFen } from '@/lib/currency'

it.each(['zhCN', 'zhTW', 'en', 'fr', 'ja', 'ru', 'vi', 'bad_locale'])(
  'formats CNY cents without quota conversion in %s',
  (language) => {
    const locale = toIntlLocale(language)
    const ref = new Intl.NumberFormat(locale, {
      style: 'currency',
      currency: 'CNY',
    })
    expect(formatCnyFen('-1', locale)).toBe(ref.format(-0.01))
    expect(formatCnyFen(1251, locale)).toBe(ref.format(12.51))
  }
)
it('preserves cents beyond the safe integer range and rejects decimal fen', () => {
  expect(formatCnyFen('900719925474099199', 'zh-CN')).toContain(
    '9,007,199,254,740,991.99'
  )
  expect(formatCnyFen('0.5', 'zh-CN')).toBe('—')
})
