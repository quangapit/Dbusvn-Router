// Reactive interface accent: persists a hex colour in localStorage and applies
// the derived palette to <html>, re-deriving when the dark/light class flips.
import {
  DEFAULT_THEME_COLOR,
  THEME_PRESETS,
  THEME_COLOR_VARS,
  normalizeThemeColor,
  themeColorPalette,
} from './themeColor'

export { DEFAULT_THEME_COLOR, THEME_PRESETS }

const STORAGE_KEY = 'dbusvnThemeColor'

let current = $state('')
let initialized = false
let observer: MutationObserver | null = null

function apply(): void {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  if (!current) {
    for (const name of THEME_COLOR_VARS) root.style.removeProperty(name)
    return
  }
  const palette = themeColorPalette(current, root.classList.contains('dark'))
  if (!palette) return
  for (const [name, value] of Object.entries(palette)) root.style.setProperty(name, value)
}

function observeTheme(): void {
  if (observer || typeof MutationObserver === 'undefined' || typeof document === 'undefined') return
  observer = new MutationObserver(() => apply())
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
}

export function currentThemeColor(): string {
  return current || DEFAULT_THEME_COLOR
}

export function setThemeColor(value: string): void {
  const normalized = normalizeThemeColor(value)
  current = normalized
  try {
    if (normalized) localStorage.setItem(STORAGE_KEY, normalized)
    else localStorage.removeItem(STORAGE_KEY)
  } catch {}
  apply()
}

export function initThemeColor(): void {
  if (initialized) return
  initialized = true
  let stored = ''
  try {
    stored = localStorage.getItem(STORAGE_KEY) || ''
  } catch {}
  current = normalizeThemeColor(stored)
  apply()
  observeTheme()
}
