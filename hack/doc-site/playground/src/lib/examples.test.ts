import { describe, expect, it } from 'vitest';
import { blurbOf, exampleById, examples, fileFor, firstExample, tidy } from './examples';

describe('examples', () => {
  it('offers each one exactly once, and finds it again by id', () => {
    const ids = examples.map((e) => e.id);
    expect(new Set(ids).size).toBe(ids.length);

    for (const example of examples) {
      expect(exampleById(example.id)).toBe(example);
    }
  });

  // The scratch program; 22 recipe files under docs/examples, less selfdecode; and one entry per tutorial
  // Example: 7 + 17 + 15 + 1 + 48.
  it('carries the scratch program, 21 recipes and 88 tutorial sections', () => {
    expect(examples[0].id).toBe('scratch');
    expect(examples.filter((e) => e.group === 'Recipes')).toHaveLength(21);
    expect(examples.filter((e) => e.group.startsWith('Tutorial: '))).toHaveLength(88);
    expect(examples).toHaveLength(110);
    expect(examples.map((e) => e.id)).not.toContain('decoding/selfdecode');
  });

  it('lists each group in one run, so the menu shows each heading once', () => {
    const seen = new Set<string>();
    examples.forEach((e, i) => {
      if (i > 0 && e.group !== examples[i - 1].group) {
        expect(seen.has(e.group), e.group).toBe(false);
      }
      seen.add(e.group);
    });
  });

  it('gives every recipe a blurb and an Example function', () => {
    for (const example of examples.slice(1)) {
      const file = example.source();
      expect(file.name, example.id).toBe('example_test.go');
      expect(file.text, example.id).toMatch(/^func Example/m);
      expect(example.blurb, example.id).not.toBe('');
    }
  });

  it('opens on a recipe that exists', () => {
    expect(exampleById(firstExample).id).toBe(firstExample);
  });

  it('falls back to the first entry on an unknown id', () => {
    expect(exampleById('nope')).toBe(examples[0]);
  });
});

describe('fileFor', () => {
  it('names a package main file main.go', () => {
    expect(fileFor('package main\n\nfunc main() {}\n').name).toBe('main.go');
  });

  it('names any other package example_test.go', () => {
    expect(fileFor('package anchors_test\n').name).toBe('example_test.go');
    expect(fileFor('package mainly\n').name).toBe('example_test.go');
  });
});

describe('tidy', () => {
  it('drops the SPDX header and the snippet markers, and keeps one blank line between blocks', () => {
    const text = [
      '// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers',
      '// SPDX-License-Identifier: Apache-2.0',
      '',
      'package x_test',
      '',
      '// snippet:types',
      'type T struct{}',
      '',
      '// endsnippet:types',
      '',
      '// Example runs.',
      'func Example() {}',
      '',
    ].join('\n');

    expect(tidy(text)).toBe('package x_test\n\ntype T struct{}\n\n// Example runs.\nfunc Example() {}\n');
  });

  it('keeps every recipe free of markers', () => {
    for (const example of examples.slice(1)) {
      expect(example.source().text, example.id).not.toMatch(/SPDX-|snippet:/);
    }
  });
});

describe('blurbOf', () => {
  it('drops the function name from the first comment line', () => {
    const text = 'package x\n\n// Example_merge decodes "<<".\n// More.\nfunc Example_merge() {}\n';
    expect(blurbOf(text)).toBe('Decodes "<<".');
  });

  it('returns nothing for a file without an Example', () => {
    expect(blurbOf('package x\n\nfunc F() {}\n')).toBe('');
  });
});
