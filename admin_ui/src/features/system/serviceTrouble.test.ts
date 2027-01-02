import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

import { describe, expect, it } from 'vitest'

import { MENU } from '@/components/navigation'
import type { ServiceHealth, ServiceStatus } from '@/lib/types'
import { servicesState } from '@/test/services'

import { containerOf, inTrouble, logHref, worstFirst } from './serviceTrouble'

const GO = resolve(import.meta.dirname, '../../../../internal/admin')
const health = (id: string, status: ServiceStatus): ServiceHealth => ({ id, name: id, status, detail: '' })

describe('a service that needs a look', () => {
  it('comes before those that are well, the others in the order the health gives them', () => {
    const services = [health('web_server', 'ok'), health('backups', 'unknown'), health('trader', 'ok'), health('telegram', 'disabled'),
      health('watchlist_manager', 'warning'), health('saxo', 'down')]
    expect(worstFirst(services).map((service) => service.id)).toEqual(['saxo', 'watchlist_manager', 'backups', 'web_server', 'trader', 'telegram'])
    expect(services.filter(inTrouble).map((service) => service.id)).toEqual(['watchlist_manager', 'saxo'])
  })

  it('leads to the log that tells of it, which the AI agent reads too and the Logs page shows', () => {
    const agents = /var logOf = map\[string\]string\{([^}]*)\}/.exec(readFileSync(resolve(GO, 'agent/conversations/shared.go'), 'utf8'))![1]
    const logOf = [...agents.matchAll(/"(\w+)": "([\w-]+)"/g)].map(([, service, log]) => [service, log])
    expect(logOf.length).toBeGreaterThan(10)
    const shown = readFileSync(resolve(GO, 'logs/logs.go'), 'utf8')
    for (const [service, log] of logOf) {
      expect(logHref(service), service).toBe(`/logs?service=${log}&level=WARNING`)
      expect(shown, log).toContain(`{"${log}", `)
    }
    expect(logHref('rabbitmq')).toBeNull()
    // At the address of the page itself, which the menu has.
    expect(logHref('trader')!.split('?')[0]).toBe(MENU.find((entry) => entry.id === 'logs')!.path)
  })

  it('is started again where it is one of WATA’s containers', () => {
    expect(containerOf('trader', servicesState())?.container).toBe('trader1')
    expect(containerOf('postgres', servicesState())).toBeNull()
    expect(containerOf('trader', undefined)).toBeNull()
  })
})
