# askform

What a question to the owner is made of (DECISIONS 139): fields, the answer to them and an amount of money.

- `Clean` checks the fields an agent or skill asks for: at most 12, unique names, options only for `choice` and `size`, at most one of them marked `best`, `several` only with options. `Secret` refuses names, labels, hints, options and their notes that look like a password, code or card number, because the agent reads the answer. It is a word list, not a proof.
- `Decode` reads the owner's answer, which is untrusted: only the asked fields, each of its kind, within its options and range, at most 16 KiB.
- `AskOption` is written as an object and also read from a plain string.
- A field with `several` is answered by an array. With `own` the answer may be the owner's own words instead of an option, or one text beside picked options. When every field has `own`, `{"_said": text}` alone answers the whole card (`Whole`). A date or a number stays strict. Forms of skills never have `several` or `own`: a script cannot use a value it does not know.
- `Read` takes an answer apart into picked options and typed words, `Words` says it as the owner would.
- `Missing` makes fields for the required parameters of a function that were not given, and names those no field fits.
- `Amount` reads a decimal amount into thousandths without floating point: up to nine digits and three decimals, no sign or exponent.
- `AskLimit` is the sending limit that stopped a message, with its words: `Text` ("5 of 5 SMS today"), `Note` for the agent and `Why` for the owner.

Fuzz targets: `FuzzDecode`, `FuzzAmount`, `FuzzMissing`.
