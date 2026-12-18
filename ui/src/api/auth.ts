import { request } from "./client";
import type { D, LoginResponse } from "../domain/types";

export function login(form: HTMLFormElement): Promise<LoginResponse> {
  return request("login", Object.fromEntries(new FormData(form)));
}

export function getMe(): Promise<D> {
  return request("me");
}

export function logout(): Promise<void> {
  return request("logout", {});
}

export function saveOtp(payload: {
  secret: string;
  code: string;
  password: string;
}): Promise<void> {
  return request("otp", payload);
}

export function changePassword(form: HTMLFormElement): Promise<void> {
  return request("password", Object.fromEntries(new FormData(form)));
}
