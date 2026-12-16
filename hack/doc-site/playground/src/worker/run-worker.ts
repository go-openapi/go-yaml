// Runs yamlplay in a worker: a run is solid CPU for a tenth of a second or more, and the WASI shim
// implements poll_oneoff by spinning. On the main thread either would freeze the editor.
//
// The library compiles the .wasm once per worker, reports the fetch and compile, and measures each
// run. Each run gets the reader's file under /src, and an empty in-memory /tmp: yamlplay captures
// the program's output through a file in os.TempDir, since WebAssembly has no os.Pipe.
import { dir, failure, serve } from '@go-openapi/playground/worker';
import { isEnvelope, type Envelope, type RunRequest } from '../lib/types';

serve<RunRequest, Envelope>(async (request, ctx) => {
  const r = await ctx.exec({
    wasm: request.wasm,
    args: ['yamlplay', `/src/${request.file.name}`],
    env: ['TMPDIR=/tmp'],
    preopens: [dir('/src', [[request.file.name, request.file.text]]), dir('/tmp')],
  });

  // yamlplay exits 0 whenever it wrote its JSON, including when the reader's file failed. A guest
  // that runs out of memory dies mid-write: its stderr is then the better message.
  const envelope = r.json(isEnvelope);
  if (r.exitCode !== 0 || !envelope) {
    throw failure('yamlplay', r);
  }

  return envelope;
});
