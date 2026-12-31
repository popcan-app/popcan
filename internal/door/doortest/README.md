# doortest

Fakes of what `internal/door` stands on, in memory.

- `Names{Zone}`: `<app>.<zone>`, and `<app>--<service>.<zone>` for a further page; without a zone apps have no address.
- `Apps`: pages given with `Set`.
- `Rights`: the owner everywhere, a person where `Allow` said so, nobody after `End` of their session.
- `Dialer`: a map from `app/service:port` to an address of the test, such as one of `httptest`. What is not in it is away.
