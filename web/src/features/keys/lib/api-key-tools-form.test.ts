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
import { spawnSync } from 'node:child_process'
import { test } from 'node:test'

import type { TFunction } from 'i18next'

import {
  getExportUsageFormSchema,
  getResetQuotaFormSchema,
  getTokenUsageTimeRange,
} from './api-key-tools-form'

const t = ((key: string) => key) as TFunction

test('reset quota form requires the administrator password', () => {
  const schema = getResetQuotaFormSchema(t)
  assert.equal(schema.safeParse({ password: '' }).success, false)
  assert.equal(schema.safeParse({ password: 'secret' }).success, true)
})

test('usage export form rejects invalid calendar dates', () => {
  const schema = getExportUsageFormSchema(t)

  assert.equal(
    schema.safeParse({
      startDate: '2026-02-30',
      endDate: '2026-03-01',
    }).success,
    false
  )
  assert.equal(
    schema.safeParse({
      startDate: '2026-02-28',
      endDate: '2026-02-3',
    }).success,
    false
  )
})

test('usage export form rejects an inverted date range', () => {
  const schema = getExportUsageFormSchema(t)
  assert.equal(
    schema.safeParse({
      startDate: '2026-07-30',
      endDate: '2026-07-29',
    }).success,
    false
  )
})

test('usage export form accepts an inclusive same-day range', () => {
  const schema = getExportUsageFormSchema(t)
  assert.equal(
    schema.safeParse({
      startDate: '2026-07-29',
      endDate: '2026-07-29',
    }).success,
    true
  )

  const range = getTokenUsageTimeRange({
    startDate: '2026-07-29',
    endDate: '2026-07-29',
  })
  const start = new Date(2026, 6, 29)
  const end = new Date(start)
  end.setDate(end.getDate() + 1)

  assert.equal(range.startTime, Math.floor(start.getTime() / 1000))
  assert.equal(range.endTime, Math.floor(end.getTime() / 1000))
  assert.ok(range.endTime > range.startTime)
})

function getNewYorkSameDaySpan(date: string): number {
  const moduleUrl = new URL('./api-key-tools-form.ts', import.meta.url).href
  const script = `
    const { getTokenUsageTimeRange } = await import(${JSON.stringify(moduleUrl)})
    const range = getTokenUsageTimeRange({ startDate: ${JSON.stringify(date)}, endDate: ${JSON.stringify(date)} })
    console.log(range.endTime - range.startTime)
  `
  const result = spawnSync(process.execPath, ['--eval', script], {
    encoding: 'utf8',
    env: { ...process.env, TZ: 'America/New_York' },
    windowsHide: true,
  })

  assert.equal(result.status, 0, result.stderr)
  return Number.parseInt(result.stdout, 10)
}

test('usage export range uses New York calendar days across DST', () => {
  assert.equal(getNewYorkSameDaySpan('2026-03-08'), 23 * 60 * 60)
  assert.equal(getNewYorkSameDaySpan('2026-11-01'), 25 * 60 * 60)
})
