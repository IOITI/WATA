import { Input, Select } from 'ioiti-ui'

import type { BacktestField } from '@/lib/types'

import { choiceLabel } from './ownRules'

/** The field of one setting of a backtest, by its kind. */
export function FieldInput({ field, value, onChange }: { field: BacktestField; value: string; onChange: (text: string) => void }) {
  if (field.kind === 'boolean') {
    return (
      <Select
        value={value}
        onChange={(event) => onChange(event.target.value)}
        options={[
          { value: 'true', label: 'On' },
          { value: 'false', label: 'Off' },
        ]}
      />
    )
  }
  if (field.kind === 'choice') {
    return <Select value={value} onChange={(event) => onChange(event.target.value)} options={field.choices.map((choice) => ({ value: choice, label: choiceLabel(field.name, choice) }))} />
  }
  return (
    <Input
      value={value}
      type={field.kind === 'time' ? 'text' : 'number'}
      inputMode={field.kind === 'time' ? 'numeric' : 'decimal'}
      placeholder={field.kind === 'time' ? 'HH:MM' : undefined}
      step={field.kind === 'integer' ? 1 : 'any'}
      min={field.least ?? undefined}
      max={field.most ?? undefined}
      onChange={(event) => onChange(event.target.value)}
    />
  )
}
