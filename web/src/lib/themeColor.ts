// Pure colour maths and presets for the interface accent picker.
export interface ThemePreset {
  id: string
  label: string
  color: string
}

export type RGB = [number, number, number]

export const DEFAULT_THEME_COLOR = '#0f766e'

export const THEME_PRESETS: ThemePreset[] = [
  { id: 'jade', label: 'Jade', color: '#0f766e' },
  { id: 'amber', label: 'Amber', color: '#d97706' },
  { id: 'ocean', label: 'Ocean', color: '#2563eb' },
  { id: 'violet', label: 'Violet', color: '#7c3aed' },
  { id: 'rose', label: 'Rose', color: '#e11d48' },
  { id: 'emerald', label: 'Emerald', color: '#059669' },
  { id: 'slate', label: 'Slate', color: '#475569' },
]

export const THEME_COLOR_VARS = [
  '--db-accent',
  '--db-accent-text',
  '--db-accent-ink',
  '--db-accent-soft',
  '--color-brand-50',
  '--color-brand-100',
  '--color-brand-200',
  '--color-brand-300',
  '--color-brand-400',
  '--color-brand-500',
  '--color-brand-600',
  '--color-brand-700',
  '--color-brand-800',
  '--color-brand-900',
  '--color-primary',
  '--color-primary-hover',
  '--app-link',
]

const DARK_BG: RGB = [10, 14, 20]
const LIGHT_BG: RGB = [243, 246, 251]
const INK: RGB = [0, 0, 0]
const WHITE: RGB = [255, 255, 255]

export function parseHex(value: string): RGB | null {
  const raw = value.trim().replace(/^#/, '')
  const hex = raw.length === 3 ? raw.split('').map((c) => c + c).join('') : raw
  if (!/^[0-9a-fA-F]{6}$/.test(hex)) return null
  return [
    parseInt(hex.slice(0, 2), 16),
    parseInt(hex.slice(2, 4), 16),
    parseInt(hex.slice(4, 6), 16),
  ]
}

export function toHex(rgb: RGB): string {
  return '#' + rgb.map((v) => Math.max(0, Math.min(255, Math.round(v))).toString(16).padStart(2, '0')).join('')
}

function mix(a: RGB, b: RGB, amount: number): RGB {
  return [
    a[0] + (b[0] - a[0]) * amount,
    a[1] + (b[1] - a[1]) * amount,
    a[2] + (b[2] - a[2]) * amount,
  ]
}

function channel(v: number): number {
  const c = v / 255
  return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4)
}

export function luminance(rgb: RGB): number {
  return 0.2126 * channel(rgb[0]) + 0.7152 * channel(rgb[1]) + 0.0722 * channel(rgb[2])
}

export function contrast(a: RGB, b: RGB): number {
  const la = luminance(a)
  const lb = luminance(b)
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05)
}

export function contrastRatio(hexA: string, hexB: string): number {
  const a = parseHex(hexA)
  const b = parseHex(hexB)
  if (!a || !b) return 0
  return contrast(a, b)
}

function ensureContrast(fg: RGB, bg: RGB, ratio = 4.5): RGB {
  if (contrast(fg, bg) >= ratio) return fg
  const target = luminance(bg) > 0.4 ? INK : WHITE
  let lo = 0
  let hi = 1
  let best = target
  for (let i = 0; i < 18; i++) {
    const mid = (lo + hi) / 2
    const candidate = mix(fg, target, mid)
    if (contrast(candidate, bg) >= ratio) {
      best = candidate
      hi = mid
    } else {
      lo = mid
    }
  }
  return best
}

function rgba(rgb: RGB, alpha: number): string {
  return `rgba(${Math.round(rgb[0])}, ${Math.round(rgb[1])}, ${Math.round(rgb[2])}, ${alpha})`
}

/** Empty string means the stylesheet default (Signal Lime) should be used. */
export function normalizeThemeColor(value: string): string {
  const rgb = parseHex(value)
  if (!rgb) return ''
  const hex = toHex(rgb)
  return hex.toLowerCase() === DEFAULT_THEME_COLOR ? '' : hex
}

export function themeColorPalette(value: string, dark: boolean): Record<string, string> | null {
  const accent = parseHex(value)
  if (!accent) return null
  const bg = dark ? DARK_BG : LIGHT_BG
  const accentText = ensureContrast(accent, bg, 4.75)
  const ink = contrast(accent, INK) >= contrast(accent, WHITE) ? INK : WHITE
  const brand500 = ensureContrast(accent, WHITE, 4.4)
  const brand600 = mix(brand500, INK, 0.18)
  const brand400 = ensureContrast(mix(accent, WHITE, 0.12), dark ? DARK_BG : WHITE, 4.25)
  const link = ensureContrast(accent, bg, 4.75)
  return {
    '--db-accent': toHex(accent),
    '--db-accent-text': toHex(accentText),
    '--db-accent-ink': toHex(ink),
    '--db-accent-soft': rgba(mix(accent, bg, 0.25), dark ? 0.16 : 0.18),
    '--color-brand-50': toHex(mix(accent, WHITE, 0.93)),
    '--color-brand-100': toHex(mix(accent, WHITE, 0.84)),
    '--color-brand-200': toHex(mix(accent, WHITE, 0.68)),
    '--color-brand-300': toHex(mix(accent, WHITE, 0.48)),
    '--color-brand-400': toHex(brand400),
    '--color-brand-500': toHex(brand500),
    '--color-brand-600': toHex(brand600),
    '--color-brand-700': toHex(mix(brand500, INK, 0.34)),
    '--color-brand-800': toHex(mix(brand500, INK, 0.48)),
    '--color-brand-900': toHex(mix(brand500, INK, 0.62)),
    '--color-primary': toHex(brand500),
    '--color-primary-hover': toHex(brand600),
    '--app-link': toHex(link),
  }
}
