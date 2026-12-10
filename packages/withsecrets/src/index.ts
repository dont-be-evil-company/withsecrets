import { execFileSync } from "node:child_process";

import { resolveBinary } from "./binary.js";
import { deserializeValue } from "./deserialize.js";
import { configMergeArgument } from "./generate.js";

export interface WithSecretsSchema {}

type ResolvedSchema = [keyof WithSecretsSchema] extends [never]
  ? { default: Record<string, string> }
  : WithSecretsSchema;

type DefaultEnvName = "default" extends keyof ResolvedSchema ? "default" : keyof ResolvedSchema;

export interface WithSecretsEnv<E extends keyof ResolvedSchema = DefaultEnvName> {
  process: {
    env: ResolvedSchema[E];
  };
}

export interface LoadOptions {
  configMergeUpwards?: string | number;
}

interface TypedEntry {
  value: string;
  type?: string;
  description?: string;
}

export function load(): WithSecretsEnv<DefaultEnvName>;
export function load<E extends keyof ResolvedSchema>(env: E, options?: LoadOptions): WithSecretsEnv<E>;
export function load(env?: string, options?: LoadOptions): WithSecretsEnv<keyof ResolvedSchema> {
  return loadEnv(env ?? "default", options) as WithSecretsEnv<keyof ResolvedSchema>;
}

export const withsecrets: { load: typeof load } = {
  load,
};

function loadEnv(envName: string, options?: LoadOptions): { process: { env: Record<string, unknown> } } {
  const name = envName.length > 0 ? envName : "default";
  let stdout: string;
  try {
    stdout = execFileSync(
      resolveBinary(),
      [
        "show",
        "--env",
        name,
        "--output",
        "typed",
        "--config-merge-upwards",
        configMergeArgument(options?.configMergeUpwards),
      ],
      {
        encoding: "utf8",
        cwd: process.cwd(),
        stdio: ["ignore", "pipe", "pipe"],
      },
    );
  } catch (error) {
    throw new Error(`withsecrets: failed to load environment '${name}': ${commandError(error)}`);
  }

  const parsed = JSON.parse(stdout) as Record<string, TypedEntry>;
  const env: Record<string, unknown> = {};
  for (const key of Object.keys(parsed)) {
    const entry = parsed[key];
    if (!entry || typeof entry.value !== "string") {
      throw new Error(`withsecrets: ${key}: typed output is missing a string value`);
    }
    process.env[key] = entry.value;
    env[key] = deserializeValue(key, entry.value, entry.type);
  }
  return { process: { env } };
}

function commandError(error: unknown): string {
  if (error && typeof error === "object" && "stderr" in error) {
    const stderr = (error as { stderr?: unknown }).stderr;
    if (typeof stderr === "string" && stderr.trim().length > 0) return stderr.trim();
  }
  return error instanceof Error ? error.message : String(error);
}

export { findConfigFile, generate, parseSchemaDocument, renderDeclarations } from "./generate.js";
export type {
  GenerateOptions,
  SchemaDocument,
  SchemaEnvironment,
  SchemaShape,
  SchemaVariable,
} from "./generate.js";
