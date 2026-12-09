#!/usr/bin/env node
import { createHash } from "node:crypto";
import { chmodSync, copyFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const pkg = JSON.parse(readFileSync(path.join(root, "package.json"), "utf8"));

const targets = {
  "linux-x64": "ws-linux-amd64",
  "darwin-x64": "ws-darwin-amd64",
  "darwin-arm64": "ws-darwin-arm64",
  "win32-x64": "ws-windows-amd64.exe",
};

function destName() {
  return process.platform === "win32" ? "ws.exe" : "ws";
}

async function main() {
  if (process.env.WS_SKIP_BINARY_DOWNLOAD === "1") return;

  const binDir = path.join(root, "bin");
  mkdirSync(binDir, { recursive: true });
  const dest = path.join(binDir, destName());
  const override = process.env.WITHSECRETS_BIN;
  if (override) {
    if (!existsSync(override)) {
      throw new Error(`withsecrets: WITHSECRETS_BIN does not exist: ${override}`);
    }
    copyFileSync(override, dest);
    chmodSync(dest, 0o755);
    return;
  }

  const version = String(pkg.version ?? "");
  if (version === "0.0.0" || version.includes("-")) return;

  const key = `${process.platform}-${process.arch}`;
  const asset = targets[key];
  if (!asset) {
    throw new Error(
      `withsecrets: unsupported platform ${key}. Supported platforms are linux-x64, darwin-x64, darwin-arm64, and win32-x64.`,
    );
  }

  const base = `https://github.com/dont-be-evil-company/withsecrets/releases/download/v${version}`;
  const [binary, sums] = await Promise.all([
    download(`${base}/${asset}`),
    download(`${base}/SHA256SUMS`).then((body) => body.toString("utf8")),
  ]);
  const expected = parseSums(sums).get(asset);
  if (!expected) {
    throw new Error(`withsecrets: SHA256SUMS has no entry for ${asset}`);
  }
  const actual = createHash("sha256").update(binary).digest("hex");
  if (actual !== expected) {
    throw new Error(`withsecrets: checksum mismatch for ${asset}`);
  }
  writeFileSync(dest, binary);
  chmodSync(dest, 0o755);
}

function parseSums(text) {
  const map = new Map();
  for (const line of text.split("\n")) {
    const match = /^([a-fA-F0-9]{64})\s+(\S+)/.exec(line.trim());
    if (match?.[1] && match[2]) map.set(match[2], match[1].toLowerCase());
  }
  return map;
}

async function download(url) {
  const response = await fetch(url, { redirect: "follow" });
  if (!response.ok) {
    throw new Error(`withsecrets: download failed (${response.status}) ${url}`);
  }
  return Buffer.from(await response.arrayBuffer());
}

main().catch((error) => {
  console.error(error instanceof Error ? error.message : error);
  process.exit(1);
});
