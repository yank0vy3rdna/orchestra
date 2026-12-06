package agent

// Helper commands written into ~/.local/bin of every session container.

const previewScript = `#!/bin/bash
# orchestra-preview — publish a port of this container at a temporary public URL.
set -euo pipefail
usage() {
  cat <<'USAGE'
Usage:
  orchestra-preview publish <port> [--name NAME] [--ttl HOURS]   publish (or refresh) a preview, prints its URL
  orchestra-preview list                                         list active previews
  orchestra-preview stop <port>                                  stop a preview
The app must listen on 0.0.0.0:<port> in this container (with docker compose: publish the port, e.g. "3000:3000").
Previews expire after the TTL (default 24h) and die with the session container.
USAGE
}
api() { curl -sS --max-time 30 -H "Authorization: Bearer ${ORCHESTRA_TOKEN:?not running under Orchestra}" -H 'Content-Type: application/json' "$@"; }
show() { jq -r 'if type == "array" then (if length == 0 then "no active previews" else .[] | "\(.url)  port \(.port)\(if .name != "" then "  (" + .name + ")" else "" end)  expires \(.expires_at / 1000 | todate)" end)
  elif .error then "error: " + .error
  else "\(.url)\n(port \(.port), expires \(.expires_at / 1000 | todate))" end'; }
cmd=${1:-}; shift || true
case "$cmd" in
  publish)
    port=${1:?port required}; shift; name=""; ttl=0
    while [ $# -gt 0 ]; do case "$1" in --name) name=$2; shift 2;; --ttl) ttl=$2; shift 2;; *) usage; exit 2;; esac; done
    out=$(api -X POST "$ORCHESTRA_URL/api/agent/previews" -d "$(jq -n --argjson port "$port" --arg name "$name" --argjson ttl "$ttl" '{port:$port,name:$name,ttl_hours:$ttl}')")
    echo "$out" | show; echo "$out" | jq -e '.url' >/dev/null ;;
  list) api "$ORCHESTRA_URL/api/agent/previews" | show ;;
  stop) api -X DELETE "$ORCHESTRA_URL/api/agent/previews/${1:?port required}" | jq -r '.error // "stopped"' ;;
  *) usage; [ -z "$cmd" ] || exit 2 ;;
esac
`

const screenshotScript = `#!/usr/bin/env node
// orchestra-screenshot — screenshot a page; images are sent to the user with your final summary.
const { mkdirSync } = require("fs");
const args = process.argv.slice(2);
if (!args.length || args.includes("-h") || args.includes("--help")) {
  console.log("Usage: orchestra-screenshot <url> [name] [--full] [--mobile] [--width N] [--height N] [--wait MS]");
  console.log("Saves ~/.orchestra/outbox/<name>.png; everything in the outbox is attached to your reply to the user.");
  process.exit(args.length ? 0 : 2);
}
const opt = (k, d) => { const i = args.indexOf(k); return i >= 0 ? args[i + 1] : d; };
const pos = args.filter((a, i) => !a.startsWith("--") && !(i > 0 && ["--width", "--height", "--wait"].includes(args[i - 1])));
const url = pos[0];
const name = (pos[1] || "screenshot-" + Date.now()).replace(/[^\w.-]+/g, "_").replace(/\.png$/, "");
let playwright;
try { playwright = require("playwright"); } catch {
  console.error("playwright is not installed in this container. Install it: sudo npm i -g playwright && sudo npx playwright install --with-deps chromium");
  process.exit(1);
}
(async () => {
  const mobile = args.includes("--mobile");
  const browser = await playwright.chromium.launch();
  const page = await browser.newPage({
    viewport: { width: Number(opt("--width", mobile ? 390 : 1440)), height: Number(opt("--height", mobile ? 844 : 900)) },
    deviceScaleFactor: mobile ? 2 : 1, isMobile: mobile,
  });
  try {
    await page.goto(url, { waitUntil: "networkidle", timeout: 30000 }).catch(() => page.waitForLoadState("load"));
    await page.waitForTimeout(Number(opt("--wait", 500)));
    const dir = require("os").homedir() + "/.orchestra/outbox";
    mkdirSync(dir, { recursive: true });
    const file = dir + "/" + name + ".png";
    await page.screenshot({ path: file, fullPage: args.includes("--full") });
    console.log(file);
  } finally { await browser.close(); }
})().catch((e) => { console.error(e.message); process.exit(1); });
`
