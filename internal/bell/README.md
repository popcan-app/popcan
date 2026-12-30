# bell

Tells open panels that something changed, over server-sent events. An event carries no content: a panel that hears `changed` asks again with its own rights.

A `Bell` has topics, such as a chat's id; a bell for one list uses the empty topic. `Ring` never blocks, and rings that come together are heard once. `Serve` holds one stream: it ends after `Life`, so that the session is checked again when the panel comes back, and beats every 25 s. At most `MaxListeners` streams are open on one bell; one more gets 503. `Listens` says whether a topic has a stream. `End` closes the streams of a topic, `Close` those of the whole bell when the server stops, and nobody can listen after that.

The caller checks who may listen. `internal/widgets`, `internal/apps` and `internal/agent` use it.
