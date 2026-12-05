// The English texts of the components copied from Prusa's library, until
// the library publishes them (see README.md in this folder). The library's
// own t() would draw these keys as themselves, since its catalogue lacks
// them, so the copies read from this table instead.
const MESSAGES: Record<string, string> = {
  'primitives.materialArt.filament': 'Filament',
  'primitives.materialArt.resin': 'Resin',
  'primitives.materialPill.ordered': '{order}. {name}',
  'primitives.materialPill.typed': '{label}, {type}',
  'primitives.materialSwatch.colour': 'Filament colour',
  'primitives.materialSwatch.noColour': 'No colour recorded',
  'primitives.materialSwatch.photo': 'Photo of {name}',
  'primitives.materialSwatch.noPhoto': 'No photo',
  'primitives.modelViewer.empty': 'The model has no faces to show.',
  'primitives.modelViewer.hint': 'Drag to turn, scroll or pinch to zoom.',
  'primitives.modelViewer.loading': 'Reading the model',
  'primitives.modelViewer.reset': 'Reset the view',
  'primitives.modelViewer.unavailable': 'This browser cannot show the model in 3D.',
  'primitives.modelViewer.viewer': '3D view',
};

/** One text, with its {named} parts filled in. An unknown key is drawn as itself. */
export const t = (key: string, params: Record<string, string | number | undefined> = {}): string =>
  (MESSAGES[key] ?? key).replace(/\{(\w+)\}/g, (whole, name: string) =>
    params[name] === undefined ? whole : String(params[name]),
  );
