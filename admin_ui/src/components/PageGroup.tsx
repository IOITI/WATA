import { cn } from 'ioiti-ui'
import { useId } from 'react'
import type { ReactNode } from 'react'

/**
 * The panels of a long page that answer one question, under its name: what the list beside the page, or the bar at its
 * top, leads to. The first of a page, which its own title heads already, is named for a screen reader alone (`quiet`).
 * `description`: what holds for all of them, in a sentence.
 */
export function PageGroup({
  id,
  title,
  quiet = false,
  description,
  className,
  children,
}: {
  id: string
  title: string
  quiet?: boolean
  description?: string
  className?: string
  children: ReactNode
}) {
  const titleId = useId()
  const heading = (
    <h2 id={titleId} className={quiet ? 'sr-only' : 'pt-2 text-xl font-semibold tracking-tight text-foreground'}>
      {title}
    </h2>
  )
  return (
    <section id={id} aria-labelledby={titleId} className={cn('flex min-w-0 flex-col gap-6', className)}>
      {description ? (
        <div className="flex flex-col gap-1">
          {heading}
          <p className="text-sm text-text-secondary">{description}</p>
        </div>
      ) : (
        heading
      )}
      {children}
    </section>
  )
}
