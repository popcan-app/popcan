import type { WidgetDefinition } from "../schema"
import type { FaceInput } from "./engine"
import { faceBlockTypes, type WidgetFaceBlock } from "./schema"

const isFaceBlock = (block: { type: string }): block is WidgetFaceBlock =>
  (faceBlockTypes as readonly string[]).includes(block.type)

/** A block this kit does not know arrives as text; it takes the first free line of the card. */
export function faceInput(widget: WidgetDefinition): FaceInput {
  const face = { ...widget.face }
  const blocks: FaceInput["blocks"][number][] = []
  for (const [i, def] of widget.blocks.entries()) {
    const path = `blocks.${i}`
    if (isFaceBlock(def)) blocks.push({ def, path })
    else if (def.type !== "text") continue
    else if (face.detail === undefined) face.detail = def.text
    else if (face.note === undefined) face.note = def.text
    else blocks.push({ def: { type: "scroll", items: [{ id: "text", title: def.text }] }, path })
  }
  return { face, blocks }
}
