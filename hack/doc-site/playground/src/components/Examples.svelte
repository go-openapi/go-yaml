<script lang="ts">
  import { usePlayground } from '../lib/store.svelte';
  import { examples } from '../lib/examples';

  // The Examples menu: the scratch program and the recipes from docs/examples.

  const playground = usePlayground();

  let openList = $state(false);

</script>

<div class="wrap">
  <button
    class="yp-btn-quiet trigger"
    aria-expanded={openList}
    aria-controls="examples-list"
    onclick={() => (openList = !openList)}
    title="Load a recipe from the go-yaml docs"
  >
    <span aria-hidden="true">{openList ? '▾' : '▸'}</span>
    Examples
  </button>

  {#if openList}
    <ul id="examples-list" class="list">
      {#each examples as example (example.id)}
        <li>
          <button
            class="item"
            class:on={example.id === playground.example}
            aria-current={example.id === playground.example ? 'true' : undefined}
            onclick={() => { playground.openExample(example.id); openList = false; }}
          >
            <span class="title">
              <span class="tick" aria-hidden="true">{example.id === playground.example ? '✓' : ''}</span>
              {example.title}
            </span>
            <span class="blurb yp-faint">{example.blurb}</span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<svelte:window onclick={(e) => {
  // A click outside the menu closes it.
  if (openList && !(e.target as HTMLElement).closest('.wrap')) {
    openList = false;
  }
}} />

<style>
  .wrap {
    position: relative;
  }

  .trigger {
    gap: var(--yp-s1);
  }

  .list {
    position: absolute;
    top: calc(100% + var(--yp-s1));
    left: 0;
    z-index: 10;
    width: min(26rem, 80vw);
    margin: 0;
    padding: var(--yp-s1);
    list-style: none;
    background: var(--yp-bg-raised);
    border: 1px solid var(--yp-line-strong);
    border-radius: var(--yp-r3);
    box-shadow: var(--yp-shadow-2);
  }

  .item {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 1px;
    width: 100%;
    height: auto;
    padding: var(--yp-s2) var(--yp-s3);
    text-align: left;
    background: transparent;
    border: 0;
    border-radius: var(--yp-r2);
    white-space: normal;
  }

  .item:hover {
    background: var(--yp-bg-hover);
  }

  .item.on {
    background: var(--yp-accent-soft);
  }

  .title {
    display: flex;
    align-items: baseline;
    gap: var(--yp-s1);
    font-weight: 600;
  }

  /* Reserved whether or not it is filled, so the titles line up and the list does not shuffle
     sideways as the loaded example changes. */
  .tick {
    width: 0.8em;
    color: var(--yp-accent);
  }

  .blurb {
    padding-left: calc(0.8em + var(--yp-s1));
    font-size: var(--yp-fs-xs);
    line-height: 1.4;
  }
</style>
