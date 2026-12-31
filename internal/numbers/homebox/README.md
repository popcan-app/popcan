# numbers/homebox

The setup of a box in the owner's home, today a FRITZ!Box, as a service of Numbers: the operations `/api/v1/numbers/boxes`, their types, and `Service`, the contract behind them. The box itself is `internal/telephony/fritzbox`; lines, SMS and calls stay with `internal/numbers` and `internal/calls`.

The service is [setup](setup/README.md). `Built` only says whether the panel shows it. Without a service every operation answers 501 `not-built`.

What a service must do:

- `Create` reads the certificate, signs in with the password of an administrator, reads the numbers and stores the account; when the sign-in or the certificate fails, nothing is stored and the answer is the fault as the code of a 409. Then it makes Popcan's own user behind the answer, which waits for a press: the step `user` is `waiting` with `until`. With `keep` it stores the user it was given and starts no confirmation.
- `Create`, `Update` with a password and `MakePhone` are all that waits for a press, and only the owner starts them. The telephone's user and password are stored before the box is asked, so that a server that stopped half way takes the same telephone again. It answers at once; `numbers-boxes-get` shows the step `phone` as `waiting` with `until`.
- Steps are told as states and faults out of closed lists, never with a text of the box. A box without a SIM card has the step `sms` as `none`, and that is no fault.
- Everything is for the owner's own session. A certificate is accepted only right after a sign-in, and only the one in `offered`.
