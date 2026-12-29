import { useState } from "react";
import type { SourceState } from "../sources";
import { useSession } from "../useLoad";

// CareLink keeps notes for about a day, so a day without a run loses some.

const QUIET_MS = 24 * 60 * 60 * 1000;

const formatTime = (time: string): string =>
  new Date(time).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });

// Shows the new key once, with the commands that use it.

function KeyInstructions({ agentKey, onClose }: { agentKey: string; onClose: () => void }) {
  return (
    <div className="consent">
      <ol>
        <li>
          On your computer, run <code>glucose-agent connect {location.origin}</code>
        </li>
        <li>
          Paste this key when it asks. It is shown only once. <code>{agentKey}</code>
        </li>
        <li>
          Follow the README to sign in to CareLink, then run <code>glucose-agent run</code>
        </li>
      </ol>
      <button onClick={onClose}>Done</button>
    </div>
  );
}

// Connects the agent on the patient's computer, and shows everyone when it last sent data.

export function AgentPanel({
  patientId,
  source,
  onChange,
}: {
  patientId: number;
  source: SourceState;
  onChange: () => void;
}) {
  const { client, user } = useSession();
  const [key, setKey] = useState("");
  const [error, setError] = useState("");
  const { agent } = source;
  const isPatient = user.id === patientId;
  const lastSeen = agent && (agent.lastUsedAt ?? agent.createdAt);
  const quiet = !!lastSeen && Date.now() - Date.parse(lastSeen) > QUIET_MS;

  const attempt = (work: Promise<unknown>) => {
    setError("");
    work.catch((err: Error) => setError(err.message));
  };
  const create = () =>
    attempt(client.createAgentKey(patientId, source.name).then((made) => setKey(made.key)));
  const revoke = () => attempt(client.revokeAgentKey(patientId, source.name).then(onChange));
  const close = () => {
    setKey("");
    onChange();
  };

  if (key) return <KeyInstructions agentKey={key} onClose={close} />;
  return (
    <>
      {agent && (
        <span className={quiet ? "error" : undefined}>
          {agent.lastUsedAt
            ? `computer last sent data ${formatTime(agent.lastUsedAt)}`
            : "computer has not sent data yet"}
          {quiet && ". Check that the agent still runs."}
        </span>
      )}
      {isPatient && !agent && <button onClick={create}>Connect this computer</button>}
      {isPatient && agent && <button onClick={revoke}>Disconnect computer</button>}
      {error && <p className="error">{error}</p>}
    </>
  );
}
