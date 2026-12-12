### Added

- **Portal: three styles for the Overview summary.** *Customize* now also picks how the cards are
  drawn: *Quiet* (colour only on cards that need attention), *Meters* (the same, plus a small bar on
  values with a limit; the default) or *Grouped* (what needs attention as a list, then the figures
  by topic). Saved per user, with migration 020. `GET /api/v1/dashboard` returns `view`, and each
  card's `group`, `meter` and `subject` (the busiest container, the slowest step); `PUT /api/v1/me/dashboard` takes `view` with or without `cards`.
- **Portal: summary cards open their details in place.** Clicking a card on the Overview shows what's
  behind its number in a pop-up: the busiest container's live details, failing policy findings,
  pipeline runs, open pull requests, sign-ins and so on, with a link to the full page.
- **Portal: HUD mode for the Overview summary.** The *HUD* button shows the summary cards full screen,
  refreshed every 15 seconds, with a bar of what has changed since it opened. Changes and cards open
  their details there too.

### Changed

- **Portal: container icons on the Overview open that container's details in place**, instead of
  going to Platform Containers. Opening the link in a new tab still goes there.
- **Portal: names in summary cards stand apart.** The busiest or largest container, the fullest disk
  and the slowest pipeline step are set in a chip with their figure beside them, instead of inside
  the sentence.
- **Portal: the fully coloured summary tiles are gone.** The new styles replace them, and cards that
  need attention say so in words as well as colour.
