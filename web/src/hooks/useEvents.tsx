import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { KNOWN_EVENT_TYPES, mergeEvents, parseNasEvent } from "@/lib/events";
import { withBase } from "@/lib/base";
import type { NasEvent } from "@/types/api";

interface EventsContextValue {
  events: NasEvent[];
  connected: boolean;
  loading: boolean;
}

const EventsContext = createContext<EventsContextValue | null>(null);

const MAX_EVENTS = 100;

/**
 * Subscribes to /api/events/stream. The backend sends named SSE events
 * (`event: <type>`), so each known event type is registered explicitly and
 * anonymous `message` events are handled as a fallback.
 */
export function EventsProvider({ children, enabled }: { children: ReactNode; enabled: boolean }) {
  const [events, setEvents] = useState<NasEvent[]>([]);
  const [connected, setConnected] = useState(false);
  const [loading, setLoading] = useState(enabled);

  useEffect(() => {
    if (!enabled) {
      setConnected(false);
      setLoading(false);
      return;
    }
    setLoading(true);
    const source = new EventSource(withBase("/api/events/stream"), { withCredentials: true });

    const listener = (event: Event) => {
      const raw: unknown = (event as MessageEvent<unknown>).data;
      if (typeof raw !== "string") {
        return;
      }
      const parsed = parseNasEvent(raw);
      if (parsed !== null) {
        setEvents((prev) => mergeEvents(prev, [parsed], MAX_EVENTS));
      }
    };

    source.onopen = () => {
      setConnected(true);
      setLoading(false);
    };
    source.onerror = () => {
      setConnected(false);
      setLoading(false);
    };
    source.onmessage = listener;
    for (const type of KNOWN_EVENT_TYPES) {
      source.addEventListener(type, listener);
    }

    return () => {
      source.close();
      setConnected(false);
    };
  }, [enabled]);

  const value = useMemo<EventsContextValue>(
    () => ({ events, connected, loading }),
    [events, connected, loading],
  );

  return <EventsContext.Provider value={value}>{children}</EventsContext.Provider>;
}

// eslint-disable-next-line react-refresh/only-export-components
export function useEvents(): EventsContextValue {
  const ctx = useContext(EventsContext);
  if (ctx === null) {
    throw new Error("useEvents must be used within EventsProvider");
  }
  return ctx;
}
