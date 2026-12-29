// The sessions of a strategy nobody noted, given to a research task of the AI agent: the address its form is opened at,
// and the goal it is filled in with. It starts at the operator's word there, never here. Pure.

/** Where a research task that notes them is filled in; it starts at the operator's word there. */
export function noteTaskPath(strategy: string): string {
  return `/agent?note=${encodeURIComponent(strategy)}#new-task`
}

const STRATEGY = /^(rule|configuration|script):[0-9a-f]{12}$/

/** The goal of a research task that notes the sessions of a strategy, or null when the address names none. */
export function noteTaskGoal(strategy: string | null): string | null {
  if (!strategy || !STRATEGY.test(strategy)) return null
  return [
    `Note on the day map the sessions of ${strategy} that nobody noted, so that what recurs can be counted.`,
    '',
    `1. Read day_map part causes with about ${strategy}: coverage.losing_without lists the losing sessions without a note, the newest first. Take those first, then the winning ones.`,
    '2. Look at each one before noting it: its trades, and its chart (chart_view).',
    `3. Write one note a session (day_map_note, about ${strategy}): one to three causes you saw, and in its text what shows each, a trade or a figure. Worked when nothing failed. A cause you did not see, named to fill the list, would be counted as one.`,
    '4. No backtest, no experiment and no proposal. Leave out the days of the lock box.',
    '',
    'End with how many sessions were noted, how many are left, and nothing on what to correct: that is read from the counts.',
  ].join('\n')
}
