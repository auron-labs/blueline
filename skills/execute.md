# execute tool

`execute {filePath, input, description}` evaluates `input` as JavaScript with a `doc` binding,
inside a single undoable edit transaction labeled by `description`.

Example — add a red rectangle:
    const id = doc.create("rectangle", {x: 10, y: 10, width: 100, height: 60, fill: "#FF0000"});
    doc.set(id, "cornerRadius", 8);

On failure, the response error describes the problem; nothing is committed.
