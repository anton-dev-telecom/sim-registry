import type { PageId } from "../components/layout/navigation";

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type D = Record<string, any>;

export type Go = (page: PageId, filter?: D | null) => void;

export type LoginResponse = { challenge?: boolean };

export type CardsQuery = {
  text: string;
  sort: D[];
  filters: D[];
  page: number;
};

export type CardHistory = {
  assignments: D[];
  events?: D[];
};

export type ValueOption = { v: string };

export type Catalog = Record<string, D[]>;

export type Summary = {
  status: D[];
  carriers: D[];
  tariffs: D[];
  events?: D[];
};

export type AdminData = {
  users: D[];
  roles: D[];
  sessions: D[];
  ldap?: boolean;
};

export type SystemData = {
  version: string;
  size: number;
  pool: number;
  uptime: string | number;
  requests: number;
  errors: number;
  time: string;
  copies: D[];
};
