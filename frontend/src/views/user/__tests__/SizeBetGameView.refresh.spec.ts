import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import SizeBetGameView from '../SizeBetGameView.vue'
import type { SizeBetBet, SizeBetCurrentRoundView, SizeBetRoundSummary, SizeBetRoundsView } from '@/types/sizeBet'

const { getCurrent, getRounds, getOverview, exchangeBalanceToPoints, authStore } = vi.hoisted(() => ({
  getCurrent: vi.fn(),
  getRounds: vi.fn(),
  getOverview: vi.fn(),
  exchangeBalanceToPoints: vi.fn(),
  authStore: { user: null as { welfare_balance: number; checkin_balance: number; liyu_balance: number; points: number } | null },
}))

vi.mock('@/api/sizeBet', () => ({ sizeBetAPI: {
  getCurrent,
  getRounds,
  getRules: vi.fn().mockResolvedValue({ allowed_stakes: [2] }),
  getHistory: vi.fn().mockResolvedValue({ items: [] }),
} }))
vi.mock('@/api/gameCenter', () => ({ gameCenterAPI: { getOverview, exchangeBalanceToPoints } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: {} }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => authStore }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({
    t: (key: string, values?: number | { round?: number; number?: number }) =>
      [key, typeof values === 'number' ? values : values?.round ?? values?.number].filter(value => value != null).join(' '),
  }),
}))

const startsAt = Date.parse('2026-12-03T01:46:00Z')
const activeRound: SizeBetRoundSummary = {
  id: 11,
  round_no: 101,
  status: 'open',
  starts_at: new Date(startsAt).toISOString(),
  settles_at: new Date(startsAt + 4000).toISOString(),
}
const settledRound: SizeBetRoundSummary = { ...activeRound, status: 'settled', result_number: 6, result_direction: 'mid' }
const nextRound: SizeBetRoundSummary = {
  ...activeRound,
  id: 12,
  round_no: 102,
  starts_at: activeRound.settles_at,
  settles_at: new Date(startsAt + 64000).toISOString(),
}

function roundsPage(items: SizeBetRoundSummary[], page = 1): SizeBetRoundsView {
  return { items, page, pages: 2, total: 6, page_size: 5 }
}

function currentView(summary: SizeBetRoundSummary): SizeBetCurrentRoundView {
  return {
    enabled: true,
    phase: 'closed',
    server_time: new Date().toISOString(),
    my_bet: null,
    previous_round: null,
    round: {
      ...summary,
      bet_closes_at: summary.starts_at,
      allowed_stakes: [2],
      prob_small: 45, prob_mid: 10, prob_big: 45,
      odds_small: 2, odds_mid: 10, odds_big: 2,
      server_seed_hash: '',
      countdown_seconds: 0,
      bet_countdown_seconds: 0,
    },
  }
}

function mountView() {
  return shallowMount(SizeBetGameView, { props: { embedded: true } })
}

enableAutoUnmount(afterEach)

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(startsAt)
  authStore.user = null
  getOverview.mockReset().mockResolvedValue({ points: 100, exchange: {} })
  exchangeBalanceToPoints.mockReset()
  getRounds.mockReset().mockResolvedValue(roundsPage([activeRound]))
  getCurrent.mockReset().mockImplementation(async () => currentView(Date.now() < startsAt + 4000 ? activeRound : nextRound))
})

afterEach(() => vi.useRealTimers())

describe('size bet draw results', () => {
  it('updates the open result after the draw, even if settlement is delayed and a refresh fails', async () => {
    getRounds
      .mockResolvedValueOnce(roundsPage([activeRound]))
      .mockResolvedValueOnce(roundsPage([nextRound, activeRound]))
      .mockRejectedValueOnce(new Error('temporary connection error'))
      .mockResolvedValueOnce(roundsPage([nextRound, settledRound]))
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.text()).toContain('sizeBet.history.pendingResult')

    await vi.advanceTimersByTimeAsync(3000)
    expect(getRounds).toHaveBeenCalledTimes(1)

    await vi.advanceTimersByTimeAsync(4000)
    expect(wrapper.text()).toContain('sizeBet.rounds.roundLabel 102')
    expect(wrapper.text()).not.toContain('sizeBet.rounds.result 6')

    await vi.advanceTimersByTimeAsync(3000)
    expect(wrapper.text()).toContain('sizeBet.rounds.result 6')
    await vi.advanceTimersByTimeAsync(6000)
    expect(getRounds).toHaveBeenCalledTimes(4)
  })

  it('refreshes the first page when the game opens a round with a recalculated number', async () => {
    const renumberedRound = { ...nextRound, round_no: 51 }
    getRounds
      .mockResolvedValueOnce(roundsPage([settledRound]))
      .mockResolvedValueOnce(roundsPage([renumberedRound, settledRound]))
    const wrapper = mountView()
    await flushPromises()
    getCurrent.mockImplementationOnce(async () => currentView(renumberedRound))

    await vi.advanceTimersByTimeAsync(5000)
    expect(wrapper.text()).toContain('sizeBet.rounds.roundLabel 51')
    expect(getRounds).toHaveBeenCalledTimes(2)
  })

  it('keeps the selected history page when a background refresh returns late', async () => {
    let finishRefresh!: (value: SizeBetRoundsView) => void
    getRounds
      .mockResolvedValueOnce(roundsPage([activeRound]))
      .mockImplementationOnce(() => new Promise(resolve => { finishRefresh = resolve }))
      .mockResolvedValueOnce(roundsPage([{ ...settledRound, id: 5, round_no: 95 }], 2))
    const wrapper = mountView()
    await flushPromises()

    await vi.advanceTimersByTimeAsync(4000)
    expect(getRounds).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('sizeBet.rounds.roundLabel 101')
    const nextPage = wrapper.findAll('button').find(button => button.text() === 'pagination.next')!
    expect(nextPage.attributes('disabled')).toBeUndefined()
    await nextPage.trigger('click')
    await flushPromises()

    finishRefresh(roundsPage([nextRound, settledRound]))
    await vi.advanceTimersByTimeAsync(3000)
    expect(wrapper.text()).toContain('2 / 2')
    expect(wrapper.text()).toContain('sizeBet.rounds.roundLabel 95')
    expect(wrapper.text()).not.toContain('sizeBet.rounds.roundLabel 102')
    expect(getRounds).toHaveBeenCalledTimes(3)
  })
})

it('blocks quick exchange when cached net welfare is negative even with a positive source', async () => {
  authStore.user = { welfare_balance: -13.99, checkin_balance: 0.01, liyu_balance: -14, points: 100 }
  getOverview.mockResolvedValue({
    points: 100,
    exchange: { balance_to_points_enabled: true, balance_to_points_rate: 100 },
  })

  const wrapper = mountView()
  await flushPromises()
  await wrapper.get('button[title="使用福利余额补充筹码"]').trigger('click')
  await wrapper.get('input[placeholder="金额(元)"]').setValue(0.01)

  expect(wrapper.text()).toContain('可用 ¥0.00')
  expect(wrapper.text()).toContain('福利净额需大于 0 才能兑换')
  const submit = wrapper.findAll('button').find(button => button.text() === '确认换成 1 筹码')!
  expect(submit.attributes('disabled')).toBeDefined()
  await submit.trigger('click')
  expect(exchangeBalanceToPoints).not.toHaveBeenCalled()
})

it('refreshes the market for a bettor and hides its counts after the round changes', async () => {
  const bet: SizeBetBet = {
    id: 1, round_id: activeRound.id, direction: 'big', stake_amount: 2,
    payout_amount: 0, net_result_amount: 0, status: 'placed',
  }
  getCurrent
    .mockImplementationOnce(async () => ({ ...currentView(activeRound), my_bet: bet, bet_counts: { big: 1, mid: 0, small: 0 } }))
    .mockImplementationOnce(async () => ({ ...currentView(activeRound), my_bet: bet, bet_counts: { big: 1, mid: 0, small: 2 } }))

  const wrapper = mountView()
  await flushPromises()
  expect(wrapper.text()).toContain('sizeBet.market.bettors 1')
  expect(wrapper.text()).toContain('sizeBet.market.bettors 0')

  await vi.advanceTimersByTimeAsync(3000)
  expect(wrapper.text()).toContain('sizeBet.market.bettors 2')

  await vi.advanceTimersByTimeAsync(3000)
  expect(wrapper.text()).toContain('sizeBet.market.locked')
  expect(wrapper.text()).not.toContain('sizeBet.market.bettors')
})
