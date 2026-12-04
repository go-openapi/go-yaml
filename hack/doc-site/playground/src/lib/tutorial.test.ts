import { describe, expect, it } from 'vitest';
import { snippetsOf } from './tutorial';

const page = `package basic_test

import (
	"github.com/go-openapi/go-yaml/docs/examples/tutorial/internal/answer"
	"github.com/go-openapi/go-yaml/parser"
)

// Example_mapping prints a mapping.
func Example_mapping() {
	answer.Print("testdata/mapping.yaml")

	// Output:
	// {
	//   "a": 1
	// }
}

// Example_octal reads 010 as YAML 1.1 does.
func Example_octal() {
	answer.Print("testdata/octal.yaml", parser.WithYAMLVersion(parser.YAML11))

	// Output:
	// 8
}

// Example_stream prints each document.
func Example_stream() {
	answer.PrintDocuments("testdata/stream.yaml")

	// Output:
	// # document 1
	// 1
}

// Example_missing reads a file the page does not hold.
func Example_missing() {
	answer.Print("testdata/missing.yaml")

	// Output:
	// nothing
}
`;

const testdata = {
  'testdata/mapping.yaml': 'a: 1\n',
  'testdata/octal.yaml': '010\n',
  'testdata/stream.yaml': '1\n',
};

describe('snippetsOf', () => {
  const snippets = snippetsOf('basic', page, testdata);

  it('builds one snippet per Example whose testdata exists', () => {
    expect(snippets.map((s) => s.id)).toEqual(['tutorial/basic/mapping', 'tutorial/basic/octal', 'tutorial/basic/stream']);
  });

  it('puts the YAML in a raw-string const and keeps the doc comment and the Output block', () => {
    const text = snippets[0].text;

    expect(text).toMatch(/^package basic_test\n/);
    expect(text).toContain('const src = `a: 1\n`');
    expect(text).toContain('// Example_mapping prints a mapping.\nfunc Example_mapping() {\n\tprintJSON(src)\n');
    expect(text).toContain('\t// Output:\n\t// {\n\t//   "a": 1\n\t// }\n}\n');
    expect(text).not.toContain('internal/answer');
    expect(text).not.toContain('printDocuments');
  });

  it('passes the parser options through', () => {
    expect(snippets[1].text).toContain('\tprintJSON(src, parser.WithYAMLVersion(parser.YAML11))\n');
  });

  it('adds printDocuments only where an Example calls it', () => {
    expect(snippets[2].text).toContain('\tprintDocuments(src)\n');
    expect(snippets[2].text).toContain('func printDocuments(src string');
  });
});
