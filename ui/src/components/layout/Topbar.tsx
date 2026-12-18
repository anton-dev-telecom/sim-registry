/**
 * Верхняя панель приложения.
 */

import { Boxes, ChevronRight, Menu, Moon, Sun } from "lucide-react";
import { pageTitle, type PageId } from "./navigation";

/**
 * Свойства верхней панели.
 */
export type TopbarProps = {
  page: PageId;
  dept?: string;
  night: boolean;
  onToggleMenu: () => void;
  onToggleTheme: () => void;
};

/**
 * Показывает путь страницы, подразделение, тему и кнопку меню.
 */
export function Topbar({
  page,
  dept,
  night,
  onToggleMenu,
  onToggleTheme,
}: TopbarProps) {
  return (
    <div className="top">
      <button title="Меню" className="icon burger" onClick={onToggleMenu}>
        <Menu />
      </button>
      <small>Управление связью</small>
      <ChevronRight />
      <strong>{pageTitle(page)}</strong>
      <span className="grow" />
      <span className="scope">
        <Boxes />
        {dept || "Все подразделения"}
      </span>
      <button className="icon" title="Сменить тему" onClick={onToggleTheme}>
        {night ? <Sun /> : <Moon />}
      </button>
    </div>
  );
}
