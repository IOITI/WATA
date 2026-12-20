import { useSidebar } from 'ioiti-ui'
import { RouterLink } from 'ioiti-ui/react-router'
import { useRef } from 'react'

import { WataLogo } from '@/components/WataLogo'
import type { WataLogoHandle } from '@/components/WataLogo'

/**
 * The top of the sidebar: WATA's logo, a link to the dashboard that plays it on hover and on the keyboard's focus, the
 * console and its version beside it. Folded to its icons, the sidebar keeps the favicon's pastille alone (the
 * sidebar hides the rest).
 */
export function WataBrand({ version }: { version: string }) {
  const { collapsed } = useSidebar()
  const logo = useRef<WataLogoHandle>(null)
  return (
    <div className="flex min-w-0 items-center gap-3">
      <RouterLink
        href="/"
        aria-label="WATA"
        // The logo's own focus never comes: the link around it takes it.
        onFocus={() => logo.current?.play('hover')}
        className="flex shrink-0 rounded-lg"
      >
        {collapsed ? <img src="/favicon.svg" alt="" className="size-7" /> : <WataLogo ref={logo} className="w-[66px]" />}
      </RouterLink>
      <div className="min-w-0 leading-tight">
        <p className="truncate text-sm font-semibold">Admin</p>
        <p className="truncate text-xs text-muted-foreground">v{version}</p>
      </div>
    </div>
  )
}
