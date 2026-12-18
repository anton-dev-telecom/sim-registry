/**
 * Боковое меню приложения.
 */

import { Fragment } from "react";
import { KeyRound, LogOut, ShieldCheck } from "lucide-react";
import type { D } from "../../domain/types";
import { Brand } from "../Brand";
import { PAGES, type PageAccess, type PageId } from "./navigation";

/**
 * Свойства бокового меню.
 */
export type SidebarProps = {
  page: PageId;
  user: D;
  access: PageAccess;
  onNavigate: (id: PageId) => void;
  onPassword: () => void;
  onOtp: () => void;
  onLogout: () => void;
};

/**
 * Показывает навигацию, профиль и действия с паролем, защитой и выходом.
 */
export function Sidebar({
  page,
  user,
  access,
  onNavigate,
  onPassword,
  onOtp,
  onLogout,
}: SidebarProps) {
  return (
    <aside>
      <Brand />
      <div className="group">Рабочая область</div>
      {PAGES.map((item, i) => {
        if (!item.visible(access)) return null;
        const Icon = item.icon;
        const groupStart =
          item.group !== "Рабочая область" &&
          PAGES.findIndex((p) => p.group === item.group) === i;
        return (
          <Fragment key={item.title}>
            {groupStart && <div className="group">{item.group}</div>}
            <button
              className={item.id === page ? "active" : ""}
              onClick={() => onNavigate(item.id)}
            >
              <Icon />
              {item.title}
            </button>
          </Fragment>
        );
      })}
      <div className="profile">
        <div className="line">
          <i>{user.Login[0].toUpperCase()}</i>
          <div>
            <strong>{user.Login}</strong>
            <small>{user.Role}</small>
          </div>
        </div>
        <button onClick={onPassword}>
          <KeyRound />
          Смена пароля
        </button>
        <button onClick={onOtp}>
          <ShieldCheck />
          Защита входа
        </button>
        <button onClick={onLogout}>
          <LogOut />
          Выйти
        </button>
      </div>
    </aside>
  );
}
