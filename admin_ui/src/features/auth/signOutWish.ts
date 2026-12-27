// A sign-out that the server did not hear of, since it did not answer: the browser's cookie still opens a session there. The wish
// is kept in this browser until the server ended that session, or somebody signs in: no session is believed meanwhile. Every tab
// reads it, since they share the cookie.

import { themeStorageKey } from 'ioiti-ui'

const key = () => `${themeStorageKey()}.signing-out`

/** Where the browser keeps nothing: for as long as the page is open. */
let wished = false

export function wishToSignOut(on: boolean): void {
  wished = on
  try {
    if (on) window.localStorage.setItem(key(), '1')
    else window.localStorage.removeItem(key())
  } catch {
    // `wished` holds it.
  }
}

export function wishesToSignOut(): boolean {
  try {
    return window.localStorage.getItem(key()) !== null
  } catch {
    return wished
  }
}
