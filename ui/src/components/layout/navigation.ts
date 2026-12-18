/**
 * Реестр страниц и правила их видимости по правам.
 */

import {
  FileSpreadsheet,
  History,
  LayoutDashboard,
  Library,
  Server,
  Table2,
  Users,
  type LucideIcon,
} from "lucide-react";

/**
 * Идентификатор страницы приложения.
 */
export type PageId =
  | "home"
  | "registry"
  | "import"
  | "catalog"
  | "users"
  | "audit"
  | "system";

/**
 * Группа страниц в боковом меню.
 */
export type PageGroup = "Рабочая область" | "Управление";

/**
 * Проверки прав для видимости страницы.
 */
export type PageAccess = {
  can: (key: string) => boolean;
  globalRight: (key: string) => boolean;
};

/**
 * Описание страницы для меню и заголовка.
 */
export type PageConfig = {
  id: PageId;
  title: string;
  icon: LucideIcon;
  group: PageGroup;
  visible: (access: PageAccess) => boolean;
};

/**
 * Список страниц в порядке меню.
 */
export const PAGES: readonly PageConfig[] = [
  {
    id: "home",
    title: "Обзор",
    icon: LayoutDashboard,
    group: "Рабочая область",
    visible: () => true,
  },
  {
    id: "registry",
    title: "Реестр SIM-карт",
    icon: Table2,
    group: "Рабочая область",
    visible: () => true,
  },
  {
    id: "import",
    title: "Импорт Excel",
    icon: FileSpreadsheet,
    group: "Рабочая область",
    visible: ({ can }) => can("import"),
  },
  {
    id: "catalog",
    title: "Справочники",
    icon: Library,
    group: "Рабочая область",
    visible: () => true,
  },
  {
    id: "users",
    title: "Пользователи",
    icon: Users,
    group: "Управление",
    visible: ({ globalRight }) => globalRight("users"),
  },
  {
    id: "audit",
    title: "Журнал действий",
    icon: History,
    group: "Управление",
    visible: ({ can }) => can("audit"),
  },
  {
    id: "system",
    title: "Система",
    icon: Server,
    group: "Управление",
    visible: ({ globalRight }) => globalRight("backup"),
  },
];

/**
 * Возвращает название страницы для заголовка.
 * @param id - Идентификатор страницы.
 * @returns Название страницы или пустая строка.
 */
export function pageTitle(id: PageId): string {
  return PAGES.find((page) => page.id === id)?.title ?? "";
}
