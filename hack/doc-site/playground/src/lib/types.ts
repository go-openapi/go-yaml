// The Go file the reader edits. name is what yamlplay sees under /src: main.go for package main,
// example_test.go otherwise.
export type SourceFile = {
  name: string;
  text: string;
};

export type Severity = 'error' | 'warning' | 'hint';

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

// The Go runtime's memory figures inside the guest, read after the run.
export type RuntimeStats = {
  /** Memory obtained from the host. Under wasm it never shrinks, so this is the high-water mark. */
  sys: number;
  heapAlloc: number;
  totalAlloc: number;
  collections: number;
};

// What yamlplay writes on stdout. See hack/playground/run.Envelope.
export type Envelope = {
  mode?: 'examples' | 'main';
  stdout?: string;
  error?: Problem;
  examples?: ExampleRun[];
  /** Set whenever the file parses, even when it does not type-check. */
  documents?: YamlDocument[];
  /** Parsing, type-checking and building SSA, inside the guest. */
  loadMs: number;
  /** Running main or every example, inside the guest. */
  runMs: number;
  runtime?: RuntimeStats;
};

export type RunResult = Envelope & {
  /** Fetching and compiling the .wasm. Zero on every run after the first: the worker keeps the module. */
  compileMs: number;
  /** Building an instance, which every run needs afresh. */
  instantiateMs: number;
  /** The whole guest run, from _start to proc_exit: Go and ixgo start-up, load and run. */
  guestMs: number;
  /** The guest's linear memory after the run. WebAssembly memory never shrinks, so this is the peak. */
  memoryBytes: number;
};

export type RunRequest = {
  wasmUrl: string;
  file: SourceFile;
};

// What the worker is doing. The first run of a session spends most of its time fetching the .wasm.
export type Progress = {
  phase: 'fetching' | 'compiling' | 'running';
  /** Bytes of the .wasm received so far. */
  received?: number;
  /** Bytes expected, when the response gives an uncompressed length. */
  total?: number;
};

export type WorkerMessage =
  | ({ kind: 'done'; ok: true } & RunResult)
  | { kind: 'done'; ok: false; error: string }
  | ({ kind: 'progress' } & Progress);

export type WorkerReply =
  | ({ ok: true } & RunResult)
  | { ok: false; error: string };
