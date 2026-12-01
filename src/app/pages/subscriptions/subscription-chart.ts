/** Theme colours for Chart.js, read from the Aura CSS variables (same approach as analytics). */
export function readChartPalette() {
  const cs = getComputedStyle(document.documentElement);
  const read = (name: string, fallback: string) => cs.getPropertyValue(name).trim() || fallback;
  const primary = read('--p-primary-color', '#10b981');
  const alpha = (c: string, a: string) => (/^#[0-9a-fA-F]{6}$/.test(c) ? c + a : c);
  return {
    primary,
    fill: alpha(primary, '33'),
    bar: alpha(primary, 'cc'),
    muted: read('--p-text-muted-color', '#94a3b8'),
    grid: read('--p-content-border-color', 'rgba(148,163,184,0.25)'),
  };
}

/** Chart.js responsive container styles, shared by the subscription pages. */
export const CHART_HOST_STYLES = `
  :host ::ng-deep p-chart {
    display: block;
    position: absolute !important;
    inset: 0;
  }
  :host ::ng-deep p-chart canvas {
    display: block;
  }
`;
