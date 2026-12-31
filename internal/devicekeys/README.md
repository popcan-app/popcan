# devicekeys

Keys for devices and programs that cannot pass a sign-in in a browser (MOD-1): `Service`, its one implementation `Keys`, what it asks of the apps (`Apps`), and the operations `device-keys-*` for the owner and `me-keys-*` for members (DECISIONS 528 to 530).

- A key is for one purpose, one app and one device. The only purpose so far is `app`: it opens one server app at the door, sent as `X-Popcan-Key`. Another purpose is a new value of `Purpose` and a question of its own beside `OpenApp`, never a wider meaning of this one.
- A key is nobody to `auth.Authenticate` and to `api.Members`. It never opens the panel, its API or another app.
- The value begins with `pck_` and is told once, by `Create`. Only its hash is stored.
- `Create` needs a recent sign-in (428 otherwise), since a key outlives the browser it was made in. An app has at most `MaxKeys` for each person.
- A member sees and ends their own keys only, and only for apps opened to them. The owner sees and ends all.
- `OpenApp` answers `ErrWrong` for everything that does not fit, without a reason. Wrong ones are counted by whoever asks.
- `End` holds for the next request, and `Deps.Ended` is told, which looks at every connection that is still open. `internal/people` deletes the keys of a person who is signed out, invited again or removed, or who loses the app.
- `Used` is exact to a minute.
