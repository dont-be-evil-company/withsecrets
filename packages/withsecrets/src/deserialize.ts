import ini from "ini";
import { parse as parseToml } from "smol-toml";
import { parse as parseYaml } from "yaml";

const ALIASES: Record<string, string> = {
  str: "string",
  string: "string",
  bool: "bool",
  boolean: "bool",
  int: "int",
  number: "int",
  float: "float",
  "json-object": "json-object",
  "json-array": "json-array",
  yaml: "yaml",
  toml: "toml",
  ini: "ini",
};

export function canonicalType(type: string | undefined): string {
  const raw = type?.trim().toLowerCase() ?? "";
  if (raw.length === 0) return "string";
  const canonical = ALIASES[raw];
  if (!canonical) {
    throw new Error(`withsecrets: unknown type ${JSON.stringify(type)}`);
  }
  return canonical;
}

export function deserializeValue(name: string, value: string, type: string | undefined): unknown {
  const canonical = canonicalType(type);
  if (canonical === "string") return value;
  try {
    switch (canonical) {
      case "bool":
        return parseBool(name, value);
      case "int":
        return parseIntValue(name, value);
      case "float":
        return parseFloatValue(name, value);
      case "json-object":
        return parseJsonObject(name, value);
      case "json-array":
        return parseJsonArray(name, value);
      case "yaml":
        return plainData(parseYaml(value));
      case "toml":
        return plainData(parseToml(value));
      case "ini":
        return plainData(ini.parse(value));
      default:
        throw new Error(`unknown type ${canonical}`);
    }
  } catch (error) {
    if (error instanceof Error && error.message.startsWith(`withsecrets: ${name}:`)) {
      throw error;
    }
    const detail = error instanceof Error ? error.message : String(error);
    throw new Error(`withsecrets: ${name}: ${detail}`);
  }
}

function parseBool(name: string, value: string): boolean {
  switch (value.trim().toLowerCase()) {
    case "true":
    case "1":
      return true;
    case "false":
    case "0":
      return false;
    default:
      throw new Error(`withsecrets: ${name}: cannot parse bool from ${JSON.stringify(value)}`);
  }
}

function parseIntValue(name: string, value: string): number {
  const trimmed = value.trim();
  if (!/^[+-]?\d+$/.test(trimmed)) {
    throw new Error(`withsecrets: ${name}: cannot parse int from ${JSON.stringify(value)}`);
  }
  const parsed = Number(trimmed);
  if (!Number.isSafeInteger(parsed)) {
    throw new Error(`withsecrets: ${name}: cannot parse int from ${JSON.stringify(value)}`);
  }
  return parsed;
}

function parseFloatValue(name: string, value: string): number {
  const trimmed = value.trim();
  if (!/^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$/.test(trimmed)) {
    throw new Error(`withsecrets: ${name}: cannot parse float from ${JSON.stringify(value)}`);
  }
  const parsed = Number(trimmed);
  if (!Number.isFinite(parsed)) {
    throw new Error(`withsecrets: ${name}: cannot parse float from ${JSON.stringify(value)}`);
  }
  return parsed;
}

function plainData(value: unknown): unknown {
  if (Array.isArray(value)) return value.map((item) => plainData(item));
  if (value instanceof Date) return value;
  if (value && typeof value === "object") {
    const proto: unknown = Object.getPrototypeOf(value);
    if (proto === Object.prototype || proto === null) {
      const out: Record<string, unknown> = {};
      for (const [key, item] of Object.entries(value as Record<string, unknown>)) {
        out[key] = plainData(item);
      }
      return out;
    }
  }
  return value;
}

function parseJson(name: string, value: string): unknown {
  try {
    return JSON.parse(value) as unknown;
  } catch (error) {
    const detail = error instanceof Error ? error.message : String(error);
    throw new Error(`withsecrets: ${name}: ${detail}`);
  }
}

function parseJsonObject(name: string, value: string): Record<string, unknown> {
  const parsed = parseJson(name, value);
  if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new Error(`withsecrets: ${name}: json-object must be an object`);
  }
  return parsed as Record<string, unknown>;
}

function parseJsonArray(name: string, value: string): unknown[] {
  const parsed = parseJson(name, value);
  if (!Array.isArray(parsed)) {
    throw new Error(`withsecrets: ${name}: json-array must be an array`);
  }
  return parsed;
}
