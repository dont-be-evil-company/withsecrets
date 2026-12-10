import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";

import { generate } from "../src/generate.js";
import { withsecrets } from "../src/index.js";

let binary = "";
const previousCwd = process.cwd();
const previousBin = process.env.WITHSECRETS_BIN;

function repoRoot(): string {
  let dir = path.dirname(fileURLToPath(import.meta.url));
  for (;;) {
    if (existsSync(path.join(dir, "go.mod"))) return dir;
    const parent = path.dirname(dir);
    if (parent === dir) throw new Error("go.mod not found");
    dir = parent;
  }
}

before(() => {
  binary = path.join(tmpdir(), `withsecrets-ws-test-${process.pid}`);
  execFileSync("go", ["build", "-o", binary, "."], {
    cwd: repoRoot(),
    env: { ...process.env, CGO_ENABLED: "0" },
    stdio: "inherit",
  });
  process.env.WITHSECRETS_BIN = binary;
});

after(() => {
  process.chdir(previousCwd);
  if (previousBin === undefined) delete process.env.WITHSECRETS_BIN;
  else process.env.WITHSECRETS_BIN = previousBin;
});

void test("load deserializes values and copies strings onto process.env", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "ws-load-"));
  writeFileSync(
    path.join(dir, "ws.yaml"),
    `default:
  provider: local
  env:
    WS_LOAD_PORT:
      value: "8080"
      type: int
      description: Listen port
    WS_LOAD_FLAG:
      value: "true"
      type: bool
    WS_LOAD_NAME:
      value: hello
    WS_LOAD_FLAGS:
      value: '{"beta":true}'
      type: json-object
prod:
  provider: local
  env:
    WS_LOAD_PORT:
      value: "9090"
      type: number
`,
  );

  const saved = {
    WS_LOAD_PORT: process.env.WS_LOAD_PORT,
    WS_LOAD_FLAG: process.env.WS_LOAD_FLAG,
    WS_LOAD_NAME: process.env.WS_LOAD_NAME,
    WS_LOAD_FLAGS: process.env.WS_LOAD_FLAGS,
  };
  process.chdir(dir);
  try {
    const ws = withsecrets.load();
    assert.equal(ws.process.env.WS_LOAD_PORT, 8080);
    assert.equal(ws.process.env.WS_LOAD_FLAG, true);
    assert.equal(ws.process.env.WS_LOAD_NAME, "hello");
    assert.deepEqual(ws.process.env.WS_LOAD_FLAGS, { beta: true });
    assert.equal(process.env.WS_LOAD_PORT, "8080");
    assert.equal(process.env.WS_LOAD_FLAG, "true");
    assert.equal(process.env.WS_LOAD_FLAGS, '{"beta":true}');

    const loadNamed = withsecrets.load as (env?: string) => {
      process: { env: Record<string, unknown> };
    };
    const prod = loadNamed("prod");
    assert.equal(prod.process.env.WS_LOAD_PORT, 9090);
    assert.equal(process.env.WS_LOAD_PORT, "9090");
  } finally {
    for (const [key, value] of Object.entries(saved)) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  }
});

void test("generate writes declarations from ws schema", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "ws-generate-"));
  writeFileSync(
    path.join(dir, "withsecrets.yaml"),
    `default:
  provider: local
  env:
    WS_LOAD_PORT:
      value: "8080"
      type: number
      description: Listen port
prod:
  provider: local
  inherits: default
  env:
    WS_LOAD_FLAGS:
      value: "{}"
      type: json-object
      description: Feature flags
`,
  );

  const out = generate({ cwd: dir });
  const text = readFileSync(out, "utf8");
  assert.equal(out, path.join(dir, "withsecrets-env.d.ts"));
  assert.match(text, /Listen port/);
  assert.match(text, /@withsecrets type int/);
  assert.match(text, /WS_LOAD_PORT: number;/);
  assert.match(text, /Feature flags/);
  assert.match(text, /WS_LOAD_FLAGS: Record<string, never>;/);
  assert.match(text, /prod:/);
  assert.match(text, /default:/);
  assert.doesNotMatch(text, /\[name: string\]/);
  assert.doesNotMatch(text, /8080/);
});

void test("generate infers nested json, stays deterministic, and keeps the previous file on failure", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "ws-generate-nested-"));
  const secret = "super-secret-value";
  writeFileSync(
    path.join(dir, "ws.yaml"),
    `default:
  provider: local
  env:
    APP_CONFIG:
      value: '{"password":"${secret}","database":{"host":"db.internal","port":5432,"replicas":[{"host":"replica-host-secret","port":5432}]},"features":["search"],"empty":{}}'
      type: json-object
      description: Application config
    MIXED:
      value: '[1, "a", null]'
      type: json-array
prod:
  provider: local
  env:
    APP_CONFIG:
      value: '{"password":"${secret}","database":{"port":1,"host":"db.internal"},"features":["search"],"empty":{}}'
      type: json-object
`,
  );

  const out = generate({ cwd: dir });
  const first = readFileSync(out, "utf8");
  assert.doesNotMatch(first, new RegExp(secret));
  assert.doesNotMatch(first, /db\.internal/);
  assert.doesNotMatch(first, /replica-host-secret/);
  assert.match(first, /replicas: Array</);
  assert.match(first, /password: string;/);
  assert.match(first, /features: string\[\];/);
  assert.match(first, /empty: Record<string, never>;/);
  assert.match(first, /MIXED: \(number \| string \| null\)\[\];/);

  const second = readFileSync(generate({ cwd: dir }), "utf8");
  assert.equal(first, second);

  writeFileSync(
    path.join(dir, "ws.yaml"),
    `default:
  provider: local
  env:
    APP_CONFIG:
      value: 'not-json ${secret}'
      type: json-object
`,
  );
  assert.throws(
    () => generate({ cwd: dir }),
    (error: unknown) => {
      const message = error instanceof Error ? error.message : String(error);
      assert.match(message, /APP_CONFIG/);
      assert.doesNotMatch(message, new RegExp(secret));
      assert.doesNotMatch(message, /not-json/);
      return true;
    },
  );
  assert.equal(readFileSync(out, "utf8"), first);
  assert.doesNotMatch(readFileSync(out, "utf8"), new RegExp(secret));
});
