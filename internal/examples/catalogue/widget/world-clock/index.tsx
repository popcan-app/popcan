import { defineWidget, useClock, Face, Row } from "popcan/widgets"

export const meta = { name: "World clock" }

const at = (now: number, offset: number) => new Date(now + offset * 60_000).toISOString().slice(11, 16)

export default defineWidget({
  title: "World clock",
  sizes: ["s", "m"],
  config: {
    cities: [
      { name: "New York", offset: -300 },
      { name: "London", offset: 0 },
      { name: "Tokyo", offset: 540 },
    ],
  },
  dependsOn: { clock: "1m" },
  render({ size, config }) {
    const now = useClock().now
    const [first, ...rest] = config.cities
    return (
      <Face
        layout="plain"
        palette="night"
        picture={{ icon: "ms:public" }}
        big={at(now, first.offset)}
        label={first.name}
      >
        {size === "m" && rest.map((c) => <Row key={c.name} title={c.name} value={at(now, c.offset)} />)}
      </Face>
    )
  },
})
