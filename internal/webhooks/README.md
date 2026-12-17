# webhooks

Outgoing webhooks: Popcan posts a small JSON document to an address the owner names when a task fails (`task.failed`), a backup ends (`backup.finished`, `backup.failed`) or a call was turned into text (`call.transcribed`: the ids of the call and its line and the kind, never the text or the number).

## Guarantees

- Only the owner's session sees or changes webhooks. The address and the signing key are sealed together as one private Stash entry, because addresses often carry a token; the API returns only the host, and the key once, on create. Changing the address seals a new entry before the row changes and then deletes the old one.
- The body is `{"version":1,"id","event","at","data"}`. `data` holds ids, a status code and the owner's own task name, never screen text, messages or model output.
- `Popcan-Signature: t=<unix seconds>,v1=<hex>` is HMAC-SHA256 with the key over `popcan-webhook-v1.<id>.<t>.<body>`. A receiver checks it, refuses old `t` values and ignores an `id` (also in `Popcan-Event-Id`) it has seen: a delivery may arrive more than once.
- Deliveries are stored, so a restart loses none. A failed one is retried after 30 seconds, 5 minutes and an hour, then given up; the count of given-up deliveries covers 7 days, after which deliveries are deleted. At most 1000 wait at once and 16 webhooks exist; events beyond that are dropped. One slow address does not hold up the others.
- Addresses on the owner's network are allowed, over http too. Loopback, link-local, multicast and unspecified addresses are refused at connect time, after name resolution. Redirects are not followed, no proxy is used, and the response body is discarded. A delivery takes at most 10 seconds.
- Errors are this package's fixed messages and never carry the address.

`Tick` sends what is due and takes its clock from `New`; `Run` calls it on a timer and right after `Emit`.
