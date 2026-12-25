import { SetupOrRecover } from "../../auth/screens"

/** The first setup, opened by the link the server prints. */
export default function SetupPage({ onDone }: { onDone: () => void }) {
  return (
    <main>
      <SetupOrRecover purpose="setup" onDone={onDone} />
    </main>
  )
}
