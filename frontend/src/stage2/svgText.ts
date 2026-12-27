const ELLIPSIS = '…';
const ELLIPSIS_UNITS = 2;

/**
 * Return visual width units for a single Unicode code point:
 * fullwidth / CJK / wide symbols = 2, zero-width joiners/variation selectors = 0,
 * halfwidth ASCII = 1.
 */
export function charVisualWidth(ch: string): number {
  const cp = ch.codePointAt(0);
  if (cp === undefined) return 0;

  if (cp === 0x200d || (cp >= 0xfe00 && cp <= 0xfe0f)) {
    return 0;
  }

  if (
    (cp >= 0x1100 && cp <= 0x115f) ||
    (cp >= 0x231a && cp <= 0x231b) ||
    (cp >= 0x2329 && cp <= 0x232a) ||
    (cp >= 0x23e9 && cp <= 0x23f3) ||
    (cp >= 0x23f8 && cp <= 0x23fa) ||
    (cp >= 0x25fd && cp <= 0x25fe) ||
    (cp >= 0x2600 && cp <= 0x27bf) ||
    (cp >= 0x2e80 && cp <= 0x303e) ||
    (cp >= 0x3040 && cp <= 0x3247) ||
    (cp >= 0x3250 && cp <= 0x4dbf) ||
    (cp >= 0x4e00 && cp <= 0xa4cf) ||
    (cp >= 0xa960 && cp <= 0xa97f) ||
    (cp >= 0xac00 && cp <= 0xd7a3) ||
    (cp >= 0xf900 && cp <= 0xfaff) ||
    (cp >= 0xfe10 && cp <= 0xfe19) ||
    (cp >= 0xfe30 && cp <= 0xfe6b) ||
    (cp >= 0xff01 && cp <= 0xff60) ||
    (cp >= 0xffe0 && cp <= 0xffe6) ||
    (cp >= 0x1f000 && cp <= 0x1faff) ||
    (cp >= 0x20000 && cp <= 0x3fffd)
  ) {
    return 2;
  }

  return 1;
}

/**
 * Truncate text by visual width units (CJK/fullwidth = 2, ASCII = 1),
 * iterating by Unicode code points to avoid splitting surrogate pairs.
 */
export function truncateByVisualWidth(text: string, maxUnits: number): string {
  if (!text || maxUnits <= 0) return '';

  const chars = Array.from(text);
  let total = 0;
  for (const ch of chars) {
    total += charVisualWidth(ch);
  }
  if (total <= maxUnits) {
    return text;
  }

  const budget = Math.max(0, maxUnits - ELLIPSIS_UNITS);
  let acc = 0;
  let out = '';
  for (const ch of chars) {
    const w = charVisualWidth(ch);
    if (acc + w > budget) {
      break;
    }
    out += ch;
    acc += w;
  }
  return `${out}${ELLIPSIS}`;
}
