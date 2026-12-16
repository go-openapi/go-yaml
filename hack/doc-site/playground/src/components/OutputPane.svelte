<script lang="ts">
  import { usePlayground } from '../lib/store.svelte';
  import { humanDuration } from '@go-openapi/playground/core';
  import { Booting } from '@go-openapi/playground/components';

  const playground = usePlayground();
  const result = $derived(playground.result);

  // Booting covers the first run, while the .wasm downloads and compiles. Later runs keep the old
  // output on screen until the new one arrives.
  const booting = $derived(!result && !playground.error && playground.running);

  // modeLabel names the mode yamlplay picked for the file. It shows even when the file fails to compile,
  // so it carries no count; the summary does.
  const modeLabel = $derived.by(() => {
    switch (result?.mode) {
      case 'main':
        return 'runs func main';
      case 'examples':
        return 'runs each Example function, checked as go test does';
      default:
        return '';
    }
  });

  const summary = $derived.by(() => {
    if (!result) {
      return '';
    }
    if (result.error) {
      return 'failed';
    }
    if (result.mode === 'main') {
      return '';
    }
    const total = result.examples?.length ?? 0;

    return total === 1
      ? `the example ${playground.passed === 1 ? 'passes' : 'fails'}`
      : `${playground.passed} of ${total} examples pass`;
  });
</script>

<section class="pane">
  <div class="body">
    {#if modeLabel || summary}
      <p class="status">
        {#if modeLabel}<span class="pg-faint mode">{modeLabel}</span>{/if}
        <span class="grow"></span>
        {#if summary}
          <span
            class="summary"
            class:bad={result?.error || (result?.mode === 'examples' && playground.passed < (result.examples?.length ?? 0))}
          >{summary}</span>
        {/if}
      </p>
    {/if}
    {#if booting}
      <Booting progress={playground.session.progress} program="the interpreter">
        go-yaml and the ixgo Go interpreter, compiled to WebAssembly. Your browser fetches it once and
        caches it, so later runs start straight away.
      </Booting>
    {:else if playground.error}
      <div class="problem" role="alert">
        <strong>The playground failed.</strong>
        <pre class="pg-mono">{playground.error}</pre>
      </div>
    {:else if result}
      {#if result.error}
        <div class="problem" role="alert">
          {#if result.error.line}
            <button class="pg-btn-quiet at pg-mono" onclick={() => playground.goToLine(result.error!.line!)}>
              {playground.file.name}:{result.error.line}:{result.error.col}
            </button>
          {/if}
          <pre class="pg-mono">{result.error.message}</pre>
        </div>
      {/if}

      {#if result.mode === 'main' && result.stdout}
        <pre class="out pg-mono">{result.stdout}</pre>
      {:else if result.mode === 'main' && !result.error}
        <p class="pg-faint quiet">main printed nothing.</p>
      {/if}

      {#each result.examples ?? [] as ex (ex.name)}
        <article class="example" class:failed={!ex.passed}>
          <header class="ex-head">
            <span class="mark" aria-hidden="true">{ex.passed ? '✓' : '✗'}</span>
            <span class="pg-mono ex-name">{ex.name}</span>
            <span class="pg-faint">{ex.hasOutput ? (ex.passed ? 'pass' : 'FAIL') : ex.error ? 'FAIL' : 'ran, no // Output: comment to check'}</span>
            <span class="grow"></span>
            <span class="pg-faint ms">{humanDuration(ex.ms)}</span>
          </header>

          {#if ex.error}
            <pre class="pg-mono err">{ex.error}</pre>
          {/if}

          {#if ex.passed || !ex.hasOutput}
            {#if ex.got}<pre class="out pg-mono">{ex.got}</pre>{/if}
          {:else}
            <div class="diff">
              <div>
                <span class="pg-label">got</span> <span class="pg-faint pg-mono src">printed</span>
                <pre class="out pg-mono">{ex.got}</pre>
              </div>
              <div>
                <span class="pg-label">want</span>
                <span class="pg-faint pg-mono src">{ex.unordered ? '// Unordered output:' : '// Output:'}</span>
                <pre class="out pg-mono">{ex.want}</pre>
              </div>
            </div>
          {/if}
        </article>
      {/each}
    {/if}
  </div>
</section>

<style>
  .pane {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    flex: 1;
  }

  .status {
    display: flex;
    align-items: baseline;
    gap: var(--pg-s2);
    margin: 0 0 var(--pg-s2);
  }

  .mode,
  .summary {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--pg-fs-sm);
    color: var(--pg-fg-muted);
  }

  .summary.bad {
    color: var(--pg-error);
  }

  .body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: var(--pg-s2) var(--pg-s3);
    background: var(--pg-bg);
  }

  /* .body raises the specificity above the Relearn theme's pre:not(.mermaid). */
  .body pre {
    margin: 0;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: inherit;
    box-shadow: none;
    white-space: pre-wrap;
    word-break: break-word;
    font-size: var(--pg-fs-sm);
    line-height: var(--pg-lh-code);
  }

  .problem {
    display: flex;
    flex-direction: column;
    gap: var(--pg-s1);
    margin-bottom: var(--pg-s3);
    padding: var(--pg-s2) var(--pg-s3);
    border-left: 3px solid var(--pg-error);
    background: var(--pg-bg-inset);
  }

  .at {
    align-self: flex-start;
    font-size: var(--pg-fs-sm);
    color: var(--pg-error);
  }

  .quiet {
    font-size: var(--pg-fs-sm);
  }

  .example {
    margin-bottom: var(--pg-s3);
    border-bottom: 1px solid var(--pg-line);
    padding-bottom: var(--pg-s2);
  }

  .ex-head {
    display: flex;
    align-items: baseline;
    gap: var(--pg-s2);
    margin-bottom: var(--pg-s1);
    font-size: var(--pg-fs-sm);
  }

  .mark {
    color: var(--pg-accent);
    font-weight: 700;
  }

  .failed .mark,
  .err {
    color: var(--pg-error);
  }

  .ex-name {
    font-weight: 600;
  }

  .grow {
    flex: 1;
  }

  .ms {
    font-variant-numeric: tabular-nums;
  }

  .src {
    font-size: var(--pg-fs-xs);
  }

  .diff {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--pg-s3);
  }
</style>
