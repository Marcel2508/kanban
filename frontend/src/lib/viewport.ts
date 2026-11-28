// Layout breakpoint shared by CSS and JS. Keep in sync with the `@media` blocks in styles.css and
// the feature stylesheets: phones get the mobile layout in portrait (≤ 820px wide) and in
// landscape (touch screen that is at most 500px tall, e.g. an iPhone turned sideways).
export const MOBILE_MEDIA = '(max-width: 820px), (pointer: coarse) and (max-height: 500px)'

/** True when the mobile (drawer) layout is active. */
export function isMobileLayout(): boolean {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia(MOBILE_MEDIA).matches
    : typeof window !== 'undefined' && window.innerWidth <= 820
}

/** True on touch-first devices (phones, tablets): no hover, no physical keyboard to assume. */
export function isCoarsePointer(): boolean {
  return typeof window !== 'undefined' && !!window.matchMedia?.('(pointer: coarse)').matches
}
