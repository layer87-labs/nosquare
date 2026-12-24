# How Nosquare looks and speaks

For everybody who changes something people see: web pages, viewer, printed sheets, messages of the command line.

**Simplicity first.** Somebody stands in a half-finished room with dusty hands and wants to know where the cable runs. Whatever does not help them is in the way. When two solutions work, take the one with less on the screen. When a function makes every page a little harder, it has to be worth that for most people, or we leave it out.

## The rules

1. **One main action per screen.** One dark button. Everything else is a plain button, a link, or behind "More".
2. **Everyday words.** Words of the building trade where people use them, no words of our data model.
3. **A sensible default instead of a setting.** Ask only for what we cannot know. A setting is a decision we did not make.
4. **Show what is unknown.** Never fill a gap with a guess. "Nobody measured where" is a good answer.
5. **Calm.** A house is never finished, so open points are normal: a line of text, not a warning. Yellow means "look at this", red means "this did not work" or "this cannot be undone". Nothing blinks, nothing pops up by itself.
6. **Say what happened and what to do next,** in that order, without blame.
7. **It works everywhere:** at 390 px with a thumb, with the keyboard alone, in light and dark, in German and English. Forms work without JavaScript; the one for distribution boards is the exception, and says so.

| Yes | No |
|---|---|
| "This is larger than 50 MB" | "Error 413: payload limit exceeded" |
| "Depth not known" | "Depth: 60 cm", because that is usual |
| "Points not determined yet: 4" below the name | a yellow box with an exclamation mark on every visit |
| one button that says what it does | "Submit", with "Cancel" and "Reset" beside it |
| the latest few and "Show 12 older" | a table with filters, columns to choose and pages |

## What is there already

Use what exists before you make something new. The styles are in [app.css](../internal/server/web/assets/app.css) (pages) and [styles.css](../viewer/src/styles.css) (viewer); they use the same names where both need them. No CSS framework, no web fonts, no icons from a library, nothing loaded from another host.

**Colours** have names, and only the names are used. Each has a value for light and one for dark. These are the ones of the pages:

| Name | Light | Dark | For |
|---|---|---|---|
| `--fg`, `--muted` | `#18181b`, `#6b6b75` | `#f4f4f5`, `#a1a1aa` | text, less important text |
| `--card`, `--bg`, `--bg-end` | `#fff`, `#f7f7f8`, `#ececef` | `#18181b`, `#1d1d21`, `#111113` | cards, page |
| `--border`, `--border-strong` | `#e4e4e7`, `#b4b4bd` | `#2e2e33`, `#52525b` | lines, frames of fields |
| `--active`, `--on-active` | `#18181b`, `#fafafa` | `#f4f4f5`, `#18181b` | the main button, what is chosen |
| `--accent`, `--ring` | `#2563eb`, `#2563eb` | `#60a5fa`, `#60a5fa` | links, focus |
| `--warn`, `--bad`, `--good` | `#92400e`, `#b91c1c`, `#166534` | `#fcd34d`, `#fca5a5`, `#86efac` | text of notices, and nothing else |
| `--warn-bg`, `--bad-bg`, `--good-bg` | `#fef3c7`, `#fee2e2`, `#dcfce7` | `#42300a`, `#450a0a`, `#052e16` | the ground behind it |

Strong colours belong to the house: water, power, heating. The page around it stays grey. A colour never says something alone; there is always a word or a shape too.

**Type:** the font of the system. Pages: text 15 px, `h1` 22 px, `h2` 16 px, small 13 px; weights 400, 500 and 600. Fields are 16 px, otherwise phones zoom in.

**Space:** 16 px between cards, 14 px inside a card, 8 px between buttons. Cards have 22 px of padding (16 px on a phone) and round corners of 12 px, buttons and fields 8 px. Pages are at most 1240 px wide, forms 400 to 860 px. The planning page goes up to 1888 px, so that the plan has room, and the 3D view fills the window.

| Part | Class | Notes |
|---|---|---|
| Card | `card` | one topic each |
| Button | `btn`, `btn primary`, `btn small` | 38 px high, 44 px on a phone or touch screen; its text says what happens: "Withdraw", not "OK" |
| Notice | `notice`, `notice bad`, `notice good` | one or two sentences, at the place it is about |
| List | `rows` | name first, details `muted` below, actions at the end |
| Label | `badge` | one word |
| More actions | `menu` (a `details` element) | works without JavaScript |
| Empty page | `card empty` | what will be here, and the one step that leads there |

Ask only when something is lost or somebody else is affected. Ask once, name what happens, and give the button the class `danger`. Everything else is done right away.

## Texts

- Short sentences. The reader is "you", in German "du".
- Buttons are verbs. No exclamation marks, no emoji, no "please" in every line, no "successfully".
- Numbers with units, metres or centimetres as chosen, and the margin of error where there is one.
- An error gives its reason, the way out, and a short code (`E_…`) that can be searched for.
- German texts are written, not translated word by word. If you do not speak German, say so in the pull request, and somebody helps.

## Before a pull request

- [ ] One main action, and I can say in a sentence what the screen is for
- [ ] I took something away, or can say why everything on it is needed
- [ ] Looked at in light and dark, at 390 px and at 1280 px, with a long name and with nothing in it
- [ ] Everything can be reached and seen with the Tab key
- [ ] Unknown values are shown as unknown
- [ ] English and German texts
- [ ] Screenshots, before and after, one of them of a phone, made with an invented building
