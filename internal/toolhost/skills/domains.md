# Kinds of product

Read the entry for the product's field when you are composing its first screens or choosing its direction. Each entry says what the product's screens have to hold and where products of this kind go generic. None of them names a palette, a typeface or a style: those come from `direction.md`, from this product's own world, and a field's usual look is listed here so that you can refuse it.

A product in two fields takes both entries. A field that is not here: write the same five lines for it yourself before building.

Each entry gives:

- **Objects:** the things the screens are built around. Draw these, with real content, before any generic module.
- **Must show:** what a user of this kind of product looks for and distrusts when missing.
- **The usual look:** what the category ships. Not the direction.
- **Traps:** where these screens go wrong.
- **Sources:** places in the subject's world to look for a direction. Starting points for the list in `direction.md`, to be extended, never a shortlist to pick the first from.

## Money: banking, payments, budgeting, invoicing, investing

- **Objects:** the balance, the transaction, the statement, the invoice, the transfer, the holding.
- **Must show:** amounts with currency and sign, right-aligned in tabular figures and never wrapped; dates; the counterparty; pending against settled; fees before the commitment, not after; a reference for anything that moved money.
- **The usual look:** navy with a serif, or white with green and a rising line chart; crypto in black with neon.
- **Traps:** charts with no data behind them; a balance as a monument with nothing to do next; green and red used for decoration rather than gain and loss, or as the only signal; a destructive or irreversible action drawn like a safe one.
- **Sources:** banknotes and their engraving, ledgers, receipts, cheques, ticker boards, bank signage, passbooks, cash drawers, market trading floors.

## Commerce: shops, marketplaces, food ordering

- **Objects:** the product, the listing, the basket, the order, the delivery.
- **Must show:** the thing itself, large; price with currency and what it includes; availability; options as real choices; delivery time and cost before checkout; the order's state after it.
- **The usual look:** white, a grid of identical tiles, an orange or black buy button; food in warm orange.
- **Traps:** a product shown mid-size in a grey rounded panel; star ratings and review counts nobody supplied; badges on every tile; filters as an afterthought; a basket that loses the total.
- **Sources:** the product's own packaging and labels, price tags, market stalls, shop signage, catalogues, shipping labels, receipts, the shelf it is sold from.

## Work tools: project, CRM, support, HR, admin

- **Objects:** the record (task, deal, ticket, person), the queue, the board, the timeline.
- **Must show:** who owns it, its state, what is due, what changed and when; bulk actions; filters in force; the count.
- **The usual look:** white with grey-bordered cards, one blue accent, a sidebar of twelve icons.
- **Traps:** a dashboard of counts in front of the queue the user actually works; every record as a card; status as coloured dots without words; avatars and names from the default cast (`copy.md`).
- **Sources:** the trade the tool serves rather than software: job tickets, filing systems, wall planners, dispatch boards, time cards, forms in triplicate, the office or workshop it lives in.

## Developer and infrastructure tools

- **Objects:** the diff, the log, the trace, the pipeline run, the request, the schema, the deployment.
- **Must show:** real code or output, correctly set in mono; identifiers that can be copied; times and durations; where a failure happened; the environment and version.
- **The usual look:** near-black with terminal green or a purple gradient, mono everywhere, a fake terminal in the hero.
- **Traps:** mono for headings and prose; a terminal drawn as decoration; glow; dashboards of gauges where a list of failing things would do; syntax colours used as the brand.
- **Sources:** technical manuals, datasheets, schematics, patch panels, test equipment labels, rack hardware, standards documents, punch cards, the printed matter of the field the tool is for.

## Data and analytics

- **Objects:** the question, the chart that answers it, the table behind it, the segment, the report.
- **Must show:** the period and filters; units and axes; the source and how fresh it is; the number behind any mark; what is compared with what.
- **The usual look:** a dark dashboard, a row of four KPI cards with sparklines, a donut.
- **Traps:** decorative charts; rainbow series; dual axes; a wall of equal tiles with no leading question; deltas without a baseline.
- **Sources:** scientific plates, atlases, statistical yearbooks, weather maps, timetables, instrument dials, survey charts. Rules for the charts themselves: `charts.md`.

## Health, fitness and care

- **Objects:** the reading, the plan, the session, the appointment, the medication, the record.
- **Must show:** values with units and the normal range; time and dose; who said so; what to do next; privacy where it matters. Large, legible text and targets for anyone unwell or mid-exercise.
- **The usual look:** white and calm blue or teal, soft pastel cards, progress rings.
- **Traps:** rings and streaks for things nobody measured; pastel fields with low-contrast text; cheerfulness about results that may be bad news; colour as the only signal for a reading out of range.
- **Sources:** prescription labels, hospital wayfinding, anatomical plates, sports kit and track markings, gym equipment, first-aid supplies, medical charts, pharmacy signage.

## Learning: courses, language, kids, training

- **Objects:** the lesson, the exercise, the course map, the result.
- **Must show:** where the learner is and what is next; the exercise itself, full size; feedback that says what was wrong; time needed.
- **The usual look:** bright primary colours with a mascot and rounded everything, or cream with a serif for anything adult.
- **Traps:** gamification the brief did not ask for; a mascot assembled from shapes; progress with no content; onboarding carousels.
- **Sources:** exercise books, textbooks and their diagrams, flash cards, blackboards and marker boards, school signage, lab equipment, maps and globes, exam papers, library labels.

## Reading and media: news, blogs, podcasts, video, music

- **Objects:** the article, the episode, the track, the collection, the player.
- **Must show:** the title, who made it, how long, when; the player's state; what is next. The artwork or the text is the content, and the chrome recedes around it.
- **The usual look:** black with a vivid accent for music and video; cream and a serif for reading.
- **Traps:** coloured chrome fighting the artwork; a grid of grey tiles where covers should be; waveforms and equalisers with no audio behind them; reading columns too wide.
- **Sources:** record sleeves and labels, concert posters, cassette inlays, newspaper and magazine design from a specific title and decade, cinema listings, radio dials, programme notes.

## Social, community and messaging

- **Objects:** the post, the thread, the profile, the conversation, the group.
- **Must show:** who, what, when; the reply box; unread state; how to create, clearly apart from how to browse.
- **The usual look:** white with a blue or gradient accent, circular avatars everywhere, a heart.
- **Traps:** invented people and counts; avatars as coloured circles with initials for everyone; reactions as decoration; the feed and the composer given equal weight.
- **Sources:** the community's own artefacts: zines, noticeboards, club flyers, badges and patches, team kits, fan mail, postcards, the places it meets.

## Travel, booking and places: hotels, restaurants, events, venues

- **Objects:** the place, the room or table or seat, the date, the booking, the ticket.
- **Must show:** the picker (party, date, time) as the primary control, not a link to it; price for the actual dates; address and hours; what is included; the confirmation with its reference.
- **The usual look:** a full-bleed photograph with white text, or cream with a serif for restaurants.
- **Traps:** a hero with no way to book; empty image tiles where the place should be; the email sign-up as the ending when the job is a booking; calendars without unavailable days.
- **Sources:** tickets and boarding passes, luggage tags, menus from this kind of venue, hotel key cards, transit maps and signage, departure boards, the building's own materials and lettering.

## Home, devices and the physical world: smart home, IoT, logistics, field work, maps

- **Objects:** the device, the room, the vehicle, the route, the shipment, the site, the map.
- **Must show:** the thing's current state and when it was last heard from; where it is; what can be done to it now; alerts in order of urgency.
- **The usual look:** dark with glowing toggles and gradient cards for the home; a generic map with blue pins for logistics.
- **Traps:** status in equal cards with nothing ranked; glass panels over a map; toggles that do not say what they control; live-looking readouts that are not live.
- **Sources:** control panels and their labelling, switch plates, appliance badges, shipping containers and their markings, road and warehouse signage, survey maps, hazard labels, work clothing.

## AI products

- **Objects:** the prompt, the answer, the source, the run, the document being worked on.
- **Must show:** what was asked and what came back, as real content; sources near the claims; what the system is doing while it works; what it cannot do; the way to correct it.
- **The usual look:** purple or a purple-to-blue gradient, sparkles, glow, a centred prompt box on an empty page.
- **Traps:** the look above; "AI" badges and sparkle icons on ordinary features; a chat box where the product's real surface is a document, a table or a canvas; invented capability claims.
- **Sources:** the field the product works in, never "AI" itself: a legal assistant looks to legal documents, a coding assistant to the printed matter of engineering.

## Public, civic and professional services

- **Objects:** the form, the case, the appointment, the notice, the record.
- **Must show:** what is needed and how long it takes, before starting; where the person is in the process; plain language; contact that reaches a person.
- **The usual look:** institutional blue and a stock photograph of people at laptops.
- **Traps:** marketing a service people are obliged to use; hiding the task behind a hero; low contrast and small targets for an audience of everyone.
- **Sources:** official forms, stamps and seals, road and wayfinding signage, public notices, identity documents, the letterheads and plaques of the institution.

## When the field is not here

Write the five lines for it: the objects the screens are built around, what a user must see to trust it, the look the category ships, where its screens go wrong, and six or seven sources from its world. Then continue with `direction.md`.
