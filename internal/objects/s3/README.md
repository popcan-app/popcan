# s3

The S3 client of `objects.Client`, and what a signature of version 4 is made of, for the gate too. It trusts no answer of a storage more than its status and its fingerprint.

- `Open` gives a `Caller`, which is the client and also sends single requests (`Do`), copies, sets tags and lists behind a name. `New` is the same as an `objects.Client`.
- Addresses have the bucket in the path. Bodies are sent as they are, unsigned and with their length; XML is sent with its hash.
- `Put` and `PutPart` hold the last 32 KB at least until the source has ended without an error. An error of the source comes back as it is when nothing was sent, else as a `*Cut`.
- No redirect is followed and no change is repeated. A change without an answer, or with one of 500 and above that says nothing clear, is `ErrUnclear`; one that was never sent is `ErrAway`.
- A `*Refusal` has the status and one of a closed list of codes. Its text is that of an error of `objects`.
- `Complete` asks for the file afterwards and compares the fingerprint.
- `Keeps` counts up to 100,000 old versions, then says -1.
- Limits: 15 s to reach a storage, 1 minute until a read is answered, 30 minutes until a change is, 2 minutes a body may stand still, 16 MB for an answer in XML, 10,000 uploads and parts.
