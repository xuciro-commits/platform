export type SseFrame = { event: string; data: string };

export function parseSseFrame(frame: string): SseFrame | null {
  let event = "";
  let data = "";
  for (const line of frame.split("\n")) {
    if (line.startsWith("event:")) event = line.slice(6).trim();
    else if (line.startsWith("data:")) data += (data ? "\n" : "") + line.slice(5).trim();
  }
  return event ? { event, data } : null;
}

export async function readSseFrames(
  body: ReadableStream<Uint8Array>,
  shouldContinue: () => boolean,
  onFrame: (frame: SseFrame) => void,
): Promise<void> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  for (;;) {
    const { done, value } = await reader.read();
    if (done || !shouldContinue()) break;
    buffer += decoder.decode(value, { stream: true });
    for (let idx = buffer.indexOf("\n\n"); idx >= 0; idx = buffer.indexOf("\n\n")) {
      const chunk = buffer.slice(0, idx);
      buffer = buffer.slice(idx + 2);
      const parsed = parseSseFrame(chunk);
      if (parsed) onFrame(parsed);
    }
  }
}
