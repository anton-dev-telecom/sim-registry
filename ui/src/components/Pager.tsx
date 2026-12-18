/**
 * Постраничная навигация.
 */

import { ChevronLeft, ChevronRight } from "lucide-react";

/**
 * Показывает номер страницы и кнопки перехода назад и вперёд.
 */
export function Pager({
  p,
  set,
  last,
}: {
  p: number;
  set: (page: number) => void;
  last: boolean;
}) {
  return (
    <div className="line pager">
      <button disabled={p === 0} onClick={() => set(p - 1)}>
        <ChevronLeft />
      </button>
      Стр. {p + 1}
      <button disabled={last} onClick={() => set(p + 1)}>
        <ChevronRight />
      </button>
    </div>
  );
}
