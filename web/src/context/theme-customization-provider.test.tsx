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
import { after, afterEach, describe, test } from 'node:test'

import { Window } from 'happy-dom'

const domWindow = new Window({ url: 'http://localhost/' })
const domGlobals = [
  'window',
  'document',
  'navigator',
  'HTMLElement',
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
const { ThemeCustomizationProvider, useThemeCustomization } =
  await import('./theme-customization-provider')
const { THEME_COOKIE_KEYS } = await import('@/lib/theme-customization')
const reactTestGlobals = globalThis as typeof globalThis & {
  IS_REACT_ACT_ENVIRONMENT?: boolean
}
reactTestGlobals.IS_REACT_ACT_ENVIRONMENT = true

type ThemeCustomizationContext = ReturnType<typeof useThemeCustomization>
type RenderedProvider = {
  container: HTMLDivElement
  getCustomization: () => ThemeCustomizationContext
  root: ReturnType<typeof createRoot>
}

async function renderProvider(): Promise<RenderedProvider> {
  let customization: ThemeCustomizationContext | undefined
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)

  function ThemeProbe() {
    customization = useThemeCustomization()
    return null
  }

  await act(async () => {
    root.render(
      <ThemeCustomizationProvider>
        <ThemeProbe />
      </ThemeCustomizationProvider>
    )
  })

  return {
    container,
    getCustomization: () => {
      assert.ok(customization)
      return customization
    },
    root,
  }
}

async function unmountProvider(rendered: RenderedProvider) {
  await act(async () => rendered.root.unmount())
  rendered.container.remove()
}

function clearThemePresetCookie() {
  document.cookie = `${THEME_COOKIE_KEYS.preset}=; path=/; max-age=0`
}

afterEach(() => {
  clearThemePresetCookie()
  document.body.removeAttribute('data-theme-preset')
})

after(() => {
  domWindow.close()
})

describe('ThemeCustomizationProvider preset attribute', () => {
  test('applies mood for the default and reset state but removes the attribute for the default preset', async () => {
    const rendered = await renderProvider()

    try {
      assert.equal(document.body.getAttribute('data-theme-preset'), 'mood')

      await act(async () => {
        rendered.getCustomization().setPreset('default')
      })
      assert.equal(document.body.hasAttribute('data-theme-preset'), false)

      await act(async () => {
        rendered.getCustomization().resetCustomization()
      })
      assert.equal(document.body.getAttribute('data-theme-preset'), 'mood')
    } finally {
      await unmountProvider(rendered)
    }
  })

  test('falls back to the MooD default when the preset cookie is invalid', async () => {
    document.cookie = `${THEME_COOKIE_KEYS.preset}=invalid-preset; path=/`
    const rendered = await renderProvider()

    try {
      assert.equal(document.body.getAttribute('data-theme-preset'), 'mood')
    } finally {
      await unmountProvider(rendered)
    }
  })
})
