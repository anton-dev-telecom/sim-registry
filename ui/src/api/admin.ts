import { request } from "./client";
import type { AdminData, D } from "../domain/types";

export function getAdmin(): Promise<AdminData> {
  return request("admin");
}

export function saveUser(user: D): Promise<void> {
  return request("users", user, "PUT");
}

export function saveRole(role: D): Promise<void> {
  return request("roles", role, "PUT");
}

export function deleteSession(id: number): Promise<void> {
  return request("sessions", { id }, "DELETE");
}
