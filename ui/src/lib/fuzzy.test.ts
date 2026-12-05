import { describe, expect, it } from 'vitest';

import { fuzzyMatch } from './fuzzy';

const ORANGE = 'Prusament PLA Prusa Orange';

describe('fuzzyMatch', () => {
  it('matches everything for an empty query', () => {
    expect(fuzzyMatch('', ORANGE)).toBe(true);
    expect(fuzzyMatch('   ', ORANGE)).toBe(true);
    expect(fuzzyMatch('-- ,', '')).toBe(true);
  });

  it('matches words in any order', () => {
    expect(fuzzyMatch('orange pla prusa', ORANGE)).toBe(true);
    expect(fuzzyMatch('PLA prusament', ORANGE)).toBe(true);
  });

  it('matches the start of a word', () => {
    expect(fuzzyMatch('pru', ORANGE)).toBe(true);
    expect(fuzzyMatch('or', ORANGE)).toBe(true);
  });

  it('matches inside a word for four letters or more', () => {
    expect(fuzzyMatch('ment', ORANGE)).toBe(true);
    expect(fuzzyMatch('ent', ORANGE)).toBe(false);
  });

  it('forgives a typo or two in longer words', () => {
    expect(fuzzyMatch('prsa ornge', ORANGE)).toBe(true);
    expect(fuzzyMatch('oragne', ORANGE)).toBe(true);
    expect(fuzzyMatch('prusamnet', ORANGE)).toBe(true);
    expect(fuzzyMatch('prasumint', ORANGE)).toBe(false);
  });

  it('holds short words to the letter', () => {
    expect(fuzzyMatch('abs', 'PETG Black')).toBe(false);
    expect(fuzzyMatch('pla', 'PETG Black')).toBe(false);
    expect(fuzzyMatch('pet', 'PETG Black')).toBe(true);
  });

  it('needs every typed word to match', () => {
    expect(fuzzyMatch('orange petg', ORANGE)).toBe(false);
    expect(fuzzyMatch('galaxy', ORANGE)).toBe(false);
  });

  it('ignores case, accents and punctuation', () => {
    expect(fuzzyMatch('CAFE', 'Filament Café-Brown')).toBe(true);
    expect(fuzzyMatch('café', 'cafe brown')).toBe(true);
    expect(fuzzyMatch('pla/orange', ORANGE)).toBe(true);
  });

  it('matches digits as words', () => {
    expect(fuzzyMatch('1.75', 'PLA 1.75 mm')).toBe(true);
    expect(fuzzyMatch('285', 'PLA 1.75 mm')).toBe(false);
  });
});
