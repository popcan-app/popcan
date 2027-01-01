# appposts

What apps on the server write to people: messages and mail. This package is the contract of four parts and the operations of the panel; the store is `desk`. `Unbuilt` answers 501 with the code `not-built` where there is none, as in tests of the operations.

| Seam      | Who has it             | Who calls it                            |
| --------- | ---------------------- | --------------------------------------- |
| `Taker`   | `desk`                 | whoever reads Gotify, Apprise and SMTP  |
| `Ways`    | `desk`                 | whoever sets an app up as its pack says |
| `Apps`    | whatever runs the apps | the store                               |
| `Service` | `desk`                 | the operations                          |

## A taker

- `Take` gets one finished post: words in UTF-8 without control characters, within `MaxTitle` and `MaxText`, and for a mail the addresses of the envelope. `Post.Check` says whether it is one. Nobody hands on what fails it.
- `App` comes from the socket. Nothing an app says about itself, a token or a sender, gets into a post.
- Codes, the kind of a link and whose an address is are not the business of whoever reads the form. They hand over every link in its order, and the store does the rest for all forms alike.
- Nil means kept, or left out by the owner's choice or a limit. An app gets a good answer then. `ErrFull` and `ErrUnavailable` are temporary; a mail is answered with 452 and 451. Any other error is a fault of Popcan or of the post, never a hint about who is known here.
- One mail for several people is one post. The store makes a row for each, all or none, and none sees another.
- `apppoststest.Run` is the suite of a taker, `apppoststest.Taker` one in memory.

## A way

`wanted` and `begun` are written before and while an app is set up; then `waiting`, `yours`, `hand` or `failed`. `working` comes only from a post that arrived, through `Take` or `Prove`. `new` is an app without a row; `none` and `elsewhere` follow from `App` and are never kept.

An app without a row in `app_post_places` has the choice `inbox` and the owner alone as reader. The first change writes the row and the readers together, so that nobody at all is a choice too.

## Answers

- `AppPost.Hide` is all that anybody but the recipient gets. It names what stays, so that a new field is hidden until somebody decides otherwise.
- A message for somebody else is in no answer to the owner, and its id answers 404.
- The operations under `/me/messages` are for members. Ids of others, and of apps they may not use any more, answer 404.
- No token reaches any of these operations.
- `testdata/examples.json` has an answer for each state. `appposts_test.go` holds it against the types and the schema, and tests of the panel read it.
