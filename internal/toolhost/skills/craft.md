# Composing a screen

Use `SKILL.md` to find the platform and the reference whose screen job best matches the task. Use domain notes when the requirements are unfamiliar. Treat design examples, counts and suggested layouts as starting points. The brief, the project and the needs of the task decide which fit.

## 1. Brief and identity

Start with the user’s scope, what the project already does and what its audience expects. Inspect neighbouring frames and, for an existing target, its structure and screenshot. Inherit the system’s tokens, type, components and visual language even when its overview is empty. Follow the project’s platform conventions and confirm the likely platform from the request, code or existing UI. When the brief leaves the identity open, use `direction.md`. For an explicitly named style, see `styles.md`.

When given an example for inspiration, identify the relationship worth carrying over. A reference may feel calm because its labels line up and only changed values take a heavier weight. Try that hierarchy with this project’s content and tokens. Leave behind choices that depend on the example’s brand, amount of content or input method. For a faithful reproduction, preserve the requested details.

## 2. Task and content

Name the person, the task and the object they came to inspect, choose or change. Make that object and its next action easy to find. A list of incidents should let an operator spot the affected service, severity and age, then get to the relevant timeline and mitigation. A storefront should let a shopper see and compare the product. A document should support reading and finding sections.

Use credible example data inside the interface, with realistic names, units, time ranges and states. Include enough variation to exercise the layout. Write headings and actions in the product’s own terms. Express the brief’s mood and pace through composition and content. Keep directions to the designer out of the interface. Omit repeated subtitles, decorative badges and analytics that have no effect on a decision.

Use supplied evidence for product claims, testimonials, customer names, certifications and performance figures. If a required real value is unavailable, identify the gap clearly. When recreating a screen from a screenshot, a captured or imported page, live app data or code fixtures, replace personal and identifying data (names, emails, phone numbers, addresses, account, host and bucket names, keys) with invented sample content of the same shape and length.

Show states that affect the task. An empty queue, filtered results with no matches and a failed load each need different information and actions. Use separate frames or variants where the request needs those distinctions. `copy.md` covers the wording of these states and of invented people and companies.

## 3. Composition

Before drawing, choose a concrete question the first render should answer. For example, “Which outage is still affecting checkout, and has the last mitigation helped?” Work out which facts need to be seen together, how the regions divide the viewport and what can recede. Size them with representative content. A pair of similar incidents will expose a weak hierarchy sooner than one dramatic outage among resolved issues.

Block out the large regions first. Put the main object where it can use its space. Group with shared edges and controlled gaps, with more separation between groups than within. Use lists or tables when rows share structure and need to be scanned or compared. Give a container an explicit edge when it is a real boundary, such as an independent item, inset control or floating layer. Keep the reading order clear at a glance. Use size, weight and position together so hierarchy still reads with muted colour.

## 4. Appropriate character

Develop a treatment that belongs to this product and fits how people use it. Keep native interaction conventions familiar. Draw character from the product itself, such as the typography and crop of a roaster’s packaging, the density of an operations timeline or an expressive treatment of a recipe’s main photograph. Use relevant assets and choose the crop for its role. If no suitable image is present, use the picture slot and `find_image` workflow in `execute.md` when imagery helps the user.

Look for treatments that compete with the object or make the design interchangeable. Dense grids, tinted icons, glow, shadows, unearned hero type and pale surfaces can all become filler. Keep a treatment that carries hierarchy, expresses the identity or helps someone act. See `review.md` for interpreting style advisories.

If a reference relies on motion, identify what it reveals or connects. Show a useful settled state in the mockup. For a requested transition, keep the same object recognisable across the relevant frames and make the result clear even without movement.

## 5. Consistent execution and rendered verification

Use semantic system bindings and shared components for repeating elements. Align siblings, set type by role, keep nested corners parallel where they meet and reserve space for text to wrap naturally. Check relevant contrast, target sizes, long content and actual font rendering. Keep typography, surface levels, spacing, state and icon treatments consistent across roles and related screens.

For substantial work, build a representative screen with enough detail to judge. Run `check_design` and inspect its `get_screenshot {filePath, nodeId}` before carrying the composition to other screens.

- **At a glance**, what actually draws the eye? If navigation or a repeated decoration wins, adjust the relative space and contrast of the regions.
- **At reading size**, use `scale:1` or a `region` crop. Answer the question from the render alone. Check the hardest comparison, line break or control group. Use `doc.bounds` in `execute` to resolve a suspected spacing or alignment error.
- **With the branding covered**, what about the content and its arrangement still fits this particular job? If the design feels interchangeable, revisit how the main object is shown. Familiar controls can stay familiar.

Fix the most consequential mismatch first and inspect the same view again. A clean checker result alone cannot establish that the screen works.

Before saving, inspect each changed screen as a whole and at readable scale. Use a crop for details when needed and view adjacent screens together to check continuity. Fix scoped correctness defects and visible quality problems. Confirm that the main object and action are clear, that content reads at its intended size and that each screen fits the same product. Use `review.md` for checker details and screenshot options.
