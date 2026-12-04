<script lang="ts">
  // A tablist, after the WAI-ARIA tabs pattern: one tab in the tab order, arrow keys move and
  // select, Home and End jump to the ends. idPrefix keeps the ids apart when two playgrounds share a
  // page.

  export type Tab = { id: string; label: string; badge?: string };

  let {
    tabs,
    active = $bindable(),
    label,
    idPrefix,
  }: {
    tabs: Tab[];
    active: string;
    label: string;
    idPrefix: string;
  } = $props();

  let buttons: HTMLButtonElement[] = $state([]);

  function focusTab(index: number) {
    const wrapped = (index + tabs.length) % tabs.length;
    active = tabs[wrapped].id;
    buttons[wrapped]?.focus();
  }

  function onKeyDown(event: KeyboardEvent, index: number) {
    switch (event.key) {
      case 'ArrowRight':
        focusTab(index + 1);
        break;
      case 'ArrowLeft':
        focusTab(index - 1);
        break;
      case 'Home':
        focusTab(0);
        break;
      case 'End':
        focusTab(tabs.length - 1);
        break;
      default:
        return;
    }
    event.preventDefault();
  }
</script>

<div class="tabs" role="tablist" aria-label={label}>
  {#each tabs as tab, i (tab.id)}
    <button
      bind:this={buttons[i]}
      role="tab"
      id="{idPrefix}-tab-{tab.id}"
      class="tab"
      class:active={active === tab.id}
      aria-selected={active === tab.id}
      aria-controls="{idPrefix}-panel-{tab.id}"
      tabindex={active === tab.id ? 0 : -1}
      onclick={() => (active = tab.id)}
      onkeydown={(e) => onKeyDown(e, i)}
    >
      {tab.label}
      {#if tab.badge}
        <span class="badge">{tab.badge}</span>
      {/if}
    </button>
  {/each}
</div>

<style>
  .tabs {
    display: flex;
    align-items: stretch;
    gap: var(--yp-s1);
    height: var(--yp-tab-h);
    padding: 0 var(--yp-s2);
    background: var(--yp-bg-sunken);
    border-bottom: 1px solid var(--yp-line);
    flex: none;
  }

  .tab {
    height: auto;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: var(--yp-fg-muted);
    font-size: var(--yp-fs-sm);
    padding: 0 var(--yp-s3);
    /* A transparent border until selected, so the label does not move when it gets one. */
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
  }

  .tab:hover {
    color: var(--yp-fg);
    background: transparent;
  }

  .tab.active {
    color: var(--yp-fg);
    border-bottom-color: var(--yp-accent);
    font-weight: 600;
  }

  .badge {
    font-size: var(--yp-fs-xs);
    font-variant-numeric: tabular-nums;
    color: var(--yp-fg-muted);
    background: var(--yp-bg-inset);
    border-radius: 999px;
    padding: 0 var(--yp-s2);
  }
</style>
