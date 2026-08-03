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
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import { buildTokenUsageCsv } from './token-usage-csv'

const headers = {
  tokenId: 'API Key ID',
  tokenName: 'Name',
  maskedKey: 'API Key',
  status: 'Status',
  consumedQuotaRaw: 'Consumed Raw',
  consumedQuotaDisplay: 'Consumed',
  refundedQuotaRaw: 'Refunded Raw',
  refundedQuotaDisplay: 'Refunded',
  netQuotaRaw: 'Net Raw',
  netQuotaDisplay: 'Net',
  requestCount: 'Requests',
  promptTokens: 'Prompt Tokens',
  completionTokens: 'Completion Tokens',
  totalTokens: 'Total Tokens',
}

describe('buildTokenUsageCsv', () => {
  test('adds a UTF-8 BOM and escapes values safely', () => {
    const csv = buildTokenUsageCsv(
      [
        {
          token_id: 7,
          token_name: 'key, "one"',
          masked_key: 'sk-abcd****wxyz',
          deleted: false,
          consumed_quota: 120,
          refunded_quota: 20,
          net_quota: 100,
          request_count: 2,
          prompt_tokens: 3,
          completion_tokens: 4,
          total_tokens: 7,
        },
      ],
      headers,
      (quota) => `$${quota / 100}`
    )

    assert.equal(csv.startsWith('\uFEFF'), true)
    assert.match(csv, /"key, ""one"""/)
    assert.match(csv, /120,\$1\.2,20,\$0\.2,100,\$1/)
  })

  test('uses the supplied labels for active and deleted keys', () => {
    const csv = buildTokenUsageCsv(
      [
        {
          token_id: 8,
          token_name: 'deleted key',
          masked_key: '',
          deleted: true,
          consumed_quota: 1,
          refunded_quota: 0,
          net_quota: 1,
          request_count: 1,
          prompt_tokens: 0,
          completion_tokens: 0,
          total_tokens: 0,
        },
      ],
      headers,
      String,
      { active: 'Active', deleted: 'Deleted' }
    )

    assert.match(csv, /deleted key,,Deleted/)
  })

  test('neutralizes spreadsheet formulas in text fields', () => {
    const csv = buildTokenUsageCsv(
      [
        {
          token_id: 9,
          token_name: '=HYPERLINK("https://example.com")',
          masked_key: '',
          deleted: false,
          consumed_quota: 0,
          refunded_quota: 0,
          net_quota: 0,
          request_count: 0,
          prompt_tokens: 0,
          completion_tokens: 0,
          total_tokens: 0,
        },
      ],
      headers,
      String
    )

    assert.match(csv, /"'=HYPERLINK\(""https:\/\/example\.com""\)"/)
  })

  test('neutralizes formulas preceded by whitespace including newlines', () => {
    const csv = buildTokenUsageCsv(
      [
        {
          token_id: 10,
          token_name: '\n=1+1',
          masked_key: '\t=1+1',
          deleted: false,
          consumed_quota: 0,
          refunded_quota: 0,
          net_quota: 0,
          request_count: 0,
          prompt_tokens: 0,
          completion_tokens: 0,
          total_tokens: 0,
        },
      ],
      headers,
      String
    )

    assert.match(csv, /"'\n=1\+1"/)
    assert.match(csv, /,'\t=1\+1,/)
  })
})
