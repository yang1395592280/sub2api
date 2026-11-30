import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import DesktopAuthorizeView from '../DesktopAuthorizeView.vue'
import { DESKTOP_AUTHORIZATION_PATH, desktopAuthorizationReturnPath } from '@/utils/desktopAuthCallback'

const { auth, route, post, replace } = vi.hoisted(() => ({
  auth: { user: { id: 7, email: 'user@example.test' } },
  route: { fullPath: '', query: {} as Record<string, unknown> },
  post: vi.fn(),
  replace: vi.fn()
}))

vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, params?: { email: string }) => params?.email ?? key }) }))
vi.mock('@/api/client', () => ({ apiClient: { post } }))
vi.mock('@/components/layout', () => ({ AuthLayout: { template: '<div><slot /></div>' } }))

const request = {
  redirect_uri: 'http://127.0.0.1:56000/loomex-agent-callback',
  state: 'a'.repeat(32),
  code_challenge: 'A'.repeat(43),
  code_challenge_method: 'S256'
}
const code = 'B'.repeat(42) + 'E'
const location = window.location

beforeEach(() => {
  vi.resetAllMocks()
  auth.user.id = 7
  route.query = { ...request }
  route.fullPath = `${DESKTOP_AUTHORIZATION_PATH}?${new URLSearchParams(request)}`
  Object.defineProperty(window, 'location', { configurable: true, value: { replace } })
})

afterEach(() => {
  Object.defineProperty(window, 'location', { configurable: true, value: location })
})

describe('Loomex Agent desktop authorization', () => {
  it('waits for approval and sends only the code and state to loopback', async () => {
    post.mockResolvedValue({ data: { code } })
    const wrapper = mount(DesktopAuthorizeView)
    await flushPromises()
    expect(wrapper.text()).toContain(auth.user.email)
    expect(post).not.toHaveBeenCalled()
    expect(replace).not.toHaveBeenCalled()

    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledWith('/auth/desktop/authorize', {
      user_id: 7,
      redirect_uri: request.redirect_uri,
      code_challenge: request.code_challenge,
      code_challenge_method: 'S256'
    })
    const callback = new URL(replace.mock.calls[0][0])
    expect(callback.origin + callback.pathname).toBe(request.redirect_uri)
    expect(Object.fromEntries(callback.searchParams)).toEqual({ state: request.state, code })
    wrapper.unmount()
  })

  it('returns a denial without issuing a code', async () => {
    const wrapper = mount(DesktopAuthorizeView)
    await wrapper.get('.btn-secondary').trigger('click')
    expect(post).not.toHaveBeenCalled()
    const callback = new URL(replace.mock.calls[0][0])
    expect(Object.fromEntries(callback.searchParams)).toEqual({ state: request.state, error: 'access_denied' })
    wrapper.unmount()
  })

  it('does not navigate if the account changes while authorization is pending', async () => {
    let resolve!: (value: { data: { code: string } }) => void
    post.mockReturnValue(new Promise((done) => { resolve = done }))
    const wrapper = mount(DesktopAuthorizeView)
    await wrapper.get('.btn-primary').trigger('click')
    auth.user.id = 8
    resolve({ data: { code } })
    await flushPromises()
    expect(replace).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toBe('auth.desktopAuthorizationFailed')
    wrapper.unmount()
  })

  it.each([
    { redirect_uri: 'https://127.0.0.1:56000/loomex-agent-callback' },
    { redirect_uri: 'http://127.0.0.1:65536/loomex-agent-callback' },
    { redirect_uri: 'http://127.0.0.1:56000/loomex-agent-callback?code=existing' },
    { state: [request.state, request.state] },
    { code_challenge: 'B'.repeat(43) },
    { code_challenge_method: 'plain' }
  ])('disables approval and denial for invalid parameters %j', (overrides) => {
    Object.assign(route.query, overrides)
    const wrapper = mount(DesktopAuthorizeView)
    expect(wrapper.find('button').exists()).toBe(false)
    expect(post).not.toHaveBeenCalled()
    expect(replace).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('preserves the authorized return path through login and signup', () => {
    expect(desktopAuthorizationReturnPath(route.fullPath)).toBe(route.fullPath)
    expect(desktopAuthorizationReturnPath(`${route.fullPath}&state=duplicate`)).toBeUndefined()
    expect(desktopAuthorizationReturnPath(`https://example.test${route.fullPath}`)).toBeUndefined()
  })
})
