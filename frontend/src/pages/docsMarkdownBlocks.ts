export type CalloutVariant = "note" | "tip" | "important" | "warning" | "danger";
export type AccordionEntry = { id: string; question: string; answer: string };
export type CodeTabEntry = { label: string; language: string; code: string };
export type CardGridEntry = { title: string; href: string; description: string };

export type DocBlock =
  | { kind: "markdown"; source: string }
  | { kind: "callout"; variant: CalloutVariant; title: string; body: string }
  | { kind: "accordion"; items: AccordionEntry[] }
  | { kind: "code_tabs"; items: CodeTabEntry[] }
  | { kind: "card_grid"; items: CardGridEntry[] };

const FENCE_LANG_ALIASES: Readonly<Record<string, string>> = {
  sh: "bash", shell: "bash", zsh: "bash", console: "bash", terminal: "bash",
  yml: "yaml", ts: "typescript", cts: "typescript", mts: "typescript",
  js: "javascript", cjs: "javascript", mjs: "javascript",
  py: "python", python3: "python", golang: "go",
  pg: "sql", postgres: "sql", postgresql: "sql", psql: "sql",
  md: "markdown", mdx: "markdown", rb: "ruby", rs: "rust",
  dockerfile: "docker", plaintext: "text", txt: "text",
};

const CALLOUT_LABELS: Readonly<Record<string, CalloutVariant>> = {
  note: "note", info: "note", "\u6ce8\u610f": "note", "\u8bf4\u660e": "note",
  tip: "tip", hint: "tip", "best practice": "tip",
  "\u63d0\u793a": "tip", "\u6280\u5de7": "tip", "\u6700\u4f73\u5b9e\u8df5": "tip",
  important: "important", invariant: "important", key: "important",
  "\u91cd\u8981": "important", "\u94c1\u5f8b": "important", "\u4e0d\u53d8\u91cf": "important",
  warning: "warning", caution: "warning",
  "\u8b66\u544a": "warning", "\u8c28\u614e": "warning", "\u6ce8\u610f\u98ce\u9669": "warning",
  danger: "danger", critical: "danger", breaking: "danger",
  "\u5371\u9669": "danger", "\u4e25\u7981": "danger",
};

const BARE_CALLOUT_PREFIXES: ReadonlyArray<readonly [string, CalloutVariant]> = [
  ["\u6ce8\u610f\u98ce\u9669", "warning"], ["\u6700\u4f73\u5b9e\u8df5", "tip"], ["\u4e0d\u53d8\u91cf", "important"],
  ["\u6ce8\u610f", "note"], ["\u8bf4\u660e", "note"], ["\u63d0\u793a", "tip"], ["\u6280\u5de7", "tip"],
  ["\u91cd\u8981", "important"], ["\u94c1\u5f8b", "important"], ["\u8b66\u544a", "warning"],
  ["\u8c28\u614e", "warning"], ["\u5371\u9669", "danger"], ["\u4e25\u7981", "danger"],
];

export function canonicalFenceLang(raw?: string): string {
  if (!raw) return "";
  const token = raw.trim().split(/\s+/)[0]?.toLowerCase() ?? "";
  return token ? (FENCE_LANG_ALIASES[token] ?? token) : "";
}

type RawSegment =
  | { kind: "blank"; startLine: number; endLine: number }
  | { kind: "fence"; startLine: number; endLine: number; language: string; code: string }
  | { kind: "blockquote"; startLine: number; endLine: number; lines: string[] }
  | { kind: "bold_label"; startLine: number; endLine: number; label: string }
  | { kind: "list"; startLine: number; endLine: number; lines: string[] }
  | { kind: "heading"; startLine: number; endLine: number }
  | { kind: "other"; startLine: number; endLine: number };

const FAQ_HEADER_RE =
  /^(?:\*\*(?:faq|q|\u95ee|\u5e38\u89c1\u95ee\u9898)\s*[:\uff1a]\s*([^*]+?)\*\*\s*(.*)$|\*\*(?:faq|q|\u95ee|\u5e38\u89c1\u95ee\u9898)\*\*\s*[:\uff1a]\s*(.+)$)/i;

function isFaqHeaderLine(strippedLine: string): boolean {
  return FAQ_HEADER_RE.test(strippedLine.trim());
}

function parseFaqLines(lines: string[]): { question: string; answer: string } | null {
  const first = (lines[0] ?? "").trim();
  const match = first.match(FAQ_HEADER_RE);
  if (!match) return null;
  const restAnswer = lines.slice(1).join("\n").trim();
  if (match[1] !== undefined) {
    const question = match[1].trim();
    const inlineTail = (match[2] ?? "").replace(/^(?:[:\uff1a]|\u2014|\u2013|--|-)\s{0,}/, "").trim();
    const answer = [inlineTail, restAnswer].filter(Boolean).join("\n").trim();
    return question ? { question, answer } : null;
  }
  const question = (match[3] ?? "").trim();
  return question ? { question, answer: restAnswer } : null;
}

function parseCalloutLines(lines: string[]): { variant: CalloutVariant; title: string; body: string } | null {
  if (parseFaqLines(lines)) return null;
  const first = (lines[0] ?? "").trim();
  const restBody = lines.slice(1).join("\n").trim();
  const gfm = first.match(/^\[!(NOTE|INFO|TIP|HINT|IMPORTANT|WARNING|CAUTION|DANGER|CRITICAL)\]\s*(.*)$/i);
  if (gfm) {
    const variant = CALLOUT_LABELS[gfm[1].toLowerCase()];
    if (!variant) return null;
    const inlineText = (gfm[2] ?? "").trim();
    return inlineText && restBody
      ? { variant, title: inlineText, body: restBody }
      : { variant, title: "", body: inlineText || restBody };
  }
  const bold = first.match(/^\*\*([^*]+)\*\*\s*(.*)$/);
  if (bold) {
    const boldInner = bold[1].trim();
    const cleanAfter = (bold[2] ?? "").replace(/^(?:[:\uff1a]|\u2014|\u2013|--|-)\s{0,}/, "").trim();
    const exactVariant = CALLOUT_LABELS[boldInner.replace(/[:\uff1a]+$/, "").trim().toLowerCase()];
    if (exactVariant) {
      return { variant: exactVariant, title: "", body: [cleanAfter, restBody].filter(Boolean).join("\n").trim() };
    }
    const titled = boldInner.match(/^([^:\uff1a]+)[:\uff1a]\s*(.+)$/);
    if (titled) {
      const titledVariant = CALLOUT_LABELS[titled[1].trim().toLowerCase()];
      if (titledVariant) {
        const candidateTitle = titled[2].trim();
        const combinedBody = [cleanAfter, restBody].filter(Boolean).join("\n").trim();
        return combinedBody
          ? { variant: titledVariant, title: candidateTitle, body: combinedBody }
          : { variant: titledVariant, title: "", body: candidateTitle };
      }
    }
  }
  for (const [prefix, variant] of BARE_CALLOUT_PREFIXES) {
    if (first.startsWith(prefix)) {
      const tail = first.slice(prefix.length);
      if (/^\s*[:\uff1a]/.test(tail)) {
        const inlineBody = tail.replace(/^\s*[:\uff1a]\s{0,}/, "").trim();
        return { variant, title: "", body: [inlineBody, restBody].filter(Boolean).join("\n").trim() };
      }
    }
  }
  return null;
}

export function parseCardListItem(line: string): CardGridEntry | null {
  const bullet = line.match(/^ {0,3}[-*+]\s+(.+)$/);
  if (!bullet) return null;
  const rest = bullet[1].trim();
  const patterns = [
    /^\*\*\[([^\]]+)\]\(([^)\s]+)\)\*\*\s*(?:[:\uff1a]\s*|\s+(?:\u2014|\u2013|--|-)\s+)(.+)$/,
    /^\*\*\[([^\]]+)\]\(([^)\s]+)\)[:\uff1a]\*\*\s*(.+)$/,
    /^\[\*\*([^\]]+)\*\*\]\(([^)\s]+)\)\s*(?:[:\uff1a]\s*|\s+(?:\u2014|\u2013|--|-)\s+)(.+)$/,
    /^\[([^\]]+)\]\(([^)\s]+)\)\s*(?:[:\uff1a]\s*|\s+(?:\u2014|\u2013|--|-)\s+)(.+)$/,
  ];
  for (const pattern of patterns) {
    const match = rest.match(pattern);
    if (match) {
      const title = match[1].replace(/^\*\*|\*\*$/g, "").trim();
      const href = match[2].trim();
      const description = match[3].replace(/\[([^\]]+)\]\([^)]{0,}\)/g, "$1").trim();
      if (title && href && description) return { title, href, description };
    }
  }
  return null;
}

function slugifyId(text: string, fallbackIndex: number): string {
  const slug = text.toLowerCase().replace(/[^a-z0-9\u4e00-\u9fff]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 48);
  return slug ? `faq-${fallbackIndex}-${slug}` : `faq-${fallbackIndex}`;
}

function scanSegments(lines: string[]): RawSegment[] {
  const segments: RawSegment[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (line.trim() === "") {
      const start = i;
      while (i < lines.length && lines[i].trim() === "") i += 1;
      segments.push({ kind: "blank", startLine: start, endLine: i - 1 });
      continue;
    }
    const fenceOpen = line.match(/^ {0,3}(`{3,}|~{3,})(.*)$/);
    if (fenceOpen) {
      const start = i;
      const markerChar = fenceOpen[1][0];
      const markerLen = fenceOpen[1].length;
      const language = canonicalFenceLang(fenceOpen[2]);
      const codeLines: string[] = [];
      i += 1;
      while (i < lines.length) {
        const closeMatch = lines[i].match(/^ {0,3}(`{3,}|~{3,})\s*$/);
        if (closeMatch && closeMatch[1][0] === markerChar && closeMatch[1].length >= markerLen) {
          i += 1;
          break;
        }
        codeLines.push(lines[i]);
        i += 1;
      }
      segments.push({ kind: "fence", startLine: start, endLine: i - 1, language, code: codeLines.join("\n") });
      continue;
    }
    if (/^ {0,3}>/.test(line)) {
      let quoteStart = i;
      let quoteLines: string[] = [];
      while (i < lines.length && /^ {0,3}>/.test(lines[i])) {
        const stripped = lines[i].replace(/^ {0,3}> ?/, "");
        if (quoteLines.length > 0 && isFaqHeaderLine(quoteLines[0]) && isFaqHeaderLine(stripped)) {
          while (quoteLines.length > 1 && quoteLines[quoteLines.length - 1].trim() === "") quoteLines.pop();
          segments.push({ kind: "blockquote", startLine: quoteStart, endLine: i - 1, lines: quoteLines });
          quoteStart = i;
          quoteLines = [stripped];
        } else {
          quoteLines.push(stripped);
        }
        i += 1;
      }
      segments.push({ kind: "blockquote", startLine: quoteStart, endLine: i - 1, lines: quoteLines });
      continue;
    }
    if (/^ {0,3}#{1,6}\s+\S/.test(line)) {
      segments.push({ kind: "heading", startLine: i, endLine: i });
      i += 1;
      continue;
    }
    const boldMatch = line.match(/^ {0,3}\*\*([^*\n]{1,40})\*\*\s*$/);
    const prevIsBoundary = i === 0 || lines[i - 1].trim() === "";
    const nextIsBoundary =
      i + 1 >= lines.length || lines[i + 1].trim() === "" || /^ {0,3}(`{3,}|~{3,})/.test(lines[i + 1]);
    if (boldMatch && prevIsBoundary && nextIsBoundary) {
      const label = boldMatch[1].replace(/[:\uff1a]+$/, "").trim();
      if (label.length >= 1 && label.length <= 40) {
        segments.push({ kind: "bold_label", startLine: i, endLine: i, label });
        i += 1;
        continue;
      }
    }
    if (/^ {0,3}[-*+]\s+/.test(line)) {
      const start = i;
      const listLines: string[] = [];
      while (i < lines.length) {
        if (/^ {0,3}[-*+]\s+/.test(lines[i]) || /^ {2,}\S/.test(lines[i])) {
          listLines.push(lines[i]);
          i += 1;
          continue;
        }
        if (
          lines[i].trim() === "" &&
          i + 1 < lines.length &&
          /^ {0,3}[-*+]\s+/.test(lines[i + 1]) &&
          parseCardListItem(listLines[0] ?? "") !== null &&
          parseCardListItem(lines[i + 1]) !== null
        ) {
          i += 1;
          continue;
        }
        break;
      }
      segments.push({ kind: "list", startLine: start, endLine: i - 1, lines: listLines });
      continue;
    }
    const start = i;
    while (
      i < lines.length &&
      lines[i].trim() !== "" &&
      !/^ {0,3}(`{3,}|~{3,})/.test(lines[i]) &&
      !/^ {0,3}>/.test(lines[i]) &&
      !/^ {0,3}#{1,6}\s+\S/.test(lines[i]) &&
      !/^ {0,3}[-*+]\s+/.test(lines[i])
    ) {
      i += 1;
    }
    segments.push({ kind: "other", startLine: start, endLine: i - 1 });
  }
  return segments;
}

function nextNonBlankIndex(segments: RawSegment[], from: number): number {
  let idx = from;
  while (idx < segments.length && segments[idx].kind === "blank") idx += 1;
  return idx;
}

function rewriteCanonicalFences(markdownChunk: string): string {
  const chunkLines = markdownChunk.split("\n");
  let activeChar = "";
  let activeLen = 0;
  for (let i = 0; i < chunkLines.length; i += 1) {
    const line = chunkLines[i];
    if (!activeChar) {
      const open = line.match(/^( {0,3})(`{3,}|~{3,})(.*)$/);
      if (open) {
        activeChar = open[2][0];
        activeLen = open[2].length;
        chunkLines[i] = `${open[1]}${open[2]}${canonicalFenceLang(open[3])}`;
      }
    } else {
      const close = line.match(/^ {0,3}(`{3,}|~{3,})\s*$/);
      if (close && close[1][0] === activeChar && close[1].length >= activeLen) {
        activeChar = "";
        activeLen = 0;
      }
    }
  }
  return chunkLines.join("\n");
}

export function parseDocBlocks(source: string): DocBlock[] {
  const normalized = source.replace(/\r\n?/g, "\n");
  if (!normalized.trim()) return [];
  const lines = normalized.split("\n");
  const segments = scanSegments(lines);
  const blocks: DocBlock[] = [];
  let mdStart: number | null = null;
  let mdEnd: number | null = null;

  const flushMarkdown = () => {
    if (mdStart !== null && mdEnd !== null) {
      const rawSlice = lines.slice(mdStart, mdEnd + 1).join("\n").trim();
      if (rawSlice) blocks.push({ kind: "markdown", source: rewriteCanonicalFences(rawSlice) });
    }
    mdStart = null;
    mdEnd = null;
  };

  let idx = 0;
  while (idx < segments.length) {
    const seg = segments[idx];
    if (seg.kind === "blank") {
      idx += 1;
      continue;
    }
    if (seg.kind === "bold_label") {
      const tabItems: CodeTabEntry[] = [];
      let cursor = idx;
      while (cursor < segments.length) {
        const labelSeg = segments[cursor];
        if (labelSeg.kind !== "bold_label") break;
        const fenceIdx = nextNonBlankIndex(segments, cursor + 1);
        const fenceSeg = segments[fenceIdx];
        if (!fenceSeg || fenceSeg.kind !== "fence") break;
        tabItems.push({ label: labelSeg.label, language: fenceSeg.language, code: fenceSeg.code });
        cursor = nextNonBlankIndex(segments, fenceIdx + 1);
      }
      if (tabItems.length >= 2) {
        flushMarkdown();
        blocks.push({ kind: "code_tabs", items: tabItems });
        idx = cursor;
        continue;
      }
    }
    if (seg.kind === "blockquote") {
      const firstFaq = parseFaqLines(seg.lines);
      if (firstFaq) {
        const faqRaw = [firstFaq];
        let cursor = nextNonBlankIndex(segments, idx + 1);
        while (cursor < segments.length) {
          const nextSeg = segments[cursor];
          if (nextSeg.kind !== "blockquote") break;
          const parsed = parseFaqLines(nextSeg.lines);
          if (!parsed) break;
          faqRaw.push(parsed);
          cursor = nextNonBlankIndex(segments, cursor + 1);
        }
        if (faqRaw.length >= 2) {
          flushMarkdown();
          blocks.push({
            kind: "accordion",
            items: faqRaw.map((entry, entryIdx) => ({
              id: slugifyId(entry.question, entryIdx + 1),
              question: entry.question,
              answer: entry.answer,
            })),
          });
          idx = cursor;
          continue;
        }
      }
      const callout = parseCalloutLines(seg.lines);
      if (callout) {
        flushMarkdown();
        blocks.push({ kind: "callout", variant: callout.variant, title: callout.title, body: callout.body });
        idx += 1;
        continue;
      }
    }
    if (seg.kind === "list") {
      const parsedCards = seg.lines.map(parseCardListItem);
      if (parsedCards.length >= 2 && parsedCards.every((entry): entry is CardGridEntry => entry !== null)) {
        flushMarkdown();
        blocks.push({ kind: "card_grid", items: parsedCards });
        idx += 1;
        continue;
      }
    }
    if (mdStart === null) mdStart = seg.startLine;
    mdEnd = seg.endLine;
    idx += 1;
  }
  flushMarkdown();
  return blocks;
}

export function isRichEditableBlock(block: string): boolean {
  const trimmed = block.trim();
  if (!trimmed) return false;
  const parsed = parseDocBlocks(trimmed);
  if (parsed.length !== 1 || parsed[0].kind !== "markdown") return true;
  if (/^(```[^\n]*\n)([\s\S]*)(\n```)$/.test(trimmed)) return false;
  return trimmed.includes("\n");
}

export function splitEditableBlocks(body: string): string[] {
  const normalized = body.replace(/\r\n?/g, "\n");
  if (!normalized.trim()) return [];
  const lines = normalized.split("\n");
  const segments = scanSegments(lines);
  const blocks: string[] = [];
  let idx = 0;
  while (idx < segments.length) {
    const seg = segments[idx];
    if (seg.kind === "blank") {
      idx += 1;
      continue;
    }
    if (seg.kind === "bold_label") {
      let count = 0;
      let cursor = idx;
      let lastEndLine = seg.endLine;
      while (cursor < segments.length) {
        const labelSeg = segments[cursor];
        if (labelSeg.kind !== "bold_label") break;
        const fenceIdx = nextNonBlankIndex(segments, cursor + 1);
        const fenceSeg = segments[fenceIdx];
        if (!fenceSeg || fenceSeg.kind !== "fence") break;
        count += 1;
        lastEndLine = fenceSeg.endLine;
        cursor = nextNonBlankIndex(segments, fenceIdx + 1);
      }
      if (count >= 2) {
        blocks.push(lines.slice(seg.startLine, lastEndLine + 1).join("\n").trim());
        idx = cursor;
        continue;
      }
    }
    if (seg.kind === "blockquote" && parseFaqLines(seg.lines)) {
      let count = 1;
      let cursor = nextNonBlankIndex(segments, idx + 1);
      let lastEndLine = seg.endLine;
      while (cursor < segments.length) {
        const nextSeg = segments[cursor];
        if (nextSeg.kind !== "blockquote" || !parseFaqLines(nextSeg.lines)) break;
        count += 1;
        lastEndLine = nextSeg.endLine;
        cursor = nextNonBlankIndex(segments, cursor + 1);
      }
      if (count >= 2) {
        blocks.push(lines.slice(seg.startLine, lastEndLine + 1).join("\n").trim());
        idx = cursor;
        continue;
      }
    }
    const slice = lines.slice(seg.startLine, seg.endLine + 1).join("\n").trim();
    if (slice) blocks.push(slice);
    idx += 1;
  }
  return blocks;
}
