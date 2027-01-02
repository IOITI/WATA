// What an experiment tried or keeps: a run, opened beside the page, or a portfolio of several configurations.

import { cn, TextLink } from 'ioiti-ui'
import type { TextLinkProps } from 'ioiti-ui'

import { isPortfolio, portfolioPath } from '@/features/portfolios/portfolios'

import { RunPeekLink } from './RunPeek'

export function CandidateLink({ id, variant = 'hover', className }: { id: string; variant?: TextLinkProps['variant']; className?: string }) {
  if (isPortfolio(id)) return <TextLink href={portfolioPath(id)} variant={variant} className={className} data-page-name={undefined}>The portfolio {id}</TextLink>
  return <RunPeekLink id={id} variant={variant} className={cn('font-mono', className)}>{id}</RunPeekLink>
}
