import { request } from "./client";
import type { D } from "../domain/types";

export function listAudit(page: number, query: string): Promise<D[]> {
  return request("audit?page=" + page + "&q=" + encodeURIComponent(query));
}
