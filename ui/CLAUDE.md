# UI conventions

Angular 21, standalone, **zoneless**, signals. PrimeNG 21 (`AppPreset` in `@core/theme/app-preset`: Aura with an emerald
palette), Tailwind CSS 3, `@ngx-translate`.

## Components

- Standalone, `ChangeDetectionStrategy.OnPush`, state in **signals**.
- One component = one `.ts` and one `.html` (`templateUrl`), no inline template. PrimeNG-specific `styles` stay inline.
- Import through the `@core`, `@shared`, `@pages` and `@environments` aliases.
- Never edit `src/app/core/api/` by hand: it is the generated OpenAPI client.
- No hard-coded text: every key goes in both `en.json` (default language) and `fr.json`.
- Errors: `apiErrorMessage(translate, err)` (`@core/i18n/error-message`) and PrimeNG toasts. Deletions go through
  `ConfirmationService`.
- A new external script, font, image host or API needs a change to the Content-Security-Policy in `server.mjs`.

## Form controls are always `small`

Every form control, filter and action bar uses the `small` size, open panels (`p-select`, `p-multiselect`) included. One
control of another size breaks the alignment.

| Control | How |
|---|---|
| `input`, `textarea` | `pInputText` / `pTextarea` with `pSize="small"` |
| `p-select`, `p-multiselect`, `p-button` | `size="small"` |
| `p-inputnumber` | no `size`: `[inputStyleClass]="'w-full !py-1.5 !text-sm'"` |
| `p-datepicker` | `[inputStyleClass]="'!py-1.5 !text-sm'"` and `styleClass="w-full"` |
| `app-combobox` | already small |

Field labels: `class="text-xs font-medium uppercase tracking-wide text-surface-500"`. In form grids, controls take the full
width (`styleClass="w-full"`, or `class="w-full"` on native ones).

## Form layout

- Top: back link and title only, no buttons.
- Bottom: `<div class="flex justify-end gap-2">` with Cancel (secondary, text) then Save (submit).
- Every reference field (category, tags, brand, platform, cashbacker, payment methods) is an `app-combobox` (type to create),
  never a `p-select`. Names become ids on save: `createReference` for the private ones, `resolveSharedReference` for the
  shared ones.
