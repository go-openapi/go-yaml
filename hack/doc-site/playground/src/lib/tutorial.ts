// The tutorial's examples print what go-yaml reads from a testdata file, through the internal package
// docs/examples/tutorial/internal/answer. The playground cannot load either, so snippetsOf turns each
// Example into a file of its own: the YAML in a raw-string const, answer's printing inlined, and the
// Example with its "// Output:" comment, still checked.

/** One tutorial section, as the playground opens it. */
export type Snippet = {
  /** "tutorial/basic/mapping" for Example_mapping in tutorial/basic. */
  id: string;
  page: string;
  name: string;
  /** The Example's doc comment, "//" lines included. */
  doc: string;
  text: string;
};

// An Example the tutorial writes: its doc comment, one call to answer.Print or answer.PrintDocuments on
// a testdata file with optional parser options, then its Output block.
const example =
  /((?:^\/\/.*\n)+)func (Example\w*)\(\) \{\n\tanswer\.(Print|PrintDocuments)\("(testdata\/[^"]+)"(?:, (.*))?\)\n\n(\t\/\/ (?:Output|Unordered output):\n(?:\t\/\/.*\n)*)\}\n/gm;

const printJSON = `// printJSON converts src with codec.ToJSON and prints the JSON indented by two spaces, or the error that
// stops the conversion. The tutorial's answer.Print does the same with a file.
func printJSON(src string, opts ...parser.Option) {
	j, err := codec.ToJSON([]byte(src), opts...)
	if err != nil {
		fmt.Println(err)

		return
	}
	var out bytes.Buffer
	if err := json.Indent(&out, j, "", "  "); err != nil {
		fmt.Println(err)

		return
	}
	fmt.Println(out.String())
}
`;

const printDocuments = `// printDocuments prints the JSON of each document of the stream src under a "# document N" line, as
// the tutorial's answer.PrintDocuments does.
func printDocuments(src string, opts ...parser.Option) {
	file, err := parser.ParseBytes([]byte(src), opts...)
	if err != nil {
		fmt.Println(err)

		return
	}
	for i, doc := range file.Docs {
		fmt.Printf("# document %d\\n", i+1)
		printJSON(doc.String(), opts...)
	}
}
`;

// snippetsOf builds one snippet per Example of a tutorial page. page is the page's directory under
// docs/examples/tutorial; testdata maps "testdata/name.yaml" to the file's text.
export function snippetsOf(page: string, text: string, testdata: Record<string, string>): Snippet[] {
  const out: Snippet[] = [];
  for (const m of text.matchAll(example)) {
    const [, doc, name, call, path, opts, output] = m;
    const yaml = testdata[path];
    if (yaml === undefined || yaml.includes('`')) {
      continue;
    }
    const args = opts ? `src, ${opts}` : 'src';
    const body = call === 'Print' ? `printJSON(${args})` : `printDocuments(${args})`;

    const file = [
      `package ${page}_test`,
      '',
      'import (',
      '\t"bytes"',
      '\t"encoding/json"',
      '\t"fmt"',
      '',
      '\t"github.com/go-openapi/go-yaml/codec"',
      '\t"github.com/go-openapi/go-yaml/parser"',
      ')',
      '',
      `// src is ${path}, the YAML of this tutorial section.`,
      `const src = \`${yaml}\``,
      '',
      `${doc}func ${name}() {`,
      `\t${body}`,
      '',
      `${output}}`,
      '',
      printJSON,
      ...(call === 'PrintDocuments' ? ['', printDocuments] : []),
    ].join('\n');

    out.push({ id: `tutorial/${page}/${name.replace(/^Example_?/, '') || page}`, page, name, doc, text: file });
  }

  return out;
}
