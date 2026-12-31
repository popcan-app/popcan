import { useEffect } from "react"
import { onPressed, renew, tidy } from "../lib/push"
import { navigate, useLocation } from "../lib/router"
import { useShellStatus } from "./status"

/** Keeps the push notifications of this browser in step with the open panel. Only the owner's pages name the manifest: an invited person who puts theirs on the home screen gets that page. */
export function PushWatch() {
  const location = useLocation()
  const { needs, inbox } = useShellStatus().data?.counts ?? {}
  useEffect(() => void renew().catch(() => undefined), [])
  useEffect(() => onPressed(navigate), [])
  useEffect(() => {
    if (needs !== undefined || inbox !== undefined) void tidy(location).catch(() => undefined)
  }, [location, needs, inbox])
  return <link rel="manifest" href="/manifest.webmanifest" />
}
