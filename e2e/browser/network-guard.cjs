const { execFileSync } = require("node:child_process");
const { statSync } = require("node:fs");
const net = require("node:net");
const path = require("node:path");

const modulePath = "github.com/martes/modkeeper";
const requiredServerTags = ["server", "e2e", "modkeeper_test_network"];
const networkSchemes = new Set(["http:", "https:", "ws:", "wss:"]);

function requireGuardedE2EServer(binary) {
  const resolvedBinary = path.resolve(binary);
  if (!statSync(resolvedBinary).isFile()) {
    throw new Error(`E2E server is not a regular file: ${resolvedBinary}`);
  }
  const output = execFileSync("go", ["version", "-m", resolvedBinary], {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
    timeout: 10_000,
    maxBuffer: 64 * 1024,
  });
  assertGuardedE2EServerInfo(output);
}

function assertGuardedE2EServerInfo(output) {
  const info = parseGoBuildMetadata(output);
  if (info.modulePath !== modulePath) {
    throw new Error(
      `E2E server module is ${JSON.stringify(info.modulePath)}, expected ${modulePath}`,
    );
  }
  const missingTags = requiredServerTags.filter((tag) => !info.tags.has(tag));
  if (missingTags.length > 0) {
    throw new Error(
      `E2E server lacks required Go build tags: ${missingTags.join(", ")}`,
    );
  }
}

function parseGoBuildMetadata(output) {
  let mainModulePath = "";
  const tags = new Set();
  for (const line of output.split(/\r?\n/)) {
    const [kind, ...values] = line.trim().split(/\s+/);
    if (kind === "path") mainModulePath = values[0] || "";
    if (kind !== "build") continue;
    for (const value of values) {
      if (!value.startsWith("-tags=")) continue;
      for (const tag of value.slice("-tags=".length).split(",")) {
        if (tag) tags.add(tag);
      }
    }
  }
  return { modulePath: mainModulePath, tags };
}

function isLoopbackRequest(rawURL) {
  const url = new URL(rawURL);
  if (!networkSchemes.has(url.protocol)) return false;
  const hostname = url.hostname.replace(/^\[|\]$/g, "");
  const version = net.isIP(hostname);
  if (version === 4) return hostname.split(".")[0] === "127";
  return version === 6 && hostname.toLowerCase() === "::1";
}

async function installLoopbackRequestGuard(context) {
  const blockedRequests = [];
  await context.route("**/*", (route) => {
    const url = route.request().url();
    if (isLoopbackRequest(url)) return route.continue();
    blockedRequests.push(url);
    return route.abort("blockedbyclient");
  });
  await context.routeWebSocket("**/*", (webSocket) => {
    const url = webSocket.url();
    if (isLoopbackRequest(url)) {
      webSocket.connect();
      return;
    }
    blockedRequests.push(url);
    webSocket.close({ code: 1008, reason: "loopback-only E2E browser policy" });
  });
  return blockedRequests;
}

module.exports = {
  installLoopbackRequestGuard,
  assertGuardedE2EServerInfo,
  isLoopbackRequest,
  parseGoBuildMetadata,
  requireGuardedE2EServer,
};
