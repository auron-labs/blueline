# execute tool

`execute {filePath, input, description}` evaluates `input` as JavaScript with a `doc` binding,
inside a single undoable edit transaction (labeled `MCP execute`; in the Agent panel, one turn's calls to a design merge into one undo step). `description` is accepted by the wire contract but does not change that label.

Example — add a red rectangle:
    const id = doc.create("rectangle", {x: 10, y: 10, width: 100, height: 60, fill: "#FF0000"});
    doc.set(id, "cornerRadius", 8);

On failure, the response error describes the problem; nothing is committed.

Example — use an attached system's linked component and Body recipe:

    const id = doc.create("ref", {ref: "romlin:game-card", x: 24, y: 24});
    doc.set("body-copy", "fontFamily", "$romlin:type.body.family");
    doc.set("body-copy", "fontSize", "$romlin:type.body.size");
    doc.set("body-copy", "fontWeight", "$romlin:type.body.weight");
    doc.set("body-copy", "fill", "$romlin:color.ink");

Use the actual IDs and recipe returned by `get_style {name:"document", filePath}`. `doc.find` reads serialized nodes; it does not expand component descendants. To override an instance's nested Button label, set its `descendants` map, preserving any existing overrides:

    doc.set(id, "descendants", {"nested-button/button-label": {content: "Continue"}});

The supported `doc` methods are listed in `SKILL.md`. There are no attach-system, token-import or multi-document transaction methods in `doc`; use `create_design` for another file and the `save` tool to write a design.
