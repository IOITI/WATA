import { useQuery } from '@tanstack/react-query'
import { Button, Field, Select } from 'ioiti-ui'

import { api } from '@/lib/api'

/** The experiment that a run made from another is a try of: one that is open, or one opened for it. */
export function CountedIn({ label, description, none, value, onChange, open }: {
  label: string
  description: string
  /** What it is without an experiment; null where its run is of an open one already, which it then joins. */
  none: string | null
  value: string
  onChange: (experiment: string) => void
  open: { label: string; onClick: () => void }
}) {
  const experiments = useQuery({ queryKey: ['experiments'], queryFn: api.experiments })
  return (
    <>
      <Field label={label} description={description}>
        <Select value={value} onChange={(event) => onChange(event.target.value)}>
          {none && <option value="">{none}</option>}
          {(experiments.data?.experiments ?? []).filter((one) => one.verdict === null).map((one) => (
            <option key={one.id} value={one.id}>{one.title}</option>
          ))}
        </Select>
      </Field>
      <Button size="sm" variant="ghost" className="self-start" onClick={open.onClick}>{open.label}</Button>
    </>
  )
}
