// "Keep it": a portfolio tried becomes one that is kept (POST /api/portfolios), a try of the experiment it is counted in, as
// many as the candidates it was chosen among.

import { useQueryClient } from '@tanstack/react-query'
import { Button, Dialog, ErrorText, Field, Hint, Input } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router'

import { CountedIn } from '@/features/backtests/CountedIn'
import { ExperimentDialog } from '@/features/failures/ExperimentDialog'
import { api } from '@/lib/api'

import { portfolioPath, PORTFOLIOS_KEY } from './portfolios'
import type { Tried } from './portfolios'

const MOST_NAME = 80

export function KeepDialog({ tried, name: proposed, onClose }: { tried: Tried; name: string; onClose: () => void }) {
  const navigate = useNavigate()
  const client = useQueryClient()
  const [name, setName] = useState(proposed.slice(0, MOST_NAME))
  const [experiment, setExperiment] = useState(tried.experiment ?? '')
  const [opening, setOpening] = useState(false)
  const keep = useAction({
    mutationFn: () => api.savePortfolio({ ...tried, name: name.trim(), experiment: experiment || null }),
    invalidates: [PORTFOLIOS_KEY, ['experiments']],
    failure: 'inline',
    success: (made) => ({ title: 'Kept', description: `“${made.name}” is among the portfolios.` }),
    onSuccess: (made) => navigate(portfolioPath(made.id)),
  })
  if (opening) {
    return (
      <ExperimentDialog
        title="An experiment on this portfolio"
        initial={{ title: name.trim(), hypothesis: '', family: 'portfolios', plan: '', motivated_by: [] }}
        onOpened={setExperiment}
        onClose={() => {
          void client.invalidateQueries({ queryKey: ['experiments'] })
          setOpening(false)
        }}
      />
    )
  }
  const problem = name.trim() ? null : 'Give it a name'
  return (
    <Dialog
      open
      size="lg"
      title="Keep this portfolio"
      description="Its members and their shares stay as they are: other shares are another portfolio. Its figures follow the runs of its members."
      onClose={keep.isPending ? () => {} : onClose}
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose} disabled={keep.isPending}>Cancel</Button>
          <Hint content={problem ?? undefined} wrap={!!problem}>
            <Button size="sm" pending={keep.isPending} disabled={!!problem} onClick={() => keep.mutate()}>Keep it</Button>
          </Hint>
        </>
      }
    >
      <form
        className="flex flex-col gap-5"
        onSubmit={(event) => {
          event.preventDefault()
          if (!problem) keep.mutate()
        }}
      >
        <Field label="Name">
          <Input value={name} maxLength={MOST_NAME} onChange={(event) => setName(event.target.value)} />
        </Field>
        <CountedIn
          label="Count it in"
          description={`It is a try of the experiment it is counted in${tried.screened > 1 ? `: ${tried.screened} of them, as many as the candidates it was chosen among` : ''}.`}
          none="No experiment: it is counted nowhere"
          value={experiment}
          onChange={setExperiment}
          open={{ label: 'Open an experiment for it', onClick: () => setOpening(true) }}
        />
        <ErrorText error={keep.error} />
      </form>
    </Dialog>
  )
}
