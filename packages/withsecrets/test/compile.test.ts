import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { renderDeclarations, type SchemaDocument, type SchemaShape } from "../src/generate.js";

void test("generated declarations typecheck against the package", () => {
  const schema: SchemaDocument = {
    environments: {
      default: {
        variables: {
          DATABASE: {
            type: "json-object",
            description: "Database configuration",
            shape: object({
              host: { kind: "string" },
              port: { kind: "number" },
              replicas: array(object({ host: { kind: "string" }, port: { kind: "number" } })),
            }),
          },
          REPLICAS: {
            type: "json-array",
            shape: array(
              union([
                object({ host: { kind: "string" }, port: { kind: "number" } }),
                object({ host: { kind: "string" }, readonly: { kind: "boolean" } }),
              ]),
            ),
          },
          NAME: { type: "string", description: "Service name", shape: { kind: "string" } },
        },
      },
      prod: {
        variables: {
          DATABASE: {
            type: "json-object",
            shape: object({ host: { kind: "string" } }),
          },
          NAME: { type: "string", description: "Service name", shape: { kind: "string" } },
        },
      },
    },
  };
  const dir = mkdtempSync(path.join(packageRoot(), ".typecheck-"));
  try {
    const declarations = renderDeclarations(schema);
    writeFileSync(path.join(dir, "withsecrets-env.d.ts"), declarations);
    writeFileSync(
      path.join(dir, "check.ts"),
      `import { withsecrets } from "@dont-be-evil-company/withsecrets";

const { process } = withsecrets.load("default");
const host: string = process.env.DATABASE.host;
const port: number = process.env.DATABASE.port;
const replicaPort: number = process.env.DATABASE.replicas[0].port;
const replica = process.env.REPLICAS[0];
if ("port" in replica) {
  const narrowed: number = replica.port;
  void narrowed;
} else {
  const readonly: boolean = replica.readonly;
  void readonly;
}
void host;
void port;
void replicaPort;

// @ts-expect-error port is a number
const invalid: string = process.env.DATABASE.port;
void invalid;

// @ts-expect-error property does not exist
process.env.DATABASE.nonexistent;

// @ts-expect-error variable does not exist
process.env.NONEXISTENT_VARIABLE;

const { process: prod } = withsecrets.load("prod");
const prodHost: string = prod.env.DATABASE.host;
void prodHost;

// @ts-expect-error production database has no port
prod.env.DATABASE.port;

declare const production: boolean;
const { process: either } = withsecrets.load(production ? "prod" : "default");
const eitherName: string = either.env.NAME;
const eitherHost: string = either.env.DATABASE.host;
void eitherName;
void eitherHost;

// @ts-expect-error port is only on the default database
either.env.DATABASE.port;

// @ts-expect-error replicas are only on default
either.env.REPLICAS;
`,
    );
    const packageDir = path.join(dir, "node_modules", "@dont-be-evil-company", "withsecrets");
    mkdirSync(packageDir, { recursive: true });
    runTsc([typescriptBin(), "-p", packageTsconfig(), "--outDir", packageDir, "--declaration", "--emitDeclarationOnly"], packageRoot());
    writeFileSync(
      path.join(packageDir, "package.json"),
      JSON.stringify({
        name: "@dont-be-evil-company/withsecrets",
        type: "module",
        types: "./index.d.ts",
        exports: { ".": { types: "./index.d.ts", default: "./index.js" } },
      }),
    );
    writeFileSync(
      path.join(dir, "tsconfig.json"),
      JSON.stringify({
        compilerOptions: {
          strict: true,
          noEmit: true,
          target: "ES2022",
          module: "Node16",
          moduleResolution: "Node16",
          skipLibCheck: true,
          types: ["node"],
        },
        files: ["check.ts", "withsecrets-env.d.ts"],
      }),
    );
    runTsc([typescriptBin(), "--pretty", "false", "-p", path.join(dir, "tsconfig.json")], dir);
    const declarationsText = readFileSync(path.join(dir, "withsecrets-env.d.ts"), "utf8");
    assert.match(declarationsText, /DATABASE: \{/);
    assert.match(declarationsText, /interface WithSecretsEnv_default extends WithSecretsFields_default_prod/);
    assert.match(declarationsText, /interface WithSecretsEnv_prod extends WithSecretsFields_default_prod/);
    assert.equal(declarationsText.match(/NAME: string;/g)?.length, 1);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

function object(properties: Record<string, SchemaShape>): SchemaShape {
  return { kind: "object", properties };
}

function array(items: SchemaShape): SchemaShape {
  return { kind: "array", items };
}

function union(variants: SchemaShape[]): SchemaShape {
  return { kind: "union", variants };
}

function packageRoot(): string {
  let dir = path.dirname(fileURLToPath(import.meta.url));
  for (;;) {
    const manifest = path.join(dir, "package.json");
    if (existsSync(manifest)) {
      const parsed = JSON.parse(readFileSync(manifest, "utf8")) as { name?: string };
      if (parsed.name === "@dont-be-evil-company/withsecrets") return dir;
    }
    const parent = path.dirname(dir);
    if (parent === dir) throw new Error("package root not found");
    dir = parent;
  }
}

function runTsc(args: string[], cwd: string): void {
  try {
    execFileSync(process.execPath, args, { cwd, stdio: "pipe", encoding: "utf8" });
  } catch (error) {
    const stdout = error && typeof error === "object" && "stdout" in error ? String(error.stdout) : "";
    const stderr = error && typeof error === "object" && "stderr" in error ? String(error.stderr) : "";
    throw new Error(`${stdout}\n${stderr}`.trim() || String(error));
  }
}

function packageTsconfig(): string {
  return path.join(packageRoot(), "tsconfig.json");
}

function typescriptBin(): string {
  let dir = packageRoot();
  for (;;) {
    const candidate = path.join(dir, "node_modules", "typescript", "lib", "tsc.js");
    if (existsSync(candidate)) return candidate;
    const parent = path.dirname(dir);
    if (parent === dir) break;
    dir = parent;
  }
  throw new Error("typescript is not installed");
}
