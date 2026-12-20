import '@testing-library/jest-dom/vitest'

import { cleanup } from '@testing-library/react'
import { afterEach, vi } from 'vitest'

// Without vitest globals, Testing Library does not unmount between tests by itself.
afterEach(cleanup)
// The logo kit's element, in every test: its shadow root's stylesheet would reach the whole document in jsdom.
vi.mock('@/brand/wata-logo.js', () => import('./fakeWataLogo'))
