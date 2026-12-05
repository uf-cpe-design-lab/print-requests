import type { ClassValue } from 'svelte/elements';

/** A colour as three numbers from 0 to 1. */
export type ViewerRgb = readonly [number, number, number];

/** What ModelViewer draws: one model, in parts of their own colour. */
export interface ViewerMesh {
  /** x, y and z in millimetres, z up. */
  readonly vertices: readonly number[];
  /** Three vertex indices a triangle. */
  readonly triangles: readonly number[];
  /**
   * How many triangles each part has, in order, with its colour as RGB from
   * 0 to 1. A part with no colour takes the viewer's `colour`, or the muted
   * foreground of the theme.
   */
  readonly parts: readonly {
    readonly triangles: number;
    readonly colour?: ViewerRgb | undefined;
  }[];
}

export interface ModelViewerProps {
  /** The model. Undefined while it is read, with `loading`. */
  mesh?: ViewerMesh | undefined;
  /** What the picture shows, for a screen reader, such as the file's name. */
  label: string;
  /**
   * A CSS colour that tints every part without a colour of its own, such as
   * the chosen filament's. A very dark colour is lifted toward grey so the
   * form still shows.
   */
  colour?: string | undefined;
  /** The model is being read: a skeleton stands in its place. */
  loading?: boolean | undefined;
  /** Why the model cannot be shown, in place of the picture. */
  error?: string | undefined;
  /** Called when the browser cannot draw in 3D. */
  onunavailable?: (() => void) | undefined;
  /** Size the box with it, such as `h-48 w-full`. */
  class?: ClassValue | undefined;
}
