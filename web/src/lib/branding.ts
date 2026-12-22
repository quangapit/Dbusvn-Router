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
