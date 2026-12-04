<script lang="ts">
  import type { Snippet } from 'svelte';

  // The scrolling body of a YAML tab, with the Relearn theme's pre styles reset.
  let { children }: { children: Snippet } = $props();
</script>

<div class="body">{@render children()}</div>

<style>
  .body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: var(--yp-s2) var(--yp-s3);
    background: var(--yp-bg);
    font-size: var(--yp-fs-sm);
  }

  /* .body raises the specificity above the Relearn theme's pre:not(.mermaid). */
  .body :global(pre) {
    margin: 0;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: inherit;
    box-shadow: none;
    white-space: pre-wrap;
    word-break: break-word;
    font-size: var(--yp-fs-sm);
    line-height: var(--yp-lh-code);
  }
</style>
