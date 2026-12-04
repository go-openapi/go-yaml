<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { EditorView, keymap } from '@codemirror/view';
  import { EditorState, Compartment, type Extension } from '@codemirror/state';
  import { defaultKeymap, history, historyKeymap } from '@codemirror/commands';
  import { baseExtensions, setMarks, type GutterMark } from '../lib/editor';
  import type { CursorRequest } from '../lib/store.svelte';

  let {
    text,
    language,
    readonly = false,
    marks = [],
    cursorTo = null,
    onChange,
    label,
  }: {
    text: string;
    language: Extension;
    readonly?: boolean;
    marks?: GutterMark[];
    /** Bumped by the caller to move the cursor, to a line or onto a range, and scroll to it. */
    cursorTo?: CursorRequest | null;
    onChange?: (text: string) => void;
    label: string;
  } = $props();

  let host: HTMLDivElement;
  let view: EditorView | null = null;
  const languageOf = new Compartment();

  onMount(() => {
    view = new EditorView({
      parent: host,
      state: EditorState.create({
        doc: text,
        extensions: [
          keymap.of([...defaultKeymap, ...historyKeymap]),
          history(),
          languageOf.of(language),
          EditorState.readOnly.of(readonly),
          EditorView.contentAttributes.of({ 'aria-label': label }),
          ...baseExtensions,
          EditorView.updateListener.of((update) => {
            if (update.docChanged && !readonly) {
              onChange?.(update.state.doc.toString());
            }
          }),
        ],
      }),
    });
  });

  onDestroy(() => view?.destroy());

  // Write the text back only when it differs, or each keystroke's round trip through the store
  // would move the cursor to the end.
  $effect(() => {
    const next = text;
    if (view && next !== view.state.doc.toString()) {
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: next } });
    }
  });

  $effect(() => {
    view?.dispatch({ effects: languageOf.reconfigure(language) });
  });

  $effect(() => {
    view?.dispatch({ effects: setMarks.of(marks) });
  });

  $effect(() => {
    const ask = cursorTo;
    if (!view || !ask) {
      return;
    }
    const length = view.state.doc.length;
    let selection: { anchor: number; head?: number };
    if ('line' in ask) {
      const clamped = Math.max(1, Math.min(ask.line, view.state.doc.lines));
      selection = { anchor: view.state.doc.line(clamped).from };
    } else {
      selection = { anchor: Math.min(ask.from, length), head: Math.min(ask.to, length) };
    }
    view.dispatch({ selection, scrollIntoView: true });
    view.focus();
  });
</script>

<div class="editor" bind:this={host}></div>

<style>
  .editor {
    flex: 1;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
  }

  .editor :global(.cm-editor) {
    height: 100%;
  }
</style>
