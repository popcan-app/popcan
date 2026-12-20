import { defineWidget, useClock, Face } from "popcan/widgets"

export const meta = { name: "Countdown" }

const daysBetween = (from: string, to: string) => Math.round((Date.parse(to) - Date.parse(from)) / 86_400_000)

export default defineWidget({
  title: "Countdown",
  sizes: ["s", "m"],
  config: { title: "Holiday", date: "2027-01-15" },
  dependsOn: { clock: "1h" },
  render({ size, config }) {
    const left = daysBetween(useClock().date, config.date)
    const big = left > 0 ? String(left) : left === 0 ? "Today" : "Done"
    return (
      <Face
        layout={size === "s" ? "plain" : "side"}
        palette="peach"
        picture={{ icon: "ms:celebration" }}
        big={big}
        label={left > 0 ? (left === 1 ? "day left" : "days left") : config.title}
        title={size === "m" ? config.title : undefined}
        detail={size === "m" ? config.date : undefined}
      />
    )
  },
})
