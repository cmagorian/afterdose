// POSTs the overlay sync endpoint on each Cron Trigger.

async function sync(env) {
  const res = await fetch(`${env.OVERLAY_URL}/api/v1/sync`, {
    method: "POST",

    // A redirect would carry the secret to another address.

    redirect: "manual",
    headers: { "X-Sync-Secret": env.SYNC_SECRET },
  });
  const body = await res.text();
  if (!res.ok) {
    throw new Error(`sync failed: ${res.status} ${body}`);
  }
  console.log(`sync ok: ${res.status}`);
}

// Awaiting keeps the run open until the server answers, up to the 15-minute cron limit.

export default {
  async scheduled(controller, env, ctx) {
    await sync(env);
  },
};
