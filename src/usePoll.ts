import { useEffect, useEffectEvent } from "react";
import { api } from "./model";

// Start the next read only after the previous one settles. A new target
// or an explicit refresh cancels any older response, including its errors.
export function usePoll<T>(
  path: string | null,
  interval: number,
  receive: (data: T) => void,
  onError: (message: string) => void,
) {
  const show = useEffectEvent(receive);
  const fail = useEffectEvent(onError);
  useEffect(() => {
    if (!path) return;
    const target = path;
    const controller = new AbortController();
    const { signal } = controller;
    let timer = 0;
    async function load() {
      timer = 0;
      try {
        if (!document.hidden) {
          const data = await api<T>(target, undefined, signal);
          if (!signal.aborted) show(data);
        }
      } catch (e) {
        if (!signal.aborted) fail((e as Error).message);
      }
      if (!signal.aborted) timer = window.setTimeout(load, interval);
    }
    const resume = () => {
      if (!document.hidden && timer) {
        clearTimeout(timer);
        void load();
      }
    };
    document.addEventListener("visibilitychange", resume, { signal });
    void load();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [path, interval]);
}
