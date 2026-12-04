<script lang="ts">
  import { usePlayground } from '../../lib/store.svelte';
  import type { YamlDocument, YamlNode } from '../../lib/types';
  import TreeNode from './TreeNode.svelte';

  // One node of the AST and, open to depth 3, its children. A click on the label moves the cursor to
  // the node's first character in the Go file.
  let { node, doc, depth }: { node: YamlNode; doc: YamlDocument; depth: number } = $props();

  const playground = usePlayground();
  const title = $derived([node.path, node.line ? `line ${node.line}, column ${node.col}` : ''].filter(Boolean).join(' · '));
</script>

{#snippet label()}
  <button class="label" {title} onclick={() => playground.goToRange(doc.from + node.from)}>
    <span class="type">{node.type}</span>
    {#if node.value !== undefined}<span class="value yp-mono">{JSON.stringify(node.value)}</span>{/if}
  </button>
{/snippet}

{#if node.children?.length}
  <details open={depth < 3}>
    <summary>{@render label()}</summary>
    <ul>
      {#each node.children as child, i (i)}
        <li><TreeNode node={child} {doc} depth={depth + 1} /></li>
      {/each}
    </ul>
  </details>
{:else}
  <div class="leaf">{@render label()}</div>
{/if}

<style>
  ul {
    margin: 0;
    padding-left: var(--yp-s4);
    list-style: none;
    border-left: 1px solid var(--yp-line);
  }

  summary {
    cursor: pointer;
  }

  .leaf {
    padding-left: 1em;
  }

  .label {
    height: auto;
    padding: 0 var(--yp-s1);
    border: 0;
    background: transparent;
    color: var(--yp-fg);
    cursor: pointer;
  }

  .label:hover {
    background: var(--yp-bg-hover);
  }

  .type {
    font-weight: 600;
  }

  .value {
    margin-left: var(--yp-s2);
    color: var(--yp-syn-string);
  }
</style>
