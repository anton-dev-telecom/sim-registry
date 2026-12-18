import { ChevronLeft, ChevronRight } from "lucide-react";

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
