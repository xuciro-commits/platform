import { useEffect, useState } from "react";
import { useSession } from "./session";

export type VoiceCaption = {
  callId: string;
  seq: number;
  speaker: string;
  start: number;
  end: number;
  text: string;
  model?: string;
  elapsedMs?: number;
  at?: string;
};

export type VoiceCaptionStatus = "connecting" | "live" | "unavailable";

function parseCaptionFrame(frame: string): { event: string; data: string } | null {
  let event = "";
  let data = "";
  for (const line of frame.split("\n")) {
    if (line.startsWith("event:")) event = line.slice(6).trim();
    else if (line.startsWith("data:")) data += (data ? "\n" : "") + line.slice(5).trim();
  }
  return event ? { event, data } : null;
}

export function useVoiceCaptions(callId: string): { items: VoiceCaption[]; status: VoiceCaptionStatus } {
  const session = useSession();
  const token = session?.token;
  const tenant = session?.tenant;
  const [items, setItems] = useState<VoiceCaption[]>([]);
  const [status, setStatus] = useState<VoiceCaptionStatus>("connecting");

  useEffect(() => {
    setItems([]);
    if (!callId || !token || !tenant) return;
    let closed = false;
    let active: AbortController | null = null;
    let retryTimer: number | undefined;

    const connect = async (delayMs: number) => {
      if (closed) return;
      const controller = new AbortController();
      active = controller;
      setStatus("connecting");
      try {
        const res = await fetch(`/v1/voice/calls/${encodeURIComponent(callId)}/captions`, {
          headers: { authorization: `Bearer ${token}`, "Platform-Tenant": tenant },
          signal: controller.signal,
        });
        if (closed) return;
        if (!res.ok || !res.body) {
          setStatus("unavailable");
          return;
        }
        setStatus("live");
        delayMs = 800;
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";
        for (;;) {
          const { done, value } = await reader.read();
          if (done || closed) break;
          buffer += decoder.decode(value, { stream: true });
          for (let end = buffer.indexOf("\n\n"); end >= 0; end = buffer.indexOf("\n\n")) {
            const raw = buffer.slice(0, end);
            buffer = buffer.slice(end + 2);
            const parsed = parseCaptionFrame(raw);
            if (!parsed || parsed.event !== "caption") continue;
            try {
              const evt = JSON.parse(parsed.data) as VoiceCaption;
              setItems((prev) => {
                if (prev.some((p) => p.seq === evt.seq)) return prev;
                const next = [...prev, evt];
                return next.length > 100 ? next.slice(-100) : next;
              });
            } catch {
              continue;
            }
          }
        }
      } catch {
        if (closed) return;
      }
      if (!closed) {
        retryTimer = window.setTimeout(() => void connect(Math.min(delayMs * 2, 5000)), delayMs);
      }
    };

    void connect(800);
    return () => {
      closed = true;
      if (retryTimer !== undefined) window.clearTimeout(retryTimer);
      active?.abort();
    };
  }, [callId, token, tenant]);

  return { items, status };
}
