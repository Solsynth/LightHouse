const WORDS: Record<string, string> = {
  api: 'API',
  gc: 'GC',
  http: 'HTTP',
  https: 'HTTPS',
  id: 'ID',
  ip: 'IP',
  mime: 'MIME',
  snfs: 'SnFS',
  sql: 'SQL',
  ssl: 'SSL',
  tls: 'TLS',
  uri: 'URI',
  url: 'URL',
  uuid: 'UUID',
  ws: 'WebSocket',
}

const SMALL_WORDS = new Set(['at', 'by', 'for', 'in', 'of', 'on', 'to'])

function tokens(key: string): string[] {
  return key
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replace(/[_-]+/g, ' ')
    .trim()
    .split(/\s+/)
    .filter(Boolean)
}

/** Turns an API field name into a short caption, e.g. `pool_id` → `Pool ID`. */
export function humanizeKey(key: string): string {
  if (!key) return ''
  return tokens(key)
    .map((token, index) => {
      const known = WORDS[token.toLowerCase()]
      if (known) return known
      const lower = token.toLowerCase()
      if (index > 0 && SMALL_WORDS.has(lower)) return lower
      return lower.charAt(0).toUpperCase() + lower.slice(1)
    })
    .join(' ')
}
