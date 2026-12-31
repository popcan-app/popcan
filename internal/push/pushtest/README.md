# pushtest

A push service with browsers, in memory, for tests of `internal/push`. It takes a notice only when a real one would: signed for its address with the key the browser subscribed with (RFC 8292), one record of at most 4096 bytes, a topic of at most 32 characters. It then decrypts it as the browser does (RFC 8291), with code of its own, and `Got` answers what the browser would show. `Client` leads every name to it.
