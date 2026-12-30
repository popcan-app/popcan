import { EditorView } from "@codemirror/view"
import { settle, until } from "./dom"

/** The editor that is shown, once its file has come. */
export const editor = (): Promise<EditorView> =>
  until(() => {
    const element = document.querySelector<HTMLElement>(".cm-editor")
    return element && EditorView.findFromDOM(element)
  }, "the editor")

/** Puts a text in place of what stands in the editor, as pasting over all of it does. */
export async function write(text: string): Promise<void> {
  const view = await editor()
  view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: text }, userEvent: "input.paste" })
  await settle()
}

export const written = async (): Promise<string> => (await editor()).state.doc.toString()
