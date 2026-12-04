<script lang="ts">
  import { usePlayground } from '../lib/store.svelte';
  import { humanDuration } from '../lib/format';
  import Booting from './Booting.svelte';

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
  <header class="head">
    <span class="yp-label">Output</span>
    {#if modeLabel}
      <span class="yp-faint mode">{modeLabel}</span>
    {/if}
    <span class="grow"></span>
    {#if summary}
      <span
        class="summary"
        class:bad={result?.error || (result?.mode === 'examples' && playground.passed < (result.examples?.length ?? 0))}
      >{summary}</span>
    {/if}
  </header>

  <div class="body">
    {#if booting}
      <Booting />
    {:else if playground.error}
      <div class="problem" role="alert">
        <strong>The playground failed.</strong>
        <pre class="yp-mono">{playground.error}</pre>
      </div>
    {:else if result}
      {#if result.error}
        <div class="problem" role="alert">
          {#if result.error.line}
            <button class="yp-btn-quiet at yp-mono" onclick={() => playground.goToLine(result.error!.line!)}>
              {playground.file.name}:{result.error.line}:{result.error.col}
            </button>
          {/if}
          <pre class="yp-mono">{result.error.message}</pre>
        </div>
      {/if}

      {#if result.mode === 'main' && result.stdout}
        <pre class="out yp-mono">{result.stdout}</pre>
      {:else if result.mode === 'main' && !result.error}
        <p class="yp-faint quiet">main printed nothing.</p>
      {/if}

      {#each result.examples ?? [] as ex (ex.name)}
        <article class="example" class:failed={!ex.passed}>
          <header class="ex-head">
            <span class="mark" aria-hidden="true">{ex.passed ? '✓' : '✗'}</span>
            <span class="yp-mono ex-name">{ex.name}</span>
            <span class="yp-faint">{ex.hasOutput ? (ex.passed ? 'pass' : 'FAIL') : ex.error ? 'FAIL' : 'ran, no // Output: comment to check'}</span>
            <span class="grow"></span>
            <span class="yp-faint ms">{humanDuration(ex.ms)}</span>
          </header>

          {#if ex.error}
            <pre class="yp-mono err">{ex.error}</pre>
          {/if}

          {#if ex.passed || !ex.hasOutput}
            {#if ex.got}<pre class="out yp-mono">{ex.got}</pre>{/if}
          {:else}
            <div class="diff">
              <div>
                <span class="yp-label">got</span> <span class="yp-faint yp-mono src">printed</span>
                <pre class="out yp-mono">{ex.got}</pre>
              </div>
              <div>
                <span class="yp-label">want</span>
                <span class="yp-faint yp-mono src">{ex.unordered ? '// Unordered output:' : '// Output:'}</span>
                <pre class="out yp-mono">{ex.want}</pre>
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

  .head {
    display: flex;
    align-items: center;
    gap: var(--yp-s2);
    flex: none;
    height: var(--yp-tab-h);
    padding: 0 var(--yp-s3);
    background: var(--yp-bg-sunken);
    border-bottom: 1px solid var(--yp-line);
  }

  .mode,
  .summary {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--yp-fs-sm);
    color: var(--yp-fg-muted);
  }

  .summary.bad {
    color: var(--yp-error);
  }

  .body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: var(--yp-s2) var(--yp-s3);
    background: var(--yp-bg);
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
    font-size: var(--yp-fs-sm);
    line-height: var(--yp-lh-code);
  }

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
    font-size: var(--yp-fs-sm);
    color: var(--yp-error);
  }

  .quiet {
    font-size: var(--yp-fs-sm);
  }

  .example {
    margin-bottom: var(--yp-s3);
    border-bottom: 1px solid var(--yp-line);
    padding-bottom: var(--yp-s2);
  }

  .ex-head {
    display: flex;
    align-items: baseline;
    gap: var(--yp-s2);
    margin-bottom: var(--yp-s1);
    font-size: var(--yp-fs-sm);
  }

  .mark {
    color: var(--yp-accent);
    font-weight: 700;
  }

  .failed .mark,
  .err {
    color: var(--yp-error);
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
    font-size: var(--yp-fs-xs);
  }

  .diff {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--yp-s3);
  }
</style>
