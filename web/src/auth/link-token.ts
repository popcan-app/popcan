import { useEffect, useState } from "react"

const inAddress = () => (typeof window === "undefined" ? "" : window.location.hash.slice(1))

/** The token of the link that opened this page. Another link opened in the same tab only changes the hash. */
export function useLinkToken(onNew: () => void): string {
  const [token, setToken] = useState(inAddress)
  useEffect(() => {
    const look = () => {
      const now = inAddress()
      if (!now || now === token) return
      setToken(now)
      onNew()
    }
    window.addEventListener("hashchange", look)
    return () => window.removeEventListener("hashchange", look)
  }, [token, onNew])
  return token
}
