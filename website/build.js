import { rmSync } from "node:fs";
import tailwind from "bun-plugin-tailwind";

rmSync("dist", { recursive: true, force: true });
await Bun.build({
  entrypoints: ["index.html"],
  outdir: "dist",
  minify: true,
  plugins: [tailwind],
});
