// Types for Blueline script modules, written by Blueline. Edits are overwritten.

declare module "blueline" {
  /**
   * The names of the project's design systems. project.d.ts fills this in;
   * without it every name is a plain string.
   */
  export interface Registry {}

  type Name<K extends string> = Registry extends Record<K, infer N extends string> ? N : string;

  /** A token of the attached design system, or a variable of the design. */
  export type TokenName = Name<"tokens">;
  export type TextStyleName = Name<"textStyles">;
  /** A component id, with or without its "alias:" prefix. */
  export type ComponentName = Name<"components"> | `${string}:${string}`;

  export type IconLibrary =
    | "lucide"
    | "feather"
    | "Material Symbols Outlined"
    | "Material Symbols Rounded"
    | "Material Symbols Sharp"
    | "phosphor"
    | "iconify";

  export interface NumberInput {
    type: "number";
    default?: number;
    description?: string;
  }
  export interface StringInput {
    type: "string" | "color";
    default?: string;
    description?: string;
  }
  export interface BooleanInput {
    type: "boolean";
    default?: boolean;
    description?: string;
  }
  export type InputDefinition = NumberInput | StringInput | BooleanInput;
  export type InputDefinitions = Record<string, InputDefinition>;

  type InputValue<D> = D extends { type: "number" }
    ? number
    : D extends { type: "boolean" }
      ? boolean
      : string;

  export interface Context<I extends InputDefinitions = InputDefinitions> {
    /** The node's inputs over the declared defaults. */
    inputs: { [K in keyof I]: InputValue<I[K]> };
    /** The script node's size. */
    width: number;
    height: number;
    /** The design's variables, resolved in the node's mode. */
    variables: Record<string, unknown>;
  }

  export interface Script<I extends InputDefinitions = InputDefinitions> {
    inputs?: I;
    generate(ctx: Context<I>): { children: NodeSpec[] };
  }

  /** Marks a module's default export as a script. It returns its argument. */
  export function defineScript<I extends InputDefinitions = {}>(script: Script<I>): Script<I>;

  /** `"$alias:name"` for a token of the attached design system, else `"$name"` for a variable of the design. */
  export function token(name: TokenName): string;
  /** The text style's properties, token references to spread into a text node. */
  export function textStyle(name: TextStyleName): TextStyleProps;
  /** The reference of a reusable component, for a `ref` node. */
  export function component(id: ComponentName): string;
  /** The canonical name of an icon in a library (Lucide by default). */
  export function icon(name: string, library?: IconLibrary): string;
  /** Sizes text as the layout would. */
  export function measureText(
    content: string,
    style: { textStyle: TextStyleName } | TextFont,
    maxWidth?: number,
  ): { width: number; height: number; lineCount: number };

  export type Size = number | "fit_content" | "fill_container";
  /** A token reference ("$alias:name"), a variable ("$name") or #RRGGBB(AA). */
  export type Color = string;
  export type Paint =
    | Color
    | { type: "image"; url: string; mode?: "cover" | "contain" | "stretch"; opacity?: number };
  export type Fill = Paint | Paint[];
  export type Spacing = number | string | (number | string)[];

  export type Effect = { enabled?: boolean } & (
    | {
        type: "shadow";
        shadowType?: "outer" | "inner";
        offset?: { x: number; y: number };
        blur?: number;
        spread?: number;
        color?: Color;
      }
    | { type: "blur" | "background_blur"; radius: number }
  );

  export interface TextFont {
    fontFamily?: string;
    fontSize?: number | string;
    fontWeight?: number | string;
    letterSpacing?: number | string;
    lineHeight?: number | string;
  }

  export interface TextStyleProps extends TextFont {
    fill?: Fill;
    fontStyle?: string;
  }

  interface Base {
    id?: string;
    name?: string;
    x?: number;
    y?: number;
    width?: Size;
    height?: Size;
    rotation?: number;
    opacity?: number;
    flipX?: boolean;
    flipY?: boolean;
    theme?: Record<string, string>;
    layoutPosition?: "auto" | "absolute";
    effect?: Effect | Effect[];
  }

  interface Shape extends Base {
    fill?: Fill;
    stroke?: Fill;
    strokeWidth?: number | { top?: number; right?: number; bottom?: number; left?: number };
    strokeAlignment?: "inner" | "center" | "outer";
    strokeLinecap?: "butt" | "round" | "square";
    strokeLinejoin?: "miter" | "round" | "bevel";
  }

  export interface FrameSpec extends Shape {
    type: "frame";
    layout?: "none" | "horizontal" | "vertical";
    gap?: number | string;
    padding?: Spacing;
    justifyContent?: "start" | "center" | "end" | "space_between" | "space_around";
    alignItems?: "start" | "center" | "end";
    cornerRadius?: number | string;
    clip?: boolean;
    reusable?: boolean;
    slot?: boolean | string[];
    children?: NodeSpec[];
  }
  export interface GroupSpec extends Base {
    type: "group";
    children?: NodeSpec[];
  }
  export interface RectangleSpec extends Shape {
    type: "rectangle";
    cornerRadius?: number | string;
  }
  export interface EllipseSpec extends Shape {
    type: "ellipse";
    innerRadius?: number;
    startAngle?: number;
    sweepAngle?: number;
  }
  export interface PolygonSpec extends Shape {
    type: "polygon";
    polygonCount?: number;
  }
  export interface PathSpec extends Shape {
    type: "path";
    /** An SVG path. */
    geometry: string;
  }
  export interface TextSpec extends Shape, TextStyleProps {
    type: "text";
    content: string;
    textGrowth?: "auto" | "fixed-width" | "fixed-width-height";
    textAlign?: "left" | "center" | "right" | "justify";
    textAlignVertical?: "top" | "middle" | "bottom";
    underline?: boolean;
    strikethrough?: boolean;
  }
  export interface NoteSpec extends Base {
    type: "note";
    content?: string;
  }
  export interface IconSpec extends Base {
    type: "icon";
    icon: string;
    library?: IconLibrary;
    weight?: number;
    fill?: Color;
  }
  export interface RefSpec extends Base {
    type: "ref";
    /** A component reference, as `component(id)` returns it. */
    ref: string;
    descendants?: Record<string, Record<string, unknown>>;
  }

  export interface ScriptSpec extends Base {
    type: "script";
    scriptUri: string;
    inputs?: Record<string, unknown>;
  }
  export interface BrowserSpec extends Base {
    type: "browser";
    url?: string;
    device?: string;
    zoom?: number;
  }

  /** A layer a script generates. Children nest; x and y are relative to the parent. */
  export type NodeSpec =
    | FrameSpec
    | GroupSpec
    | RectangleSpec
    | EllipseSpec
    | PolygonSpec
    | PathSpec
    | TextSpec
    | NoteSpec
    | IconSpec
    | RefSpec
    | ScriptSpec
    | BrowserSpec;
}
