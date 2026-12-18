import { request } from "./client";
import type { D } from "../domain/types";

export function getBatches(): Promise<D[]> {
  return request("batches");
}

function previewForm(file: File, mode: string): FormData {
  const form = new FormData();
  form.append("file", file);
  form.append("mode", mode);
  return form;
}

export function previewHeaders(file: File, mode: string): Promise<D> {
  const form = previewForm(file, mode);
  form.append("stage", "headers");
  return request("preview", form);
}

export function previewImport(
  file: File,
  mode: string,
  mapping: number[],
): Promise<D> {
  const form = previewForm(file, mode);
  form.append("mapping", JSON.stringify(mapping));
  return request("preview", form);
}

export function downloadReport(id: number, type: string): Promise<void> {
  return request("report?id=" + id + "&type=" + type);
}

export function applyImport(id: number): Promise<void> {
  return request("apply", { id });
}

export function undoImport(id: number): Promise<void> {
  return request("undo", { id });
}
