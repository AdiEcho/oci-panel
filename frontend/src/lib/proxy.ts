export interface ParsedProxyInput {
  protocol?: 'http' | 'https' | 'socks5'
  host: string
  port: number
  username: string
  password: string
}

const VALID_PROTOCOLS = new Set(['http', 'https', 'socks5'])

/**
 * 解析粘贴的代理字符串，支持：
 * - host:port
 * - host:port:username:password（密码可包含冒号）
 * - scheme://[username:password@]host:port
 * - username:password@host:port
 */
export function parseProxyInput(raw: string): ParsedProxyInput | null {
  let line = raw.trim()
  if (!line || /\s/.test(line)) return null

  let protocol: ParsedProxyInput['protocol']
  if (/^(https?|socks5h?):\/\//i.test(line)) {
    try {
      const url = new URL(line)
      const scheme = url.protocol.replace(/:$/, '').toLowerCase()
      const normalized = scheme === 'socks5h' ? 'socks5' : scheme
      if (!VALID_PROTOCOLS.has(normalized) || !url.hostname) return null
      const port = Number(url.port)
      if (!validPort(port)) return null
      protocol = normalized as ParsedProxyInput['protocol']
      return {
        protocol,
        host: url.hostname,
        port,
        username: decodeURIComponent(url.username || ''),
        password: decodeURIComponent(url.password || '')
      }
    } catch {
      return null
    }
  }

  // user:pass@host:port
  const at = line.lastIndexOf('@')
  if (at > 0) {
    const creds = line.slice(0, at)
    const hostPart = line.slice(at + 1)
    const sep = creds.indexOf(':')
    if (sep < 0) return null
    const hostPort = splitHostPort(hostPart)
    if (!hostPort) return null
    return {
      host: hostPort.host,
      port: hostPort.port,
      username: creds.slice(0, sep),
      password: creds.slice(sep + 1)
    }
  }

  const parts = line.split(':')
  if (parts.length < 2) return null
  const host = parts[0].trim()
  const port = Number(parts[1].trim())
  if (!host || !validPort(port)) return null
  if (parts.length === 2) {
    return { host, port, username: '', password: '' }
  }
  const username = parts[2].trim()
  const password = parts.length > 3 ? parts.slice(3).join(':') : ''
  return { host, port, username, password }
}

function validPort(port: number): boolean {
  return Number.isInteger(port) && port >= 1 && port <= 65535
}

function splitHostPort(value: string): { host: string; port: number } | null {
  const idx = value.lastIndexOf(':')
  if (idx <= 0) return null
  const host = value.slice(0, idx).trim()
  const port = Number(value.slice(idx + 1).trim())
  if (!host || !validPort(port)) return null
  return { host, port }
}
