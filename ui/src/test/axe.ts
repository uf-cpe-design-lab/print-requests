import axe from 'axe-core';

/**
 * Runs axe over a rendered element and fails with what it found. The same
 * helper as the library's own (packages/svelte/src/test/axe.ts), run in jsdom.
 *
 * A component test renders one subtree and not a document, so the rules that
 * judge a whole page do not apply. Two rules are off: `region`, since a
 * landmark is the page's job, and `color-contrast`, which measures what a
 * browser painted and jsdom paints nothing.
 */
export const expectNoViolations = async (element: Element): Promise<void> => {
  const { violations } = await axe.run(element, {
    rules: { region: { enabled: false }, 'color-contrast': { enabled: false } },
  });
  if (violations.length === 0) return;

  const report = violations
    .map((violation) => {
      const nodes = violation.nodes.map((node) => `      ${node.target.join(' ')}`).join('\n');
      return `  ${violation.id} (${violation.impact ?? 'unknown'}): ${violation.help}\n${nodes}`;
    })
    .join('\n');

  throw new Error(`axe found ${String(violations.length)} violation(s):\n${report}`);
};
