import {
  useEffect as effect,
  useState as state,
  type CSSProperties,
  type PointerEvent as ReactPointerEvent,
} from "react";
import type { D } from "../../domain/types";
import {
  columnWidth,
  defaultRegistryConfig,
  loadRegistryConfig,
  registryStorageKey,
  stickyStyle,
  visibleColumns,
} from "./registryConfig";

export function useRegistryPreferences(login: string, check: boolean) {
  const key = registryStorageKey(login);
  const [conf, setConf] = state<D>(() => loadRegistryConfig(key));
  effect(() => {
    localStorage.setItem(key, JSON.stringify(conf));
  }, [key, conf]);
  function toggle(k: string, i: number) {
    const list = conf[k];
    setConf({
      ...conf,
      [k]: list.includes(i)
        ? list.filter((a: number) => a !== i)
        : [...list, i],
    });
  }
  const visible = visibleColumns(conf);
  const width = (i: number) => columnWidth(conf, i);
  function sticky(i: number): CSSProperties {
    return stickyStyle(conf, visible, check, i);
  }
  function resize(e: ReactPointerEvent, i: number) {
    e.preventDefault();
    const x = e.clientX,
      w = width(i);
    const move = (ev: PointerEvent) =>
      setConf({
        ...conf,
        width: {
          ...conf.width,
          [i]: Math.max(108, Math.min(700, w + ev.clientX - x)),
        },
      });
    window.addEventListener("pointermove", move);
    window.addEventListener(
      "pointerup",
      () => window.removeEventListener("pointermove", move),
      { once: true },
    );
  }
  function resetConfig() {
    setConf(defaultRegistryConfig());
  }
  return {
    conf,
    setConf,
    visible,
    width,
    sticky,
    toggle,
    resize,
    resetConfig,
  };
}
