<script lang="ts">
  import { go } from '@codemirror/lang-go';
  import { usePlayground } from '../lib/store.svelte';
  import { Editor, type GutterMark } from '@go-openapi/playground/components';

  const playground = usePlayground();

  // The compile or run error that stopped the file, as a dot in the gutter on its line.
  const marks: GutterMark[] = $derived.by(() => {
    const problem = playground.result?.error;
    if (!problem?.line) {
      return [];
    }

    return [{ line: problem.line, severity: 'error', title: problem.message }];
  });
</script>

<section class="pg-pane">
  <header class="pg-pane-head">
    <span class="pg-label">Source</span>
    <span class="name pg-mono">{playground.file.name}</span>
  </header>

  <Editor
    text={playground.file.text}
    language={go()}
    label="Go source, {playground.file.name}"
    {marks}
    cursorTo={playground.sourceCursor}
    onChange={(text) => playground.edit(text)}
  />
</section>

<style>
  .name {
    font-size: var(--pg-fs-sm);
    color: var(--pg-fg-muted);
  }
</style>
