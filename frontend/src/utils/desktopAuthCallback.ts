export const DESKTOP_AUTHORIZATION_PATH = '/oauth/loomex-agent/authorize'

const loopbackCallback = /^http:\/\/127\.0\.0\.1:([1-9][0-9]{3,4})\/loomex-agent-callback$/
const sha256Base64Url = /^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/
const noncePattern = /^[A-Za-z0-9_-]{32,128}$/

export function parseDesktopAuthorizationQuery(query: Record<string, unknown>) {
  const { redirect_uri, state, code_challenge, code_challenge_method } = query
  if (
    typeof redirect_uri !== 'string' ||
    typeof state !== 'string' || !noncePattern.test(state) ||
    typeof code_challenge !== 'string' || !sha256Base64Url.test(code_challenge) ||
    code_challenge_method !== 'S256'
  ) {
    return null
  }
  const callback = loopbackCallback.exec(redirect_uri)
  if (!callback || callback[0] !== redirect_uri || Number(callback[1]) < 1024 || Number(callback[1]) > 65535) return null
  return { redirect_uri, state, code_challenge, code_challenge_method }
}

/** Only this validated same-site route is preserved across registration. */
export function desktopAuthorizationReturnPath(value: unknown): string | undefined {
  if (typeof value !== 'string' || !value.startsWith(DESKTOP_AUTHORIZATION_PATH + '?') ||
      value.length > 1024 || value.includes('#')) {
    return undefined
  }
  const params = new URLSearchParams(value.slice(DESKTOP_AUTHORIZATION_PATH.length + 1))
  const query = {
    redirect_uri: params.getAll('redirect_uri'),
    state: params.getAll('state'),
    code_challenge: params.getAll('code_challenge'),
    code_challenge_method: params.getAll('code_challenge_method')
  }
  if (Object.values(query).some((values) => values.length !== 1)) return undefined
  return parseDesktopAuthorizationQuery({
    redirect_uri: query.redirect_uri[0],
    state: query.state[0],
    code_challenge: query.code_challenge[0],
    code_challenge_method: query.code_challenge_method[0]
  }) ? value : undefined
}

export function desktopAuthorizationResultURL(
  request: NonNullable<ReturnType<typeof parseDesktopAuthorizationQuery>>,
  code?: string
): string {
  if (code !== undefined && !sha256Base64Url.test(code)) throw new Error('Invalid authorization code')
  const url = new URL(request.redirect_uri)
  url.searchParams.set('state', request.state)
  if (code === undefined) {
    url.searchParams.set('error', 'access_denied')
  } else {
    url.searchParams.set('code', code)
  }
  return url.toString()
}
