# Domain Calculation Contracts

These rules are pure domain contracts. Persistence and HTTP layers must parse into the typed
values in `internal/domain` before applying them.

- **Ending-full assignment:** a full fill closes the interval ending at that fill. Its distance is
  the current odometer minus the previous full-fill odometer, and its fuel is the volume bought
  in the interval.
- **First-full baseline:** the first full fill establishes the baseline only. It has no economy
  result because there is no preceding full interval.
- **Partial accumulation:** partial fills remain accumulated in the open interval and are included
  when the next full fill closes it. Each vehicle has its own open interval, including when
  events for multiple vehicles are interleaved.
- **Purchase cost:** multiply each unit price by its purchased volume in the original unit before
  converting volume to liters. For each currency, sum priced volume and spend across the interval.
  Count the interval distance once for each currency present. An unpriced fill contributes to
  economy only. A zero unit price still counts as a priced purchase.
- **Missed reset:** if a full fill is recorded after a missed or unreliable interval, the next full
  fill becomes a new baseline rather than producing a misleading economy result.
- **Trip-distance accumulation:** trip distances are summed only after each trip is validated in
  its vehicle's odometer unit and epoch; convert units before summing.
- **Odometer epoch/reset:** an odometer reset starts a new epoch. Distances never cross epochs;
  the first reading in a new epoch is a baseline.
- **Ratio-of-totals aggregation:** aggregate economy is total distance divided by total fuel, not
  an arithmetic mean of interval ratios. This weights intervals by their fuel volume.
- **Display-only rounding:** retain exact decimal values for storage and calculation. Round only
  at the presentation boundary.
- **Currency separation:** money amounts carry one of the canonical 16 ISO 4217 codes (`AUD`, `CAD`,
  `CHF`, `CNY`, `EUR`, `GBP`, `HKD`, `INR`, `JPY`, `KRW`, `NOK`, `NZD`, `SEK`, `SGD`, `USD`, or
  `ZAR`) enforced by the domain and database allowlist. The current JSON API intentionally exposes a
  narrower five-code contract (`USD`, `EUR`, `GBP`, `CAD`, `AUD`); CSV/domain values retain the
  broader allowlist. Money is never added or exchanged across currencies in this domain. Exchange
  conversion is outside scope.
- **Edit/delete recomputation:** editing or deleting a fill invalidates the affected ordered
  interval chain. Recompute from the earliest changed fill through the next valid baseline; do not
  patch derived ratios in place.
