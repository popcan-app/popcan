import { useState, type FormEvent } from "react"
import { mail, notify, s, server, type CallError } from "popcan/public"

export const meta = { title: "Write to me", description: "A short message, answered within two days" }

const inbox = "owner@example.com"

export const write = server(
  {
    input: s.object({
      from: s.string({ minLength: 3, maxLength: 200 }),
      text: s.string({ minLength: 1, maxLength: 2000 }),
    }),
    output: s.object({ sent: s.boolean() }),
    needs: ["mail.send", "notify"],
  },
  ({ from, text }) => {
    notify.send("A message from your page", `${from}: ${text}`)
    const { status } = mail.send({ to: inbox, subject: "A message from your page", text: `${from}\n\n${text}` })
    return { sent: status === "sent" }
  },
)

const sorry: Record<CallError["code"], string> = {
  input: "Please check what you wrote.",
  often: "That was quick. Please wait a minute and send it again.",
  day: "No more messages today. Please come back tomorrow.",
  later: "This does not work right now. Please try again in a few minutes.",
  failed: "The message could not be sent. Your text is still here.",
}

export default function Contact() {
  const [state, setState] = useState<"" | "busy" | "sent" | CallError["code"]>("")

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    setState("busy")
    try {
      const { sent } = await write({ from: form.get("from") as string, text: form.get("text") as string })
      setState(sent ? "sent" : "failed")
    } catch (error) {
      setState((error as CallError).code)
    }
  }

  if (state === "sent") return <p role="status">Thank you. You will hear from me soon.</p>
  return (
    <form onSubmit={(e) => void submit(e)}>
      <h1>Write to me</h1>
      <label>
        Your address <input name="from" type="email" required maxLength={200} />
      </label>
      <label>
        Message <textarea name="text" required maxLength={2000} />
      </label>
      <button disabled={state === "busy"}>Send</button>
      <p role="status">{state === "" || state === "busy" ? "" : sorry[state]}</p>
    </form>
  )
}
