import { ApiError } from "./request"

/** The short code the server names a refusal by. */
export function codeOf(e: unknown): string | undefined {
  if (!(e instanceof ApiError) || typeof e.body !== "object" || e.body === null) return undefined
  const { code } = e.body as { code?: unknown }
  return typeof code === "string" ? code : undefined
}

/** How many minutes to wait after too many tries, at least one. */
export function minutesToWait(e: ApiError): number {
  const { retryAfter } = (typeof e.body === "object" && e.body !== null ? e.body : {}) as { retryAfter?: unknown }
  return typeof retryAfter === "number" && retryAfter > 0 ? Math.ceil(retryAfter / 60) : 1
}
