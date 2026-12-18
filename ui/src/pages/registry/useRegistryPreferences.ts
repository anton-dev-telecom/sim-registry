/**
 * Хук настроек столбцов реестра пользователя.
 */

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

/**
 * Загружает, сохраняет и изменяет настройки столбцов реестра.
 */
export function useRegistryPreferences(login: string, check: boolean) {
  const key = registryStorageKey(login);
  const [conf, setConf] = state<D>(() => loadRegistryConfig(key));
  effect(() => {
    localStorage.setItem(key, JSON.stringify(conf));
  }, [key, conf]);
  /**
   * Переключает индекс поля в списке настроек.
   */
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
  /**
   * Возвращает стиль закрепления столбца.
   */
  function sticky(i: number): CSSProperties {
    return stickyStyle(conf, visible, check, i);
  }
  /**
   * Меняет ширину столбца перетаскиванием за край.
   */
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
  /**
   * Возвращает настройки столбцов по умолчанию.
   */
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
