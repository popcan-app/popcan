import { createContext, use, type ReactNode } from "react"
import { shellStatus, type Status } from "../api/api.gen"
import { useQuery, type Query } from "../lib/use-query"

const StatusContext = createContext<Query<Status> | null>(null)

export function StatusProvider({ children }: { children: ReactNode }) {
  const q = useQuery("shell", () => shellStatus(), 5000)
  return <StatusContext value={q}>{children}</StatusContext>
}

export function useShellStatus(): Query<Status> {
  const q = use(StatusContext)
  if (!q) throw new Error("useShellStatus outside StatusProvider")
  return q
}
