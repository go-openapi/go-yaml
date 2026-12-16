import { getContext, setContext } from 'svelte';
import { WasiSession } from '@go-openapi/playground/svelte';
import type { CursorRequest } from '@go-openapi/playground/components';
import type { Envelope, RunRequest, SourceFile, YamlDocument } from './types';
import { exampleById, fileFor, firstExample } from './examples';

// The playground's state. Created per mount and handed down through context, so two playgrounds on
// one page keep separate files.
export class Playground {
  /** Which example is loaded. */
  example = $state<string>(firstExample);
  file = $state<SourceFile>(exampleById(firstExample).source());

  /** The tab the output pane shows. */
  view = $state<View>('output');

  /** The YAML document the tabs draw, by the name of its constant. */
  documentName = $state('');

  /** Where the .wasm is served from. App.svelte sets it from the mount element. */
  wasmUrl = $state(new URL(`${import.meta.env.BASE_URL}yamlplay.wasm`, location.href).href);

  /** A request to move the cursor in the source pane. The nonce makes a repeat request move it again. */
  sourceCursor = $state<CursorRequest | null>(null);
  #nonce = 0;

  /**
   * The runs: one at a time, 700 ms after the last edit, and once more when the file changed during
   * a run. A failed run clears the result.
   */
  readonly session = new WasiSession<RunRequest, Envelope>({
    spawn: () => new Worker(new URL('../worker/run-worker.ts', import.meta.url), { type: 'module' }),
    request: () => ({ wasm: this.wasmUrl, file: this.file }),
  });

  /** yamlplay's last answer, or null before the first run and after a failed one. */
  get result(): Envelope | null {
    return this.session.result;
  }

  /** A failure of the playground itself: the .wasm did not load, or yamlplay wrote no result. */
  get error(): string {
    return this.session.error;
  }

  get running(): boolean {
    return this.session.running;
  }

  /** The Go text the last answer came from. The YAML tabs cut their text from it. */
  get ranText(): string {
    return this.session.sent?.file.text ?? '';
  }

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
    this.session.schedule();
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
    this.session.clear();
  }

  openExample(id: string) {
    this.load(id);
    this.run();
  }

  reset() {
    this.openExample(this.example);
  }

  run() {
    this.session.run();
  }

  /** Stops the worker. Call it when the app unmounts. */
  dispose() {
    this.session.dispose();
  }
}

export type View = 'output' | 'tokens' | 'ast' | 'json' | 'colorized';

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
