import { type FormEvent, useState } from "react";
import type { Client } from "../api";
import type { User } from "../model";

interface Props {
  client: Client;
  onSignIn: (token: string, user: User) => void;
}

export function Login({ client, onSignIn }: Props) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    setBusy(true);
    setError("");
    try {
      const result = await client.login(String(form.get("email")), String(form.get("password")));
      onSignIn(result.token, result.user);
    } catch (err) {
      setError((err as Error).message);
      setBusy(false);
    }
  }

  return (
    <form className="login" onSubmit={submit}>
      <h1>Afterdose</h1>
      <label>
        Email
        <input name="email" type="email" autoComplete="username" required />
      </label>
      <label>
        Password
        <input name="password" type="password" autoComplete="current-password" required />
      </label>
      {error && <p className="error">{error}</p>}
      <button disabled={busy}>Sign in</button>
    </form>
  );
}
