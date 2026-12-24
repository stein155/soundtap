# 0142. Fourteen rules hold every screen of the web UI and the apps to one look

Status: accepted — 2026-12-21 (proposed 2026-12-11)

## Context

The web UI and the Android and iOS apps are one React Native UI ([ADR 0141](0141-one-react-native-ui.md)).
It grew screen by screen, and the screens did not agree with each other: a page title was
sometimes in the bar and sometimes a headline under it, the same kind of action was black on one
screen, outlined on the next and a link on a third, a field was white with an edge in one form
and grey in another, and a list with nothing in it said so in a small grey line on one page and
not at all on the next. Each looked fine alone; side by side, on the web and in an app, they read
as different products.

Stockholm, the design system of the stock app and of SoundTap's own installer, already had
answers for most of these. The screens were drawn again on the design canvas ("App en
web-UI") with Stockholm as the base and settled the rest.

## Decision

Every screen, on the web and in the apps, follows these rules:

1. **Page header.** Every page shows its title in the middle of the bar, with back on the left
   and close on the right. No small line above the title, and no large headline under the bar.
2. **Buttons.** A screen has one primary action, solid black (Button `stockholm`). A real second
   choice next to it is an outlined button (`ghost`). A minor side action is an underlined link
   (TextButton).
3. **Speakers sheet: actions per speaker.** The speakers sheet has no section of its own for the
   selected speaker. Each row has a ··· at its end.
4. **The ··· of a speaker** opens a small sheet under the speaker's name with its settings, its
   group and its power ("Turn off", with "Goes to standby; a preset turns it back on" under it).
   The selected speaker is marked by the bar on the left of its row, not by a tick.
5. **Icons.** Every row in a settings list has an icon.
6. **Name and value.** In a row that pairs a name with a value, the name is black and the value
   grey.
7. **Text fields** are grey and filled, with no edge at rest; focus draws the ink ring.
8. **Field labels** are small grey capitals above their field, never beside it.
9. **A form's primary button** sits in the white bar at the bottom of the page (SaveBar's frame).
10. **Explanations** stand at the top of the page, right under the header, not under a switch at
    the bottom.
11. **An empty list** says so large and in the middle: an icon on a round grey disc, a heading
    (the query that found nothing, where there was one), one sentence, and what to do about it
    when there is something to do. Where it is all the page holds, it stands in the middle of
    the page and its button in the white bar at the bottom.
12. **Loading.** A list that loads shows grey rows in the shape of the rows to come. A spinner
    is for an action under way (installing, connecting, updating).
13. **Navigation**: the menu, the pages under it and the sheets from the bottom. The menu is a
    drawer below 720 px (or below 600 px high), a rail of icons from 720 px and a sidebar beside the page from 1100 px
    ([ADR 0143](0143-desktop-app-with-tauri.md)).
14. **A wide window.** On a desktop or tablet window of the web UI, a sheet is a column of
    560 px in the middle, with the app still around it, not a phone's screen stretched to the
    app's width. Now playing keeps the app's width: it is a picture, not a list.
15. **Asking first.** An action that needs a yes asks in a dialog in the middle of the screen:
    the question, one sentence on what follows, the action and Cancel. Only an action that
    erases something has its button in red, outlined.

Alternatives that lost: leaving each screen as drawn (the drift above); a design of SoundTap's
own instead of Stockholm's (owners know Stockholm from the stock app, and the installer already
uses it); rules per platform (the point of one UI is that the web and the apps look alike).

## Consequences

- The web and the apps look and behave alike, and a new screen has an answer for each of these
  questions before it is drawn.
- The web UI's reference shots change with these rules: the visual baseline is taken again
  deliberately, as [ADR 0141](0141-one-react-native-ui.md) allows when an ADR changes the design.
- A speaker's power and settings are one tap further away in the speakers sheet, and for every
  speaker instead of only the selected one. Turning another speaker off no longer means
  selecting it first; grouping it does, because the group sheet is the selected speaker's.
- The selected speaker's source is picked in the same ··· sheet, as no other screen picks it.
- Do not bring back a button style, a field style or an empty message of a screen's own: change
  the shared component, and this ADR when the rule changes.

## Code

- `app/frontend/src/components/molecules/Sheet/Header.tsx`: the page header (rule 1).
- `app/frontend/src/components/atoms/Button/index.tsx`, `app/frontend/src/components/atoms/TextButton/index.tsx`:
  the three kinds of action (rule 2).
- `app/frontend/src/components/organisms/SpeakersSheet/`: the rows and their ··· sheet
  (`Actions.tsx`) (rules 3 and 4); `roomPowerer` in `app/frontend/src/hooks/playback/rooms.ts`.
- `app/frontend/src/components/molecules/SetItem/index.tsx`, `app/frontend/src/components/atoms/Icon/`:
  rows and their icons (rule 5).
- `app/frontend/src/components/molecules/FieldRow/index.tsx`: name and value (rule 6).
- `app/frontend/src/components/atoms/TextField/index.tsx`, `app/frontend/src/components/molecules/LabeledField/index.tsx`,
  `app/frontend/src/components/molecules/SelectField/index.tsx`: fields and their labels (rules 7 and 8).
- `app/frontend/src/components/molecules/SaveBar/Frame.tsx`: the bottom bar (rule 9).
- `app/frontend/src/components/atoms/Note/index.tsx`: the explanation at the top (rule 10).
- `app/frontend/src/components/molecules/SheetEmpty/index.tsx`: the empty list (rule 11).
- `ListLoading` in `app/frontend/src/components/molecules/SheetLoading/index.tsx`: the loading list (rule 12).
- `app/frontend/src/components/molecules/SheetModal/index.tsx`: the sheet's column on a wide
  window (rule 14).
- `app/frontend/src/ui/useNav.ts`: `navMode`, the drawer, rail and sidebar (rule 13).
