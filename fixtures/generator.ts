// Script fixture: typed inputs and a generate function.
import { defineScript, type NodeSpec } from "blueline";

export default defineScript({
  inputs: {
    count: { type: "number", description: "how many rows to emit" },
    label: { type: "string", description: "row label prefix" },
  },
  generate(ctx) {
    const children: NodeSpec[] = [];
    for (let i = 0; i < ctx.inputs.count; i++) {
      children.push({
        id: "row-" + i,
        type: "rectangle",
        x: 0, y: i * 24,
        width: ctx.width, height: 20,
        fill: "#5646E5",
      });
    }
    return { children };
  },
});
