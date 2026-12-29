// Every call to the JSON API. Components and screens never call fetch.
//
// The client takes a base URL and a token, so a native app can point the same
// module at a full host.

import type {
  AuthURL,
  Dose,
  Insulin,
  Login,
  NewAgentKey,
  Overlay,
  PatientSummary,
  SourceInfo,
  User,
} from "./model";

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

export interface Client {
  login(email: string, password: string): Promise<Login>;
  logout(): Promise<void>;
  me(): Promise<User>;
  sources(): Promise<SourceInfo[]>;
  insulins(): Promise<Insulin[]>;
  patients(): Promise<PatientSummary[]>;
  patient(id: number): Promise<PatientSummary>;
  overlay(id: number, from: string, to: string): Promise<Overlay>;
  sync(id: number): Promise<PatientSummary>;
  link(id: number, source: string): Promise<AuthURL>;
  unlink(id: number, source: string): Promise<void>;
  upload(id: number, source: string, file: File): Promise<PatientSummary>;
  createAgentKey(id: number, source: string): Promise<NewAgentKey>;
  revokeAgentKey(id: number, source: string): Promise<void>;
  setPen(id: number, insulin: string): Promise<void>;
  chooseInsulin(id: number, dose: Dose, insulin: string): Promise<void>;
}

// How a body goes on the wire. A file goes as it is; anything else is JSON.

const encode = (body: unknown): { type?: string; data?: BodyInit } =>
  body === undefined
    ? {}
    : body instanceof Blob
      ? { type: body.type || "text/csv", data: body }
      : { type: "application/json", data: JSON.stringify(body) };

export function createClient(baseUrl: string, token: string | null): Client {
  async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
    const { type, data: payload } = encode(body);
    const headers: Record<string, string> = {
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(type ? { "Content-Type": type } : {}),
    };
    const res = await fetch(`${baseUrl}/api/v1${path}`, { method, headers, body: payload });
    const json = res.headers.get("Content-Type")?.includes("application/json");
    const data = json ? await res.json() : undefined;
    if (!res.ok) throw new ApiError(res.status, data?.error ?? res.statusText);
    return data as T;
  }

  const patient = (id: number) => `/patients/${id}`;

  return {
    login: (email, password) => call("POST", "/auth/login", { email, password }),
    logout: () => call("POST", "/auth/logout"),
    me: () => call("GET", "/me"),
    sources: () => call("GET", "/sources"),
    insulins: () => call("GET", "/insulins"),
    patients: () => call("GET", "/patients"),
    patient: (id) => call("GET", patient(id)),
    overlay: (id, from, to) =>
      call("GET", `${patient(id)}/overlay?${new URLSearchParams({ from, to })}`),
    sync: (id) => call("POST", `${patient(id)}/sync`),
    link: (id, source) => call("POST", `${patient(id)}/links/${source}`, { consent: true }),
    unlink: (id, source) => call("DELETE", `${patient(id)}/links/${source}`),
    upload: (id, source, file) => call("POST", `${patient(id)}/uploads/${source}`, file),
    createAgentKey: (id, source) => call("POST", `${patient(id)}/agents/${source}`),
    revokeAgentKey: (id, source) => call("DELETE", `${patient(id)}/agents/${source}`),
    setPen: (id, insulin) => call("PUT", `${patient(id)}/pen`, { insulin }),
    chooseInsulin: (id, { source, t, units }, insulin) =>
      call("PUT", `${patient(id)}/doses/insulin`, { source, t, units, insulin }),
  };
}
