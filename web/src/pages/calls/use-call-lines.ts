import { callsOverview, numbersOverview, type NumbersLine } from "../../api/api.gen"
import { useQuery } from "../../lib/use-query"
import { voiceLines } from "./calls-model"

const noLines: readonly NumbersLine[] = []

/** The lines, which of them can call, and what the calls module can do. */
export function useCallLines() {
  const ov = useQuery("calls:lines", () => numbersOverview(), 60_000)
  const calls = useQuery("calls:overview", () => callsOverview(), 30_000)
  return {
    ready: ov.data !== undefined && (calls.data !== undefined || calls.error !== undefined),
    error: ov.data ? undefined : ov.error,
    lines: ov.data?.lines ?? noLines,
    voice: voiceLines(calls.data?.routes ?? []),
    paused: ov.data?.paused ?? false,
    toText: calls.data?.toText ?? false,
    reload: () => {
      ov.reload()
      calls.reload()
    },
  }
}
