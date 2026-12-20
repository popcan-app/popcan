import { definePage, Heading, Capture } from "popcan/widgets"
import { keep } from "../index.tsx"

export const add = definePage({
  name: "add",
  title: "New photo",
  render() {
    return (
      <>
        <Heading>New photo</Heading>
        <Capture mode="photo" label="Take a photo" onResult={keep} />
      </>
    )
  },
})
