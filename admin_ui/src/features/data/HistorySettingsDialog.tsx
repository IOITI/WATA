import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Badge,
  Button,
  Dialog,
  formatDateTime,
  formatNumber,
  Input,
  ItemList,
  QueryState,
  Section,
  SelectMenu,
  Switch,
  useDescribeError,
} from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'

import { useSession } from '@/features/auth/auth-context'
import { KEEP_DAYS, keepSentence, retainChoices } from '@/features/data/providers'
import { api } from '@/lib/api'
import type { DukascopyProviderDetails, HistoryOffer } from '@/lib/types'

/** What a change here makes out of date: the provider, the list of assets, the days fetched. */
const CHANGED = ['data-provider', 'data-providers', 'data-assets', 'history-coverage']
/**
 * An instrument no longer fetched changes no day: its days are not read again, or the page
 * behind would ask once more for the days of a label that is gone, and be refused.
 */
const REMOVED = ['data-provider', 'data-providers', 'data-assets']

function AddInstrument({ offered, onAdded }: { offered: HistoryOffer[]; onAdded: () => void }) {
  const [symbol, setSymbol] = useState(offered[0]?.symbol ?? '')
  const chosen = offered.find((entry) => entry.symbol === symbol)
  const [label, setLabel] = useState(chosen?.label ?? '')
  const describe = useDescribeError()
  const add = useMutation({ mutationFn: () => api.addHistoryInstrument({ symbol, label }), onSuccess: onAdded })

  if (offered.length === 0) {
    return <p className="text-xs text-muted-foreground">Every instrument that can be fetched is already there.</p>
  }
  return (
    <div className="space-y-3">
      <div className="grid gap-3 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_auto] sm:items-end">
        <SelectMenu
          label="Instrument"
          options={offered.map((entry) => ({ value: entry.symbol, label: `${entry.name} (${entry.symbol})` }))}
          value={symbol}
          onChange={(next) => {
            setSymbol(next)
            setLabel(offered.find((entry) => entry.symbol === next)?.label ?? '')
          }}
        />
        <label className="space-y-1.5 text-sm">
          <span className="block font-medium">Label</span>
          <Input value={label} onChange={(event) => setLabel(event.target.value)} aria-label="Label" />
        </label>
        <Button size="sm" leftIcon={<Plus className="size-3.5" />} pending={add.isPending} onClick={() => add.mutate()}>
          Add
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">
        The label names its folder of prices, and the indice its bars are written for. Only the indices whose prices
        Dukascopy publishes in thousandths, as the downloader reads them, are offered.
      </p>
      {add.error && (
        <Alert tone="danger" role="alert">
          <AlertDescription>{describe(add.error)}</AlertDescription>
        </Alert>
      )}
    </div>
  )
}

function Settings({ provider }: { provider: DukascopyProviderDetails }) {
  const { timezone } = useSession()
  const queryClient = useQueryClient()
  const describe = useDescribeError()
  const refresh = (keys: string[] = CHANGED) =>
    Promise.all(keys.map((key) => queryClient.invalidateQueries({ queryKey: [key] })))
  const keepMutation = useAction({ mutationFn: api.keepHistory, invalidates: CHANGED.map((key) => [key]), failure: 'inline' })
  const removeMutation = useAction({
    mutationFn: api.removeHistoryInstrument, invalidates: REMOVED.map((key) => [key]), failure: 'inline',
  })
  const keep = provider.keep
  // Never more days kept up to date than kept on the disk: those would be fetched again as soon as removed.
  const keepDays = (keep ? [...new Set([...KEEP_DAYS, keep.days])].sort((a, b) => a - b) : KEEP_DAYS).filter(
    (days) => !keep?.retain_days || days <= keep.retain_days,
  )
  const failure = keepMutation.error ?? removeMutation.error

  return (
    <div className="space-y-6">
      {!provider.enabled && (
        <Alert tone="neutral">
          <AlertDescription>
            Downloads are switched off in the configuration (<code>admin.backtests_enabled</code>): nothing can be
            changed here.
          </AlertDescription>
        </Alert>
      )}

      {keep && (
        <Section title="Kept up to date">
          <div className="space-y-3">
            <Switch
              label="Keep the Nasdaq history up to date"
              description={keepSentence(keep, (moment) => formatDateTime(moment, timezone, false))}
              checked={keep.enabled}
              disabled={!provider.enabled || keepMutation.isPending}
              onChange={(enabled) => keepMutation.mutate({ enabled, days: keep.days })}
            />
            <div className="max-w-56">
              <SelectMenu
                label="How far back"
                options={keepDays.map((days) => ({ value: String(days), label: `${days} days` }))}
                value={String(keep.days)}
                disabled={!provider.enabled}
                onChange={(days) => keepMutation.mutate({ enabled: keep.enabled, days: Number(days) })}
              />
            </div>
            <p className="text-xs text-muted-foreground">
              The history backtests read only: the newest missing days first, a few at a time, while the market is closed.
              Another instrument is fetched when asked, from its provider&rsquo;s page.
            </p>
          </div>
        </Section>
      )}

      {keep && (
        <Section title="Kept on the disk">
          <div className="space-y-3">
            <div className="max-w-56">
              <SelectMenu
                label="Days kept"
                options={retainChoices(keep)}
                value={String(keep.retain_days)}
                disabled={!provider.enabled || keepMutation.isPending}
                onChange={(days) => keepMutation.mutate({ enabled: keep.enabled, days: keep.days, retain_days: Number(days) })}
              />
            </div>
            <p className="text-xs text-muted-foreground">
              Every instrument&rsquo;s days older than this are removed, their bars and the hours fetched for them, once the
              market is closed. A backtest that needs them (turbos made up from the index go back up to 731 days) cannot be
              made on them again until they are fetched again. The Disk page projects what each choice keeps.
            </p>
          </div>
        </Section>
      )}

      <Section title="Instruments">
        <div className="space-y-3">
          <ItemList aria-label="Instruments fetched" className="divide-y divide-border/60 rounded-xl border border-border/60">
            {provider.instruments.map((instrument) => (
              <li key={instrument.label} className="flex flex-wrap items-center justify-between gap-3 px-3 py-2.5 text-sm">
                <div className="min-w-0">
                  <p className="font-medium">
                    {instrument.name} <span className="font-normal text-muted-foreground">· {instrument.symbol}</span>
                  </p>
                  <p className="text-xs text-muted-foreground">
                    Label {instrument.label} · {formatNumber(instrument.days)} day{instrument.days === 1 ? '' : 's'} fetched
                  </p>
                </div>
                {instrument.built_in ? (
                  <Badge>Kept up to date</Badge>
                ) : (
                  <Button
                    variant="ghost"
                    size="sm"
                    leftIcon={<Trash2 className="size-3.5" />}
                    disabled={!provider.enabled || removeMutation.isPending}
                    aria-label={`Stop fetching ${instrument.name}`}
                    onClick={() => removeMutation.mutate(instrument.label)}
                  >
                    Stop fetching
                  </Button>
                )}
              </li>
            ))}
          </ItemList>
          <p className="text-xs text-muted-foreground">
            An instrument no longer fetched keeps its days, and its asset stays on the Assets View.
          </p>
          {provider.enabled && (
            <AddInstrument key={provider.offered.map((entry) => entry.symbol).join()} offered={provider.offered} onAdded={() => refresh()} />
          )}
        </div>
      </Section>

      {failure && (
        <Alert tone="danger" role="alert">
          <AlertDescription>{describe(failure)}</AlertDescription>
        </Alert>
      )}
    </div>
  )
}

/**
 * The Dukascopy downloads' settings: keeping the Nasdaq history up to date,
 * and the instruments that can be fetched. Nothing here acts on the trading
 * services: changes apply at once, without a review.
 */
export function HistorySettingsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const providerQuery = useQuery({ queryKey: ['data-provider', 'dukascopy'], queryFn: api.dukascopyProvider, enabled: open })
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Dukascopy settings"
      description="Index history from Dukascopy's public files, for backtests. Another broker's prices than Saxo's."
      size="xl"
      footer={
        <Button variant="ghost" size="sm" onClick={onClose}>
          Close
        </Button>
      }
    >
      <QueryState query={providerQuery}>
        {(provider) => <Settings provider={provider} />}
      </QueryState>
    </Dialog>
  )
}
