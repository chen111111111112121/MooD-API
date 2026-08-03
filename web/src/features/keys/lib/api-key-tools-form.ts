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
import type { TFunction } from 'i18next'
import { z } from 'zod'

const ISO_CALENDAR_DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/

export interface TokenUsageTimeRange {
  startTime: number
  endTime: number
}

function getLocalCalendarDate(value: string): Date | null {
  const match = ISO_CALENDAR_DATE_PATTERN.exec(value)
  if (!match) return null

  const [, yearText, monthText, dayText] = match
  const year = Number(yearText)
  const month = Number(monthText)
  const day = Number(dayText)
  const date = new Date(0)

  date.setHours(0, 0, 0, 0)
  date.setFullYear(year, month - 1, day)

  return date.getFullYear() === year &&
    date.getMonth() === month - 1 &&
    date.getDate() === day
    ? date
    : null
}

function isIsoCalendarDate(value: string): boolean {
  return getLocalCalendarDate(value) !== null
}

function addLocalCalendarDays(date: Date, days: number): Date {
  const nextDate = new Date(date)
  nextDate.setDate(nextDate.getDate() + days)
  return nextDate
}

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
      startDate: z
        .string()
        .refine(isIsoCalendarDate, t('Please select a start date')),
      endDate: z
        .string()
        .refine(isIsoCalendarDate, t('Please select an end date')),
    })
    .superRefine((data, ctx) => {
      const startDate = getLocalCalendarDate(data.startDate)
      const endDate = getLocalCalendarDate(data.endDate)

      if (startDate && endDate && endDate.getTime() < startDate.getTime()) {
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

export function getTokenUsageTimeRange(
  values: ExportUsageFormValues
): TokenUsageTimeRange {
  const startDate = getLocalCalendarDate(values.startDate)
  const endDate = getLocalCalendarDate(values.endDate)

  if (!startDate || !endDate || endDate.getTime() < startDate.getTime()) {
    throw new RangeError('Invalid token usage export date range')
  }

  const endDateExclusive = addLocalCalendarDays(endDate, 1)
  const startTime = Math.floor(startDate.getTime() / 1000)
  const endTime = Math.floor(endDateExclusive.getTime() / 1000)

  if (endTime <= startTime) {
    throw new RangeError('Invalid token usage export date range')
  }

  return { startTime, endTime }
}
