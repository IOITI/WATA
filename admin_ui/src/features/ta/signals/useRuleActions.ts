// A rule's mode and its deletion, as the Signal rules page and a rule's own page ask them: off and shadow are switched
// at once, live, leaving it and leaving days spent in shadow through RuleModeDialog's confirmation (`changing`), a deletion
// through DeleteRuleDialog (`deleting`). Each names the rules' revision the page read: refused (409) once the rules changed
// meanwhile.

import { useQueryClient } from '@tanstack/react-query'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'

import { useSession } from '@/features/auth/auth-context'
import { api } from '@/lib/api'
import type { TaRule, TaRuleMode } from '@/lib/types'

import { shadowDays } from './readiness'
import { MODE_LABEL } from './ruleModel'

/** What a rule's mode or its deletion changes: the rules (their revision with them) and the engine's state. */
const RULES = [['ta-rules'], ['ta-engine']]

export interface ModeChange {
  rule: TaRule
  mode: TaRuleMode
  /** Live although the server's readiness checks are not all met: recorded so in the audit trail. */
  force?: boolean
  /** The weekdays in shadow it loses, switched off. */
  days?: number
}

export function useRuleActions(revision: string | undefined, { onDeleted }: { onDeleted?: (rule: TaRule) => void } = {}) {
  const { timezone } = useSession()
  const queryClient = useQueryClient()
  const [changing, setChanging] = useState<ModeChange | null>(null)
  const [deleting, setDeleting] = useState<TaRule | null>(null)

  const refresh = () => Promise.all(RULES.map((queryKey) => queryClient.invalidateQueries({ queryKey })))

  const modeMutation = useAction({
    mutationFn: ({ rule, mode, force }: ModeChange) => api.setTaRuleMode(rule.id, mode, revision!, force),
    invalidates: RULES,
    // Refused (409) once the rules changed meanwhile: their newer revision read before the refusal is shown.
    invalidatesOnFailure: RULES,
    success: (saved, { force }) => ({
      title: `${saved.rule.name}: ${MODE_LABEL[saved.rule.mode].toLowerCase()}`,
      description:
        saved.rule.mode === 'live'
          ? `Its signals go to the trader from its next bar.${force ? ' Gone live without its readiness, as the audit trail records.' : ''}`
          : saved.rule.mode === 'shadow'
            ? 'Its signals are journaled, never sent.'
            : 'The engine stops running it.',
    }),
    failure: 'inline',
    onSuccess: () => setChanging(null),
  })
  // The rules read again once the page has gone where the deletion leads: a rule's own page, read again first, would
  // say for a moment that there is no such rule.
  const deleteMutation = useAction({
    mutationFn: (rule: TaRule) => api.deleteTaRule(rule.id, revision!),
    success: { title: 'Signal rule deleted' },
    failure: 'inline',
    invalidatesOnFailure: RULES,
    onSuccess: async (_, rule) => {
      setDeleting(null)
      onDeleted?.(rule)
      await refresh()
    },
  })

  const askMode = (rule: TaRule, mode: TaRuleMode) => {
    if (mode === rule.mode) return
    // Off and shadow change nothing that trades: at once. Live, leaving it, and losing days in shadow are said first.
    const days = shadowDays(rule, Date.now(), timezone)
    if (mode !== 'live' && rule.mode !== 'live' && days === 0) modeMutation.mutate({ rule, mode })
    else {
      modeMutation.reset()
      setChanging({ rule, mode, days })
    }
  }
  const askDelete = (rule: TaRule) => {
    deleteMutation.reset()
    setDeleting(rule)
  }

  return { changing, setChanging, deleting, setDeleting, askMode, askDelete, modeMutation, deleteMutation, refresh }
}
