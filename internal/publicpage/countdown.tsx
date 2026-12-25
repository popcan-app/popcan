import confetti from "canvas-confetti"
import { useEffect, useState } from "react"

export const meta = {
  title: "The party starts soon",
  description: "A countdown",
  packages: { "canvas-confetti": "1.9.3" },
}

const starts = Date.UTC(2027, 5, 1, 18)

export default function Countdown() {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [])
  const minutes = Math.max(0, Math.ceil((starts - now) / 60_000))
  const over = minutes === 0
  useEffect(() => {
    if (over) void confetti()
  }, [over])

  return (
    <main>
      <h1>{over ? "It has started" : "The party starts soon"}</h1>
      <p>
        {Math.floor(minutes / 1440)} days, {Math.floor(minutes / 60) % 24} hours, {minutes % 60} minutes
      </p>
      <button type="button" onClick={() => void confetti()}>
        Celebrate now
      </button>
    </main>
  )
}
