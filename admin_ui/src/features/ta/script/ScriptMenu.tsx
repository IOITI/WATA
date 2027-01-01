// What is done with a script besides saving it, behind one button of its page: its chart, a backtest and a signal rule
// of it, each a page of its own, its versions, the AI agent. A library runs nowhere by itself: it has its versions alone.

import { Button, DropdownMenu } from 'ioiti-ui'
import type { DropdownMenuItem } from 'ioiti-ui'
import { ChartSpline, ChevronDown, FlaskConical, History, Radar, Sparkles } from 'lucide-react'
import { useSearchParams } from 'react-router'

import { NEW, withAgent } from '@/features/agent/model'
import type { TaScript } from '@/lib/types'

import { chartsPath } from '../chartLinks'

interface ScriptMenuProps {
  script: TaScript
  backtestsEnabled: boolean
  /** The editor holds changes not saved: what is asked for here runs the version saved last, and says so. */
  dirty: boolean
  onVersions: () => void
  /** The unsaved draft given to the AI agent to check; absent while there is none, or while the agent is off. */
  onReview?: () => void
  reviewing: boolean
}

export function ScriptMenu({ script, backtestsEnabled, dirty, onVersions, onReview, reviewing }: ScriptMenuProps) {
  const [params] = useSearchParams()
  if (script.kind === 'library') {
    return (
      <Button variant="outline" size="sm" leftIcon={<History className="size-3.5" />} onClick={onVersions}>
        Versions
      </Button>
    )
  }
  const saved = dirty ? 'The version saved last, without your changes' : undefined
  const items: DropdownMenuItem[] = [
    { type: 'link', label: 'Open in Charts', icon: <ChartSpline />, description: saved, href: chartsPath({ script: script.id }) },
    ...(backtestsEnabled
      ? [{
          type: 'link' as const,
          label: `Backtest version ${script.version}`,
          icon: <FlaskConical />,
          description: saved,
          href: `/backtests/new?script=${script.id}&version=${script.version}`,
        }]
      : []),
    { type: 'link', label: 'New signal rule', icon: <Radar />, description: saved, href: `/ta/signals?new=${script.id}` },
    { type: 'separator' },
    { label: 'Versions', icon: <History />, onSelect: onVersions },
    { type: 'separator' },
    { type: 'link', label: 'Ask the AI agent', icon: <Sparkles />, href: withAgent(params, NEW) },
    ...(onReview
      ? [{
          label: 'Ask about this draft',
          icon: <Sparkles />,
          description: 'It checks your changes, unsaved, and proposes a fix',
          onSelect: onReview,
        }]
      : []),
  ]
  return (
    <DropdownMenu
      label={`Actions on ${script.name}`}
      align="end"
      trigger={
        <Button variant="outline" size="sm" pending={reviewing} rightIcon={<ChevronDown aria-hidden className="size-3.5" />}>
          Actions
        </Button>
      }
      items={items}
    />
  )
}
