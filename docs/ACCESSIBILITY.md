# Accessibility statement

Popcan is meant to be usable with a keyboard alone, a screen reader, switches or eye tracking, voice control and larger text. It has not yet been tested with people who use these every day, and it makes no claim of conformance with WCAG or any other standard. This page lists what we know does not work. The same list is at the end of Settings → Accessibility.

## What there is

- Every page can be used with a keyboard; the phone's screen takes the keyboard only after Enter and gives it back on Tab or the release key (DECISIONS 185).
- With Accessibility mode on, a phone's screen can be shown as text: the elements of the phone's screen with their roles, names and states, which a screen reader reads and a keyboard, switch or voice control acts on (DECISIONS 186).
- Notifications as a list with their actions and replies, phone buttons as buttons, and shortcuts that can be changed.
- Density, contrast and reduced motion, messages that never hide by themselves, and more time for pending approvals.
- Voice requests the commands do not cover, assist for goals of several steps, and approvals confirmed by saying the two digits on their card (DECISIONS 188).
- Names guessed for unnamed buttons, screens without elements recognised from a picture, your own fixes of an app, a Reader for web pages and "fill code" (DECISIONS 189).

## Known limits

- Phones on images older than the screen reader bridge show a poorer text view: no announcements, no focus, no live regions, and an element that moved is refused instead of acted on.
- Apps that draw their own screens (games, maps, canvas and some cross-platform apps) expose little or nothing to the text view.
- Some apps refuse to work while accessibility is on. They can be listed in Settings → Accessibility, which pauses the text view for them; Popcan never hides that accessibility is on.
- Pinch, gestures on a chosen element and drawing are not available without the picture.
- Voice commands are matched in English only, and naming what to tap, or showing numbers over it, needs Accessibility mode; the grid works without it. Commands have not been tried with speakers of other accents, and the local speech models have not been measured on slow machines (DECISIONS 187).
- Guessed names and recognised screens come from a vision model and can be wrong; they are marked as guessed or as from the image. Recognised elements are tapped at the centre of their box, which can miss. A protected screen (banking, passwords) cannot be read at all, and there is no way yet to ask a sighted helper for one step.
- Assist decides by words which steps are risky and asks before those; a button with an unusual name can slip through, and anything it does is in the chat.
- Captions of the phone's sound are not there yet.
- The kit's animations follow the system's reduced motion setting; the panel's setting stops only the panel's own.
- The default shortcuts use Alt+Shift, which some browsers and ChromeOS use too; they can be changed.
- The screen reader view has been checked by its tests, not with real assistive technology on a real phone.

## Telling us

Open an issue at https://github.com/popcan-app/popcan/issues and say what you use (browser, screen reader or other tool, and their versions) and what went wrong.
