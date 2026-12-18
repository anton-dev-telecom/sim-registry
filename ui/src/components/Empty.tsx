/**
 * Заглушка для пустых списков.
 */

/**
 * Показывает сообщение об отсутствии записей.
 */
export function Empty({ t = "Здесь пока нет записей" }: { t?: string }) {
  return <div className="empty">{t}</div>;
}
