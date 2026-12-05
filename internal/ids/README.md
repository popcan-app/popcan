# ids

Random identifiers for stored records: a caller-chosen prefix and 16 lowercase base32 characters (80 bits from `crypto/rand`). `Valid` checks the shape of an id from a request before it reaches a query.
