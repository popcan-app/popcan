import { defineWidget, source, useSource, Face, Figure } from "popcan/widgets"

export const meta = { name: "Exchange rate", hosts: ["api.frankfurter.app"] }

export const rates = source({ every: "daily", around: "16:30", retry: "transient" }, async ({ config }) => {
  const from = new Date(Date.now() - 10 * 86_400_000).toISOString().slice(0, 10)
  const r = await fetch(`https://api.frankfurter.app/${from}..?from=${config.from}&to=${config.to}`).then((x) =>
    x.json(),
  )
  const days = Object.keys(r.rates).sort()
  return days.slice(-7).map((d) => ({ day: d, rate: Number(r.rates[d][config.to]) }))
})

export default defineWidget({
  title: "Exchange rate",
  sizes: ["s", "m"],
  config: { from: "EUR", to: "USD" },
  render({ size, config }) {
    const { data, stale } = useSource(rates)
    const pair = `${config.from}/${config.to}`
    if (!data || data.length === 0) return <Face big="-" label={pair} picture={{ icon: "ms:currency_exchange" }} />
    const last = data[data.length - 1].rate
    const change = data.length > 1 ? (last / data[0].rate - 1) * 100 : 0
    return (
      <Face
        layout={size === "s" ? "plain" : "split"}
        palette="mint"
        big={last.toFixed(4)}
        label={pair}
        detail={size === "m" ? `${change >= 0 ? "+" : ""}${change.toFixed(2)}% this week` : undefined}
        note={stale ? "Updated earlier" : undefined}
      >
        {size === "m" ? (
          <Figure kind="curve" label={`${pair} this week`} values={data.map((d) => d.rate)} />
        ) : (
          <Figure kind="gauge" label="Change this week" value={Math.min(Math.max(change + 2, 0), 4)} max={4} />
        )}
      </Face>
    )
  },
})
