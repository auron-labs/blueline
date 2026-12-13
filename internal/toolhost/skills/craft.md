# Composing a screen

Work through these priorities in order when composing a new screen or substantially reworking one. Use `SKILL.md` to find the platform and the one reference whose screen job best matches the task. Use domain notes when the requirements are unfamiliar.

## 1. Brief and identity

Start with the user’s scope, what the project already does and what its audience expects. Inspect neighbouring frames and, for an existing target, its structure and screenshot. Inherit the system’s tokens, type, components and visual language even when its overview is empty. Follow the project’s platform conventions and confirm the likely platform from the request, code or existing UI. When the brief leaves the identity open, use `direction.md`. For an explicitly named style, see `styles.md`.

## 2. Task and content

Name the person, the task and the object they came to inspect, choose or change. Make that object and its next action easy to find. A list of incidents should let an operator spot the affected service, severity and age, then get to the relevant timeline and mitigation. A storefront should let a shopper see and compare the product. A document should support reading and finding sections.

Use credible example data inside the interface, with realistic names, units, time ranges and states. Include enough variation to exercise the layout. Write headings and actions in the product’s own terms. Omit repeated subtitles, decorative badges and analytics that have no effect on a decision. Use supplied evidence for product claims, testimonials, customer names, certifications and performance figures. If a required real value is unavailable, identify the gap clearly. When recreating a screen from a screenshot, a captured or imported page, live app data or code fixtures, replace personal and identifying data (names, emails, phone numbers, addresses, account, host and bucket names, keys) with invented sample content of the same shape and length.

Show states that affect the task. An empty queue, filtered results with no matches and a failed load each need different information and actions. Use separate frames or variants where the request needs those distinctions. `copy.md` covers the wording of these states and of invented people and companies.

## 3. Composition

Before drawing, decide in a few lines of internal reasoning what leads, how the regions divide the viewport, which edges align, and what density and rhythm suit the main object. Include representative content, a distinctive treatment and anything to omit. For example, the active incident can occupy two thirds of the work area beside a compact list, with a severity mark on each row and enough room in detail for the latest mitigation to stay visible. For a simple edit, inspect the target and proceed directly.

Block out the large regions first. Put the main object where it can use its space. Group with shared edges and controlled gaps, with more separation between groups than within. Use lists or tables when rows share structure and need to be scanned or compared. Give a container an explicit edge when it is a real boundary, such as an independent item, inset control or floating layer. Keep the reading order clear at a glance. Use size, weight and position together so hierarchy still reads with muted colour.

## 4. Appropriate character

Develop a treatment that belongs to this product and fits how people use it. Keep native interaction conventions familiar. Draw character from the product itself, such as the typography and crop of a roaster’s packaging, the density of an operations timeline or an expressive treatment of a recipe’s main photograph. Use relevant assets and choose the crop for its role. If no suitable image is present, use the picture slot and `find_image` workflow in `execute.md` when imagery helps the user.

Look for treatments that compete with the object or make the design interchangeable. Dense grids, tinted icons, glow, shadows, unearned hero type and pale surfaces can all become filler. Keep a treatment that carries hierarchy, expresses the identity or helps someone act. See `review.md` for interpreting style advisories.

## 5. Consistent execution and rendered verification

Use semantic system bindings and shared components for repeating elements. Align siblings, set type by role, keep nested corners parallel where they meet and reserve space for text to wrap naturally. Check relevant contrast, target sizes, long content and actual font rendering. Keep typography, surface levels, spacing, state and icon treatments consistent across roles and related screens.

For substantial work, build a representative screen with enough detail to judge. Run `check_design` and inspect its `get_screenshot {filePath, nodeId}` before carrying the composition to other screens. Fix the proportions, grouping or character where needed, then continue through the request.

Before saving, inspect each changed screen as a whole and at readable scale. Use a crop for details when needed and view adjacent screens together to check continuity. Fix scoped correctness defects and visible quality problems. Confirm that the main object and action are clear, that content reads at its intended size and that each screen fits the same product. Use `review.md` for checker details and screenshot options.
