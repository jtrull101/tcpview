# Preserve the user guide during migration

Move the guide to the approved Zensical 0.1.6 pin. Keep the documentation job, Python, uv, strict validation, classic theme, local resources and public page paths. A missing page or broken navigation must fail the build.

- [x] Compare isolated builds of the same seven pages. Inventory anchors, links, code, media and plugin content before changing the build.
- [x] Obtain approval for the generator and navigation check.
- [x] Reproduce strict mode accepting omitted, duplicate and absent navigation targets and an unresolved extensionless page.
- [x] Add regression tests for those cases and the build and preview commands.
- [x] Rebuild from the lock and recheck every page against the retained Material build before retiring its configuration.
- [x] Check damaged inputs, restoration, local preview, strict CI entry point, mutation faults and repository gates.

## Decision

The old build prints a maintenance warning. Zensical renders the same content with its classic theme. Its strict mode diagnoses missing Markdown links, anchors and media, but some navigation faults and extensionless links passed. Check the generated navigation against source pages as part of the same target used by CI. The guide contains no plugin-generated content or Mermaid diagrams. Keep all media local. No open design questions.

| Coverage | Verification |
| --- | --- |
| Unit | Normalize relative page links including parents, fragments, queries and nested indexes |
| Integration | Build locked dependencies, compare output and serve the guide locally |
| Positive | Visit each page and verify heading anchors, navigation, code and all media |
| Negative | Fail invalid links, missing, duplicate and omitted pages and unbuilt output |
| Stress | Exercise more pages and links than the project currently has |
| Chaos | Break and repair navigation in isolated fixtures |
| Load | Validate a large rendered guide within a fixed budget |
| Mutation | Remove build validation or weaken the rendered link checks and require focused failures |

## Verification

The first checker accepted three damaged submenus. Tests reached a healthy home page, then passed through missing, duplicate or unknown entries on a nested page. Check every page. The checked-in build also failed both recipe tests until the build and preview used Zensical. The preview reports its listening address before rebuilding. Wait for the successful live build before requesting pages.

| Coverage | Evidence | Result |
| --- | --- | --- |
| Unit | Checked parent, root, dot, query and fragment references, several links on one line and external URLs | Passed |
| Integration | uv 0.13.7, Python 3.13.18 and Zensical 0.1.6. The generated lock matched the trial. Each of seven local preview pages returned 200 | Passed |
| Positive | Both builds had 7 pages, 73 heading anchors, 42 article links, 49 navigation entries and 21 resources. Code matched and all 9 media files were byte-identical | Passed |
| Negative | Rejected omitted, duplicate, absent and colliding pages, missing output, unresolved links and root escapes | Passed |
| Stress | Rendered navigation for 128 pages with a link to every page | Passed |
| Chaos | Repaired each of seven independently built broken guide copies. Build failures were specific to omitted, duplicate and absent navigation, ambiguous and missing links, missing anchors and missing media | Passed |
| Load | Checked all 16,384 links within ten seconds | Passed |
| Mutation | Three recipe faults and five validation faults failed their targeted tests | Passed |

The old configuration was removed after comparing both builds. The strict CI job continues to run `make docs`. Zensical's live preview lacks strict mode, so `make docs-serve` runs the complete check before it serves. Local changes made while the preview is running need a fresh `make docs` check.

All 52 workspace mutation scenarios passed, including the eight guide faults. The uncached Linux `make check` passed with 97.9% aggregate coverage. Hosted CI will repeat the locked build on the draft branch.
