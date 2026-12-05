import type { Snippet } from 'svelte';
import type { ClassValue } from 'svelte/elements';

import type { SwatchMaterial } from '../material-swatch';

/** What the pill needs of a filament: the swatch's fields and its type. */
export interface PillMaterial extends SwatchMaterial {
  /** The material type, such as `PLA` or `PETG`, drawn as a small badge. */
  type?: string | undefined;
}

export type MaterialPillSize = 'sm' | 'md';

/**
 * The pill's corners: `badge` takes the corners of a badge, `round` makes
 * both ends fully round.
 */
export type MaterialPillShape = 'badge' | 'round';

/** What a `child` snippet spreads onto its own element. */
export interface MaterialPillPressProps {
  class: ClassValue;
  'aria-label': string;
  'aria-pressed'?: boolean;
  disabled?: boolean;
  'data-slot': 'material-pill';
}

interface MaterialPillBaseProps {
  /**
   * The address of a photo of the filament. It shows in a tooltip while the
   * pill, not only its swatch, is hovered or focused.
   */
  photo?: string | undefined;
  /**
   * A place in an ordered choice, such as 1 for the first choice and 2 for
   * the first backup, drawn before the swatch.
   */
  order?: number | undefined;
  /** `md` by default. */
  size?: MaterialPillSize | undefined;
  /** `badge` by default. */
  shape?: MaterialPillShape | undefined;
  /** A pill with an onclick is a toggle button; without one it is static. */
  onclick?: (() => void) | undefined;
  /** Button: `aria-pressed`. */
  selected?: boolean | undefined;
  /** Button: the pill cannot be pressed. */
  disabled?: boolean | undefined;
  /**
   * Draws the pill's own element in place of the default button, so a caller
   * can render a link or a router link with the pill's look and name. The
   * snippet gets the props to spread and the pill's content to render.
   */
  child?:
    Snippet<[{ props: MaterialPillPressProps; content: Snippet }]> | undefined;
  class?: ClassValue | undefined;
}

/**
 * A pill of a material, which draws its swatch, or an entry with no swatch,
 * such as "No preference", which needs no material but a label.
 */
export type MaterialPillProps = MaterialPillBaseProps &
  (
    | {
        material: PillMaterial;
        /** The text the pill shows, when it is not the material's name. */
        label?: string | undefined;
        /** False draws no swatch. True by default. */
        swatch?: boolean | undefined;
      }
    | {
        material?: undefined;
        /** The text of an entry that stands for no material in particular. */
        label: string;
        /** An entry with no material draws no swatch. */
        swatch: false;
      }
  );
