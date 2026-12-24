import { defineWidget, useState, Face, Button, Row } from "popcan/widgets"

export const meta = { name: "Split the bill" }

const tips = ["none", "10", "15", "20"] as const

export default defineWidget({
  title: "Split the bill",
  sizes: ["s", "m"],
  config: { currency: "$", step: 5 },
  render({ size, config }) {
    const [bill, setBill] = useState("bill", 40)
    const [people, setPeople] = useState("people", 2)
    const [tip, setTip] = useState<(typeof tips)[number]>("tip", "none")
    const [whole, setWhole] = useState("whole", false)
    const each = (bill * (1 + (Number(tip) || 0) / 100)) / people
    const nextTip = tips[(tips.indexOf(tip) + 1) % tips.length]
    return (
      <Face
        layout="plain"
        palette="lime"
        big={`${config.currency}${whole ? Math.ceil(each) : each.toFixed(2)}`}
        label="Each pays"
        detail={size === "s" ? undefined : `Bill ${config.currency}${bill}`}
      >
        <Button label={`-${config.step}`} quiet action={setBill.step(-config.step, { min: 0 })} />
        <Button label={`+${config.step}`} action={setBill.step(config.step, { max: 9999 })} />
        {size === "m" && (
          <>
            <Row
              title="One more"
              value={people === 1 ? "1 person" : `${people} people`}
              action={setPeople.step(1, { max: 8 })}
            />
            <Row title="One less" action={setPeople.step(-1, { min: 1 })} />
            <Row title="Tip" value={tip === "none" ? "None" : `${tip}%`} action={setTip(nextTip)} />
            <Row title="Round up" value={whole ? "On" : "Off"} action={setWhole.toggle()} />
          </>
        )}
      </Face>
    )
  },
})
