import { createContext, useCallback, useContext, useEffect, useState } from "react";
import { ApiError, type Client } from "./api";
import type { User } from "./model";

export interface Session {
  client: Client;
  user: User;
  signOut: () => void;
}

export const SessionContext = createContext<Session | null>(null);

export function useSession(): Session {
  const session = useContext(SessionContext);
  if (!session) throw new Error("useSession outside SessionContext");
  return session;
}

export interface Load<T> {
  data?: T;
  error?: string;
  reload: () => void;
}

// Runs one API call whenever deps change. A 401 signs the user out.

export function useLoad<T>(call: (client: Client) => Promise<T>, deps: unknown[]): Load<T> {
  const { client, signOut } = useSession();
  const [state, setState] = useState<{ data?: T; error?: string }>({});
  const [tick, setTick] = useState(0);

  useEffect(() => {
    let live = true;
    call(client).then(
      (data) => live && setState({ data }),
      (err) => {
        if (!live) return;
        if (err instanceof ApiError && err.status === 401) signOut();
        setState({ error: String(err.message ?? err) });
      },
    );
    return () => {
      live = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client, tick, ...deps]);

  return { ...state, reload: useCallback(() => setTick((t) => t + 1), []) };
}
