// Two configurations on one account, as GET /api/portfolios gives them. Every figure is made up.

import type { PartnerHalf, PartnerRow, Partners, PortfolioKept, PortfolioMember, PortfolioRead, PortfolioStanding, PortfolioWhole } from '@/lib/types'

import { matrix } from './sizes'

export const CROSS = 'aaaaaaaaaaaa'
export const FADE = 'bbbbbbbbbbbb'
export const PORTFOLIO = 'p0123abcd'

export const standing = (total: number, more: Partial<PortfolioStanding> = {}): PortfolioStanding => ({
  sessions: 30, total_percent: total, worst_drawdown: -6.2, won: 17, lost: 11, flat: 2, losing_run: 3, worst_session: -2.1, ...more,
})

export function member(configuration: string, name: string, total: number, more: Partial<PortfolioMember> = {}): PortfolioMember {
  return {
    configuration, name, share: 50, tested: 32, trades: 64, alone: standing(total, { worst_drawdown: -11.8, lost: 14, losing_run: 5 }), run: `20261201-090000-${configuration.slice(0, 6)}`,
    from: '2026-10-19', to: '2026-11-27', runs: 2, stale: false, modelled: false, nightly: null, standing: 'pass', ...more,
  }
}

export function portfolioRead(more: Partial<PortfolioRead> = {}): PortfolioRead {
  return {
    sessions: 30, first: '2026-10-19', last: '2026-11-27', locked: 2, partial: 0, capital: 1000,
    portfolio: { ...standing(12.4), final: 1124 }, best: CROSS,
    against_best: {
      days: 30, first: '2026-10-19', last: '2026-11-27', better_days: 16, worse_days: 13, portfolio_percent: 12.4, best_percent: 14.9,
      mean_difference: -0.08, interval: [-0.4, 0.25], sign_p: 0.71, verdict: 'even',
    },
    range: [-3.1, 27.5],
    members: [member(CROSS, 'Cross', 14.9), member(FADE, 'Fade', 8.2, { standing: 'open' })],
    pairs: [{
      members: [CROSS, FADE], correlation: -0.31,
      when_lost: [{ of: CROSS, lost: 14, other: FADE, won: 9, lost_too: 3, flat: 0, idle: 2 }, { of: FADE, lost: 12, other: CROSS, won: 8, lost_too: 3, flat: 1, idle: 0 }],
      by_shape: [{ kind: 'range', sessions: 12, lost: [9, 2], lost_both: 1 }],
      overlap: { held_minutes: [840, 610], same_minutes: 122, opposite_minutes: 61, same_percent: 20, opposite_percent: 10 },
      copies: { paired: 4, of: 58, share_percent: 6.9, near: false },
    }],
    by_day: [
      { day: '2026-10-19', shape: 'range', size: 'quiet', made: 1, members: [-1, 3] },
      { day: '2026-10-20', shape: 'trend_up', size: 'normal', made: 1, members: [2, null] },
    ],
    by_shape: matrix(['trend_up', 'range'], ['portfolio', CROSS, FADE]), by_size: matrix(['quiet', 'normal'], ['portfolio', CROSS, FADE]),
    shared_limit: null, without_motivating: null, assumed: [],
    judged: {
      checks: [{ id: 'sample', label: 'Enough sessions', state: 'pass', detail: '30 sessions.' }, { id: 'members', label: 'Members that hold alone', state: 'open', detail: 'Fade is not checked whole.' }],
      verdict: { tone: 'open', sentence: 'Some checks are not made yet.' },
    },
    ...more,
  }
}

export const portfolioKept = (more: Partial<PortfolioKept> = {}): PortfolioKept => ({
  id: PORTFOLIO, name: 'Cross and fade', members: [{ configuration: CROSS, share: 50 }, { configuration: FADE, share: 50 }], capital: 1000,
  loss_percent: null, target_percent: null, experiment: null, screened: 0, made_by: 'operator', made_via: null, made_at: '2026-12-01T18:00:00Z', ...more,
})

export const portfolioWhole = (kept: Partial<PortfolioKept> = {}, read: Partial<PortfolioRead> = {}): PortfolioWhole => ({ ...portfolioRead(read), kept: portfolioKept(kept), revision: 'r1' })

const half = (sessions: number, total: number): PartnerHalf => ({
  sessions, base: standing(total - 2, { sessions, worst_drawdown: -8.8 }), half: standing(total, { sessions, worst_drawdown: -4.4 }), alone: standing(total + 1, { sessions }),
})

export function partnerRow(configuration: string, name: string, more: Partial<PartnerRow> = {}): PartnerRow {
  return {
    configuration, name, about: { run: '20261201-090000-bbbbbb', from: '2026-10-19', to: '2026-11-27', stale: false, modelled: false, nightly: null, total_percent: 8.2 },
    common: 30, first: '2026-10-19', last: '2026-11-27', too_few: false,
    earlier: { sessions: 9, mean: 0.84, won: 6, lost: 2, idle: 1 }, later: { sessions: 6, mean: 0.31, won: 4, lost: 2, idle: 0 },
    correlation: -0.31, copies: { paired: 4, of: 58, share_percent: 6.9, near: false }, earlier_half: half(18, 6), later_half: half(12, 5.5), near: [], ...more,
  }
}

export function partners(more: Partial<Partners> = {}): Partners {
  return {
    base: { configuration: CROSS, name: 'Cross', about: { run: '20261201-090000-aaaaaa', from: '2026-10-19', to: '2026-11-27', stale: false, modelled: false, nightly: null, total_percent: 14.9 } },
    on: { cause: false, sessions: 15, earlier: 9, hypothesis_only: false, too_few: false }, screened: 7, too_short: 2, least_common: 15,
    rows: [partnerRow(FADE, 'Fade'), partnerRow('cccccccccccc', 'Breakout', { later: { sessions: 6, mean: -0.4, won: 2, lost: 4, idle: 0 }, correlation: 0.6 })],
    copies_of_base: [{ configuration: 'dddddddddddd', name: 'Cross, its twin', share_percent: 91 }], nobody: false,
    by_kind: [{ kind: 'range', sessions: 9, ahead: 1, of: 2, best: FADE }, { kind: 'reversal', sessions: 3, ahead: 0, of: 2, best: null }], made_up_left_out: 1, ...more,
  }
}
