import { defineWidget, useClock, Face, Figure } from "popcan/widgets"

export const meta = { name: "Moon phase" }

const month = 29.530588853
const knownNew = Date.UTC(2000, 0, 6, 18, 14)

export const phaseAt = (ms: number) => (((((ms - knownNew) / 86_400_000) % month) + month) % month) / month

const nameOf = (p: number) =>
  p < 0.03 || p > 0.97 ? "New moon" : p < 0.47 ? "Waxing" : p < 0.53 ? "Full moon" : "Waning"

export default defineWidget({
  title: "Moon",
  sizes: ["s", "m"],
  dependsOn: { clock: "6h" },
  render({ size }) {
    const phase = phaseAt(useClock().now)
    return (
      <Face
        layout={size === "s" ? "scene" : "split"}
        palette="night"
        big={`${Math.round(phase * 100)}%`}
        label={nameOf(phase)}
      >
        <Figure kind="moon" label={nameOf(phase)} value={phase} max={1} />
      </Face>
    )
  },
})
