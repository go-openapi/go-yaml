// Owns the WebAssembly side of the playground.
//
// It runs in a worker because a run is solid CPU for a tenth of a second or more, and the WASI shim
// implements poll_oneoff by spinning. On the main thread either would freeze the editor.

import {
  WASI, File, OpenFile, ConsoleStdout, PreopenDirectory,
} from '@bjorn3/browser_wasi_shim';
import type { Envelope, Progress, RunRequest, WorkerMessage, WorkerReply } from '../lib/types';
import { expectedBytes } from '../lib/format';

const encoder = new TextEncoder();

// yamlplay is a WASI command: it exports _start, runs once, and ends at proc_exit. So every run needs
// its own instance, but the compiled module is kept. Go and ixgo start in about 10 ms.
let compiled: WebAssembly.Module | null = null;

// moduleOnce returns the compiled module and how long fetching and compiling took, or zero when the
// worker already held it.
async function moduleOnce(
  url: string,
  report: (p: Progress) => void,
): Promise<{ module: WebAssembly.Module; compileMs: number }> {
  if (compiled) {
    return { module: compiled, compileMs: 0 };
  }

  const started = performance.now();
  const response = await fetch(url);
  if (!response.ok || !response.body) {
    throw new Error(`could not fetch the interpreter (${response.status} ${response.statusText})`);
  }

  const total = expectedBytes(response.headers);

  // Count the bytes as they stream into compileStreaming, which compiles while it downloads.
  let received = 0;
  let announced = 0;
  const counting = new TransformStream<Uint8Array, Uint8Array>({
    transform(chunk, controller) {
      received += chunk.byteLength;
      if (received - announced >= 256 * 1024) {
        announced = received;
        report({ phase: 'fetching', received, total });
      }
      controller.enqueue(chunk);
    },
  });

  report({ phase: 'fetching', received: 0, total });
  const counted = new Response(response.body.pipeThrough(counting), {
    headers: { 'content-type': 'application/wasm' },
  });

  compiled = await WebAssembly.compileStreaming(counted);
  report({ phase: 'compiling' });

  return { module: compiled, compileMs: performance.now() - started };
}

async function run(request: RunRequest, report: (p: Progress) => void): Promise<WorkerReply> {
  const { module, compileMs } = await moduleOnce(request.wasmUrl, report);

  // The reader's file goes under /src. yamlplay captures the program's output through a file in
  // os.TempDir, since WebAssembly has no os.Pipe, so /tmp must be writable: an empty in-memory
  // directory, new for each run.
  const src = new PreopenDirectory('/src', new Map([[request.file.name, new File(encoder.encode(request.file.text))]]));
  const tmp = new PreopenDirectory('/tmp', new Map());

  let out = '';
  let errs = '';
  const fds = [
    new OpenFile(new File([])),
    ConsoleStdout.lineBuffered((line) => { out += line + '\n'; }),
    ConsoleStdout.lineBuffered((line) => { errs += line + '\n'; }),
    src,
    tmp,
  ];

  const wasi = new WASI(['yamlplay', `/src/${request.file.name}`], ['TMPDIR=/tmp'], fds, { debug: false });

  const instantiating = performance.now();
  const instance = await WebAssembly.instantiate(module, {
    wasi_snapshot_preview1: wasi.wasiImport as unknown as WebAssembly.ModuleImports,
  });
  const instantiateMs = performance.now() - instantiating;

  report({ phase: 'running' });

  const started = performance.now();
  const exitCode = wasi.start(
    instance as unknown as { exports: { memory: WebAssembly.Memory; _start: () => unknown } },
  );
  const guestMs = performance.now() - started;

  // Read now: the instance is dropped when this function returns.
  const memoryBytes =
    (instance.exports.memory as WebAssembly.Memory | undefined)?.buffer.byteLength ?? 0;

  // yamlplay exits 0 whenever it wrote its JSON, including when the reader's file failed. A non-zero
  // exit means the command itself failed, and its stderr has one line saying why.
  if (exitCode !== 0) {
    return { ok: false, error: errs.trim() || `yamlplay exited with code ${exitCode}` };
  }

  const envelope = parse(out);
  if (!envelope) {
    return { ok: false, error: errs.trim() || 'yamlplay wrote no result' };
  }

  return { ok: true, ...envelope, compileMs, instantiateMs, guestMs, memoryBytes };
}

// parse reads yamlplay's JSON, and returns null for a half-written one: a guest that runs out of
// memory dies mid-write, and its stderr is the better message.
function parse(out: string): Envelope | null {
  if (!out.trim()) {
    return null;
  }

  try {
    const value = JSON.parse(out) as Partial<Envelope>;
    if (!value || typeof value !== 'object' || typeof value.loadMs !== 'number') {
      return null;
    }

    return value as Envelope;
  } catch {
    return null;
  }
}

self.onmessage = async (event: MessageEvent<RunRequest>) => {
  const report = (p: Progress) => self.postMessage({ kind: 'progress', ...p } as WorkerMessage);

  try {
    self.postMessage({ kind: 'done', ...(await run(event.data, report)) } as WorkerMessage);
  } catch (err) {
    self.postMessage({
      kind: 'done',
      ok: false,
      error: err instanceof Error ? err.message : String(err),
    } as WorkerMessage);
  }
};
