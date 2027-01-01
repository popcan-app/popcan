# Apps on the server

**This part is new, and off at first.** You turn it on in Settings → Advanced, "Apps on the server". It was tried with real apps, but not for months. Keep a second copy of what you cannot lose.

These are programs that run on your server beside the phone and open in the browser: notes, photos, files, news. They are made by others. Popcan tests those marked "Checked by Popcan"; any other one you bring as a compose file.

## Install and open

Apps → On the server has the list. Popcan shows before an installation what an app takes and what it may do, and asks. The page of the app then has its address, the QR code for the phone and the name and password of the first sign-in.

"Similar apps" on the page of an app in the shop names others that do the same job and says how they differ. When you have one of them already, Popcan tells you so before the installation. You can have both.

How the addresses work at home, outside and with a domain is in [ACCESS.md](ACCESS.md#the-apps-on-your-server). They come from the ports `APP_PORTS` and `APPS_PORT` in `/etc/conf.d/popcan`.

“Set up” does more than install. For an app Popcan checked it shows the plan at once, and after your yes it installs the app, signs you in, replaces a first password everybody knows, tries a backup and writes in the chat what came of it. That needs no agent. With a wish, or for an app nobody checked, an agent makes the plan; it is also asked when a step fails.

**The makers' own phone apps get in with a key**, when they can send a header of their own. The Immich app can. Open the app in the panel, press "Connect a device" and give the device a name. You see the header, the key and the address once: enter them in the settings of the maker's app, before you sign in there. People you invited do the same on their page, with "Connect a phone app". Each device has a key of its own, opens only this app with it, and you can end it alone. Apps and browser extensions without such a setting cannot sign in yet, neither at home nor outside; use the page of the app in a browser there. The phone in Popcan cannot reach your home network unless you allow it, so it opens the page only at an address on the internet.

**Too many wrong sign-ins stop.** Where an app asks for the password itself, a visitor has 20 wrong tries in ten minutes, then has to wait. Everybody else, and whoever is signed in already, goes on. You always get in by opening the app from the panel.

An app runs without root and reaches the internet, but nothing in your home network and nothing of Popcan. It sees its own folders, and a shared folder only when you agreed to it.

An agent can look at apps, read their logs and prepare a file. To restart or install one it asks you in the Inbox. Removing, moving, updating, bringing back and showing a password are yours alone.

## The files of an app

"File" on the page of an app opens an editor. It has the compose file, your changes to it, and files of your own beside them: settings, scripts, small pictures. Drop them there or add them with the plus. "Use it in the compose file" writes the line that gives a file to the app. The guide beside the text has examples to put in.

- Faults are shown on their lines a moment after you typed. Nothing changes in the app until you looked at what changes and agreed.
- What you did not keep yet stays while you look at other pages of the panel. It is gone when you close or reload the browser's tab.
- For an app from the shop write into "Your changes". An update brings a new compose file and leaves your changes alone.
- An app that ran with Docker on another server moves in as its whole folder: choose "Use your own file" and drop the folder, or add it with the plus. The compose file becomes the text, the files beside it come along, and lines such as `./nginx.conf` are changed to `./files/nginx.conf`. A folder the app writes to stays its own and begins empty; put its data there afterwards. The file `.env` stays out, because it often has passwords: Popcan asks for the values.
- What waits for your yes shows what it changes in the files, compared with what runs, also when an agent kept several versions since.
- A file that seems to have a password in it is named. Write `$NAME` there and name the file with `fill`, and Popcan puts the password in on the server.
- Every version is in git. "History" on the page of the app shows what each one changed and goes back to it. The data of the app stays as it is then.
- Films, music, databases and other large files do not belong into git. Put them into the folder of the app: "Files in its own folder" on its page.

## Copies

Each app has copies of its own, encrypted with the backup key and in the places of your other backups. The first one is made some minutes after the installation once the backup key is saved, then one a day, and one before every update. An app is closed for a moment while its copy is made when its data cannot be read whole otherwise. Its page, "Copies", says when the last one was made and has the plan.

**Files in shared folders are only copied when you turn that on.** A copy of an app holds what it keeps in folders of its own. What you put into a shared folder, such as all files in FileBrowser or the music and books other apps read, lies once, on that server. "Back up shared folders too" is on the page of FileBrowser, on its card after the installation and under Apps → On the server → Settings. It says first how much there is and how much room the backups have. The copies are made at the hour of your other backups, and no app closes for them, so a file that is being written just then may be incomplete in the copy. You bring a copy back beside what is there, in a folder of its own, or over it; Popcan asks which. Files that came after the copy stay either way. A copy that would fill the disk of the server is not made, and Popcan tells you.

**A backup is on its way to a place until it lies there.** The page of the backup names the place, and Places counts everything that still has to go to each.

**A folder inside the shared one is open to the same apps as the shared one**, whichever app asks for it first. Rights you changed yourself stay as you set them.

## Updates

Popcan looks for new versions once a day and says what is new. It copies the app before an update and brings that copy back when the new version does not start. For 7 days you can go back yourself.

## Remove

Putting an app away makes a last copy, puts that copy back once beside the app to see that it is whole, and only then removes the app and its folders. The copy lies in the usual places of the backups, with all earlier ones, until you delete it, or for as long as you say. Until then the app can come back with its data, its settings, its own files and its passwords. When the copy cannot be made or does not come back whole, the app stays as it was. Deleting it for good is a step of its own and takes the copies in every place and the passwords. Shared folders always stay.

An app can also be removed at once: without its data, which then stays on its server, or with its data, and then its copies go too, in every place.

Turning the part off stops all apps and keeps everything.

## When the server is lost

A new server made from your backup ([INSTALL.md](INSTALL.md#moving-here-from-another-server)) gets Popcan and the phone back. The apps come back from their copies:

1. Accept the places of the old server in Backups → Places, or there is no copy to take.
2. Apps → On the server says how many apps have no data here and has the button **Bring back all apps**. Popcan asks once whether the old server is off for good. If the list is not there, turn apps on in Settings → Advanced. The page of each app offers the same for it alone.
3. If you had other servers, answer first on the page for taking over in Settings → Servers whether you take them over or go on without them. That page has the button too.
4. Shared folders that were backed up come first, and only what is missing is put there. Without copies of them you put these files back yourself.

An app whose data is not there never starts empty by itself. One without any copy stays off, and its page says so.

Never turn the old server on again beside the new one. With other servers of yours, read [SERVERS.md](SERVERS.md#the-main-server-is-lost) first.
