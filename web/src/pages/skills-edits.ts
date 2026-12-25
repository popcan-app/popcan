import { held } from "../lib/held"
import type { Edits } from "./skills-model"

/** What is typed in skills and not saved yet, for the editor and the tree of files alike. */
export const heldEdits = held<Edits>({}, (all) => Object.keys(all).length > 0)
