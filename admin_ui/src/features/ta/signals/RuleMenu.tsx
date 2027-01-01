// What is done to one rule from the list of them, behind one button: its form, opened on a newer version of its script
// where there is one, the AI agent about it, its deletion. Its mode is in the row itself.

import { DropdownMenu, IconButton } from 'ioiti-ui'
import type { DropdownMenuItem } from 'ioiti-ui'
import { ArrowUp, Ellipsis, Pencil, Sparkles, Trash2 } from 'lucide-react'
import { useSearchParams } from 'react-router'

import { askAbout } from '@/features/agent/model'
import { useAgentState } from '@/features/agent/useConversation'
import type { TaRule } from '@/lib/types'

import type { RuleDialogStart } from './RuleDialog'
import { updatesOf } from './ruleModel'

export function RuleMenu({ rule, onEdit, onDelete }: {
  rule: TaRule
  onEdit: (start: RuleDialogStart) => void
  onDelete: () => void
}) {
  const [params] = useSearchParams()
  const agentOn = !!useAgentState().data?.enabled
  const updates = updatesOf(rule)
  const newer: DropdownMenuItem[] = updates.script !== null
    ? [{ label: `Run version ${updates.script} of its script`, icon: <ArrowUp />, onSelect: () => onEdit('update-script') }]
    : updates.libraries.length > 0
      ? [{
          label: `Run ${updates.libraries.map((entry) => `${entry.name} v${entry.to}`).join(', ')}`,
          icon: <ArrowUp />,
          onSelect: () => onEdit('update-libraries'),
        }]
      : []
  return (
    <DropdownMenu
      label={`Actions on ${rule.name}`}
      align="end"
      trigger={<IconButton label={`Actions on ${rule.name}`} icon={<Ellipsis className="size-4" />} />}
      items={[
        { label: 'Edit', icon: <Pencil />, onSelect: () => onEdit('edit') },
        ...newer,
        ...(agentOn
          ? [{ type: 'link' as const, label: 'Ask the AI agent', icon: <Sparkles />, href: askAbout(params, { kind: 'rule', id: rule.id }) }]
          : []),
        { type: 'separator' },
        {
          label: 'Delete',
          icon: <Trash2 />,
          tone: 'danger',
          disabled: rule.mode === 'live',
          description: rule.mode === 'live' ? 'Switch it off first' : undefined,
          onSelect: onDelete,
        },
      ]}
    />
  )
}
