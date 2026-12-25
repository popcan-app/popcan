import { useState, type FormEvent } from "react"
import { ai, kv, s, server, type CallError } from "popcan/public"

export const meta = { title: "Ask about the house", description: "Answers for guests of the holiday house" }

const facts = `Check-in is from 15:00, check-out until 11:00.
Parking is free in front of the house. Dogs are welcome, cats are not.`

export const ask = server(
  {
    input: s.object({ question: s.string({ minLength: 3, maxLength: 300 }) }),
    output: s.object({ answer: s.string(), asked: s.integer() }),
    needs: ["ai", "kv"],
    mutates: true,
  },
  ({ question }) => {
    const answer = ai.text({
      system: `Answer guests in one or two sentences, only from these facts. If they do not say, tell the guest so.\n${facts}`,
      prompt: question,
      maxTokens: 200,
    })
    const asked = Number(kv.get("asked") ?? 0) + 1
    kv.set("asked", asked)
    return { answer, asked }
  },
)

export default function Questions() {
  const [answer, setAnswer] = useState("")

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const question = new FormData(e.currentTarget).get("question") as string
    setAnswer("One moment…")
    try {
      setAnswer((await ask({ question })).answer)
    } catch (error) {
      const { code } = error as CallError
      setAnswer(code === "often" ? "Please wait a minute and ask again." : "There is no answer right now.")
    }
  }

  return (
    <form onSubmit={(e) => void submit(e)}>
      <h1>Ask about the house</h1>
      <label>
        Question <input name="question" required minLength={3} maxLength={300} />
      </label>
      <button>Ask</button>
      <p role="status">{answer}</p>
    </form>
  )
}
