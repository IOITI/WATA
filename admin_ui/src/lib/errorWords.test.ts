import { describe, expect, it } from 'vitest'

import { ApiError } from './api'
import { describeError } from './errorWords'

describe('how the admin says an error', () => {
  it('names the key of config.json that switches off what the server refused', () => {
    expect(describeError(new ApiError(403, 'Operator actions are disabled in the configuration'))).toBe(
      'Operator actions are disabled in the configuration (admin.actions_enabled).',
    )
    expect(describeError(new ApiError(403, 'Configuration editing is disabled in the configuration'))).toBe(
      'Configuration editing is disabled in the configuration (admin.config_edit_enabled).',
    )
  })

  it("leaves every other error to its own words", () => {
    expect(describeError(new ApiError(403, 'Backtests are disabled in the configuration'))).toBeUndefined()
    expect(describeError(new ApiError(409, 'Changed meanwhile'))).toBeUndefined()
    expect(describeError(new Error('Failed to fetch'))).toBeUndefined()
  })
})
