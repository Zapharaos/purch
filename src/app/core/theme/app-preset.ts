import { definePreset } from '@primeng/themes';
import Aura from '@primeng/themes/aura';

/**
 * Purch's PrimeNG theme: the Aura base preset with an explicit emerald primary
 * palette (Purch's identity — distinct from other apps built on this base, e.g.
 * flav's amber). The palette drives every primary-colored control across light
 * and dark modes; Aura already maps `primary.color` to `{primary.500}` (light) /
 * `{primary.400}` (dark), so overriding the ramp is enough to re-theme the whole
 * UI. Keep the focus-ring color in styles.scss in sync with `primary.500`.
 */
export const AppPreset = definePreset(Aura, {
  semantic: {
    primary: {
      50: '#ecfdf5',
      100: '#d1fae5',
      200: '#a7f3d0',
      300: '#6ee7b7',
      400: '#34d399',
      500: '#10b981',
      600: '#059669',
      700: '#047857',
      800: '#065f46',
      900: '#064e3b',
      950: '#022c22',
    },
  },
});
