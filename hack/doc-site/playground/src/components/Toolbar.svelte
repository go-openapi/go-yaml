<script lang="ts">
  import { usePlayground } from '../lib/store.svelte';
  import type { ThemeStore } from '../lib/theme.svelte';
  import Examples from './Examples.svelte';
  import ThemeToggle from './ThemeToggle.svelte';

  let { theme }: { theme: ThemeStore } = $props();

  const playground = usePlayground();
</script>

<header class="bar">
  <span class="brand">go-yaml</span>
  <span class="yp-faint tag">playground</span>

  <span class="grow"></span>

  <Examples />

  <button
    class="reset"
    onclick={() => playground.reset()}
    title="Discard your edits and reload the example"
  >Reset</button>

  {#if !theme.followsSite}
    <ThemeToggle {theme} />
  {/if}

  <button
    class="yp-btn-primary"
    onclick={() => playground.run()}
    disabled={playground.running}
    title="Run now. The playground also runs 0.7 s after you stop typing."
  >{playground.running ? 'Running…' : 'Run'}</button>
</header>

<style>
  .bar {
    display: flex;
    align-items: center;
    gap: var(--yp-s2);
    flex: none;
    height: var(--yp-bar-h);
    padding: 0 var(--yp-s3);
    background: var(--yp-bg-sunken);
    border-bottom: 1px solid var(--yp-line);
  }

  .brand {
    font-weight: 650;
    letter-spacing: -0.01em;
  }

  .tag {
    font-size: var(--yp-fs-sm);
  }

  .grow {
    flex: 1;
  }

  /* Narrow: drop the label and Reset, keep the controls that run code. */
  @media (width < 34rem) {
    .tag,
    .reset {
      display: none;
    }
  }
</style>
