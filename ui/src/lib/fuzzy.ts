// A forgiving search for short lists such as materials: every word typed has
// to match some word of the text, in any order, as the start of that word or
// with a typo or two. "orange pla prusa" finds "Prusament PLA Prusa Orange",
// and so does "prsa ornge".

const words = (text: string): string[] =>
  text
    .toLowerCase()
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .split(/[^a-z0-9]+/)
    .filter(Boolean);

/** The edits between two words, a swap of two letters counting as one, giving up past `limit`. */
const distance = (a: string, b: string, limit: number): number => {
  if (Math.abs(a.length - b.length) > limit) return limit + 1;
  let before: number[] = [];
  let previous = Array.from({ length: b.length + 1 }, (_, i) => i);
  for (let i = 1; i <= a.length; i++) {
    const current = [i];
    let best = i;
    for (let j = 1; j <= b.length; j++) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1;
      let value = Math.min(previous[j]! + 1, current[j - 1]! + 1, previous[j - 1]! + cost);
      if (i > 1 && j > 1 && a[i - 1] === b[j - 2] && a[i - 2] === b[j - 1]) value = Math.min(value, before[j - 2]! + 1);
      current.push(value);
      best = Math.min(best, value);
    }
    if (best > limit) return limit + 1;
    before = previous;
    previous = current;
  }

  return previous[b.length]!;
};

/** How far a typed word may be from a word of the text. */
const allowed = (word: string): number => (word.length <= 3 ? 0 : word.length <= 6 ? 1 : 2);

const matchesWord = (typed: string, candidates: string[]): boolean =>
  candidates.some(
    (word) =>
      word.startsWith(typed) ||
      (typed.length > 3 && word.includes(typed)) ||
      distance(typed, word.slice(0, Math.max(typed.length, Math.min(word.length, typed.length + 1))), allowed(typed)) <=
        allowed(typed) ||
      distance(typed, word, allowed(typed)) <= allowed(typed),
  );

/** Whether the text matches what was typed. An empty query matches everything. */
export const fuzzyMatch = (query: string, text: string): boolean => {
  const typed = words(query);
  if (typed.length === 0) return true;
  const candidates = words(text);

  return typed.every((word) => matchesWord(word, candidates));
};
