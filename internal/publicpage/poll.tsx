import { useEffect, useState } from "react"
import { defineDatabase, s, server } from "popcan/public"

export const meta = { title: "Which day?", description: "Pick the day that suits you" }

// Both halves use this list, so every visitor can read it.
const days = ["Monday", "Wednesday", "Saturday"]

export const db = defineDatabase({
  migrations: ["CREATE TABLE votes (id INTEGER PRIMARY KEY, day TEXT NOT NULL)"],
  tables: { votes: { columns: { id: "int", day: "text" } } },
})

const counted = () => days.map((day) => ({ day, votes: db.tables.votes.count({ day }) }))

export const results = server(
  { input: s.object({}), output: s.array(s.object({ day: s.string(), votes: s.integer() })), needs: ["db"] },
  () => counted(),
)

export const vote = server(
  {
    input: s.object({ day: s.string({ maxLength: 20 }) }),
    output: s.array(s.object({ day: s.string(), votes: s.integer() })),
    needs: ["db"],
    mutates: true,
  },
  ({ day }) => {
    if (days.includes(day)) db.exec("INSERT INTO votes (day) VALUES (?)", [day])
    return counted()
  },
)

export default function Poll() {
  const [votes, setVotes] = useState<{ day: string; votes: number }[]>([])
  useEffect(() => void results({}).then(setVotes), [])

  return (
    <main>
      <h1>Which day suits you?</h1>
      {days.map((day) => (
        <button type="button" key={day} onClick={() => void vote({ day }).then(setVotes)}>
          {day}: {votes.find((v) => v.day === day)?.votes ?? 0}
        </button>
      ))}
    </main>
  )
}
