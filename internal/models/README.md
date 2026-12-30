# models

The router of model calls (DECISIONS 146): which connection does which kind of work, and the providers behind it.

## Roles

`Roles`, `Assign` and `Clear` keep one connection and, if wanted, another model per role (`model_roles`, gone with its connection). The role `agent` is the default connection of `internal/agent`, so the two cannot disagree: assigning it changes the default and its model, and it cannot be cleared. `fast` and `vision` fall back to `agent`. `image`, `stt`, `tts` and `embedding` are refused while unset (`ai.ErrUnset` says where the owner sets them). An external agent may be the default, but it runs on the owner's plan, so skills get `ai.ErrExternal` instead.

## A call

`Router` implements `ai.Service`. Each request, also the second try of `Extract`:

1. takes one of 4 places,
2. finds the role's connection, or the caller's own (`ai.Caller.Connection`) where the owner set none, and checks `models.consent`, unless the address is local (`modelhttp.Local`); `modelhttp.WithCheck` asks again before a busy provider gets a repeat,
3. opens the key (`agent.Service.ModelTarget`), which stays in this process,
4. checks `agent.dailyTokenBudget`, the budget of the built-in agent too, and holds the tokens it expects to use, so calls at once cannot pass it together,
5. runs with a deadline (2 minutes, 4 for pictures and sound) and ends with the run's context,
6. records usage for the model and for the skill. When a provider reports nothing, an estimate counts (`agent.Response.Spent`), and no number it claims can be negative or overflow. Refused, cut, unusable and cancelled answers count too; a rejected key or request does not.

Popcan's own calls (`ai.Caller.Popcan`, so far `calls`) come with a consent of their own instead of `models.consent`; it is asked at the same places, for local models too, and the tokens count for the model and the budget but for no skill.

Everything a skill sends goes through `Deps.Hide` (`signin.Mask`), the schema too. A recording or a voice name that holds a secret is refused whole (`ai.ErrSecret`). The text inside a picture cannot be searched this way; pictures a skill takes of the phone have typed passwords blacked out before the skill gets them.

`Extract` puts the schema into the prompt, asks for JSON where the provider has a mode for it, and checks the answer here (`scripthost.Validate`). A wrong answer goes back once with what is wrong, then it is `ai.ErrShape`. Answers are cleaned (`textcap`) and untrusted.

## Providers

`Providers` opens a connection: `anthropic` (`agent.Anthropic`), `openai`, `compatible` (any server with OpenAI's API, at an address of the owner, the only kind that may have no key) and `gemini`. All are an `agent.Provider` with tools, so the built-in agent runs on any of them; `Supports` says which roles each can do, and `Painter`, `Listener`, `Speaker` and `Embedder` are the interfaces behind them. Anthropic has only `agent`, `fast` and `vision`.

|                       | Conversation        | Pictures              | Recordings              | Speech          | Vectors              |
| --------------------- | ------------------- | --------------------- | ----------------------- | --------------- | -------------------- |
| OpenAI and compatible | `/chat/completions` | `/images/generations` | `/audio/transcriptions` | `/audio/speech` | `/embeddings`        |
| Gemini                | `generateContent`   | the same              | the same                | the same        | `batchEmbedContents` |

Gemini is called through `generateContent`, which keeps nothing at Google between calls. Its signatures travel in `agent.Block.Sig`. Compatible servers get `max_tokens` and are asked for WAV, the format they all have.

An `agent.Request` with `Said` asks for the answer in pieces (`stream.go`): `stream` with `include_usage` for OpenAI and compatible servers, `streamGenerateContent` for Gemini, the event stream for Anthropic. The pieces are put together to the same answer that a whole one is decoded from, so both take one path afterwards. A stream without its end is `agent.ErrResponse`. A compatible server that refuses a stream is asked once more without one. Skills get whole answers only.

## Tests

`conformance_test.go` runs one suite over all providers against a fake server: the conversation, tools there and back, a history another provider wrote, refusals, cut answers, every status, broken and endless answers, redirects, cancelling, and where the key goes. A new provider is a new `dialect` and a new entry of `streams` in `stream_test.go`, which does the same for answers in pieces. `router_test.go` covers roles, consent (also taken back between two tries), the budget, usage, secrets and cancelling over real connections. `FuzzOpenAIChat`, `FuzzOpenAIStream`, `FuzzGeminiStream`, `FuzzOpenAIMedia`, `FuzzGemini`, `FuzzVectors` and `FuzzFit` cover the decoders. No test reaches a provider.

## The first model

`FirstModel` of a provider (`agent.ModelLister`) reads the list of models a key opens and names the one a new connection starts with (DECISIONS 335): the newest GPT without an addition to its name, the newest Gemini Flash, else Pro, and for Anthropic (`internal/agent`) Claude Sonnet. A `compatible` server has to list exactly one.

## API

`model-roles` (`agent.read`); `model-role-set` and `model-role-clear` (`settings.write`, the owner's session only).
