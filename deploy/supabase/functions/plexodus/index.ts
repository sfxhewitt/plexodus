// Relay for access keys (Settings → Claude access).
//
// An assistant in the cloud can only make https calls on port 443, and most
// Plexodus servers answer plain http on another port. This small Supabase
// Edge Function gives the server a fixed https address: it passes a short
// list of requests (search, watch history, watchlist) on to the server and
// nothing else. It holds no key of its own: the caller's access key goes
// through untouched and the server decides whether to honour it.
//
// The server's address is the PLEXODUS_ORIGIN secret of the Supabase
// project, never this file:
//   supabase secrets set PLEXODUS_ORIGIN=http://your-server:8484
//   supabase functions deploy plexodus --no-verify-jwt

const ALLOWED: [string, RegExp][] = [
  ["GET", /^\/api\/status$/],
  ["GET", /^\/api\/me$/],
  ["GET", /^\/api\/libraries$/],
  ["GET", /^\/api\/search$/],
  ["GET", /^\/api\/search\/upcoming$/],
  ["GET", /^\/api\/items\/\d+$/],
  ["GET", /^\/api\/watchlist$/],
  ["GET", /^\/api\/history$/],
  ["POST", /^\/api\/items\/\d+\/watchlist$/],
  ["POST", /^\/api\/wanted$/],
];

const json = (status: number, error: string) =>
  new Response(JSON.stringify({ error }), {
    status,
    headers: { "Content-Type": "application/json" },
  });

Deno.serve(async (req) => {
  const origin = (Deno.env.get("PLEXODUS_ORIGIN") ?? "").replace(/\/+$/, "");
  if (!origin) return json(503, "relay has no server address");

  const url = new URL(req.url);
  const at = url.pathname.indexOf("/api/");
  const path = at < 0 ? "" : url.pathname.slice(at);
  if (!ALLOWED.some(([m, re]) => m === req.method && re.test(path))) {
    return json(404, "not found");
  }

  // The key may come in X-Plexodus-Key, for callers whose Authorization
  // header is taken by something else on the way.
  const key = req.headers.get("X-Plexodus-Key") ??
    (req.headers.get("Authorization") ?? "").replace(/^Bearer\s+/i, "");
  if (path !== "/api/status" && !key.startsWith("pxk_")) {
    return json(401, "access key required");
  }

  const headers: Record<string, string> = {};
  if (key.startsWith("pxk_")) headers["Authorization"] = "Bearer " + key;
  let body: string | undefined;
  if (req.method === "POST") {
    body = await req.text();
    if (body.length > 65536) return json(413, "too large");
    headers["Content-Type"] = "application/json";
  }
  try {
    const res = await fetch(origin + path + url.search, {
      method: req.method,
      headers,
      body,
      signal: AbortSignal.timeout(25000),
    });
    return new Response(res.body, {
      status: res.status,
      headers: {
        "Content-Type": res.headers.get("Content-Type") ?? "application/json",
        "Cache-Control": "no-store",
      },
    });
  } catch (_) {
    return json(502, "the Plexodus server didn't answer");
  }
});
