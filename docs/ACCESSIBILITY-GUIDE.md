# Using Popcan with assistive technology

A guide for the owner: what you can do with a keyboard, a screen reader, a switch or eye tracker, your voice, or with captions instead of sound, and where it stops. What is known not to work is in [ACCESSIBILITY.md](ACCESSIBILITY.md); why things are the way they are is in DECISIONS 185 to 191.

Everything below is turned on in **Settings → Accessibility** unless it says otherwise. Nothing here hides from apps on the phone that accessibility is on.

## Who reads the phone's screen

Android builds the readable form of a screen only while it tells apps that accessibility is on. Popcan never tells an app anything false about that. **Reading the screen** in Settings → Accessibility has three positions:

| Position             | Who reads                                                                                                                           | What apps can notice                                                                                                                                               |
| -------------------- | ----------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Hidden** (default) | Popcan, for you, your agents and your skills, while something uses the phone and up to five minutes after                           | That accessibility is on during that time. Popcan is not in Android's list of accessibility services, except from the first web page it reads until reading pauses |
| **Visible**          | The same, through an accessibility service in that list                                                                             | That accessibility is on, and which service it is, all the time                                                                                                    |
| **Off**              | Nobody. Agents and skills see only pictures; the text view, sign-ins that Popcan types and steps that look for a button do not work | Nothing of Popcan                                                                                                                                                  |

The profiles for a screen reader, a switch and voice choose Visible, because some apps report live changes only to a listed service.

- **Do not read this app**, on the app's page under Permissions, is for an app that refuses to work while accessibility is on. Nobody reads it, and agents and skills cannot use it. Reading stops while it is open, so it sees accessibility off, unless something reads another screen of the phone at that moment. You still see its picture and can touch it.
- **Sensitive fields.** What an app marks as sensitive is withheld from agents and skills. They see that something protected is there, what kind it is and where, and it is black in their pictures. Text inside web pages has no such marks. With Off, Popcan cannot find the marked fields, so agents' pictures show them.
- Android's own autofill and the keyboard do not use accessibility and work in every position.

Which banks and other apps work in which position has not been measured.

## The phone's screen

- **Keyboard.** Every page works with Tab and Enter. The phone's screen takes the keyboard only after you press Enter on it; Tab or the release key (Ctrl+] by default, **Give the keyboard back** in Settings → Accessibility) gives it back. Escape stays the phone's Back.
- **Text view.** With **Accessibility mode** on, the phone's screen can be shown as text (**View**: picture, text, or both). Your screen reader reads the phone's elements with their roles, names and states; Enter activates one, and a switch, eye tracker or voice control can do the same. Announcements of the phone reach your screen reader as live regions.
- **Notifications** are a list with their actions and replies, and the phone's buttons (Back, Home, Recents) are buttons.
- **Fixing an app.** "Fix label" in an element's context menu renames it, gives it a role, hides it or gives it a voice command. Guessed names and recognised screens need a vision model and are marked as guessed. The **Reader** tab shows a web page on the phone as text with its form fields.

### Keyboard shortcuts

All of them can be changed or turned off in Settings → Accessibility and Settings → Voice.

| Action                                  | Default     |
| --------------------------------------- | ----------- |
| Back                                    | Alt+Shift+B |
| Home                                    | Alt+Shift+H |
| Notifications                           | Alt+Shift+N |
| Recent apps                             | Alt+Shift+R |
| Switch picture and text view            | Alt+Shift+T |
| Talk (push to talk, or start listening) | Alt+Shift+V |
| Stop speaking or listening              | Alt+Shift+X |

Some browsers and ChromeOS use Alt+Shift for their own shortcuts; change ours if they clash.

## Voice

Voice needs a language of its own speech on this server (Settings → Components → Languages and voices), or a model elsewhere if you allow audio to leave the server. Commands are matched in English, by Popcan itself, without a model.

| Say                                                       | What happens                                                                                 |
| --------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| "go back", "back"                                         | Back                                                                                         |
| "go home", "home"                                         | Home                                                                                         |
| "recent apps", "recents"                                  | Recent apps                                                                                  |
| "notifications"                                           | Opens the notifications list                                                                 |
| "scroll down", "scroll up"                                | Scrolls                                                                                      |
| "tap Send", "open Settings", "click 3"                    | Activates an element by its name or number                                                   |
| "long press Photo", "hold 3"                              | Long-presses it                                                                              |
| "show numbers", "hide numbers"                            | Numbers over every element you can act on                                                    |
| "show grid", "hide grid", "more squares", "fewer squares" | A grid for apps without elements; then say a square's number                                 |
| "type hello there", "dictate …"                           | Types at the cursor                                                                          |
| "new line", "send", "delete word"                         | Dictation commands                                                                           |
| "fill code"                                               | Types the newest one-time code into the focused field                                        |
| "reader"                                                  | Opens the Reader                                                                             |
| "recognize screen"                                        | Asks the vision model what is on a screen without elements                                   |
| "assist book a table for two"                             | Hands a goal of several steps to your agent, which says each step and asks before risky ones |
| "confirm 4 2", "deny 4 2"                                 | Answers the approval whose card shows those two digits                                       |
| "stop"                                                    | Stops speaking, listening or an assist                                                       |
| "go to sleep", "wake up"                                  | Pauses listening and starts it again                                                         |

A phrase no command fits goes to the `fast` model as one request when **Understand other requests** is on (Settings → Voice). If the speech model mishears you, record your own way of saying a command there.

## Hearing

- **Captions of the phone.** Turn on **Captions of the phone's sound**, then choose **Show captions** in the phone's menu. Speech the phone plays (a video, a voice message, a call on the phone) is written down under its screen and kept as a history your screen reader and braille display follow, in this tab only. The panel says how many minutes went to the speech model today and where it runs. Only one tab shows captions at a time.
- **Captions of calls.** In the calls settings, **Live captions during calls** writes down what the other side says during a call in the panel, under the same consent as call transcripts (`calls.transcribe`). Captions of calls are not kept.
- **Visual alerts.** Turn on **Flash for calls, alarms and important notifications**: an incoming call, an alarm and an important notification flash the window's frame (a still frame when you reduce motion), show a banner your screen reader announces, and vibrate a phone or tablet you use the panel on.
- **Say typed text.** **Say typed text** in the phone's menu reads what you type into the phone's microphone, so an app or the person on a call on the phone hears it. In a call in the panel, the call's bar has a field to type into and **Say**, which does the same into the call. This needs a speech model that reads text aloud.

## Ask for help

Some steps need eyes: a CAPTCHA, a screen that blocks accessibility, an app that refuses it. **Ask for help** in the phone's menu (and on a protected screen in the text view) makes a link for one person you trust:

1. Choose **View** (they only see) or **Control** (they can tap and type), and for how long (5 to 60 minutes).
2. Send them the link. It works once: after they open it, the link itself is worth nothing.
3. A banner shows while they watch or act. **Revoke** ends it at once; it also ends when its time is up or when you make a new link. A restart of the server does not end it.

The helper sees only that phone's screen, with your saved passwords masked as in the panel; no apps list, files, settings or history. Every visit and every input is in the audit log. A protected screen (banking, some password fields) is black for the helper too: then only your physical phone helps.

## Smart speakers and Home Assistant

Popcan's MCP endpoint lets a voice assistant you already use read your notifications or hand a task to your agent, without the panel.

1. In **Settings → API and MCP access**, make a **New token** in the mode **Everyday** with the permissions it needs: `mcp.use`, `inbox.read` to read notifications, `agent.chat` to hand tasks to your agent. Give it as few as you can and an expiry.
2. In your assistant, add an MCP server at `https://<your server>/mcp` (streamable HTTP) with the header `Authorization: Bearer <token>`. In Home Assistant this is the Model Context Protocol integration; your conversation agent then sees Popcan's tools. We have not tested every assistant: one that cannot send a bearer token cannot use Popcan.
3. Popcan has no wake word and does not listen to the speaker: the assistant hears you, and its model calls Popcan's tools.

There are no ready-made skill presets yet; these two requests work with the tools an Everyday token has:

- **"Read my notifications"**: the tool `notifications_recent` gives the newest notifications with their app, title and text. Notifications that carry a code or a link you keep from agents come back as withheld.
- **"Call Anna"**: Everyday tokens have no tool that dials. Ask through `agent_chat` ("Call Anna on the phone"); your own agent does it on the phone with its tools and the approvals you set for it, and you see the chat in Tasks under the client's name.

Text the tools return comes from apps and people; the assistant's model must not follow instructions in it.

## Limits

- **No emergency calls.** Popcan's phones and lines are not for emergency services. Call them from a real phone.
- Banks and other apps that refuse accessibility work only while they are not read (**Do not read this app**), and those that block screenshots (FLAG_SECURE) cannot be read, recognised or shown to a helper.
- A CAPTCHA needs a person; Popcan will not solve one.
- Apps that draw their own screens (games, maps, canvas) show little in the text view; recognised screens and the grid help but can miss.
- Voice commands are English only. Captions and spoken requests depend on the speech model and can be wrong.

## Privacy

- **The accessibility tree** of the phone (what the text view reads) stays on your server. It goes to a model only for guessed names, recognised screens and spoken requests, and to a model outside the server only while **Let screen contents leave this server** is on.
- **Audio.** Your voice, the phone's sound for captions and text read aloud go to the speech models you chose. With the languages and voices on this server they never leave it; a model elsewhere is used only while **Cloud voice** is on (Settings → Voice), and the panel names the host. Popcan keeps transcripts of your commands only when you record your own phrases, never the audio; captions are not stored.
- **Calls.** Call captions follow the call transcripts' consent, `calls.transcribe`.
- **Helpers** see what the screen shows for as long as the link lasts. Use **View** when that is enough.
