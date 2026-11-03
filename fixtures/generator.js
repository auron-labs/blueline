// pen.dev script fixture. Header declares typed inputs.
/** @input {number} count - how many rows to emit
 *  @input {string} label - row label prefix */
function generate(ctx) {
  var children = [];
  for (var i = 0; i < ctx.inputs.count; i++) {
    children.push({
      id: "row-" + i,
      type: "rectangle",
      x: 0, y: i * 24,
      width: ctx.width, height: 20,
      fill: "#5646E5"
    });
  }
  return { children: children };
}
