# numbers/homebox/setup

The service behind [homebox](../README.md): it connects a FRITZ!Box, makes Popcan's telephones on it, gives its confirmations and removes the telephones again. The box is `internal/telephony/fritzbox`, lines and SMS are `internal/numbers`, the sign-in of a telephone and its calls `internal/calls`.

## What it guarantees

- **A job outlives the page.** `MakePhone` answers at once; the job ends with the server, not with the request. One at a time for each box.
- **Nothing is made twice.** The user and the password of a telephone are stored before the box hears of it. What a stopped server left is taken up by the next one: a telephone that is on the box gets its SIP account without another press, one that is not takes the same user when the owner starts again.
- **A press is asked for only while somebody waits**: in the job the owner started, or for an SMS sent from the owner's own session (`telephony.WithPerson`). Agents, skills and messages allowed earlier never start one.
- **An SMS is confirmed by a telephone that is signed in right now**, or by a code when its secret is stored and no telephone is signed in or the last code it dialled confirmed nothing, else not at all, and then nothing is started on the box. A code is given once and only with five seconds left.
- **Failed confirmations outlive a restart.** They are kept with the box, and in memory for a box that is connected again. One counts from its beginning, so one that a stopped server left counts too.
- **Another certificate gets nothing.** It is kept as `offered`; `Update` takes only that one, after reading it again. A new address, user or password is stored only once the box took it.
- **Once over TLS, always over TLS.** `Create` asks `Box.Plain` and keeps the answer in `tel_boxes.plain`. A box without TLS is looked at again when the owner saves its address, user, password or certificate; nothing leads the other way but to disconnect the box and connect it anew.
- **A telephone somebody removed on the box** is found when the box refuses its sign-in, at most once in ten minutes, and told as `phone-gone`. Making it again keeps the line and the SIP account.
- **`Drop` removes the telephones** within a minute; each confirms its own end. The first one that stays ends the attempts, so that no confirmations fail in a row. How many stay is the answer, and the owner gets a message.
- Passwords and secrets are in Stash and in no answer, error or log.

Limits: a SIP account the owner deletes by hand leaves its telephone on the box, and Popcan does not know it any more.
