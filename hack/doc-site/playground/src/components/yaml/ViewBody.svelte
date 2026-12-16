<script lang="ts">
  import type { Snippet } from 'svelte';

  // The scrolling body of a YAML tab.
  let { children }: { children: Snippet } = $props();
</script>

<div class="body">{@render children()}</div>

<style>
  .body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: var(--pg-s2) var(--pg-s3);
    background: var(--pg-bg);
    font-size: var(--pg-fs-sm);
  }

  .body :global(pre) {
    white-space: pre-wrap;
    word-break: break-word;
    font-size: var(--pg-fs-sm);
  }
</style>
