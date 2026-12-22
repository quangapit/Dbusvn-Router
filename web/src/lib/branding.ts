/**
 * Uploaded branding assets keep a fixed path per slot, so an older URL can be
 * cached by the browser or Cloudflare while the file behind it has been
 * replaced. New uploads already carry a `?v=<timestamp>` query; for stored
 * URLs created before that, key the fallback cache-buster on the dashboard
 * build version so a new release reloads them once.
 */
export function uploadAssetUrl(url: string): string {
  if (!url || !url.startsWith('/uploads/') || url.includes('?') || url.includes('#')) return url
  const version = typeof __APP_VERSION__ !== 'undefined' ? __APP_VERSION__ : ''
  return version ? `${url}?v=${encodeURIComponent(version)}` : url
}

/**
 * Uses the uploaded Tray icon URL as the browser/app favicon when one is set.
 * The static /favicon.* links remain the fallback for an empty setting; once
 * an operator uploads their icon it must be visible in the tab as well as in
 * the tray companion.
 */
export function applyBrandingFavicon(iconUrl?: string): void {
  if (typeof document === 'undefined') return
  const raw = (iconUrl || '').trim()
  if (!raw) return
  const href = uploadAssetUrl(raw)
  const ext = href.split(/[?#]/)[0].split('.').pop()?.toLowerCase() || ''
  const type =
    ext === 'svg'
      ? 'image/svg+xml'
      : ext === 'ico'
        ? 'image/x-icon'
        : ext === 'png'
          ? 'image/png'
          : ext === 'webp'
            ? 'image/webp'
            : ext === 'jpg' || ext === 'jpeg'
              ? 'image/jpeg'
              : ''
  for (const link of Array.from(document.querySelectorAll<HTMLLinkElement>('link[rel~="icon"]'))) {
    link.remove()
  }
  const link = document.createElement('link')
  link.rel = 'icon'
  link.href = href
  if (type) link.type = type
  document.head.appendChild(link)
}
