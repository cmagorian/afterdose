import { useEffect, useMemo, useState } from "react";
import { createClient } from "./api";
import type { User } from "./model";
import { useRoute } from "./route";
import { Login } from "./screens/Login";
import { PatientPage } from "./screens/PatientPage";
import { Patients } from "./screens/Patients";
import { loadToken, saveToken } from "./session";
import { labelOf, useSources } from "./sources";
import { SessionContext } from "./useLoad";

// Same origin in the browser. A native app passes its API host here.

const BASE_URL = "";

// Reads ?linked=source once and clears it from the address bar.

function takeLinked(): string | null {
  const linked = new URLSearchParams(location.search).get("linked");
  if (linked) history.replaceState(null, "", location.pathname + location.hash);
  return linked;
}

function LinkedNotice({ name, onClose }: { name: string; onClose: () => void }) {
  const sources = useSources();
  return (
    <p className="notice" onClick={onClose}>
      {labelOf(sources, name)} is linked. Data will appear after the next sync.
    </p>
  );
}

export function App() {
  const [token, setToken] = useState(loadToken);
  const [user, setUser] = useState<User | null>(null);
  const [linked, setLinked] = useState(takeLinked);
  const client = useMemo(() => createClient(BASE_URL, token), [token]);
  const route = useRoute();

  const signIn = (newToken: string, newUser: User) => {
    saveToken(newToken);
    setToken(newToken);
    setUser(newUser);
  };

  const signOut = () => {
    saveToken(null);
    setToken(null);
    setUser(null);
  };

  useEffect(() => {
    if (token && !user) client.me().then(setUser, signOut);
  }, [client, token, user]);

  if (!token) return <Login client={client} onSignIn={signIn} />;
  if (!user) return <p className="page">Loading…</p>;

  const patientId = route.page === "patient" ? route.id : user.role === "patient" ? user.id : null;

  return (
    <SessionContext.Provider value={{ client, user, signOut }}>
      <header className="bar">
        <a href="#/">Afterdose</a>
        <span>
          {user.name}
          <button
            className="link"
            onClick={() => {
              client.logout().catch(() => {});
              signOut();
            }}
          >
            Sign out
          </button>
        </span>
      </header>
      {linked && <LinkedNotice name={linked} onClose={() => setLinked(null)} />}
      <main className="page">
        {patientId === null ? <Patients /> : <PatientPage id={patientId} />}
      </main>
    </SessionContext.Provider>
  );
}
