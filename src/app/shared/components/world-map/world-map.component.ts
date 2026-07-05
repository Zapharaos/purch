import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  effect,
  ElementRef,
  inject,
  input,
  OnDestroy,
  viewChild,
} from '@angular/core';
import * as L from 'leaflet';

import { ThemeService } from '@core/theme/theme.service';
import { COUNTRY_CENTROIDS, countryName, flagUrl } from '@shared/utils/country';

const TILE_TEMPLATE = (style: 'light_all' | 'dark_all') =>
  `https://{s}.basemaps.cartocdn.com/${style}/{z}/{x}/{y}{r}.png`;

const ATTRIBUTION = '&copy; OpenStreetMap contributors &copy; CARTO';

/**
 * Real interactive world map (Leaflet + CARTO basemaps — no API key). Renders a
 * pin per session country and reacts to the app theme (light/dark basemaps).
 */
@Component({
  selector: 'app-world-map',
  imports: [],
  host: { class: 'block' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div
      #map
      class="w-full h-[28rem] rounded-xl overflow-hidden border border-surface-200 dark:border-surface-800 z-0"></div>
  `,
})
export class WorldMapComponent implements OnDestroy {
  private readonly theme = inject(ThemeService);

  readonly countries = input<string[]>([]);
  readonly lang = input<string>('fr');

  private readonly mapEl = viewChild.required<ElementRef<HTMLElement>>('map');

  private map?: L.Map;
  private tiles?: L.TileLayer;
  private markers = L.layerGroup();
  private resizeObs?: ResizeObserver;

  constructor() {
    afterNextRender(() => {
      const el = this.mapEl().nativeElement;
      this.map = L.map(el, {
        zoomControl: true,
        attributionControl: true,
        worldCopyJump: true,
        minZoom: 1,
        maxZoom: 12,
        scrollWheelZoom: false, // avoid hijacking page scroll; wheel-zoom on focus
      }).setView([25, 5], 2);

      this.markers.addTo(this.map);
      this.applyTiles();
      this.renderMarkers();

      // The container is often sized after init (flex layout, card mount,
      // responsive changes). Keep Leaflet's size in sync so tiles fill it.
      this.resizeObs = new ResizeObserver(() => this.map?.invalidateSize());
      this.resizeObs.observe(el);
    });

    // Swap basemap when the theme flips.
    effect(() => {
      this.theme.isDark();
      if (this.map) {
        this.applyTiles();
      }
    });

    // Redraw pins when sessions / language change.
    effect(() => {
      this.countries();
      this.lang();
      if (this.map) {
        this.renderMarkers();
      }
    });
  }

  private applyTiles(): void {
    if (!this.map) {
      return;
    }
    if (this.tiles) {
      this.map.removeLayer(this.tiles);
    }
    const style = this.theme.isDark() ? 'dark_all' : 'light_all';
    this.tiles = L.tileLayer(TILE_TEMPLATE(style), {
      subdomains: 'abcd',
      maxZoom: 19,
      attribution: ATTRIBUTION,
    }).addTo(this.map);
  }

  private renderMarkers(): void {
    if (!this.map) {
      return;
    }
    this.markers.clearLayers();

    const seen = new Set<string>();
    const points: L.LatLngTuple[] = [];

    for (const raw of this.countries()) {
      const code = raw?.toUpperCase();
      if (!code || seen.has(code)) {
        continue;
      }
      seen.add(code);
      const centroid = COUNTRY_CENTROIDS[code];
      if (!centroid) {
        continue;
      }
      const [lon, lat] = centroid;
      const name = countryName(code, this.lang());
      const flag = flagUrl(code, '40x30');
      const icon = L.divIcon({
        className: 'lf-pin-wrap',
        html: '<span class="lf-pin"></span>',
        iconSize: [16, 16],
        iconAnchor: [8, 8],
      });
      L.marker([lat, lon], { icon, title: name })
        .bindPopup(
          `<div class="lf-popup">${flag ? `<img src="${flag}" width="22" height="16" alt="" />` : ''}<span>${name}</span></div>`,
        )
        .addTo(this.markers);
      points.push([lat, lon]);
    }

    if (points.length === 1) {
      this.map.setView(points[0], 4);
    } else if (points.length > 1) {
      this.map.fitBounds(L.latLngBounds(points).pad(0.4));
    }
  }

  ngOnDestroy(): void {
    this.resizeObs?.disconnect();
    this.map?.remove();
    this.map = undefined;
  }
}
