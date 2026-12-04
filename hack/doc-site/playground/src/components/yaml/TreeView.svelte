<script lang="ts">
  import type { YamlDocument } from '../../lib/types';
  import ViewBody from './ViewBody.svelte';
  import YamlError from './YamlError.svelte';
  import TreeNode from './TreeNode.svelte';

  // The tree parser.ParseBytes builds, one DocumentNode per document of the stream.
  let { doc }: { doc: YamlDocument } = $props();
</script>

<ViewBody>
  {#if doc.error}
    <YamlError {doc} problem={doc.error} title="The document does not parse." />
  {:else if doc.tree}
    {#each doc.tree.children ?? [] as node, i (i)}
      <TreeNode {node} {doc} depth={0} />
    {/each}
  {/if}
</ViewBody>
