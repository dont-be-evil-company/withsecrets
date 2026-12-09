import { existsSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

export function resolveBinary(): string {
  const override = process.env.WITHSECRETS_BIN;
  if (override && override.length > 0) {
    if (!existsSync(override)) {
      throw new Error(`withsecrets: WITHSECRETS_BIN does not exist: ${override}`);
    }
    return override;
  }

  const dir = path.dirname(fileURLToPath(import.meta.url));
  const name = process.platform === "win32" ? "ws.exe" : "ws";
  const candidates = [path.resolve(dir, "../bin", name), path.resolve(dir, "../../bin", name)];
  for (const candidate of candidates) {
    if (existsSync(candidate)) return candidate;
  }

  throw new Error(
    "withsecrets: CLI binary not found. Reinstall @dont-be-evil-company/withsecrets so postinstall can download it, or set WITHSECRETS_BIN.",
  );
}
