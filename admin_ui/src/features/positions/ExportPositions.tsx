import { useMutation } from '@tanstack/react-query'
import { Button, downloadCsv, toCsv, toIsoDay, useMessages } from 'ioiti-ui'
import { Download } from 'lucide-react'

import { api } from '@/lib/api'
import type { PositionsParams } from '@/lib/api'

import { POSITION_CSV } from './columns'

/**
 * Saves the positions the page lists as a CSV file: every one its days, its search and its directions leave (the
 * latest 2,000 at most), read when it is asked for. The table holds one page of them, which the package's
 * ExportButton would save alone.
 */
export function ExportPositions({ name, params, disabled }: { name: string; params: PositionsParams; disabled?: boolean }) {
  const words = useMessages().field
  const exported = useMutation({
    mutationFn: () => api.positions({ ...params, offset: 0, limit: 2000 }),
    onSuccess: (page) => downloadCsv(`${name}-${toIsoDay(new Date())}.csv`, toCsv(page.items, POSITION_CSV)),
  })
  return (
    <div className="flex items-center gap-2">
      {exported.error && (
        <p role="alert" className="text-xs text-negative">
          {exported.error.message}
        </p>
      )}
      <Button
        variant="outline"
        size="sm"
        leftIcon={<Download className="size-3.5" />}
        disabled={disabled}
        pending={exported.isPending}
        onClick={() => exported.mutate()}
      >
        {words.exportCsv}
      </Button>
    </div>
  )
}
