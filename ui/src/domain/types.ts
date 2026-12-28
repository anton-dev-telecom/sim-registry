/**
 * Общие типы данных API и навигации.
 */

import type { PageId } from "../components/layout/navigation";

/**
 * Универсальный объект с данными API.
 */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type D = Record<string, any>;

/**
 * Переход к странице с необязательным фильтром реестра.
 */
export type Go = (page: PageId, filter?: D | null) => void;

/**
 * Результат входа. challenge=true требует одноразовый код.
 */
export type LoginResponse = { challenge?: boolean };

/**
 * Параметры запроса страницы карточек.
 */
export type CardsQuery = {
  text: string;
  sort: D[];
  filters: D[];
  page: number;
};

/**
 * История карточки: привязки SIM и события.
 */
export type CardHistory = {
  assignments: D[];
  events?: D[];
};

/**
 * Значение столбца для фильтра.
 */
export type ValueOption = { v: string };

/**
 * Справочники по индексам полей.
 */
export type Catalog = Record<string, D[]>;

/**
 * Сводка обзора реестра.
 */
export type Summary = {
  status: D[];
  carriers: D[];
  tariffs: D[];
  events?: D[];
};

/**
 * Данные раздела администрирования.
 */
export type AdminData = {
  users: D[];
  roles: D[];
  sessions: D[];
  ldap?: boolean;
};

/**
 * Состояние сервера и базы данных.
 */
export type SystemData = {
  appVersion: string;
  version: string;
  size: number;
  pool: number;
  uptime: string | number;
  requests: number;
  errors: number;
  time: string;
  copies: D[];
};
