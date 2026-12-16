<script lang="ts">
  import { usePlayground, type View } from '../lib/store.svelte';
  import { documentLabel } from '../lib/documents';
  import { Tabs, type Tab } from '@go-openapi/playground/components';
  import OutputPane from './OutputPane.svelte';
  import TokensView from './yaml/TokensView.svelte';
  import TreeView from './yaml/TreeView.svelte';
  import JsonView from './yaml/JsonView.svelte';
  import ColorizedView from './yaml/ColorizedView.svelte';
  import NoDocument from './yaml/NoDocument.svelte';

  const playground = usePlayground();
  const id = $props.id();

  const documents = $derived(playground.result?.documents ?? []);
  const doc = $derived(playground.document);

  const tabs: Tab[] = [
    { id: 'output', label: 'Output' },
    { id: 'tokens', label: 'Tokens' },
    { id: 'ast', label: 'AST' },
    { id: 'json', label: 'JSON' },
    { id: 'colorized', label: 'Colorized' },
  ];
</script>

<section class="pane">
  <div class="bar">
    <Tabs {tabs} bind:active={() => playground.view, (v) => (playground.view = v as View)} label="Results" idPrefix={id} />
    {#if playground.view !== 'output' && documents.length > 1}
      <label class="picker">
        <span class="pg-faint">document</span>
        <select value={doc?.name} onchange={(e) => (playground.documentName = e.currentTarget.value)}>
          {#each documents as d (d.name)}
            <option value={d.name}>{documentLabel(d)}</option>
          {/each}
        </select>
      </label>
    {/if}
  </div>

  <div class="panel" role="tabpanel" id="{id}-panel-{playground.view}" aria-labelledby="{id}-tab-{playground.view}">
    {#if playground.view === 'output'}
      <OutputPane />
    {:else if !doc}
      <NoDocument />
    {:else if playground.view === 'tokens'}
      <TokensView {doc} />
    {:else if playground.view === 'ast'}
      <TreeView {doc} />
    {:else if playground.view === 'json'}
      <JsonView {doc} />
    {:else}
      <ColorizedView {doc} />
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

  .bar {
    display: flex;
    align-items: stretch;
    flex: none;
    background: var(--pg-bg-sunken);
    border-bottom: 1px solid var(--pg-line);
  }

  .bar :global(.tabs) {
    flex: 1;
    border-bottom: 0;
  }

  .picker {
    display: flex;
    align-items: center;
    gap: var(--pg-s2);
    padding: 0 var(--pg-s3);
    font-size: var(--pg-fs-sm);
  }

  .picker select {
    font: inherit;
    color: var(--pg-fg);
    background: var(--pg-bg);
    border: 1px solid var(--pg-line);
    border-radius: var(--pg-r1);
    padding: 0 var(--pg-s1);
  }

  .panel {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
  }
</style>
