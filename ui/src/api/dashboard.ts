import { request } from "./client";
import type { Summary } from "../domain/types";

export function getSummary(): Promise<Summary> {
  return request("summary");
}
