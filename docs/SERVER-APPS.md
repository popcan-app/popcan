# Apps on the server

**This part is new, and off at first.** You turn it on in Settings → Advanced, "Apps on the server". It was tried with real apps, but not for months. Keep a second copy of what you cannot lose.

These are programs that run on your server beside the phone and open in the browser: notes, photos, files, news. They are made by others. Popcan tests those marked "Checked by Popcan"; any other one you bring as a compose file.

## Install and open

Apps → On the server has the list. Popcan shows before an installation what an app takes and what it may do, and asks. The page of the app then has its address, the QR code for the phone and the name and password of the first sign-in.

How the addresses work at home, outside and with a domain is in [ACCESS.md](ACCESS.md#the-apps-on-your-server). They come from the ports `APP_PORTS` and `APPS_PORT` in `/etc/conf.d/popcan`.

An app runs without root and reaches the internet, but nothing in your home network and nothing of Popcan. It sees its own folders, and a shared folder only when you agreed to it.

An agent can look at apps, read their logs and prepare a file. To restart or install one it asks you in the Inbox. Removing, moving, updating, bringing back and showing a password are yours alone.

## Copies

Each app has copies of its own, encrypted with the backup key and in the places of your other backups. The first one is made some minutes after the installation once the backup key is saved, then one a day, and one before every update. An app is closed for a moment while its copy is made when its data cannot be read whole otherwise. Its page, "Copies", says when the last one was made and has the plan.

**Files in shared folders are in no copy.** A copy holds what an app keeps in folders of its own. What you put into a shared folder, such as all files in FileBrowser or the music and books other apps read, lies once, on that server. Keep a second copy of these files yourself.

## Updates

Popcan looks for new versions once a day and says what is new. It copies the app before an update and brings that copy back when the new version does not start. For 7 days you can go back yourself.

## Remove

Removing an app keeps its data unless you choose otherwise. With its data its copies go too, in every place. Shared folders always stay.

Turning the part off stops all apps and keeps everything.

## When the server is lost

A new server made from your backup ([INSTALL.md](INSTALL.md#moving-here-from-another-server)) gets Popcan and the phone back. The apps come back from their copies:

1. Accept the places of the old server in Backups → Places, or there is no copy to take.
2. With "Servers" turned on, the page for taking over in Settings → Servers has the button **Bring back all apps**. It turns apps on and brings back every app that has a copy, one after another, and a message says at the end which came. If you had other servers, answer first whether you take them over or go on without them.
3. Without that page, turn apps on in Settings → Advanced. The page of each app offers **Bring back** with its newest copy.
4. Put the files of the shared folders back yourself.

An app whose data is not there never starts empty by itself. One without any copy stays off, and its page says so.

Never turn the old server on again beside the new one. With other servers of yours, read [SERVERS.md](SERVERS.md#the-main-server-is-lost) first.
