import { Boxes, ChevronRight, Menu, Moon, Sun } from "lucide-react";
import { pageTitle, type PageId } from "./navigation";

export type TopbarProps = {
  page: PageId;
  dept?: string;
  night: boolean;
  onToggleMenu: () => void;
  onToggleTheme: () => void;
};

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
