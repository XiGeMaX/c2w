---
name: 值班考勤
description: A precision attendance ledger rendered in cool mist, graphite ink, and luminous frosted glass.
colors:
  canvas: "#e8ede9"
  canvas-light: "#f1f4f1"
  surface: "#f5f7f4"
  surface-raised: "#fbfcfa"
  glass-surface: "rgb(247 251 248 / 76%)"
  ink: "#101a17"
  ink-soft: "#31423c"
  muted: "#4f5f59"
  quiet: "#52615c"
  line: "rgb(17 38 32 / 12%)"
  line-strong: "rgb(17 38 32 / 24%)"
  oxidized-teal: "#1a7d70"
  teal-deep: "#0f5f55"
  teal-soft: "#dceae5"
  brass: "#bd8734"
  error: "#a33e35"
typography:
  display:
    fontFamily: "-apple-system, BlinkMacSystemFont, SF Pro Text, Helvetica Neue, PingFang SC, Hiragino Sans GB, Microsoft YaHei, sans-serif"
    fontSize: "3.6rem"
    fontWeight: 690
    lineHeight: 0.98
    letterSpacing: "-0.038em"
  headline:
    fontFamily: "-apple-system, BlinkMacSystemFont, SF Pro Text, Helvetica Neue, PingFang SC, Hiragino Sans GB, Microsoft YaHei, sans-serif"
    fontSize: "2.1rem"
    fontWeight: 680
    lineHeight: 1.06
    letterSpacing: "-0.03em"
  body:
    fontFamily: "-apple-system, BlinkMacSystemFont, SF Pro Text, Helvetica Neue, PingFang SC, Hiragino Sans GB, Microsoft YaHei, sans-serif"
    fontSize: "15px"
    fontWeight: 400
    lineHeight: 1.52
    letterSpacing: "0em"
  label:
    fontFamily: "SFMono-Regular, SF Mono, JetBrains Mono, Menlo, Consolas, monospace"
    fontSize: "0.64rem"
    fontWeight: 550
    lineHeight: 1.25
    letterSpacing: "0.06em"
rounded:
  small: "10px"
  control: "12px"
  segment: "14px"
  surface: "18px"
  large: "20px"
  pill: "999px"
spacing:
  xs: "6px"
  sm: "10px"
  md: "16px"
  lg: "24px"
  xl: "36px"
components:
  primary-button:
    backgroundColor: "{colors.glass-surface}"
    textColor: "{colors.teal-deep}"
    typography: "{typography.body}"
    rounded: "{rounded.control}"
    padding: "12px 19px"
    height: "48px"
  secondary-button:
    backgroundColor: "rgb(249 251 248 / 78%)"
    textColor: "{colors.ink-soft}"
    rounded: "{rounded.control}"
    padding: "12px 19px"
    height: "48px"
  glass-header:
    backgroundColor: "rgb(247 250 247 / 66%)"
    textColor: "{colors.ink}"
    rounded: "{rounded.large}"
    padding: "9px 12px"
    height: "66px"
  cycle-filter:
    backgroundColor: "rgb(239 244 240 / 74%)"
    textColor: "{colors.muted}"
    rounded: "{rounded.small}"
    padding: "7px 12px"
    height: "38px"
  calendar-cell:
    backgroundColor: "{colors.canvas-light}"
    textColor: "{colors.ink}"
    rounded: "{rounded.small}"
    padding: "9px"
    height: "82px"
  shift-option:
    backgroundColor: "rgb(255 255 255 / 28%)"
    textColor: "{colors.ink-soft}"
    rounded: "{rounded.control}"
    padding: "7px 6px"
    height: "48px"
---

# Design System: 值班考勤

## Overview

**Creative North Star: "Signal Ledger"**

The interface behaves like a precision operations ledger: cool mist paper, graphite text, exact rules, and a few measured signals that make time and access legible. The working surface stays quiet so dates, cycle state, and the next valid action carry the hierarchy.

Frosted glass is a functional material, not decoration. Header chrome, picker surfaces, utility controls, and primary actions float one shallow layer above the ledger while the calibration plate remains visible but subordinate.

The visual language is deliberately restrained, but every alignment, numeral, translucent edge, and state transition is treated as a crafted detail. The result should feel painstakingly tuned for repeated operational use rather than assembled from a dashboard template.

**Key Characteristics:**

- Cool mist canvas with graphite typography and hairline structure.
- Light luminous glass for interactive layers; no large dark chrome or utility slabs.
- Oxidized teal for live state, muted brass for temporal anchors, and red only for errors.
- System UI typography paired with mono labels for measurements and reference data.
- Compact controls, an Apple-aligned 10px-20px corner family, and a single-screen mobile work rhythm.

## Colors

The palette derives its authority from low chroma and precise placement: mist and paper neutrals establish the field, while teal and brass appear only where state or time needs emphasis.

### Primary

- **Oxidized Teal** (`colors.oxidized-teal`): Live state, focus relationships, graphical signal points, and the active edge of operational controls.
- **Deep Teal** (`colors.teal-deep`): Primary action labels and selected-shift text, used for contrast without a dark button fill.
- **Teal Wash** (`colors.teal-soft`): Quiet selected surfaces, shift chips, and subtle state grouping.

### Secondary

- **Muted Brass** (`colors.brass`): The scarce temporal anchor for today, orbit markers, and selected time references.

### Neutral

- **Cool Mist** (`colors.canvas`): The page field and the base for the calibration background.
- **Light Mist** (`colors.canvas-light`): Calendar rest cells and the lightest structural wash.
- **Paper Surface** (`colors.surface`): Quiet ledger bands and grouped content.
- **Raised Paper** (`colors.surface-raised`): Solid fallback for translucent functional surfaces.
- **Graphite Ink** (`colors.ink`): Primary reading and decision text.
- **Soft Graphite** (`colors.ink-soft`): Secondary prose and control labels.
- **Ledger Muted** (`colors.muted`) and **Quiet Slate** (`colors.quiet`): Small supporting copy; both remain above 4.5:1 against the canvas.
- **Hairline** (`colors.line`) and **Strong Hairline** (`colors.line-strong`): Structural rules and focused boundary definitions.
- **Error Oxide** (`colors.error`): Error copy and destructive emphasis only.

**The One Signal Rule.** Teal and brass together should occupy less than ten percent of a working screen; their scarcity is what makes state readable.

**The No Dark Chrome Rule.** Header, toolbar, picker, and action surfaces use light translucent material. Dark color remains for text and linework, never as a large functional fill.

## Typography

**Display Font:** System UI with SF Pro, PingFang SC, and platform sans-serif fallbacks

**Body Font:** The same system UI stack, preserving native optical sizing and Chinese legibility

**Label / Mono Font:** SF Mono, JetBrains Mono, Menlo, and Consolas fallbacks

**Character:** The pairing is clinical but human: system UI handles reading and action, while compact mono labels turn dates, counts, and audit references into measured notation.

### Hierarchy

- **Display** (690, `3.6rem`, `0.98`): Page-defining statements such as month preview and primary employee task.
- **Headline** (680, `2.1rem`, `1.06`): Schedule titles and major operational section headings.
- **Title** (670, `1.25rem`, `1.25`): Group headings and form sections.
- **Body** (400, `15px`, `1.52`): Instructions, summaries, and form content; long copy stays below roughly 72 characters per line.
- **Label** (500-650, `0.64rem`-`0.76rem`, positive tracking): Cycle identifiers, counts, weekdays, and metadata.

**The Numeral Integrity Rule.** Dates, counts, access codes, and hours use tabular or mono numerals so comparison never shifts.

## Layout

Desktop content is centered within a `1180px` maximum width with generous outer gutters. Operational sections use an index-and-detail rhythm: a stable title column or masthead establishes context, then ledger rows and calendars occupy the wider field.

Employee mobile is designed as a single-screen operating surface. At `385x655`, `375x667`, `390x844`, and `430x932`, the header, month summary, calendar, and copy/export controls fit without document scroll or horizontal overflow. The anchor flow also compresses both selection wheels and its form rhythm on short screens while preserving readable text and touch targets.

Spacing follows a compact `6/10/16/24/36px` rhythm. Working groups stay tight; transitions between sections use a hairline and a larger `24px-48px` gap rather than nesting cards.

**The One-Screen Duty Rule.** On supported employee phones, locating, checking, editing, copying, and exporting remain reachable within the initial operating frame whenever content permits.

## Elevation & Depth

Depth is a hybrid of hairline structure and shallow translucent material. The background plate stays fixed and low-contrast; functional surfaces use a light tint, a bright 1px top edge, a soft downward shadow, and backdrop blur. Elevation increases with task importance, not with card count.

**The Floating Glass Rule.** Glass belongs to controls, navigation, summary bands, and picker surfaces that sit above the ledger. Large decorative panels do not receive blur merely to look modern.

### Shadow Vocabulary

- **Ledger ambient** (`0 1px 0 rgb(255 255 255 / 86%) inset, 0 1px 2px rgb(13 37 29 / 5%), 0 22px 52px -36px rgb(8 29 22 / 36%)`): Sticky header and broad glass chrome.
- **Surface float** (`0 1px 0 rgb(255 255 255 / 76%) inset, 0 24px 58px -44px rgb(8 28 21 / 42%)`): Forms, schedule panels, and focused work surfaces.
- **Picker lift** (`0 1px 0 rgb(255 255 255 / 90%) inset, 0 28px 68px -32px rgb(8 29 22 / 46%)`): Bottom edit picker that temporarily interrupts the flow.

## Shapes

The system uses one continuous Apple-aligned radius family: `10px` for compact controls and calendar cells, `12px` for inputs and actions, `14px` for segmented controls, `18px` for ledgers and forms, and `20px` for primary navigation and floating sheets. Pills remain reserved for small semantic tags and status chips.

Borders are thin and directional. A bright inset edge suggests light catching frosted material; an external hairline defines the boundary over the textured plate.

## Components

### Buttons

- **Shape:** Compact rounded controls (`12px`) with a minimum height of `48px` for primary and secondary actions.
- **Primary:** Light frosted glass, deep teal text, and a subtle teal boundary. The primary action is identified by hierarchy and color relationship, not a dark block.
- **Hover / Focus:** Hover brightens the glass and lifts the surface by `1px`; keyboard focus uses a `3px` cool-teal ring with a `3px` offset.
- **Secondary:** Near-white translucent paper with a neutral hairline for adjacent non-destructive actions.
- **Disabled:** Opacity drops without changing shape; disabled controls never respond to hover or press transforms.

### Chips

- **Style:** Small rounded pills with low-chroma tinted backgrounds and mono labels.
- **State:** Teal denotes confirmed duty state, warm paper denotes 24-hour duty, blue-gray denotes night duty, and neutral glass denotes pending or unspecified state.

### Cards / Containers

- **Corner Style:** Restrained `18px` radius.
- **Background:** Light translucent paper over the mist plate.
- **Shadow Strategy:** Use the Surface float vocabulary only for a genuine functional layer.
- **Border:** A neutral hairline plus a bright inset highlight.
- **Internal Padding:** `17px-28px`, reducing on compact screens.

### Inputs / Fields

- **Style:** `52px`-high soft paper fields with a `12px` radius and visible hairline.
- **Focus:** Cool-teal border, `3px` outer ring, and a one-pixel inner definition.
- **Placeholder:** `colors.quiet` at full opacity, meeting text contrast requirements.
- **Error:** Error oxide copy appears inline with a role alert and a visible tinted surface.

### Navigation

The header is a sticky, light frosted-glass band with a pale glass brand mark, wordmark, context label, and one quiet utility action. On mobile it compresses to a single `56px` row with a `20px` outer radius; the brand mark uses the same smaller corner family rather than a dark tile.

### Calendar

The calendar is a seven-column ledger with `4px-6px` gaps and `10px` cells. Rest, day, night, and 24-hour duty use quiet tonal fills, while today uses a brass boundary and edited selection uses a stronger brass outline. Shift names remain text-first; color is never the only state signal.

### Shift Picker

The editing picker is a bottom floating glass surface with four direct shift choices. Opening and closing use a short, interruptible material transition with blur and scale; reduced-motion users receive a static state change.

## Do's and Don'ts

### Do:

- **Do** use frosted white or mist-tinted glass for navigation, actions, and floating utility layers.
- **Do** keep small text at or above `4.5:1` contrast, especially placeholders, weekday labels, and shift posts.
- **Do** preserve the fixed calibration plate and the thin orbital/index language as the product's signature.
- **Do** test the employee flow at `375x667`, `390x844`, and `430x932`, including short-height and six-row month behavior.
- **Do** use `prefers-reduced-motion`, `prefers-reduced-transparency`, and `prefers-contrast` alternatives.

### Don't:

- **Don't** use large dark green, black, or charcoal fills for headers, primary actions, utility bars, or picker chrome.
- **Don't** turn the frosted-glass treatment into a stack of decorative cards.
- **Don't** rely on opacity alone to distinguish wheel options or secondary status.
- **Don't** show a centered wheel item as selected before the employee has interacted with it.
- **Don't** introduce gradients, ornamental text, or bitmap imagery as background decoration beyond the text-free Signal Ledger calibration plate.
