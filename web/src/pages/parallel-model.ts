export const PARALLEL_KEY = "limits.parallel"

export const PARALLEL_CHOICES = ["auto", "1", "2", "3", "4", "5"] as const

export interface ParallelLabels {
  auto: (count: number) => string
  pending: string
}

export function parallelOptions(auto: number | undefined, labels: ParallelLabels): (readonly [string, string])[] {
  const name = auto && auto > 0 ? labels.auto(auto) : labels.pending
  return PARALLEL_CHOICES.map((v) => (v === "auto" ? ([v, name] as const) : ([v, v] as const)))
}
