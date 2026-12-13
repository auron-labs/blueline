# Choosing a direction

Use this for a genuinely open visual brief, a requested redesign, or an explicit direction exploration. Follow the request and inherit the existing identity from adjacent screens, project code, brand material and the attached system's tokens, text styles and components. An empty system overview still leaves those sources in place. Use `styles.md` when the request names a style.

## Explore and choose

Consider three materially different approaches for an open brief. Describe each briefly in your reasoning. Start with what people come to do, what they work with and where they will use it. A bakery's stock sheet, bread wrapping and shop signs can suggest distinct proportions, density, type and use of colour. Choose influences that fit the task and platform. A kitchen screen and a shop window have different jobs, even for the same bakery.

Compare the approaches with the same piece of real content. For each, identify what becomes easier to see and what loses space or emphasis. If changing only the palette and type would turn one into another, vary what leads or how the content is framed. Choose the strongest fit for legibility, clarity and product identity.

Translate a useful property of the source into a repeatable choice. A bakery’s wrapping might pair a large loaf name with a small weight tab. On a shop page that pairing could help people distinguish sizes across products. In a production view the useful detail might be the stock sheet’s alignment of quantities against bake times. Leave the packaging texture behind if it gets in the way. Keep navigation and controls recognisable.

`deal_direction` can offer colour and type prompts if exploration stalls. Use any suggestions that fit. Finish the chosen direction in the requested design. For an explicit exploration pass, follow `passes.md` to present direction tiles and wait for the requested choice.

## Commit the choices

- Choose a ground and contrast for the setting and the time spent on the screen. Decide where colour marks a region, action, selection or state. Use one coherent neutral ramp.
- Set the proportions, density and alignment from the main object and task. Decide how surfaces meet and use related radii. Carry the signature through one or two suitable regions or components.
- For a native interface, start with the platform face and controls. If a brand or display face has a job, compare it with real content at the intended size. For a working screen, one versatile family often covers the roles. Add a second family when it brings a clear difference in width, contrast or structure.
- Check the first render for font substitution. Blueline can fetch families from Google Fonts. A family it cannot resolve draws in the fallback face.

## Carry it forward

`get_style {}` lists starter looks. Use one if its overview fits the brief. To copy the Switchboard starter, call `create_design_system {title:"Northgate Dispatch", from:"Switchboard"}`, then adapt the copy to the product. Passing only `title` creates an empty system.

For a new product, create its design system with `create_design_system` and record its semantic tokens and text styles with `update_design_system`. Use `setOverview` for the product and audience, characteristic visual choices and colour roles. Give the next screen’s designer a reason and a limit for a defining choice. For example, “Pair loaf name and weight wherever shoppers compare sizes. In the basket, keep weight beside the chosen size and give quantity its own control.” Keep values in tokens. See `design-system-editing.md` for the tool contract.
