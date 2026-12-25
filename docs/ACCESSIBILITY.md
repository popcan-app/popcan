# Accessibility statement

Popcan is meant to be usable with a keyboard alone, a screen reader, switches or eye tracking, voice control and larger text. It has not yet been tested with people who use these every day, and it makes no claim of conformance with WCAG or any other standard. This page lists what we know does not work. The same list is at the end of Settings → Accessibility.

## What there is

- Every page can be used with a keyboard; the phone's screen takes the keyboard only after Enter and gives it back on Tab or the release key (DECISIONS 185).
- With Accessibility mode on, a phone's screen can be shown as text: the elements of the phone's screen with their roles, names and states, which a screen reader reads and a keyboard, switch or voice control acts on (DECISIONS 186).
- Notifications as a list with their actions and replies, phone buttons as buttons, and shortcuts that can be changed.
- Density, contrast and reduced motion, messages that never hide by themselves, and more time for pending approvals.
- Voice requests the commands do not cover, assist for goals of several steps, and approvals confirmed by saying the two digits on their card (DECISIONS 188).
- Names guessed for unnamed buttons, screens without elements recognised from a picture, your own fixes of an app, a Reader for web pages and "fill code" (DECISIONS 189).
- Captions of what the phone plays and of the other side of a call, visual alerts for calls, alarms and important notifications, and typed text said aloud into the phone's microphone or a call (DECISIONS 190).
- Ask for help: a one-time link that lets a person you trust see the phone's screen, or use it, for one step (DECISIONS 191).

How to use all of this is in [ACCESSIBILITY-GUIDE.md](ACCESSIBILITY-GUIDE.md).

## Known limits

- Phones on images older than the screen reader bridge show a poorer text view: no announcements, no focus, no live regions, and an element that moved is refused instead of acted on.
- Apps that draw their own screens (games, maps, canvas and some cross-platform apps) expose little or nothing to the text view.
- Some apps refuse to work while accessibility is on. **Do not read this app** on an app's page stops reading while it is open. Popcan never tells an app anything false about accessibility; what apps can notice in each position of **Reading the screen** is in the [guide](ACCESSIBILITY-GUIDE.md#who-reads-the-phones-screen) (DECISIONS 298).
- Pinch, gestures on a chosen element and drawing are not available without the picture.
- Voice commands are matched in English only, and naming what to tap, or showing numbers over it, needs Accessibility mode; the grid works without it. Commands have not been tried with speakers of other accents, and the local speech models have not been measured on slow machines (DECISIONS 187).
- Guessed names and recognised screens come from a vision model and can be wrong; they are marked as guessed or as from the image. Recognised elements are tapped at the centre of their box, which can miss. A protected screen (banking, passwords) cannot be read at all; a helper with a link sees it black too, so the physical phone is the only way there.
- Assist decides by words which steps are risky and asks before those; a button with an unusual name can slip through, and anything it does is in the chat.
- Captions come from a speech model and can be wrong; they cover speech, not music or other sounds, run a little behind, and only one tab can show them at a time. The app named beside a caption is the one on the screen, not always the one playing. Call captions cover the other side only and are not kept.
- Visual alerts need a phone image that reports a notification's importance; older ones alert only for calls and alarms. An alert reaches the panel within the five seconds it asks for the shell's status.
- Typed text said aloud needs a speech model that answers with WAV.
- Turning reduced motion off in the panel does not bring back the CSS animations the system's own setting stops.
- Voice needs the panel on HTTPS or on localhost; over plain HTTP the browser gives no microphone, and the panel says so.
- The default shortcuts use Alt+Shift, which some browsers and ChromeOS use too; they can be changed.
- Pages with a list beside its content show one column at a time on a narrow screen (320 px) or at 400% zoom. This has been checked by tests of their markup, not on a real small screen. The week and the month of the Calendar keep seven columns there, so the names of events are cut; the list beside them shows more of each.
- The screen reader view has been checked by its tests, not with real assistive technology on a real phone.

## Telling us

Open an issue at https://github.com/popcan-app/popcan/issues and say what you use (browser, screen reader or other tool, and their versions) and what went wrong.
