import type { ReactNode } from 'react'

import { AuthContext } from '@/features/auth/auth-context'
import type { Session } from '@/lib/types'

export const SESSION: Session = {
  authenticated: true, version: '1.6.0', timezone: 'Europe/Paris', actions_enabled: true, config_edit_enabled: true,
  backtests_enabled: true, totp_enabled: false, restart_required: false,
}

/** A page as somebody signed in sees it. */
export function SignedIn({ children }: { children: ReactNode }) {
  return (
    <AuthContext.Provider value={{ session: SESSION, error: null, login: async () => {}, logout: async () => {} }}>
      {children}
    </AuthContext.Provider>
  )
}
