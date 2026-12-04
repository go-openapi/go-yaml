import { describe, expect, it } from 'vitest';
import { documentLabel, documentText, fileLine, segments } from './documents';
import type { YamlDocument } from './types';

const doc = (from: number, line: number): YamlDocument => ({ name: 'src', line, from, tokens: [] });

describe('segments', () => {
  it('cuts the text into spans and the text between them', () => {
    const got = segments('a: 1 # c', [
      { class: 'key', from: 0, to: 1 },
      { class: 'indicator', from: 1, to: 2 },
      { class: 'integer', from: 3, to: 4 },
      { class: 'comment', from: 5, to: 8 },
    ]);

    expect(got.map((s) => [s.text, s.class ?? ''])).toEqual([
      ['a', 'key'],
      [':', 'indicator'],
      [' ', ''],
      ['1', 'integer'],
      [' ', ''],
      ['# c', 'comment'],
    ]);
    expect(got.map((s) => s.text).join('')).toBe('a: 1 # c');
  });

  it('drops a span that overlaps the one before it', () => {
    const got = segments('abc', [
      { class: 'key', from: 0, to: 2 },
      { class: 'string', from: 1, to: 3 },
    ]);

    expect(got.map((s) => s.text)).toEqual(['ab', 'c']);
  });
});

describe('documentText', () => {
  it('cuts the document up to the closing backquote', () => {
    const source = 'const src = `a: 1\nb: 2`\n';

    expect(documentText(source, doc(13, 1))).toBe('a: 1\nb: 2');
  });
});

describe('fileLine', () => {
  it('counts from the line of the opening backquote', () => {
    expect(fileLine(doc(0, 24), 1)).toBe(24);
    expect(fileLine(doc(0, 24), 5)).toBe(28);
  });
});

describe('documentLabel', () => {
  it('names the constant and its line', () => {
    expect(documentLabel(doc(0, 17))).toBe('src (line 17)');
  });
});
