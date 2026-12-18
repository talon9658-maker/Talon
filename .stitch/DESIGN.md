# Talon Workbench Design System

## Product direction
Talon is a local-first digital asset market intelligence workbench. The interface prioritizes quick market scanning, evidence quality, and an obvious path from an anomaly to historical evidence.

## Visual language
- Dark operator workspace with near-black canvas and layered charcoal panels.
- Blue is reserved for navigation and actions. Green and red are reserved for market direction. Amber indicates attention or a warming data source.
- Use compact UI chrome, generous panel padding, and tabular numerals for prices, percentages, quantities, and timestamps.
- Prefer one-color Lucide icons with text labels. Use borders and spacing to separate panels instead of heavy shadows.
- Panels use softly rounded corners. Dense tables use 32 to 40 pixel rows and keep the instrument column readable.

## Tokens
- Canvas: #0B0E11
- Topbar and sidebar: #11151A
- Panel: #161A1E
- Elevated surface: #202A38
- Border: #2B3139
- Primary text: #EAECEF
- Secondary text: #9AA6B5
- Action: #91C2FE
- Positive: #0ECB81
- Negative: #F6465D
- Attention: #F0B90B
- Font stack: Inter, Segoe UI, Microsoft YaHei, sans-serif
- Numeric treatment: tabular-nums
- Motion: short opacity and vertical transitions, disabled for prefers-reduced-motion

## Interaction rules
- Keep source state and data timestamp visible near the affected result.
- Stale or missing values use a dash and an explicit reason. Do not substitute zero.
- Preserve focus when a detail sheet closes.
- Desktop uses a collapsible sidebar. Narrow layouts use a left navigation sheet.
- Market overview pairs the main quote surface with a latest-anomaly summary. Selecting an anomaly opens its historical slice.
- Use Radix primitives for focus management, keyboard navigation, and modal behavior.

## Component inventory
- Workbench shell with collapsible sidebar and mobile navigation sheet
- Market quote table with market-type tabs, search, watchlist, batch actions, and heatmap view
- Latest anomaly summary with evidence and history actions
- Market breadth and sector coverage panels
- Instrument detail sheet with Lightweight Charts, derivatives, trade flow, and order book
- Radar, news, calendar, strategy, and system desks
