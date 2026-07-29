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
import { Add01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useTranslation } from 'react-i18next'
import { useIsAdmin } from '@/hooks/use-admin'
import { Button } from '@/components/ui/button'
import { useApiKeys } from './api-keys-provider'

export function ApiKeysPrimaryButtons() {
  const { t } = useTranslation()
  const { setOpen } = useApiKeys()
  const isAdmin = useIsAdmin()
  return (
    <div className='flex flex-wrap gap-2'>
      {isAdmin && (
        <>
          <Button
            size='sm'
            variant='outline'
            onClick={() => setOpen('export-usage')}
          >
            {t('Export usage')}
          </Button>
          <Button
            size='sm'
            variant='outline'
            onClick={() => setOpen('reset-quota')}
          >
            {t('Reset all quotas')}
          </Button>
        </>
      )}
      <Button size='sm' onClick={() => setOpen('create')}>
        <HugeiconsIcon
          icon={Add01Icon}
          strokeWidth={2}
          data-icon='inline-start'
        />
        {t('Create API Key')}
      </Button>
    </div>
  )
}
