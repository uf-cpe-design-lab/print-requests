import type { ClassValue } from 'svelte/elements';

export interface MaterialArtProps {
  /**
   * The material's class: `SLA` draws a resin bottle, anything else a filament
   * spool. `FFF` by default.
   */
  materialClass?: string | undefined;
  /**
   * The material's colour as CSS, such as `#fa6831` or `#fa6831ff`. The parts
   * of the drawing in the material's colour take it. Without one they take
   * the theme's muted text colour.
   */
  colorRgba?: string | undefined;
  /**
   * The accessible name, such as the material's name. Without one the drawing
   * is named by its kind, Filament or Resin.
   */
  label?: string | undefined;
  /**
   * What the drawing sits on. `theme` follows the theme: dark outlines in the
   * light theme, light grey ones in the dark theme. `light` keeps the dark
   * outlines in both, for a drawing on a surface that stays white, such as a
   * photo's box. `theme` by default.
   */
  surface?: 'theme' | 'light' | undefined;
  /** Size the drawing with it, such as `size-24`. */
  class?: ClassValue | undefined;
}
