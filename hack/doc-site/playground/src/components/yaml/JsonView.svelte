<script lang="ts">
  import type { YamlDocument } from '../../lib/types';
  import ViewBody from './ViewBody.svelte';
  import YamlError from './YamlError.svelte';

  // codec.ToJSON's answer for the first document of the stream, indented.
  let { doc }: { doc: YamlDocument } = $props();

  const more = $derived((doc.tree?.children?.length ?? 0) > 1);
</script>

<ViewBody>
  {#if doc.error}
    <YamlError {doc} problem={doc.error} title="The document does not parse." />
  {:else if doc.jsonError}
    <YamlError {doc} problem={doc.jsonError} title="codec.ToJSON rejects the document." />
  {:else}
    {#if more}
      <p class="pg-faint note">The stream holds {doc.tree?.children?.length} documents; ToJSON converts the first.</p>
    {/if}
    <pre class="pg-mono">{doc.json}</pre>
  {/if}
</ViewBody>

<style>
  .note {
    margin: 0 0 var(--pg-s2);
  }
</style>
