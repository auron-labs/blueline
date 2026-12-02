# Android screens

For native Android apps. Material Design 3 is the rulebook: follow its components and bring the brand in through its theming (colour roles, type roles, shape). The commonest mistake is an iPhone app in Android's skin. A number below gives way to the attached system's token, text style or component for the same thing.

## Frame and insets

- A phone frame is 390 × 844 unless the design already uses another size.
- Content runs edge to edge behind the status bar at the top and the gesture bar at the bottom, but no control sits under either, or under a camera cutout.
- On a tablet or an unfolded device, restructure: the bottom navigation bar becomes a rail or a drawer at the side, and list and detail sit side by side.

## Navigation

- A navigation bar at the bottom holds 3 to 5 destinations on a phone.
- A top app bar names the screen. On a child screen it starts with a back arrow, which does what the system's Back gesture does.
- One floating action button for the screen's single primary action, or none. Never two, and never for a secondary task.

## Touch

Every target is at least 48 × 48 dp, with 8 dp or more between targets.

## Type

- Map text to Material's roles (display, headline, title, body, label, each in large, medium and small) rather than choosing sizes screen by screen.
- Roboto is the system face. A brand face comes in through those roles, with body, labels and controls kept legible.

## Colour

- Use Material's colour roles: primary and on-primary, surface and surface variant, secondary container, outline, error.
- Elevation is shown by tone, a lighter or tinted surface, with a shadow only where Material uses one. No arbitrary drop shadows.
- The dark theme is designed, not inverted.

## Components

- Buttons are filled, tonal, outlined or text, by emphasis. Also chips, switches, bottom sheets, Material dialogs, and the navigation bar, rail and drawer.
- Passing feedback is a snackbar, with an action when one helps. A dialog is only for a decision that must interrupt.
- Icons: the `material-symbols` set (`execute.md`), outlined (`-outline`) or rounded (`-outline-rounded`) throughout.

## The same screen on iOS

Translate; never transplant.

| iOS | Android |
| --- | --- |
| Tab bar | Navigation bar, rail or drawer |
| Back control in the navigation bar | Back arrow in the top app bar, system Back |
| Segmented control, system pickers | Chips, Material pickers |
| Action sheet | Bottom sheet or Material dialog |
| San Francisco, iOS text roles | Roboto, Material type roles |
| System colours and materials | Colour roles and tonal elevation |
