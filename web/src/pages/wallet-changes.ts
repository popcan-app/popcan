import { walletChanges } from "../api/api.gen"
import { browserSchedule, changeWatcher, useChanges } from "../lib/change-watcher"

export const WALLET_POLL_MS = 12_000

const watcher = changeWatcher(() => walletChanges().then((c) => c.stamp), browserSchedule(WALLET_POLL_MS))

export function useWalletChanges(onChange: () => void): void {
  useChanges(watcher, onChange)
}
