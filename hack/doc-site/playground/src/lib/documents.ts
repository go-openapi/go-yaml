import type { Span, YamlDocument } from './types';

// Helpers for the YAML tabs: the views cut each token, node and span out of the Go text that ran.

/** A piece of a document's text, with the class colorize gave it, or none for the text between. */
export type Segment = { text: string; from: number; class?: string };

// segments cuts text into the spans and the text between them, in order. A span that overlaps the
// one before it is dropped.
export function segments(text: string, spans: Span[]): Segment[] {
  const out: Segment[] = [];
  let at = 0;
  for (const span of spans) {
    if (span.from < at || span.to > text.length) {
      continue;
    }
    if (span.from > at) {
      out.push({ text: text.slice(at, span.from), from: at });
    }
    out.push({ text: text.slice(span.from, span.to), from: span.from, class: span.class });
    at = span.to;
  }
  if (at < text.length) {
    out.push({ text: text.slice(at), from: at });
  }

  return out;
}

/** documentText returns the document's text, cut from the Go file that ran. */
export function documentText(source: string, doc: YamlDocument): string {
  const end = source.indexOf('`', doc.from);

  return source.slice(doc.from, end < 0 ? undefined : end);
}

/** fileLine turns a line of the document into a line of the Go file. */
export function fileLine(doc: YamlDocument, line: number): number {
  return doc.line + line - 1;
}

export function documentLabel(doc: YamlDocument): string {
  return `${doc.name} (line ${doc.line})`;
}
