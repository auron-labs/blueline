# blueline design skill

Read references with `read_skill {path}` as the task calls for them, once per session. Inspect the existing screen before revising it. For a simple layer edit, use `execute.md`.

For new screens or substantial redesign, read `craft.md`, the relevant platform and the reference for the screen’s primary job. For the working UI of a SaaS product or internal tool, also read `saas.md`. Pull in another screen reference only when a substantial part of the work needs it. Use `direction.md` when the request asks for a new look without naming one. Follow the first-screen render review and final verification in `craft.md`.

Logos and illustrations are drawn in art files, not on screens: read `logo.md` or `illustration.md`, without the screen references above.

For a new design system, read `design-system-editing.md`, `color.md` and `typography.md`, and `layout.md` for the spacing scale.

Use `get_app_state` and `list_designs` when you need to locate the work or its selection. Read the attached system once with `get_style {name:"document", filePath}` for its actual token references, styles and components. Add new screen frames to the design for that feature. Use `create_design` when the feature needs its own file or the request asks for one.

## Design references

| Task | Read |
| --- | --- |
| New screen or substantial revision | `craft.md` |
| Design or critique the working UI of a SaaS product, admin console or internal tool | `saas.md` alongside the screen’s primary job |
| Native desktop, iOS, Android or browser UI | `platform-desktop.md`, `platform-ios.md`, `platform-android.md` or `platform-web.md` |
| MyGo controls and theme | `platform-mygo.md` |
| Dashboard, monitoring or incident console | `screen-dashboard.md` |
| Table, record list or ticket queue | `screen-table.md` |
| Object detail | `screen-detail.md` |
| Form | `screen-form.md` |
| Settings or preferences | `screen-settings.md` |
| Editor or canvas | `screen-editor.md` |
| Chat or assistant | `screen-chat.md` |
| Feed, inbox or email | `screen-feed.md` |
| Search or discovery | `screen-search.md` |
| Checkout or booking | `screen-checkout.md` |
| Onboarding, sign-in or first run | `screen-onboarding.md` |
| Document or help | `screen-document.md` |
| Other working screens | `screens.md` |
| Landing, marketing or pricing | `landing.md` |
| Domain-specific requirements for unfamiliar work | `domains.md` |
| Request for a new look that names no style | `direction.md` |
| Named visual style | `styles.md` |
| Chart or statistical display | `charts.md` |
| Logo, mark, wordmark or app icon | `logo.md` |
| Illustration, spot art or a drawn scene | `illustration.md` |
| Empty, error, loading or first-run states, or invented people and company data | `copy.md` |
| Explicit critique, audit, redesign, variants or other design pass | `passes.md` |
| Choosing a palette or colour tokens, including for a new system | `color.md` |
| Choosing text styles, including for a new system | `typography.md` |
| Choosing a spacing scale, or a layout that needs restructuring | `layout.md` |

## Tools and specialised workflows

| Task | Read |
| --- | --- |
| Read and edit layers, text, images and layout | `execute.md` |
| Create, open, rename, delete or save designs | `projects.md` |
| Read, attach or switch a system, or fix token bindings | `design-system.md` |
| Change a system or exchange tokens | `design-system-editing.md` |
| Build a system from project code | `design-system-from-code.md` |
| Components, overrides and slots | `components.md` |
| Vendored component libraries | `component-libraries.md` |
| `check_design` findings, cropping or scaling a screenshot, or review comments | `review.md` |
| Resize, scale, simplify, combine or edit layers in bulk | `restructure.md` |
| One screen that adapts to other widths with breakpoints | `responsive.md` |
| Repeating or data-driven mockups with script nodes | `scripting.md` |
| Web page or element import in the app | `browser.md` |
| Implement or verify designs in the project code | `implement.md` |
