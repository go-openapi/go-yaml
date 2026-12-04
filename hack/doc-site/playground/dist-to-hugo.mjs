// Packs the playground for the doc site: the built app and yamlplay.wasm, copied to
// hugo/themes/goyaml-static/playground, which Hugo serves as /playground. The playground shortcode
// links the two fixed entry names and passes the .wasm URL on the mount element, so the pack works
// under any base path.
//
// Run after `npm run wasm` and `npm run build`; `npm run dist` does all three.

import { cp, mkdir, rm, stat, readdir } from 'node:fs/promises';
import { join } from 'node:path';

const app = 'dist';
const artifact = 'public/yamlplay.wasm';
const target = '../hugo/themes/goyaml-static/playground';

async function sizeOf(path) {
  const info = await stat(path);

  return `${(info.size / 1024 / 1024).toFixed(1)} MB`;
}

// Stop on a missing input: `npm run build` alone leaves the app without its .wasm, and the failure
// would only show in a browser.
for (const path of [app, artifact]) {
  try {
    await stat(path);
  } catch {
    console.error(`missing ${path}: run \`npm run dist\`, which builds both`);
    process.exit(1);
  }
}

// Replace assets/ and the .wasm whole, so no hashed chunk from an earlier build stays behind. The
// committed README.txt beside them is kept.
await rm(join(target, 'assets'), { recursive: true, force: true });
await rm(join(target, 'yamlplay.wasm'), { force: true });
await mkdir(target, { recursive: true });

await cp(join(app, 'assets'), join(target, 'assets'), { recursive: true });
await cp(artifact, join(target, 'yamlplay.wasm'));

const packed = await readdir(join(target, 'assets'));
console.log(`playground pack -> ${target}`);
for (const name of packed.sort()) {
  console.log(`  assets/${name}  ${await sizeOf(join(target, 'assets', name))}`);
}
console.log(`  yamlplay.wasm  ${await sizeOf(join(target, 'yamlplay.wasm'))}`);
