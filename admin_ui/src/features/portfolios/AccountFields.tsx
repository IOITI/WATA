import { Field, NumberInput } from 'ioiti-ui'

export interface Account {
  capital: number | null
  loss_percent: number | null
  target_percent: number | null
}

/** What the account starts with, and the day limit it may have for all of its members. */
export function AccountFields({ value, onChange }: { value: Account; onChange: (account: Account) => void }) {
  return (
    <div className="grid items-start gap-4 sm:grid-cols-3">
      <Field label="Starts with">
        <NumberInput value={value.capital} min={1} max={10_000_000} step={100} suffix="€" onChange={(capital) => onChange({ ...value, capital })} />
      </Field>
      <Field label="Day’s loss limit for all" description="None: each member keeps its own alone.">
        <NumberInput value={value.loss_percent} min={0} max={100} step={0.5} suffix="%" placeholder="None" onChange={(loss) => onChange({ ...value, loss_percent: loss || null })} />
      </Field>
      <Field label="Day’s target for all">
        <NumberInput value={value.target_percent} min={0} max={100} step={0.5} suffix="%" placeholder="None" onChange={(target) => onChange({ ...value, target_percent: target || null })} />
      </Field>
    </div>
  )
}
