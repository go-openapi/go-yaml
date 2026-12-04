<script lang="ts">
  import { untrack } from 'svelte';
  import { providePlayground } from './lib/store.svelte';
  import { createTheme } from './lib/theme.svelte';
  import Toolbar from './components/Toolbar.svelte';
  import SourcePane from './components/SourcePane.svelte';
  import ResultsPane from './components/ResultsPane.svelte';
  import SplitPane from './components/SplitPane.svelte';
  import StatusBar from './components/StatusBar.svelte';

  // The page that mounts the app says where the .wasm is; see src/main.ts.
  let { wasmUrl }: { wasmUrl?: string } = $props();

  const playground = providePlayground();
  const theme = createTheme();

  const supplied = untrack(() => wasmUrl);
  if (supplied) {
    playground.wasmUrl = supplied;
  }

  // A "Try it in the playground" link names the example to open: ?example=decoding/anchors.
  const asked = new URLSearchParams(location.search).get('example');
  if (asked) {
    playground.load(asked);
  }

  // Run on arrival, so the first thing a visitor sees is a recipe beside its output.
  $effect(() => {
    if (!playground.result && !playground.error && !playground.running) {
      playground.run();
    }
  });

  // Our own width decides whether two panes fit: on a doc-site page the app may get half the window.
  let width = $state(0);
  const stacked = $derived(width > 0 && width < 720);
</script>

<div
  class="yp-root shell"
  data-theme={theme.resolved}
  bind:clientWidth={width}
>
  <Toolbar {theme} />

  <SplitPane startLabel="the source pane" {stacked}>
    {#snippet start()}<SourcePane />{/snippet}
    {#snippet end()}<ResultsPane />{/snippet}
  </SplitPane>

  <StatusBar />
</div>

<style>
  .shell {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    overflow: hidden;
  }
</style>
