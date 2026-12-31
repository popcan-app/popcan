import { useEffect } from "react"
import { onPressed, renew, tidy } from "../lib/push"
import { navigate, useLocation } from "../lib/router"

/** Keeps the push notifications of this browser in step with the open panel. Only the owner's pages name the manifest: an invited person who puts theirs on the home screen gets that page. */
export function PushWatch() {
  const location = useLocation()
  useEffect(() => void renew().catch(() => undefined), [])
  useEffect(() => onPressed(navigate), [])
  useEffect(() => void tidy(location).catch(() => undefined), [location])
  return <link rel="manifest" href="/manifest.webmanifest" />
}
