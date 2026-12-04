<script lang="ts">
  import { usePlayground } from '../../lib/store.svelte';
  import type { YamlDocument } from '../../lib/types';
  import ViewBody from './ViewBody.svelte';
  import YamlError from './YamlError.svelte';

  // The scanner's tokens in order, one chip each: the source text, and the type under it. A click
  // selects the token in the Go file.
  let { doc }: { doc: YamlDocument } = $props();

  const playground = usePlayground();
</script>

<ViewBody>
  {#if doc.error}
    <YamlError {doc} problem={doc.error} title="The document does not parse. The tokens stop at the error." />
  {/if}
  <ol class="tokens">
    {#each doc.tokens as tk, i (i)}
      <li>
        <button
          class="chip"
          title="{tk.type} at {tk.line}:{tk.col}, value {JSON.stringify(tk.value)}"
          onclick={() => playground.goToRange(doc.from + tk.from, doc.from + tk.to)}
        >
          <span class="text yp-mono">{playground.ranText.slice(doc.from + tk.from, doc.from + tk.to) || '∅'}</span>
          <span class="type">{tk.type}</span>
        </button>
      </li>
    {/each}
  </ol>
</ViewBody>

<style>
  .tokens {
    display: flex;
    flex-wrap: wrap;
    gap: var(--yp-s1);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .chip {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 1px;
    height: auto;
    padding: 2px var(--yp-s2);
    border: 1px solid var(--yp-line);
    border-radius: var(--yp-r1);
    background: var(--yp-bg-sunken);
    color: var(--yp-fg);
    cursor: pointer;
  }

  .chip:hover {
    border-color: var(--yp-accent);
  }

  .text {
    white-space: pre;
    max-width: 24ch;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .type {
    font-size: var(--yp-fs-xs);
    color: var(--yp-fg-muted);
  }
</style>
