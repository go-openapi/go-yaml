<script lang="ts">
  import { onDestroy, untrack } from 'svelte';
  import { createTheme, type MountProps } from '@go-openapi/playground/svelte';
  import { Examples, SplitPane, StatusBar, ThemeToggle, Toolbar } from '@go-openapi/playground/components';
  import { providePlayground } from './lib/store.svelte';
  import { examples } from './lib/examples';
  import SourcePane from './components/SourcePane.svelte';
  import ResultsPane from './components/ResultsPane.svelte';

  // The page that mounts the app says where the .wasm is; see src/main.ts.
  let { wasmUrl }: MountProps = $props();

  const playground = providePlayground();
  const theme = createTheme({ storageKey: 'yamlplay-theme' });
  onDestroy(() => playground.dispose());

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

  const entries = examples.map((e) => ({ id: e.id, label: e.title, group: e.group, description: e.blurb }));
  const lines = $derived(playground.file.text.split('\n').length);

  // Our own width decides whether two panes fit: on a doc-site page the app may get half the window.
  let width = $state(0);
  const stacked = $derived(width > 0 && width < 720);
</script>

<div class="pg-root shell" data-theme={theme.resolved} bind:clientWidth={width}>
  <Toolbar brand="go-yaml" tag="playground">
    {#snippet end()}
      <Examples {entries} current={playground.example} onOpen={(id) => playground.openExample(id)}
        title="Load a recipe from the go-yaml docs" />
      <button class="pg-btn reset" onclick={() => playground.reset()}
        title="Discard your edits and reload the example">Reset</button>
      <ThemeToggle {theme} />
      <button class="pg-btn-primary" onclick={() => playground.run()} disabled={playground.running}
        title="Run now. The playground also runs 0.7 s after you stop typing."
      >{playground.running ? 'Running…' : 'Run'}</button>
    {/snippet}
  </Toolbar>

  <SplitPane startLabel="the source pane" {stacked}>
    {#snippet start()}<SourcePane />{/snippet}
    {#snippet end()}<ResultsPane />{/snippet}
  </SplitPane>

  <StatusBar session={playground.session} guest={playground.result} program="the interpreter">
    {#snippet start()}<span>{lines} lines</span>{/snippet}
  </StatusBar>
</div>

<style>
  .shell {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    overflow: hidden;
  }

  /* Narrow: drop Reset, keep the controls that run code. */
  @media (width < 34rem) {
    .reset {
      display: none;
    }
  }
</style>
