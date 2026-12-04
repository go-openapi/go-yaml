<script lang="ts">
  import { usePlayground } from '../../lib/store.svelte';
  import ViewBody from './ViewBody.svelte';

  const playground = usePlayground();
</script>

<ViewBody>
  {#if !playground.result}
    <p class="yp-faint">Not run yet.</p>
  {:else if playground.result.mode === undefined && playground.result.error}
    <p class="yp-faint">The Go file does not parse, so its YAML documents cannot be found.</p>
  {:else}
    <p class="yp-faint">
      This file holds no YAML document. The tabs draw each top-level <code>const</code> or <code>var</code> set to a
      backquoted string, such as:
    </p>
    <pre class="yp-mono">const src = `name: api
ports: [80, 443]
`</pre>
  {/if}
</ViewBody>
