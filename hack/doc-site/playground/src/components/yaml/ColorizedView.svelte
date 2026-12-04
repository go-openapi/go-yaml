<script lang="ts">
  import { usePlayground } from '../../lib/store.svelte';
  import { documentText, segments } from '../../lib/documents';
  import type { YamlDocument } from '../../lib/types';
  import ViewBody from './ViewBody.svelte';
  import YamlError from './YamlError.svelte';

  // The document as transform/colorize writes it: the source unchanged, each stretch in its class.
  // A click on a stretch selects it in the Go file.
  let { doc }: { doc: YamlDocument } = $props();

  const playground = usePlayground();
  const parts = $derived(segments(documentText(playground.ranText, doc), doc.spans ?? []));
</script>

<ViewBody>
  {#if doc.error}
    <YamlError {doc} problem={doc.error} title="The document does not parse." />
  {:else}
    <pre class="yp-mono">{#each parts as part, i (i)}{#if part.class}<span
            class="c-{part.class}"
            title={part.class}
            role="button"
            tabindex="-1"
            onclick={() => playground.goToRange(doc.from + part.from, doc.from + part.from + part.text.length)}
            onkeydown={() => {}}>{part.text}</span
          >{:else}{part.text}{/if}{/each}</pre>
  {/if}
</ViewBody>

<style>
  span {
    cursor: pointer;
  }

  span:hover {
    background: var(--yp-bg-hover);
  }

  .c-key {
    color: var(--yp-syn-property);
  }

  .c-string {
    color: var(--yp-syn-string);
  }

  .c-integer,
  .c-float,
  .c-bool {
    color: var(--yp-syn-number);
  }

  .c-null {
    color: var(--yp-error);
  }

  .c-anchor,
  .c-alias {
    color: var(--yp-warning);
  }

  .c-tag,
  .c-directive {
    color: var(--yp-syn-type);
  }

  .c-comment {
    color: var(--yp-syn-comment);
    font-style: italic;
  }

  .c-indicator,
  .c-marker {
    color: var(--yp-fg-muted);
  }
</style>
