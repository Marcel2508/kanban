/**
 * Suggests a project key from a name: initials for multi-word names ("Website Relaunch" → "WR"),
 * the first letters otherwise ("Marketing" → "MARK"). Always 2–10 chars, A–Z/0–9, starting with a letter.
 */
export function suggestKey(name: string) {
  const clean = name
    .normalize('NFD')
    .replace(/\p{M}/gu, '') // strip accents (é → e)
    .replace(/[^\p{L}\p{N}\s]/gu, '')
    .trim()
    .toUpperCase()
  const words = clean.split(/\s+/).filter(Boolean)
  let key = words.length > 1 ? words.map((w) => w[0]).join('') : (words[0] ?? '').slice(0, 4)
  key = key.replace(/[^A-Z0-9]/g, '')
  if (key.length < 2) key = (clean.replace(/[^A-Z0-9]/g, '') + 'XX').slice(0, 2)
  if (!/^[A-Z]/.test(key)) key = 'P' + key
  return key.slice(0, 10)
}
