# TALON Stitch Site Context

## Stitch project
Stitch MCP is not configured in this workspace. The local design context below is ready to upload when a Stitch project is connected.

## Implemented views
All views are served from the root URL and selected through workbench navigation.

- [x] Market workbench
- [x] Market radar
- [x] News intelligence
- [x] Event calendar
- [x] Strategy and alerts
- [x] System and recovery

## Current roadmap
1. Use Stitch to generate a desktop and mobile variant of the market workbench shell.
2. Compare the generated shell against Workbench.tsx, WorkbenchNavigation.tsx, and styles.css.
3. Extract reusable patterns for table filters, evidence summaries, and detail sheets.

## Product constraints
- Keep the Go API and WebSocket contracts unchanged.
- Never replace unavailable market data with fabricated values.
- Preserve historical evidence timestamps and data-quality state.
- Keep the application usable offline with saved catalog and cached history.
