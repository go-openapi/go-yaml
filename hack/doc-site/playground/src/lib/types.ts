import { isBaseEnvelope, type BaseEnvelope } from '@go-openapi/playground/core';

// The Go file the reader edits. name is what yamlplay sees under /src: main.go for package main,
// example_test.go otherwise.
export type SourceFile = {
  name: string;
  text: string;
};

// An error with its position in the file, when it has one. See hack/playground/run.Problem.
export type Problem = {
  message: string;
  line?: number;
  col?: number;
  /** The lines of source around a YAML error, drawn by errors.FormatError. */
  window?: string;
};

// The offsets below count UTF-16 code units, as JavaScript strings do, from the document's first
// character. Add YamlDocument.from to place them in the Go file.

/** One token as go-yaml's scanner cut it. See hack/playground/run.Token. */
export type YamlToken = {
  type: string;
  value: string;
  line: number;
  col: number;
  from: number;
  to: number;
};

/** One node of the parse. See hack/playground/run.Node. */
export type YamlNode = {
  type: string;
  value?: string;
  path?: string;
  line?: number;
  col?: number;
  from: number;
  children?: YamlNode[];
};

/** A stretch of source and the class transform/colorize gives it. */
export type Span = {
  class: string;
  from: number;
  to: number;
};

/** A YAML document of the Go file: a top-level const or var set to a raw string. See hack/playground/run.Document. */
export type YamlDocument = {
  name: string;
  /** The line of the opening backquote in the Go file. */
  line: number;
  /** Where the document starts in the Go file, just past the backquote. */
  from: number;
  tokens: YamlToken[];
  tree?: YamlNode;
  json?: string;
  jsonError?: Problem;
  spans?: Span[];
  /** The parse error. Its line and col count in the document. */
  error?: Problem;
};

// One Example function's run. See hack/playground/run.Example.
export type ExampleRun = {
  name: string;
  got: string;
  want: string;
  /** False when the example has no "// Output:" comment: it runs, and nothing is checked. */
  hasOutput: boolean;
  unordered?: boolean;
  passed: boolean;
  error?: string;
  ms: number;
};

// What yamlplay writes on stdout. See hack/playground/run.Envelope. The embedded base carries the
// Go runtime's memory figures and two timings: "load" (parsing, type-checking and building SSA) and
// "run" (running main or every example).
export type Envelope = BaseEnvelope & {
  mode?: 'examples' | 'main';
  stdout?: string;
  error?: Problem;
  examples?: ExampleRun[];
  /** Set whenever the file parses, even when it does not type-check. */
  documents?: YamlDocument[];
};

/** isEnvelope accepts any object with a well-formed base: a file that fails to parse gets no timings. */
export function isEnvelope(v: unknown): v is Envelope {
  return isBaseEnvelope(v);
}

export type RunRequest = {
  /** The .wasm URL, absolute. */
  wasm: string;
  file: SourceFile;
};
