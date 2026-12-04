<script lang="ts">
  import { usePlayground } from '../lib/store.svelte';
  import { humanBytes, humanDuration } from '../lib/format';

  const playground = usePlayground();
  const result = $derived(playground.result);

  const lines = $derived(playground.file.text.split('\n').length);

  // The status line shows one number: the wall clock of the last run. The tooltip splits it.
  const total = $derived(playground.compileMs + playground.instantiateMs + playground.guestMs);

  const breakdown = $derived.by(() => {
    if (!result) {
      return '';
    }
    const startup = Math.max(0, playground.guestMs - result.loadMs - result.runMs);

    return [
      playground.compileMs > 0
        ? `fetch and compile ${humanDuration(playground.compileMs)} (once per visit)`
        : 'fetch and compile 0 (already compiled)',
      `instantiate ${humanDuration(playground.instantiateMs)}`,
      `Go and ixgo start-up ${humanDuration(startup)}`,
      `parse, type-check, SSA ${humanDuration(result.loadMs)}`,
      `run ${humanDuration(result.runMs)}`,
    ].join('\n');
  });

  const memoryDetail = $derived.by(() => {
    const r = result?.runtime;
    const peak = `peak linear memory ${humanBytes(playground.memoryBytes)}`;
    if (!r) {
      return peak;
    }

    return [
      peak,
      '',
      'Go runtime, after the run:',
      `  obtained from the host  ${humanBytes(r.sys)}`,
      `  still live              ${humanBytes(r.heapAlloc)}`,
      `  allocated in total      ${humanBytes(r.totalAlloc)}`,
      `  collections             ${r.collections}`,
    ].join('\n');
  });
</script>

<footer class="status">
  <span>{lines} lines</span>

  <span class="sep" aria-hidden="true"></span>

  {#if playground.running}
    <span class="live" aria-live="polite">
      {playground.progress?.phase === 'fetching'
        ? 'fetching the interpreter…'
        : playground.progress?.phase === 'compiling'
          ? 'compiling…'
          : 'running…'}
    </span>
  {:else if playground.error}
    <span class="yp-error">failed</span>
  {:else if result}
    <span aria-live="polite" title={breakdown}>ran in {humanDuration(total)}</span>
    {#if playground.memoryBytes > 0}
      <span class="yp-faint" title={memoryDetail}>· {humanBytes(playground.memoryBytes)}</span>
    {/if}
  {:else}
    <span class="yp-faint">not run yet</span>
  {/if}

  <span class="grow"></span>

  <span class="yp-faint privacy">Runs in your browser · nothing is uploaded</span>
</footer>

<style>
  .status {
    display: flex;
    align-items: center;
    gap: var(--yp-s2);
    flex: none;
    height: 1.75rem;
    padding: 0 var(--yp-s3);
    font-size: var(--yp-fs-xs);
    color: var(--yp-fg-muted);
    background: var(--yp-bg-sunken);
    border-top: 1px solid var(--yp-line);
    font-variant-numeric: tabular-nums;
  }

  .sep {
    width: 1px;
    height: 0.9rem;
    background: var(--yp-line);
  }

  .grow {
    flex: 1;
  }

  .privacy {
    white-space: nowrap;
  }

  @media (width < 52rem) {
    .privacy {
      display: none;
    }
  }
</style>
