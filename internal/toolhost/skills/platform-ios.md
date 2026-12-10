# iOS and iPadOS screens

For native iPhone and iPad apps. The test: would someone fluent in iPhone trust this screen, or see a website in a phone frame? Structure, navigation and controls are the platform's; the brand shows in tint, type and content. A number below gives way to the attached system's token, text style or component for the same thing.

## Frame and safe areas

- A phone frame is 390 × 844 unless the design already uses another size.
- Keep controls out of the top band (status bar, Dynamic Island) and the bottom strip (home indicator). Backgrounds run to the edges; content does not.
- On iPad, restructure instead of stretching: the tab bar may become a sidebar, list and detail sit side by side, and a popover replaces what a phone shows as a sheet.

## Navigation

- A tab bar holds 2 to 5 top-level sections. Each tab is a place, never an action.
- Hierarchy is a navigation bar: a back control at the leading edge, and the title. Top-level screens take a large title; screens deeper in take a small one inside the bar.
- A self-contained task (compose, edit, pick) is a sheet that rises over the screen, with Cancel and the confirming action in its bar. A full-screen cover is for immersion only.
- No hamburger menu, no web-style row of links, no breadcrumbs, no centred dialog where a sheet belongs, no navigation invented for the app.
- The tab bar follows the kind of screen: feeds, profiles and top-level screens keep it; onboarding, a task in a sheet and checkout drop it.
- One screen, one job. The primary action is reachable by a thumb, and a destructive or paid action is never beside a common tap target. The first screen's primary action is visible without scrolling.
- Across a flow, hold the navigation model, type, colour, radius and icon style fixed, and let each screen's composition differ: what leads, how dense it is, where the action sits. State carries forward from one screen to the next.
- The status bar reads 9:41, at full strength, and the home indicator is present.

## Touch

- Every tappable control is at least 44 × 44 pt, with room between neighbours. The visible mark may be smaller than its target.
- Nothing depends on hover.

## Type

- Body, labels and controls stay in one UI family (San Francisco on the device). A brand face is for display moments only.
- Body is 17 pt and nothing goes below 11 pt.
- Map text to the platform's roles (large title, title, headline, body, callout, subheadline, footnote, caption) rather than choosing sizes screen by screen.

## Colour

- One tint colour marks what is interactive.
- Light and Dark are both first-class. Use role colours (label, secondary label, background, separator), not fixed greys.
- Bars and sheets may use the system's translucent material. Do not hand-build glass anywhere else.

## Controls

- Draw the platform's controls as they look on iOS: switch, segmented control, stepper, pickers, action sheet, alert, context menu, swipe actions on rows.
- Settings-shaped content is a grouped, inset list, not a stack of cards.
- Icons come from one set at one weight. SF Symbols is not available, so pick the closest Iconify set in `execute.md`, such as `ph`, and stay with it.

## The same screen on Android

Rebuild it in Android's vocabulary (`platform-android.md` has the pairs). Only palette, type accent and content carry over.
