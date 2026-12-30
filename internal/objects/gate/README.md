# gate

What apps speak S3 to. It checks the key of the app, writes the real bucket and the key of the storage in its place and passes the rest on. Every change of a bucket goes through it, so a move can watch and hold them.

## Who gets in

- Only Amazon's signature of version 4 counts, in the header or in the address, for the region `us-east-1` and one of `From.Hosts`. A header that begins with `x-amz-` has to be signed. Version 2, which some old programs still use for signed addresses, is refused.
- The key of an app works through the way in of that app alone. Addresses it signed also work from outside. Every other key works from outside alone. A key in the wrong place is answered like one that does not exist.
- From outside, an address (IPv4, or a /64) has 20 wrong signatures a minute. After that everything from it waits for the next minute, so whoever listens has to set `RemoteAddr` to the real one.
- A name is taken apart once, after decoding, and the address for the storage is written anew from bucket and file. Names with a part `.` or `..`, with `//`, a slash at the beginning, a zero byte or anything XML cannot say never reach a storage. A right for a folder without its slash opens nothing.

## What it does

- Lists (both forms), get, head, put, delete, delete many, copy, uploads in parts with copies of parts, tags, signed addresses, location. "Make this bucket" is a yes for a bucket the key may write to.
- `operations` in `route.go` is a closed list. A word in the address or an `x-amz-` header that is not in it gets 501, never the operation without it: versions, locks, policies, access lists, own encryption, forms, appending, conditional deletes and copies.
- Said yes to and not done: `x-amz-acl` never opens anything, `x-amz-storage-class` and encryption with `AES256` change nothing.
- A condition or tags are refused when the storage did not pass the test for them (`Can`).

## Bodies

- Signature, hash, Content-MD5 and checksum are compared before the end of a body is sent on. A body with something wrong is cut short of its length, and the storage throws it away. One of up to 64 KB is compared before the storage is dialled.
- Checksums are compared and answered, not kept: a later head does not have them, and those of a "complete" are not compared.
- No body is written to the disk. 256 requests at once took 80 to 110 MB in all, lists of 1000 names 143 MB; one list may take up to 16 MB of an answer.

## Moves

- `Hold` lets no write begin and ends by `Switch` or `Release` alone. A write waits before its body is read, for as long as `most`, then it gets 503. Reads never wait.
- A write that began runs until the storage answered, also when its client is gone, and counts in `Busy` and `Hold`.
- After a `Switch` whose commit failed, `Table.Bucket` is asked. While it does not know the bucket, writes stay refused. So a table must not answer from memory when nobody knows what a commit did.
- `Watch` also hears of the writes that run already. `End` has `clear=false` after `ErrUnclear` and after a cut body at a storage without `RefusesHalf`. Parts of an upload are not told, its "complete" is.
- Uploads carry the `Gen` of their side and are gone after a switch. Marks of lists carry it too: a list goes on behind its last name at the new side, and so it does when the mark was not sealed by this gate, as after a restart.
- Names that begin with `objects.Mark` are Popcan's: in no list, not readable, not writable.

## Limits

256 requests at once, 64 of one key, 1024 that wait. A request waits 20 s for its turn. A body may stand still for 2 minutes. After 10 s a "complete" or a copy begins its answer with 200 and spaces; an error then stands in the body, as with Amazon.

`Inside` has no list of buckets, `Desk` has it.

## Tests

`make load` measures speed and memory. Real programs (boto3, aws, the JavaScript SDK, minio, rclone, s3cmd, mc) are driven with

    TOOLS=<folder> OBJECTS_CLIENTS="bash testdata/clients.sh" go test -tags it -run TestITClients -v ./internal/objects/gate

on Linux; they are downloaded into that folder. `OBJECTS_LOAD=2m` makes `TestSwitchingUnderLoadLosesNothing` longer.
