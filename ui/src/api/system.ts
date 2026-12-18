import { request } from "./client";
import type { SystemData } from "../domain/types";

export function getSystem(): Promise<SystemData> {
  return request("system");
}

export function createBackup(): Promise<void> {
  return request("backup", {});
}
