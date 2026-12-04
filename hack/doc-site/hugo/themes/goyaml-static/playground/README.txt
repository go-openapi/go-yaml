The playground pack (assets/ and yamlplay.wasm) is not committed.

Build it with `npm run dist` in hack/doc-site/playground. That builds
yamlplay.wasm from hack/playground, builds the Svelte app, and copies both
here. The `playground` shortcode mounts the app on a page.

yamlplay.wasm is 28 MB and depends on the Go toolchain that built it, so the
site build makes it, like the Relearn theme.

The two entry files keep fixed names, assets/playground.js and
assets/playground.css, so the shortcode links them without a build manifest.
The worker chunk keeps its content hash.
