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
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect, useRef } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import dayjs from '@/lib/dayjs'
import { formatLogQuota } from '@/lib/format'

import { exportApiKeyUsage } from '../../api'
import {
  getExportUsageFormSchema,
  getTokenUsageTimeRange,
  type ExportUsageFormValues,
} from '../../lib/api-key-tools-form'
import {
  buildTokenUsageCsv,
  type TokenUsageCsvHeaders,
} from '../../lib/token-usage-csv'

interface ExportUsageDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

function downloadCsv(csv: string, filename: string) {
  const url = URL.createObjectURL(
    new Blob([csv], { type: 'text/csv;charset=utf-8' })
  )
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

export function ExportUsageDialog({
  open,
  onOpenChange,
}: ExportUsageDialogProps) {
  const { t } = useTranslation()
  const form = useForm<ExportUsageFormValues>({
    resolver: zodResolver(getExportUsageFormSchema(t)),
    defaultValues: {
      startDate: dayjs().startOf('month').format('YYYY-MM-DD'),
      endDate: dayjs().format('YYYY-MM-DD'),
    },
  })
  const isSubmitting = form.formState.isSubmitting
  const previousOpen = useRef(open)

  useEffect(() => {
    if (open && !previousOpen.current && !isSubmitting) {
      form.reset({
        startDate: dayjs().startOf('month').format('YYYY-MM-DD'),
        endDate: dayjs().format('YYYY-MM-DD'),
      })
    }
    previousOpen.current = open
  }, [form, isSubmitting, open])

  const handleOpenChange = (nextOpen: boolean) => {
    if (isSubmitting) return
    onOpenChange(nextOpen)
  }

  const onSubmit = async (values: ExportUsageFormValues) => {
    try {
      const { startTime, endTime } = getTokenUsageTimeRange(values)
      const result = await exportApiKeyUsage(startTime, endTime)
      if (!result.success || !result.data) {
        toast.error(result.message || t('Failed to export API key usage'))
        return
      }

      const headers: TokenUsageCsvHeaders = {
        tokenId: t('API Key ID'),
        tokenName: t('API Key Name'),
        maskedKey: t('Masked API Key'),
        status: t('API Key Status'),
        consumedQuotaRaw: t('Consumed Quota (Raw)'),
        consumedQuotaDisplay: t('Consumed Quota'),
        refundedQuotaRaw: t('Refunded Quota (Raw)'),
        refundedQuotaDisplay: t('Refunded Quota'),
        netQuotaRaw: t('Net Usage (Raw)'),
        netQuotaDisplay: t('Net Usage'),
        requestCount: t('Request Count'),
        promptTokens: t('Prompt Tokens'),
        completionTokens: t('Completion Tokens'),
        totalTokens: t('Total Tokens'),
      }
      const csv = buildTokenUsageCsv(
        result.data.rows,
        headers,
        formatLogQuota,
        {
          active: t('Active'),
          deleted: t('Deleted'),
        }
      )
      downloadCsv(
        csv,
        `api-key-usage-${values.startDate}-to-${values.endDate}.csv`
      )

      if (!result.data.log_consume_enabled) {
        toast.warning(
          t(
            'Usage logging is disabled, so the exported history may be incomplete.'
          )
        )
      }
      toast.success(
        t('Exported usage for {{count}} API keys', {
          count: result.data.rows.length,
        })
      )
      handleOpenChange(false)
    } catch (error: unknown) {
      toast.error(
        error instanceof Error
          ? error.message
          : t('Failed to export API key usage')
      )
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('Export API key usage')}</DialogTitle>
          <DialogDescription>
            {t(
              'Export usage for API keys owned by the current administrator. The selected end date is included.'
            )}
          </DialogDescription>
        </DialogHeader>

        <form
          id='export-api-key-usage-form'
          onSubmit={form.handleSubmit(onSubmit)}
        >
          <FieldGroup className='sm:grid sm:grid-cols-2'>
            <Controller
              control={form.control}
              name='startDate'
              render={({ field, fieldState }) => (
                <Field data-invalid={fieldState.invalid}>
                  <FieldLabel htmlFor='usage-start-date'>
                    {t('Start date')}
                  </FieldLabel>
                  <Input
                    {...field}
                    id='usage-start-date'
                    type='date'
                    aria-invalid={fieldState.invalid}
                    disabled={isSubmitting}
                  />
                  <FieldError errors={[fieldState.error]} />
                </Field>
              )}
            />
            <Controller
              control={form.control}
              name='endDate'
              render={({ field, fieldState }) => (
                <Field data-invalid={fieldState.invalid}>
                  <FieldLabel htmlFor='usage-end-date'>
                    {t('End date')}
                  </FieldLabel>
                  <Input
                    {...field}
                    id='usage-end-date'
                    type='date'
                    aria-invalid={fieldState.invalid}
                    disabled={isSubmitting}
                  />
                  <FieldError errors={[fieldState.error]} />
                </Field>
              )}
            />
          </FieldGroup>
        </form>

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => handleOpenChange(false)}
            disabled={isSubmitting}
          >
            {t('Cancel')}
          </Button>
          <Button
            type='submit'
            form='export-api-key-usage-form'
            disabled={isSubmitting}
          >
            {isSubmitting && <Spinner data-icon='inline-start' />}
            {t('Export CSV')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
