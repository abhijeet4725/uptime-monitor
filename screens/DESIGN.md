---
name: "Uptime Monitor — Design System"
description: "Calm, minimal dark-mode design system for an infrastructure uptime monitoring tool with strict semantic status colors and monospace telemetry."
---

## Overview

Uptime Monitor is built for solo backend engineers and DevOps leads who need to verify service health in seconds without visual noise. The interface uses a near-black workspace ground, subtly elevated card surfaces, off-white typography, and a single restrained blue accent for primary actions and chart telemetry.

Status colors are strictly functional: green appears only for **Up**, red only for **Down**, and neutral grey only for **Not checked yet**. Every status indicator always pairs its color with an explicit text label.

## Colors

The palette anchors on a deep slate-black ground (`#0B0F14`), card surfaces (`#151B23`), crisp borders (`#2A333F`), off-white primary text (`#E6EDF3`), and muted secondary text (`#9AA7B4`). A single blue accent (`#4C9AFF`) with dark `#0B0F14` button text guides primary actions and chart telemetry.

- **Background & Surfaces:** Background (`#0B0F14`), cards (`#151B23`), and borders (`#2A333F`).
- **Text:** Primary text (`#E6EDF3`), muted text (`#9AA7B4`).
- **Blue Accent:** `#4C9AFF` with `#0B0F14` text on accent buttons.
- **Semantic Status:** Green (`#3FB950`) exclusively for **Up**; red (`#F85149`) exclusively for **Down**; grey (`#8B949E`) exclusively for **Not checked yet**.

```yaml
colors:
  primary: "#4C9AFF"
  on-primary: "#0B0F14"
  primary-soft: "#152336"
  on-primary-soft: "#4C9AFF"
  accent: "#4C9AFF"
  on-accent: "#0B0F14"
  background: "#0B0F14"
  on-background: "#E6EDF3"
  surface: "#0B0F14"
  surface-container-low: "#10151C"
  surface-container: "#151B23"
  surface-container-high: "#1C242F"
  surface-container-highest: "#232C39"
  on-surface: "#E6EDF3"
  on-surface-variant: "#9AA7B4"
  outline: "#3B4656"
  outline-variant: "#2A333F"
  up: "#3FB950"
  on-up: "#0B0F14"
  up-container: "#0F2418"
  on-up-container: "#3FB950"
  down: "#F85149"
  on-down: "#0B0F14"
  down-container: "#2B1416"
  on-down-container: "#F85149"
  pending: "#8B949E"
  on-pending: "#0B0F14"
  pending-container: "#1E242C"
  on-pending-container: "#8B949E"
  error: "#F85149"
  on-error: "#0B0F14"
  error-container: "#2B1416"
  on-error-container: "#F85149"
```

## Typography

A three-role typographic hierarchy pairs **Mona Sans** for clean, authoritative headings, **Commissioner** for legible UI labels and body copy, and **Source Code Pro** (`tabular-nums`) for all URLs, HTTP status codes, response times, intervals, timestamps, and metric counts.

```yaml
typography:
  display-lg:
    fontFamily: "Mona Sans"
    fontSize: 32px
    fontWeight: 600
    lineHeight: 38px
    letterSpacing: -0.5px
  display-lg-mobile:
    fontFamily: "Mona Sans"
    fontSize: 26px
    fontWeight: 600
    lineHeight: 32px
    letterSpacing: -0.25px
  headline-lg:
    fontFamily: "Mona Sans"
    fontSize: 22px
    fontWeight: 600
    lineHeight: 28px
    letterSpacing: -0.25px
  headline-md:
    fontFamily: "Mona Sans"
    fontSize: 18px
    fontWeight: 600
    lineHeight: 24px
    letterSpacing: -0.15px
  title-md:
    fontFamily: "Commissioner"
    fontSize: 15px
    fontWeight: 500
    lineHeight: 22px
    letterSpacing: 0px
  body-md:
    fontFamily: "Commissioner"
    fontSize: 14px
    fontWeight: 400
    lineHeight: 20px
    letterSpacing: 0px
  body-sm:
    fontFamily: "Commissioner"
    fontSize: 13px
    fontWeight: 400
    lineHeight: 18px
    letterSpacing: 0px
  label-lg:
    fontFamily: "Commissioner"
    fontSize: 14px
    fontWeight: 500
    lineHeight: 20px
    letterSpacing: 0px
  label-sm:
    fontFamily: "Commissioner"
    fontSize: 12px
    fontWeight: 500
    lineHeight: 16px
    letterSpacing: 0.2px
  mono-lg:
    fontFamily: "Source Code Pro"
    fontSize: 28px
    fontWeight: 600
    lineHeight: 34px
    letterSpacing: -0.5px
  mono-md:
    fontFamily: "Source Code Pro"
    fontSize: 14px
    fontWeight: 500
    lineHeight: 20px
    letterSpacing: 0px
  mono-sm:
    fontFamily: "Source Code Pro"
    fontSize: 12px
    fontWeight: 400
    lineHeight: 16px
    letterSpacing: 0px
```

## Layout & Spacing

Desktop-first layout centered within a `1120px` max-width container with `24px` horizontal padding on desktop and `16px` on mobile (`< 640px`). A strict `4px` / `8px` spacing scale keeps metric cards, monitor rows, and check tables aligned. On desktop, the 3 summary cards sit in a 3-column grid and monitor rows display aligned monospace columns; on mobile, summary cards stack or wrap cleanly and monitor rows reflow into compact vertical cards without horizontal overflow.

```yaml
spacing:
  xs: 4px
  sm: 8px
  md: 16px
  lg: 24px
  xl: 32px
  section: 40px
```

## Elevation & Depth

Visual hierarchy relies on subtle tonal surface steps (`surface` `#0E0E0F` -> `surface-container` `#19191B` -> `surface-container-high` `#1F1F21`) paired with crisp `1px` `outline-variant` (`#2E2F33`) borders. Drop shadows are omitted on cards and rows; only the Add Monitor dialog overlay uses a dark scrim (`rgba(0, 0, 0, 0.72)`) and subtle border separation.

## Shapes

Restrained, technical corner radii: `6px` for buttons, inputs, and status badges; `8px` for cards, monitor rows, and modal dialogs; `9999px` only for small status indicator dots inside labeled pills.

```yaml
rounded:
  sm: 4px
  DEFAULT: 6px
  md: 8px
  lg: 12px
  full: 9999px
```

## Motion & Micro-interaction

Transitions are crisp and immediate (`120ms` `ease-out`) for hover states, row selection, and button feedback. Modals and inline confirmation panels enter in `180ms`. Nothing loops or pulses; loading states use calm static or subtle opacity-only skeleton blocks.

```yaml
motion:
  state-change:
    duration: 120ms
    delay: 0ms
    timingFunction: ease-out
  surface-enter:
    duration: 180ms
    delay: 0ms
    timingFunction: cubic-bezier(0.2, 0, 0, 1)
```

## Voice & Content Strategy

- **Tone:** Calm, factual, direct. No marketing fluff, no exclamation marks, no buzzwords.
- **Capitalisation:** Sentence case for headings, buttons, labels, and empty states ("Add monitor", "Last checked", "No monitors yet").
- **Status Labels:** Always pair color with explicit text: `Up`, `Down`, `Not checked yet`.
- **Numbers & Units:** Monospace `tabular-nums` everywhere. Latencies in `ms` (`142 ms`), intervals in `s` (`60 s`), uptime to two decimals (`99.86%`), relative timestamps concise (`18s ago`, `2m ago`, `Never`).
- **Exclusions:** Never include login, user accounts, settings, alerts, teams, billing, or edit actions.

## Components

Component implementations live as individual HTML sticker sheet files in
`components/`. Each file contains the canonical, styled HTML components with
`<!-- COMPONENT: name -->` comment markers. Read each file before use.

- **Badge** → `@components/badge.html` — `badge-numeric`, `badge-dot`
- **Button** → `@components/button.html` — `button-primary`, `button-icon`, `button-with-icon`
- **Card** → `@components/card.html` — `card-elevated`, `card-action`, `card-interactive`, `card-interactive-2`
- **Input Field** → `@components/input-field.html` — `input-field-text`, `input-field-icon`
- **Modal** → `@components/modal.html` — `modal-standard`, `modal-alert`, `modal-drawer`
- **Skeleton** → `@components/skeleton.html` — `skeleton-text`, `skeleton-card`
- **Table** → `@components/table.html` — `table-standard`, `table-interactive`, `table-selectable`
