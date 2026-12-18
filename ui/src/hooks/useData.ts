import { useEffect, useState } from "react";

const noop = () => {};

export function useData<T>(
  load: () => Promise<T>,
  revision = 0,
  onError: (e: unknown) => void = noop,
): T | null {
  const [data, set] = useState<T | null>(null);
  useEffect(() => {
    let alive = true;
    load()
      .then((x) => {
        if (alive) set(x);
      })
      .catch(onError);
    return () => {
      alive = false;
    };
  }, [load, revision, onError]);
  return data;
}
