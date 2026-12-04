import type { SourceFile } from './types';

// What the playground opens with, and what the Examples menu offers: a scratch main program, then
// the recipes under docs/examples, read at build time. go test checks every recipe's output, and
// hack/playground's TestEveryRecipeRuns checks that each one also passes under ixgo.

const recipes = import.meta.glob(
  '../../../../../docs/examples/{conversion,decoding,documents,encoding}/*/example_test.go',
  { query: '?raw', import: 'default', eager: true },
) as Record<string, string>;

// selfdecode calls codec.CustomUnmarshaler, a generic function. qexp does not export generic
// functions, so the recipe fails to load.
const unsupported = new Set(['decoding/selfdecode']);

export type Example = {
  /** "scratch", or the recipe's directory under docs/examples: "decoding/anchors". */
  id: string;
  title: string;
  /** One line from the file: the doc comment of its first Example function. */
  blurb: string;
  source: () => SourceFile;
};

const scratch = `package main

import (
	"fmt"
	"strings"

	"github.com/go-openapi/go-yaml/codec"
)

// Upper decodes a YAML string in upper case. go-yaml calls its UnmarshalText.
type Upper string

func (u *Upper) UnmarshalText(b []byte) error {
	*u = Upper(strings.ToUpper(string(b)))

	return nil
}

type Service struct {
	Name  Upper \`yaml:"name"\`
	Ports []int \`yaml:"ports"\`
}

const src = \`
name: api
ports: [80, 443]
\`

func main() {
	var s Service
	if err := codec.Unmarshal([]byte(src), &s); err != nil {
		fmt.Println(err)

		return
	}

	fmt.Printf("%+v\\n", s)
}
`;

// fileFor names the file the way yamlplay expects: a package main file is main.go, anything else an
// example_test.go.
export function fileFor(text: string): SourceFile {
  return { name: /^package\s+main\s*$/m.test(text) ? 'main.go' : 'example_test.go', text };
}

// blurbOf returns the first line of the doc comment above the file's first Example function, without
// the function's name: "Example decodes the bare..." becomes "Decodes the bare...".
export function blurbOf(text: string): string {
  const match = /((?:^\/\/.*\n)+)func Example/m.exec(text);
  if (!match) {
    return '';
  }

  const first = match[1].split('\n')[0].replace(/^\/\/\s*/, '').replace(/^Example\w*\s+/, '');

  return first.charAt(0).toUpperCase() + first.slice(1);
}

// tidy drops what the doc site needs and a reader does not: the SPDX header, and the
// "// snippet:name" and "// endsnippet:name" lines, at any indent, that the code shortcode cuts the
// recipe at.
export function tidy(text: string): string {
  return text
    .replace(/^(\/\/ SPDX-[^\n]*\n)+\n?/, '')
    .split('\n')
    .filter((line) => !/^\s*\/\/ (end)?snippet:\S+\s*$/.test(line))
    .join('\n')
    .replace(/\n{3,}/g, '\n\n');
}

function idOf(path: string): string {
  const m = /docs\/examples\/(.+)\/example_test\.go$/.exec(path);

  return m ? m[1] : path;
}

const recipeExamples: Example[] = Object.entries(recipes)
  .map(([path, text]) => ({ id: idOf(path), text }))
  .filter(({ id }) => !unsupported.has(id))
  .sort((a, b) => a.id.localeCompare(b.id))
  .map(({ id, text }) => ({
    id,
    title: id.replace('/', ' / '),
    blurb: blurbOf(text),
    source: () => fileFor(tidy(text)),
  }));

export const examples: Example[] = [
  {
    id: 'scratch',
    title: 'Scratch',
    blurb: 'A main program that decodes into a type with its own UnmarshalText.',
    source: () => fileFor(scratch),
  },
  ...recipeExamples,
];

export const firstExample = 'decoding/anchors';

export function exampleById(id: string): Example {
  return examples.find((e) => e.id === id) ?? examples[0];
}
