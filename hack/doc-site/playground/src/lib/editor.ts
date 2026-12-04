// The CodeMirror extensions for the source pane: line numbers, a gutter for the error that stopped
// the file, and a theme drawn from the design tokens.

import {
  EditorView, gutter, GutterMarker, lineNumbers,
  highlightActiveLine, highlightActiveLineGutter, drawSelection, rectangularSelection,
} from '@codemirror/view';
import { EditorState, StateEffect, StateField } from '@codemirror/state';
import { HighlightStyle, syntaxHighlighting } from '@codemirror/language';
import { tags } from '@lezer/highlight';
import type { Severity } from './types';

// ---- the diagnostics gutter ---------------------------------------------

export type GutterMark = { line: number; severity: Severity; title: string };

export const setMarks = StateEffect.define<GutterMark[]>();

class SeverityMarker extends GutterMarker {
  constructor(private readonly severity: Severity, private readonly title: string) {
    super();
  }

  override eq(other: SeverityMarker): boolean {
    return other.severity === this.severity && other.title === this.title;
  }

  override toDOM(): Node {
    const dot = document.createElement('span');
    dot.className = `yp-cm-mark yp-cm-mark-${this.severity}`;
    dot.title = this.title;
    // Decoration only: the output pane prints the same error as text.
    dot.setAttribute('aria-hidden', 'true');

    return dot;
  }
}

const marksField = StateField.define<GutterMark[]>({
  create: () => [],
  update(current, tr) {
    for (const effect of tr.effects) {
      if (effect.is(setMarks)) {
        return effect.value;
      }
    }

    return current;
  },
});

const diagnosticsGutter = gutter({
  class: 'yp-cm-gutter',
  // A gutter redraws on document and viewport changes only; a new set of marks must ask for it.
  lineMarkerChange: (update) => update.transactions.some((tr) => tr.effects.some((e) => e.is(setMarks))),
  lineMarker(view, line) {
    const at = view.state.doc.lineAt(line.from).number;
    // Worst first: a line carrying both an error and a hint is an error line.
    const order: Severity[] = ['error', 'warning', 'hint'];
    const here = view.state.field(marksField).filter((m) => m.line === at);
    if (!here.length) {
      return null;
    }
    here.sort((a, b) => order.indexOf(a.severity) - order.indexOf(b.severity));

    return new SeverityMarker(here[0].severity, here.map((m) => m.title).join('\n'));
  },
  initialSpacer: () => new SeverityMarker('hint', ''),
});

// ---- theme ---------------------------------------------------------------

// Drawn entirely from the design tokens, so the editor follows the theme with everything else rather
// than shipping a light and a dark variant of its own.
const theme = EditorView.theme({
  '&': {
    height: '100%',
    minHeight: '0',
    fontSize: 'var(--yp-fs-md)',
    backgroundColor: 'var(--yp-bg)',
    color: 'var(--yp-fg)',
  },
  '.cm-scroller': {
    fontFamily: 'var(--yp-font-mono)',
    lineHeight: 'var(--yp-lh-code)',
    overscrollBehavior: 'contain',
  },
  '.cm-content': { padding: 'var(--yp-s2) 0' },
  '.cm-gutters': {
    backgroundColor: 'var(--yp-bg)',
    color: 'var(--yp-fg-faint)',
    border: 'none',
  },
  '.cm-lineNumbers .cm-gutterElement': { padding: '0 var(--yp-s2) 0 var(--yp-s3)' },
  '.cm-activeLine': { backgroundColor: 'var(--yp-bg-inset)' },
  '.cm-activeLineGutter': {
    backgroundColor: 'var(--yp-bg-inset)',
    color: 'var(--yp-fg)',
    fontWeight: '600',
  },
  '&.cm-focused': { outline: 'none' },
  '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection': {
    backgroundColor: 'var(--yp-accent-soft)',
  },
  '.cm-cursor': { borderLeftColor: 'var(--yp-fg)' },

  '.yp-cm-gutter': { width: '0.9rem' },
  '.yp-cm-mark': {
    display: 'block',
    width: '6px',
    height: '6px',
    margin: '0.45em auto 0',
    borderRadius: '50%',
  },
  '.yp-cm-mark-error': { backgroundColor: 'var(--yp-error)' },
  '.yp-cm-mark-warning': { backgroundColor: 'var(--yp-warning)' },
  '.yp-cm-mark-hint': { backgroundColor: 'var(--yp-hint)' },
});

const syntax = HighlightStyle.define([
  { tag: [tags.keyword, tags.moduleKeyword, tags.controlKeyword], color: 'var(--yp-syn-keyword)' },
  { tag: [tags.typeName, tags.className, tags.namespace], color: 'var(--yp-syn-type)' },
  { tag: [tags.string, tags.special(tags.string)], color: 'var(--yp-syn-string)' },
  { tag: [tags.number, tags.bool, tags.null], color: 'var(--yp-syn-number)' },
  { tag: [tags.comment, tags.lineComment, tags.blockComment], color: 'var(--yp-syn-comment)', fontStyle: 'italic' },
  { tag: [tags.propertyName, tags.definition(tags.propertyName)], color: 'var(--yp-syn-property)' },
  { tag: [tags.function(tags.variableName), tags.definition(tags.function(tags.variableName))], color: 'var(--yp-syn-func)' },
  { tag: [tags.operator, tags.punctuation, tags.separator], color: 'var(--yp-fg-muted)' },
]);

export const baseExtensions = [
  lineNumbers(),
  highlightActiveLine(),
  highlightActiveLineGutter(),
  drawSelection(),
  rectangularSelection(),
  diagnosticsGutter,
  marksField,
  syntaxHighlighting(syntax),
  theme,
  EditorView.lineWrapping,
];

// scrollTo puts a line in view without yanking it to the top, which loses the context around it.
export function scrollTo(view: EditorView, line: number) {
  const clamped = Math.max(1, Math.min(line, view.state.doc.lines));
  const pos = view.state.doc.line(clamped).from;
  view.dispatch({ effects: EditorView.scrollIntoView(pos, { y: 'center' }) });
}

export function lineOfSelection(state: EditorState): number {
  return state.doc.lineAt(state.selection.main.head).number;
}
