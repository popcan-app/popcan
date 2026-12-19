export const PARALLEL_KEY = "limits.parallel"

export const PARALLEL_CHOICES = ["auto", "1", "2", "3", "4", "5"] as const

export interface ParallelLabels {
  auto: (count: number) => string
}

export function parallelOptions(auto: number | undefined, labels: ParallelLabels): (readonly [string, string])[] {
  return PARALLEL_CHOICES.map((v) => (v === "auto" ? ([v, labels.auto(auto ?? 0)] as const) : ([v, v] as const)))
}
