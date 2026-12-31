# telephony/fritzbox

A FRITZ!Box in the owner's home network as a provider of numbers: its numbers, the SMS of its SIM card, and the internet telephones on it. It speaks to the box in two ways: the pages (`https`, port 443: sign-in, SMS, second confirmation) and TR-064 (`https`, port 49443: numbers, telephones). Calls do not go through here but through `internal/calls`, with a telephone that `SetPhone` made.

Credentials: `Host` is the address, `Account` and `Secret` the user and the password of the box, `Key` the SHA-256 of its certificate, `Plain` that its pages have no TLS. `Provider.Box(cred)` is the one `Box` for them, so that the poll, a send and the setup share a session and one lock.

## A user of Popcan's own

With an administrator signed in, `SetUser` makes the user `popcan_<8 letters>` (`UserName`) or gives the one that is there a new password, `MakeCodes` sets up an authenticator app for it and answers the secret, `DropUser` removes it. They never touch a user with another kind of name. The box offers codes only to an administrator, so the user is one, from the home network only, with telephony and the smart home, which the page of the box switches on together with that; no files and no VPN.

`Provider.Once` is a box whose credentials nothing keeps, for that administrator; `Done` signs it out and remembers only that a password was refused. `Names` are the users the box shows before a sign-in.

These calls go to the newer pages (`/api/v0/`). A confirmation given there holds for the session, so one press does for all three. TR-064 may want its own: Popcan then first confirms its session with a code and asks again, and remembers when that is no use.

## What it guarantees

- **Only the home network.** Private addresses alone are reached, checked on the address a connection opens, so a name that leads elsewhere is refused (`address`). Redirects are not followed. `CleanAddress` reads what an owner types.
- **One certificate.** `Certificate` reads it at the first contact and sends nothing. From then on the pages and TR-064 take that one alone, else `certificate`.
- **The pages come over TLS, or the first contact said that they cannot.** `Box.Plain` looks at port 443 once and sends nothing: only when it does not answer twice, or shows another certificate, is the answer true. Whoever stores the box keeps that in `Credentials.Plain`; without it nothing ever goes to port 80. A port that is closed later is `away`, another certificate `certificate`, and neither leads back to `http`.
- **What is readable on the way** with `Plain`: the texts of SMS and the session, inside the home network. The password never travels, and that of a telephone goes over TR-064 only.
- **A wrong password is sent once.** A refusal is kept for ten minutes or as long as the box says, over all of Popcan's own tries; `Retry` is for an owner who says that it is right now. While the box blocks the sign-in nothing is sent.
- **Sessions** are kept and made anew once when the box answers a page of its sign-in, which means that it did nothing.
- **Nothing is confirmed by accident.** A `Confirmer` is asked with `Ready` before anything is started on the box. A code is dialled only when it is `*1` with 3 to 6 digits. A confirmation of somebody else is not touched (`confirm-busy`), and Popcan's own go one after the other.
- **Popcan never locks the box.** Every confirmation that is not given is ended there and counted in the `Keeper`. It counts from its beginning and is taken off when it worked, so that one a stopped server left behind counts too. After two within an hour Popcan starts no more (`confirm-held`); the box locks at the third. One that worked in between changes nothing, as nobody knows whether the box starts to count anew.
- **A message that may have left is `ErrUnsure`**, any other error of a send means that it stayed. A confirmation that runs is not dropped when the asker goes away.
- **Sizes.** 4 MiB an answer, 15 s a request, 1000 messages a list (the newest), 1600 characters a text, 50 numbers, 10 telephones. An SMS holds 70 UTF-16 units; a longer text goes in at most 4 of 66, marked `1/3 ` and so on, each with its own confirmation; `Message.Parts` says what became of each. Letters with their accents and emoji of several characters stay together. Once the first part left, the others go even when the asker is gone.
- Errors are `Error` with a `Fault` out of a closed list and never hold text, addresses or numbers.

A message has the id `<uid>-<time>`, because a box may give a uid again. One with a date nobody can read, or from before 2020 as a box without a clock writes it, has no time and is always listed; whoever stores it knows it by its id. A number without its country is in `Box.Numbers` with an empty `Full` and not in `Provider.Numbers`.

## Not known yet

Read on a real box: that port 443 has the pages with the certificate of TR-064, the sign-in, the list of SMS, the numbers, and that a telephone needs a confirmation. Taken from the script of its page or from what others wrote, and not tried: all of sending an SMS, `GetVoIPCommonCountryCode`, the names inside the list of telephones, removing a telephone, whether the box takes the next free index for a new one, and that the client id has to be empty. An answer `confirm` to a send is taken for a refusal, because nobody knows what it would ask. Of the user of Popcan's own all is taken from the scripts of the pages and nothing was tried: whether making a user asks for a press, whether an administrator may set up codes for another user, whether an SMS takes such a code, whether a confirmation of the pages does for a telephone, and whether a user can remove itself.

Tests use the fake in [fritzboxtest](fritzboxtest/README.md).
