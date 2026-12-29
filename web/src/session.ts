// The session token lives in localStorage under one key.

const KEY = "afterdose.token";

export const loadToken = (): string | null => localStorage.getItem(KEY);

export const saveToken = (token: string | null): void =>
  token ? localStorage.setItem(KEY, token) : localStorage.removeItem(KEY);
