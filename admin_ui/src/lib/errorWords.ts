// How the admin says an error the package shows (ioiti-ui's IoitiProvider `describeError`: QueryState, ErrorText,
// ConfirmAction, an action's toast), written once: the server's words, and the key of config.json to change where it
// said something is switched off. A sentence that belongs to one place (a review saved over) is that place's own.
import { ApiError } from './api'

/** The server's refusals of what config.json switches off, and the key that switches it. */
const SWITCHED_OFF: [string, string][] = [
  ['Operator actions are disabled in the configuration', 'admin.actions_enabled'],
  ['Configuration editing is disabled in the configuration', 'admin.config_edit_enabled'],
]

/** What an error is said with on the admin's pages: undefined for the error's own message (the server's words). */
export function describeError(error: unknown): string | undefined {
  if (!(error instanceof ApiError) || error.status !== 403) return undefined
  const switched = SWITCHED_OFF.find(([message]) => error.message.startsWith(message))
  return switched ? `${switched[0]} (${switched[1]}).` : undefined
}

/** A change of config.json refused because the file was saved since the page read it (409). */
export const isConfigSavedMeanwhile = (error: unknown) => error instanceof ApiError && error.status === 409

/** What a page that saves config.json says of it, where its review was read before another save. */
export const CONFIG_SAVED_MEANWHILE = 'config.json was saved by someone else since this review: review it again before saving.'
