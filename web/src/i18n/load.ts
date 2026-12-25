import { addMessages } from "."

let words: Promise<void> | undefined

function allWords(): Promise<void> {
  words ??= import("./later").then(
    (m) => addMessages(m.default),
    (e: unknown) => {
      words = undefined
      throw e
    },
  )
  return words
}

/** Loads a part of the panel after its words, since a module may read them while it loads. */
export const withWords =
  <T>(load: () => Promise<T>) =>
  (): Promise<T> =>
    allWords().then(load)
