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
import { after, afterEach, test } from 'node:test'

import { Window } from 'happy-dom'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'

const domWindow = new Window({ url: 'http://localhost/' })
const domGlobals = [
  'window',
  'document',
  'navigator',
  'HTMLElement',
  'HTMLInputElement',
  'Node',
  'Element',
  'Event',
  'CustomEvent',
  'MutationObserver',
  'requestAnimationFrame',
  'cancelAnimationFrame',
  'getComputedStyle',
] as const

for (const key of domGlobals) {
  Object.defineProperty(globalThis, key, {
    configurable: true,
    value: domWindow[key],
  })
}

const { act } = await import('react')
const { createRoot } = await import('react-dom/client')
const { ExportUsageDialog } = await import('./export-usage-dialog')
const i18n = i18next.createInstance()
await i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { translation: {} } },
})

const RealDate = globalThis.Date
const reactTestGlobals = globalThis as typeof globalThis & {
  IS_REACT_ACT_ENVIRONMENT?: boolean
}
reactTestGlobals.IS_REACT_ACT_ENVIRONMENT = true

function setCurrentDate(year: number, month: number, day: number) {
  const timestamp = new RealDate(year, month - 1, day, 12).getTime()
  globalThis.Date = new Proxy(RealDate, {
    construct(target, argumentsList) {
      return argumentsList.length === 0
        ? new target(timestamp)
        : Reflect.construct(target, argumentsList)
    },
    get(target, property, receiver) {
      if (property === 'now') return () => timestamp
      return Reflect.get(target, property, receiver)
    },
  }) as DateConstructor
}

function getInput(id: string) {
  const input = document.querySelector<HTMLInputElement>(`#${id}`)
  assert.ok(input, `expected #${id} to be rendered`)
  return input
}

function setInputValue(input: HTMLInputElement, value: string) {
  const valueSetter = Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    'value'
  )?.set
  assert.ok(valueSetter)
  valueSetter.call(input, value)
  input.dispatchEvent(new Event('input', { bubbles: true }))
  input.dispatchEvent(new Event('change', { bubbles: true }))
}

afterEach(() => {
  globalThis.Date = RealDate
  document.body.replaceChildren()
})

after(() => {
  domWindow.close()
})

test('refreshes default export dates only when the dialog opens', async () => {
  setCurrentDate(2026, 7, 31)
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)

  const render = async (open: boolean) => {
    await act(async () => {
      root.render(
        <I18nextProvider i18n={i18n}>
          <ExportUsageDialog open={open} onOpenChange={() => {}} />
        </I18nextProvider>
      )
    })
  }

  try {
    await render(false)

    setCurrentDate(2026, 8, 1)
    await render(true)
    assert.equal(getInput('usage-start-date').value, '2026-08-01')
    assert.equal(getInput('usage-end-date').value, '2026-08-01')

    await act(async () => {
      setInputValue(getInput('usage-start-date'), '2026-08-05')
      setInputValue(getInput('usage-end-date'), '2026-08-06')
    })

    setCurrentDate(2026, 8, 2)
    await render(true)
    assert.equal(getInput('usage-start-date').value, '2026-08-05')
    assert.equal(getInput('usage-end-date').value, '2026-08-06')

    await render(false)
    setCurrentDate(2026, 9, 1)
    await render(true)
    assert.equal(getInput('usage-start-date').value, '2026-09-01')
    assert.equal(getInput('usage-end-date').value, '2026-09-01')
  } finally {
    await act(async () => root.unmount())
    container.remove()
  }
})
