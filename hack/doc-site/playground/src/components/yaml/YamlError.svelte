<script lang="ts">
  import { usePlayground } from '../../lib/store.svelte';
  import { fileLine } from '../../lib/documents';
  import type { Problem, YamlDocument } from '../../lib/types';

  // A YAML error: its position, which moves the cursor to the line in the Go file, its message and
  // the source window errors.FormatError drew.
  let { doc, problem, title }: { doc: YamlDocument; problem: Problem; title: string } = $props();

  const playground = usePlayground();
</script>

<div class="problem" role="alert">
  <strong>{title}</strong>
  {#if problem.line}
    <button class="yp-btn-quiet at yp-mono" onclick={() => playground.goToLine(fileLine(doc, problem.line!))}>
      {doc.name}:{problem.line}:{problem.col}
    </button>
  {/if}
  <pre class="yp-mono">{problem.window || problem.message}</pre>
</div>

<style>
  .problem {
    display: flex;
    flex-direction: column;
    gap: var(--yp-s1);
    margin-bottom: var(--yp-s3);
    padding: var(--yp-s2) var(--yp-s3);
    border-left: 3px solid var(--yp-error);
    background: var(--yp-bg-inset);
  }

  .at {
    align-self: flex-start;
    color: var(--yp-error);
  }
</style>
