// What an experiment tried or keeps: a run, opened beside the page, or a portfolio of several configurations.

import { TextLink } from 'ioiti-ui'

import { isPortfolio, portfolioPath } from '@/features/portfolios/portfolios'

import { RunPeekLink } from './RunPeek'

export function CandidateLink({ id, className = 'underline-offset-2 hover:underline' }: { id: string; className?: string }) {
  if (isPortfolio(id)) return <TextLink href={portfolioPath(id)}>The portfolio {id}</TextLink>
  return <RunPeekLink id={id} className={`font-mono ${className}`}>{id}</RunPeekLink>
}
