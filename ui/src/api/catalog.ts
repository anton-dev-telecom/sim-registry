import { request } from "./client";
import type { Catalog } from "../domain/types";

export function getCatalog(): Promise<Catalog> {
  return request("catalog");
}

export function addCatalogItem(name: string, col: number): Promise<void> {
  return request("catalog", { name, col }, "POST");
}

export function deleteCatalogItem(name: string, col: number): Promise<void> {
  return request("catalog", { name, col }, "DELETE");
}
