import type { SourceFile } from './types';
import { snippetsOf } from './tutorial';

// What the playground opens with, and what the Examples menu offers: a scratch main program, the
// recipes under docs/examples, and a snippet per tutorial section, all read at build time. go test checks every recipe's output, and
// hack/playground's TestEveryRecipeRuns checks that each one also passes under ixgo.

const recipes = import.meta.glob(
  '../../../../../docs/examples/{conversion,decoding,documents,encoding}/*/example_test.go',
  { query: '?raw', import: 'default', eager: true },
) as Record<string, string>;

const tutorialFiles = import.meta.glob('../../../../../docs/examples/tutorial/*/example_test.go', {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>;

const tutorialData = import.meta.glob('../../../../../docs/examples/tutorial/*/testdata/*', {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>;

// The tutorial pages, in the order the doc site lists them.
export const tutorialPages = ['basic', 'intermediate', 'advanced', 'more', 'bestiary'];

// selfdecode calls codec.CustomUnmarshaler, a generic function. qexp does not export generic
// functions, so the recipe fails to load.
const unsupported = new Set(['decoding/selfdecode']);

export type Example = {
  /** "scratch", or the recipe's directory under docs/examples: "decoding/anchors". */
  id: string;
  title: string;
  /** The heading the Examples menu lists it under. */
  group: string;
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
    group: 'Recipes',
    blurb: blurbOf(text),
    source: () => fileFor(tidy(text)),
  }));

// Each tutorial Example becomes a snippet of its own; see tutorial.ts.
const tutorialExamples: Example[] = tutorialPages.flatMap((page) => {
  const dir = `/docs/examples/tutorial/${page}/`;
  const entry = Object.entries(tutorialFiles).find(([path]) => path.endsWith(`${dir}example_test.go`));
  if (!entry) {
    return [];
  }
  const testdata: Record<string, string> = {};
  for (const [path, text] of Object.entries(tutorialData)) {
    const at = path.indexOf(`${dir}testdata/`);
    if (at >= 0) {
      testdata[path.slice(at + dir.length)] = text;
    }
  }

  return snippetsOf(page, entry[1], testdata).map((snippet) => ({
    id: snippet.id,
    title: `${page} / ${snippet.id.slice(snippet.id.lastIndexOf('/') + 1)}`,
    group: `Tutorial: ${page}`,
    blurb: blurbOf(`${snippet.doc}func Example`),
    source: () => fileFor(snippet.text),
  }));
});

export const examples: Example[] = [
  {
    id: 'scratch',
    title: 'Scratch',
    group: '',
    blurb: 'A main program that decodes into a type with its own UnmarshalText.',
    source: () => fileFor(scratch),
  },
  ...recipeExamples,
  ...tutorialExamples,
];

export const firstExample = 'decoding/anchors';

export function exampleById(id: string): Example {
  return examples.find((e) => e.id === id) ?? examples[0];
}
