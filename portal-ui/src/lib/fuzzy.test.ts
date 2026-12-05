import { describe, expect, it } from 'vitest';

import { fuzzyMatch } from './fuzzy';

const ORANGE = 'Prusament PLA Prusa Orange';

describe('fuzzyMatch', () => {
  it('matches everything for an empty or blank query', () => {
    expect(fuzzyMatch('', ORANGE)).toBe(true);
    expect(fuzzyMatch('   ', ORANGE)).toBe(true);
    expect(fuzzyMatch('-/,', ORANGE)).toBe(true);
    expect(fuzzyMatch('', '')).toBe(true);
  });

  it('matches the start of words in any order, ignoring case', () => {
    expect(fuzzyMatch('orange pla prusa', ORANGE)).toBe(true);
    expect(fuzzyMatch('PLA', ORANGE)).toBe(true);
    expect(fuzzyMatch('pr or', ORANGE)).toBe(true);
    expect(fuzzyMatch('Orange', 'prusament pla prusa orange')).toBe(true);
  });

  it('needs every typed word to match', () => {
    expect(fuzzyMatch('orange petg', ORANGE)).toBe(false);
    expect(fuzzyMatch('pla black', ORANGE)).toBe(false);
  });

  it('forgives typos in longer words: "prsa ornge" finds Prusa Orange', () => {
    expect(fuzzyMatch('prsa ornge', ORANGE)).toBe(true);
    expect(fuzzyMatch('oragne', ORANGE)).toBe(true); // a swap counts as one edit
    expect(fuzzyMatch('prusamnet', ORANGE)).toBe(true);
    expect(fuzzyMatch('prusmaent', ORANGE)).toBe(true);
  });

  it('allows no typo in words of three letters or fewer', () => {
    expect(fuzzyMatch('pl', ORANGE)).toBe(true); // a prefix
    expect(fuzzyMatch('plx', ORANGE)).toBe(false);
    expect(fuzzyMatch('pal', ORANGE)).toBe(false);
  });

  it('allows one typo up to six letters and two beyond', () => {
    expect(fuzzyMatch('orxnge', ORANGE)).toBe(true); // 6 letters, 1 edit
    expect(fuzzyMatch('oxxnge', ORANGE)).toBe(false); // 6 letters, 2 edits
    expect(fuzzyMatch('prxsamxnt', ORANGE)).toBe(true); // 9 letters, 2 edits
    expect(fuzzyMatch('pxxsamxnt', ORANGE)).toBe(false); // 9 letters, 3 edits
  });

  it('finds a word of four letters or more inside a longer word', () => {
    expect(fuzzyMatch('ment', ORANGE)).toBe(true);
    expect(fuzzyMatch('ent', ORANGE)).toBe(false);
  });

  it('ignores accents and punctuation', () => {
    expect(fuzzyMatch('creme', 'Crème Brûlée PLA')).toBe(true);
    expect(fuzzyMatch('brûlée', 'Creme Brulee PLA')).toBe(true);
    expect(fuzzyMatch('pla-cf', 'PLA CF Black')).toBe(true);
  });

  it('matches numbers as words', () => {
    expect(fuzzyMatch('0.4', 'Nozzle 0.4 mm')).toBe(true);
    expect(fuzzyMatch('95a', 'TPU 95A')).toBe(true);
  });

  it('does not match unrelated text', () => {
    expect(fuzzyMatch('xyzzy', ORANGE)).toBe(false);
    expect(fuzzyMatch('pla', '')).toBe(false);
  });
});
