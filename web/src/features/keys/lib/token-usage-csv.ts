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
import type { TokenUsageSummary } from '../types'

export interface TokenUsageCsvHeaders {
  tokenId: string
  tokenName: string
  maskedKey: string
  status: string
  consumedQuotaRaw: string
  consumedQuotaDisplay: string
  refundedQuotaRaw: string
  refundedQuotaDisplay: string
  netQuotaRaw: string
  netQuotaDisplay: string
  requestCount: string
  promptTokens: string
  completionTokens: string
  totalTokens: string
}

export interface TokenUsageCsvStatuses {
  active: string
  deleted: string
}

const defaultStatuses: TokenUsageCsvStatuses = {
  active: 'Active',
  deleted: 'Deleted',
}

function escapeCsvValue(value: string | number): string {
  let text = String(value)
  if (typeof value === 'string' && /^[\t\r\n ]*[=+\-@]/.test(text)) {
    text = `'${text}`
  }
  return /[",\r\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text
}

export function buildTokenUsageCsv(
  rows: TokenUsageSummary[],
  headers: TokenUsageCsvHeaders,
  formatQuota: (quota: number) => string,
  statuses: TokenUsageCsvStatuses = defaultStatuses
): string {
  const headerRow = [
    headers.tokenId,
    headers.tokenName,
    headers.maskedKey,
    headers.status,
    headers.consumedQuotaRaw,
    headers.consumedQuotaDisplay,
    headers.refundedQuotaRaw,
    headers.refundedQuotaDisplay,
    headers.netQuotaRaw,
    headers.netQuotaDisplay,
    headers.requestCount,
    headers.promptTokens,
    headers.completionTokens,
    headers.totalTokens,
  ]

  const dataRows = rows.map((row) => [
    row.token_id,
    row.token_name,
    row.masked_key,
    row.deleted ? statuses.deleted : statuses.active,
    row.consumed_quota,
    formatQuota(row.consumed_quota),
    row.refunded_quota,
    formatQuota(row.refunded_quota),
    row.net_quota,
    formatQuota(row.net_quota),
    row.request_count,
    row.prompt_tokens,
    row.completion_tokens,
    row.total_tokens,
  ])

  return `\uFEFF${[headerRow, ...dataRows]
    .map((row) => row.map(escapeCsvValue).join(','))
    .join('\r\n')}`
}
