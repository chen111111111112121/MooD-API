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
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { PasswordInput } from '@/components/password-input'
import { Alert, AlertDescription } from '@/components/ui/alert'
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
import { Spinner } from '@/components/ui/spinner'
import { formatQuota } from '@/lib/format'

import { resetAllApiKeyQuotas } from '../../api'
import {
  getResetQuotaFormSchema,
  type ResetQuotaFormValues,
} from '../../lib/api-key-tools-form'
import { useApiKeys } from '../api-keys-provider'

interface ResetQuotaDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function ResetQuotaDialog({
  open,
  onOpenChange,
}: ResetQuotaDialogProps) {
  const { t } = useTranslation()
  const { triggerRefresh } = useApiKeys()
  const form = useForm<ResetQuotaFormValues>({
    resolver: zodResolver(getResetQuotaFormSchema(t)),
    defaultValues: { password: '' },
  })
  const isSubmitting = form.formState.isSubmitting

  const handleOpenChange = (nextOpen: boolean) => {
    if (isSubmitting) return
    onOpenChange(nextOpen)
    if (!nextOpen) form.reset()
  }

  const onSubmit = async ({ password }: ResetQuotaFormValues) => {
    try {
      const result = await resetAllApiKeyQuotas(password)
      if (!result.success || !result.data) {
        toast.error(result.message || t('Failed to reset API key quotas'))
        return
      }

      toast.success(
        t('Reset {{count}} API key quotas and restored {{quota}} in total', {
          count: result.data.reset_count,
          quota: formatQuota(result.data.restored_quota),
        })
      )
      triggerRefresh()
      handleOpenChange(false)
    } catch (error: unknown) {
      toast.error(
        error instanceof Error
          ? error.message
          : t('Failed to reset API key quotas')
      )
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('Reset all API key quotas')}</DialogTitle>
          <DialogDescription>
            {t(
              'Reset the used quota for every API key owned by the current administrator.'
            )}
          </DialogDescription>
        </DialogHeader>

        <form
          id='reset-api-key-quotas-form'
          onSubmit={form.handleSubmit(onSubmit)}
        >
          <FieldGroup>
            <Alert variant='destructive'>
              <AlertDescription>
                {t(
                  'This restores used quota to the remaining quota and cannot be undone.'
                )}
              </AlertDescription>
            </Alert>
            <Controller
              control={form.control}
              name='password'
              render={({ field, fieldState }) => (
                <Field data-invalid={fieldState.invalid}>
                  <FieldLabel htmlFor='reset-quota-password'>
                    {t('Administrator password')}
                  </FieldLabel>
                  <PasswordInput
                    {...field}
                    id='reset-quota-password'
                    autoComplete='current-password'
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
            variant='destructive'
            form='reset-api-key-quotas-form'
            disabled={isSubmitting}
          >
            {isSubmitting && <Spinner data-icon='inline-start' />}
            {t('Confirm reset')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
