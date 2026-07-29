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
import { z } from 'zod'
import type { TFunction } from 'i18next'

export function getResetQuotaFormSchema(t: TFunction) {
  return z.object({
    password: z.string().min(1, t('Please enter the administrator password')),
  })
}

export type ResetQuotaFormValues = z.infer<
  ReturnType<typeof getResetQuotaFormSchema>
>

export function getExportUsageFormSchema(t: TFunction) {
  return z
    .object({
      startDate: z.string().min(1, t('Please select a start date')),
      endDate: z.string().min(1, t('Please select an end date')),
    })
    .superRefine((data, ctx) => {
      if (data.startDate && data.endDate && data.endDate < data.startDate) {
        ctx.addIssue({
          code: 'custom',
          path: ['endDate'],
          message: t('End date cannot be earlier than start date'),
        })
      }
    })
}

export type ExportUsageFormValues = z.infer<
  ReturnType<typeof getExportUsageFormSchema>
>
