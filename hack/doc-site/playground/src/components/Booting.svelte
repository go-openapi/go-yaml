<script lang="ts">
  import { usePlayground } from '../lib/store.svelte';
  import { humanBytes } from '../lib/format';

  // The first run, while the interpreter downloads and compiles. The line names the phase, so a
  // reader can tell a slow network from a broken page.

  const playground = usePlayground();

  const p = $derived(playground.progress);

  const fraction = $derived.by(() => {
    if (p?.phase !== 'fetching' || !p.total || !p.received) {
      return null;
    }

    return Math.min(1, p.received / p.total);
  });

  const line = $derived.by(() => {
    switch (p?.phase) {
      case 'fetching':
        return p.received
          ? `Fetching the interpreter — ${humanBytes(p.received)}${p.total ? ` of ${humanBytes(p.total)}` : ''}`
          : 'Fetching the interpreter';
      case 'compiling':
        return 'Compiling the interpreter';
      default:
        return 'Running';
    }
  });
</script>

<div class="boot" role="status" aria-live="polite">
  <p class="line">{line}…</p>

  <!-- A determinate bar when the response gives a length, a moving band otherwise. -->
  <div class="track" class:indeterminate={fraction === null}>
    <div class="fill" style={fraction === null ? undefined : `width: ${fraction * 100}%`}></div>
  </div>

  {#if p?.phase === 'fetching' || p?.phase === 'compiling'}
    <p class="why yp-faint">
      go-yaml and the ixgo Go interpreter, compiled to WebAssembly. Your browser fetches it once and
      caches it, so later runs start straight away.
    </p>
  {/if}
</div>

<style>
  .boot {
    display: flex;
    flex-direction: column;
    gap: var(--yp-s2);
    padding: var(--yp-s5) var(--yp-s4);
    max-width: 32rem;
  }

  .line {
    font-size: var(--yp-fs-sm);
    color: var(--yp-fg-muted);
    font-variant-numeric: tabular-nums;
  }

  .track {
    height: 3px;
    background: var(--yp-bg-inset);
    border-radius: 999px;
    overflow: hidden;
  }

  .fill {
    height: 100%;
    background: var(--yp-accent);
    transition: width 120ms linear;
  }

  .track.indeterminate .fill {
    width: 35%;
    animation: sweep 1.1s ease-in-out infinite;
  }

  @keyframes sweep {
    from { margin-left: -35%; }
    to { margin-left: 100%; }
  }

  .why {
    font-size: var(--yp-fs-xs);
    line-height: 1.5;
  }

  @media (prefers-reduced-motion: reduce) {
    .track.indeterminate .fill {
      width: 100%;
      animation: none;
      opacity: 0.4;
    }
  }
</style>
