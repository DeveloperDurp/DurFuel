# Vendored fonts (Task 6 showcase)

Both families are licensed under the **SIL Open Font License 1.1**, which permits
self-hosting, subsetting, and redistribution with the license text. Files are the
Google Fonts `latin` subsets, fetched 2026-08-22 and vendored so the showcase makes
zero external runtime requests.

| File | Family | Weight | Upstream |
| --- | --- | --- | --- |
| `atkinson-hyperlegible-400-latin.woff2` | Atkinson Hyperlegible (Braille Institute) | 400 | https://fonts.google.com/specimen/Atkinson+Hyperlegible |
| `atkinson-hyperlegible-700-latin.woff2` | Atkinson Hyperlegible | 700 | same |
| `ibm-plex-mono-400-latin.woff2` | IBM Plex Mono (IBM) | 400 | https://fonts.google.com/specimen/IBM+Plex+Mono |
| `ibm-plex-mono-500-latin.woff2` | IBM Plex Mono | 500 | same |

License texts:

- Atkinson Hyperlegible: https://github.com/googlefonts/atkinson-hyperlegible/blob/main/OFL.txt
- IBM Plex Mono: https://github.com/IBM/plex/blob/master/LICENSE.txt

Accepted debt (DESIGN.md §8): latin subsets only; Task 11's asset pipeline vendors
full subsets and copies the OFL texts next to the files.
