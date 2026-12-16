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

<section class="pane">
  <header class="head">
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
  .pane {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    flex: 1;
  }

  .head {
    display: flex;
    align-items: center;
    gap: var(--pg-s2);
    flex: none;
    height: var(--pg-tab-h);
    padding: 0 var(--pg-s2) 0 var(--pg-s3);
    background: var(--pg-bg-sunken);
    border-bottom: 1px solid var(--pg-line);
  }

  .name {
    font-size: var(--pg-fs-sm);
    color: var(--pg-fg-muted);
  }
</style>
