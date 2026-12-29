import { useEffect, useState } from "react";

// Hash routes, so the Go server only has to serve index.html at "/".

export type Route = { page: "home" } | { page: "patient"; id: number };

export function parseRoute(hash: string): Route {
  const match = hash.match(/^#\/patients\/(\d+)/);
  return match ? { page: "patient", id: Number(match[1]) } : { page: "home" };
}

export const patientHref = (id: number): string => `#/patients/${id}`;

export function useRoute(): Route {
  const [hash, setHash] = useState(location.hash);
  useEffect(() => {
    const onChange = () => setHash(location.hash);
    addEventListener("hashchange", onChange);
    return () => removeEventListener("hashchange", onChange);
  }, []);
  return parseRoute(hash);
}
