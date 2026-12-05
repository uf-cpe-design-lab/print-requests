import type { ClassValue } from 'svelte/elements';

/** What the swatch needs of a filament, and nothing more. */
export interface SwatchMaterial {
  name: string;
  /** `#RRGGBB`. A value from data, so it reaches the DOM through `style`, never a class. */
  colorRgba?: string | undefined;
  colorName?: string | undefined;
}

export interface MaterialSwatchProps {
  material: SwatchMaterial;
  /**
   * The address of a photo of the filament. When set, the photo shows in a
   * tooltip while the swatch is hovered or focused.
   */
  photo?: string | undefined;
  /**
   * Whether the swatch takes keyboard focus to show its photo. True by
   * default. Set it to false when the swatch sits inside a button or a link:
   * the parent holds the focus, and the photo shows on hover alone, so no
   * focusable element sits inside another.
   */
  focusable?: boolean | undefined;
  /** The box's size, from the caller. */
  class?: ClassValue | undefined;
}
