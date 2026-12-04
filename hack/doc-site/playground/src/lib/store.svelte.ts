import { getContext, setContext } from 'svelte';
import type { Envelope, Progress, RunResult, SourceFile, WorkerMessage, WorkerReply, YamlDocument } from './types';
import { exampleById, fileFor, firstExample } from './examples';

// The playground's state. Created per mount and handed down through context, so two playgrounds on
// one page keep separate files.
export class Playground {
  /** Which example is loaded. */
  example = $state<string>(firstExample);
  file = $state<SourceFile>(exampleById(firstExample).source());

  /** yamlplay's last answer, or null before the first run. */
  result = $state<Envelope | null>(null);

  /** The Go text the last answer came from. The YAML tabs cut their text from it. */
  ranText = $state('');
  #sentText = '';

  /** The tab the output pane shows. */
  view = $state<View>('output');

  /** The YAML document the tabs draw, by the name of its constant. */
  documentName = $state('');

  /** A failure of the playground itself: the .wasm did not load, or yamlplay wrote no result. */
  error = $state('');

  running = $state(false);
  progress = $state<Progress | null>(null);

  compileMs = $state(0);
  instantiateMs = $state(0);
  guestMs = $state(0);
  memoryBytes = $state(0);

  /** Where the .wasm is served from. src/main.ts sets it from the mount element. */
  wasmUrl = $state(new URL(`${import.meta.env.BASE_URL}yamlplay.wasm`, location.href).href);

  /** A request to move the cursor in the source pane. The nonce makes a repeat request move it again. */
  sourceCursor = $state<CursorRequest | null>(null);
  #nonce = 0;

  #worker: Worker | null = null;
  #timer: ReturnType<typeof setTimeout> | null = null;
  #stale = false;

  /** The chosen YAML document, or the file's first one. */
  get document(): YamlDocument | null {
    const docs = this.result?.documents ?? [];

    return docs.find((d) => d.name === this.documentName) ?? docs[0] ?? null;
  }

  get passed(): number {
    return this.result?.examples?.filter((e) => e.passed).length ?? 0;
  }

  // edit stores the reader's text and runs it 700 ms after the last keystroke.
  edit(text: string) {
    if (this.file.text === text) {
      return;
    }
    this.file = fileFor(text);

    if (this.#timer !== null) {
      clearTimeout(this.#timer);
    }
    this.#timer = setTimeout(() => {
      this.#timer = null;
      this.run();
    }, 700);
  }

  goToLine(line: number) {
    this.sourceCursor = { line, nonce: ++this.#nonce };
  }

  /** goToRange selects from..to in the source pane, counted in UTF-16 units of the Go file. */
  goToRange(from: number, to = from) {
    this.sourceCursor = { from, to, nonce: ++this.#nonce };
  }

  /** load puts an example in the editor without running it. An unknown id loads the first entry. */
  load(id: string) {
    const chosen = exampleById(id);
    this.example = chosen.id;
    this.documentName = '';
    this.file = chosen.source();
    this.result = null;
    this.error = '';
  }

  openExample(id: string) {
    this.load(id);
    this.run();
  }

  reset() {
    this.openExample(this.example);
  }

  run() {
    if (this.#timer !== null) {
      clearTimeout(this.#timer);
      this.#timer = null;
    }
    // One run at a time. An edit during a run marks the result stale, and the run starts again when
    // it ends.
    if (this.running) {
      this.#stale = true;

      return;
    }
    this.running = true;
    this.progress = { phase: 'running' };

    this.#worker ??= new Worker(new URL('../worker/run-worker.ts', import.meta.url), { type: 'module' });
    this.#worker.onmessage = (event: MessageEvent<WorkerMessage>) => {
      const message = event.data;
      if (message.kind === 'progress') {
        this.progress = message;

        return;
      }
      this.progress = null;
      this.#accept(message);
    };

    this.#sentText = this.file.text;
    this.#worker.postMessage({ wasmUrl: this.wasmUrl, file: $state.snapshot(this.file) });
  }

  #accept(reply: WorkerReply) {
    this.running = false;

    if (this.#stale) {
      this.#stale = false;
      queueMicrotask(() => this.run());
    }

    if (!reply.ok) {
      this.error = reply.error;
      this.result = null;

      return;
    }

    const { compileMs, instantiateMs, guestMs, memoryBytes, ...envelope }: RunResult = reply;
    this.error = '';
    this.result = envelope;
    this.ranText = this.#sentText;
    this.compileMs = compileMs;
    this.instantiateMs = instantiateMs;
    this.guestMs = guestMs;
    this.memoryBytes = memoryBytes;
  }
}

export type View = 'output' | 'tokens' | 'ast' | 'json' | 'colorized';

/** Moves the editor's cursor: to the start of a line, or onto a range. */
export type CursorRequest = { nonce: number } & ({ line: number } | { from: number; to: number });

const key = Symbol('yamlplay');

export function providePlayground(): Playground {
  const instance = new Playground();
  setContext(key, instance);

  return instance;
}

export function usePlayground(): Playground {
  const instance = getContext<Playground | undefined>(key);
  if (!instance) {
    throw new Error('usePlayground() outside a playground: call providePlayground() in the root component');
  }

  return instance;
}
